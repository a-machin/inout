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
)

// openingSentence is how the note (and the MCP instructions) begin.
const openingSentence = `You're running in a tab of InOut ("inout"), the user's own terminal app: it holds their tabs, keeps them running when its window closes, and can reload a tab onto a newer build of itself.`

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
	note := openingSentence + ` They have several tabs going and only see this one's output when they switch to it, so a turn that ends with something for them can easily be missed. Only when you are actually stuck on them (a question you need answered, something held back until they say so, something only they can do, a failure you can't fix yourself), run /opt/x/inout look "<one short line on what it is>" as your last step, or use the inout MCP server's flag tool. It lights this tab up purple with that line; clear it (look --clear) once it's settled. Never for a progress update, a status report, an answer to whether something's done, a finding you're already acting on, or work still running in the background. Questions still go in the decisions pane if it's on. Never give the user a command to type or paste, not even "run this in any terminal". Any command they need to run (a sudo password, a passphrase, a browser login, a y/n prompt) goes in a new shell tab: open it with the inout MCP server's new_tab tool and type the command in with send_to_tab, which only works on a tab this session opened. Send it with enter, so all they do is answer the prompt. Only if you can't run it for them, because it's a security risk or they haven't OK'd it yet, type it without enter, so it waits there until they press Enter. Then tell them the tab's number and project. ` + neverPkill + ` To open a tab, use the inout MCP server's new_tab tool, or run /opt/x/inout tab new --under --claude "<prompt>" --label "<name>" (a Claude session under this one; leave out --claude for a shell), and /opt/x/inout help lists the rest.`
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

// The note tells Claude how to open a tab and where the other commands are
// listed, naming inout by the same path.
func TestHookNoteSaysHowToOpenATab(t *testing.T) {
	got := sessionStartNote("/opt/x/inout", "")
	for _, want := range []string{
		"the inout MCP server's new_tab tool",
		`/opt/x/inout tab new --under --claude "<prompt>" --label "<name>"`,
		"leave out --claude for a shell",
		"/opt/x/inout help lists the rest.",
		"clear it (look --clear) once it's settled",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("note lacks %q:\n%s", want, got)
		}
	}
}

// A command that needs the user is typed into a shell tab this session
// opens, not left for them to type, and typed without Enter until they OK it.
// The MCP server's instructions say the same (internal/mcp/server_test.go).
func TestHookNoteSaysToTypeCommandsForTheUser(t *testing.T) {
	got := sessionStartNote("/opt/x/inout", "")
	for _, want := range []string{
		"send_to_tab, which only works on a tab this session opened",
		"Never give the user a command to type or paste, not even \"run this in any terminal\".",
		"Send it with enter, so all they do is answer the prompt.",
		"Only if you can't run it for them, because it's a security risk or they haven't OK'd it yet, type it without enter, so it waits there until they press Enter.",
		"tell them the tab's number and project",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("note lacks %q:\n%s", want, got)
		}
	}
}

// The note names inout by the path it would be run from, quoted for the
// shell only when it has to be, so Claude can run it without ~/.local/bin
// on its PATH.
func TestHookNoteNamesInoutByPath(t *testing.T) {
	for path, want := range map[string]string{
		"/Users/a/.local/share/inout/inout": `run /Users/a/.local/share/inout/inout look "<one`,
		"/Users/a/My Apps/inout":            `run '/Users/a/My Apps/inout' look "<one`,
		"/Users/a/it's/inout":               `run '/Users/a/it'\''s/inout' look "<one`,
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
			if !strings.HasPrefix(note, openingSentence+" They have several tabs") {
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
	forumServerSays(t, `{"project":"AB-616","posts":[{"id":"p17","from":{"key":"1C1","title":"Session policy"},"kind":"contract","text":"Use the new rule."},{"id":"p18","from":{"key":"A"},"kind":"note","text":"Heads up"}]}`, 0)
	for _, event := range []string{"UserPromptSubmit", "PostToolUse"} {
		want := `{"hookSpecificOutput":{"hookEventName":"` + event + `","additionalContext":"New in the AB-616 forum:\n- 1C1 Session policy, contract (p17): Use the new rule.\n- A, note (p18): Heads up"}}` + "\n"
		if got := runHook(event); got != want {
			t.Errorf("%s output\n%q\nwant\n%q", event, got, want)
		}
	}
	if got := runHook("Stop"); got != "" {
		t.Errorf("a Stop printed %q", got)
	}
}

func TestHookCutsLongPost(t *testing.T) {
	var lines []string
	for i := 1; i <= 45; i++ {
		lines = append(lines, "line "+strconv.Itoa(i))
	}
	text, _ := json.Marshal(strings.Join(lines, "\n"))
	forumServerSays(t, `{"project":"AB-616","posts":[{"id":"p17","from":{"key":"1C1"},"kind":"note","text":`+string(text)+`}]}`, 0)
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
	forumServerSays(t, `{"project":"AB-616","posts":[{"id":"p1","from":{"key":"A"},"kind":"note","text":"x"}]}`, 5*time.Second)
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
	forumServerSays(t, `{"project":"AB-616","posts":[{"id":"p1","from":{"key":"A"},"kind":"note","text":"x"}]}`, 0)
	oldCall := call
	call = func(ctx context.Context, op, caller string, args, out any) error {
		if op == "hook" {
			*out.(*hookAnswer) = hookAnswer{Taken: true, Context: "queued"}
			return nil
		}
		return oldCall(ctx, op, caller, args, out)
	}
	want := `{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"queued\n\nNew in the AB-616 forum:\n- A, note (p1): x"}}` + "\n"
	if got := runHook("PostToolUse"); got != want {
		t.Fatalf("output %q, want %q", got, want)
	}
}

// A subagent's hook gets no posts and doesn't use them up; the main
// Claude's hook acknowledges what it printed, after printing it.
func TestHookSubagentSkipsForumAndAcknowledges(t *testing.T) {
	ops := forumServerSays(t, `{"project":"AB-616","posts":[{"id":"p1","from":{"key":"A"},"kind":"note","text":"x"}]}`, 0)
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
	if len(*calls) != 0 {
		t.Errorf("a command that never ran was shown as running: %v", *calls)
	}
	if said := run("Bash", `git commit -m "pkill fix"`); said != "" {
		t.Errorf("a commit: %q", said)
	}
	if len(*calls) != 1 {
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

// The MCP server's instructions say the same (internal/mcp/server_test.go).
func TestHookNoteSaysNeverPkill(t *testing.T) {
	if got := sessionStartNote("/opt/x/inout", ""); !strings.Contains(got, neverPkill) {
		t.Errorf("note lacks it:\n%s", got)
	}
}

const neverPkill = "Never use pkill or killall: what they match can be the user's own sessions, and on a Mac an option after the pattern counts as another pattern. To stop programs you started, list them, check each one is running from your own folder, and stop those by process id."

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
