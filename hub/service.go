package main

import (
	_ "embed"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/internal/fsutil"
	"github.com/milhero/private-compute-network/internal/paths"
	"github.com/milhero/private-compute-network/internal/pki"
)

// service is how the hub starts by itself on one system.
type service struct {
	// file describes the service; Windows has none.
	file    string
	content string
	// start and stop are the commands around writing and removing file.
	start, stop [][]string
	env         []string
	logs        string
}

//go:embed service.ps1
var windowsTask string

const launchdLabel = "pcn.hub"

func newService(goos, home, account, exe, config string) (service, error) {
	switch goos {
	case "darwin":
		file := filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist")
		log := filepath.Join(home, "Library", "Logs", "pcn-hub.log")
		return service{
			file: file, content: launchdPlist(exe, config, log),
			start: [][]string{{"launchctl", "bootstrap", "gui/" + account, file}},
			stop:  [][]string{{"launchctl", "bootout", "gui/" + account + "/" + launchdLabel}},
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
		log := strings.TrimSuffix(config, ".yml") + ".log"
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
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>10</integer>
	<key>StandardErrorPath</key>
	<string>` + esc(log) + `</string>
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

func serviceCmd(configPath *string) *cobra.Command {
	var account string
	mine := func() (service, error) {
		if filepath.Dir(*configPath) == paths.SystemConfig {
			return service{}, errors.New("the hub in " + paths.SystemConfig + " belongs to the system service pcn-hub, see systemctl status pcn-hub")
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
			if account, err = accountName(); err != nil {
				return service{}, err
			}
		}
		return newService(runtime.GOOS, home, account, exe, config)
	}
	run := func(s service, cmds [][]string) error {
		for _, c := range cmds {
			cmd := exec.Command(c[0], c[1:]...)
			cmd.Env = append(os.Environ(), s.env...)
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("%s: %w: %s", strings.Join(c[:min(3, len(c))], " "), err, strings.TrimSpace(string(out)))
			}
		}
		return nil
	}
	elevated := func(do string) error {
		config, err := filepath.Abs(*configPath)
		if err != nil {
			return err
		}
		return asAdministrator("--config", config, "service", do, "--user", account)
	}
	install := func(s service) error {
		if needsAdministrator() {
			fmt.Println("Windows asks whether pcn-hub may make changes: it starts with the computer, and your other computers may reach it.")
			return elevated("install")
		}
		_ = run(s, s.stop) // an earlier version may still run
		if s.file != "" {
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
		if needsAdministrator() {
			fmt.Println("Windows asks whether pcn-hub may make changes: it no longer starts with the computer.")
			return elevated("uninstall")
		}
		if s.file == "" {
			return run(s, s.stop)
		}
		if _, err := os.Stat(s.file); err != nil {
			return errors.New("the hub is not installed as a service")
		}
		if err := run(s, s.stop); err != nil {
			return err
		}
		return os.Remove(s.file)
	}
	when := "at every login"
	if runtime.GOOS == "windows" {
		when = "with the computer"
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
			if _, err := loadConfig(*configPath); err != nil {
				return fmt.Errorf("no hub here yet, run pcn-hub init first: %w", err)
			}
			if err := install(s); err != nil {
				return err
			}
			fmt.Printf("the hub runs now and starts %s\nlog: %s\n", when, s.logs)
			for _, n := range closedNetworks() {
				fmt.Printf("Windows treats the network %q as public, so your other computers cannot reach the hub there. If it is yours, make it a private one: Settings, Network & internet, the network's properties.\n", n)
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
