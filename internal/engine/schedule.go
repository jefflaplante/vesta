package engine

import (
	"fmt"
	"sort"
	"time"
)

// ItemArgs are the fields of a scheduled item a caller may give. A nil
// field is left as it is (edit) or gets its default (add).
type ItemArgs struct {
	Text         *string
	Align        *string
	DwellMinutes *int
	After        *string
	At           *string
	Repeat       *string
	Date         *string
	IfHeld       *string
	Enabled      *bool
}

// The schedule is the owner's: an item fires with the owner's priority, so
// a turn no person is in may not add or change one.
func (t *tx) applyItem(it *Item, a ItemArgs, isNew bool) error {
	timeChanged := isNew
	if a.Text != nil {
		it.Text = *a.Text
	}
	if a.Align != nil {
		it.Align = *a.Align
	}
	if a.DwellMinutes != nil {
		it.DwellMinutes = *a.DwellMinutes
	}
	if a.After != nil {
		it.After = *a.After
	}
	if a.At != nil && *a.At != it.At {
		it.At, timeChanged = *a.At, true
	}
	if a.Repeat != nil && *a.Repeat != it.Repeat {
		it.Repeat, timeChanged = *a.Repeat, true
	}
	if a.Date != nil && *a.Date != it.Date {
		it.Date, timeChanged = *a.Date, true
	}
	if a.IfHeld != nil {
		it.IfHeld = *a.IfHeld
	}
	if a.Enabled != nil {
		if *a.Enabled && !it.Enabled {
			timeChanged = true
		}
		it.Enabled = *a.Enabled
	}

	p, err := t.e.newPost(it.Text, it.Align, AuthorSchedule, "", it.DwellMinutes, it.After)
	if err != nil {
		return err
	}
	it.Text, it.Align, it.After = p.Text, p.Align, p.After
	m, ok := parseHM(it.At)
	if !ok {
		return refuse("at must be a time like 07:30 (24-hour)")
	}
	switch it.Repeat {
	case "":
		it.Repeat = RepeatOnce
	case RepeatOnce, RepeatDaily, RepeatWeekdays, RepeatWeekends:
	default:
		return refuse("repeat must be once, daily, weekdays or weekends")
	}
	switch it.IfHeld {
	case "":
		it.IfHeld = IfHeldWait
	case IfHeldWait, IfHeldSkip:
	default:
		return refuse("if_held must be wait or skip")
	}
	local := t.now.In(t.e.Loc)
	if it.Repeat == RepeatOnce {
		if it.Date == "" {
			// The next time the clock shows it: today, or tomorrow.
			day := local
			if at := time.Date(local.Year(), local.Month(), local.Day(), m/60, m%60, 0, 0, t.e.Loc); !at.After(t.now) {
				day = local.AddDate(0, 0, 1)
			}
			it.Date = day.Format("2006-01-02")
		}
		d, err := time.ParseInLocation("2006-01-02", it.Date, t.e.Loc)
		if err != nil {
			return refuse("date must be a day like 2026-01-31")
		}
		if timeChanged && !time.Date(d.Year(), d.Month(), d.Day(), m/60, m%60, 0, 0, t.e.Loc).After(t.now) {
			return refuse("%s at %s has already passed", it.Date, it.At)
		}
	} else {
		it.Date = ""
	}
	if timeChanged {
		it.Since = t.now.UTC()
		it.LastRun = ""
	}
	return nil
}

// AddItem schedules a message.
func (e *Engine) AddItem(c Caller, a ItemArgs) (*Result, error) {
	if err := ownerOnly(c, "the schedule"); err != nil {
		return nil, err
	}
	return e.update(c, func(t *tx) (*Result, error) {
		sched, err := t.schedule()
		if err != nil {
			return nil, err
		}
		if len(sched.Items) >= MaxScheduleItems {
			return nil, refuse("there are already %d scheduled messages; remove one first", MaxScheduleItems)
		}
		if a.Text == nil || a.At == nil {
			return nil, refuse("text and at are required")
		}
		it := Item{ID: NewID(), Enabled: true}
		if err := t.applyItem(&it, a, true); err != nil {
			return nil, err
		}
		sched.Items = append(sched.Items, it)
		t.schedDirty = true
		t.touch(ViewNext, ViewBoard)
		return &Result{Content: fmt.Sprintf("Scheduled `%s`: %s.", it.ID, e.describeItem(it)), Data: map[string]any{"id": it.ID}}, nil
	})
}

func (t *tx) item(id string) (*Schedule, int, error) {
	sched, err := t.schedule()
	if err != nil {
		return nil, 0, err
	}
	for i := range sched.Items {
		if sched.Items[i].ID == id {
			return sched, i, nil
		}
	}
	return nil, 0, refuse("no scheduled message has the id %q", id)
}

