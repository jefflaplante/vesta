package tools

import (
	"github.com/jefflaplante/vesta/internal/engine"
)

var (
	propText  = Prop{Name: "text", Type: "string", Desc: `The message. Upper case letters, digits and !@#$()*-+&=;:'"%,./? only; \n starts a new line; {red} {orange} {yellow} {green} {blue} {violet} {white} are colored flaps and <3 is a heart.`}
	propAlign = Prop{Name: "align", Type: "string", Desc: "left (default) or center.", Enum: []string{"left", "center"}}
	propDwell = Prop{Name: "dwell_minutes", Type: "integer", Desc: "How long it stays, in minutes; 0 means until something replaces it."}
	propAfter = Prop{Name: "after", Type: "string", Desc: "What the board shows when the time is up: previous (default, the message before) or blank.", Enum: []string{"previous", "blank"}}
	propID    = Prop{Name: "id", Type: "string", Desc: "An id as the tools print it (8 characters)."}
)

var scheduleProps = []Prop{
	propText, propAlign, propDwell, propAfter,
	{Name: "at", Type: "string", Desc: "The time, 24-hour HH:MM, in the owner's zone."},
	{Name: "repeat", Type: "string", Desc: "once (default), daily, weekdays or weekends.", Enum: []string{"once", "daily", "weekdays", "weekends"}},
	{Name: "date", Type: "string", Desc: "For once: the day, YYYY-MM-DD. Default: the next time the clock shows `at`."},
	{Name: "if_held", Type: "string", Desc: "What a run does when the board is held: wait (default; shown when the hold ends if still current) or skip.", Enum: []string{"wait", "skip"}},
	{Name: "enabled", Type: "boolean", Desc: "false keeps the item without running it."},
}

func itemArgs(a Args) engine.ItemArgs {
	return engine.ItemArgs{
		Text: a.StrPtr("text"), Align: a.StrPtr("align"), DwellMinutes: a.IntPtr("dwell_minutes"), After: a.StrPtr("after"),
		At: a.StrPtr("at"), Repeat: a.StrPtr("repeat"), Date: a.StrPtr("date"), IfHeld: a.StrPtr("if_held"), Enabled: a.BoolPtr("enabled"),
	}
}

var everyView = []string{engine.ViewBoard, engine.ViewCompose, engine.ViewNext, engine.ViewJules, engine.ViewHistory}

