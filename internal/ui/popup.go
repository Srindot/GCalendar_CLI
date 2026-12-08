package ui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

// popup is a yazi-style floating input that appears next to the cursor.
type popup struct {
	title, color, icon string
	pane               pane
	hint               func(m *Model, v string) []seg
	submit             func(m *Model, v string) tea.Cmd
	tab                func(m *Model)
	confirm            string // when set, this is a y/n question instead of an input
	at                 time.Time
}

func (m *Model) openPopup(p *popup, value string) {
	p.at = time.Now()
	m.pop = p
	if p.confirm != "" {
		m.mode = modeConfirm
		return
	}
	m.beginInput(value, "")
	m.mode = modePopup
}

func (m *Model) closePopup() {
	m.pop, m.mode = nil, modeNormal
	m.in.Blur()
}

func (m *Model) paneWidth(p pane) int {
	cw, gw, dw := m.layout()
	return [...]int{cw, gw, dw}[p]
}

func (m *Model) confirm(text string, fn func(m *Model) tea.Cmd) {
	m.openPopup(&popup{title: "Are you sure?", icon: ic.warn, color: cLove, pane: m.focus, confirm: text,
		submit: func(m *Model, _ string) tea.Cmd { return fn(m) }}, "")
}

// whenHint previews what a "when" expression parses to, under the card.
func whenHint(expr string, quick bool) []seg {
	var sp Span
	ok := false
	if quick {
		_, sp, ok = SplitQuickWhen(expr)
	} else {
		sp, ok = ParseWhen(expr)
	}
	if !ok {
		if quick {
			return nil
		}
		if strings.TrimSpace(expr) == "" {
			return segs(seg{"tom 3pm · fri 9:30-10:45 · +2d · oct 12 1h", cMuted})
		}
		return segs(seg{ic.warn + " can't read that yet", cLove})
	}
	rel, c := RelDay(sp.Start)
	out := segs(seg{ic.due + " " + sp.Start.Format("Mon, Jan 2"), c}, seg{" · " + rel, cMuted})
	if sp.AllDay {
		return append(out, seg{" · all day", cIris})
	}
	return append(out, seg{" · " + Clock(sp.Start) + "–" + Clock(sp.End), cText}, seg{" · " + Dur(sp.Dur()), cMuted})
}

func (m *Model) whenPopup(e *gcal.Event) {
	calID, id := e.CalID, e.ID
	now := segs(seg{"now " + e.StartTime().Format("Mon 2 Jan"), cSubtle})
	if !e.AllDay() {
		now = append(now, seg{" " + Clock(e.StartTime()), cSubtle})
	}
	now = append(now, seg{"  ·  tom 3pm · fri 9:30-10:45 · +2d", cMuted})
	m.openPopup(&popup{title: "Reschedule", icon: ic.due, color: cGold, pane: m.focus,
		hint: func(m *Model, v string) []seg {
			if strings.TrimSpace(v) == "" {
				return now
			}
			return whenHint(v, false)
		},
		submit: func(m *Model, v string) tea.Cmd {
			if e := m.find(calID, id); e != nil {
				return m.reschedule(e, v)
			}
			return nil
		}}, "")
}

func (m *Model) durPopup(e *gcal.Event) {
	calID, id := e.CalID, e.ID
	m.openPopup(&popup{title: "Length", icon: ic.sync, color: cFoam, pane: m.focus,
		hint: func(m *Model, v string) []seg {
			if d, ok := ParseDur(v); ok {
				return segs(seg{Dur(d), cFoam}, seg{" · ends " + Clock(e.StartTime().Add(d)), cMuted})
			}
			return segs(seg{"now " + Dur(e.Duration()), cSubtle}, seg{"  ·  30m · 1h · 1h30 · 2d", cMuted})
		},
		submit: func(m *Model, v string) tea.Cmd {
			if e := m.find(calID, id); e != nil {
				return m.setDur(e, v)
			}
			return nil
		}}, "")
}

func (m *Model) renamePopup(e *gcal.Event) {
	calID, id := e.CalID, e.ID
	m.openPopup(&popup{title: "Rename", icon: ic.edit, color: cFoam, pane: m.focus,
		submit: func(m *Model, v string) tea.Cmd { return m.rename(calID, id, v) }}, e.Summary)
}

