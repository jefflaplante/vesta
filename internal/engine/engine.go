package engine

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jefflaplante/aegis-plugin-sdk/lock"
	"github.com/jefflaplante/vesta/internal/api"
)

// Where a call comes from.
const (
	OriginCLI   = "cli"   // a person at a terminal
	OriginTap   = "tap"   // a tap in a client, no model turn
	OriginAgent = "agent" // a model turn
	OriginTimer = "timer" // the gateway's timer
)

// Caller is who is asking.
type Caller struct {
	Origin string
	// Interactive is true for an agent turn a person is in. A scheduled or
	// background turn is not interactive.
	Interactive bool
	// Member is the household member the call is for ("m_alice"), "" for
	// the owner and the system.
	Member string
	// memberSend marks the one change a member may make (sendAsMember).
	memberSend bool
}

// Owner reports whether the call is the owner's own: a terminal, a tap, or
// a model turn the owner is talking in.
func (c Caller) Owner() bool {
	if c.Member != "" {
		return false
	}
	return c.Origin == OriginCLI || c.Origin == OriginTap || (c.Origin == OriginAgent && c.Interactive)
}

// Refusal is a request the rules turned down. It is an answer, not a
// failure: the caller is told why and should not try again.
type Refusal struct{ Reason string }

func (r *Refusal) Error() string { return r.Reason }

func refuse(format string, args ...any) error {
	return &Refusal{Reason: fmt.Sprintf(format, args...)}
}

// IsRefusal reports whether err is a Refusal.
func IsRefusal(err error) bool {
	var r *Refusal
	return errors.As(err, &r)
}

// BoardError is a send the board did not take: the network, the board's
// API or its answer. The caller is told it in words; it is not a fault of
// this machine.
type BoardError struct{ Err error }

func (e *BoardError) Error() string { return "the board did not take the message: " + e.Err.Error() }

func (e *BoardError) Unwrap() error { return e.Err }

// Views a change can touch.
const (
	ViewBoard   = "board"
	ViewCompose = "compose"
	ViewNext    = "next"
	ViewJules   = "jules"
	ViewHistory = "history"
)

// Result is what an operation answers.
type Result struct {
	// Content is markdown for a person or a model.
	Content string
	Data    any
	// Changed names the views the operation changed.
	Changed []string
}

// Engine runs operations on one state directory and one board.
type Engine struct {
	Dir    string
	Device string
	// Loc is the zone schedules and quiet hours are read in.
	Loc   *time.Location
	Board api.Board
	// Now and Sleep are the clock; tests replace them.
	Now   func() time.Time
	Sleep func(time.Duration)
	// MinGap is the least time between two sends (the cloud API refuses
	// faster ones).
	MinGap time.Duration
	// HistoryMaxBytes overrides the rotation size; tests set it.
	HistoryMaxBytes int64
	// OwnerName is what the owner is called on the tiles the household also
	// sees. Empty: "You".
	OwnerName string
	// reader is the member the engine speaks to (For), "" for the owner.
	reader string
}

// tx is one locked read-change-write.
type tx struct {
	e      *Engine
	now    time.Time
	caller Caller
	st     *State

	sched      *Schedule
	saved      *Saved
	schedDirty bool
	savedDirty bool

	events  []Event
	changed map[string]bool
	// wait makes the send wait out MinGap instead of leaving it to the
	// next tick.
	wait bool
	// keepOnSendError saves the state even when the board refused the send
	// (a tick: the next one tries again).
	keepOnSendError bool
	sent            bool
}

func (t *tx) touch(views ...string) {
	for _, v := range views {
		t.changed[v] = true
	}
}

func (t *tx) schedule() (*Schedule, error) {
	if t.sched == nil {
		s, err := t.e.loadSchedule()
		if err != nil {
			return nil, err
		}
		t.sched = s
	}
	return t.sched, nil
}

func (t *tx) savedList() (*Saved, error) {
	if t.saved == nil {
		s, err := t.e.loadSaved()
		if err != nil {
			return nil, err
		}
		t.saved = s
	}
	return t.saved, nil
}

