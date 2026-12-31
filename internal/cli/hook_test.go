package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/sameplace"
)

// openingSentence is how the note begins.
const openingSentence = `You're in a tab of InOut, the user's terminal app.`

const (
	reloadParagraph = "InOut has just restarted this session to move it onto a newer InOut build (the user reloaded the tab). Nothing about the work changed: carry on with what you were doing when the user next writes, and don't redo finished steps."
	reopenParagraph = "InOut has just reopened this session because InOut itself started again (after a restart or a crash). Nothing about the work changed: carry on with what you were doing when the user next writes, and don't redo finished steps."
)

const sessionStart = `{"hook_event_name":"SessionStart","session_id":"abc","cwd":"/tmp","source":"startup"}`

// called records what Hook sends to the server, in place of client.Call.
type called struct {
	op, caller string
	args       json.RawMessage
}

// fake swaps in a Claude found at pid (0: none found) and records calls,
// answering each with err.
func fake(t *testing.T, pid int, err error) *[]called {
	t.Helper()
	var calls []called
	oldFind, oldCall := findClaude, call
	findClaude = func() int { return pid }
	call = func(ctx context.Context, op, caller string, args, out any) error {
		b, _ := json.Marshal(args)
		calls = append(calls, called{op, caller, b})
		return err
	}
	t.Cleanup(func() { findClaude, call = oldFind, oldCall })
	return &calls
}

func envOf(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestHookOutsideInOut(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"no tab id":     {},
		"floatterm tab": {"INOUT_TAB_ID": "3", "FLOATTERM_TAB_ID": "2"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := fake(t, 4242, nil)
			var out bytes.Buffer
			if code := Hook(strings.NewReader(sessionStart), &out, envOf(env)); code != 0 {
				t.Fatalf("exit %d", code)
			}
			if out.Len() != 0 || len(*calls) != 0 {
				t.Fatalf("output %q, calls %v", out.String(), *calls)
			}
		})
	}
}

func TestHookNotFromClaude(t *testing.T) {
	calls := fake(t, 0, nil)
	var out bytes.Buffer
	if code := Hook(strings.NewReader(sessionStart), &out, envOf(map[string]string{"INOUT_TAB_ID": "3"})); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if out.Len() != 0 || len(*calls) != 0 {
		t.Fatalf("output %q, calls %v", out.String(), *calls)
	}
}

func TestClaudeFrom(t *testing.T) {
	procs := map[int]struct {
		parent int
		name   string
	}{
		10: {9, "sh"}, 9: {8, "zsh"}, 8: {1, "claude"},
		20: {19, "bash"}, 19: {1, "node"},
		30: {1, "python3"},
		40: {39, "sh"}, 39: {38, "sh"}, 38: {37, "sh"}, 37: {1, "claude"},
		50: {1, "claude-2.1"},
	}
	parent := func(pid int) int { return procs[pid].parent }
	name := func(pid int) string { return procs[pid].name }
	for start, want := range map[int]int{10: 8, 20: 19, 30: 0, 40: 0, 50: 50, 99: 0} {
		if got := claudeFrom(start, parent, name); got != want {
			t.Errorf("claudeFrom(%d) = %d, want %d", start, got, want)
		}
	}
}

