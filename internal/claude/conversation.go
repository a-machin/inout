package claude

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/conversation"
)

// wireEntry is the part of a transcript's record that has a place in
// conversation.Entry.
type wireEntry struct {
	Type             string          `json:"type"`
	Subtype          string          `json:"subtype"`
	UUID             string          `json:"uuid"`
	SessionID        string          `json:"sessionId"`
	Timestamp        string          `json:"timestamp"`
	Cwd              string          `json:"cwd"`
	Branch           string          `json:"gitBranch"`
	IsSidechain      wireFlag        `json:"isSidechain"`
	IsMeta           wireFlag        `json:"isMeta"`
	IsSynthetic      wireFlag        `json:"isSynthetic"`
	IsCompactSummary wireFlag        `json:"isCompactSummary"`
	Origin           wireOrigin      `json:"origin"`
	Content          json.RawMessage `json:"content"`
	Message          struct {
		Model   string     `json:"model"`
		Content wireBlocks `json:"content"`
		Usage   *struct {
			Input         int `json:"input_tokens"`
			CacheCreation int `json:"cache_creation_input_tokens"`
			CacheRead     int `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
	Attachment struct {
		Type          string          `json:"type"`
		Prompt        json.RawMessage `json:"prompt"`
		Content       json.RawMessage `json:"content"`
		CommandMode   string          `json:"commandMode"`
		IsMeta        wireFlag        `json:"isMeta"`
		Origin        wireOrigin      `json:"origin"`
		HookName      string          `json:"hookName"`
		Command       string          `json:"command"`
		BlockingError struct {
			Command string `json:"command"`
		} `json:"blockingError"`
	} `json:"attachment"`
}

type wireBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	// Content is a result's, decoded with the block: it's most of a transcript,
	// and as a RawMessage it would be copied and gone over once more.
	Content any `json:"content"`
}

// wireBlocks is a message's content, decoded where it is in the line rather
// than copied out of it first.
type wireBlocks []wireBlock

func (c *wireBlocks) UnmarshalJSON(data []byte) error {
	*c = blocksOf(data)
	return nil
}

// wireInput is what the tools we know take.
type wireInput struct {
	Command  string  `json:"command"`
	Path     string  `json:"file_path"`
	Notebook string  `json:"notebook_path"`
	Old      *string `json:"old_string"`
	New      *string `json:"new_string"`
	Content  *string `json:"content"`
	Edits    []struct {
		Old *string `json:"old_string"`
		New *string `json:"new_string"`
	} `json:"edits"`
}

// wireOrigin is where a message came from. A bare string is taken as the kind.
type wireOrigin struct{ Kind string }

func (o *wireOrigin) UnmarshalJSON(data []byte) error {
	var full struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(data, &o.Kind) != nil && json.Unmarshal(data, &full) == nil {
		o.Kind = full.Kind
	}
	return nil
}

// wireFlag is true for anything but false and null. These say a message isn't
// the person's, so one written in a way we don't expect has to count.
type wireFlag bool

func (f *wireFlag) UnmarshalJSON(data []byte) error {
	*f = string(data) != "false" && string(data) != "null"
	return nil
}

// decodeLoosely is json.Unmarshal that puts up with a field of a type we don't
// expect: the rest is still read.
func decodeLoosely(data []byte, into any) error {
	err := json.Unmarshal(data, into)
	var odd *json.UnmarshalTypeError
	if errors.As(err, &odd) && odd.Field != "" {
		return nil
	}
	return err
}

// syntheticModel is the model of a reply Claude Code wrote itself.
const syntheticModel = "<synthetic>"

// decodeEntry reads one line of a transcript into e. subagent is whether the
// file is a subagent's.
func decodeEntry(line []byte, subagent bool, e *conversation.Entry) {
	var w wireEntry
	if decodeLoosely(line, &w) != nil {
		e.Bad = true
		return
	}
	e.ID, e.Conversation, e.Cwd, e.Branch = w.UUID, w.SessionID, w.Cwd, w.Branch
	e.Time, _ = time.Parse(time.RFC3339, w.Timestamp)
	e.Subagent = subagent || bool(w.IsSidechain)
	e.Role = conversation.RoleSystem
	switch w.Type {
	case "user":
		e.Role = conversation.RoleUser
		addUser(e, &w, w.Message.Content, "")
	case "assistant":
		e.Role, e.Model = conversation.RoleAgent, w.Message.Model
		if u := w.Message.Usage; u != nil {
			e.Usage = &conversation.Usage{Context: u.Input + u.CacheCreation + u.CacheRead}
		}
		addReply(e, &w)
	case "system":
		if w.Subtype == "compact_boundary" {
			e.Parts = append(e.Parts, conversation.Part{Kind: conversation.Compaction})
			return
		}
		if text := blockText(w.Content); text != "" {
			p := conversation.Part{Kind: conversation.Message, Origin: conversation.Program, Text: text}
			if w.Subtype == "local_command" {
				p.Origin, p.Guessed = originOf(text)
				p.Commands = commandsIn(&p)
			}
			e.Parts = append(e.Parts, p)
		}
	case "attachment":
		addAttachment(e, &w)
	}
}

func addReply(e *conversation.Entry, w *wireEntry) {
	recorded := recordedOrigin(w)
	if w.Message.Model == syntheticModel {
		recorded = conversation.Program
	}
	said := recorded
	if said == "" {
		said = conversation.Agent
	}
	for _, b := range w.Message.Content {
		switch b.Type {
		case "text":
			e.Parts = append(e.Parts, conversation.Part{Kind: conversation.Message, Origin: said, Text: b.Text})
		case "tool_use":
			e.Parts = append(e.Parts, conversation.Part{Kind: conversation.ToolCall, Origin: recorded, Call: callOf(&b)})
		default:
			e.Parts = append(e.Parts, conversation.Part{Kind: conversation.Other, Origin: recorded, Other: b.Type})
		}
	}
}

// addUser adds what a user record, or a message queued for one, says. whole is
// the origin of its words when something other than its flags or they say.
func addUser(e *conversation.Entry, w *wireEntry, list []wireBlock, whole conversation.Origin) {
	recorded := recordedOrigin(w)
	if recorded != "" {
		whole = recorded
	} else if whole == "" && e.Subagent {
		whole = conversation.Agent // what the session asked of it
	}
	results := slices.ContainsFunc(list, func(b wireBlock) bool { return b.Type == "tool_result" })
	var said []string
	for _, b := range list {
		p := conversation.Part{Kind: conversation.Message, Origin: whole, Text: b.Text}
		switch {
		case b.Type == "tool_result":
			p = conversation.Part{Kind: conversation.ToolResult, Origin: recorded, Result: resultOf(&b)}
		case b.Type != "text":
			p = conversation.Part{Kind: conversation.Other, Origin: recorded, Other: b.Type}
		case strings.HasPrefix(strings.TrimSpace(b.Text), interruptedText):
			p.Kind = conversation.Interruption
			if whole == "" {
				p.Origin, p.Guessed = conversation.Program, true
			}
		default:
			said = append(said, b.Text)
			if whole == "" {
				p.Origin, p.Guessed = originOf(b.Text)
				if results && p.Origin == conversation.Person {
					p.Origin, p.Guessed = conversation.Injected, true
				}
				p.Commands = commandsIn(&p)
			}
		}
		e.Parts = append(e.Parts, p)
	}
	if whole == "" && !results {
		e.Typed = ownWords(strings.Join(said, "\n"))
	}
}

func addAttachment(e *conversation.Entry, w *wireEntry) {
	a := &w.Attachment
	switch a.Type {
	case "queued_command":
		e.Role, e.Queued = conversation.RoleUser, true
		w.IsMeta = w.IsMeta || a.IsMeta
		if recordedOrigin(w) == "" {
			w.Origin = a.Origin // either can say it isn't the person's
		}
		var whole conversation.Origin
		switch a.CommandMode {
		case "", "prompt":
		case "bash":
			whole = conversation.Command
		case "task-notification":
			whole = conversation.TaskNotice
		default:
			whole = conversation.Injected
		}
		addUser(e, w, blocksOf(a.Prompt), whole)
		for i := range e.Parts {
			if p := &e.Parts[i]; whole == conversation.Command && p.Origin == whole && p.Kind == conversation.Message {
				p.Commands = []string{p.Text}
			}
		}
	case "hook_blocking_error", "hook_non_blocking_error":
		h := &conversation.Hook{Name: a.HookName, Command: a.Command, Blocked: a.Type == "hook_blocking_error"}
		if h.Blocked && h.Command == "" {
			h.Command = a.BlockingError.Command
		}
		e.Parts = append(e.Parts, conversation.Part{Kind: conversation.HookError, Hook: h})
	case "hook_additional_context":
		text := blockText(a.Content)
		var lines []string
		if json.Unmarshal(a.Content, &lines) == nil {
			text = strings.Join(lines, "\n")
		}
		e.Parts = append(e.Parts, conversation.Part{Kind: conversation.Message, Origin: conversation.HookText, Text: text})
	}
}

// recordedOrigin is where a record says all of it came from, or "" when it
// doesn't say.
func recordedOrigin(w *wireEntry) conversation.Origin {
	switch {
	case w.Origin.Kind == "peer":
		return conversation.Session
	case w.Origin.Kind == "task-notification":
		return conversation.TaskNotice
	case bool(w.IsMeta):
		return conversation.Injected
	case bool(w.IsSynthetic):
		return conversation.Program
	case bool(w.IsCompactSummary):
		return conversation.Summary
	}
	return ""
}

const interruptedText = "[Request interrupted by user"

// Text a user record holds that the person didn't type, where nothing but the
// text says so.
var (
	reminders = regexp.MustCompile(`(?s)<system-reminder>.*?(</system-reminder>|$)|<ide_[a-z_]+>.*?</ide_[a-z_]+>`)
	bashInput = regexp.MustCompile(`(?s)<bash-input>(.*?)</bash-input>`)
	// A message that starts with a tag is Claude Code's. An <ide_ one is only
	// left when it was never closed.
	startTag = regexp.MustCompile(`^(<[a-z][a-z-]*[\s>]|<ide_)`)
)

// pastedTag starts a block the person pasted, which is still theirs.
const pastedTag = "<pasted"

// starts are the known ways a message that isn't the person's starts, before
// any tag we don't know. One with < counts only when it is a whole tag.
var starts = []struct {
	text   string
	origin conversation.Origin
}{
	{"<bash-input>", conversation.Command},
	{"<command-", conversation.Command},
	{"<bash-", conversation.CommandOutput},
	{"<local-command-caveat>", conversation.Injected},
	{"<local-command-", conversation.CommandOutput},
	{"<task-notification", conversation.TaskNotice},
	{"<teammate-message", conversation.Session},
	{interruptedText, conversation.Program}, // after a reminder: a block that starts with it is an Interruption
	{"Caveat: ", conversation.Injected},
	{"This session is being continued from a previous conversation", conversation.Summary},
}

// originOf is where a user's message came from by its words, and whether that
// is a guess: it is unless the person typed it.
func originOf(text string) (origin conversation.Origin, guessed bool) {
	text = strings.TrimSpace(text)
	own := strings.TrimSpace(reminders.ReplaceAllString(text, ""))
	if own == "" && text != "" {
		return conversation.Injected, true
	}
	tag := startTag.MatchString(own)
	for _, s := range starts {
		if strings.HasPrefix(own, s.text) && (tag || s.text[0] != '<') {
			return s.origin, true
		}
	}
	switch {
	case conversation.FromInOut(own):
		return conversation.InOut, true
	case tag && !strings.HasPrefix(own, pastedTag):
		return conversation.Injected, true
	}
	return conversation.Person, false
}

// ownWords is what the person typed of a message, or "" when none of it is
// theirs.
func ownWords(text string) string {
	if origin, _ := originOf(text); origin != conversation.Person {
		return ""
	}
	return strings.TrimSpace(reminders.ReplaceAllString(text, ""))
}

// commandsIn is the shell commands in a message that is one run with !.
func commandsIn(p *conversation.Part) []string {
	if p.Origin != conversation.Command || !strings.HasPrefix(strings.TrimSpace(p.Text), "<bash-input>") {
		return nil
	}
	var out []string
	for _, m := range bashInput.FindAllStringSubmatch(p.Text, -1) {
		out = append(out, m[1])
	}
	return out
}

// blocksOf is a message's content as blocks, a plain string being one text
// block. One that isn't a block at all is given with no type.
func blocksOf(content json.RawMessage) []wireBlock {
	if len(content) == 0 {
		return nil
	}
	if content[0] == '"' {
		var s string
		if json.Unmarshal(content, &s) != nil {
			return nil
		}
		return []wireBlock{{Type: "text", Text: s}}
	}
	var out []wireBlock
	if json.Unmarshal(content, &out) == nil {
		return out
	}
	var each []json.RawMessage
	if json.Unmarshal(content, &each) != nil {
		return nil
	}
	out = make([]wireBlock, len(each))
	for i := range each {
		if decodeLoosely(each[i], &out[i]) != nil {
			out[i] = wireBlock{}
		}
	}
	return out
}

// blockText is the text blocks of content, joined.
func blockText(content json.RawMessage) string {
	var parts []string
	for _, b := range blocksOf(content) {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// resultText is the text of what a call gave back: a string, or blocks.
func resultText(content any) string {
	list, blocks := content.([]any)
	if !blocks {
		text, _ := content.(string)
		return text
	}
	var parts []string
	for _, b := range list {
		if b, _ := b.(map[string]any); b["type"] == "text" {
			text, _ := b["text"].(string)
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

func callOf(b *wireBlock) *conversation.Call {
	c := &conversation.Call{ID: b.ID, Name: b.Name, Kind: callKind(b.Name), Input: b.Input}
	var in wireInput
	if len(b.Input) == 0 || decodeLoosely(b.Input, &in) != nil {
		return c
	}
	c.Path = in.Path
	if c.Path == "" {
		c.Path = in.Notebook
	}
	if c.Kind == conversation.Shell {
		c.Command = in.Command
	}
	change := func(before, after *string) {
		if before != nil && after != nil {
			c.Edits = append(c.Edits, conversation.Edit{Path: c.Path, Before: *before, After: *after})
		}
	}
	switch b.Name {
	case "Edit":
		change(in.Old, in.New)
	case "MultiEdit":
		for _, one := range in.Edits {
			change(one.Old, one.New)
		}
	case "Write":
		if in.Content != nil {
			c.Edits = []conversation.Edit{{Path: c.Path, After: *in.Content, Whole: true}}
		}
	}
	return c
}

func callKind(tool string) conversation.CallKind {
	switch tool {
	case "Bash":
		return conversation.Shell
	case "Edit", "MultiEdit", "Write", "NotebookEdit":
		return conversation.EditFile
	case "Read", "Grep", "Glob", "LS":
		return conversation.ReadFile
	case "ScheduleWakeup", "CronCreate", "Monitor":
		return conversation.Timer
	}
	if strings.HasSuffix(tool, "__watch") {
		return conversation.Timer
	}
	return conversation.OtherCall
}

func resultOf(b *wireBlock) *conversation.Result {
	r := &conversation.Result{CallID: b.ToolUseID, Status: conversation.OK, Text: resultText(b.Content)}
	if !b.IsError {
		return r
	}
	r.Status = conversation.Failed
	text := strings.TrimSpace(r.Text)
	if !strings.HasPrefix(text, "The user doesn't want to") {
		return r
	}
	refused := strings.HasPrefix(text, "The user doesn't want to proceed with this tool use") ||
		strings.HasPrefix(text, "The user doesn't want to take this action right now")
	r.Status = conversation.Stopped
	if refused && !strings.Contains(text, "stopped while running") {
		r.Status = conversation.Rejected
	}
	return r
}

// mayHave reports whether a line could have something want asks for, without
// decoding it. Most of a transcript is tool output. Quotes inside a string are
// escaped, so these are never someone's words.
func mayHave(line []byte, want conversation.Want) bool {
	has := func(s string) bool { return bytes.Contains(line, []byte(s)) }
	switch {
	case want == conversation.Everything:
		return true
	case want&conversation.Results != 0 && has(`"tool_result"`),
		want&conversation.Calls != 0 && has(`"tool_use"`),
		want&conversation.Usages != 0 && has(`"usage"`),
		want&conversation.Events != 0 && (has(`"compact_boundary"`) || has(`"hook_blocking_error"`) || has(`"hook_non_blocking_error"`)):
		return true
	case want&conversation.Messages == 0:
		return false
	case has(`"type":"assistant"`): // before results: a call's input can look like one
		// A reply in plain text has no calls beside it, but a call's input can
		// have a content of its own.
		return has(`"text"`) || has(`"content":"`) && !has(`"tool_use"`)
	case has(`"type":"tool_result"`):
		return false
	}
	return has(`"user"`) || has(`"assistant"`) || has(`"system"`) || has(`"queued_command"`) || has(`"hook_additional_context"`)
}
