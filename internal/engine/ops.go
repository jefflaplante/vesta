package engine

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jefflaplante/vesta/internal/api"
)

// SendArgs are the arguments of Send and Post.
type SendArgs struct {
	Text  string
	Align string
	// DwellMinutes nil means the default: 0 for Send, 15 for Post.
	DwellMinutes *int
	After        string
	// Kind and ValidMinutes are for Post.
	Kind         string
	ValidMinutes *int
}

// ownerOnly refuses a caller that is not the owner.
func ownerOnly(c Caller, what string) error {
	if c.Owner() {
		return nil
	}
	return refuse("%s is the owner's: it needs a tap, the command line or a conversation the owner is in", what)
}

// Send shows a message in the owner's lane: it always goes through, also
// in quiet hours and over a hold. From a turn no person is in it is the
// assistant's own post, kind alert.
func (e *Engine) Send(c Caller, a SendArgs) (*Result, error) {
	if c.Member != "" {
		return e.sendAsMember(c, a)
	}
	if !c.Owner() {
		a.Kind = "alert"
		return e.Post(c, a)
	}
	return e.update(c, func(t *tx) (*Result, error) {
		dwell := 0
		if a.DwellMinutes != nil {
			dwell = *a.DwellMinutes
		}
		p, err := e.newPost(a.Text, a.Align, AuthorOwner, "", dwell, a.After)
		if err != nil {
			return nil, err
		}
		t.show(p, nil, "")
		if c.Origin == OriginTap {
			t.setDraft("", t.st.Draft.Align, "")
		}
		return &Result{Content: fmt.Sprintf("On the board %s:\n%s", e.Until(t.st.Current), e.block(p.Cells)), Data: map[string]any{"id": p.ID}}, nil
	})
}

// Post shows a message in the assistant's lane. It is refused when the
// owner's settings say so, and waits when the board is held.
func (e *Engine) Post(c Caller, a SendArgs) (*Result, error) {
	if c.Member != "" {
		return e.sendAsMember(c, a)
	}
	return e.update(c, func(t *tx) (*Result, error) {
		if !validKind(a.Kind) {
			return nil, refuse("kind must be one of %s", strings.Join(Kinds, ", "))
		}
		dwell := 15
		if a.DwellMinutes != nil {
			dwell = *a.DwellMinutes
		}
		valid := dwell
		if a.ValidMinutes != nil {
			valid = *a.ValidMinutes
		}
		if valid <= 0 || valid > MaxDwellMinutes {
			valid = 15
		}
		p, err := e.newPost(a.Text, a.Align, AuthorJules, a.Kind, dwell, a.After)
		if err != nil {
			return nil, err
		}
		// A hold is checked before the hourly limit: a post that waits is
		// counted when it is shown.
		s := t.st.Settings
		if why := t.julesRefusal(a.Kind); why != "" && !(t.st.Hold.On && s.Jules.Enabled && s.Jules.Kinds[a.Kind] && !t.quiet()) {
			t.event(EventRefused, &p, why)
			return nil, refuse("not posted: %s", why)
		}
		if t.st.Hold.On {
			until := t.now.Add(time.Duration(valid) * time.Minute)
			t.holdBack(p, AuthorJules, &until)
			return &Result{Content: fmt.Sprintf("Not shown: the board is held. It will be shown when the hold ends if that is before %s; otherwise it is dropped. Do not post it again.", e.Clock(until)),
				Data: map[string]any{"id": p.ID, "held_back": true}}, nil
		}
		t.show(p, nil, "")
		return &Result{Content: fmt.Sprintf("On the board %s:\n%s", e.Until(t.st.Current), e.block(p.Cells)), Data: map[string]any{"id": p.ID}}, nil
	})
}

func validKind(k string) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

// Clear blanks the board.
func (e *Engine) Clear(c Caller) (*Result, error) {
	if err := ownerOnly(c, "clear"); err != nil {
		return nil, err
	}
	return e.update(c, func(t *tx) (*Result, error) {
		t.st.Current, t.st.Base = nil, nil
		t.event(EventCleared, nil, "")
		t.touch(ViewBoard)
		return &Result{Content: "The board is blank."}, nil
	})
}

