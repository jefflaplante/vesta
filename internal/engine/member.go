package engine

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// A household member may read the board, and post on it when the owner
// lists `send` in the gateway's entry (Conduit's `member_tools`). A
// member's message carries their name in every list, waits for a hold and
// for nothing else, keeps out of the quiet hours, goes away by itself and
// counts against a limit of its own per person. All the rest of the board
// is the owner's.

const (
	memberPrefix = "m_"
	// MemberDwellMinutes is the longest a member's message stays, and how
	// long it stays when they do not say.
	MemberDwellMinutes = 60
	// DefaultMemberPerHour is how many messages each member may put up in an
	// hour until the owner says otherwise.
	DefaultMemberPerHour = 3
)

// MemberSettings are the owner's limits on household members' messages.
type MemberSettings struct {
	// PerHour is the most messages one member puts up in any hour; 0 is
	// none at all.
	PerHour int `json:"per_hour"`
}

// For is the engine as c reads it: the names in what it says are chosen
// for them.
func (e *Engine) For(c Caller) *Engine {
	out := *e
	out.reader = c.Member
	return &out
}

// memberName is a member's name from their principal: m_alice is Alice.
func memberName(principal string) string {
	name := strings.NewReplacer("-", " ", "_", " ").Replace(strings.TrimPrefix(principal, memberPrefix))
	r, n := utf8.DecodeRuneInString(name)
	if n == 0 {
		return "A member"
	}
	return string(unicode.ToUpper(r)) + name[n:]
}

func isMember(author string) bool { return strings.HasPrefix(author, memberPrefix) }

// AuthorName is how an author is named to whoever is reading.
func (e *Engine) AuthorName(author string) string {
	switch {
	case author == AuthorOwner:
		if e.OwnerName != "" {
			return e.OwnerName
		}
		if e.reader != "" {
			return "The owner"
		}
		return "You"
	case author == AuthorJules:
		return "Jules"
	case author == AuthorSchedule:
		return "Schedule"
	case author == AuthorElsewhere:
		return "Elsewhere"
	case isMember(author):
		if author == e.reader {
			return "You"
		}
		return memberName(author)
	}
	return author
}

// memberShownLastHour prunes the counts and returns a member's.
func (t *tx) memberShownLastHour(who string) int {
	cut := t.now.Add(-time.Hour)
	for m, times := range t.st.Rate.Members {
		kept := times[:0]
		for _, at := range times {
			if at.After(cut) {
				kept = append(kept, at)
			}
		}
		if t.st.Rate.Members[m] = kept; len(kept) == 0 {
			delete(t.st.Rate.Members, m)
		}
	}
	return len(t.st.Rate.Members[who])
}

// sendAsMember shows a household member's message.
func (e *Engine) sendAsMember(c Caller, a SendArgs) (*Result, error) {
	if !c.Interactive {
		return nil, refuse("not posted: a household member's message goes up only when they ask for it in a chat")
	}
	c.memberSend = true
	return e.update(c, func(t *tx) (*Result, error) {
		dwell := MemberDwellMinutes
		if a.DwellMinutes != nil && *a.DwellMinutes != 0 {
			dwell = *a.DwellMinutes
		}
		if dwell > MemberDwellMinutes {
			return nil, refuse("a household member's message stays at most %d minutes", MemberDwellMinutes)
		}
		p, err := e.newPost(a.Text, a.Align, c.Member, "", dwell, AfterPrevious)
		if err != nil {
			return nil, err
		}
		s := t.st.Settings
		why := ""
		switch {
		case s.Members.PerHour == 0:
			why = "the owner has turned household members' messages off"
		case t.quiet():
			why = fmt.Sprintf("quiet hours (%s to %s)", s.Quiet.From, s.Quiet.To)
		case t.memberShownLastHour(c.Member) >= s.Members.PerHour:
			why = fmt.Sprintf("the limit of %d an hour for each person is used up", s.Members.PerHour)
		}
		if why != "" {
			t.event(EventRefused, &p, why)
			return nil, refuse("not posted: %s", why)
		}
		// One that waits counts too: a hold is no way to queue many.
		if t.st.Rate.Members == nil {
			t.st.Rate.Members = map[string][]time.Time{}
		}
		t.st.Rate.Members[c.Member] = append(t.st.Rate.Members[c.Member], t.now.UTC())
		if t.st.Hold.On {
			until := t.now.Add(time.Duration(dwell) * time.Minute)
			t.holdBack(p, c.Member, &until)
			return &Result{Content: fmt.Sprintf("Not shown yet: the owner is holding the board. It will be shown when the hold ends if that is before %s; otherwise it is dropped. Do not send it again.", e.Clock(until)),
				Data: map[string]any{"id": p.ID, "held_back": true}}, nil
		}
		t.show(p, nil, "")
		return &Result{Content: fmt.Sprintf("On the board %s, as from %s:\n%s", e.Until(t.st.Current), memberName(c.Member), e.block(p.Cells)), Data: map[string]any{"id": p.ID}}, nil
	})
}
