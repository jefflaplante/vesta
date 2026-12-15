package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jefflaplante/vesta/internal/api"
)

// All data here is made up. The board is always the fake: a file in the
// test's temporary directory.

type rig struct {
	t     *testing.T
	e     *Engine
	board *api.FakeBoard
	now   time.Time
	slept []time.Duration
}

var (
	tap     = Caller{Origin: OriginTap}
	cli     = Caller{Origin: OriginCLI}
	agentIn = Caller{Origin: OriginAgent, Interactive: true}
	agentBg = Caller{Origin: OriginAgent}
	timer   = Caller{Origin: OriginTimer}
)

func zone(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// newRig starts at 10:00 on Wednesday 2026-01-14, local time.
func newRig(t *testing.T) *rig {
	t.Helper()
	loc := zone(t)
	dir := t.TempDir()
	r := &rig{t: t, now: time.Date(2026, 1, 14, 10, 0, 0, 0, loc)}
	r.board = &api.FakeBoard{Path: filepath.Join(dir, api.FakeBoardFile), Device: "note"}
	r.e = &Engine{Dir: dir, Device: "note", Loc: loc, Board: r.board,
		Now:   func() time.Time { return r.now },
		Sleep: func(d time.Duration) { r.slept = append(r.slept, d); r.now = r.now.Add(d) }}
	return r
}

func (r *rig) at(hm string) {
	r.t.Helper()
	m, ok := parseHM(hm)
	if !ok {
		r.t.Fatalf("bad time %q", hm)
	}
	l := r.now.In(r.e.Loc)
	r.now = time.Date(l.Year(), l.Month(), l.Day(), m/60, m%60, 0, 0, r.e.Loc)
}

func (r *rig) advance(d time.Duration) { r.now = r.now.Add(d) }

func (r *rig) state() *State {
	r.t.Helper()
	st, err := r.e.loadState()
	if err != nil {
		r.t.Fatal(err)
	}
	return st
}

// shown is the board as one line, as the fake board holds it.
func (r *rig) shown() string {
	r.t.Helper()
	cells, err := r.board.Read()
	if err != nil {
		r.t.Fatal(err)
	}
	return api.CellsLine(cells, "note")
}

func (r *rig) must(res *Result, err error) *Result {
	r.t.Helper()
	if err != nil {
		r.t.Fatalf("unexpected error: %v", err)
	}
	return res
}

func (r *rig) refused(res *Result, err error) string {
	r.t.Helper()
	if !IsRefusal(err) {
		r.t.Fatalf("want a refusal, got %v", err)
	}
	return err.Error()
}

func (r *rig) events() []Event {
	r.t.Helper()
	evs, err := r.e.readHistory(1000)
	if err != nil {
		r.t.Fatal(err)
	}
	return evs
}

// last returns the newest event of a kind.
func (r *rig) last(kind string) *Event {
	for _, ev := range r.events() {
		if ev.Event == kind {
			return &ev
		}
	}
	return nil
}

func (r *rig) set(key, value string) {
	r.t.Helper()
	r.must(r.e.SetSetting(cli, key, value))
}

func intp(n int) *int       { return &n }
func strp(s string) *string { return &s }

func send(text string) SendArgs { return SendArgs{Text: text} }
func post(text, kind string) SendArgs {
	return SendArgs{Text: text, Kind: kind}
}

// The priority rules as one table: who asks, in what state, and what
// happens.
func TestPriorityRules(t *testing.T) {
	type state struct {
		hold, quiet, julesOff, kindOff, capUsed bool
	}
	const (
		shown    = "shown"
		refused  = "refused"
		heldBack = "held_back"
		skipped  = "skipped"
	)
	tests := []struct {
		name string
		st   state
		act  string // send-tap, send-cli, send-agent, send-bg, post, scheduled, scheduled-skip
		want string
		why  string // part of the reason, for refusals and skips
	}{
		// 1. The owner always goes through.
		{"owner tap, plain", state{}, "send-tap", shown, ""},
		{"owner tap over a hold", state{hold: true}, "send-tap", shown, ""},
		{"owner tap in quiet hours", state{quiet: true}, "send-tap", shown, ""},
		{"owner cli over a hold in quiet hours", state{hold: true, quiet: true}, "send-cli", shown, ""},
		{"owner in a conversation over a hold", state{hold: true}, "send-agent", shown, ""},
		{"owner in a conversation, assistant off", state{julesOff: true, quiet: true}, "send-agent", shown, ""},

		// A send from a turn no person is in is the assistant's own.
		{"background send is a post", state{}, "send-bg", shown, ""},
		{"background send, assistant off", state{julesOff: true}, "send-bg", refused, "turned the assistant's posts off"},
		{"background send in quiet hours", state{quiet: true}, "send-bg", refused, "quiet hours"},
		{"background send over a hold", state{hold: true}, "send-bg", heldBack, ""},

		// 4. The assistant's posts.
		{"post, plain", state{}, "post", shown, ""},
		{"post, assistant off", state{julesOff: true}, "post", refused, "turned the assistant's posts off"},
		{"post, kind off", state{kindOff: true}, "post", refused, "meeting posts off"},
		{"post in quiet hours", state{quiet: true}, "post", refused, "quiet hours"},
		{"post over the cap", state{capUsed: true}, "post", refused, "limit of 2 an hour"},
		{"post over a hold", state{hold: true}, "post", heldBack, ""},
		{"post over a hold, over the cap, waits", state{hold: true, capUsed: true}, "post", heldBack, ""},
		{"post over a hold, assistant off", state{hold: true, julesOff: true}, "post", refused, "turned the assistant's posts off"},
		{"post over a hold in quiet hours", state{hold: true, quiet: true}, "post", refused, "quiet hours"},

		// 3. Scheduled items.
		{"scheduled, plain", state{}, "scheduled", shown, ""},
		{"scheduled, assistant off", state{julesOff: true, capUsed: true}, "scheduled", shown, ""},
		{"scheduled in quiet hours", state{quiet: true}, "scheduled", skipped, "quiet hours"},
		{"scheduled over a hold waits", state{hold: true}, "scheduled", heldBack, ""},
		{"scheduled over a hold, if_held skip", state{hold: true}, "scheduled-skip", skipped, "the board was held"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t)
			if tt.st.quiet {
				r.at("23:30")
			}
			if tt.st.julesOff {
				r.set("jules.enabled", "off")
			}
			if tt.st.kindOff {
				r.set("jules.kinds.meeting", "off")
				r.set("jules.kinds.alert", "off")
			}
			if tt.st.capUsed {
				st := r.state()
				st.Rate.JulesShown = []time.Time{r.now.Add(-10 * time.Minute), r.now.Add(-20 * time.Minute)}
				if err := writeJSON(r.e.path(StateFile), st); err != nil {
					t.Fatal(err)
				}
			}
			r.must(r.e.Send(tap, send("BASE")))
			if tt.st.hold {
				r.must(r.e.SetHold(tap, HoldArgs{On: true}))
			}
			var err error
			switch tt.act {
			case "send-tap":
				_, err = r.e.Send(tap, send("NEW"))
			case "send-cli":
				_, err = r.e.Send(cli, send("NEW"))
			case "send-agent":
				_, err = r.e.Send(agentIn, send("NEW"))
			case "send-bg":
				_, err = r.e.Send(agentBg, send("NEW"))
			case "post":
				_, err = r.e.Post(agentBg, post("NEW", "meeting"))
			case "scheduled", "scheduled-skip":
				ifHeld := IfHeldWait
				if tt.act == "scheduled-skip" {
					ifHeld = IfHeldSkip
				}
				at := r.now.Add(2 * time.Minute).In(r.e.Loc).Format("15:04")
				r.must(r.e.AddItem(cli, ItemArgs{Text: strp("NEW"), At: &at, Repeat: strp(RepeatDaily), IfHeld: &ifHeld}))
				r.advance(2 * time.Minute)
				_, err = r.e.Tick(timer)
			}

			got := map[string]bool{}
			var reason string
			for _, ev := range r.events() {
				if ev.Post != nil && ev.Post.Text == "NEW" {
					got[ev.Event] = true
					reason = ev.Reason
				}
			}
			switch tt.want {
			case shown:
				if err != nil {
					t.Fatalf("error: %v", err)
				}
				if r.shown() != "NEW" || !got[EventShown] {
					t.Fatalf("board shows %q, events %v; want NEW shown", r.shown(), got)
				}
			case refused:
				if !IsRefusal(err) {
					t.Fatalf("want a refusal, got %v", err)
				}
				if r.shown() != "BASE" || !got[EventRefused] {
					t.Fatalf("board shows %q, events %v; want BASE and a refused line", r.shown(), got)
				}
				if !strings.Contains(err.Error(), tt.why) || !strings.Contains(reason, tt.why) {
					t.Fatalf("reason %q / %q does not mention %q", err, reason, tt.why)
				}
			case heldBack:
				if err != nil {
					t.Fatalf("error: %v", err)
				}
				if r.shown() != "BASE" || !got[EventHeldBack] || len(r.state().Pending) != 1 {
					t.Fatalf("board shows %q, events %v, pending %d; want BASE and one waiting post", r.shown(), got, len(r.state().Pending))
				}
			case skipped:
				if err != nil {
					t.Fatalf("error: %v", err)
				}
				if r.shown() != "BASE" || !got[EventSkipped] || !strings.Contains(reason, tt.why) {
					t.Fatalf("board shows %q, events %v, reason %q; want BASE and a skipped line about %q", r.shown(), got, reason, tt.why)
				}
			}
		})
	}
}

