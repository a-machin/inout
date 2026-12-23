// Package conversation is what a session with a coding agent said and did, in
// terms that aren't any one agent's. Each agent's own code has a Reader that
// turns its files into these entries: Claude Code's is in internal/claude.
//
// Nothing here is redacted. What a caller keeps or shows it redacts itself.
package conversation

import (
	"encoding/json"
	"strings"
	"time"
)

// Entry is one record of a conversation: a message, an agent's reply with the
// calls it made, or what those calls gave back. An agent that writes each of
// those as a record of its own gives an entry with one part for each.
type Entry struct {
	// ID is the record's own, the same in a copy of it in another
	// conversation, and "" when it has none.
	ID string
	// Offset is where the record starts in its file.
	Offset int64
	Time   time.Time // zero when the record doesn't say, or not in a way we can read
	// Conversation is the id the record says it belongs to. A subagent's
	// record can have its parent's.
	Conversation string
	Cwd, Branch  string // "" when this record doesn't say
	Role         Role
	// Subagent is whether the record is a subagent's, not the session's own.
	Subagent bool
	// Queued is whether the message was sent while the agent was working.
	Queued bool
	// Typed is what the person typed in this record, without anything put in
	// with it, and "" when they typed nothing. A command run with ! isn't in it:
	// that's in the part's Commands.
	Typed string
	Model string
	Usage *Usage // nil when the record doesn't say
	Parts []Part // in the order they were written

	// Bad is a record that couldn't be read. Only Offset, Raw and Provisional
	// are set.
	Bad bool
	// Provisional is the last record when it has no line end yet, so it may
	// still be being written. It's given again, whole, once it is finished: a
	// caller that keeps entries leaves it out.
	Provisional bool
	// Raw is the record as written, for what only one agent has. It's good
	// only until the function it was given to returns.
	Raw []byte
}

// Role is who a record speaks as. Where its words came from is each part's
// Origin: a lot is given to an agent as if the person had said it.
type Role string

const (
	RoleUser  Role = "user"
	RoleAgent Role = "agent"
	// RoleSystem is the agent's program, speaking to the agent or keeping a
	// record for itself.
	RoleSystem Role = "system"
)

// Part is one thing in a record.
type Part struct {
	Kind Kind
	// Origin is where the words of a Message or Interruption came from. The
	// other kinds have one only when the record itself says it all came from
	// somewhere, such as a skill or another session.
	Origin Origin
	// Guessed is an Origin worked out from how the text starts, as nothing in
	// the record says.
	Guessed bool
	// Text is a Message's or an Interruption's, exactly as recorded.
	Text string
	// Commands are the shell commands in a Message the person ran themselves.
	Commands []string
	Call     *Call   // a ToolCall's
	Result   *Result // a ToolResult's
	Hook     *Hook   // a HookError's
	// Other is what the agent calls a part that is none of the kinds here,
	// such as an image or its thinking.
	Other string
}

// Kind is what a part is.
type Kind string

const (
	Message      Kind = "message"
	ToolCall     Kind = "tool call"
	ToolResult   Kind = "tool result"
	Interruption Kind = "interruption" // the person stopped the agent
	Compaction   Kind = "compaction"   // the conversation was cut down to fit
	HookError    Kind = "hook error"
	Other        Kind = "other"
)

// Origin is where words came from.
type Origin string

const (
	Person        Origin = "person"         // typed by the person
	Agent         Origin = "agent"          // written by the agent, or by the one that started it for a subagent
	Command       Origin = "command"        // a command of the person's, run with ! or /
	CommandOutput Origin = "command output" // what one printed
	InOut         Origin = "inout"          // typed by InOut: a brief, a forum post, a card
	Session       Origin = "session"        // from another session
	TaskNotice    Origin = "task notice"    // something in the background reporting back
	HookText      Origin = "hook"           // added by a hook
	Summary       Origin = "summary"        // of what a compaction took out
	Injected      Origin = "injected"       // anything else put in for the agent: a reminder, a skill
	Program       Origin = "program"        // the agent's program speaking for itself, such as an API error
)

// Call is an agent's use of a tool.
type Call struct {
	ID   string
	Name string // the agent's own name for the tool
	Kind CallKind
	// Command is a shell call's.
	Command string
	Path    string // the file it is about, "" when it isn't about one
	Edits   []Edit // in the order they're made
	Input   json.RawMessage
}

// CallKind is what sort of tool was called.
type CallKind string

const (
	Shell     CallKind = "shell"
	EditFile  CallKind = "edit"
	ReadFile  CallKind = "read"  // reads, lists or searches files
	Timer     CallKind = "timer" // sets something that wakes the session later, and ends with its process
	OtherCall CallKind = "other"
)

// Edit is a change a call asks for. It was made only if the call's result says
// it went well.
type Edit struct {
	Path          string // "" when the call doesn't say
	Before, After string
	// Whole is a whole file written, whose text before isn't recorded.
	Whole bool
}

// Result is what a call gave back. An agent that records a call's output and how
// it ended apart gives two for one call, in either order: the one with a Status
// says how it went.
type Result struct {
	CallID string
	Status Status
	Text   string
}

// Status is how a call ended.
type Status string

const (
	Unknown  Status = "" // the record doesn't say
	OK       Status = "ok"
	Failed   Status = "failed"
	Rejected Status = "rejected" // the person turned it down before it ran
	Stopped  Status = "stopped"  // the person stopped it while it ran
)

// Hook is a hook that failed.
type Hook struct {
	Name    string // what the agent calls it, such as PreToolUse:Bash
	Command string
	Blocked bool // it stopped what it ran for, rather than only going wrong
}

// Usage is how full the model's context was.
type Usage struct {
	Context int // tokens the model was given
	Window  int // the most it can be given, 0 when the record doesn't say
}

// Words is the entry's words, its messages and interruptions one to a line.
func (e *Entry) Words() string {
	var parts []string
	for _, p := range e.Parts {
		if p.Kind == Message || p.Kind == Interruption {
			parts = append(parts, p.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// Has reports whether the entry has a part of kind k.
func (e *Entry) Has(k Kind) bool {
	for _, p := range e.Parts {
		if p.Kind == k {
			return true
		}
	}
	return false
}
