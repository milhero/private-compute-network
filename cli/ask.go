package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/prompt"
)

// A command that lacks an argument asks for it when someone sits at the terminal. In a script it
// fails as before, but says what is missing, how the call looks and which values there are.

// nothingError ends a command that has nothing to offer, e.g. cancel while no job is open.
type nothingError string

func (e nothingError) Error() string { return string(e) }

// upTo accepts missing arguments, which the command then asks for, but not too many.
func upTo(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) > n {
			return fmt.Errorf("too many arguments: %s", usage(cmd))
		}
		return nil
	}
}

func usage(cmd *cobra.Command) string {
	return strings.TrimSpace(strings.TrimSuffix(cmd.UseLine(), "[flags]"))
}

// choose lets the person pick a missing argument, or explains what is missing.
func (a *App) choose(cmd *cobra.Command, what, title string, options []prompt.Option) (string, error) {
	if a.Prompt != nil {
		return a.Prompt.Choose(cmd.Context(), title, options)
	}
	msg := fmt.Sprintf("%s is missing: %s", what, usage(cmd))
	if len(options) > 0 {
		values := make([]string, len(options))
		for i, o := range options {
			values[i] = o.Value
		}
		msg += "\navailable: " + strings.Join(values, ", ")
	}
	return "", errors.New(msg)
}

// ask lets the person type a missing value, or explains what is missing.
func (a *App) ask(cmd *cobra.Command, q prompt.Question) (string, error) {
	if a.Prompt != nil {
		return a.Prompt.Ask(cmd.Context(), q)
	}
	return "", fmt.Errorf("%s is missing: %s", strings.ToLower(q.Label), usage(cmd))
}

// pickDevice is the named device, or one picked from the devices that run jobs.
func (a *App) pickDevice(cmd *cobra.Command, c *client.Client, args []string, title string, detail func(api.Device) string) (d api.Device, picked bool, err error) {
	if len(args) > 0 {
		return api.Device{Name: args[0]}, false, nil
	}
	devices, err := c.Devices(cmd.Context())
	if err != nil {
		return d, false, err
	}
	devices = slices.DeleteFunc(devices, func(d api.Device) bool { return !hasRole(d.Roles, api.RoleAgent) })
	if len(devices) == 0 {
		return d, false, nothingError("no device runs jobs yet; see docs/setup.md")
	}
	options := make([]prompt.Option, len(devices))
	for i, d := range devices {
		options[i] = prompt.Option{Value: d.Name, Detail: detail(d)}
	}
	name, err := a.choose(cmd, "the device", title, options)
	if err != nil {
		return d, false, err
	}
	i := slices.IndexFunc(devices, func(d api.Device) bool { return d.Name == name })
	if i < 0 {
		return d, false, fmt.Errorf("no device %q", name)
	}
	return devices[i], true, nil
}

// pickMember is one of the other devices, also those that only send jobs, confirmed once more.
func (a *App) pickMember(cmd *cobra.Command, c *client.Client) (string, error) {
	devices, err := c.Devices(cmd.Context())
	if err != nil {
		return "", err
	}
	self, err := a.identity()
	if err != nil {
		return "", err
	}
	var options []prompt.Option
	for _, d := range devices {
		if d.Name == self.Name {
			continue
		}
		detail := "sends jobs"
		if hasRole(d.Roles, api.RoleAgent) {
			detail = deviceStatus(d)
		}
		options = append(options, prompt.Option{Value: d.Name, Detail: detail})
	}
	if len(options) == 0 {
		return "", nothingError("this is the only device")
	}
	name, err := a.choose(cmd, "the device", "Remove which device?", options)
	if err != nil {
		return "", err
	}
	yes, err := a.confirm(cmd.Context(), "Remove "+name+"? It needs a new invitation to come back.", "Remove it", "Leave it")
	if err == nil && !yes {
		err = prompt.ErrCanceled
	}
	return name, err
}

