package invite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/join"
	"github.com/milhero/private-compute-network/internal/lan"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/prompt"
)

// browseTime is how long hubs on the network have to answer.
const browseTime = 2 * time.Second

// browse is lan.Browse; tests replace it.
var browse = lan.Browse

// Joining is what a new device needs to answer an invitation.
type Joining struct {
	Code, Hub, Name string
	// Agent is set for the program that runs jobs.
	Agent bool
	// Split asks for two identities and Desktop for an agent that may do all, see api.JoinRequest.
	Split, Desktop bool
}

// Joined is a device that was let in.
type Joined struct {
	Hub string
	// Name is the device's, Subject the one in its certificate; they differ after a split.
	Name, Subject string
	KeyPEM        []byte
	Response      api.JoinResponse
}

// Flags adds the flags both programs have.
func (j *Joining) Flags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&j.Hub, "hub", "", "the hub's address, when it is not found on this network, e.g. https://192.168.1.20:7443")
	cmd.Flags().StringVar(&j.Name, "name", "", "what the device is called (default: this computer's name)")
}

// Join answers an invitation and waits until the device is let in.
func (j Joining) Join(ctx context.Context, out io.Writer, p prompt.Prompter) (Joined, error) {
	code, err := j.code(ctx, p)
	if err != nil {
		return Joined{}, err
	}
	if err := j.AskName(ctx, p); err != nil {
		return Joined{}, err
	}
	hubs, err := j.hubs(ctx)
	if err != nil {
		return Joined{}, err
	}
	for {
		done, err := j.try(ctx, out, code, hubs)
		if !client.IsCode(err, api.ErrCodeNameTaken) || p == nil {
			return done, err
		}
		fmt.Fprintf(out, "Another device is already called %s.\n", j.Name)
		if j.Name, err = j.askName(ctx, p, j.next()); err != nil {
			return Joined{}, err
		}
	}
}

// Look asks for the code if it is missing, finds the hub that made it and returns what the device will
// be allowed to do. Code and Hub are set afterwards.
func (j *Joining) Look(ctx context.Context, p prompt.Prompter) ([]api.Role, error) {
	code, err := j.code(ctx, p)
	if err != nil {
		return nil, err
	}
	hubs, err := j.hubs(ctx)
	if err != nil {
		return nil, err
	}
	var roles []api.Role
	hub, err := first(hubs, func(hub string) (err error) {
		roles, err = client.Look(ctx, hub, code)
		return err
	})
	j.Code, j.Hub = code.String(), hub
	return roles, err
}

func (j Joining) code(ctx context.Context, p prompt.Prompter) (join.Code, error) {
	if j.Code == "" {
		if p == nil {
			return "", errors.New("the code is missing; pcn invite on one of your devices makes one")
		}
		var err error
		if j.Code, err = p.Ask(ctx, prompt.Question{Label: "Code", Hint: "pcn invite on one of your devices shows it",
			Check: func(s string) error { _, err := join.Parse(s); return err }}); err != nil {
			return "", err
		}
	}
	return join.Parse(j.Code)
}

func (j Joining) hubs(ctx context.Context) ([]string, error) {
	if j.Hub != "" {
		return []string{j.Hub}, nil
	}
	return nearby(ctx)
}

// AskName makes sure that the device has a name, by default the computer's own.
func (j *Joining) AskName(ctx context.Context, p prompt.Prompter) (err error) {
	if j.Name != "" {
		return j.checkName(j.Name)
	}
	host, _ := os.Hostname()
	j.Name = join.DeviceName(host)
	if j.Split && len(j.Name) > maxSplitName {
		j.Name = strings.TrimRight(j.Name[:maxSplitName], "-")
	}
	if p != nil {
		j.Name, err = j.askName(ctx, p, j.Name)
		return err
	}
	if j.Name == "" {
		return errors.New("--name is missing")
	}
	return nil
}

// next is a name to suggest when the one tried is taken. On Linux and Windows a computer that runs
// jobs and sends them is two devices, pc and pc-cli.
func (j Joining) next() string {
	name := j.Name + "-2"
	if !j.Agent {
		name = j.Name + "-cli"
	}
	if !api.ValidDeviceName(name) {
		return ""
	}
	return name
}

func (j Joining) askName(ctx context.Context, p prompt.Prompter, suggest string) (string, error) {
	return p.Ask(ctx, prompt.Question{Label: "Name of this device", Default: suggest, Check: j.checkName})
}

// maxSplitName leaves room for what api.SenderName adds.
const maxSplitName = 27

func (j Joining) checkName(s string) error {
	most := 31
	if j.Split {
		most = maxSplitName
	}
	if !api.ValidDeviceName(s) || len(s) > most {
		return fmt.Errorf("a name has lowercase letters, digits and dashes, %d at most", most)
	}
	return nil
}

// nearby returns the hubs on this network.
func nearby(ctx context.Context) ([]string, error) {
	bctx, cancel := context.WithTimeout(ctx, browseTime)
	defer cancel()
	found, err := browse(bctx)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(found) == 0 {
		return nil, errors.New("no hub answered on this network. Both devices have to be in the same one, and the hub has to run. Some networks block the search; then give the address of the hub: --hub https://ADDRESS:7443")
	}
	var urls []string
	for _, f := range found {
		urls = append(urls, fmt.Sprintf("https://%s:%d", f.Name, f.Addr.Port()))
	}
	return urls, nil
}

// try answers at each hub until one knows the code.
func (j Joining) try(ctx context.Context, out io.Writer, code join.Code, hubs []string) (Joined, error) {
	done := Joined{Name: j.Name, Subject: j.Name}
	if j.Split {
		done.Subject = api.SenderName(j.Name)
	}
	var csrPEM []byte
	var err error
	if done.KeyPEM, csrPEM, err = pki.NewKeyAndCSR(done.Subject); err != nil {
		return Joined{}, err
	}
	req := api.JoinRequest{Name: j.Name, System: system(), Agent: j.Agent, Split: j.Split, Desktop: j.Desktop, CSRPEM: string(csrPEM)}
	done.Hub, err = first(hubs, func(hub string) (err error) {
		done.Response, err = client.Join(ctx, hub, code, req, func(number string, _ []api.Role) {
			fmt.Fprintf(out, "Type this number on the device that made the invitation:\n\n  %s %s\n\nWaiting to be let in.\n", number[:3], number[3:])
		})
		return err
	})
	return done, err
}

// first returns the hub that knows the code, which is the first where ask has no error.
func first(hubs []string, ask func(hub string) error) (string, error) {
	var err error
	unknown := false
	for _, hub := range hubs {
		if err = ask(hub); err == nil {
			return hub, nil
		}
		unknown = client.IsCode(err, api.ErrCodeForbidden) || errors.Is(err, client.ErrNotYourHub)
		if !unknown && !client.IsUnreachable(err) {
			return "", err
		}
	}
	if unknown {
		return "", errors.New("the hub does not know this code. It may be mistyped, used or expired; pcn invite makes a new one")
	}
	return "", err
}

func system() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	}
	return runtime.GOOS
}
