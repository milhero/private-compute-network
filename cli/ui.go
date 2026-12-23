package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
	"github.com/milhero/private-compute-network/internal/config"
	"github.com/milhero/private-compute-network/internal/lan"
	"github.com/milhero/private-compute-network/internal/prompt"
	"github.com/milhero/private-compute-network/internal/ui"
	"github.com/milhero/private-compute-network/internal/version"
)

// pages says how the browser gets to the pages.
type pages struct {
	port int
	stay bool // do not open the browser
}

func (p *pages) flags(cmd *cobra.Command) {
	cmd.Flags().IntVar(&p.port, "port", 0, "port to serve the pages on (default: a free one)")
	cmd.Flags().BoolVar(&p.stay, "no-browser", false, "only print the address")
}

func (a *App) uiCmd() *cobra.Command {
	var p pages
	cmd := &cobra.Command{
		Use:   "ui",
		Short: "Open your network in the browser",
		Long: `Shows devices, jobs, logs and history in the browser, and adds and removes devices.
The pages come from this command and can only be opened on this computer, until you press Ctrl+C.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := a.identity()
			if err != nil {
				return err
			}
			c, err := a.connect(id)
			if err != nil {
				return err
			}
			info := ui.Info{Device: id.Name, Hub: c.URL(), Version: version.Version}
			if !lan.IsHubURL(c.URL()) {
				info.HubForNew = c.URL()
			}
			return a.serve(cmd.Context(), ui.New(c, info, func(ctx context.Context) { takeAdmin(ctx, id, c) }), p)
		},
	}
	p.flags(cmd)
	return cmd
}

// takeAdmin gets a certificate that says admin, when this one is older than the right. The pages offer
// to manage devices once the hub allows it, also while pcn ui is running.
func takeAdmin(ctx context.Context, id config.Identity, c *client.Client) {
	// The agent, or another pcn, may have renewed it since this one started.
	cert, err := os.ReadFile(id.CertPath())
	key, kerr := os.ReadFile(id.KeyPath())
	if err == nil && kerr == nil {
		_ = c.SetCertificate(cert, key)
	}
	if have, err := id.Roles(); err != nil || slices.Contains(have, api.RoleAdmin) || id.Role != "client" {
		return
	}
	// If it fails, the hub says no to what comes next, and the page shows that.
	_ = renew(ctx, id, c)
}

// serve shows the pages to the browser of this computer until ctx ends.
func (a *App) serve(ctx context.Context, pages *ui.Server, p pages) error {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p.port)))
	if err != nil {
		if p.port != 0 {
			return fmt.Errorf("port %d is not free; without --port, pcn takes one that is: %w", p.port, err)
		}
		return err
	}
	srv := &http.Server{Handler: pages, ReadHeaderTimeout: 10 * time.Second}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	defer srv.Close()

	host := l.Addr().String()
	a.show(pages.Address(host), host, p.stay)
	again := make(chan struct{})
	if prompt.IsTerminal(a.In) {
		fmt.Fprintln(a.Out, "Enter opens another page, Ctrl+C ends this.")
		go func() {
			for in := bufio.NewScanner(a.In); in.Scan(); {
				again <- struct{}{}
			}
		}()
	}
	for {
		select {
		case <-again:
			a.show(pages.Address(host), host, p.stay)
		case err := <-done:
			return err
		case <-ctx.Done():
			return nil
		}
	}
}

// show opens an address, or says how to.
func (a *App) show(address, host string, stay bool) {
	if !stay {
		err := a.Open(address)
		if err == nil {
			fmt.Fprintln(a.Out, "Opened in the browser.")
			return
		}
		if !errors.Is(err, errNoBrowser) {
			fmt.Fprintln(a.Err, "pcn: the browser did not open:", err)
		}
	}
	fmt.Fprintf(a.Out, "Open this address, it works once:\n\n  %s\n\n", address)
	if remote() {
		_, port, _ := net.SplitHostPort(host)
		name, err := os.Hostname()
		if err != nil {
			name = "HOST"
		}
		fmt.Fprintf(a.Out, "This is a remote session. On the computer in front of you, first run:\n\n  ssh -L %s:%s %s\n\n", port, host, name)
	}
}