// HoldArgs are the arguments of SetHold.
type HoldArgs struct {
	On bool
	// Minutes is how long the hold lasts; 0 means the owner's default.
	Minutes int
	// Until is a wall-clock time "HH:MM": the hold lasts until the next
	// time the clock shows it. It wins over Minutes.
	Until string
}

// SetHold turns the hold on or off. Every hold ends by itself.
func (e *Engine) SetHold(c Caller, a HoldArgs) (*Result, error) {
	if err := ownerOnly(c, "hold"); err != nil {
		return nil, err
	}
	return e.update(c, func(t *tx) (*Result, error) {
		if !a.On {
			if !t.st.Hold.On {
				return &Result{Content: "The board was not held."}, nil
			}
			t.release("the owner ended the hold")
			return &Result{Content: "The hold is off."}, nil
		}
		var until time.Time
		switch {
		case a.Until != "":
			at, err := e.nextClock(t.now, a.Until)
			if err != nil {
				return nil, err
			}
			until = at
		default:
			minutes := a.Minutes
			if minutes == 0 {
				minutes = t.st.Settings.HoldMinutes
			}
			if minutes < 1 || minutes > MaxHoldMinutes {
				return nil, refuse("minutes must be 1 to %d", MaxHoldMinutes)
			}
			until = t.now.Add(time.Duration(minutes) * time.Minute)
		}
		since := t.now.UTC()
		if t.st.Hold.On && t.st.Hold.Since != nil {
			since = *t.st.Hold.Since
		}
		t.st.Hold = Hold{On: true, Since: &since, Until: &until}
		t.event(EventHoldOn, nil, "until "+e.Clock(until))
		t.touch(ViewBoard)
		return &Result{Content: "Held until " + e.Clock(until) + ". Nothing scheduled and nothing from the assistant replaces the board before then."}, nil
	})
}

// nextClock is the next moment the wall clock shows hm.
func (e *Engine) nextClock(now time.Time, hm string) (time.Time, error) {
	m, ok := parseHM(hm)
	if !ok {
		return time.Time{}, refuse("until must be a time like 07:00")
	}
	local := now.In(e.Loc)
	at := time.Date(local.Year(), local.Month(), local.Day(), m/60, m%60, 0, 0, e.Loc)
	if !at.After(now) {
		at = time.Date(local.Year(), local.Month(), local.Day()+1, m/60, m%60, 0, 0, e.Loc)
	}
	return at, nil
}

// ReasonShownNow is the reason on a post the owner showed by hand.
const ReasonShownNow = "shown now"

// ShowNow shows a scheduled item, a saved message or a message from the
// history right away, in the owner's lane. A scheduled item keeps its next
// run.
func (e *Engine) ShowNow(c Caller, id string) (*Result, error) {
	if err := ownerOnly(c, "show_now"); err != nil {
		return nil, err
	}
	return e.update(c, func(t *tx) (*Result, error) {
		p, err := t.find(id)
		if err != nil {
			return nil, err
		}
		t.show(p, nil, ReasonShownNow)
		return &Result{Content: fmt.Sprintf("On the board %s:\n%s", e.Until(t.st.Current), e.block(p.Cells)), Data: map[string]any{"id": p.ID}}, nil
	})
}