// pickJob is the job with the given ID, or one picked from the recent jobs; open leaves only
// those that still run or wait.
func (a *App) pickJob(cmd *cobra.Command, c *client.Client, args []string, title string, open bool) (j api.Job, picked bool, err error) {
	if len(args) > 0 {
		return api.Job{ID: args[0]}, false, nil
	}
	q := client.JobQuery{Limit: 20}
	if open {
		q = client.JobQuery{Limit: 100, States: []api.JobState{api.JobRunning, api.JobAssigned, api.JobQueued}}
	}
	jobs, err := c.Jobs(cmd.Context(), q)
	if err != nil {
		return j, false, err
	}
	if len(jobs) == 0 {
		if open {
			return j, false, nothingError("no job is running or waiting")
		}
		return j, false, nothingError("no jobs yet")
	}
	options := make([]prompt.Option, len(jobs))
	for i, j := range jobs {
		options[i] = prompt.Option{Value: j.ID, Label: j.Spec.Project + "/" + j.Spec.Label(), Detail: jobSummary(j)}
	}
	id, err := a.choose(cmd, "the job ID", title, options)
	if err != nil {
		return j, false, err
	}
	i := slices.IndexFunc(jobs, func(j api.Job) bool { return j.ID == id })
	if i < 0 {
		return j, false, fmt.Errorf("no job %q", id)
	}
	return jobs[i], true, nil
}

// jobSummary tells jobs of the same name apart: "running on pc, 2m10s ago, j-abc".
func jobSummary(j api.Job) string {
	s := string(j.State)
	if j.Device != "" {
		s += " on " + j.Device
	}
	return s + ", " + age(j.Created) + ", " + j.ID
}

// pickProjectJob is the named job, or one picked from .pcn.yml.
func (a *App) pickProjectJob(cmd *cobra.Command, args []string, title string) (name string, picked bool, err error) {
	if len(args) > 0 {
		return args[0], false, nil
	}
	p, err := loadProject(a.Dir)
	if err != nil {
		return "", false, err
	}
	var options []prompt.Option
	for _, n := range p.File.JobNames() {
		spec, err := p.File.Job(n)
		if err != nil {
			return "", false, err
		}
		detail := fmt.Sprintf("%s, %s toolbox, at most %s", spec.Kind, spec.Toolbox, shortLimit(spec.Timeout.D()))
		if spec.Shards > 1 {
			detail += fmt.Sprintf(", %d parts", spec.Shards)
		}
		options = append(options, prompt.Option{Value: n, Detail: detail})
	}
	name, err = a.choose(cmd, "the job", title, options)
	return name, err == nil, err
}

// shortLimit writes a limit without empty parts: "30m", "1h30m".
func shortLimit(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// group makes a command that only holds others open a menu of them, instead of printing help.
func (a *App) group(cmd *cobra.Command, title string) *cobra.Command {
	cmd.Args = func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 {
			hint := "see " + cmd.CommandPath() + " --help"
			if near := cmd.SuggestionsFor(args[0]); len(near) > 0 {
				hint = "did you mean " + cmd.CommandPath() + " " + strings.Join(near, " or ") + "?"
			}
			return fmt.Errorf("unknown command %q; %s", args[0], hint)
		}
		return nil
	}
	cmd.SuggestionsMinimumDistance = 2
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if a.Prompt == nil {
			return cmd.Help()
		}
		return a.menu(cmd, title)
	}
	return cmd
}

// menu shows the commands below cmd and runs the one picked, which asks for what it needs itself.
func (a *App) menu(cmd *cobra.Command, title string) error {
	var options []prompt.Option
	for _, sub := range cmd.Commands() {
		if sub.IsAvailableCommand() && sub.Name() != "completion" && sub.Name() != "help" {
			options = append(options, prompt.Option{Value: sub.Name(), Detail: sub.Short})
		}
	}
	name, err := a.Prompt.Choose(cmd.Context(), title, options)
	if err != nil {
		return err
	}
	path := append(strings.Fields(cmd.CommandPath())[1:], name)
	root := a.root()
	root.SetArgs(path)
	return root.ExecuteContext(cmd.Context())
}

