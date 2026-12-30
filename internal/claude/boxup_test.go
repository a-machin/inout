package claude

import (
	"testing"
	"time"
)

// A box Claude says is up needs the user at once, saying what it's for, and the
// notice Claude sends about it six seconds later is no news.
func TestABoxIsKnownBeforeItsNotice(t *testing.T) {
	now := time.Now()
	do := func(s Session, e Event) (Session, Effect) { return Apply(s, e, now) }
	s, _ := do(Session{State: Working}, Event{Name: "PreToolUse", ToolName: "Bash", ToolSummary: "Run the tests", Command: "make test"})
	s, news := s.BoxUp("", now)
	if !news || s.State != NeedsYou || s.NeedsYou != "Claude needs your permission to use Bash: Run the tests" {
		t.Fatalf("%v, %s %q", news, s.State, s.NeedsYou)
	}
	if _, again := s.BoxUp("", now); again {
		t.Error("the same box was news twice")
	}
	said := s.NeedsYou
	s, effect := do(s, Event{Name: "Notification", NotificationType: "permission_prompt", Message: "Claude needs your permission"})
	if effect.Became != "" || s.NeedsYou != said || s.State != NeedsYou {
		t.Errorf("the notice was news: %q, %q", effect.Became, s.NeedsYou)
	}
	// A subagent's tool that ends meanwhile doesn't answer it.
	if s, _ = do(s, Event{Name: "PostToolUse", ToolName: "Read", AgentID: "a1"}); s.State != NeedsYou {
		t.Errorf("another tool ending answered it: %s", s.State)
	}
	s = s.BoxGone(now)
	if s.State != Working || s.NeedsYou != "" {
		t.Errorf("once answered it's %s %q", s.State, s.NeedsYou)
	}
	// Another box is news.
	if s, news = s.BoxUp("Red or blue?", now); !news || s.NeedsYou != "Red or blue?" {
		t.Errorf("a question gave %v, %q", news, s.NeedsYou)
	}
	if s, news = s.BoxUp("Which size?", now); !news || s.NeedsYou != "Which size?" {
		t.Errorf("the next question gave %v, %q", news, s.NeedsYou)
	}
}

// With no word from Claude that a box is up, the notice is what says so, and
// what's said of a box that's gone changes nothing.
func TestANoticeStillCountsByItself(t *testing.T) {
	now := time.Now()
	s, effect := Apply(Session{State: Working}, Event{Name: "Notification", NotificationType: "permission_prompt", Message: "May I?"}, now)
	if effect.Became != NeedsYou || s.NeedsYou != "May I?" {
		t.Fatalf("%q, %q", effect.Became, s.NeedsYou)
	}
	if s, _ := Apply(s, Event{Name: "PostToolUse", ToolName: "Bash"}, now); s.State != Working {
		t.Errorf("its tool ending leaves it %s", s.State)
	}
	if s := (Session{State: Done}).BoxGone(now); s.State != Done {
		t.Errorf("a finished one became %s", s.State)
	}
	// After a box is answered by its session ending its turn, the next notice counts.
	s, _ = Session{State: Working}.BoxUp("", now)
	s, _ = Apply(s, Event{Name: "Stop"}, now)
	if _, effect := Apply(s, Event{Name: "Notification", NotificationType: "permission_prompt"}, now); effect.Became != NeedsYou {
		t.Error("a later notice was dropped")
	}
}

// A command with nothing said of it could hold a password, and this is shown on
// the desktop and kept in the notifications list, so only the tool is named.
func TestAnAskNeverShowsACommand(t *testing.T) {
	for _, tc := range []struct {
		e    Event
		want string
	}{
		{Event{ToolName: "Bash", ToolSummary: "curl -H 'key: abc'", Command: "curl -H 'key: abc'"}, "Claude needs your permission to use Bash"},
		{Event{ToolName: "Edit", ToolSummary: "till.go"}, "Claude needs your permission to use Edit: till.go"},
		{Event{ToolName: "mcp__till__ring"}, "Claude needs your permission to use mcp__till__ring"},
		{Event{}, "Claude needs your permission"},
	} {
		tc.e.Name = "PreToolUse"
		s, _ := Apply(Session{State: Working}, tc.e, time.Now())
		if s, _ = s.BoxUp("", time.Now()); s.NeedsYou != tc.want {
			t.Errorf("%+v asks %q, want %q", tc.e, s.NeedsYou, tc.want)
		}
	}
}
