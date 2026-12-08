package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/muesli/termenv"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

// ---- moving through time -------------------------------------------------

// setView flips between the calendar and the dashboard.
func (m *Model) setView(v view) tea.Cmd {
	if v == m.view {
		return nil
	}
	m.view, m.viewAt = v, time.Now()
	m.cursor, m.offset = 0, 0
	if v == viewCal {
		m.setFocus(paneMain)
	}
	m.landCursor()
	return m.ensureWindow()
}

func (m *Model) toggleDash() tea.Cmd {
	if m.view == viewDash {
		return m.setView(viewCal)
	}
	return m.setView(viewDash)
}

// pickDay fixes the middle pane on one day's hours.
func (m *Model) pickDay(d time.Time) tea.Cmd {
	m.anchor, m.daySel, m.viewAt = gcal.Midnight(d), true, time.Now()
	m.cursor, m.offset = 0, 0
	m.setFocus(paneMain)
	m.landCursor()
	return m.ensureWindow()
}

// unpickDay lets the middle pane go back to listing everything ahead.
func (m *Model) unpickDay() {
	if !m.daySel {
		return
	}
	sel := ""
	if e := m.selected(); e != nil {
		sel = e.ID
	}
	m.daySel, m.viewAt = false, time.Now()
	m.cursor, m.offset = 0, 0
	if sel == "" || !m.selectID(sel) {
		m.landCursor()
	}
}

// landCursor picks a sensible starting row: the next thing that has not
// finished yet, otherwise the first row.
func (m *Model) landCursor() {
	rs := m.rows()
	if len(rs) == 0 {
		m.cursor = 0
		return
	}
	now := time.Now()
	for i, s := range rs {
		if s.e != nil && s.e.EndTime().After(now) {
			m.setCursor(i)
			return
		}
	}
	m.setCursor(0)
	if rs[0].hdr {
		m.moveBy(1)
	}
}

// shiftMonth moves the month pane, carrying the cursor's day-of-month along.
func (m *Model) shiftMonth(n int) tea.Cmd {
	day := m.anchor.Day()
	first := StartOfMonth(m.anchor).AddDate(0, n, 0)
	last := first.AddDate(0, 1, -1).Day()
	m.anchor = first.AddDate(0, 0, min(day, last)-1)
	m.viewAt = time.Now()
	if m.daySel {
		m.cursor, m.offset = 0, 0
		m.landCursor()
	}
	return m.ensureWindow()
}

// moveDay walks the month grid by n days, rolling into neighbouring months.
func (m *Model) moveDay(n int) tea.Cmd {
	m.anchor = gcal.Midnight(m.anchor).AddDate(0, 0, n)
	m.viewAt = time.Now()
	if m.daySel {
		m.cursor, m.offset = 0, 0
		m.landCursor()
	}
	return m.ensureWindow()
}

func (m *Model) gotoDay(d time.Time) tea.Cmd {
	m.anchor, m.viewAt = gcal.Midnight(d), time.Now()
	m.offset = 0
	cmd := m.ensureWindow()
	m.landCursor()
	return cmd
}

func (m *Model) goToday() tea.Cmd {
	cmd := m.gotoDay(today())
	m.say(cGold, "today · %s", DayLabel(today()))
	return cmd
}

func (m *Model) setFocus(p pane) {
	if m.focus != p {
		m.focus, m.focusAt = p, time.Now()
	}
}

func (m *Model) pushUndo(desc string, do func(m *Model) tea.Cmd) {
	m.undo = append(m.undo, undoEntry{desc, do})
	if len(m.undo) > 200 {
		m.undo = m.undo[1:]
	}
}

func (m *Model) say(color, format string, a ...any) {
	m.toast = &toast{text: sprintf(format, a...), color: color, at: time.Now()}
}

func (m *Model) doUndo() tea.Cmd {
	if len(m.undo) == 0 {
		m.say(cMuted, "already at oldest change")
		return nil
	}
	u := m.undo[len(m.undo)-1]
	m.undo = m.undo[:len(m.undo)-1]
	m.say(cIris, "↶ undo %s", u.desc)
	return u.do(m)
}

// ---- creating ------------------------------------------------------------

