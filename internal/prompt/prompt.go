// Package prompt asks the person at a terminal for what a command still needs: a choice from a
// list, a line of text or a secret. Commands use it only when someone can answer; in scripts, pipes
// and over ssh without a terminal they report what is missing instead.
package prompt

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
)

// ErrCanceled means the person left the question without an answer.
var ErrCanceled = errors.New("cancelled")

// Option is one line of a choice.
type Option struct {
	// Value is what the caller gets back.
	Value string
	// Label is shown; empty shows Value.
	Label string
	// Detail is a quiet explanation behind the label.
	Detail string
}

func (o Option) label() string {
	if o.Label != "" {
		return o.Label
	}
	return o.Value
}

// Question is a line of text to ask for.
type Question struct {
	Label string
	// Hint explains the answer, e.g. "https://10.86.0.1:7443".
	Hint string
	// Default is taken when the answer is empty.
	Default string
	// Optional accepts an empty answer.
	Optional bool
	// Secret hides what is typed and keeps the line breaks of a pasted key.
	Secret bool
	// Check refuses an answer and says why.
	Check func(string) error
}

// Prompter asks. Tests replace it.
type Prompter interface {
	Choose(ctx context.Context, title string, options []Option) (string, error)
	Ask(ctx context.Context, q Question) (string, error)
}

// Terminal returns a Prompter on this terminal, or nil when nobody can answer there. Questions are
// written to errOut, so a command's output can still be piped or saved.
func Terminal(in io.Reader, errOut io.Writer) Prompter {
	if !IsTerminal(in) || !IsTerminal(errOut) || os.Getenv("TERM") == "dumb" || os.Getenv("CI") != "" {
		return nil
	}
	return terminal{in, errOut}
}

// IsTerminal is true for a file that is a terminal.
func IsTerminal(f any) bool {
	file, ok := f.(*os.File)
	return ok && term.IsTerminal(file.Fd())
}

type terminal struct {
	in  io.Reader
	out io.Writer
}

func (t terminal) run(ctx context.Context, m tea.Model) (tea.Model, error) {
	final, err := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(t.in), tea.WithOutput(t.out)).Run()
	if err != nil && (ctx.Err() != nil || errors.Is(err, tea.ErrInterrupted)) {
		return nil, ErrCanceled
	}
	return final, err
}

func (t terminal) Choose(ctx context.Context, title string, options []Option) (string, error) {
	if len(options) == 0 {
		return "", fmt.Errorf("%s: nothing to choose from", title)
	}
	m, err := t.run(ctx, newChooser(title, options))
	if err != nil {
		return "", err
	}
	c := m.(chooser)
	if c.state != answered {
		return "", ErrCanceled
	}
	return c.options[c.sel].Value, nil
}

func (t terminal) Ask(ctx context.Context, q Question) (string, error) {
	m, err := t.run(ctx, asker{q: q})
	if err != nil {
		return "", err
	}
	a := m.(asker)
	if a.state != answered {
		return "", ErrCanceled
	}
	return a.answer(), nil
}

type state int

const (
	asking state = iota
	answered
	left
)

var (
	stTitle = lipgloss.NewStyle().Bold(true)
	stDim   = lipgloss.NewStyle().Foreground(lipgloss.Color("#7f849c"))
	stSel   = lipgloss.NewStyle().Foreground(lipgloss.Color("#89b4fa")).Bold(true)
	stBad   = lipgloss.NewStyle().Foreground(lipgloss.Color("#f38ba8"))
)

// chooser is a list to pick one line from.
type chooser struct {
	title         string
	options       []Option
	sel, top      int
	width, height int
	state         state
}

func newChooser(title string, options []Option) chooser {
	return chooser{title: title, options: options, width: 100, height: 24}
}

func (c chooser) Init() tea.Cmd { return nil }

func (c chooser) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		c.width, c.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		last := len(c.options) - 1
		switch msg.String() {
		case "ctrl+c", "esc", "q":
			c.state = left
			return c, tea.Quit
		case "enter":
			c.state = answered
			return c, tea.Quit
		case "up", "k", "shift+tab":
			if c.sel--; c.sel < 0 {
				c.sel = last
			}
		case "down", "j", "tab":
			if c.sel++; c.sel > last {
				c.sel = 0
			}
		case "home", "pgup":
			c.sel = 0
		case "end", "pgdown":
			c.sel = last
		}
	}
	c.top = min(c.top, c.sel)
	if room := c.room(); c.sel >= c.top+room {
		c.top = c.sel - room + 1
	}
	return c, nil
}

