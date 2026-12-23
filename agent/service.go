package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/deploy"
	"github.com/milhero/private-compute-network/internal/fsutil"
	"github.com/milhero/private-compute-network/internal/paths"
)

// serviceUser runs the agent on Linux.
const serviceUser = "pcn"

func serviceCmd() *cobra.Command {
	var pool string
	var dry bool
	cmd := &cobra.Command{Use: "service", Short: "Keep the agent running in the background"}
	install := &cobra.Command{
		Use:   "install",
		Short: "Set the agent up on this device and start it, also after a restart",
		Long: `Sets up what the agent needs: the service itself and the firewall rules that keep jobs off your network.
Safe to run again, for example after an update. On Linux run it with sudo; on a Mac and on Windows run it as
yourself, it asks where it needs more rights. On Windows the agent gets a WSL distribution of its own.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if goruntime.GOOS == "windows" {
				var opts []string
				if pool != "" {
					opts = []string{"--pool", pool}
				}
				return newWSL().install(cmd.Context(), dry, opts...)
			}
			exe, err := fsutil.Executable()
			if err != nil {
				return err
			}
			opts := []string{"--bin", filepath.Dir(exe)}
			if stays(exe) {
				opts = append(opts, "--in-place")
			}
			if pool != "" {
				opts = append(opts, "--pool", pool)
			}
			return script(cmd.Context(), "install", dry, opts...)
		},
	}
	install.Flags().StringVar(&pool, "pool", "", "address range for job networks, when 10.213.0.0/16 is in use already")
	uninstall := &cobra.Command{
		Use:   "uninstall",
		Short: "Stop the agent and take back what install set up; settings stay",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if goruntime.GOOS == "windows" {
				return newWSL().uninstall(cmd.Context(), dry)
			}
			return script(cmd.Context(), "uninstall", dry)
		},
	}
	for _, c := range []*cobra.Command{install, uninstall} {
		c.Flags().BoolVar(&dry, "dry-run", false, "only show what would be done")
		cmd.AddCommand(c)
	}
	if goruntime.GOOS == "windows" {
		// What install and uninstall do as administrator.
		cmd.AddCommand(&cobra.Command{Use: "task", Hidden: true, Args: cobra.ExactArgs(2), RunE: func(_ *cobra.Command, args []string) error { return task(args[0], args[1]) }})
	}
	return cmd
}

// stays tells whether a program is where a package manager keeps it, or the installer put it. From
// anywhere else, a download folder for example, it is copied.
func stays(exe string) bool {
	return slices.Contains([]string{"/usr/bin", "/usr/local/bin", "/opt/homebrew/bin"}, path.Dir(exe))
}

// script runs one of the scripts that come with the program.
func script(ctx context.Context, name string, dry bool, args ...string) error {
	system := map[string]string{"linux": "linux", "darwin": "macos"}[goruntime.GOOS]
	if dry {
		args = append(args, "--dry-run")
	} else if goruntime.GOOS == "linux" && os.Geteuid() != 0 {
		return errors.New("this needs root: sudo " + strings.Join(os.Args, " "))
	}
	files, err := fs.Sub(deploy.Files, system)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "pcn-service-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.CopyFS(dir, files); err != nil {
		return err
	}
	// Ctrl+C ends the script, which has the terminal too; this program goes on to clean up.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	c := exec.CommandContext(ctx, "bash", append([]string{filepath.Join(dir, name+"-agent.sh")}, args...)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		if e := (*exec.ExitError)(nil); errors.As(err, &e) {
			return errors.New(name + " stopped, see above")
		}
		return err
	}
	return nil
}

// asService makes sure that a command works with the agent's settings and not with those of whoever
// typed it: on Linux the service has a user of its own. For root it starts the program again as that
// user and does not return. On Windows the agent in WSL takes the command.
func asService(cmd *cobra.Command, _ []string) error {
	if goruntime.GOOS == "windows" {
		return newWSL().handOn(cmd.Context(), os.Args[1:])
	}
	if goruntime.GOOS != "linux" || !serviceInstalled() {
		return nil
	}
	if p, err := paths.ForOS(); err != nil || p.Config == paths.SystemConfig || os.Getenv("PCN_HOME") != "" || os.Getenv("PCN_CONFIG_DIR") != "" {
		return err
	}
	if os.Geteuid() != 0 {
		return errors.New("the agent has a user of its own here, so this needs sudo: sudo pcn-agent " + strings.Join(os.Args[1:], " "))
	}
	runuser, err := exec.LookPath("runuser")
	if err != nil {
		return err
	}
	// The user may not be able to read a copy in somebody's home folder.
	exe, err := exec.LookPath("pcn-agent")
	if err != nil {
		if exe, err = os.Executable(); err != nil {
			return err
		}
	}
	env := append(slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "HOME=") }), "HOME="+paths.SystemData)
	return syscall.Exec(runuser, append([]string{"runuser", "-u", serviceUser, "--", exe}, os.Args[1:]...), env)
}
