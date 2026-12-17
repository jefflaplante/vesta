package plugin

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/jefflaplante/vesta/internal/api"
	"github.com/jefflaplante/vesta/internal/engine"
)

type rig struct {
	t     *testing.T
	p     *Plugin
	board *api.FakeBoard
	now   time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	r := &rig{t: t, now: time.Date(2026, 1, 14, 10, 0, 0, 0, loc)}
	r.board = &api.FakeBoard{Path: filepath.Join(dir, api.FakeBoardFile), Device: "note"}
	e := &engine.Engine{Dir: dir, Device: "note", Loc: loc, Board: r.board,
		Now:   func() time.Time { return r.now },
		Sleep: func(d time.Duration) { r.now = r.now.Add(d) }}
	r.p = &Plugin{Engine: e, Version: "test"}
	return r
}

var (
	tap     = CallContext{Origin: "tap", Principal: "owner"}
	live    = CallContext{Origin: "agent", Principal: "owner", Interactive: true}
	unasked = CallContext{Origin: "agent", Principal: "owner"}
	timer   = CallContext{Origin: "timer", Principal: "system"}
)

func (r *rig) call(ctx CallContext, tool, args string) *CallResult {
	r.t.Helper()
	res, err := r.p.Call(tool, json.RawMessage(args), ctx)
	if err != nil {
		r.t.Fatalf("%s: protocol failure: %v", tool, err)
	}
	return res
}

func (r *rig) ok(ctx CallContext, tool, args string) *CallResult {
	r.t.Helper()
	res := r.call(ctx, tool, args)
	if !res.OK {
		r.t.Fatalf("%s %s: refused: %s", tool, args, res.Error)
	}
	return res
}

func (r *rig) refused(ctx CallContext, tool, args, want string) *CallResult {
	r.t.Helper()
	res := r.call(ctx, tool, args)
	if res.OK {
		r.t.Fatalf("%s %s: went through: %s", tool, args, res.Content)
	}
	if !strings.Contains(res.Error, want) {
		r.t.Fatalf("%s %s: error %q, want it to say %q", tool, args, res.Error, want)
	}
	return res
}

func (r *rig) shows() string {
	r.t.Helper()
	cells, err := r.board.Read()
	if err != nil {
		r.t.Fatal(err)
	}
	return strings.TrimSpace(api.CellsLine(cells, "note"))
}

// The limits are Conduit's (internal/plugins/protocol.go): a manifest that
// breaks one is not loaded.
func TestManifest(t *testing.T) {
	m := newRig(t).p.Manifest()
	word := regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	if m.Protocol != 1 || !word.MatchString(m.Name) || m.Version == "" || m.Description == "" {
		t.Fatalf("header: %+v", m)
	}
	if n := len([]rune(m.Guide)); n == 0 || n > 4000 {
		t.Errorf("guide is %d characters, Conduit takes at most 4000", n)
	}
	for _, c := range m.Guide {
		if unicode.IsControl(c) && c != '\n' {
			t.Errorf("guide has control character %q", c)
		}
	}
	for _, must := range []string{"45", "15", "preview", "post", "send", "refusal is final", "Never read"} {
		if !strings.Contains(m.Guide, must) {
			t.Errorf("guide does not mention %q", must)
		}
	}
	views := map[string]bool{}
	for _, v := range m.Views {
		if !word.MatchString(v.Name) || v.Title == "" || v.Description == "" || views[v.Name] {
			t.Errorf("view %+v", v)
		}
		views[v.Name] = true
	}
	for _, name := range []string{"board", "compose", "next", "jules", "history"} {
		if !views[name] {
			t.Errorf("no view %q", name)
		}
	}
	want := "show preview send post clear hold show_now schedule_add schedule_edit schedule_remove schedule_skip schedule_list saved_add saved_remove saved_list history draft_set settings_set paths tick"
	var names []string
	for _, tool := range m.Tools {
		names = append(names, tool.Name)
		if !word.MatchString(tool.Name) || tool.Description == "" {
			t.Errorf("tool %+v", tool)
		}
		if tool.Effect != "read" && tool.Effect != "write" {
			t.Errorf("%s: effect %q", tool.Name, tool.Effect)
		}
		if tool.Effect == "read" && len(tool.Changes) > 0 {
			t.Errorf("%s reads but declares changes", tool.Name)
		}
		for _, c := range tool.Changes {
			if !views[c] {
				t.Errorf("%s changes %q, which is not a view", tool.Name, c)
			}
		}
		if tool.InputSchema["type"] != "object" || tool.InputSchema["additionalProperties"] != false {
			t.Errorf("%s: schema %v", tool.Name, tool.InputSchema)
		}
	}
	if got := strings.Join(names, " "); got != want {
		t.Errorf("tools:\n got %s\nwant %s", got, want)
	}
	for _, name := range []string{"show", "preview", "schedule_list", "saved_list", "history"} {
		for _, tool := range m.Tools {
			if tool.Name == name && tool.Effect != "read" {
				t.Errorf("%s should be a read", name)
			}
		}
	}
	if _, err := json.Marshal(m); err != nil {
		t.Fatal(err)
	}
}