// confirm asks before something that cannot be taken back; only a picked value needs it, since a
// typed one was meant.
func (a *App) confirm(ctx context.Context, title, yes, no string) (bool, error) {
	v, err := a.Prompt.Choose(ctx, title, []prompt.Option{{Value: "yes", Label: yes}, {Value: "no", Label: no}})
	return v == "yes", err
}

// wakeAction asks what to do about waking a picked device and returns the settings to change;
// empty settings wake it now.
func (a *App) wakeAction(cmd *cobra.Command, d api.Device) (w api.WakeSettings, err error) {
	setMAC := prompt.Option{Value: "mac", Label: "Set the network card", Detail: "the MAC address the wake signal goes to"}
	options := []prompt.Option{setMAC}
	if d.Wake != nil {
		auto := prompt.Option{Value: "auto-on", Label: "Wake it automatically", Detail: "when queued work finishes sooner there"}
		if d.Wake.Auto {
			auto = prompt.Option{Value: "auto-off", Label: "Stop waking it automatically", Detail: "then only by hand"}
		}
		options = []prompt.Option{
			{Value: "now", Label: "Wake it now", Detail: wakeStatus(d)}, auto,
			{Value: "idle", Label: "Change the idle time", Detail: "off after " + short(d.Wake.IdleOff.D()) + " without work"},
			setMAC,
			{Value: "off", Label: "Turn waking off", Detail: "forgets the network card"},
		}
	}
	what, err := a.Prompt.Choose(cmd.Context(), "What about "+d.Name+"?", options)
	if err != nil {
		return w, err
	}
	on, empty := what == "auto-on", ""
	switch what {
	case "auto-on", "auto-off":
		w.Auto = &on
	case "off":
		w.MAC = &empty
	case "idle":
		s, err := a.Prompt.Ask(cmd.Context(), prompt.Question{Label: "Idle time", Hint: "e.g. 20m or 1h", Check: func(s string) error {
			if d, err := time.ParseDuration(s); err != nil || d <= 0 {
				return errors.New("write it like 20m or 1h")
			}
			return nil
		}})
		if err != nil {
			return w, err
		}
		t, err := time.ParseDuration(s)
		if err != nil {
			return w, err
		}
		v := api.Duration(t)
		w.IdleOff = &v
	case "mac":
		mac, err := a.Prompt.Ask(cmd.Context(), prompt.Question{Label: "MAC address", Hint: "AA:BB:CC:DD:EE:FF", Check: func(s string) error {
			_, err := net.ParseMAC(s)
			return err
		}})
		if err != nil {
			return w, err
		}
		broadcast, err := a.Prompt.Ask(cmd.Context(), prompt.Question{Label: "Broadcast address", Hint: "e.g. 192.168.1.255", Default: "255.255.255.255"})
		if err != nil {
			return w, err
		}
		w.MAC, w.Broadcast = &mac, &broadcast
	}
	return w, nil
}

const other = "\x00other"

// pickOr offers known values and, last, to type another one.
func (a *App) pickOr(cmd *cobra.Command, what, title string, known []prompt.Option, q prompt.Question) (string, error) {
	if a.Prompt == nil {
		return a.choose(cmd, what, title, known)
	}
	if len(known) > 0 {
		v, err := a.Prompt.Choose(cmd.Context(), title, append(known, prompt.Option{Value: other, Label: "Another one"}))
		if err != nil || v != other {
			return v, err
		}
	}
	return a.Prompt.Ask(cmd.Context(), q)
}

