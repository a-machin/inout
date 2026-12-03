package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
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
	note := `You're running in a tab of InOut, the user's terminal app. They have several tabs going and only see this one's output when they switch to it, so a turn that ends with something for them can easily be missed. Only when you are actually stuck on them (a question you need answered, something held back until they say so, something only they can do, a failure you can't fix yourself), run /opt/x/inout look "<one short line on what it is>" as your last step, or use the inout MCP server's flag tool. It lights this tab up purple in their tab bar with that line. Never for a progress update, a status report, an answer to whether something's done, a finding you're already acting on, or work still running in the background. Questions still go in the decisions pane if it's on.`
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

// The note names inout by the path it would be run from, quoted for the
// shell only when it has to be, so Claude can run it without ~/.local/bin
// on its PATH.
func TestHookNoteNamesInoutByPath(t *testing.T) {
	for path, want := range map[string]string{
		"/Users/a/.local/share/inout/inout": `run /Users/a/.local/share/inout/inout look "<one`,
		"/Users/a/My Apps/inout":            `run '/Users/a/My Apps/inout' look "<one`,
		"/Users/a/it's/inout":               `run '/Users/a/it'\''s/inout' look "<one`,
	} {
		if got := sessionStartNote(path); !strings.Contains(got, want) {
			t.Errorf("note for %q:\n%s\nwant it to contain %s", path, got, want)
		}
	}
}
