// Command pcn-hub is the central queue, scheduler and certificate authority of a pcn network.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/blobs"
	"github.com/milhero/private-compute-network/hub/sched"
	"github.com/milhero/private-compute-network/hub/server"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/hub/surface"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/prompt"
	"github.com/milhero/private-compute-network/internal/version"
)

// Config is hub.yml.
type Config struct {
	Listen    string    `yaml:"listen"`
	DataDir   string    `yaml:"data_dir"`
	Hosts     []string  `yaml:"hosts"`
	BlobQuota api.Bytes `yaml:"blob_quota"`
	// MinDiskFree is the free space uploads must leave on the hub's disk.
	MinDiskFree       api.Bytes      `yaml:"min_disk_free"`
	SnapshotRetention api.Duration   `yaml:"snapshot_retention"`
	ResultRetention   api.Duration   `yaml:"result_retention"`
	LogRetention      api.Duration   `yaml:"log_retention"`
	Surface           surface.Config `yaml:"surface"`
	Stats             StatsConfig    `yaml:"stats"`
	// BusyPercent is the CPU load of other programs from which a device takes no new jobs; 0 is off.
	BusyPercent float64 `yaml:"busy_percent"`

	dir string
}

// StatsConfig sets how the statistics count saved time.
type StatsConfig struct {
	// BaselineTag marks the devices other devices save time against.
	BaselineTag string `yaml:"baseline_tag"`
}

func defaults() Config {
	return Config{
		Listen:            ":7443",
		DataDir:           "/var/lib/pcn",
		BlobQuota:         40 * api.GiB,
		MinDiskFree:       2 * api.GiB,
		SnapshotRetention: api.Duration(time.Hour),
		ResultRetention:   api.Duration(7 * 24 * time.Hour),
		LogRetention:      api.Duration(30 * 24 * time.Hour),
		Stats:             StatsConfig{BaselineTag: sched.DefaultBaselineTag},
		BusyPercent:       store.DefaultBusyPercent,
	}
}

func loadConfig(path string) (Config, error) {
	c := defaults()
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	c.Surface.Defaults()
	if err := c.Surface.Validate(); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if c.Stats.BaselineTag == "" {
		return c, fmt.Errorf("%s: stats.baseline_tag must name a device tag", path)
	}
	if c.BusyPercent < 0 || c.BusyPercent > 100 {
		return c, fmt.Errorf("%s: busy_percent must be from 0 to 100", path)
	}
	c.dir = filepath.Dir(path)
	return c, nil
}

func (c Config) path(name string) string { return filepath.Join(c.dir, name) }

func openStore(c Config) (*store.Store, error) {
	key, err := store.LoadOrCreateMasterKey(c.path("master.key"))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(c.DataDir, 0o750); err != nil {
		return nil, err
	}
	s, err := store.Open(filepath.Join(c.DataDir, "hub.db"), key)
	if err != nil {
		return nil, err
	}
	s.BusyPercent = c.BusyPercent
	return s, nil
}

