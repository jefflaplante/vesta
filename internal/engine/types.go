// Package engine is the board's memory and its rules: what is showing, what
// it returns to, who may replace it and when. Every command, plugin tool
// and tick goes through it, so the priority rules live in one place.
//
// State is a few JSON files in one directory. Every read-change-write holds
// a lock on the directory and files are replaced by rename, so the CLI, the
// gateway's plugin calls and its timer can run side by side.
package engine

import (
	"time"
)

// Who wrote a post. A household member's is their principal, "m_alice".
const (
	AuthorOwner     = "owner"
	AuthorJules     = "jules"
	AuthorSchedule  = "schedule"
	AuthorElsewhere = "elsewhere"
)

// What the board does when a post with a dwell runs out.
const (
	AfterPrevious = "previous"
	AfterBlank    = "blank"
)

// The kinds of post the assistant may make unasked. Each has a switch in
// the settings.
var Kinds = []string{"brief", "meeting", "nudge", "alert", "idle"}

// Post is one message for the board.
type Post struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// Align is "left" or "center".
	Align string `json:"align"`
	// Cells is the laid-out text. History lines leave it out.
	Cells  [][]int `json:"cells,omitempty"`
	Author string  `json:"author"`
	Kind   string  `json:"kind,omitempty"`
	// DwellMinutes is how long the post stays; 0 means until replaced.
	DwellMinutes int    `json:"dwell_minutes"`
	After        string `json:"after,omitempty"`
}

