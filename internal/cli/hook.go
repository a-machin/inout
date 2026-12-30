// Package cli is the commands Claude and other programs run inside an InOut
// tab: one-shot calls to the server that never start one.
package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/shellcmd"
	"github.com/AaronMachin/inout/internal/work"
)

// hookWait is all the time inout hook gives the server: it must never hold
// Claude up.
const hookWait = time.Second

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
// says so. Every piece of text InOut gives Claude about
// flagging says the same as this (and the MCP server's instructions).
func sessionStartNote(inout, restarted string) string {
	note := `You're running in a tab of InOut ("inout"), the user's own terminal app: it holds their tabs, keeps them running when its window closes, and can reload a tab onto a newer build of itself. They have several tabs going and only see this one's output when they switch to it, so a turn that ends with something for them can easily be missed. Only when you are actually stuck on them (a question you need answered, something held back until they say so, something only they can do, a failure you can't fix yourself), run ` + shellQuote(inout) + ` look "<one short line on what it is>" as your last step, or use the inout MCP server's flag tool. It lights this tab up purple with that line; clear it (look --clear) once it's settled. Never for a progress update, a status report, an answer to whether something's done, a finding you're already acting on, or work still running in the background. Questions still go in the decisions pane if it's on. Never give the user a command to type or paste, not even "run this in any terminal". Any command they need to run (a sudo password, a passphrase, a browser login, a y/n prompt) goes in a new shell tab: open it with the inout MCP server's new_tab tool and type the command in with send_to_tab, which only works on a tab this session opened. Send it with enter, so all they do is answer the prompt. Only if you can't run it for them, because it's a security risk or they haven't OK'd it yet, type it without enter, so it waits there until they press Enter. Then tell them the tab's number and project. Never use pkill or killall: what they match can be the user's own sessions, and on a Mac an option after the pattern counts as another pattern. To stop programs you started, list them, check each one is running from your own folder, and stop those by process id. To open a tab, use the inout MCP server's new_tab tool, or run ` + shellQuote(inout) + ` tab new --under --claude "<prompt>" --label "<name>" (a Claude session under this one; leave out --claude for a shell), and ` + shellQuote(inout) + ` help lists the rest.`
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
	Waits   []string `json:"waits,omitempty"`  // the waits whose ends are in there
	Finish  bool     `json:"finish,omitempty"` // Finish up and stop is in there
}

// Hook is `inout hook`, which Claude Code runs for each hook event with the
// event's JSON on stdin. In an InOut tab it hands the event and Claude's pid
// to the server and prints what comes back as Claude Code's hook output: text
// plugins have queued for Claude, or a reason to keep going on a Stop. On
// SessionStart it also prints the note telling Claude how to flag the tab,
// and, when InOut started its program again, that it did; the note goes out
// even when the server can't be reached. Before an edit what comes back can be
// that another session has changed the same place, which never stops the edit. A command that stops programs by
// matching their names is refused before it runs (see refusal). It always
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
	if why := refusal(ev); why != "" {
		writeRefusal(stdout, ev.Name, why)
		return 0 // it never runs, so the tab doesn't show it running
	}
	// INOUT_RESTARTED lasts as long as Claude's environment does, so only a
	// resume (not a /clear or compaction after it) is news.
	restarted := ""
	if ev.Name == "SessionStart" && ev.Source == "resume" {
		restarted = env("INOUT_RESTARTED")
	}
	ev.Edit = editOf(ev.Input)
	var answer hookAnswer
	if err := call(ctx, "hook", tab, hookArgs{PID: pid, Event: ev}, &answer); err != nil {
		answer = hookAnswer{}
	}
	// Posts are for the main conversation's Claude, not a subagent's.
	var given []string
	if answer.Taken && ev.AgentID == "" && (ev.Name == "PostToolUse" || ev.Name == "UserPromptSubmit") && !claude.IsClosingAsk(ev.Prompt) {
		var text string
		if text, given = forumText(tab); text != "" {
			if answer.Context != "" {
				answer.Context += "\n\n"
			}
			answer.Context += text
		}
	}
	writeOutput(stdout, ev.Name, restarted, answer)
	if answer.Finish {
		// As for the waits below: the page only says it was told if it was.
		ackCtx, stop := context.WithTimeout(context.Background(), forumWait)
		defer stop()
		call(ackCtx, "finish-given", tab, nil, nil)
	}
	if len(answer.Waits) > 0 {
		// Only now has the session been told: without this it's told again.
		ackCtx, stop := context.WithTimeout(context.Background(), forumWait)
		defer stop()
		call(ackCtx, "waits-given", tab, struct {
			IDs []string `json:"ids"`
		}{answer.Waits}, nil)
	}
	if len(given) > 0 {
		// Only now are the posts the tab's: a failure here leaves them on
		// offer for the next hook.
		ackCtx, stop := context.WithTimeout(context.Background(), forumWait)
		defer stop()
		call(ackCtx, "forum-delivered", tab, struct {
			IDs []string `json:"ids"`
		}{given}, nil)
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

// writeRefusal prints Claude Code's hook output that stops a tool call, with
// why for Claude to read.
func writeRefusal(w io.Writer, event, why string) {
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
}

// forumText is the forum posts waiting for tab, worded for Claude, or ""
// when there are none, the tab has no project, or the server doesn't answer
// within forumWait, and the ids of the posts in it.
func forumText(tab string) (string, []string) {
	ctx, cancel := context.WithTimeout(context.Background(), forumWait)
	defer cancel()
	var f forumPending
	if err := call(ctx, "forum-pending", tab, nil, &f); err != nil || len(f.Posts) == 0 {
		return "", nil
	}
	var ids []string
	var b strings.Builder
	b.WriteString("New in the " + f.Project + " forum:")
	for _, p := range f.Posts {
		ids = append(ids, p.ID)
		from := p.From.Name()
		lines := strings.Split(strings.TrimSpace(p.Text), "\n")
		cut := len(lines) > postLines
		if cut {
			lines = lines[:postLines]
		}
		b.WriteString("\n- " + from + ", " + p.Kind + " (" + p.ID + "): " + strings.Join(lines, "\n"))
		if cut {
			b.WriteString("\n(cut: " + work.ReadFrom(p.ID) + " for the rest)")
		}
	}
	return b.String(), ids
}

// writeOutput prints Claude Code's hook output for event: SessionStart's note
// followed by any queued text, text for a PreToolUse, PostToolUse or
// UserPromptSubmit, or a block on a Stop. It prints nothing when there is
// nothing to say.
func writeOutput(w io.Writer, event, restarted string, a hookAnswer) {
	var out any
	switch {
	case event == "SessionStart":
		text := sessionStartNote(inoutPath(), restarted)
		if a.Context != "" {
			text += "\n\n" + a.Context
		}
		out = specificOutput(event, text)
	case (event == "PreToolUse" || event == "PostToolUse" || event == "UserPromptSubmit") && a.Context != "":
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
