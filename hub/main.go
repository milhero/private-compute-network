// Command pcn-hub is the central queue, scheduler and certificate authority of a pcn network.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
	_ "time/tzdata" // Windows and small containers have no time zone database

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/hub/blobs"
	"github.com/milhero/private-compute-network/hub/sched"
	"github.com/milhero/private-compute-network/hub/server"
	"github.com/milhero/private-compute-network/hub/store"
	"github.com/milhero/private-compute-network/hub/surface"
	"github.com/milhero/private-compute-network/internal/paths"
	"github.com/milhero/private-compute-network/internal/pki"
	"github.com/milhero/private-compute-network/internal/prompt"
	"github.com/milhero/private-compute-network/internal/version"
)

// Config is hub.yml.
type Config struct {
	Listen  string `yaml:"listen"`
	DataDir string `yaml:"data_dir"`
	// Hosts are the fixed names and addresses of the hub.
	Hosts []string `yaml:"hosts"`
	// Discovery lets devices on the local network find the hub by a name made from its CA.
	Discovery bool      `yaml:"discovery"`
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
	home, err := paths.Hub()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
	root.PersistentFlags().StringVar(&configPath, "config", filepath.Join(home.Config, "hub.yml"), "config file")

	setup := setupOptions{DataDir: home.Data, Listen: ":7443", BlobQuota: 40 * api.GiB}
	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Create CA, server certificate, master key and config",
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("discovery") {
				setup.Discovery = len(setup.Hosts) == 0
			}
			url, err := setupHub(configPath, setup)
			if err != nil {
				return err
			}
			fmt.Printf("created %s and CA in %s\ndevices reach this hub at %s\n", configPath, filepath.Join(filepath.Dir(configPath), "ca"), url)
			return nil
		},
	}
	initCmd.Flags().StringSliceVar(&setup.Hosts, "hosts", nil, "fixed names and addresses of the hub; without any, devices find it on the local network")
	initCmd.Flags().BoolVar(&setup.Discovery, "discovery", false, "let devices on the local network find the hub by its name (default: on without --hosts)")
	initCmd.Flags().StringVar(&setup.DataDir, "data-dir", setup.DataDir, "data directory")
	initCmd.Flags().StringVar(&setup.Listen, "listen", setup.Listen, "address and port the hub listens on")
	initCmd.Flags().Var(&setup.BlobQuota, "blob-quota", "space for snapshots, toolboxes and results")

	var serveInit bool
	var serveLog string
	serveCmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the hub",
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := os.Stat(configPath); serveInit && errors.Is(err, os.ErrNotExist) {
				setup.Discovery = true
				if _, err := setupHub(configPath, setup); err != nil {
					return err
				}
			}
			if serveLog == "" {
				return serve(configPath, os.Stderr)
			}
			f, err := openLog(serveLog)
			if err != nil {
				return err
			}
			defer f.Close()
			if err := serve(configPath, f); err != nil {
				fmt.Fprintln(f, "Error:", err)
				return err
			}
			return nil
		},
	}
	serveCmd.Flags().StringVar(&serveLog, "log", "", "write the log to this file")
	serveCmd.Flags().BoolVar(&serveInit, "init", false, "set the hub up first when there is none yet, for containers")

	var codeName, codeRoles, codeSender string
	var codeProjects, codeTags []string
	var codeTTL time.Duration
	var codeJSON bool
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
			if !api.ValidDeviceName(codeName) {
				return errors.New("--name must be lowercase letters, digits and dashes")
			}
			if codeSender != "" && (codeSender == codeName || !api.ValidDeviceName(codeSender)) {
				return errors.New("--sender must be another name, of lowercase letters, digits and dashes")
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
			code, err := st.CreateCode(codeName, store.Grant{Roles: roles, Projects: codeProjects, Tags: codeTags, Sender: codeSender}, codeTTL)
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
			hubURL := c.url(fp)
			if codeJSON {
				return json.NewEncoder(os.Stdout).Encode(map[string]string{"hub": hubURL, "code": code, "ca": fp})
			}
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
	codeCmd.Flags().StringVar(&codeRoles, "roles", "agent", "comma separated roles: agent, client, observer, operator, submit, admin (a computer with the desktop app: agent,operator)")
	codeCmd.Flags().StringSliceVar(&codeProjects, "projects", nil, "limit the device to these projects: it submits and runs only their jobs and gets only their secrets")
	codeCmd.Flags().StringSliceVar(&codeTags, "tags", nil, "tags the hub sets for the device; it cannot drop them (e.g. vps)")
	codeCmd.Flags().StringVar(&codeSender, "sender", "", "the name under which the same computer sends jobs, when its agent has a name of its own; revoking one revokes both")
	codeCmd.Flags().DurationVar(&codeTTL, "ttl", 15*time.Minute, "validity")
	codeCmd.Flags().BoolVar(&codeJSON, "json", false, "machine readable output")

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
			names, err := st.Revoke(name)
			if err != nil {
				return err
			}
			for _, n := range names {
				_ = st.Audit("hub-admin", "revoke", n, "")
			}
			fmt.Println("revoked", strings.Join(names, " and "))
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
				seen := "-" // only agents report
				if !d.LastSeen.IsZero() {
					seen = d.LastSeen.Format(time.RFC3339)
				}
				fmt.Fprintf(tw, "%s\t%v\t%v\t%s\n", d.Name, d.Roles, d.Online, seen)
			}
			return tw.Flush()
		},
	}

	var takeBack bool
	grantCmd := &cobra.Command{
		Use:   "grant <device> <role>[,<role>...]",
		Short: "Give an enrolled device another role, or take one away",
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
			if takeBack {
				if len(args) < 2 {
					return missing(cmd, "the role", strings.Split(joinRoles(have), ",")...)
				}
				return takeRole(st, name, api.Role(args[1]))
			}
			roles, err := pickRole(cmd, ask, args, have)
			if err != nil {
				return err
			}
			return giveRoles(st, name, roles)
		},
	}

	grantCmd.Flags().BoolVar(&takeBack, "remove", false, "take the role away instead; that counts at once")

	root.AddCommand(initCmd, serveCmd, inviteCmd(&configPath, ask), confirmCmd(&configPath, ask), codeCmd, grantCmd, revokeCmd, devicesCmd, backupCmd(&configPath), restoreCmd(&configPath, home.Data), serviceCmd(&configPath, ask != nil))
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
	names, err := c.names(ca.CertPEM)
	if err != nil {
		return err
	}
	certPEM, keyPEM, err := ca.IssueServer(names, pki.ServerValidity)
	if err != nil {
		return err
	}
	if err := pki.WriteFileAtomic(c.path("server.key"), keyPEM, 0o600); err != nil {
		return err
	}
	return pki.WriteFileAtomic(c.path("server.crt"), certPEM, 0o644)
}

