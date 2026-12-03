package claude

import (
	"encoding/json"
	"io"
	"path"
	"strconv"
	"strings"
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
}

// SummaryLength is the most characters ToolSummary keeps, "…" included.
const SummaryLength = 40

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

// task is one entry of a Stop's background_tasks. Status is kept raw to tell
// a missing or null status (still running) from one that isn't text.
type task struct {
	Status json.RawMessage `json:"status"`
}

func (k *task) UnmarshalJSON(data []byte) error {
	var v struct {
		Status json.RawMessage `json:"status"`
	}
	if json.Unmarshal(data, &v) != nil {
		// Not an object: not a task that is running.
		k.Status = json.RawMessage(`false`)
		return nil
	}
	k.Status = v.Status
	return nil
}

// payload is the hook's JSON, decoding only the fields InOut reads; the rest
// (a PostToolUse's tool_response can be megabytes) is skipped.
type payload struct {
	HookEventName    text `json:"hook_event_name"`
	SessionID        text `json:"session_id"`
	TranscriptPath   text `json:"transcript_path"`
	Cwd              text `json:"cwd"`
	Prompt           text `json:"prompt"`
	NotificationType text `json:"notification_type"`
	Message          text `json:"message"`
	Reason           text `json:"reason"`
	Model            text `json:"model"`
	ToolName         text `json:"tool_name"`
	ToolInput        struct {
		Command     text `json:"command"`
		Description text `json:"description"`
		FilePath    text `json:"file_path"`
	} `json:"tool_input"`
	BackgroundTasks []task `json:"background_tasks"`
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
		NotificationType: string(p.NotificationType),
		Message:          string(p.Message),
		Reason:           string(p.Reason),
		Model:            string(p.Model),
		ToolName:         string(p.ToolName),
	}
	switch e.ToolName {
	case "Bash":
		summary := string(p.ToolInput.Description)
		if strings.TrimSpace(summary) == "" {
			summary = string(p.ToolInput.Command)
		}
		e.ToolSummary = cut(oneLine(summary), SummaryLength)
	case "Edit", "Write", "Read", "NotebookEdit":
		if file := string(p.ToolInput.FilePath); file != "" {
			e.ToolSummary = cut(path.Base(file), SummaryLength)
		}
	}
	for _, t := range p.BackgroundTasks {
		if stillRunning(t.Status) {
			e.Running++
		}
	}
	return e, nil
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
