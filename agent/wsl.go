package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/agent/daemon"
	"github.com/milhero/private-compute-network/deploy"
	"github.com/milhero/private-compute-network/internal/elevate"
	"github.com/milhero/private-compute-network/internal/fsutil"
	"github.com/milhero/private-compute-network/internal/paths"
)

// On Windows the agent runs inside of WSL, in a distribution of its own. pcn-agent.exe sets that up and hands
// every other command on to the agent in there.
type wsl struct {
	exe string // wsl.exe
	out io.Writer
}

const (
	distribution = "pcn"
	insideBin    = "/usr/local/bin/"
)

// The first WSL that can install a distribution under a name of our choice.
var oldestWSL = []int{2, 4, 4}

func newWSL() wsl { return wsl{exe: "wsl.exe", out: os.Stdout} }

func (w wsl) command(ctx context.Context, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, w.exe, args...)
	c.Env = append(os.Environ(), "WSL_UTF8=1")
	c.Stdout, c.Stderr = w.out, os.Stderr
	return c
}

// inside is a command that runs in the distribution as root.
func (w wsl) inside(ctx context.Context, args ...string) *exec.Cmd {
	return w.command(ctx, append([]string{"--distribution", distribution, "--user", "root", "--cd", "/", "--exec"}, args...)...)
}

// handOn runs the command this program was started with in the distribution and ends with its exit code.
func (w wsl) handOn(ctx context.Context, args []string) error {
	if !w.exists(ctx) {
		return errors.New("the agent is not set up on this computer yet: pcn-agent service install")
	}
	c := w.inside(ctx, append([]string{insideBin + "pcn-agent"}, args...)...)
	c.Stdin = os.Stdin
	err := c.Run()
	if e := (*exec.ExitError)(nil); errors.As(err, &e) {
		os.Exit(e.ExitCode())
	}
	if err == nil {
		os.Exit(0)
	}
	return err
}

func (w wsl) exists(ctx context.Context) bool {
	c := w.command(ctx, "--list", "--quiet")
	c.Stdout, c.Stderr = nil, nil
	out, _ := c.Output()
	return slices.Contains(strings.Fields(string(out)), distribution)
}

