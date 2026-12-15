package plugin

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jefflaplante/vesta/internal/api"
	"github.com/jefflaplante/vesta/internal/engine"
)

// The views are the board's pages as Conduit home tiles. Each is a scene in
// Conduit's surface vocabulary (its docs/plugins.md and docs/rich-client.md).
// Every button and row action names one of this plugin's own tools, so a
// tap is one `vesta conduit call` with origin tap and no model turn.

func views() []View {
	return []View{
		{Name: engine.ViewBoard, Title: "On the board",
			Description: "What the board shows now, who put it there and until when, with Hold and Clear."},
		{Name: engine.ViewCompose, Title: "Compose",
			Description: "Write a message and send it, and the saved messages."},
		{Name: engine.ViewNext, Title: "Up next",
			Description: "Posts waiting for a hold to end and the scheduled messages by their next run."},
		{Name: engine.ViewJules, Title: "Jules may post",
			Description: "The owner's limits on what the assistant posts unasked: the switch, the kinds, the hourly limit and quiet hours."},
		{Name: engine.ViewHistory, Title: "History",
			Description: "What was shown, by whom, and every post that was refused, held back or dropped, with the reason."},
	}
}

const historyRows = 30

// View draws the named view.
func (p *Plugin) View(name string) (*ViewResult, error) {
	draw := map[string]func(*viewer) map[string]any{
		engine.ViewBoard: (*viewer).board, engine.ViewCompose: (*viewer).compose, engine.ViewNext: (*viewer).next,
		engine.ViewJules: (*viewer).jules, engine.ViewHistory: (*viewer).history,
	}[name]
	if draw == nil {
		return nil, fmt.Errorf("unknown view %q", name)
	}
	limit := 0
	if name == engine.ViewHistory {
		limit = historyRows
	}
	snap, err := p.Engine.Snapshot(limit)
	if err != nil {
		return &ViewResult{OK: false, Error: err.Error()}, nil
	}
	title := ""
	for _, v := range views() {
		if v.Name == name {
			title = v.Title
		}
	}
	res := &ViewResult{OK: true, Title: title, Root: draw(&viewer{e: p.Engine, s: snap})}
	if name == engine.ViewBoard {
		res.Span = 2 // the board reads best at two columns
	}
	return res, nil
}

type viewer struct {
	e *engine.Engine
	s *engine.Snapshot
}

// ─── Small nodes ────────────────────────────────────────────────────────────

func text(value, style string) map[string]any {
	return map[string]any{"type": "text", "value": value, "style": style}
}

func stack(children ...any) map[string]any {
	return map[string]any{"type": "stack", "axis": "v", "gap": 8, "children": children}
}

func row(children ...any) map[string]any {
	return map[string]any{"type": "stack", "axis": "h", "gap": 8, "children": children}
}

// button is an action node that calls one of this plugin's tools.
func button(id, label, tool string, args map[string]any) map[string]any {
	if args == nil {
		args = map[string]any{}
	}
	return map[string]any{"type": "action", "action_id": id, "label": label,
		"plugin": map[string]any{"tool": tool, "args": args}}
}

// switchRow is one row of a list of switches: a check mark when on, and a
// tap runs the list's action named tap with the row's ref.
func switchRow(id, ref, title string, on bool, tap string) map[string]any {
	it := map[string]any{"id": id, "ref": ref, "title": title, "meta": "Off", "tone": "muted", "tap": tap}
	if on {
		it["meta"], it["icon"] = "On", "check"
		delete(it, "tone")
	}
	return it
}

// rowAction is a list action that calls a tool with the row's ref as id.
func rowAction(id, label, icon, tone, tool string, extra map[string]any) map[string]any {
	args := map[string]any{"id": "{{item.ref}}"}
	for k, v := range extra {
		args[k] = v
	}
	return map[string]any{"id": id, "label": label, "icon": icon, "tone": tone, "effect": "keep",
		"plugin": map[string]any{"tool": tool, "args": args}}
}

// The row actions the lists share. Edit loads the message into Compose.
func actShow() map[string]any {
	return rowAction("show", "Show now", "eye", "accent", "show_now", nil)
}

func actEdit() map[string]any {
	a := rowAction("edit", "Edit", "reply", "info", "draft_set", nil)
	a["plugin"] = map[string]any{"tool": "draft_set", "args": map[string]any{"editing_id": "{{item.ref}}"}}
	return a
}

// line is a message as one line of board text.
func (v *viewer) line(msg, align string) string {
	return api.CellsLine(api.LayOut(msg, v.e.Device, align).Cells, v.e.Device)
}

