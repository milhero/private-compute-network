package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"

	"github.com/milhero/private-compute-network/api"
	"github.com/milhero/private-compute-network/internal/client"
)

// refreshEvery is how often pcn top asks the hub for devices and jobs.
const refreshEvery = 2 * time.Second

func (a *App) topCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "top",
		Short: "Watch devices and jobs live; pause devices and cancel jobs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			m := newTopModel(hubSource{c})
			_, err = tea.NewProgram(m, tea.WithContext(cmd.Context())).Run()
			return err
		},
	}
}

// topSource is what pcn top needs from the hub; tests replace it.
type topSource interface {
	Load(ctx context.Context) topData
	Pause(ctx context.Context, device string, mode api.PauseMode) error
	Wake(ctx context.Context, device string) error
	Cancel(ctx context.Context, job string) error
	LogTail(ctx context.Context, job string, lines int) (string, error)
}

type hubSource struct{ c *client.Client }

func (h hubSource) Load(ctx context.Context) topData {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	d := topData{At: time.Now()}
	hl, err := h.c.Health(ctx)
	if err != nil {
		d.Err = err
		return d
	}
	d.Health = &hl
	if d.Devices, err = h.c.Devices(ctx); err != nil {
		d.Err = err
	}
	if d.Jobs, err = h.c.Jobs(ctx, client.JobQuery{Limit: 40}); err != nil {
		d.Err = err
	}
	if r, err := h.c.Surface(ctx); err == nil {
		d.Surface = &r
	}
	return d
}

func (h hubSource) Pause(ctx context.Context, device string, mode api.PauseMode) error {
	_, err := h.c.Pause(ctx, device, mode)
	return err
}

func (h hubSource) Wake(ctx context.Context, device string) error {
	_, err := h.c.Wake(ctx, device)
	return err
}

func (h hubSource) Cancel(ctx context.Context, job string) error {
	_, err := h.c.Cancel(ctx, job)
	return err
}

func (h hubSource) LogTail(ctx context.Context, job string, lines int) (string, error) {
	rc, err := h.c.Logs(ctx, job, 0, false)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, 8<<20))
	return tail(string(b), lines), err
}

type topData struct {
	At      time.Time
	Health  *api.Health
	Devices []api.Device
	Jobs    []api.Job
	Surface *api.SurfaceReport
	Err     error
}

type (
	dataMsg   topData
	tickMsg   struct{}
	doneMsg   struct{ text string }
	logsMsg   struct{ job, text string }
	focusArea int
)

const (
	focusDevices focusArea = iota
	focusJobs
)

type topModel struct {
	src     topSource
	data    topData
	focus   focusArea
	sel     [2]int
	width   int
	height  int
	status  string
	confirm string // job ID waiting for y to cancel
	logsFor string
	logs    string
	details bool // show what the selected job uses and how long it takes elsewhere
	now     func() time.Time
}

func newTopModel(src topSource) topModel {
	return topModel{src: src, now: time.Now, width: 100, height: 40}
}

func (m topModel) load() tea.Cmd {
	return func() tea.Msg { return dataMsg(m.src.Load(context.Background())) }
}

