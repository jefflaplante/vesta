package plugin

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jefflaplante/vesta/internal/api"
)

// scene draws a view and returns it as Conduit would read it: plain JSON.
func (r *rig) scene(name string) map[string]any {
	r.t.Helper()
	res, err := r.p.View(name)
	if err != nil || !res.OK || res.Title == "" {
		r.t.Fatalf("view %s: %v %+v", name, err, res)
	}
	data, err := json.Marshal(res.Root)
	if err != nil {
		r.t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		r.t.Fatal(err)
	}
	return root
}

// walk visits every node of a scene.
func walk(n map[string]any, visit func(map[string]any)) {
	visit(n)
	kids, _ := n["children"].([]any)
	for _, k := range kids {
		if m, ok := k.(map[string]any); ok {
			walk(m, visit)
		}
	}
}

func texts(root map[string]any) string {
	var out []string
	walk(root, func(n map[string]any) {
		switch n["type"] {
		case "text":
			out = append(out, n["value"].(string))
		case "flapboard":
			// The rows as the gateway's text form has them.
			var cells [][]int
			for _, row := range n["cells"].([]any) {
				var codes []int
				for _, c := range row.([]any) {
					codes = append(codes, int(c.(float64)))
				}
				cells = append(cells, codes)
			}
			out = append(out, strings.Join(api.CellsPlain(cells, n["device"].(string)), "\n"), n["caption"].(string))
		}
	})
	return strings.Join(out, "\n")
}

func buttons(root map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	walk(root, func(n map[string]any) {
		if n["type"] == "action" {
			out[n["action_id"].(string)] = n
		}
	})
	return out
}

func list(root map[string]any) map[string]any {
	var found map[string]any
	walk(root, func(n map[string]any) {
		if n["type"] == "list" {
			found = n
		}
	})
	return found
}

func titles(l map[string]any) []string {
	var out []string
	items, _ := l["items"].([]any)
	for _, it := range items {
		out = append(out, it.(map[string]any)["title"].(string))
	}
	return out
}

// press runs a button the way Conduit does: the tool and the fixed args.
func (r *rig) press(root map[string]any, id string) *CallResult {
	r.t.Helper()
	b := buttons(root)[id]
	if b == nil {
		r.t.Fatalf("no button %q", id)
	}
	call := b["plugin"].(map[string]any)
	args, _ := json.Marshal(call["args"])
	return r.ok(tap, call["tool"].(string), string(args))
}

// rowAction runs a list action on a row: {{item.ref}} filled in.
func (r *rig) rowAction(l map[string]any, action, ref string) *CallResult {
	r.t.Helper()
	for _, a := range l["actions"].([]any) {
		a := a.(map[string]any)
		if a["id"] != action {
			continue
		}
		call := a["plugin"].(map[string]any)
		args, _ := json.Marshal(call["args"])
		return r.ok(tap, call["tool"].(string), strings.ReplaceAll(string(args), "{{item.ref}}", ref))
	}
	r.t.Fatalf("no action %q", action)
	return nil
}

func refOf(l map[string]any, title string) string {
	for _, it := range l["items"].([]any) {
		it := it.(map[string]any)
		if it["title"] == title {
			return it["ref"].(string)
		}
	}
	return ""
}

