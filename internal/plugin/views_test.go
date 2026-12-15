package plugin

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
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
			caption, _ := n["caption"].(string)
			out = append(out, strings.Join(api.CellsPlain(cells, n["device"].(string)), "\n"), caption)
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

// fill is a call's arguments with the templates filled in as Conduit
// fills them: in one pass, each value as JSON string content.
func fill(call map[string]any, values map[string]string) string {
	args, _ := json.Marshal(call["args"])
	var pairs []string
	for k, v := range values {
		quoted, _ := json.Marshal(v)
		pairs = append(pairs, "{{"+k+"}}", string(quoted[1:len(quoted)-1]))
	}
	return strings.NewReplacer(pairs...).Replace(string(args))
}

// withForm adds a form's values to the templates, as form.<name>.
func withForm(values, form map[string]string) map[string]string {
	for k, v := range form {
		values["form."+k] = v
	}
	return values
}

// pressForm runs a button that asks for a form first.
func (r *rig) pressForm(root map[string]any, id string, form map[string]string) *CallResult {
	r.t.Helper()
	b := buttons(root)[id]
	if b == nil || b["form"] == nil {
		r.t.Fatalf("no button %q with a form", id)
	}
	call := b["plugin"].(map[string]any)
	return r.ok(tap, call["tool"].(string), fill(call, withForm(map[string]string{}, form)))
}

// rowAction runs a list action on a row: {{item.ref}} filled in.
func (r *rig) rowAction(l map[string]any, action, ref string) *CallResult {
	r.t.Helper()
	return r.rowForm(l, action, ref, nil)
}

func (r *rig) rowForm(l map[string]any, action, ref string, form map[string]string) *CallResult {
	r.t.Helper()
	for _, a := range l["actions"].([]any) {
		a := a.(map[string]any)
		if a["id"] != action {
			continue
		}
		call := a["plugin"].(map[string]any)
		return r.ok(tap, call["tool"].(string), fill(call, withForm(map[string]string{"item.ref": ref}, form)))
	}
	r.t.Fatalf("no action %q", action)
	return nil
}

// draftBoard is the board of the compose view, and composeActions the
// buttons under its field by id.
func draftBoard(root map[string]any) map[string]any {
	var found map[string]any
	walk(root, func(n map[string]any) {
		if n["type"] == "flapboard" && n["compose"] != nil {
			found = n
		}
	})
	return found
}

func composeActions(root map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	c, _ := draftBoard(root)["compose"].(map[string]any)
	acts, _ := c["actions"].([]any)
	for _, a := range acts {
		a := a.(map[string]any)
		out[a["id"].(string)] = a
	}
	return out
}

// boardCall is the call a button under the field makes with what was
// typed, as Conduit makes it: the lines joined with the two characters \n.
func boardCall(root map[string]any, id, typed, align string, form map[string]string) (string, string) {
	a := composeActions(root)[id]
	if a == nil {
		return "", ""
	}
	call := a["plugin"].(map[string]any)
	values := withForm(map[string]string{"input.text": strings.ReplaceAll(typed, "\n", `\n`), "input.align": align}, form)
	return call["tool"].(string), fill(call, values)
}

