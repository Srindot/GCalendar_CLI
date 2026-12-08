// gcal — a fast, vim-flavoured Google Calendar client for the terminal.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Srindot/cli-gcal/internal/gcal"
	"github.com/Srindot/cli-gcal/internal/gtasks"
	"github.com/Srindot/cli-gcal/internal/ui"
)

var (
	rose   = lipgloss.NewStyle().Foreground(lipgloss.Color("#ebbcba"))
	iris   = lipgloss.NewStyle().Foreground(lipgloss.Color("#c4a7e7"))
	foam   = lipgloss.NewStyle().Foreground(lipgloss.Color("#9ccfd8"))
	pine   = lipgloss.NewStyle().Foreground(lipgloss.Color("#31748f"))
	gold   = lipgloss.NewStyle().Foreground(lipgloss.Color("#f6c177"))
	love   = lipgloss.NewStyle().Foreground(lipgloss.Color("#eb6f92"))
	muted  = lipgloss.NewStyle().Foreground(lipgloss.Color("#6e6a86"))
	subtle = lipgloss.NewStyle().Foreground(lipgloss.Color("#908caa"))
	text   = lipgloss.NewStyle().Foreground(lipgloss.Color("#e0def4"))
)

func dir(env, fallback string) string {
	if d := os.Getenv(env); d != "" {
		return filepath.Join(d, "gcal")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, fallback, "gcal")
}

var (
	configDir = dir("XDG_CONFIG_HOME", ".config")
	cacheDir  = dir("XDG_CACHE_HOME", ".cache")
)

const usage = `gcal — Google Calendar in your terminal

usage
  gcal                        open the dashboard
  gcal dash                   open straight into the dashboard
  gcal --demo                 try it with sample data (no account needed)
  gcal setup                  guided one-time Google setup (start here)
  gcal auth                   sign in again (after setup)

  gcal next [n]               print what's coming up
  gcal today | tomorrow       print one day's schedule
  gcal on <date>              print any day  (fri, +3d, dec 25, 2026-12-25)
  gcal agenda [days]          print the next few days
  gcal cals                   print your calendars
  gcal add <text>             add an event  ("Lunch @tom 1pm 90m")
  gcal free [length]          find the next free slot
  gcal logout                 forget the stored token

press ? inside the TUI for keys`

func main() {
	demo := flag.Bool("demo", false, "use sample data")
	flag.Usage = func() { fmt.Fprintln(os.Stderr, usage) }
	flag.Parse()
	args := flag.Args()

	ui.Opener = openBrowser

	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "setup", "init":
		must(setup())
		return
	case "auth", "login":
		must(login())
		return
	case "logout":
		os.Remove(filepath.Join(configDir, "token.json"))
		os.Remove(filepath.Join(cacheDir, "cache.json"))
		fmt.Println(muted.Render("logged out"))
		return
	case "help", "-h", "--help":
		fmt.Println(usage)
		return
	}

	var be gcal.Backend
	var err error
	if *demo {
		be, err = gcal.NewDemo(), nil
	} else {
		be, err = backend()
	}
	if errors.Is(err, gcal.ErrNoCredentials) && cmd == "" && isTTY() {
		fmt.Println(rose.Render("✿ ") + text.Render("gcal isn't connected to Google yet."))
		if (asker{bufio.NewReader(os.Stdin)}).yes(text.Render("  set it up now?")) {
			must(setup())
			be, err = backend()
		} else {
			fmt.Println(muted.Render("  later: ") + rose.Render("gcal setup") + muted.Render(" · look around: ") + rose.Render("gcal --demo"))
			os.Exit(0)
		}
	}
	if (errors.Is(err, gcal.ErrExpired) || errors.Is(err, gcal.ErrNoToken)) && isTTY() {
		// Apps left in "Testing" lose their sign-in every 7 days; just redo it.
		if errors.Is(err, gcal.ErrExpired) {
			fmt.Println(rose.Render("✿ ") + text.Render("your Google sign-in expired ") + muted.Render("(normal for apps in Testing, about weekly)"))
		}
		must(login())
		be, err = backend()
	}
	if err != nil {
		explain(err)
		os.Exit(1)
	}

	cache := filepath.Join(cacheDir, "cache.json")
	if *demo {
		cache = ""
	}
	switch cmd {
	case "", "cal", "calendar", "dash", "dashboard":
		run(be, cache, *demo, viewFor(cmd))
	case "agenda":
		// With a day count it prints; on its own it opens the calendar.
		if len(args) == 0 {
			run(be, cache, *demo, ui.ViewCal)
			return
		}
		n, err := parseInt(args[0])
		if err != nil || n < 1 {
			must(errors.New("usage: gcal agenda [days]"))
		}
		must(cmdAgenda(be, min(n, 90)))
	case "cals", "calendars", "ls":
		must(cmdCals(be))
	case "next", "up":
		must(cmdNext(be, args))
	case "today":
		must(cmdOn(be, "today"))
	case "tomorrow", "tom":
		must(cmdOn(be, "tomorrow"))
	case "on", "at":
		must(cmdOn(be, strings.Join(args, " ")))
	case "add", "a", "new":
		must(cmdAdd(be, args))
	case "free":
		must(cmdFree(be, strings.Join(args, " ")))
	default:
		fmt.Fprintln(os.Stderr, love.Render("unknown command: "+cmd)+"\n\n"+usage)
		os.Exit(2)
	}
}