func TestOwnerOnlyTools(t *testing.T) {
	r := newRig(t)
	r.must(r.e.Send(tap, send("BASE")))
	id := r.must(r.e.AddItem(cli, ItemArgs{Text: strp("LUNCH"), At: strp("12:00"), Repeat: strp(RepeatDaily)})).Data.(map[string]any)["id"].(string)

	// The assistant never changes settings, whatever turn it is in.
	for _, c := range []Caller{agentIn, agentBg, timer} {
		r.refused(r.e.SetSetting(c, "jules.per_hour", "0"))
	}
	if r.state().Settings.Jules.PerHour != 2 {
		t.Fatal("the assistant changed its own limit")
	}
	// A turn no person is in may not do the owner's things.
	r.refused(r.e.SetHold(agentBg, HoldArgs{On: true}))
	r.refused(r.e.RemoveItem(agentBg, id))
	r.refused(r.e.AddItem(agentBg, ItemArgs{Text: strp("X"), At: strp("13:00")}))
	r.refused(r.e.EditItem(agentBg, id, ItemArgs{Text: strp("X")}))
	r.refused(r.e.SkipItem(agentBg, id, true))
	r.refused(r.e.Clear(agentBg))
	r.refused(r.e.ShowNow(agentBg, id))
	if r.shown() != "BASE" || r.state().Hold.On {
		t.Fatal("a refused call changed the board")
	}
	// A conversation the owner is in may.
	r.must(r.e.SetHold(agentIn, HoldArgs{On: true, Minutes: 30}))
	r.must(r.e.SkipItem(agentIn, id, true))
	r.must(r.e.RemoveItem(agentIn, id))
}

func TestQuietHoursAcrossMidnight(t *testing.T) {
	loc := zone(t)
	day := func(h, m int) time.Time { return time.Date(2026, 1, 14, h, m, 0, 0, loc) }
	tests := []struct {
		q    Quiet
		at   time.Time
		want bool
	}{
		{Quiet{"22:00", "07:00"}, day(21, 59), false},
		{Quiet{"22:00", "07:00"}, day(22, 0), true},
		{Quiet{"22:00", "07:00"}, day(23, 59), true},
		{Quiet{"22:00", "07:00"}, day(0, 0), true},
		{Quiet{"22:00", "07:00"}, day(6, 59), true},
		{Quiet{"22:00", "07:00"}, day(7, 0), false},
		{Quiet{"22:00", "07:00"}, day(12, 0), false},
		{Quiet{"13:00", "14:30"}, day(12, 59), false},
		{Quiet{"13:00", "14:30"}, day(13, 0), true},
		{Quiet{"13:00", "14:30"}, day(14, 29), true},
		{Quiet{"13:00", "14:30"}, day(14, 30), false},
		{Quiet{"08:00", "08:00"}, day(8, 0), false},
		{Quiet{}, day(3, 0), false},
		{Quiet{"bad", "07:00"}, day(3, 0), false},
	}
	for _, tt := range tests {
		if got := tt.q.inQuiet(tt.at); got != tt.want {
			t.Errorf("%v at %s = %v, want %v", tt.q, tt.at.Format("15:04"), got, tt.want)
		}
	}
}

