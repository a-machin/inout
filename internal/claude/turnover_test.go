package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A Stop with something still running in the background ends the turn though
// the Claude stays working, until it starts on something else. A subagent's
// tools and questions don't start one.
func TestTurnOverWithWorkInTheBackground(t *testing.T) {
	now := time.Now()
	apply := func(s Session, e Event) Session {
		now = now.Add(time.Second)
		s, _ = Apply(s, e, now)
		return s
	}
	stop := Event{Name: "Stop", Running: 1}
	s := apply(Session{}, Event{Name: "UserPromptSubmit", Prompt: "watch the forum"})
	if s.TurnOver() {
		t.Fatal("its turn is over as it starts")
	}
	s = apply(s, stop)
	if s.State != Working || !s.TurnOver() || !s.TurnEnded.Equal(now) {
		t.Fatalf("after the Stop: %+v", s)
	}
	s = apply(s, Event{Name: "PreToolUse", ToolName: "Bash", AgentID: "a1"})
	if !s.TurnOver() {
		t.Fatal("a subagent's tool started a turn")
	}
	s = apply(s, Event{Name: "Notification", NotificationType: "permission_prompt", Message: "May I?"})
	if s.TurnOver() {
		t.Fatal("its turn is over with a question up")
	}
	if s = Answered(s, now); !s.TurnOver() {
		t.Fatal("answering a subagent's question started a turn")
	}
	for _, e := range []Event{{Name: "UserPromptSubmit"}, {Name: "PreToolUse", ToolName: "Read"}} {
		if got := apply(s, e); got.TurnOver() {
			t.Fatalf("still over after %s", e.Name)
		}
	}
	s = apply(s, Event{Name: "Stop"})
	if s.State != Done || !s.TurnOver() || !s.TurnEnded.IsZero() {
		t.Fatalf("after the last Stop: %+v", s)
	}
}

func TestTranscriptTurnEnded(t *testing.T) {
	const (
		user      = `{"type":"user","message":{"content":"hello"},"timestamp":"2026-12-23T06:00:00Z"}`
		assistant = `{"type":"assistant","message":{"content":[]},"timestamp":"2026-12-23T06:00:05Z"}`
		summary   = `{"type":"system","subtype":"stop_hook_summary","timestamp":"2026-12-23T06:00:06Z"}`
		duration  = `{"type":"system","subtype":"turn_duration","timestamp":"2026-12-23T06:00:07Z"}`
		away      = `{"type":"system","subtype":"away_summary","timestamp":"2026-12-23T06:05:00Z"}`
		mode      = `{"type":"mode","mode":"auto"}`
		side      = `{"type":"assistant","isSidechain":true,"message":{"content":[]}}`
		compact   = `{"type":"user","isCompactSummary":true,"message":{"content":"so far"}}`
		attached  = `{"type":"attachment"}`
	)
	for _, tc := range []struct {
		name  string
		lines []string
		want  string
	}{
		{"ended", []string{user, assistant, summary, duration}, "06:00:07"},
		{"ended, only the hooks' line", []string{user, assistant, summary}, "06:00:06"},
		{"ended, notes after it", []string{user, assistant, summary, duration, away, mode, side}, "06:00:07"},
		{"a reply with no end", []string{user, assistant}, ""},
		{"the next turn began", []string{user, assistant, summary, duration, user}, ""},
		{"a note attached after it", []string{user, assistant, summary, duration, attached}, "06:00:07"},
		{"compacted since", []string{user, assistant, summary, duration, compact, attached, attached}, "06:00:07"},
		{"compacted part way through", []string{user, assistant, compact, attached}, ""},
		{"a line half written", []string{user, assistant, summary, duration, `{"type":"us`}, ""},
		{"nothing", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "s.jsonl")
			if err := os.WriteFile(path, []byte(strings.Join(tc.lines, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			at, ok := TranscriptTurnEnded(path)
			if got := at.UTC().Format("15:04:05"); ok != (tc.want != "") || ok && got != tc.want {
				t.Fatalf("got %v %v, want %q", at, ok, tc.want)
			}
		})
	}
	if _, ok := TranscriptTurnEnded(filepath.Join(t.TempDir(), "none")); ok {
		t.Fatal("no file, yet its turn ended")
	}
}
