// Package activity reads a bounded, read-only snapshot of an agent's session.
package activity

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/conversation"
)

const (
	maxBytes  = 8 << 20
	maxEvents = 200
	maxText   = 2048
	// An edit's text on the Changes page, and how many subagents
	// are read with a session's.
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

// Read is what the session itself did, read from the last maxBytes of its
// conversation. Neither the paths in tool inputs nor commands from it are
// opened or executed.
func Read(ctx context.Context, r conversation.Reader, session string) (Result, error) {
	src, err := find(ctx, r, session)
	if err != nil {
		return Result{}, err
	}
	return read(ctx, r, src.Path, session, options{limit: maxBytes, textMax: maxText})
}

// ReadEdits is the successful edits the session and its subagents made, newest
// first: the cap counts edits alone, and more of each one's text is kept.
func ReadEdits(ctx context.Context, r conversation.Reader, session string) (Result, error) {
	out, _, err := ReadEditsSince(ctx, r, session, "")
	return out, err
}

// ReadEditsSince is ReadEdits for a caller that keeps what it read, with the
// version of the files that was in. was is the version the caller has, "" for
// none: when now is the same, nothing was read, out is empty and what the
// caller has still holds. now is "" when a file couldn't be read, so the next
// time reads them all again.
func ReadEditsSince(ctx context.Context, r conversation.Reader, session, was string) (out Result, now string, err error) {
	src, err := find(ctx, r, session)
	if err != nil {
		return Result{}, "", err
	}
	subs, unread, subsErr := r.Subagents(src.Path)
	missed := subsErr != nil || unread > 0
	subs = slices.DeleteFunc(subs, func(s conversation.Source) bool { return !shown(src, s) })
	many := len(subs) > maxSubLogs
	if many {
		slices.SortStableFunc(subs, func(a, b conversation.Source) int { return b.Modified.Compare(a.Modified) })
		subs = subs[:maxSubLogs]
	}
	// Taken before the files are read, so what's written meanwhile makes them
	// a later version.
	if now = version(many, append([]conversation.Source{src}, subs...)); now == was && !missed {
		return Result{}, now, nil
	}
	opts := options{limit: maxBytes, textMax: maxEditText, editsOnly: true}
	if out, err = read(ctx, r, src.Path, session, opts); err != nil {
		return Result{}, "", err
	}
	out.Partial = out.Partial || missed || many
	opts.sub = true
	for _, sub := range subs {
		got, err := read(ctx, r, sub.Path, session, opts)
		if ctx.Err() != nil {
			return Result{}, "", ctx.Err()
		}
		if err != nil {
			out.Partial, missed = true, true
			continue
		}
		out.Events = append(out.Events, got.Events...)
		out.Partial = out.Partial || got.Partial
	}
	slices.SortStableFunc(out.Events, func(a, b Event) int { return b.At.Compare(a.At) })
	if len(out.Events) > maxEvents {
		out.Events, out.Partial = out.Events[:maxEvents], true
	}
	if missed {
		now = ""
	}
	return out, now, nil
}

// version is the files' paths, sizes and times, and whether there are more
// than are read.
func version(more bool, files []conversation.Source) string {
	var b strings.Builder
	fmt.Fprint(&b, more)
	for _, f := range files {
		fmt.Fprintf(&b, "\n%s %d %d", f.Path, f.Size, f.Modified.UnixNano())
	}
	return b.String()
}

// shown is whether Changes has the edits of sub, a subagent of session. Claude
// Code keeps a workflow's agents and its journal in folders among a session's
// own subagents, and Changes has never had those.
func shown(session, sub conversation.Source) bool {
	folder := strings.TrimSuffix(session.Path, filepath.Ext(session.Path)) + "/subagents/"
	name, ok := strings.CutPrefix(sub.Path, folder)
	return !ok || strings.HasPrefix(name, "agent-") && !strings.Contains(name, "/")
}

func find(ctx context.Context, r conversation.Reader, session string) (conversation.Source, error) {
	if ctx.Err() != nil {
		return conversation.Source{}, ctx.Err()
	}
	return r.Find(session, "")
}

// options is what a conversation is read for.
type options struct {
	limit     int64 // the most of it that's read, from its end
	textMax   int
	editsOnly bool
	sub       bool // a subagent's, whose entries all say so
}

// read is what happened in the conversation at path. Reading backwards lets
// each tool call find its later result without retaining every call, input and
// reply in a long session.
func read(ctx context.Context, r conversation.Reader, path, session string, opts options) (Result, error) {
	var out Result
	ended := map[string]conversation.Status{} // how each call did
	cut, err := r.ReadBack(path, opts.limit, conversation.Everything, func(e *conversation.Entry) bool {
		if ctx.Err() != nil {
			return false
		}
		if e.Bad || e.Provisional {
			// The writer may be mid-record. The next read has it.
			out.Partial = true
			return true
		}
		if e.Conversation != session || e.Subagent && !opts.sub || e.Queued || e.Role == conversation.RoleSystem || notTheirs(e) {
			return true
		}
		if e.Has(conversation.ToolResult) {
			for _, p := range e.Parts {
				if p.Kind == conversation.ToolResult && p.Result.CallID != "" {
					ended[p.Result.CallID] = p.Result.Status
				}
			}
			return true
		}
		for _, p := range slices.Backward(e.Parts) {
			for _, ev := range eventsOf(e, p, ended, opts) {
				if len(out.Events) == maxEvents {
					out.Partial = true
					return false
				}
				out.Events = append(out.Events, ev)
			}
		}
		return true
	})
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil {
		return Result{}, err
	}
	out.Partial = out.Partial || cut
	return out, nil
}

// eventsOf is what one part of e stands for, newest first.
func eventsOf(e *conversation.Entry, p conversation.Part, ended map[string]conversation.Status, opts options) []Event {
	ev := Event{At: e.Time, Sub: opts.sub}
	switch p.Kind {
	case conversation.Message, conversation.Interruption:
		text := strings.TrimSpace(p.Text)
		if opts.editsOnly || text == "" || e.Role == conversation.RoleUser && synthetic(text) {
			return nil
		}
		ev.Label, ev.Detail = "Reply", excerpt(text)
		if e.Role == conversation.RoleUser {
			ev.Label = "Prompt"
		}
	case conversation.ToolCall:
		if p.Call.ID == "" || p.Call.Name == "" {
			return nil
		}
		ev.Label, ev.Path = excerpt(p.Call.Name), excerpt(p.Call.Path)
		status, found := ended[p.Call.ID]
		delete(ended, p.Call.ID)
		switch {
		case !found:
			ev.Detail = "No result recorded"
		case status != conversation.OK:
			ev.Detail = "Failed"
		default:
			ev.Detail = "Completed"
			if made := edits(ev, p.Call.Edits, opts.textMax); len(made) > 0 {
				return made
			}
		}
		if opts.editsOnly {
			return nil
		}
	default:
		return nil
	}
	return []Event{ev}
}

// notTheirs is whether the record itself says that neither the person nor the
// agent said it.
func notTheirs(e *conversation.Entry) bool {
	return slices.ContainsFunc(e.Parts, func(p conversation.Part) bool {
		if p.Guessed {
			return false
		}
		switch p.Origin {
		case conversation.Session, conversation.TaskNotice, conversation.Injected, conversation.Summary, conversation.Program:
			return true
		}
		return false
	})
}

// synthetic is whether a prompt starts like one nobody typed, where its record
// doesn't say. A part's Origin knows more of them than this: the timeline has
// always shown a ! command, what one printed, a tag it doesn't know and InOut's
// own messages.
func synthetic(text string) bool {
	for _, prefix := range []string{"[Request interrupted", "<task-notification>", "<local-command-", "<command-name>", "<system-reminder>", "<teammate-message", "This session is being continued from a previous conversation"} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// edits is ev as the changes a successful call made, the last of them first.
func edits(ev Event, made []conversation.Edit, textMax int) []Event {
	var out []Event
	for _, c := range slices.Backward(made) {
		if c.Path == "" {
			continue
		}
		one := ev
		var cutBefore, cutAfter bool
		one.Path = excerpt(c.Path)
		one.Before, cutBefore = clip(c.Before, textMax)
		one.After, cutAfter = clip(c.After, textMax)
		one.Edited, one.Written, one.Clipped = true, c.Whole, cutBefore || cutAfter
		out = append(out, one)
	}
	return out
}

// clip is s redacted and cut to n bytes, and whether it was cut.
func clip(s string, n int) (string, bool) {
	if s == "" {
		return "", false
	}
	s = record.RedactStart(s, n) // longer than n when there is more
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
