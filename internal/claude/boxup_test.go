package claude

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// using is the hook event before a tool, as the server gets it: read from what
// Claude sends by inout hook, which leaves some of it out as it passes it on.
func using(t *testing.T, name, agent, tool string, input map[string]string) Event {
	t.Helper()
	sent, err := json.Marshal(map[string]any{"hook_event_name": name, "agent_id": agent, "tool_name": tool, "tool_input": input})
	if err != nil {
		t.Fatal(err)
	}
	e, err := ParseEvent(strings.NewReader(string(sent)))
	if err != nil {
		t.Fatal(err)
	}
	passed, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var got Event
	if err := json.Unmarshal(passed, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func bash(command, description string) map[string]string {
	return map[string]string{"command": command, "description": description}
}

// A box Claude says is up needs the user at once, saying what it's for, and the
// notice Claude sends about it six seconds later is no news.
func TestABoxIsKnownBeforeItsNotice(t *testing.T) {
	now := time.Now()
	do := func(s Session, e Event) (Session, Effect) { return Apply(s, e, now) }
	s, _ := do(Session{State: Working}, using(t, "PreToolUse", "", "Bash", bash("make test", "Run the tests")))
	s, news := s.BoxUp("approve", "", "Bash", now)
	if !news || s.State != NeedsYou || s.NeedsYou != "Claude needs your permission to use Bash: Run the tests" {
		t.Fatalf("%v, %s %q", news, s.State, s.NeedsYou)
	}
	if _, again := s.BoxUp("approve", "", "Bash", now); again {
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
	if s, news = s.BoxUp("red", "Red or blue?", "", now); !news || s.NeedsYou != "Red or blue?" {
		t.Errorf("a question gave %v, %q", news, s.NeedsYou)
	}
	if s, news = s.BoxUp("size", "Which size?", "", now); !news || s.NeedsYou != "Which size?" {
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
	s, _ = Session{State: Working}.BoxUp("approve", "", "", now)
	s, _ = Apply(s, Event{Name: "Stop"}, now)
	if _, effect := Apply(s, Event{Name: "Notification", NotificationType: "permission_prompt"}, now); effect.Became != NeedsYou {
		t.Error("a later notice was dropped")
	}
}

// A command with nothing said of it could hold a password, and this is shown on
// the desktop and kept in the notifications list, so only the tool is named.
func TestAnAskNeverShowsACommand(t *testing.T) {
	for _, tc := range []struct {
		tool  string
		input map[string]string
		want  string
	}{
		{"Bash", bash("curl -H 'key: abc'", ""), "Claude needs your permission to use Bash"},
		{"Bash", bash("curl -H 'key: abc'", "Fetch the till's page"), "Claude needs your permission to use Bash: Fetch the till's page"},
		{"Edit", map[string]string{"file_path": "/work/till.go"}, "Claude needs your permission to use Edit: till.go"},
		{"mcp__till__ring", nil, "Claude needs your permission to use mcp__till__ring"},
		{"", nil, "Claude needs your permission"},
	} {
		s, _ := Apply(Session{State: Working}, using(t, "PreToolUse", "", tc.tool, tc.input), time.Now())
		if s, _ = s.BoxUp("approve", "", "", time.Now()); s.NeedsYou != tc.want {
			t.Errorf("%s %v asks %q, want %q", tc.tool, tc.input, s.NeedsYou, tc.want)
		}
	}
}

// A box can come up with no turn under way, and no hook follows it then, so the
// session is as it was once the box has gone.
func TestABoxOverAStoppedSessionLeavesItSo(t *testing.T) {
	then := time.Now().Add(-time.Hour)
	for _, was := range []Session{
		{}, {State: Done, Since: then, TurnEnded: then}, {State: Paused, Since: then}, {State: Error, Since: then, Stopped: "usage limit", Lifts: then},
	} {
		s, _ := was.BoxUp("a", "Sign in?", "", time.Now())
		s, _ = s.BoxUp("b", "Really?", "", time.Now())
		s = s.BoxGone(time.Now())
		if s.State != was.State || !s.Since.Equal(was.Since) || s.Stopped != was.Stopped || s.Lifts != was.Lifts || s.NeedsYou != "" || s.Box != "" {
			t.Errorf("%s became %+v", was.State, s)
		}
	}
}

// What a box is said to be for is never another tool's: with two of the same kind
// about to run, only the tool is named, as Claude doesn't say which it asks about.
func TestABoxNamesItsOwnTool(t *testing.T) {
	now := time.Now()
	pre := func(agent, tool, does string) Event { return using(t, "PreToolUse", agent, tool, bash("make", does)) }
	post := func(agent, tool, does string) Event { return using(t, "PostToolUse", agent, tool, bash("make", does)) }
	const plain, tests = "Claude needs your permission to use Bash", "Claude needs your permission to use Bash: Run the tests"
	mine := pre("", "Bash", "Run the tests")
	for _, tc := range []struct {
		name   string
		events []Event
		want   string
	}{
		{"by itself", []Event{mine}, tests},
		{"a subagent's other tool", []Event{mine, pre("a1", "Grep", "")}, tests},
		{"a subagent's Bash", []Event{mine, pre("a1", "Bash", "Clean up")}, plain},
		{"a subagent's Bash before it", []Event{pre("a1", "Bash", "Clean up"), mine}, plain},
		{"a subagent's Bash that has run", []Event{mine, pre("a1", "Bash", "Clean up"), post("a1", "Bash", "Clean up")}, tests},
		{"two of its own at once", []Event{mine, pre("", "Bash", "Clean up")}, plain},
		{"its last one, which has run", []Event{pre("", "Bash", "Clean up"), post("", "Bash", "Clean up"), mine}, tests},
		{"one from the last turn that never ran", []Event{pre("", "Bash", "Clean up"), {Name: "UserPromptSubmit", Prompt: "no"}, mine}, tests},
	} {
		s := Session{State: Working}
		for _, e := range tc.events {
			s, _ = Apply(s, e, now)
		}
		if s, _ = s.BoxUp("approve", "", "Bash", now); s.NeedsYou != tc.want {
			t.Errorf("%s: it asks %q, want %q", tc.name, s.NeedsYou, tc.want)
		}
		s, _ = Apply(s, pre("a2", "Bash", "Look"), now)
		if _, again := s.BoxUp("approve", "", "Bash", now); again {
			t.Errorf("%s: the same box was told again after another agent's hook", tc.name)
		}
	}
}

// After a restart Claude's last words are read again, and a box over a session
// that had stopped still leaves it so, by a key too when Claude says no more.
func TestABoxOverAStoppedSessionLeavesItSoAfterARestart(t *testing.T) {
	then, now := time.Now().Add(-time.Hour).Round(0), time.Now()
	for how, answer := range map[string]func(Session) Session{
		"Claude says it's gone": func(s Session) Session {
			s, _ = s.BoxUp("a", "Sign in?", "", now)
			return s.BoxGone(now)
		},
		"a key": func(s Session) Session { return Answered(s, now) },
	} {
		for _, was := range []Session{{State: Done, Since: then}, {State: Error, Since: then, Stopped: "usage limit"}} {
			s, _ := was.BoxUp("a", "Sign in?", "", now)
			b, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			s = Session{}
			if err := json.Unmarshal(b, &s); err != nil {
				t.Fatal(err)
			}
			if s = answer(s); s.State != was.State || !s.Since.Equal(then) || s.Stopped != was.Stopped || s.Under != nil {
				t.Errorf("%s, %s: it's %+v", was.State, how, s)
			}
		}
	}
}