// find makes a post from a scheduled item, a saved message or a history
// line.
func (t *tx) find(id string) (Post, error) {
	if id == "" {
		return Post{}, refuse("id is required")
	}
	sched, err := t.schedule()
	if err != nil {
		return Post{}, err
	}
	for _, it := range sched.Items {
		if it.ID == id {
			return t.e.newPost(it.Text, it.Align, AuthorSchedule, "", it.DwellMinutes, it.After)
		}
	}
	saved, err := t.savedList()
	if err != nil {
		return Post{}, err
	}
	for _, m := range saved.Messages {
		if m.ID == id {
			return t.e.newPost(m.Text, m.Align, AuthorOwner, "", 0, "")
		}
	}
	events, err := t.e.readHistory(2000)
	if err != nil {
		return Post{}, err
	}
	for _, ev := range events {
		if ev.Post != nil && (ev.ID == id || ev.Post.ID == id) {
			return t.e.newPost(ev.Post.Text, ev.Post.Align, AuthorOwner, "", 0, "")
		}
	}
	return Post{}, refuse("no scheduled item, saved message or history line has the id %q", id)
}

// SaveMessage keeps a message to show again. With the id of a saved
// message it replaces that one, which keeps its id and its place.
func (e *Engine) SaveMessage(c Caller, text, align, id string) (*Result, error) {
	return e.update(c, func(t *tx) (*Result, error) {
		p, err := e.newPost(text, align, AuthorOwner, "", 0, "")
		if err != nil {
			return nil, err
		}
		saved, err := t.savedList()
		if err != nil {
			return nil, err
		}
		if id != "" {
			for i, m := range saved.Messages {
				if m.ID != id {
					continue
				}
				saved.Messages[i].Text, saved.Messages[i].Align = p.Text, p.Align
				t.savedDirty = true
				t.touch(ViewCompose)
				// Compose was holding this message to edit: it is done.
				if t.st.Draft.EditingID == id {
					t.setDraft("", t.st.Draft.Align, "")
				}
				return &Result{Content: fmt.Sprintf("Changed `%s`.", id), Data: map[string]any{"id": id}}, nil
			}
			return nil, refuse("no saved message has the id %q", id)
		}
		if len(saved.Messages) >= MaxSavedMessages {
			return nil, refuse("there are already %d saved messages; remove one first", MaxSavedMessages)
		}
		saved.Messages = append(saved.Messages, SavedMessage{ID: p.ID, Text: p.Text, Align: p.Align, CreatedAt: t.now.UTC()})
		t.savedDirty = true
		t.touch(ViewCompose)
		return &Result{Content: fmt.Sprintf("Saved `%s`.", p.ID), Data: map[string]any{"id": p.ID}}, nil
	})
}

// RemoveSaved deletes a saved message.
func (e *Engine) RemoveSaved(c Caller, id string) (*Result, error) {
	if err := ownerOnly(c, "saved_remove"); err != nil {
		return nil, err
	}
	return e.update(c, func(t *tx) (*Result, error) {
		saved, err := t.savedList()
		if err != nil {
			return nil, err
		}
		for i, m := range saved.Messages {
			if m.ID == id {
				saved.Messages = append(saved.Messages[:i], saved.Messages[i+1:]...)
				t.savedDirty = true
				t.touch(ViewCompose)
				return &Result{Content: fmt.Sprintf("Removed `%s`.", id)}, nil
			}
		}
		return nil, refuse("no saved message has the id %q", id)
	})
}

func (t *tx) setDraft(text, align, editing string) {
	if align != api.AlignCenter {
		align = api.AlignLeft
	}
	t.st.Draft = Draft{Text: text, Align: align, EditingID: editing, Rev: t.st.Draft.Rev + 1}
	t.touch(ViewCompose)
}

// SetDraft replaces the text in Compose. With an id it loads that scheduled
// item, saved message or history line for editing.
func (e *Engine) SetDraft(c Caller, text, align, editingID string) (*Result, error) {
	return e.update(c, func(t *tx) (*Result, error) {
		if len([]rune(text)) > MaxTextChars {
			return nil, refuse("the text is longer than %d characters", MaxTextChars)
		}
		if align != "" && align != api.AlignLeft && align != api.AlignCenter {
			return nil, refuse("align must be left or center")
		}
		if editingID != "" && text == "" {
			p, err := t.find(editingID)
			if err != nil {
				return nil, err
			}
			text = p.Text
			if align == "" {
				align = p.Align
			}
		}
		if align == "" {
			align = t.st.Draft.Align
		}
		t.setDraft(text, align, editingID)
		return &Result{Content: "The draft is in Compose."}, nil
	})
}