// compose opens the new-event card on the day under the cursor.
func (m *Model) compose(allDay bool) {
	if m.writeCal() == nil {
		m.say(cGold, "no calendar you can write to")
		return
	}
	day := m.curDay()
	if gcal.SameDay(day, time.Now()) {
		day = today()
	}
	// On the hour rail the cursor already says when: four o'clock means four
	// o'clock, no typing required.
	hour := -1
	if m.daySel && m.view == viewCal {
		if s, ok := m.curSlot(); ok && s.hour >= 0 {
			hour = s.hour
			if s.e != nil && !s.e.AllDay() {
				// Standing on an event means "after this one".
				if end := s.e.EndTime(); gcal.SameDay(end, day) && end.Minute() == 0 {
					hour = end.Hour()
				} else if gcal.SameDay(end, day) {
					hour = min(end.Hour()+1, 23)
				}
			}
		}
	}
	m.ed = edit{kind: editNew, calID: m.writeCal().ID, at: time.Now(), day: day,
		hour: hour, allDay: allDay, back: m.focus}
	m.setFocus(paneMain)
	ph := "what's happening?  ·  end with @3pm, @tom 9:30-10:45"
	if allDay {
		ph = "all-day event"
	}
	m.beginInput("", ph)
	m.cursorToDraft()
}

func (m *Model) beginInput(value, placeholder string) {
	m.mode = modeInsert
	m.in.Placeholder = placeholder
	m.in.SetValue(value)
	m.in.Width = 1 << 12 // inputView does the scrolling
	m.in.Focus()
	m.in.CursorEnd()
	m.typedAt, m.hintKey, m.hintAt = time.Time{}, "", time.Now()
}

func (m *Model) cursorToDraft() {
	for i, s := range m.rows() {
		if s.draft {
			m.cursor = i
		}
	}
}

// flipDraft toggles the composer between timed and all-day.
func (m *Model) flipDraft() {
	m.ed.from, m.ed.fromAt = m.draftColor(), time.Now()
	m.ed.allDay = !m.ed.allDay
	m.cursorToDraft()
}

func (m *Model) draftColor() string {
	switch {
	case m.ed.kind == editRename:
		return cFoam
	case m.ed.allDay:
		return cIris
	}
	return cRose
}

func (m *Model) startRename(e *gcal.Event, value string, atStart bool) {
	m.ed = edit{kind: editRename, calID: e.CalID, eventID: e.ID, at: time.Now(), day: gcal.Midnight(e.StartTime())}
	m.beginInput(value, "new title")
	if atStart {
		m.in.CursorStart()
	}
}

// commitEdit finishes insert mode; more=true keeps the composer open.
func (m *Model) commitEdit(more bool) tea.Cmd {
	ed, val := m.ed, strings.TrimSpace(m.in.Value())
	m.ed, m.mode = edit{}, modeNormal
	m.in.Blur()
	switch ed.kind {
	case editNew:
		if val == "" {
			m.setCursor(m.cursor)
			if ed.back == paneDetails {
				m.setFocus(paneDetails)
			}
			return nil
		}
		title, sp, ok := SplitQuickWhen(val)
		if !ok {
			m.ed = ed // draftSpan reads it
			sp = m.draftSpan()
			m.ed = edit{}
		}
		if ed.allDay && !sp.AllDay {
			d := gcal.Midnight(sp.Start)
			sp = Span{Start: d, End: d.AddDate(0, 0, 1), AllDay: true}
		}
		e, cmd := m.addEvent(ed.calID, title, sp)
		if e != nil {
			when := Range(e)
			if !gcal.SameDay(e.StartTime(), ed.day) || sp.AllDay {
				when = e.StartTime().Format("Mon Jan 2") + " · " + when
			}
			m.say(m.tint(ed.calID), "%s added · %s", e.Title(), when)
			if more {
				next := -1
				if !e.AllDay() {
					next = min(e.EndTime().Hour(), 23)
				}
				m.ed = edit{kind: editNew, calID: ed.calID, at: time.Now(),
					day: gcal.Midnight(e.StartTime()), hour: next, allDay: ed.allDay, made: e.ID}
				m.beginInput("", m.in.Placeholder)
				m.cursorToDraft()
			} else if ed.back == paneDetails {
				m.setFocus(paneDetails)
			}
		}
		return cmd
	case editRename:
		return m.rename(ed.calID, ed.eventID, val)
	}
	return nil
}

