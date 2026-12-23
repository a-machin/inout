package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/conversation"
)

// tailBytes is the most of a transcript ReadContext reads, from its end.
// Transcripts grow without limit; the newest assistant message is near the end.
const tailBytes = 4 << 20

// defaultWindow and largeWindow are the context windows of a model that
// settings say nothing about: 200k, or 1M for a 1M-context model.
const (
	defaultWindow = 200_000
	largeWindow   = 1_000_000
)

// ReadContext works out how full the context window of the conversation at
// path is: the tokens the last reply of the session's own (not a subagent's)
// was given. model is the session's model (from SessionStart); windows maps
// model ids to window sizes in tokens and wins over the built-in guess, which
// is only made when the record doesn't say. It reads at most the last 4 MB. It
// reports false when the file can't be read or has no usable reply in that
// tail (a half-written last line is skipped).
func ReadContext(r conversation.Reader, path, model string, windows map[string]int) (Context, bool) {
	var out Context
	found := false
	_, err := r.ReadBack(path, tailBytes, conversation.Usages, func(e *conversation.Entry) bool {
		if e.Subagent {
			return true
		}
		used := e.Usage.Context
		out, found = Context{Used: used, Window: windowFor(used, e.Usage.Window, e.Model, model, windows)}, true
		return false
	})
	return out, found && err == nil
}

// windowFor is the context window for a message of messageModel (in a
// session of sessionModel) that used used tokens. recorded is what the record
// says it is, 0 when it doesn't.
func windowFor(used, recorded int, messageModel, sessionModel string, windows map[string]int) int {
	for _, m := range []string{messageModel, sessionModel} {
		if w := windows[m]; w > 0 && m != "" {
			return w
		}
	}
	if recorded > 0 {
		return recorded
	}
	if used > defaultWindow || strings.Contains(messageModel, "[1m]") || strings.Contains(sessionModel, "[1m]") {
		return largeWindow
	}
	return defaultWindow
}

// TranscriptExists reports whether Claude Code keeps a transcript of
// conversation session under home: a file <home>/.claude/projects/*/<session>.jsonl.
// A session that isn't a plain name (empty, or with a path separator or a
// glob character in it) has none.
func TranscriptExists(home, session string) bool {
	if home == "" || session == "" || session == "." || session == ".." ||
		strings.ContainsAny(session, `/\*?[`) {
		return false
	}
	projects := filepath.Join(home, ".claude", "projects")
	dirs, err := os.ReadDir(projects)
	if err != nil {
		return false
	}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		if info, err := os.Stat(filepath.Join(projects, d.Name(), session+".jsonl")); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// endBytes is the most of a transcript TranscriptTurnEnded reads: what Claude
// Code writes after a turn has ended is short, but
// for the few hundred KB of a conversation compacted then.
const endBytes = 1 << 20

// TranscriptTurnEnded reports whether the transcript at path leaves off with
// a turn over, and when it ended: Claude Code writes a line as each one does,
// and nothing of the conversation has come after it. Notes it adds meanwhile
// (a summary for the user being away, say, or of the conversation when it is
// compacted) don't count. A turn the user interrupted has no such line.
func TranscriptTurnEnded(path string) (time.Time, bool) {
	tail, ok := readTail(path, endBytes)
	if !ok {
		return time.Time{}, false
	}
	lines := bytes.Split(bytes.TrimSpace(tail), []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		var l struct {
			Type        string    `json:"type"`
			Subtype     string    `json:"subtype"`
			IsSidechain bool      `json:"isSidechain"`
			IsSummary   bool      `json:"isCompactSummary"`
			Timestamp   time.Time `json:"timestamp"`
		}
		switch err := json.Unmarshal(lines[i], &l); {
		case err != nil:
			return time.Time{}, false // half written: something is going on
		case l.IsSidechain, l.IsSummary:
		case l.Type == "system" && (l.Subtype == "turn_duration" || l.Subtype == "stop_hook_summary"):
			return l.Timestamp, true
		case l.Type == "user", l.Type == "assistant":
			return time.Time{}, false
		}
	}
	return time.Time{}, false
}

// readTail is the last most bytes of the file, starting at a line start. When
// the file is longer, the first (probably cut) line is dropped.
func readTail(path string, most int64) ([]byte, bool) {
	// Checked before opening: opening a pipe would wait for a writer.
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false
	}
	size := info.Size()
	start := max(size-most, 0)
	buf := make([]byte, size-start)
	n, err := f.ReadAt(buf, start)
	if err != nil && err != io.EOF {
		return nil, false
	}
	buf = buf[:n]
	if start > 0 {
		i := bytes.IndexByte(buf, '\n')
		if i < 0 {
			return nil, false
		}
		buf = buf[i+1:]
	}
	return buf, true
}
