package plugin

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jefflaplante/aegis-plugin-sdk/pathsreport"
	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
	"github.com/jefflaplante/vesta/internal/api"
	"github.com/jefflaplante/vesta/internal/config"
)

// utc moves the rig's clock to UTC, which the times below are written in.
func utc(r *rig) *rig {
	r.e.Loc = time.UTC
	r.now = time.Date(2026, 1, 14, 10, 0, 0, 0, time.UTC)
	return r
}

// Every tool, called the way a gateway calls it.
func TestEveryTool(t *testing.T) {
	r := utc(newRig(t))
	idOf := func(data any) string { return data.(map[string]any)["id"].(string) }
	has := func(content, want string) {
		t.Helper()
		if !strings.Contains(content, want) {
			t.Fatalf("content lacks %q:\n%s", want, content)
		}
	}
	shown := func() string { c, _ := r.board.Read(); return api.CellsLine(c, "note") }
	seen := map[string]bool{}
	mark := func(names ...string) {
		for _, n := range names {
			seen[n] = true
		}
	}

	has(r.ok(tap, "show", `{}`).Content, "blank")
	has(r.ok(unasked, "preview", `{"text":"i <3 go","align":"center"}`).Content, "It fits. 6 of 45 flaps.")
	res := r.ok(tap, "send", `{"text":"{yellow} good morning\nsunny hi 54"}`)
	has(res.Content, "■ GOOD MORNING")
	if len(res.Changed) == 0 || res.Changed[0] != "board" {
		t.Fatalf("send changed %v", res.Changed)
	}
	has(r.ok(unasked, "post", `{"text":"standup in 10","kind":"meeting","dwell_minutes":15,"valid_minutes":10}`).Content, "until 10:15 AM")
	if shown() != "STANDUP IN 10" {
		t.Fatalf("board %q", shown())
	}
	has(r.ok(tap, "hold", `{"on":true,"minutes":60}`).Content, "Held until 11:00 AM")
	has(r.ok(tap, "hold", `{"on":true,"until":"07:00"}`).Content, "Held until 7:00 AM")
	has(r.ok(tap, "hold", `{"on":false}`).Content, "off")
	mark("show", "preview", "send", "post", "hold")

	item := idOf(r.ok(tap, "schedule_add", `{"text":"lunch\nwalk rex","at":"12:00","repeat":"weekdays","dwell_minutes":60,"if_held":"skip"}`).Data)
	has(r.ok(tap, "schedule_edit", `{"id":"`+item+`","at":"12:30","after":"blank"}`).Content, "12:30 weekdays")
	has(r.ok(tap, "schedule_skip", `{"id":"`+item+`"}`).Content, "skips its next run only")
	has(r.ok(unasked, "schedule_list", `{}`).Content, "skips its next run")
	has(r.ok(tap, "schedule_skip", `{"id":"`+item+`","skip":false}`).Content, "as usual")
	has(r.ok(tap, "show_now", `{"id":"`+item+`"}`).Content, "LUNCH")
	mark("schedule_add", "schedule_edit", "schedule_skip", "schedule_list", "show_now")

	saved := idOf(r.ok(unasked, "saved_add", `{"text":"<3 welcome <3","align":"center"}`).Data)
	has(r.ok(unasked, "saved_list", `{}`).Content, "♥ WELCOME ♥")
	has(r.ok(tap, "draft_set", `{"editing_id":"`+saved+`"}`).Content, "Compose")
	has(r.ok(tap, "saved_remove", `{"id":"`+saved+`"}`).Content, "Removed")
	has(r.ok(tap, "schedule_remove", `{"id":"`+item+`"}`).Content, "Removed")
	mark("saved_add", "saved_list", "draft_set", "saved_remove", "schedule_remove")

	// A form or a template gives numbers and switches as text.
	has(r.ok(tap, "settings_set", `{"key":"jules.per_hour","value":4}`).Content, "jules.per_hour is now 4")
	has(r.ok(tap, "settings_set", `{"key":"jules.enabled","value":false}`).Content, "now false")
	has(r.ok(tap, "settings_set", `{"key":"quiet","value":"22:30-06:30"}`).Content, "22:30-06:30")
	has(r.ok(tap, "send", `{"text":"soon gone","dwell_minutes":"5","after":"blank"}`).Content, "until 10:05 AM")
	has(r.ok(tap, "hold", `{"on":"true","minutes":"30"}`).Content, "Held until 10:30 AM")
	has(r.ok(tap, "hold", `{"on":"false"}`).Content, "off")

	has(r.ok(timer, "tick", `{}`).Content, "Nothing to do.")
	has(r.ok(tap, "clear", `{}`).Content, "blank")
	has(r.ok(unasked, "history", `{"limit":50}`).Content, "Jules meeting showed")
	mark("settings_set", "tick", "clear", "history")

	// paths needs no engine and shows where the state is, never a token.
	t.Setenv("VESTA_DIR", r.e.Dir)
	r.p.Paths = func() *pathsreport.Report {
		return PathsReport(PathsInput{Version: "test", Config: &config.Config{APIMode: config.APIModeFake, APIModeFrom: "$VESTABOARD_API_MODE",
			Token: "s3cret-token", TokenFrom: "$VESTABOARD_API_KEY"}})
	}
	res = r.ok(unasked, "paths", `{}`)
	for _, want := range []string{"state directory", r.e.Dir, "chosen by: $VESTA_DIR", "fake board", "set, from $VESTABOARD_API_KEY (value hidden)"} {
		if !strings.Contains(res.Content, want) {
			t.Errorf("paths lacks %q:\n%s", want, res.Content)
		}
	}
	if raw, _ := json.Marshal(res); strings.Contains(string(raw), "s3cret-token") {
		t.Error("paths shows the token")
	}
	mark("paths")

	for _, tool := range r.p.Manifest().Tools {
		if !seen[tool.Name] {
			t.Errorf("tool %s is not covered by this test", tool.Name)
		}
	}
}