func (m *Model) cancelEdit() {
	ed := m.ed
	m.ed, m.mode = edit{}, modeNormal
	m.in.Blur()
	// Leaving the composer should land on whatever it last created, not on
	// whichever row happens to slide into the draft's place.
	if ed.made == "" || !m.selectID(ed.made) {
		m.setCursor(m.cursor)
	}
	if ed.back == paneDetails {
		m.setFocus(paneDetails)
	}
}

// addEvent creates an event locally (instantly) and queues it for Google.
func (m *Model) addEvent(calID, title string, sp Span) (*gcal.Event, tea.Cmd) {
	if sp.Zero() {
		return nil, nil
	}
	e := &gcal.Event{
		ID: m.localID(), Summary: title, Status: gcal.StatusConfirmed, CalID: m.ids.get(calID),
		Created: time.Now().UTC().Format(time.RFC3339), Updated: time.Now().UTC().Format(time.RFC3339),
	}
	setSpan(e, sp)
	m.addLocal(calID, e)
	m.startAnim(e.ID, animFlash, 900*time.Millisecond, nil)
	cmd := m.enqueue(opInsert(calID, e.ID, *e))
	id := e.ID
	m.pushUndo("add", func(m *Model) tea.Cmd {
		if e := m.find(calID, id); e != nil {
			return m.remove(e, false)
		}
		return nil
	})
	m.anchor = minTime(m.anchor, gcal.Midnight(sp.Start))
	if !m.selectID(e.ID) {
		m.gotoDay(sp.Start)
		m.selectID(e.ID)
	}
	return e, cmd
}

func setSpan(e *gcal.Event, sp Span) {
	if sp.AllDay {
		e.Start, e.End = gcal.Day(sp.Start), gcal.Day(sp.End)
		return
	}
	e.Start, e.End = gcal.Timed(sp.Start), gcal.Timed(sp.End)
}

// ---- changing ------------------------------------------------------------

// patch applies a field change locally and queues it for Google.
func (m *Model) patch(calID, id string, patch map[string]any) tea.Cmd {
	e := m.find(calID, id)
	if e == nil {
		return nil
	}
	for k, v := range patch {
		s, _ := v.(string)
		switch k {
		case "summary":
			e.Summary = s
		case "description":
			e.Description = s
		case "location":
			e.Location = s
		case "transparency":
			e.Transparency = s
		case "status":
			e.Status = s
		}
	}
	e.Updated = time.Now().UTC().Format(time.RFC3339)
	m.startAnim(e.ID, animFlash, 700*time.Millisecond, nil)
	return m.enqueue(opPatch(calID, id, patch))
}

// patchStr sets one string field; "" clears it.
func (m *Model) patchStr(calID, id, field, val string) tea.Cmd {
	var v any = val
	if val == "" {
		v = nil
	}
	return m.patch(calID, id, map[string]any{field: v})
}

func (m *Model) rename(calID, id, val string) tea.Cmd {
	e := m.find(calID, id)
	val = strings.TrimSpace(val)
	if e == nil || val == "" || val == e.Summary {
		return nil
	}
	old := e.Summary
	m.pushUndo("rename", func(m *Model) tea.Cmd { return m.patchStr(calID, id, "summary", old) })
	return m.patchStr(calID, id, "summary", val)
}

// reschedule moves an event, keeping its length unless the expression gives
// an explicit end or duration.
func (m *Model) reschedule(e *gcal.Event, expr string) tea.Cmd {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil
	}
	sp, ok := ParseWhen(expr)
	if !ok {
		m.say(cLove, "can't read “%s” — try tom 3pm, fri 9:30-10:45, +2d", expr)
		return nil
	}
	dur := e.Duration()
	// A plain date keeps the clock time; a plain time keeps the length.
	if sp.AllDay && !e.AllDay() {
		s := e.StartTime()
		sp = Span{Start: gcal.Midnight(sp.Start).Add(time.Duration(s.Hour())*time.Hour + time.Duration(s.Minute())*time.Minute)}
		sp.End = sp.Start.Add(dur)
	} else if !sp.AllDay && sp.Dur() == defaultDur && dur != defaultDur && !strings.Contains(expr, "-") {
		sp.End = sp.Start.Add(dur)
	}
	return m.applySpan(e, sp, "reschedule")
}

