// Package invite is the conversation around a new device: on the device that makes the invitation and
// on the new one. pcn, pcn-agent and pcn-hub share it.
package invite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/lan"
	"github.com/milhero/private-compute-network/internal/prompt"
)

// lookEvery is how often the state of an invitation is read; tests shorten it.
var lookEvery = time.Second

// Host keeps the invitations: the hub over the network, or its own database.
type Host interface {
	Invite(ctx context.Context, req api.InvitationRequest) (api.Invitation, error)
	Invitations(ctx context.Context) ([]api.Invitation, error)
	Invitation(ctx context.Context, id string) (api.Invitation, error)
	ConfirmInvitation(ctx context.Context, id, number string) (api.Invitation, error)
	WithdrawInvitation(ctx context.Context, id string) error
}

// What a device can be for.
const (
	Run           = "run"
	Send          = "send"
	Both          = "both"
	HomeAssistant = "home-assistant"
)

// runApp is the answer for Run with App.
const runApp = "run-app"

// Purpose says what a new device is for.
type Purpose struct {
	For string
	// App is set for a device that runs jobs and has the desktop app, which shows every job.
	App, Admin     bool
	Projects, Tags []string
	TTL            time.Duration
}

// Flags adds the flags of an invitation.
func (u *Purpose) Flags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVar(&u.For, "for", "", "what the device is for: run (it runs jobs), send (it sends them), both or home-assistant")
	f.BoolVar(&u.App, "app", false, "with --for run: the device has the desktop app, which shows every job with its log")
	f.BoolVar(&u.Admin, "admin", false, "let it add and remove devices, too")
	f.StringSliceVar(&u.Projects, "projects", nil, "limit the device to these projects: it runs and sends only their jobs and gets only their secrets")
	f.StringSliceVar(&u.Tags, "tags", nil, "tags the hub sets for the device; it cannot drop them (e.g. vps)")
	f.DurationVar(&u.TTL, "ttl", 0, "how long the device may take to answer (default 15m)")
}

// Personal reports whether the device is a computer somebody works on. Only those may manage devices.
func (u Purpose) Personal() bool { return u.For == Send || u.For == Both }

// Ask completes a purpose with what is missing. p is nil when nobody can answer.
func (u *Purpose) Ask(ctx context.Context, p prompt.Prompter) error {
	if u.For != "" {
		return nil
	}
	if p == nil {
		return errors.New("--for is missing: run (it runs jobs), send (it sends them), both or home-assistant")
	}
	var err error
	u.For, err = p.Choose(ctx, "What is the new device for?", []prompt.Option{
		{Value: Both, Label: "Run jobs and send them", Detail: "a Mac; on Linux and Windows make two invitations"},
		{Value: Run, Label: "Run jobs", Detail: "a server or a computer that helps out; it sees only its own jobs"},
		{Value: runApp, Label: "Run jobs, with the desktop app", Detail: "a Windows PC; the app shows every job"},
		{Value: Send, Label: "Send jobs", Detail: "a computer you work on"},
		{Value: HomeAssistant, Label: "Home Assistant", Detail: "it sees devices and jobs, and can pause and wake devices"},
	})
	if u.For == runApp {
		u.For, u.App = Run, true
	}
	if err != nil || u.Admin || len(u.Projects) > 0 || !u.Personal() {
		return err
	}
	v, err := p.Choose(ctx, "May it manage devices too, that is add and remove them?", []prompt.Option{{Value: "no", Label: "No"}, {Value: "yes", Label: "Yes"}})
	u.Admin = v == "yes"
	return err
}

