package main

import (
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

func TestPrintSensors(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := api.DeviceMeasurements{Device: "pc", Slowdown: 0.4, Now: map[string]float64{api.SensorGPUTemp: 51.4, api.SensorNetIn: 3 << 20},
		Points: []api.MeasurePoint{
			{At: at, Values: api.Measures{api.SensorGPUTemp: {N: 1, Mean: 40, Max: 45}}},
			{At: at, Values: api.Measures{api.SensorGPUTemp: {N: 3, Mean: 60, Max: 70}}},
		},
		Influences: []api.Influence{{Sensor: api.SensorGPUTemp, Effect: 0.12, Mean: 55, Spread: 10, Runs: 20}}}
	var b strings.Builder
	printSensors(&b, m, 24)
	for _, want := range []string{"gpu temp  51 °C", "55 °C", "70 °C", "3.0 MiB/s", "a job takes 40 % longer here", "gpu temp matters: at 65 °C instead of 55 °C a job takes 12 % longer (20 runs)"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q in\n%s", want, b.String())
		}
	}
	b.Reset()
	printSensors(&b, api.DeviceMeasurements{Device: "new"}, 24)
	if b.String() != "new has not reported anything yet\n" {
		t.Error(b.String())
	}
}

func TestMeasuredLines(t *testing.T) {
	if l := measuredLines(nil); l != nil {
		t.Fatal(l)
	}
	l := measuredLines(&api.JobMeasured{
		Job:    api.Measures{api.JobCPUs: {N: 4, Mean: 2.34, Max: 6}, api.JobMemory: {N: 4, Mean: 1, Max: float64(3 * api.GiB)}},
		Device: api.Measures{api.SensorDiskWait: {N: 4, Mean: 22}, api.SensorCPUWait: {N: 4, Mean: 0.2}, api.SensorGPU: {N: 4, Max: 3}},
	})
	if strings.Join(l, "|") != "2.3 cores on average, 6.0 at most; 3.0 GiB memory at most|time spent waiting for disk 22 %" {
		t.Fatal(l)
	}
}
