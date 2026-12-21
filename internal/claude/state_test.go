package claude

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestApply(t *testing.T) {
	then := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	now := then.Add(time.Minute)
	long := strings.Repeat("a", 200)

	tests := []struct {
		name   string
		in     Session
		e      Event
		want   Session
		effect Effect
	}{
		{
			name: "SessionStart takes the ids and leaves the state",
			in:   Session{State: Done, Since: then, LastPrompt: "p"},
			e:    Event{Name: "SessionStart", SessionID: "s1", TranscriptPath: "/t.jsonl", Model: "opus"},
			want: Session{ID: "s1", Transcript: "/t.jsonl", Model: "opus", State: Done, Since: then, LastPrompt: "p"},
		},
		{
			name: "SessionStart without a model keeps the one known",
			in:   Session{ID: "s0", Model: "opus"},
			e:    Event{Name: "SessionStart", SessionID: "s1", TranscriptPath: "/t.jsonl"},
			want: Session{ID: "s1", Transcript: "/t.jsonl", Model: "opus"},
		},
		{
			name:   "first prompt",
			in:     Session{},
			e:      Event{Name: "UserPromptSubmit", Prompt: "fix the bug"},
			want:   Session{State: Working, Since: now, PromptAt: now, LastPrompt: "fix the bug"},
			effect: Effect{FirstPrompt: true},
		},
		{
			name: "prompt while working keeps Since",
			in:   Session{State: Working, Since: then, LastPrompt: "old"},
			e:    Event{Name: "UserPromptSubmit", Prompt: "\n\n   next one  \nmore"},
			want: Session{State: Working, Since: then, PromptAt: now, LastPrompt: "next one"},
		},
		{
			name: "prompt clears needs you and the look flag",
			in:   Session{State: NeedsYou, Since: then, NeedsYou: "q?", LookFlagged: true, Look: "l", LastPrompt: "old"},
			e:    Event{Name: "UserPromptSubmit", Prompt: "yes"},
			want: Session{State: Working, Since: now, PromptAt: now, LastPrompt: "yes", Look: "l"},
		},
		{
			name: "empty prompt keeps the last one",
			in:   Session{State: Done, Since: then, LastPrompt: "old"},
			e:    Event{Name: "UserPromptSubmit"},
			want: Session{State: Working, Since: now, LastPrompt: "old"},
		},
		{
			name:   "long multi-line prompt",
			in:     Session{},
			e:      Event{Name: "UserPromptSubmit", Prompt: long + "\nsecond line"},
			want:   Session{State: Working, Since: now, PromptAt: now, LastPrompt: strings.Repeat("a", 79) + "…"},
			effect: Effect{FirstPrompt: true},
		},
		{
			name:   "permission prompt needs you",
			in:     Session{State: Working, Since: then},
			e:      Event{Name: "Notification", NotificationType: "permission_prompt", Message: "  Claude needs\nyour permission  "},
			want:   Session{State: NeedsYou, Since: now, NeedsYou: "Claude needs your permission", Turn: then},
			effect: Effect{Became: NeedsYou},
		},
		{
			name:   "notification with no type needs you",
			in:     Session{State: Working, Since: then},
			e:      Event{Name: "Notification", Message: "?"},
			want:   Session{State: NeedsYou, Since: now, NeedsYou: "?", Turn: then},
			effect: Effect{Became: NeedsYou},
		},
		{
			name:   "elicitation dialog",
			in:     Session{State: Working, Since: then},
			e:      Event{Name: "Notification", NotificationType: "elicitation_dialog", Message: "m"},
			want:   Session{State: NeedsYou, Since: now, NeedsYou: "m", Turn: then},
			effect: Effect{Became: NeedsYou},
		},
		{
			name:   "elicitation url dialog",
			in:     Session{State: Working, Since: then},
			e:      Event{Name: "Notification", NotificationType: "elicitation_url_dialog", Message: "m"},
			want:   Session{State: NeedsYou, Since: now, NeedsYou: "m", Turn: then},
			effect: Effect{Became: NeedsYou},
		},
		{
			name:   "agent needs input",
			in:     Session{State: Working, Since: then},
			e:      Event{Name: "Notification", NotificationType: "agent_needs_input", Message: "m"},
			want:   Session{State: NeedsYou, Since: now, NeedsYou: "m", Turn: then},
			effect: Effect{Became: NeedsYou},
		},
		{
			name:   "a second ask while needing you keeps Since and says so again",
			in:     Session{State: NeedsYou, Since: then, NeedsYou: "first"},
			e:      Event{Name: "Notification", NotificationType: "permission_prompt", Message: "second"},
			want:   Session{State: NeedsYou, Since: then, NeedsYou: "second"},
			effect: Effect{Became: NeedsYou},
		},
		{
			name: "idle prompt changes nothing",
			in:   Session{State: Done, Since: then},
			e:    Event{Name: "Notification", NotificationType: "idle_prompt", Message: "waiting"},
			want: Session{State: Done, Since: then},
		},
		{
			name: "auth success changes nothing",
			in:   Session{State: Working, Since: then},
			e:    Event{Name: "Notification", NotificationType: "auth_success", Message: "ok"},
			want: Session{State: Working, Since: then},
		},
		{
			name: "tool used after an answer",
			in:   Session{State: NeedsYou, Since: then, NeedsYou: "q?"},
			e:    Event{Name: "PostToolUse", ToolName: "Bash", ToolSummary: "Run the tests"},
			want: Session{State: Working, Since: now, LastAction: "Bash Run the tests"},
		},
		{
			name: "tool used while working",
			in:   Session{State: Working, Since: then, LastAction: "Read a.go"},
			e:    Event{Name: "PostToolUse", ToolName: "Grep"},
			want: Session{State: Working, Since: then, LastAction: "Grep"},
		},
		{
			name: "tool used when done leaves the state",
			in:   Session{State: Done, Since: then},
			e:    Event{Name: "PostToolUse", ToolName: "Edit", ToolSummary: "state.go"},
			want: Session{State: Done, Since: then, LastAction: "Edit state.go"},
		},
		{
			name: "a tool that failed isn't running any more",
			in:   Session{State: Working, Since: then, Tool: "Bash Run the tests", LastAction: "Read a.go"},
			e:    Event{Name: "PostToolUseFailure", ToolName: "Bash", ToolSummary: "Run the tests"},
			want: Session{State: Working, Since: then, LastAction: "Read a.go"},
		},
		{
			name: "a tool that failed after an answer",
			in:   Session{State: NeedsYou, Since: then, NeedsYou: "q?", Tool: "Bash"},
			e:    Event{Name: "PostToolUseFailure", ToolName: "Bash"},
			want: Session{State: Working, Since: now},
		},
		{
			name: "a tool auto mode denied isn't running",
			in:   Session{State: Working, Since: then, Tool: "Bash Delete it"},
			e:    Event{Name: "PermissionDenied", ToolName: "Bash", ToolSummary: "Delete it"},
			want: Session{State: Working, Since: then},
		},
		{
			name:   "stop",
			in:     Session{State: Working, Since: then},
			e:      Event{Name: "Stop"},
			want:   Session{State: Done, Since: now},
			effect: Effect{Became: Done},
		},
		{
			name:   "stop from needs you clears the ask",
			in:     Session{State: NeedsYou, Since: then, NeedsYou: "q?"},
			e:      Event{Name: "Stop"},
			want:   Session{State: Done, Since: now},
			effect: Effect{Became: Done},
		},
		{
			// One running and one completed background task: Running is 1.
			name: "stop with background work still running",
			in:   Session{State: Working, Since: then},
			e:    Event{Name: "Stop", Running: 1},
			want: Session{State: Working, Since: then},
		},
		{
			name: "stop with background work from needs you",
			in:   Session{State: NeedsYou, Since: then, NeedsYou: "q?"},
			e:    Event{Name: "Stop", Running: 2},
			want: Session{State: Working, Since: now},
		},
		{
			name: "a tool after a mid-turn ask counts working from the turn's start",
			in:   Session{State: NeedsYou, Since: then, Turn: then.Add(-time.Hour), NeedsYou: "q?"},
			e:    Event{Name: "PostToolUse", ToolName: "Bash"},
			want: Session{State: Working, Since: then.Add(-time.Hour), LastAction: "Bash"},
		},
		{
			name: "a prompt after a mid-turn ask starts a new turn",
			in:   Session{State: NeedsYou, Since: then, Turn: then.Add(-time.Hour), NeedsYou: "q?", LastPrompt: "old"},
			e:    Event{Name: "UserPromptSubmit", Prompt: "new"},
			want: Session{State: Working, Since: now, PromptAt: now, LastPrompt: "new"},
		},
		{
			name:   "done after a mid-turn ask forgets the turn",
			in:     Session{State: NeedsYou, Since: then, Turn: then.Add(-time.Hour), NeedsYou: "q?"},
			e:      Event{Name: "Stop"},
			want:   Session{State: Done, Since: now},
			effect: Effect{Became: Done},
		},
		{
			name:   "session ended from the prompt",
			in:     Session{State: Done, Since: then},
			e:      Event{Name: "SessionEnd", Reason: "prompt_input_exit"},
			want:   Session{State: Done, Since: then},
			effect: Effect{Ended: true, EndedByUser: true},
		},
		{
			name:   "session cleared",
			in:     Session{State: Done, Since: then},
			e:      Event{Name: "SessionEnd", Reason: "clear"},
			want:   Session{State: Done, Since: then},
			effect: Effect{Ended: true, EndedByUser: true},
		},
		{
			name:   "logged out",
			in:     Session{State: Done, Since: then},
			e:      Event{Name: "SessionEnd", Reason: "logout"},
			want:   Session{State: Done, Since: then},
			effect: Effect{Ended: true, EndedByUser: true},
		},
		{
			name:   "session ended from outside",
			in:     Session{State: Working, Since: then},
			e:      Event{Name: "SessionEnd", Reason: "other"},
			want:   Session{State: Working, Since: then},
			effect: Effect{Ended: true},
		},
		{
			name:   "stop with no SessionStart before it takes the session",
			in:     Session{State: Working, Since: then},
			e:      Event{Name: "Stop", SessionID: "s2", TranscriptPath: "/s2.jsonl"},
			want:   Session{ID: "s2", Transcript: "/s2.jsonl", State: Done, Since: now},
			effect: Effect{Became: Done},
		},
		{
			name:   "prompt with no SessionStart before it takes the session",
			in:     Session{},
			e:      Event{Name: "UserPromptSubmit", SessionID: "s2", TranscriptPath: "/s2.jsonl", Prompt: "go"},
			want:   Session{ID: "s2", Transcript: "/s2.jsonl", State: Working, Since: now, PromptAt: now, LastPrompt: "go"},
			effect: Effect{FirstPrompt: true},
		},
		{
			name: "an event with no session id keeps the one known",
			in:   Session{ID: "s1", Transcript: "/s1.jsonl", State: Working, Since: then},
			e:    Event{Name: "Notification", NotificationType: "idle_prompt"},
			want: Session{ID: "s1", Transcript: "/s1.jsonl", State: Working, Since: then},
		},
		{
			name: "PostToolUse doesn't change the session",
			in:   Session{ID: "s1", Transcript: "/s1.jsonl", State: Working, Since: then},
			e:    Event{Name: "PostToolUse", SessionID: "other", TranscriptPath: "/other.jsonl", ToolName: "Grep"},
			want: Session{ID: "s1", Transcript: "/s1.jsonl", State: Working, Since: then, LastAction: "Grep"},
		},
		{
			name: "unknown event changes nothing",
			in:   Session{State: Working, Since: then},
			e:    Event{Name: "PreCompact"},
			want: Session{State: Working, Since: then},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, effect := Apply(tt.in, tt.e, now)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("session\ngot  %+v\nwant %+v", got, tt.want)
			}
			if effect != tt.effect {
				t.Errorf("effect got %+v, want %+v", effect, tt.effect)
			}
		})
	}
}

