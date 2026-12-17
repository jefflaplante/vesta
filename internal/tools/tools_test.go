package tools

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jefflaplante/vesta/internal/api"
	"github.com/jefflaplante/vesta/internal/config"
	"github.com/jefflaplante/vesta/internal/engine"
)

func testEngine(t *testing.T) (*engine.Engine, *api.FakeBoard) {
	t.Helper()
	dir := t.TempDir()
	board := &api.FakeBoard{Path: filepath.Join(dir, api.FakeBoardFile), Device: "note"}
	now := time.Date(2026, 1, 14, 10, 0, 0, 0, time.UTC)
	return &engine.Engine{Dir: dir, Device: "note", Loc: time.UTC, Board: board,
		Now: func() time.Time { return now }, Sleep: func(time.Duration) {}}, board
}

// args decodes JSON the way a plugin call arrives.
func args(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

var (
	tap   = engine.Caller{Origin: engine.OriginTap}
	agent = engine.Caller{Origin: engine.OriginAgent}
	timer = engine.Caller{Origin: engine.OriginTimer}
)

// Every tool in the table, called the way the plugin calls it.
func TestEveryTool(t *testing.T) {
	e, board := testEngine(t)
	call := func(c engine.Caller, tool, raw string) *engine.Result {
		t.Helper()
		res, err := Call(e, c, tool, args(t, raw))
		if err != nil {
			t.Fatalf("%s %s: %v", tool, raw, err)
		}
		return res
	}
	id := func(res *engine.Result) string { return res.Data.(map[string]any)["id"].(string) }
	has := func(res *engine.Result, want string) {
		t.Helper()
		if !strings.Contains(res.Content, want) {
			t.Fatalf("content lacks %q:\n%s", want, res.Content)
		}
	}
	shown := func() string { c, _ := board.Read(); return api.CellsLine(c, "note") }
	seen := map[string]bool{}
	mark := func(names ...string) {
		for _, n := range names {
			seen[n] = true
		}
	}

	has(call(tap, "show", `{}`), "blank")
	has(call(agent, "preview", `{"text":"i <3 go","align":"center"}`), "It fits. 6 of 45 flaps.")
	res := call(tap, "send", `{"text":"{yellow} good morning\nsunny hi 54"}`)
	has(res, "■ GOOD MORNING")
	if len(res.Changed) == 0 || res.Changed[0] != "board" {
		t.Fatalf("send changed %v", res.Changed)
	}
	has(call(agent, "post", `{"text":"standup in 10","kind":"meeting","dwell_minutes":15,"valid_minutes":10}`), "until 10:15 AM")
	if shown() != "STANDUP IN 10" {
		t.Fatalf("board %q", shown())
	}
	has(call(tap, "hold", `{"on":true,"minutes":60}`), "Held until 11:00 AM")
	has(call(tap, "hold", `{"on":true,"until":"07:00"}`), "Held until 7:00 AM")
	has(call(tap, "hold", `{"on":false}`), "off")
	mark("show", "preview", "send", "post", "hold")

	item := id(call(tap, "schedule_add", `{"text":"lunch\nwalk rex","at":"12:00","repeat":"weekdays","dwell_minutes":60,"if_held":"skip"}`))
	has(call(tap, "schedule_edit", `{"id":"`+item+`","at":"12:30","after":"blank"}`), "12:30 weekdays")
	has(call(tap, "schedule_skip", `{"id":"`+item+`"}`), "skips its next run only")
	has(call(agent, "schedule_list", `{}`), "skips its next run")
	has(call(tap, "schedule_skip", `{"id":"`+item+`","skip":false}`), "as usual")
	has(call(tap, "show_now", `{"id":"`+item+`"}`), "LUNCH")
	mark("schedule_add", "schedule_edit", "schedule_skip", "schedule_list", "show_now")

	saved := id(call(agent, "saved_add", `{"text":"<3 welcome <3","align":"center"}`))
	has(call(agent, "saved_list", `{}`), "♥ WELCOME ♥")
	has(call(tap, "draft_set", `{"editing_id":"`+saved+`"}`), "Compose")
	has(call(tap, "saved_remove", `{"id":"`+saved+`"}`), "Removed")
	has(call(tap, "schedule_remove", `{"id":"`+item+`"}`), "Removed")
	mark("saved_add", "saved_list", "draft_set", "saved_remove", "schedule_remove")

	// A form or a template gives numbers and switches as text.
	has(call(tap, "settings_set", `{"key":"jules.per_hour","value":4}`), "jules.per_hour is now 4")
	has(call(tap, "settings_set", `{"key":"jules.enabled","value":false}`), "now false")
	has(call(tap, "settings_set", `{"key":"quiet","value":"22:30-06:30"}`), "22:30-06:30")
	has(call(tap, "send", `{"text":"soon gone","dwell_minutes":"5","after":"blank"}`), "until 10:05 AM")
	has(call(tap, "hold", `{"on":"true","minutes":"30"}`), "Held until 10:30 AM")
	has(call(tap, "hold", `{"on":"false"}`), "off")

	has(call(timer, "tick", `{}`), "Nothing to do.")
	has(call(tap, "clear", `{}`), "blank")
	has(call(agent, "history", `{"limit":50}`), "Jules meeting showed")
	mark("settings_set", "tick", "clear", "history")

	// paths needs no engine and shows where the state is, never a token.
	t.Setenv("VESTA_DIR", e.Dir)
	PathsInput.Config = &config.Config{APIMode: config.APIModeFake, APIModeFrom: "$VESTABOARD_API_MODE", Token: "s3cret-token", TokenFrom: "$VESTABOARD_API_KEY"}
	res, err := Call(nil, engine.Caller{Origin: engine.OriginAgent}, "paths", map[string]any{})
	if err != nil {
		t.Fatalf("paths: %v", err)
	}
	for _, want := range []string{"state directory", e.Dir, "chosen by: $VESTA_DIR", "fake board", "set, from $VESTABOARD_API_KEY (value hidden)"} {
		if !strings.Contains(res.Content, want) {
			t.Errorf("paths lacks %q:\n%s", want, res.Content)
		}
	}
	if raw, _ := json.Marshal(res); strings.Contains(string(raw), "s3cret-token") {
		t.Error("paths shows the token")
	}
	mark("paths")

	for _, tool := range All() {
		if !seen[tool.Name] {
			t.Errorf("tool %s is not covered by this test", tool.Name)
		}
	}
}

func TestArgumentsAreChecked(t *testing.T) {
	e, board := testEngine(t)
	bad := []struct{ tool, raw, why string }{
		{"send", `{"text":"hi","colour":"red"}`, `no argument "colour"`},
		{"send", `{}`, "needs text"},
		{"send", `{"text":5}`, "text must be text"},
		{"send", `{"text":"hi","align":"right"}`, "align must be one of left, center"},
		{"send", `{"text":"hi","dwell_minutes":1.5}`, "whole number"},
		{"send", `{"text":"hi","dwell_minutes":"soon"}`, "whole number"},
		{"post", `{"text":"hi"}`, "needs kind"},
		{"post", `{"text":"hi","kind":"gossip"}`, "kind must be one of"},
		{"hold", `{}`, "needs on"},
		{"hold", `{"on":"maybe"}`, "true or false"},
		{"show", `{"verbose":true}`, "no arguments"},
		{"schedule_add", `{"text":"x"}`, "needs at"},
		{"settings_set", `{"key":"quiet","value":["22:00"]}`, "text, a number or true/false"},
		{"launch", `{}`, `no tool "launch"`},
	}
	for _, tt := range bad {
		_, err := Call(e, tap, tt.tool, args(t, tt.raw))
		if !engine.IsRefusal(err) || !strings.Contains(err.Error(), tt.why) {
			t.Errorf("%s %s: got %v, want a refusal about %q", tt.tool, tt.raw, err, tt.why)
		}
	}
	// The timer runs tick and nothing else.
	if _, err := Call(e, timer, "send", args(t, `{"text":"hi"}`)); !engine.IsRefusal(err) {
		t.Errorf("the timer sent: %v", err)
	}
	if _, err := Call(e, timer, "show", args(t, `{}`)); !engine.IsRefusal(err) {
		t.Errorf("the timer ran show: %v", err)
	}
	// The assistant cannot change its limits through any argument shape.
	if _, err := Call(e, engine.Caller{Origin: engine.OriginAgent, Interactive: true}, "settings_set", args(t, `{"key":"jules.per_hour","value":0}`)); !engine.IsRefusal(err) {
		t.Errorf("the assistant changed a setting: %v", err)
	}
	if board.Sends() != 0 {
		t.Error("a refused call reached the board")
	}
}

func TestSchemas(t *testing.T) {
	names := map[string]bool{}
	for _, tool := range All() {
		if names[tool.Name] || tool.Desc == "" || tool.Run == nil {
			t.Errorf("tool %q: repeated, undescribed or without a Run", tool.Name)
		}
		names[tool.Name] = true
		s := tool.Schema()
		if s["type"] != "object" || s["additionalProperties"] != false {
			t.Errorf("%s: schema %v", tool.Name, s)
		}
		props := s["properties"].(map[string]any)
		for _, r := range tool.Required {
			if _, ok := props[r]; !ok {
				t.Errorf("%s requires %q, which it does not have", tool.Name, r)
			}
		}
		if tool.Positional != "" {
			if _, ok := props[tool.Positional]; !ok {
				t.Errorf("%s: positional %q is not an argument", tool.Name, tool.Positional)
			}
		}
		if !tool.Write && len(tool.Changes) > 0 {
			t.Errorf("%s reads but declares changes", tool.Name)
		}
		if _, err := json.Marshal(s); err != nil {
			t.Errorf("%s: %v", tool.Name, err)
		}
	}
}