// EditItem changes a scheduled message.
func (e *Engine) EditItem(c Caller, id string, a ItemArgs) (*Result, error) {
	if err := ownerOnly(c, "the schedule"); err != nil {
		return nil, err
	}
	return e.update(c, func(t *tx) (*Result, error) {
		sched, i, err := t.item(id)
		if err != nil {
			return nil, err
		}
		it := sched.Items[i]
		if err := t.applyItem(&it, a, false); err != nil {
			return nil, err
		}
		sched.Items[i] = it
		t.schedDirty = true
		t.touch(ViewNext, ViewBoard)
		// Compose was holding this message to edit, and its new text is
		// now saved: Compose is done with it.
		if a.Text != nil && t.st.Draft.EditingID == id {
			t.setDraft("", t.st.Draft.Align, "")
		}
		return &Result{Content: fmt.Sprintf("Changed `%s`: %s.", it.ID, e.describeItem(it))}, nil
	})
}

// RemoveItem deletes a scheduled message.
func (e *Engine) RemoveItem(c Caller, id string) (*Result, error) {
	if err := ownerOnly(c, "the schedule"); err != nil {
		return nil, err
	}
	return e.update(c, func(t *tx) (*Result, error) {
		sched, i, err := t.item(id)
		if err != nil {
			return nil, err
		}
		sched.Items = append(sched.Items[:i], sched.Items[i+1:]...)
		t.schedDirty = true
		t.touch(ViewNext, ViewBoard)
		return &Result{Content: fmt.Sprintf("Removed `%s`.", id)}, nil
	})
}

// SkipItem skips the next run of a scheduled message, or takes the skip
// back.
func (e *Engine) SkipItem(c Caller, id string, skip bool) (*Result, error) {
	if err := ownerOnly(c, "the schedule"); err != nil {
		return nil, err
	}
	return e.update(c, func(t *tx) (*Result, error) {
		sched, i, err := t.item(id)
		if err != nil {
			return nil, err
		}
		sched.Items[i].SkipNext = skip
		t.schedDirty = true
		t.touch(ViewNext, ViewBoard)
		if !skip {
			return &Result{Content: fmt.Sprintf("`%s` will run as usual.", id)}, nil
		}
		return &Result{Content: fmt.Sprintf("`%s` skips its next run only.", id)}, nil
	})
}

// runsOn reports whether an item has a run on a local day.
func (it Item) runsOn(day time.Time) bool {
	switch it.Repeat {
	case RepeatOnce:
		return it.Date == day.Format("2006-01-02")
	case RepeatDaily:
		return true
	case RepeatWeekdays:
		return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday
	case RepeatWeekends:
		return day.Weekday() == time.Saturday || day.Weekday() == time.Sunday
	}
	return false
}

// runAt is the moment of an item's run on a local day. A time the clocks
// skip (spring forward) runs when the clock would have shown it, an hour
// later; a time they repeat (fall back) is one of its two moments. Either
// way a day has one run.
func (e *Engine) runAt(it Item, day time.Time) time.Time {
	m, _ := parseHM(it.At)
	at := time.Date(day.Year(), day.Month(), day.Day(), m/60, m%60, 0, 0, e.Loc)
	if wall := at.Hour()*60 + at.Minute(); wall != m {
		at = at.Add(time.Duration(m-wall) * time.Minute)
	}
	return at
}

// Upcoming is the next run of a scheduled item.
type Upcoming struct {
	Item Item
	At   time.Time
}

// upcoming lists the next run of every enabled item, soonest first.
func (e *Engine) upcoming(now time.Time, items []Item) []Upcoming {
	var out []Upcoming
	local := now.In(e.Loc)
	for _, it := range items {
		if !it.Enabled {
			continue
		}
		if _, ok := parseHM(it.At); !ok {
			continue
		}
		for d := 0; d <= 8; d++ {
			day := local.AddDate(0, 0, d)
			if !it.runsOn(day) {
				continue
			}
			if at := e.runAt(it, day); at.After(now) {
				out = append(out, Upcoming{Item: it, At: at})
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// lateLimit is how late a tick may still fire a run it missed.
const lateLimit = 10 * time.Minute

func (e *Engine) describeItem(it Item) string {
	s := it.At + " " + it.Repeat
	if it.Repeat == RepeatOnce {
		s = it.At + " on " + it.Date
	}
	if it.DwellMinutes > 0 {
		s += fmt.Sprintf(", shows %s", minutesText(it.DwellMinutes))
	} else {
		s += ", until replaced"
	}
	return s
}

func minutesText(m int) string {
	switch {
	case m == 60:
		return "1 hour"
	case m > 60 && m%60 == 0:
		return fmt.Sprintf("%d hours", m/60)
	}
	return fmt.Sprintf("%d min", m)
}
