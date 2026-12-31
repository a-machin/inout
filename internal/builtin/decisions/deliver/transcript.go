package deliver

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// maxTranscriptLine is the longest transcript line read; a longer one (a
// large tool result, say) is skipped. A variable so a test can shorten it.
var maxTranscriptLine = 64 << 20

// eachLine calls f with each line of a transcript, skipping any longer than
// maxTranscriptLine.
func eachLine(path string, f func(line []byte)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	r := bufio.NewReaderSize(file, 64<<10)
	var line []byte
	tooLong := false
	for {
		part, err := r.ReadSlice('\n')
		if !tooLong {
			line = append(line, part...)
			if len(line) > maxTranscriptLine {
				tooLong, line = true, line[:0]
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if !tooLong && len(bytes.TrimSpace(line)) > 0 {
			f(line)
		}
		line, tooLong = line[:0], false
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// entry is one transcript line, as far as delivery reads it.
type entry struct {
	Type        string `json:"type"`
	IsSidechain bool   `json:"isSidechain"`
	IsMeta      bool   `json:"isMeta"` // Claude Code's own words, not the person's
	Timestamp   string `json:"timestamp"`
	Message     struct {
		ID      string          `json:"id"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// block is one content block of a message.
type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
}

// mainEntries calls f with each of the main session's entries (a
// subagent's, isSidechain, are left out) and its content blocks.
func mainEntries(path string, f func(e entry, bs []block)) error {
	return eachLine(path, func(line []byte) {
		var e entry
		if json.Unmarshal(line, &e) != nil || e.IsSidechain {
			return
		}
		f(e, blocks(e.Message.Content))
	})
}

// blocks is a message's content blocks. Content given as a string is one
// text block.
func blocks(raw json.RawMessage) []block {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []block{{Type: "text", Text: s}}
	}
	var bs []block
	json.Unmarshal(raw, &bs)
	return bs
}

// LastAssistantText is the text of the main session's last assistant
// message that has any. Claude Code writes each content block of a message
// on a line of its own, the lines sharing the message's id, so the text
// blocks of every line of that message are joined by a blank line. It is ""
// when no message has text.
func LastAssistantText(path string) (string, error) {
	return lastText(path, func(entry) bool { return true })
}

// lastText is LastAssistantText over only the assistant entries keep says
// yes to.
func lastText(path string, keep func(entry) bool) (string, error) {
	var last []string
	lastID := ""
	err := mainEntries(path, func(e entry, bs []block) {
		if e.Type != "assistant" || !keep(e) {
			return
		}
		var texts []string
		for _, b := range bs {
			if t := strings.TrimSpace(b.Text); b.Type == "text" && t != "" {
				texts = append(texts, t)
			}
		}
		if len(texts) == 0 {
			return
		}
		if e.Message.ID == "" || e.Message.ID != lastID {
			last = nil
		}
		last, lastID = append(last, texts...), e.Message.ID
	})
	return strings.Join(last, "\n\n"), err
}

// How long ReplyAfter waits for Claude Code to write a reply, and how often
// it looks. Variables so a test can shorten them.
var (
	replyWait = 5 * time.Second
	replyStep = 200 * time.Millisecond
)

// replySkew is how far InOut's clock and Claude Code's may disagree.
const replySkew = 2 * time.Second

// ReplyAfter is the reply Claude wrote at or after since (less replySkew):
// the text of the main session's last assistant message since then, as
// LastAssistantText groups it. An entry with no timestamp is too old. Claude
// Code can fire the Stop hook before it has written the turn's reply, or
// all of it, so the reply is only taken once the turn looks finished: a
// system line (Claude Code writes those at the end of a turn) comes after
// it, or nothing but its text has come since and two reads replyStep apart
// give the same text. Until then it looks again every replyStep, for up to
// replyWait. It is "" when no finished reply turns up.
func ReplyAfter(path string, since time.Time) (string, error) {
	from := since.Add(-replySkew)
	deadline := time.Now().Add(replyWait)
	before := ""
	for {
		r, err := readReply(path, from)
		if err != nil {
			return "", err
		}
		if r.text != "" && (r.ended || r.lastIsText && r.text == before) {
			return r.text, nil
		}
		if !time.Now().Before(deadline) {
			return "", nil
		}
		before = ""
		if r.lastIsText {
			before = r.text
		}
		time.Sleep(replyStep)
	}
}

// reply is one read of a turn's reply so far.
type reply struct {
	text string
	// ended is whether a system line came after the text.
	ended bool
	// lastIsText is whether the last entry since the turn began is
	// assistant text, not a tool call, thinking or a tool result.
	lastIsText bool
}

// readReply reads the reply written at or after from in the transcript at
// path.
func readReply(path string, from time.Time) (reply, error) {
	var r reply
	var texts []string
	lastID := ""
	err := mainEntries(path, func(e entry, bs []block) {
		at, err := time.Parse(time.RFC3339Nano, e.Timestamp)
		if err != nil || at.Before(from) {
			return
		}
		var found []string
		if e.Type == "assistant" {
			for _, b := range bs {
				if t := strings.TrimSpace(b.Text); b.Type == "text" && t != "" {
					found = append(found, t)
				}
			}
		}
		r.lastIsText = len(found) > 0
		switch {
		case e.Type == "system":
			r.ended = len(texts) > 0
		case len(found) > 0:
			if e.Message.ID == "" || e.Message.ID != lastID {
				texts = nil
			}
			texts, lastID = append(texts, found...), e.Message.ID
			r.ended = false
		}
	})
	r.text = strings.Join(texts, "\n\n")
	return r, err
}

// Turn is the end of a conversation as the Stop hook reads it.
type Turn struct {
	// Text is the main session's last assistant message that has text, as
	// LastAssistantText gives it.
	Text string
	// Key names that message: its id, or when the transcript gives none, the
	// number of its last line. The same message always has the same key.
	Key string
	// Prompt is the text of the last prompt from the person: a user entry
	// with text, not one that only carries tool results.
	Prompt string
	// PaneAsked is whether the turn was handed a question from the pane, as that
	// prompt or while Claude worked on it.
	PaneAsked bool
}

// LastTurn reads the last assistant message and the last prompt of the
// transcript at path.
func LastTurn(path string) (Turn, error) {
	var t Turn
	var texts []string
	lastID, n := "", 0
	err := eachLine(path, func(line []byte) {
		var e entry
		if json.Unmarshal(line, &e) != nil || e.IsSidechain {
			return
		}
		bs := blocks(e.Message.Content)
		n++
		switch e.Type {
		case "attachment":
			for _, text := range attached(line) {
				t.PaneAsked = t.PaneAsked || asksLine().MatchString(text)
			}
		case "user":
			var prompt []string
			for _, b := range bs {
				if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
					prompt = append(prompt, b.Text)
				}
			}
			text := strings.Join(prompt, "\n")
			if e.IsMeta { // Claude Code's own, such as a skill or a hook's words
				t.PaneAsked = t.PaneAsked || asksLine().MatchString(text)
			} else if text != "" {
				t.Prompt, t.PaneAsked = text, asksLine().MatchString(text)
			}
		case "assistant":
			var found []string
			for _, b := range bs {
				if x := strings.TrimSpace(b.Text); b.Type == "text" && x != "" {
					found = append(found, x)
				}
			}
			if len(found) == 0 {
				return
			}
			if e.Message.ID == "" || e.Message.ID != lastID {
				texts = nil
			}
			texts, lastID = append(texts, found...), e.Message.ID
			t.Key = lastID
			if t.Key == "" {
				t.Key = "line:" + strconv.Itoa(n)
			}
		}
	})
	t.Text = strings.Join(texts, "\n\n")
	return t, err
}
