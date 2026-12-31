// Package cli is the commands Claude and other programs run inside an InOut
// tab: one-shot calls to the server that never start one.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/shellcmd"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/AaronMachin/inout/internal/work"
)

// hookWait is all the time inout hook gives the server: it must never hold
// Claude up.
const hookWait = time.Second

// copyWait is all the time the hook gives the server to say whether a command
// may start a second dev server, which leaves the rest of hookWait for the hook
// itself.
const copyWait = 200 * time.Millisecond

// forumWait is all the time the hook gives the server for the forum posts
// waiting for this session.
const forumWait = 300 * time.Millisecond

// postLines is the most lines of one post the hook gives Claude; the rest is
// read with forum_read.
const postLines = 40

// sessionStartNote is what Claude is told at the start of every session in
// an InOut tab, naming inout by its full path so Claude can run it without
// ~/.local/bin on its PATH. restarted is "reload" or "reopen" when InOut has
// just started this session's program again, and "" otherwise; the note then
// says so. The rules themselves are in the MCP server's instructions
// (internal/mcp/instructions.go) and nowhere else, so that a session is sent
// them once.
func sessionStartNote(inout, restarted string) string {
	inout = shellQuote(inout)
	note := `You're in a tab of InOut, the user's terminal app. The inout MCP server's instructions say how to work in one. If its tools aren't there, ` + inout + ` look "<one short line>" flags this tab, only when you're stuck on the user (look --clear once it's settled), and ` + inout + ` help lists the rest. Even then, never give the user a command to type or paste: run it yourself, and first ask about one that needs their OK.`
	switch restarted {
	case "reload":
		note += "\n\nInOut has just restarted this session to move it onto a newer InOut build (the user reloaded the tab). Nothing about the work changed: carry on with what you were doing when the user next writes, and don't redo finished steps."
	case "reopen":
		note += "\n\nInOut has just reopened this session because InOut itself started again (after a restart or a crash). Nothing about the work changed: carry on with what you were doing when the user next writes, and don't redo finished steps."
	}
	return note
}

