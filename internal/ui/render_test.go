package ui

import "testing"

// TestRenderAllViews draws both screens, in both states of the middle pane,
// at a few sizes; the harness fails on any line that is not exactly as wide
// as the terminal.
func TestRenderAllViews(t *testing.T) {
	for _, size := range [][2]int{{150, 40}, {104, 30}, {80, 24}, {60, 18}} {
		h := start(t, size[0], size[1], viewCal)
		h.view("calendar/upcoming")
		h.keys("h", "enter") // pick a day from the month pane
		h.view("calendar/day")
		h.keys("esc")
		h.view("calendar/upcoming again")
		h.keys("g", "h")
		h.view("dashboard")
	}
}
