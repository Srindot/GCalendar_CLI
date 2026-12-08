package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

// ---- where each slot lands on screen -------------------------------------

// lineOf is the line a slot starts on, which is what scrolling works in.
// Every slot is one line; only the composer's card is taller.
func (m *Model) lineOf(i int) int {
	rs := m.rows()
	n := 0
	for j := 0; j < i && j < len(rs); j++ {
		n += m.span(rs[j])
	}
	return n
}

func (m *Model) lineCount() int { return m.lineOf(len(m.rows())) }

// ---- one event, one line -------------------------------------------------

// taskMark is the checkbox a task carries in place of a calendar colour bar.
func taskMark(e *gcal.Event) (string, string) {
	if e.TaskDone {
		return ic.check, cPine
	}
	return ic.free, cGold
}

// timeCell renders an event's clock column in a fixed width. A task has a due
// date but never a time, so it says so rather than claiming the whole day.
func timeCell(e *gcal.Event, w int) (string, string) {
	if e.Task {
		return fit("task", w), cGold
	}
	if e.AllDay() {
		return fit("all day", w), cIris
	}
	s := Clock(e.StartTime())
	full := s + "–" + Clock(e.EndTime())
	if lipgloss.Width(full) <= w {
		return fit(full, w), cSubtle
	}
	return fit(s, w), cSubtle
}

// badges are the little marks after a title: guests, a call, a place, notes.
func (m *Model) badges(e *gcal.Event) []seg {
	var out []seg
	if e.HangoutLink != "" {
		out = append(out, seg{" " + ic.video, cFoam})
	}
	if n := len(e.Attendees); n > 1 {
		out = append(out, seg{fmt.Sprintf(" %s%d", ic.people, n), cSubtle})
	}
	if e.Location != "" {
		out = append(out, seg{" " + ic.where, cMuted})
	}
	if e.RecurringID != "" {
		out = append(out, seg{" " + ic.repeat, cHlHigh})
	}
	if e.Description != "" {
		out = append(out, seg{" " + ic.notes, cHlHigh})
	}
	return out
}

// eventRow draws one event. timeW of 0 leaves the clock column out.
func (m *Model) eventRow(s slot, sel bool, w, timeW int, now time.Time) string {
	e := s.e
	focused := m.focus == paneMain
	ln := &line{}
	if sel {
		ln.bg = m.selBg(paneMain, now)
	}
	tint := m.tint(e.CalID)

	switch {
	case sel && focused:
		ln.put("▎", fg(tint))
	case m.trail[e.ID] != (time.Time{}) && focused:
		p := clamp(float64(now.Sub(m.trail[e.ID])) / float64(trailLife))
		ln.put([]string{"▎", "▏", "▏", " "}[min(int(p*4), 3)], fg(lerp(tint, cHlLow, p)))
	default:
		ln.put(" ", lipgloss.NewStyle())
	}

	// The calendar's colour bar; hollow when the event doesn't block time.
	// A task shows a checkbox there instead -- it is a thing to do, not a
	// stretch of time, and it should never look like one.
	bar, barC := "▐", tint
	live := e.Live(now) && !e.Task
	switch {
	case e.Task:
		bar, barC = taskMark(e)
	case e.RSVP() == gcal.RSVPNo:
		bar, barC = "▕", cHlHigh
	case e.Free():
		bar, barC = "▕", dim(tint, .45)
	case live:
		// A gentle pulse while it's happening.
		barC = lerp(tint, cText, (1+sinWave(now, 2.2))/2)
	}
	ln.put(" "+bar+" ", fg(barC))

	if timeW > 0 {
		tc, tcColor := timeCell(e, timeW)
		if live {
			tcColor = cGold
		} else if e.EndTime().Before(now) {
			tcColor = cHlHigh
		}
		ln.put(tc+" ", fg(tcColor))
	}

	badges := m.badges(e)
	calName := ""
	if !m.daySel && w >= 54 {
		// For a task the list it came from is the useful label, not "Tasks".
		name := m.calName(e.CalID)
		if e.Task && e.TaskList != "" {
			name = e.TaskList
		}
		calName = ansiTrunc(name, 14)
	}
	right := plainSegs(badges)
	if calName != "" {
		right += "  " + calName + " "
	}

	base := fg(cText)
	switch {
	case e.Task && e.TaskDone:
		base = fg(cMuted).Strikethrough(true)
	case e.Task:
		base = fg(cText)
	case e.RSVP() == gcal.RSVPNo:
		base = fg(cHlHigh).Strikethrough(true)
	case e.EndTime().Before(now):
		base = fg(cMuted)
	case e.Free():
		base = fg(cSubtle)
	}
	if sel && focused {
		base = base.Bold(true)
	}
	if live {
		base = base.Bold(true)
	}

	title := e.Title()
	avail := w - ln.w - lipgloss.Width(right) - 1
	title = ansiTrunc(title, max(avail, 4))
	segments := m.highlight(title, base)

	if a := m.anims[e.ID]; a != nil {
		p := a.progress(now)
		runes := []rune(title)
		switch a.kind {
		case animDelete:
			k := int((1 - easeInOut(p)) * float64(len(runes)))
			segments = []segment{{string(runes[:k]), fg(lerp(cText, cLove, p*2))}}
			bar, barC, badges, calName = "▕", lerp(cLove, cHlMed, easeInOut(p)), nil, ""
		case animFlash:
			c := lerp(cGold, cText, easeOut(p))
			segments = []segment{{title, fg(c).Bold(p < .5)}}
		}
	}

	for _, sg := range segments {
		ln.put(sg.s, sg.st)
	}
	for _, b := range badges {
		ln.put(b.s, fg(b.c))
	}
	if calName != "" {
		ln.pad(max(w-lipgloss.Width(calName)-2, 1))
		ln.put(" "+calName+" ", fg(dim(tint, .25)))
	}
	return ln.done(w)
}

