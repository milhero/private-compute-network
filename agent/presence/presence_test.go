package presence

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/config"
)

type fake struct {
	now   time.Time
	gpu   int
	progs []string
	in    bool
	known bool
}

func (f *fake) env() Env {
	return Env{
		GPU:      func(context.Context) (int, bool) { return f.gpu, true },
		Programs: func(context.Context) ([]string, error) { return f.progs, nil },
		SignedIn: func(context.Context) (bool, bool) { return f.in, f.known },
		Now:      func() time.Time { return f.now },
	}
}

func cfg() config.Presence {
	return config.Presence{GPUPercent: 40, Fullscreen: true, Processes: []string{"train.py", "Blender.exe"}, Calm: api.Duration(2 * time.Minute)}
}

func TestGPULoadBlocksAfterTwoSamplesAndCalmsDown(t *testing.T) {
	f := &fake{now: time.Now(), gpu: 90}
	m := &Monitor{Cfg: cfg(), Env: f.env()}
	ctx := context.Background()
	if st := m.Check(ctx, false); st.Blocked != nil {
		t.Fatal("one spike blocked")
	}
	if st := m.Check(ctx, false); !reflect.DeepEqual(st.Blocked, api.ReasonGPUBusy(90)) {
		t.Fatalf("blocked %+v", st.Blocked)
	}
	f.gpu, f.now = 5, f.now.Add(time.Minute)
	if st := m.Check(ctx, false); st.Blocked == nil {
		t.Fatal("unblocked before the calm period")
	}
	f.now = f.now.Add(2 * time.Minute)
	if st := m.Check(ctx, false); st.Blocked != nil {
		t.Fatalf("still blocked: %+v", st.Blocked)
	}
	f.gpu = 99
	m.Check(ctx, true)
	if st := m.Check(ctx, true); st.Blocked != nil {
		t.Fatal("pcn's own GPU job blocked the machine")
	}
}

func TestAMacNeedsMoreSamplesInARow(t *testing.T) {
	f := &fake{now: time.Now(), gpu: 100}
	env := f.env()
	env.GPUSamples = 3
	m := &Monitor{Cfg: cfg(), Env: env}
	ctx := context.Background()
	m.Check(ctx, false)
	if st := m.Check(ctx, false); st.Blocked != nil {
		t.Fatal("two samples blocked")
	}
	f.gpu = 10
	m.Check(ctx, false)
	f.gpu = 100
	m.Check(ctx, false)
	if st := m.Check(ctx, false); st.Blocked != nil {
		t.Fatal("samples before a quiet one counted")
	}
	if st := m.Check(ctx, false); !reflect.DeepEqual(st.Blocked, api.ReasonGPUBusy(100)) {
		t.Fatalf("blocked %+v", st.Blocked)
	}
}

func TestParseMacGPU(t *testing.T) {
	if v, ok := ParseMacGPU(`"PerformanceStatistics" = {"Tiler Utilization %"=9,"Device Utilization %"=26,"x"=1}`); !ok || v != 26 {
		t.Fatal(v, ok)
	}
	if v, ok := ParseMacGPU(`"Device Utilization %"=100`); !ok || v != 100 {
		t.Fatal(v, ok)
	}
	for _, bad := range []string{"", `"Device Utilization %"=`, `"Renderer Utilization %"=5`} {
		if v, ok := ParseMacGPU(bad); ok {
			t.Fatalf("%q gave %v", bad, v)
		}
	}
}

