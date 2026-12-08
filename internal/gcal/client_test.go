package gcal

import (
	"encoding/json"
	"testing"
	"time"
)

// TestInsertBodyIsWritableOnly guards the bug that made every "add" fail with
// a bare 400: Google rejects an insert outright if it carries an output-only
// field, so the payload must be built from writable fields alone.
func TestInsertBodyIsWritableOnly(t *testing.T) {
	day := Midnight(time.Now())
	e := Event{
		ID: "local-1", Summary: "hello", Status: StatusConfirmed, CalID: "primary",
		Created: "2026-10-29T00:00:00Z", Updated: "2026-10-29T00:00:00Z",
		HTMLLink: "https://example.invalid", HangoutLink: "https://meet.invalid",
		RecurringID: "series-1",
		Organizer:   &Person{Email: "a@example.com", Self: true},
		Creator:     &Person{Email: "a@example.com", Self: true},
		Task:        true, TaskList: "Daily Reminders", TaskDone: true,
		Attendees: []Attendee{{Email: "b@example.com", ResponseStatus: RSVPYes,
			Self: true, Organizer: true}},
	}
	e.Start, e.End = Timed(day.Add(9*time.Hour)), Timed(day.Add(10*time.Hour))

	b, err := json.Marshal(forWrite(e))
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if err := json.Unmarshal(b, &sent); err != nil {
		t.Fatal(err)
	}

	// Output-only on the event, plus gcal's own local bookkeeping.
	for _, k := range []string{"created", "updated", "htmlLink", "hangoutLink",
		"recurringEventId", "organizer", "creator", "id", "calId",
		"task", "taskList", "taskDone"} {
		if _, ok := sent[k]; ok {
			t.Errorf("insert body carries output-only field %q — Google answers 400", k)
		}
	}
	// What must survive.
	for _, k := range []string{"summary", "start", "end", "status"} {
		if _, ok := sent[k]; !ok {
			t.Errorf("insert body is missing %q", k)
		}
	}
	if sent["summary"] != "hello" {
		t.Errorf("summary = %v", sent["summary"])
	}

	// Attendees get the same treatment: self and organizer are Google's to set.
	as, _ := sent["attendees"].([]any)
	if len(as) != 1 {
		t.Fatalf("attendees = %v", sent["attendees"])
	}
	a := as[0].(map[string]any)
	for _, k := range []string{"self", "organizer"} {
		if _, ok := a[k]; ok {
			t.Errorf("attendee carries output-only field %q", k)
		}
	}
	if a["email"] != "b@example.com" || a["responseStatus"] != RSVPYes {
		t.Errorf("attendee lost what matters: %v", a)
	}
}
