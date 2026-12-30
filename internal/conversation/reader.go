package conversation

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Reader finds and reads one agent's conversations. It only ever reads, and is
// safe to use from several goroutines.
type Reader interface {
	// Find is the conversation with this id. cwd is where its session started,
	// "" when that isn't known: it saves looking through every folder. The
	// error is fs.ErrNotExist when there's none, and fs.ErrInvalid for an id
	// that can't be one.
	Find(id, cwd string) (Source, error)
	// List is the conversations q asks for, in no set order. unread is how
	// many files or folders couldn't be looked at. An id can be there twice when
	// a session's conversation is kept in two folders.
	List(q Query) (found []Source, unread int, err error)
	// Subagents are those of the conversation at path, and theirs.
	Subagents(path string) (found []Source, unread int, err error)

	// Read gives each entry of the conversation at path from cursor on to
	// entry, oldest first, until it says false. next is where to read on from:
	// after the last entry given, but before a Provisional one. The error is
	// ErrRewritten, with nothing given, when cursor no longer fits the file:
	// the caller drops what it kept and reads from 0.
	Read(path string, cursor Cursor, want Want, entry func(*Entry) bool) (next Cursor, err error)
	// ReadBack gives the entries newest first, until entry says false. It goes
	// back at most limit bytes, or to the start for 0, and never gives a
	// record the limit cuts. cut is whether the file is longer than limit.
	// The error is ErrRewritten when the file gets shorter meanwhile, which can
	// be after some entries were given.
	ReadBack(path string, limit int64, want Want, entry func(*Entry) bool) (cut bool, err error)
}

// Cursor is how far a conversation has been read, 0 being the start. It can be
// saved. What it counts is up to the reader that gave it.
type Cursor int64

// ErrRewritten is that a conversation isn't the one a cursor was given for: it
// is shorter, or was written again.
var ErrRewritten = errors.New("the conversation was rewritten since it was last read")

// Want is the parts a caller needs. A reader can pass over the rest without
// decoding them, which is most of a conversation when only its messages are
// wanted.
type Want uint8

const (
	// Messages are messages and interruptions. What a record says beside a
	// call's result comes only with Results too, as it isn't the person's.
	Messages Want = 1 << iota
	Calls
	Results
	Usages
	Events // compactions and failed hooks

	// Everything is each record there is, with those that have no parts and
	// those that can't be read. With anything less, an entry is given only when
	// it has something that was asked for, and only that is in it. Its Typed
	// comes with Messages.
	Everything Want = 0
)

// Keep takes what want doesn't ask for out of e, and reports whether to give e
// at all. It is for readers.
func (want Want) Keep(e *Entry) bool {
	if want == Everything {
		return true
	}
	if e.Bad {
		return false
	}
	messages := want&Messages != 0 && (want&Results != 0 || !e.Has(ToolResult))
	e.Parts = slices.DeleteFunc(e.Parts, func(p Part) bool {
		switch p.Kind {
		case Message, Interruption:
			return !messages
		case ToolCall:
			return want&Calls == 0
		case ToolResult:
			return want&Results == 0
		case Compaction, HookError:
			return want&Events == 0
		}
		return true
	})
	if !messages {
		e.Typed = ""
	}
	if want&Usages == 0 {
		e.Usage = nil
	}
	return len(e.Parts) > 0 || e.Usage != nil
}

// Source is a conversation's file.
type Source struct {
	Path string
	// ID is the conversation's, or the subagent's own.
	ID string
	// Parent is the id of the session a subagent belongs to, "" for a
	// session's own conversation.
	Parent   string
	Size     int64
	Modified time.Time
}

// Query is which conversations to list: those that fit every field that's set.
type Query struct {
	IDs       []string  // only these; nil for any
	Cwd       string    // only of sessions started in this folder
	Since     time.Time // only those written to since
	Subagents bool      // and the subagents of each session, whatever IDs says of theirs
}

// Readers are the readers there are, by the name an agent's file gives.
type Readers map[string]Reader

// Named is the reader called name.
func (r Readers) Named(name string) (Reader, error) {
	if found := r[name]; found != nil {
		return found, nil
	}
	return nil, fmt.Errorf("there's no conversation reader called %q, only %s", name, strings.Join(slices.Sorted(maps.Keys(r)), ", "))
}

// typed starts the messages InOut types for the person, to any agent: a
// session's first message under its key, a forum post, a board card and the
// harness's own.
var typed = []string{"New forum post for you from ", "The user sent you card ", "Read memory.md in this folder, then wait", "Closing questions from InOut, "}

// FromInOut reports whether a message is one InOut typed, by how it starts.
// It is for readers: no agent records the difference.
func FromInOut(text string) bool {
	if rest, ok := strings.CutPrefix(text, "You are `"); ok {
		key, _, ok := strings.Cut(rest, "`")
		return ok && key != "" && !strings.Contains(key, "\n")
	}
	return slices.ContainsFunc(typed, func(start string) bool { return strings.HasPrefix(text, start) })
}
