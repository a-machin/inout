package digest

import (
	"bytes"
	"strings"
	"time"
)

// Message is something said in a session: by Ash, or by Claude. It is as
// written, so it needs redacting before it's kept anywhere.
type Message struct {
	At     time.Time // zero when the record doesn't say
	Claude bool
	Text   string
}

// Said is what one line of a main session's transcript says, and false for a
// line where neither Ash nor Claude says anything: a tool call or its output,
// thinking, a subagent's, and what Claude Code or InOut put in.
func Said(data []byte) (Message, bool) {
	// Most of a transcript is tool output, so what plainly is that isn't
	// decoded. Quotes in a message are escaped, so these are never its words.
	switch {
	case bytes.Contains(data, []byte(`"type":"assistant"`)):
		if !bytes.Contains(data, []byte(`"text"`)) {
			return Message{}, false
		}
	case bytes.Contains(data, []byte(`"type":"tool_result"`)):
		return Message{}, false
	case !bytes.Contains(data, []byte(`"user"`)) && !bytes.Contains(data, []byte(`"assistant"`)) && !bytes.Contains(data, []byte(`"queued_command"`)):
		return Message{}, false
	}
	var l line
	if decode(data, &l) != nil || bool(l.IsSidechain) {
		return Message{}, false
	}
	var m Message
	switch l.Type {
	case "assistant":
		if l.Message.Model == "<synthetic>" {
			return Message{}, false
		}
		m.Claude, m.Text = true, strings.TrimSpace(textOf(l.Message.Content))
	case "user":
		if l.notAsh() {
			return Message{}, false
		}
		for _, b := range blocks(l.Message.Content) {
			if b.Type == "tool_result" {
				return Message{}, false
			}
		}
		m.Text = ownWords(textOf(l.Message.Content))
	case "attachment":
		a := &l.Attachment
		if a.Type != "queued_command" || a.CommandMode != "" && a.CommandMode != "prompt" || l.queuedElsewhere() {
			return Message{}, false
		}
		m.Text = ownWords(textOf(a.Prompt))
	}
	m.At, _ = time.Parse(time.RFC3339, l.Timestamp)
	return m, m.Text != ""
}