func (r *rig) boardAction(root map[string]any, id, typed, align string, form map[string]string) *CallResult {
	r.t.Helper()
	tool, args := boardCall(root, id, typed, align, form)
	if tool == "" {
		r.t.Fatalf("no compose action %q", id)
	}
	return r.ok(tap, tool, args)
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
	formRe := regexp.MustCompile(`^\{\{form\.([a-z0-9_]+)\}\}$`)
	hm := regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	// form checks an action's form and returns its field names.
	form := func(where string, raw any) map[string]bool {
		names := map[string]bool{}
		f, _ := raw.(map[string]any)
		if f == nil {
			return names
		}
		fields, _ := f["fields"].([]any)
		if len(fields) == 0 || len(fields) > 6 {
			t.Errorf("%s %s: a form of %d fields", name, where, len(fields))
		}
		for _, x := range fields {
			x := x.(map[string]any)
			fname, _ := x["name"].(string)
			label, _ := x["label"].(string)
			def, hasDef := x["default"].(string)
			if !regexp.MustCompile(`^[a-z][a-z0-9_]*$`).MatchString(fname) || names[fname] || label == "" {
				t.Errorf("%s %s: field %v", name, where, x)
			}
			names[fname] = true
			opts, _ := x["options"].([]any)
			switch x["kind"] {
			case "time":
				if hasDef && !hm.MatchString(def) {
					t.Errorf("%s %s: field %s defaults to %q", name, where, fname, def)
				}
			case "choice":
				found := !hasDef
				for _, o := range opts {
					o := o.(map[string]any)
					if o["value"] == "" || o["label"] == "" {
						t.Errorf("%s %s: option %v", name, where, o)
					}
					found = found || o["value"] == def
				}
				if len(opts) == 0 || len(opts) > 8 || !found {
					t.Errorf("%s %s: field %s has %d options, default %q", name, where, fname, len(opts), def)
				}
			case "text":
			default:
				t.Errorf("%s %s: field %s has kind %v", name, where, fname, x["kind"])
			}
			if x["kind"] != "choice" && opts != nil {
				t.Errorf("%s %s: field %s has options", name, where, fname)
			}
		}
		return names
	}
	// plugin checks a call. allowed are the templates its place takes,
	// beside those of its form, every field of which must be used.
	var allowed string
	var fields map[string]bool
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
					if f := formRe.FindStringSubmatch(m); f != nil && fields[f[1]] {
						delete(fields, f[1])
						continue
					}
					if !strings.Contains(allowed, m) {
						t.Errorf("%s %s: argument %s uses %s", name, where, k, m)
					}
				}
			}
		}
		for f := range fields {
			t.Errorf("%s %s: the form's field %s is not used", name, where, f)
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
			if c, ok := n["compose"].(map[string]any); ok {
				if bid, _ := n["id"].(string); !id.MatchString(bid) {
					t.Errorf("%s: a board with compose needs an id", name)
				}
				if p, _ := c["placeholder"].(string); p == "" || len([]rune(p)) > 80 {
					t.Errorf("%s: compose placeholder %q", name, p)
				}
				if a := c["align"]; a != "left" && a != "center" {
					t.Errorf("%s: compose align %v", name, a)
				}
				if rev, ok := c["rev"].(float64); !ok || rev < 0 || rev != float64(int(rev)) {
					t.Errorf("%s: compose rev %v", name, c["rev"])
				}
				if txt, _ := c["text"].(string); len([]rune(txt)) > 500 {
					t.Errorf("%s: compose text of %d characters", name, len([]rune(txt)))
				}
				acts, _ := c["actions"].([]any)
				if len(acts) < 1 || len(acts) > 4 {
					t.Errorf("%s: %d compose actions", name, len(acts))
				}
				seen := map[string]bool{}
				for _, a := range acts {
					a := a.(map[string]any)
					aid, _ := a["id"].(string)
					if !id.MatchString(aid) || seen[aid] || a["label"] == nil || a["label"] == "" {
						t.Errorf("%s: compose action %v", name, a)
					}
					seen[aid] = true
					if st, ok := a["style"]; ok && st != "primary" && st != "plain" {
						t.Errorf("%s: compose action %s has style %v", name, aid, st)
					}
					allowed, fields = "{{input.text}} {{input.align}} {{op_id}}", form("compose action "+aid, a["form"])
					plugin("compose action "+aid, a["plugin"])
				}
			}
		case "action":
			aid, _ := n["action_id"].(string)
			if !id.MatchString(aid) || n["label"] == "" || n["label"] == nil {
				t.Errorf("%s: action %v", name, n)
			}
			allowed, fields = "", form("button "+aid, n["form"])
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
				allowed, fields = "{{item.ref}} {{item.id}} {{op_id}} {{input.text}}", form("action "+aid, a["form"])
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
				if ts, ok := it["title_style"]; ok && ts != "mono" {
					t.Errorf("%s: item %s has title_style %v", name, iid, ts)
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
			if _, ok := n["compose"]; ok {
				t.Errorf("%s: a list with a compose line; the board has the field", name)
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

	// An empty board to write on: nothing is held here while the owner types.
	compose := r.scene("compose")
	board := draftBoard(compose)
	field := board["compose"].(map[string]any)
	if board["id"] != "draft" || board["rows"] != float64(3) || board["cols"] != float64(15) ||
		field["text"] != "" || field["align"] != "left" || field["placeholder"] != "Write a message: 3 lines of 15" {
		t.Fatalf("empty compose: %v", board)
	}
	if got := fmt.Sprint(keys(composeActions(compose))); got != "[discard later save send]" || composeActions(compose)["send"]["style"] != "primary" {
		t.Fatalf("actions: %s", got)
	}
	if strings.TrimSpace(texts(compose)) != "" {
		t.Errorf("an empty draft shows:\n%s", texts(compose))
	}

	// Save and Send give the typed text to the tools, two lines as \n.
	r.boardAction(compose, "save", "taco <3 night", "left", nil)
	if r.board.Sends() != 0 {
		t.Fatal("saving a message sent it")
	}
	r.boardAction(compose, "send", "taco <3\nnight", "center", nil)
	if r.shows() != "TACO ♥ / NIGHT" {
		t.Errorf("board %q", r.shows())
	}
	// A send from a tap empties the draft and says so with a new rev.
	if after := draftBoard(r.scene("compose"))["compose"].(map[string]any); after["rev"] == field["rev"] || after["text"] != "" {
		t.Errorf("after send: rev %v -> %v, text %q", field["rev"], after["rev"], after["text"])
	}

	// The binary is the judge of what fits: the refusal is the reason shown.
	tool, args := boardCall(compose, "send", "this is far too long a message to ever fit on the small board", "left", nil)
	if res := r.call(tap, tool, args); res.OK || !strings.Contains(res.Error, "too long") {
		t.Errorf("too long: %+v", res)
	}

	// Schedule asks for a time and a repeat.
	r.boardAction(compose, "later", "trash day", "left", map[string]string{"at": "06:30", "repeat": "weekdays"})
	if l := list(r.scene("next")); len(titles(l)) != 1 || titles(l)[0] != "TRASH DAY" ||
		l["items"].([]any)[0].(map[string]any)["subtitle"] != "Weekdays at 6:30 AM, until replaced" {
		t.Errorf("scheduled: %v", l["items"])
	}

	// A draft the assistant set is in the field, with real line breaks.
	r.ok(live, "draft_set", `{"text":"rain at 4\\nbring a coat","align":"center"}`)
	compose = r.scene("compose")
	field = draftBoard(compose)["compose"].(map[string]any)
	if field["text"] != "rain at 4\nbring a coat" || field["align"] != "center" {
		t.Errorf("draft field: %v", field)
	}
	if got := texts(compose); !strings.Contains(got, "   RAIN AT 4   \n BRING A COAT  ") {
		t.Errorf("draft board:\n%s", got)
	}
	r.boardAction(compose, "discard", "", "left", nil)
	if after := draftBoard(r.scene("compose"))["compose"].(map[string]any); after["text"] != "" || after["rev"] == field["rev"] {
		t.Errorf("discarded: %v", after)
	}

	// Saved rows: show, edit into the draft, remove.
	l := list(compose)
	if got := strings.Join(titles(l), "|"); got != "BACK SOON|GONE FISHING|TACO ♥ NIGHT" {
		t.Errorf("saved: %s", got)
	}
	if l["items"].([]any)[0].(map[string]any)["title_style"] != "mono" {
		t.Error("saved rows are not board text")
	}
	r.rowAction(l, "show", refOf(l, "GONE FISHING"))
	if r.shows() != "GONE FISHING" {
		t.Errorf("board %q", r.shows())
	}
	r.rowAction(l, "edit", refOf(l, "BACK SOON"))
	if got := texts(r.scene("compose")); !strings.Contains(got, "   BACK SOON   ") {
		t.Errorf("edit:\n%s", got)
	}
	// Save while editing a saved message replaces it, in its place, and
	// Compose is done with it.
	compose = r.scene("compose")
	if draftBoard(compose)["caption"] != "Editing a saved message" {
		t.Errorf("caption: %v", draftBoard(compose)["caption"])
	}
	r.boardAction(compose, "save", "back at 3", "left", nil)
	compose = r.scene("compose")
	if got := strings.Join(titles(list(compose)), "|"); got != "BACK AT 3|GONE FISHING|TACO ♥ NIGHT" {
		t.Errorf("after saving the edit: %s", got)
	}
	if b := draftBoard(compose); b["caption"] != nil || b["compose"].(map[string]any)["text"] != "" {
		t.Errorf("compose after saving the edit: %v", b)
	}
	// Edit on a history line loads its text as a new message: Save adds.
	r.ok(tap, "send", `{"text":"dinner at 7"}`)
	h := list(r.scene("history"))
	r.rowAction(h, "edit", refOf(h, "DINNER AT 7"))
	compose = r.scene("compose")
	if draftBoard(compose)["caption"] != nil {
		t.Errorf("history edit caption: %v", draftBoard(compose)["caption"])
	}
	r.boardAction(compose, "save", "dinner at 8", "left", nil)
	l = list(r.scene("compose"))
	if got := strings.Join(titles(l), "|"); got != "BACK AT 3|GONE FISHING|TACO ♥ NIGHT|DINNER AT 8" {
		t.Errorf("after saving a history edit: %s", got)
	}
	r.rowAction(l, "remove", refOf(l, "DINNER AT 8"))
	r.rowAction(l, "remove", refOf(l, "BACK AT 3"))
	if got := strings.Join(titles(list(r.scene("compose"))), "|"); got != "GONE FISHING|TACO ♥ NIGHT" {
		t.Errorf("after remove: %s", got)
	}
	r.checkAll()
}

func keys(m map[string]map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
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
	if it := row("LIGHTS OUT"); it["badge"] != "Skipped" || !strings.Contains(fmt.Sprint(it["menu"]), "unskip") ||
		fmt.Sprint(it["trailing"]) != "[remove unskip]" {
		t.Errorf("skipped: %v", it)
	}
	r.rowAction(l, "unskip", lights)
	r.rowAction(l, "disable", lights)
	if it := row("LIGHTS OUT"); it["badge"] != "Off" || it["meta"] != nil || !strings.Contains(fmt.Sprint(it["menu"]), "enable") ||
		fmt.Sprint(it["trailing"]) != "[remove enable]" {
		t.Errorf("off: %v", it)
	}
	r.rowAction(l, "enable", lights)
	if it := row("LIGHTS OUT"); it["badge"] != nil || it["meta"] != "10:30 PM" || it["trailing"] != nil {
		t.Errorf("on again: %v", it)
	}

	r.rowAction(l, "show", refOf(l, "GOOD MORNING"))
	if r.shows() != "GOOD MORNING" {
		t.Errorf("board %q", r.shows())
	}

	// Edit loads Compose; saving there changes the item, not the board.
	r.rowAction(l, "edit", refOf(l, "LUNCH"))
	compose := r.scene("compose")
	if b := composeActions(compose); b["save_item"] == nil || b["save"] != nil || b["later"] != nil ||
		draftBoard(compose)["caption"] != "Editing a scheduled message" || draftBoard(compose)["compose"].(map[string]any)["text"] != "lunch" {
		t.Fatalf("editing a scheduled message: %v", draftBoard(compose))
	}
	r.boardAction(compose, "save_item", "lunch <3", "left", nil)
	if row("LUNCH ♥") == nil || r.shows() != "GOOD MORNING" {
		t.Errorf("after save: %v, board %q", titles(list(r.scene("next"))), r.shows())
	}
	// Saved: Compose is empty again and offers Save and Schedule.
	compose = r.scene("compose")
	if b := composeActions(compose); b["save_item"] != nil || b["save"] == nil ||
		draftBoard(compose)["caption"] != nil || draftBoard(compose)["compose"].(map[string]any)["text"] != "" {
		t.Errorf("after saving the edit: %v", draftBoard(compose))
	}

	// Change time and Add ask with a form.
	r.rowForm(l, "retime", lights, map[string]string{"at": "21:45"})
	if it := row("LIGHTS OUT"); it["subtitle"] != "Weekdays at 9:45 PM, until replaced" {
		t.Errorf("retimed: %v", it)
	}
	r.pressForm(r.scene("next"), "add", map[string]string{"text": "tea time", "at": "16:00", "repeat": "weekends"})
	if it := row("TEA TIME"); it == nil || it["subtitle"] != "Weekends at 4 PM, until replaced" || it["title_style"] != "mono" {
		t.Errorf("added: %v", it)
	}
	r.rowAction(l, "remove", refOf(list(r.scene("next")), "TEA TIME"))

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

// switches is the rows of the lists of switches by id, and flipSwitch taps
// one the way Conduit does: the action its row names, with the row's ref.
func switches(root map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	walk(root, func(n map[string]any) {
		if n["type"] != "list" {
			return
		}
		for _, it := range n["items"].([]any) {
			it := it.(map[string]any)
			it["_list"] = n
			out[it["id"].(string)] = it
		}
	})
	return out
}

func (r *rig) flipSwitch(root map[string]any, id string) {
	r.t.Helper()
	it := switches(root)[id]
	if it == nil {
		r.t.Fatalf("no switch %q", id)
	}
	r.rowAction(it["_list"].(map[string]any), it["tap"].(string), it["ref"].(string))
}

func isOn(it map[string]any) bool { return it != nil && it["icon"] == "check" }

func TestJulesView(t *testing.T) {
	r := newRig(t)
	jules := r.scene("jules")
	sw := switches(jules)
	if !isOn(sw["enabled"]) || sw["enabled"]["title"] != "Jules may post" || sw["enabled"]["tap"] != "flip" {
		t.Fatalf("switch: %v", sw["enabled"])
	}
	for id, on := range map[string]bool{"kind_brief": true, "kind_meeting": true, "kind_nudge": false, "kind_alert": true, "kind_idle": false,
		"rate_1": false, "rate_2": true, "rate_4": false, "rate_0": false} {
		if sw[id] == nil || isOn(sw[id]) != on {
			t.Errorf("%s: %v", id, sw[id])
		}
	}
	if got := texts(jules); !strings.Contains(got, "Quiet 10 PM to 7 AM. At most 2 an hour. Never over a held message.") {
		t.Errorf("rules:\n%s", got)
	}

	// The nudge switch lets a nudge through.
	r.refused(unasked, "post", `{"text":"stretch","kind":"nudge"}`, "nudge")
	r.flipSwitch(jules, "kind_nudge")
	r.ok(unasked, "post", `{"text":"stretch","kind":"nudge"}`)
	if r.shows() != "STRETCH" {
		t.Errorf("board %q", r.shows())
	}

	r.flipSwitch(jules, "rate_0")
	jules = r.scene("jules")
	if sw := switches(jules); !isOn(sw["rate_0"]) || isOn(sw["rate_2"]) {
		t.Errorf("rate: %v", sw)
	}
	if got := texts(jules); strings.Contains(got, "At most") && strings.Contains(got, "an hour.") {
		t.Errorf("no limit still says a limit:\n%s", got)
	}

	// Off hides the detail and refuses every post.
	r.flipSwitch(jules, "enabled")
	jules = r.scene("jules")
	if sw, b := switches(jules), buttons(jules); len(sw) != 1 || isOn(sw["enabled"]) || len(b) != 2 || b["quiet"] == nil || b["quiet_off"] == nil {
		t.Errorf("off: %v %v", sw, b)
	}
	// Quiet hours are set with a form that starts from the hours as they are.
	q := buttons(jules)["quiet"]["form"].(map[string]any)["fields"].([]any)
	if q[0].(map[string]any)["default"] != "22:00" || q[1].(map[string]any)["default"] != "07:00" {
		t.Errorf("quiet form: %v", q)
	}
	r.pressForm(jules, "quiet", map[string]string{"from": "21:00", "to": "06:30"})
	if got := texts(r.scene("jules")); !strings.Contains(got, "Quiet 9 PM to 6:30 AM.") {
		t.Errorf("quiet set:\n%s", got)
	}
	r.press(r.scene("jules"), "quiet_off")
	if b := buttons(r.scene("jules")); b["quiet_off"] != nil || b["quiet"] == nil {
		t.Errorf("quiet off: %v", b)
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

	// A message shown by hand says so once; a changed setting is not a
	// line of the tile.
	r.ok(tap, "settings_set", `{"key":"jules.per_hour","value":"2"}`)
	newest := list(r.scene("history"))["items"].([]any)[0].(map[string]any)
	if newest["title"] != "WATER PLANTS" || newest["subtitle"] != "You · Shown" {
		t.Errorf("after a setting: %v", newest)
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