func (v *viewer) rows(cells [][]int) string {
	return strings.Join(api.CellsPlain(cells, v.e.Device), "\n")
}

func clip(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// ─── board ──────────────────────────────────────────────────────────────────

// board is the board itself, as Conduit's flapboard node: the character
// code of every flap, which a client draws and flips. A client that cannot
// is sent the rows as text by the gateway.
func (v *viewer) board() map[string]any {
	st := v.s.State

	caption := "Blank"
	if c := st.Current; c != nil {
		who := engine.AuthorName(c.Post.Author)
		if c.Post.Kind != "" {
			who += " · " + kindNames[c.Post.Kind]
		}
		caption = fmt.Sprintf("%s · since %s · %s", who, v.e.When(v.s.Now, c.ShownAt), v.e.Until(c))
	}
	cols := 0
	if len(v.s.Cells) > 0 {
		cols = len(v.s.Cells[0])
	}
	kids := []any{map[string]any{
		"type": "flapboard", "id": "board", "rows": len(v.s.Cells), "cols": cols,
		"cells": v.s.Cells, "device": v.e.Device, "caption": caption,
	}}

	if st.Hold.On {
		held := "Held"
		if st.Hold.Until != nil {
			held = "Held until " + v.e.When(v.s.Now, *st.Hold.Until)
		}
		if n := len(st.Pending); n > 0 {
			held += " · " + plural(n, "post waiting", "posts waiting")
		}
		kids = append(kids, text(held, "label"),
			row(button("release", "Release", "hold", map[string]any{"on": false}), v.clear()))
	} else {
		kids = append(kids, row(
			button("hold_1h", "Hold 1 hour", "hold", map[string]any{"on": true, "minutes": 60}),
			button("hold_4h", "Hold 4 hours", "hold", map[string]any{"on": true, "minutes": 240}),
			button("hold_7am", "Hold until 7 AM", "hold", map[string]any{"on": true, "until": "07:00"}),
		), row(v.clear()))
	}
	return stack(kids...)
}

func (v *viewer) clear() map[string]any {
	b := button("clear", "Clear", "clear", nil)
	b["confirm"] = "Blank the board?"
	return b
}

// ─── compose ────────────────────────────────────────────────────────────────

// compose is a board to write on and the saved messages. The owner types
// under the board and the client wraps the text as they type; this binary
// lays it out again when a button gives it the text, and refuses what does
// not fit. The draft here is what the assistant or an Edit loaded: the
// client takes it when rev changes.
func (v *viewer) compose() map[string]any {
	d := v.s.State.Draft
	align := d.Align
	if align == "" {
		align = api.AlignLeft
	}
	l := api.LayOut(d.Text, v.e.Device, align)
	msg := map[string]any{"text": "{{input.text}}", "align": "{{input.align}}"}
	action := func(id, label, tool string, args map[string]any) map[string]any {
		return map[string]any{"id": id, "label": label, "plugin": map[string]any{"tool": tool, "args": args}}
	}
	send := action("send", "Send", "send", msg)
	send["style"] = "primary"
	actions := []any{send}
	caption := ""
	if v.isScheduled(d.EditingID) {
		caption = "Editing a scheduled message"
		actions = append(actions, action("save_item", "Save to schedule", "schedule_edit",
			map[string]any{"id": d.EditingID, "text": "{{input.text}}", "align": "{{input.align}}"}))
	} else {
		save := msg
		// Editing a saved message: Save replaces it. Anything else (a
		// history line, new text) is saved as a new message.
		if v.isSaved(d.EditingID) {
			caption = "Editing a saved message"
			save = map[string]any{"id": d.EditingID, "text": "{{input.text}}", "align": "{{input.align}}"}
		}
		actions = append(actions, action("save", "Save", "saved_add", save))
		later := action("later", "Schedule", "schedule_add", map[string]any{
			"text": "{{input.text}}", "align": "{{input.align}}", "at": "{{form.at}}", "repeat": "{{form.repeat}}"})
		later["form"] = scheduleForm("Schedule this message", false)
		actions = append(actions, later)
	}
	actions = append(actions, action("discard", "Discard", "draft_set", map[string]any{"text": ""}))

	cols := 0
	if len(l.Cells) > 0 {
		cols = len(l.Cells[0])
	}
	board := map[string]any{
		"type": "flapboard", "id": "draft", "rows": len(l.Cells), "cols": cols, "cells": l.Cells, "device": v.e.Device,
		"compose": map[string]any{
			"placeholder": fmt.Sprintf("Write a message: %d lines of %d", len(l.Cells), cols),
			// The field holds real line breaks; the tools take the two
			// characters \n.
			"text": strings.ReplaceAll(d.Text, `\n`, "\n"), "align": align, "rev": d.Rev, "actions": actions,
		},
	}
	if caption != "" {
		board["caption"] = caption
	}

	items := []any{}
	for _, m := range v.s.Saved {
		items = append(items, map[string]any{"id": "s" + m.ID, "ref": m.ID, "title": clip(v.line(m.Text, m.Align), 80),
			"title_style": "mono", "icon": "star", "tap": "show", "menu": []string{"show", "edit", "remove"}})
	}
	remove := rowAction("remove", "Remove", "trash", "crit", "saved_remove", nil)
	remove["effect"] = "remove"
	return stack(board, map[string]any{
		"type": "list", "id": "saved", "empty": "No saved messages", "items": items,
		"actions":  []any{actShow(), actEdit(), remove},
		"leading":  []string{"show"},
		"trailing": []string{"remove", "edit"},
	})
}

// scheduleForm asks when a message runs, and for the message too when the
// button is not under a field that holds one.
func scheduleForm(title string, withText bool) map[string]any {
	fields := []any{}
	if withText {
		fields = append(fields, map[string]any{"name": "text", "label": "Message", "kind": "text", "placeholder": "3 lines of 15"})
	}
	fields = append(fields,
		map[string]any{"name": "at", "label": "Time", "kind": "time", "default": "07:00"},
		map[string]any{"name": "repeat", "label": "Repeat", "kind": "choice", "default": engine.RepeatOnce, "options": []any{
			map[string]any{"value": engine.RepeatOnce, "label": "Once"},
			map[string]any{"value": engine.RepeatDaily, "label": "Every day"},
			map[string]any{"value": engine.RepeatWeekdays, "label": "Weekdays"},
			map[string]any{"value": engine.RepeatWeekends, "label": "Weekends"},
		}})
	return map[string]any{"title": title, "fields": fields}
}

func (v *viewer) isSaved(id string) bool {
	for _, m := range v.s.Saved {
		if m.ID == id && id != "" {
			return true
		}
	}
	return false
}

func (v *viewer) isScheduled(id string) bool {
	for _, it := range v.s.Schedule {
		if it.ID == id && id != "" {
			return true
		}
	}
	return false
}

// ─── next ───────────────────────────────────────────────────────────────────

func repeatName(it engine.Item) string {
	switch it.Repeat {
	case engine.RepeatDaily:
		return "Every day"
	case engine.RepeatWeekdays:
		return "Weekdays"
	case engine.RepeatWeekends:
		return "Weekends"
	}
	return "Once"
}

func dwellName(minutes int) string {
	switch {
	case minutes == 0:
		return "until replaced"
	case minutes%60 == 0 && minutes > 60:
		return fmt.Sprintf("for %d hours", minutes/60)
	case minutes == 60:
		return "for 1 hour"
	}
	return fmt.Sprintf("for %d min", minutes)
}

// next is what will reach the board: posts waiting for the hold to end,
// then the scheduled messages by their next run, then those switched off.
func (v *viewer) next() map[string]any {
	var kids []any
	if pend := v.s.State.Pending; len(pend) > 0 {
		lines := make([]string, 0, len(pend))
		for _, p := range pend {
			who := engine.AuthorName(p.Source)
			valid := "until a later one replaces it"
			if p.ValidUntil != nil {
				valid = "if the hold ends by " + v.e.When(v.s.Now, *p.ValidUntil)
			}
			lines = append(lines, fmt.Sprintf("%s: %s (%s)", who, v.line(p.Post.Text, p.Post.Align), valid))
		}
		kids = append(kids, text("Waiting for the hold to end", "label"), text(strings.Join(lines, "\n"), "caption"))
	}

	items := []any{}
	nextRun := map[string]time.Time{}
	add := func(it engine.Item, meta, badge string) {
		item := map[string]any{"id": "i" + it.ID, "ref": it.ID, "title": clip(v.line(it.Text, it.Align), 80),
			"title_style": "mono",
			"subtitle":    repeatName(it) + " at " + clock(it.At) + ", " + dwellName(it.DwellMinutes),
			"icon":        "clock", "tap": "show"}
		if meta != "" {
			item["meta"] = meta
		}
		if badge != "" {
			item["badge"] = badge
		}
		// The swipe offers Skip next only where there is a next run to
		// skip.
		menu := []string{"show", "edit", "retime"}
		switch {
		case !it.Enabled:
			menu = append(menu, "enable")
			item["trailing"] = []string{"remove", "enable"}
		case it.SkipNext:
			menu = append(menu, "unskip", "disable")
			item["trailing"] = []string{"remove", "unskip"}
		default:
			menu = append(menu, "skip", "disable")
		}
		item["menu"] = append(menu, "remove")
		items = append(items, item)
	}
	for _, u := range v.s.Upcoming {
		nextRun[u.Item.ID] = u.At
		badge := ""
		if u.Item.SkipNext {
			badge = "Skipped"
		}
		add(u.Item, v.e.When(v.s.Now, u.At), badge)
	}
	for _, it := range v.s.Schedule {
		if _, ok := nextRun[it.ID]; ok {
			continue
		}
		badge := "Off"
		if it.Enabled {
			badge = "Done"
		}
		add(it, "", badge)
	}
	remove := rowAction("remove", "Remove", "trash", "crit", "schedule_remove", nil)
	remove["effect"], remove["confirm"] = "remove", "Remove this scheduled message?"
	retime := rowAction("retime", "Change time", "clock", "info", "schedule_edit", map[string]any{"at": "{{form.at}}"})
	retime["form"] = map[string]any{"title": "Change the time", "fields": []any{
		map[string]any{"name": "at", "label": "Time", "kind": "time", "default": "07:00"}}}
	addNew := button("add", "Add a scheduled message", "schedule_add",
		map[string]any{"text": "{{form.text}}", "at": "{{form.at}}", "repeat": "{{form.repeat}}"})
	addNew["form"] = scheduleForm("Schedule a message", true)
	kids = append(kids, map[string]any{
		"type": "list", "id": "schedule", "empty": "Nothing scheduled", "items": items,
		"actions": []any{
			actShow(), actEdit(), retime,
			rowAction("skip", "Skip next", "mute", "warn", "schedule_skip", nil),
			rowAction("unskip", "Do not skip", "undo", "neutral", "schedule_skip", map[string]any{"skip": false}),
			rowAction("disable", "Turn off", "mute", "muted", "schedule_edit", map[string]any{"enabled": false}),
			rowAction("enable", "Turn on", "check", "ok", "schedule_edit", map[string]any{"enabled": true}),
			remove,
		},
		"leading":  []string{"show"},
		"trailing": []string{"remove", "skip"},
	}, addNew)
	return stack(kids...)
}

// clock is a stored HH:MM as the owner reads it: 7 AM, 9:30 PM.
func clock(hm string) string {
	t, err := time.Parse("15:04", hm)
	if err != nil {
		return hm
	}
	if t.Minute() == 0 {
		return t.Format("3 PM")
	}
	return t.Format("3:04 PM")
}

// ─── jules ──────────────────────────────────────────────────────────────────

var kindNames = map[string]string{
	"brief": "Morning brief", "meeting": "Next meeting", "nudge": "Journal nudges", "alert": "Alerts", "idle": "Idle lines",
}

// jules is the owner's limits on the assistant's posts. Every control is a
// settings_set call, which works from a tap and never from a model turn.
func (v *viewer) jules() map[string]any {
	s := v.s.State.Settings
	set := func(key string, value any) map[string]any { return map[string]any{"key": key, "value": value} }

	// The switches are rows of a list, so each has room for its name at
	// any tile width: a tap flips one.
	flip := map[string]any{"id": "flip", "label": "Turn on or off", "icon": "check", "tone": "accent", "effect": "keep", "undo": false,
		"plugin": map[string]any{"tool": "settings_set", "args": set("{{item.ref}}", "toggle")}}
	rows := []any{switchRow("enabled", "jules.enabled", "Jules may post", s.Jules.Enabled, "flip")}
	if s.Jules.Enabled {
		for _, k := range engine.Kinds {
			rows = append(rows, switchRow("kind_"+k, "jules.kinds."+k, kindNames[k], s.Jules.Kinds[k], "flip"))
		}
	}
	kids := []any{map[string]any{"type": "list", "id": "limits", "actions": []any{flip}, "items": rows}}

	if s.Jules.Enabled {
		rate := map[string]any{"id": "rate", "label": "Choose", "icon": "check", "tone": "accent", "effect": "keep", "undo": false,
			"plugin": map[string]any{"tool": "settings_set", "args": set("jules.per_hour", "{{item.ref}}")}}
		rates := []any{}
		for _, n := range []int{1, 2, 4, 0} {
			label := fmt.Sprintf("%d an hour", n)
			if n == 0 {
				label = "No limit"
			}
			choice := switchRow(fmt.Sprintf("rate_%d", n), strconv.Itoa(n), label, s.Jules.PerHour == n, "rate")
			delete(choice, "meta") // one of four: the check mark says which
			rates = append(rates, choice)
		}
		kids = append(kids, text("At most", "label"),
			map[string]any{"type": "list", "id": "rate", "actions": []any{rate}, "items": rates})
	}

	var rules []string
	if s.Quiet.From != "" && s.Quiet.To != "" && s.Quiet.From != s.Quiet.To {
		rules = append(rules, fmt.Sprintf("Quiet %s to %s.", clock(s.Quiet.From), clock(s.Quiet.To)))
	} else {
		rules = append(rules, "No quiet hours.")
	}
	if s.Jules.PerHour > 0 {
		rules = append(rules, fmt.Sprintf("At most %d an hour.", s.Jules.PerHour))
	}
	rules = append(rules, "Never over a held message.")
	kids = append(kids, text(strings.Join(rules, " "), "caption"))

	from, to := s.Quiet.From, s.Quiet.To
	quietOn := from != "" && to != "" && from != to
	if !quietOn {
		from, to = "22:00", "07:00"
	}
	quiet := button("quiet", "Set quiet hours", "settings_set", map[string]any{"key": "quiet", "value": "{{form.from}}-{{form.to}}"})
	quiet["form"] = map[string]any{"title": "Quiet hours", "fields": []any{
		map[string]any{"name": "from", "label": "From", "kind": "time", "default": from},
		map[string]any{"name": "to", "label": "To", "kind": "time", "default": to}}}
	controls := []any{quiet}
	if quietOn {
		controls = append(controls, button("quiet_off", "No quiet hours", "settings_set", set("quiet", "off")))
	}
	kids = append(kids, row(controls...))
	return stack(kids...)
}

// ─── history ────────────────────────────────────────────────────────────────

var eventIcons = map[string]string{
	engine.EventShown: "check", engine.EventRefused: "mute", engine.EventHeldBack: "clock", engine.EventDropped: "trash",
	engine.EventSkipped: "mute", engine.EventReverted: "undo", engine.EventCleared: "trash",
	engine.EventHoldOn: "pin", engine.EventHoldOff: "pin", engine.EventSettings: "flag",
	engine.EventReadFailed: "flag",
}

var eventTones = map[string]string{
	engine.EventRefused: "warn", engine.EventReadFailed: "warn", engine.EventDropped: "muted", engine.EventSkipped: "muted", engine.EventHeldBack: "info",
}

// history is the newest lines of the board's history. A line with a message
// can be shown again, edited or saved.
func (v *viewer) history() map[string]any {
	items := []any{}
	for _, ev := range v.s.History {
		// A changed setting is in the history file and `vesta history`;
		// the tile is for what was on the board.
		if ev.Event == engine.EventSettings {
			continue
		}
		// Conduit wants a ref on every row of a list whose actions use one.
		item := map[string]any{"id": "h" + ev.ID, "ref": ev.ID, "meta": v.e.When(v.s.Now, ev.At)}
		if icon := eventIcons[ev.Event]; icon != "" {
			item["icon"] = icon
		}
		if tone := eventTones[ev.Event]; tone != "" {
			item["tone"] = tone
		}
		if ev.Post != nil {
			item["title"] = clip(v.line(ev.Post.Text, ev.Post.Align), 80)
			item["title_style"] = "mono"
			item["subtitle"] = clip(v.what(ev), 160)
			item["menu"] = []string{"show", "edit"}
		} else {
			// A line with no message offers nothing.
			item["title"] = clip(v.e.EventLine(ev), 160)
			item["trailing"] = []string{}
		}
		items = append(items, item)
	}
	return map[string]any{
		"type": "list", "id": "history", "empty": "Nothing yet", "items": items,
		"actions":  []any{actShow(), actEdit()},
		"trailing": []string{"show", "edit"},
	}
}

// what says what happened to a post, without repeating its text.
func (v *viewer) what(ev engine.Event) string {
	who := engine.AuthorName(ev.Post.Author)
	if ev.Post.Kind != "" {
		who += " · " + kindNames[ev.Post.Kind]
	}
	verb := map[string]string{
		engine.EventShown: "Shown", engine.EventRefused: "Refused", engine.EventHeldBack: "Waiting for the hold",
		engine.EventDropped: "Dropped", engine.EventSkipped: "Skipped", engine.EventReverted: "Ended",
	}[ev.Event]
	if verb == "" {
		verb = ev.Event
	}
	s := who + " · " + verb
	if ev.Reason != "" && ev.Reason != engine.ReasonShownNow {
		s += ": " + ev.Reason
	}
	return s
}