// Request turns the purpose into roles.
func (u Purpose) Request() (api.InvitationRequest, error) {
	req := api.InvitationRequest{Projects: u.Projects, Tags: u.Tags, TTL: api.Duration(u.TTL)}
	limited := len(u.Projects) > 0
	send := api.RoleClient
	if limited {
		send = api.RoleSubmit
	}
	switch u.For {
	case Run:
		req.Roles = []api.Role{api.RoleAgent}
		if u.App {
			req.Roles = append(req.Roles, api.RoleOperator)
		}
	case Send:
		req.Roles = []api.Role{send}
	case Both:
		req.Roles = []api.Role{api.RoleAgent, send}
	case HomeAssistant:
		req.Roles = []api.Role{api.RoleObserver}
	default:
		return req, fmt.Errorf("--for is run, send, both or home-assistant, not %q", u.For)
	}
	if u.Admin {
		req.Roles = append(req.Roles, api.RoleAdmin)
	}
	return req, nil
}

// Desk is where somebody sits who lets a device in.
type Desk struct {
	Host   Host
	Out    io.Writer
	Prompt prompt.Prompter
	// Hub is the hub's address; Command the program that confirms, pcn or pcn-hub.
	Hub, Command string
	// Joined, if set, is told of a device that was let in.
	Joined func(api.Invitation)
}

// Invite makes an invitation, waits for the device and asks for its number. Without a Prompter it
// only says how to go on.
func (d Desk) Invite(ctx context.Context, req api.InvitationRequest) error {
	inv, err := d.Host.Invite(ctx, req)
	if err != nil {
		return err
	}
	d.explain(req, inv)
	if d.Prompt == nil {
		fmt.Fprintf(d.Out, "It shows a number. Let it in with:\n\n  %s confirm NUMBER\n", d.Command)
		return nil
	}
	fmt.Fprintln(d.Out, "Waiting for it. Ctrl+C withdraws the invitation.")
	err = d.wait(ctx, inv.ID)
	if ctx.Err() != nil || errors.Is(err, prompt.ErrCanceled) {
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if werr := d.Host.WithdrawInvitation(wctx, inv.ID); werr == nil {
			fmt.Fprintln(d.Out, "\nThe invitation is withdrawn.")
		}
		return prompt.ErrCanceled
	}
	return err
}

// explain says what to do with the code.
func (d Desk) explain(req api.InvitationRequest, inv api.Invitation) {
	found, within := lan.IsHubURL(d.Hub), minutes(time.Until(inv.Expires))
	if slices.Equal(req.Roles, []api.Role{api.RoleObserver}) {
		fmt.Fprintf(d.Out, "In Home Assistant, within %s, add the integration Private Compute Network\n(Settings, Devices & services) and type this code:\n\n  %s\n\n", within, inv.Code)
		if !found {
			fmt.Fprintf(d.Out, "The hub's address is %s\n\n", d.Hub)
		}
		return
	}
	program, where := "pcn", ""
	if slices.Contains(req.Roles, api.RoleAgent) {
		program = "pcn-agent"
	}
	if !found {
		where = " --hub " + d.Hub
	}
	fmt.Fprintf(d.Out, "On the new device, within %s:\n\n  %s join %s%s\n\n", within, program, inv.Code, where)
}

func (d Desk) wait(ctx context.Context, id string) error {
	for {
		inv, err := d.Host.Invitation(ctx, id)
		if err != nil && !client.IsUnreachable(err) {
			return err
		}
		if err == nil && inv.State != api.InvitationOpen {
			return d.ask(ctx, inv)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(lookEvery):
		}
	}
}

// ask reads numbers until one is right or none may follow.
func (d Desk) ask(ctx context.Context, inv api.Invitation) error {
	fmt.Fprintf(d.Out, "\n%s (%s) wants to join and shows a number.\n", inv.Device, inv.System)
	if inv.Replaces {
		fmt.Fprintf(d.Out, "A removed device was called %s, too. The new one takes over its jobs and history.\n", inv.Device)
	}
	for {
		number, err := d.Prompt.Ask(ctx, prompt.Question{Label: "Number on " + inv.Device, Hint: "6 digits", Check: checkNumber})
		if err != nil {
			return err
		}
		left, err := d.confirm(ctx, inv, number)
		if err == nil || left == 0 {
			return err
		}
		fmt.Fprintf(d.Out, "%s If you typed it right, another device has used the code: press Ctrl+C.\n", sentence(err))
	}
}

