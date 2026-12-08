// Package gcal is a small Google Calendar REST client plus an in-memory demo backend.
package gcal

import (
	"context"
	"sort"
	"strings"
	"time"
)

// Calendar is one entry from the user's calendar list.
type Calendar struct {
	ID          string `json:"id"`
	Summary     string `json:"summary"`
	Description string `json:"description,omitempty"`
	TimeZone    string `json:"timeZone,omitempty"`
	ColorID     string `json:"colorId,omitempty"`
	BgColor     string `json:"backgroundColor,omitempty"`
	Primary     bool   `json:"primary,omitempty"`
	Selected    bool   `json:"selected,omitempty"`
	AccessRole  string `json:"accessRole,omitempty"`
	Deleted     bool   `json:"deleted,omitempty"`
}

// Writable reports whether we may create or change events here.
func (c *Calendar) Writable() bool { return c.AccessRole == "owner" || c.AccessRole == "writer" }

// When is Google's start/end object: either an all-day Date or a DateTime.
type When struct {
	Date     string `json:"date,omitempty"`     // "2026-10-29" for all-day
	DateTime string `json:"dateTime,omitempty"` // RFC3339
	TimeZone string `json:"timeZone,omitempty"`
}

type Attendee struct {
	Email          string `json:"email,omitempty"`
	DisplayName    string `json:"displayName,omitempty"`
	ResponseStatus string `json:"responseStatus,omitempty"` // needsAction|declined|tentative|accepted
	Self           bool   `json:"self,omitempty"`
	Organizer      bool   `json:"organizer,omitempty"`
	Optional       bool   `json:"optional,omitempty"`
}

