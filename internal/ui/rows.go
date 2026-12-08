package ui

import (
	"sort"
	"strings"
	"time"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

// A slot is one addressable thing in the middle column. Every view flattens
// to a list of slots so the cursor, scrolling and the details pane can stay
// view-agnostic; only the movement keys differ.
type slot struct {
	e     *gcal.Event
	day   time.Time
	hdr   bool // a day heading (agenda)
	cell  bool // a day cell (month grid)
	draft bool // the composer's virtual row
	free  bool // an empty hour on the day rail: a place to put something
	hour  int  // which hour of the day this row belongs to
	label string

	col, cols int // overlap lane, for the day timeline
	idx       int // position among its day's slots, for week navigation
}

func lower(s string) string       { return strings.ToLower(s) }
func contains(s, sub string) bool { return strings.Contains(s, sub) }
func (s slot) ev() *gcal.Event    { return s.e }
func (m *Model) curSlot() (slot, bool) {
	rs := m.rows()
	if m.cursor >= 0 && m.cursor < len(rs) {
		return rs[m.cursor], true
	}
	return slot{}, false
}

// rows is the flattened, addressable content of the middle column: one
// picked day's hours, or everything still ahead.
func (m *Model) rows() []slot {
	switch {
	case m.view == viewDash:
		return m.dashRows()
	case m.daySel:
		return m.dayRows(m.anchor)
	default:
		return m.agendaRows()
	}
}

// agendaSpan is how far forward the agenda lists, in days.
const agendaSpan = 60

// agendaRows is a running list: a heading per day that has something on it,
// then that day's events.
func (m *Model) agendaRows() []slot {
	start := gcal.Midnight(m.anchor)
	if gcal.SameDay(start, time.Now()) {
		start = today()
	}
	byDay := map[int][]*gcal.Event{}
	for _, e := range m.visible() {
		first := gcal.Midnight(e.StartTime())
		last := e.LastDay()
		for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
			n := int(d.Sub(start).Hours() / 24)
			if n >= 0 && n < agendaSpan {
				byDay[n] = append(byDay[n], e)
			}
		}
	}
	var out []slot
	for n := 0; n < agendaSpan; n++ {
		es := byDay[n]
		if len(es) == 0 {
			continue
		}
		day := start.AddDate(0, 0, n)
		gcal.SortEvents(es)
		out = append(out, slot{hdr: true, day: day, label: DayLabel(day)})
		for i, e := range es {
			out = append(out, slot{e: e, day: day, idx: i})
		}
		out = m.spliceDraft(out, day)
	}
	if len(out) == 0 {
		out = m.spliceDraft(out, gcal.Midnight(m.anchor))
	}
	return out
}

// dayRows is one day as an hour rail. Empty hours are rows too -- that is
// the whole point of the rail: you put the cursor on four o'clock and press
// a, instead of typing the time out as text.
func (m *Model) dayRows(day time.Time) []slot {
	day = gcal.Midnight(day)
	es := m.on(day)
	gcal.SortEvents(es)

	var out []slot
	byHour := map[int][]*gcal.Event{}
	lo, hi := 7, 22
	for i, e := range es {
		if e.AllDay() {
			// All-day things ride above the rail, not inside an hour.
			out = append(out, slot{e: e, day: day, idx: i, hour: -1})
			continue
		}
		h := minuteOfDay(e.StartTime(), day) / 60
		byHour[h] = append(byHour[h], e)
		lo = min(lo, h)
		hi = max(hi, (minuteOfDay(e.EndTime(), day)+59)/60)
	}
	if gcal.SameDay(day, time.Now()) {
		lo = min(lo, time.Now().Hour())
		hi = max(hi, time.Now().Hour()+1)
	}
	lo, hi = max(lo, 0), min(max(hi, lo+1), 24)

	for h := lo; h < hi; h++ {
		if in := byHour[h]; len(in) > 0 {
			for _, e := range in {
				out = append(out, slot{e: e, day: day, hour: h})
			}
			continue
		}
		out = append(out, slot{day: day, hour: h, free: true})
	}
	layout(out, day)
	return m.spliceDraft(out, day)
}