// Quiet hours and schedules are read on the wall clock, so they keep their
// hours when the clocks change, and a day has one run of each item.
func TestDaylightSaving(t *testing.T) {
	loc := zone(t)
	q := Quiet{"22:00", "07:00"}
	// 2026-03-08: 02:00 becomes 03:00 in Los Angeles.
	if !q.inQuiet(time.Date(2026, 3, 8, 6, 30, 0, 0, loc)) || q.inQuiet(time.Date(2026, 3, 8, 7, 0, 0, 0, loc)) {
		t.Error("quiet hours moved on the spring-forward day")
	}
	// 2026-11-01: 02:00 becomes 01:00.
	if !q.inQuiet(time.Date(2026, 11, 1, 6, 30, 0, 0, loc)) || q.inQuiet(time.Date(2026, 11, 1, 7, 0, 0, 0, loc)) {
		t.Error("quiet hours moved on the fall-back day")
	}

	t.Run("a time the clocks skip runs once, an hour later", func(t *testing.T) {
		r := newRig(t)
		r.set("quiet", "off")
		r.now = time.Date(2026, 3, 7, 12, 0, 0, 0, loc)
		r.must(r.e.AddItem(cli, ItemArgs{Text: strp("NIGHT OWL"), At: strp("02:30"), Repeat: strp(RepeatDaily)}))
		shown := 0
		for r.now = time.Date(2026, 3, 8, 0, 0, 0, 0, loc); r.now.Before(time.Date(2026, 3, 8, 6, 0, 0, 0, loc)); r.advance(time.Minute) {
			r.must(r.e.Tick(timer))
		}
		var when time.Time
		for _, ev := range r.events() {
			if ev.Event == EventShown {
				shown++
				when = ev.At.In(loc)
			}
		}
		if shown != 1 || when.Format("15:04") != "03:30" {
			t.Fatalf("shown %d times, at %s; want once at 03:30", shown, when.Format("15:04"))
		}
	})

	t.Run("a time the clocks repeat runs once", func(t *testing.T) {
		r := newRig(t)
		r.set("quiet", "off")
		r.now = time.Date(2026, 10, 31, 12, 0, 0, 0, loc)
		r.must(r.e.AddItem(cli, ItemArgs{Text: strp("NIGHT OWL"), At: strp("01:30"), Repeat: strp(RepeatDaily), DwellMinutes: intp(5)}))
		shown := 0
		for r.now = time.Date(2026, 11, 1, 0, 0, 0, 0, loc); r.now.Before(time.Date(2026, 11, 1, 6, 0, 0, 0, loc)); r.advance(time.Minute) {
			r.must(r.e.Tick(timer))
		}
		for _, ev := range r.events() {
			if ev.Event == EventShown {
				shown++
			}
		}
		if shown != 1 {
			t.Fatalf("shown %d times on the fall-back day, want once", shown)
		}
	})
}

func TestTickIsIdempotent(t *testing.T) {
	r := newRig(t)
	r.must(r.e.Send(tap, SendArgs{Text: "SHORT", DwellMinutes: intp(5)}))
	r.must(r.e.AddItem(cli, ItemArgs{Text: strp("LUNCH"), At: strp("10:10"), Repeat: strp(RepeatDaily), DwellMinutes: intp(30)}))
	r.must(r.e.SetHold(tap, HoldArgs{On: true, Minutes: 8}))
	r.advance(10 * time.Minute) // the hold ends, the dwell is over, lunch is due
	r.must(r.e.Tick(timer))

	sends, events := r.board.Sends(), len(r.events())
	state, _ := os.ReadFile(r.e.path(StateFile))
	sched, _ := os.ReadFile(r.e.path(ScheduleFile))
	for i := 0; i < 3; i++ {
		res := r.must(r.e.Tick(timer))
		if len(res.Changed) != 0 || res.Content != "Nothing to do." {
			t.Fatalf("a second tick changed %v: %s", res.Changed, res.Content)
		}
	}
	state2, _ := os.ReadFile(r.e.path(StateFile))
	sched2, _ := os.ReadFile(r.e.path(ScheduleFile))
	if r.board.Sends() != sends || len(r.events()) != events || string(state) != string(state2) || string(sched) != string(sched2) {
		t.Fatal("a second tick at the same moment sent, wrote history or changed a file")
	}
	if r.shown() != "LUNCH" {
		t.Fatalf("board shows %q, want LUNCH", r.shown())
	}
}

func TestTickSendsAtMostOnce(t *testing.T) {
	r := newRig(t)
	r.set("quiet", "off")
	r.must(r.e.Send(tap, SendArgs{Text: "SHORT", DwellMinutes: intp(5)}))
	for _, text := range []string{"ONE", "TWO", "THREE"} {
		r.must(r.e.AddItem(cli, ItemArgs{Text: strp(text), At: strp("10:06"), Repeat: strp(RepeatDaily)}))
	}
	before := r.board.Sends()
	r.advance(7 * time.Minute)
	r.must(r.e.Tick(timer))
	if got := r.board.Sends() - before; got != 1 {
		t.Fatalf("one tick made %d sends, want 1", got)
	}
	if r.shown() != "THREE" {
		t.Fatalf("board shows %q, want the last of the three", r.shown())
	}
}

func TestDwellRevertsToBaseOrBlank(t *testing.T) {
	r := newRig(t)
	r.must(r.e.Send(tap, send("HOME BASE")))
	r.must(r.e.Send(tap, SendArgs{Text: "BRIEFLY", DwellMinutes: intp(15)}))
	r.must(r.e.Send(tap, SendArgs{Text: "ALSO BRIEF", DwellMinutes: intp(5)})) // not a base
	r.advance(4 * time.Minute)
	r.must(r.e.Tick(timer))
	if r.shown() != "ALSO BRIEF" {
		t.Fatalf("reverted early: %q", r.shown())
	}
	r.advance(time.Minute)
	r.must(r.e.Tick(timer))
	if r.shown() != "HOME BASE" {
		t.Fatalf("board shows %q, want the last message without a dwell", r.shown())
	}
	if st := r.state(); st.Current == nil || st.Current.ExpiresAt != nil {
		t.Fatal("the base came back with an expiry")
	}

	r.must(r.e.Send(tap, SendArgs{Text: "THEN NOTHING", DwellMinutes: intp(5), After: AfterBlank}))
	r.advance(5 * time.Minute)
	r.must(r.e.Tick(timer))
	if r.shown() != "" || r.state().Current != nil {
		t.Fatalf("board shows %q, want blank", r.shown())
	}
	if ev := r.last(EventReverted); ev == nil || !strings.Contains(ev.Reason, "blank") {
		t.Fatalf("no history line for the revert: %+v", ev)
	}
}