func viewFor(cmd string) ui.View {
	if cmd == "dash" || cmd == "dashboard" {
		return ui.ViewDash
	}
	return ui.ViewCal
}

func run(be gcal.Backend, cache string, demo bool, v ui.View) {
	m := ui.New(ui.Options{Backend: be, CachePath: cache, Demo: demo, View: v})
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		must(err)
	}
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, love.Render("✗ ")+err.Error())
		os.Exit(1)
	}
}

func backend() (gcal.Backend, error) {
	hc, err := gcal.HTTPClient(context.Background(), configDir)
	if err != nil {
		return nil, err
	}
	// The same signed-in client reads Tasks, so dated tasks can sit alongside
	// events. If the token predates the tasks scope the calls simply fail and
	// the overlay stays empty; everything else carries on.
	return gcal.NewClient(hc).WithTasks(taskSource{gtasks.NewClient(hc)}), nil
}

// taskSource adapts the Tasks client to the shape gcal asks for, so neither
// package has to know about the other.
type taskSource struct{ c *gtasks.Client }

func (t taskSource) Due(ctx context.Context, from, to time.Time) ([]gcal.TaskRow, error) {
	ts, err := t.c.Due(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]gcal.TaskRow, 0, len(ts))
	for i := range ts {
		d, ok := ts[i].DueDate()
		if !ok {
			continue
		}
		out = append(out, gcal.TaskRow{
			ID: ts[i].ID, Title: ts[i].Title, Notes: ts[i].Notes, ListTitle: ts[i].ListTitle,
			Due: d, Done: ts[i].Done(), Updated: ts[i].Updated,
		})
	}
	return out, nil
}

func openBrowser(url string) {
	name := "xdg-open"
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name = "explorer"
	}
	_ = exec.Command(name, url).Start()
}

func login() error {
	if _, err := gcal.LoadConfig(configDir); err != nil {
		explain(err)
		os.Exit(1)
	}
	fmt.Println()
	fmt.Println(rose.Render("  ✿ ") + text.Render("opening your browser to sign in to Google…"))
	fmt.Println(muted.Render("    Google will say ") + gold.Render("“Google hasn't verified this app”") + muted.Render(" — that's expected, it's your own app:"))
	fmt.Println(muted.Render("    click ") + text.Render("Advanced") + muted.Render(" → ") + text.Render("Go to gcal (unsafe)") + muted.Render(" → ") + text.Render("Continue"))
	err := gcal.Login(context.Background(), configDir, func(url string) {
		openBrowser(url)
		fmt.Println(muted.Render("    if nothing opened, visit:"))
		fmt.Println("    " + subtle.Render(url))
	})
	if err != nil {
		return err
	}
	fmt.Println(pine.Render("✓ ") + text.Render("connected. run ") + rose.Render("gcal") + text.Render(" to begin."))
	return nil
}