func TestHookSessionStartNote(t *testing.T) {
	// The real client, with nothing on the socket.
	oldFind, oldCall, oldPath := findClaude, call, inoutPath
	findClaude, call = func() int { return 4242 }, callServer
	inoutPath = func() string { return "/opt/x/inout" }
	t.Cleanup(func() { findClaude, call, inoutPath = oldFind, oldCall, oldPath })
	dir := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", dir)
	t.Setenv("INOUT_CONFIG_DIR", dir)
	t.Setenv("INOUT_SOCKET", filepath.Join(dir, "none.sock"))

	var out bytes.Buffer
	start := time.Now()
	code := Hook(strings.NewReader(sessionStart), &out, envOf(map[string]string{"INOUT_TAB_ID": "3"}))
	if d := time.Since(start); d > 1200*time.Millisecond {
		t.Fatalf("Hook took %v", d)
	}
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	note := openingSentence + ` The inout MCP server's instructions say how to work in one. If its tools aren't there, /opt/x/inout look "<one short line>" flags this tab, only when you're stuck on the user (look --clear once it's settled), and /opt/x/inout help lists the rest. Even then, never give the user a command to type or paste: run it yourself, and first ask about one that needs their OK.`
	want := `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"` +
		strings.ReplaceAll(note, `"`, `\"`) + "\"}}\n"
	if out.String() != want {
		t.Fatalf("output\n%s\nwant\n%s", out.String(), want)
	}
	if _, err := os.Stat(filepath.Join(dir, "server.log")); err == nil {
		t.Fatal("the hook started a server")
	}
}

func TestHookSendsTheEvent(t *testing.T) {
	calls := fake(t, 4242, nil)
	var out bytes.Buffer
	stop := `{"hook_event_name":"Stop","session_id":"abc"}`
	Hook(strings.NewReader(stop), &out, envOf(map[string]string{"INOUT_TAB_ID": "3"}))
	if out.Len() != 0 {
		t.Fatalf("a Stop printed %q", out.String())
	}
	if len(*calls) != 1 {
		t.Fatalf("calls %v", *calls)
	}
	c := (*calls)[0]
	var args struct {
		PID   int          `json:"pid"`
		Event claude.Event `json:"event"`
	}
	if err := json.Unmarshal(c.args, &args); err != nil {
		t.Fatal(err)
	}
	if c.op != "hook" || c.caller != "3" || args.PID != 4242 || args.Event.Name != "Stop" || args.Event.SessionID != "abc" {
		t.Fatalf("call %s %s %+v", c.op, c.caller, args)
	}
}

// The note points at the MCP server's instructions, which have the rules, and
// says how to flag the tab without its tools. Every session pays for it.
func TestHookNote(t *testing.T) {
	got := sessionStartNote("/opt/x/inout", "")
	for _, want := range []string{
		"The inout MCP server's instructions say how to work in one.",
		`/opt/x/inout look "<one short line>" flags this tab, only when you're stuck on the user (look --clear once it's settled)`,
		"/opt/x/inout help lists the rest.",
		"never give the user a command to type or paste", "first ask about one that needs their OK",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("note lacks %q:\n%s", want, got)
		}
	}
	if len(got) > 500 {
		t.Errorf("the note takes %d characters", len(got))
	}
}

// The note names inout by the path it would be run from, quoted for the
// shell only when it has to be, so Claude can run it without ~/.local/bin
// on its PATH.
func TestHookNoteNamesInoutByPath(t *testing.T) {
	for path, want := range map[string]string{
		"/Users/a/.local/share/inout/inout": ` /Users/a/.local/share/inout/inout look "<one`,
		"/Users/a/My Apps/inout":            ` '/Users/a/My Apps/inout' look "<one`,
		"/Users/a/it's/inout":               ` '/Users/a/it'\''s/inout' look "<one`,
	} {
		if got := sessionStartNote(path, ""); !strings.Contains(got, want) {
			t.Errorf("note for %q:\n%s\nwant it to contain %s", path, got, want)
		}
	}
}

