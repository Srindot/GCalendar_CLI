package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

// has reports whether the rendered frame contains s.
func has(v, s string) bool { return strings.Contains(v, s) }

func TestAddRenameDelete(t *testing.T) {
	h := start(t, 140, 30, viewCal)
	if v := h.view("startup"); !has(v, "Standup") || !has(v, "Personal") {
		t.Fatalf("events not rendered:\n%s", v)
	}

	// Compose an event with a quick time suffix.
	h.keys("a")
	h.typ("Coffee with Ana @tom 10am 30m")
	if v := h.view("composing"); !has(v, "new event") || !has(v, "30m") {
		t.Errorf("composer did not preview the time:\n%s", v)
	}
	h.keys("enter")
	h.keys("esc")
	h.settle()

	var made *gcal.Event
	es, _ := h.d.Events(t0(), "primary", time.Now().AddDate(0, 0, -1), time.Now().AddDate(0, 0, 7))
	for i := range es {
		if es[i].Summary == "Coffee with Ana" {
			made = &es[i]
		}
	}
	if made == nil {
		t.Fatalf("event never reached the server; have %v", h.titles("primary"))
	}
	if got := made.StartTime(); got.Hour() != 10 || !gcal.SameDay(got, time.Now().AddDate(0, 0, 1)) {
		t.Errorf("start = %v, want 10:00 tomorrow", got)
	}
	if made.Duration() != 30*time.Minute {
		t.Errorf("duration = %v, want 30m", made.Duration())
	}

	// The cursor should be sitting on what we just made.
	if e := h.m.selected(); e == nil || e.Summary != "Coffee with Ana" {
		t.Fatalf("selection = %v, want the new event", e)
	}

	// Rename it through the popup.
	h.keys("r")
	h.keys("ctrl+e")
	h.typ(" and cake")
	h.keys("enter")
	h.settle()
	if got := h.titles("primary"); !contains(strings.Join(got, "|"), "and cake") {
		t.Errorf("rename never landed: %v", got)
	}

	// Delete, then undo.
	h.keys("d", "d")
	h.settle()
	for _, s := range h.titles("primary") {
		if contains(s, "and cake") {
			t.Fatalf("delete never landed: %v", h.titles("primary"))
		}
	}
	h.keys("u")
	h.settle()
	found := false
	for _, s := range h.titles("primary") {
		if contains(s, "and cake") {
			found = true
		}
	}
	if !found {
		t.Errorf("undo did not bring the event back: %v", h.titles("primary"))
	}
}

func TestReschedule(t *testing.T) {
	h := start(t, 140, 30, viewCal)
	// Land on a known event.
	if !h.m.selectID(idOf(h, "work", "Design review — sync engine")) {
		t.Fatal("could not select the design review")
	}
	before := h.m.selected().Duration()

	h.keys("t")
	h.typ("+2d 15:00")
	h.keys("enter")
	h.settle()

	e := h.m.find("work", idOf(h, "work", "Design review — sync engine"))
	if e == nil {
		t.Fatal("event vanished")
	}
	want := today().AddDate(0, 0, 2).Add(15 * time.Hour)
	if !e.StartTime().Equal(want) {
		t.Errorf("start = %v, want %v", e.StartTime(), want)
	}
	if e.Duration() != before {
		t.Errorf("duration changed to %v, want %v kept", e.Duration(), before)
	}

	// J nudges a quarter of an hour later, K brings it back.
	h.m.selectID(e.ID)
	h.keys("J")
	h.settle()
	if got := h.m.find("work", e.ID).StartTime(); !got.Equal(want.Add(15 * time.Minute)) {
		t.Errorf("after J start = %v, want %v", got, want.Add(15*time.Minute))
	}
	h.keys("K")
	h.settle()
	if got := h.m.find("work", e.ID).StartTime(); !got.Equal(want) {
		t.Errorf("after K start = %v, want %v", got, want)
	}
}

// idOf finds a demo event's id by title.
func idOf(h *harness, cal, title string) string {
	es, _ := h.d.Events(t0(), cal, time.Now().AddDate(0, 0, -30), time.Now().AddDate(0, 0, 60))
	for i := range es {
		if es[i].Summary == title {
			return es[i].ID
		}
	}
	h.t.Fatalf("no demo event called %q in %s", title, cal)
	return ""
}

