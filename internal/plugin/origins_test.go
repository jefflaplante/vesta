package plugin

import (
	"strings"
	"testing"

	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
)

// originTable is who may call each tool. The columns are the five origins,
// with the agent split into a turn the owner is in and one nobody is in.
// It was confirmed against the plugin before the SDK, which read every
// origin itself; the one change is paths from the timer (the SDK's built-in
// paths tool has no origin list, and the timer only ever runs tick).
var originTable = []struct {
	tool, args string
	// agentLive, agent, tap, cli, device, timer
	allowed [6]bool
}{
	{"show", `{}`, [6]bool{true, true, true, true, true, false}},
	{"preview", `{"text":"hi"}`, [6]bool{true, true, true, true, true, false}},
	{"send", `{"text":"hi"}`, [6]bool{true, true, true, true, true, false}},
	{"post", `{"text":"hi","kind":"alert"}`, [6]bool{true, true, true, true, true, false}},
	{"clear", `{}`, [6]bool{true, false, true, true, false, false}},
	{"hold", `{"on":false}`, [6]bool{true, false, true, true, false, false}},
	{"show_now", `{"id":"abcdef12"}`, [6]bool{true, false, true, true, false, false}},
	{"schedule_add", `{"text":"hi","at":"07:00"}`, [6]bool{true, false, true, true, false, false}},
	{"schedule_edit", `{"id":"abcdef12"}`, [6]bool{true, false, true, true, false, false}},
	{"schedule_remove", `{"id":"abcdef12"}`, [6]bool{true, false, true, true, false, false}},
	{"schedule_skip", `{"id":"abcdef12"}`, [6]bool{true, false, true, true, false, false}},
	{"schedule_list", `{}`, [6]bool{true, true, true, true, true, false}},
	{"saved_add", `{"text":"hi"}`, [6]bool{true, true, true, true, true, false}},
	{"saved_remove", `{"id":"abcdef12"}`, [6]bool{true, false, true, true, false, false}},
	{"saved_list", `{}`, [6]bool{true, true, true, true, true, false}},
	{"history", `{}`, [6]bool{true, true, true, true, true, false}},
	{"draft_set", `{"text":"hi"}`, [6]bool{true, true, true, true, true, false}},
	{"settings_set", `{"key":"jules.per_hour","value":3}`, [6]bool{false, false, true, true, false, false}},
	{"paths", `{}`, [6]bool{true, true, true, true, true, true}},
	{"tick", `{}`, [6]bool{true, true, true, true, true, true}},
}

// originRefused reports whether a call was turned down for who made it,
// not for what it asked.
func originRefused(err string) bool {
	for _, s := range []string{"the owner's", "may not be called from origin"} {
		if strings.Contains(err, s) {
			return true
		}
	}
	return false
}

func TestOriginTable(t *testing.T) {
	contexts := []protocol.CallContext{live, unasked, tap, {Origin: "cli", Principal: "owner"}, device, timer}
	names := []string{"agent (live)", "agent", "tap", "cli", "device", "timer"}
	seen := map[string]bool{}
	for _, row := range originTable {
		seen[row.tool] = true
		for i, ctx := range contexts {
			r := newRig(t)
			res := r.call(ctx, row.tool, row.args)
			got := res.OK || !originRefused(res.Error)
			if got != row.allowed[i] {
				t.Errorf("%s from %s: allowed %v, want %v (%+v)", row.tool, names[i], got, row.allowed[i], res)
			}
		}
	}
	for _, tool := range newRig(t).p.Manifest().Tools {
		if !seen[tool.Name] {
			t.Errorf("tool %s is not in the table", tool.Name)
		}
	}
}
