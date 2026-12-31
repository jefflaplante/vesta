package plugin

import (
	sdk "github.com/jefflaplante/aegis-plugin-sdk/plugin"
	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
	"github.com/jefflaplante/aegis-plugin-sdk/schema"
	"github.com/jefflaplante/vesta/internal/engine"
)

// Who may call a tool. The SDK refuses the rest before a tool runs. The
// owner's own tools are also offered to the agent: the engine lets a turn
// the owner is in through and refuses one nobody is in.
var (
	// notTimer is everyone but the gateway's timer, which runs tick only.
	notTimer = []string{protocol.OriginAgent, protocol.OriginTap, protocol.OriginCLI, protocol.OriginDevice}
	// owners are the owner's hand: a tap, the command line, and a turn the
	// owner is in (the engine's check).
	owners = sdk.Readers
)

var (
	propText  = schema.String(`3 lines of 15 flaps: capitals, digits, common punctuation; \n, {red} and the other colors, <3.`)
	propAlign = schema.String("Default left.", "left", "center")
	propDwell = schema.Integer("0: until something replaces it.")
	propAfter = schema.String("Shown when its time is up. Default previous.", "previous", "blank")
	propID    = schema.String("")
)

// scalar is a value that is text, a number or true/false, read as text.
func scalar(desc string) map[string]any {
	return map[string]any{"type": []string{"string", "boolean", "number"}, "description": desc}
}

// scheduleProps are the arguments of a scheduled message, with more.
func scheduleProps(more map[string]any) map[string]any {
	p := map[string]any{
		"text": propText, "align": propAlign, "dwell_minutes": propDwell, "after": propAfter,
		"at":      schema.String("24-hour HH:MM."),
		"repeat":  schema.String("Which days it runs. A new one runs once only unless this is given.", "once", "daily", "weekdays", "weekends"),
		"date":    schema.String("For once: YYYY-MM-DD. Default: the next `at`."),
		"if_held": schema.String("wait (default): shown when the hold ends, if still current.", "wait", "skip"),
		"enabled": schema.Boolean("false keeps it without running it."),
	}
	for k, v := range more {
		p[k] = v
	}
	return p
}

func itemArgs(a Args) engine.ItemArgs {
	return engine.ItemArgs{
		Text: a.StrPtr("text"), Align: a.StrPtr("align"), DwellMinutes: a.IntPtr("dwell_minutes"), After: a.StrPtr("after"),
		At: a.StrPtr("at"), Repeat: a.StrPtr("repeat"), Date: a.StrPtr("date"), IfHeld: a.StrPtr("if_held"), Enabled: a.BoolPtr("enabled"),
	}
}

var everyView = []string{engine.ViewBoard, engine.ViewCompose, engine.ViewNext, engine.ViewJules, engine.ViewHistory}