// setDur changes how long an event lasts, keeping its start.
func (m *Model) setDur(e *gcal.Event, expr string) tea.Cmd {
	d, ok := ParseDur(expr)
	if !ok {
		m.say(cLove, "can't read “%s” as a length — try 30m, 1h, 1h30", expr)
		return nil
	}
	if e.AllDay() {
		days := max(int((d+23*time.Hour)/(24*time.Hour)), 1)
		s := gcal.Midnight(e.StartTime())
		return m.applySpan(e, Span{Start: s, End: s.AddDate(0, 0, days), AllDay: true}, "length")
	}
	return m.applySpan(e, Span{Start: e.StartTime(), End: e.StartTime().Add(d)}, "length")
}

// nudge shifts an event by d without touching its length.
func (m *Model) nudge(e *gcal.Event, d time.Duration) tea.Cmd {
	if e.AllDay() {
		days := int(d / (24 * time.Hour))
		if days == 0 {
			days = sign(int(d))
		}
		s := gcal.Midnight(e.StartTime()).AddDate(0, 0, days)
		return m.applySpan(e, Span{Start: s, End: s.AddDate(0, 0, int(e.EndTime().Sub(gcal.Midnight(e.StartTime())).Hours()/24)), AllDay: true}, "move")
	}
	return m.applySpan(e, Span{Start: e.StartTime().Add(d), End: e.EndTime().Add(d)}, "move")
}

// toggleAllDay turns a timed event into an all-day one and back.
func (m *Model) toggleAllDay(e *gcal.Event) tea.Cmd {
	if e.AllDay() {
		s := gcal.Midnight(e.StartTime()).Add(9 * time.Hour)
		return m.applySpan(e, Span{Start: s, End: s.Add(time.Hour)}, "all-day")
	}
	d := gcal.Midnight(e.StartTime())
	return m.applySpan(e, Span{Start: d, End: d.AddDate(0, 0, 1), AllDay: true}, "all-day")
}

// applySpan writes a new start/end both locally and on the server.
func (m *Model) applySpan(e *gcal.Event, sp Span, what string) tea.Cmd {
	if sp.Zero() || !sp.End.After(sp.Start) {
		m.say(cLove, "that would end before it starts")
		return nil
	}
	calID, id := e.CalID, e.ID
	oldStart, oldEnd := e.Start, e.End
	m.pushUndo(what, func(m *Model) tea.Cmd {
		if e := m.find(calID, id); e != nil {
			e.Start, e.End = oldStart, oldEnd
			return m.enqueue(opPatch(calID, id, map[string]any{"start": oldStart, "end": oldEnd}))
		}
		return nil
	})
	setSpan(e, sp)
	e.Updated = time.Now().UTC().Format(time.RFC3339)
	m.startAnim(e.ID, animFlash, 700*time.Millisecond, nil)
	m.anchor = minTime(m.anchor, gcal.Midnight(sp.Start))
	cmd := m.enqueue(opPatch(calID, id, map[string]any{"start": e.Start, "end": e.End}))
	if !m.selectID(id) {
		m.gotoDay(sp.Start)
		m.selectID(id)
	}
	rel, _ := RelDay(sp.Start)
	m.say(m.tint(calID), "%s · %s %s", e.Title(), rel, Range(e))
	return cmd
}

// toggleBusy flips whether the event blocks time.
func (m *Model) toggleBusy(e *gcal.Event) tea.Cmd {
	val := "transparent"
	if e.Free() {
		val = "opaque"
	}
	calID, id, old := e.CalID, e.ID, e.Transparency
	m.pushUndo("busy/free", func(m *Model) tea.Cmd { return m.patch(calID, id, map[string]any{"transparency": old}) })
	if val == "transparent" {
		m.say(cPine, "%s no longer blocks time", e.Title())
	} else {
		m.say(cGold, "%s blocks time", e.Title())
	}
	return m.patch(calID, id, map[string]any{"transparency": val})
}

