// Package activity reads a bounded, read-only snapshot of a Claude session.
package activity

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

const (
	maxBytes  = 8 << 20
	maxEvents = 200
	maxText   = 2048
	// An edit's text on the Changes page, and how many subagents' logs and
	// bytes of them are read with a session's.
	maxEditText = 16 << 10
	maxSubLogs  = 20
)

// Event describes a turn or tool call at its original position in the
// transcript. Before and After are excerpts, not a patch to apply.
type Event struct {
	At                                 time.Time
	Label, Detail, Path, Before, After string
	Edited                             bool
	Written                            bool // a whole file written: what it held before isn't recorded
	Sub                                bool // a subagent's
	Clipped                            bool // Before or After was cut
}

type Result struct {
	Events  []Event // newest first
	Partial bool    // history was truncated or a record was unreadable
}

// Read reads only the session's own log. Neither the paths in tool inputs
// nor commands from the transcript are opened or executed.
func Read(ctx context.Context, root, session string) (Result, error) {
	dir, path, err := find(ctx, root, session)
	if err != nil {
		return Result{}, err
	}
	defer dir.Close()
	return readLog(ctx, dir, path, session, parseOpts{textMax: maxText})
}

// ReadEdits is the successful edits the session and its subagents made, newest
// first: the cap counts edits alone, and more of each one's text is kept.
func ReadEdits(ctx context.Context, root, session string) (Result, error) {
	dir, path, err := find(ctx, root, session)
	if err != nil {
		return Result{}, err
	}
	defer dir.Close()
	opts := parseOpts{textMax: maxEditText, editsOnly: true}
	out, err := readLog(ctx, dir, path, session, opts)
	if err != nil {
		return Result{}, err
	}
	// Beside the log, in <project>/<session>/subagents.
	subs, err := fs.Glob(dir.FS(), strings.TrimSuffix(path, ".jsonl")+"/subagents/agent-*.jsonl")
	if err != nil {
		return Result{}, err
	}
	if len(subs) > maxSubLogs {
		subs, out.Partial = newest(dir, subs, maxSubLogs), true
	}
	opts.sub = true
	for _, sub := range subs {
		got, err := readLog(ctx, dir, sub, session, opts)
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if err != nil {
			out.Partial = true
			continue
		}
		out.Events = append(out.Events, got.Events...)
		out.Partial = out.Partial || got.Partial
	}
	slices.SortStableFunc(out.Events, func(a, b Event) int { return b.At.Compare(a.At) })
	if len(out.Events) > maxEvents {
		out.Events, out.Partial = out.Events[:maxEvents], true
	}
	return out, nil
}

// newest is the n of paths written to last.
func newest(dir *os.Root, paths []string, n int) []string {
	at := map[string]time.Time{}
	for _, path := range paths {
		if info, err := dir.Lstat(path); err == nil {
			at[path] = info.ModTime()
		}
	}
	slices.SortStableFunc(paths, func(a, b string) int { return at[b].Compare(at[a]) })
	return paths[:n]
}

// find is the session's log under root, which the caller closes.
func find(ctx context.Context, root, session string) (*os.Root, string, error) {
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if root == "" || session == "" || strings.HasPrefix(session, ".") || strings.ContainsAny(session, "/\\*?[\x00") {
		return nil, "", fs.ErrInvalid
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, "", err
	}
	paths, err := fs.Glob(dir.FS(), "*/"+session+".jsonl")
	if err == nil {
		for _, path := range paths {
			if info, lerr := dir.Lstat(path); lerr == nil && info.Mode().IsRegular() {
				return dir, path, nil
			}
		}
		err = fs.ErrNotExist
	}
	dir.Close()
	return nil, "", err
}

// readLog parses the last maxBytes of the regular file at path.
func readLog(ctx context.Context, dir *os.Root, path, session string, opts parseOpts) (Result, error) {
	info, err := dir.Lstat(path)
	if err != nil {
		return Result{}, err
	}
	if !info.Mode().IsRegular() {
		return Result{}, fs.ErrInvalid
	}
	f, err := dir.Open(path)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()
	size := min(info.Size(), int64(maxBytes))
	data := make([]byte, size)
	if _, err = f.ReadAt(data, info.Size()-size); err != nil && err != io.EOF {
		return Result{}, err
	}
	return parseWith(ctx, data, session, info.Size() > size, opts)
}

// parseOpts is what a log is read for.
type parseOpts struct {
	textMax   int
	editsOnly bool
	sub       bool // a subagent's log, whose entries are all sidechain ones
}

func parse(ctx context.Context, data []byte, session string, clipped bool) (Result, error) {
	return parseWith(ctx, data, session, clipped, parseOpts{textMax: maxText})
}

type entry struct {
	Type, SessionID                                    string
	Timestamp                                          time.Time
	IsSidechain, IsMeta, IsSynthetic, IsCompactSummary bool
	Origin                                             struct{ Kind string }
	Message                                            struct {
		Model   string
		Content json.RawMessage
	}
}

