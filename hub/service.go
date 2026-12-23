package main

import (
	"context"
	_ "embed"
	"encoding/xml"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/internal/elevate"
	"github.com/milhero/private-compute-network/internal/fsutil"
	"github.com/milhero/private-compute-network/internal/lan"
	"github.com/milhero/private-compute-network/internal/paths"
	"github.com/milhero/private-compute-network/internal/pki"
)

// service is how the hub starts by itself on one system.
type service struct {
	// file is there while the service is installed. Windows has none.
	file string
	// content is what this program writes to file itself.
	content string
	// start and stop are the commands around that.
	start, stop [][]string
	env         []string
	logs        string
}

//go:embed service.ps1
var windowsTask string

const launchdLabel = "pcn.hub"

// launchd needs a moment between the end of a service and its next start.
const launchdStart = `for i in 1 2 3 4 5; do launchctl bootstrap "$1" "$2" && exit; sleep 1; done; exit 1`

func newService(goos, home, account, exe, config string) (service, error) {
	log := strings.TrimSuffix(config, ".yml") + ".log"
	switch goos {
	case "darwin":
		file, domain := filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist"), "gui/"+account
		return service{
			file: file, content: launchdPlist(exe, config, log),
			start: [][]string{{"sh", "-c", launchdStart, "sh", domain, file}},
			stop:  [][]string{{"launchctl", "bootout", domain + "/" + launchdLabel}},
			logs:  log,
		}, nil
	case "linux":
		return service{
			file: filepath.Join(home, ".config", "systemd", "user", "pcn-hub.service"), content: systemdUnit(exe, config),
			start: [][]string{{"systemctl", "--user", "daemon-reload"}, {"systemctl", "--user", "enable", "--now", "pcn-hub.service"}},
			stop:  [][]string{{"systemctl", "--user", "disable", "--now", "pcn-hub.service"}},
			logs:  "journalctl --user -u pcn-hub",
		}, nil
	case "windows":
		shell := func(do string) [][]string {
			return [][]string{{"powershell", "-NoProfile", "-NonInteractive", "-Command", windowsTask + "\n" + do}}
		}
		return service{
			start: shell("Install-Hub"), stop: shell("Uninstall-Hub"),
			env:  []string{"PCN_HUB=" + exe, `PCN_HUB_ARGS=--config "` + config + `" serve --log "` + log + `"`, "PCN_HUB_USER=" + account},
			logs: log,
		}, nil
	}
	return service{}, errors.New("not available on " + goos + "; start pcn-hub serve yourself")
}

