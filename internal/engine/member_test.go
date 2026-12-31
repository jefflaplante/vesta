package engine

import (
	"os"
	"strings"
	"testing"
	"time"
)

var (
	alice = Caller{Origin: OriginAgent, Interactive: true, Member: "m_alice"}
	bob   = Caller{Origin: OriginAgent, Interactive: true, Member: "m_bob"}
)

func TestAMemberPostsInTheirOwnName(t *testing.T) {
	r := newRig(t)
	r.must(r.e.Send(tap, SendArgs{Text: "HELLO"}))
	res := r.must(r.e.Send(alice, SendArgs{Text: "TACOS AT 6"}))
	if !strings.Contains(res.Content, "as from Alice") || r.shown() != "TACOS AT 6" {
		t.Errorf("%s; board %q", res.Content, r.shown())
	}
	for _, c := range []struct {
		who  Caller
		want string
	}{{tap, "by Alice"}, {bob, "by Alice"}, {alice, "by You"}} {
		if got := r.must(r.e.For(c.who).Show()).Content; !strings.Contains(got, c.want) {
			t.Errorf("%+v reads %q", c.who, got)
		}
		if got := r.must(r.e.For(c.who).History(1)).Content; !strings.Contains(got, strings.TrimPrefix(c.want, "by ")+" showed") {
			t.Errorf("%+v reads history %q", c.who, got)
		}
	}
	// It goes away by itself, and the owner's message is back.
	r.advance(MemberDwellMinutes * time.Minute)
	r.must(r.e.Tick(timer))
	if r.shown() != "HELLO" {
		t.Errorf("an hour later: %q", r.shown())
	}
	if got := r.must(r.e.For(alice).Show()).Content; !strings.Contains(got, "by The owner") {
		t.Errorf("the owner's, to a member: %q", got)
	}
	r.e.OwnerName = "Jo"
	if got := r.must(r.e.For(alice).Show()).Content; !strings.Contains(got, "by Jo") {
		t.Errorf("the owner's name: %q", got)
	}
}

func TestAMembersLimits(t *testing.T) {
	r := newRig(t)
	long := MemberDwellMinutes + 1
	r.refused(r.e.Send(alice, SendArgs{Text: "HI", DwellMinutes: &long}))
	r.refused(r.e.Send(Caller{Origin: OriginAgent, Member: "m_alice"}, SendArgs{Text: "HI"}))
	for range DefaultMemberPerHour - 1 {
		r.must(r.e.Send(alice, SendArgs{Text: "HI"}))
	}
	// post is no way around, and one that waits counts.
	r.must(r.e.SetHold(tap, HoldArgs{On: true}))
	if res := r.must(r.e.Post(alice, SendArgs{Text: "WAITS", Kind: "alert"})); !strings.Contains(res.Content, "holding the board") {
		t.Errorf("held: %s", res.Content)
	}
	if why := r.refused(r.e.Send(alice, SendArgs{Text: "HI"})); !strings.Contains(why, "limit of 3") {
		t.Error(why)
	}
	r.must(r.e.Send(bob, SendArgs{Text: "MINE"})) // a count of his own
	r.must(r.e.SetHold(tap, HoldArgs{On: false}))
	if r.shown() != "MINE" {
		t.Errorf("after the hold: %q", r.shown())
	}
	r.advance(time.Hour)
	r.must(r.e.Send(alice, SendArgs{Text: "AGAIN"}))

	r.at("23:00")
	if why := r.refused(r.e.Send(bob, SendArgs{Text: "LATE"})); !strings.Contains(why, "quiet hours") {
		t.Error(why)
	}
	r.at("12:00")
	r.must(r.e.SetSetting(cli, "members.per_hour", "0"))
	if why := r.refused(r.e.Send(bob, SendArgs{Text: "HI"})); !strings.Contains(why, "turned household members") {
		t.Error(why)
	}
	if len(r.state().Rate.JulesShown) != 0 {
		t.Error("counted as the assistant's")
	}
}

func TestTheRestIsNotAMembers(t *testing.T) {
	r := newRig(t)
	id := r.must(r.e.SaveMessage(tap, "HOME", "", "")).Data.(map[string]any)["id"].(string)
	at, text := "18:00", "HI"
	for name, do := range map[string]func(c Caller) (*Result, error){
		"clear":    r.e.Clear,
		"hold":     func(c Caller) (*Result, error) { return r.e.SetHold(c, HoldArgs{On: true}) },
		"show_now": func(c Caller) (*Result, error) { return r.e.ShowNow(c, id) },
		"schedule": func(c Caller) (*Result, error) { return r.e.AddItem(c, ItemArgs{Text: &text, At: &at}) },
		"save":     func(c Caller) (*Result, error) { return r.e.SaveMessage(c, "X", "", id) },
		"unsave":   func(c Caller) (*Result, error) { return r.e.RemoveSaved(c, id) },
		"draft":    func(c Caller) (*Result, error) { return r.e.SetDraft(c, "X", "", "") },
		"setting":  func(c Caller) (*Result, error) { return r.e.SetSetting(c, "members.per_hour", "9") },
	} {
		for _, origin := range []string{OriginAgent, OriginTap, OriginCLI} {
			c := alice
			c.Origin = origin
			t.Log(name, origin, r.refused(do(c)))
		}
	}
}

// A state from before members could post has the default limit, not none.
func TestAnOlderStateLetsMembersPost(t *testing.T) {
	r := newRig(t)
	if err := os.WriteFile(r.e.path(StateFile), []byte(`{"version":1,"settings":{"jules":{"enabled":true},"hold_minutes":60}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.must(r.e.Send(alice, SendArgs{Text: "HI"}))
}