// The rules of Conduit's schema that a scene can break without a test of
// its own noticing: checked for every view, empty and full.
func checkScene(t *testing.T, name string, root map[string]any, tools map[string]bool) {
	t.Helper()
	id := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.\-]{0,63}$`)
	ref := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:@=\-]{0,199}$`)
	tones := "neutral accent ok warn crit info muted"
	icons := "archive trash clock bell flag envelope envelope-open reply pin check star folder mute eye more undo"
	plugin := func(where string, raw any) {
		call, _ := raw.(map[string]any)
		tool, _ := call["tool"].(string)
		if !tools[tool] {
			t.Errorf("%s %s: calls %q, which is not a tool", name, where, tool)
		}
		args, _ := call["args"].(map[string]any)
		for k, v := range args {
			if s, ok := v.(string); ok {
				for _, m := range regexp.MustCompile(`\{\{[^}]*\}\}`).FindAllString(s, -1) {
					if m != "{{item.ref}}" && m != "{{item.id}}" && m != "{{input.text}}" && m != "{{op_id}}" {
						t.Errorf("%s %s: argument %s uses %s", name, where, k, m)
					}
				}
			}
		}
	}
	walk(root, func(n map[string]any) {
		switch n["type"] {
		case "text":
			if n["value"] == nil {
				t.Errorf("%s: a text node with no value", name)
			}
		case "flapboard":
			rows, _ := n["rows"].(float64)
			cols, _ := n["cols"].(float64)
			cells, _ := n["cells"].([]any)
			if rows < 1 || rows > 6 || cols < 1 || cols > 22 || len(cells) != int(rows) {
				t.Errorf("%s: a board of %v by %v with %d rows of cells", name, rows, cols, len(cells))
			}
			for _, row := range cells {
				row, _ := row.([]any)
				if len(row) != int(cols) {
					t.Errorf("%s: a row of %d cells, want %v", name, len(row), cols)
				}
				for _, c := range row {
					if code, ok := c.(float64); !ok || code < 0 || code > 71 || code != float64(int(code)) {
						t.Errorf("%s: cell %v", name, c)
					}
				}
			}
			if d := n["device"]; d != "note" && d != "flagship" {
				t.Errorf("%s: device %v", name, d)
			}
		case "action":
			aid, _ := n["action_id"].(string)
			if !id.MatchString(aid) || n["label"] == "" || n["label"] == nil {
				t.Errorf("%s: action %v", name, n)
			}
			plugin("button "+aid, n["plugin"])
		case "list":
			if lid, _ := n["id"].(string); !id.MatchString(lid) {
				t.Errorf("%s: a list with actions needs an id", name)
			}
			declared := map[string]bool{}
			for _, a := range n["actions"].([]any) {
				a := a.(map[string]any)
				aid := a["id"].(string)
				if declared[aid] || !id.MatchString(aid) {
					t.Errorf("%s: action id %q", name, aid)
				}
				declared[aid] = true
				if !strings.Contains(tones, a["tone"].(string)) || !strings.Contains(icons, a["icon"].(string)) {
					t.Errorf("%s: action %s has tone %v icon %v", name, aid, a["tone"], a["icon"])
				}
				plugin("action "+aid, a["plugin"])
			}
			names := func(where string, raw any, max int) {
				ids, _ := raw.([]any)
				if len(ids) > max {
					t.Errorf("%s %s: %d actions, at most %d", name, where, len(ids), max)
				}
				for _, x := range ids {
					if !declared[x.(string)] {
						t.Errorf("%s %s: names %q, which is not declared", name, where, x)
					}
				}
			}
			names("leading", n["leading"], 3)
			names("trailing", n["trailing"], 3)
			seen := map[string]bool{}
			for _, it := range n["items"].([]any) {
				it := it.(map[string]any)
				iid, _ := it["id"].(string)
				if !id.MatchString(iid) || seen[iid] {
					t.Errorf("%s: item id %q", name, iid)
				}
				seen[iid] = true
				if r, _ := it["ref"].(string); !ref.MatchString(r) {
					t.Errorf("%s: item %s has ref %q", name, iid, r)
				}
				if title, _ := it["title"].(string); title == "" {
					t.Errorf("%s: item %s has no title", name, iid)
				}
				if icon, ok := it["icon"].(string); ok && !strings.Contains(icons, icon) {
					t.Errorf("%s: item %s has icon %q", name, iid, icon)
				}
				names("item menu", it["menu"], 8)
				names("item trailing", it["trailing"], 3)
				if tap, ok := it["tap"].(string); ok && !declared[tap] {
					t.Errorf("%s: item %s taps %q", name, iid, tap)
				}
			}
			if c, ok := n["compose"].(map[string]any); ok {
				if p, _ := c["placeholder"].(string); p == "" || len([]rune(p)) > 80 {
					t.Errorf("%s: compose placeholder %q", name, p)
				}
				plugin("compose", c["plugin"])
			}
		}
	})
}

func (r *rig) checkAll() {
	r.t.Helper()
	tools := map[string]bool{}
	for _, tool := range r.p.Manifest().Tools {
		tools[tool.Name] = true
	}
	for _, v := range r.p.Manifest().Views {
		checkScene(r.t, v.Name, r.scene(v.Name), tools)
	}
}

func TestViewsEmpty(t *testing.T) {
	r := newRig(t)
	r.checkAll()
	if got := texts(r.scene("board")); !strings.Contains(got, "Blank") {
		t.Errorf("board: %q", got)
	}
	for _, name := range []string{"compose", "next", "history"} {
		if l := list(r.scene(name)); l["empty"] == "" || len(l["items"].([]any)) != 0 {
			t.Errorf("%s: %v", name, l)
		}
	}
	if _, err := r.p.View("nope"); err == nil {
		t.Error("an unknown view should be a protocol failure")
	}
	if r.board.Sends() != 0 {
		t.Error("drawing a view sent to the board")
	}
}

