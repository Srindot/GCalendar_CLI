package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Srindot/cli-gcal/internal/gcal"
)

type mode int

const (
	modeNormal mode = iota
	modeInsert
	modeCommand
	modeSearch
	modePopup
	modeConfirm
	modeNotes
	modeHelp
	modeFind
)

type pane int

const (
	paneMonth pane = iota
	paneMain
	paneDetails
)

// view is which screen is up. There are only two: the calendar, which is
// where the work happens, and the dashboard.
type view int

const (
	viewCal view = iota
	viewDash
)

var viewName = [...]string{"calendar", "dashboard"}

// View is the screen gcal opens on; the CLI picks one.
type View = view

const (
	ViewCal  = viewCal
	ViewDash = viewDash
)

// Focusable fields in the details pane. detailFields decides which of these
// apply to the current event; m.dfield indexes into that slice.
const (
	fTitle = iota
	fWhen
	fWhere
	fCal
	fBusy
	fRSVP
	fNotes
	fGuests // guests follow from here on
)

type editKind int

const (
	editNone editKind = iota
	editNew
	editRename
)

type edit struct {
	kind           editKind
	calID, eventID string    // rename
	at             time.Time // when the card opened, for the border trace
	day            time.Time // the day a new event lands on
	hour           int       // the hour it starts at, or -1 to decide
	allDay         bool      // the composer's all-day toggle
	made           string    // the event the previous Enter created
	back           pane      // pane to return to after composing
	from           string    // previous card colour, for the glide
	fromAt         time.Time
}

type undoEntry struct {
	desc string
	do   func(m *Model) tea.Cmd
}

type toast struct {
	text, color string
	at          time.Time
}

// ---- sync plumbing -------------------------------------------------------

// idMap resolves optimistic local IDs to the IDs Google assigns later.
type idMap struct {
	mu sync.Mutex
	m  map[string]string
}

func (i *idMap) get(id string) string {
	i.mu.Lock()
	defer i.mu.Unlock()
	for {
		r, ok := i.m[id]
		if !ok {
			return id
		}
		id = r
	}
}

func (i *idMap) set(local, real string) {
	i.mu.Lock()
	i.m[local] = real
	i.mu.Unlock()
}

type op struct {
	desc string
	run  func(ctx context.Context, be gcal.Backend, id func(string) string) (tea.Msg, error)
}

type (
	opDoneMsg struct {
		msg  tea.Msg
		desc string
		err  error
	}
	calsMsg struct {
		cals []gcal.Calendar
		err  error
	}
	eventsMsg struct {
		calID    string
		from, to time.Time
		events   []gcal.Event
		err      error
	}
	tasksMsg struct {
		from, to time.Time
		events   []gcal.Event
		err      error
	}
	createdMsg struct {
		calID, local string
		event        gcal.Event
	}
	editorMsg struct {
		calID, eventID, path string
		err                  error
	}
	tickMsg     time.Time
	autoSyncMsg struct{}
	minuteMsg   struct{}
)

func worker(be gcal.Backend, ops <-chan op, out chan<- opDoneMsg, ids *idMap) {
	for o := range ops {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		msg, err := o.run(ctx, be, ids.get)
		cancel()
		out <- opDoneMsg{msg: msg, desc: o.desc, err: err}
	}
}

func waitOp(ch <-chan opDoneMsg) tea.Cmd { return func() tea.Msg { return <-ch } }

// ---- model ---------------------------------------------------------------

type Options struct {
	Backend   gcal.Backend
	CachePath string
	Demo      bool
	View      view
}

type Model struct {
	be      gcal.Backend
	ops     chan op
	results chan opDoneMsg
	ids     *idMap

	pending     int // ops queued but not yet acknowledged by the server
	fetching    int
	needRefresh bool
	lastSync    time.Time
	offline     bool

	// Every calendar's events are merged into one stream. Which calendar an
	// event came from survives only as a tint and a label; there is no
	// picking, hiding or switching between them.
	cals   []gcal.Calendar
	events map[string][]*gcal.Event // by calendar id
	loaded map[string]bool
	from   time.Time // loaded window, half-open [from, to)
	to     time.Time

	view   view
	anchor time.Time // the day the month pane's cursor sits on
	daySel bool      // a day is picked: the middle shows its hours, not the agenda
	cursor int
	offset int

	focus    pane
	focusAt  time.Time
	viewAt   time.Time // last view / period change, for the cascade
	mode     mode
	in       textinput.Model
	ed       edit
	pop      *popup
	ta       textarea.Model
	notesFor [2]string // calendar, event being edited in modeNotes
	dfield   int       // focused field in the details pane
	selAt    time.Time // when the selection last changed (details fade)
	keys     string    // pending multi-key prefix (g, d, y, c, z)
	keysAt   time.Time
	fd       *finder
	count    int

	filter       string
	showDeclined bool
	undo         []undoEntry
	reg          *gcal.Event // yank register

	typedAt time.Time // last character typed into m.in
	hintKey string    // card hint text, to fade the chip in when it changes
	hintAt  time.Time
	notesAt time.Time

	anims   map[string]*anim
	trail   map[string]time.Time
	toast   *toast
	started time.Time
	ticking bool
	quit    bool

	w, h      int
	cachePath string
	demo      bool
	taskErr   bool
	seq       int
}

