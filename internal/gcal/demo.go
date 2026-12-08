package gcal

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Demo is an in-memory Backend with simulated latency, used by `gcal --demo`.
type Demo struct {
	mu     sync.Mutex
	seq    int
	cals   []Calendar
	events map[string][]Event
	Delay  time.Duration
}

func NewDemo() *Demo {
	d := &Demo{events: map[string][]Event{}, Delay: 160 * time.Millisecond}
	d.cals = []Calendar{
		{ID: "primary", Summary: "Personal", Primary: true, Selected: true, AccessRole: "owner", BgColor: "#9a9cff"},
		{ID: "work", Summary: "Work", Selected: true, AccessRole: "owner", BgColor: "#d50000"},
		{ID: "uni", Summary: "University", Selected: true, AccessRole: "writer", BgColor: "#33b679"},
		{ID: "holidays", Summary: "Holidays in India", Selected: true, AccessRole: "reader", BgColor: "#f6bf26"},
	}

	base := Midnight(time.Now())
	at := func(dayOff, hour, min int) time.Time {
		return base.AddDate(0, 0, dayOff).Add(time.Duration(hour)*time.Hour + time.Duration(min)*time.Minute)
	}
	me := &Person{Email: "you@example.com", DisplayName: "You", Self: true}

	add := func(cal string, e Event) {
		d.seq++
		e.ID = fmt.Sprintf("demo-%d", d.seq)
		e.CalID = cal
		if e.Status == "" {
			e.Status = StatusConfirmed
		}
		if e.Created == "" {
			e.Created = time.Now().Add(-time.Duration(d.seq) * 37 * time.Hour).UTC().Format(time.RFC3339)
		}
		e.Updated = time.Now().Add(-time.Duration(d.seq) * time.Hour).UTC().Format(time.RFC3339)
		d.events[cal] = append(d.events[cal], e)
	}
	timed := func(cal, title string, dayOff, h, mi int, dur time.Duration, e Event) {
		s := at(dayOff, h, mi)
		e.Summary, e.Start, e.End = title, Timed(s), Timed(s.Add(dur))
		add(cal, e)
	}
	allday := func(cal, title string, dayOff, days int, e Event) {
		s := base.AddDate(0, 0, dayOff)
		e.Summary, e.Start, e.End = title, Day(s), Day(s.AddDate(0, 0, days))
		add(cal, e)
	}
	with := func(names ...string) []Attendee {
		as := []Attendee{{Email: me.Email, DisplayName: "You", Self: true, ResponseStatus: RSVPYes}}
		st := []string{RSVPYes, RSVPNone, RSVPMaybe, RSVPNo}
		for i, n := range names {
			as = append(as, Attendee{Email: n + "@example.com", DisplayName: n, ResponseStatus: st[i%len(st)]})
		}
		return as
	}

	// A busy-but-plausible fortnight, plus a few recurring-looking standups.
	for i := -7; i <= 14; i++ {
		wd := base.AddDate(0, 0, i).Weekday()
		if wd == time.Saturday || wd == time.Sunday {
			continue
		}
		timed("work", "Standup", i, 9, 30, 15*time.Minute, Event{
			RecurringID: "standup", Attendees: with("Priya", "Arjun", "Mei"),
			HangoutLink: "https://meet.google.com/abc-defg-hij", Organizer: me,
			Description: "Quick sync. Blockers first."})
	}
	timed("work", "Design review — sync engine", 0, 11, 0, time.Hour, Event{
		Location: "Room 4B / Meet", Attendees: with("Priya", "Sam", "Jules", "Mei"),
		Description: "Walk through conflict resolution and the offline cache.\nSlides in the drive folder.",
		HangoutLink: "https://meet.google.com/xyz-1234-abc", Organizer: me})
	timed("primary", "Lunch with Ravi", 0, 13, 0, 75*time.Minute, Event{Location: "Kamat, Jubilee Hills"})
	timed("work", "1:1 with Priya", 0, 16, 0, 30*time.Minute, Event{Attendees: with("Priya"), Organizer: me})
	timed("primary", "Gym", 0, 19, 0, time.Hour, Event{Transparency: "transparent"})

	timed("uni", "Numerical Methods — lecture", 1, 10, 0, 90*time.Minute, Event{Location: "LH-3"})
	timed("work", "Sprint planning", 1, 14, 0, 2*time.Hour, Event{
		Attendees: with("Priya", "Arjun", "Sam", "Mei", "Jules"), Location: "Room 2A"})
	timed("primary", "Dentist", 1, 17, 30, 45*time.Minute, Event{Location: "Apollo Clinic"})

	timed("uni", "Lab: CFD assignment due", 2, 23, 59, time.Minute, Event{Description: "Upload the report PDF."})
	timed("work", "Interview — backend", 2, 11, 0, 45*time.Minute, Event{
		Attendees: with("Candidate", "Sam"), Description: "Systems design round."})
	timed("primary", "Call home", 2, 20, 0, 30*time.Minute, Event{})

	timed("work", "Retro", 3, 15, 0, time.Hour, Event{Attendees: with("Priya", "Arjun", "Mei")})
	timed("primary", "Film club: Stalker", 3, 20, 30, 3*time.Hour, Event{Location: "Lamakaan"})

	allday("primary", "Trip to Hampi", 5, 3, Event{Description: "Train 12785, 06:10 from Kacheguda."})
	allday("holidays", "Diwali", 9, 1, Event{Transparency: "transparent"})
	timed("work", "Quarterly review", 10, 10, 0, 90*time.Minute, Event{Attendees: with("Priya", "Director")})
	timed("uni", "Viva — project", 12, 9, 0, time.Hour, Event{Location: "Dept. office"})

	// Yesterday and last week, so moving backwards shows something.
	timed("work", "Postmortem: outage", -1, 15, 0, time.Hour, Event{Attendees: with("Sam", "Mei")})
	timed("primary", "Haircut", -2, 18, 0, 30*time.Minute, Event{})
	allday("holidays", "Gandhi Jayanti", -6, 1, Event{Transparency: "transparent"})
	return d
}