func TestHoldEndsByItselfAndKeepsTheDwell(t *testing.T) {
	r := newRig(t)
	r.must(r.e.Send(tap, send("HOME BASE")))
	r.must(r.e.Send(tap, SendArgs{Text: "KEEP THIS", DwellMinutes: intp(5)}))
	res := r.must(r.e.SetHold(tap, HoldArgs{On: true}))
	if !strings.Contains(res.Content, "Held until 2:00 PM") {
		t.Fatalf("default hold is not 240 minutes: %s", res.Content)
	}
	r.advance(3 * time.Hour)
	r.must(r.e.Tick(timer))
	if r.shown() != "KEEP THIS" {
		t.Fatalf("a held board lost its message when the dwell ran out: %q", r.shown())
	}
	r.advance(time.Hour)
	r.must(r.e.Tick(timer))
	st := r.state()
	if st.Hold.On || r.shown() != "HOME BASE" {
		t.Fatalf("hold on=%v, board %q; want the hold over and the base back", st.Hold.On, r.shown())
	}
	if ev := r.last(EventHoldOff); ev == nil || ev.Reason != "its time was up" || ev.Origin != OriginTimer {
		t.Fatalf("no history line for the hold timing out: %+v", ev)
	}

	// Limits and forms of a hold.
	r.refused(r.e.SetHold(tap, HoldArgs{On: true, Minutes: MaxHoldMinutes + 1}))
	r.refused(r.e.SetHold(tap, HoldArgs{On: true, Minutes: -5}))
	r.refused(r.e.SetHold(tap, HoldArgs{On: true, Until: "7am"}))
	r.at("15:00")
	r.must(r.e.SetHold(tap, HoldArgs{On: true, Until: "07:00"}))
	if u := r.state().Hold.Until.In(r.e.Loc); u.Format("2006-01-02 15:04") != "2026-01-15 07:00" {
		t.Fatalf("until 07:00 set %s, want tomorrow 7 AM", u)
	}
	r.set("hold_minutes", "60")
	r.must(r.e.SetHold(tap, HoldArgs{On: true}))
	if u := r.state().Hold.Until.In(r.e.Loc); u.Format("15:04") != "16:00" {
		t.Fatalf("hold_minutes 60 set %s", u)
	}
}

func TestWhatWaitedIsShownOnlyIfStillCurrent(t *testing.T) {
	add := func(r *rig, text, at string, dwell int) {
		r.t.Helper()
		r.must(r.e.AddItem(cli, ItemArgs{Text: &text, At: &at, Repeat: strp(RepeatDaily), DwellMinutes: &dwell}))
	}
	run := func(r *rig, until string) {
		r.t.Helper()
		for r.now.In(r.e.Loc).Format("15:04") != until {
			r.advance(time.Minute)
			r.must(r.e.Tick(timer))
		}
	}

	t.Run("inside its own window: shown for what is left", func(t *testing.T) {
		r := newRig(t)
		r.must(r.e.Send(tap, send("HELD")))
		add(r, "LUNCH", "10:10", 60)
		r.must(r.e.SetHold(tap, HoldArgs{On: true, Minutes: 30}))
		run(r, "10:30")
		st := r.state()
		if r.shown() != "LUNCH" || st.Current.ExpiresAt.In(r.e.Loc).Format("15:04") != "11:10" {
			t.Fatalf("board %q until %v; want LUNCH until 11:10", r.shown(), st.Current.ExpiresAt)
		}
		run(r, "11:10")
		if r.shown() != "HELD" {
			t.Fatalf("board %q after the window, want HELD", r.shown())
		}
	})

	t.Run("window over: dropped and recorded", func(t *testing.T) {
		r := newRig(t)
		r.must(r.e.Send(tap, send("HELD")))
		add(r, "STANDUP", "10:10", 15)
		r.must(r.e.SetHold(tap, HoldArgs{On: true, Minutes: 30}))
		run(r, "10:31")
		if r.shown() != "HELD" {
			t.Fatalf("board %q, want HELD", r.shown())
		}
		if ev := r.last(EventDropped); ev == nil || ev.Post.Text != "STANDUP" || !strings.Contains(ev.Reason, "passed while the board was held") {
			t.Fatalf("no dropped line: %+v", ev)
		}
	})

	t.Run("no dwell: the latest one, earlier ones dropped", func(t *testing.T) {
		r := newRig(t)
		r.must(r.e.Send(tap, send("HELD")))
		add(r, "FIRST", "10:05", 0)
		add(r, "SECOND", "10:15", 0)
		r.must(r.e.SetHold(tap, HoldArgs{On: true, Minutes: 30}))
		run(r, "10:30")
		if r.shown() != "SECOND" {
			t.Fatalf("board %q, want SECOND", r.shown())
		}
		if ev := r.last(EventDropped); ev == nil || ev.Post.Text != "FIRST" || !strings.Contains(ev.Reason, "later scheduled message") {
			t.Fatalf("no dropped line for FIRST: %+v", ev)
		}
	})

	t.Run("the assistant's post: valid, expired, and the base under it", func(t *testing.T) {
		r := newRig(t)
		r.must(r.e.Send(tap, send("HELD")))
		add(r, "NEW BASE", "10:05", 0)
		r.must(r.e.SetHold(tap, HoldArgs{On: true, Minutes: 30}))
		run(r, "10:10")
		r.must(r.e.Post(agentBg, SendArgs{Text: "STALE", Kind: "alert", ValidMinutes: intp(5)}))
		run(r, "10:20")
		r.must(r.e.Post(agentBg, SendArgs{Text: "FRESH", Kind: "alert", DwellMinutes: intp(10), ValidMinutes: intp(30)}))
		if n := len(r.state().Rate.JulesShown); n != 0 {
			t.Fatalf("a waiting post was counted against the cap (%d)", n)
		}
		run(r, "10:30")
		st := r.state()
		if r.shown() != "FRESH" || st.Base == nil || st.Base.Text != "NEW BASE" {
			t.Fatalf("board %q, base %+v; want FRESH over NEW BASE", r.shown(), st.Base)
		}
		if len(st.Rate.JulesShown) != 1 {
			t.Fatalf("cap counter %d, want 1 (counted when shown)", len(st.Rate.JulesShown))
		}
		dropped := map[string]string{}
		for _, ev := range r.events() {
			if ev.Event == EventDropped {
				dropped[ev.Post.Text] = ev.Reason
			}
		}
		if !strings.Contains(dropped["STALE"], "passed while the board was held") || !strings.Contains(dropped["NEW BASE"], "returns to this one") {
			t.Fatalf("dropped lines: %v", dropped)
		}
		run(r, "10:40")
		if r.shown() != "NEW BASE" {
			t.Fatalf("board %q after FRESH ran out, want NEW BASE", r.shown())
		}
	})

	t.Run("ending the hold by hand shows what waited", func(t *testing.T) {
		r := newRig(t)
		r.must(r.e.Send(tap, send("HELD")))
		r.must(r.e.SetHold(tap, HoldArgs{On: true}))
		r.must(r.e.Post(agentBg, post("PACKAGE HERE", "alert")))
		r.advance(5 * time.Minute)
		r.must(r.e.SetHold(tap, HoldArgs{On: false}))
		if r.shown() != "PACKAGE HERE" || len(r.state().Pending) != 0 {
			t.Fatalf("board %q, want what waited", r.shown())
		}
	})
}