// The paragraph about a restart is added only for a session Claude resumed
// in a program InOut started again; a /clear later in that same environment,
// or any other start, gets the note alone.
func TestHookNoteSaysWhenInOutRestartedTheSession(t *testing.T) {
	cases := []struct {
		name, source, restarted, paragraph string
	}{
		{"a reload", "resume", "reload", reloadParagraph},
		{"a reopen", "resume", "reopen", reopenParagraph},
		{"a /clear after a reload", "clear", "reload", ""},
		{"a compaction after a reopen", "compact", "reopen", ""},
		{"a new session", "startup", "", ""},
		{"a resume InOut didn't start", "resume", "", ""},
		{"an unknown value", "resume", "bogus", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake(t, 4242, nil)
			oldPath := inoutPath
			inoutPath = func() string { return "/opt/x/inout" }
			t.Cleanup(func() { inoutPath = oldPath })
			var out bytes.Buffer
			in := `{"hook_event_name":"SessionStart","session_id":"abc","source":"` + c.source + `"}`
			Hook(strings.NewReader(in), &out, envOf(map[string]string{"INOUT_TAB_ID": "3", "INOUT_RESTARTED": c.restarted}))
			var got struct {
				HookSpecificOutput struct {
					AdditionalContext string `json:"additionalContext"`
				} `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal(out.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			note := got.HookSpecificOutput.AdditionalContext
			if !strings.HasPrefix(note, openingSentence) {
				t.Fatalf("note starts %q", note)
			}
			want := sessionStartNote("/opt/x/inout", "")
			if c.paragraph != "" {
				want += "\n\n" + c.paragraph
			}
			if note != want {
				t.Fatalf("note\n%s\nwant\n%s", note, want)
			}
		})
	}
}

// serverSays swaps in a Claude and a server that answers every hook call
// with a (or err, when it isn't nil).
func serverSays(t *testing.T, a hookAnswer, err error) {
	t.Helper()
	oldFind, oldCall, oldPath := findClaude, call, inoutPath
	findClaude = func() int { return 4242 }
	call = func(ctx context.Context, op, caller string, args, out any) error {
		if err != nil {
			return err
		}
		if p, ok := out.(*hookAnswer); ok {
			*p = a
		}
		return nil
	}
	inoutPath = func() string { return "/opt/x/inout" }
	t.Cleanup(func() { findClaude, call, inoutPath = oldFind, oldCall, oldPath })
}

func runHook(event string) string { return runHookWith(event, "") }

func runHookWith(event, extra string) string {
	var out bytes.Buffer
	in := `{"hook_event_name":"` + event + `","session_id":"abc","source":"startup"` + extra + `}`
	Hook(strings.NewReader(in), &out, envOf(map[string]string{"INOUT_TAB_ID": "3"}))
	return out.String()
}

func TestHookPrintsPostToolUseContext(t *testing.T) {
	serverSays(t, hookAnswer{Taken: true, Context: "On decision 3: yes"}, nil)
	want := `{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"On decision 3: yes"}}` + "\n"
	if got := runHook("PostToolUse"); got != want {
		t.Fatalf("output %q, want %q", got, want)
	}
}

func TestHookPrintsStopBlock(t *testing.T) {
	serverSays(t, hookAnswer{Taken: true, Block: "x"}, nil)
	want := `{"decision":"block","reason":"x"}` + "\n"
	if got := runHook("Stop"); got != want {
		t.Fatalf("output %q, want %q", got, want)
	}
}

func TestHookSessionStartAppendsContext(t *testing.T) {
	serverSays(t, hookAnswer{Taken: true, Context: "queued text"}, nil)
	var got struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(runHook("SessionStart")), &got); err != nil {
		t.Fatal(err)
	}
	want := sessionStartNote("/opt/x/inout", "") + "\n\nqueued text"
	if got.HookSpecificOutput.AdditionalContext != want {
		t.Fatalf("context\n%s\nwant\n%s", got.HookSpecificOutput.AdditionalContext, want)
	}
}

func TestHookSessionStartNoteWhenServerFails(t *testing.T) {
	serverSays(t, hookAnswer{}, errors.New("no server"))
	var got struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(runHook("SessionStart")), &got); err != nil {
		t.Fatal(err)
	}
	if want := sessionStartNote("/opt/x/inout", ""); got.HookSpecificOutput.AdditionalContext != want {
		t.Fatalf("context\n%s\nwant the note alone", got.HookSpecificOutput.AdditionalContext)
	}
}

func TestHookPrintsNothingWhenEmpty(t *testing.T) {
	serverSays(t, hookAnswer{Taken: true}, nil)
	for _, ev := range []string{"PostToolUse", "UserPromptSubmit", "Stop"} {
		if got := runHook(ev); got != "" {
			t.Fatalf("%s printed %q", ev, got)
		}
	}
}

// forumServerSays swaps in a Claude and a server that takes every hook and
// answers forum-pending with f, after wait.
func forumServerSays(t *testing.T, f string, wait time.Duration) *[]string {
	t.Helper()
	var ops []string
	oldFind, oldCall, oldPath := findClaude, call, inoutPath
	findClaude = func() int { return 4242 }
	call = func(ctx context.Context, op, caller string, args, out any) error {
		ops = append(ops, op)
		switch op {
		case "forum-delivered":
			b, _ := json.Marshal(args)
			ops = append(ops, string(b))
		case "hook":
			*out.(*hookAnswer) = hookAnswer{Taken: true}
		case "forum-pending":
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return ctx.Err()
			}
			return json.Unmarshal([]byte(f), out)
		}
		return nil
	}
	inoutPath = func() string { return "/opt/x/inout" }
	t.Cleanup(func() { findClaude, call, inoutPath = oldFind, oldCall, oldPath })
	return &ops
}

func TestHookDeliversPendingPosts(t *testing.T) {
	forumServerSays(t, `{"project":"AB-642","posts":[{"id":"p17","from":{"key":"1C1","title":"Picnic weekend"},"kind":"contract","text":"Use the new rule."},{"id":"p18","from":{"key":"A"},"kind":"note","text":"Heads up"}]}`, 0)
	for _, event := range []string{"UserPromptSubmit", "PostToolUse"} {
		want := `{"hookSpecificOutput":{"hookEventName":"` + event + `","additionalContext":"New in the AB-642 forum:\n- 1C1 Picnic weekend, contract (p17): Use the new rule.\n- A, note (p18): Heads up"}}` + "\n"
		if got := runHook(event); got != want {
			t.Errorf("%s output\n%q\nwant\n%q", event, got, want)
		}
	}
	if got := runHook("Stop"); got != "" {
		t.Errorf("a Stop printed %q", got)
	}
}

// What it read that was corrected goes after the new posts, in the server's
// words, and is said to be given without them.
func TestHookTellsOfCorrections(t *testing.T) {
	note := `{"project":"ab-642","ids":["p3","p4"],"text":"p1 by 1A1 said \"twice\". Now (p4): a fifth."}`
	for posts, want := range map[string][2]string{
		"": {"Corrected since you read it:", `{"ids":null,"corrected":[{"project":"ab-642","ids":["p3","p4"]}]}`},
		`"posts":[{"id":"p5","corrects":"p2","from":{"key":"A"},"kind":"note","text":"x"}],`: {
			"New in the AB-642 forum:\n- A, note (p5, corrects p2): x\n\nCorrected since you read it:", `{"ids":["p5"],"corrected":[{"project":"ab-642","ids":["p3","p4"]}]}`},
	} {
		ops := forumServerSays(t, `{"project":"AB-642",`+posts+`"corrected":[`+note+`]}`, 0)
		var got struct {
			HookSpecificOutput struct {
				AdditionalContext string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal([]byte(runHook("UserPromptSubmit")), &got); err != nil {
			t.Fatal(err)
		}
		if c := got.HookSpecificOutput.AdditionalContext; c != want[0]+"\n- p1 by 1A1 said \"twice\". Now (p4): a fifth." {
			t.Errorf("it says %q", c)
		}
		if sent := (*ops)[len(*ops)-1]; sent != want[1] {
			t.Errorf("it's said to be given as %s", sent)
		}
	}
}

func TestHookCutsLongPost(t *testing.T) {
	var lines []string
	for i := 1; i <= 45; i++ {
		lines = append(lines, "line "+strconv.Itoa(i))
	}
	text, _ := json.Marshal(strings.Join(lines, "\n"))
	forumServerSays(t, `{"project":"AB-642","posts":[{"id":"p17","from":{"key":"1C1"},"kind":"note","text":`+string(text)+`}]}`, 0)
	var got struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(runHook("PostToolUse")), &got); err != nil {
		t.Fatal(err)
	}
	c := got.HookSpecificOutput.AdditionalContext
	if !strings.Contains(c, "line 40") || strings.Contains(c, "line 41") || !strings.HasSuffix(c, "\n(cut: forum_read since p16 for the rest)") {
		t.Fatalf("context %q", c)
	}
}

func TestHookSilentWhenServerSlow(t *testing.T) {
	forumServerSays(t, `{"project":"AB-642","posts":[{"id":"p1","from":{"key":"A"},"kind":"note","text":"x"}]}`, 5*time.Second)
	start := time.Now()
	got := runHook("UserPromptSubmit")
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("hook took %v", d)
	}
	if got != "" {
		t.Fatalf("output %q", got)
	}
}

func TestHookNothingOutsideProject(t *testing.T) {
	forumServerSays(t, `{}`, 0)
	if got := runHook("PostToolUse"); got != "" {
		t.Fatalf("output %q", got)
	}
}

// The forum text is added to what plugins queued, in one output.
func TestHookMergesForumWithQueuedText(t *testing.T) {
	forumServerSays(t, `{"project":"AB-642","posts":[{"id":"p1","from":{"key":"A"},"kind":"note","text":"x"}]}`, 0)
	oldCall := call
	call = func(ctx context.Context, op, caller string, args, out any) error {
		if op == "hook" {
			*out.(*hookAnswer) = hookAnswer{Taken: true, Context: "queued"}
			return nil
		}
		return oldCall(ctx, op, caller, args, out)
	}
	want := `{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"queued\n\nNew in the AB-642 forum:\n- A, note (p1): x"}}` + "\n"
	if got := runHook("PostToolUse"); got != want {
		t.Fatalf("output %q, want %q", got, want)
	}
}

// A subagent's hook gets no posts and doesn't use them up; the main
// Claude's hook acknowledges what it printed, after printing it.
func TestHookSubagentSkipsForumAndAcknowledges(t *testing.T) {
	ops := forumServerSays(t, `{"project":"AB-642","posts":[{"id":"p1","from":{"key":"A"},"kind":"note","text":"x"}]}`, 0)
	if got := runHookWith("PostToolUse", `,"agent_id":"sub1"`); got != "" {
		t.Fatalf("a subagent's hook printed %q", got)
	}
	if strings.Join(*ops, ",") != "hook" {
		t.Fatalf("a subagent's hook called %v", *ops)
	}
	*ops = nil
	runHook("PostToolUse")
	if want := `hook,forum-pending,forum-delivered,{"ids":["p1"]}`; strings.Join(*ops, ",") != want {
		t.Fatalf("calls %v, want %s", *ops, want)
	}
}

func commandEvent(t *testing.T, tool, command string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": tool, "tool_input": map[string]string{"command": command}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// pkill matched the user's own sessions and ended them all, so a session's is
// refused before it runs, with what to do instead.
func TestHookRefusesPkill(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INOUT_CONFIG_DIR", dir)
	calls := fake(t, 4242, nil)
	hooks := func() (n int) {
		for _, c := range *calls {
			if c.op == "hook" {
				n++
			}
		}
		return n
	}
	run := func(tool, command string) string {
		var out bytes.Buffer
		if code := Hook(strings.NewReader(commandEvent(t, tool, command)), &out, envOf(map[string]string{"INOUT_TAB_ID": "3"})); code != 0 {
			t.Fatalf("exit %d", code)
		}
		return out.String()
	}
	for _, tool := range []string{"Bash", "Monitor"} {
		var got struct {
			Out struct {
				Event    string `json:"hookEventName"`
				Decision string `json:"permissionDecision"`
				Reason   string `json:"permissionDecisionReason"`
			} `json:"hookSpecificOutput"`
		}
		said := run(tool, "cd /tmp && pkill -f x")
		if err := json.Unmarshal([]byte(said), &got); err != nil {
			t.Fatalf("%s: %q: %v", tool, said, err)
		}
		if got.Out.Event != "PreToolUse" || got.Out.Decision != "deny" || !strings.Contains(got.Out.Reason, "pkill") || !strings.Contains(got.Out.Reason, "process id") || !strings.Contains(got.Out.Reason, "stopPkill") {
			t.Errorf("%s: %+v", tool, got)
		}
	}
	if said := run("Bash", "kill $(pgrep -f x)"); !strings.Contains(said, `"deny"`) || !strings.Contains(said, "uses kill on whatever pgrep") {
		t.Errorf("kill on what pgrep finds: %q", said)
	}
	if hooks() != 0 {
		t.Errorf("a command that never ran was shown as running: %v", *calls)
	}
	if said := run("Bash", `git commit -m "pkill fix"`); said != "" {
		t.Errorf("a commit: %q", said)
	}
	if hooks() != 1 {
		t.Errorf("calls %v", *calls)
	}
	if said := run("Write", "pkill x"); said != "" {
		t.Errorf("a file: %q", said)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"stopPkill": false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if said := run("Bash", "pkill x"); said != "" {
		t.Errorf("with it turned off: %q", said)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{oops`), 0o600); err != nil {
		t.Fatal(err)
	}
	if said := run("Bash", "pkill x"); said == "" {
		t.Error("with a settings file that can't be read, it ran")
	}
}