func TestFilterAndFinder(t *testing.T) {
	h := start(t, 150, 30, viewCal)
	h.keys("/")
	h.typ("dentist")
	h.keys("enter")
	v := h.view("filtered")
	if !has(v, "Dentist") || has(v, "Sprint planning") {
		t.Errorf("filter did not narrow the list:\n%s", v)
	}
	h.keys("esc")
	if h.m.filter != "" {
		t.Error("esc did not clear the filter")
	}

	// The finder reaches across calendars and jumps to what you pick.
	h.keys("F")
	h.typ("viva")
	v = h.view("finder")
	if !has(v, "Viva") {
		t.Errorf("finder found nothing:\n%s", v)
	}
	h.keys("enter")
	h.settle()
	if e := h.m.selected(); e == nil || !contains(e.Summary, "Viva") {
		t.Errorf("finder did not jump to the event, selection = %v", h.m.selected())
	}
}

func TestBusyFreeAndRSVP(t *testing.T) {
	h := start(t, 140, 30, viewCal)
	h.m.selectID(idOf(h, "work", "1:1 with Priya"))
	e := h.m.selected()
	if e == nil {
		t.Fatal("no selection")
	}
	wasFree := e.Free()
	h.keys("x")
	h.settle()
	if h.m.find("work", e.ID).Free() == wasFree {
		t.Error("x did not flip busy/free")
	}

	h.m.selectID(e.ID)
	before := h.m.selected().RSVP()
	h.keys("v")
	h.settle()
	if got := h.m.find("work", e.ID).RSVP(); got == before {
		t.Errorf("v did not change the RSVP (still %q)", got)
	}
}

func TestReadOnlyCalendarIsProtected(t *testing.T) {
	h := start(t, 140, 30, viewCal)
	h.m.selectID(idOf(h, "holidays", "Diwali"))
	e := h.m.selected()
	if e == nil || e.CalID != "holidays" {
		t.Skip("Diwali is outside the loaded window")
	}
	h.keys("d", "d")
	h.settle()
	for _, s := range h.titles("holidays") {
		if s == "Diwali" {
			return // still there, as it should be
		}
	}
	t.Error("deleted an event on a read-only calendar")
}

func TestYankPaste(t *testing.T) {
	h := start(t, 150, 34, viewCal)
	h.m.selectID(idOf(h, "primary", "Lunch with Ravi"))
	h.keys("y", "y")
	h.keys("h")      // into the month
	h.keys("l", "l") // two days on
	day := h.m.curDay()
	h.keys("p")
	h.settle()
	n := 0
	for _, e := range h.m.on(day) {
		if e.Summary == "Lunch with Ravi" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("found %d copies on %v, want 1", n, day)
	}
}

func TestQuitWaitsForPendingWrites(t *testing.T) {
	h := start(t, 120, 24, viewCal)
	h.d.Delay = 300 * time.Millisecond
	h.keys("a")
	h.typ("Slow one @tom 9am")
	h.keys("enter", "esc")
	h.keys("q")
	if !h.m.quit {
		t.Error("q should wait for the write instead of quitting outright")
	}
	h.d.Delay = 5 * time.Millisecond
}

func TestDashboardOpensTheDay(t *testing.T) {
	h := start(t, 150, 40, viewDash)
	h.keys("j")
	e := h.m.selected()
	if e == nil {
		t.Fatal("nothing selected on the dashboard")
	}
	want := gcal.Midnight(e.StartTime())
	h.keys("enter")
	h.settle()
	if h.m.view != viewCal || !h.m.daySel {
		t.Fatalf("view=%s daySel=%v, want the calendar with that day picked",
			viewName[h.m.view], h.m.daySel)
	}
	if !gcal.SameDay(h.m.anchor, want) {
		t.Errorf("anchor = %v, want %v", h.m.anchor, want)
	}
}

