package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func spin(now time.Time) string {
	i := int(now.UnixMilli()/80) % len(spinner)
	return paint(gradient(shimmer, float64(now.UnixMilli())/1800), spinner[i])
}

func ansiTrunc(s string, w int) string { return ansi.Truncate(s, max(w, 0), "…") }

// fit truncates or pads s to exactly w cells.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	if pad := w - lipgloss.Width(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

// line builds one row of a column. When bg is set, every segment (and the
// padding) carries it, so the highlight spans the full width like yazi's.
type line struct {
	bg string
	sb strings.Builder
	w  int
}

func (l *line) put(s string, st lipgloss.Style) {
	if s == "" {
		return
	}
	if l.bg != "" {
		st = st.Background(lipgloss.Color(l.bg))
	}
	l.sb.WriteString(st.Render(s))
	l.w += lipgloss.Width(s)
}

func (l *line) raw(s string) {
	l.sb.WriteString(s)
	l.w += lipgloss.Width(s)
}

func (l *line) pad(to int) {
	if l.w < to {
		l.put(strings.Repeat(" ", to-l.w), lipgloss.NewStyle())
	}
}

func (l *line) done(w int) string {
	l.pad(w)
	return ansi.Truncate(l.sb.String(), w, "")
}

func (l *line) doneWith(w int, f func(l *line)) string { f(l); return l.done(w) }

func blankLines(n, w int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = strings.Repeat(" ", w)
	}
	return out
}

// ---- layout --------------------------------------------------------------

// layout splits the width into the month, the day (or agenda) and the
// preview. The month column is a fixed 24: it only ever holds seven
// three-cell days, and more would steal room the schedule needs.
const monthW = 24

func (m *Model) layout() (mw, cw, dw int) {
	if m.view == viewDash {
		return 0, m.w, 0
	}
	switch {
	case m.w >= 104:
		mw = monthW
		dw = max(32, (m.w-mw-2)*2/5)
		cw = m.w - mw - dw - 2
	case m.w >= 70:
		mw = monthW
		cw = m.w - mw - 1
		if m.focus == paneDetails {
			dw, cw = cw, 0
		}
	default:
		switch m.focus {
		case paneMonth:
			mw = m.w
		case paneDetails:
			dw = m.w
		default:
			cw = m.w
		}
	}
	return
}

func (m *Model) showDetails() bool { _, _, dw := m.layout(); return dw > 0 }

// bodyHeight is the number of rows in the columns.
func (m *Model) bodyHeight() int { return max(m.h-3, 1) }

// span is how many lines a slot takes; the composer's card takes three.
func (m *Model) span(s slot) int {
	if s.draft {
		return 3
	}
	return 1
}

// selBg is the highlight behind the hovered row; it brightens as a pane gains focus.
func (m *Model) selBg(p pane, now time.Time) string {
	t := easeOut(float64(now.Sub(m.focusAt)) / float64(focusLife))
	if m.focus == p {
		return lerp(cHlLow, cHlMed, t)
	}
	return lerp(cHlMed, cHlLow, t)
}

// cascade fades + slides rows in one after another after a view change.
func cascade(s string, i int, since time.Duration, w int) string {
	p := clamp(float64(since-time.Duration(min(i, 24))*16*time.Millisecond) / float64(200*time.Millisecond))
	if p >= 1 {
		return s
	}
	shift := int((1 - easeOut(p)) * 6)
	plain := ansi.Strip(s)
	return fit(strings.Repeat(" ", shift)+paint(lerp(cHlMed, cSubtle, p), plain), w)
}