func tick() tea.Cmd {
	return tea.Tick(refreshEvery, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m topModel) Init() tea.Cmd { return tea.Batch(m.load(), tick()) }

func (m topModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case dataMsg:
		m.data = topData(msg)
		m.clamp()
	case tickMsg:
		return m, tea.Batch(m.load(), tick())
	case doneMsg:
		m.status = msg.text
		return m, m.load()
	case logsMsg:
		if msg.job == m.logsFor {
			m.logs = msg.text
		}
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

func (m topModel) key(k string) (tea.Model, tea.Cmd) {
	if m.confirm != "" {
		id := m.confirm
		m.confirm = ""
		if k == "y" {
			return m, m.act("cancelled "+id, func(ctx context.Context) error { return m.src.Cancel(ctx, id) })
		}
		m.status = "not cancelled"
		return m, nil
	}
	switch k {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.logsFor, m.logs, m.details = "", "", false
	case "d":
		m.details = !m.details
		if m.details {
			m.focus = focusJobs
		}
	case "tab":
		m.focus = 1 - m.focus
	case "up", "k":
		m.sel[m.focus] = max(0, m.sel[m.focus]-1)
	case "down", "j":
		m.sel[m.focus]++
		m.clamp()
	case "p", "P", "r":
		d, ok := m.selectedDevice()
		if !ok {
			return m, nil
		}
		mode, what := api.PauseAfterJob, "pausing "+d.Name+" after its current job"
		switch k {
		case "P":
			mode, what = api.PauseNow, "paused "+d.Name
		case "r":
			mode, what = api.PauseOff, "resumed "+d.Name
		}
		return m, m.act(what, func(ctx context.Context) error { return m.src.Pause(ctx, d.Name, mode) })
	case "w":
		d, ok := m.selectedDevice()
		switch {
		case !ok:
		case d.Online:
			m.status = d.Name + " is awake"
		case d.Wake == nil:
			m.status = d.Name + " cannot be woken; set it up with pcn wake " + d.Name + " --mac ..."
		default:
			return m, m.act("woke "+d.Name+", usually up in "+short(d.Wake.BootTime.D()), func(ctx context.Context) error { return m.src.Wake(ctx, d.Name) })
		}
	case "c":
		if j, ok := m.selectedJob(); ok && !j.State.Terminal() {
			m.confirm = j.ID
		}
	case "enter":
		if j, ok := m.selectedJob(); ok {
			m.logsFor, m.logs = j.ID, "loading..."
			id := j.ID
			return m, func() tea.Msg {
				text, err := m.src.LogTail(context.Background(), id, 15)
				if err != nil {
					text = "logs: " + err.Error()
				}
				return logsMsg{id, text}
			}
		}
	}
	return m, nil
}

func (m topModel) act(what string, fn func(ctx context.Context) error) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := fn(ctx); err != nil {
			return doneMsg{"failed: " + err.Error()}
		}
		return doneMsg{what}
	}
}

func (m *topModel) clamp() {
	n := [2]int{len(m.agents()), len(m.data.Jobs)}
	for i := range m.sel {
		m.sel[i] = max(0, min(m.sel[i], n[i]-1))
	}
}

func (m topModel) agents() []api.Device {
	var out []api.Device
	for _, d := range m.data.Devices {
		if slices.Contains(d.Roles, api.RoleAgent) {
			out = append(out, d)
		}
	}
	return out
}

func (m topModel) selectedDevice() (api.Device, bool) {
	ds := m.agents()
	if m.focus != focusDevices || len(ds) == 0 {
		return api.Device{}, false
	}
	return ds[m.sel[focusDevices]], true
}

func (m topModel) selectedJob() (api.Job, bool) {
	if m.focus != focusJobs || len(m.data.Jobs) == 0 {
		return api.Job{}, false
	}
	return m.data.Jobs[m.sel[focusJobs]], true
}

// Colours: dark, colour only where it carries meaning.
var (
	stText   = lipgloss.NewStyle().Foreground(lipgloss.Color("#cdd6f4"))
	stDim    = lipgloss.NewStyle().Foreground(lipgloss.Color("#6c7086"))
	stHead   = lipgloss.NewStyle().Foreground(lipgloss.Color("#9399b2")).Bold(true)
	stOK     = lipgloss.NewStyle().Foreground(lipgloss.Color("#a6e3a1"))
	stWarn   = lipgloss.NewStyle().Foreground(lipgloss.Color("#f9e2af"))
	stBad    = lipgloss.NewStyle().Foreground(lipgloss.Color("#f38ba8"))
	stActive = lipgloss.NewStyle().Foreground(lipgloss.Color("#89b4fa"))
	stSel    = lipgloss.NewStyle().Foreground(lipgloss.Color("#f5f5f5")).Bold(true)
)

