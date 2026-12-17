package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/jefflaplante/vesta/internal/api"
)

// Snapshot is everything a view or `show` reads, taken under the lock.
type Snapshot struct {
	Now      time.Time
	State    *State
	Schedule []Item
	Saved    []SavedMessage
	// Upcoming is the next run of each enabled item, soonest first.
	Upcoming []Upcoming
	// History is newest first.
	History []Event
	// Cells is what the board should show now.
	Cells [][]int
}

// Snapshot reads the state. historyLimit 0 reads no history.
func (e *Engine) Snapshot(historyLimit int) (*Snapshot, error) {
	var snap *Snapshot
	err := e.view(func(t *tx) error {
		sched, err := t.schedule()
		if err != nil {
			return err
		}
		saved, err := t.savedList()
		if err != nil {
			return err
		}
		snap = &Snapshot{Now: t.now, State: t.st, Schedule: sched.Items, Saved: saved.Messages,
			Upcoming: e.upcoming(t.now, sched.Items), Cells: t.desired()}
		if historyLimit > 0 {
			snap.History, err = e.readHistory(historyLimit)
		}
		return err
	})
	return snap, err
}

// AuthorName is how an author is named to the owner.
func AuthorName(author string) string {
	switch author {
	case AuthorOwner:
		return "You"
	case AuthorJules:
		return "Jules"
	case AuthorSchedule:
		return "Schedule"
	case AuthorElsewhere:
		return "Elsewhere"
	}
	return author
}

// Show describes the board: the current post, who put it there, until
// when, the hold and the next three scheduled runs.
func (e *Engine) Show() (*Result, error) {
	snap, err := e.Snapshot(0)
	if err != nil {
		return nil, err
	}
	st := snap.State
	var sb strings.Builder
	data := map[string]any{"hold": st.Hold.On, "cells": snap.Cells}
	if st.Current == nil {
		sb.WriteString("The board is blank.\n")
	} else {
		p := st.Current.Post
		who := AuthorName(p.Author)
		if p.Kind != "" {
			who += " (" + p.Kind + ")"
		}
		fmt.Fprintf(&sb, "On the board since %s, %s, by %s (`%s`):\n%s\n", e.Clock(st.Current.ShownAt), e.Until(st.Current), who, p.ID, e.block(p.Cells))
		data["id"], data["author"], data["text"] = p.ID, p.Author, p.Text
	}
	if st.Hold.On && st.Hold.Until != nil {
		fmt.Fprintf(&sb, "Held until %s.\n", e.Clock(*st.Hold.Until))
	}
	if n := len(st.Pending); n > 0 {
		fmt.Fprintf(&sb, "%d waiting for the hold to end.\n", n)
	}
	if len(snap.Upcoming) > 0 {
		sb.WriteString("Next:\n")
		for i, u := range snap.Upcoming {
			if i == 3 {
				break
			}
			note := ""
			if u.Item.SkipNext {
				note = " (skipped)"
			}
			fmt.Fprintf(&sb, "- %s `%s` %s%s\n", e.When(snap.Now, u.At), u.Item.ID, api.CellsLine(api.LayOut(u.Item.Text, e.Device, u.Item.Align).Cells, e.Device), note)
		}
	}
	return &Result{Content: strings.TrimRight(sb.String(), "\n"), Data: data}, nil
}

// When formats a time for a list: the clock for today, the weekday too for
// another day.
func (e *Engine) When(now, at time.Time) string {
	a, n := at.In(e.Loc), now.In(e.Loc)
	if a.YearDay() == n.YearDay() && a.Year() == n.Year() {
		return a.Format("3:04 PM")
	}
	return a.Format("Mon 3:04 PM")
}

// Preview lays text out without sending anything.
func (e *Engine) Preview(text, align string) (*Result, error) {
	if align == "" {
		align = api.AlignLeft
	}
	if align != api.AlignLeft && align != api.AlignCenter {
		return nil, refuse("align must be left or center")
	}
	l := api.LayOut(text, e.Device, align)
	rows, cols := api.Dimensions(e.Device)
	verdict := "It fits."
	if !l.Fits {
		verdict = fmt.Sprintf("It does NOT fit: it wraps to %d lines and the board has %d lines of %d. The lines below are all that would show.", l.Lines, rows, cols)
	}
	return &Result{
		Content: fmt.Sprintf("%s %d of %d flaps.\n%s", verdict, l.Used, l.Capacity, e.block(l.Cells)),
		Data:    map[string]any{"rows": api.CellsPlain(l.Cells, e.Device), "cells": l.Cells, "used": l.Used, "capacity": l.Capacity, "fits": l.Fits},
	}, nil
}