func (m *Model) wherePopup(e *gcal.Event) {
	calID, id := e.CalID, e.ID
	m.openPopup(&popup{title: "Location", icon: ic.where, color: cIris, pane: m.focus,
		hint: func(m *Model, v string) []seg {
			if strings.TrimSpace(v) == "" {
				return segs(seg{"empty clears the location", cMuted})
			}
			return nil
		},
		submit: func(m *Model, v string) tea.Cmd {
			old := e.Location
			m.pushUndo("location", func(m *Model) tea.Cmd { return m.patchStr(calID, id, "location", old) })
			return m.patchStr(calID, id, "location", strings.TrimSpace(v))
		}}, e.Location)
}

// gotoPopup jumps the view to any date.
func (m *Model) gotoPopup() {
	m.openPopup(&popup{title: "Go to", icon: ic.cal, color: cIris, pane: paneMain,
		hint: func(m *Model, v string) []seg {
			if d, ok := ParseDate(v); ok && !d.IsZero() {
				rel, c := RelDay(d)
				return segs(seg{d.Format("Monday, 2 January 2006"), c}, seg{" · " + rel, cMuted})
			}
			return segs(seg{"today · mon · +2w · 2026-12-25 · dec 25", cMuted})
		},
		submit: func(m *Model, v string) tea.Cmd {
			d, ok := ParseDate(v)
			if !ok || d.IsZero() {
				m.say(cLove, "can't read “%s” as a date", v)
				return nil
			}
			return m.gotoDay(d)
		}}, "")
}

// calPopup moves the selected event to another calendar, cycling with tab.
func (m *Model) calPopup(e *gcal.Event) {
	calID, id := e.CalID, e.ID
	m.openPopup(&popup{title: "Move to calendar", icon: ic.cal, color: cIris, pane: m.focus,
		hint: func(m *Model, v string) []seg {
			if c := m.matchCal(v); c != nil {
				if !c.Writable() {
					return segs(seg{ic.warn + " " + c.Summary + " is read-only", cLove})
				}
				return segs(seg{ic.cal + " " + c.Summary, m.tint(c.ID)})
			}
			return segs(seg{"tab cycles · type any part of the name", cMuted})
		},
		tab: func(m *Model) {
			ws := m.writableCals()
			if len(ws) == 0 {
				return
			}
			at := 0
			for i, c := range ws {
				if strings.EqualFold(c.Summary, m.in.Value()) {
					at = i + 1
				}
			}
			m.in.SetValue(ws[at%len(ws)].Summary)
			m.in.CursorEnd()
		},
		submit: func(m *Model, v string) tea.Cmd {
			e := m.find(calID, id)
			if e == nil {
				return nil
			}
			c := m.matchCal(v)
			if c == nil {
				m.say(cLove, "no calendar called “%s”", v)
				return nil
			}
			return m.moveToCal(e, c)
		}}, "")
}

func (m *Model) writableCals() []gcal.Calendar {
	var out []gcal.Calendar
	for _, c := range m.cals {
		if c.Writable() {
			out = append(out, c)
		}
	}
	return out
}

// matchCal resolves a typed name: exact, then prefix, then substring.
func (m *Model) matchCal(name string) *gcal.Calendar {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return nil
	}
	for i := range m.cals {
		if strings.ToLower(m.cals[i].Summary) == name {
			return &m.cals[i]
		}
	}
	for i := range m.cals {
		if strings.HasPrefix(strings.ToLower(m.cals[i].Summary), name) {
			return &m.cals[i]
		}
	}
	for i := range m.cals {
		if strings.Contains(strings.ToLower(m.cals[i].Summary), name) {
			return &m.cals[i]
		}
	}
	return nil
}

// popupCard renders the open popup as a card of width w.
func (m *Model) popupCard(w int, now time.Time) []string {
	p := m.pop
	title := segs(seg{p.icon + " " + p.title, p.color})
	var body string
	var hint []seg
	if p.confirm != "" {
		body = paint(cText, p.confirm)
		hint = segs(seg{"y", cLove}, seg{" yes  ", cMuted}, seg{"n", cText}, seg{" keep", cMuted})
	} else {
		body = paint(p.color, ic.edit+" ") + m.inputView(w-6, false, "", now)
		if p.hint != nil {
			hint = m.chip(p.hint(m, m.in.Value()), now)
		}
	}
	return frame(w, p.color, title, hint, []string{body}, p.at, now)
}

// cardWidth is how wide a card may be inside a column of width w.
func cardWidth(w int) int { return max(min(w-2, 72), 0) }