func TestArgumentsAreChecked(t *testing.T) {
	r := newRig(t)
	bad := []struct{ tool, raw, why string }{
		{"send", `{"text":"hi","colour":"red"}`, `unknown argument "colour"`},
		{"send", `{}`, "needs text"},
		{"send", `{"text":5}`, "text must be text"},
		{"send", `{"text":"hi","align":"right"}`, "align must be one of left, center"},
		{"send", `{"text":"hi","dwell_minutes":1.5}`, "whole number"},
		{"send", `{"text":"hi","dwell_minutes":"soon"}`, "whole number"},
		{"post", `{"text":"hi"}`, "needs kind"},
		{"post", `{"text":"hi","kind":"gossip"}`, "kind must be one of"},
		{"hold", `{}`, "needs on"},
		{"hold", `{"on":"maybe"}`, "true or false"},
		{"show", `{"verbose":true}`, `unknown argument "verbose"`},
		{"schedule_add", `{"text":"x"}`, "needs at"},
		{"settings_set", `{"key":"quiet","value":["22:00"]}`, "text, a number or true/false"},
		{"launch", `{}`, `no tool named "launch"`},
	}
	for _, tt := range bad {
		r.refused(tap, tt.tool, tt.raw, tt.why)
	}
	// The timer runs tick and nothing else.
	r.refused(timer, "send", `{"text":"hi"}`, "origin timer")
	r.refused(timer, "show", `{}`, "origin timer")
	// The assistant cannot change its limits through any argument shape.
	r.refused(live, "settings_set", `{"key":"jules.per_hour","value":0}`, "owner's")
	r.refused(protocol.CallContext{Origin: "agent", Interactive: yes()}, "settings_set", `{"KEY":"jules.per_hour","Value":0}`, "owner's")
	if r.board.Sends() != 0 {
		t.Error("a refused call reached the board")
	}
}

func TestSchemas(t *testing.T) {
	for _, tool := range newRig(t).p.Tools {
		if tool.Effect == protocol.EffectRead && len(tool.Changes) > 0 {
			t.Errorf("%s reads but declares changes", tool.Name)
		}
		if tool.Run == nil {
			t.Errorf("%s has no Run", tool.Name)
		}
	}
}