func TestNeverSendsWhatTheBoardShows(t *testing.T) {
	r := newRig(t)
	r.must(r.e.Send(tap, send("SAME")))
	r.must(r.e.Send(tap, send("same")))
	r.must(r.e.Send(cli, SendArgs{Text: "SAME", DwellMinutes: intp(10)}))
	r.must(r.e.Tick(timer))
	if r.board.Sends() != 1 {
		t.Fatalf("%d sends for one layout, want 1", r.board.Sends())
	}
	r.must(r.e.Clear(tap))
	r.must(r.e.Clear(tap))
	if r.board.Sends() != 2 {
		t.Fatalf("%d sends after two clears, want 2", r.board.Sends())
	}
}

func TestSendGap(t *testing.T) {
	r := newRig(t)
	r.e.MinGap = 15 * time.Second
	r.must(r.e.Send(tap, SendArgs{Text: "FIRST", DwellMinutes: intp(1)}))
	// The owner waits out the gap.
	r.advance(5 * time.Second)
	r.must(r.e.Send(tap, SendArgs{Text: "SECOND", DwellMinutes: intp(1)}))
	if len(r.slept) != 1 || r.slept[0] != 10*time.Second || r.shown() != "SECOND" {
		t.Fatalf("slept %v, board %q; want one 10 s wait", r.slept, r.shown())
	}
	// A tick does not wait: the send is left for the next one.
	st := r.state()
	soon := r.now.Add(-5 * time.Second)
	st.LastSendAt, st.Current.ExpiresAt = &soon, &soon
	if err := writeJSON(r.e.path(StateFile), st); err != nil {
		t.Fatal(err)
	}
	r.must(r.e.Tick(timer))
	if r.shown() != "SECOND" || len(r.slept) != 1 || r.state().Current != nil {
		t.Fatalf("the tick waited or sent inside the gap: board %q", r.shown())
	}
	r.advance(15 * time.Second)
	r.must(r.e.Tick(timer))
	if r.shown() != "" {
		t.Fatalf("the owed send was not made by the next tick: %q", r.shown())
	}
}

func TestReadBackAChangeMadeElsewhere(t *testing.T) {
	r := newRig(t)
	r.must(r.e.Send(tap, send("MINE")))
	r.must(r.e.Tick(timer)) // first read: nothing new

	other := api.LayOut("{red} SOMEONE ELSE <3", "note", api.AlignCenter).Cells
	if err := r.board.Send(other); err != nil {
		t.Fatal(err)
	}
	sends := r.board.Sends()
	r.advance(4 * time.Minute)
	r.must(r.e.Tick(timer))
	if r.state().Current.Post.Author != AuthorOwner {
		t.Fatal("read before read_every_minutes was up")
	}
	r.advance(time.Minute)
	res := r.must(r.e.Tick(timer))
	st := r.state()
	if st.Current.Post.Author != AuthorElsewhere || st.Base.Author != AuthorElsewhere {
		t.Fatalf("current %+v, want a post by elsewhere", st.Current.Post)
	}
	if !api.EqualCells(st.Current.Post.Cells, other) || r.board.Sends() != sends {
		t.Fatal("the read changed the board or lost its cells")
	}
	if st.Current.Post.Text != "{red} SOMEONE\n   ELSE <3" && !strings.Contains(st.Current.Post.Text, "SOMEONE") {
		t.Fatalf("text %q", st.Current.Post.Text)
	}
	if !strings.Contains(res.Content, "changed elsewhere") {
		t.Fatalf("tick said %q", res.Content)
	}

	// 0 = never read.
	r.set("read_every_minutes", "0")
	if err := r.board.Send(api.LayOut("AGAIN", "note", "left").Cells); err != nil {
		t.Fatal(err)
	}
	r.advance(time.Hour)
	r.must(r.e.Tick(timer))
	if r.state().Current.Post.Author != AuthorElsewhere || r.state().Current.Post.Text == "AGAIN" {
		t.Fatal("read the board with read_every_minutes 0")
	}
}

type failingBoard struct {
	api.Board
	sendErr, readErr error
}

func (f *failingBoard) Send(c [][]int) error {
	if f.sendErr != nil {
		return f.sendErr
	}
	return f.Board.Send(c)
}

func (f *failingBoard) Read() ([][]int, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.Board.Read()
}

