package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

// The dashboard is the landing view: what's next, what today looks like, how
// loaded the week is, and where the free time went.

func greeting(t time.Time) string {
	switch h := t.Hour(); {
	case h < 5:
		return "still up"
	case h < 12:
		return "good morning"
	case h < 17:
		return "good afternoon"
	case h < 22:
		return "good evening"
	}
	return "good night"
}

// joinCols lays columns side by side, padding each to its own width.
func joinCols(cols [][]string, widths []int, gap, w int) []string {
	h := 0
	for _, c := range cols {
		h = max(h, len(c))
	}
	out := make([]string, h)
	sp := strings.Repeat(" ", gap)
	for r := 0; r < h; r++ {
		parts := make([]string, len(cols))
		for i, c := range cols {
			s := ""
			if r < len(c) {
				s = c[r]
			}
			parts[i] = fit(s, widths[i])
		}
		out[r] = fit(strings.Join(parts, sp), w)
	}
	return out
}

func (m *Model) dashboard(w, h int, now time.Time) []string {
	pad := 2
	iw := max(w-2*pad, 20)
	var out []string
	push := func(ls ...string) {
		for _, l := range ls {
			out = append(out, fit(strings.Repeat(" ", pad)+l, w))
		}
	}

	// Greeting, with the clock on the right.
	hello := wave(greeting(now), now.Sub(m.started).Seconds()*.5, .07, true)
	right := paint(cText, now.Format("15:04")) + paint(cHlHigh, " · ") + paint(cMuted, now.Format("Monday, 2 January"))
	push(hello + strings.Repeat(" ", max(iw-lipgloss.Width(hello)-lipgloss.Width(right), 1)) + right)
	push("")

	// Up next.
	push(m.heroCard(iw, now)...)
	push("")

	rest := h - len(out) - 1
	if rest < 6 {
		return finishDash(out, w, h)
	}

	// Three columns: today, the week ahead, the month + numbers.
	colGap := 3
	var widths []int
	var cols [][]string
	switch {
	case iw >= 108:
		a := iw*2/5 - colGap
		c := 30
		b := iw - a - c - 2*colGap
		widths = []int{a, b, c}
		cols = [][]string{m.dashToday(a, rest, now), m.dashWeek(b, now), m.dashSide(c, now)}
	case iw >= 72:
		a := iw*3/5 - colGap
		b := iw - a - colGap
		widths = []int{a, b}
		cols = [][]string{m.dashToday(a, rest, now), m.dashWeek(b, now)}
	default:
		widths = []int{iw}
		cols = [][]string{m.dashToday(iw, rest, now)}
	}
	body := joinCols(cols, widths, colGap, iw)
	if len(body) > rest-2 {
		body = body[:max(rest-2, 0)]
	}
	push(body...)

	// A one-line summary at the very bottom.
	for len(out) < h-1 {
		out = append(out, strings.Repeat(" ", w))
	}
	out = append(out, fit(strings.Repeat(" ", pad)+m.dashStrip(iw, now), w))
	return finishDash(out, w, h)
}

func finishDash(out []string, w, h int) []string {
	for len(out) < h {
		out = append(out, strings.Repeat(" ", w))
	}
	return out[:h]
}