func TestTaskOverlay(t *testing.T) {
	h := start(t, 140, 30, viewCal)

	// Tasks arrive in a calendar of their own and appear beside events.
	if !h.m.hasTasks() {
		t.Fatal("demo backend should supply tasks")
	}
	if c := h.m.cal(gcal.TaskCalID); c == nil || c.Summary != "Tasks" {
		t.Fatalf("no Tasks calendar in the list: %v", h.m.cals)
	}
	v := h.view("with tasks")
	if !has(v, "Laundry") || !has(v, "Standup") {
		t.Errorf("tasks and events should share the view:\n%s", v)
	}

	// A task renders as a task, not as an all-day event.
	var task *gcal.Event
	for _, e := range h.m.on(today()) {
		if e.Task && e.Summary == "Laundry" {
			task = e
		}
	}
	if task == nil {
		t.Fatal("Laundry not on today")
	}
	if !task.Free() {
		t.Error("a task has no duration and must not block time")
	}
	before := h.m.busyOn(today())

	// It is read-only: every edit path refuses rather than calling the API.
	h.m.selectID(task.ID)
	if got := h.m.selected(); got == nil || got.ID != task.ID {
		t.Fatal("could not select the task")
	}
	h.keys("d", "d")
	h.settle()
	if h.m.find(gcal.TaskCalID, task.ID) == nil {
		t.Error("dd deleted a task")
	}
	h.keys("x")
	h.settle()
	if h.m.busyOn(today()) != before {
		t.Error("x changed a task's busy state")
	}
	h.keys("t")
	if h.m.mode == modePopup {
		t.Error("t opened a reschedule popup on a task")
	}

	// Yanking a task and pasting gives a real event, not a second task.
	h.keys("y", "y")
	h.keys("p")
	h.settle()
	for _, e := range h.m.on(today()) {
		if e.Task && e.CalID != gcal.TaskCalID {
			t.Error("pasted copy is still flagged as a task")
		}
	}
}

func TestPanesAndDayPicking(t *testing.T) {
	h := start(t, 150, 34, viewCal)
	if h.m.daySel {
		t.Error("should open listing everything, with no day picked")
	}
	v := h.view("upcoming")
	if !has(v, "upcoming") {
		t.Errorf("middle pane should say it is listing what's ahead:\n%s", v)
	}
	// More than one day is on screen when nothing is picked.
	days := map[string]bool{}
	for _, s := range h.m.rows() {
		if s.e != nil {
			days[s.day.Format("2006-01-02")] = true
		}
	}
	if len(days) < 2 {
		t.Errorf("unpicked middle pane shows %d day(s), want several", len(days))
	}

	// Walk the month and open a day.
	h.keys("h")
	if h.m.focus != paneMonth {
		t.Fatal("h should reach the month pane")
	}
	start := h.m.anchor
	h.keys("l")
	if !h.m.anchor.Equal(start.AddDate(0, 0, 1)) {
		t.Errorf("l in the month moved to %v, want one day on", h.m.anchor)
	}
	h.keys("j")
	if !h.m.anchor.Equal(start.AddDate(0, 0, 8)) {
		t.Errorf("j in the month moved to %v, want a week on", h.m.anchor)
	}
	h.keys("k", "h") // back to where we started
	h.keys("enter")
	if !h.m.daySel {
		t.Fatal("enter on the month should pick the day")
	}
	if h.m.focus != paneMain {
		t.Error("picking a day should move focus to the schedule")
	}
	for _, s := range h.m.rows() {
		if s.e != nil && !s.e.Spans(h.m.anchor) {
			t.Errorf("a picked day shows %q, which is not on it", s.e.Title())
		}
	}
	h.view("day picked")

	// esc lets the day go again.
	h.keys("esc")
	if h.m.daySel {
		t.Error("esc should un-pick the day")
	}

	// And the right-hand pane is reachable and previews the selection.
	h.keys("l")
	if h.m.focus != paneDetails {
		t.Fatalf("l from the schedule should reach the details, got %v", h.m.focus)
	}
	if e := h.m.selected(); e != nil && !has(h.view("details"), e.Title()) {
		t.Error("details pane does not show the selected event")
	}
	h.keys("h")
	if h.m.focus != paneMain {
		t.Error("h should come back from the details")
	}
}

