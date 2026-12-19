package prompt

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func send(m tea.Model, msgs ...any) tea.Model {
	for _, msg := range msgs {
		if s, ok := msg.(string); ok {
			keys := map[string]rune{"up": tea.KeyUp, "down": tea.KeyDown, "enter": tea.KeyEnter, "esc": tea.KeyEscape, "back": tea.KeyBackspace, "end": tea.KeyEnd}
			if code, ok := keys[s]; ok {
				msg = tea.KeyPressMsg{Code: code}
			} else {
				msg = tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
			}
		}
		m, _ = m.Update(msg)
	}
	return m
}

var devices = []Option{{Value: "mac", Detail: "idle"}, {Value: "pc", Label: "PC", Detail: "offline"}, {Value: "vps"}}

func TestChoose(t *testing.T) {
	c := send(newChooser("Which device?", devices), "down").(chooser)
	if got := c.render(); !strings.Contains(got, "› PC") || !strings.Contains(got, "offline") || !strings.Contains(got, "Which device?") {
		t.Fatalf("screen:\n%s", got)
	}
	c = send(c, "enter").(chooser)
	if c.state != answered || c.options[c.sel].Value != "pc" || strings.Contains(c.render(), "mac") {
		t.Fatalf("state %v, screen:\n%s", c.state, c.render())
	}
	// The ends are connected.
	if c := send(newChooser("", devices), "up").(chooser); c.sel != 2 {
		t.Fatalf("up from the first goes to %d", c.sel)
	}
	if c := send(newChooser("", devices), "esc").(chooser); c.state != left || c.render() != "" {
		t.Fatalf("esc leaves %v %q", c.state, c.render())
	}
}

func TestLongListScrollsWithTheSelection(t *testing.T) {
	var many []Option
	for i := range 40 {
		many = append(many, Option{Value: string(rune('A'+i%26)) + string(rune('a'+i/26))})
	}
	c := send(newChooser("Which?", many), tea.WindowSizeMsg{Width: 80, Height: 12}, "end").(chooser)
	got := c.render()
	if lines := strings.Count(got, "\n") + 1; lines > 12 || !strings.Contains(got, "› Nb") || !strings.Contains(got, "40 of 40") {
		t.Fatalf("%d lines:\n%s", lines, got)
	}
	if c = send(c, "down").(chooser); !strings.Contains(c.render(), "› Aa") {
		t.Fatalf("did not scroll back:\n%s", c.render())
	}
}

func TestAsk(t *testing.T) {
	q := Question{Label: "Name", Check: func(s string) error {
		if s == "No" {
			return errors.New("lowercase only")
		}
		return nil
	}}
	a := send(asker{q: q}, "enter").(asker)
	if a.state != asking || !strings.Contains(a.render(), "an answer is needed") {
		t.Fatalf("empty answer taken: %s", a.render())
	}
	a = send(a, "N", "o", "enter").(asker)
	if a.state != asking || !strings.Contains(a.render(), "lowercase only") {
		t.Fatalf("refused answer taken: %s", a.render())
	}
	a = send(a, "back", "back", "p", "c", "enter").(asker)
	if a.state != answered || a.answer() != "pc" {
		t.Fatalf("answer %q", a.answer())
	}
	if a := send(asker{q: Question{Default: "agent"}}, "enter").(asker); a.state != answered || a.answer() != "agent" {
		t.Fatalf("default not taken: %q", a.answer())
	}
	if a := send(asker{q: Question{Optional: true}}, "enter").(asker); a.state != answered {
		t.Fatal("optional answer demanded")
	}
}

func TestSecretIsNeverShownAndKeepsItsLines(t *testing.T) {
	a := send(asker{q: Question{Label: "Value", Secret: true}}, tea.PasteMsg{Content: "line one\r\nline two\r\n"}, "x").(asker)
	if s := a.render(); strings.Contains(s, "line") || strings.Contains(s, "x ") || !strings.Contains(s, "(19 characters)") {
		t.Fatalf("screen:\n%s", s)
	}
	a = send(a, "enter").(asker)
	if a.answer() != "line one\nline two\nx" || strings.Contains(a.render(), "line") {
		t.Fatalf("answer %q, screen %s", a.answer(), a.render())
	}
}

func TestNobodyToAsk(t *testing.T) {
	if Terminal(strings.NewReader(""), &bytes.Buffer{}) != nil {
		t.Fatal("asks a buffer")
	}
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if IsTerminal(null) || Terminal(null, os.Stderr) != nil {
		t.Fatal("asks /dev/null")
	}
}