// room is how many options fit between the title and the help line.
func (c chooser) room() int { return max(3, min(len(c.options), c.height-5)) }

func (c chooser) View() tea.View { return tea.NewView(c.render()) }

func (c chooser) render() string {
	switch c.state {
	case answered:
		// What was chosen stays on the screen, the list does not.
		return stTitle.Render(c.title) + "  " + c.options[c.sel].label() + "\n"
	case left:
		return ""
	}
	wide := 0
	for _, o := range c.options {
		wide = max(wide, lipgloss.Width(o.label()))
	}
	wide = min(wide, 44)
	var b strings.Builder
	b.WriteString(stTitle.Render(c.title) + "\n")
	end := min(len(c.options), c.top+c.room())
	for i := c.top; i < end; i++ {
		o := c.options[i]
		label := clip(o.label(), wide)
		pad := strings.Repeat(" ", wide-lipgloss.Width(label))
		detail := clip(o.Detail, max(c.width-wide-5, 10))
		if i == c.sel {
			b.WriteString(stSel.Render("› "+label) + pad + "  " + detail + "\n")
		} else {
			b.WriteString("  " + label + pad + "  " + stDim.Render(detail) + "\n")
		}
	}
	help := "↑↓ select  enter choose  esc cancel"
	if hidden := len(c.options) - (end - c.top); hidden > 0 {
		help = fmt.Sprintf("%d of %d  %s", c.sel+1, len(c.options), help)
	}
	b.WriteString(stDim.Render(help))
	return b.String()
}

// asker is a line to type.
type asker struct {
	q       Question
	text    string
	problem string
	state   state
}

func (a asker) Init() tea.Cmd { return nil }

func (a asker) answer() string {
	if a.q.Secret {
		return a.text
	}
	if s := strings.TrimSpace(a.text); s != "" {
		return s
	}
	return a.q.Default
}

func (a asker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.PasteMsg:
		s := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(msg.Content)
		if !a.q.Secret {
			s = strings.Join(strings.Fields(s), " ")
		}
		a.text, a.problem = a.text+s, ""
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			a.state = left
			return a, tea.Quit
		case "enter":
			if a.problem = a.check(); a.problem != "" {
				return a, nil
			}
			a.state = answered
			return a, tea.Quit
		case "backspace":
			if r := []rune(a.text); len(r) > 0 {
				a.text = string(r[:len(r)-1])
			}
		case "ctrl+u":
			a.text = ""
		default:
			a.text += msg.Text
		}
		a.problem = ""
	}
	return a, nil
}

func (a asker) check() string {
	v := a.answer()
	if v == "" && !a.q.Optional {
		return "an answer is needed"
	}
	if v != "" && a.q.Check != nil {
		if err := a.q.Check(v); err != nil {
			return err.Error()
		}
	}
	return ""
}

func (a asker) View() tea.View { return tea.NewView(a.render()) }

func (a asker) render() string {
	shown := a.text
	if a.q.Secret {
		shown = ""
		if n := len([]rune(a.text)); n > 0 {
			shown = fmt.Sprintf("%s (%d characters)", strings.Repeat("•", min(n, 24)), n)
		}
	}
	switch a.state {
	case answered:
		if !a.q.Secret {
			shown = a.answer()
		}
		return stTitle.Render(a.q.Label) + "  " + shown + "\n"
	case left:
		return ""
	}
	hint := a.q.Hint
	if a.q.Default != "" {
		hint = strings.TrimPrefix(hint+", enter for "+a.q.Default, ", ")
	} else if a.q.Optional {
		hint = strings.TrimPrefix(hint+", enter to skip", ", ")
	}
	line := stTitle.Render(a.q.Label) + "  " + shown + "▏"
	if a.text == "" && hint != "" {
		line += stDim.Render(hint)
	}
	if a.problem != "" {
		line += "\n" + stBad.Render(a.problem)
	}
	return line + "\n" + stDim.Render("enter confirm  esc cancel")
}

func clip(s string, n int) string {
	if lipgloss.Width(s) <= n {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r)) > n-1 {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}