// setRSVP answers an invitation.
func (m *Model) setRSVP(e *gcal.Event, status string) tea.Cmd {
	if e.RSVP() == "" {
		m.say(cMuted, "you're not an invitee on this one")
		return nil
	}
	as := append([]gcal.Attendee(nil), e.Attendees...)
	old := e.RSVP()
	for i := range as {
		if as[i].Self {
			as[i].ResponseStatus = status
		}
	}
	e.Attendees = as
	calID, id := e.CalID, e.ID
	m.pushUndo("rsvp", func(m *Model) tea.Cmd {
		if e := m.find(calID, id); e != nil {
			return m.setRSVP(e, old)
		}
		return nil
	})
	m.startAnim(e.ID, animFlash, 600*time.Millisecond, nil)
	m.say(rsvpColor(status), "replied %s to %s", rsvpWord(status), e.Title())
	return m.enqueue(opPatch(calID, id, map[string]any{"attendees": gcal.WritableAttendees(as)}))
}

func (m *Model) cycleRSVP(e *gcal.Event) tea.Cmd {
	switch e.RSVP() {
	case gcal.RSVPYes:
		return m.setRSVP(e, gcal.RSVPMaybe)
	case gcal.RSVPMaybe:
		return m.setRSVP(e, gcal.RSVPNo)
	default:
		return m.setRSVP(e, gcal.RSVPYes)
	}
}

func rsvpWord(s string) string {
	switch s {
	case gcal.RSVPYes:
		return "yes"
	case gcal.RSVPNo:
		return "no"
	case gcal.RSVPMaybe:
		return "maybe"
	}
	return "nothing yet"
}

func rsvpColor(s string) string {
	switch s {
	case gcal.RSVPYes:
		return cPine
	case gcal.RSVPNo:
		return cLove
	case gcal.RSVPMaybe:
		return cGold
	}
	return cSubtle
}

// ---- removing, copying ---------------------------------------------------

func (m *Model) remove(e *gcal.Event, withUndo bool) tea.Cmd {
	if a := m.anims[e.ID]; a != nil && a.kind == animDelete {
		return nil
	}
	if e.Task {
		m.say(cGold, "%s is a task — delete it in gtask", e.Title())
		return nil
	}
	if c := m.cal(e.CalID); c != nil && !c.Writable() {
		m.say(cGold, "%s is read-only", c.Summary)
		return nil
	}
	calID, id := e.CalID, e.ID
	saved := *e
	m.startAnim(id, animDelete, 320*time.Millisecond, func(m *Model) { m.removeLocal(calID, id) })
	if withUndo {
		m.reg = &saved
		m.pushUndo("delete", func(m *Model) tea.Cmd {
			_, cmd := m.addEvent(calID, saved.Summary, spanOfEvent(&saved))
			return cmd
		})
		m.say(cLove, "deleted %s", e.Title())
	}
	return m.enqueue(opDelete(calID, id))
}

func spanOfEvent(e *gcal.Event) Span {
	return Span{Start: e.StartTime(), End: e.EndTime(), AllDay: e.AllDay()}
}

func (m *Model) yank(e *gcal.Event) {
	c := *e
	// A pasted copy is a real event, never a second task.
	c.Task, c.TaskList, c.TaskDone, c.CalID = false, "", false, ""
	c.Transparency = ""
	m.reg = &c
	termenv.DefaultOutput().Copy(e.Title() + " — " + e.StartTime().Format("Mon 2 Jan") + " " + Range(e))
	m.say(cFoam, "yanked “%s”", e.Title())
}

// paste drops the register's event onto the day under the cursor, keeping
// its time of day and length.
func (m *Model) paste() tea.Cmd {
	if m.reg == nil {
		m.say(cMuted, "register is empty")
		return nil
	}
	cal := m.writeCal()
	if cal == nil {
		return nil
	}
	src := m.reg
	day := m.curDay()
	sp := spanOfEvent(src)
	off := sp.Start.Sub(gcal.Midnight(sp.Start))
	ln := sp.Dur()
	sp.Start = day.Add(off)
	sp.End = sp.Start.Add(ln)
	e, cmd := m.addEvent(cal.ID, src.Summary, sp)
	if e != nil {
		e.Description, e.Location = src.Description, src.Location
		m.say(cFoam, "pasted %s · %s", e.Title(), DayLabel(day))
	}
	return cmd
}