func (m topModel) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m topModel) render() string {
	var b strings.Builder
	now := m.now()
	b.WriteString(m.header(now) + "\n\n")

	b.WriteString(stHead.Render("DEVICES") + "\n")
	ds := m.agents()
	if len(ds) == 0 {
		b.WriteString(stDim.Render("  none yet") + "\n")
	}
	for i, d := range ds {
		b.WriteString(m.cursor(focusDevices, i) + deviceLine(d) + "\n")
	}

	b.WriteString("\n" + stHead.Render("JOBS") + "\n")
	if len(m.data.Jobs) == 0 {
		b.WriteString(stDim.Render("  none yet") + "\n")
	}
	room := m.height - len(ds) - 10
	if m.logsFor != "" {
		room -= 17
	}
	details := m.detailLines()
	if len(details) > 0 {
		room -= len(details) + 2
	}
	used := 0
	for i, j := range m.data.Jobs {
		// An open job gets a second line: when it would be done on each device.
		est := jobEstimates(j, false)
		need := 1
		if est != "" {
			need = 2
		}
		if used+need > max(room, 3) {
			b.WriteString(stDim.Render(fmt.Sprintf("  ... %d more", len(m.data.Jobs)-i)) + "\n")
			break
		}
		b.WriteString(m.cursor(focusJobs, i) + jobLine(j, now) + "\n")
		if est != "" {
			b.WriteString(strings.Repeat(" ", 15) + stDim.Render(clip(est, max(m.width-15, 20))) + "\n")
		}
		used += need
	}

	if len(details) > 0 {
		b.WriteString("\n" + stHead.Render("DETAILS "+m.data.Jobs[m.sel[focusJobs]].ID) + stDim.Render("  (d closes)") + "\n")
		for _, l := range details {
			b.WriteString("  " + l + "\n")
		}
	}

	if m.logsFor != "" {
		b.WriteString("\n" + stHead.Render("LOG "+m.logsFor) + stDim.Render("  (esc closes)") + "\n")
		for _, l := range strings.Split(strings.TrimRight(m.logs, "\n"), "\n") {
			b.WriteString(stDim.Render("  │ ") + stText.Render(clip(l, m.width-4)) + "\n")
		}
	}

	b.WriteString("\n")
	switch {
	case m.confirm != "":
		b.WriteString(stWarn.Render("cancel "+m.confirm+"? y to confirm, any other key keeps it running") + "\n")
	case m.status != "":
		b.WriteString(stText.Render(m.status) + "\n")
	}
	b.WriteString(stDim.Render("tab devices/jobs  ↑↓ select  p pause after job  P pause now  r resume  w wake  c cancel  d details  enter log  q quit"))
	return b.String()
}

// detailLines are the details of the selected job while they are open.
func (m topModel) detailLines() []string {
	if !m.details || len(m.data.Jobs) == 0 {
		return nil
	}
	j := m.data.Jobs[m.sel[focusJobs]]
	var out []string
	if use := usageText(j, m.data.Devices); use != "" {
		out = append(out, stDim.Render("uses now    ")+stText.Render(use))
	}
	for _, l := range comparison(j) {
		st := stDim
		if l.Device == j.Device {
			st = stText
		}
		out = append(out, st.Render(fmt.Sprintf("%-12s%-18s", l.Device, l.Time))+stDim.Render(clip(l.Note, max(m.width-34, 20))))
	}
	if len(out) == 0 {
		out = append(out, stDim.Render("nothing known about this job"))
	}
	return out
}

func (m topModel) header(now time.Time) string {
	title := stSel.Render("pcn")
	clock := stDim.Render(now.Format("15:04:05"))
	if m.data.Err != nil && m.data.Health == nil {
		return title + "  " + stBad.Render("hub unreachable: "+m.data.Err.Error()) + "  " + clock
	}
	if m.data.Health == nil {
		return title + "  " + stDim.Render("connecting...")
	}
	online, total := 0, 0
	for _, d := range m.agents() {
		total++
		if d.Online {
			online++
		}
	}
	h := m.data.Health
	parts := []string{
		stOK.Render("hub ok") + stDim.Render(" "+h.Version),
		fmt.Sprintf("%d/%d devices online", online, total),
		fmt.Sprintf("%d running", h.Running),
		fmt.Sprintf("%d queued", h.Queued),
	}
	if s := surfaceStatus(m.data.Surface, now); s != "" {
		parts = append(parts, s)
	}
	line := title + "  " + strings.Join(parts, stDim.Render(" · ")) + "  " + clock
	if m.data.Err != nil {
		line += "  " + stWarn.Render(m.data.Err.Error())
	}
	return line
}