func explain(err error) {
	switch {
	case errors.Is(err, gcal.ErrNoCredentials):
		fmt.Println(rose.Render("✿ ") + text.Render("gcal isn't connected to Google yet."))
		fmt.Println(muted.Render("  run ") + rose.Render("gcal setup") + muted.Render(" (guided, ~3 min) or try ") + rose.Render("gcal --demo"))
	case errors.Is(err, gcal.ErrExpired):
		fmt.Println(rose.Render("✿ ") + text.Render("your Google sign-in expired — run ") + rose.Render("gcal auth"))
	case errors.Is(err, gcal.ErrNoToken):
		fmt.Println(rose.Render("✿ ") + text.Render("not signed in yet — run ") + rose.Render("gcal auth"))
	default:
		fmt.Fprintln(os.Stderr, love.Render("✗ ")+err.Error())
	}
}

func ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 45*time.Second)
}

// gather pulls every visible calendar's events for a window, in one go.
func gather(c context.Context, be gcal.Backend, from, to time.Time) ([]gcal.Calendar, []*gcal.Event, error) {
	cals, err := be.Calendars(c)
	if err != nil {
		return nil, nil, err
	}
	var all []*gcal.Event
	for _, cal := range cals {
		es, err := be.Events(c, cal.ID, from, to)
		if err != nil {
			return nil, nil, err
		}
		for i := range es {
			e := es[i]
			if e.Cancelled() || e.RSVP() == gcal.RSVPNo {
				continue
			}
			all = append(all, &e)
		}
	}
	// Dated tasks ride along, so the shell commands agree with the TUI. A
	// failure here is not fatal -- the calendar is still worth printing --
	// but it must not be silent, or there is no way to tell a working setup
	// from one that is quietly dropping half the output.
	if ts, ok := be.(gcal.TaskSource); ok {
		tasks, err := ts.DueTasks(c, from, to)
		if err != nil {
			fmt.Fprintln(os.Stderr, gold.Render("! ")+muted.Render(taskHint(err)))
		}
		for i := range tasks {
			all = append(all, &tasks[i])
		}
	}
	gcal.SortEvents(all)
	return cals, all, nil
}

// taskHint says what to do about a Tasks failure, rather than quoting the
// HTTP error. The usual cause is a token older than the tasks scope.
func taskHint(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "insufficient authentication scopes"):
		return "tasks hidden: this sign-in predates the tasks permission — run: gcal auth"
	case strings.Contains(s, "has not been used in project"), strings.Contains(s, "it is disabled"):
		return "tasks hidden: the Google Tasks API is not enabled on your Cloud project"
	}
	return "tasks hidden: " + s
}

// relSuffix adds "· today" and friends, but not a weekday the date already shows.
func relSuffix(d time.Time) string {
	switch rel, _ := ui.RelDay(d); rel {
	case "today", "tomorrow", "yesterday":
		return " · " + rel
	}
	return ""
}

// tint picks a stable accent per calendar, matching the TUI's palette.
var accents = []string{"#c4a7e7", "#9ccfd8", "#ebbcba", "#f6c177", "#31748f", "#eb6f92"}

func tints(cals []gcal.Calendar) map[string]lipgloss.Style {
	out := map[string]lipgloss.Style{}
	for i, c := range cals {
		out[c.ID] = lipgloss.NewStyle().Foreground(lipgloss.Color(accents[i%len(accents)]))
	}
	return out
}

func names(cals []gcal.Calendar) map[string]string {
	out := map[string]string{}
	for _, c := range cals {
		out[c.ID] = c.Summary
	}
	return out
}

// printEvent is one line of CLI output: bar, time, title, calendar.
func printEvent(e *gcal.Event, tint map[string]lipgloss.Style, name map[string]string, indent string) {
	st, ok := tint[e.CalID]
	if !ok {
		st = subtle
	}
	when, bar := "all day", "▐ "
	switch {
	case e.Task:
		when, bar = "task", "○ "
		if e.TaskDone {
			bar = "✓ "
		}
	case !e.AllDay():
		when = ui.Clock(e.StartTime()) + "–" + ui.Clock(e.EndTime())
	}
	line := indent + st.Render(bar) + muted.Render(fmt.Sprintf("%-12s", when)) + text.Render(e.Title())
	var extra []string
	if e.Location != "" {
		extra = append(extra, e.Location)
	}
	if n := len(e.Attendees); n > 1 {
		extra = append(extra, fmt.Sprintf("%d guests", n))
	}
	if e.Task {
		extra = append(extra, e.TaskList)
	} else if s := name[e.CalID]; s != "" {
		extra = append(extra, s)
	}
	if len(extra) > 0 {
		line += muted.Render("  · " + strings.Join(extra, " · "))
	}
	fmt.Println(line)
}

