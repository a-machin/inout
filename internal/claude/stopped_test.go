package claude

import (
	"strings"
	"testing"
	"time"
)

// hookEvent parses payload as Claude Code sends it.
func hookEvent(t *testing.T, payload string) Event {
	t.Helper()
	e, err := ParseEvent(strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// The payloads are those Claude Code 2.1.357 sent, cut down.
func TestATurnThatStops(t *testing.T) {
	start := time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)
	stop := start.Add(time.Minute)
	for _, c := range []struct {
		name, payload string
		state         State
		why           string
	}{
		{"a usage limit", `{"hook_event_name":"StopFailure","error":"rate_limit","last_assistant_message":"You've hit your 5-hour limit · resets 10:30pm (Pacific/Auckland)"}`, Error, "usage limit until 10:30pm"},
		{"a weekly limit", `{"hook_event_name":"StopFailure","error":"rate_limit","last_assistant_message":"You've hit your weekly limit · resets Dec 8 at 7pm (Pacific/Auckland)"}`, Error, "usage limit until Dec 8 at 7pm"},
		{"a limit with no time", `{"hook_event_name":"StopFailure","error":"rate_limit","last_assistant_message":"You've hit your monthly spend limit."}`, Error, "usage limit"},
		{"a busy API", `{"hook_event_name":"StopFailure","error":"rate_limit","last_assistant_message":"API Error: Request rejected (429) · made up"}`, Error, "too many requests"},
		{"signed out", `{"hook_event_name":"StopFailure","error":"authentication_failed","last_assistant_message":"Please run /login · API Error: 401 made up"}`, Error, "needs signing in"},
		{"a lost connection", `{"hook_event_name":"StopFailure","error":"server_error","last_assistant_message":"API Error: Connection lost mid-response. The response above may be incomplete."}`, Error, "Connection lost mid-response"},
		{"a refused one", `{"hook_event_name":"StopFailure","error":"server_error","last_assistant_message":"API Error: Connection refused — a firewall or proxy may be blocking it (ECONNREFUSED)"}`, Error, "Connection refused"},
		{"nothing said", `{"hook_event_name":"StopFailure","error":"unknown"}`, Error, "error"},
		{"fields of another shape", `{"hook_event_name":"StopFailure","error":{},"last_assistant_message":[]}`, Error, "error"},
		{"esc", `{"hook_event_name":"Interrupt","source":"user","reason":"stop","via":"terminal"}`, Paused, ""},
		{"esc, not saying who", `{"hook_event_name":"Interrupt"}`, Paused, ""},
		{"stopped by something else", `{"hook_event_name":"Interrupt","source":"system","reason":"other"}`, Error, "interrupted"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _ := Apply(Session{}, Event{Name: "UserPromptSubmit", Prompt: "make tea"}, start)
			s, _ = Apply(s, Event{Name: "PreToolUse", ToolName: "Bash"}, start)
			s, effect := Apply(s, hookEvent(t, c.payload), stop)
			if s.State != c.state || s.Stopped != c.why || !s.Since.Equal(stop) || s.Tool != "" {
				t.Errorf("state %q, stopped %q, since %v, tool %q; want %q, %q", s.State, s.Stopped, s.Since, s.Tool, c.state, c.why)
			}
			want := State("")
			if c.state == Error {
				want = Error
			}
			if effect.Became != want {
				t.Errorf("became %q, want %q", effect.Became, want)
			}
		})
	}
}

func TestAStoppedSessionGoesOn(t *testing.T) {
	now := time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)
	for _, state := range []State{Error, Paused} {
		stopped := Session{State: state, Stopped: "error", Since: now}
		for _, e := range []Event{{Name: "UserPromptSubmit", Prompt: "carry on"}, {Name: "PreToolUse", ToolName: "Bash"}} {
			if s, _ := Apply(stopped, e, now.Add(time.Minute)); s.State != Working || s.Stopped != "" {
				t.Errorf("%s after %s: state %q, stopped %q", e.Name, state, s.State, s.Stopped)
			}
		}
		// A subagent still going, a tool ending late and Claude saying it's
		// idle don't mean the turn goes on.
		for _, e := range []Event{{Name: "PreToolUse", ToolName: "Bash", AgentID: "a1"}, {Name: "PostToolUse", ToolName: "Bash"}, {Name: "Notification", NotificationType: "idle_prompt"}} {
			if s, _ := Apply(stopped, e, now.Add(time.Minute)); s.State != state || s.Stopped != "error" {
				t.Errorf("%s after %s: state %q, stopped %q", e.Name, state, s.State, s.Stopped)
			}
		}
	}
}