func TestBoardView(t *testing.T) {
	r := newRig(t)
	r.ok(tap, "send", `{"text":"{red} dinner at 7\nbring <3"}`)
	board := r.scene("board")
	got := texts(board)
	if !strings.Contains(got, "■ DINNER AT 7  \nBRING ♥        \n               ") {
		t.Errorf("rows:\n%s", got)
	}
	if !strings.Contains(got, "You · since 10:00 AM · until replaced") {
		t.Errorf("caption:\n%s", got)
	}
	if b := buttons(board); b["hold_1h"] == nil || b["hold_4h"] == nil || b["hold_7am"] == nil || b["release"] != nil || b["clear"]["confirm"] == nil {
		t.Errorf("buttons: %v", b)
	}

	// Each Hold button holds for what it says.
	for id, until := range map[string]string{"hold_1h": "11:00 AM", "hold_4h": "2:00 PM", "hold_7am": "Thu 7:00 AM"} {
		r.press(r.scene("board"), id)
		held := r.scene("board")
		if got := texts(held); !strings.Contains(got, "Held until "+until) {
			t.Errorf("%s:\n%s", id, got)
		}
		if b := buttons(held); b["release"] == nil || b["hold_1h"] != nil {
			t.Errorf("%s: buttons %v", id, b)
		}
		r.press(held, "release")
	}

	// A post made while held waits, and the board says so.
	r.press(r.scene("board"), "hold_1h")
	r.ok(unasked, "post", `{"text":"standup in 10","kind":"meeting"}`)
	if got := texts(r.scene("board")); !strings.Contains(got, "Held until 11:00 AM · 1 post waiting") || !strings.Contains(got, "DINNER AT 7") {
		t.Errorf("held:\n%s", got)
	}
	if got := texts(r.scene("next")); !strings.Contains(got, "Jules: STANDUP IN 10 (if the hold ends by 10:15 AM)") {
		t.Errorf("next:\n%s", got)
	}
	r.press(r.scene("board"), "release")
	if got := texts(r.scene("board")); !strings.Contains(got, "STANDUP IN 10") || !strings.Contains(got, "Jules · Next meeting · since 10:00 AM · until 10:15 AM") {
		t.Errorf("released:\n%s", got)
	}
	r.press(r.scene("board"), "clear")
	if r.shows() != "" {
		t.Errorf("clear left %q", r.shows())
	}
	r.checkAll()
}

func TestComposeView(t *testing.T) {
	r := newRig(t)
	r.ok(tap, "saved_add", `{"text":"back soon","align":"center"}`)
	r.ok(tap, "saved_add", `{"text":"gone fishing"}`)

	// The line under the list becomes the draft; nothing is sent.
	compose := r.scene("compose")
	line := list(compose)["compose"].(map[string]any)["plugin"].(map[string]any)
	args, _ := json.Marshal(line["args"])
	r.ok(tap, line["tool"].(string), strings.ReplaceAll(string(args), "{{input.text}}", `taco <3 night`))
	if r.board.Sends() != 0 {
		t.Fatal("typing a draft sent it")
	}
	compose = r.scene("compose")
	if got := texts(compose); !strings.Contains(got, "TACO ♥ NIGHT  ") || !strings.Contains(got, "12 of 45") {
		t.Errorf("draft:\n%s", got)
	}
	r.press(compose, "align")
	compose = r.scene("compose")
	if got := texts(compose); !strings.Contains(got, " TACO ♥ NIGHT  \n") || buttons(compose)["align"]["label"] != "Left" {
		t.Errorf("centered:\n%s", got)
	}
	r.press(compose, "save")
	r.press(compose, "send")
	if r.shows() != "/ TACO ♥ NIGHT" && !strings.Contains(r.shows(), "TACO ♥ NIGHT") {
		t.Errorf("board %q", r.shows())
	}

	// A draft that does not fit cannot be sent or saved.
	r.ok(live, "draft_set", `{"text":"this is far too long a message to ever fit on the small board"}`)
	compose = r.scene("compose")
	if b := buttons(compose); b["send"] != nil || b["save"] != nil || b["discard"] == nil {
		t.Errorf("too long: buttons %v", b)
	}
	if got := texts(compose); !strings.Contains(got, "Too long") {
		t.Errorf("too long:\n%s", got)
	}
	r.press(compose, "discard")
	compose = r.scene("compose")
	if len(buttons(compose)) != 0 {
		t.Errorf("discarded: %v", buttons(compose))
	}

	// Saved rows: show, edit into the draft, remove.
	l := list(compose)
	if got := strings.Join(titles(l), "|"); got != "BACK SOON|GONE FISHING|TACO ♥ NIGHT" {
		t.Errorf("saved: %s", got)
	}
	r.rowAction(l, "show", refOf(l, "GONE FISHING"))
	if r.shows() != "GONE FISHING" {
		t.Errorf("board %q", r.shows())
	}
	r.rowAction(l, "edit", refOf(l, "BACK SOON"))
	if got := texts(r.scene("compose")); !strings.Contains(got, "   BACK SOON   ") {
		t.Errorf("edit:\n%s", got)
	}
	r.rowAction(l, "remove", refOf(l, "BACK SOON"))
	if got := strings.Join(titles(list(r.scene("compose"))), "|"); got != "GONE FISHING|TACO ♥ NIGHT" {
		t.Errorf("after remove: %s", got)
	}
	r.checkAll()
}