func cmdCals(be gcal.Backend) error {
	c, cancel := ctx()
	defer cancel()
	cals, err := be.Calendars(c)
	if err != nil {
		return err
	}
	tint := tints(cals)
	for _, cal := range cals {
		line := tint[cal.ID].Render(" ● ") + text.Render(cal.Summary)
		var tags []string
		if cal.Primary {
			tags = append(tags, "primary")
		}
		if !cal.Writable() {
			tags = append(tags, "read-only")
		}
		if len(tags) > 0 {
			line += muted.Render("  " + strings.Join(tags, " · "))
		}
		fmt.Println(line)
	}
	return nil
}

func cmdOn(be gcal.Backend, expr string) error {
	if strings.TrimSpace(expr) == "" {
		expr = "today"
	}
	d, ok := ui.ParseDate(expr)
	if !ok || d.IsZero() {
		return fmt.Errorf("can't read %q as a date", expr)
	}
	c, cancel := ctx()
	defer cancel()
	cals, all, err := gather(c, be, d, d.AddDate(0, 0, 1))
	if err != nil {
		return err
	}
	fmt.Println(rose.Bold(true).Render(ui.DayLabel(d)))
	tint, name := tints(cals), names(cals)
	n := 0
	for _, e := range all {
		if e.Spans(d) {
			printEvent(e, tint, name, "  ")
			n++
		}
	}
	if n == 0 {
		fmt.Println(muted.Render("  ✿ nothing scheduled"))
	}
	return nil
}

func cmdNext(be gcal.Backend, args []string) error {
	limit := 5
	if len(args) > 0 {
		if v, err := parseInt(args[0]); err == nil && v > 0 {
			limit = v
		}
	}
	c, cancel := ctx()
	defer cancel()
	now := time.Now()
	cals, all, err := gather(c, be, now, now.AddDate(0, 0, 30))
	if err != nil {
		return err
	}
	tint, name := tints(cals), names(cals)
	n := 0
	day := time.Time{}
	for _, e := range all {
		if e.EndTime().Before(now) || n >= limit {
			continue
		}
		if !gcal.SameDay(day, e.StartTime()) {
			day = e.StartTime()
			fmt.Println(rose.Bold(true).Render(ui.DayLabel(day)))
		}
		printEvent(e, tint, name, "  ")
		if !e.AllDay() && e.StartTime().After(now) {
			fmt.Println(muted.Render("    " + ui.Countdown(time.Until(e.StartTime()))))
		}
		n++
	}
	if n == 0 {
		fmt.Println(muted.Render("✿ nothing coming up in the next 30 days"))
	}
	return nil
}

func cmdAgenda(be gcal.Backend, days int) error {
	c, cancel := ctx()
	defer cancel()
	from := gcal.Midnight(time.Now())
	cals, all, err := gather(c, be, from, from.AddDate(0, 0, days))
	if err != nil {
		return err
	}
	tint, name := tints(cals), names(cals)
	for i := 0; i < days; i++ {
		d := from.AddDate(0, 0, i)
		var on []*gcal.Event
		for _, e := range all {
			if e.Spans(d) {
				on = append(on, e)
			}
		}
		if len(on) == 0 {
			continue
		}
		fmt.Println(rose.Bold(true).Render(ui.DayLabel(d)))
		for _, e := range on {
			printEvent(e, tint, name, "  ")
		}
	}
	return nil
}