func (t *tx) event(kind string, p *Post, reason string) {
	ev := Event{ID: NewID(), At: t.now.UTC(), Event: kind, Reason: reason, Origin: t.caller.Origin}
	if p != nil {
		c := *p
		ev.Post = &c
	}
	t.events = append(t.events, ev)
	t.touch(ViewHistory, ViewJules)
}

// update runs fn with the directory locked, then sends what the board
// should now show, saves and writes the history lines. A Refusal from fn
// keeps its history lines and nothing else.
func (e *Engine) update(c Caller, fn func(t *tx) (*Result, error)) (*Result, error) {
	if c.Member != "" && !c.memberSend {
		return nil, refuse("only the owner can change this; a household member can read the board and send a message")
	}
	if err := os.MkdirAll(e.Dir, 0o700); err != nil {
		return nil, err
	}
	unlock, err := e.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()

	st, err := e.loadState()
	if err != nil {
		return nil, err
	}
	t := &tx{e: e, now: e.Now(), caller: c, st: st, changed: map[string]bool{}, wait: c.Origin != OriginTimer}
	res, err := fn(t)
	if err != nil {
		if IsRefusal(err) {
			if herr := e.appendHistory(t.events); herr != nil {
				return nil, herr
			}
			return &Result{Changed: historyOnly(t.events)}, err
		}
		return nil, err
	}

	sendErr := t.sync()
	if sendErr != nil && !t.keepOnSendError {
		return nil, sendErr
	}
	if err := writeJSON(e.path(StateFile), t.st); err != nil {
		return nil, err
	}
	if t.schedDirty {
		if err := writeJSON(e.path(ScheduleFile), t.sched); err != nil {
			return nil, err
		}
	}
	if t.savedDirty {
		if err := writeJSON(e.path(SavedFile), t.saved); err != nil {
			return nil, err
		}
	}
	if err := e.appendHistory(t.events); err != nil {
		return nil, err
	}
	if res == nil {
		res = &Result{}
	}
	for _, v := range []string{ViewBoard, ViewCompose, ViewNext, ViewJules, ViewHistory} {
		if t.changed[v] {
			res.Changed = append(res.Changed, v)
		}
	}
	return res, sendErr
}

func historyOnly(events []Event) []string {
	if len(events) == 0 {
		return nil
	}
	return []string{ViewJules, ViewHistory}
}

// lock takes the state directory's lock, waiting at most lock.DefaultWait
// for another vesta to let go of it.
func (e *Engine) lock() (func(), error) {
	unlock, err := lock.Acquire(e.path(lockFile), 0)
	if errors.Is(err, lock.ErrBusy) {
		return nil, refuse("vesta is busy: another vesta is still changing the board's state. Try again in a moment")
	}
	return unlock, err
}

// view runs fn on a consistent copy of the state without changing it.
func (e *Engine) view(fn func(t *tx) error) error {
	if err := os.MkdirAll(e.Dir, 0o700); err != nil {
		return err
	}
	unlock, err := e.lock()
	if err != nil {
		return err
	}
	defer unlock()
	st, err := e.loadState()
	if err != nil {
		return err
	}
	return fn(&tx{e: e, now: e.Now(), st: st, changed: map[string]bool{}})
}

// desired is what the board should show now.
func (t *tx) desired() [][]int {
	if t.st.Current != nil && api.ValidCells(t.st.Current.Post.Cells, t.e.Device) {
		return t.st.Current.Post.Cells
	}
	return api.BlankCells(t.e.Device)
}

// sync sends the desired cells when the board shows something else. It
// never sends what is already there, and makes at most one send.
func (t *tx) sync() error {
	want := t.desired()
	if api.EqualCells(want, t.st.Board) {
		return nil
	}
	if t.st.LastSendAt != nil && t.e.MinGap > 0 {
		if left := t.e.MinGap - t.now.Sub(*t.st.LastSendAt); left > 0 {
			if !t.wait {
				return nil // the next tick sends it
			}
			t.e.Sleep(left)
		}
	}
	if err := t.e.Board.Send(want); err != nil && !api.IsAlreadyShown(err) {
		return &BoardError{Err: err}
	}
	at := t.e.Now()
	t.st.Board, t.st.LastSendAt = want, &at
	t.sent = true
	return nil
}

