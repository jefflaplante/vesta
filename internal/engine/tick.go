package engine

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jefflaplante/vesta/internal/api"
)

// Tick is the board's clock, run about once a minute. In order it ends a
// hold whose time is up, reads the board back when that is due (a change
// made elsewhere becomes the current post), ends a dwell that ran out and
// fires the scheduled runs that are due. It makes at most one send, and a
// second tick at the same moment changes nothing.
//
// A failed send is returned as an error after everything else has been
// saved; the next tick tries again. A failed read is not an error: the
// board is taken to show what vesta last sent, the first failure is
// written to the history, and the read is tried again when the next one
// is due.
func (e *Engine) Tick(c Caller) (*Result, error) {
	var notes []string
	var readErr error
	res, err := e.update(c, func(t *tx) (*Result, error) {
		t.keepOnSendError = true
		t.wait = false

		// Not while a send is still owed: the board would look changed.
		owed := t.st.Board != nil && !api.EqualCells(t.desired(), t.st.Board)
		if n := t.st.Settings.ReadEveryMinutes; n > 0 && !owed &&
			(t.st.LastReadAt == nil || t.now.Sub(*t.st.LastReadAt) >= time.Duration(n)*time.Minute) {
			shown := t.changed[ViewBoard]
			readErr = t.readBack()
			switch {
			case readErr != nil:
				if t.st.ReadError == "" {
					t.event(EventReadFailed, nil, readErr.Error())
				}
				t.st.ReadError = readErr.Error()
				notes = append(notes, "could not read the board ("+readErr.Error()+")")
			case t.changed[ViewBoard] && !shown:
				notes = append(notes, "the board was changed elsewhere")
			}
			if readErr == nil {
				t.st.ReadError = ""
			}
		}

		if h := t.st.Hold; h.On && h.Until != nil && !t.now.Before(*h.Until) {
			t.release("its time was up")
			notes = append(notes, "the hold ended")
		}

		before := len(t.events)
		t.revertIfExpired()
		if len(t.events) > before {
			notes = append(notes, "a message ran out")
		}

		fired, err := t.fireDue()
		if err != nil {
			return nil, err
		}
		notes = append(notes, fired...)
		return &Result{}, nil
	})
	if res != nil {
		res.Content = "Nothing to do."
		if len(notes) > 0 {
			res.Content = strings.ToUpper(notes[0][:1]) + notes[0][1:]
			if len(notes) > 1 {
				res.Content += "; " + strings.Join(notes[1:], "; ")
			}
			res.Content += "."
		}
	}
	return res, err
}

// readBack reads the board. Cells that differ from what vesta last sent or
// read were put there by something else: they become the current post and
// what later posts return to.
func (t *tx) readBack() error {
	// A read that fails is tried again when the next one is due, not on
	// every tick.
	at := t.now.UTC()
	t.st.LastReadAt = &at
	cells, err := t.e.Board.Read()
	if err != nil {
		return err
	}
	if !api.ValidCells(cells, t.e.Device) {
		return fmt.Errorf("the board answered with a layout that is not a %s", t.e.Device)
	}
	if t.st.Board == nil && api.EqualCells(cells, t.desired()) {
		t.st.Board = cells
		return nil
	}
	if api.EqualCells(cells, t.st.Board) {
		return nil
	}
	t.st.Board = cells
	if api.EqualCells(cells, nil) {
		t.st.Current, t.st.Base = nil, nil
		t.event(EventCleared, nil, "the board was blanked elsewhere")
		t.touch(ViewBoard)
		return nil
	}
	p := Post{ID: NewID(), Text: api.CellsText(cells, t.e.Device), Align: api.AlignLeft, Cells: cells, Author: AuthorElsewhere, After: AfterPrevious}
	t.show(p, nil, "put on the board elsewhere")
	return nil
}

// fireDue handles every scheduled run whose time has come and that has not
// been handled yet, oldest first.
func (t *tx) fireDue() ([]string, error) {
	sched, err := t.schedule()
	if err != nil {
		return nil, err
	}
	type run struct {
		idx int
		at  time.Time
		day string
	}
	var due []run
	local := t.now.In(t.e.Loc)
	for i, it := range sched.Items {
		if !it.Enabled {
			continue
		}
		if _, ok := parseHM(it.At); !ok {
			continue
		}
		// Yesterday's run counts too: a run at 23:58 may be met at 00:03.
		for d := -1; d <= 0; d++ {
			day := local.AddDate(0, 0, d)
			key := day.Format("2006-01-02")
			if !it.runsOn(day) || it.LastRun >= key {
				continue
			}
			at := t.e.runAt(it, day)
			if at.After(t.now) || at.Before(it.Since) {
				continue
			}
			due = append(due, run{idx: i, at: at, day: key})
		}
	}
	if len(due) == 0 {
		return nil, nil
	}
	sort.SliceStable(due, func(i, j int) bool { return due[i].at.Before(due[j].at) })

	var notes []string
	remove := map[string]bool{}
	for _, r := range due {
		it := &sched.Items[r.idx]
		if it.LastRun >= r.day {
			continue
		}
		it.LastRun = r.day
		if it.Repeat == RepeatOnce {
			remove[it.ID] = true
		}
		p, err := t.e.newPost(it.Text, it.Align, AuthorSchedule, "", it.DwellMinutes, it.After)
		if err != nil {
			t.event(EventSkipped, &Post{ID: it.ID, Text: it.Text, Align: it.Align, Author: AuthorSchedule}, err.Error())
			continue
		}
		p.ID = it.ID
		quiet := t.st.Settings.Quiet
		switch {
		case it.SkipNext:
			it.SkipNext = false
			t.event(EventSkipped, &p, "the owner skipped this run")
		case t.now.Sub(r.at) >= lateLimit:
			t.event(EventSkipped, &p, fmt.Sprintf("missed: nothing was running at %s", t.e.Clock(r.at)))
		case quiet.inQuiet(t.now.In(t.e.Loc)):
			t.event(EventSkipped, &p, fmt.Sprintf("quiet hours (%s to %s)", quiet.From, quiet.To))
		case t.st.Hold.On && it.IfHeld == IfHeldSkip:
			t.event(EventSkipped, &p, "the board was held")
		case t.st.Hold.On:
			var until *time.Time
			if it.DwellMinutes > 0 {
				end := r.at.Add(time.Duration(it.DwellMinutes) * time.Minute)
				until = &end
			}
			t.holdBack(p, AuthorSchedule, until)
			notes = append(notes, "a scheduled message is waiting for the hold to end")
		default:
			t.show(p, nil, "")
			notes = append(notes, "a scheduled message went up")
		}
	}
	if len(remove) > 0 {
		kept := sched.Items[:0]
		for _, it := range sched.Items {
			if !remove[it.ID] {
				kept = append(kept, it)
			}
		}
		sched.Items = kept
	}
	t.schedDirty = true
	t.touch(ViewNext, ViewBoard)
	return notes, nil
}
