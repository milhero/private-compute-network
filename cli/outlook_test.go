package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

func minutes(m float64) api.Duration { return api.Duration(m * float64(time.Minute)) }

func TestSaysWhyAJobTakesLonger(t *testing.T) {
	e := api.DeviceEstimate{Device: "vps", Eligible: true, Finish: minutes(12), Low: minutes(10), High: minutes(15), Run: minutes(12), Confidence: api.ConfidenceHigh,
		Basis: "5 runs here", Usual: minutes(8), CPUs: 2, Memory: 4 * api.GiB, Factors: []api.RunFactor{
			{Code: api.FactorOtherPrograms, Args: map[string]string{"percent": "60"}, Extra: minutes(4)},
			{Code: api.FactorCondition, Args: map[string]string{"sensor": "cpu_temp"}, Extra: minutes(-0.1)}}}
	var out bytes.Buffer
	printEstimate(&out, api.Estimate{Project: "p", Job: "test", Best: "vps", Devices: []api.DeviceEstimate{e},
		Uses: &api.Uses{CPUs: 1.7, Memory: 2560 * api.MiB, AsksCPUs: 4, AsksMemory: 8 * api.GiB}})
	for _, want := range []string{"5 runs here, usually 8m00s, other programs (60 % of the processor) +4m00s, gives it 2 cores and 4.0 GiB  <- best",
		"needs about 1.7 cores and 2.5 GiB, asks for 4 and 8.0 GiB"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	e.Factors = e.Factors[1:]
	if s := runText(e); s != "" {
		t.Errorf("six seconds are not worth a word: %q", s)
	}
}

func TestSaysWhatAJobWaitsFor(t *testing.T) {
	j := api.Job{State: api.JobQueued, Waiting: "busy", WaitingDevice: "pc", Estimates: []api.DeviceEstimate{{Device: "pc", Eligible: true, Busy: true, Wait: minutes(9)}}}
	if l, w := deviceLabel(j), waitingText(j); l != "waiting for pc: busy" || w != "pc, its turn in about 9m00s" {
		t.Errorf("%q, %q", l, w)
	}
	j.Waiting, j.Estimates = "paused", nil
	if w := waitingText(j); w != "pc: paused" {
		t.Errorf("%q", w)
	}
	j.Waiting = "waiting for pc, which finishes it sooner than mac"
	if l, w := deviceLabel(j), waitingText(j); l != "waiting: "+j.Waiting || w != j.Waiting {
		t.Errorf("%q, %q", l, w)
	}
}

func TestSaysWhenAJobEnds(t *testing.T) {
	now := time.Date(2026, 12, 24, 14, 0, 0, 0, time.Local)
	j := api.Job{State: api.JobRunning, Ends: now.Add(12 * time.Minute), EndsLate: now.Add(20 * time.Minute)}
	if s := endsText(j, now); s != "in about 12m00s, at 14:12, 14:20 at the latest" {
		t.Errorf("%q", s)
	}
	j.EndsLate = j.Ends
	if s := endsText(j, now.Add(13*time.Minute)); s != "in about 0s, at 14:12" {
		t.Errorf("%q", s)
	}
	if s := endsText(api.Job{State: api.JobRunning}, now); s != "" {
		t.Errorf("an older hub says nothing: %q", s)
	}
	d := api.Device{Online: true, Running: []string{"j-1"}, BusyUntil: time.Now().Add(9*time.Minute + 500*time.Millisecond)}
	if s := deviceState(d); s != "busy, room in ~9m00s" {
		t.Errorf("%q", s)
	}
}