// heroCard is the "up next" box: the event, when it starts, and a progress
// bar once it's running.
func (m *Model) heroCard(w int, now time.Time) []string {
	e := m.nextUp()
	if e == nil {
		body := []string{paint(cPine, ic.free+" ") + paint(cSubtle, "nothing on the calendar — the rest of the day is yours")}
		return frame(min(w, 120), cPine, segs(seg{ic.ok + " clear", cPine}),
			segs(seg{"a", cRose}, seg{" add something", cMuted}), body, m.started, now)
	}
	tint := m.tint(e.CalID)
	live := e.Live(now)
	cw := min(w, 120)
	inner := cw - 4

	title := paint(tint, "▐ ") + fg(cText).Bold(true).Render(ansiTrunc(e.Title(), inner-4))
	meta := &line{}
	meta.put("  ", lipgloss.NewStyle())
	if e.AllDay() {
		meta.put("all day", fg(cIris))
	} else {
		meta.put(Clock(e.StartTime())+" – "+Clock(e.EndTime()), fg(cSubtle))
		meta.put("  "+Dur(e.Duration()), fg(cHlHigh))
	}
	meta.put("  ·  ", fg(cHlHigh))
	meta.put(m.calName(e.CalID), fg(dim(tint, .2)))
	if e.Location != "" {
		meta.put("  "+ic.where+" "+ansiTrunc(e.Location, 28), fg(cMuted))
	}
	if n := len(e.Attendees); n > 1 {
		meta.put(fmt.Sprintf("  %s%d", ic.people, n), fg(cMuted))
	}
	body := []string{title, meta.done(inner)}

	if live {
		p := clamp(float64(now.Sub(e.StartTime())) / float64(e.Duration()))
		bw := max(inner-14, 8)
		fill := int(float64(bw) * p)
		bar := paint(cGold, strings.Repeat("━", fill)) + paint(cHlMed, strings.Repeat("━", bw-fill))
		left := time.Until(e.EndTime())
		body = append(body, "  "+bar+paint(cMuted, "  "+Dur(left)+" left"))
	} else if e.HangoutLink != "" {
		body = append(body, "  "+paint(cFoam, ic.video+" ")+paint(cRose, "o")+paint(cMuted, " to join"))
	}

	label, labelC := "up next", tint
	hint := segs(seg{Countdown(time.Until(e.StartTime())), cGold})
	if live {
		label, labelC = "happening now", cGold
		hint = segs(seg{"ends " + Clock(e.EndTime()), cGold})
	}
	return frame(cw, labelC, segs(seg{ic.now + " " + label, labelC}), hint, body, m.started, now)
}

