package ui

import (
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

// testHook lets tests read the view from inside the event loop.
var testHook func(m *Model, msg any) bool

func (m *Model) Update(msg tea.Msg) (tm tea.Model, cmd tea.Cmd) {
	defer func() {
		if tm == nil {
			tm = m
		}
	}()
	defer m.guard("update")
	return m.update(msg)
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if testHook != nil && testHook(m, msg) {
		return m, nil
	}
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height

	case tickMsg:
		m.ticking = false
		m.stepAnims(time.Time(msg))
		cmds = append(cmds, m.maybeRefresh())

	case minuteMsg:
		cmds = append(cmds, everyMinute())

	case autoSyncMsg:
		if m.mode == modeNormal && m.stable() {
			cmds = append(cmds, m.fetchCals())
		}
		cmds = append(cmds, autoSync())

	case tea.KeyMsg:
		cmds = append(cmds, m.key(msg))

	case calsMsg:
		m.fetching--
		if msg.err != nil {
			m.offline = true
			m.say(cLove, "✗ %v", msg.err)
		} else if !m.stable() {
			m.needRefresh = true
		} else {
			m.offline = false
			cmds = append(cmds, m.applyCals(msg.cals))
		}

	case eventsMsg:
		m.fetching--
		if msg.err != nil {
			m.offline = true
			m.say(cLove, "✗ %v", msg.err)
		} else if !m.stable() || !msg.from.Equal(m.from) || !msg.to.Equal(m.to) {
			// A stale window or a pending write: take the next round instead.
			if !m.stable() {
				m.needRefresh = true
			}
		} else {
			m.applyEvents(msg)
			if m.fetching == 0 {
				m.lastSync = time.Now()
				m.saveCache()
				if m.cursor == 0 {
					m.landCursor()
				}
			}
		}

	case tasksMsg:
		m.fetching--
		if msg.err != nil {
			// The calendar itself is fine without tasks, so this must not
			// become a nag: say it once per session, and say what to do
			// rather than quoting the HTTP error back.
			if !m.taskErr {
				m.say(cGold, "%s", taskErrMessage(msg.err))
			}
			m.taskErr = true
		} else if msg.from.Equal(m.from) && msg.to.Equal(m.to) {
			m.taskErr = false
			es := make([]*gcal.Event, 0, len(msg.events))
			for i := range msg.events {
				e := msg.events[i]
				es = append(es, &e)
			}
			m.events[gcal.TaskCalID] = es
			m.loaded[gcal.TaskCalID] = true
		}

	case opDoneMsg:
		m.pending--
		cmds = append(cmds, waitOp(m.results))
		if r, ok := msg.msg.(createdMsg); ok {
			m.onCreated(r)
		}
		if msg.err != nil {
			m.say(cLove, "✗ %s failed: %v", msg.desc, msg.err)
			m.needRefresh = true
		}
		if m.pending == 0 {
			m.lastSync = time.Now()
			if m.quit {
				m.saveCache()
				return m, tea.Quit
			}
		}
		cmds = append(cmds, m.maybeRefresh())

	case editorMsg:
		cmds = append(cmds, m.onEditor(msg))

	default:
		switch m.mode {
		case modeInsert, modeCommand, modeSearch, modePopup:
			var c tea.Cmd
			m.in, c = m.in.Update(msg)
			cmds = append(cmds, c)
		case modeNotes:
			var c tea.Cmd
			m.ta, c = m.ta.Update(msg)
			cmds = append(cmds, c)
		}
	}

	m.clamp()
	if !m.ticking && m.animating() {
		m.ticking = true
		cmds = append(cmds, tick())
	}
	return m, tea.Batch(cmds...)
}