// confirm tries one number. After a wrong one it returns how many tries are left.
func (d Desk) confirm(ctx context.Context, inv api.Invitation, number string) (left int, err error) {
	in, err := d.Host.ConfirmInvitation(ctx, inv.ID, number)
	if err == nil {
		fmt.Fprintf(d.Out, "%s is in. It may %s.\n", in.Device, may(in.Roles))
		if d.Joined != nil {
			d.Joined(in)
		}
		return 0, nil
	}
	if !client.IsCode(err, api.ErrCodeWrongNumber) {
		return 0, err
	}
	if inv, err = d.Host.Invitation(ctx, inv.ID); err != nil {
		return 0, err
	}
	switch inv.TriesLeft {
	case 0:
		return 0, fmt.Errorf("that is not the number %s shows. It was the last try; make a new invitation", inv.Device)
	case 1:
		return 1, fmt.Errorf("that is not the number %s shows, 1 try left", inv.Device)
	}
	return inv.TriesLeft, fmt.Errorf("that is not the number %s shows, %d tries left", inv.Device, inv.TriesLeft)
}

func sentence(err error) string {
	s := err.Error()
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

// Confirm lets a waiting device in, for invitations nobody waits at a terminal for.
func (d Desk) Confirm(ctx context.Context, number, device string) error {
	list, err := d.Host.Invitations(ctx)
	if err != nil {
		return err
	}
	var names []string
	list = slices.DeleteFunc(list, func(inv api.Invitation) bool {
		return inv.State != api.InvitationAnswered || device != "" && inv.Device != device
	})
	for _, inv := range list {
		names = append(names, inv.Device)
	}
	switch {
	case len(list) == 0 && device != "":
		return fmt.Errorf("no device %q waits to be let in", device)
	case len(list) == 0:
		return errors.New("no device waits to be let in")
	case len(list) > 1:
		return fmt.Errorf("several devices wait to be let in, name one with --device: %s", strings.Join(names, ", "))
	}
	if number == "" {
		if d.Prompt == nil {
			return fmt.Errorf("the number that %s shows is missing: %s confirm NUMBER", list[0].Device, d.Command)
		}
		return d.ask(ctx, list[0])
	}
	if err := checkNumber(number); err != nil {
		return err
	}
	_, err = d.confirm(ctx, list[0], number)
	return err
}

func checkNumber(s string) error {
	s = strings.Join(strings.Fields(s), "")
	if len(s) != 6 || strings.Trim(s, "0123456789") != "" {
		return errors.New("the number has 6 digits")
	}
	return nil
}

// may says what roles allow.
func may(roles []api.Role) string {
	has := func(r api.Role) bool { return slices.Contains(roles, r) }
	var can []string
	if has(api.RoleAgent) {
		can = append(can, "run jobs")
	}
	if has(api.RoleClient) || has(api.RoleSubmit) {
		can = append(can, "send jobs")
	}
	if has(api.RoleObserver) {
		can = append(can, "see devices and jobs", "pause and wake devices")
	}
	if has(api.RoleAdmin) {
		can = append(can, "manage devices")
	}
	if len(can) > 1 {
		return strings.Join(can[:len(can)-1], ", ") + " and " + can[len(can)-1]
	}
	return strings.Join(can, "")
}

func minutes(d time.Duration) string {
	switch d = d.Round(time.Minute); {
	case d <= time.Minute:
		return "a minute"
	case d < 2*time.Hour:
		return fmt.Sprintf("%d minutes", int(d.Minutes()))
	}
	return fmt.Sprintf("%d hours", int(d.Round(time.Hour).Hours()))
}