// dashToday is the running order: today, tomorrow, then the rest of the
// week, filling whatever height the dashboard has to spare.
func (m *Model) dashToday(w, h int, now time.Time) []string {
	var out []string
	head := func(s, c string) {
		ln := &line{}
		ln.put(s+" ", fg(c).Bold(true))
		ln.put(strings.Repeat("─", max(w-ln.w, 0)), fg(cHlMed))
		out = append(out, ln.done(w))
	}
	sel := m.selected()
	focused := m.focus == paneMain
	day := func(n int, name, c string, allowEmpty bool) bool {
		d := today().AddDate(0, 0, n)
		es := m.on(d)
		if len(es) == 0 && !allowEmpty {
			return false
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		head(name, c)
		if len(es) == 0 {
			out = append(out, paint(cHlHigh, "  clear"))
			return true
		}
		for i, e := range es {
			if len(out) >= h-1 {
				out = append(out, paint(cHlHigh, fmt.Sprintf("  … %d more", len(es)-i)))
				return true
			}
			out = append(out, m.dashRow(e, focused && e == sel, w, now))
		}
		return true
	}
	day(0, "today", cIris, true)
	day(1, "tomorrow", cFoam, true)
	for n := 2; n < 7 && len(out) < h-3; n++ {
		d := today().AddDate(0, 0, n)
		day(n, strings.ToLower(d.Format("Monday")), cSubtle, false)
	}
	return out
}

// dashRow is one compact event line on the dashboard.
func (m *Model) dashRow(e *gcal.Event, sel bool, w int, now time.Time) string {
	ln := &line{}
	if sel {
		ln.bg = m.selBg(paneMain, now)
	}
	past := e.EndTime().Before(now)
	tint := m.tint(e.CalID)
	switch {
	case sel:
		ln.put("▎", fg(tint))
	case e.Live(now):
		ln.put(paintBlink(ic.now, now), lipgloss.NewStyle())
	default:
		ln.put(" ", lipgloss.NewStyle())
	}
	bar := "▐"
	if past || e.Free() {
		bar = "▕"
	}
	c := tint
	if past {
		c = cHlLow
	}
	if e.Task {
		bar, c = taskMark(e)
	}
	t := "all day"
	switch {
	case e.Task:
		t = "task"
	case !e.AllDay():
		t = Clock(e.StartTime())
	}
	ln.put(" "+bar+" ", fg(c))
	tc := cSubtle
	if past {
		tc = cHlLow
	} else if e.Live(now) {
		tc = cGold
	}
	ln.put(fmt.Sprintf("%-8s", t), fg(tc))
	st := fg(cText)
	switch {
	case e.RSVP() == gcal.RSVPNo || (e.Task && e.TaskDone):
		st = fg(cHlLow).Strikethrough(true)
	case e.Task:
		st = fg(cText)
	case past:
		st = fg(cHlHigh)
	case e.Free():
		st = fg(cSubtle)
	}
	badges := plainSegs(m.badges(e))
	ln.put(ansiTrunc(e.Title(), max(w-ln.w-lipgloss.Width(badges)-1, 4)), st)
	for _, b := range m.badges(e) {
		ln.put(b.s, fg(b.c))
	}
	return ln.done(w)
}

func paintBlink(s string, now time.Time) string {
	return paint(lerp(cGold, cRose, (1+sinWave(now, 1.8))/2), s)
}

// dashWeek is a bar per day: how booked it is, and how many events.
func (m *Model) dashWeek(w int, now time.Time) []string {
	var out []string
	ln := &line{}
	ln.put("week ahead ", fg(cIris).Bold(true))
	ln.put(strings.Repeat("─", max(w-ln.w, 0)), fg(cHlMed))
	out = append(out, ln.done(w))

	start := today()
	peak := 1.0
	for i := 0; i < 7; i++ {
		peak = maxF(peak, m.busyOn(start.AddDate(0, 0, i)))
	}
	bw := max(w-18, 6)
	for i := 0; i < 7; i++ {
		d := start.AddDate(0, 0, i)
		b := m.busyOn(d)
		n := len(m.on(d))
		fill := int(float64(bw) * b / peak)
		l := &line{}
		lblC := cSubtle
		if gcal.SameDay(d, now) {
			lblC = cGold
		} else if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			lblC = cHlHigh
		}
		l.put(" "+strings.ToLower(d.Format("Mon"))+" ", fg(lblC))
		l.put(strings.Repeat("▆", fill), fg(busyColor(b)))
		l.put(strings.Repeat("▁", max(bw-fill, 0)), fg(cHlLow))
		if b > 0 {
			l.put(fmt.Sprintf(" %4.1fh", b), fg(cMuted))
		} else if n > 0 {
			l.put(fmt.Sprintf(" %4d·", n), fg(cHlHigh))
		} else {
			l.put("     ·", fg(cHlLow))
		}
		out = append(out, l.done(w))
	}
	out = append(out, "")

	// Calendar legend with counts, so colours mean something.
	l2 := &line{}
	l2.put("calendars ", fg(cIris).Bold(true))
	l2.put(strings.Repeat("─", max(w-l2.w, 0)), fg(cHlMed))
	out = append(out, l2.done(w))
	for _, c := range m.cals {
		n, _ := m.counts(c.ID)
		l := &line{}
		mark, markC := ic.busy, m.tint(c.ID)
		nameC := cSubtle
		if !m.shown(c.ID) {
			mark, markC, nameC = ic.free, cHlLow, cHlLow
		}
		l.put(" "+mark+" ", fg(markC))
		l.put(ansiTrunc(c.Summary, max(w-10, 4)), fg(nameC))
		if n > 0 && m.shown(c.ID) {
			l.pad(max(w-5, 0))
			l.put(fmt.Sprintf("%4d", n), fg(cHlHigh))
		}
		out = append(out, l.done(w))
	}
	return out
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// dashSide is the mini month plus the numbers that fit beside it.
func (m *Model) dashSide(w int, now time.Time) []string {
	out := m.dashMonth(w, now)
	out = append(out, "")
	ln := &line{}
	ln.put("next 7 days ", fg(cIris).Bold(true))
	ln.put(strings.Repeat("─", max(w-ln.w, 0)), fg(cHlMed))
	out = append(out, ln.done(w))

	events, tasks, hours, meetings := 0, 0, 0.0, 0
	for i := 0; i < 7; i++ {
		d := today().AddDate(0, 0, i)
		ne, nt := m.countOn(d)
		events, tasks = events+ne, tasks+nt
		hours += m.busyOn(d)
		for _, e := range m.on(d) {
			if e.Meeting() {
				meetings++
			}
		}
	}
	stat := func(k, v, c string) {
		l := &line{}
		l.put(" "+k, fg(cMuted))
		l.pad(max(w-lipgloss.Width(v)-1, 0))
		l.put(v, fg(c))
		out = append(out, l.done(w))
	}
	stat("events", fmt.Sprint(events), cText)
	if tasks > 0 {
		stat("tasks due", fmt.Sprint(tasks), cGold)
	}
	stat("booked", fmt.Sprintf("%.1fh", hours), busyColor(hours/7))
	stat("with others", fmt.Sprint(meetings), cFoam)
	stat("free weekday hrs", fmt.Sprintf("%.0fh", maxF(0, 5*9-hours)), cPine)
	return out
}

// dashMonth is a compact month for the dashboard's right column; the
// calendar screen has its own, larger one.
func (m *Model) dashMonth(w int, now time.Time) []string {
	first := StartOfMonth(now)
	start := StartOfWeek(first)
	var out []string
	title := &line{}
	title.put(" "+first.Format("January 2006")+" ", fg(cIris).Bold(true))
	title.put(strings.Repeat("─", max(w-title.w, 0)), fg(cHlMed))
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
			d := start.AddDate(0, 0, row*7+col)
			st := fg(cSubtle)
			switch {
			case d.Month() != first.Month():
				st = fg(cHlLow)
			case gcal.SameDay(d, now):
				st = lipgloss.NewStyle().Foreground(lipgloss.Color(cBase)).
					Background(lipgloss.Color(cGold)).Bold(true)
			case len(m.on(d)) == 0:
				st = fg(cMuted)
			}
			ln.put(fmt.Sprintf("%2d", d.Day()), st)
			ln.put(dotFor(len(m.on(d))), fg(cHlHigh))
		}
		out = append(out, ln.done(w))
	}
	return out
}

