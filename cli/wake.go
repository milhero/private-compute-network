package main

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
)

func (a *App) wakeCmd() *cobra.Command {
	var mac, broadcast, auto string
	var idleOff, pause time.Duration
	var off, asJSON bool
	cmd := &cobra.Command{
		Use:   "wake <device>",
		Short: "Wake a device with Wake-on-LAN, or set how the hub wakes it",
		Long: `Without flags, the hub sends a Wake-on-LAN signal to the device. A device woken by the hub
is shut down again once it has had nothing to do for its idle time, unless someone uses it.

With flags, the settings change instead:
  pcn wake pc --mac AA:BB:CC:DD:EE:FF --broadcast 192.168.1.255
  pcn wake pc --auto on        let the hub wake the device when queued work finishes sooner there
  pcn wake pc --pause 3h       no automatic waking for that long; --pause 0 ends the pause
  pcn wake pc --idle-off 20m   how long a woken device may sit idle before it is shut down
  pcn wake pc --off            stop waking this device`,
		Args: upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			f := cmd.Flags()
			var w api.WakeSettings
			if f.Changed("mac") {
				w.MAC = &mac
			}
			if off {
				empty := ""
				w.MAC = &empty
			}
			if f.Changed("broadcast") {
				w.Broadcast = &broadcast
			}
			if f.Changed("auto") {
				v, err := onOff(auto)
				if err != nil {
					return err
				}
				w.Auto = &v
			}
			if f.Changed("pause") {
				d := api.Duration(pause)
				w.PauseFor = &d
			}
			if f.Changed("idle-off") {
				d := api.Duration(idleOff)
				w.IdleOff = &d
			}
			d, picked, err := a.pickDevice(cmd, c, args, "Wake which device?", wakeStatus)
			if err != nil {
				return err
			}
			if picked && w == (api.WakeSettings{}) {
				if w, err = a.wakeAction(cmd, d); err != nil {
					return err
				}
			}
			if w == (api.WakeSettings{}) {
				d, err = c.Wake(cmd.Context(), d.Name)
			} else {
				d, err = c.SetWake(cmd.Context(), d.Name, w)
			}
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(a.Out, d)
			}
			fmt.Fprintf(a.Out, "%s: %s\n", d.Name, wakeStatus(d))
			return nil
		},
	}
	cmd.Flags().StringVar(&mac, "mac", "", "MAC address of the device's network card")
	cmd.Flags().StringVar(&broadcast, "broadcast", "", "broadcast address of the device's network (default 255.255.255.255)")
	cmd.Flags().StringVar(&auto, "auto", "", "wake automatically when it pays off: on or off")
	cmd.Flags().DurationVar(&pause, "pause", 0, "suspend automatic waking for that long; 0 ends the pause")
	cmd.Flags().DurationVar(&idleOff, "idle-off", 0, "idle time before a device woken by the hub is shut down")
	cmd.Flags().BoolVar(&off, "off", false, "stop waking this device")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func onOff(s string) (bool, error) {
	switch s {
	case "on", "true", "yes":
		return true, nil
	case "off", "false", "no":
		return false, nil
	}
	return false, fmt.Errorf("--auto takes on or off, not %q", s)
}

func wakeStatus(d api.Device) string {
	if d.Wake == nil {
		return "waking off"
	}
	w := d.Wake
	s := deviceStatus(d)
	if !d.Online && w.ByHub && time.Since(w.LastWake) < 15*time.Minute {
		s = "waking, usually up in " + short(w.BootTime.D())
	}
	auto := "manual"
	if w.Auto {
		auto = "automatic"
		if now := time.Now(); !w.AutoAt(now) {
			auto = "automatic (paused for " + short(w.PausedUntil.Sub(now)) + ")"
		}
	}
	return fmt.Sprintf("%s (%s waking, off after %s idle)", s, auto, short(w.IdleOff.D()))
}