// moveToCal hands an event to a different calendar.
func (m *Model) moveToCal(e *gcal.Event, dest *gcal.Calendar) tea.Cmd {
	if dest == nil || dest.ID == e.CalID {
		return nil
	}
	if !dest.Writable() {
		m.say(cGold, "%s is read-only", dest.Summary)
		return nil
	}
	src, id := e.CalID, e.ID
	m.removeLocal(src, id)
	e.CalID = dest.ID
	m.addLocal(dest.ID, e)
	m.startAnim(id, animFlash, 700*time.Millisecond, nil)
	m.pushUndo("move calendar", func(m *Model) tea.Cmd {
		if e := m.find(dest.ID, id); e != nil {
			if c := m.cal(src); c != nil {
				return m.moveToCal(e, c)
			}
		}
		return nil
	})
	m.say(m.tint(dest.ID), "%s → %s", e.Title(), dest.Summary)
	return m.enqueue(opMoveCal(src, id, dest.ID))
}

// ---- $EDITOR -------------------------------------------------------------

func (m *Model) openEditor(e *gcal.Event) tea.Cmd {
	f, err := os.CreateTemp("", "gcal-*.md")
	if err != nil {
		m.say(cLove, "%v", err)
		return nil
	}
	fmt.Fprintf(f, "%s\n\n%s", e.Summary, e.Description)
	f.Close()
	ed := os.Getenv("VISUAL")
	if ed == "" {
		ed = os.Getenv("EDITOR")
	}
	if ed == "" {
		ed = "nvim"
	}
	calID, id, path := e.CalID, e.ID, f.Name()
	c := exec.Command("sh", "-c", ed+` "$1"`, "gcal", path)
	return tea.ExecProcess(c, func(err error) tea.Msg { return editorMsg{calID, id, path, err} })
}

func (m *Model) onEditor(msg editorMsg) tea.Cmd {
	defer os.Remove(msg.path)
	if msg.err != nil {
		m.say(cLove, "editor: %v", msg.err)
		return nil
	}
	b, err := os.ReadFile(msg.path)
	e := m.find(msg.calID, msg.eventID)
	if err != nil || e == nil {
		return nil
	}
	title, notes, _ := strings.Cut(strings.TrimRight(string(b), "\n"), "\n")
	title, notes = strings.TrimSpace(title), strings.Trim(notes, "\n")
	if title == "" {
		m.say(cGold, "empty title — nothing changed")
		return nil
	}
	if title == e.Summary && notes == e.Description {
		return nil
	}
	calID, id, ot, on := msg.calID, e.ID, e.Summary, e.Description
	m.pushUndo("edit", func(m *Model) tea.Cmd {
		m.patchStr(calID, id, "summary", ot)
		return m.patchStr(calID, id, "description", on)
	})
	m.patchStr(calID, id, "summary", title)
	m.patchStr(calID, id, "description", notes)
	m.say(cFoam, "saved")
	return nil
}

// ---- inline description editor -------------------------------------------

func (m *Model) startNotes(e *gcal.Event) {
	m.notesFor = [2]string{e.CalID, e.ID}
	m.mode = modeNotes
	m.setFocus(paneDetails)
	m.focusField(fNotes)
	m.ta.SetValue(e.Description)
	m.ta.Focus()
	m.ta.SetWidth(max(cardWidth(m.paneWidth(paneDetails))-4, 10))
	m.ta.SetHeight(max(m.bodyHeight()-14, 3))
	m.notesAt = time.Now()
}

func (m *Model) commitNotes(save bool) tea.Cmd {
	m.mode = modeNormal
	m.ta.Blur()
	calID, id := m.notesFor[0], m.notesFor[1]
	e := m.find(calID, id)
	if !save || e == nil {
		return nil
	}
	val := strings.TrimRight(m.ta.Value(), "\n ")
	if val == e.Description {
		return nil
	}
	old := e.Description
	m.pushUndo("description", func(m *Model) tea.Cmd { return m.patchStr(calID, id, "description", old) })
	m.say(cFoam, "description saved")
	return m.patchStr(calID, id, "description", val)
}

// ---- opening in a browser ------------------------------------------------

// Opener is how the UI launches a URL; main wires in the platform's opener.
var Opener = func(string) {}

func (m *Model) openLink(e *gcal.Event) {
	url := e.HangoutLink
	what := "meeting link"
	if url == "" {
		url, what = e.HTMLLink, "in Google Calendar"
	}
	if url == "" {
		m.say(cMuted, "nothing to open on this event")
		return
	}
	Opener(url)
	m.say(cFoam, "opening %s", what)
}