// dashStrip is the single summary line pinned to the bottom.
func (m *Model) dashStrip(w int, now time.Time) string {
	ln := &line{}
	nev, ntask := m.countOn(today())
	b := m.busyOn(today())
	ln.put(ic.event+" ", fg(cIris))
	ln.put(fmt.Sprintf("%d event%s today", nev, plural(nev)), fg(cSubtle))
	if ntask > 0 {
		ln.put("  ·  ", fg(cHlHigh))
		ln.put(fmt.Sprintf("%d task%s due", ntask, plural(ntask)), fg(cGold))
	}
	ln.put("  ·  ", fg(cHlHigh))
	ln.put(fmt.Sprintf("%.1fh booked", b), fg(busyColor(b)))
	if s, ok := m.freeAfter(now, time.Hour); ok {
		ln.put("  ·  ", fg(cHlHigh))
		ln.put(ic.free+" ", fg(cPine))
		when := Clock(s)
		if !gcal.SameDay(s, now) {
			when = strings.ToLower(s.Format("Mon ")) + when
		}
		ln.put("next free hour "+when, fg(cMuted))
	}
	hints := paint(cRose, "gd") + paint(cHlHigh, " day  ") + paint(cRose, "gw") + paint(cHlHigh, " week  ") +
		paint(cRose, "gm") + paint(cHlHigh, " month  ") + paint(cRose, "?") + paint(cHlHigh, " keys")
	ln.pad(max(w-lipgloss.Width(hints), 0))
	ln.raw(hints)
	return ln.done(w)
}