// layout assigns each timed event a lane so overlapping ones sit side by side.
func layout(ss []slot, day time.Time) {
	type live struct{ end, lane int }
	var cluster []int
	flush := func() {
		lanes := 0
		for _, i := range cluster {
			if ss[i].col+1 > lanes {
				lanes = ss[i].col + 1
			}
		}
		for _, i := range cluster {
			ss[i].cols = lanes
		}
		cluster = cluster[:0]
	}
	var open []live
	clusterEnd := -1
	for i := range ss {
		e := ss[i].e
		if e == nil || e.AllDay() {
			ss[i].cols = 1
			continue
		}
		s := minuteOfDay(e.StartTime(), day)
		en := minuteOfDay(e.EndTime(), day)
		if en <= s {
			en = s + 1
		}
		if s >= clusterEnd && clusterEnd >= 0 {
			flush()
			open = open[:0]
		}
		used := map[int]bool{}
		var still []live
		for _, o := range open {
			if o.end > s {
				used[o.lane] = true
				still = append(still, o)
			}
		}
		open = still
		lane := 0
		for used[lane] {
			lane++
		}
		ss[i].col = lane
		open = append(open, live{en, lane})
		if en > clusterEnd {
			clusterEnd = en
		}
		cluster = append(cluster, i)
	}
	flush()
}

// dashRows mirrors the dashboard's own list — today, then tomorrow, then the
// rest of the week — so j/k walks exactly what is on screen.
func (m *Model) dashRows() []slot {
	var out []slot
	for n := 0; n < 7; n++ {
		day := today().AddDate(0, 0, n)
		for i, e := range m.on(day) {
			out = append(out, slot{e: e, day: day, idx: i})
		}
	}
	return out
}

// spliceDraft drops the composer's row in where the new event will land.
func (m *Model) spliceDraft(out []slot, day time.Time) []slot {
	if m.ed.kind != editNew || !gcal.SameDay(m.ed.day, day) {
		return out
	}
	sp := m.draftSpan()
	at := len(out)
	for i, s := range out {
		if !gcal.SameDay(s.day, day) {
			continue
		}
		switch {
		case s.free:
			// On the rail, the draft replaces the empty hour it belongs to.
			if s.hour == sp.Start.Hour() && !sp.AllDay {
				out = append(out[:i:i], out[i+1:]...)
				return append(out[:i:i], append([]slot{{draft: true, day: day}}, out[i:]...)...)
			}
			if s.hour > sp.Start.Hour() {
				at = i
				goto done
			}
			at = i + 1
		case s.e != nil:
			if sp.Start.Before(s.e.StartTime()) {
				at = i
				goto done
			}
			at = i + 1
		}
	}
done:
	return append(out[:at:at], append([]slot{{draft: true, day: day}}, out[at:]...)...)
}

// draftSpan is when the event being composed would land.
func (m *Model) draftSpan() Span {
	_, sp, ok := SplitQuickWhen(m.in.Value())
	if ok {
		return sp
	}
	day := gcal.Midnight(m.ed.day)
	if m.ed.allDay {
		return Span{Start: day, End: day.AddDate(0, 0, 1), AllDay: true}
	}
	return Span{Start: day.Add(time.Duration(m.defaultHour()) * time.Hour), End: day.Add(time.Duration(m.defaultHour()+1) * time.Hour)}
}

// defaultHour is where a new event starts when the title carries no time.
// On the hour rail that is simply the hour the cursor is on, which is what
// makes "point at four o'clock and press a" work.
func (m *Model) defaultHour() int {
	if m.ed.hour >= 0 {
		return m.ed.hour
	}
	if gcal.SameDay(m.ed.day, time.Now()) {
		return min(time.Now().Hour()+1, 22)
	}
	return 9
}

// ---- cursor --------------------------------------------------------------

func (m *Model) selected() *gcal.Event {
	if s, ok := m.curSlot(); ok {
		return s.e
	}
	return nil
}

// curDay is the day "here" means -- for a new event, or a paste. When the
// month pane has focus, or a day is picked, that day wins; otherwise it is
// whichever day the highlighted row belongs to.
func (m *Model) curDay() time.Time {
	if m.view == viewCal && (m.focus == paneMonth || m.daySel) {
		return gcal.Midnight(m.anchor)
	}
	if s, ok := m.curSlot(); ok && !s.day.IsZero() {
		return gcal.Midnight(s.day)
	}
	return gcal.Midnight(m.anchor)
}

func (m *Model) selectID(id string) bool {
	id = m.ids.get(id)
	for i, s := range m.rows() {
		if s.e != nil && s.e.ID == id {
			m.cursor = i
			return true
		}
	}
	return false
}

// selectDay scrolls the middle pane to a day, when it lists more than one.
func (m *Model) selectDay(d time.Time) {
	d = gcal.Midnight(d)
	for i, s := range m.rows() {
		if gcal.SameDay(s.day, d) {
			m.setCursor(i)
			return
		}
	}
}