func (d *Demo) wait(ctx context.Context) error {
	select {
	case <-time.After(d.Delay):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *Demo) Calendars(ctx context.Context) ([]Calendar, error) {
	if err := d.wait(ctx); err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]Calendar(nil), d.cals...), nil
}

func (d *Demo) Events(ctx context.Context, calID string, from, to time.Time) ([]Event, error) {
	if err := d.wait(ctx); err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []Event
	for _, e := range d.events[calID] {
		if e.EndTime().After(from) && e.StartTime().Before(to) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (d *Demo) Insert(ctx context.Context, calID string, e Event) (Event, error) {
	if err := d.wait(ctx); err != nil {
		return Event{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.seq++
	e.ID = fmt.Sprintf("demo-%d", d.seq)
	e.CalID = calID
	if e.Status == "" {
		e.Status = StatusConfirmed
	}
	e.Created = time.Now().UTC().Format(time.RFC3339)
	e.Updated = e.Created
	d.events[calID] = append(d.events[calID], e)
	return e, nil
}

func (d *Demo) Patch(ctx context.Context, calID, eventID string, patch map[string]any) (Event, error) {
	if err := d.wait(ctx); err != nil {
		return Event{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.events[calID] {
		e := &d.events[calID][i]
		if e.ID != eventID {
			continue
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
			case "colorId":
				e.ColorID = s
			case "start", "end":
				w := When{}
				if mm, ok := v.(map[string]any); ok {
					w.Date, _ = mm["date"].(string)
					w.DateTime, _ = mm["dateTime"].(string)
				} else if ww, ok := v.(When); ok {
					w = ww
				}
				if k == "start" {
					e.Start = w
				} else {
					e.End = w
				}
			case "attendees":
				if as, ok := v.([]Attendee); ok {
					e.Attendees = as
				}
			}
		}
		e.Updated = time.Now().UTC().Format(time.RFC3339)
		return *e, nil
	}
	return Event{}, errors.New("no such event")
}

func (d *Demo) Delete(ctx context.Context, calID, eventID string) error {
	if err := d.wait(ctx); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	es := d.events[calID]
	for i, e := range es {
		if e.ID == eventID {
			d.events[calID] = append(es[:i:i], es[i+1:]...)
			return nil
		}
	}
	return nil
}

func (d *Demo) Move(ctx context.Context, calID, eventID, destID string) (Event, error) {
	if err := d.wait(ctx); err != nil {
		return Event{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	es := d.events[calID]
	for i, e := range es {
		if e.ID == eventID {
			d.events[calID] = append(es[:i:i], es[i+1:]...)
			e.CalID = destID
			d.events[destID] = append(d.events[destID], e)
			return e, nil
		}
	}
	return Event{}, errors.New("no such event")
}

func (d *Demo) SetVisible(ctx context.Context, calID string, on bool) error {
	if err := d.wait(ctx); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.cals {
		if d.cals[i].ID == calID {
			d.cals[i].Selected = on
		}
	}
	return nil
}

// DueTasks gives the demo a handful of dated tasks, so --demo shows the task
// overlay the same way a real account does.
func (d *Demo) DueTasks(ctx context.Context, from, to time.Time) ([]Event, error) {
	if err := d.wait(ctx); err != nil {
		return nil, err
	}
	base := Midnight(time.Now())
	rows := []TaskRow{
		{ID: "t1", Title: "Gym", ListTitle: "Daily Reminders", Due: base},
		{ID: "t2", Title: "Laundry", ListTitle: "Daily Reminders", Due: base},
		{ID: "t3", Title: "wordle", ListTitle: "Daily Reminders", Due: base, Done: true},
		{ID: "t4", Title: "Submit CFD report", ListTitle: "Academics", Due: base.AddDate(0, 0, 1),
			Notes: "Upload the PDF before midnight."},
		{ID: "t5", Title: "Renew library books", ListTitle: "General Reminder", Due: base.AddDate(0, 0, 4)},
	}
	var out []Event
	for _, r := range rows {
		if r.Due.Before(from) || !r.Due.Before(to) {
			continue
		}
		out = append(out, TaskEvent(r))
	}
	return out, nil
}
