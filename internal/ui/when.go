package ui

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

// The little language the whole app reads dates in:
//
//	tom 3pm            tomorrow 15:00, one hour
//	fri 9:30-10:45     a Friday slot
//	+2d 14:00 90m      two days out, an hour and a half
//	oct 12             all day
//	now 25m            a quarter-hour from this moment
//
// Everything that takes a date — the composer's "@" suffix, :goto, the due
// popup, the CLI — goes through ParseWhen or ParseDate.

// Span is a parsed stretch of calendar time.
type Span struct {
	Start, End time.Time
	AllDay     bool
}

func (s Span) Zero() bool { return s.Start.IsZero() }

// Dur is how long the span lasts.
func (s Span) Dur() time.Duration { return s.End.Sub(s.Start) }

var weekdays = map[string]time.Weekday{
	"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday,
}

// defaultDur is how long an event lasts when only a start time is given.
const defaultDur = time.Hour

func today() time.Time { return gcal.Midnight(time.Now()) }

// ---- dates ---------------------------------------------------------------

// ParseDate understands: today, tom(orrow), yesterday, mon..sun, next week,
// eow / eom, +3 / +3d / +2w / +1m, 2026-10-12, 10/12, oct 12, 12 oct, or a
// bare day-of-month. ok=false means unparseable; a zero time with ok=true
// means "none".
func ParseDate(s string) (time.Time, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(strings.TrimPrefix(s, "on "), "this ")
	t := today()
	switch s {
	case "", "none", "no", "-", "clear":
		return time.Time{}, true
	case "today", "tod", "now", "td":
		return t, true
	case "tomorrow", "tom", "tmr", "tmrw", "tm":
		return t.AddDate(0, 0, 1), true
	case "yesterday", "yd", "yest":
		return t.AddDate(0, 0, -1), true
	case "next week", "nw":
		return t.AddDate(0, 0, 7), true
	case "weekend", "we":
		s = "sat"
	case "eow": // end of week: this coming Sunday
		return t.AddDate(0, 0, (7-int(t.Weekday()))%7), true
	case "eom":
		return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.Local), true
	case "som":
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.Local), true
	}
	if r, ok := strings.CutPrefix(s, "in "); ok {
		s = "+" + strings.ReplaceAll(strings.ReplaceAll(r, " ", ""), "days", "d")
		s = strings.TrimSuffix(strings.TrimSuffix(s, "day"), "s")
	}
	if strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") {
		sign, n := 1, s[1:]
		if s[0] == '-' {
			sign = -1
		}
		unit := "d"
		if n == "" {
			return time.Time{}, false
		}
		if l := n[len(n)-1:]; l == "d" || l == "w" || l == "m" || l == "y" {
			n, unit = n[:len(n)-1], l
		}
		v, err := strconv.Atoi(n)
		if err != nil {
			return time.Time{}, false
		}
		v *= sign
		switch unit {
		case "w":
			return t.AddDate(0, 0, 7*v), true
		case "m":
			return t.AddDate(0, v, 0), true
		case "y":
			return t.AddDate(v, 0, 0), true
		}
		return t.AddDate(0, 0, v), true
	}
	if len(s) >= 3 && !strings.ContainsAny(s, "0123456789") {
		next := strings.HasPrefix(s, "next ")
		w := strings.TrimPrefix(s, "next ")
		if wd, ok := weekdays[w[:min(3, len(w))]]; ok {
			d := (int(wd) - int(t.Weekday()) + 7) % 7
			if d == 0 || (next && d < 7) {
				d += 7
			}
			if !next && d == 7 {
				d = 7
			}
			return t.AddDate(0, 0, d), true
		}
	}
	for _, layout := range []string{"2006-01-02", "2006/01/02", "2006-1-2", "02/01/2006", "02-01-2006"} {
		if d, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return d, true
		}
	}
	// Year-less dates roll forward to the next occurrence.
	for _, layout := range []string{"01-02", "1/2", "Jan 2", "January 2", "2 Jan", "2 January", "Jan2", "2Jan"} {
		if d, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			d = time.Date(t.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.Local)
			if d.Before(t.AddDate(0, -6, 0)) {
				d = d.AddDate(1, 0, 0)
			}
			return d, true
		}
	}
	if v, err := strconv.Atoi(s); err == nil && v >= 1 && v <= 31 {
		d := time.Date(t.Year(), t.Month(), v, 0, 0, 0, 0, time.Local)
		if d.Before(t) {
			d = time.Date(t.Year(), t.Month()+1, v, 0, 0, 0, 0, time.Local)
		}
		return d, true
	}
	return time.Time{}, false
}

// ---- clock times ---------------------------------------------------------

