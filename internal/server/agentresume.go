package server

// This file is how an agent's program is started again on the conversation it
// had: the command for it, and what becomes of the tab when it can't be.

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// resumeCommand is the command that carries on the conversation rec was in,
// as role (the zero Role for none), with no first message. A person's own
// Claude that can't be resumed starts afresh as rec.ClaudeSession instead
// (see resumable). It fails only for an agent other than Claude. It runs
// nothing unless role lists plugins, so without a role it may be called with
// ts.mu held.
func resumeCommand(rec store.TabRecord, role roles.Role) ([]string, error) {
	if rec.Kind == agentKind {
		c := *rec.Agent
		l := agent.Launch{Session: rec.AgentSession, Resume: true, Role: asRole(role, c.Agent)}
		if exe := runningInout(); exe != "" {
			l.Tools = []string{exe, "mcp"}
		}
		if rec.Renamed {
			l.Name = rec.Name
		}
		l.Prompt = rec.StartNote
		cmd, err := c.Command(l)
		return cmd.Argv, err
	}
	return claudeCommand(rec, role, true), nil
}

// freshClaude is the command that starts a new conversation, rec's
// ClaudeSession, in a Claude's tab as role.
func freshClaude(rec store.TabRecord, role roles.Role) []string {
	return claudeCommand(rec, role, false)
}

// claudeCommand is the command for a Claude's tab as role, carrying on rec's
// ClaudeSession or starting it.
func claudeCommand(rec store.TabRecord, role roles.Role, resume bool) []string {
	if ownClaude(rec) {
		argv, err := ownClaudeCommand(rec, role, resume && resumable(rec))
		if err == nil {
			return argv
		}
		log.Printf("server: the person's own claude can't be started, so tab %s runs InOut's: %s", rec.ID, setupfile.FileWhy(paths.ConfigDir(), "agent", "claude", err))
	}
	// The choice names no model, so that the role is given with its own, and
	// rec.ClaudeArgs has the one chosen for the session.
	c := agent.Choice{Agent: shippedClaude()}
	l := agent.Launch{Session: rec.ClaudeSession, Resume: resume, Role: asRole(role, c.Agent), Extra: rec.ClaudeArgs}
	cmd, err := c.Command(l)
	if err != nil {
		// Only for an id that looks like an option, as in a tab whose user ran
		// `claude --resume --some-option`, which asClaude reads as the id. That
		// is what they typed, so it's given back as it was.
		l.Session = newUUID()
		cmd, _ = c.Command(l)
		cmd.Argv[slices.Index(cmd.Argv, l.Session)] = rec.ClaudeSession
	}
	return cmd.Argv
}

// ownClaude reports whether rec's Claude is a person's own version that is
// started differently from InOut's. One saved in a form this build can't read
// is taken for InOut's, which can still carry on its conversation.
func ownClaude(rec store.TabRecord) bool {
	return rec.Kind == "claude" && rec.Agent != nil && isClaude(rec.Agent.Agent) && rec.Agent.Agent.Readable() && !rec.Agent.Agent.StartsLike(shippedClaude())
}

// resumable reports whether rec's Claude can carry on a conversation: any can
// but a person's own whose file says otherwise.
func resumable(rec store.TabRecord) bool {
	return !ownClaude(rec) || rec.Agent.Agent.Can(agent.Resume)
}

func ownClaudeCommand(rec store.TabRecord, role roles.Role, resume bool) ([]string, error) {
	c := *rec.Agent
	l := agent.Launch{Role: asRole(role, c.Agent), Resume: resume, Extra: rec.ClaudeArgs}
	if resume || c.Agent.Can(agent.PicksSession) {
		l.Session = rec.ClaudeSession
	}
	// The model chosen is at the front of ClaudeArgs as InOut's Claude is given
	// it (see startOnClaude), and c gives it in this one's own way.
	if saved := shippedClaude().ModelArgs(c.Model); len(saved) > 0 && len(l.Extra) >= len(saved) && slices.Equal(l.Extra[:len(saved)], saved) {
		l.Extra = l.Extra[len(saved):]
	}
	cmd, err := c.Command(l)
	if err == nil && rec.Renamed && cmd.Argv[0] != "claude" { // launchArgv names that one
		l.Name = rec.Name
		cmd, err = c.Command(l)
	}
	return cmd.Argv, err
}

// resumesClaude reports whether rec's command carries on a Claude's
// conversation.
func resumesClaude(rec store.TabRecord) bool {
	return rec.Kind == "claude" && (slices.Contains(rec.Argv, "--resume") || ownClaude(rec) && rec.Agent.Agent.Resumes(rec.Argv, rec.ClaudeSession))
}

// agentConversation is the conversation rec's agent, one other than Claude,
// can be resumed in, "" for none. The id is checked again, as it came from the
// agent and has been in a file since.
func agentConversation(rec store.TabRecord) string {
	if rec.Kind != agentKind || !agentIn(rec).Can(agent.Resume) || sessionID(rec.AgentSession) != nil {
		return ""
	}
	return rec.AgentSession
}

