package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

// The month pane is the left column and it never goes away: it is both the
// map and the control. Moving its cursor moves what the middle pane shows.

// colMonth draws the month around the anchor, then a short summary of the
// day the cursor is on.
func (m *Model) colMonth(w, h int, now time.Time) []string {
	first := StartOfMonth(m.anchor)
	start := StartOfWeek(first)
	focused := m.focus == paneMonth

	var out []string
	title := &line{}
	title.put(" "+first.Format("January 2006"), fg(cIris).Bold(true))
	title.put(" "+strings.Repeat("─", max(w-title.w-2, 0)), fg(cHlMed))
	out = append(out, title.done(w))

	hdr := &line{}
	hdr.put(" ", lipgloss.NewStyle())
	for i := 0; i < 7; i++ {
		d := start.AddDate(0, 0, i)
		c := cMuted
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			c = cHlHigh
		}
		hdr.put(strings.ToLower(d.Format("Mon"))[:2]+" ", fg(c))
	}
	out = append(out, hdr.done(w))

	for row := 0; row < 6; row++ {
		if !start.AddDate(0, 0, row*7).Before(first.AddDate(0, 1, 0)) {
			break
		}
		ln := &line{}
		ln.put(" ", lipgloss.NewStyle())
		for col := 0; col < 7; col++ {
			ln.raw(m.monthDay(start.AddDate(0, 0, row*7+col), first, focused, now))
		}
		out = append(out, ln.done(w))
	}

	// Under the grid: what the cursor's day holds, so the month is never a
	// dead decoration.
	if h-len(out) >= 5 {
		out = append(out, strings.Repeat(" ", w))
		out = append(out, m.monthSummary(w, max(h-len(out)-1, 0), now)...)
	}
	for len(out) < h {
		out = append(out, strings.Repeat(" ", w))
	}
	out = out[:h]
	for i := range out {
		out[i] = fit(out[i], w)
	}
	if m.pop != nil && m.pop.pane == paneMonth {
		out = splice(out, 3, m.popupCard(cardWidth(w), now), w, h)
	}
	return out
}

// monthDay is one cell: the date, plus a dot whose weight tracks how much is
// on that day.
func (m *Model) monthDay(d, month time.Time, focused bool, now time.Time) string {
	txt := fmt.Sprintf("%2d", d.Day())
	cur := gcal.SameDay(d, m.anchor)
	isToday := gcal.SameDay(d, now)

	c := cSubtle
	switch {
	case d.Month() != month.Month():
		c = cHlLow
	case m.busyOn(d) >= 4:
		c = cText
	case len(m.on(d)) == 0:
		c = cMuted
	}
	st := fg(c)
	switch {
	case cur && m.daySel:
		// The picked day is filled in; it is what the middle pane is showing.
		st = lipgloss.NewStyle().Foreground(lipgloss.Color(cBase)).
			Background(lipgloss.Color(cIris)).Bold(true)
	case cur && focused:
		st = lipgloss.NewStyle().Foreground(lipgloss.Color(cText)).
			Background(lipgloss.Color(cHlMed)).Bold(true)
	case cur:
		st = fg(cIris).Bold(true).Underline(true)
	case isToday:
		st = fg(cGold).Bold(true)
	}
	mark, markC := " ", cHlHigh
	if n := len(m.on(d)); n > 0 {
		mark = dotFor(n)
		if isToday {
			markC = cGold
		}
	}
	return st.Render(txt) + fg(markC).Render(mark)
}

// dotFor is the density mark beside a day.
func dotFor(n int) string {
	switch {
	case n == 0:
		return " "
	case n < 3:
		return "·"
	}
	return "∶"
}

// monthSummary is the few lines under the grid: what is on the cursor's day.
func (m *Model) monthSummary(w, room int, now time.Time) []string {
	d := gcal.Midnight(m.anchor)
	nev, ntask := m.countOn(d)
	busy := m.busyOn(d)

	var out []string
	add := func(f func(l *line)) { out = append(out, (&line{}).doneWith(w, f)) }
	add(func(l *line) {
		rel, c := RelDay(d)
		l.put(" "+d.Format("Mon 2 Jan"), fg(cText).Bold(true))
		if rel == "today" || rel == "tomorrow" || rel == "yesterday" {
			l.put("  "+rel, fg(c))
		}
	})
	add(func(l *line) {
		l.put(" "+fmt.Sprintf("%d event%s", nev, plural(nev)), fg(cSubtle))
		if ntask > 0 {
			l.put(fmt.Sprintf(" · %d task%s", ntask, plural(ntask)), fg(cGold))
		}
	})
	if busy > 0 && room > 3 {
		bw := max(w-3, 4)
		fill := min(int(float64(bw)*busy/10), bw)
		add(func(l *line) {
			l.put(" "+strings.Repeat("━", fill), fg(busyColor(busy)))
			l.put(strings.Repeat("━", bw-fill), fg(cHlLow))
		})
		add(func(l *line) { l.put(fmt.Sprintf(" %.1fh booked", busy), fg(cMuted)) })
	}
	if room > len(out)+2 {
		out = append(out, strings.Repeat(" ", w))
		if m.daySel {
			add(func(l *line) { l.put(" esc ", fg(cRose)); l.put("all days", fg(cMuted)) })
		} else {
			add(func(l *line) { l.put(" ⏎ ", fg(cRose)); l.put("open this day", fg(cMuted)) })
		}
	}
	if len(out) > room {
		out = out[:room]
	}
	return out
}