// ListSchedule lists the scheduled messages by their next run.
func (e *Engine) ListSchedule() (*Result, error) {
	snap, err := e.Snapshot(0)
	if err != nil {
		return nil, err
	}
	if len(snap.Schedule) == 0 {
		return &Result{Content: "Nothing is scheduled.", Data: map[string]any{"items": []Item{}}}, nil
	}
	next := map[string]time.Time{}
	for _, u := range snap.Upcoming {
		next[u.Item.ID] = u.At
	}
	var sb strings.Builder
	for _, it := range snap.Schedule {
		state := ""
		switch {
		case !it.Enabled:
			state = ", off"
		case it.SkipNext:
			state = ", skips its next run"
		}
		fmt.Fprintf(&sb, "- `%s` %s%s: %s\n", it.ID, e.describeItem(it), state, api.CellsLine(api.LayOut(it.Text, e.Device, it.Align).Cells, e.Device))
	}
	return &Result{Content: strings.TrimRight(sb.String(), "\n"), Data: map[string]any{"items": snap.Schedule}}, nil
}

// ListSaved lists the saved messages.
func (e *Engine) ListSaved() (*Result, error) {
	snap, err := e.Snapshot(0)
	if err != nil {
		return nil, err
	}
	if len(snap.Saved) == 0 {
		return &Result{Content: "No saved messages.", Data: map[string]any{"messages": []SavedMessage{}}}, nil
	}
	var sb strings.Builder
	for _, m := range snap.Saved {
		fmt.Fprintf(&sb, "- `%s` %s\n", m.ID, api.CellsLine(api.LayOut(m.Text, e.Device, m.Align).Cells, e.Device))
	}
	return &Result{Content: strings.TrimRight(sb.String(), "\n"), Data: map[string]any{"messages": snap.Saved}}, nil
}

// History lists what happened on the board, newest first, refusals
// included.
func (e *Engine) History(limit int) (*Result, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	snap, err := e.Snapshot(limit)
	if err != nil {
		return nil, err
	}
	if len(snap.History) == 0 {
		return &Result{Content: "No history yet.", Data: map[string]any{"events": []Event{}}}, nil
	}
	var sb strings.Builder
	for _, ev := range snap.History {
		fmt.Fprintf(&sb, "- %s %s\n", e.When(snap.Now, ev.At), e.EventLine(ev))
	}
	return &Result{Content: strings.TrimRight(sb.String(), "\n"), Data: map[string]any{"events": snap.History}}, nil
}

// EventLine says one history line in words.
func (e *Engine) EventLine(ev Event) string {
	text, who := "", ""
	if ev.Post != nil {
		text = api.CellsLine(api.LayOut(ev.Post.Text, e.Device, ev.Post.Align).Cells, e.Device)
		who = AuthorName(ev.Post.Author)
		if ev.Post.Kind != "" {
			who += " " + ev.Post.Kind
		}
	}
	reason := ""
	switch ev.Reason {
	case "":
	case ReasonShownNow:
		// The reason names how the post went up, not that it is up now:
		// a history line says what happened then.
		reason = ", by hand"
	default:
		reason = ": " + ev.Reason
	}
	id := ""
	if ev.Post != nil && ev.Post.ID != "" {
		id = " `" + ev.Post.ID + "`"
	}
	switch ev.Event {
	case EventShown:
		return fmt.Sprintf("%s showed%s “%s”%s", who, id, text, reason)
	case EventRefused:
		return fmt.Sprintf("%s refused “%s”%s", who, text, reason)
	case EventHeldBack:
		return fmt.Sprintf("%s held back%s “%s”%s", who, id, text, reason)
	case EventDropped:
		return fmt.Sprintf("%s dropped “%s”%s", who, text, reason)
	case EventSkipped:
		return fmt.Sprintf("%s skipped “%s”%s", who, text, reason)
	case EventReverted:
		return fmt.Sprintf("“%s” ended%s", text, reason)
	case EventCleared:
		return "Cleared" + reason
	case EventReadFailed:
		return "Could not read the board" + reason
	case EventHoldOn:
		return "Hold on" + reason
	case EventHoldOff:
		return "Hold off" + reason
	case EventSettings:
		return "Setting" + reason
	}
	return ev.Event + reason
}
