package ui

import (
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// keyHints is the quiet line of keys at the bottom; it follows the focused
// pane and the current view, and fades in when either changes.
func (m *Model) keyHints(now time.Time) string {
	type kv [2]string
	var ks []kv
	switch {
	case m.filter != "":
		ks = []kv{{"/", "edit filter"}, {"esc", "clear filter"}, {"F", "search everything"}}
	case m.view == viewDash:
		ks = []kv{{"j k", "next up"}, {"⏎", "open that day"}, {"esc gh", "back to the calendar"},
			{"a", "new event"}, {"T", "today"}, {"?", "all keys"}}
	case m.focus == paneMonth:
		ks = []kv{{"h j k l", "a day / a week"}, {"⏎", "open this day"}, {"H L", "month"},
			{"T", "today"}, {"tab", "schedule"}, {"?", "all keys"}}
	case m.focus == paneDetails:
		ks = []kv{{"j k", "field"}, {"⏎", "edit"}, {"t", "reschedule"}, {"s", "length"},
			{"N", "notes"}, {"h", "back"}, {"?", "all keys"}}
	case m.daySel:
		if s, ok := m.curSlot(); ok && s.free {
			ks = []kv{{"⏎ a", "new event at this hour"}, {"j k", "move"}, {"esc", "all days"},
				{"T", "today"}, {"?", "all keys"}}
			break
		}
		ks = []kv{{"j k", "move"}, {"⏎", "details"}, {"a", "new after this"}, {"t", "reschedule"},
			{"J K", "±15m"}, {"dd", "delete"}, {"esc", "all days"}, {"?", "all keys"}}
	case len(m.rows()) == 0:
		ks = []kv{{"a", "new event"}, {"h", "the month"}, {"T", "today"}, {"F", "search"}, {"?", "all keys"}}
	default:
		ks = []kv{{"j k", "move"}, {"h", "the month"}, {"l", "details"}, {"a", "new"},
			{"t", "reschedule"}, {"dd", "delete"}, {"F", "search"}, {"?", "all keys"}}
	}
	p := easeOut(float64(now.Sub(m.focusAt)) / float64(focusLife))
	keyC, descC := lerp(cHlMed, cSubtle, p), lerp(cHlMed, cMuted, p)
	var b strings.Builder
	b.WriteString(" ")
	used := 1
	for _, k := range ks {
		w := ansi.StringWidth(k[0]) + 1 + ansi.StringWidth(k[1]) + 3
		if used+w > m.w {
			break // drop whole hints rather than cutting one in half
		}
		b.WriteString(paint(keyC, k[0]) + " " + paint(descC, k[1]) + "   ")
		used += w
	}
	return b.String()
}

// whichKey shows what can follow a pending prefix (g, d, y, c) in a small
// card at the bottom right, like which-key.nvim.
func (m *Model) whichKey(body []string, now time.Time) []string {
	type kv [2]string
	opts := map[string][]kv{
		"g": {{"h", "dashboard"}, {"c", "calendar"}, {"g", "first item"},
			{"t", "next day"}, {"T", "previous day"}},
		"d": {{"d", "delete event"}},
		"y": {{"y", "yank (copy)"}},
		"c": {{"c", "change title"}},
	}[m.keys]
	if len(opts) == 0 || len(body) < len(opts)+3 {
		return body
	}
	var lines []string
	for _, o := range opts {
		lines = append(lines, paint(cGold, m.keys+o[0])+"  "+paint(cSubtle, o[1]))
	}
	cw := 26
	for _, l := range lines {
		cw = max(cw, ansi.StringWidth(l)+6)
	}
	if cw > m.w-2 {
		return body
	}
	card := frame(cw, cGold, segs(seg{"keys", cGold}), segs(seg{"esc", cSubtle}, seg{" cancel", cMuted}), lines, m.keysAt, now)
	x := m.w - cw - 1
	y := len(body) - len(card)
	if y < 0 {
		return body
	}
	out := append([]string(nil), body...)
	for i, c := range card {
		l := out[y+i]
		out[y+i] = ansi.Truncate(l, x, "") + fit(c, cw) + ansi.TruncateLeft(l, x+cw, "")
	}
	return out
}
