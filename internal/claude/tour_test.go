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
	if strings.Contains(TourAsk("inout"), "\n") {
		t.Error("more than a line, which Claude Code gives it as a pasted file")
	}
}

// Neither the quiet before a tour nor its own turn counts as work, or it would
// set off the closing questions.
func TestTourAddsNoWork(t *testing.T) {
	now := time.Now()
	worked := func(since time.Time) time.Duration {
		s := Session{ID: "s1", State: Done, WorkFrom: now.Add(-31 * time.Minute), Since: since}
		s, _ = Apply(s, Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: TourAsk("inout")}, now)
		s, _ = Apply(s, Event{Name: "Notification", NotificationType: "permission_prompt", SessionID: "s1"}, now.Add(time.Minute))
		s, _ = Apply(s, Event{Name: "PostToolUse"}, now.Add(time.Hour))
		s, _ = Apply(s, Event{Name: "Stop", SessionID: "s1"}, now.Add(61*time.Minute))
		s, _ = Apply(s, Event{Name: "Stop", SessionID: "s1"}, now.Add(61*time.Minute)) // it can come twice
		return s.Since.Sub(s.WorkFrom).Round(time.Second)
	}
	if got := worked(now.Add(-30 * time.Minute)); got != time.Minute {
		t.Errorf("a minute's work counts as %v", got)
	}
	if got := worked(time.Time{}); got != 0 { // when it last stopped isn't known after a restart
		t.Errorf("after a restart it counts as %v", got)
	}
}

// Its events are marked, for the plugins not to be told, up to its end and no
// further.
func TestTourTurnIsMarked(t *testing.T) {
	now := time.Now()
	s := Session{ID: "s1", State: Done, Since: now.Add(-time.Minute)}
	for i, c := range []struct {
		e    Event
		tour bool
	}{
		{Event{Name: "UserPromptSubmit", Prompt: TourAsk("inout")}, true},
		{Event{Name: "PostToolUse"}, true},
		{Event{Name: "Stop"}, true},
		{Event{Name: "Stop"}, true}, // it can come twice
		{Event{Name: "UserPromptSubmit", Prompt: "Now the refund"}, false},
		{Event{Name: "Stop"}, false},
		{Event{Name: "UserPromptSubmit", Prompt: TourAsk("inout")}, true},
		{Event{Name: "UserPromptSubmit", Prompt: "Wait, the refund first"}, false},
		{Event{Name: "Stop"}, false},
		{Event{Name: "UserPromptSubmit", Prompt: TourAsk("inout")}, true},
		{Event{Name: "Stop"}, true},
		{Event{Name: "PreToolUse", ToolName: "Edit"}, false}, // something sent it back to work
		{Event{Name: "Stop"}, false},
		{Event{Name: "UserPromptSubmit", Prompt: TourAsk("inout")}, true},
		{Event{Name: "Stop", Running: 1}, true},
		{Event{Name: "PreToolUse", ToolName: "Edit"}, false}, // what was in the background came back
		{Event{Name: "Stop"}, false},
		{Event{Name: "UserPromptSubmit", Prompt: TourAsk("inout")}, true},
		{Event{Name: "SessionEnd", Reason: "clear"}, false},
	} {
		c.e.SessionID = "s1"
		var effect Effect
		if s, effect = Apply(s, c.e, now.Add(time.Duration(i)*time.Second)); effect.Tour != c.tour {
			t.Errorf("%d, %s: a tour's is %v", i, c.e.Name, effect.Tour)
		}
	}
}

// The work had finished before it, so a tour that fails or is stopped leaves
// nothing part way.
func TestTourThatFailsLeavesTheWorkDone(t *testing.T) {
	now := time.Now()
	for _, end := range []Event{{Name: "StopFailure", Error: "rate_limit"}, {Name: "Interrupt", Source: "user"}} {
		s := Session{ID: "s1", State: Done, WorkFrom: now.Add(-2 * time.Minute), Since: now.Add(-time.Minute)}
		s, _ = Apply(s, Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: TourAsk("inout")}, now)
		s, effect := Apply(s, end, now.Add(time.Hour))
		if s.State != Done || s.Stopped != "" || effect.Became == Error || !effect.Tour || !s.TourFrom.IsZero() || s.Since.Sub(s.WorkFrom).Round(time.Second) != time.Minute {
			t.Errorf("%s: %+v, %+v", end.Name, s, effect)
		}
	}
}
