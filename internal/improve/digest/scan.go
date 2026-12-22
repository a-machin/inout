package digest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// kind is what an event is a sign of.
type kind int

const (
	typed        kind = iota // a message from Ash
	correction               // one that pushes back; label is the topic
	interruption             // label is what Claude was doing
	rejection                // label is the tool
	toolError                // label is the tool and what went wrong
	hookError                // label is the hook
	command                  // a shell command Claude ran
	ownCommand               // one Ash ran with !
	compaction
)

// event is one thing that happened in a session. text is set only for
// Ash's own words, and is as typed: it goes through excerpt before it is
// shown. label is safe to show.
type event struct {
	kind    kind
	id      string // the same for a record copied into another transcript
	session string
	cwd     string
	label   string
	text    string
}

// source is one transcript. session is the main session's, for a subagent's
// too.
type source struct {
	path, session string
	subagent      bool
}

// found is what is under the projects folder for the week.
type found struct {
	files       []source
	toolResults map[string]int // saved tool outputs, by session
	unreadable  int
}

// findFiles lists the transcripts under root changed since then. Saved tool
// outputs are counted and never opened, and links aren't followed.
func findFiles(root string, since time.Time) (found, error) {
	out := found{toolResults: map[string]int{}}
	// The folder itself may be a link (a dotfiles setup).
	if to, err := filepath.EvalSymlinks(root); err == nil {
		root = to
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == root {
				return err
			}
			out.unreadable++
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".jsonl" && ext != ".txt" {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.ModTime().Before(since) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		// <project>/<session>.jsonl, or <project>/<session>/<folder>/...
		parts := strings.Split(rel, string(filepath.Separator))
		switch {
		case len(parts) == 2 && ext == ".jsonl":
			out.files = append(out.files, source{path: path, session: strings.TrimSuffix(parts[1], ext)})
		case len(parts) > 3 && parts[2] == "subagents" && ext == ".jsonl":
			out.files = append(out.files, source{path: path, session: parts[1], subagent: true})
		case len(parts) > 3 && parts[2] == "tool-results" && ext == ".txt":
			out.toolResults[parts[1]]++
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return out, err
}

// origin is where a message came from. A bare string is taken as the kind.
type origin struct{ Kind string }

func (o *origin) UnmarshalJSON(data []byte) error {
	var full struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(data, &o.Kind) != nil && json.Unmarshal(data, &full) == nil {
		o.Kind = full.Kind
	}
	return nil
}

// flag is true for anything but false and null. These say a message isn't
// Ash's, so one written in a way we don't expect has to count.
type flag bool

func (f *flag) UnmarshalJSON(data []byte) error {
	*f = string(data) != "false" && string(data) != "null"
	return nil
}

// line is the part of a transcript's record the digest looks at.
type line struct {
	Type             string          `json:"type"`
	Subtype          string          `json:"subtype"`
	UUID             string          `json:"uuid"`
	Timestamp        string          `json:"timestamp"`
	Cwd              string          `json:"cwd"`
	IsSidechain      flag            `json:"isSidechain"`
	IsMeta           flag            `json:"isMeta"`
	IsSynthetic      flag            `json:"isSynthetic"`
	IsCompactSummary flag            `json:"isCompactSummary"`
	Origin           origin          `json:"origin"`
	Content          json.RawMessage `json:"content"`
	Message          struct {
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Attachment struct {
		Type          string          `json:"type"`
		Prompt        json.RawMessage `json:"prompt"`
		CommandMode   string          `json:"commandMode"`
		IsMeta        flag            `json:"isMeta"`
		Origin        origin          `json:"origin"`
		HookName      string          `json:"hookName"`
		Command       string          `json:"command"`
		BlockingError struct {
			Command string `json:"command"`
		} `json:"blockingError"`
	} `json:"attachment"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
	Input     struct {
		Command string `json:"command"`
	} `json:"input"`
}

// decode is json.Unmarshal that puts up with a field of a type we don't
// expect: the rest of the record is still read.
func decode(data []byte, into any) error {
	err := json.Unmarshal(data, into)
	var odd *json.UnmarshalTypeError
	if errors.As(err, &odd) && odd.Field != "" {
		return nil
	}
	return err
}

// blocks is a message's content as blocks, a plain string being one text
// block.
func blocks(content json.RawMessage) []block {
	content = bytes.TrimSpace(content)
	if len(content) == 0 {
		return nil
	}
	if content[0] == '"' {
		var s string
		if json.Unmarshal(content, &s) != nil {
			return nil
		}
		return []block{{Type: "text", Text: s}}
	}
	var out []block
	if decode(content, &out) != nil {
		return nil
	}
	return out
}

// textOf is the text blocks of content, joined.
func textOf(content json.RawMessage) string {
	var parts []string
	for _, b := range blocks(content) {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// scanned is what one transcript holds for the week.
type scanned struct {
	events   []event
	cwd      string // the first folder it ran in during the week, "" when nothing did
	badLines int
}

// scanner is where a transcript has got to.
type scanner struct {
	scanned
	source
	since    time.Time
	in       bool              // whether the record being read is from the week
	rec      line              // that record
	n        int               // its line
	tools    map[string]string // each call's tool, for its result
	doing    string            // what Claude last did
	replied  bool              // whether Claude has done anything yet to push back on
	rejected bool              // whether Ash turned a call down since Claude last did anything
}

// scan reads the transcript f. Records from before since only say what the
// later ones are about: which tool a result is for, or that there was a
// reply to push back on.
func scan(f source, since time.Time) (scanned, error) {
	file, err := os.Open(f.path)
	if err != nil {
		return scanned{}, err
	}
	defer file.Close()
	s := &scanner{source: f, since: since, tools: map[string]string{}}
	rd := bufio.NewReaderSize(file, 1<<20)
	for {
		data, err := rd.ReadBytes('\n')
		if len(bytes.TrimSpace(data)) > 0 {
			s.n++
			s.rec = line{}
			switch {
			case decode(data, &s.rec) == nil:
				s.record()
			case err == nil:
				s.badLines++
			}
			// A last line with no end is still being written: not a bad one.
		}
		if err == io.EOF {
			return s.scanned, nil
		}
		if err != nil {
			return s.scanned, err
		}
	}
}

func (s *scanner) record() {
	at, err := time.Parse(time.RFC3339, s.rec.Timestamp)
	s.in = err == nil && !at.Before(s.since)
	if s.in && s.cwd == "" {
		s.cwd = s.rec.Cwd
	}
	switch s.rec.Type {
	case "assistant":
		if s.rec.Message.Model != "<synthetic>" {
			s.assistant()
		}
	case "user":
		s.user()
	case "system":
		switch s.rec.Subtype {
		case "compact_boundary":
			// A subagent's isn't the session running out of room.
			if !s.subagent && !bool(s.rec.IsSidechain) {
				s.emit(compaction, "", "", "")
			}
		case "local_command":
			s.own(textOf(s.rec.Content))
		}
	case "attachment":
		s.attachment()
	}
}

// emit adds an event for the record being read. id tells apart several from
// one record; a tool call's own id wins, as a call is copied with it.
func (s *scanner) emit(k kind, id, label, text string) {
	if !s.in {
		return
	}
	if !strings.HasPrefix(id, "call:") {
		rec := s.rec.UUID
		if rec == "" {
			rec = fmt.Sprintf("%s:%d", s.path, s.n)
		}
		id = rec + ":" + id
	}
	cwd := s.rec.Cwd
	if cwd == "" {
		cwd = s.cwd
	}
	s.events = append(s.events, event{kind: k, id: id, session: s.session, cwd: cwd, label: label, text: text})
}

func (s *scanner) assistant() {
	s.replied, s.rejected = true, false
	for i, b := range blocks(s.rec.Message.Content) {
		switch b.Type {
		case "text":
			s.doing = "writing a reply"
		case "tool_use":
			s.doing = toolName(b.Name)
			if b.Name == "Bash" {
				ran := commandLabels(b.Input.Command)
				if len(ran) > 0 {
					// The last is what the call was for: cd and set-up come first.
					s.doing += " (" + ran[len(ran)-1] + ")"
				}
				for j, c := range ran {
					id := fmt.Sprintf("%d:%d", i, j)
					if b.ID != "" {
						id = fmt.Sprintf("call:%s:%d", b.ID, j)
					}
					s.emit(command, id, c, "")
				}
			}
			s.tools[b.ID] = s.doing
		}
	}
}

func (s *scanner) user() {
	side := s.subagent || bool(s.rec.IsSidechain)
	results := false
	var text []string
	for i, b := range blocks(s.rec.Message.Content) {
		switch b.Type {
		case "tool_result":
			results = true
			s.result(b)
		case "text":
			if strings.HasPrefix(strings.TrimSpace(b.Text), interruptedText) {
				// Turning a call down interrupts too: that's one act, not two.
				if !side && !s.rejected && !bool(s.rec.IsMeta || s.rec.IsCompactSummary) {
					doing := s.doing
					if doing == "" {
						doing = "starting"
					}
					s.emit(interruption, fmt.Sprint(i), doing, "")
				}
				continue
			}
			text = append(text, b.Text)
		}
	}
	if results || side || s.rec.notAsh() {
		return
	}
	s.typed(strings.Join(text, "\n"))
}

// notAsh reports whether a user record says it isn't something Ash typed.
func (l *line) notAsh() bool {
	return bool(l.IsMeta || l.IsSynthetic || l.IsCompactSummary) || fromElsewhere(l.Origin)
}

// ownWords is what Ash typed of a message's text: without what Claude Code
// put in it, and "" when all of it is Claude Code's or InOut's.
func ownWords(text string) string {
	text = strings.TrimSpace(reminders.ReplaceAllString(text, ""))
	if notTyped.MatchString(text) && !strings.HasPrefix(text, pastedTag) {
		return ""
	}
	return text
}

func fromElsewhere(o origin) bool { return o.Kind == "peer" || o.Kind == "task-notification" }

// result is what a call gave back.
func (s *scanner) result(b block) {
	if !b.IsError {
		return
	}
	tool := s.tools[b.ToolUseID]
	if tool == "" {
		tool = "[tool]"
	}
	id := ""
	if b.ToolUseID != "" {
		id = "call:" + b.ToolUseID + ":result"
	}
	text := textOf(b.Content)
	if isRejection(text) {
		s.rejected = true
		s.emit(rejection, id, tool, "")
		return
	}
	if strings.HasPrefix(strings.TrimSpace(text), "The user doesn't want to") {
		return // stopped while running: the interruption after it counts
	}
	if label, counted := toolErrorLabel(text); counted {
		s.emit(toolError, id, tool+": "+label, "")
	}
}

// typed is a message Ash may have typed.
func (s *scanner) typed(text string) {
	s.own(text)
	if text = ownWords(text); text == "" {
		return
	}
	s.emit(typed, "typed", "", text)
	if s.replied {
		if topic := correctionTopic(text); topic != "" {
			s.emit(correction, "correction", topic, text)
		}
	}
	// What Claude did before this message isn't what Ash stops next.
	s.rejected, s.doing = false, ""
}

// own is the shell commands Ash ran with !, which show in a record as
// <bash-input>.
func (s *scanner) own(text string) {
	if !strings.HasPrefix(strings.TrimSpace(text), "<bash-input>") {
		return
	}
	for i, m := range bashInput.FindAllStringSubmatch(text, -1) {
		for j, c := range commandLabels(m[1]) {
			s.emit(ownCommand, fmt.Sprintf("own%d:%d", i, j), c, "")
		}
	}
}

func (s *scanner) attachment() {
	a := s.rec.Attachment
	switch a.Type {
	case "queued_command":
		if s.subagent || s.rec.queuedElsewhere() {
			return
		}
		switch a.CommandMode {
		case "", "prompt":
			s.typed(textOf(a.Prompt))
		case "bash":
			for i, c := range commandLabels(textOf(a.Prompt)) {
				s.emit(ownCommand, fmt.Sprintf("own%d", i), c, "")
			}
		}
	case "hook_blocking_error", "hook_non_blocking_error":
		did, run := "failed", a.Command
		if a.Type == "hook_blocking_error" {
			did = "blocked"
			if run == "" {
				run = a.BlockingError.Command
			}
		}
		s.emit(hookError, "hook", hookLabel(a.HookName, did, run), "")
	}
}

// queuedElsewhere reports whether a message queued while Claude worked came
// from anyone but Ash.
func (l *line) queuedElsewhere() bool {
	a := &l.Attachment
	return bool(l.IsSidechain || l.IsMeta || a.IsMeta) || fromElsewhere(a.Origin) || fromElsewhere(l.Origin)
}
