package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/milhero/private-compute-network/agent/runtime"
	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/testhub"
)

func greeter() *runtime.Fake {
	rt := runtime.NewFake()
	rt.Images["debian:stable-slim"] = true
	rt.RunFunc = func(ctx context.Context, s runtime.RunSpec, out io.Writer) (int, error) {
		fmt.Fprintln(out, "Hello from a container")
		return 0, nil
	}
	return rt
}

func TestHello(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, t.TempDir()) // no project here
	app.enroll(t, h, h.URL)
	if code := app.call("hello"); code == 0 || !strings.Contains(app.err.String(), "pcn invite") {
		t.Fatalf("no device runs jobs: %d %s", code, app.err)
	}
	startAgent(t, h, "box", greeter())
	if code := app.call("hello", "box"); code != 0 {
		t.Fatalf("%d %s", code, app.err)
	}
	if out := app.out.String(); !strings.Contains(out, "(attempt 1)\n") || !strings.Contains(out, "Hello from a container\n") || !strings.Contains(out, "box works.") {
		t.Fatal(out)
	}
	for device, why := range map[string]string{"laptop": "only sends jobs", "nobody": "no device"} {
		app.err.Reset()
		if code := app.call("hello", device); code == 0 || !strings.Contains(app.err.String(), why) {
			t.Errorf("%s: %d %s", device, code, app.err)
		}
	}
	if code := app.call("pause", "box"); code != 0 {
		t.Fatal(app.err)
	}
	for _, args := range [][]string{{"hello"}, {"hello", "box"}} {
		if code := app.call(args...); code == 0 {
			t.Errorf("%v: a paused device took a job", args)
		}
	}
	if !strings.Contains(app.err.String(), "pcn pause box --resume") {
		t.Error(app.err)
	}
}

func TestHelloAfterADeviceIsIn(t *testing.T) {
	h := testhub.New(t)
	app := newApp(t, t.TempDir())
	app.enroll(t, h, h.URL)
	startAgent(t, h, "box", greeter())
	in := api.Invitation{Device: "box", Roles: []api.Role{api.RoleAgent}}

	p := app.answering(t, "no")
	if err := app.offerHello(t.Context(), in); err != nil || len(p.offered) != 1 || app.out.Len() > 0 {
		t.Fatal(err, app.out)
	}
	app.answering(t, "yes")
	if err := app.offerHello(t.Context(), in); err != nil || !strings.Contains(app.out.String(), "box works.") {
		t.Fatal(err, app.out, app.err)
	}
	// A computer that only sends jobs has nothing to try, and a script nobody to ask.
	p = app.answering(t)
	if err := app.offerHello(t.Context(), api.Invitation{Device: "air", Roles: []api.Role{api.RoleClient}}); err != nil || len(p.offered) > 0 {
		t.Fatal(err)
	}
	app.Prompt = nil
	if err := app.offerHello(t.Context(), in); err != nil {
		t.Fatal(err)
	}
}