func TestBoardFailures(t *testing.T) {
	r := newRig(t)
	r.must(r.e.Send(tap, send("BEFORE")))
	fb := &failingBoard{Board: r.board, sendErr: errors.New("network error: no route")}
	r.e.Board = fb

	// The owner is told, and nothing is recorded as shown.
	if _, err := r.e.Send(tap, send("AFTER")); err == nil || IsRefusal(err) || !strings.Contains(err.Error(), "did not take") {
		t.Fatalf("want a send error, got %v", err)
	}
	if st := r.state(); st.Current.Post.Text != "BEFORE" || r.last(EventShown).Post.Text != "BEFORE" {
		t.Fatal("a failed send was saved")
	}

	// A tick keeps what it decided and the next one sends it.
	r.must(r.e.AddItem(cli, ItemArgs{Text: strp("LUNCH"), At: strp("10:05"), Repeat: strp(RepeatDaily)}))
	r.advance(5 * time.Minute)
	if _, err := r.e.Tick(timer); err == nil {
		t.Fatal("a tick whose send failed reported success")
	}
	if r.state().Current.Post.Text != "LUNCH" || r.shown() != "BEFORE" {
		t.Fatal("the tick did not keep its decision")
	}
	fb.sendErr = nil
	r.advance(time.Minute)
	r.must(r.e.Tick(timer))
	if r.shown() != "LUNCH" {
		t.Fatalf("board %q, want the owed LUNCH", r.shown())
	}

	// "Already displayed" from the cloud is not a failure.
	fb.sendErr = &api.APIError{StatusCode: 409, Type: "FingerprintMatch"}
	r.must(r.e.Send(tap, send("ALREADY")))
	fb.sendErr = nil

	// A failed read warns and changes nothing.
	fb.readErr = errors.New("network error: timeout")
	r.advance(10 * time.Minute)
	before := r.shown()
	res, err := r.e.Tick(timer)
	if err != nil || !strings.Contains(res.Content, "Could not read the board (network error: timeout)") {
		t.Fatalf("a failed read: %v, %v", res, err)
	}
	failures := func() int {
		n := 0
		events, err := r.e.readHistory(2000)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range events {
			if ev.Event == EventReadFailed {
				n++
			}
		}
		return n
	}
	if r.shown() != before || r.state().ReadError == "" || failures() != 1 {
		t.Fatalf("after a failed read: board %q, error %q, %d lines", r.shown(), r.state().ReadError, failures())
	}
	// Not tried again until the next read is due, and written once.
	r.advance(time.Minute)
	if res := r.must(r.e.Tick(timer)); res.Content != "Nothing to do." {
		t.Errorf("a tick between reads: %q", res.Content)
	}
	r.advance(10 * time.Minute)
	r.must(r.e.Tick(timer))
	if failures() != 1 {
		t.Errorf("%d history lines for one outage", failures())
	}
	// A read that works again clears it.
	fb.readErr = nil
	r.advance(10 * time.Minute)
	r.must(r.e.Tick(timer))
	if r.state().ReadError != "" {
		t.Errorf("read error kept: %q", r.state().ReadError)
	}
}

func TestSchedule(t *testing.T) {
	r := newRig(t) // Wednesday 10:00
	r.set("quiet", "off")
	id := func(res *Result) string { return res.Data.(map[string]any)["id"].(string) }

	// Validation.
	r.refused(r.e.AddItem(cli, ItemArgs{Text: strp("X"), At: strp("25:00")}))
	r.refused(r.e.AddItem(cli, ItemArgs{Text: strp("X"), At: strp("12:00"), Repeat: strp("hourly")}))
	r.refused(r.e.AddItem(cli, ItemArgs{Text: strp("X"), At: strp("12:00"), IfHeld: strp("maybe")}))
	r.refused(r.e.AddItem(cli, ItemArgs{Text: strp("X"), At: strp("12:00"), Date: strp("2026-01-13")}))
	r.refused(r.e.AddItem(cli, ItemArgs{Text: strp("ONE TWO THREE FOUR FIVE SIX SEVEN EIGHT NINE TEN ELEVEN"), At: strp("12:00")}))
	r.refused(r.e.AddItem(cli, ItemArgs{At: strp("12:00")}))

	// A once item without a date is the next time the clock shows it.
	later := id(r.must(r.e.AddItem(cli, ItemArgs{Text: strp("LATER TODAY"), At: strp("10:30")})))
	early := id(r.must(r.e.AddItem(cli, ItemArgs{Text: strp("TOMORROW"), At: strp("09:00")})))
	weekend := id(r.must(r.e.AddItem(cli, ItemArgs{Text: strp("SLEEP IN"), At: strp("08:00"), Repeat: strp(RepeatWeekends)})))
	weekday := id(r.must(r.e.AddItem(cli, ItemArgs{Text: strp("LUNCH"), At: strp("12:00"), Repeat: strp(RepeatWeekdays), DwellMinutes: intp(60)})))

	snap, err := r.e.Snapshot(0)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, u := range snap.Upcoming {
		order = append(order, u.Item.ID+"@"+u.At.In(r.e.Loc).Format("Mon 15:04"))
	}
	want := []string{later + "@Wed 10:30", weekday + "@Wed 12:00", early + "@Thu 09:00", weekend + "@Sat 08:00"}
	if strings.Join(order, " ") != strings.Join(want, " ") {
		t.Fatalf("upcoming %v\nwant     %v", order, want)
	}

	// An item made after its time today does not fire today.
	r.at("12:30")
	missedToday := id(r.must(r.e.AddItem(cli, ItemArgs{Text: strp("NOON"), At: strp("12:25"), Repeat: strp(RepeatDaily)})))
	r.must(r.e.Tick(timer))
	for _, ev := range r.events() {
		if ev.Post != nil && ev.Post.ID == missedToday {
			t.Fatalf("an item fired for a run before it was made: %+v", ev)
		}
	}

	// later (10:30) and weekday (12:00) were both more than 10 minutes ago:
	// missed, recorded, and the once item is gone.
	missed := map[string]bool{}
	for _, ev := range r.events() {
		if ev.Event == EventSkipped && strings.Contains(ev.Reason, "missed") {
			missed[ev.Post.ID] = true
		}
	}
	if !missed[later] || !missed[weekday] {
		t.Fatalf("missed runs not recorded: %v", missed)
	}
	if res := r.must(r.e.ListSchedule()); strings.Contains(res.Content, later) {
		t.Fatal("a once item stayed after its time")
	}

	// A run less than 10 minutes late still fires.
	r.now = time.Date(2026, 1, 15, 12, 9, 0, 0, r.e.Loc)
	r.must(r.e.Tick(timer))
	if r.shown() != "LUNCH" {
		t.Fatalf("board %q, want LUNCH 9 minutes late", r.shown())
	}

	// Skip the next run only.
	r.must(r.e.SkipItem(tap, weekday, true))
	r.now = time.Date(2026, 1, 16, 12, 0, 0, 0, r.e.Loc)
	r.must(r.e.Send(tap, send("FRIDAY")))
	r.must(r.e.Tick(timer))
	if r.shown() != "FRIDAY" || r.last(EventSkipped).Reason != "the owner skipped this run" {
		t.Fatalf("the skipped run fired: %q", r.shown())
	}
	r.now = time.Date(2026, 1, 19, 12, 0, 0, 0, r.e.Loc) // Monday
	r.must(r.e.Tick(timer))
	if r.shown() != "LUNCH" {
		t.Fatalf("the run after the skipped one did not fire: %q", r.shown())
	}

	// Weekends only on weekends; a run just before midnight met just after.
	r.must(r.e.EditItem(cli, weekend, ItemArgs{At: strp("23:58")}))
	r.now = time.Date(2026, 1, 25, 0, 3, 0, 0, r.e.Loc) // Sunday 00:03: Saturday's run
	r.must(r.e.Tick(timer))
	if r.shown() != "SLEEP IN" {
		t.Fatalf("Saturday 23:58 was not met at Sunday 00:03: %q", r.shown())
	}
	r.must(r.e.Send(tap, send("MONDAY")))
	r.now = time.Date(2026, 1, 26, 23, 58, 0, 0, r.e.Loc) // Monday
	r.must(r.e.Tick(timer))
	if r.shown() != "MONDAY" {
		t.Fatal("a weekend item fired on a Monday")
	}

	// Disabled items do not run; edit and remove.
	r.must(r.e.EditItem(cli, weekday, ItemArgs{Enabled: new(bool)}))
	r.now = time.Date(2026, 1, 27, 12, 0, 0, 0, r.e.Loc)
	r.must(r.e.Tick(timer))
	if r.shown() != "MONDAY" {
		t.Fatal("a disabled item fired")
	}
	r.must(r.e.RemoveItem(cli, weekday))
	r.refused(r.e.RemoveItem(cli, weekday))
	r.refused(r.e.EditItem(cli, "nope", ItemArgs{}))
}

