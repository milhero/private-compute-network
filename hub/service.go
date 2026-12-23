package main

import (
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

// service is how the hub starts with the user's session on one system.
type service struct {
	file    string
	content string
	// start and stop are the commands around writing and removing file.
	start, stop [][]string
	logs        string
}

const launchdLabel = "pcn.hub"

func newService(goos, home, uid, exe, config string) (service, error) {
	switch goos {
	case "darwin":
		file := filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist")
		log := filepath.Join(home, "Library", "Logs", "pcn-hub.log")
		return service{
			file: file, content: launchdPlist(exe, config, log),
			start: [][]string{{"launchctl", "bootstrap", "gui/" + uid, file}},
			stop:  [][]string{{"launchctl", "bootout", "gui/" + uid + "/" + launchdLabel}},
			logs:  log,
		}, nil
	case "linux":
		return service{
			file: filepath.Join(home, ".config", "systemd", "user", "pcn-hub.service"), content: systemdUnit(exe, config),
			start: [][]string{{"systemctl", "--user", "daemon-reload"}, {"systemctl", "--user", "enable", "--now", "pcn-hub.service"}},
			stop:  [][]string{{"systemctl", "--user", "disable", "--now", "pcn-hub.service"}},
			logs:  "journalctl --user -u pcn-hub",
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
		return newService(runtime.GOOS, home, strconv.Itoa(os.Getuid()), exe, config)
	}
	run := func(cmds [][]string) error {
		for _, c := range cmds {
			if out, err := exec.Command(c[0], c[1:]...).CombinedOutput(); err != nil {
				return fmt.Errorf("%s: %w: %s", strings.Join(c, " "), err, strings.TrimSpace(string(out)))
			}
		}
		return nil
	}
	cmd := &cobra.Command{Use: "service", Short: "Start the hub whenever you are logged in"}
	cmd.AddCommand(&cobra.Command{
		Use: "install", Short: "Start the hub now and at every login", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := mine()
			if err != nil {
				return err
			}
			if _, err := loadConfig(*configPath); err != nil {
				return fmt.Errorf("no hub here yet, run pcn-hub init first: %w", err)
			}
			_ = run(s.stop) // an earlier version may still run
			if err := os.MkdirAll(filepath.Dir(s.file), 0o755); err != nil {
				return err
			}
			if err := pki.WriteFileAtomic(s.file, []byte(s.content), 0o644); err != nil {
				return err
			}
			if err := run(s.start); err != nil {
				return err
			}
			fmt.Printf("the hub runs now and starts at every login\nlog: %s\n", s.logs)
			return nil
		},
	}, &cobra.Command{
		Use: "uninstall", Short: "Stop the hub and do not start it again; its data stays", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := mine()
			if err != nil {
				return err
			}
			if _, err := os.Stat(s.file); err != nil {
				return errors.New("the hub is not installed as a service")
			}
			if err := run(s.stop); err != nil {
				return err
			}
			if err := os.Remove(s.file); err != nil {
				return err
			}
			fmt.Println("stopped; the hub's data stays in", filepath.Dir(*configPath))
			return nil
		},
	})
	return cmd
}