// parseClock reads 9, 9:30, 0930, 9pm, 9:30am, noon, midnight.
// meridiem reports whether am/pm was spelled out.
func parseClock(s string) (mins int, meridiem, ok bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.ReplaceAll(s, ".", "")
	switch s {
	case "noon", "midday":
		return 12 * 60, true, true
	case "midnight":
		return 0, true, true
	}
	pm := false
	if r, cut := strings.CutSuffix(s, "pm"); cut {
		s, pm, meridiem = strings.TrimSpace(r), true, true
	} else if r, cut := strings.CutSuffix(s, "am"); cut {
		s, meridiem = strings.TrimSpace(r), true
	} else if r, cut := strings.CutSuffix(s, "p"); cut && r != "" {
		s, pm, meridiem = strings.TrimSpace(r), true, true
	} else if r, cut := strings.CutSuffix(s, "a"); cut && r != "" {
		s, meridiem = strings.TrimSpace(r), true
	}
	if s == "" {
		return 0, false, false
	}
	h, m := 0, 0
	switch hs, ms, found := strings.Cut(s, ":"); {
	case found:
		var e1, e2 error
		h, e1 = strconv.Atoi(hs)
		m, e2 = strconv.Atoi(ms)
		if e1 != nil || e2 != nil {
			return 0, false, false
		}
	case len(s) == 4 && allDigits(s): // 0930
		h, _ = strconv.Atoi(s[:2])
		m, _ = strconv.Atoi(s[2:])
	case allDigits(s):
		v, err := strconv.Atoi(s)
		if err != nil {
			return 0, false, false
		}
		h = v
	default:
		return 0, false, false
	}
	if h > 24 || m > 59 || h < 0 || m < 0 {
		return 0, false, false
	}
	if meridiem {
		h %= 12
		if pm {
			h += 12
		}
	}
	return h*60 + m, meridiem, true
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// afternoon nudges a bare 1–7 o'clock into the afternoon, which is what people
// mean when they put "3" in a calendar. 8–12 stay in the morning.
func afternoon(mins int, meridiem bool) int {
	if !meridiem && mins >= 60 && mins < 8*60 {
		return mins + 12*60
	}
	return mins
}

// ---- durations -----------------------------------------------------------

// ParseDur reads 90m, 1h, 1h30, 1h30m, 1.5h, 2hr, 45min, 2d.
func ParseDur(s string) (time.Duration, bool) {
	s = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(s, " ", "")))
	if s == "" {
		return 0, false
	}
	s = strings.TrimPrefix(s, "for")
	for _, long := range [][2]string{{"minutes", "m"}, {"minute", "m"}, {"mins", "m"}, {"min", "m"},
		{"hours", "h"}, {"hour", "h"}, {"hrs", "h"}, {"hr", "h"}, {"days", "d"}, {"day", "d"}} {
		s = strings.ReplaceAll(s, long[0], long[1])
	}
	var total time.Duration
	num, any := "", false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= '0' && c <= '9') || c == '.' {
			num += string(c)
			continue
		}
		v, err := strconv.ParseFloat(num, 64)
		if err != nil {
			return 0, false
		}
		switch c {
		case 'm':
			total += time.Duration(v * float64(time.Minute))
		case 'h':
			total += time.Duration(v * float64(time.Hour))
		case 'd':
			total += time.Duration(v * float64(24*time.Hour))
		default:
			return 0, false
		}
		num, any = "", true
	}
	if num != "" {
		// A trailing bare number after a unit means minutes: 1h30.
		if !any {
			return 0, false
		}
		v, err := strconv.Atoi(num)
		if err != nil {
			return 0, false
		}
		total += time.Duration(v) * time.Minute
	}
	if total <= 0 {
		return 0, false
	}
	return total, any || num != ""
}

func isDur(s string) bool { _, ok := ParseDur(s); return ok }

// ---- the whole expression ------------------------------------------------