func TestShowNowSavedAndDraft(t *testing.T) {
	r := newRig(t)
	id := func(res *Result) string { return res.Data.(map[string]any)["id"].(string) }
	item := id(r.must(r.e.AddItem(cli, ItemArgs{Text: strp("LUNCH\nWALK REX"), At: strp("12:00"), Repeat: strp(RepeatDaily), DwellMinutes: intp(60)})))
	saved := id(r.must(r.e.SaveMessage(tap, "<3 WELCOME <3", "center", "")))
	old := id(r.must(r.e.Send(tap, send("BACK IN 5"))))

	r.must(r.e.ShowNow(tap, item))
	if st := r.state(); r.shown() != "LUNCH / WALK REX" || st.Current.ExpiresAt == nil {
		t.Fatalf("show_now of a scheduled item: %q", r.shown())
	}
	r.must(r.e.ShowNow(tap, saved))
	if r.shown() != "♥ WELCOME ♥" {
		t.Fatalf("show_now of a saved message: %q", r.shown())
	}
	r.must(r.e.ShowNow(tap, old))
	if r.shown() != "BACK IN 5" {
		t.Fatalf("show_now of a history line: %q", r.shown())
	}
	r.refused(r.e.ShowNow(tap, "ffffffff"))
	if snap, _ := r.e.Snapshot(0); len(snap.Upcoming) != 1 {
		t.Fatal("show_now used up the scheduled run")
	}

	// Draft: Edit on a row loads its text; the rev tells clients.
	rev := r.state().Draft.Rev
	r.must(r.e.SetDraft(tap, "", "", saved))
	d := r.state().Draft
	if d.Text != "<3 WELCOME <3" || d.Align != "center" || d.EditingID != saved || d.Rev != rev+1 {
		t.Fatalf("draft %+v", d)
	}
	r.must(r.e.SetDraft(agentBg, "HOW ABOUT THIS", "", ""))
	// A send from Compose empties it.
	r.must(r.e.Send(tap, send("SENT")))
	if d := r.state().Draft; d.Text != "" || d.Rev != rev+3 {
		t.Fatalf("draft after a tap send: %+v", d)
	}
	r.must(r.e.RemoveSaved(tap, saved))
	r.refused(r.e.RemoveSaved(tap, saved))
	r.refused(r.e.RemoveSaved(agentBg, saved))
}

func TestPostValidation(t *testing.T) {
	r := newRig(t)
	r.refused(r.e.Post(agentBg, post("HELLO", "gossip")))
	r.refused(r.e.Post(agentBg, post("", "alert")))
	r.refused(r.e.Send(tap, send("   ")))
	r.refused(r.e.Send(tap, SendArgs{Text: "X", Align: "right"}))
	r.refused(r.e.Send(tap, SendArgs{Text: "X", After: "next"}))
	r.refused(r.e.Send(tap, SendArgs{Text: "X", DwellMinutes: intp(-1)}))
	why := r.refused(r.e.Send(tap, send("THIS IS FAR TOO LONG A MESSAGE TO EVER FIT ON THE SMALL BOARD")))
	if !strings.Contains(why, "too long") || !strings.Contains(why, "4 lines") {
		t.Fatalf("reason %q", why)
	}
	if r.board.Sends() != 0 {
		t.Fatal("a refused message reached the board")
	}
	// Default dwell of a post is 15 minutes.
	r.must(r.e.Post(agentBg, post("STANDUP IN 10", "meeting")))
	if got := r.state().Current.ExpiresAt.Sub(r.now); got != 15*time.Minute {
		t.Fatalf("default dwell %v", got)
	}
	// The cap counts posts shown in the last hour.
	r.must(r.e.Post(agentBg, post("TWO", "alert")))
	r.refused(r.e.Post(agentBg, post("THREE", "alert")))
	r.advance(61 * time.Minute)
	r.must(r.e.Post(agentBg, post("THREE", "alert")))
	r.set("jules.per_hour", "0")
	for i := 0; i < 5; i++ {
		r.must(r.e.Post(agentBg, post(fmt.Sprintf("N %d", i), "alert")))
	}
}

func TestSettings(t *testing.T) {
	r := newRig(t)
	def := r.state().Settings
	if !def.Jules.Enabled || def.Jules.PerHour != 2 || def.Quiet.From != "22:00" || def.HoldMinutes != 240 || def.ReadEveryMinutes != 5 ||
		!def.Jules.Kinds["brief"] || def.Jules.Kinds["idle"] {
		t.Fatalf("defaults %+v", def)
	}
	r.set("jules.enabled", "toggle")
	r.set("jules.kinds.idle", "on")
	r.set("jules.per_hour", "4")
	r.set("quiet", "23:00-06:30")
	r.set("quiet.to", "06:00")
	r.set("hold_minutes", "90")
	s := r.state().Settings
	if s.Jules.Enabled || !s.Jules.Kinds["idle"] || s.Jules.PerHour != 4 || s.Quiet != (Quiet{"23:00", "06:00"}) || s.HoldMinutes != 90 {
		t.Fatalf("settings %+v", s)
	}
	r.set("quiet", "off")
	if r.state().Settings.Quiet != (Quiet{}) {
		t.Fatal("quiet off did not clear the window")
	}
	for _, bad := range [][2]string{{"jules.enabled", "maybe"}, {"jules.kinds.gossip", "on"}, {"jules.per_hour", "-1"}, {"jules.per_hour", "two"},
		{"quiet", "22-7"}, {"quiet.from", "10pm"}, {"hold_minutes", "0"}, {"hold_minutes", "2000"}, {"nope", "1"}} {
		r.refused(r.e.SetSetting(cli, bad[0], bad[1]))
	}
	if ev := r.last(EventSettings); ev == nil || ev.Reason != "quiet = off" {
		t.Fatalf("settings history line: %+v", ev)
	}
}

