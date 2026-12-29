package record

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/conversation"
)

const (
	// MaxTurn is what the turn given to Claude is cut to, keeping the prompt and the
	// end (where the outcome is).
	MaxTurn = 20000
	// MaxPrompt is what the prompt is cut to.
	MaxPrompt = 2000
)

// ReadTurn is the latest turn in the conversation at path, as text for the small
// Claude: the branch, A's prompt, the agent's replies and the tools it ran with short
// results, redacted. ok is false when there's no prompt in the conversation. It reads
// back from the end, as far as that prompt; a record that can't be read (a half-written
// last one) is passed over.
func ReadTurn(r conversation.Reader, path string) (turn string, ok bool, err error) {
	var entries []conversation.Entry
	var prompt, branch string
	_, err = r.ReadBack(path, 0, conversation.Everything, func(e *conversation.Entry) bool {
		if e.Bad || e.Queued || e.Role == conversation.RoleSystem {
			return true
		}
		// The branch as the turn ended, as Claude may have switched during it.
		if branch == "" {
			branch = e.Branch
		}
		if prompt, ok = promptText(e); ok {
			return false
		}
		if !e.Subagent {
			kept := *e
			kept.Raw = nil // only good until this returns
			entries = append(entries, kept)
		}
		return true
	})
	if err != nil || !ok {
		return "", false, err
	}
	slices.Reverse(entries)

	head := "User: " + cut(trim(prompt), MaxPrompt)
	if branch != "" {
		head = "Branch: " + branch + "\n" + head
	}
	body := strings.Join(describe(entries), "\n")
	if len(head)+len(body) > MaxTurn {
		keep := MaxTurn - len(head)
		body = "(earlier part of the turn left out)\n…" + body[runeStart(body, len(body)-keep):]
	}
	return head + "\n" + body, true, nil
}

// LastQuestion is the last line of the agent's last reply in the conversation
// at path when that line ends in a question, redacted, or "".
func LastQuestion(r conversation.Reader, path string) (string, error) {
	line := ""
	_, err := r.ReadBack(path, 0, conversation.Everything, func(e *conversation.Entry) bool {
		if e.Bad || e.Queued || e.Role == conversation.RoleSystem || e.Subagent {
			return true
		}
		if _, prompt := promptText(e); prompt {
			return false // no reply since
		}
		if e.Role != conversation.RoleAgent {
			return true
		}
		text := ""
		for _, p := range e.Parts {
			if p.Kind == conversation.Message && trim(p.Text) != "" {
				text = trim(p.Text)
			}
		}
		if text == "" {
			return true
		}
		line = text[strings.LastIndexByte(text, '\n')+1:]
		return false
	})
	// Markdown can close after the question mark: **Shall I push?**
	line = strings.Trim(line, " \t*_`\"”")
	if err != nil || !strings.HasSuffix(line, "?") {
		return "", err
	}
	return trim(Redact(line)), nil
}

var (
	interrupted      = regexp.MustCompile(`^[\t\n\v\f\r ]*\[Request interrupted`)
	taskNotification = regexp.MustCompile(`^[\t\n\v\f\r ]*<task-notification>`)
)

// promptText is the text of a message A typed, or false for anything else: tool
// results, skill text and what else is put in for the agent, background tasks and other
// sessions reporting back, and interruptions. A slash command, a compaction's summary
// and what a command printed still count, as they always have here: a part's Origin
// tells those apart.
func promptText(e *conversation.Entry) (string, bool) {
	if e.Role != conversation.RoleUser || e.Subagent || len(e.Parts) == 0 || e.Has(conversation.ToolResult) {
		return "", false
	}
	for _, p := range e.Parts {
		if p.Guessed {
			continue
		}
		switch p.Origin {
		case conversation.Session, conversation.TaskNotice, conversation.Injected:
			return "", false
		}
	}
	text := e.Words()
	return text, !interrupted.MatchString(text) && !taskNotification.MatchString(text)
}

// Looking around is routine; only a failure is worth passing on. These are, as is
// anything that reads files.
var quiet = map[string]bool{"TodoWrite": true, "ToolSearch": true}

// runeStart moves i forward to the start of a character, so a cut never leaves half
// of one (the floatterm cut bytes).
func runeStart(s string, i int) int {
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return i
}

// runeEnd moves i back to the start of a character.
func runeEnd(s string, i int) int {
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}

// cut is text redacted and cut to limit bytes. Redacted before cutting, so a secret
// cut part-way can't slip through as a piece.
func cut(text string, limit int) string {
	text = Redact(text)
	if len(text) <= limit {
		return text
	}
	return text[:runeEnd(text, limit)] + " …"
}

// tail is the last limit bytes of text, redacted: where a command's outcome usually
// is.
func tail(text string, limit int) string {
	text = trim(Redact(text))
	if len(text) <= limit {
		return text
	}
	return "… " + text[runeStart(text, len(text)-limit):]
}

// encode is a tool's input as JSON, for its line.
func encode(input json.RawMessage) string {
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.UseNumber()
	fields := map[string]any{}
	if dec.Decode(&fields) != nil || fields == nil {
		fields = map[string]any{}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(fields); err != nil {
		return ""
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// describe is the turn's lines from the entries after its prompt.
func describe(entries []conversation.Entry) []string {
	var lines []string
	calls := map[string]*conversation.Call{}
	for _, e := range entries {
		for _, p := range e.Parts {
			switch p.Kind {
			case conversation.Message:
				if text := trim(p.Text); e.Role == conversation.RoleAgent && text != "" {
					lines = append(lines, "Claude: "+trim(Redact(p.Text)))
				}
			case conversation.ToolCall:
				calls[p.Call.ID] = p.Call
				if line := called(p.Call); line != "" {
					lines = append(lines, line)
				}
			case conversation.ToolResult:
				if line := gaveBack(calls[p.Result.CallID], p.Result); line != "" {
					lines = append(lines, line)
				}
			}
		}
	}
	return lines
}

// called is a call's line, "" for one that's routine.
func called(c *conversation.Call) string {
	switch {
	case c.Kind == conversation.Shell:
		return "$ " + cut(c.Command, 400)
	case c.Kind == conversation.EditFile:
		did, path := "Edited", c.Path
		if c.Name == "Write" || len(c.Edits) > 0 && c.Edits[0].Whole {
			did = "Wrote"
		}
		if path == "" {
			path = "?"
		}
		return did + " " + path
	case c.Kind == conversation.ReadFile || quiet[c.Name]:
		return ""
	}
	return "Tool " + c.Name + ": " + cut(encode(c.Input), 200)
}

// gaveBack is the line of what call c gave back, "" for one not worth a line. c is
// nil when the turn doesn't have it.
func gaveBack(c *conversation.Call, r *conversation.Result) string {
	failed := r.Status != conversation.OK && r.Status != conversation.Unknown
	switch {
	case c != nil && c.Kind == conversation.Shell && failed:
		return "  -> failed: " + tail(r.Text, 400)
	case c != nil && c.Kind == conversation.Shell:
		return "  -> ok: " + tail(r.Text, 200)
	case failed:
		name := "tool"
		if c != nil {
			name = c.Name
		}
		return "  -> " + name + " failed: " + tail(r.Text, 200)
	case c == nil || c.Kind == conversation.EditFile || c.Kind == conversation.ReadFile || quiet[c.Name]:
		return ""
	}
	return "  -> " + cut(trim(r.Text), 200)
}