// View always returns exactly m.h lines of exactly m.w cells. Anything taller
// makes the terminal scroll and the top of the UI vanishes, so clamp here no
// matter what the panes produced.
func (m *Model) View() (out string) {
	if m.w == 0 || m.h == 0 {
		return ""
	}
	s := func() (s string) {
		defer m.guard("view")
		return m.render()
	}()
	ls := strings.Split(s, "\n")
	if len(ls) > m.h {
		ls = ls[:m.h]
	}
	for len(ls) < m.h {
		ls = append(ls, "")
	}
	for i, l := range ls {
		ls[i] = fit(l, m.w)
	}
	return strings.Join(ls, "\n")
}

func (m *Model) render() string {
	now := time.Now()
	if len(m.cals) == 0 {
		return m.splash(now)
	}
	h := m.bodyHeight()
	var body []string
	switch {
	case m.mode == modeHelp:
		body = strings.Split(lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, m.help()), "\n")
	case m.view == viewDash:
		body = m.dashboard(m.w, h, now)
	default:
		mw, gw, dw := m.layout()
		var cols [][]string
		if mw > 0 {
			cols = append(cols, m.colMonth(mw, h, now))
		}
		if gw > 0 {
			cols = append(cols, m.colMain(gw, h, now))
		}
		if dw > 0 {
			cols = append(cols, m.colDetails(dw, h, now))
		}
		sep := paint(cHlMed, "│")
		for i := 0; i < h; i++ {
			parts := make([]string, len(cols))
			for c := range cols {
				parts[c] = cols[c][i]
			}
			body = append(body, strings.Join(parts, sep))
		}
	}
	if m.keys != "" {
		body = m.whichKey(body, now)
	}
	if m.mode == modeFind && m.fd != nil {
		body = m.finderOverlay(body, now)
	}
	return fit(m.header(now), m.w) + "\n" + strings.Join(body, "\n") + "\n" +
		fit(m.statusLine(), m.w) + "\n" + fit(m.cmdLine(now), m.w)
}

func (m *Model) busy() bool { return m.pending+m.fetching > 0 }

// periodLabel names the stretch of time the view is showing.
func (m *Model) periodLabel() string {
	if m.view == viewDash {
		return time.Now().Format("Monday, 2 January")
	}
	if m.daySel {
		return m.anchor.Format("Monday, 2 January")
	}
	return "upcoming from " + m.anchor.Format("2 Jan")
}