type Person struct {
	Email       string `json:"email,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	Self        bool   `json:"self,omitempty"`
}

type Event struct {
	ID          string `json:"id,omitempty"`
	Summary     string `json:"summary,omitempty"`
	Description string `json:"description,omitempty"`
	Location    string `json:"location,omitempty"`
	Start       When   `json:"start"`
	End         When   `json:"end"`
	Status      string `json:"status,omitempty"` // confirmed|tentative|cancelled
	// Transparency "transparent" means the event does not block time.
	Transparency string     `json:"transparency,omitempty"`
	ColorID      string     `json:"colorId,omitempty"`
	Recurrence   []string   `json:"recurrence,omitempty"`
	RecurringID  string     `json:"recurringEventId,omitempty"`
	HangoutLink  string     `json:"hangoutLink,omitempty"`
	HTMLLink     string     `json:"htmlLink,omitempty"`
	Attendees    []Attendee `json:"attendees,omitempty"`
	Organizer    *Person    `json:"organizer,omitempty"`
	Creator      *Person    `json:"creator,omitempty"`
	Updated      string     `json:"updated,omitempty"`
	Created      string     `json:"created,omitempty"`

	// CalID is stamped locally; the API never sends it back on an event.
	CalID string `json:"calId,omitempty"`

	// A task borrowed from Google Tasks, drawn alongside real events. Tasks
	// carry a due date but never a time, so they always render all-day, and
	// they are read-only: gcal will not write back to the Tasks API.
	Task     bool   `json:"task,omitempty"`
	TaskList string `json:"taskList,omitempty"`
	TaskDone bool   `json:"taskDone,omitempty"`
}

// TaskCalID is the synthetic calendar tasks are filed under, so they pick up
// tinting, the legend and the show/hide toggle like any other calendar.
const TaskCalID = "gcal:tasks"

const (
	StatusConfirmed = "confirmed"
	StatusTentative = "tentative"
	StatusCancelled = "cancelled"

	RSVPYes   = "accepted"
	RSVPNo    = "declined"
	RSVPMaybe = "tentative"
	RSVPNone  = "needsAction"
)

// AllDay reports whether the event occupies whole days rather than a span of
// clock time.
func (e *Event) AllDay() bool { return e.Start.Date != "" }

// Free reports whether the event leaves its time available.
func (e *Event) Free() bool { return e.Transparency == "transparent" }

func (e *Event) Cancelled() bool { return e.Status == StatusCancelled }

// Title is the summary, or a placeholder for the untitled events Google allows.
func (e *Event) Title() string {
	if s := strings.TrimSpace(e.Summary); s != "" {
		return s
	}
	return "(no title)"
}

// StartTime is the local start. All-day events start at local midnight.
func (e *Event) StartTime() time.Time { return e.Start.Time() }

// EndTime is the local end. Google stores all-day ends exclusively, so a
// one-day event ends on the following date; keep that, callers subtract.
func (e *Event) EndTime() time.Time {
	t := e.End.Time()
	if t.IsZero() {
		if s := e.StartTime(); !s.IsZero() {
			return s.Add(time.Hour)
		}
	}
	return t
}

// Duration is how long the event lasts.
func (e *Event) Duration() time.Duration { return e.EndTime().Sub(e.StartTime()) }

// LastDay is the final calendar day the event touches (inclusive).
func (e *Event) LastDay() time.Time {
	end := e.EndTime()
	if e.AllDay() {
		end = end.Add(-time.Second)
	} else if end.Equal(Midnight(end)) {
		end = end.Add(-time.Second)
	}
	d := Midnight(end)
	if s := Midnight(e.StartTime()); d.Before(s) {
		return s
	}
	return d
}

// Spans reports whether the event covers the whole of day d.
func (e *Event) Spans(d time.Time) bool {
	d = Midnight(d)
	return !Midnight(e.StartTime()).After(d) && !e.LastDay().Before(d)
}

// Multi reports whether the event stretches across more than one day.
func (e *Event) Multi() bool { return e.LastDay().After(Midnight(e.StartTime())) }

// RSVP is the signed-in user's response, if they are an attendee.
func (e *Event) RSVP() string {
	for _, a := range e.Attendees {
		if a.Self {
			return a.ResponseStatus
		}
	}
	return ""
}

// Meeting reports whether anyone else is invited.
func (e *Event) Meeting() bool { return len(e.Attendees) > 1 }

// Live reports whether now falls inside the event.
func (e *Event) Live(now time.Time) bool {
	return !e.StartTime().After(now) && e.EndTime().After(now)
}

// Time parses a When into local time; zero if unset.
func (w When) Time() time.Time {
	if w.Date != "" {
		if d, err := time.ParseInLocation("2006-01-02", w.Date, time.Local); err == nil {
			return d
		}
	}
	if w.DateTime != "" {
		if d, err := time.Parse(time.RFC3339, w.DateTime); err == nil {
			return d.Local()
		}
	}
	return time.Time{}
}

// Midnight is the start of t's local calendar day.
func Midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
}

// SameDay reports whether a and b fall on the same local calendar day.
func SameDay(a, b time.Time) bool { return Midnight(a).Equal(Midnight(b)) }

// Timed builds the wire form of a clock-time boundary.
func Timed(t time.Time) When { return When{DateTime: t.Format(time.RFC3339)} }

// Day builds the wire form of an all-day boundary.
func Day(t time.Time) When { return When{Date: t.Format("2006-01-02")} }

// SortEvents orders events by start, all-day first within a day, then title.
func SortEvents(es []*Event) {
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		as, bs := a.StartTime(), b.StartTime()
		if ad, bd := Midnight(as), Midnight(bs); !ad.Equal(bd) {
			return ad.Before(bd)
		}
		if a.AllDay() != b.AllDay() {
			return a.AllDay()
		}
		if !as.Equal(bs) {
			return as.Before(bs)
		}
		if a.Duration() != b.Duration() {
			return a.Duration() > b.Duration()
		}
		return a.Title() < b.Title()
	})
}

// TaskSource is an optional Backend extension. A backend that implements it
// can also supply tasks with due dates, already shaped as all-day events.
type TaskSource interface {
	DueTasks(ctx context.Context, from, to time.Time) ([]Event, error)
}

// Backend is everything the UI needs from a calendar store.
type Backend interface {
	Calendars(ctx context.Context) ([]Calendar, error)
	// Events returns every instance between from and to, recurrences expanded.
	Events(ctx context.Context, calID string, from, to time.Time) ([]Event, error)
	Insert(ctx context.Context, calID string, e Event) (Event, error)
	// Patch sends a partial update; a nil value clears the field.
	Patch(ctx context.Context, calID, eventID string, patch map[string]any) (Event, error)
	Delete(ctx context.Context, calID, eventID string) error
	Move(ctx context.Context, calID, eventID, destID string) (Event, error)
	SetVisible(ctx context.Context, calID string, on bool) error
}