// newPost lays a message out and checks it.
func (e *Engine) newPost(text, align, author, kind string, dwell int, after string) (Post, error) {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), " \n")
	if utf8.RuneCountInString(text) > MaxTextChars {
		return Post{}, refuse("the text is longer than %d characters", MaxTextChars)
	}
	switch align {
	case "":
		align = api.AlignLeft
	case api.AlignLeft, api.AlignCenter:
	default:
		return Post{}, refuse("align must be left or center")
	}
	switch after {
	case "":
		after = AfterPrevious
	case AfterPrevious, AfterBlank:
	default:
		return Post{}, refuse("after must be previous or blank")
	}
	if dwell < 0 || dwell > MaxDwellMinutes {
		return Post{}, refuse("dwell_minutes must be 0 to %d", MaxDwellMinutes)
	}
	l := api.LayOut(text, e.Device, align)
	rows, cols := api.Dimensions(e.Device)
	if !l.Fits {
		return Post{}, refuse("too long: it wraps to %d lines and the board has %d lines of %d", l.Lines, rows, cols)
	}
	if api.EqualCells(l.Cells, nil) {
		return Post{}, refuse("there is nothing to show; use clear for a blank board")
	}
	return Post{ID: NewID(), Text: text, Align: align, Cells: l.Cells, Author: author, Kind: kind, DwellMinutes: dwell, After: after}, nil
}

// show puts a post on the board. A post with no dwell is also what later
// posts return to.
func (t *tx) show(p Post, expires *time.Time, reason string) {
	if expires == nil && p.DwellMinutes > 0 {
		at := t.now.Add(time.Duration(p.DwellMinutes) * time.Minute)
		expires = &at
	}
	t.st.Current = &Current{Post: p, ShownAt: t.now.UTC(), ExpiresAt: expires}
	if expires == nil {
		b := p
		t.st.Base = &b
	}
	if p.Author == AuthorJules {
		t.st.Rate.JulesShown = append(t.st.Rate.JulesShown, t.now.UTC())
	}
	t.event(EventShown, &p, reason)
	t.touch(ViewBoard)
}

// revertIfExpired ends a dwell that has run out. A held board keeps its
// post until the hold ends.
func (t *tx) revertIfExpired() {
	cur := t.st.Current
	if cur == nil || cur.ExpiresAt == nil || t.now.Before(*cur.ExpiresAt) || t.st.Hold.On {
		return
	}
	old := cur.Post
	if old.After == AfterBlank || t.st.Base == nil {
		t.st.Current = nil
		t.event(EventReverted, &old, "its time ran out; the board is blank")
	} else {
		t.st.Current = &Current{Post: *t.st.Base, ShownAt: t.now.UTC()}
		t.event(EventReverted, &old, "its time ran out; back to the message before")
	}
	t.touch(ViewBoard)
}