type segment struct {
	s  string
	st lipgloss.Style
}

// highlight splits s around the filter match so it can be underlined.
func (m *Model) highlight(s string, base lipgloss.Style) []segment {
	if m.filter == "" {
		return []segment{{s, base}}
	}
	i := strings.Index(strings.ToLower(s), strings.ToLower(m.filter))
	if i < 0 || len(strings.ToLower(s)) != len(s) {
		return []segment{{s, base}}
	}
	j := i + len(m.filter)
	return []segment{{s[:i], base}, {s[i:j], fg(cGold).Bold(true).Underline(true)}, {s[j:], base}}
}

// sinWave is a −1..1 oscillation with the given period in seconds.
func sinWave(now time.Time, period float64) float64 {
	return math.Sin(float64(now.UnixMilli()) / 1000 * 2 * math.Pi / period)
}

// ---- agenda --------------------------------------------------------------

func (m *Model) agendaColumn(w, h int, now time.Time) []string {
	rs := m.rows()
	timeW := 11
	if !use24 {
		timeW = 13
	}
	if w < 52 {
		timeW = 6
		if !use24 {
			timeW = 7
		}
	}
	var all []string
	for i, s := range rs {
		switch {
		case s.draft:
			all = append(all, m.eventCard(w, now)...)
		case s.hdr:
			all = append(all, m.dayHeading(s, i == m.cursor, w, now))
		default:
			all = append(all, m.eventRow(s, i == m.cursor, w, timeW, now))
		}
	}
	if len(all) == 0 {
		all = m.emptyGrid(w, h, now)
	}
	return m.scrollList(all, w, h, now)
}

// dayHeading is the rule that separates days in the agenda.
func (m *Model) dayHeading(s slot, sel bool, w int, now time.Time) string {
	ln := &line{}
	if sel {
		ln.bg = m.selBg(paneMain, now)
	}
	today := gcal.SameDay(s.day, now)
	c, nameC := cHlMed, cSubtle
	if today {
		c, nameC = cGold, cGold
	}
	ln.put(" ", lipgloss.NewStyle())
	ln.put(s.day.Format("Mon 2 Jan"), fg(nameC).Bold(today))
	if rel, rc := RelDay(s.day); rel == "today" || rel == "tomorrow" {
		ln.put("  "+rel, fg(rc))
	}
	busy := m.busyOn(s.day)
	meta := ""
	if busy > 0 {
		meta = fmt.Sprintf("%.1fh", busy)
	}
	ln.put(" "+strings.Repeat("─", max(w-ln.w-len(meta)-3, 0))+" ", fg(c))
	if meta != "" {
		ln.put(meta+" ", fg(busyColor(busy)))
	}
	return ln.done(w)
}

func (m *Model) emptyGrid(w, h int, now time.Time) []string {
	var msg []string
	switch {
	case !m.anyLoaded():
		msg = []string{spin(now) + paint(cSubtle, " loading")}
	case m.filter != "":
		msg = []string{paint(cMuted, "nothing matches “"+m.filter+"”")}
	default:
		msg = []string{wave("✿  nothing scheduled", now.Sub(m.started).Seconds()*.3, .08, false), "",
			paint(cRose, "a") + paint(cMuted, "  new event"),
			paint(cRose, "T") + paint(cMuted, "  jump to today")}
	}
	out := make([]string, max((h-len(msg))/2-1, 0))
	for _, l := range msg {
		out = append(out, strings.Repeat(" ", max((w-lipgloss.Width(l))/2, 0))+l)
	}
	for i := range out {
		out[i] = fit(out[i], w)
	}
	return out
}

