package plugin

import (
	"strings"
	"testing"

	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
)

func TestAMemberThroughTheSharedPlugin(t *testing.T) {
	r := newRig(t)
	alice := protocol.CallContext{Origin: "agent", Principal: "m_alice", Interactive: yes()}
	r.ok(alice, "send", `{"text":"TACOS AT 6"}`)
	if got := r.ok(live, "show", `{}`).Content; !strings.Contains(got, "by Alice") {
		t.Errorf("show to the owner: %s", got)
	}
	for tool, args := range map[string]string{"clear": `{}`, "hold": `{"on":true}`, "draft_set": `{"text":"X"}`, "settings_set": `{"key":"members.per_hour","value":"9"}`} {
		if res := r.call(alice, tool, args); res.OK {
			t.Errorf("a member did %s", tool)
		}
	}
	// A device of theirs is no owner's either.
	if res := r.call(protocol.CallContext{Origin: "device", Principal: "m_alice"}, "clear", `{}`); res.OK {
		t.Error("a member's device cleared the board")
	}
}