// parseHM reads "HH:MM" as minutes after midnight.
func parseHM(s string) (int, bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	for _, i := range []int{0, 1, 3, 4} {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	h, m := int(s[0]-'0')*10+int(s[1]-'0'), int(s[3]-'0')*10+int(s[4]-'0')
	if h > 23 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// inQuiet reports whether a time is inside the quiet hours. The window may
// cross midnight; it is read on the wall clock, so it keeps its hours when
// the clocks change.
func (q Quiet) inQuiet(at time.Time) bool {
	from, ok1 := parseHM(q.From)
	to, ok2 := parseHM(q.To)
	if !ok1 || !ok2 || from == to {
		return false
	}
	m := at.Hour()*60 + at.Minute()
	if from < to {
		return m >= from && m < to
	}
	return m >= from || m < to
}

func (t *tx) quiet() bool { return t.st.Settings.Quiet.inQuiet(t.now.In(t.e.Loc)) }

// julesShownLastHour prunes the counter and returns how many of the
// assistant's posts were shown in the last hour.
func (t *tx) julesShownLastHour() int {
	cut := t.now.Add(-time.Hour)
	kept := t.st.Rate.JulesShown[:0]
	for _, at := range t.st.Rate.JulesShown {
		if at.After(cut) {
			kept = append(kept, at)
		}
	}
	t.st.Rate.JulesShown = kept
	return len(kept)
}

// julesRefusal says why the assistant may not post a kind right now, or ""
// when it may. A hold is not a refusal: the post waits.
func (t *tx) julesRefusal(kind string) string {
	s := t.st.Settings
	switch {
	case !s.Jules.Enabled:
		return "the owner has turned the assistant's posts off"
	case !s.Jules.Kinds[kind]:
		return fmt.Sprintf("the owner has turned %s posts off", kind)
	case t.quiet():
		return fmt.Sprintf("quiet hours (%s to %s)", s.Quiet.From, s.Quiet.To)
	case s.Jules.PerHour > 0 && t.julesShownLastHour() >= s.Jules.PerHour:
		return fmt.Sprintf("the limit of %d an hour is used up", s.Jules.PerHour)
	}
	return ""
}

// release ends a hold and decides what, of everything that waited, goes on
// the board: the latest post that is still worth showing. An earlier one
// with no dwell becomes what the board returns to; the rest are dropped,
// each with a history line.
func (t *tx) release(reason string) {
	if !t.st.Hold.On {
		return
	}
	t.st.Hold = Hold{}
	t.event(EventHoldOff, nil, reason)
	t.touch(ViewBoard, ViewNext)

	pending := t.st.Pending
	t.st.Pending = nil
	sort.SliceStable(pending, func(i, j int) bool { return pending[i].QueuedAt.Before(pending[j].QueuedAt) })

	// A scheduled item with no dwell is replaced by a later one like it.
	lastOpen := -1
	for i, p := range pending {
		if p.Source == AuthorSchedule && p.ValidUntil == nil {
			lastOpen = i
		}
	}
	var valid []Pending
	for i, p := range pending {
		post := p.Post
		switch {
		case p.ValidUntil != nil && !t.now.Before(*p.ValidUntil):
			t.event(EventDropped, &post, "its time passed while the board was held")
		case p.Source == AuthorSchedule && p.ValidUntil == nil && i != lastOpen:
			t.event(EventDropped, &post, "a later scheduled message took its place")
		case isMember(p.Source) && t.quiet():
			t.event(EventDropped, &post, "quiet hours had begun")
		case p.Source == AuthorJules && t.julesRefusal(post.Kind) != "":
			t.event(EventDropped, &post, t.julesRefusal(post.Kind))
		default:
			valid = append(valid, p)
		}
	}
	if len(valid) == 0 {
		t.revertIfExpired()
		return
	}
	for _, p := range valid[:len(valid)-1] {
		post := p.Post
		if p.ValidUntil == nil || post.DwellMinutes == 0 {
			b := post
			t.st.Base = &b
			t.event(EventDropped, &post, "a later message took its place; the board returns to this one")
		} else {
			t.event(EventDropped, &post, "a later message took its place")
		}
	}
	win := valid[len(valid)-1]
	var expires *time.Time
	if win.Source == AuthorSchedule {
		expires = win.ValidUntil // what is left of its own window
	}
	t.show(win.Post, expires, "shown when the hold ended")
}

// holdBack queues a post for the end of the hold.
func (t *tx) holdBack(p Post, source string, validUntil *time.Time) {
	if len(t.st.Pending) >= MaxPending {
		old := t.st.Pending[0].Post
		t.st.Pending = t.st.Pending[1:]
		t.event(EventDropped, &old, "too many messages were waiting")
	}
	t.st.Pending = append(t.st.Pending, Pending{Post: p, Source: source, QueuedAt: t.now.UTC(), ValidUntil: validUntil})
	t.event(EventHeldBack, &p, "the board is held")
	t.touch(ViewNext, ViewBoard)
}

// Clock formats a time the way the owner reads it.
func (e *Engine) Clock(at time.Time) string { return at.In(e.Loc).Format("3:04 PM") }

// Until describes when a post ends.
func (e *Engine) Until(c *Current) string {
	if c == nil || c.ExpiresAt == nil {
		return "until replaced"
	}
	return "until " + e.Clock(*c.ExpiresAt)
}