// Current is the post the board shows.
type Current struct {
	Post      Post       `json:"post"`
	ShownAt   time.Time  `json:"shown_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// Hold keeps the board as it is: nothing scheduled and nothing from the
// assistant replaces it until Until.
type Hold struct {
	On    bool       `json:"on"`
	Since *time.Time `json:"since,omitempty"`
	Until *time.Time `json:"until,omitempty"`
}

// Draft is the text in Compose. Rev changes whenever the binary replaces
// it, which tells a client to drop its own copy.
type Draft struct {
	Text      string `json:"text"`
	Align     string `json:"align"`
	EditingID string `json:"editing_id,omitempty"`
	Rev       int    `json:"rev"`
}

// JulesSettings are the owner's limits on the assistant's unasked posts.
type JulesSettings struct {
	Enabled bool            `json:"enabled"`
	Kinds   map[string]bool `json:"kinds"`
	// PerHour is the most posts shown in any hour; 0 is no limit.
	PerHour int `json:"per_hour"`
}

// Quiet is a daily window, local time, in which nothing but the owner
// changes the board. Empty means no quiet hours.
type Quiet struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Settings are the owner's.
type Settings struct {
	Jules JulesSettings `json:"jules"`
	Quiet Quiet         `json:"quiet"`
	// Members is nil in a state from before household members could post.
	Members *MemberSettings `json:"members,omitempty"`
	// HoldMinutes is how long a hold lasts when none is asked for.
	HoldMinutes int `json:"hold_minutes"`
	// ReadEveryMinutes is how often a tick reads the board back; 0 never.
	ReadEveryMinutes int `json:"read_every_minutes"`
}

// Limits on a hold.
const (
	DefaultHoldMinutes = 240
	MaxHoldMinutes     = 1440
)

// DefaultSettings is what a new state directory starts with.
func DefaultSettings() Settings {
	return Settings{
		Jules: JulesSettings{
			Enabled: true,
			Kinds:   map[string]bool{"brief": true, "meeting": true, "nudge": false, "alert": true, "idle": false},
			PerHour: 2,
		},
		Quiet:            Quiet{From: "22:00", To: "07:00"},
		Members:          &MemberSettings{PerHour: DefaultMemberPerHour},
		HoldMinutes:      DefaultHoldMinutes,
		ReadEveryMinutes: 5,
	}
}

// Pending is a post that could not be shown because the board was held.
type Pending struct {
	Post Post `json:"post"`
	// Source is AuthorJules, AuthorSchedule or a member.
	Source   string    `json:"source"`
	QueuedAt time.Time `json:"queued_at"`
	// ValidUntil is when the post stops being worth showing. Nil (a
	// scheduled item with no dwell) is valid until a later item replaces it.
	ValidUntil *time.Time `json:"valid_until,omitempty"`
}

// State is state.json.
type State struct {
	Version  int        `json:"version"`
	Device   string     `json:"device"`
	Current  *Current   `json:"current,omitempty"`
	Base     *Post      `json:"base,omitempty"`
	Hold     Hold       `json:"hold"`
	Draft    Draft      `json:"draft"`
	Settings Settings   `json:"settings"`
	Pending  []Pending  `json:"pending,omitempty"`
	Rate     RateCounts `json:"rate"`
	// Board is what the board showed when vesta last sent to it or read it.
	Board      [][]int    `json:"board,omitempty"`
	LastSendAt *time.Time `json:"last_send_at,omitempty"`
	// LastReadAt is when vesta last tried to read the board.
	LastReadAt *time.Time `json:"last_read_at,omitempty"`
	// ReadError is why the last read failed. Empty after a read that
	// worked.
	ReadError string `json:"read_error,omitempty"`
}

// RateCounts holds when the assistant's posts were shown, for the hourly
// cap.
type RateCounts struct {
	JulesShown []time.Time `json:"jules_shown,omitempty"`
	// Members is when each household member's messages were taken.
	Members map[string][]time.Time `json:"members,omitempty"`
}

// Repeats of a scheduled item.
const (
	RepeatOnce     = "once"
	RepeatDaily    = "daily"
	RepeatWeekdays = "weekdays"
	RepeatWeekends = "weekends"
)

// What a scheduled item does when its time comes while the board is held.
const (
	IfHeldWait = "wait"
	IfHeldSkip = "skip"
)

// Item is one scheduled message.
type Item struct {
	ID           string `json:"id"`
	Text         string `json:"text"`
	Align        string `json:"align"`
	DwellMinutes int    `json:"dwell_minutes"`
	After        string `json:"after,omitempty"`
	// At is HH:MM, 24-hour, in the configured zone.
	At     string `json:"at"`
	Repeat string `json:"repeat"`
	// Date is YYYY-MM-DD, for RepeatOnce.
	Date     string `json:"date,omitempty"`
	IfHeld   string `json:"if_held"`
	SkipNext bool   `json:"skip_next,omitempty"`
	Enabled  bool   `json:"enabled"`
	// Since is when the item was made or its time last changed: runs
	// before it never fire.
	Since time.Time `json:"since"`
	// LastRun is the date (YYYY-MM-DD) of the last run that was handled:
	// shown, skipped, held back or missed.
	LastRun string `json:"last_run,omitempty"`
}

// Schedule is schedule.json.
type Schedule struct {
	Items []Item `json:"items"`
}

// SavedMessage is a message kept to show again.
type SavedMessage struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	Align     string    `json:"align"`
	CreatedAt time.Time `json:"created_at"`
}

// Saved is saved.json.
type Saved struct {
	Messages []SavedMessage `json:"messages"`
}

// History events.
const (
	EventShown    = "shown"     // a post went on the board
	EventRefused  = "refused"   // a post from the assistant was refused
	EventHeldBack = "held_back" // a post is waiting for a hold to end
	EventDropped  = "dropped"   // a waiting post was not shown after all
	EventSkipped  = "skipped"   // a scheduled run did not happen
	EventReverted = "reverted"  // a dwell ran out
	EventCleared  = "cleared"
	EventHoldOn   = "hold_on"
	EventHoldOff  = "hold_off"
	EventSettings = "settings"
	// EventReadFailed is written once when reading the board starts to
	// fail, not for every failed read after it.
	EventReadFailed = "read_failed"
)

// Event is one line of history.jsonl.
type Event struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"`
	Event string    `json:"event"`
	Post  *Post     `json:"post,omitempty"`
	// Reason says why, in words fit to show the owner.
	Reason string `json:"reason,omitempty"`
	Origin string `json:"origin,omitempty"`
}

// Limits on what the files hold.
const (
	MaxScheduleItems = 50
	MaxSavedMessages = 50
	MaxPending       = 10
	MaxDwellMinutes  = 1440
	MaxTextChars     = 500
)
