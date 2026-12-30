package claude

import (
	"strings"
	"testing"
	"time"
)

// Asking for a tour is no work, and none of the user's words.
func TestTourAskIsntWork(t *testing.T) {
	now := time.Now()
	s := Session{ID: "s1", State: Done, LastPrompt: "Add the discount"}
	s, _ = Apply(s, Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: TourAsk("inout")}, now)
	if s.State != Working || !s.WorkFrom.IsZero() || s.LastPrompt != "Add the discount" {
		t.Errorf("%+v", s)
	}
	s = Session{ID: "s1", State: Done, WorkFrom: now.Add(-31 * time.Minute), Since: now.Add(-30 * time.Minute)}
	if s, _ = Apply(s, Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: TourAsk("inout")}, now); now.Sub(s.WorkFrom).Round(time.Second) != time.Minute {
		t.Errorf("a minute's work counts as %v", now.Sub(s.WorkFrom))
	}
	if strings.Contains(TourAsk("inout"), "\n") {
		t.Error("more than a line, which Claude Code gives it as a pasted file")
	}
}
