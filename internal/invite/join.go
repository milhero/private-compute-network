package invite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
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
}

// Joined is a device that was let in.
type Joined struct {
	Hub, Name string
	KeyPEM    []byte
	Response  api.EnrollResponse
}

// Flags adds the flags both programs have.
func (j *Joining) Flags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&j.Hub, "hub", "", "the hub's address, when it is not found on this network, e.g. https://192.168.1.20:7443")
	cmd.Flags().StringVar(&j.Name, "name", "", "what the device is called (default: this computer's name)")
}

// Join answers an invitation and waits until the device is let in.
func (j Joining) Join(ctx context.Context, out io.Writer, p prompt.Prompter) (Joined, error) {
	if j.Code == "" {
		if p == nil {
			return Joined{}, errors.New("the code is missing; pcn invite on one of your devices makes one")
		}
		var err error
		if j.Code, err = p.Ask(ctx, prompt.Question{Label: "Code", Hint: "pcn invite on one of your devices shows it",
			Check: func(s string) error { _, err := join.Parse(s); return err }}); err != nil {
			return Joined{}, err
		}
	}
	code, err := join.Parse(j.Code)
	if err != nil {
		return Joined{}, err
	}
	if err := j.name(ctx, p); err != nil {
		return Joined{}, err
	}
	hubs := []string{j.Hub}
	if j.Hub == "" {
		if hubs, err = nearby(ctx); err != nil {
			return Joined{}, err
		}
	}
	for {
		done, err := j.try(ctx, out, code, hubs)
		if !client.IsCode(err, api.ErrCodeNameTaken) || p == nil {
			return done, err
		}
		fmt.Fprintf(out, "Another device is already called %s.\n", j.Name)
		if j.Name, err = askName(ctx, p, j.next()); err != nil {
			return Joined{}, err
		}
	}
}

func (j *Joining) name(ctx context.Context, p prompt.Prompter) (err error) {
	if j.Name != "" {
		return checkName(j.Name)
	}
	host, _ := os.Hostname()
	j.Name = join.DeviceName(host)
	if p != nil {
		j.Name, err = askName(ctx, p, j.Name)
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

func askName(ctx context.Context, p prompt.Prompter, suggest string) (string, error) {
	return p.Ask(ctx, prompt.Question{Label: "Name of this device", Default: suggest, Check: checkName})
}

func checkName(s string) error {
	if !api.ValidDeviceName(s) {
		return errors.New("a name has lowercase letters, digits and dashes, 31 at most")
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
	keyPEM, csrPEM, err := pki.NewKeyAndCSR(j.Name)
	if err != nil {
		return Joined{}, err
	}
	req := api.JoinRequest{Name: j.Name, System: system(), Agent: j.Agent, CSRPEM: string(csrPEM)}
	var unknown bool
	for _, hub := range hubs {
		var resp api.EnrollResponse
		resp, err = client.Join(ctx, hub, code, req, func(number string, _ []api.Role) {
			fmt.Fprintf(out, "Type this number on the device that made the invitation:\n\n  %s %s\n\nWaiting to be let in.\n", number[:3], number[3:])
		})
		if err == nil {
			return Joined{Hub: hub, Name: j.Name, KeyPEM: keyPEM, Response: resp}, nil
		}
		unknown = client.IsCode(err, api.ErrCodeForbidden) || errors.Is(err, client.ErrNotYourHub)
		if !unknown && !client.IsUnreachable(err) {
			return Joined{}, err
		}
	}
	if unknown {
		return Joined{}, errors.New("the hub does not know this code. It may be mistyped, used or expired; pcn invite makes a new one")
	}
	return Joined{}, err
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