// The Stop fixture lists running, completed, no-status, Pending and failed tasks.
func TestApplyStopFixture(t *testing.T) {
	e := parseFixture(t, "Stop")
	got, effect := Apply(Session{State: Working}, e, time.Now())
	if got.State != Working || effect.Became != "" {
		t.Fatalf("got %+v %+v", got, effect)
	}
}

func TestStopRunningFromStatuses(t *testing.T) {
	tests := []struct {
		name, tasks string
		want        State
	}{
		{"one running one completed", `[{"status":"running"},{"status":"completed"}]`, Working},
		{"failed", `[{"status":"failed"}]`, Done},
		{"none", `[]`, Done},
		{"missing", ``, Done},
		{"an object, not a list", `{"status":"running"}`, Done},
		{"a string, not a list", `"running"`, Done},
		{"entries that aren't objects", `["running", 3, null]`, Done},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := `{"hook_event_name":"Stop"}`
			if tt.tasks != "" {
				payload = `{"hook_event_name":"Stop","background_tasks":` + tt.tasks + `}`
			}
			e, err := ParseEvent(strings.NewReader(payload))
			if err != nil {
				t.Fatal(err)
			}
			got, _ := Apply(Session{State: Working}, e, time.Now())
			if got.State != tt.want {
				t.Fatalf("got %q, want %q", got.State, tt.want)
			}
		})
	}
}

