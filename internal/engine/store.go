package engine

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// File names in the state directory.
const (
	StateFile    = "state.json"
	ScheduleFile = "schedule.json"
	SavedFile    = "saved.json"
	HistoryFile  = "history.jsonl"
	lockFile     = ".lock"
)

// History rotation: history.jsonl is renamed to .1 (and .1 to .2, .2 to .3)
// before a write would take it past historyMaxBytes.
const (
	historyMaxBytes    = 5 << 20
	historyGenerations = 3
)

// NewID returns 8 hex characters.
func NewID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

// readJSON reads a file into v. A missing file leaves v as it is and
// reports false.
func readJSON(path string, v any) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return true, nil
}

// writeJSON replaces a file through a temporary file of its own and a
// rename, so a reader never sees half of it.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(append(data, '\n'))
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp, 0o600)
	}
	if werr == nil {
		werr = os.Rename(tmp, path)
	}
	if werr != nil {
		os.Remove(tmp)
	}
	return werr
}

func (e *Engine) path(name string) string { return filepath.Join(e.Dir, name) }

func (e *Engine) loadState() (*State, error) {
	st := &State{}
	found, err := readJSON(e.path(StateFile), st)
	if err != nil {
		return nil, err
	}
	if !found {
		st.Settings = DefaultSettings()
	}
	st.Version = 1
	st.Device = e.Device
	if st.Settings.Jules.Kinds == nil {
		st.Settings.Jules.Kinds = map[string]bool{}
	}
	if st.Settings.Members == nil {
		st.Settings.Members = &MemberSettings{PerHour: DefaultMemberPerHour}
	}
	if st.Settings.HoldMinutes <= 0 || st.Settings.HoldMinutes > MaxHoldMinutes {
		st.Settings.HoldMinutes = DefaultHoldMinutes
	}
	if st.Draft.Align == "" {
		st.Draft.Align = "left"
	}
	return st, nil
}

func (e *Engine) loadSchedule() (*Schedule, error) {
	s := &Schedule{}
	_, err := readJSON(e.path(ScheduleFile), s)
	return s, err
}

func (e *Engine) loadSaved() (*Saved, error) {
	s := &Saved{}
	_, err := readJSON(e.path(SavedFile), s)
	return s, err
}

// appendHistory adds lines to history.jsonl, rotating it first when it is
// full.
func (e *Engine) appendHistory(events []Event) error {
	if len(events) == 0 {
		return nil
	}
	var buf []byte
	for _, ev := range events {
		if ev.Post != nil {
			p := *ev.Post
			p.Cells = nil
			ev.Post = &p
		}
		line, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		buf = append(append(buf, line...), '\n')
	}
	path := e.path(HistoryFile)
	if info, err := os.Stat(path); err == nil && info.Size()+int64(len(buf)) > e.historyMax() {
		for g := historyGenerations; g >= 1; g-- {
			from := path
			if g > 1 {
				from = fmt.Sprintf("%s.%d", path, g-1)
			}
			if err := os.Rename(from, fmt.Sprintf("%s.%d", path, g)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(buf)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

func (e *Engine) historyMax() int64 {
	if e.HistoryMaxBytes > 0 {
		return e.HistoryMaxBytes
	}
	return historyMaxBytes
}

// readHistory returns up to limit events, newest first, reading older
// generations when the current file is short.
func (e *Engine) readHistory(limit int) ([]Event, error) {
	var out []Event
	for g := 0; g <= historyGenerations && len(out) < limit; g++ {
		path := e.path(HistoryFile)
		if g > 0 {
			path = fmt.Sprintf("%s.%d", path, g)
		}
		events, err := readEventFile(path)
		if err != nil {
			return nil, err
		}
		for i := len(events) - 1; i >= 0 && len(out) < limit; i-- {
			out = append(out, events[i])
		}
	}
	return out, nil
}

func readEventFile(path string) ([]Event, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var events []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var ev Event
		// A line cut short by a crash is skipped, not fatal.
		if json.Unmarshal(sc.Bytes(), &ev) == nil && ev.Event != "" {
			events = append(events, ev)
		}
	}
	return events, sc.Err()
}