// All returns every tool, in the order the manifest lists them.
func All() []Tool {
	return []Tool{
		{
			Name: "show", Desc: "What the board shows now: the message, who put it there, until when, whether it is held, and the next three scheduled messages.",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) { return e.Show() },
		},
		{
			Name: "preview", Desc: "Lay a message out without sending it: the rows as the board would show them, how many flaps it uses and whether it fits. Call it before send or post.",
			Props: []Prop{propText, propAlign}, Required: []string{"text"}, Positional: "text",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.Preview(a.Str("text"), a.Str("align"))
			},
		},
		{
			Name: "send", Desc: "Put a message on the board for the owner, who asked for it in this conversation. It always goes through. In a turn the owner is not in it is treated as post, kind alert.",
			Write: true, Changes: everyView,
			Props: []Prop{propText, propAlign, propDwell, propAfter}, Required: []string{"text"}, Positional: "text",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.Send(c, engine.SendArgs{Text: a.Str("text"), Align: a.Str("align"), DwellMinutes: a.IntPtr("dwell_minutes"), After: a.Str("after")})
			},
		},
		{
			Name: "post", Desc: "Put a message on the board unasked, as the assistant. The owner's settings decide: it is refused when posts or this kind are off, in quiet hours or over the hourly limit, and it waits when the board is held. A refusal is final.",
			Write: true, Changes: everyView,
			Props: []Prop{propText,
				{Name: "kind", Type: "string", Desc: "What the post is: brief (morning brief), meeting (next meeting), nudge (journal nudge), alert (urgent) or idle (a line for a blank board).", Enum: engine.Kinds},
				propAlign,
				{Name: "dwell_minutes", Type: "integer", Desc: "How long it stays, in minutes (default 15); 0 means until something replaces it."},
				propAfter,
				{Name: "valid_minutes", Type: "integer", Desc: "How long the post is still worth showing if the board is held (default: dwell_minutes)."},
			},
			Required: []string{"text", "kind"}, Positional: "text",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.Post(c, engine.SendArgs{Text: a.Str("text"), Kind: a.Str("kind"), Align: a.Str("align"), DwellMinutes: a.IntPtr("dwell_minutes"), After: a.Str("after"), ValidMinutes: a.IntPtr("valid_minutes")})
			},
		},
		{
			Name: "clear", Desc: "Blank the board. The owner's only.",
			Write: true, Changes: everyView,
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) { return e.Clear(c) },
		},
		{
			Name: "hold", Desc: "Hold the board: nothing scheduled and nothing from the assistant replaces it until the hold ends. Every hold ends by itself. The owner's only.",
			Write: true, Changes: everyView,
			Props: []Prop{
				{Name: "on", Type: "boolean", Desc: "true to hold, false to end the hold."},
				{Name: "minutes", Type: "integer", Desc: "How long, 1 to 1440 (default: the owner's setting, 240)."},
				{Name: "until", Type: "string", Desc: "Instead of minutes: hold until the clock next shows this time, HH:MM."},
			},
			Required: []string{"on"},
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				on := a.BoolPtr("on")
				return e.SetHold(c, engine.HoldArgs{On: *on, Minutes: a.Int("minutes"), Until: a.Str("until")})
			},
		},
		{
			Name: "show_now", Desc: "Show a scheduled message, a saved message or a message from the history right now. The owner's only.",
			Write: true, Changes: everyView,
			Props: []Prop{propID}, Required: []string{"id"}, Positional: "id",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.ShowNow(c, a.Str("id"))
			},
		},
		{
			Name: "schedule_add", Desc: "Schedule a message. The owner's only.",
			Write: true, Changes: everyView,
			Props: scheduleProps, Required: []string{"text", "at"}, Positional: "text",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.AddItem(c, itemArgs(a))
			},
		},
		{
			Name: "schedule_edit", Desc: "Change a scheduled message; give only what changes. The owner's only.",
			Write: true, Changes: everyView,
			Props: append([]Prop{propID}, scheduleProps...), Required: []string{"id"}, Positional: "id",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.EditItem(c, a.Str("id"), itemArgs(a))
			},
		},
		{
			Name: "schedule_remove", Desc: "Remove a scheduled message. The owner's only.",
			Write: true, Changes: everyView,
			Props: []Prop{propID}, Required: []string{"id"}, Positional: "id",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.RemoveItem(c, a.Str("id"))
			},
		},
		{
			Name: "schedule_skip", Desc: "Skip the next run of a scheduled message, and only that run. The owner's only.",
			Write: true, Changes: everyView,
			Props:    []Prop{propID, {Name: "skip", Type: "boolean", Desc: "false takes the skip back (default true)."}},
			Required: []string{"id"}, Positional: "id",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				skip := true
				if b := a.BoolPtr("skip"); b != nil {
					skip = *b
				}
				return e.SkipItem(c, a.Str("id"), skip)
			},
		},
		{
			Name: "schedule_list", Desc: "The scheduled messages, with ids.",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) { return e.ListSchedule() },
		},
		{
			Name: "saved_add", Desc: "Keep a message to show again later. With the id of a saved message, replace that one.",
			Write: true, Changes: []string{engine.ViewCompose},
			Props: []Prop{propText, propAlign, propID}, Required: []string{"text"}, Positional: "text",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.SaveMessage(c, a.Str("text"), a.Str("align"), a.Str("id"))
			},
		},
		{
			Name: "saved_remove", Desc: "Remove a saved message. The owner's only.",
			Write: true, Changes: []string{engine.ViewCompose},
			Props: []Prop{propID}, Required: []string{"id"}, Positional: "id",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.RemoveSaved(c, a.Str("id"))
			},
		},
		{
			Name: "saved_list", Desc: "The saved messages, with ids.",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) { return e.ListSaved() },
		},
		{
			Name: "history", Desc: "What happened on the board, newest first: what was shown, by whom, and every post that was refused, held back or dropped, with the reason.",
			Props: []Prop{{Name: "limit", Type: "integer", Desc: "How many lines (default 20, at most 200)."}},
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.History(a.Int("limit"))
			},
		},
		{
			Name: "draft_set", Desc: "Put text in the owner's Compose field for them to look at and send. With editing_id and no text it loads that scheduled message, saved message or history line.",
			Write: true, Changes: []string{engine.ViewCompose},
			Props:      []Prop{propText, propAlign, {Name: "editing_id", Type: "string", Desc: "The id of the message being edited."}},
			Positional: "text",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.SetDraft(c, a.Str("text"), a.Str("align"), a.Str("editing_id"))
			},
		},
		{
			Name: "settings_set", Desc: "Change one of the owner's settings. It works from a tap or the command line only: the assistant cannot change its own limits.",
			Write: true, Changes: everyView,
			Props: []Prop{
				{Name: "key", Type: "string", Desc: "jules.enabled, jules.kinds.<kind>, jules.per_hour (0 = no limit), quiet (HH:MM-HH:MM or off), quiet.from, quiet.to, hold_minutes, read_every_minutes (0 = never)."},
				{Name: "value", Type: "scalar", Desc: "The new value. on, off or toggle for a switch."},
			},
			Required: []string{"key", "value"}, Positional: "key",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.SetSetting(c, a.Str("key"), a.Str("value"))
			},
		},
		{
			Name: "paths", Desc: "Where vesta keeps its files and what chose each place: the config file, the state directory and its files, the API mode, whether the tokens are set (never their values), the environment variables consulted, and any second state directory found on the machine. For checking that the command line and the plugin use one config and one state. Reads only.",
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				r := PathsReport()
				return &engine.Result{Content: r.Text(), Data: r}, nil
			},
		},
		{
			Name: "tick", Desc: "The board's clock, run by the gateway's timer about once a minute: ends holds and dwells whose time is up, fires scheduled messages, reads the board back. You never need to call it.",
			Write: true, Changes: everyView,
			Run: func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) { return e.Tick(c) },
		},
	}
}