// TestEveryCalendarAlwaysShows is the promise that replaced calendar picking.
func TestEveryCalendarAlwaysShows(t *testing.T) {
	h := start(t, 150, 34, viewCal)
	for i := range h.m.cals {
		h.m.cals[i].Selected = false // Google's flag must not matter
	}
	for _, c := range h.m.cals {
		if !h.m.shown(c.ID) {
			t.Errorf("%s is hidden; every calendar must always be shown", c.Summary)
		}
	}
	// Events from a non-primary calendar really are in the merged stream.
	seen := map[string]bool{}
	for _, e := range h.m.visible() {
		seen[e.CalID] = true
	}
	for _, id := range []string{"primary", "work", "uni", "holidays"} {
		if !seen[id] {
			t.Errorf("no events from %q in the merged stream", id)
		}
	}
}

// TestHourRailIsNavigable is the point of the rail: empty hours are rows you
// can land on, and landing on one is how you say when a new event starts.
func TestHourRailIsNavigable(t *testing.T) {
	h := start(t, 120, 30, viewCal)
	h.keys("h", "enter") // pick today
	h.settle()
	if !h.m.daySel {
		t.Fatal("enter on the month should pick the day")
	}

	// There are free-hour rows, and they are reachable with j.
	free := 0
	for _, s := range h.m.rows() {
		if s.free {
			free++
		}
	}
	if free == 0 {
		t.Fatal("no empty hours on the rail; there is nowhere to put a new event")
	}
	var at slot
	for i := 0; i < 30; i++ {
		if s, ok := h.m.curSlot(); ok && s.free {
			at = s
			break
		}
		h.keys("j")
	}
	if !at.free {
		t.Fatal("j never reached an empty hour")
	}

	// a on that hour composes an event that starts at exactly that hour.
	h.keys("a")
	h.typ("Coffee")
	if sp := h.m.draftSpan(); sp.Start.Hour() != at.hour {
		t.Errorf("draft starts at %d:00, want %d:00", sp.Start.Hour(), at.hour)
	}
	h.keys("enter", "esc")
	h.settle()

	var made *gcal.Event
	for _, e := range h.m.on(h.m.anchor) {
		if e.Summary == "Coffee" {
			made = e
		}
	}
	if made == nil {
		t.Fatalf("Coffee was never created")
	}
	if got := made.StartTime(); got.Hour() != at.hour || got.Minute() != 0 {
		t.Errorf("created at %v, want %02d:00", got, at.hour)
	}
	if !gcal.SameDay(made.StartTime(), h.m.anchor) {
		t.Errorf("created on %v, want the picked day %v", made.StartTime(), h.m.anchor)
	}
}

// TestEnterOnEmptyHourCreates — Enter is the other way in, since that is what
// Enter means everywhere else on the rail.
func TestEnterOnEmptyHourCreates(t *testing.T) {
	h := start(t, 120, 30, viewCal)
	h.keys("h", "enter")
	h.settle()
	for i := 0; i < 30; i++ {
		if s, ok := h.m.curSlot(); ok && s.free {
			break
		}
		h.keys("j")
	}
	h.keys("enter")
	if h.m.mode != modeInsert {
		t.Errorf("enter on an empty hour should open the composer, mode = %v", h.m.mode)
	}
	h.keys("ctrl+c")
}

// TestTaskErrorIsSaidOnce — a missing tasks scope is worth mentioning, but
// the calendar still works without it, so it must not nag on every sync.
func TestTaskErrorIsSaidOnce(t *testing.T) {
	h := start(t, 120, 30, viewCal)
	scope := errors.New("google tasks: Request had insufficient authentication scopes. (403)")

	if got := taskErrMessage(scope); !contains(got, "gcal auth") {
		t.Errorf("message = %q, want it to say what to run", got)
	}
	if got := taskErrMessage(errors.New("google tasks: whatever (500)")); !contains(got, "whatever") {
		t.Errorf("an unknown error should still be reported verbatim, got %q", got)
	}

	h.m.toast = nil
	h.p.Send(tasksMsg{from: h.m.from, to: h.m.to, err: scope})
	time.Sleep(60 * time.Millisecond)
	if h.m.toast == nil {
		t.Fatal("the first failure should be reported")
	}
	// A second failure, with the toast already cleared, must stay quiet.
	h.m.toast = nil
	h.p.Send(tasksMsg{from: h.m.from, to: h.m.to, err: scope})
	time.Sleep(60 * time.Millisecond)
	if h.m.toast != nil {
		t.Errorf("repeat failure re-nagged: %q", h.m.toast.text)
	}
}