// ParseWhen reads a full "when" expression into a Span. An expression with no
// clock time becomes an all-day span.
func ParseWhen(s string) (Span, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return Span{}, false
	}
	for _, r := range []string{"–", "—", " to ", " until ", " till "} {
		s = strings.ReplaceAll(s, r, "-")
	}
	s = strings.ReplaceAll(s, " @ ", " ")
	allDay := false
	for _, k := range []string{"all day", "all-day", "allday"} {
		if strings.Contains(s, k) {
			s, allDay = strings.TrimSpace(strings.ReplaceAll(s, k, "")), true
		}
	}
	// Tighten "9 : 30", "9 - 10" and "3 pm" so each becomes one token.
	s = joinSpaced(s)
	toks := strings.Fields(s)
	if len(toks) == 0 && allDay {
		return spanOf(today(), -1, -1, false), true
	}

	var durTok, timeTok string
	for len(toks) > 0 {
		last := toks[len(toks)-1]
		if durTok == "" && timeTok == "" && isDur(last) && !isTimeish(last) {
			durTok, toks = last, toks[:len(toks)-1]
			continue
		}
		if timeTok == "" && isTimeish(last) {
			timeTok, toks = last, toks[:len(toks)-1]
			continue
		}
		break
	}
	dateStr := strings.TrimSpace(strings.Join(toks, " "))
	dateStr = strings.TrimSuffix(strings.TrimSpace(strings.TrimSuffix(dateStr, "at")), ",")

	now := time.Now()
	var date time.Time
	switch {
	case dateStr == "" && timeTok == "" && durTok != "":
		// "45m" on its own: starting now.
		d, _ := ParseDur(durTok)
		st := roundUp(now, 5*time.Minute)
		return Span{Start: st, End: st.Add(d)}, true
	case dateStr == "":
		date = today()
	default:
		d, ok := ParseDate(dateStr)
		if !ok || d.IsZero() {
			return Span{}, false
		}
		date = d
	}
	if timeTok == "" {
		if allDay || durTok == "" {
			return spanOf(date, -1, -1, false), true
		}
		d, _ := ParseDur(durTok)
		st := date.Add(9 * time.Hour)
		return Span{Start: st, End: st.Add(d)}, true
	}

	start, end, ok := parseTimeTok(timeTok)
	if !ok {
		return Span{}, false
	}
	if allDay {
		return spanOf(date, -1, -1, false), true
	}
	st := date.Add(time.Duration(start) * time.Minute)
	// A bare clock time that already went by today means the next one.
	if dateStr == "" && st.Before(now) {
		st = st.AddDate(0, 0, 1)
		date = date.AddDate(0, 0, 1)
	}
	var en time.Time
	switch {
	case end >= 0:
		en = date.Add(time.Duration(end) * time.Minute)
		for !en.After(st) {
			en = en.Add(12 * time.Hour)
		}
	case durTok != "":
		d, _ := ParseDur(durTok)
		en = st.Add(d)
	default:
		en = st.Add(defaultDur)
	}
	return Span{Start: st, End: en}, true
}

// spanOf builds a span for one date; start/end in minutes, -1 for all-day.
func spanOf(date time.Time, start, end int, _ bool) Span {
	if start < 0 {
		return Span{Start: date, End: date.AddDate(0, 0, 1), AllDay: true}
	}
	st := date.Add(time.Duration(start) * time.Minute)
	if end < 0 {
		return Span{Start: st, End: st.Add(defaultDur)}
	}
	return Span{Start: st, End: date.Add(time.Duration(end) * time.Minute)}
}

// parseTimeTok reads "15:00" or "9:30-10:45"; end is -1 when open.
func parseTimeTok(s string) (start, end int, ok bool) {
	a, b, isRange := strings.Cut(s, "-")
	am, ameri, ok := parseClock(a)
	if !ok {
		return 0, 0, false
	}
	if !isRange {
		return afternoon(am, ameri), -1, true
	}
	bm, bmeri, ok := parseClock(b)
	if !ok {
		return 0, 0, false
	}
	// "9-10am": the meridiem on the end applies to both.
	if !ameri && bmeri && bm < 12*60 {
		if am >= 60 && am <= 12*60 {
			am %= 12 * 60
		}
	} else if !ameri && bmeri && bm >= 12*60 {
		if am < 12*60 && am >= 60 {
			am += 12 * 60
		}
	} else {
		am = afternoon(am, ameri)
	}
	if !bmeri {
		bm = afternoon(bm, bmeri)
	}
	return am, bm, true
}

// isTimeish reports whether a token looks like a clock time or time range.
func isTimeish(s string) bool {
	a, b, isRange := strings.Cut(s, "-")
	if _, _, ok := parseClock(a); !ok {
		return false
	}
	if isRange {
		_, _, ok := parseClock(b)
		return ok
	}
	// A bare number is a day-of-month unless it carries ":" or am/pm.
	if allDigits(s) && len(s) <= 2 {
		return false
	}
	return true
}

// joinSpaced glues "3 pm", "9 : 30" and "9 - 10" into single tokens.
func joinSpaced(s string) string {
	out := strings.Fields(s)
	for i := 0; i < len(out)-1; i++ {
		n := strings.ToLower(out[i+1])
		glue := n == "am" || n == "pm" || n == "a.m." || n == "p.m."
		if glue && allDigitsOrColon(out[i]) {
			out[i], out = out[i]+strings.TrimSuffix(strings.TrimSuffix(n, "."), "."), append(out[:i+1], out[i+2:]...)
			i--
		}
	}
	joined := strings.Join(out, " ")
	for _, sep := range []string{":", "-"} {
		for strings.Contains(joined, " "+sep) || strings.Contains(joined, sep+" ") {
			joined = strings.ReplaceAll(strings.ReplaceAll(joined, " "+sep, sep), sep+" ", sep)
		}
	}
	return joined
}

