// Package activity reads a bounded, read-only snapshot of a Claude session.
package activity

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

const (
	maxBytes  = 8 << 20
	maxEvents = 200
	maxText   = 2048
)

// Event describes a turn or tool call at its original position in the
// transcript. Before and After are excerpts, not a patch to apply.
type Event struct {
	At                                 time.Time
	Label, Detail, Path, Before, After string
	Edited                             bool
}

type Result struct {
	Events  []Event // newest first
	Partial bool    // history was truncated or a record was unreadable
}

// Read reads only the session's own log. Neither the paths in tool inputs
// nor commands from the transcript are opened or executed.
func Read(ctx context.Context, root, session string) (Result, error) {
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if root == "" || session == "" || strings.HasPrefix(session, ".") || strings.ContainsAny(session, "/\\*?[\x00") {
		return Result{}, fs.ErrInvalid
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Result{}, err
	}
	defer dir.Close()
	paths, err := fs.Glob(dir.FS(), "*/"+session+".jsonl")
	if err != nil {
		return Result{}, err
	}
	for _, path := range paths {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		info, err := dir.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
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
		return parse(ctx, data, session, info.Size() > size)
	}
	return Result{}, fs.ErrNotExist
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
		Path string  `json:"file_path"`
		Old  *string `json:"old_string"`
		New  *string `json:"new_string"`
	}
}

// Reading backwards lets each tool call find its later result without
// retaining every call, input and reply in a long session.
func parse(ctx context.Context, data []byte, session string, clipped bool) (Result, error) {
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
		if e.SessionID != session || e.IsSidechain || e.IsMeta || e.IsSynthetic || e.IsCompactSummary || e.Message.Model == "<synthetic>" || (e.Type != "user" && e.Type != "assistant") {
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
			ev := Event{At: e.Timestamp}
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
					if b.Name == "Edit" && ev.Path != "" && b.Input.Old != nil && b.Input.New != nil {
						ev.Edited = true
						ev.Before = excerpt(*b.Input.Old)
						ev.After = excerpt(*b.Input.New)
					}
				}
			default:
				continue
			}
			if len(out.Events) == maxEvents {
				out.Partial = true
				return out, nil
			}
			out.Events = append(out.Events, ev)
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

func excerpt(s string) string {
	if s == "" {
		return ""
	}
	s = record.Redact(s)
	if len(s) <= maxText {
		return s
	}
	n := maxText
	for !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
