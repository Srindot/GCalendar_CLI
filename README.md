# gcal

Google Calendar in the terminal — vim keys, yazi panes, Rosé Pine.

A sibling to [gtask](https://github.com/Srindot/cli-Gtasks): same feel, same
palette, built around time instead of lists. One screen — a month, a day, and
a preview — plus a small date language so you rarely leave the keyboard.

```
 ✿ gcal  Thursday, 29 October / Lunch with Ravi                    ● synced just now

 October 2026 ───────── │ Thursday, 29 October  today ───────────── │  Lunch with Ravi
 mo tu we th fr sa su   │ ○  Gym                                    │
 28 29 30  1  2  3  4   │ ○  Laundry                                │   when     Thu, Oct 29  today
  5  6  7  8  9 10 11   │ ───────────────────────────────────────── │            13:00 – 14:15  1h15
 12 13 14 15 16 17 18   │ 09 │  ▐ 09:30–09:45 Standup           ⚇4 │   where    Kamat, Jubilee Hills
 19 20 21 22·23·24 25   │ 10 │ ·  ·  ·  ·  ·  ·  ·  ·  ·  ·  ·  ·  │   calendar Personal
 26·27·28·29∶30∶31∶ 1·  │ 11 │  ▐ 11:00–12:00 Design review     ⚇5 │   shows as ● busy
                        │ 12 │ ·  ·  ·  ·  ·  ·  ·  ·  ·  ·  ·  ·  │
 Thu 29 Oct  today      │ 13 │▎ ▐ 13:00–14:15 Lunch with Ravi      │   description ─────────────────
 5 events · 3 tasks     │ 14 │ ·  ·  ·  ·  ·  ·  ·  ·  ·  ·  ·  ·  │
 ━━━━━━━━━━━━━━━━━━━━━  │ 16 │  ▐ 16:00–16:30 1:1 with Priya    ⚇2 │
 3.0h booked            │ 19 │  ▕ 19:00–20:00 Gym                  │

 NOR  thu 29 oct  5 events · 3 tasks · 3.0h booked                      ? help   4/8  All
 j k move   esc all days   a new   t reschedule   J K ±15m   dd delete   l details
```

## Install

```sh
go install github.com/Srindot/cli-gcal/cmd/gcal@latest
```

Or from a clone:

```sh
go build -o gcal ./cmd/gcal
```

Try it with sample data before connecting anything:

```sh
gcal --demo
```

## Connect it to Google

Google wants every app that reads your calendar to carry its own OAuth key, so
you make one for yourself. `gcal setup` walks you through it — each step opens
the exact Cloud Console page, tells you what to click, and picks the downloaded
`client_secret_*.json` out of `~/Downloads` when you're done.

```sh
gcal setup      # one time, about three minutes
gcal auth       # sign in again later
gcal logout     # forget the token
```

Credentials live in `~/.config/gcal`, the offline cache in `~/.cache/gcal`.
Nothing is sent anywhere except Google.

An app left on **Testing** in the console loses its sign-in about once a week.
That is normal; gcal notices and reopens the browser for you.

## One screen, three panes

| pane | what it is |
|------|------------|
| **left** | the month. Always there. Moving its cursor is how you move through time. |
| **middle** | the day you picked, as an hour rail — or, with no day picked, **everything still ahead**, day by day. |
| **right** | the selected event: when, where, which calendar, guests, description. |

`⏎` on the month pins a day and the middle becomes its hours. `esc` lets the
day go and the middle goes back to listing what's coming. `tab` cycles the
three panes; `h` and `l` step left and right between them.

**Empty hours are rows.** The rail is not a drawing of the day — every hour
you have nothing booked is somewhere the cursor can land, and landing there
is how you say when something starts. Put the cursor on `16`, press `a` or
`⏎`, type a title, Enter. No typing the time out. `a` while standing on an
event means "after this one", so you can fill an afternoon by pressing `a`,
title, Enter, title, Enter.

There is a second screen — the dashboard, on `gh` — for what's next, how
loaded the week is, and where the free time went. That is all: two screens.

**Calendars are not a thing you manage here.** Every calendar you have is
always shown, merged into one stream. There is no picker and no hiding;
Google's own "selected" flag is ignored. Which calendar an event came from
survives as its colour and a label on the right.

## Keys

Press `?` inside gcal for the full card. The short version:

**move** `tab` cycle panes · `h l` pane left/right · `j k` down/up (`5j` works) ·
`^d ^u` half a page · `T` today · `^g` jump to a date

**the month pane** `h j k l` a day / a week · `H L` previous/next month ·
`⏎` open that day · `gg G` first/last of the month

**create** `a` or `⏎` on an empty hour — a new event starting at that hour ·
`a` on an event — one starting when it ends · `a` on the month — that day ·
`A` all-day · `tab` while typing flips timed ⇄ all-day · and you can always
override by ending the title with `@3pm`, `@tom 9:30-10:45`, `@fri 1h`

**edit** `r` rename · `i` rename in place · `t` reschedule · `s` length ·
`J K` nudge ±15 minutes · `@` location · `N` description · `e` open in `$EDITOR` ·
`x` busy ⇄ free · `^a` timed ⇄ all-day

**organise** `dd` / `D` delete · `yy` yank · `p` paste onto the day under the
cursor · `M` move to another calendar · `v` cycle your RSVP · `o` open the
meeting link · `u` undo · `esc` let the picked day go

**find** `/` filter what the middle pane is showing · `F` or `^p` fuzzy-search
every calendar and jump to the result · `R` sync now · `gh` dashboard

**commands** `:` opens the command line — `:q` `:w` `:today` `:goto dec 25`
`:day fri` `:all` `:dash` `:new Lunch @tom 1pm` `:del` `:when fri 3pm`
`:len 90m` `:where Room 4B` `:mv Personal` `:rsvp yes|no|maybe` `:busy`
`:free` `:declined` `:help`

## Writing dates

Everywhere gcal asks when something happens — the `@` suffix in the composer,
the reschedule popup, `:goto`, the CLI — it reads the same small language:

```
tom                    tomorrow, all day
tom 3pm                tomorrow 15:00, one hour
tom 3pm 90m            …an hour and a half
fri 9:30-10:45         a slot on Friday
+2d 14:00              two days out
oct 12  ·  12 oct  ·  2026-10-12  ·  25
next mon  ·  eow  ·  eom  ·  in 5 days
45m                    starting now, for 45 minutes
```

A bare `3`–`7` is read as the afternoon, because that is what people mean in a
calendar; `8`–`12` stay in the morning. A clock time with no date that has
already gone by means the next one. `GCAL_CLOCK=12` switches the display to
am/pm, `GCAL_WEEK_START=sun` starts weeks on Sunday.

## From the shell

The TUI is the point, but the common questions have one-line answers:

```sh
gcal                              # the calendar
gcal dash                         # straight into the dashboard

gcal next 5                       # what's coming up
gcal today                        # today's schedule
gcal tomorrow
gcal on fri                       # any day the date language understands
gcal agenda 7                     # the next seven days
gcal cals                         # your calendars
gcal free 90m                     # the next three gaps that long

gcal add "Coffee with Ana @tom 10am 45m"
gcal add -c Work -w "fri 14:00 2h" -l "Room 4B" "Design review"
```

## How it behaves

**Everything is optimistic.** A change lands on screen the moment you make it
and goes to Google in the background; the status line counts what's still in
flight (`↑2`), and `q` waits for it rather than dropping your edits. Press `q`
again to leave anyway.

**It works offline.** The last view is cached, so gcal opens instantly and
keeps working without a network; the header says `offline` and reconnects on
its own.

**It keeps the window it needs.** gcal loads the month you're looking at plus
one on either side, and grows the window as you travel rather than refetching
on every step.

**Read-only calendars are read-only.** Shared and subscribed calendars (holidays
and the like) show up, tinted and counted, but refuse edits with a note rather
than a failed request. New events go to your primary calendar; `M` moves one
afterwards.

**Tasks ride along.** Google Tasks that carry a due date are drawn beside your
events, as checkboxes rather than colour bars, with the list they came from as
their label. They never count toward booked hours — a task has no duration —
and they are read-only here: edit them in `gtask`. Reading them needs the
`tasks.readonly` scope, so an older sign-in has to be refreshed with
`gcal auth` once.

**Nothing moves when nothing is happening.** The 60fps ticker stops when the UI
is idle, so gcal sits at zero CPU in a background tab — except on the dashboard,
where the clock and the countdown are the point.

## Configuration

| variable           | effect                                               |
|--------------------|------------------------------------------------------|
| `GCAL_CLOCK=12`    | am/pm instead of 24-hour                             |
| `GCAL_WEEK_START`  | `sun` to start weeks on Sunday                       |
| `GCAL_ICONS=0`     | plain unicode instead of Nerd Font glyphs            |
| `EDITOR`/`VISUAL`  | what `e` opens                                       |
| `XDG_CONFIG_HOME`  | where the OAuth key and token live                   |
| `XDG_CACHE_HOME`   | where the offline cache lives                        |

## Layout

```
cmd/gcal/        the CLI: subcommands, guided OAuth setup
internal/gcal/   the Calendar REST client, the types, the demo backend
internal/gtasks/ a read-only Google Tasks client, for the task overlay
internal/ui/     the TUI
  model.go         state, the op queue, the cache, the loaded window
  update.go        keys, modes, the command line
  rows.go          the middle pane flattened to addressable slots
  month.go         the month pane
  grids.go         the upcoming list and the day rail
  dashboard.go     the second screen
  details.go       the preview pane
  when.go          the date language
  finder.go        fuzzy search across calendars
  theme.go         Rosé Pine, blending and easing
```

Backgrounds are never painted, so a transparent terminal stays transparent.

## Development

```sh
go test ./...                  # includes an 800-step random-key stress run
SHOW=1 go test ./internal/ui/  # print the frames the tests render
```

Every frame is asserted to be exactly the terminal's width and height — a
ragged line scrolls the screen away, so the tests fail on one.