// openLog opens the hub's log where the system keeps none itself. When it has got long, it starts anew and
// the old one stays next to it.
func openLog(path string) (*os.File, error) {
	if info, err := os.Stat(path); err == nil && info.Size() > 10<<20 {
		if err := os.Rename(path, path+".old"); err != nil {
			return nil, err
		}
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

func serve(configPath string, logTo io.Writer) error {
	log := slog.New(slog.NewTextHandler(logTo, &slog.HandlerOptions{Level: slog.LevelInfo}))
	c, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	ca, err := pki.LoadCA(c.path("ca"))
	if err != nil {
		return fmt.Errorf("load CA (run pcn-hub init first): %w", err)
	}
	names, err := c.names(ca.CertPEM)
	if err != nil {
		return err
	}
	// Renew the server certificate well before it expires, e.g. after host names changed in hub.yml.
	if cert, err := os.ReadFile(c.path("server.crt")); err != nil || needsServerRenewal(cert, names) {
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
	if c.Discovery {
		a, err := c.announcer(ca.CertPEM, log)
		if err != nil {
			return err
		}
		go a.Run(ctx)
	}

	hs := &http.Server{Addr: c.Listen, Handler: srv.Handler(), TLSConfig: tlsCfg, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, ErrorLog: newConnLog(log)}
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
		roles = append(roles, api.Role(r))
	}
	return roles, server.CheckGrant(roles, projects, nil)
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
func grantMessage(role string, d api.Device) string {
	if slices.Contains(d.Roles, api.RoleAgent) {
		return fmt.Sprintf("granted %s to %s; its agent renews its certificate within a minute", role, d.Name)
	}
	return fmt.Sprintf("granted %s to %s; it counts from the device's next certificate on", role, d.Name)
}