// taskErrMessage turns a Tasks API failure into something worth acting on.
// By far the most common is a token minted before gcal started asking for the
// tasks scope, which only a fresh sign-in can fix.
func taskErrMessage(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "insufficient authentication scopes"):
		return "tasks need one more permission — quit, then run:  gcal auth"
	case strings.Contains(s, "has not been used in project"), strings.Contains(s, "it is disabled"):
		return "the Google Tasks API is not enabled on your Cloud project"
	case strings.Contains(s, "invalid_grant"), strings.Contains(s, "(401)"):
		return "sign-in expired — quit, then run:  gcal auth"
	}
	return "tasks unavailable: " + s
}

func (m *Model) clamp() {
	n := len(m.rows())
	if m.cursor >= n {
		m.cursor = n - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if nf := len(m.detailFields()); m.dfield >= nf {
		m.dfield = nf - 1
	}
	if m.dfield < 0 {
		m.dfield = 0
	}
	if m.view == viewDash {
		m.offset = 0
		return
	}
	// Vim-style scrolloff.
	h := m.bodyHeight()
	so := min(3, max(0, (h-1)/2))
	line := m.lineOf(m.cursor)
	end := line
	if rs := m.rows(); m.cursor < len(rs) {
		end += m.span(rs[m.cursor]) - 1
	}
	if end > m.offset+h-1-so {
		m.offset = end - h + 1 + so
	}
	if line < m.offset+so {
		m.offset = line - so
	}
	if total := m.lineCount(); m.offset > total-h {
		m.offset = total - h
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

func (m *Model) quitCmd(force bool) tea.Cmd {
	if m.pending > 0 && !force {
		m.quit = true
		return nil
	}
	m.saveCache()
	return tea.Quit
}

func (m *Model) key(k tea.KeyMsg) tea.Cmd {
	s := k.String()
	switch m.mode {
	case modeHelp:
		if s == "?" || s == "esc" || s == "q" || s == "enter" {
			m.mode = modeNormal
		}
		return nil
	case modeConfirm:
		p := m.pop
		m.closePopup()
		if s == "y" || s == "Y" || s == "enter" {
			return p.submit(m, "")
		}
		m.say(cMuted, "cancelled")
		return nil
	case modePopup:
		switch s {
		case "esc", "ctrl+c":
			m.closePopup()
			return nil
		case "enter":
			p, v := m.pop, m.in.Value()
			m.closePopup()
			return p.submit(m, v)
		case "tab", "shift+tab":
			if m.pop.tab != nil {
				m.pop.tab(m)
			}
			return nil
		}
		return m.feed(k)
	case modeNotes:
		switch s {
		case "esc":
			return m.commitNotes(true)
		case "ctrl+c":
			return m.commitNotes(false)
		}
		var c tea.Cmd
		m.ta, c = m.ta.Update(k)
		return c
	case modeInsert:
		switch s {
		case "esc", "ctrl+c":
			if m.ed.kind == editRename && s == "esc" {
				return m.commitEdit(false)
			}
			m.cancelEdit()
			return nil
		case "enter":
			return m.commitEdit(m.ed.kind == editNew)
		case "tab", "shift+tab":
			if m.ed.kind == editNew {
				m.flipDraft()
			}
			return nil
		}
		return m.feed(k)
	case modeCommand, modeSearch:
		return m.lineKey(k)
	case modeFind:
		return m.finderKey(k)
	}
	if m.quit && (s == "ctrl+c" || s == "q") {
		return m.quitCmd(true)
	}
	return m.normalKey(k)
}

func (m *Model) openLine(md mode, label, value string) {
	m.mode = md
	m.in.Width = max(m.w-len(label)-2, 8)
	m.in.Placeholder = ""
	m.in.SetValue(value)
	m.in.CursorEnd()
	m.in.Focus()
}

func (m *Model) lineKey(k tea.KeyMsg) tea.Cmd {
	s := k.String()
	md := m.mode
	switch {
	case s == "esc" || s == "ctrl+c" || (s == "backspace" && m.in.Value() == ""):
		m.mode = modeNormal
		m.in.Blur()
		if md == modeSearch {
			m.filter = ""
		}
		return nil
	case s == "enter":
		m.mode = modeNormal
		m.in.Blur()
		v := m.in.Value()
		if md == modeCommand {
			return m.command(v)
		}
		m.filter = v
		if v != "" {
			m.setFocus(paneMain)
			n := 0
			for _, r := range m.rows() {
				if r.e != nil {
					n++
				}
			}
			m.say(cRose, "%d match%s · esc to clear", n, map[bool]string{true: "", false: "es"}[n == 1])
		}
		return nil
	}
	c := m.feed(k)
	if md == modeSearch {
		m.filter = m.in.Value()
		m.cursor, m.offset = 0, 0
	}
	return c
}

// ---- the command line ----------------------------------------------------

func (m *Model) command(line string) tea.Cmd {
	line = strings.TrimSpace(line)
	if n, err := strconv.Atoi(line); err == nil {
		m.setFocus(paneMain)
		m.setCursor(n - 1)
		return nil
	}
	name, arg, _ := strings.Cut(line, " ")
	arg = strings.TrimSpace(arg)
	e := m.selected()
	switch name {
	case "":
		return nil
	case "q", "quit", "qa", "wq", "x", "wqa", "xa":
		return m.quitCmd(false)
	case "q!", "qa!":
		return m.quitCmd(true)
	case "w", "e", "e!", "sync", "refresh":
		m.say(cFoam, "syncing…")
		return tea.Batch(m.fetchCals(), m.fetchAllEvents())
	case "dash", "dashboard", "home":
		return m.setView(viewDash)
	case "cal", "calendar":
		return m.setView(viewCal)
	case "day", "d":
		if arg == "" {
			return m.pickDay(m.anchor)
		}
		d, ok := ParseDate(arg)
		if !ok || d.IsZero() {
			m.say(cLove, "can't read “%s” as a date", arg)
			return nil
		}
		return m.pickDay(d)
	case "all", "upcoming", "agenda":
		m.unpickDay()
	case "today", "t":
		return m.goToday()
	case "goto", "g", "jump":
		if arg == "" {
			m.gotoPopup()
			return nil
		}
		d, ok := ParseDate(arg)
		if !ok || d.IsZero() {
			m.say(cLove, "can't read “%s” as a date", arg)
			return nil
		}
		return m.gotoDay(d)
	case "new", "add":
		if arg == "" {
			m.compose(false)
			return nil
		}
		return m.quickAdd(arg)
	case "del", "delete", "rm":
		if e != nil {
			return m.remove(e, true)
		}
	case "when", "move", "resched", "reschedule":
		if e != nil {
			if arg == "" {
				m.whenPopup(e)
				return nil
			}
			return m.reschedule(e, arg)
		}
	case "len", "dur", "duration":
		if e != nil {
			if arg == "" {
				m.durPopup(e)
				return nil
			}
			return m.setDur(e, arg)
		}
	case "where", "loc", "location":
		if e != nil {
			if arg == "" {
				m.wherePopup(e)
				return nil
			}
			return m.patchStr(e.CalID, e.ID, "location", arg)
		}
	case "mv", "to":
		if e != nil {
			if arg == "" {
				m.calPopup(e)
				return nil
			}
			return m.moveToCal(e, m.matchCal(arg))
		}
	case "rsvp":
		if e != nil {
			switch strings.ToLower(arg) {
			case "yes", "y", "accept":
				return m.setRSVP(e, gcal.RSVPYes)
			case "no", "n", "decline":
				return m.setRSVP(e, gcal.RSVPNo)
			case "maybe", "m", "tentative":
				return m.setRSVP(e, gcal.RSVPMaybe)
			default:
				m.say(cMuted, "usage: :rsvp yes | no | maybe")
			}
		}
	case "busy", "free":
		if e != nil && (e.Free() == (name == "busy")) {
			return m.toggleBusy(e)
		}
	case "declined":
		m.showDeclined = !m.showDeclined
		m.say(cMuted, "declined events %s", map[bool]string{true: "shown", false: "hidden"}[m.showDeclined])
	case "open":
		if e != nil {
			m.openLink(e)
		}
	case "noh", "nohl", "nohlsearch":
		m.filter = ""
	case "help", "h":
		m.mode = modeHelp
	case "undo", "u":
		return m.doUndo()
	default:
		m.say(cLove, "E492: Not an editor command: %s", line)
	}
	return nil
}

// quickAdd creates an event from one line: "Lunch @tom 1pm 90m".
func (m *Model) quickAdd(text string) tea.Cmd {
	title, sp, ok := SplitQuickWhen(text)
	if !ok {
		// No "@" — try reading a time off the end anyway.
		if i := strings.LastIndex(text, " "); i > 0 {
			if s2, ok2 := ParseWhen(text[i+1:]); ok2 {
				title, sp, ok = strings.TrimSpace(text[:i]), s2, true
			}
		}
	}
	if !ok {
		d := m.curDay()
		sp = Span{Start: d.Add(9 * time.Hour), End: d.Add(10 * time.Hour)}
		title = text
	}
	c := m.writeCal()
	if c == nil {
		m.say(cGold, "no calendar you can write to")
		return nil
	}
	e, cmd := m.addEvent(c.ID, title, sp)
	if e != nil {
		m.say(m.tint(c.ID), "%s · %s %s", e.Title(), e.StartTime().Format("Mon Jan 2"), Range(e))
	}
	return cmd
}

// ---- normal mode ---------------------------------------------------------

func (m *Model) normalKey(k tea.KeyMsg) tea.Cmd {
	s := k.String()

	if len(s) == 1 && s[0] >= '0' && s[0] <= '9' && (s != "0" || m.count > 0) && m.keys == "" {
		m.count = min(m.count*10+int(s[0]-'0'), 9999)
		return nil
	}
	n := max(m.count, 1)
	hadCount := m.count > 0

	if m.keys != "" {
		combo := m.keys + s
		m.keys, m.count = "", 0
		return m.combo(combo, n, hadCount)
	}
	switch s {
	case "g", "d", "y", "c":
		m.keys, m.keysAt = s, time.Now()
		return nil
	}
	m.count = 0

	switch s {
	case "ctrl+c", "q":
		return m.quitCmd(false)
	case ":":
		m.openLine(modeCommand, ":", "")
		return nil
	case "/":
		m.openLine(modeSearch, "/", m.filter)
		m.setFocus(paneMain)
		return nil
	case "?":
		m.mode = modeHelp
		return nil
	case "F", "ctrl+p":
		m.openFinder()
		return nil
	case "R", "ctrl+r":
		m.say(cFoam, "syncing…")
		return tea.Batch(m.fetchCals(), m.fetchAllEvents())
	case "T":
		return m.goToday()
	case "H", "[":
		return m.shiftMonth(-n)
	case "L", "]":
		return m.shiftMonth(n)
	case "tab":
		m.cycleFocus(1)
		return nil
	case "shift+tab":
		m.cycleFocus(-1)
		return nil
	case "u":
		return m.doUndo()
	case "ctrl+g":
		m.gotoPopup()
		return nil
	}

	if m.view == viewDash {
		return m.dashKey(s, n)
	}
	switch m.focus {
	case paneMonth:
		return m.monthKey(s, n)
	case paneDetails:
		return m.detailsKey(s, n)
	}
	return m.mainKey(s, n, hadCount)
}

// cycleFocus walks the panes that are actually on screen.
func (m *Model) cycleFocus(d int) {
	if m.view == viewDash {
		return
	}
	mw, cw, dw := m.layout()
	var on []pane
	if mw > 0 || m.w < 70 {
		on = append(on, paneMonth)
	}
	if cw > 0 || m.w < 70 {
		on = append(on, paneMain)
	}
	if dw > 0 || m.w < 70 {
		on = append(on, paneDetails)
	}
	if len(on) == 0 {
		return
	}
	at := 0
	for i, p := range on {
		if p == m.focus {
			at = i
		}
	}
	m.setFocus(on[((at+d)%len(on)+len(on))%len(on)])
}

func (m *Model) combo(c string, n int, hadCount bool) tea.Cmd {
	e := m.selected()
	switch c {
	case "gg":
		if m.focus == paneDetails {
			m.dfield = 0
		} else {
			m.setCursor(map[bool]int{true: n - 1, false: 0}[hadCount])
		}
	case "gh":
		return m.toggleDash()
	case "gc":
		return m.setView(viewCal)
	case "gt":
		return m.moveDay(n)
	case "gT":
		return m.moveDay(-n)
	case "dd":
		if e != nil {
			return m.remove(e, true)
		}
	case "yy":
		if e != nil {
			m.yank(e)
		}
	case "cc":
		if e != nil {
			m.startRename(e, "", false)
		}
	}
	return nil
}

// monthKey drives the left column: h/l/j/k walk the grid a day or a week at a
// time, and Enter pins the day the middle pane shows.
func (m *Model) monthKey(s string, n int) tea.Cmd {
	switch s {
	case "h", "left":
		return m.moveDay(-n)
	case "l", "right":
		return m.moveDay(n)
	case "j", "down":
		return m.moveDay(7 * n)
	case "k", "up":
		return m.moveDay(-7 * n)
	case "ctrl+d", "pgdown":
		return m.shiftMonth(n)
	case "ctrl+u", "pgup":
		return m.shiftMonth(-n)
	case "gg":
		return m.gotoDay(StartOfMonth(m.anchor))
	case "G":
		return m.gotoDay(StartOfMonth(m.anchor).AddDate(0, 1, -1))
	case "enter", "space", " ":
		return m.pickDay(m.anchor)
	case "esc":
		m.unpickDay()
		return nil
	}
	return m.eventKey(s, n, m.selected())
}

// mainKey drives the middle column.
func (m *Model) mainKey(s string, n int, hadCount bool) tea.Cmd {
	e := m.selected()
	half := max(m.bodyHeight()/2, 1)
	switch s {
	case "j", "down":
		m.moveBy(n)
	case "k", "up":
		m.moveBy(-n)
	case "G":
		if hadCount {
			m.setCursor(n - 1)
		} else {
			m.setCursor(len(m.rows()) - 1)
		}
	case "ctrl+d":
		m.moveBy(half)
	case "ctrl+u":
		m.moveBy(-half)
	case "ctrl+f", "pgdown":
		m.moveBy(m.bodyHeight())
	case "ctrl+b", "pgup":
		m.moveBy(-m.bodyHeight())
	case "h", "left", "backspace":
		m.setFocus(paneMonth)
	case "l", "right", "enter":
		if sl, ok := m.curSlot(); ok && sl.e == nil {
			if sl.free {
				m.compose(false) // an empty hour: Enter means "put something here"
				return nil
			}
			if !sl.day.IsZero() {
				return m.pickDay(sl.day)
			}
		}
		m.enterDetails()
	case "esc":
		// Let the day go and fall back to the running list of what is ahead.
		if m.daySel {
			m.unpickDay()
			return nil
		}
		m.filter = ""
	}
	return m.eventKey(s, n, e)
}

// enterDetails moves into the preview pane, when there is one to move into.
func (m *Model) enterDetails() {
	if m.selected() == nil || !m.showDetails() {
		return
	}
	m.setFocus(paneDetails)
	m.dfield = 0
}

// dashKey is the dashboard: a short list and a way back.
func (m *Model) dashKey(s string, n int) tea.Cmd {
	switch s {
	case "j", "down":
		m.moveBy(n)
	case "k", "up":
		m.moveBy(-n)
	case "G":
		m.setCursor(len(m.rows()) - 1)
	case "esc":
		return m.setView(viewCal)
	case "l", "right", "enter":
		day := m.curDay()
		cmd := m.setView(viewCal)
		if c2 := m.pickDay(day); c2 != nil {
			cmd = tea.Batch(cmd, c2)
		}
		return cmd
	}
	return m.eventKey(s, n, m.selected())
}

// eventKey holds the actions that work on an event from any pane.
func (m *Model) eventKey(s string, n int, e *gcal.Event) tea.Cmd {
	switch s {
	case "a":
		m.compose(false)
		return nil
	case "A":
		m.compose(true)
		return nil
	case "p":
		return m.paste()
	}
	if e == nil {
		return nil
	}
	ro := func() bool {
		if e.Task {
			m.say(cGold, "%s is a task — edit it in gtask", e.Title())
			return true
		}
		if c := m.cal(e.CalID); c != nil && !c.Writable() {
			m.say(cGold, "%s is read-only", c.Summary)
			return true
		}
		return false
	}
	switch s {
	case "x", " ", "space":
		if ro() {
			return nil
		}
		return m.toggleBusy(e)
	case "r":
		if ro() {
			return nil
		}
		m.renamePopup(e)
	case "i", "I":
		if ro() {
			return nil
		}
		m.startRename(e, e.Summary, s == "I")
	case "S":
		if ro() {
			return nil
		}
		m.startRename(e, "", false)
	case "t":
		if ro() {
			return nil
		}
		m.whenPopup(e)
	case "s":
		if ro() {
			return nil
		}
		m.durPopup(e)
	case "@":
		if ro() {
			return nil
		}
		m.wherePopup(e)
	case "N":
		if ro() {
			return nil
		}
		m.startNotes(e)
	case "e":
		if ro() {
			return nil
		}
		return m.openEditor(e)
	case "J":
		if ro() {
			return nil
		}
		return m.nudge(e, time.Duration(n)*15*time.Minute)
	case "K":
		if ro() {
			return nil
		}
		return m.nudge(e, -time.Duration(n)*15*time.Minute)
	case "ctrl+a":
		if ro() {
			return nil
		}
		return m.toggleAllDay(e)
	case "M":
		if ro() {
			return nil
		}
		m.calPopup(e)
	case "v":
		return m.cycleRSVP(e)
	case "o":
		m.openLink(e)
	case "Y":
		m.yank(e)
	case "D":
		if ro() {
			return nil
		}
		return m.remove(e, true)
	}
	return nil
}

func (m *Model) detailsKey(s string, n int) tea.Cmd {
	e := m.selected()
	if e == nil {
		m.setFocus(paneMain)
		return nil
	}
	last := len(m.detailFields()) - 1
	switch s {
	case "j", "down":
		m.dfield = min(m.dfield+n, last)
		return nil
	case "k", "up":
		m.dfield = max(m.dfield-n, 0)
		return nil
	case "G":
		m.dfield = last
		return nil
	case "h", "left", "backspace", "esc":
		m.setFocus(paneMain)
		return nil
	case "enter", "l", "right":
		if e.Task {
			m.say(cGold, "%s is a task — edit it in gtask", e.Title())
			return nil
		}
		switch f := m.field(); {
		case f == fTitle:
			m.renamePopup(e)
		case f == fWhen:
			m.whenPopup(e)
		case f == fWhere:
			m.wherePopup(e)
		case f == fCal:
			m.calPopup(e)
		case f == fBusy:
			return m.toggleBusy(e)
		case f == fRSVP:
			return m.cycleRSVP(e)
		case f == fNotes:
			m.startNotes(e)
		case f >= fGuests:
			if g := m.guest(); g != nil {
				m.say(cFoam, "%s · %s", g.Email, rsvpWord(g.ResponseStatus))
			}
		}
		return nil
	}
	return m.eventKey(s, n, e)
}