// header: logo, then a yazi-like breadcrumb, then sync state on the right.
func (m *Model) header(now time.Time) string {
	phase := 0.0
	if m.busy() || now.Sub(m.started) < introLife {
		phase = now.Sub(m.started).Seconds() * .9
	}
	left := wave(" ✿ gcal", phase, .09, true)
	left += paint(cHlHigh, "  ") + paint(cText, m.periodLabel())
	if e := m.selected(); e != nil && m.focus != paneMonth {
		left += paint(cHlHigh, " / ") + paint(m.tint(e.CalID), ansiTrunc(e.Title(), 36))
	}
	var right string
	switch {
	case m.quit:
		right = spin(now) + paint(cGold, fmt.Sprintf(" saving %d change%s", m.pending, plural(m.pending)))
	case m.busy():
		right = spin(now) + paint(cFoam, " syncing")
	case m.offline:
		right = paint(cLove, ic.off+" offline")
	case !m.lastSync.IsZero():
		right = paint(cPine, ic.ok) + paint(cMuted, " synced "+ago(m.lastSync.UTC().Format(time.RFC3339)))
	}
	if m.demo {
		right = paint(cGold, "demo") + paint(cHlHigh, " · ") + right
	}
	right += " "
	left = ansiTrunc(left, m.w-lipgloss.Width(right)-1)
	return left + strings.Repeat(" ", max(m.w-lipgloss.Width(left)-lipgloss.Width(right), 1)) + right
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// ---- middle column -------------------------------------------------------

// colMain is the middle: one day's hours when a day is picked, otherwise
// everything still to come.
func (m *Model) colMain(w, h int, now time.Time) []string {
	hdr := &line{}
	if m.daySel {
		hdr.put(" "+m.anchor.Format("Monday, 2 January"), fg(cText).Bold(true))
		if rel, c := RelDay(m.anchor); rel == "today" || rel == "tomorrow" || rel == "yesterday" {
			hdr.put("  "+rel, fg(c))
		}
	} else {
		hdr.put(" upcoming", fg(cIris).Bold(true))
		hdr.put("  from "+m.anchor.Format("2 Jan"), fg(cMuted))
	}
	hdr.put(" "+strings.Repeat("─", max(w-hdr.w-2, 0)), fg(cHlMed))

	body := max(h-1, 1)
	var rest []string
	if m.daySel {
		rest = m.dayColumn(w, body, now)
	} else {
		rest = m.agendaColumn(w, body, now)
	}
	return append([]string{fit(hdr.done(w), w)}, rest...)
}

// scrollList turns a tall list of rendered lines into one screenful, with a
// scrollbar thumb and the view-change cascade.
func (m *Model) scrollList(all []string, w, h int, now time.Time) []string {
	lines := make([]string, 0, h)
	since := now.Sub(m.viewAt)
	for i := m.offset; i < len(all) && len(lines) < h; i++ {
		lines = append(lines, cascade(all[i], i-m.offset, since, w))
	}
	for len(lines) < h {
		lines = append(lines, strings.Repeat(" ", w))
	}
	if total := len(all); total > h {
		size := max(1, h*h/total)
		top := m.offset * (h - size) / max(total-h, 1)
		for i := top; i < top+size && i < h; i++ {
			lines[i] = ansi.Truncate(lines[i], w-1, "") + paint(cHlHigh, "▐")
		}
	}
	if m.pop != nil && m.pop.pane == paneMain {
		y := m.lineOf(m.cursor) - m.offset + 1
		lines = splice(lines, y, m.popupCard(cardWidth(w), now), w, h)
	}
	return lines
}

// eventCard draws the composer in place in the list.
func (m *Model) eventCard(w int, now time.Time) []string {
	color := m.draftColor()
	if m.ed.from != "" {
		color = glide(m.ed.from, color, m.ed.fromAt, now)
	}
	cw := w - 2
	kind := ic.add + " new event"
	if m.ed.allDay {
		kind = ic.allDay + " new all-day event"
	}
	body := paint(color, ic.event+" ") + m.inputView(cw-6, true, m.in.Placeholder, now)
	out := frame(cw, color, segs(seg{kind, color}), m.chip(m.cardHint(), now), []string{body}, m.ed.at, now)
	for i := range out {
		out[i] = fit(" "+out[i], w)
	}
	return out
}

// ---- status + command line -----------------------------------------------

var modeInfo = map[mode][2]string{
	modeNormal:  {"NOR", cIris},
	modeInsert:  {"INS", cFoam},
	modeCommand: {"CMD", cGold},
	modeSearch:  {"FILTER", cRose},
	modePopup:   {"INPUT", cRose},
	modeConfirm: {"CONFIRM", cLove},
	modeNotes:   {"NOTES", cFoam},
	modeHelp:    {"HELP", cPine},
	modeFind:    {"SEARCH", cIris},
}

func (m *Model) statusLine() string {
	mi := modeInfo[m.mode]
	c := mi[1]
	if m.mode == modePopup && m.pop != nil {
		c = m.pop.color
	}
	on := func(fgc, bgc string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(fgc)).Background(lipgloss.Color(bgc))
	}
	pill := on(cBase, c).Bold(true).Render(" " + mi[0] + " ")
	left := paint(c, ic.capL) + pill
	what := "upcoming"
	switch {
	case m.view == viewDash:
		what = "dashboard"
	case m.daySel:
		what = strings.ToLower(m.anchor.Format("Mon 2 Jan"))
	}
	left += on(c, cHlMed).Render(ic.capR) + on(cText, cHlMed).Render(" "+what+" ") + paint(cHlMed, ic.capR)

	day := m.curDay()
	busy := m.busyOn(day)
	left += paint(cMuted, fmt.Sprintf(" %d event%s", len(m.on(day)), plural(len(m.on(day)))))
	if busy > 0 {
		left += paint(cHlHigh, " · ") + paint(busyColor(busy), fmt.Sprintf("%.1fh booked", busy))
	}
	if m.pending > 0 {
		left += paint(cGold, fmt.Sprintf("  ↑%d", m.pending))
	}
	if m.filter != "" {
		left += paint(cRose, "  /"+m.filter)
	}

	var right string
	if sc := m.showcmd(); sc != "" {
		right += paint(cGold, sc) + "  "
	}
	right += paint(cMuted, "? help  ")
	n := len(m.rows())
	pos, pct := "0/0", "All"
	if n > 0 {
		pos = fmt.Sprintf("%d/%d", m.cursor+1, n)
		h := m.bodyHeight()
		switch total := m.lineCount(); {
		case total <= h:
			pct = "All"
		case m.offset == 0:
			pct = "Top"
		case m.offset >= total-h:
			pct = "Bot"
		default:
			pct = fmt.Sprintf("%d%%", m.offset*100/max(total-h, 1))
		}
	}
	right += paint(cHlMed, ic.capL) + on(cText, cHlMed).Render(" "+pos+" ") + on(c, cHlMed).Render(ic.capL) +
		on(cBase, c).Bold(true).Render(" "+pct+" ") + paint(c, ic.capR)
	return left + strings.Repeat(" ", max(m.w-lipgloss.Width(left)-lipgloss.Width(right), 1)) + right
}

