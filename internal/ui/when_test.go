package ui

import (
	"testing"
	"time"
)

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestParseDate(t *testing.T) {
	base := today()
	cases := []struct {
		in   string
		want time.Time
	}{
		{"today", base},
		{"tom", base.AddDate(0, 0, 1)},
		{"tomorrow", base.AddDate(0, 0, 1)},
		{"yesterday", base.AddDate(0, 0, -1)},
		{"+3", base.AddDate(0, 0, 3)},
		{"+3d", base.AddDate(0, 0, 3)},
		{"+2w", base.AddDate(0, 0, 14)},
		{"+1m", base.AddDate(0, 1, 0)},
		{"-1d", base.AddDate(0, 0, -1)},
		{"in 5 days", base.AddDate(0, 0, 5)},
		{"2030-12-25", mustDate(t, "2030-12-25 00:00")},
		{"25/12/2030", mustDate(t, "2030-12-25 00:00")},
	}
	for _, c := range cases {
		got, ok := ParseDate(c.in)
		if !ok || !got.Equal(c.want) {
			t.Errorf("ParseDate(%q) = %v, %v; want %v", c.in, got, ok, c.want)
		}
	}
	// A weekday always lands in the future, never today.
	for _, w := range []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"} {
		d, ok := ParseDate(w)
		if !ok {
			t.Fatalf("ParseDate(%q) failed", w)
		}
		if !d.After(base) || d.Sub(base) > 7*24*time.Hour {
			t.Errorf("ParseDate(%q) = %v, want within the next week", w, d)
		}
	}
	for _, bad := range []string{"gibberish", "+", "+xd", "32"} {
		if d, ok := ParseDate(bad); ok && !d.IsZero() {
			t.Errorf("ParseDate(%q) = %v, want failure", bad, d)
		}
	}
	// An empty expression means "none", not an error.
	if d, ok := ParseDate(""); !ok || !d.IsZero() {
		t.Errorf(`ParseDate("") = %v, %v; want zero, true`, d, ok)
	}
}

func TestParseDur(t *testing.T) {
	cases := []struct {
		in   string
		want time.Duration
	}{
		{"30m", 30 * time.Minute},
		{"90m", 90 * time.Minute},
		{"1h", time.Hour},
		{"1h30", 90 * time.Minute},
		{"1h30m", 90 * time.Minute},
		{"1.5h", 90 * time.Minute},
		{"2hr", 2 * time.Hour},
		{"45min", 45 * time.Minute},
		{"2d", 48 * time.Hour},
	}
	for _, c := range cases {
		got, ok := ParseDur(c.in)
		if !ok || got != c.want {
			t.Errorf("ParseDur(%q) = %v, %v; want %v", c.in, got, ok, c.want)
		}
	}
	for _, bad := range []string{"", "soon", "30", "h"} {
		if d, ok := ParseDur(bad); ok {
			t.Errorf("ParseDur(%q) = %v, want failure", bad, d)
		}
	}
}

func TestParseWhen(t *testing.T) {
	base := today()
	tomorrow := base.AddDate(0, 0, 1)
	hm := func(d time.Time, h, m int) time.Time {
		return d.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
	}
	cases := []struct {
		in         string
		start, end time.Time
		allDay     bool
	}{
		{"tom", tomorrow, tomorrow.AddDate(0, 0, 1), true},
		{"tom 3pm", hm(tomorrow, 15, 0), hm(tomorrow, 16, 0), false},
		{"tom 15:00", hm(tomorrow, 15, 0), hm(tomorrow, 16, 0), false},
		{"tom 3pm 90m", hm(tomorrow, 15, 0), hm(tomorrow, 16, 30), false},
		{"tom 9:30-10:45", hm(tomorrow, 9, 30), hm(tomorrow, 10, 45), false},
		{"tom 9:30 to 10:45", hm(tomorrow, 9, 30), hm(tomorrow, 10, 45), false},
		{"tom 09:30-10:45", hm(tomorrow, 9, 30), hm(tomorrow, 10, 45), false},
		{"tom noon", hm(tomorrow, 12, 0), hm(tomorrow, 13, 0), false},
		{"tom 3 pm", hm(tomorrow, 15, 0), hm(tomorrow, 16, 0), false},
		// A bare afternoon hour is read as the afternoon, not dawn.
		{"tom 3-4", hm(tomorrow, 15, 0), hm(tomorrow, 16, 0), false},
		{"tom 9-10", hm(tomorrow, 9, 0), hm(tomorrow, 10, 0), false},
		{"tom all day", tomorrow, tomorrow.AddDate(0, 0, 1), true},
		{"+2d 14:00", hm(base.AddDate(0, 0, 2), 14, 0), hm(base.AddDate(0, 0, 2), 15, 0), false},
	}
	for _, c := range cases {
		sp, ok := ParseWhen(c.in)
		if !ok {
			t.Errorf("ParseWhen(%q) failed", c.in)
			continue
		}
		if !sp.Start.Equal(c.start) || !sp.End.Equal(c.end) || sp.AllDay != c.allDay {
			t.Errorf("ParseWhen(%q) = %v–%v allDay=%v; want %v–%v allDay=%v",
				c.in, sp.Start, sp.End, sp.AllDay, c.start, c.end, c.allDay)
		}
	}
	// A bare clock time rolls to the next time it comes round.
	sp, ok := ParseWhen("3pm")
	if !ok || sp.Start.Before(time.Now()) {
		t.Errorf(`ParseWhen("3pm") = %v, %v; want a moment still to come`, sp.Start, ok)
	}
	for _, bad := range []string{"", "whenever", "the 32nd"} {
		if sp, ok := ParseWhen(bad); ok {
			t.Errorf("ParseWhen(%q) = %v, want failure", bad, sp)
		}
	}
}

func TestSplitQuickWhen(t *testing.T) {
	title, sp, ok := SplitQuickWhen("Lunch with Ravi @tom 1pm 90m")
	if !ok {
		t.Fatal("SplitQuickWhen failed")
	}
	if title != "Lunch with Ravi" {
		t.Errorf("title = %q, want %q", title, "Lunch with Ravi")
	}
	if sp.Dur() != 90*time.Minute {
		t.Errorf("duration = %v, want 1h30m", sp.Dur())
	}
	// No "@" means the whole string is the title.
	if tt, _, ok := SplitQuickWhen("Just a title"); ok || tt != "Just a title" {
		t.Errorf("SplitQuickWhen(plain) = %q, %v", tt, ok)
	}
	// An "@" followed by nonsense is part of the title, not a date.
	if tt, _, ok := SplitQuickWhen("Email @someone"); ok || tt != "Email @someone" {
		t.Errorf("SplitQuickWhen(@someone) = %q, %v", tt, ok)
	}
}

func TestDurFormat(t *testing.T) {
	cases := map[time.Duration]string{
		30 * time.Minute: "30m",
		time.Hour:        "1h",
		90 * time.Minute: "1h30",
		25 * time.Hour:   "1d1h",
		48 * time.Hour:   "2d",
	}
	for d, want := range cases {
		if got := Dur(d); got != want {
			t.Errorf("Dur(%v) = %q, want %q", d, got, want)
		}
	}
}