// A subagent's request failing isn't the session stopping.
func TestASubagentStoppingIsNotTheSession(t *testing.T) {
	for _, name := range []string{"StopFailure", "Interrupt"} {
		s, effect := Apply(Session{State: Working}, Event{Name: name, AgentID: "a1", Error: "server_error"}, time.Now())
		if s.State != Working || effect.Became != "" {
			t.Errorf("%s: state %q, became %q", name, s.State, effect.Became)
		}
	}
}

func TestBackgroundIsWhatRunsAfterItsTurn(t *testing.T) {
	now := time.Now()
	s, _ := Apply(Session{State: Working}, Event{Name: "Stop", Running: 2}, now)
	if s.State != Working || s.Background != 2 {
		t.Fatalf("state %q with %d in the background", s.State, s.Background)
	}
	if s, _ := Apply(s, Event{Name: "PreToolUse", ToolName: "Bash", AgentID: "a1"}, now); s.Background != 2 {
		t.Errorf("a subagent's tool made it %d", s.Background)
	}
	for _, e := range []Event{{Name: "UserPromptSubmit"}, {Name: "PreToolUse", ToolName: "Bash"}, {Name: "Stop"}, {Name: "StopFailure"}, {Name: "Interrupt"}} {
		if s, _ := Apply(s, e, now); s.Background != 0 {
			t.Errorf("after %s there are %d", e.Name, s.Background)
		}
	}
}

// A usage limit keeps when it lifts, in the zone Claude gives, until the
// session starts again.
func TestWhenALimitLifts(t *testing.T) {
	nz, err := time.LoadLocation("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 17, 5, 0, 0, nz)
	for said, want := range map[string]time.Time{
		"You've hit your 5-hour limit · resets 6:30pm (Pacific/Auckland)":        time.Date(2026, 12, 24, 18, 30, 0, 0, nz),
		"You've hit your 5-hour limit · resets 3am (Pacific/Auckland)":           time.Date(2026, 12, 25, 3, 0, 0, 0, nz),
		"You've hit your 5-hour limit · resets 5pm (Pacific/Auckland)":           time.Date(2026, 12, 24, 17, 0, 0, 0, nz), // just lifted
		"You've hit your weekly limit · resets Dec 28 at 7pm (Pacific/Auckland)": time.Date(2026, 12, 28, 19, 0, 0, 0, nz),
		"You've hit your weekly limit · resets Jan 2 at 7:30am (Europe/London)":  time.Date(2027, 1, 2, 7, 30, 0, 0, time.UTC),
		"You've hit your 5-hour limit · resets soon":                             {},
		"You've hit your 5-hour limit":                                           {},
	} {
		s, _ := Apply(Session{State: Working}, Event{Name: "StopFailure", Error: "rate_limit", LastMessage: said}, now.UTC())
		if !s.Lifts.Equal(want) {
			t.Errorf("%q lifts at %v, want %v", said, s.Lifts, want)
		}
		if s, _ = Apply(s, Event{Name: "PreToolUse", ToolName: "Bash"}, now); !s.Lifts.IsZero() {
			t.Errorf("%q: once going again it still has %v", said, s.Lifts)
		}
	}
	// Said just before midnight, and at the end of the year, and read just after.
	newYear := time.Date(2027, 1, 1, 0, 1, 0, 0, nz)
	for said, want := range map[string]time.Time{
		"resets 11:59pm (Pacific/Auckland)":           newYear.Add(-2 * time.Minute),
		"resets Dec 31 at 11:30pm (Pacific/Auckland)": newYear.Add(-31 * time.Minute),
	} {
		if got := liftsAt(said, newYear); !got.Equal(want) {
			t.Errorf("%q just after midnight is %v, want %v", said, got, want)
		}
	}
	s, _ := Apply(Session{State: Working}, Event{Name: "StopFailure", Error: "server_error", LastMessage: "API Error: x · resets 6:30pm"}, now)
	if !s.Lifts.IsZero() {
		t.Errorf("another error has %v", s.Lifts)
	}
}

// A tool that failed isn't running any more, and what it did isn't a change.
func TestAFailedToolIsOver(t *testing.T) {
	e, err := ParseEvent(strings.NewReader(`{"hook_event_name":"PostToolUseFailure","tool_name":"Bash","tool_input":{"command":"git commit"},"error":"Exit code 1"}`))
	if err != nil {
		t.Fatal(err)
	}
	s, _ := Apply(Session{State: Working}, Event{Name: "PreToolUse", ToolName: "Bash", ToolSummary: "git commit"}, time.Now())
	if s, _ = Apply(s, e, time.Now()); s.Tool != "" || s.Changed || s.State != Working || e.Failed != CommandKey("git  commit\n") || strings.Contains(e.Failed, "commit") {
		t.Errorf("tool %q, changed %v, %s", s.Tool, s.Changed, s.State)
	}
}
