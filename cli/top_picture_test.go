package main

import (
	"fmt"
	"html"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/milhero/private-compute-network/api"
)

// TestTopPicture draws pcn top with demo data as an SVG for the README:
//
//	PCN_TOP_SVG=$PWD/docs/images/top.svg go test ./cli -run TestTopPicture
func TestTopPicture(t *testing.T) {
	path := os.Getenv("PCN_TOP_SVG")
	if path == "" {
		t.Skip("set PCN_TOP_SVG to write the picture")
	}
	now := time.Date(2026, 12, 18, 14, 2, 31, 0, time.Local)
	agent := []api.Role{api.RoleAgent}
	data := topData{
		At:     now,
		Health: &api.Health{Version: "1.0.0", Running: 3, Queued: 2},
		Devices: []api.Device{
			{Name: "macbook", Roles: agent, OS: "darwin", Arch: "arm64", Online: true, Isolated: true, Running: []string{"8f2c41"},
				Limits: api.Limits{MaxJobs: 2, CPUs: 6, Memory: 12 * api.GiB}, Load: api.Load{CPUPercent: 63}},
			{Name: "pc", Roles: agent, OS: "linux", Arch: "amd64", Online: true, Isolated: true, Running: []string{"3d9a07", "c51e2b"},
				Limits: api.Limits{MaxJobs: 2, CPUs: 12, Memory: 24 * api.GiB, GPU: true}, Load: api.Load{CPUPercent: 88},
				Wake: &api.Wake{Auto: true, ByHub: true}},
			{Name: "vps", Roles: agent, OS: "linux", Arch: "amd64", Online: true, Isolated: true, Tags: []string{"vps"},
				Limits: api.Limits{MaxJobs: 1, CPUs: 4, Memory: 8 * api.GiB}, Load: api.Load{CPUPercent: 7}},
		},
		Jobs: []api.Job{
			{ID: "3d9a07", State: api.JobRunning, Device: "pc", Spec: api.JobSpec{Project: "demo-video", Name: "render", Kind: api.KindVideo},
				Started: now.Add(-4*time.Minute - 12*time.Second), Forecast: api.Duration(11 * time.Minute)},
			{ID: "c51e2b", State: api.JobRunning, Device: "pc", Spec: api.JobSpec{Project: "web-shop", Name: "e2e", Shard: 2, Shards: 4},
				Started: now.Add(-58 * time.Second), Forecast: api.Duration(3 * time.Minute)},
			{ID: "8f2c41", State: api.JobRunning, Device: "macbook", Spec: api.JobSpec{Project: "web-shop", Name: "e2e", Shard: 1, Shards: 4},
				Started: now.Add(-61 * time.Second), Forecast: api.Duration(3 * time.Minute)},
			{ID: "a07f93", State: api.JobQueued, Spec: api.JobSpec{Project: "web-shop", Name: "e2e", Shard: 3, Shards: 4}, Created: now.Add(-62 * time.Second)},
			{ID: "e4b8d0", State: api.JobQueued, Spec: api.JobSpec{Project: "web-shop", Name: "e2e", Shard: 4, Shards: 4}, Created: now.Add(-62 * time.Second)},
			{ID: "71c3aa", State: api.JobSucceeded, Device: "vps", Spec: api.JobSpec{Project: "image-tools", Name: "test"},
				Started: now.Add(-9 * time.Minute), Finished: now.Add(-7 * time.Minute), ExitCode: ptr(0)},
			{ID: "5be019", State: api.JobFailed, Device: "macbook", Spec: api.JobSpec{Project: "website", Name: "build"},
				Started: now.Add(-31*time.Minute - 40*time.Second), Finished: now.Add(-29 * time.Minute), ExitCode: ptr(2)},
		},
		Surface: &api.SurfaceReport{Checked: now.Add(-2 * time.Hour), Targets: []api.SurfaceTarget{{Name: "vps"}, {Name: "home"}}},
	}
	m := newTopModel(&fakeTop{data: data})
	m.now = func() time.Time { return now }
	m.width, m.height = 104, 30
	next, _ := m.Update(dataMsg(data))
	m = next.(topModel)
	if err := os.WriteFile(path, []byte(ansiToSVG(m.render())), 0o644); err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }

var sgr = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// ansiToSVG draws terminal output with its 24-bit colours, bold and faint text as an SVG.
func ansiToSVG(out string) string {
	const cw, lh, pad = 8.4, 19.0, 18.0
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	width := 0
	for _, l := range lines {
		width = max(width, len([]rune(sgr.ReplaceAllString(l, ""))))
	}
	var b strings.Builder
	w, h := float64(width)*cw+2*pad, float64(len(lines))*lh+2*pad+22
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f">`+"\n", w, h, w, h)
	fmt.Fprintf(&b, `<rect width="100%%" height="100%%" rx="10" fill="#1e1e2e"/>`+"\n")
	for i, c := range []string{"#f38ba8", "#f9e2af", "#a6e3a1"} {
		fmt.Fprintf(&b, `<circle cx="%d" cy="16" r="5.5" fill="%s"/>`+"\n", 20+i*18, c)
	}
	b.WriteString(`<g font-family="SF Mono, Menlo, Consolas, monospace" font-size="14" xml:space="preserve">` + "\n")
	for i, l := range lines {
		y := pad + 22 + float64(i)*lh + 14
		fmt.Fprintf(&b, `<text x="%.0f" y="%.1f" fill="#cdd6f4">`, pad, y)
		fg, bold, faint := "", false, false
		col := 0
		for _, part := range splitSGR(l) {
			if part.codes != nil {
				fg, bold, faint = applySGR(part.codes, fg, bold, faint)
				continue
			}
			if part.text == "" {
				continue
			}
			attrs := fmt.Sprintf(` x="%.1f"`, pad+float64(col)*cw)
			if fg != "" {
				attrs += ` fill="` + fg + `"`
			}
			if bold {
				attrs += ` font-weight="bold"`
			}
			if faint {
				attrs += ` opacity="0.6"`
			}
			fmt.Fprintf(&b, `<tspan%s>%s</tspan>`, attrs, html.EscapeString(part.text))
			col += len([]rune(part.text))
		}
		b.WriteString("</text>\n")
	}
	b.WriteString("</g>\n</svg>\n")
	return b.String()
}

type sgrPart struct {
	text  string
	codes []int
}

func splitSGR(s string) []sgrPart {
	var parts []sgrPart
	last := 0
	for _, m := range sgr.FindAllStringSubmatchIndex(s, -1) {
		parts = append(parts, sgrPart{text: s[last:m[0]]})
		codes := []int{}
		for _, c := range strings.Split(s[m[2]:m[3]], ";") {
			n, _ := strconv.Atoi(c)
			codes = append(codes, n)
		}
		parts = append(parts, sgrPart{codes: codes})
		last = m[1]
	}
	return append(parts, sgrPart{text: s[last:]})
}

func applySGR(codes []int, fg string, bold, faint bool) (string, bool, bool) {
	for i := 0; i < len(codes); i++ {
		switch c := codes[i]; {
		case c == 0:
			fg, bold, faint = "", false, false
		case c == 1:
			bold = true
		case c == 2:
			faint = true
		case c == 22:
			bold, faint = false, false
		case c == 39:
			fg = ""
		case c == 38 && i+4 < len(codes) && codes[i+1] == 2:
			fg = fmt.Sprintf("#%02x%02x%02x", codes[i+2], codes[i+3], codes[i+4])
			i += 4
		}
	}
	return fg, bold, faint
}