// pickSecret fills in which project and which secret to set.
func (a *App) pickSecret(cmd *cobra.Command, args []string) (project, name string, err error) {
	p, _ := loadProject(a.Dir)
	if len(args) > 0 {
		project = args[0]
	} else {
		var known []prompt.Option
		if p != nil {
			known = append(known, prompt.Option{Value: p.Name, Detail: "this folder"})
		}
		if c, err := a.client(); err == nil && a.Prompt != nil {
			if jobs, err := c.Jobs(cmd.Context(), client.JobQuery{Limit: 200}); err == nil {
				for _, j := range jobs {
					if !slices.ContainsFunc(known, func(o prompt.Option) bool { return o.Value == j.Spec.Project }) {
						known = append(known, prompt.Option{Value: j.Spec.Project})
					}
				}
			}
		}
		if project, err = a.pickOr(cmd, "the project", "Secret for which project?", known, prompt.Question{Label: "Project", Check: validName}); err != nil {
			return "", "", err
		}
	}
	if len(args) > 1 {
		return project, args[1], nil
	}
	var known []prompt.Option
	if p != nil && p.Name == project {
		for _, n := range p.File.JobNames() {
			for _, s := range p.File.Jobs[n].Secrets {
				if !slices.ContainsFunc(known, func(o prompt.Option) bool { return o.Value == s }) {
					known = append(known, prompt.Option{Value: s, Detail: "used by " + n})
				}
			}
		}
	}
	name, err = a.pickOr(cmd, "the secret's name", "Which secret?", known, prompt.Question{Label: "Secret name", Hint: "e.g. NPM_TOKEN"})
	return project, name, err
}

func validName(s string) error {
	if !api.ValidName(s) {
		return errors.New("lowercase letters, digits, dots and dashes only")
	}
	return nil
}

// archiveName is how images/build.sh names an archive: node-2026.12.18.4-arm64.tar.zst.
var archiveName = regexp.MustCompile(`^([a-z0-9-]+?)-([0-9][A-Za-z0-9._]*)-(amd64|arm64)\.tar\.zst$`)

// pickToolbox asks for an archive and reads name, version and architecture from its file name
// where they are in it.
func (a *App) pickToolbox(cmd *cobra.Command, args []string) ([]string, error) {
	if len(args) == 4 {
		return args, nil
	}
	if a.Prompt == nil {
		return nil, fmt.Errorf("name, version, architecture and file are needed: %s\ne.g. pcn toolbox publish node 2026.12.17 amd64 images/dist/node-2026.12.17-amd64.tar.zst", usage(cmd))
	}
	var known []prompt.Option
	for _, pattern := range []string{"images/dist/*.tar.zst", "dist/*.tar.zst", "*.tar.zst"} {
		files, _ := filepath.Glob(filepath.Join(a.Dir, pattern))
		for _, f := range files {
			detail := ""
			if fi, err := os.Stat(f); err == nil {
				detail = api.Bytes(fi.Size()).Human() + ", " + age(fi.ModTime())
			}
			known = append(known, prompt.Option{Value: f, Label: filepath.Base(f), Detail: detail})
		}
	}
	file, err := a.pickOr(cmd, "the archive", "Which image archive?", known, prompt.Question{Label: "Archive", Hint: "path of a .tar.zst from images/build.sh", Check: func(s string) error {
		_, err := os.Stat(a.abs(s))
		return err
	}})
	if err != nil {
		return nil, err
	}
	file = a.abs(file)
	parts := make([]string, 3)
	if m := archiveName.FindStringSubmatch(filepath.Base(file)); m != nil {
		copy(parts, m[1:])
	}
	copy(parts, args)
	for i, q := range []prompt.Question{
		{Label: "Toolbox name", Hint: "e.g. node", Check: validName},
		{Label: "Version", Hint: "e.g. 2026.12.17"},
		{Label: "Architecture", Hint: "amd64 or arm64", Check: func(s string) error {
			if s != "amd64" && s != "arm64" {
				return errors.New("amd64 or arm64")
			}
			return nil
		}},
	} {
		if parts[i] != "" {
			continue
		}
		if parts[i], err = a.Prompt.Ask(cmd.Context(), q); err != nil {
			return nil, err
		}
	}
	yes, err := a.confirm(cmd.Context(), fmt.Sprintf("Make %s %s the current %s toolbox for %s?", parts[0], parts[1], parts[0], parts[2]), "Publish it", "Leave it")
	if err != nil {
		return nil, err
	}
	if !yes {
		return nil, prompt.ErrCanceled
	}
	return append(parts, file), nil
}

func (a *App) abs(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(a.Dir, path)
}