type block struct {
	Type, ID, Name, Text string
	ToolID               string `json:"tool_use_id"`
	Failed               bool   `json:"is_error"`
	Input                struct {
		Path    string  `json:"file_path"`
		Old     *string `json:"old_string"`
		New     *string `json:"new_string"`
		Content *string `json:"content"`
		Edits   []struct {
			Old *string `json:"old_string"`
			New *string `json:"new_string"`
		} `json:"edits"`
	}
}

// Reading backwards lets each tool call find its later result without
// retaining every call, input and reply in a long session.
func parseWith(ctx context.Context, data []byte, session string, clipped bool, opts parseOpts) (Result, error) {
	out := Result{Partial: clipped}
	if clipped {
		_, data, _ = bytes.Cut(data, []byte{'\n'})
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		// The writer may be mid-record. Retry it on the next read.
		out.Partial = true
		data = data[:bytes.LastIndexByte(data, '\n')+1]
	}
	failed := make(map[string]bool)
	for len(data) > 0 {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		data = data[:len(data)-1]
		i := bytes.LastIndexByte(data, '\n') + 1
		line := data[i:]
		data = data[:i]
		var e entry
		if json.Unmarshal(line, &e) != nil {
			out.Partial = true
			continue
		}
		if e.SessionID != session || e.IsSidechain && !opts.sub || e.IsMeta || e.IsSynthetic || e.IsCompactSummary || e.Message.Model == "<synthetic>" || (e.Type != "user" && e.Type != "assistant") {
			continue
		}
		if e.Origin.Kind == "peer" || e.Origin.Kind == "task-notification" {
			continue
		}
		var blocks []block
		content := e.Message.Content
		if len(content) > 0 && content[0] == '"' {
			var text string
			if json.Unmarshal(content, &text) != nil {
				continue
			}
			blocks = []block{{Type: "text", Text: text}}
		} else if json.Unmarshal(content, &blocks) != nil {
			out.Partial = true
			continue
		}
		results := false
		if e.Type == "user" {
			for _, b := range blocks {
				if b.Type == "tool_result" {
					results = true
					if b.ToolID != "" {
						failed[b.ToolID] = b.Failed
					}
				}
			}
		}
		if results {
			continue
		}
		for n := len(blocks) - 1; n >= 0; n-- {
			b := blocks[n]
			ev := Event{At: e.Timestamp, Sub: opts.sub}
			var events []Event // what the block stands for, newest first
			if opts.editsOnly && b.Type != "tool_use" {
				continue
			}
			switch b.Type {
			case "text":
				text := strings.TrimSpace(b.Text)
				if text == "" || e.Type == "user" && synthetic(text) {
					continue
				}
				ev.Label = "Reply"
				if e.Type == "user" {
					ev.Label = "Prompt"
				}
				ev.Detail = excerpt(text)
			case "tool_use":
				if e.Type != "assistant" || b.ID == "" || b.Name == "" {
					continue
				}
				ev.Label = excerpt(b.Name)
				ev.Path = excerpt(b.Input.Path)
				bad, found := failed[b.ID]
				delete(failed, b.ID)
				switch {
				case !found:
					ev.Detail = "No result recorded"
				case bad:
					ev.Detail = "Failed"
				default:
					ev.Detail = "Completed"
					events = edits(ev, b, opts.textMax)
				}
			default:
				continue
			}
			if len(events) == 0 {
				if opts.editsOnly {
					continue
				}
				events = []Event{ev}
			}
			for _, ev := range events {
				if len(out.Events) == maxEvents {
					out.Partial = true
					return out, nil
				}
				out.Events = append(out.Events, ev)
			}
		}
	}
	return out, nil
}

func synthetic(text string) bool {
	for _, prefix := range []string{"[Request interrupted", "<task-notification>", "<local-command-", "<command-name>", "<system-reminder>", "<teammate-message", "This session is being continued from a previous conversation"} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// edits is ev as the changes a successful editing call made, the last of a
// MultiEdit's first; nil for any other call.
func edits(ev Event, b block, textMax int) []Event {
	if ev.Path == "" {
		return nil
	}
	one := func(before, after string) Event {
		e := ev
		var cutBefore, cutAfter bool
		e.Before, cutBefore = clip(before, textMax)
		e.After, cutAfter = clip(after, textMax)
		e.Edited, e.Clipped = true, cutBefore || cutAfter
		return e
	}
	in := b.Input
	switch {
	case b.Name == "Edit" && in.Old != nil && in.New != nil:
		return []Event{one(*in.Old, *in.New)}
	case b.Name == "Write" && in.Content != nil:
		e := one("", *in.Content)
		e.Written = true
		return []Event{e}
	case b.Name == "MultiEdit":
		var out []Event
		for _, c := range slices.Backward(in.Edits) {
			if c.Old != nil && c.New != nil {
				out = append(out, one(*c.Old, *c.New))
			}
		}
		return out
	}
	return nil
}

// clip is s redacted and cut to n bytes, and whether it was cut.
func clip(s string, n int) (string, bool) {
	if s == "" {
		return "", false
	}
	s = record.Redact(s)
	if len(s) <= n {
		return s, false
	}
	for !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…", true
}

func excerpt(s string) string {
	s, _ = clip(s, maxText)
	return s
}
