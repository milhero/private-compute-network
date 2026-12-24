package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"mvdan.cc/sh/v3/syntax"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/shellcmd"
	"github.com/milhero/private-compute-network/internal/snapshot"
)

// disableVar in front of a command makes it run on this machine.
const disableVar = "PCN_DISABLE"

const (
	// hookTimeout bounds the question to the hub; a command never waits longer for pcn.
	hookTimeout = 4 * time.Second
	// agentTimeout bounds the question to the agent on the same machine.
	agentTimeout = 500 * time.Millisecond
	// hookMaxWait is how long a device may be busy or booting before a job starts on it.
	hookMaxWait = 2 * time.Minute
	// hookMinRun is how long a run takes here before moving it is worth the detour.
	hookMinRun = time.Minute
	// hookSlower is how much later than on this machine a job may be done on a device that is up.
	hookSlower = 1.25
	// hintAfter is how long a run takes before a project without .pcn.yml is worth a hint, and
	// hintEvery how often one project gets it.
	hintAfter = 2 * time.Minute
	hintEvery = 7 * 24 * time.Hour
)

// hookInput is the part of a Claude Code hook event pcn reads.
type hookInput struct {
	Event      string `json:"hook_event_name"`
	Tool       string `json:"tool_name"`
	Dir        string `json:"cwd"`
	DurationMS int64  `json:"duration_ms"`
	Input      struct {
		Command string `json:"command"`
	} `json:"tool_input"`
}

type hookOutput struct {
	Specific hookSpecific `json:"hookSpecificOutput"`
}

type hookSpecific struct {
	Event    string `json:"hookEventName"`
	Decision string `json:"permissionDecision,omitempty"`
	Reason   string `json:"permissionDecisionReason,omitempty"`
	Context  string `json:"additionalContext,omitempty"`
}

func (a *App) mcpHookCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "hook",
		Short: "Answer Claude Code before and after a shell command (reads the hook event from stdin)",
		Long: `Claude Code runs this before and after every shell command once pcn mcp install has set it up.

Before a command: when it is one that a job in the project's .pcn.yml lists under replaces, and
another device can start that job soon and finish it about as fast, the command is held back and the
agent is told which job to run instead. Everything else runs untouched, also when the hub does not
answer. ` + disableVar + `=1 in front of a command runs it here.

After a command: a long test run or build in a project without .pcn.yml gets a hint, once a week.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			b, err := io.ReadAll(io.LimitReader(a.In, 8<<20))
			if err != nil {
				return nil
			}
			// Whatever goes wrong here must not get in the way of the command.
			var in hookInput
			if json.Unmarshal(b, &in) != nil || in.Tool != "Bash" || in.Input.Command == "" || os.Getenv(disableVar) != "" {
				return nil
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), hookTimeout)
			defer cancel()
			out := hookSpecific{Event: in.Event}
			switch in.Event {
			case "PreToolUse":
				if out.Reason = a.redirect(ctx, in, time.Now()); out.Reason != "" {
					out.Decision = "deny"
				}
			case "PostToolUse":
				out.Context = a.hint(in, time.Now())
			}
			if out.Reason == "" && out.Context == "" {
				return nil
			}
			return json.NewEncoder(a.Out).Encode(hookOutput{out})
		},
	}
}

// redirect returns what to tell the agent instead of running the command, or "" to let it run.
func (a *App) redirect(ctx context.Context, in hookInput, now time.Time) string {
	p, job, ok := a.replaced(in)
	if !ok {
		return ""
	}
	spec, err := p.File.Job(job)
	if err != nil {
		return ""
	}
	noWake := !wakeHours().contains(now)
	spec.AvoidTags, spec.NoWake, spec.WakeExtended = []string{api.TagVPS}, noWake, noWake
	self, ok := a.thisDevice(ctx)
	if !ok {
		return ""
	}
	c, err := a.client()
	if err != nil {
		return ""
	}
	// The snapshot is not packed for this: sending it takes seconds, the runs meant here minutes.
	est, err := c.Estimate(ctx, api.EstimateRequest{Spec: spec})
	if err != nil {
		return ""
	}
	best, here, ok := worthwhile(est, self, noWake && !a.anyExtended(ctx, c, now))
	if !ok {
		return ""
	}
	call, err := json.Marshal(map[string]any{"dir": p.Root, "job": job, "wait": true})
	if err != nil {
		return ""
	}
	shell := ""
	if root, err := syntax.Quote(p.Root, syntax.LangBash); err == nil {
		shell = fmt.Sprintf("\n  or in the shell: cd %s && pcn run %s --wait --offload", root, job)
	}
	return fmt.Sprintf(`pcn: held back, nothing in this command has run. It starts what the job %q in .pcn.yml stands for, and %s finishes that in about %s (this machine alone: about %s). Run the job instead, it tests the same working tree including uncommitted changes:

  pcn_run %s%s