func allDigitsOrColon(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && r != ':' {
			return false
		}
	}
	return s != ""
}

func roundUp(t time.Time, d time.Duration) time.Time {
	return t.Add(d - time.Duration(t.UnixNano())%d).Truncate(time.Minute)
}

// SplitQuickWhen pulls a trailing "@tom 3pm" out of a title typed in the
// composer: "Standup @tom 9:30 15m".
func SplitQuickWhen(title string) (string, Span, bool) {
	i := strings.LastIndex(title, " @")
	if i < 0 {
		if strings.HasPrefix(title, "@") {
			i = -1
		} else {
			return title, Span{}, false
		}
	}
	sp, ok := ParseWhen(title[i+2:])
	if !ok {
		return title, Span{}, false
	}
	return strings.TrimSpace(title[:i+1]), sp, true
}

// ---- formatting ----------------------------------------------------------

// use24 picks the clock format; GCAL_CLOCK=12 switches to am/pm.
var use24 = os.Getenv("GCAL_CLOCK") != "12"

// Clock renders a time of day as compactly as the format allows.
func Clock(t time.Time) string {
	if use24 {
		return t.Format("15:04")
	}
	if t.Minute() == 0 {
		return strings.ToLower(t.Format("3pm"))
	}
	return strings.ToLower(t.Format("3:04pm"))
}

// Range renders an event's times: "9:30 – 10:45", or "all day".
func Range(e *gcal.Event) string {
	if e.AllDay() {
		if e.Multi() {
			return "all day · " + fmt.Sprintf("%d days", int(e.LastDay().Sub(gcal.Midnight(e.StartTime())).Hours()/24)+1)
		}
		return "all day"
	}
	return Clock(e.StartTime()) + " – " + Clock(e.EndTime())
}

// Dur renders a duration the way people say it: 45m, 1h, 1h30, 2d.
func Dur(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	switch {
	case d < time.Minute:
		return "0m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		h, m := int(d.Hours()), int(d.Minutes())%60
		if m == 0 {
			return fmt.Sprintf("%dh", h)
		}
		return fmt.Sprintf("%dh%02d", h, m)
	}
	days := int(d.Hours() / 24)
	if h := int(d.Hours()) % 24; h != 0 {
		return fmt.Sprintf("%dd%dh", days, h)
	}
	return fmt.Sprintf("%dd", days)
}

// RelDay names a date relative to today, with the colour it should carry.
func RelDay(d time.Time) (string, string) {
	n := int(gcal.Midnight(d).Sub(today()).Hours() / 24)
	switch {
	case n == 0:
		return "today", cGold
	case n == 1:
		return "tomorrow", cFoam
	case n == -1:
		return "yesterday", cMuted
	case n > 1 && n < 7:
		return d.Format("Mon"), cIris
	case n < 0:
		return fmt.Sprintf("%dd ago", -n), cMuted
	case d.Year() == today().Year():
		return d.Format("Jan 2"), cSubtle
	}
	return d.Format("Jan 2 2006"), cSubtle
}

// DayLabel is the long form used in headers: "Thursday, 29 October · today".
func DayLabel(d time.Time) string {
	s := d.Format("Monday, 2 January")
	if rel, _ := RelDay(d); rel == "today" || rel == "tomorrow" || rel == "yesterday" {
		s += " · " + rel
	}
	return s
}

// Countdown phrases the gap to a moment: "in 25m", "in 3h10", "now".
func Countdown(d time.Duration) string {
	switch {
	case d < -time.Minute:
		return Dur(-d) + " ago"
	case d < time.Minute:
		return "now"
	}
	return "in " + Dur(d)
}

func ago(ts string) string {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
	return t.Local().Format("Jan 2 2006")
}

// StartOfWeek is the Monday on or before d (Sunday with GCAL_WEEK_START=sun).
var weekStart = func() time.Weekday {
	if strings.HasPrefix(strings.ToLower(os.Getenv("GCAL_WEEK_START")), "sun") {
		return time.Sunday
	}
	return time.Monday
}()

func StartOfWeek(d time.Time) time.Time {
	d = gcal.Midnight(d)
	off := (int(d.Weekday()) - int(weekStart) + 7) % 7
	return d.AddDate(0, 0, -off)
}

func StartOfMonth(d time.Time) time.Time {
	return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.Local)
}

// minuteOfDay is how far into its day t sits, clamped to [0, 1440].
func minuteOfDay(t, day time.Time) int {
	m := int(t.Sub(gcal.Midnight(day)).Minutes())
	return int(math.Max(0, math.Min(24*60, float64(m))))
}