func launchdPlist(exe, config, log string) string {
	esc := func(s string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + launchdLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + esc(exe) + `</string>
		<string>--config</string>
		<string>` + esc(config) + `</string>
		<string>serve</string>
		<string>--log</string>
		<string>` + esc(log) + `</string>
	</array>
	<key>Umask</key>
	<integer>63</integer>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>10</integer>
</dict>
</plist>
`
}

func systemdUnit(exe, config string) string {
	// In a unit % starts a specifier and $ a variable.
	esc := func(s string) string {
		return strings.NewReplacer("%", "%%", "$", "$$").Replace(strconv.Quote(s))
	}
	return `[Unit]
Description=pcn hub (queue, scheduler and certificate authority)

[Service]
ExecStart=` + esc(exe) + " --config " + esc(config) + ` serve
Restart=always
RestartSec=5
UMask=0077

[Install]
WantedBy=default.target
`
}

// checkFindable looks for the hub the way the other computers do and says what to do when it does not answer.
// macOS keeps the local network from a program until its user has allowed it, and tells the program nothing.
func checkFindable(ctx context.Context, name string, person bool) {
	answers := func() bool {
		ctx, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		found := false
		_ = lan.Lookup(ctx, name, func(netip.Addr) { found = true; stop() })
		return found
	}
	if answers() || answers() {
		return
	}
	if runtime.GOOS != "darwin" {
		fmt.Println("The hub does not answer to its name on this network. Your other computers need its address then: --hub https://ADDRESS:7443")
		return
	}
	fmt.Println("macOS asks whether pcn-hub may find devices on your local network. Allow it, or your other computers do not find the hub.")
	for start := time.Now(); person && time.Since(start) < 2*time.Minute && ctx.Err() == nil; {
		if answers() {
			fmt.Println("Your other computers can find the hub now.")
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	fmt.Println("The hub is not found yet. Look for pcn-hub in System Settings, Privacy & Security, Local Network. Until then the other computers need its address: --hub https://ADDRESS:7443")
}

func serviceCmd(configPath *string, person bool) *cobra.Command {
	var account string
	mine := func() (service, error) {
		if filepath.Dir(*configPath) == paths.SystemConfig {
			return service{}, errors.New("the hub in " + paths.SystemConfig + " belongs to the system service pcn-hub, see systemctl status pcn-hub")
		}
		if runtime.GOOS == "darwin" && os.Geteuid() == 0 {
			return service{}, errors.New("run this as yourself, without sudo; the hub runs in your account")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return service{}, err
		}
		exe, err := fsutil.Executable()
		if err != nil {
			return service{}, err
		}
		config, err := filepath.Abs(*configPath)
		if err != nil {
			return service{}, err
		}
		if account == "" {
			u, err := user.Current()
			if err != nil {
				return service{}, err
			}
			account = u.Username
			if runtime.GOOS == "darwin" {
				account = u.Uid
			}
		}
		return newService(runtime.GOOS, home, account, exe, config)
	}
	run := func(s service, cmds [][]string) error {
		for _, c := range cmds {
			cmd := exec.Command(c[0], c[1:]...)
			cmd.Env = append(os.Environ(), s.env...)
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("%s: %w: %s", c[0], err, strings.TrimSpace(string(out)))
			}
		}
		return nil
	}
	elevated := func(do string) error {
		config, err := filepath.Abs(*configPath)
		if err != nil {
			return err
		}
		return elevate.Run("--config", config, "service", do, "--user", account)
	}
	install := func(s service) error {
		if elevate.Needed() {
			fmt.Println("Windows asks whether pcn-hub may make changes: it starts with the computer, and your other computers may reach it.")
			return elevated("install")
		}
		_ = run(s, s.stop) // an earlier version may still run
		if s.content != "" {
			if err := os.MkdirAll(filepath.Dir(s.file), 0o755); err != nil {
				return err
			}
			if err := pki.WriteFileAtomic(s.file, []byte(s.content), 0o644); err != nil {
				return err
			}
		}
		return run(s, s.start)
	}
	uninstall := func(s service) error {
		if elevate.Needed() {
			fmt.Println("Windows asks whether pcn-hub may make changes: it no longer starts with the computer.")
			return elevated("uninstall")
		}
		if s.file != "" {
			if _, err := os.Stat(s.file); err != nil {
				return errors.New("the hub is not installed as a service")
			}
		}
		if err := run(s, s.stop); err != nil || s.content == "" {
			return err
		}
		return os.Remove(s.file)
	}
	when := "with the computer"
	if runtime.GOOS == "darwin" {
		when = "when you log in"
	}
	cmd := &cobra.Command{Use: "service", Short: "Start the hub " + when}
	cmd.PersistentFlags().StringVar(&account, "user", "", "the account the hub runs as")
	_ = cmd.PersistentFlags().MarkHidden("user")
	cmd.AddCommand(&cobra.Command{
		Use: "install", Short: "Start the hub now and " + when, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := mine()
			if err != nil {
				return err
			}
			c, err := loadConfig(*configPath)
			if err != nil {
				return fmt.Errorf("no hub here yet, run pcn-hub init first: %w", err)
			}
			if err := install(s); err != nil {
				return err
			}
			fmt.Printf("the hub runs now and starts %s\nlog: %s\n", when, s.logs)
			if runtime.GOOS == "linux" && exec.Command("loginctl", "enable-linger").Run() != nil {
				fmt.Println("It ends when you log out. To let it run on: sudo loginctl enable-linger $USER")
			}
			for _, n := range closedNetworks() {
				fmt.Printf("Windows treats the network %q as public, so your other computers cannot reach the hub there. If it is yours, make it a private one: Settings, Network & internet, the network's properties.\n", n)
			}
			if c.Discovery {
				ca, err := os.ReadFile(c.path(filepath.Join("ca", "ca.crt")))
				if err != nil {
					return err
				}
				fp, err := pki.Fingerprint(ca)
				if err != nil {
					return err
				}
				checkFindable(cmd.Context(), lan.HubName(fp), person)
			}
			return nil
		},
	}, &cobra.Command{
		Use: "uninstall", Short: "Stop the hub and do not start it again; its data stays", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := mine()
			if err != nil {
				return err
			}
			if err := uninstall(s); err != nil {
				return err
			}
			fmt.Println("stopped; the hub's data stays in", filepath.Dir(*configPath))
			return nil
		},
	})
	return cmd
}