Other steps of the command have to be started again without this one. Exit code 125 means pcn could not run it; then, or when the run needs something only this machine has, put %s=1 in front of the command to run it here.`,
		job, best.Device, short(best.Finish.D()), short(here), call, shell, disableVar)
}

// replaced finds the job that stands for a command in the script. Any variable the script sets for
// its programs may change what they test, so such a script is left alone.
func (a *App) replaced(in hookInput) (*project, string, bool) {
	s, err := shellcmd.Parse(in.Input.Command, in.Dir)
	if err != nil || len(s.Vars) > 0 {
		return nil, "", false
	}
	projects := map[string]*project{}
	for _, c := range s.Commands {
		c = c.Unwrap()
		if !testsOrBuilds(c.Args) {
			continue
		}
		p, seen := projects[c.Dir]
		if !seen {
			p, _ = loadProject(c.Dir)
			projects[c.Dir] = p
		}
		if p == nil {
			continue
		}
		dir := c.Dir
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			dir = real
		}
		for _, name := range p.File.JobNames() {
			for _, line := range p.File.Jobs[name].Replaces {
				r, err := shellcmd.One(line, p.Root)
				if err == nil && r.Dir == dir && slices.Equal(r.Args, c.Args) {
					return p, name, true
				}
			}
		}
	}
	return nil, "", false
}

// thisDevice names the device pcn runs on. The command line often has an identity of its own next to
// the agent's, so the agent is asked. "" is a server whose agent does not answer that yet: its
// command line may only submit, and the device is the one tagged vps. ok is false when it cannot be told.
func (a *App) thisDevice(ctx context.Context) (name string, ok bool) {
	id, err := a.identity()
	if err != nil {
		return "", false
	}
	if id.Role == "agent" {
		return id.Name, true
	}
	if name := a.askAgent(ctx); name != "" {
		return name, true
	}
	roles, err := id.Roles()
	return "", err == nil && runtime.GOOS == "linux" && !slices.Contains(roles, api.RoleClient)
}

// askAgent returns the name of the device whose agent runs on this machine, or "" when none answers.
func (a *App) askAgent(ctx context.Context) string {
	addr := a.AgentAddr
	if addr == "" {
		addr = a.agentConfig().LocalAPI
	}
	ctx, cancel := context.WithTimeout(ctx, agentTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/v1/local/name", nil)
	if err != nil {
		return ""
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var n api.LocalName
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&n) != nil {
		return ""
	}
	return n.Device
}

// knownRun reports whether earlier runs say how long the job takes on a device.
func knownRun(d api.DeviceEstimate) bool {
	return d.Run > 0 && d.BasisCode != nil && d.BasisCode.Code != api.ReasonCodeNoHistory
}

// runHere is how long a job takes on this machine, from an estimate that avoids the server; 0 when
// that is not known.
func runHere(est api.Estimate, self string) time.Duration {
	for _, d := range est.Devices {
		avoided := d.ReasonCode != nil && d.ReasonCode.Code == api.ReasonCodeAvoided
		if knownRun(d) && (d.Device == self || self == "" && avoided) {
			return d.Run.D()
		}
	}
	return 0
}

// worthwhile picks the device a job would go to and says how long the job takes on this machine.
// Without runs to go by on both sides there is nothing to compare, and the command stays here. A
// device that has to be woken must save enough to be worth it, by the hub's own rule.
func worthwhile(est api.Estimate, self string, noWake bool) (best api.DeviceEstimate, here time.Duration, ok bool) {
	here = runHere(est, self)
	if here < hookMinRun {
		return best, here, false
	}
	for _, d := range est.Devices {
		if !d.Eligible || d.Device == self || !knownRun(d) || d.Wait.D()+d.Wake.D() > hookMaxWait {
			continue
		}
		pays := float64(d.Cost()) <= hookSlower*float64(here)
		if d.Wake > 0 {
			pays = !noWake && api.WorthWaking(here-d.Cost(), d.Wake.D())
		}
		if pays && (!ok || d.Cost() < best.Cost()) {
			best, ok = d, true
		}
	}
	return best, here, ok
}

// startable says why a job a coding agent wants to start should stay on this machine: nothing can
// take it now, so it would sit in the queue until morning, or a device would be woken for too little.
// It returns nil when the hub does not answer; the run itself deals with that.
// Without wait a job may sit in the queue: the agent asked for just that.
func (a *App) startable(ctx context.Context, dir, job, device string, wait bool, now time.Time) error {
	p, err := loadProject(dir)
	if err != nil {
		return err
	}
	spec, err := p.File.Job(job)
	if err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, hookTimeout)
	defer cancel()
	est, err := c.Estimate(ctx, api.EstimateRequest{Spec: spec})
	if err != nil {
		return nil
	}
	var asleep *api.DeviceEstimate
	var why []string
	for i, d := range est.Devices {
		switch {
		case device != "" && d.Device != device:
		case !d.Eligible:
			why = append(why, d.Device+": "+d.Reason)
		case d.Wake == 0:
			return nil
		case asleep == nil:
			asleep = &est.Devices[i]
		}
	}
	const instead = "run the commands of the job on this machine instead"
	wakes := wakeHours().contains(now) || asleep != nil && a.extended(ctx, c, asleep.Device, now)
	switch {
	case !wait && (asleep == nil || !wakes):
		return nil
	case asleep == nil:
		return fmt.Errorf("no device can take %s now (%s); %s", job, strings.Join(why, ", "), instead)
	case !wakes:
		return fmt.Errorf("only %s could take %s, and it is asleep and not woken at this hour; %s", asleep.Device, job, instead)
	case device != "":
		return nil // asked for by name
	}
	self, ok := a.thisDevice(ctx)
	if !ok {
		return nil
	}
	spec.AvoidTags = []string{api.TagVPS}
	if est, err = c.Estimate(ctx, api.EstimateRequest{Spec: spec}); err != nil {
		return nil
	}
	if why := notWorthWaking(est, self); why != "" {
		return fmt.Errorf("%s; %s", why, instead)
	}
	return nil
}

// extended reports whether the owner lets a device compute for longer, which also allows waking it at this
// hour; see api.Extension.
func (a *App) extended(ctx context.Context, c *client.Client, device string, now time.Time) bool {
	devices, err := c.Devices(ctx)
	return err == nil && slices.ContainsFunc(devices, func(d api.Device) bool {
		return d.Extended(now) && (device == "" || d.Name == device)
	})
}

// anyExtended is extended for whichever device it may be.
func (a *App) anyExtended(ctx context.Context, c *client.Client, now time.Time) bool {
	return a.extended(ctx, c, "", now)
}

// notWorthWaking says why a job had better stay on this machine when the only devices that could
// take it are asleep: starting one must save enough by the hub's own rule. It returns "" when a
// device that is up can take the job, or when no earlier run says how long it takes here. est must
// come from a job that avoids the server.
func notWorthWaking(est api.Estimate, self string) string {
	var asleep *api.DeviceEstimate
	for i, d := range est.Devices {
		switch {
		case !d.Eligible:
		case d.Wake == 0:
			return ""
		case asleep == nil || d.Cost() < asleep.Cost():
			asleep = &est.Devices[i]
		}
	}
	here := runHere(est, self)
	if asleep == nil || here == 0 || api.WorthWaking(here-asleep.Cost(), asleep.Wake.D()) {
		return ""
	}
	return fmt.Sprintf("waking %s for this job does not pay off: about %s there with the boot, %s here", asleep.Device, short(asleep.Cost()), short(here))
}

// testsOrBuilds says whether a command looks like a test run or a build. It keeps the hook from
// asking git about every ls; what is held back is decided by the project file.
func testsOrBuilds(args []string) bool {
	switch strings.TrimPrefix(filepath.Base(args[0]), "./") {
	case "vitest", "jest", "playwright", "pytest", "tox", "gradle", "gradlew", "mvn", "mvnw", "vite":
		return true
	case "npm", "pnpm", "yarn", "go", "cargo", "make", "bun", "uv", "python", "python3":
		return slices.ContainsFunc(args[1:], func(s string) bool {
			return s == "test" || s == "build" || s == "pytest" || s == "vitest" || s == "playwright" ||
				strings.HasPrefix(s, "test:") || strings.HasPrefix(s, "build:")
		})
	}
	return false
}

// hint returns a note for a long test run or build in a project that has no .pcn.yml.
func (a *App) hint(in hookInput, now time.Time) string {
	took := time.Duration(in.DurationMS) * time.Millisecond
	if took < hintAfter {
		return ""
	}
	s, err := shellcmd.Parse(in.Input.Command, in.Dir)
	if err != nil {
		return ""
	}
	for _, c := range s.Commands {
		if c = c.Unwrap(); !testsOrBuilds(c.Args) {
			continue
		}
		root, err := snapshot.Root(c.Dir)
		if err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, api.ProjectFileName)); err == nil {
			continue
		}
		if !a.hintDue(root, now) {
			return ""
		}
		return fmt.Sprintf("pcn: that took %s on this machine, and %s has no %s, so it cannot run anywhere else. "+
			"If such runs come up again here, suggest to the user to add one: pcn init writes it, the instructions of the pcn server show the format, and replaces makes later sessions use it on their own.",
			short(took), root, api.ProjectFileName)
	}
	return ""
}

// hintDue reports whether a project may get its hint, and remembers that it did.
func (a *App) hintDue(root string, now time.Time) bool {
	sum := sha256.Sum256([]byte(root))
	path := filepath.Join(a.Paths.Data, "hints", hex.EncodeToString(sum[:8]))
	if fi, err := os.Stat(path); err == nil && now.Sub(fi.ModTime()) < hintEvery {
		return false
	}
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil || os.WriteFile(path, []byte(root+"\n"), 0o600) != nil {
		return false // without a memory it would come every time
	}
	return os.Chtimes(path, now, now) == nil
}

// hours is a time of day range in local time, from the hour From up to the hour To.
type hours struct{ From, To int }

func (h hours) contains(t time.Time) bool {
	n := t.Hour()
	if h.From <= h.To {
		return n >= h.From && n < h.To
	}
	return n >= h.From || n < h.To
}

// wakeHours is when work a coding agent starts may wake a sleeping device: 8 to 22 o'clock, or
// PCN_WAKE_HOURS, such as "7-23" ("0-24" always, "0-0" never).
func wakeHours() hours {
	from, to, ok := strings.Cut(os.Getenv("PCN_WAKE_HOURS"), "-")
	f, err1 := strconv.Atoi(from)
	t, err2 := strconv.Atoi(to)
	if !ok || err1 != nil || err2 != nil || f < 0 || t < 0 || f > 24 || t > 24 {
		return hours{8, 22}
	}
	return hours{f, t}
}