// shellQuote is path as a shell word: as it is when that's safe, otherwise
// in single quotes.
func shellQuote(path string) string {
	safe := path != ""
	for _, r := range path {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+@%:,", r)) {
			safe = false
			break
		}
	}
	if safe {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// Swapped by the tests.
var (
	// findClaude is the pid of the Claude that ran this hook, or 0 when
	// the hook wasn't run by Claude.
	findClaude = func() int { return claudeFrom(os.Getppid(), proc.Parent, proc.Name) }
	call       = callServer
	// inoutPath is the running inout's full path with links resolved: what
	// install-claude writes into Claude's settings and the note names.
	inoutPath = executablePath
)

// executablePath is the running inout's path with links resolved, or
// plain "inout" if it can't be found.
func executablePath() string {
	exe, err := os.Executable()
	if err != nil {
		return "inout"
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe
}

func callServer(ctx context.Context, op, caller string, args, out any) error {
	return client.Call(ctx, op, caller, args, out)
}

// claudeFrom is Claude's pid, starting from the hook's parent: up to two
// shells in between are stepped over, and what is reached must be named
// claude* or node. 0 when it isn't.
func claudeFrom(pid int, parent func(int) int, name func(int) string) int {
	for range 3 {
		n := name(pid)
		switch {
		case strings.HasPrefix(n, "claude") || n == "node":
			return pid
		case n == "sh" || n == "bash" || n == "zsh" || n == "dash" || n == "fish":
			pid = parent(pid)
		default:
			return 0
		}
	}
	return 0
}

// hookArgs is what the hook op is sent.
type hookArgs struct {
	PID   int          `json:"pid"`
	Event claude.Event `json:"event"`
}

// hookAnswer mirrors what the server's hook op answers: whether the tab took
// the hook, and any text plugins have queued for its Claude. Context is added
// to Claude's context; Block, on a Stop, keeps Claude going with that as the
// reason.
type hookAnswer struct {
	Taken   bool     `json:"taken"`
	Context string   `json:"context,omitempty"`
	Block   string   `json:"block,omitempty"`
	Waits   []string `json:"waits,omitempty"`   // the waits whose ends are in there
	Finish  bool     `json:"finish,omitempty"`  // Finish up and stop is in there
	Rules   bool     `json:"rules,omitempty"`   // the plugins' instructions are in there
	Stopped bool     `json:"stopped,omitempty"` // that the user stopped its command is in there
	Own     []string `json:"own,omitempty"`     // the user's own words in Context or Block, which go as they are
}

// Hook is `inout hook`, which Claude Code runs for each hook event with the
// event's JSON on stdin. In an InOut tab it hands the event and Claude's pid
// to the server and prints what comes back as Claude Code's hook output: text
// plugins have queued for Claude, or a reason to keep going on a Stop. On
// SessionStart it also prints the note telling Claude how to flag the tab,
// and, when InOut started its program again, that it did; the note goes out
// even when the server can't be reached. Before an edit what comes back can be
// that another session has changed the same place, which never stops the edit. A command that stops programs by
// matching their names is refused before it runs (see refusal), and so is one
// that would start a dev server that's running (see secondCopy). It always
// returns 0, gives up on the server after a second, never starts one, and
// prints nothing else: anything on stdout changes what Claude does.
func Hook(stdin io.Reader, stdout io.Writer, env func(string) string) int {
	ctx, cancel := context.WithTimeout(context.Background(), hookWait)
	defer cancel()
	tab := env("INOUT_TAB_ID")
	if tab == "" || env("FLOATTERM_TAB_ID") != "" {
		return 0
	}
	pid := findClaude()
	if pid == 0 {
		return 0
	}
	ev, err := claude.ParseEvent(stdin)
	if err != nil {
		return 0
	}
	why := refusal(ev)
	if why == "" && ev.Command != "" {
		why = secondCopy(ctx, tab, ev)
	}
	if why != "" {
		writeRefusal(stdout, ev.Name, why)
		return 0 // it never runs, so the tab doesn't show it running
	}
	// INOUT_RESTARTED lasts as long as Claude's environment does, so only a
	// resume (not a /clear or compaction after it) is news.
	restarted, moved := "", ""
	if ev.Name == "SessionStart" && ev.Source == "resume" {
		restarted = env("INOUT_RESTARTED")
		if ev.SessionID == env("INOUT_START_NOTE_FOR") { // not another it's switched to since
			moved = env("INOUT_START_NOTE")
		}
	}
	ev.Edit = editOf(ev.Input)
	var answer hookAnswer
	if err := call(ctx, "hook", tab, hookArgs{PID: pid, Event: ev}, &answer); err != nil {
		answer = hookAnswer{}
	}
	// Posts are for the main conversation's Claude, not a subagent's.
	var given forumGiven
	if answer.Taken && ev.AgentID == "" && (ev.Name == "PostToolUse" || ev.Name == "UserPromptSubmit") && !claude.IsClosingAsk(ev.Prompt) && !claude.IsTourAsk(ev.Prompt) {
		var text string
		if text, given = forumText(tab); text != "" {
			if answer.Context != "" {
				answer.Context += "\n\n"
			}
			answer.Context, answer.Own = answer.Context+text, append(answer.Own, given.Own...)
		}
	}
	if moved != "" { // where it is now goes last, as it's what matters most
		answer.Context = strings.TrimLeft(answer.Context+"\n\n"+moved, "\n")
	}
	writeOutput(stdout, ev.Name, restarted, answer)
	if answer.Finish {
		// As for the waits below: the page only says it was told if it was.
		ackCtx, stop := context.WithTimeout(context.Background(), forumWait)
		defer stop()
		call(ackCtx, "finish-given", tab, nil, nil)
	}
	if answer.Stopped {
		// Until this it's told again.
		ackCtx, stop := context.WithTimeout(context.Background(), forumWait)
		defer stop()
		call(ackCtx, "stopped-given", tab, nil, nil)
	}
	if answer.Rules {
		// Until this they're offered again.
		ackCtx, stop := context.WithTimeout(context.Background(), forumWait)
		defer stop()
		call(ackCtx, "rules-given", tab, struct {
			Session string `json:"session"`
		}{ev.SessionID}, nil)
	}
	if len(answer.Waits) > 0 {
		// Only now has the session been told: without this it's told again.
		ackCtx, stop := context.WithTimeout(context.Background(), forumWait)
		defer stop()
		call(ackCtx, "waits-given", tab, struct {
			IDs []string `json:"ids"`
		}{answer.Waits}, nil)
	}
	if len(given.IDs)+len(given.Corrected) > 0 {
		// Only now are the posts the tab's: a failure here leaves them on
		// offer for the next hook.
		ackCtx, stop := context.WithTimeout(context.Background(), forumWait)
		defer stop()
		call(ackCtx, "forum-delivered", tab, given, nil)
	}
	return 0
}

// mostRead is the biggest file an edit's lines are looked up in.
const mostRead = 4 << 20

// editOf is where in its file an edit is, nil when there's none, it changes
// nothing, or the file can't be read.
func editOf(in *claude.EditInput) *claude.Edit {
	if in == nil || !filepath.IsAbs(in.File) {
		return nil
	}
	info, err := os.Stat(in.File)
	if os.IsNotExist(err) && in.Content != nil {
		return &claude.Edit{File: in.File} // a new file
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > mostRead {
		return nil
	}
	data, err := os.ReadFile(in.File)
	if err != nil {
		return nil
	}
	var spans []sameplace.Span
	if in.Content != nil {
		spans = sameplace.Rewritten(in.File, string(data), *in.Content)
	} else {
		spans = sameplace.Replaced(in.File, string(data), in.Old, in.New, in.All)
	}
	if len(spans) == 0 {
		return nil
	}
	return &claude.Edit{File: in.File, Spans: spans}
}

// refusal is why Claude may not run the command in ev, "" when it may. The
// settings are read only for a command that would be refused, so every other
// one costs nothing.
func refusal(ev claude.Event) string {
	name := shellcmd.KillsByName(ev.Command)
	if name == "" {
		return ""
	}
	if set, _ := settings.Load(paths.Settings()); !set.StopPkill {
		return ""
	}
	return "InOut stopped this before any of it ran, as it uses " + name + ". That ends every program its pattern matches, which has ended the user's own sessions. " +
		"To stop programs you started, list them (ps -axo pid,command), check each one is running from your own folder, and stop those with kill and their process ids. Don't give kill whatever a pattern finds without looking at it first. " +
		"Turning this off (stopPkill in InOut's settings) is for the user to do, not you."
}

// secondCopy is why Claude may not run the command in ev when it would start
// another copy of a dev server that's running, "" when it wouldn't or that
// can't be told in time. The command stays here: the server says what runs, and
// it's compared with that.
func secondCopy(ctx context.Context, tab string, ev claude.Event) string {
	var known []devservers.Known
	asking, stop := context.WithTimeout(ctx, copyWait)
	defer stop()
	if err := call(asking, "dev-running", tab, nil, &known); err != nil || len(known) == 0 {
		return ""
	}
	k, dir := devservers.Typed(ev.Command, ev.Cwd, known)
	if k.Name == "" {
		return ""
	}
	// Nothing else is asked of the server when it's refused, so this has the rest
	// of the hook's time.
	var said devReply
	if err := call(ctx, "dev-copy", tab, devArgs{Name: k.Name, Root: k.Root, Cwd: dir}, &said); err != nil && ctx.Err() != nil {
		// It was running a moment ago, and only the words are missing.
		return fmt.Sprintf("Not run: %s is running already. `inout dev` says where. To run both: `env %s=1 <command>`.", k.Name, devservers.OwnCopy)
	}
	return said.Text
}

// writeRefusal prints Claude Code's hook output that stops a tool call, with
// why for Claude to read.
func writeRefusal(w io.Writer, event, why string) {
	why = unseen.Said(why)
	type specific struct {
		HookEventName            string `json:"hookEventName"`
		PermissionDecision       string `json:"permissionDecision"`
		PermissionDecisionReason string `json:"permissionDecisionReason"`
	}
	json.NewEncoder(w).Encode(struct {
		HookSpecificOutput specific `json:"hookSpecificOutput"`
	}{specific{event, "deny", why}})
}

// forumPending mirrors what the server's forum-pending op answers: the
// posts waiting for the tab and the name of their project.
type forumPending struct {
	Project string      `json:"project"`
	Posts   []work.Post `json:"posts"`
	// Corrected is what the tab read that has been corrected since, each worded
	// by the server and sent back once it's been printed.
	Corrected []corrected `json:"corrected"`
}

// corrected is a correction to tell the tab about: its forum, the posts it's
// then been told of, and the words.
type corrected struct {
	Project string   `json:"project"`
	IDs     []string `json:"ids"`
	Text    string   `json:"text,omitempty"`
}

// forumGiven is what forum-delivered is sent: the posts, and the corrections,
// the hook has printed.
type forumGiven struct {
	IDs       []string    `json:"ids"`
	Corrected []corrected `json:"corrected,omitempty"`
	Own       []string    `json:"-"` // the user's own posts, as they're in the text
}

// forumText is the forum posts waiting for tab, and what it read that has been
// corrected since, worded for Claude, or "" when there are none or the server
// doesn't answer within forumWait, and what's in it.
func forumText(tab string) (string, forumGiven) {
	ctx, cancel := context.WithTimeout(context.Background(), forumWait)
	defer cancel()
	var f forumPending
	var given forumGiven
	if err := call(ctx, "forum-pending", tab, nil, &f); err != nil {
		return "", given
	}
	var b strings.Builder
	if len(f.Posts) > 0 {
		b.WriteString("New in the " + unseen.Said(f.Project) + " forum:")
	}
	for _, p := range f.Posts {
		given.IDs = append(given.IDs, p.ID)
		// Each piece by itself: a code with no end takes all after it.
		from := unseen.Said(p.From.Name())
		shown, hidden := p.Text, 0
		if !p.From.Users() {
			shown, hidden = unseen.Text(shown)
		}
		lines := strings.Split(strings.TrimSpace(shown), "\n")
		cut := len(lines) > postLines
		if cut {
			lines = lines[:postLines]
		}
		shown = strings.Join(lines, "\n")
		if p.From.Users() {
			given.Own = append(given.Own, shown)
		}
		id := p.ID
		if p.Corrects != "" {
			id += ", corrects " + p.Corrects
		}
		b.WriteString("\n- " + from + ", " + unseen.Said(p.Kind) + " (" + id + "): " + unseen.With(shown, hidden))
		if cut {
			b.WriteString("\n(cut: " + work.ReadFrom(p.ID) + " for the rest)")
		}
		if p.From.HomeID != "" {
			b.WriteString("\n(an answer reaches them only with forum_post's project set to " + p.From.HomeID + ")")
		}
	}
	for i, c := range f.Corrected {
		if i == 0 {
			if b.Len() > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString("Corrected since you read it:")
		}
		b.WriteString("\n- " + unseen.Said(c.Text))
		c.Text = ""
		given.Corrected = append(given.Corrected, c)
	}
	return b.String(), given
}

// writeOutput prints Claude Code's hook output for event: SessionStart's note
// followed by any queued text, text for a PreToolUse, PostToolUse,
// PostToolUseFailure or UserPromptSubmit, or a block on a Stop. It prints nothing when there is
// nothing to say.
func writeOutput(w io.Writer, event, restarted string, a hookAnswer) {
	a.Context, a.Block = unseen.SaidBut(a.Context, a.Own...), unseen.SaidBut(a.Block, a.Own...)
	var out any
	switch {
	case event == "SessionStart":
		text := sessionStartNote(inoutPath(), restarted)
		if a.Context != "" {
			text += "\n\n" + a.Context
		}
		out = specificOutput(event, text)
	case (event == "PreToolUse" || event == "PostToolUse" || event == "PostToolUseFailure" || event == "UserPromptSubmit") && a.Context != "":
		out = specificOutput(event, a.Context)
	case event == "Stop" && a.Block != "":
		out = struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}{"block", a.Block}
	default:
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(out)
}

// specificOutput is the hook output that adds text to Claude's context.
func specificOutput(event, context string) any {
	type specific struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	}
	return struct {
		HookSpecificOutput specific `json:"hookSpecificOutput"`
	}{specific{event, context}}
}
