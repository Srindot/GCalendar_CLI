package gcal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const apiBase = "https://www.googleapis.com/calendar/v3"

// Client talks to the Google Calendar REST API using an authenticated http.Client.
type Client struct {
	hc    *http.Client
	tasks TaskLister
}

func NewClient(hc *http.Client) *Client { return &Client{hc: hc} }

type apiError struct {
	Error struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) do(ctx context.Context, method, path string, q url.Values, body, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	u := apiBase + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var ae apiError
		b, _ := io.ReadAll(resp.Body)
		if json.Unmarshal(b, &ae) == nil && ae.Error.Message != "" {
			return fmt.Errorf("google calendar: %s (%d)", ae.Error.Message, resp.StatusCode)
		}
		return fmt.Errorf("google calendar: %s", resp.Status)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func esc(s string) string { return url.PathEscape(s) }

// pages walks a paginated collection, appending each page's items.
func pages[T any](ctx context.Context, c *Client, path string, q url.Values, keep func(T) bool) ([]T, error) {
	var all []T
	token := ""
	for {
		p := url.Values{}
		for k, v := range q {
			p[k] = v
		}
		if token != "" {
			p.Set("pageToken", token)
		}
		var page struct {
			Items         []T    `json:"items"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := c.do(ctx, "GET", path, p, nil, &page); err != nil {
			return nil, err
		}
		for _, it := range page.Items {
			if keep == nil || keep(it) {
				all = append(all, it)
			}
		}
		if token = page.NextPageToken; token == "" {
			return all, nil
		}
	}
}

func (c *Client) Calendars(ctx context.Context) ([]Calendar, error) {
	q := url.Values{"maxResults": {"250"}, "showHidden": {"true"}}
	cs, err := pages(ctx, c, "/users/me/calendarList", q, func(cal Calendar) bool { return !cal.Deleted })
	if err != nil {
		return nil, err
	}
	// The primary calendar first, then the rest as Google ordered them.
	for i, cal := range cs {
		if cal.Primary && i > 0 {
			cs = append([]Calendar{cal}, append(cs[:i:i], cs[i+1:]...)...)
			break
		}
	}
	return cs, nil
}

func (c *Client) Events(ctx context.Context, calID string, from, to time.Time) ([]Event, error) {
	q := url.Values{
		"maxResults":   {"2500"},
		"singleEvents": {"true"}, // expand recurrences into instances
		"orderBy":      {"startTime"},
		"timeMin":      {from.Format(time.RFC3339)},
		"timeMax":      {to.Format(time.RFC3339)},
	}
	es, err := pages(ctx, c, "/calendars/"+esc(calID)+"/events", q, func(e Event) bool { return !e.Cancelled() })
	if err != nil {
		return nil, err
	}
	for i := range es {
		es[i].CalID = calID
	}
	return es, nil
}

// writableEvent is the half of an event Google will accept on a write.
// Marshalling the whole Event is not an option: output-only fields such as
// created, updated, htmlLink, organizer and creator make Google reject the
// request with a bare 400, and so do gcal's own local fields (calId, task).
type writableEvent struct {
	Summary      string             `json:"summary,omitempty"`
	Description  string             `json:"description,omitempty"`
	Location     string             `json:"location,omitempty"`
	Start        When               `json:"start"`
	End          When               `json:"end"`
	Status       string             `json:"status,omitempty"`
	Transparency string             `json:"transparency,omitempty"`
	ColorID      string             `json:"colorId,omitempty"`
	Recurrence   []string           `json:"recurrence,omitempty"`
	Attendees    []writableAttendee `json:"attendees,omitempty"`
}

// writableAttendee likewise drops self and organizer, which Google sets.
type writableAttendee struct {
	Email          string `json:"email,omitempty"`
	DisplayName    string `json:"displayName,omitempty"`
	ResponseStatus string `json:"responseStatus,omitempty"`
	Optional       bool   `json:"optional,omitempty"`
}

// WritableAttendees shapes an attendee list for a write.
func WritableAttendees(as []Attendee) []writableAttendee {
	if len(as) == 0 {
		return nil
	}
	out := make([]writableAttendee, 0, len(as))
	for _, a := range as {
		out = append(out, writableAttendee{
			Email: a.Email, DisplayName: a.DisplayName,
			ResponseStatus: a.ResponseStatus, Optional: a.Optional,
		})
	}
	return out
}

func forWrite(e Event) writableEvent {
	return writableEvent{
		Summary: e.Summary, Description: e.Description, Location: e.Location,
		Start: e.Start, End: e.End, Status: e.Status,
		Transparency: e.Transparency, ColorID: e.ColorID,
		Recurrence: e.Recurrence, Attendees: WritableAttendees(e.Attendees),
	}
}

func (c *Client) Insert(ctx context.Context, calID string, e Event) (Event, error) {
	var out Event
	err := c.do(ctx, "POST", "/calendars/"+esc(calID)+"/events", nil, forWrite(e), &out)
	out.CalID = calID
	return out, err
}

func (c *Client) Patch(ctx context.Context, calID, eventID string, patch map[string]any) (Event, error) {
	var out Event
	err := c.do(ctx, "PATCH", "/calendars/"+esc(calID)+"/events/"+esc(eventID), nil, patch, &out)
	out.CalID = calID
	return out, err
}

func (c *Client) Delete(ctx context.Context, calID, eventID string) error {
	err := c.do(ctx, "DELETE", "/calendars/"+esc(calID)+"/events/"+esc(eventID), nil, nil, nil)
	// Deleting an instance Google already dropped is not an error worth showing.
	if err != nil && isGone(err) {
		return nil
	}
	return err
}

func isGone(err error) bool {
	s := err.Error()
	return contains(s, "(410)") || contains(s, "(404)")
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func (c *Client) Move(ctx context.Context, calID, eventID, destID string) (Event, error) {
	var out Event
	q := url.Values{"destination": {destID}}
	err := c.do(ctx, "POST", "/calendars/"+esc(calID)+"/events/"+esc(eventID)+"/move", q, nil, &out)
	out.CalID = destID
	return out, err
}

func (c *Client) SetVisible(ctx context.Context, calID string, on bool) error {
	return c.do(ctx, "PATCH", "/users/me/calendarList/"+esc(calID), nil, map[string]any{"selected": on}, nil)
}

// ---- tasks ---------------------------------------------------------------

// WithTasks attaches a Google Tasks source, so DueTasks starts returning the
// user's dated tasks. Without it the client simply has no tasks to offer.
func (c *Client) WithTasks(t TaskLister) *Client { c.tasks = t; return c }

// TaskLister is the slice of the Tasks API gcal needs; internal/gtasks
// satisfies it.
type TaskLister interface {
	Due(ctx context.Context, from, to time.Time) ([]TaskRow, error)
}

// TaskRow is one dated task, in the shape gcal wants it.
type TaskRow struct {
	ID, Title, Notes, ListTitle string
	Due                         time.Time
	Done                        bool
	Updated                     string
}

// DueTasks renders the dated tasks in [from, to) as all-day events.
func (c *Client) DueTasks(ctx context.Context, from, to time.Time) ([]Event, error) {
	if c.tasks == nil {
		return nil, nil
	}
	rows, err := c.tasks.Due(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]Event, 0, len(rows))
	for _, r := range rows {
		out = append(out, TaskEvent(r))
	}
	return out, nil
}

// TaskEvent shapes one task as the all-day, non-blocking event gcal draws.
func TaskEvent(r TaskRow) Event {
	d := Midnight(r.Due)
	return Event{
		ID:          "task:" + r.ID,
		Summary:     r.Title,
		Description: r.Notes,
		Start:       Day(d),
		End:         Day(d.AddDate(0, 0, 1)),
		Status:      StatusConfirmed,
		// A task has no duration, so it must never eat into "booked" hours.
		Transparency: "transparent",
		CalID:        TaskCalID,
		Task:         true,
		TaskList:     r.ListTitle,
		TaskDone:     r.Done,
		Updated:      r.Updated,
	}
}