// The hook says it printed Finish up and stop's words, as without that InOut
// takes the session as not told.
func TestHookSaysFinishUpWasPrinted(t *testing.T) {
	calls := fake(t, 4242, nil)
	inner := call
	finish := true
	call = func(ctx context.Context, op, caller string, args, out any) error {
		if op == "hook" {
			*out.(*hookAnswer) = hookAnswer{Taken: true, Block: "finish up", Finish: finish}
			return nil
		}
		return inner(ctx, op, caller, args, out)
	}
	stop := func() (n int) {
		*calls = nil
		Hook(strings.NewReader(`{"hook_event_name":"Stop","session_id":"s"}`), &bytes.Buffer{}, envOf(map[string]string{"INOUT_TAB_ID": "3"}))
		for _, c := range *calls {
			if c.op == "finish-given" && c.caller == "3" {
				n++
			}
		}
		return n
	}
	if n := stop(); n != 1 {
		t.Errorf("it said so %d times", n)
	}
	finish = false
	if n := stop(); n != 0 {
		t.Error("it said so with nothing printed")
	}
}

// The hook says it printed the plugins' instructions, and for which session, as
// without that InOut offers them again.
func TestHookSaysTheRulesWerePrinted(t *testing.T) {
	calls := fake(t, 4242, nil)
	inner := call
	call = func(ctx context.Context, op, caller string, args, out any) error {
		if op == "hook" {
			*out.(*hookAnswer) = hookAnswer{Taken: true, Context: "## Fake", Rules: true}
			return nil
		}
		return inner(ctx, op, caller, args, out)
	}
	var out bytes.Buffer
	Hook(strings.NewReader(`{"hook_event_name":"SessionStart","session_id":"s"}`), &out, envOf(map[string]string{"INOUT_TAB_ID": "3"}))
	said := 0
	for _, c := range *calls {
		if c.op == "rules-given" && c.caller == "3" && string(c.args) == `{"session":"s"}` {
			said++
		}
	}
	if said != 1 || !strings.Contains(out.String(), "## Fake") {
		t.Errorf("it said so %d times, having printed %s", said, out.String())
	}
}

