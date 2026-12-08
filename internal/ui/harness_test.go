package ui

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

type harness struct {
	t *testing.T
	m *Model
	p *tea.Program
	d *gcal.Demo
}

func start(t *testing.T, w, h int, v view) *harness {
	t.Helper()
	d := gcal.NewDemo()
	d.Delay = 5 * time.Millisecond
	m := New(Options{Backend: d, Demo: true, View: v})
	p := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer())
	go p.Run()
	t.Cleanup(p.Kill)
	p.Send(tea.WindowSizeMsg{Width: w, Height: h})
	hs := &harness{t, m, p, d}
	hs.settle()
	return hs
}

// settle waits for animations and sync to finish.
func (h *harness) settle() { time.Sleep(700 * time.Millisecond) }

var keyDelay = 15 * time.Millisecond

func (h *harness) keys(ks ...string) {
	for _, k := range ks {
		var msg tea.KeyMsg
		switch k {
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "space":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		case "backspace":
			msg = tea.KeyMsg{Type: tea.KeyBackspace}
		case "ctrl+u":
			msg = tea.KeyMsg{Type: tea.KeyCtrlU}
		case "ctrl+a":
			msg = tea.KeyMsg{Type: tea.KeyCtrlA}
		case "ctrl+e":
			msg = tea.KeyMsg{Type: tea.KeyCtrlE}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		h.p.Send(msg)
		time.Sleep(keyDelay)
	}
}

func (h *harness) typ(s string) {
	for _, r := range s {
		h.keys(string(r))
	}
}

func (h *harness) view(label string) string {
	h.t.Helper()
	v := make(chan string)
	h.p.Send(viewReq(v))
	var s string
	select {
	case s = <-v:
	case <-time.After(3 * time.Second):
		h.t.Fatalf("%s: program stopped responding (panic?)", label)
	}
	for i, l := range strings.Split(s, "\n") {
		if w := lipgloss.Width(l); w != h.m.w {
			h.t.Errorf("%s: line %d is %d wide, want %d: %q", label, i, w, h.m.w, l)
		}
	}
	if os.Getenv("SHOW") != "" {
		h.t.Logf("── %s ──\n%s", label, s)
	}
	return s
}

// titles reports what the demo server actually holds for a calendar.
func (h *harness) titles(cal string) []string {
	es, _ := h.d.Events(t0(), cal, time.Now().AddDate(0, -2, 0), time.Now().AddDate(0, 2, 0))
	var out []string
	for i := range es {
		out = append(out, es[i].Title())
	}
	return out
}