// surfaceStatus sums up the last attack surface check in a few words.
func surfaceStatus(r *api.SurfaceReport, now time.Time) string {
	switch {
	case r == nil || (r.Checked.IsZero() && !r.Running && len(r.Targets) == 0):
		return ""
	case r.Running:
		return stDim.Render("surface: checking...")
	case r.Checked.IsZero():
		return stDim.Render("surface: not checked yet")
	}
	age := stDim.Render(", checked " + short(now.Sub(r.Checked)) + " ago")
	failed := 0
	for _, t := range r.Targets {
		if t.Error != "" {
			failed++
		}
	}
	switch {
	case r.Unexpected == 1:
		return stBad.Render("surface: 1 unexpected open port") + age
	case r.Unexpected > 1:
		return stBad.Render(fmt.Sprintf("surface: %d unexpected open ports", r.Unexpected)) + age
	case failed > 0:
		return stWarn.Render("surface: check incomplete") + age
	}
	return stOK.Render("surface ok") + age
}

func (m topModel) cursor(area focusArea, i int) string {
	if m.focus == area && m.sel[area] == i {
		return stSel.Render("› ")
	}
	return "  "
}

func deviceLine(d api.Device) string {
	status := deviceState(d)
	st := stOK
	switch {
	case !d.Online:
		st = stBad
	case d.Paused != api.PauseOff || d.Blocked != "":
		st = stWarn
	case len(d.Running) > 0:
		st = stActive
	}
	iso := stOK.Render("isolated")
	if !d.Isolated {
		iso = stWarn.Render("no internet jobs")
	}
	line := fmt.Sprintf("%-12s %s  %s", d.Name, st.Render(fmt.Sprintf("%-20s", status)), iso)
	if d.Online {
		line += stDim.Render(fmt.Sprintf("  cpu %3.0f%%", d.Load.CPUPercent))
		if d.Load.MemTotal > 0 {
			line += stDim.Render(fmt.Sprintf("  mem %s/%s", (d.Load.MemTotal - d.Load.MemFree).Human(), d.Load.MemTotal.Human()))
		}
	}
	if e := extensionText(d, time.Now()); e != "" {
		line += "  " + stOK.Render(e)
	}
	if len(d.Running) > 0 {
		line += "  " + stActive.Render(strings.Join(d.Running, " "))
	}
	return line
}

func jobLine(j api.Job, now time.Time) string {
	st := stDim
	switch j.State {
	case api.JobRunning, api.JobAssigned:
		st = stActive
	case api.JobQueued:
		st = stWarn
	case api.JobSucceeded:
		st = stOK
	case api.JobFailed, api.JobTimedOut, api.JobLost:
		st = stBad
	}
	name := clip(j.Spec.Project+"/"+j.Spec.Label(), 30)
	line := fmt.Sprintf("%-12s %-30s %s %-10s", j.ID, name, st.Render(fmt.Sprintf("%-10s", j.State)), orDash(deviceLabel(j)))
	switch {
	case j.State == api.JobRunning && !j.Started.IsZero():
		ran := now.Sub(j.Started)
		line += stText.Render(" " + short(ran))
		if !j.Ends.IsZero() {
			line += stDim.Render(" ~" + short(max(j.Ends.Sub(now), 0)) + " left")
		} else if j.Forecast > 0 {
			if left := j.Forecast.D() - ran; left > 0 {
				line += stDim.Render(" ~" + short(left) + " left")
			} else {
				line += stWarn.Render(" over forecast by " + short(-left))
			}
		}
	case j.State == api.JobQueued:
		line += stDim.Render(" waiting " + short(now.Sub(j.Created)))
	case j.State.Terminal():
		line += stDim.Render(" took " + took(j) + "  exit " + exit(j) + "  " + short(now.Sub(j.Finished)) + " ago")
	}
	return line
}

func clip(s string, n int) string {
	if n <= 1 || len([]rune(s)) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}
