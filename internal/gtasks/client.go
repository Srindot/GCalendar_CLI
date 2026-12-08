// Package gtasks is a read-only Google Tasks client. gcal uses it to draw
// tasks that carry a due date alongside real calendar events.
package gtasks

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const apiBase = "https://tasks.googleapis.com/tasks/v1"

// Scope is the least we can ask for: reading tasks, never changing them.
const Scope = "https://www.googleapis.com/auth/tasks.readonly"

type List struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type Task struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Notes   string `json:"notes,omitempty"`
	Status  string `json:"status,omitempty"` // "needsAction" | "completed"
	Due     string `json:"due,omitempty"`    // RFC3339, but only the date part is meaningful
	Parent  string `json:"parent,omitempty"`
	Updated string `json:"updated,omitempty"`
	Deleted bool   `json:"deleted,omitempty"`
	Hidden  bool   `json:"hidden,omitempty"`

	// ListTitle is stamped locally; the API never sends it on a task.
	ListTitle string `json:"-"`
}

func (t *Task) Done() bool { return t.Status == "completed" }

// DueDate reads the due field as a local calendar date. Google stores task
// dues at midnight UTC and ignores any time of day, so there is never a clock
// time to recover here — only the date.
func (t *Task) DueDate() (time.Time, bool) {
	if t.Due == "" {
		return time.Time{}, false
	}
	d, err := time.Parse(time.RFC3339, t.Due)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.Local), true
}

type Client struct{ hc *http.Client }

func NewClient(hc *http.Client) *Client { return &Client{hc: hc} }

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	u := apiBase + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var ae struct {
			Error struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		b, _ := io.ReadAll(resp.Body)
		if json.Unmarshal(b, &ae) == nil && ae.Error.Message != "" {
			return fmt.Errorf("google tasks: %s (%d)", ae.Error.Message, resp.StatusCode)
		}
		return fmt.Errorf("google tasks: %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) Lists(ctx context.Context) ([]List, error) {
	var all []List
	token := ""
	for {
		q := url.Values{"maxResults": {"100"}}
		if token != "" {
			q.Set("pageToken", token)
		}
		var page struct {
			Items         []List `json:"items"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := c.get(ctx, "/users/@me/lists", q, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if token = page.NextPageToken; token == "" {
			return all, nil
		}
	}
}

// Tasks returns one list's tasks. Completed-and-hidden ones are dropped; a
// task completed today is still worth showing, struck through.
func (c *Client) Tasks(ctx context.Context, listID string) ([]Task, error) {
	var all []Task
	token := ""
	for {
		q := url.Values{"maxResults": {"100"}, "showCompleted": {"true"}, "showHidden": {"true"}}
		if token != "" {
			q.Set("pageToken", token)
		}
		var page struct {
			Items         []Task `json:"items"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := c.get(ctx, "/lists/"+url.PathEscape(listID)+"/tasks", q, &page); err != nil {
			return nil, err
		}
		for _, t := range page.Items {
			if !t.Deleted {
				all = append(all, t)
			}
		}
		if token = page.NextPageToken; token == "" {
			return all, nil
		}
	}
}

// Row is one dated task, matching the shape gcal asks for.
type Row struct {
	ID, Title, Notes, ListTitle string
	Due                         time.Time
	Done                        bool
	Updated                     string
}

// Due returns every task across every list that carries a due date inside
// [from, to). Lists are walked concurrently; a user can easily have twenty.
func (c *Client) Due(ctx context.Context, from, to time.Time) ([]Task, error) {
	lists, err := c.Lists(ctx)
	if err != nil {
		return nil, err
	}
	type result struct {
		ts  []Task
		err error
	}
	ch := make(chan result, len(lists))
	for _, l := range lists {
		go func(l List) {
			ts, err := c.Tasks(ctx, l.ID)
			for i := range ts {
				ts[i].ListTitle = l.Title
			}
			ch <- result{ts, err}
		}(l)
	}
	var out []Task
	var firstErr error
	for range lists {
		r := <-ch
		if r.err != nil {
			if firstErr == nil {
				firstErr = r.err
			}
			continue
		}
		for _, t := range r.ts {
			d, ok := t.DueDate()
			if !ok || d.Before(from) || !d.Before(to) {
				continue
			}
			out = append(out, t)
		}
	}
	if out == nil && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}