type cacheFile struct {
	Cals     []gcal.Calendar          `json:"cals"`
	Events   map[string][]*gcal.Event `json:"events"`
	From     time.Time                `json:"from"`
	To       time.Time                `json:"to"`
	View     view                     `json:"view"`
	Declined bool                     `json:"declined"`
}

func New(o Options) *Model {
	in := textinput.New()
	in.Prompt = ""
	in.Cursor.SetMode(cursor.CursorStatic)
	in.Cursor.Style = fg(cRose).Reverse(true)
	in.TextStyle = fg(cText)
	in.PlaceholderStyle = fg(cMuted)

	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 8000
	ta.EndOfBufferCharacter = ' '
	ta.Placeholder = "write anything…"
	taStyle := textarea.Style{Base: lipgloss.NewStyle(), Text: fg(cText), CursorLine: fg(cText),
		Placeholder: fg(cMuted), EndOfBuffer: fg(cHlLow), Prompt: fg(cHlMed)}
	ta.FocusedStyle, ta.BlurredStyle = taStyle, taStyle
	ta.Cursor.SetMode(cursor.CursorStatic)
	ta.Cursor.Style = fg(cRose).Reverse(true)

	m := &Model{
		be: o.Backend, ops: make(chan op, 4096), results: make(chan opDoneMsg, 64),
		ids:       &idMap{m: map[string]string{}},
		events:    map[string][]*gcal.Event{},
		loaded:    map[string]bool{},
		anims:     map[string]*anim{},
		trail:     map[string]time.Time{},
		focus:     paneMain,
		view:      o.View,
		anchor:    today(),
		in:        in,
		ta:        ta,
		started:   time.Now(),
		cachePath: o.CachePath, demo: o.Demo,
	}
	m.loadCache()
	m.view = o.View
	go worker(m.be, m.ops, m.results, m.ids)
	return m
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(waitOp(m.results), m.fetchCals(), tick(), autoSync(), everyMinute())
}

func autoSync() tea.Cmd {
	return tea.Tick(120*time.Second, func(time.Time) tea.Msg { return autoSyncMsg{} })
}

// everyMinute keeps the "now" line and the countdowns honest while idle.
func everyMinute() tea.Cmd {
	return tea.Tick(30*time.Second, func(time.Time) tea.Msg { return minuteMsg{} })
}

func (m *Model) loadCache() {
	if m.cachePath == "" {
		return
	}
	b, err := os.ReadFile(m.cachePath)
	if err != nil {
		return
	}
	var c cacheFile
	if json.Unmarshal(b, &c) != nil {
		return
	}
	m.cals, m.view, m.showDeclined = c.Cals, c.View, c.Declined
	if c.Events != nil && !c.From.IsZero() {
		m.events, m.from, m.to = c.Events, c.From, c.To
		for id := range c.Events {
			m.loaded[id] = true
		}
	}
}

func (m *Model) saveCache() {
	if m.cachePath == "" {
		return
	}
	c := cacheFile{Cals: m.cals, Events: m.events, From: m.from, To: m.to,
		View: m.view, Declined: m.showDeclined}
	b, err := json.Marshal(c)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(m.cachePath), 0o700)
	tmp := m.cachePath + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, m.cachePath)
	}
}

// ---- lookups -------------------------------------------------------------

// writeCal is where a new event goes: the primary calendar, or the first one
// we are allowed to write to. There is no calendar picker, so this is never a
// choice the user has to make up front -- M moves an event afterwards.
func (m *Model) writeCal() *gcal.Calendar {
	for i := range m.cals {
		if m.cals[i].Primary && m.cals[i].Writable() {
			return &m.cals[i]
		}
	}
	for i := range m.cals {
		if m.cals[i].Writable() {
			return &m.cals[i]
		}
	}
	return nil
}

func (m *Model) cal(id string) *gcal.Calendar {
	id = m.ids.get(id)
	for i := range m.cals {
		if m.cals[i].ID == id {
			return &m.cals[i]
		}
	}
	return nil
}

func (m *Model) calName(id string) string {
	if c := m.cal(id); c != nil {
		return c.Summary
	}
	return ""
}