// Many processes at once: every write lands and every file stays whole.
func TestConcurrentCalls(t *testing.T) {
	r := newRig(t)
	const n = 24
	var wg sync.WaitGroup
	errs := make(chan error, n*3)
	for i := 0; i < n; i++ {
		wg.Add(3)
		// Each call gets its own Engine, as each process would.
		mk := func() *Engine {
			e := *r.e
			e.Board = &api.FakeBoard{Path: r.board.Path, Device: "note"}
			return &e
		}
		go func(i int) {
			defer wg.Done()
			_, err := mk().SaveMessage(tap, fmt.Sprintf("SAVED %d", i), "left", "")
			errs <- err
		}(i)
		go func(i int) {
			defer wg.Done()
			at := fmt.Sprintf("11:%02d", i)
			_, err := mk().AddItem(cli, ItemArgs{Text: strp(fmt.Sprintf("ITEM %d", i)), At: &at, Repeat: strp(RepeatDaily)})
			errs <- err
		}(i)
		go func(i int) {
			defer wg.Done()
			var err error
			if i%2 == 0 {
				_, err = mk().Send(tap, send(fmt.Sprintf("MESSAGE %d", i)))
			} else {
				_, err = mk().Tick(timer)
			}
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	snap, err := r.e.Snapshot(1000)
	if err != nil {
		t.Fatal(err)
	}
	shown := 0
	for _, ev := range snap.History {
		if ev.Event == EventShown {
			shown++
		}
	}
	if len(snap.Saved) != n || len(snap.Schedule) != n || shown != n/2 {
		t.Fatalf("saved %d, scheduled %d, shown %d; want %d, %d, %d", len(snap.Saved), len(snap.Schedule), shown, n, n, n/2)
	}
	for _, name := range []string{StateFile, ScheduleFile, SavedFile} {
		data, err := os.ReadFile(r.e.path(name))
		if err != nil || !json.Valid(data) {
			t.Fatalf("%s is not whole: %v", name, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(r.e.Dir, ".*.json.*")); len(left) != 0 {
		t.Fatalf("temporary files left behind: %v", left)
	}
	if r.shown() != api.CellsLine(snap.Cells, "note") {
		t.Fatalf("the board shows %q but the state says %q", r.shown(), api.CellsLine(snap.Cells, "note"))
	}
}

func TestHistoryRotation(t *testing.T) {
	r := newRig(t)
	r.e.HistoryMaxBytes = 2000
	for i := 0; i < 80; i++ {
		r.must(r.e.Send(tap, send(fmt.Sprintf("MESSAGE %d", i))))
	}
	for g, want := range map[string]bool{"": true, ".1": true, ".2": true, ".3": true, ".4": false} {
		_, err := os.Stat(r.e.path(HistoryFile) + g)
		if (err == nil) != want {
			t.Errorf("history.jsonl%s exists=%v, want %v", g, err == nil, want)
		}
	}
	if info, _ := os.Stat(r.e.path(HistoryFile)); info.Size() > 2000 {
		t.Errorf("history.jsonl is %d bytes, over the limit", info.Size())
	}
	// Reading goes back through the generations, newest first.
	evs := r.events()
	if len(evs) < 20 || evs[0].Post.Text != "MESSAGE 79" || evs[1].Post.Text != "MESSAGE 78" {
		t.Fatalf("history newest first: %d lines, first %+v", len(evs), evs[0].Post)
	}
	// History lines never carry the cells.
	data, _ := os.ReadFile(r.e.path(HistoryFile))
	if strings.Contains(string(data), `"cells"`) {
		t.Error("history lines carry cells")
	}
	// A line cut short is skipped.
	f, _ := os.OpenFile(r.e.path(HistoryFile), os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"id":"x","event":"sho`)
	f.Close()
	if _, err := r.e.History(5); err != nil {
		t.Fatal(err)
	}
}

func TestShowAndPreview(t *testing.T) {
	r := newRig(t)
	res := r.must(r.e.Show())
	if !strings.Contains(res.Content, "blank") {
		t.Fatalf("show on a new board: %s", res.Content)
	}
	r.must(r.e.Post(agentBg, post("STANDUP IN 10\nROOM 4", "meeting")))
	r.must(r.e.SetHold(tap, HoldArgs{On: true, Minutes: 60}))
	for i, at := range []string{"12:00", "17:30", "10:20", "21:00"} {
		r.must(r.e.AddItem(cli, ItemArgs{Text: strp(fmt.Sprintf("ITEM %d", i)), At: strp(at), Repeat: strp(RepeatDaily)}))
	}
	res = r.must(r.e.Show())
	for _, want := range []string{"by Jules (meeting)", "until 10:15 AM", "STANDUP IN 10", "ROOM 4", "Held until 11:00 AM", "10:20 AM", "12:00 PM", "5:30 PM"} {
		if !strings.Contains(res.Content, want) {
			t.Errorf("show lacks %q:\n%s", want, res.Content)
		}
	}
	if strings.Contains(res.Content, "9:00 PM") {
		t.Errorf("show lists more than three next items:\n%s", res.Content)
	}

	sends := r.board.Sends()
	res = r.must(r.e.Preview("i <3 go", "center"))
	data := res.Data.(map[string]any)
	if data["fits"] != true || data["used"] != 6 || data["rows"].([]string)[1] != "    I ♥ GO     " {
		t.Fatalf("preview: %+v", data)
	}
	res = r.must(r.e.Preview("THIS IS FAR TOO LONG A MESSAGE TO EVER FIT ON THE SMALL BOARD", ""))
	if res.Data.(map[string]any)["fits"] != false || !strings.Contains(res.Content, "does NOT fit") {
		t.Fatalf("preview of a long text: %s", res.Content)
	}
	r.refused(r.e.Preview("X", "right"))
	if r.board.Sends() != sends {
		t.Fatal("preview sent to the board")
	}
}
