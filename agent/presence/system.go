package presence

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/milhero/private-compute-network/internal/config"
)

// probeTimeout bounds every program the probes run.
const probeTimeout = 8 * time.Second

// macGPUSamples is gpuSamples for a Mac, half a minute with the usual heartbeat. Its GPU also draws
// every window, so scrolling or a video may fill it for a moment.
const macGPUSamples = 3

// SystemEnv reads this machine: NVIDIA GPUs through nvidia-smi, a Mac's through ioreg, programs from /proc or ps, and
// under WSL2 also the Windows side (tasklist and quser through WSL interop).
func SystemEnv() Env {
	wsl := config.IsWSL()
	env := Env{GPU: nvidiaGPU, OnBattery: OnBattery, Now: time.Now}
	switch runtime.GOOS {
	case "linux":
		env.Programs = func(ctx context.Context) ([]string, error) {
			progs, err := procPrograms()
			if wsl {
				if win, werr := windowsPrograms(ctx); werr == nil {
					progs = append(progs, win...)
				}
			}
			return progs, err
		}
		if wsl {
			env.SignedIn = windowsSignedIn
		} else {
			env.SignedIn = linuxSignedIn
		}
	case "darwin":
		env.GPU, env.GPUSamples = macGPU, macGPUSamples
		env.Programs = psPrograms
	}
	return env
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = nil
	return cmd.Output()
}

// find looks a program up on PATH, then in the given directories.
func find(name string, dirs ...string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, d := range dirs {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// HasNvidiaGPU reports whether nvidia-smi finds a GPU.
func HasNvidiaGPU(ctx context.Context) bool {
	smi := find("nvidia-smi", "/usr/lib/wsl/lib", "/usr/bin")
	if smi == "" {
		return false
	}
	_, err := run(ctx, smi, "-L")
	return err == nil
}

func nvidiaGPU(ctx context.Context) (int, bool) {
	smi := find("nvidia-smi", "/usr/lib/wsl/lib", "/usr/bin")
	if smi == "" {
		return 0, false
	}
	out, err := run(ctx, smi, "--query-gpu=utilization.gpu", "--format=csv,noheader,nounits")
	if err != nil {
		return 0, false
	}
	best, ok := 0, false
	for _, line := range strings.Split(string(out), "\n") {
		if v, err := strconv.Atoi(strings.TrimSpace(line)); err == nil {
			best, ok = max(best, v), true
		}
	}
	return best, ok
}

// MacGPUArgs make ioreg print the graphics processor with its statistics.
var MacGPUArgs = []string{"-r", "-d", "1", "-c", "IOAccelerator"}

func macGPU(ctx context.Context) (int, bool) {
	out, err := run(ctx, "ioreg", MacGPUArgs...)
	if err != nil {
		return 0, false
	}
	return ParseMacGPU(string(out))
}

// ParseMacGPU reads the load of the graphics processor in percent from ioreg's output.
func ParseMacGPU(text string) (int, bool) {
	_, rest, ok := strings.Cut(text, `"Device Utilization %"=`)
	if !ok {
		return 0, false
	}
	end := strings.IndexFunc(rest, func(r rune) bool { return r < '0' || r > '9' })
	if end < 0 {
		end = len(rest)
	}
	v, err := strconv.Atoi(rest[:end])
	return v, err == nil
}

// procPrograms lists program names and command lines from /proc.
func procPrograms() ([]string, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		if b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm")); err == nil {
			out = append(out, strings.ToLower(strings.TrimSpace(string(b))))
		}
		if b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline")); err == nil && len(b) > 0 {
			out = append(out, strings.ToLower(string(bytes.ReplaceAll(bytes.TrimRight(b, "\x00"), []byte{0}, []byte{' '}))))
		}
	}
	return out, nil
}

func psPrograms(ctx context.Context) ([]string, error) {
	out, err := run(ctx, "ps", "-axo", "comm=")
	if err != nil {
		return nil, err
	}
	var progs []string
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			progs = append(progs, strings.ToLower(filepath.Base(line)))
		}
	}
	return progs, nil
}

// windowsPrograms lists the image names of Windows processes.
func windowsPrograms(ctx context.Context) ([]string, error) {
	tl := find("tasklist.exe", config.WindowsSystem32)
	if tl == "" {
		return nil, errors.New("tasklist.exe not found")
	}
	out, err := run(ctx, tl, "/fo", "csv", "/nh")
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(bytes.NewReader(out))
	r.FieldsPerRecord = -1
	var progs []string
	for {
		rec, err := r.Read()
		if err != nil {
			break
		}
		if len(rec) > 0 && rec[0] != "" {
			progs = append(progs, strings.ToLower(rec[0]))
		}
	}
	return progs, nil
}

// windowsSignedIn tells whether anyone is signed in to Windows: every signed-in session runs the
// Explorer shell. tasklist sees the processes of all sessions and exists on every edition.
func windowsSignedIn(ctx context.Context) (bool, bool) {
	tl := find("tasklist.exe", config.WindowsSystem32)
	if tl == "" {
		return false, false
	}
	out, err := run(ctx, tl, "/fi", "IMAGENAME eq explorer.exe", "/fo", "csv", "/nh")
	if err != nil {
		return false, false
	}
	return bytes.Contains(bytes.ToLower(out), []byte(`"explorer.exe"`)), true
}

// linuxSignedIn reports a local or remote login session.
func linuxSignedIn(ctx context.Context) (bool, bool) {
	out, err := run(ctx, "who")
	if err != nil {
		return false, false
	}
	return countLines(out) > 0, true
}

func countLines(b []byte) int {
	n := 0
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) != "" {
			n++
		}
	}
	return n
}