func (m *Model) anyLoaded() bool {
	for _, c := range m.cals {
		if m.loaded[c.ID] {
			return true
		}
	}
	return false
}

// ---- day timeline -------------------------------------------------------

// hourLabel is the left rail's clock column.
func hourLabel(h int) string {
	if use24 {
		return fmt.Sprintf("%02d", h)
	}
	return fmt.Sprintf("%4s", strings.ToLower(time.Date(2000, 1, 1, h, 0, 0, 0, time.Local).Format("3pm")))
}

func railWidth() int {
	if use24 {
		return 5 // " 09 |"
	}
	return 7
}

// freeRow is an empty hour: quiet when you are not on it, an invitation when
// you are. This is what makes the rail worth its space -- it is somewhere to
// put the cursor, not a decoration.
func (m *Model) freeRow(s slot, sel bool, w int, now time.Time) string {
	live := gcal.SameDay(s.day, now) && now.Hour() == s.hour
	focused := m.focus == paneMain
	ln := &line{}
	if sel {
		ln.bg = m.selBg(paneMain, now)
	}
	labelC, railC := cHlHigh, cHlLow
	switch {
	case sel && focused:
		labelC, railC = cRose, cHlMed
	case live:
		labelC, railC = cGold, cGold
	}
	if sel && focused {
		ln.put("▎", fg(cRose))
	} else {
		ln.put(" ", lipgloss.NewStyle())
	}
	ln.put(hourLabel(s.hour)+" ", fg(labelC))
	ln.put("│", fg(railC))

	switch {
	case sel && focused:
		ln.put("  "+ic.add+" ", fg(cRose))
		ln.put("new event at "+Clock(s.day.Add(time.Duration(s.hour)*time.Hour)), fg(cMuted))
	case live:
		// The now line crosses the rail where the clock actually is.
		rest := max(w-ln.w, 0)
		at := now.Minute() * rest / 60
		ln.put(strings.Repeat("─", at)+ic.now, fg(lerp(cGold, cHlMed, .3)))
		ln.put(strings.Repeat("─", max(rest-at-lipgloss.Width(ic.now), 0)), fg(lerp(cGold, cHlLow, .6)))
	}
	return ln.done(w)
}

// dayColumn draws the rail: all-day things on top, then hour by hour.
func (m *Model) dayColumn(w, h int, now time.Time) []string {
	rs := m.rows()
	rail := railWidth()
	timeW := 11
	if !use24 {
		timeW = 13
	}
	if w-rail < 46 {
		timeW = 6
	}

	var all []string
	ruled := false
	for i, s := range rs {
		sel := i == m.cursor
		onRail := s.free || (s.e != nil && !s.e.AllDay())
		// One rule, where the all-day band ends and the clock begins.
		if onRail && !ruled {
			if len(all) > 0 {
				all = append(all, paint(cHlMed, strings.Repeat("─", w)))
			}
			ruled = true
		}
		switch {
		case s.draft:
			all = append(all, m.eventCard(w, now)...)
		case s.free:
			all = append(all, m.freeRow(s, sel, w, now))
		case s.e != nil && s.e.AllDay():
			all = append(all, m.eventRow(s, sel, w, 0, now))
		default:
			all = append(all, m.hourRow(s, sel, w, rail, timeW, now))
		}
	}
	if len(all) == 0 {
		all = m.emptyGrid(w, h, now)
	}
	return m.scrollList(all, w, h, now)
}

// hourRow is an event sitting on the rail, with its hour shown once.
func (m *Model) hourRow(s slot, sel bool, w, rail, timeW int, now time.Time) string {
	live := gcal.SameDay(s.day, now) && now.Hour() == s.hour
	// Only the first event in an hour carries the label.
	label := hourLabel(s.hour)
	rs := m.rows()
	for i, o := range rs {
		if o.e == s.e {
			if i > 0 && rs[i-1].e != nil && rs[i-1].hour == s.hour {
				label = strings.Repeat(" ", len(label))
			}
			break
		}
	}
	ln := &line{}
	labelC, railC := cMuted, cHlLow
	if live {
		labelC, railC = cGold, cGold
	}
	ln.put(" "+label+" ", fg(labelC))
	ln.put("│", fg(railC))
	row := m.eventRow(s, sel, w-ln.w, timeW, now)
	if s.cols > 1 && s.col > 0 {
		pad := min(s.col*2, max(w-ln.w-20, 0))
		row = paint(cHlHigh, "╎") + strings.Repeat(" ", max(pad-1, 0)) +
			ansiTrunc(row, max(w-ln.w-pad, 4))
	}
	ln.raw(row)
	return ln.done(w)
}
