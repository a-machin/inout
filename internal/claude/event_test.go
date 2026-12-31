package claude

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func parseFixture(t *testing.T, name string) Event {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	e, err := ParseEvent(f)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestParseEvent(t *testing.T) {
	tests := []struct {
		name string
		want Event
	}{
		{"SessionStart", Event{Name: "SessionStart", SessionID: "abc123",
			TranscriptPath: "/Users/x/.claude/projects/p/abc123.jsonl", Cwd: "/Users/x/proj",
			Model: "claude-opus-5-5", Source: "startup"}},
		{"UserPromptSubmit", Event{Name: "UserPromptSubmit", SessionID: "abc123",
			TranscriptPath: "/t.jsonl", Cwd: "/Users/x/proj", Prompt: "fix the bug\nin the parser"}},
		{"Notification", Event{Name: "Notification", SessionID: "abc123", TranscriptPath: "/t.jsonl",
			Cwd: "/Users/x/proj", Message: "Claude needs your permission to use Bash",
			NotificationType: "permission_prompt"}},
		{"PostToolUse", Event{Name: "PostToolUse", SessionID: "abc123", TranscriptPath: "/t.jsonl",
			Cwd: "/Users/x/proj", ToolName: "Edit", ToolSummary: "state.go", ToolID: "toolu_1", Changed: true}},
		// running, no status and Pending count; completed and failed don't.
		{"Stop", Event{Name: "Stop", SessionID: "abc123", TranscriptPath: "/t.jsonl",
			Cwd: "/Users/x/proj", Running: 3}},
		{"SessionEnd", Event{Name: "SessionEnd", SessionID: "abc123", TranscriptPath: "/t.jsonl",
			Cwd: "/Users/x/proj", Reason: "prompt_input_exit"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseFixture(t, tt.name); got != tt.want {
				t.Fatalf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestParseEventToolSummary(t *testing.T) {
	long := strings.Repeat("x", 60)
	tests := []struct {
		name, payload, want string
	}{
		{"bash description", `{"tool_name":"Bash","tool_input":{"command":"go test ./...","description":"Run the tests"}}`, "Run the tests"},
		{"bash command", `{"tool_name":"Bash","tool_input":{"command":"cat /tmp/hunter2"}}`, "cat"},
		{"bash command of no known program", `{"tool_name":"Bash","tool_input":{"command":"` + long + `"}}`, ""},
		{"bash description that is the command", `{"tool_name":"Bash","tool_input":{"command":"cat hunter2","description":"cat hunter2"}}`, "cat"},
		{"bash long description", `{"tool_name":"Bash","tool_input":{"description":"` + long + `"}}`, strings.Repeat("x", 39) + "…"},
		{"bash multi-line command", `{"tool_name":"Bash","tool_input":{"command":"cd /x &&\n  cat y"}}`, "cat"},
		{"write", `{"tool_name":"Write","tool_input":{"file_path":"/a/b/c.txt"}}`, "c.txt"},
		{"read", `{"tool_name":"Read","tool_input":{"file_path":"/a/b/d.go"}}`, "d.go"},
		{"notebook", `{"tool_name":"NotebookEdit","tool_input":{"file_path":"/a/n.ipynb"}}`, "n.ipynb"},
		{"long file name", `{"tool_name":"Read","tool_input":{"file_path":"/a/` + long + `"}}`, strings.Repeat("x", 39) + "…"},
		{"no file path", `{"tool_name":"Read","tool_input":{}}`, ""},
		{"other tool", `{"tool_name":"Grep","tool_input":{"pattern":"x","path":"/a"}}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, err := ParseEvent(strings.NewReader(tt.payload))
			if err != nil {
				t.Fatal(err)
			}
			if e.ToolSummary != tt.want {
				t.Fatalf("got %q, want %q", e.ToolSummary, tt.want)
			}
		})
	}
}

// Fields of an unexpected type don't fail the event: numbers read as written,
// anything else as empty, and a status that isn't text isn't running.
func TestParseEventOddTypes(t *testing.T) {
	e, err := ParseEvent(strings.NewReader(
		`{"hook_event_name":"Stop","session_id":42,"message":{"a":1},"background_tasks":[{"status":null},{"status":3},"x"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if e.SessionID != "42" || e.Message != "" || e.Running != 1 {
		t.Fatalf("got %+v", e)
	}
}

// A field the wrong shape degrades on its own and never fails the event.
func TestParseEventOddShapes(t *testing.T) {
	tests := []struct {
		name, payload string
		want          Event
	}{
		{"background_tasks an object", `{"hook_event_name":"Stop","session_id":"s","background_tasks":{"a":{"status":"running"}}}`,
			Event{Name: "Stop", SessionID: "s"}},
		{"background_tasks a string", `{"hook_event_name":"Stop","session_id":"s","background_tasks":"running"}`,
			Event{Name: "Stop", SessionID: "s"}},
		{"background_tasks null", `{"hook_event_name":"Stop","session_id":"s","background_tasks":null}`,
			Event{Name: "Stop", SessionID: "s"}},
		{"tool_input a string", `{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":"x"}`,
			Event{Name: "PostToolUse", ToolName: "Bash"}},
		{"tool_input a list", `{"hook_event_name":"PostToolUse","tool_name":"Read","tool_input":["/a/b.go"]}`,
			Event{Name: "PostToolUse", ToolName: "Read"}},
		{"tool_input fields odd", `{"hook_event_name":"PostToolUse","tool_name":"Read","tool_input":{"file_path":{"x":1}}}`,
			Event{Name: "PostToolUse", ToolName: "Read"}},
		{"notification_type an object", `{"hook_event_name":"Notification","notification_type":{},"message":"m"}`,
			Event{Name: "Notification", NotificationType: "{}", Message: "m"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, err := ParseEvent(strings.NewReader(tt.payload))
			if err != nil {
				t.Fatal(err)
			}
			if e != tt.want {
				t.Fatalf("got  %+v\nwant %+v", e, tt.want)
			}
		})
	}
}

func TestParseEventBadJSON(t *testing.T) {
	if _, err := ParseEvent(strings.NewReader(`{"hook_event_name":`)); err == nil {
		t.Fatal("no error")
	}
}

// A PostToolUse carries the tool's whole output, which can be megabytes.
func TestParseEventLargeToolResponse(t *testing.T) {
	var b bytes.Buffer
	b.WriteString(`{"hook_event_name":"PostToolUse","tool_name":"Read","tool_input":{"file_path":"/a/big.log"},"tool_response":{"content":"`)
	b.WriteString(strings.Repeat("line of output\\n", 5<<20/16))
	b.WriteString(`"}}`)
	if b.Len() < 5<<20 {
		t.Fatalf("payload only %d bytes", b.Len())
	}
	start := time.Now()
	e, err := ParseEvent(&b)
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if e.ToolName != "Read" || e.ToolSummary != "big.log" {
		t.Fatalf("got %+v", e)
	}
	if took > raceSlowdown*200*time.Millisecond {
		t.Fatalf("took %v", took)
	}
}

// A subagent's tool call carries agent_id (Claude Code's hooks reference:
// "the input carries the agent_id and agent_type ... that identify the
// subagent"); the main conversation's doesn't.
func TestParseEventAgentID(t *testing.T) {
	e, err := ParseEvent(strings.NewReader(`{"hook_event_name":"PostToolUse","session_id":"s","agent_id":"a1","agent_type":"Explore","tool_name":"Read"}`))
	if err != nil || e.AgentID != "a1" {
		t.Fatalf("got %+v, %v", e, err)
	}
	e, err = ParseEvent(strings.NewReader(`{"hook_event_name":"PostToolUse","session_id":"s","agent_type":"reviewer","tool_name":"Read"}`))
	if err != nil || e.AgentID != "" {
		t.Fatalf("agent_type alone (a session started with --agent) gave %+v, %v", e, err)
	}
}
