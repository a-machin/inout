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
	s, news := s.BoxUp("approve", s.AsksLeave("approve Bash: make test"), now)
	if !news || s.State != NeedsYou || s.NeedsYou != "Claude needs your permission to use Bash: Run the tests" {
		t.Fatalf("%v, %s %q", news, s.State, s.NeedsYou)
	}
	if _, again := s.BoxUp("approve", s.AsksLeave("approve Bash: make test"), now); again {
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
	if s, news = s.BoxUp("red", "Red or blue?", now); !news || s.NeedsYou != "Red or blue?" {
		t.Errorf("a question gave %v, %q", news, s.NeedsYou)
	}
	if s, news = s.BoxUp("size", "Which size?", now); !news || s.NeedsYou != "Which size?" {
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
	s, _ = Session{State: Working}.BoxUp("approve", "May I?", now)
	s, _ = Apply(s, Event{Name: "Stop"}, now)
	if _, effect := Apply(s, Event{Name: "Notification", NotificationType: "permission_prompt"}, now); effect.Became != NeedsYou {
		t.Error("a later notice was dropped")
	}
}

// A command could hold a password, and this is shown on the desktop and kept in
// the notifications list, so only what Claude says of it is ever given.
func TestAnAskNeverShowsACommand(t *testing.T) {
	const secret = "curl -H 'key: abc'"
	for _, tc := range []struct {
		tool        string
		input       map[string]string
		about, want string
	}{
		{"Bash", bash(secret, ""), "approve Bash: " + secret, " to use Bash"},
		{"Bash", bash(secret, "Fetch the till's page"), "approve Bash: " + secret, " to use Bash: Fetch the till's page"},
		{"Bash", bash(secret, "Run "+secret), "approve Bash: " + secret, " to use Bash"},
		{"Bash", bash(secret, "key: abc"), "approve Bash: " + secret, " to use Bash"},
		{"Bash", bash("make &&\n  make  test", "Make it"), "approve Bash: make && make test", " to use Bash: Make it"},
		{"Bash", bash(secret, "Fetch with key abc"), "approve Bash: " + secret, " to use Bash"},
		// Claude has names of its own for some tools.
		{"Edit", map[string]string{"file_path": "/work/till.go"}, "approve Update: /work/till.go", " to use Edit: till.go"},
		{"NotebookEdit", map[string]string{"notebook_path": "/work/till.ipynb"}, "approve Edit Notebook", " to use Edit Notebook"},
		{"mcp__till__put", map[string]string{"file_path": "https://till.example/?key=abc"}, "approve mcp__till__put: https://till.example/?key=abc", " to use mcp__till__put"},
		{"Bash", nil, "approve KEY\u00a0abc: x", ""},
		{"mcp__till__ring", nil, "approve mcp__till__ring", " to use mcp__till__ring"},
		{"WebFetch", nil, "approve Fetch: https://till.example/?key=abc", " to use Fetch"},
		// What isn't about a tool says nothing of the one that's running.
		{"Edit", map[string]string{"file_path": "/work/till.go"}, "allow network: till.example", ""},
		{"Edit", map[string]string{"file_path": "/work/till.go"}, "", ""},
	} {
		s, _ := Apply(Session{State: Working}, using(t, "PreToolUse", "", tc.tool, tc.input), time.Now())
		if got := s.AsksLeave(tc.about); got != "Claude needs your permission"+tc.want {
			t.Errorf("%s %v, %q: it asks %q, want %q", tc.tool, tc.input, tc.about, got, tc.want)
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
		s, _ := was.BoxUp("a", "Sign in?", time.Now())
		s, _ = s.BoxUp("b", "Really?", time.Now())
		s = s.BoxGone(time.Now())
		if s.State != was.State || !s.Since.Equal(was.Since) || s.Stopped != was.Stopped || s.Lifts != was.Lifts || s.NeedsYou != "" || s.Box != "" {
			t.Errorf("%s became %+v", was.State, s)
		}
	}
}

// What a box is said to be for is its own tool's, whatever else runs: Claude says
// what it asks about, and it's found by that. One that isn't known, as its hook
// was lost or InOut has restarted since, has only the tool named.
func TestABoxNamesItsOwnTool(t *testing.T) {
	now := time.Now()
	pre := func(agent, command, does string) Event {
		return using(t, "PreToolUse", agent, "Bash", bash(command, does))
	}
	mine, other := pre("", "make test", "Run the tests"), pre("a1", "make clean", "Clean up")
	const plain = "Claude needs your permission to use Bash"
	for _, tc := range []struct {
		name   string
		events []Event
		want   string
	}{
		{"by itself", []Event{mine}, plain + ": Run the tests"},
		{"with a subagent's after it", []Event{mine, other}, plain + ": Run the tests"},
		{"with a subagent's before it", []Event{other, mine}, plain + ": Run the tests"},
		{"after another was refused", []Event{pre("", "make clean", "Clean up"), {Name: "Interrupt"}, {Name: "UserPromptSubmit", Prompt: "no"}, mine}, plain + ": Run the tests"},
		{"as the conversation is compacted", []Event{mine, {Name: "SessionStart", Source: "compact"}, other}, plain + ": Run the tests"},
		{"when its hook was lost", []Event{other}, plain},
		{"with nothing known", nil, plain},
	} {
		s := Session{State: Working}
		for _, e := range tc.events {
			s, _ = Apply(s, e, now)
		}
		if got := s.AsksLeave("approve Bash: make test"); got != tc.want {
			t.Errorf("%s: it asks %q, want %q", tc.name, got, tc.want)
		}
	}
	// Only the last ones are kept.
	s, _ := Apply(Session{}, mine, now)
	for range 200 {
		s, _ = Apply(s, other, now)
	}
	if len(s.uses) > usesKept {
		t.Errorf("%d are kept", len(s.uses))
	}
}

// A conversation that's compacted has the same program, so a box stays up.
func TestABoxStaysAsTheConversationIsCompacted(t *testing.T) {
	now := time.Now()
	s, _ := Session{State: Working}.BoxUp("approve", "May I?", now)
	s, _ = Apply(s, Event{Name: "SessionStart", Source: "compact"}, now)
	if _, effect := Apply(s, Event{Name: "Notification", NotificationType: "permission_prompt"}, now); effect.Became != "" {
		t.Error("the notice about it was news")
	}
	if s = s.BoxGone(now); s.State != Working {
		t.Errorf("once answered it's %s", s.State)
	}
}

// After a restart Claude's last words are read again, and a box over a session
// that had stopped still leaves it so, by a key too when Claude says no more.
func TestABoxOverAStoppedSessionLeavesItSoAfterARestart(t *testing.T) {
	then, now := time.Now().Add(-time.Hour).Round(0), time.Now()
	for how, answer := range map[string]func(Session) Session{
		"Claude says it's gone": func(s Session) Session {
			s, _ = s.BoxUp("a", "Sign in?", now)
			return s.BoxGone(now)
		},
		"it went meanwhile": func(s Session) Session { return s.BoxGone(now) },
		"a key":             func(s Session) Session { return Answered(s, now) },
	} {
		for _, was := range []Session{{State: Done, Since: then}, {State: Error, Since: then, Stopped: "usage limit"}} {
			s, _ := was.BoxUp("a", "Sign in?", now)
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

// A box can be a background subagent's, and stays up as the session's own turn
// ends or another one's report starts a new turn. Claude's notice about it is
// still no news then.
func TestASubagentsBoxOutlastsTheTurn(t *testing.T) {
	began := time.Now().Add(-time.Minute)
	now := time.Now()
	for _, tc := range []struct {
		name      string
		e         Event
		turnEnded bool
	}{
		{"its turn ends", Event{Name: "Stop", Running: 1, InChat: &InChat{Question: "Red or blue?", Key: "k"}}, true},
		{"another reports", Event{Name: "UserPromptSubmit", Prompt: "<task-notification>done</task-notification>"}, false},
	} {
		s, _ := Session{State: Working, Since: began}.BoxUp("approve", "May I?", now)
		s, effect := Apply(s, tc.e, now)
		if s.State != NeedsYou || s.NeedsYou != "May I?" || effect.Became != "" {
			t.Errorf("%s: it's %s %q, news %q", tc.name, s.State, s.NeedsYou, effect.Became)
		}
		s, effect = Apply(s, Event{Name: "Notification", NotificationType: "permission_prompt", Message: "Claude needs your permission"}, now)
		if effect.Became != "" || s.NeedsYou != "May I?" {
			t.Errorf("%s: the notice was news: %q", tc.name, s.NeedsYou)
		}
		if s = s.BoxGone(now); s.State != Working || s.NeedsYou != "" || s.TurnOver() != tc.turnEnded {
			t.Errorf("%s: once answered it's %s %q, turn over %v", tc.name, s.State, s.NeedsYou, s.TurnOver())
		}
		if (s.Pending != "") != tc.turnEnded {
			t.Errorf("%s: what it asks in chat is %q", tc.name, s.Pending)
		}
	}
}

// The same command can be asked for twice, for different reasons. One that's over
// says nothing of the next, and where two could be meant neither is given.
func TestABoxIsNotSaidToBeForAnother(t *testing.T) {
	now := time.Now()
	event := func(name, agent, id, does string) Event {
		e := using(t, name, agent, "Bash", bash("make clean", does))
		e.ToolID = id
		return e
	}
	till, shop := event("PreToolUse", "", "t1", "Clean the till"), event("PreToolUse", "a1", "t2", "Clean the shop")
	const plain = "Claude needs your permission to use Bash"
	for name, tc := range map[string]struct {
		events []Event
		want   string
	}{
		"two waiting":        {[]Event{till, shop}, plain},
		"the first over":     {[]Event{till, event("PostToolUse", "", "t1", ""), shop}, plain + ": Clean the shop"},
		"the second failed":  {[]Event{till, shop, event("PostToolUseFailure", "a1", "t2", "")}, plain + ": Clean the till"},
		"the first refused":  {[]Event{till, {Name: "UserPromptSubmit", Prompt: "no"}, shop}, plain + ": Clean the shop"},
		"a prompt meanwhile": {[]Event{shop, {Name: "UserPromptSubmit", Prompt: "go on"}}, plain + ": Clean the shop"},
	} {
		s := Session{State: Working}
		for _, e := range tc.events {
			s, _ = Apply(s, e, now)
		}
		if got := s.AsksLeave("approve Bash: make clean"); got != tc.want {
			t.Errorf("%s: it asks %q, want %q", name, got, tc.want)
		}
	}
	if e, err := ParseEvent(strings.NewReader(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"t9"}`)); err != nil || e.ToolID != "t9" {
		t.Errorf("read as %q, %v", e.ToolID, err)
	}
}