// The floatterm takes a missing or null notification_type as an ask, but not
// an empty one or one that isn't text: those never turn a tab purple.
func TestNotificationTypeShapes(t *testing.T) {
	tests := []struct {
		name, field string
		want        State
	}{
		{"missing", ``, NeedsYou},
		{"null", `,"notification_type":null`, NeedsYou},
		{"permission prompt", `,"notification_type":"permission_prompt"`, NeedsYou},
		{"empty string", `,"notification_type":""`, Working},
		{"object", `,"notification_type":{}`, Working},
		{"list", `,"notification_type":[]`, Working},
		{"true", `,"notification_type":true`, Working},
		{"number", `,"notification_type":3`, Working},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, err := ParseEvent(strings.NewReader(`{"hook_event_name":"Notification","message":"m"` + tt.field + `}`))
			if err != nil {
				t.Fatal(err)
			}
			got, _ := Apply(Session{State: Working}, e, time.Now())
			if got.State != tt.want {
				t.Fatalf("got %q, want %q", got.State, tt.want)
			}
		})
	}
}

func TestAnswered(t *testing.T) {
	then := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	now := then.Add(time.Minute)
	got := Answered(Session{State: NeedsYou, Since: then, NeedsYou: "q?", LastPrompt: "p"}, now)
	want := Session{State: Working, Since: now, LastPrompt: "p"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	// Working counts from the turn's start, not from the answer.
	got = Answered(Session{State: NeedsYou, Since: now, Turn: then, NeedsYou: "q?"}, now.Add(time.Minute))
	if want := (Session{State: Working, Since: then}); !reflect.DeepEqual(got, want) {
		t.Fatalf("answered mid-turn: got %+v, want %+v", got, want)
	}
	for _, s := range []State{"", Working, Done} {
		in := Session{State: s, Since: then}
		if got := Answered(in, now); !reflect.DeepEqual(got, in) {
			t.Fatalf("%q: got %+v", s, got)
		}
	}
}

func applyAll(t *testing.T, events ...Event) Session {
	t.Helper()
	var s Session
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	for _, e := range events {
		s, _ = Apply(s, e, now)
	}
	return s
}

func TestPreToolUseSetsTool(t *testing.T) {
	s := Session{State: Working, LastAction: "Read a.go"}
	s, _ = Apply(s, Event{Name: "PreToolUse", ToolName: "Edit", ToolSummary: "state.go"}, time.Now())
	if s.Tool != "Edit state.go" || s.LastAction != "Read a.go" || s.State != Working {
		t.Errorf("got %+v", s)
	}
}

func TestPreToolUseLeavesNeedsYouAlone(t *testing.T) {
	// A permission prompt comes after PreToolUse, so it can't mean A answered.
	s := Session{State: NeedsYou, NeedsYou: "ok?"}
	s, _ = Apply(s, Event{Name: "PreToolUse", ToolName: "Bash"}, time.Now())
	if s.State != NeedsYou || s.NeedsYou != "ok?" || s.Tool != "Bash" {
		t.Errorf("got %+v", s)
	}
}

// A Stop hook can keep Claude going after its Stop, and no prompt says so: a
// tool starting does. A subagent's tool says nothing of the main Claude.
func TestPreToolUseAfterAStop(t *testing.T) {
	then := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	now := then.Add(time.Minute)
	s, effect := Apply(Session{State: Done, Since: then}, Event{Name: "PreToolUse", ToolName: "Bash"}, now)
	if s.State != Working || !s.Since.Equal(now) || s.Tool != "Bash" || effect != (Effect{}) {
		t.Errorf("got %+v, %+v", s, effect)
	}
	s, _ = Apply(Session{State: Done, Since: then}, Event{Name: "PreToolUse", ToolName: "Bash", AgentID: "a1"}, now)
	if s.State != Done || !s.Since.Equal(then) {
		t.Errorf("after a subagent's tool: %+v", s)
	}
}

func TestPreToolUseTakesTheSessionIDs(t *testing.T) {
	s := applyAll(t, Event{Name: "PreToolUse", ToolName: "Bash", SessionID: "s1", TranscriptPath: "/s1.jsonl"})
	if s.ID != "s1" || s.Transcript != "/s1.jsonl" {
		t.Errorf("got %+v", s)
	}
}

func TestPostToolUseClearsItsOwnTool(t *testing.T) {
	s := applyAll(t,
		Event{Name: "PreToolUse", ToolName: "Edit", ToolSummary: "a.go"},
		Event{Name: "PostToolUse", ToolName: "Edit", ToolSummary: "a.go"})
	if s.Tool != "" || s.LastAction != "Edit a.go" {
		t.Errorf("got %+v", s)
	}
}

func TestParallelToolsKeepTheLaterOne(t *testing.T) {
	s := applyAll(t,
		Event{Name: "PreToolUse", ToolName: "Edit", ToolSummary: "a.go"},
		Event{Name: "PreToolUse", ToolName: "Read", ToolSummary: "b.go"},
		Event{Name: "PostToolUse", ToolName: "Edit", ToolSummary: "a.go"})
	if s.Tool != "Read b.go" || s.LastAction != "Edit a.go" {
		t.Errorf("got %+v", s)
	}
}

func TestStopAndPromptClearTool(t *testing.T) {
	for _, name := range []string{"Stop", "UserPromptSubmit", "SessionEnd"} {
		s := applyAll(t, Event{Name: "PreToolUse", ToolName: "Bash"}, Event{Name: name})
		if s.Tool != "" {
			t.Errorf("%s left Tool %q", name, s.Tool)
		}
	}
}

// A prompt sets PromptAt; a turn Claude starts itself, with no prompt of A's,
// leaves the last one.
func TestPromptAtSetOnPrompt(t *testing.T) {
	then := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	now := then.Add(time.Minute)
	s, _ := Apply(Session{}, Event{Name: "UserPromptSubmit", Prompt: "fix the bug"}, then)
	if !s.PromptAt.Equal(then) {
		t.Fatalf("PromptAt %v after a prompt, want %v", s.PromptAt, then)
	}
	s, _ = Apply(s, Event{Name: "UserPromptSubmit"}, now)
	if !s.PromptAt.Equal(then) {
		t.Fatalf("PromptAt %v after a turn with no prompt, want %v", s.PromptAt, then)
	}
	s, _ = Apply(Session{}, Event{Name: "UserPromptSubmit"}, now)
	if !s.PromptAt.IsZero() {
		t.Fatalf("PromptAt %v with no prompt ever, want none", s.PromptAt)
	}
	s, _ = Apply(s, Event{Name: "UserPromptSubmit", Prompt: "again"}, now)
	if !s.PromptAt.Equal(now) {
		t.Fatalf("PromptAt %v after a later prompt, want %v", s.PromptAt, now)
	}
}