// ready makes sure that WSL is there and new enough.
func (w wsl) ready(ctx context.Context) error {
	short, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	c := w.command(short, "--version")
	c.Stdout, c.Stderr = nil, nil
	out, err := c.Output()
	v := regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`).FindStringSubmatch(string(out))
	if err != nil || v == nil {
		fmt.Fprintln(w.out, "Jobs run in WSL, the Linux inside of Windows. It is missing here, so Windows installs it now.")
		c := w.command(ctx, "--install", "--no-distribution")
		c.Stdin = os.Stdin
		if err := c.Run(); err != nil {
			return errors.New("WSL could not be installed, see above; https://learn.microsoft.com/windows/wsl/install helps on")
		}
		return errors.New("restart Windows now, then run the same command again")
	}
	have := make([]int, 3)
	for i := range have {
		have[i], _ = strconv.Atoi(v[i+1])
	}
	if slices.Compare(have, oldestWSL) < 0 {
		return fmt.Errorf("WSL %s is too old for this, update it first: wsl --update", v[0])
	}
	return nil
}

func (w wsl) install(ctx context.Context, dry bool, opts ...string) error {
	exe, err := fsutil.Executable()
	if err != nil {
		return err
	}
	programs := filepath.Join(filepath.Dir(exe), "linux")
	for _, p := range []string{"pcn-agent", "pcn"} {
		if _, err := os.Stat(filepath.Join(programs, p)); err != nil {
			return fmt.Errorf("the agent's program for Linux is missing: %w", err)
		}
	}
	if dry {
		fmt.Fprintf(w.out, "would set up the WSL distribution %q with Docker, the agent from %s and a scheduled task that keeps it running\n", distribution, programs)
		return nil
	}
	if err := w.ready(ctx); err != nil {
		return err
	}
	if !w.exists(ctx) {
		fmt.Fprintf(w.out, "Jobs get a small Linux of their own, the WSL distribution %q.\n", distribution)
		if err := w.command(ctx, "--install", "Debian", "--name", distribution, "--no-launch").Run(); err != nil || !w.exists(ctx) {
			return errors.New("the distribution could not be installed, see above")
		}
	}
	if err := w.prepare(ctx); err != nil {
		return err
	}
	for _, p := range []string{"pcn-agent", "pcn"} {
		f, err := os.Open(filepath.Join(programs, p))
		if err != nil {
			return err
		}
		err = w.put(ctx, f, insideBin+p, "755")
		f.Close()
		if err != nil {
			return err
		}
	}
	if err := w.keepRunning(); err != nil {
		return err
	}
	if err := w.inside(ctx, append([]string{insideBin + "pcn-agent", "service", "install"}, opts...)...).Run(); err != nil {
		return errors.New("install stopped, see above")
	}
	return nil
}

// prepare runs distribution.sh in the distribution.
func (w wsl) prepare(ctx context.Context) error {
	p, err := paths.ForOS()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p.Config, 0o700); err != nil {
		return err
	}
	script, err := deploy.Files.ReadFile("windows/distribution.sh")
	if err != nil {
		return err
	}
	const file = "/usr/local/lib/pcn-distribution.sh"
	if err := w.put(ctx, bytes.NewReader(script), file, "755"); err != nil {
		return err
	}
	c := w.inside(ctx, "sh", file)
	// WSL translates the folder into its path in there.
	c.Env = append(c.Env, "PCN_WINDOWS_CONFIG="+p.Config, "WSLENV="+strings.TrimPrefix(os.Getenv("WSLENV")+":PCN_WINDOWS_CONFIG/up", ":"))
	if err := c.Run(); err != nil {
		return errors.New("the distribution could not be prepared, see above")
	}
	return nil
}

// put writes a file in the distribution. A program that runs keeps its old one.
func (w wsl) put(ctx context.Context, r io.Reader, path, mode string) error {
	c := w.inside(ctx, "sh", "-c", `cat > "$1.new" && chmod "$2" "$1.new" && mv -f "$1.new" "$1"`, "sh", path, mode)
	c.Stdin = r
	if err := c.Run(); err != nil {
		return fmt.Errorf("copying %s into the distribution: %w", filepath.Base(path), err)
	}
	return nil
}

func (w wsl) uninstall(ctx context.Context, dry bool) error {
	if dry {
		fmt.Fprintf(w.out, "would stop the agent and remove the scheduled task; the WSL distribution %q stays\n", distribution)
		return nil
	}
	if !w.exists(ctx) {
		return errors.New("the agent is not set up on this computer")
	}
	if err := w.inside(ctx, insideBin+"pcn-agent", "service", "uninstall").Run(); err != nil {
		return errors.New("uninstall stopped, see above")
	}
	if elevate.Needed() {
		fmt.Fprintln(w.out, "Windows asks whether pcn-agent may make changes: it no longer starts with the computer.")
	}
	if err := w.asAdministrator("uninstall"); err != nil {
		return err
	}
	_ = w.command(ctx, "--terminate", distribution).Run()
	if p, err := paths.ForOS(); err == nil {
		_ = os.Remove(filepath.Join(p.Config, daemon.LocalAPIFile))
	}
	fmt.Fprintf(w.out, "Its settings and caches stay in the WSL distribution. To delete them as well: wsl --unregister %s\n", distribution)
	return nil
}

// keepRunning sets up the task that starts the distribution with Windows, unless it is there.
func (w wsl) keepRunning() error {
	if powershell("", "if (-not (Get-ScheduledTask -TaskName $name -ErrorAction SilentlyContinue)) { exit 1 }; Start-ScheduledTask -TaskName $name") == nil {
		return nil
	}
	if elevate.Needed() {
		fmt.Fprintln(w.out, "Windows asks whether pcn-agent may make changes: it starts with the computer.")
	}
	return w.asAdministrator("install")
}

func (w wsl) asAdministrator(do string) error {
	u, err := user.Current()
	if err != nil {
		return err
	}
	if elevate.Needed() {
		return elevate.Run("service", "task", do, u.Username)
	}
	return task(do, u.Username)
}

// task installs or uninstalls the scheduled task for that account.
func task(do, account string) error {
	return powershell(account, map[string]string{"install": "Install-Agent", "uninstall": "Uninstall-Agent"}[do])
}

func powershell(account, do string) error {
	script, err := deploy.Files.ReadFile("windows/agent.ps1")
	if err != nil {
		return err
	}
	c := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", string(script)+"\n"+do)
	c.Env = append(os.Environ(), "PCN_USER="+account)
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("the scheduled task: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
