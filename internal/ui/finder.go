package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

// The finder searches every event in every calendar (F or ctrl+p) and jumps
// to whichever one you pick, switching view and date to get there.

type hit struct {
	e       *gcal.Event
	score   int
	pos     map[int]bool // matched rune positions in the title
	inNotes bool
}

type finder struct {
	hits    []hit
	sel     int
	off     int
	at      time.Time // opened
	qAt     time.Time // results changed: they cascade in
	selAt   time.Time
	prevSel int
}

const finderMax = 300

func (m *Model) openFinder() {
	m.fd = &finder{at: time.Now()}
	m.beginInput("", "search every calendar…")
	m.mode = modeFind
	m.refind()
}

func (m *Model) closeFinder() {
	m.fd, m.mode = nil, modeNormal
	m.in.Blur()
}

// fuzzy scores q as a subsequence of s: word starts and runs score highest,
// a plain substring beats any scattered match.
func fuzzy(q, s []rune) (int, map[int]bool) {
	if len(q) == 0 {
		return 1, nil
	}
	ls := []rune(strings.ToLower(string(s)))
	if i := strings.Index(string(ls), string(q)); i >= 0 {
		at := len([]rune(string(ls)[:i]))
		pos := map[int]bool{}
		for k := range q {
			pos[at+k] = true
		}
		score := 100 + 4*len(q) - at
		if at == 0 || !unicode.IsLetter(ls[at-1]) {
			score += 30
		}
		return score, pos
	}
	pos := map[int]bool{}
	score, qi, run := 0, 0, 0
	for i, r := range ls {
		if qi < len(q) && r == q[qi] {
			pos[i] = true
			score += 2
			if i == 0 || !unicode.IsLetter(ls[i-1]) {
				score += 6
			}
			if run > 0 {
				score += 4 * run
			}
			run++
			qi++
		} else {
			run = 0
		}
	}
	if qi < len(q) {
		return 0, nil
	}
	return score, pos
}

// refind recomputes the results for the current query. With no query it is
// simply everything still to come, soonest first.
func (m *Model) refind() {
	q := []rune(strings.ToLower(strings.TrimSpace(m.in.Value())))
	now := time.Now()
	var hits []hit
	for _, c := range m.cals {
		for _, e := range m.events[c.ID] {
			if e.Cancelled() {
				continue
			}
			if len(q) == 0 && e.EndTime().Before(now) {
				continue
			}
			h := hit{e: e}
			h.score, h.pos = fuzzy(q, []rune(e.Title()))
			if h.score == 0 && len(q) > 1 {
				hay := strings.ToLower(e.Description + " " + e.Location)
				if strings.Contains(hay, string(q)) {
					h.score, h.inNotes = 20, true
				}
			}
			if h.score == 0 {
				continue
			}
			if e.EndTime().Before(now) {
				h.score -= 60
			}
			if e.RSVP() == gcal.RSVPNo {
				h.score -= 20
			}
			hits = append(hits, h)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if len(q) > 0 && a.score != b.score {
			return a.score > b.score
		}
		ap, bp := a.e.EndTime().Before(now), b.e.EndTime().Before(now)
		if ap != bp {
			return !ap
		}
		if ap {
			return a.e.StartTime().After(b.e.StartTime())
		}
		return a.e.StartTime().Before(b.e.StartTime())
	})
	if len(hits) > finderMax {
		hits = hits[:finderMax]
	}
	m.fd.hits, m.fd.sel, m.fd.off, m.fd.qAt = hits, 0, 0, time.Now()
}

func (m *Model) finderKey(k tea.KeyMsg) tea.Cmd {
	fd := m.fd
	move := func(d int) {
		if len(fd.hits) == 0 {
			return
		}
		fd.prevSel, fd.selAt = fd.sel, time.Now()
		fd.sel = (fd.sel + d + len(fd.hits)) % len(fd.hits)
	}
	switch k.String() {
	case "esc", "ctrl+c":
		m.closeFinder()
	case "enter":
		if fd.sel < len(fd.hits) {
			e := fd.hits[fd.sel].e
			m.closeFinder()
			return m.jumpTo(e)
		}
	case "down", "ctrl+j", "ctrl+n", "tab":
		move(1)
	case "up", "ctrl+k", "ctrl+p", "shift+tab":
		move(-1)
	case "pgdown", "ctrl+d":
		move(5)
	case "pgup", "ctrl+u":
		move(-5)
	default:
		before := m.in.Value()
		c := m.feed(k)
		if m.in.Value() != before {
			m.refind()
		}
		return c
	}
	return nil
}

// jumpTo opens an event wherever it lives: unhides its calendar, moves the
// date, selects it and makes it glow.
func (m *Model) jumpTo(e *gcal.Event) tea.Cmd {
	m.filter = ""
	if e.RSVP() == gcal.RSVPNo {
		m.showDeclined = true
	}
	cmd := m.setView(viewCal)
	// Pin the day it lives on, so the middle pane is guaranteed to hold it --
	// the agenda deliberately skips what has already happened.
	if c2 := m.pickDay(e.StartTime()); c2 != nil {
		cmd = tea.Batch(cmd, c2)
	}
	m.selectID(e.ID)
	m.setFocus(paneMain)
	m.startAnim(e.ID, animFlash, 900*time.Millisecond, nil)
	return cmd
}