func TestNextView(t *testing.T) {
	r := newRig(t)
	r.ok(tap, "schedule_add", `{"text":"lights out","at":"22:30","repeat":"weekdays"}`)
	r.ok(tap, "schedule_add", `{"text":"good morning","at":"07:00","repeat":"daily","dwell_minutes":60}`)
	r.ok(tap, "schedule_add", `{"text":"lunch","at":"12:00"}`)

	l := list(r.scene("next"))
	if got := strings.Join(titles(l), "|"); got != "LUNCH|LIGHTS OUT|GOOD MORNING" {
		t.Fatalf("order: %s", got)
	}
	rows := map[string]map[string]any{}
	for _, it := range l["items"].([]any) {
		it := it.(map[string]any)
		rows[it["title"].(string)] = it
	}
	if rows["LUNCH"]["meta"] != "12:00 PM" || rows["LUNCH"]["subtitle"] != "Once at 12 PM, until replaced" {
		t.Errorf("lunch: %v", rows["LUNCH"])
	}
	if rows["GOOD MORNING"]["meta"] != "Thu 7:00 AM" || rows["GOOD MORNING"]["subtitle"] != "Every day at 7 AM, for 1 hour" {
		t.Errorf("morning: %v", rows["GOOD MORNING"])
	}
	if rows["LIGHTS OUT"]["subtitle"] != "Weekdays at 10:30 PM, until replaced" {
		t.Errorf("lights: %v", rows["LIGHTS OUT"])
	}

	lights := refOf(l, "LIGHTS OUT")
	r.rowAction(l, "skip", lights)
	row := func(title string) map[string]any {
		for _, it := range list(r.scene("next"))["items"].([]any) {
			if it.(map[string]any)["title"] == title {
				return it.(map[string]any)
			}
		}
		return nil
	}
	if it := row("LIGHTS OUT"); it["badge"] != "Skipped" || !strings.Contains(fmt.Sprint(it["menu"]), "unskip") {
		t.Errorf("skipped: %v", it)
	}
	r.rowAction(l, "unskip", lights)
	r.rowAction(l, "disable", lights)
	if it := row("LIGHTS OUT"); it["badge"] != "Off" || it["meta"] != nil || !strings.Contains(fmt.Sprint(it["menu"]), "enable") {
		t.Errorf("off: %v", it)
	}
	r.rowAction(l, "enable", lights)
	if it := row("LIGHTS OUT"); it["badge"] != nil || it["meta"] != "10:30 PM" {
		t.Errorf("on again: %v", it)
	}

	r.rowAction(l, "show", refOf(l, "GOOD MORNING"))
	if r.shows() != "GOOD MORNING" {
		t.Errorf("board %q", r.shows())
	}

	// Edit loads Compose; saving there changes the item, not the board.
	r.rowAction(l, "edit", refOf(l, "LUNCH"))
	compose := r.scene("compose")
	if b := buttons(compose); b["save_item"] == nil || b["save"] != nil {
		t.Fatalf("editing a scheduled message: %v", b)
	}
	r.ok(tap, "draft_set", `{"text":"lunch <3","editing_id":"`+refOf(l, "LUNCH")+`"}`)
	r.press(r.scene("compose"), "save_item")
	if row("LUNCH ♥") == nil || r.shows() != "GOOD MORNING" {
		t.Errorf("after save: %v, board %q", titles(list(r.scene("next"))), r.shows())
	}

	r.rowAction(l, "remove", lights)
	if row("LIGHTS OUT") != nil {
		t.Error("removed item is still listed")
	}

	// A once item that ran stays listed as done until removed... it is
	// removed by the tick that runs it.
	r.now = r.now.Add(2*time.Hour + time.Minute)
	r.ok(timer, "tick", `{}`)
	if row("LUNCH ♥") != nil || r.shows() != "LUNCH ♥" {
		t.Errorf("after the run: %v, board %q", titles(list(r.scene("next"))), r.shows())
	}
	r.checkAll()
}