// tint is a calendar's accent: its own colour snapped to the palette, or a
// stable fallback by position.
func (m *Model) tint(calID string) string {
	calID = m.ids.get(calID)
	for i := range m.cals {
		if m.cals[i].ID != calID {
			continue
		}
		if a := nearestAccent(m.cals[i].BgColor); a != "" {
			return a
		}
		return accents[i%len(accents)]
	}
	return cSubtle
}

// shown is kept as a seam, but nothing is ever hidden: every calendar's
// events are always drawn, merged into one stream.
func (m *Model) shown(string) bool { return true }

func (m *Model) find(calID, id string) *gcal.Event {
	calID, id = m.ids.get(calID), m.ids.get(id)
	for _, e := range m.events[calID] {
		if e.ID == id {
			return e
		}
	}
	return nil
}

// visible is every event from shown calendars that passes the filter,
// sorted by start.
func (m *Model) visible() []*gcal.Event {
	var out []*gcal.Event
	for _, c := range m.cals {
		if !m.shown(c.ID) {
			continue
		}
		for _, e := range m.events[c.ID] {
			if m.keep(e) {
				out = append(out, e)
			}
		}
	}
	gcal.SortEvents(out)
	return out
}

// keep applies the filter and the declined-events setting.
func (m *Model) keep(e *gcal.Event) bool {
	if e.Cancelled() {
		return false
	}
	if !m.showDeclined && e.RSVP() == gcal.RSVPNo {
		return false
	}
	if m.filter == "" {
		return true
	}
	q := lower(m.filter)
	return contains(lower(e.Summary+" "+e.Location+" "+e.Description+" "+m.calName(e.CalID)), q)
}

// on returns the visible events touching day d.
func (m *Model) on(d time.Time) []*gcal.Event {
	var out []*gcal.Event
	for _, e := range m.visible() {
		if e.Spans(d) {
			out = append(out, e)
		}
	}
	return out
}

// between returns the visible events overlapping [from, to).
func (m *Model) between(from, to time.Time) []*gcal.Event {
	var out []*gcal.Event
	for _, e := range m.visible() {
		if e.EndTime().After(from) && e.StartTime().Before(to) {
			out = append(out, e)
		}
	}
	return out
}

func (m *Model) localID() string {
	m.seq++
	return fmt.Sprintf("local-%d-%d", time.Now().UnixNano(), m.seq)
}

func (m *Model) addLocal(calID string, e *gcal.Event) {
	calID = m.ids.get(calID)
	e.CalID = calID
	m.events[calID] = append(m.events[calID], e)
}

func (m *Model) removeLocal(calID, id string) {
	calID, id = m.ids.get(calID), m.ids.get(id)
	es := m.events[calID]
	for i, e := range es {
		if e.ID == id {
			m.events[calID] = append(es[:i:i], es[i+1:]...)
			return
		}
	}
}

// ---- the loaded window ---------------------------------------------------

// want is the stretch of time the current view needs loaded, padded by a
// month on each side so scrolling is instant.
func (m *Model) want() (time.Time, time.Time) {
	// The month pane shows one month; the agenda reaches a couple of months
	// past the anchor; the dashboard looks a few weeks ahead. Take the union,
	// padded by a month either side so scrolling never waits on the network.
	from := minTime(StartOfMonth(m.anchor), today().AddDate(0, 0, -7))
	to := maxTime(StartOfMonth(m.anchor).AddDate(0, 2, 0), today().AddDate(0, 0, 35))
	return from.AddDate(0, -1, 0), to.AddDate(0, 1, 0)
}

// ensureWindow refetches when the view has wandered outside what is loaded.
func (m *Model) ensureWindow() tea.Cmd {
	from, to := m.want()
	if !m.from.IsZero() && !from.Before(m.from) && !to.After(m.to) {
		return nil
	}
	// Grow rather than slide, so stepping back and forth doesn't thrash.
	if !m.from.IsZero() {
		if m.from.Before(from) {
			from = m.from
		}
		if m.to.After(to) {
			to = m.to
		}
	}
	// Keep the window bounded: at most about a year either side of today.
	if lo := today().AddDate(-1, 0, 0); from.Before(lo) {
		from = lo
	}
	if hi := today().AddDate(1, 6, 0); to.After(hi) {
		to = hi
	}
	m.from, m.to = from, to
	return m.fetchAllEvents()
}

// ---- server sync ---------------------------------------------------------

func (m *Model) enqueue(o op) tea.Cmd {
	m.pending++
	m.ops <- o
	return nil
}

func (m *Model) fetchCals() tea.Cmd {
	m.fetching++
	be := m.be
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cs, err := be.Calendars(ctx)
		return calsMsg{cs, err}
	}
}