// finderOverlay dims the screen and floats the search card over it.
func (m *Model) finderOverlay(body []string, now time.Time) []string {
	fd := m.fd
	fade := easeOut(float64(now.Sub(fd.at)) / float64(200*time.Millisecond))
	dimC := lerp(cSubtle, cHlMed, fade)
	out := make([]string, len(body))
	for i, l := range body {
		out[i] = paint(dimC, ansi.Strip(l))
	}
	cw := min(m.w-4, 92)
	if cw < 24 || len(body) < 6 {
		return out
	}
	// The card hugs its results rather than leaving a hole under them.
	rowsH := max(min(min(len(body)-6, 16), len(fd.hits)), 1)
	if len(fd.hits) == 0 {
		rowsH = 2
	}
	inner := cw - 4

	count := fmt.Sprintf("%d", len(fd.hits))
	if len(fd.hits) > 0 {
		count = fmt.Sprintf("%d/%d", fd.sel+1, len(fd.hits))
	}
	if len(fd.hits) == finderMax {
		count += "+"
	}
	inp := paint(cRose, ic.search+"  ") + m.inputView(inner-len(count)-5, false, m.in.Placeholder, now)
	lines := []string{fit(inp, inner-len(count)-1) + " " + paint(cMuted, count), paint(cHlMed, strings.Repeat("─", inner))}

	if fd.sel < fd.off {
		fd.off = fd.sel
	}
	if fd.sel >= fd.off+rowsH {
		fd.off = fd.sel - rowsH + 1
	}
	since := now.Sub(fd.qAt)
	for i := fd.off; i < len(fd.hits) && i < fd.off+rowsH; i++ {
		row := m.finderRow(fd.hits[i], i == fd.sel, i == fd.prevSel, inner, now)
		lines = append(lines, cascade(row, i-fd.off, since, inner))
	}
	if len(fd.hits) == 0 {
		msg := "nothing matches “" + strings.TrimSpace(m.in.Value()) + "”"
		if len(m.cals) == 0 {
			msg = "no calendars yet"
		}
		lines = append(lines, "", fit(strings.Repeat(" ", max((inner-ansi.StringWidth(msg))/2, 0))+paint(cMuted, msg), inner))
	}
	for len(lines) < rowsH+2 {
		lines = append(lines, "")
	}

	hint := segs(seg{"↑↓", cSubtle}, seg{" move  ", cMuted}, seg{"⏎", cSubtle}, seg{" open  ", cMuted}, seg{"esc", cSubtle}, seg{" close", cMuted})
	if n := m.unloaded(); n > 0 {
		hint = append(hint, seg{fmt.Sprintf("  · loading %d calendar%s", n, plural(n)), cGold})
	}
	card := frame(cw, cIris, segs(seg{ic.search + " search every calendar", cIris}), hint, lines, fd.at, now)

	x := (m.w - cw) / 2
	y := max((len(body)-len(card))/3, 0)
	for i, c := range card {
		if y+i >= len(out) {
			break
		}
		l := out[y+i]
		out[y+i] = ansi.Truncate(l, x, "") + fit(c, cw) + ansi.TruncateLeft(l, x+cw, "")
	}
	return out
}

func (m *Model) unloaded() int {
	n := 0
	for _, c := range m.cals {
		if !m.loaded[c.ID] {
			n++
		}
	}
	return n
}

// finderRow: the date, the title with matched letters lit, then the calendar.
func (m *Model) finderRow(h hit, sel, prev bool, w int, now time.Time) string {
	ln := &line{}
	tint := m.tint(h.e.CalID)
	if sel {
		ln.bg = lerp(cHlLow, cHlMed, easeOut(float64(now.Sub(m.fd.selAt))/float64(140*time.Millisecond)))
		ln.put("▎", fg(tint))
	} else if prev && now.Sub(m.fd.selAt) < trailLife {
		p := clamp(float64(now.Sub(m.fd.selAt)) / float64(trailLife))
		ln.put("▏", fg(lerp(tint, cHlLow, p)))
	} else {
		ln.put(" ", lipgloss.NewStyle())
	}
	e := h.e
	past := e.EndTime().Before(now)
	bar := "▐"
	barC := tint
	if past {
		bar, barC = "▕", cHlLow
	}
	ln.put(" "+bar+" ", fg(barC))

	// The date column, so results read chronologically at a glance.
	when := e.StartTime().Format("Mon 2 Jan")
	if e.StartTime().Year() != now.Year() {
		when = e.StartTime().Format("2 Jan 06")
	}
	whenC := cSubtle
	if rel, c := RelDay(e.StartTime()); rel == "today" || rel == "tomorrow" {
		when, whenC = rel, c
	} else if past {
		whenC = cHlLow
	}
	ln.put(fit(when, 11)+" ", fg(whenC))
	t := "all day"
	if !e.AllDay() {
		t = Clock(e.StartTime())
	}
	ln.put(fit(t, 6)+" ", fg(cHlHigh))

	name := ansiTrunc(m.calName(e.CalID), 14)
	right := "  " + name + " " + plainSegs(m.badges(e))
	avail := w - ln.w - ansi.StringWidth(right) - 1

	titleC := cText
	if past {
		titleC = cMuted
	}
	title := []rune(e.Title())
	used := 0
	for i, r := range title {
		cwid := ansi.StringWidth(string(r))
		if used+cwid > avail-1 && i < len(title)-1 {
			ln.put("…", fg(cMuted))
			used++
			break
		}
		st := fg(titleC)
		if h.pos[i] {
			st = fg(cGold).Bold(true).Underline(true)
		}
		if e.RSVP() == gcal.RSVPNo {
			st = st.Strikethrough(true)
		}
		ln.put(string(r), st)
		used += cwid
	}
	if h.inNotes && avail-used > 12 {
		ln.put("  "+ic.notes+" in details", fg(cMuted))
	}
	for _, b := range m.badges(e) {
		ln.put(b.s, fg(b.c))
	}
	ln.pad(max(w-ansi.StringWidth(name)-2, 1))
	ln.put(" "+name+" ", fg(dim(tint, .25)))
	return ln.done(w)
}