func TestProgramsAndFullscreen(t *testing.T) {
	f := &fake{now: time.Now()}
	m := &Monitor{Cfg: cfg(), Env: f.env()}
	ctx := context.Background()
	f.progs = []string{"bash", "python3 /home/me/train.py --epochs 3"}
	if st := m.Check(ctx, false); !reflect.DeepEqual(st.Blocked, api.ReasonProcess("train.py")) {
		t.Fatalf("%+v", st.Blocked)
	}
	f.progs, f.now = []string{"blender.exe"}, f.now.Add(time.Hour)
	if st := m.Check(ctx, false); !reflect.DeepEqual(st.Blocked, api.ReasonProcess("Blender.exe")) {
		t.Fatalf("%+v", st.Blocked)
	}
	f.progs, f.now = []string{"notepad.exe", "python3"}, f.now.Add(time.Hour)
	if st := m.Check(ctx, false); st.Blocked != nil {
		t.Fatalf("office work blocked: %+v", st.Blocked)
	}
	m.SetReport(Report{Fullscreen: true})
	if st := m.Check(ctx, false); !reflect.DeepEqual(st.Blocked, api.ReasonGaming()) || !st.InUse || !st.Known {
		t.Fatalf("%+v", st)
	}
	f.now = f.now.Add(ReportTTL + 3*time.Minute)
	if st := m.Check(ctx, false); st.Blocked != nil || st.InUse {
		t.Fatalf("old report still counts: %+v", st)
	}
}

func TestSignedIn(t *testing.T) {
	f := &fake{now: time.Now(), known: true, in: true}
	m := &Monitor{Cfg: cfg(), Env: f.env()}
	if st := m.Check(context.Background(), false); !st.InUse || !st.Known {
		t.Fatalf("%+v", st)
	}
	f.in, f.known = false, false
	if st := m.Check(context.Background(), false); st.Known {
		t.Fatalf("%+v", st)
	}
}

func TestMatchProgram(t *testing.T) {
	for _, c := range []struct {
		names, progs []string
		want         string
	}{
		{[]string{"steam"}, []string{"steam.exe"}, "steam"},
		{[]string{"python.exe"}, []string{"python"}, "python.exe"},
		{[]string{"train.py"}, []string{"python3 train.py"}, "train.py"},
		{[]string{"code"}, []string{"vscode-server"}, ""},
	} {
		if got := matchProgram(c.names, c.progs); got != c.want {
			t.Errorf("%v in %v: %q", c.names, c.progs, got)
		}
	}
}

func TestHostCPUOnlyWhileFresh(t *testing.T) {
	now := time.Now()
	m := &Monitor{Env: Env{Now: func() time.Time { return now }}}
	if _, ok := m.HostCPU(); ok {
		t.Fatal("host CPU without a report")
	}
	cpu := 42.0
	m.SetReport(Report{HostCPU: &cpu})
	if got, ok := m.HostCPU(); !ok || got != 42 {
		t.Fatalf("%v %v", got, ok)
	}
	now = now.Add(ReportTTL)
	if _, ok := m.HostCPU(); ok {
		t.Fatal("stale host CPU used")
	}
	m.SetReport(Report{})
	if _, ok := m.HostCPU(); ok {
		t.Fatal("report without host CPU gave one")
	}
}

func TestActiveFromIdle(t *testing.T) {
	f := &fake{now: time.Now(), known: true}
	m := &Monitor{Cfg: cfg(), Env: f.env()}
	m.Cfg.ActiveIdle = api.Duration(2 * time.Minute)
	m.SetReport(Report{Idle: api.Duration(30 * time.Second)})
	if st := m.Check(context.Background(), false); !st.Active || !st.InUse {
		t.Fatalf("idle 30s: %+v", st)
	}
	m.SetReport(Report{Idle: api.Duration(5 * time.Minute)})
	if st := m.Check(context.Background(), false); st.Active || !st.InUse {
		t.Fatalf("idle 5m: %+v", st)
	}
	f.now = f.now.Add(ReportTTL)
	f.in = true
	if st := m.Check(context.Background(), false); !st.Active {
		t.Fatalf("signed in without a report: %+v", st)
	}
	f.in = false
	if st := m.Check(context.Background(), false); st.Active {
		t.Fatalf("nobody there: %+v", st)
	}
}