// A post from another project says how to answer it, by id, and one from the
// top level, which has no project to answer in, doesn't.
func TestHookSaysHowToAnswerAnotherProject(t *testing.T) {
	forumServerSays(t, `{"project":"AB-642","posts":[{"id":"p1","from":{"key":"main","title":"Shop","home":"Shop","homeId":"shop-2"},"kind":"question","text":"Which way?"},{"id":"p2","from":{"title":"Harness","home":"no project"},"kind":"note","text":"Hi"}]}`, 0)
	got := runHook("PostToolUse")
	if !strings.Contains(got, `Which way?\n(an answer reaches them only with forum_post's project set to shop-2)\n- `) || strings.Count(got, "an answer reaches them") != 1 {
		t.Errorf("got %s", got)
	}
}

// A session about to start a server that's running is told where it is, and
// only the server's name goes to InOut's server.
func TestHookRefusesASecondDevServer(t *testing.T) {
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	site := t.TempDir()
	calls := fake(t, 4242, nil)
	inner := call
	var asked devArgs
	copyFails := false
	call = func(ctx context.Context, op, caller string, args, out any) error {
		switch op {
		case "dev-running":
			*out.(*[]devservers.Known) = []devservers.Known{{Name: "web", Command: []string{"npm", "run", "dev"}, Folder: sameplace.Real(site), Running: true}}
			return nil
		case "dev-copy":
			if copyFails {
				<-ctx.Done()
				return ctx.Err()
			}
			asked = args.(devArgs)
			out.(*devReply).Text = "web is at http://localhost:5173"
			return nil
		}
		return inner(ctx, op, caller, args, out)
	}
	run := func(command string) string {
		b, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash", "cwd": site, "tool_input": map[string]string{"command": command}})
		var out bytes.Buffer
		Hook(bytes.NewReader(b), &out, envOf(map[string]string{"INOUT_TAB_ID": "3"}))
		return out.String()
	}
	if said := run("npm i && PORT=3001 npm run dev"); !strings.Contains(said, `"deny"`) || !strings.Contains(said, "http://localhost:5173") {
		t.Errorf("said %q", said)
	}
	if asked.Name != "web" || asked.Cwd != site || len(*calls) != 0 {
		t.Errorf("sent %+v, and then %v", asked, *calls)
	}
	copyFails = true
	if said := run("npm run dev"); !strings.Contains(said, `"deny"`) || !strings.Contains(said, "web is running already") {
		t.Errorf("without the words: %q", said)
	}
	if said := run("npm run build"); said != "" || len(*calls) != 1 {
		t.Errorf("another command: %q, %v", said, *calls)
	}
}