func (m *Model) setCursor(i int) {
	n := len(m.rows())
	if i >= n {
		i = n - 1
	}
	if i < 0 {
		i = 0
	}
	if i != m.cursor {
		if e := m.selected(); e != nil {
			m.trail[e.ID] = time.Now()
		}
		m.selAt = time.Now()
		if m.focus != paneDetails {
			m.dfield = 0
		}
	}
	m.cursor = i
	// Walking the agenda drags the month pane along, so the left column always
	// says where you are.
	if s, ok := m.curSlot(); ok && !s.day.IsZero() && !m.daySel && m.view == viewCal {
		m.anchor = gcal.Midnight(s.day)
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// moveBy moves the cursor by n rows, skipping day headings but never free
// hours -- those are destinations.
func (m *Model) moveBy(n int) {
	rs := m.rows()
	if len(rs) == 0 {
		return
	}
	i := m.cursor
	for k := 0; k < abs(n); k++ {
		j := i
		for {
			j += sign(n)
			if j < 0 || j >= len(rs) {
				j = i
				break
			}
			if !rs[j].hdr {
				break
			}
		}
		if j == i {
			break
		}
		i = j
	}
	m.setCursor(i)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func sign(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}

// counts summarises a calendar over the loaded window.
func (m *Model) counts(calID string) (upcoming int, hours float64) {
	now := time.Now()
	for _, e := range m.events[calID] {
		if e.Cancelled() || e.EndTime().Before(now) {
			continue
		}
		if e.StartTime().After(now.AddDate(0, 0, 7)) {
			continue
		}
		upcoming++
		if !e.AllDay() && !e.Free() {
			hours += e.Duration().Hours()
		}
	}
	return
}

// countOn separates the two kinds of thing on a day. They are not the same
// unit -- an event costs time, a task only costs a decision -- so adding them
// together would be the exact confusion this overlay is meant to avoid.
func (m *Model) countOn(d time.Time) (events, tasks int) {
	for _, e := range m.on(d) {
		if e.Task {
			tasks++
		} else {
			events++
		}
	}
	return
}

// busyOn is how many hours of day d are taken by blocking, timed events.
func (m *Model) busyOn(d time.Time) float64 {
	d = gcal.Midnight(d)
	next := d.AddDate(0, 0, 1)
	var spans [][2]time.Time
	for _, e := range m.on(d) {
		if e.AllDay() || e.Free() || e.RSVP() == gcal.RSVPNo {
			continue
		}
		s, en := e.StartTime(), e.EndTime()
		if s.Before(d) {
			s = d
		}
		if en.After(next) {
			en = next
		}
		if en.After(s) {
			spans = append(spans, [2]time.Time{s, en})
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i][0].Before(spans[j][0]) })
	var total time.Duration
	var cur [2]time.Time
	for i, s := range spans {
		if i == 0 {
			cur = s
			continue
		}
		if s[0].After(cur[1]) {
			total += cur[1].Sub(cur[0])
			cur = s
			continue
		}
		if s[1].After(cur[1]) {
			cur[1] = s[1]
		}
	}
	if !cur[1].IsZero() {
		total += cur[1].Sub(cur[0])
	}
	return total.Hours()
}

// nextUp is the next event that hasn't ended yet, and whether it's running.
func (m *Model) nextUp() *gcal.Event {
	now := time.Now()
	var best *gcal.Event
	for _, e := range m.visible() {
		if e.AllDay() || e.EndTime().Before(now) || e.RSVP() == gcal.RSVPNo {
			continue
		}
		if best == nil || e.StartTime().Before(best.StartTime()) {
			best = e
		}
	}
	return best
}

// freeAfter finds the first gap of at least d starting from t, inside work hours.
func (m *Model) freeAfter(t time.Time, d time.Duration) (time.Time, bool) {
	cur := roundUp(t, 15*time.Minute)
	for i := 0; i < 14; i++ {
		day := gcal.Midnight(cur)
		dayEnd := day.Add(21 * time.Hour)
		if cur.Before(day.Add(8 * time.Hour)) {
			cur = day.Add(8 * time.Hour)
		}
		for cur.Add(d).Before(dayEnd) || cur.Add(d).Equal(dayEnd) {
			clash := time.Time{}
			for _, e := range m.between(cur, cur.Add(d)) {
				if e.AllDay() || e.Free() || e.RSVP() == gcal.RSVPNo {
					continue
				}
				if e.EndTime().After(clash) {
					clash = e.EndTime()
				}
			}
			if clash.IsZero() {
				return cur, true
			}
			cur = roundUp(clash, 15*time.Minute)
		}
		cur = day.AddDate(0, 0, 1).Add(8 * time.Hour)
	}
	return time.Time{}, false
}
