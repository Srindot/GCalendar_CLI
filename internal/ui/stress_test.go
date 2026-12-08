package ui

import (
	"math/rand"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// TestStress mashes random keys and resizes; every frame must fill the
// terminal exactly (a taller or wider frame scrolls the screen away), and
// nothing may panic — panicHard is on, so a guard() catch fails the test.
func TestStress(t *testing.T) {
	seed := time.Now().UnixNano()
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewSource(seed))
	h := start(t, 120, 30, viewCal)
	keys := []string{"j", "k", "h", "l", "j", "k", "x", "u", "a", "A", "p", "enter", "esc", "esc", "tab",
		"D", "y", "n", "dd", "yy", "cc", "J", "K", "G", "gg", "gh", "gc", "gt", "gT",
		"H", "L", "[", "]", "T", "t", "s", "N", "r", "i", "S", "v", "o", "M", "@", "/", ":", "?", "F",
		"space", "1", "5", "ctrl+d", "ctrl+u", "backspace", "shift+tab"}
	sizes := [][2]int{{120, 30}, {80, 20}, {50, 12}, {200, 50}, {30, 6}, {96, 24}, {10, 3}, {64, 8}, {1, 1}, {150, 44}}
	send := func(k string) {
		switch k {
		case "enter", "esc", "tab", "space", "backspace", "ctrl+d", "ctrl+u", "shift+tab":
			h.keys(k)
		default:
			for _, c := range strings.Split(k, "") {
				h.keys(c)
			}
		}
	}
	for i := 0; i < 800; i++ {
		if r.Intn(40) == 0 {
			s := sizes[r.Intn(len(sizes))]
			h.p.Send(tea.WindowSizeMsg{Width: s[0], Height: s[1]})
		}
		send(keys[r.Intn(len(keys))])
		if i%10 == 0 {
			v := h.view("step")
			if n := len(strings.Split(v, "\n")); h.m.h > 0 && n != h.m.h {
				t.Fatalf("step %d (%dx%d) view %s mode %d: frame has %d lines, want %d\n%s",
					i, h.m.w, h.m.h, viewName[h.m.view], h.m.mode, n, h.m.h, v)
			}
			if t.Failed() {
				t.FailNow()
			}
		}
	}
}