// A session InOut had to open in another folder is told so as it's resumed, and
// not again after a /clear.
func TestHookSaysTheFolderChanged(t *testing.T) {
	for source, want := range map[string]bool{"resume": true, "clear": false, "resume another": false} {
		source, other, _ := strings.Cut(source, " ")
		session := "abc" + other
		fake(t, 4242, nil)
		var out bytes.Buffer
		const note = "This session's worktree /src/kiln-fix has gone."
		Hook(strings.NewReader(`{"hook_event_name":"SessionStart","session_id":"`+session+`","source":"`+source+`"}`), &out,
			envOf(map[string]string{"INOUT_TAB_ID": "3", "INOUT_START_NOTE": note, "INOUT_START_NOTE_FOR": "abc"}))
		if got := strings.Contains(out.String(), `\n\n`+note+`"`); got != want {
			t.Errorf("after %s it's told %v: %s", source, got, out.String())
		}
	}
}

func TestHookPrintsAFailedToolsContext(t *testing.T) {
	var out strings.Builder
	writeOutput(&out, "PostToolUseFailure", "", hookAnswer{Context: "stopped"})
	if got := strings.TrimSpace(out.String()); got != `{"hookSpecificOutput":{"hookEventName":"PostToolUseFailure","additionalContext":"stopped"}}` {
		t.Errorf("printed %s", got)
	}
}
