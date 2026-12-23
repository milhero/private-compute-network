package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/internal/demo"
	"github.com/milhero/private-compute-network/internal/ui"
	"github.com/milhero/private-compute-network/internal/version"
)

func (a *App) demoCmd() *cobra.Command {
	var p pages
	cmd := &cobra.Command{
		Use:   "demo",
		Short: "Look around in a made-up network, without a second computer",
		Long: `Opens pcn ui with a network that is made up: four devices and a month of jobs. The devices only pretend
to work. Nothing leaves this computer, and nothing of it stays after Ctrl+C.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintln(a.Out, "Setting up the demo.")
			n, err := demo.Start(cmd.Context())
			if cmd.Context().Err() != nil {
				err = nil // Ctrl+C is how this ends, also this early
			}
			if n == nil {
				return err
			}
			defer n.Close()
			hub := n.Client.URL()
			info := ui.Info{Device: n.Device, Hub: hub, HubForNew: hub, Version: version.Version, Demo: true}
			return a.serve(cmd.Context(), ui.New(n.Client, info, nil), p)
		},
	}
	p.flags(cmd)
	return cmd
}