func TestCallerFailsClosed(t *testing.T) {
	tests := []struct {
		ctx   CallContext
		owner bool
	}{
		{CallContext{Origin: "tap"}, true},
		{CallContext{Origin: "cli"}, true},
		{CallContext{Origin: "agent", Interactive: true}, true},
		{CallContext{Origin: "agent"}, false},
		{CallContext{Origin: "timer"}, false},
		{CallContext{Origin: "timer", Interactive: true}, false},
		{CallContext{}, false},
		{CallContext{Interactive: true}, false},
		{CallContext{Origin: "owner", Interactive: true}, false},
		{CallContext{Origin: "TAP"}, false},
	}
	for _, tt := range tests {
		if got := caller(tt.ctx).Owner(); got != tt.owner {
			t.Errorf("%+v: owner %v, want %v", tt.ctx, got, tt.owner)
		}
	}
}

func TestCallLanes(t *testing.T) {
	r := newRig(t)

	res := r.ok(live, "send", `{"text":"dinner at 7"}`)
	if r.shows() != "DINNER AT 7" || !contains(res.Changed, "board") {
		t.Fatalf("board %q, changed %v", r.shows(), res.Changed)
	}

	// Unasked: the nudge kind is off by default, and the refusal is recorded.
	res = r.refused(unasked, "post", `{"text":"water plants","kind":"nudge"}`, "nudge")
	if !contains(res.Changed, "history") || contains(res.Changed, "board") {
		t.Errorf("a refusal changed %v", res.Changed)
	}
	if r.shows() != "DINNER AT 7" {
		t.Errorf("a refused post reached the board: %q", r.shows())
	}

	// An unasked send is a post of kind alert: it shows, with a dwell.
	r.ok(unasked, "send", `{"text":"smoke alarm"}`)
	if r.shows() != "SMOKE ALARM" {
		t.Fatalf("board %q", r.shows())
	}
	show := r.ok(unasked, "show", `{}`)
	if !strings.Contains(show.Content, "Jules (alert)") || !strings.Contains(show.Content, "until 10:15 AM") {
		t.Errorf("show: %s", show.Content)
	}

	// The owner's tools, from a turn nobody is in.
	for tool, args := range map[string]string{
		"clear": `{}`, "hold": `{"on":true}`, "show_now": `{"id":"abcdef12"}`,
		"schedule_add": `{"text":"hi","at":"07:00"}`, "saved_remove": `{"id":"abcdef12"}`,
	} {
		r.refused(unasked, tool, args, "owner")
	}
	// Settings never change from a model turn, even a live one.
	r.refused(live, "settings_set", `{"key":"jules.per_hour","value":0}`, "tap")
	r.ok(tap, "settings_set", `{"key":"jules.per_hour","value":4}`)

	// The timer runs tick and nothing else.
	r.refused(timer, "send", `{"text":"hi"}`, "timer")
	r.ok(timer, "tick", `{}`)
}

func TestCallArguments(t *testing.T) {
	r := newRig(t)
	r.refused(tap, "send", `{"text":"hi","colour":"red"}`, `no argument "colour"`)
	r.refused(tap, "send", `{}`, "needs text")
	r.refused(tap, "send", `{"text":7}`, "must be text")
	r.refused(tap, "send", `[1,2]`, "JSON object")
	r.refused(tap, "send", `{"text":"this is far too long a message to ever fit on the small board"}`, "too long")
	r.refused(tap, "hold", `{"on":true,"minutes":5000}`, "1440")
	// A form or template value arrives as text.
	r.ok(tap, "hold", `{"on":"true","minutes":"60"}`)
	r.ok(tap, "show", ``)
	if _, err := r.p.Call("nope", nil, tap); err == nil {
		t.Error("an unknown tool should be a protocol failure")
	}
	if r.board.Sends() != 0 {
		t.Errorf("%d sends from refused calls", r.board.Sends())
	}
}

func TestPreviewNeverSends(t *testing.T) {
	r := newRig(t)
	res := r.ok(unasked, "preview", `{"text":"taco <3 night","align":"center"}`)
	if !strings.Contains(res.Content, "It fits") || !strings.Contains(res.Content, " TACO ♥ NIGHT ") {
		t.Errorf("preview: %s", res.Content)
	}
	res = r.ok(unasked, "preview", `{"text":"a\nb\nc\nd"}`)
	if !strings.Contains(res.Content, "NOT fit") {
		t.Errorf("preview: %s", res.Content)
	}
	if r.board.Sends() != 0 || len(res.Changed) != 0 {
		t.Errorf("preview sent or changed something: %d %v", r.board.Sends(), res.Changed)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