func (m *Model) fetchEvents(calID string, from, to time.Time) tea.Cmd {
	m.fetching++
	be := m.be
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		es, err := be.Events(ctx, calID, from, to)
		return eventsMsg{calID, from, to, es, err}
	}
}

func (m *Model) fetchAllEvents() tea.Cmd {
	if m.from.IsZero() {
		m.from, m.to = m.want()
	}
	var cmds []tea.Cmd
	for _, c := range m.cals {
		if c.ID != gcal.TaskCalID {
			cmds = append(cmds, m.fetchEvents(c.ID, m.from, m.to))
		}
	}
	if c := m.fetchTasks(); c != nil {
		cmds = append(cmds, c)
	}
	return tea.Batch(cmds...)
}

// fetchTasks pulls dated tasks, if this backend has any to give.
func (m *Model) fetchTasks() tea.Cmd {
	ts, ok := m.be.(gcal.TaskSource)
	if !ok {
		return nil
	}
	m.fetching++
	from, to := m.from, m.to
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		es, err := ts.DueTasks(ctx, from, to)
		return tasksMsg{from, to, es, err}
	}
}

// hasTasks reports whether the backend can supply tasks at all.
func (m *Model) hasTasks() bool { _, ok := m.be.(gcal.TaskSource); return ok }

// stable reports whether it's safe to replace local state with server state.
func (m *Model) stable() bool { return m.pending == 0 && len(m.anims) == 0 && m.ed.kind == editNone }

func (m *Model) maybeRefresh() tea.Cmd {
	if m.needRefresh && m.stable() {
		m.needRefresh = false
		return tea.Batch(m.fetchCals(), m.fetchAllEvents())
	}
	return nil
}

func (m *Model) applyCals(cs []gcal.Calendar) tea.Cmd {
	if m.hasTasks() {
		// Tasks ride in a calendar of their own so they pick up a tint, a
		// legend entry and the show/hide toggle for free.
		cs = append(cs, gcal.Calendar{ID: gcal.TaskCalID, Summary: "Tasks",
			AccessRole: "reader", BgColor: "#f6c177"})
	}
	m.cals = cs
	m.from, m.to = time.Time{}, time.Time{}
	return m.ensureWindow()
}

func (m *Model) applyEvents(msg eventsMsg) {
	sel := ""
	if e := m.selected(); e != nil {
		sel = e.ID
	}
	es := make([]*gcal.Event, 0, len(msg.events))
	for i := range msg.events {
		e := msg.events[i]
		e.CalID = msg.calID
		es = append(es, &e)
	}
	m.events[msg.calID] = es
	m.loaded[msg.calID] = true
	if sel != "" {
		m.selectID(sel)
	}
}

func (m *Model) onCreated(msg createdMsg) {
	m.ids.set(msg.local, msg.event.ID)
	cid := m.ids.get(msg.calID)
	for _, e := range m.events[cid] {
		if e.ID == msg.local {
			e.ID, e.Updated, e.HTMLLink = msg.event.ID, msg.event.Updated, msg.event.HTMLLink
		}
	}
	if a, ok := m.anims[msg.local]; ok {
		delete(m.anims, msg.local)
		m.anims[msg.event.ID] = a
	}
	if m.ed.eventID == msg.local {
		m.ed.eventID = msg.event.ID
	}
}

// ---- ops -----------------------------------------------------------------

func opInsert(calID, local string, e gcal.Event) op {
	return op{"add “" + e.Title() + "”", func(ctx context.Context, be gcal.Backend, id func(string) string) (tea.Msg, error) {
		e.ID = ""
		got, err := be.Insert(ctx, id(calID), e)
		if err != nil {
			return nil, err
		}
		return createdMsg{calID, local, got}, nil
	}}
}

func opPatch(calID, eventID string, patch map[string]any) op {
	return op{"update event", func(ctx context.Context, be gcal.Backend, id func(string) string) (tea.Msg, error) {
		_, err := be.Patch(ctx, id(calID), id(eventID), patch)
		return nil, err
	}}
}

func opDelete(calID, eventID string) op {
	return op{"delete event", func(ctx context.Context, be gcal.Backend, id func(string) string) (tea.Msg, error) {
		return nil, be.Delete(ctx, id(calID), id(eventID))
	}}
}

func opMoveCal(calID, eventID, destID string) op {
	return op{"move to another calendar", func(ctx context.Context, be gcal.Backend, id func(string) string) (tea.Msg, error) {
		_, err := be.Move(ctx, id(calID), id(eventID), id(destID))
		return nil, err
	}}
}

func opVisible(calID string, on bool) op {
	return op{"show/hide calendar", func(ctx context.Context, be gcal.Backend, id func(string) string) (tea.Msg, error) {
		return nil, be.SetVisible(ctx, id(calID), on)
	}}
}