// SetSetting changes one of the owner's settings. The assistant can never
// change them, whatever turn it is in: the plugin offers the tool to a tap
// and the command line only.
func (e *Engine) SetSetting(c Caller, key, value string) (*Result, error) {
	return e.update(c, func(t *tx) (*Result, error) {
		s := &t.st.Settings
		value = strings.TrimSpace(value)
		onOff := func() (bool, error) {
			switch strings.ToLower(value) {
			case "true", "on", "yes", "1":
				return true, nil
			case "false", "off", "no", "0":
				return false, nil
			case "toggle":
				return false, errToggle
			}
			return false, refuse("%s takes on or off", key)
		}
		number := func(min, max int) (int, error) {
			n, err := strconv.Atoi(value)
			if err != nil || n < min || n > max {
				return 0, refuse("%s takes a whole number from %d to %d", key, min, max)
			}
			return n, nil
		}
		switch {
		case key == "jules.enabled":
			v, err := onOff()
			if err == errToggle {
				v, err = !s.Jules.Enabled, nil
				value = onOffText(v)
			}
			if err != nil {
				return nil, err
			}
			s.Jules.Enabled = v
		case strings.HasPrefix(key, "jules.kinds."):
			kind := strings.TrimPrefix(key, "jules.kinds.")
			if !validKind(kind) {
				return nil, refuse("there is no kind %q; the kinds are %s", kind, strings.Join(Kinds, ", "))
			}
			v, err := onOff()
			if err == errToggle {
				v, err = !s.Jules.Kinds[kind], nil
				value = onOffText(v)
			}
			if err != nil {
				return nil, err
			}
			s.Jules.Kinds[kind] = v
		case key == "jules.per_hour":
			n, err := number(0, 60)
			if err != nil {
				return nil, err
			}
			s.Jules.PerHour = n
		case key == "members.per_hour":
			n, err := number(0, 60)
			if err != nil {
				return nil, err
			}
			s.Members.PerHour = n
		case key == "quiet":
			if value == "" || strings.EqualFold(value, "off") {
				s.Quiet = Quiet{}
				break
			}
			from, to, ok := strings.Cut(value, "-")
			if _, ok1 := parseHM(from); !ok || !ok1 {
				return nil, refuse("quiet takes two times like 22:00-07:00, or off")
			}
			if _, ok2 := parseHM(to); !ok2 {
				return nil, refuse("quiet takes two times like 22:00-07:00, or off")
			}
			s.Quiet = Quiet{From: from, To: to}
		case key == "quiet.from" || key == "quiet.to":
			if _, ok := parseHM(value); !ok {
				return nil, refuse("%s takes a time like 22:00", key)
			}
			if key == "quiet.from" {
				s.Quiet.From = value
			} else {
				s.Quiet.To = value
			}
		case key == "hold_minutes":
			n, err := number(1, MaxHoldMinutes)
			if err != nil {
				return nil, err
			}
			s.HoldMinutes = n
		case key == "read_every_minutes":
			n, err := number(0, 1440)
			if err != nil {
				return nil, err
			}
			s.ReadEveryMinutes = n
		default:
			return nil, refuse("there is no setting %q; the settings are jules.enabled, jules.kinds.<kind>, jules.per_hour, members.per_hour, quiet, quiet.from, quiet.to, hold_minutes, read_every_minutes", key)
		}
		t.event(EventSettings, nil, key+" = "+value)
		t.touch(ViewJules, ViewBoard)
		return &Result{Content: fmt.Sprintf("%s is now %s.", key, value)}, nil
	})
}

var errToggle = fmt.Errorf("toggle")

func onOffText(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

// block draws cells as a fenced block of text.
func (e *Engine) block(cells [][]int) string {
	return "```\n" + strings.Join(api.CellsPlain(cells, e.Device), "\n") + "\n```"
}