// tools are every tool, in the order the manifest lists them. The SDK adds
// `paths`.
func (v *vesta) tools() []sdk.Tool {
	return []sdk.Tool{
		{
			Name: "show", Description: "What the board shows now, who put it there, until when, whether it is held, and the next three scheduled messages.",
			Effect: sdk.Read, Origins: notTimer,
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) { return e.Show() }),
		},
		{
			Name: "preview", Description: "Lay a message out without sending it: the rows as the board would show them and whether it fits. Call it before send or post.",
			Effect: sdk.Read, Origins: notTimer, Arg: "text",
			Input: schema.Object(map[string]any{"text": propText, "align": propAlign}, "text"),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.Preview(a.Str("text"), a.Str("align"))
			}),
		},
		{
			Name: "send", Description: "Put a message on the board that the person asked for in this conversation. The owner's always goes through; a household member's shows their name, stays at most an hour, and may wait or be refused. In a turn nobody is in, it is treated as post, kind alert.",
			Effect: sdk.Write, Changes: everyView, Origins: notTimer, Arg: "text",
			Input: schema.Object(map[string]any{"text": propText, "align": propAlign, "dwell_minutes": propDwell, "after": propAfter}, "text"),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.Send(c, engine.SendArgs{Text: a.Str("text"), Align: a.Str("align"), DwellMinutes: a.IntPtr("dwell_minutes"), After: a.Str("after")})
			}),
		},
		{
			Name: "post", Description: "Put a message on the board that nobody asked for just now. The owner's settings decide: refused when posts or this kind are off, in quiet hours or over the hourly limit; it waits while the board is held. A refusal is final.",
			Effect: sdk.Write, Changes: everyView, Origins: notTimer, Arg: "text",
			Input: schema.Object(map[string]any{
				"text":          propText,
				"kind":          schema.String("brief: morning brief; meeting: the next one; nudge: journal; alert: urgent; idle: a line for a blank board.", engine.Kinds...),
				"align":         propAlign,
				"dwell_minutes": schema.Integer("Default 15; 0: until something replaces it."),
				"after":         propAfter,
				"valid_minutes": schema.Integer("How long it is worth showing after a hold. Default dwell_minutes."),
			}, "text", "kind"),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.Post(c, engine.SendArgs{Text: a.Str("text"), Kind: a.Str("kind"), Align: a.Str("align"), DwellMinutes: a.IntPtr("dwell_minutes"), After: a.Str("after"), ValidMinutes: a.IntPtr("valid_minutes")})
			}),
		},
		{
			Name: "clear", Description: "Blank the board. The owner's only.",
			Effect: sdk.Write, Changes: everyView, Origins: owners,
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) { return e.Clear(c) }),
		},
		{
			Name: "hold", Description: "Hold the board: nothing scheduled and nothing of yours replaces it until the hold ends. The owner's only.",
			Effect: sdk.Write, Changes: everyView, Origins: owners,
			Input: schema.Object(map[string]any{
				"on":      schema.Boolean("false ends the hold."),
				"minutes": schema.Integer("1 to 1440. Default: the owner's setting."),
				"until":   schema.String("Instead of minutes: HH:MM."),
			}, "on"),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				on := a.BoolPtr("on")
				return e.SetHold(c, engine.HoldArgs{On: *on, Minutes: a.Int("minutes"), Until: a.Str("until")})
			}),
		},
		{
			Name: "show_now", Description: "Show a scheduled, saved or past message right now. The owner's only.",
			Effect: sdk.Write, Changes: everyView, Origins: owners, Arg: "id",
			Input: schema.Object(map[string]any{"id": propID}, "id"),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.ShowNow(c, a.Str("id"))
			}),
		},
		{
			Name: "schedule_add", Description: "Schedule a message. The owner's only.",
			Effect: sdk.Write, Changes: everyView, Origins: owners, Arg: "text",
			Input: schema.Object(scheduleProps(nil), "text", "at"),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.AddItem(c, itemArgs(a))
			}),
		},
		{
			Name: "schedule_edit", Description: "Change a scheduled message; give only what changes. The owner's only.",
			Effect: sdk.Write, Changes: everyView, Origins: owners, Arg: "id",
			Input: schema.Object(scheduleProps(map[string]any{"id": propID}), "id"),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.EditItem(c, a.Str("id"), itemArgs(a))
			}),
		},
		{
			Name: "schedule_remove", Description: "Remove a scheduled message. The owner's only.",
			Effect: sdk.Write, Changes: everyView, Origins: owners, Arg: "id",
			Input: schema.Object(map[string]any{"id": propID}, "id"),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.RemoveItem(c, a.Str("id"))
			}),
		},
		{
			Name: "schedule_skip", Description: "Skip only the next run of a scheduled message. The owner's only.",
			Effect: sdk.Write, Changes: everyView, Origins: owners, Arg: "id",
			Input: schema.Object(map[string]any{"id": propID, "skip": schema.Boolean("false takes the skip back.")}, "id"),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				skip := true
				if b := a.BoolPtr("skip"); b != nil {
					skip = *b
				}
				return e.SkipItem(c, a.Str("id"), skip)
			}),
		},
		{
			Name: "schedule_list", Description: "The scheduled messages, with ids.",
			Effect: sdk.Read, Origins: notTimer,
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) { return e.ListSchedule() }),
		},
		{
			Name: "saved_add", Description: "Keep a message to show again later. With a saved message's id, replace it.",
			Effect: sdk.Write, Changes: []string{engine.ViewCompose}, Origins: notTimer, Arg: "text",
			Input: schema.Object(map[string]any{"text": propText, "align": propAlign, "id": propID}, "text"),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.SaveMessage(c, a.Str("text"), a.Str("align"), a.Str("id"))
			}),
		},
		{
			Name: "saved_remove", Description: "Remove a saved message. The owner's only.",
			Effect: sdk.Write, Changes: []string{engine.ViewCompose}, Origins: owners, Arg: "id",
			Input: schema.Object(map[string]any{"id": propID}, "id"),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.RemoveSaved(c, a.Str("id"))
			}),
		},
		{
			Name: "saved_list", Description: "The saved messages, with ids.",
			Effect: sdk.Read, Origins: notTimer,
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) { return e.ListSaved() }),
		},
		{
			Name: "history", Description: "What was shown and by whom, newest first, and every post refused, held back or dropped, with the reason.",
			Effect: sdk.Read, Origins: notTimer,
			Input: schema.Object(map[string]any{"limit": schema.Integer("Default 20, at most 200.")}),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.History(a.Int("limit"))
			}),
		},
		{
			Name: "draft_set", Description: "Put text in the owner's Compose field for them to look at and send; sends nothing. With editing_id and no text it loads that message.",
			Effect: sdk.Write, Changes: []string{engine.ViewCompose}, Origins: notTimer, Arg: "text",
			Input: schema.Object(map[string]any{"text": propText, "align": propAlign, "editing_id": schema.String("")}),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.SetDraft(c, a.Str("text"), a.Str("align"), a.Str("editing_id"))
			}),
		},
		{
			Name: "settings_set", Description: "Change one of the owner's settings. It works from a tap or the command line only: the assistant cannot change its own limits.",
			Effect: sdk.Write, Changes: everyView, Origins: sdk.OwnerOnly, Arg: "key",
			Input: schema.Object(map[string]any{
				"key":   schema.String("jules.enabled, jules.kinds.<kind>, jules.per_hour (0 = no limit), members.per_hour (messages per household member, 0 = none), quiet (HH:MM-HH:MM or off), quiet.from, quiet.to, hold_minutes, read_every_minutes (0 = never)."),
				"value": scalar("The new value. on, off or toggle for a switch."),
			}, "key", "value"),
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) {
				return e.SetSetting(c, a.Str("key"), a.Str("value"))
			}),
		},
		{
			Name: "tick", Description: "The board's clock, run by the gateway's timer. You never need to call it.",
			Effect: sdk.Write, Changes: everyView, Origins: sdk.Anyone,
			Run: v.run(func(e *engine.Engine, c engine.Caller, a Args) (*engine.Result, error) { return e.Tick(c) }),
		},
	}
}
