package claude

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestClosingAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		reply string
		want  []string
	}{
		"three":    {"1. The import on Windows\n2. The old table is still read by the report\n3. Nothing.", []string{"The import on Windows", "The old table is still read by the report", ""}},
		"bold":     {"**1.** Nothing\n\n**2.** Two\nlines\n\n**3)** None", []string{"", "Two\nlines", ""}},
		"not none": {"1. Nothing on Windows\n2. b\n3. c", []string{"Nothing on Windows", "b", "c"}},
		"two":      {"1. a\n2. b", []string{"1. a\n2. b"}},
		"order":    {"1. a\n3. b\n2. c", []string{"1. a\n3. b\n2. c"}},
		"led in":   {"Here you go:\n1. a\n2. b\n3. c", []string{"Here you go:\n1. a\n2. b\n3. c"}},
		"empty":    {" ", nil},
	} {
		if got := ClosingAnswers(c.reply); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
	if len(ClosingAsk) > 480 { // about 4 characters a token, and the limit is 120
		t.Errorf("the message is %d characters", len(ClosingAsk))
	}
	if !IsClosingAsk(ClosingAsk) || IsClosingAsk("Closing questions?") || strings.Contains(ClosingAsk, "\n") {
		t.Error("the message isn't told apart, or would be pasted as several lines")
	}
}

// The turn that answers leaves a finished session as it was.
func TestTheClosingTurnDoesntShow(t *testing.T) {
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := Session{}
	do := func(after time.Duration, e Event) Effect {
		var effect Effect
		at = at.Add(after)
		s, effect = Apply(s, e, at)
		return effect
	}
	do(0, Event{Name: "UserPromptSubmit", Prompt: "Build the basket"})
	do(time.Minute, Event{Name: "PostToolUse", ToolName: "Edit", Changed: true})
	do(20*time.Minute, Event{Name: "Stop"})
	before := s
	if !s.Changed || at.Sub(s.WorkFrom) != 21*time.Minute {
		t.Fatalf("its work isn't known: %+v", s)
	}
	for _, e := range []Event{{Name: "UserPromptSubmit", Prompt: ClosingAsk}, {Name: "Stop"}} {
		effect := do(time.Minute, e)
		if !effect.Closing || effect.Answered != (e.Name == "Stop") || effect.Became != "" || s.State != Done || !s.Since.Equal(before.Since) || s.LastPrompt != "Build the basket" || s.Closing.IsZero() != (e.Name == "Stop") {
			t.Fatalf("%s: %+v, %+v", e.Name, effect, s)
		}
	}
	if s.Changed || !s.WorkFrom.IsZero() {
		t.Fatalf("it would be asked about the same work again: %+v", s)
	}
	// What the user types instead is a turn like any other.
	do(time.Minute, Event{Name: "UserPromptSubmit", Prompt: ClosingAsk})
	if e := do(time.Minute, Event{Name: "UserPromptSubmit", Prompt: "Now the till"}); e.Closing || s.State != Working || !s.Closing.IsZero() {
		t.Fatalf("%+v, %+v", e, s)
	}
	if e := do(time.Minute, Event{Name: "Stop"}); e.Became != Done {
		t.Fatalf("%+v", e)
	}
	// One that fails is dropped, and the session isn't said to have stopped.
	do(time.Minute, Event{Name: "UserPromptSubmit", Prompt: ClosingAsk})
	if e := do(time.Minute, Event{Name: "StopFailure", Error: "rate_limit"}); e.Became != "" || s.State != Done || !s.Closing.IsZero() || s.Changed {
		t.Fatalf("%+v, %+v", e, s)
	}
	// A question it asks meanwhile shows.
	do(time.Minute, Event{Name: "UserPromptSubmit", Prompt: ClosingAsk})
	if e := do(time.Minute, Event{Name: "Notification", NotificationType: "permission_prompt", Message: "Run ls?"}); e.Became != NeedsYou {
		t.Fatalf("%+v", e)
	}
	if e := do(time.Minute, Event{Name: "Stop"}); e.Closing || !e.Answered || e.Became != Done || s.NeedsYou != "" {
		t.Fatalf("%+v, %+v", e, s)
	}
	// So does one that goes on to other work, which can be asked about later.
	do(time.Minute, Event{Name: "UserPromptSubmit", Prompt: ClosingAsk})
	do(time.Second, Event{Name: "SessionStart", Source: "compact"})
	if do(time.Second, Event{Name: "PreToolUse", ToolName: "Edit"}); s.State != Working || s.WorkFrom.IsZero() {
		t.Fatalf("%+v", s)
	}
	do(time.Second, Event{Name: "PostToolUse", ToolName: "Edit", Changed: true})
	if e := do(time.Second, Event{Name: "Stop"}); e.Closing || !e.Answered || e.Became != Done || !s.Changed {
		t.Fatalf("%+v, %+v", e, s)
	}
	// A Stop that never came is given up on.
	do(time.Minute, Event{Name: "UserPromptSubmit", Prompt: ClosingAsk})
	if e := do(ClosingWait, Event{Name: "Stop"}); e.Closing || e.Answered || !s.Closing.IsZero() {
		t.Fatalf("%+v, %+v", e, s)
	}
}