func cmdAdd(be gcal.Backend, args []string) error {
	fs := flag.NewFlagSet("add", flag.ExitOnError)
	calName := fs.String("c", "", "calendar name")
	when := fs.String("w", "", "when (e.g. \"tom 3pm 1h\")")
	where := fs.String("l", "", "location")
	notes := fs.String("n", "", "description")
	fs.Parse(args)
	title := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if title == "" {
		return errors.New(`usage: gcal add [-c calendar] [-w when] [-l place] [-n notes] "Lunch @tom 1pm 90m"`)
	}

	var sp ui.Span
	if t, s, ok := ui.SplitQuickWhen(title); ok {
		title, sp = t, s
	}
	if *when != "" {
		s, ok := ui.ParseWhen(*when)
		if !ok {
			return fmt.Errorf("can't read %q as a time", *when)
		}
		sp = s
	}
	if sp.Zero() {
		return errors.New("when should this happen? add @tom 3pm to the title, or pass -w")
	}

	c, cancel := ctx()
	defer cancel()
	cals, err := be.Calendars(c)
	if err != nil {
		return err
	}
	cal, err := pickCal(cals, *calName)
	if err != nil {
		return err
	}
	e := gcal.Event{Summary: title, Location: *where, Description: *notes, Status: gcal.StatusConfirmed}
	if sp.AllDay {
		e.Start, e.End = gcal.Day(sp.Start), gcal.Day(sp.End)
	} else {
		e.Start, e.End = gcal.Timed(sp.Start), gcal.Timed(sp.End)
	}
	got, err := be.Insert(c, cal.ID, e)
	if err != nil {
		return err
	}
	fmt.Println(pine.Render("✓ ") + text.Render(got.Title()) + muted.Render(" → "+cal.Summary))
	fmt.Println(muted.Render("  ") + gold.Render(got.StartTime().Format("Mon, 2 Jan")) +
		muted.Render(relSuffix(got.StartTime())+" · ") + text.Render(spanText(&got)))
	return nil
}

func spanText(e *gcal.Event) string {
	if e.AllDay() {
		return "all day"
	}
	return ui.Clock(e.StartTime()) + "–" + ui.Clock(e.EndTime()) + " (" + ui.Dur(e.Duration()) + ")"
}

func cmdFree(be gcal.Backend, expr string) error {
	d := time.Hour
	if strings.TrimSpace(expr) != "" {
		v, ok := ui.ParseDur(expr)
		if !ok {
			return fmt.Errorf("can't read %q as a length — try 30m, 1h, 90m", expr)
		}
		d = v
	}
	c, cancel := ctx()
	defer cancel()
	now := time.Now()
	_, all, err := gather(c, be, now, now.AddDate(0, 0, 14))
	if err != nil {
		return err
	}
	busy := func(from, to time.Time) *gcal.Event {
		for _, e := range all {
			if e.AllDay() || e.Free() {
				continue
			}
			if e.EndTime().After(from) && e.StartTime().Before(to) {
				return e
			}
		}
		return nil
	}
	cur := now.Truncate(15 * time.Minute).Add(15 * time.Minute)
	found := 0
	for i := 0; i < 14 && found < 3; i++ {
		day := gcal.Midnight(cur)
		if cur.Before(day.Add(9 * time.Hour)) {
			cur = day.Add(9 * time.Hour)
		}
		for !cur.Add(d).After(day.Add(18 * time.Hour)) {
			if e := busy(cur, cur.Add(d)); e != nil {
				cur = e.EndTime().Truncate(15 * time.Minute)
				if cur.Before(e.EndTime()) {
					cur = cur.Add(15 * time.Minute)
				}
				continue
			}
			fmt.Println(pine.Render("○ ") + text.Render(cur.Format("Mon, 2 Jan")) +
				muted.Render(relSuffix(cur)+" · ") + gold.Render(ui.Clock(cur)+"–"+ui.Clock(cur.Add(d))))
			found++
			cur = cur.Add(d)
			break
		}
		cur = day.AddDate(0, 0, 1).Add(9 * time.Hour)
	}
	if found == 0 {
		fmt.Println(muted.Render("no " + ui.Dur(d) + " gap in the next two weeks"))
	}
	return nil
}

func pickCal(cals []gcal.Calendar, name string) (gcal.Calendar, error) {
	if len(cals) == 0 {
		return gcal.Calendar{}, errors.New("you have no calendars")
	}
	if name == "" {
		for _, c := range cals {
			if c.Primary {
				return c, nil
			}
		}
		return cals[0], nil
	}
	for _, c := range cals {
		if strings.EqualFold(c.Summary, name) {
			return c, nil
		}
	}
	for _, c := range cals {
		if strings.HasPrefix(strings.ToLower(c.Summary), strings.ToLower(name)) {
			return c, nil
		}
	}
	return gcal.Calendar{}, fmt.Errorf("no calendar called %q", name)
}

func parseInt(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, errors.New("empty")
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, errors.New("not a number")
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}
