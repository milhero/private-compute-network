package daemon

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"

	"github.com/milhero/private-compute-network/internal/config"
)

// Awake keeps the machine from going to sleep by itself while jobs run and it is on mains power. The
// system's own helper does it and ends when this process closes the pipe or dies.
type Awake struct {
	Log *slog.Logger

	argv  []string
	mains func() bool

	mu     sync.Mutex
	helper *exec.Cmd
	pipe   io.Closer
	// failed is set when the helper ended by itself; it is not started again.
	failed bool
}

// stayAwake asks Windows not to go to sleep, until its input ends.
const stayAwake = `$k = Add-Type -PassThru -Name Power -Namespace Pcn -MemberDefinition '[DllImport("kernel32.dll")] public static extern uint SetThreadExecutionState(uint flags);'
if ($k::SetThreadExecutionState([uint32]'0x80000001') -eq 0) { exit 1 }
[void][Console]::In.ReadLine()`

// NewAwake returns nil where the agent cannot do it.
func NewAwake(log *slog.Logger) *Awake {
	switch goruntime.GOOS {
	case "darwin":
		// -s holds only on mains power, which macOS checks itself.
		return &Awake{Log: log, argv: []string{"/usr/bin/caffeinate", "-s", "/bin/cat"}, mains: func() bool { return true }}
	case "linux":
		mains := func() bool { return onMains("/sys/class/power_supply") }
		if config.IsWSL() {
			return &Awake{Log: log, argv: []string{config.WindowsPowerShell, "-NoProfile", "-NonInteractive", "-Command", stayAwake}, mains: mains}
		}
		path, err := exec.LookPath("systemd-inhibit")
		if err != nil {
			return nil
		}
		return &Awake{Log: log, argv: []string{path, "--what=sleep:idle", "--mode=block", "--who=pcn", "--why=a job is running", "cat"}, mains: mains}
	}
	return nil
}

// Hold keeps the machine awake from now on while busy returns true at each call.
func (w *Awake) Hold(busy func() bool) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	want := busy() && !w.failed && w.mains()
	switch {
	case want && w.helper == nil:
		w.start()
	case !want && w.helper != nil:
		w.helper = nil
		w.pipe.Close()
	}
}

// start runs the helper; the caller holds w.mu.
func (w *Awake) start() {
	cmd := exec.Command(w.argv[0], w.argv[1:]...)
	var out bytes.Buffer
	cmd.Stderr = &out
	pipe, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		w.failed = true
		w.Log.Info("cannot keep this machine awake while jobs run", "err", err)
		return
	}
	w.helper, w.pipe = cmd, pipe
	go func() {
		err := cmd.Wait()
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.helper != cmd {
			return
		}
		w.helper, w.failed = nil, true
		w.Log.Info("cannot keep this machine awake while jobs run", "err", err, "output", strings.TrimSpace(out.String()))
	}()
}

// onMains is false while one of the machine's own batteries is being used up. Batteries of mice and
// keyboards say so in their scope.
func onMains(dir string) bool {
	read := func(supply, file string) string {
		b, _ := os.ReadFile(filepath.Join(supply, file))
		return strings.TrimSpace(string(b))
	}
	supplies, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, s := range supplies {
		if read(s, "type") == "Battery" && read(s, "scope") != "Device" && read(s, "status") == "Discharging" {
			return false
		}
	}
	return true
}

func (a *Agent) checkAwake() {
	a.Awake.Hold(func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return len(a.running) > 0
	})
}