func TestHourCache(t *testing.T) {
	line := func(kind string, hour, five string) string {
		return `{"type":"assistant",` + kind + `"message":{"content":"x","usage":{"cache_creation":{"ephemeral_1h_input_tokens":` + hour + `,"ephemeral_5m_input_tokens":` + five + `}}}}` + "\n"
	}
	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"hour":          {line("", "0", "5") + line("", "9", "0") + `{"type":"user"}` + "\n", true},
		"five minutes":  {line("", "9", "0") + line("", "0", "5"), false},
		"wrote nothing": {line("", "9", "0") + line("", "0", "0"), true},
		"subagent":      {line("", "0", "5") + line(`"isSidechain":true,`, "9", "0"), false},
		"can't tell":    {`{"type":"assistant","message":{"usage":{}}}` + "\n", false},
		"empty":         {"", false},
		"long":          {line("", "9", "0") + strings.Repeat(" ", cacheTail), false},
	} {
		if got := HourCache(strings.NewReader(c.text), int64(len(c.text))); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestWhatChangesSomething(t *testing.T) {
	for in, want := range map[string]bool{
		`{"hook_event_name":"PostToolUse","tool_name":"Edit"}`:                                                          true,
		`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"cd a && git commit -qm 'Till'"}}`: true,
		`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"ls"}}`:                            false,
		`{"hook_event_name":"PreToolUse","tool_name":"Edit"}`:                                                           false,
	} {
		e, err := ParseEvent(strings.NewReader(in))
		if err != nil || e.Changed != want {
			t.Errorf("%s: %v, %v", in, e.Changed, err)
		}
	}
}

// The counts are made up. Only the asking turn's are added, each message's
// once, and nothing is said when the turn can't all be read.
func TestCostOf(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 12, 30, 15, m, 0, 0, time.UTC) }
	row := func(m int, kind, id, model, stop string, read, hour, five, out int) string {
		return fmt.Sprintf(`{"type":%q,"timestamp":%q,"message":{"id":%q,"model":%q,"stop_reason":%q,"usage":{"input_tokens":2,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d,"output_tokens":%d,"cache_creation":{"ephemeral_1h_input_tokens":%d,"ephemeral_5m_input_tokens":%d}}}}`+"\n",
			kind, at(m).Format(time.RFC3339Nano), id, model, stop, read, hour+five, out, hour, five)
	}
	const opus = "claude-opus-5-6"
	before := row(1, "assistant", "a", opus, "end_turn", 1000, 50000, 0, 900)
	turn := row(41, "assistant", "b", opus, "", 60000, 100, 0, 1) + row(41, "assistant", "b", opus, "end_turn", 60000, 100, 0, 200)
	after := row(50, "assistant", "c", opus, "end_turn", 70000, 0, 0, 5000)
	side := strings.Replace(row(41, "assistant", "s", opus, "end_turn", 9000, 0, 0, 9), `{"type"`, `{"isSidechain":true,"type"`, 1)
	whole := ClosingCost{Read: 60000, Write: 100, Output: 200, About: 4202} // 2 + 3000 + 200 + 1000
	for name, tt := range map[string]struct {
		in   string
		want ClosingCost
		ok   bool
	}{
		"the turn alone":                    {before + side + turn + after + "\n{half a li", whole, true},
		"another model":                     {before + strings.ReplaceAll(turn, opus, "claude-other-9"), ClosingCost{Read: 60000, Write: 100, Output: 200}, true},
		"the five-minute one":               {row(41, "assistant", "b", opus, "end_turn", 0, 0, 1000, 0), ClosingCost{Write: 1000, About: 1252}, true},
		"not written yet":                   {before, ClosingCost{}, false},
		"not all written yet":               {before + row(41, "assistant", "b", opus, "tool_use", 60000, 100, 0, 1), ClosingCost{}, false},
		"no counts":                         {before + `{"type":"assistant","timestamp":"2026-12-30T15:41:00Z","message":{"id":"b","stop_reason":"end_turn"}}`, ClosingCost{}, false},
		"starts before the end that's read": {strings.Repeat(" ", cacheTail) + "\n" + turn, ClosingCost{}, false},
	} {
		if got, ok := CostOf(strings.NewReader(tt.in), int64(len(tt.in)), at(40), at(42)); got != tt.want || ok != tt.ok {
			t.Errorf("%s: %+v, %v, want %+v, %v", name, got, ok, tt.want, tt.ok)
		}
	}
}
