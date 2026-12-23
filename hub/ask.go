package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/prompt"
)

// The hub's commands ask for what is missing when someone sits at the terminal; a script gets a
// message that names it. p is nil when nobody can answer.

func missing(cmd *cobra.Command, what string, values ...string) error {
	msg := what + " is missing: " + strings.TrimSpace(strings.TrimSuffix(cmd.UseLine(), "[flags]"))
	if len(values) > 0 {
		msg += "\navailable: " + strings.Join(values, ", ")
	}
	return errors.New(msg)
}

func upTo(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) > n {
			return fmt.Errorf("too many arguments: %s", cmd.UseLine())
		}
		return nil
	}
}

// pickEnrolled is the named device, or one picked from the enrolled ones.
func pickEnrolled(cmd *cobra.Command, p prompt.Prompter, args []string, devices []api.Device, title string) (string, error) {
	if len(args) > 0 {
		return args[0], nil
	}
	if len(devices) == 0 {
		return "", errors.New("no device is enrolled yet; pcn-hub code creates a join code")
	}
	options := make([]prompt.Option, len(devices))
	names := make([]string, len(devices))
	for i, d := range devices {
		state := "offline"
		if d.Online {
			state = "online"
		}
		options[i] = prompt.Option{Value: d.Name, Detail: state + ", " + joinRoles(d.Roles)}
		names[i] = d.Name
	}
	if p == nil {
		return "", missing(cmd, "the device", names...)
	}
	return p.Choose(cmd.Context(), title, options)
}

var roleDetails = []struct {
	role   api.Role
	detail string
}{
	{api.RoleAgent, "runs jobs"},
	{api.RoleClient, "submits jobs and may do everything"},
	{api.RoleOperator, "sees and controls devices and jobs, for the desktop app"},
	{api.RoleObserver, "only looks"},
	{api.RoleSubmit, "submits jobs of its own projects only"},
	{api.RoleAdmin, "lets devices in and removes them; for your own computers"},
}

// pickRole is the role to grant, one the device does not have yet.
func pickRole(cmd *cobra.Command, p prompt.Prompter, args []string, have []api.Role) (api.Role, error) {
	if len(args) > 1 {
		return api.Role(args[1]), nil
	}
	var options []prompt.Option
	var names []string
	for _, r := range roleDetails {
		if !slices.Contains(have, r.role) {
			options = append(options, prompt.Option{Value: string(r.role), Detail: r.detail})
			names = append(names, string(r.role))
		}
	}
	if len(options) == 0 {
		return "", errors.New("the device already has every role")
	}
	if p == nil {
		return "", missing(cmd, "the role", names...)
	}
	v, err := p.Choose(cmd.Context(), "Which role?", options)
	return api.Role(v), err
}

// codeRequest is what a join code is made for.
type codeRequest struct {
	Name     string
	Roles    string
	Projects []string
	Tags     []string
}

// complete asks for the device's name and, when the name was missing too, what the device is for.
func (r *codeRequest) complete(cmd *cobra.Command, p prompt.Prompter) error {
	if r.Name != "" {
		return nil
	}
	if p == nil {
		return errors.New("--name is missing: pcn-hub code --name NAME [--roles agent]")
	}
	ctx := cmd.Context()
	var err error
	if r.Name, err = p.Ask(ctx, prompt.Question{Label: "Device name", Hint: "e.g. laptop", Check: func(s string) error {
		if !api.ValidDeviceName(s) {
			return errors.New("lowercase letters, digits and dashes only")
		}
		return nil
	}}); err != nil {
		return err
	}
	if cmd.Flags().Changed("roles") {
		return nil
	}
	if r.Roles, err = p.Choose(ctx, "What is "+r.Name+" for?", []prompt.Option{
		{Value: "agent", Label: "Run jobs", Detail: "pcn-agent only, e.g. a server"},
		{Value: "agent,operator", Label: "Run jobs, with the desktop app", Detail: "a Mac or PC"},
		{Value: "client", Label: "Submit jobs", Detail: "the pcn command; may do everything"},
		{Value: "submit", Label: "Submit jobs of certain projects", Detail: "gets only their secrets"},
		{Value: "observer", Label: "Only look", Detail: "e.g. Home Assistant"},
	}); err != nil {
		return err
	}
	if r.Roles == "submit" && len(r.Projects) == 0 {
		if r.Projects, err = askNames(ctx, p, prompt.Question{Label: "Projects", Hint: "comma separated"}); err != nil {
			return err
		}
	}
	if strings.Contains(r.Roles, "agent") && len(r.Tags) == 0 {
		r.Tags, err = askNames(ctx, p, prompt.Question{Label: "Tags", Hint: "e.g. vps", Optional: true})
	}
	return err
}

func askNames(ctx context.Context, p prompt.Prompter, q prompt.Question) ([]string, error) {
	split := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
	}
	q.Check = func(s string) error {
		for _, n := range split(s) {
			if !api.ValidName(n) {
				return fmt.Errorf("invalid name %q", n)
			}
		}
		return nil
	}
	s, err := p.Ask(ctx, q)
	return split(s), err
}

// hubMenu shows the hub's commands when pcn-hub is called alone at a terminal.
func hubMenu(root *cobra.Command, p prompt.Prompter) (string, error) {
	var options []prompt.Option
	for _, c := range root.Commands() {
		if c.IsAvailableCommand() && c.Name() != "help" && c.Name() != "completion" {
			options = append(options, prompt.Option{Value: c.Name(), Detail: c.Short})
		}
	}
	return p.Choose(root.Context(), "What do you want to do?", options)
}