// agentAgain is rec, a tab of an agent other than Claude, as its program is
// started again: on its conversation when that's known, else a shell. Its role
// is read as it is now, so call it without ts.mu held.
func (ts *Tabs) agentAgain(rec store.TabRecord) store.TabRecord {
	if agentConversation(rec) == "" {
		return ts.leftShell(rec)
	}
	rec.StartNote = ts.startNote(rec) // its first message, as it has no hook to give it
	role, _ := loadRole(rec.Role)
	argv, err := resumeCommand(rec, role)
	if err != nil {
		log.Printf("server: tab %s can't be resumed, so it's a shell: %s", rec.ID, setupfile.Said(err.Error()))
		return ts.leftShell(rec)
	}
	rec.Argv, rec.StartNote = argv, "" // it went with that
	return rec
}

// leftShell is rec as the shell a tab comes back as when what ran in it isn't
// started again. It says what that was.
func (ts *Tabs) leftShell(rec store.TabRecord) store.TabRecord {
	if rec.Kind == "command" {
		rec.LastRan = ranCommand(rec.Argv)
	}
	if rec.LastRan != "" {
		rec.LastRan, rec.RanBefore = "", rec.LastRan
	}
	rec.Kind, rec.Argv, rec.AgentSession, rec.Server = "shell", ts.shellArgv(), "", ""
	return rec
}

// launchAgain is launch for a program InOut starts again. An agent other than
// Claude that exits at once, as it does when it can't find the conversation, is
// a shell instead. The record is what now runs.
func (ts *Tabs) launchAgain(rec store.TabRecord, restarted string) (*term.Term, store.TabRecord, error) {
	tm, err := ts.launch(rec, restarted)
	if errors.Is(err, errGone) && !errors.Is(err, errCutShort) && agentConversation(rec) != "" {
		untilHolderGone(rec.ID)
		ts.sayNotResumed(rec)
		rec = ts.leftShell(rec)
		tm, err = ts.launch(rec, restarted)
	}
	return tm, rec, err
}

// sayNotResumed tells windows that rec's agent couldn't carry on.
func (ts *Tabs) sayNotResumed(rec store.TabRecord) {
	name := agentIn(rec).Name()
	// Short, so a toast has room for all of it, and the tab's name last, as
	// that's what a long one can lose.
	text := name + " didn't resume: its tab is a shell"
	if where := claude.OneLine(rec.Name); rec.Renamed && where != name {
		text = fmt.Sprintf("%s didn't resume in %s", name, where)
	}
	ts.tellRestore(text)
}

// slowResume is how long an agent may take to find it can't carry on, on a Mac
// that has just started and is busy.
const slowResume = time.Minute

// resumeFailed reports whether code, how e's program has just exited, means the
// agent resumed in it, one other than Claude, never carried on. That's an exit
// within quickExit with an error or with nothing typed, or an error within
// slowResume with nothing typed. One ended by a signal was stopped, by the Mac
// shutting down say, and keeps its conversation for next time. ts.mu must be
// held.
func (e *entry) resumeFailed(code int) bool {
	if e.agentResumedAt.IsZero() || e.tab.Record.Kind != agentKind || code > 128 && code < 160 {
		return false
	}
	took := time.Since(e.agentResumedAt)
	return took < quickExit && (code != 0 || !e.typedIn) || took < slowResume && code != 0 && !e.typedIn
}

// shellInstead starts a shell in tab id when the agent resumed in it has ended
// without carrying on (see resumeFailed). It reports false for any other exit,
// and when the tab is closing.
func (ts *Tabs) shellInstead(id string, code int) (*term.Term, bool) {
	ts.mu.Lock()
	e := ts.tabs[id]
	failed := e != nil && !ts.closed && !e.hungUp && e.why == "" && e.resumeFailed(code)
	if !failed {
		ts.mu.Unlock()
		return nil, false
	}
	rec := cloneRecord(e.tab.Record)
	ts.mu.Unlock()
	ts.forgetHints(id)
	untilHolderGone(id)
	ts.sayNotResumed(rec)
	rec = ts.leftShell(rec)
	rec.Cwd, rec.Modes = usableDir(rec.Cwd), store.Modes{}
	closing := func() bool {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		return ts.tabs[id] != e || e.hungUp || ts.closed
	}
	if closing() {
		return nil, false
	}
	tm, err := ts.launch(rec, "")
	if err != nil {
		log.Printf("server: tab %s's shell couldn't be started after its agent failed to resume: %v", id, err)
		return nil, false
	}
	if closing() {
		tm.Close()
		return nil, false
	}
	return tm, ts.swapTerm(id, tm, rec, true)
}

// untilHolderGone waits for tab id's holder, whose program has exited, to stop
// answering, so another can be started.
func untilHolderGone(id string) {
	socket := paths.HolderSocket(id)
	for deadline := time.Now().Add(3 * time.Second); answers(socket) && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
}
