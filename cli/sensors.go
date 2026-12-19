package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
)

func (a *App) sensorsCmd() *cobra.Command {
	var hours int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "sensors <device>",
		Short: "Show what a device measures, and which of it changes how long jobs take",
		Long: `Shows every value a device reports: now, on average and at most over the last hours. Below that
stands what the hub learned from past runs: how much jobs beside each other slow each other down on
this device, and which values make jobs take longer or shorter.`,
		Args: upTo(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			d, _, err := a.pickDevice(cmd, c, args, "Show the sensors of which device?", func(d api.Device) string {
				if !d.Online {
					return "offline"
				}
				return fmt.Sprintf("processor at %.0f %%", d.Load.CPUPercent)
			})
			if err != nil {
				return err
			}
			m, err := c.Measurements(cmd.Context(), d.Name, hours)
			if err != nil {
				return err
			}
			if asJSON {
				enc := json.NewEncoder(a.Out)
				enc.SetIndent("", "  ")
				return enc.Encode(m)
			}
			printSensors(a.Out, m, hours)
			return nil
		},
	}
	cmd.Flags().IntVar(&hours, "hours", 24, "how far to look back")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func printSensors(w io.Writer, m api.DeviceMeasurements, hours int) {
	total := api.Measures{}
	for _, p := range m.Points {
		for name, v := range p.Values {
			t := total[name]
			if n := t.N + v.N; n > 0 {
				t.Mean = (t.Mean*float64(t.N) + v.Mean*float64(v.N)) / float64(n)
				if t.N == 0 {
					t.Max = v.Max
				}
				t.N, t.Max = n, math.Max(t.Max, v.Max)
			}
			total[name] = t
		}
	}
	names := map[string]bool{}
	for name := range m.Now {
		names[name] = true
	}
	for name := range total {
		names[name] = true
	}
	var sorted []string
	for name := range names {
		sorted = append(sorted, name)
	}
	slices.Sort(sorted)
	if len(sorted) == 0 {
		fmt.Fprintf(w, "%s has not reported anything yet\n", m.Device)
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "SENSOR\tNOW\tMEAN %dH\tMAX %dH\n", hours, hours)
	for _, name := range sorted {
		now, mean, highest := "-", "-", "-"
		if v, ok := m.Now[name]; ok {
			now = sensorValue(name, v)
		}
		if t := total[name]; t.N > 0 {
			mean, highest = sensorValue(name, t.Mean), sensorValue(name, t.Max)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", strings.ReplaceAll(strings.TrimSuffix(name, "_percent"), "_", " "), now, mean, highest)
	}
	tw.Flush()
	fmt.Fprintf(w, "\nbeside jobs that use all cores a job takes %.0f %% longer here\n", 100*m.Slowdown)
	switch {
	case len(m.Influences) > 0:
		for _, f := range m.Influences {
			word := "longer"
			if f.Effect < 0 {
				word = "shorter"
			}
			name := strings.ReplaceAll(strings.TrimSuffix(f.Sensor, "_percent"), "_", " ")
			fmt.Fprintf(w, "%s matters: at %s instead of %s a job takes %.0f %% %s (%d runs)\n", name,
				sensorValue(f.Sensor, f.Mean+f.Spread), sensorValue(f.Sensor, f.Mean), 100*math.Abs(f.Effect), word, f.Runs)
		}
	default:
		fmt.Fprintf(w, "no value has proved to matter yet (%d measured runs to learn from)\n", m.Runs)
	}
}

// sensorValue writes a value with the unit its name implies.
func sensorValue(name string, v float64) string {
	switch {
	case strings.HasSuffix(name, "_percent"):
		return strconv.FormatFloat(v, 'f', 0, 64) + " %"
	case strings.HasSuffix(name, "_temp"):
		return strconv.FormatFloat(v, 'f', 0, 64) + " °C"
	case strings.HasSuffix(name, "_mhz"):
		return strconv.FormatFloat(v, 'f', 0, 64) + " MHz"
	case strings.HasSuffix(name, "_watts"):
		return strconv.FormatFloat(v, 'f', 0, 64) + " W"
	case slices.Contains([]string{api.SensorDiskRead, api.SensorDiskWrite, api.SensorNetIn, api.SensorNetOut, api.SensorSwapIO}, name):
		return api.Bytes(v).Human() + "/s"
	case slices.Contains([]string{api.SensorMemFree, api.SensorMemCached, api.SensorHostMemFree, api.SensorSwapUsed, api.SensorDiskFree, api.SensorGPUMemUsed}, name):
		return api.Bytes(v).Human()
	}
	return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
}

// measuredLines sums up what a job used, for its details. Nil when nobody measured.
func measuredLines(m *api.JobMeasured) []string {
	if m == nil || m.Job[api.JobCPUs].N == 0 {
		return nil
	}
	c, mem := m.Job[api.JobCPUs], m.Job[api.JobMemory]
	out := []string{fmt.Sprintf("%.1f cores on average, %.1f at most; %s memory at most", c.Mean, c.Max, api.Bytes(mem.Max).Human())}
	var waits []string
	for _, w := range []struct{ name, what string }{{api.SensorCPUWait, "processor"}, {api.SensorMemWait, "memory"}, {api.SensorDiskWait, "disk"}} {
		if v := m.Device[w.name]; v.N > 0 && v.Mean >= 1 {
			waits = append(waits, fmt.Sprintf("%s %.0f %%", w.what, v.Mean))
		}
	}
	if len(waits) > 0 {
		out = append(out, "time spent waiting for "+strings.Join(waits, ", "))
	}
	if t := m.Device[api.SensorGPUTemp]; t.N > 0 && m.Device[api.SensorGPU].Max >= 10 {
		out = append(out, fmt.Sprintf("graphics card up to %.0f %%, %.0f °C", m.Device[api.SensorGPU].Max, t.Max))
	}
	return out
}
