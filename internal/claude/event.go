package claude

import (
	"encoding/json"
	"io"
	"path"
	"strconv"
	"strings"
	"time"
)

// Event is one Claude Code hook event, cut down to what InOut uses. Running
// is the number of background tasks a Stop lists as still running.
type Event struct {
	Name             string
	SessionID        string
	TranscriptPath   string
	Cwd              string
	Prompt           string
	NotificationType string
	Message          string
	Reason           string
	Model            string
	ToolName         string
	ToolSummary      string
	Running          int
	// Command is the shell command a PreToolUse is about to run. It's for
	// inout hook alone and is never sent on.
	Command string `json:"-"`
	// Error is the kind of error a StopFailure ended its turn on, and
	// LastMessage what Claude said last, which then says what went wrong.
	Error       string
	LastMessage string
	// Reply is Claude's last reply as its turn ends on a Stop. It's only for
	// the file a session asked to finish up leaves (the server's
	// finishleft.go) and the answers to the closing questions (closing.go), and
	// is kept nowhere else.
	Reply string `json:",omitempty"`
	// Changed is that the tool a PostToolUse is about changed a file or made a
	// commit.
	Changed bool `json:",omitempty"`
	// Closing and Answered are what Effect says of it. The server sets them.
	Closing  bool `json:"-"`
	Answered bool `json:"-"`
	// Asked is when an Answered turn began.
	Asked time.Time `json:"-"`
	// Source is how a SessionStart began: startup, resume, clear or compact.
	// For an Interrupt it's who interrupted: user, session or system.
	Source string
	// AgentID is set when the hook fired inside a subagent (its tool calls
	// fire PostToolUse with the parent's session id), empty in the main
	// conversation.
	AgentID string
}

// SummaryLength is the most characters ToolSummary keeps, "…" included.
const SummaryLength = 40

// replyLength is the most characters Reply keeps.
const replyLength = 12000

// text is a payload field read as text: a string as it is, a number as
// written, anything else (an object, null) as empty. A field of an
// unexpected type never fails the whole event.
type text string

func (t *text) UnmarshalJSON(data []byte) error {
	var s string
	if json.Unmarshal(data, &s) == nil {
		*t = text(s)
		return nil
	}
	if _, err := strconv.ParseFloat(string(data), 64); err == nil {
		*t = text(data)
		return nil
	}
	*t = ""
	return nil
}

// payload is the hook's JSON, decoding only the fields InOut reads; the rest
// (a PostToolUse's tool_response can be megabytes) is skipped.
type payload struct {
	HookEventName    text            `json:"hook_event_name"`
	SessionID        text            `json:"session_id"`
	TranscriptPath   text            `json:"transcript_path"`
	Cwd              text            `json:"cwd"`
	Prompt           text            `json:"prompt"`
	NotificationType json.RawMessage `json:"notification_type"`
	Message          text            `json:"message"`
	Reason           text            `json:"reason"`
	Model            text            `json:"model"`
	ToolName         text            `json:"tool_name"`
	ToolInput        json.RawMessage `json:"tool_input"`
	BackgroundTasks  json.RawMessage `json:"background_tasks"`
	Source           text            `json:"source"`
	Error            text            `json:"error"`
	LastMessage      text            `json:"last_assistant_message"`
	AgentID          text            `json:"agent_id"`
}

// toolInput is the part of a tool_input InOut reads.
type toolInput struct {
	Command     text `json:"command"`
	Description text `json:"description"`
	FilePath    text `json:"file_path"`
}

// ParseEvent reads one hook event's JSON from r.
func ParseEvent(r io.Reader) (Event, error) {
	var p payload
	if err := json.NewDecoder(r).Decode(&p); err != nil {
		return Event{}, err
	}
	e := Event{
		Name:             string(p.HookEventName),
		SessionID:        string(p.SessionID),
		TranscriptPath:   string(p.TranscriptPath),
		Cwd:              string(p.Cwd),
		Prompt:           string(p.Prompt),
		NotificationType: notificationType(p.NotificationType),
		Message:          string(p.Message),
		Reason:           string(p.Reason),
		Model:            string(p.Model),
		ToolName:         string(p.ToolName),
		Source:           string(p.Source),
		AgentID:          string(p.AgentID),
	}
	// A tool_input that isn't an object gives no summary.
	var input toolInput
	if len(p.ToolInput) > 0 {
		_ = json.Unmarshal(p.ToolInput, &input)
	}
	if e.Name == "PreToolUse" && (e.ToolName == "Bash" || e.ToolName == "Monitor") {
		e.Command = string(input.Command)
	}
	if e.Name == "PostToolUse" {
		switch e.ToolName {
		case "Edit", "Write", "MultiEdit", "NotebookEdit":
			e.Changed = true
		case "Bash":
			e.Changed = strings.Contains(string(input.Command), "git commit")
		}
	}
	switch e.ToolName {
	case "Bash":
		summary := string(input.Description)
		if strings.TrimSpace(summary) == "" {
			summary = string(input.Command)
		}
		e.ToolSummary = cut(oneLine(summary), SummaryLength)
	case "Edit", "Write", "Read", "NotebookEdit":
		if file := string(input.FilePath); file != "" {
			e.ToolSummary = cut(path.Base(file), SummaryLength)
		}
	}
	// Only here: after a Stop it's the whole of Claude's last reply.
	if e.Name == "StopFailure" {
		e.Error, e.LastMessage = string(p.Error), string(p.LastMessage)
	}
	if e.Name == "Stop" {
		e.Reply = cutWords(string(p.LastMessage), replyLength)
	}
	e.Running = running(p.BackgroundTasks)
	return e, nil
}

// notificationType is notification_type as text. Absent or null is empty (an
// ask, as the floatterm takes it). A string is itself. Anything else, an empty
// string included, is returned as the JSON written (`""`, `{}`), which is
// never one of the ask types: the floatterm doesn't take those as asks either.
func notificationType(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return s
	}
	return string(raw)
}

// running counts the background tasks still in flight. A background_tasks
// that isn't a list counts none, and an entry that isn't an object isn't
// running, so an oddly shaped list can't keep a tab working for ever.
func running(raw json.RawMessage) int {
	var tasks []json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &tasks) != nil {
		return 0
	}
	n := 0
	for _, t := range tasks {
		var fields map[string]json.RawMessage
		if json.Unmarshal(t, &fields) != nil || fields == nil {
			continue
		}
		if stillRunning(fields["status"]) {
			n++
		}
	}
	return n
}

// runningWords are what a background task's status reads as while it is in
// flight. The status names aren't documented, so anything else is taken as
// finished, and a tab can't be left saying working for ever.
var runningWords = []string{"run", "pend", "progress", "start", "queue", "wait", "active"}

// stillRunning reports whether a background task with this raw status is in
// flight: no status, or a text status that reads as running.
func stillRunning(status json.RawMessage) bool {
	if len(status) == 0 || string(status) == "null" {
		return true
	}
	var s string
	if json.Unmarshal(status, &s) != nil {
		return false
	}
	s = strings.ToLower(s)
	for _, word := range runningWords {
		if strings.Contains(s, word) {
			return true
		}
	}
	return false
}

// oneLine joins s's words with single spaces.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// cut shortens s to at most n characters, the last being "…" when it was cut.
func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// cutWords is cut, less the word it cuts through: half a key can't be told
// from any other text.
func cutWords(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	s = string(r[:n-2])
	return s[:strings.LastIndexAny(s, " \t\n")+1] + "\n…"
}