func main() {
	ask := prompt.Terminal(os.Stdin, os.Stderr)
	var configPath string
	root := &cobra.Command{Use: "pcn-hub", Short: "Queue, scheduler and certificate authority of a pcn network", SilenceUsage: true, SilenceErrors: true, Version: version.Version}
	root.PersistentFlags().StringVar(&configPath, "config", "/etc/pcn/hub.yml", "config file")

	var initHosts []string
	var initData, initListen string
	initQuota := 40 * api.GiB
	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Create CA, server certificate, master key and config",
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := filepath.Dir(configPath)
			if _, err := os.Stat(filepath.Join(dir, "ca", "ca.key")); err == nil {
				return errors.New("a CA already exists in " + dir + "; refusing to overwrite it")
			}
			if len(initHosts) == 0 && ask != nil {
				s, err := ask.Ask(cmd.Context(), prompt.Question{Label: "Host names and addresses", Hint: "how devices reach the hub, comma separated, e.g. 10.86.0.1,hub.home"})
				if err != nil {
					return err
				}
				initHosts = strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
			}
			if len(initHosts) == 0 {
				return errors.New("--hosts is required (names and addresses clients use to reach the hub)")
			}
			ca, err := pki.NewCA("pcn CA", pki.CAValidity)
			if err != nil {
				return err
			}
			if err := ca.Save(filepath.Join(dir, "ca")); err != nil {
				return err
			}
			c := defaults()
			c.Hosts, c.DataDir, c.Listen, c.dir = initHosts, initData, initListen, dir
			if err := writeServerCert(c, ca); err != nil {
				return err
			}
			if _, err := store.LoadOrCreateMasterKey(c.path("master.key")); err != nil {
				return err
			}
			b, _ := yaml.Marshal(map[string]any{"listen": c.Listen, "data_dir": c.DataDir, "hosts": c.Hosts, "blob_quota": initQuota.String(),
				"snapshot_retention": "1h", "result_retention": "168h", "log_retention": "720h"})
			if err := pki.WriteFileAtomic(configPath, b, 0o640); err != nil {
				return err
			}
			fmt.Println("created", configPath, "and CA in", filepath.Join(dir, "ca"))
			return nil
		},
	}
	initCmd.Flags().StringSliceVar(&initHosts, "hosts", nil, "host names and IP addresses for the server certificate")
	initCmd.Flags().StringVar(&initData, "data-dir", "/var/lib/pcn", "data directory")
	initCmd.Flags().StringVar(&initListen, "listen", ":7443", "address and port the hub listens on")
	initCmd.Flags().Var(&initQuota, "blob-quota", "space for snapshots, toolboxes and results")

	serveCmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the hub",
		RunE: func(cmd *cobra.Command, args []string) error {
			return serve(configPath)
		},
	}

	var codeName, codeRoles string
	var codeProjects, codeTags []string
	var codeTTL time.Duration
	codeCmd := &cobra.Command{
		Use:   "code",
		Short: "Create a one-time join code for a device",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := loadConfig(configPath)
			if err != nil {
				return err
			}
			req := codeRequest{Name: codeName, Roles: codeRoles, Projects: codeProjects, Tags: codeTags}
			if err := req.complete(cmd, ask); err != nil {
				return err
			}
			codeName, codeRoles, codeProjects, codeTags = req.Name, req.Roles, req.Projects, req.Tags
			if !server.ValidDeviceName(codeName) {
				return errors.New("--name must be lowercase letters, digits and dashes")
			}
			roles, err := parseRoles(codeRoles, codeProjects)
			if err != nil {
				return err
			}
			for _, p := range append(append([]string{}, codeProjects...), codeTags...) {
				if !api.ValidName(p) {
					return fmt.Errorf("invalid project or tag %q", p)
				}
			}
			st, err := openStore(c)
			if err != nil {
				return err
			}
			defer st.Close()
			code, err := st.CreateCode(codeName, store.Grant{Roles: roles, Projects: codeProjects, Tags: codeTags}, codeTTL)
			if err != nil {
				return err
			}
			_ = st.Audit("hub-admin", "code", codeName, codeRoles+" projects "+strings.Join(codeProjects, ",")+" tags "+strings.Join(codeTags, ","))
			caPEM, err := os.ReadFile(filepath.Join(c.path("ca"), "ca.crt"))
			if err != nil {
				return err
			}
			fp, err := pki.Fingerprint(caPEM)
			if err != nil {
				return err
			}
			host := "<hub address>"
			if len(c.Hosts) > 0 {
				host = c.Hosts[0]
			}
			_, port, _ := net.SplitHostPort(c.Listen)
			hubURL := "https://" + net.JoinHostPort(host, port)
			tool := "pcn-agent"
			if !slices.Contains(roles, api.RoleAgent) {
				tool = "pcn"
			}
			fmt.Printf("code:  %s\nca:    %s\nvalid: %s, once, for device %q with roles %s\n\nOn the device:\n  %s enroll --hub %s --name %s --code %s --ca %s\n",
				code, fp, codeTTL, codeName, codeRoles, tool, hubURL, codeName, code, fp)
			return nil
		},
	}
	codeCmd.Flags().StringVar(&codeName, "name", "", "device name")
	codeCmd.Flags().StringVar(&codeRoles, "roles", "agent", "comma separated roles: agent, client, observer, operator, submit (a computer with the desktop app: agent,operator)")
	codeCmd.Flags().StringSliceVar(&codeProjects, "projects", nil, "limit the device to these projects: it submits and runs only their jobs and gets only their secrets")
	codeCmd.Flags().StringSliceVar(&codeTags, "tags", nil, "tags the hub sets for the device; it cannot drop them (e.g. vps)")
	codeCmd.Flags().DurationVar(&codeTTL, "ttl", 15*time.Minute, "validity")

	revokeCmd := &cobra.Command{
		Use:   "revoke <device>",
		Short: "Revoke a device and all its certificates",
		Args:  upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := loadConfig(configPath)
			if err != nil {
				return err
			}
			st, err := openStore(c)
			if err != nil {
				return err
			}
			defer st.Close()
			devs, err := st.Devices()
			if err != nil {
				return err
			}
			name, err := pickEnrolled(cmd, ask, args, devs, "Revoke which device?")
			if err != nil {
				return err
			}
			if len(args) == 0 {
				v, err := ask.Choose(cmd.Context(), "Revoke "+name+"? It has to enroll again to come back.", []prompt.Option{{Value: "yes", Label: "Revoke it"}, {Value: "no", Label: "Leave it"}})
				if err != nil {
					return err
				}
				if v != "yes" {
					return prompt.ErrCanceled
				}
			}
			if err := st.Revoke(name); err != nil {
				return err
			}
			_ = st.Audit("hub-admin", "revoke", name, "")
			fmt.Println("revoked", name)
			return nil
		},
	}

	devicesCmd := &cobra.Command{
		Use:   "devices",
		Short: "List registered devices",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := loadConfig(configPath)
			if err != nil {
				return err
			}
			st, err := openStore(c)
			if err != nil {
				return err
			}
			defer st.Close()
			devs, err := st.Devices()
			if err != nil {
				return err
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tROLES\tONLINE\tLAST SEEN")
			for _, d := range devs {
				fmt.Fprintf(tw, "%s\t%v\t%v\t%s\n", d.Name, d.Roles, d.Online, d.LastSeen.Format(time.RFC3339))
			}
			return tw.Flush()
		},
	}

	grantCmd := &cobra.Command{
		Use:   "grant <device> <role>",
		Short: "Give an enrolled device another role; it arrives with the device's next renewal",
		Args:  upTo(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := loadConfig(configPath)
			if err != nil {
				return err
			}
			st, err := openStore(c)
			if err != nil {
				return err
			}
			defer st.Close()
			devs, err := st.Devices()
			if err != nil {
				return err
			}
			name, err := pickEnrolled(cmd, ask, args, devs, "Give which device another role?")
			if err != nil {
				return err
			}
			have, err := st.DeviceRoles(name)
			if errors.Is(err, store.ErrNotFound) {
				return fmt.Errorf("no enrolled device %q", name)
			}
			if err != nil {
				return err
			}
			role, err := pickRole(cmd, ask, args, have)
			if err != nil {
				return err
			}
			d, err := st.Device(name)
			if err != nil {
				return err
			}
			if _, err := parseRoles(joinRoles(append(have, role)), d.Projects); err != nil {
				return err
			}
			if err := st.GrantRole(name, role); err != nil {
				return err
			}
			_ = st.Audit("hub-admin", "grant", name, string(role))
			fmt.Println(grantMessage(role, d))
			return nil
		},
	}

	root.AddCommand(initCmd, serveCmd, codeCmd, grantCmd, revokeCmd, devicesCmd)
	root.RunE = func(cmd *cobra.Command, args []string) error {
		if ask == nil {
			return cmd.Help()
		}
		name, err := hubMenu(root, ask)
		if err != nil {
			return err
		}
		sub, _, err := root.Find([]string{name})
		if err != nil {
			return err
		}
		sub.SetContext(cmd.Context())
		return sub.RunE(sub, nil)
	}
	if err := root.ExecuteContext(context.Background()); err != nil {
		if errors.Is(err, prompt.ErrCanceled) {
			os.Exit(130)
		}
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func writeServerCert(c Config, ca *pki.CA) error {
	certPEM, keyPEM, err := ca.IssueServer(c.Hosts, pki.ServerValidity)
	if err != nil {
		return err
	}
	if err := pki.WriteFileAtomic(c.path("server.key"), keyPEM, 0o600); err != nil {
		return err
	}
	return pki.WriteFileAtomic(c.path("server.crt"), certPEM, 0o644)
}

func serve(configPath string) error {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	c, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	ca, err := pki.LoadCA(c.path("ca"))
	if err != nil {
		return fmt.Errorf("load CA (run pcn-hub init first): %w", err)
	}
	// Renew the server certificate well before it expires, e.g. after host names changed in hub.yml.
	if cert, err := os.ReadFile(c.path("server.crt")); err != nil || needsServerRenewal(cert, c.Hosts) {
		if err := writeServerCert(c, ca); err != nil {
			return err
		}
		log.Info("server certificate renewed")
	}
	certPEM, _ := os.ReadFile(c.path("server.crt"))
	keyPEM, _ := os.ReadFile(c.path("server.key"))
	tlsCfg, err := pki.ServerTLS(certPEM, keyPEM, ca.CertPEM)
	if err != nil {
		return err
	}
	st, err := openStore(c)
	if err != nil {
		return err
	}
	defer st.Close()
	bl, err := blobs.New(filepath.Join(c.DataDir, "blobs"), int64(c.BlobQuota))
	if err != nil {
		return err
	}
	bl.MinFree = int64(c.MinDiskFree)
	srv := server.New(st, bl, ca, log)
	srv.Sched.BaselineTag = c.Stats.BaselineTag

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go srv.Sched.Run(ctx)
	go srv.Maintain(ctx, c.SnapshotRetention.D(), c.ResultRetention.D(), c.LogRetention.D())
	srv.Surface.Cfg = c.Surface
	go srv.Surface.Run(ctx)

	hs := &http.Server{Addr: c.Listen, Handler: srv.Handler(), TLSConfig: tlsCfg, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServeTLS("", "") }()
	log.Info("pcn-hub listening", "addr", c.Listen, "version", version.Version)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	hs.RegisterOnShutdown(srv.Stop)
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := hs.Shutdown(shutdown); err != nil {
		// A stop was asked for; connections that are still busy are cut instead of failing the stop.
		log.Warn("closing connections that did not finish in time", "err", err)
		return hs.Close()
	}
	return nil
}

// needsServerRenewal is true when the certificate expires within 90 days or its names differ from hub.yml.
func needsServerRenewal(certPEM []byte, hosts []string) bool {
	cert, err := pki.ParseCert(certPEM)
	if err != nil || time.Until(cert.NotAfter) < 90*24*time.Hour {
		return true
	}
	have := map[string]bool{}
	for _, n := range cert.DNSNames {
		have[n] = true
	}
	for _, ip := range cert.IPAddresses {
		have[ip.String()] = true
	}
	if len(have) != len(hosts) {
		return true
	}
	for _, h := range hosts {
		if !have[h] {
			return true
		}
	}
	return false
}

// parseRoles checks a comma separated role list for a device limited to projects (none: not
// limited).
func parseRoles(list string, projects []string) ([]api.Role, error) {
	var roles []api.Role
	for _, r := range strings.Split(list, ",") {
		switch api.Role(r) {
		case api.RoleAgent, api.RoleClient, api.RoleObserver, api.RoleOperator, api.RoleSubmit:
			roles = append(roles, api.Role(r))
		default:
			return nil, fmt.Errorf("unknown role %q", r)
		}
	}
	if slices.Contains(roles, api.RoleSubmit) && len(projects) == 0 {
		return nil, errors.New("the submit role needs --projects")
	}
	if slices.Contains(roles, api.RoleClient) && len(projects) > 0 {
		return nil, errors.New("--projects limits a device, but the client role may do everything; use submit")
	}
	if slices.Contains(roles, api.RoleOperator) && len(projects) > 0 {
		return nil, errors.New("--projects limits a device, but the operator role sees every job")
	}
	return roles, nil
}

func joinRoles(roles []api.Role) string {
	s := make([]string, len(roles))
	for i, r := range roles {
		s[i] = string(r)
	}
	return strings.Join(s, ",")
}

// grantMessage says when a granted role takes effect: an agent renews at once when its heartbeat
// asks, other devices only at their next renewal.
func grantMessage(role api.Role, d api.Device) string {
	if slices.Contains(d.Roles, api.RoleAgent) {
		return fmt.Sprintf("granted %s to %s; its agent renews its certificate within a minute", role, d.Name)
	}
	return fmt.Sprintf("granted %s to %s; the device gets it with its next certificate renewal", role, d.Name)
}