func TestJulesView(t *testing.T) {
	r := newRig(t)
	jules := r.scene("jules")
	b := buttons(jules)
	if b["enabled"]["on"] != true || b["enabled"]["style"] != "square" || b["enabled"]["label"] != "Jules may post" {
		t.Fatalf("switch: %v", b["enabled"])
	}
	for id, on := range map[string]bool{"kind_brief": true, "kind_meeting": true, "kind_nudge": false, "kind_alert": true, "kind_idle": false,
		"rate_1": false, "rate_2": true, "rate_4": false, "rate_0": false} {
		if b[id] == nil || b[id]["on"] != on {
			t.Errorf("%s: %v", id, b[id])
		}
	}
	if got := texts(jules); !strings.Contains(got, "Quiet 10 PM to 7 AM. At most 2 an hour. Never over a held message.") {
		t.Errorf("rules:\n%s", got)
	}

	// The nudge switch lets a nudge through.
	r.refused(unasked, "post", `{"text":"stretch","kind":"nudge"}`, "nudge")
	r.press(jules, "kind_nudge")
	r.ok(unasked, "post", `{"text":"stretch","kind":"nudge"}`)
	if r.shows() != "STRETCH" {
		t.Errorf("board %q", r.shows())
	}

	r.press(jules, "rate_0")
	jules = r.scene("jules")
	if b := buttons(jules); b["rate_0"]["on"] != true || b["rate_2"]["on"] != false {
		t.Errorf("rate: %v", b)
	}
	if got := texts(jules); strings.Contains(got, "At most") && strings.Contains(got, "an hour.") {
		t.Errorf("no limit still says a limit:\n%s", got)
	}

	// Off hides the detail and refuses every post.
	r.press(jules, "enabled")
	jules = r.scene("jules")
	if b := buttons(jules); len(b) != 1 || b["enabled"]["on"] != false {
		t.Errorf("off: %v", b)
	}
	r.refused(unasked, "post", `{"text":"hello","kind":"alert"}`, "off")
	r.ok(tap, "settings_set", `{"key":"quiet","value":"off"}`)
	if got := texts(r.scene("jules")); !strings.Contains(got, "No quiet hours.") {
		t.Errorf("quiet off:\n%s", got)
	}
	r.checkAll()
}

func TestHistoryView(t *testing.T) {
	r := newRig(t)
	r.ok(tap, "send", `{"text":"dinner at 7"}`)
	r.refused(unasked, "post", `{"text":"water plants","kind":"nudge"}`, "nudge")
	r.ok(tap, "hold", `{"on":true,"minutes":30}`)
	r.ok(unasked, "post", `{"text":"rain at 4","kind":"alert"}`)

	l := list(r.scene("history"))
	items := l["items"].([]any)
	if len(items) != 4 {
		t.Fatalf("%d rows: %v", len(items), titles(l))
	}
	first := items[0].(map[string]any)
	if first["title"] != "RAIN AT 4" || !strings.HasPrefix(first["subtitle"].(string), "Jules · Alerts · Waiting for the hold") {
		t.Errorf("newest: %v", first)
	}
	hold := items[1].(map[string]any)
	if hold["title"] != "Hold on: until 10:30 AM" || hold["menu"] != nil || len(hold["trailing"].([]any)) != 0 {
		t.Errorf("hold line: %v", hold)
	}
	refusal := items[2].(map[string]any)
	if refusal["title"] != "WATER PLANTS" || !strings.Contains(refusal["subtitle"].(string), "Refused") || refusal["tone"] != "warn" {
		t.Errorf("refusal: %v", refusal)
	}
	if shown := items[3].(map[string]any); shown["subtitle"] != "You · Shown" || shown["meta"] != "10:00 AM" {
		t.Errorf("shown: %v", shown)
	}

	// The owner may show a refused post after all: it is theirs then.
	r.rowAction(l, "show", refusal["ref"].(string))
	if r.shows() != "WATER PLANTS" {
		t.Errorf("board %q", r.shows())
	}
	r.rowAction(l, "edit", first["ref"].(string))
	if got := texts(r.scene("compose")); !strings.Contains(got, "RAIN AT 4") {
		t.Errorf("edit:\n%s", got)
	}

	// At most historyRows lines are drawn.
	for i := 0; i < historyRows+5; i++ {
		r.ok(tap, "send", fmt.Sprintf(`{"text":"line %d"}`, i))
	}
	if n := len(list(r.scene("history"))["items"].([]any)); n != historyRows {
		t.Errorf("%d rows, want %d", n, historyRows)
	}
	r.checkAll()
}