// busyColor grades a day's load from calm to packed.
func busyColor(h float64) string {
	switch {
	case h >= 7:
		return cLove
	case h >= 5:
		return cGold
	case h >= 2:
		return cFoam
	}
	return cPine
}

func (m *Model) showcmd() string {
	s := m.keys
	if m.count > 0 {
		s = fmt.Sprint(m.count) + s
	}
	return s
}

func (m *Model) cmdLine(now time.Time) string {
	switch m.mode {
	case modeCommand:
		return paint(cGold, ":") + m.inputView(m.w-2, false, "", now)
	case modeSearch:
		return paint(cRose, "/") + m.inputView(m.w-2, false, "", now)
	case modeInsert:
		hint := "   ⏎ add   esc cancel   tab timed ⇄ all-day   @3pm sets the time"
		if m.ed.kind == editRename {
			hint = "   ⏎ save   esc save   ^c cancel"
		}
		return fg(cFoam).Bold(true).Render("-- INSERT --") + paint(cMuted, hint)
	case modePopup:
		return paint(cMuted, "⏎ confirm   esc cancel")
	}
	if m.quit {
		return spin(now) + paint(cGold, fmt.Sprintf(" waiting for %d change%s to reach Google… ", m.pending, plural(m.pending))) + paint(cMuted, "(q again to force)")
	}
	if t := m.toast; t != nil {
		age := now.Sub(t.at)
		runes := []rune(t.text)
		n := int(easeOut(float64(age)/float64(toastSlide)) * float64(len(runes)))
		c := t.color
		if fade := age - (toastLife - toastFade); fade > 0 {
			c = lerp(t.color, cHlMed, float64(fade)/float64(toastFade))
		}
		return " " + paint(c, string(runes[:n]))
	}
	if m.mode == modeNormal {
		return m.keyHints(now)
	}
	return ""
}

// ---- splash + help -------------------------------------------------------

var logoArt = []string{
	"╔═╗╔═╗╔═╗╦",
	"║ ╦║  ╠═╣║",
	"╚═╝╚═╝╩ ╩╩═╝",
}

