package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

func wrap(s string, w int) []string {
	if s == "" || w < 2 {
		return nil
	}
	var out []string
	for _, l := range strings.Split(lipgloss.NewStyle().Width(w).Render(s), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	return out
}

// detailFields lists the fields the selected event actually has, in order.
// m.dfield indexes into this, so the pane never focuses something invisible.
func (m *Model) detailFields() []int {
	e := m.selected()
	if e == nil {
		return nil
	}
	if e.Task {
		// Read-only, no times, no guests: a task is a due date and a note.
		return []int{fTitle, fWhen, fCal, fNotes}
	}
	out := []int{fTitle, fWhen, fWhere, fCal}
	if !e.AllDay() {
		out = append(out, fBusy)
	}
	if e.RSVP() != "" {
		out = append(out, fRSVP)
	}
	out = append(out, fNotes)
	for i := range e.Attendees {
		out = append(out, fGuests+i)
	}
	return out
}

// field returns which field id the details cursor is on.
func (m *Model) field() int {
	fs := m.detailFields()
	if m.dfield >= 0 && m.dfield < len(fs) {
		return fs[m.dfield]
	}
	return -1
}

// focusField puts the details cursor on a given field id, if it exists.
func (m *Model) focusField(id int) {
	for i, f := range m.detailFields() {
		if f == id {
			m.dfield = i
			return
		}
	}
}

// guest returns the attendee the cursor is on, if any.
func (m *Model) guest() *gcal.Attendee {
	e := m.selected()
	f := m.field()
	if e == nil || f < fGuests || f-fGuests >= len(e.Attendees) {
		return nil
	}
	return &e.Attendees[f-fGuests]
}

func (m *Model) colDetails(w, h int, now time.Time) []string {
	e := m.selected()
	focused := m.focus == paneDetails
	inner := w - 4
	var lines []string
	popupAt := 0
	fields := m.detailFields()
	at := -1
	if m.dfield >= 0 && m.dfield < len(fields) {
		at = fields[m.dfield]
	}

	// field renders a group of lines as one focusable item.
	field := func(id int, ls ...func(l *line)) {
		for _, f := range ls {
			ln := &line{}
			on := focused && id == at && id >= 0
			if on {
				ln.bg = m.selBg(paneDetails, now)
				ln.put("▎", fg(cIris))
				popupAt = len(lines) + 1
			} else {
				ln.put(" ", lipgloss.NewStyle())
			}
			ln.put(" ", lipgloss.NewStyle())
			f(ln)
			lines = append(lines, ln.done(w))
		}
	}
	blank := func() { lines = append(lines, strings.Repeat(" ", w)) }
	heading := func(name, extra string) {
		ln := &line{}
		ln.put("  "+name, fg(cIris).Bold(true))
		ln.put(extra, fg(cMuted))
		ln.put(" "+strings.Repeat("─", max(w-ln.w-3, 0)), fg(cHlMed))
		lines = append(lines, ln.done(w))
	}
	label := func(l *line, icon, k string) {
		l.put(icon+" ", fg(cMuted))
		l.put(fmt.Sprintf("%-9s", k), fg(cMuted))
	}

	switch {
	case m.mode == modeInsert && m.ed.kind == editNew:
		lines = append(lines, m.draftDetails(w, now)...)
	case e == nil:
		lines = append(lines, m.dayDetails(w, h, now)...)
	default:
		blank()
		// Title
		ts := fg(cText).Bold(true)
		if e.RSVP() == gcal.RSVPNo || (e.Task && e.TaskDone) {
			ts = fg(cMuted).Strikethrough(true)
		}
		var tl []func(l *line)
		for _, s := range wrap(e.Title(), inner) {
			s := s
			tl = append(tl, func(l *line) { l.put(s, ts) })
		}
		field(fTitle, tl...)
		blank()

		// When
		field(fWhen, func(l *line) {
			label(l, ic.due, "when")
			rel, c := RelDay(e.StartTime())
			l.put(e.StartTime().Format("Mon, Jan 2"), fg(c))
			l.put("  "+rel, fg(cMuted))
		}, func(l *line) {
			l.put(strings.Repeat(" ", 11), lipgloss.NewStyle())
			if e.Task {
				mark, c := taskMark(e)
				if e.TaskDone {
					l.put(mark+" done", fg(c))
				} else {
					l.put(mark+" not done yet", fg(c))
				}
				l.put("  ·  tasks have no time of day", fg(cHlHigh))
				return
			}
			if e.AllDay() {
				l.put("all day", fg(cIris))
				if e.Multi() {
					days := int(e.LastDay().Sub(gcal.Midnight(e.StartTime())).Hours()/24) + 1
					l.put(fmt.Sprintf(" · %d days", days), fg(cMuted))
				}
			} else {
				l.put(Clock(e.StartTime())+" – "+Clock(e.EndTime()), fg(cText))
				l.put("  "+Dur(e.Duration()), fg(cMuted))
			}
			if d := time.Until(e.StartTime()); e.Live(now) {
				l.put("  "+ic.now+" now", fg(cGold).Bold(true))
			} else if d > 0 && d < 12*time.Hour {
				l.put("  "+Countdown(d), fg(cGold))
			}
		})
		if e.RecurringID != "" {
			field(-1, func(l *line) { label(l, ic.repeat, "repeats"); l.put("part of a series", fg(cSubtle)) })
		}
		// Where
		field(fWhere, func(l *line) {
			label(l, ic.where, "where")
			switch {
			case e.Location != "":
				l.put(ansiTrunc(e.Location, inner-11), fg(cSubtle))
			case focused && at == fWhere:
				l.put("none  ⏎ to set", fg(cHlHigh))
			default:
				l.put("—", fg(cHlHigh))
			}
		})
		// Calendar, or for a task the list it came from
		field(fCal, func(l *line) {
			if e.Task {
				label(l, ic.notes, "list")
				l.put(ansiTrunc(e.TaskList, inner-11), fg(m.tint(e.CalID)))
				l.put("  via gtask", fg(cHlHigh))
				return
			}
			label(l, ic.cal, "calendar")
			l.put(ansiTrunc(m.calName(e.CalID), inner-11), fg(m.tint(e.CalID)))
			if c := m.cal(e.CalID); c != nil && !c.Writable() {
				l.put("  read-only", fg(cHlHigh))
			}
		})
		// Busy / free
		if !e.AllDay() {
			field(fBusy, func(l *line) {
				label(l, ic.ok, "shows as")
				if e.Free() {
					l.put(ic.free+" free", fg(cPine))
				} else {
					l.put(ic.busy+" busy", fg(cGold))
				}
			})
		}
		// RSVP
		if e.RSVP() != "" {
			field(fRSVP, func(l *line) {
				label(l, ic.people, "you")
				s := e.RSVP()
				l.put(rsvpMark(s)+" "+rsvpWord(s), fg(rsvpColor(s)))
				if focused && at == fRSVP {
					l.put("  ⏎ to change", fg(cMuted))
				}
			})
		}
		if u := ago(e.Updated); u != "" {
			field(-1, func(l *line) { label(l, ic.sync, "updated"); l.put(u, fg(cHlHigh)) })
		}
		blank()

		// Description
		heading(ic.notes+" description", "")
		switch {
		case m.mode == modeNotes:
			hint := segs(seg{"esc", cSubtle}, seg{" save  ", cMuted}, seg{"^c", cSubtle}, seg{" cancel", cMuted})
			card := frame(cardWidth(w), cIris, segs(seg{"editing", cIris}), hint,
				strings.Split(m.ta.View(), "\n"), m.notesAt, now)
			for _, c := range card {
				lines = append(lines, " "+c)
			}
		case e.Task && e.Description == "":
			field(fNotes, func(l *line) { l.put("—", fg(cHlHigh)) })
		case e.Description == "":
			field(fNotes, func(l *line) { l.put("empty — ⏎ to write", fg(cHlHigh)) })
		default:
			var nl []func(l *line)
			for _, s := range wrap(e.Description, inner) {
				s := s
				nl = append(nl, func(l *line) { l.put(s, fg(cSubtle)) })
			}
			field(fNotes, nl...)
		}

		// Guests
		if len(e.Attendees) > 0 {
			blank()
			yes := 0
			for _, a := range e.Attendees {
				if a.ResponseStatus == gcal.RSVPYes {
					yes++
				}
			}
			heading(ic.people+" guests", fmt.Sprintf("  %d/%d yes", yes, len(e.Attendees)))
			for i, a := range e.Attendees {
				a := a
				field(fGuests+i, func(l *line) {
					l.put(rsvpMark(a.ResponseStatus)+" ", fg(rsvpColor(a.ResponseStatus)))
					name := a.DisplayName
					if name == "" {
						name, _, _ = strings.Cut(a.Email, "@")
					}
					st := fg(cText)
					if a.ResponseStatus == gcal.RSVPNo {
						st = fg(cHlHigh).Strikethrough(true)
					} else if a.Self {
						st = fg(cRose)
					}
					l.put(ansiTrunc(name, inner-4), st)
					if a.Organizer {
						l.put(" ·host", fg(cHlHigh))
					}
				})
			}
		}
		if e.HangoutLink != "" {
			blank()
			field(-1, func(l *line) {
				l.put(ic.video+" ", fg(cFoam))
				l.put("o", fg(cRose))
				l.put(" to join the call", fg(cMuted))
			})
		}
	}

	// Fade the preview in when the selection changes.
	since := now.Sub(m.selAt)
	if since < 160*time.Millisecond && m.mode != modeNotes {
		p := easeOut(float64(since) / float64(160*time.Millisecond))
		for i := range lines {
			lines[i] = fit(paint(lerp(cHlMed, cSubtle, p), ansi.Strip(lines[i])), w)
		}
	}
	for i := range lines {
		lines[i] = fit(lines[i], w)
	}
	for len(lines) < h {
		lines = append(lines, strings.Repeat(" ", w))
	}
	lines = lines[:h]
	if m.pop != nil && m.pop.pane == paneDetails {
		lines = splice(lines, popupAt, m.popupCard(cardWidth(w), now), w, h)
	}
	return lines
}

func rsvpMark(s string) string {
	switch s {
	case gcal.RSVPYes:
		return ic.check
	case gcal.RSVPNo:
		return ic.cross
	case gcal.RSVPMaybe:
		return "?"
	}
	return ic.dot
}

// dayDetails is the right pane when the cursor is on a day rather than an
// event: what that day holds, and where the gaps are.
func (m *Model) dayDetails(w, h int, now time.Time) []string {
	d := m.curDay()
	inner := w - 4
	var out []string
	add := func(f func(l *line)) { out = append(out, (&line{}).doneWith(w, f)) }
	out = append(out, "")
	add(func(l *line) {
		l.put("  "+d.Format("Monday"), fg(cText).Bold(true))
		if rel, c := RelDay(d); rel == "today" || rel == "tomorrow" || rel == "yesterday" {
			l.put("  "+rel, fg(c))
		}
	})
	add(func(l *line) { l.put("  "+d.Format("2 January 2006"), fg(cMuted)) })
	out = append(out, "")

	es := m.on(d)
	busy := m.busyOn(d)
	add(func(l *line) {
		l.put("  "+ic.event+" ", fg(cIris))
		l.put(fmt.Sprintf("%d event%s", len(es), plural(len(es))), fg(cSubtle))
		if busy > 0 {
			l.put(fmt.Sprintf("  ·  %.1fh booked", busy), fg(busyColor(busy)))
		}
	})
	if busy > 0 {
		bw := max(inner-2, 6)
		fill := min(int(float64(bw)*busy/10), bw)
		add(func(l *line) {
			l.put("  "+strings.Repeat("━", fill), fg(busyColor(busy)))
			l.put(strings.Repeat("━", bw-fill), fg(cHlLow))
		})
	}
	out = append(out, "")
	add(func(l *line) {
		l.put("  schedule ", fg(cIris).Bold(true))
		l.put(strings.Repeat("─", max(w-l.w-3, 0)), fg(cHlMed))
	})
	room := max(h-len(out)-6, 1)
	for i, e := range es {
		if i == room {
			add(func(l *line) { l.put(fmt.Sprintf("  … %d more", len(es)-room), fg(cHlHigh)) })
			break
		}
		e := e
		add(func(l *line) {
			l.put("  ▐ ", fg(m.tint(e.CalID)))
			t := "all day"
			if !e.AllDay() {
				t = Clock(e.StartTime())
			}
			l.put(fmt.Sprintf("%-8s", t), fg(cHlHigh))
			l.put(ansiTrunc(e.Title(), max(inner-10, 4)), fg(cSubtle))
		})
	}
	if len(es) == 0 {
		add(func(l *line) { l.put("  nothing scheduled", fg(cHlHigh)) })
	}
	out = append(out, "")
	if slot, ok := m.freeAfter(maxTime(d.Add(9*time.Hour), now), time.Hour); ok && gcal.SameDay(slot, d) {
		add(func(l *line) {
			l.put("  "+ic.free+" ", fg(cPine))
			l.put("next free hour "+Clock(slot), fg(cMuted))
		})
	}
	add(func(l *line) { l.put("  a ", fg(cRose)); l.put("new event on this day", fg(cMuted)) })
	return out
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// draftDetails previews the event being typed.
func (m *Model) draftDetails(w int, now time.Time) []string {
	title, sp, ok := SplitQuickWhen(m.in.Value())
	if !ok {
		sp = m.draftSpan()
	}
	color := m.draftColor()
	if m.ed.from != "" {
		color = glide(m.ed.from, color, m.ed.fromAt, now)
	}
	inner := w - 4
	var out []string
	add := func(f func(l *line)) { out = append(out, (&line{}).doneWith(w, f)) }
	out = append(out, "")
	kind := "new event"
	if sp.AllDay {
		kind = "new all-day event"
	}
	add(func(l *line) { l.put("  "+ic.add+" ", fg(color)); l.put(kind, fg(color).Bold(true)) })
	out = append(out, "")
	if strings.TrimSpace(title) == "" {
		add(func(l *line) { l.put("  untitled", fg(cHlHigh).Italic(true)) })
	} else {
		for _, s := range wrap(title, inner) {
			s := s
			add(func(l *line) { l.put("  "+s, fg(cText).Bold(true)) })
		}
	}
	out = append(out, "")
	label := func(l *line, icon, k string) {
		l.put("  "+icon+" ", fg(cMuted))
		l.put(fmt.Sprintf("%-9s", k), fg(cMuted))
	}
	add(func(l *line) {
		label(l, ic.due, "when")
		rel, c := RelDay(sp.Start)
		l.put(sp.Start.Format("Mon, Jan 2"), m.chipStyle(c, now))
		l.put("  "+rel, fg(cMuted))
	})
	add(func(l *line) {
		l.put(strings.Repeat(" ", 13), lipgloss.NewStyle())
		if sp.AllDay {
			l.put("all day", m.chipStyle(cIris, now))
		} else {
			l.put(Clock(sp.Start)+" – "+Clock(sp.End), m.chipStyle(cText, now))
			l.put("  "+Dur(sp.Dur()), fg(cMuted))
		}
	})
	if c := m.cal(m.ed.calID); c != nil {
		add(func(l *line) { label(l, ic.cal, "calendar"); l.put(ansiTrunc(c.Summary, inner-11), fg(m.tint(c.ID))) })
	}
	// Warn about anything it would land on top of.
	if !sp.AllDay {
		var clash []string
		for _, e := range m.between(sp.Start, sp.End) {
			if !e.AllDay() && !e.Free() {
				clash = append(clash, e.Title())
			}
		}
		if len(clash) > 0 {
			out = append(out, "")
			add(func(l *line) {
				l.put("  "+ic.warn+" ", fg(cGold))
				l.put("overlaps "+ansiTrunc(strings.Join(clash, ", "), inner-12), fg(cGold))
			})
		}
	}
	return out
}

// chipStyle fades a value in alongside the card's hint chip.
func (m *Model) chipStyle(c string, now time.Time) lipgloss.Style {
	return fg(lerp(cHlMed, c, easeOut(float64(now.Sub(m.hintAt))/float64(chipLife))))
}