func (m *Model) splash(now time.Time) string {
	t := now.Sub(m.started).Seconds()
	var out []string
	for i, l := range logoArt {
		out = append(out, wave(l, t*.7-float64(i)*.06, .035, true))
	}
	stars := []rune(" ·⋆✧✦✧⋆· ")
	var tw strings.Builder
	for i := 0; i < 15; i++ {
		ph := t*1.6 + float64(i*7%11)*.37
		k := int(ph*4) % len(stars)
		tw.WriteString(paint(gradient(shimmer, float64(i)/15-t*.2), string(stars[k])))
	}
	out = append(out, "", tw.String(), "")
	if m.offline {
		out = append(out, paint(cLove, "couldn't reach Google Calendar"), paint(cMuted, "R retry · q quit"))
		if m.toast != nil {
			out = append(out, "", paint(cMuted, ansiTrunc(m.toast.text, m.w-4)))
		}
	} else {
		out = append(out, spin(now)+paint(cSubtle, " fetching your calendars"))
	}
	return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, lipgloss.JoinVertical(lipgloss.Center, out...))
}

func (m *Model) help() string {
	type kv [2]string
	sections := []struct {
		name, color string
		keys        []kv
	}{
		{"the three panes", cFoam, []kv{{"tab", "month → day → details"}, {"h l", "left / right pane"},
			{"⏎", "on the month: open that day"}, {"esc", "let the day go, list everything"},
			{"gh", "dashboard"}}},
		{"the month", cIris, []kv{{"h j k l", "a day / a week"}, {"H L", "previous / next month"},
			{"T", "today"}, {"^g", "jump to a date"}, {"gg G", "first / last of the month"}}},
		{"the schedule", cRose, []kv{{"j k", "move (5j works)"}, {"^d ^u", "half a page"},
			{"l ⏎", "details"}, {"/", "filter"}, {"F  ^p", "search everything"}}},
		{"create", cGold, []kv{{"a", "new event on this day"}, {"A", "new all-day event"},
			{"tab", "(typing) timed ⇄ all-day"}, {"…@3pm", "time while typing"},
			{"…@fri 9-10:30", "a slot on Friday"}}},
		{"edit", cPine, []kv{{"r  i  S", "rename / inline / replace"}, {"t", "reschedule"}, {"s", "length"},
			{"J K", "nudge ±15m"}, {"@", "location"}, {"N", "description"}, {"e", "$EDITOR"},
			{"x", "busy ⇄ free"}, {"^a", "timed ⇄ all-day"}}},
		{"organise", cLove, []kv{{"dd D", "delete"}, {"yy p", "yank / paste on this day"},
			{"M", "move to another calendar"}, {"v", "cycle your RSVP"}, {"o", "open the link"},
			{"u", "undo"}, {"R", "sync"}, {":q", "quit"}}},
	}
	col := func(idx ...int) string {
		var ls []string
		for _, i := range idx {
			s := sections[i]
			ls = append(ls, fg(s.color).Bold(true).Render(s.name))
			for _, k := range s.keys {
				ls = append(ls, paint(cText, fmt.Sprintf("%-15s", k[0]))+paint(cSubtle, k[1]))
			}
			ls = append(ls, "")
		}
		return strings.Join(ls, "\n")
	}
	content := lipgloss.JoinHorizontal(lipgloss.Top, col(0, 1, 2), "    ", col(3, 4, 5))
	lines := strings.Split(strings.TrimRight(content, "\n "), "\n")
	w := min(lipgloss.Width(content)+4, m.w)
	b := fg(cIris)
	title := wave(" keys ", 0, .1, true)
	out := []string{b.Render("╭─") + title + b.Render(strings.Repeat("─", max(w-3-lipgloss.Width(title), 0))+"╮")}
	for _, l := range lines {
		out = append(out, b.Render("│")+" "+fit(l, w-4)+" "+b.Render("│"))
	}
	out = append(out, b.Render("╰"+strings.Repeat("─", max(w-2, 0))+"╯"))
	return strings.Join(out, "\n")
}
