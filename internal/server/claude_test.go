package server

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	inout "github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
)

// pidScript writes <dir>/<name>.sh, which writes its pid to <dir>/<name>.pid
// and then runs body, and returns the script's path.
func pidScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name+".sh")
	pidFile := filepath.Join(dir, name+".pid")
	script := "echo $$ > " + pidFile + ".tmp; mv " + pidFile + ".tmp " + pidFile + "\n" + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// scriptPID waits for <dir>/<name>.pid and returns the pid in it.
func scriptPID(t *testing.T, dir, name string) int {
	t.Helper()
	path := filepath.Join(dir, name+".pid")
	var pid int
	eventually(t, 10*time.Second, name+" to start", func() bool {
		b, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil && pid > 0
	})
	return pid
}

// state is the tab's Claude state, "" when it has no Claude.
func state(ts *Tabs, id string) claude.State {
	tab := ts.Get(id)
	if tab == nil || tab.Record.Claude == nil {
		return ""
	}
	return tab.Record.Claude.State
}

func mustTake(t *testing.T, ts *Tabs, id string, pid int, e claude.Event) {
	t.Helper()
	if !ts.Hook(id, pid, e) {
		t.Fatalf("%s from pid %d wasn't taken", e.Name, pid)
	}
}

func TestClaudeStateFollowsHooks(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	work := filepath.Join(dir, "work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()

	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: work})
	r := ts.Get(id).Record
	if r.Kind != "claude" || r.ClaudeSession != "s1" || r.Cwd != realPath(t, work) || r.Resume != "" ||
		r.Claude == nil || r.Claude.PID != pid {
		t.Fatalf("after SessionStart %+v (claude %+v)", r, r.Claude)
	}

	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "fix it"})
	if got := state(ts, id); got != claude.Working {
		t.Fatalf("after a prompt %q", got)
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", NotificationType: "permission_prompt", Message: "Claude needs your permission to use Bash"})
	if c := ts.Get(id).Record.Claude; c.State != claude.NeedsYou || c.NeedsYou != "Claude needs your permission to use Bash" {
		t.Fatalf("after the ask %+v", c)
	}
	savedSoon(t, "needs you saved", func(r []store.TabRecord) bool {
		return len(r) == 1 && r[0].Claude != nil && r[0].Claude.State == claude.NeedsYou
	})
	mustTake(t, ts, id, pid, claude.Event{Name: "PostToolUse", ToolName: "Bash"})
	if got := state(ts, id); got != claude.Working {
		t.Fatalf("after a tool %q", got)
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	if got := state(ts, id); got != claude.Done {
		t.Fatalf("after Stop %q", got)
	}

	mustTake(t, ts, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: "prompt_input_exit"})
	r = ts.Get(id).Record
	if r.Kind != "shell" || r.Claude != nil || r.ClaudeSession != "" || r.Resume != "" {
		t.Fatalf("after exit %+v", r)
	}

	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: work})
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionEnd", SessionID: "s2", Reason: "other"})
	r = ts.Get(id).Record
	if r.Kind != "shell" || r.Claude != nil || r.ClaudeSession != "" || r.Resume != "s2" {
		t.Fatalf("after being stopped from outside %+v", r)
	}
	savedSoon(t, "the resume saved", func(r []store.TabRecord) bool { return len(r) == 1 && r[0].Resume == "s2" })

	if ts.Hook("nosuchtab", pid, claude.Event{Name: "Stop"}) {
		t.Fatal("a hook for no tab was taken")
	}
}

// Review Focus 1: a `claude -p` the tab's Claude runs fires hooks with the
// same tab id, and they change nothing.
func TestHookFromGrandchildChangesNothing(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	grandchild := pidScript(t, dir, "p", "exec sleep 60")
	child := pidScript(t, dir, "c", "sh "+grandchild+"; :")
	top := pidScript(t, dir, "top", "sh "+child+" & wait")
	tab, err := ts.New("command", dir, "", []string{"sh", top})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	program, gc := scriptPID(t, dir, "top"), scriptPID(t, dir, "p")
	if program != tab.Term.ProgramPID() {
		t.Fatalf("the script's pid %d isn't the program's %d", program, tab.Term.ProgramPID())
	}
	if ts.Hook(id, gc, claude.Event{Name: "SessionStart", SessionID: "p1", Cwd: dir}) {
		t.Fatal("a grandchild's SessionStart was taken")
	}
	mustTake(t, ts, id, program, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir})
	mustTake(t, ts, id, program, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go"})
	for _, e := range []claude.Event{
		{Name: "Notification", SessionID: "p1", NotificationType: "permission_prompt", Message: "?"},
		{Name: "Stop", SessionID: "p1"},
		{Name: "SessionEnd", SessionID: "p1", Reason: "other"},
	} {
		if ts.Hook(id, gc, e) {
			t.Fatalf("a grandchild's %s was taken", e.Name)
		}
	}
	r := ts.Get(id).Record
	if r.Kind != "claude" || r.ClaudeSession != "s1" || r.Claude.State != claude.Working || r.Resume != "" {
		t.Fatalf("the grandchild changed the tab: %+v (claude %+v)", r, r.Claude)
	}

	// A tab started as claude takes hooks only from the program itself.
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	kid := pidScript(t, dir, "kid", "exec sleep 60")
	fake := "#!/bin/sh\necho $$ > " + filepath.Join(dir, "cl.pid") + "\nsh " + kid + " & wait\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	ctab, err := ts.New("claude", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	cl, k := scriptPID(t, dir, "cl"), scriptPID(t, dir, "kid")
	if ts.Hook(ctab.Record.ID, k, claude.Event{Name: "SessionStart", SessionID: "p2", Cwd: dir}) {
		t.Fatal("a child of a claude tab's Claude was taken")
	}
	mustTake(t, ts, ctab.Record.ID, cl, claude.Event{Name: "SessionStart", SessionID: "s3", Cwd: dir})
}

// typeInShell runs line in the tab's shell.
func typeInShell(t *testing.T, ts *Tabs, id, line string) {
	t.Helper()
	eventually(t, 10*time.Second, "the shell's prompt", func() bool {
		lines, _, _ := ts.Get(id).Term.Screen()
		return strings.TrimSpace(strings.Join(lines, "")) != ""
	})
	ts.Get(id).Term.Paste(line + "\n")
}

// A claude typed in a shell tab is taken; a second one started behind it
// isn't while the first runs. Killed, the first leaves the tab a shell that
// resumes it.
func TestClaudeTypedInShellAndKilled(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	one := pidScript(t, dir, "one", "exec sleep 60")
	two := pidScript(t, dir, "two", "exec sleep 60")
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	typeInShell(t, ts, id, "sh "+one+" &")
	first := scriptPID(t, dir, "one")
	typeInShell(t, ts, id, "sh "+two+" &")
	second := scriptPID(t, dir, "two")

	mustTake(t, ts, id, first, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir})
	if ts.Hook(id, second, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: dir}) {
		t.Fatal("a second Claude was taken while the first runs")
	}
	if r := ts.Get(id).Record; r.Kind != "claude" || r.ClaudeSession != "s1" {
		t.Fatalf("record %+v", r)
	}

	if err := syscall.Kill(first, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the tab to be a shell that resumes s1", func() bool {
		r := ts.Get(id).Record
		return r.Kind == "shell" && r.Resume == "s1" && r.Claude == nil && r.ClaudeSession == ""
	})
	savedSoon(t, "the resume saved", func(r []store.TabRecord) bool { return len(r) == 1 && r[0].Resume == "s1" })
	mustTake(t, ts, id, second, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: dir})
	if r := ts.Get(id).Record; r.ClaudeSession != "s2" || r.Resume != "" {
		t.Fatalf("after the second Claude started %+v", r)
	}
}

// A key typed in a tab whose Claude needs A answers it; a wheel notch doesn't.
func TestKeyAnswersNeedsYou(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts)
	t.Cleanup(srv.close)
	go srv.readEvents()
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir})
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", Message: "Approve?"})

	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.send(protocol.Message{Type: protocol.TypeWheel, Tab: id, Up: true})
	c.send(protocol.Message{Type: protocol.TypePaste, Tab: id, Text: "x"})
	time.Sleep(300 * time.Millisecond)
	if got := state(ts, id); got != claude.NeedsYou {
		t.Fatalf("after a wheel notch and a paste %q", got)
	}
	m := c.next("a tabs message saying needs_you", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && len(m.Tabs) == 1 && m.Tabs[0].State == "needs_you"
	})
	if info := m.Tabs[0]; info.NeedsYou != "Approve?" || info.Since == 0 {
		t.Fatalf("tab info %+v", info)
	}
	k := protocol.Key{Code: '1', Text: "1"}
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &k})
	eventually(t, 5*time.Second, "the key to answer it", func() bool { return state(ts, id) == claude.Working })
	c.next("a tabs message saying working", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && len(m.Tabs) == 1 && m.Tabs[0].State == "working" && m.Tabs[0].NeedsYou == ""
	})
}

// hookCall sends a hook the way inout hook does.
func hookCall(tab string, pid int, e claude.Event) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	args := struct {
		PID   int          `json:"pid"`
		Event claude.Event `json:"event"`
	}{pid, e}
	return inout.Call(ctx, "hook", tab, args, nil)
}

// Review Focus 2: a hook that comes while the server is restarting is lost,
// the state saved before it is kept, and the next hook puts it right.
func TestHookAcrossRestart(t *testing.T) {
	dir := setup(t)
	t.Setenv("INOUT_SOCKET", "")
	r := runServer(t, dir)
	c := dial(t)
	c.hello()
	prog := pidScript(t, dir, "prog", "exec sleep 60")
	id := c.newTab("command", "sh", prog)
	pid := scriptPID(t, dir, "prog")
	for _, e := range []claude.Event{
		{Name: "SessionStart", SessionID: "s1", Cwd: dir},
		{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go"},
		{Name: "Notification", SessionID: "s1", NotificationType: "permission_prompt", Message: "Allow?"},
	} {
		if err := hookCall(id, pid, e); err != nil {
			t.Fatalf("%s: %v", e.Name, err)
		}
	}
	c.next("needs_you", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && len(m.Tabs) == 1 && m.Tabs[0].State == "needs_you"
	})
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, r)
	if err := hookCall(id, pid, claude.Event{Name: "PostToolUse", ToolName: "Bash"}); err == nil {
		t.Fatal("a hook reached a server that had stopped")
	}

	runServer(t, dir)
	c = dial(t)
	tabs := c.hello()
	if len(tabs) != 1 || tabs[0].State != "needs_you" || tabs[0].NeedsYou != "Allow?" || tabs[0].Kind != "claude" {
		t.Fatalf("after the restart %+v", tabs)
	}
	if err := hookCall(id, pid, claude.Event{Name: "Stop", SessionID: "s1"}); err != nil {
		t.Fatal(err)
	}
	c.next("done", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && len(m.Tabs) == 1 && m.Tabs[0].State == "done"
	})
}

// Preflight F8: a hook that lands while the tab reconnects to its holder is
// kept, not overwritten with the record from before the reconnect.
func TestHookDuringReconnectIsKept(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	landed := make(chan bool, 1)
	ts.mu.Lock()
	ts.reconnecting = func(string) {
		landed <- ts.Hook(id, pid, claude.Event{Name: "SessionStart", SessionID: "mid", Cwd: dir})
	}
	ts.mu.Unlock()
	nc, err := net.Dial("unix", paths.HolderSocket(id))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	select {
	case ok := <-landed:
		if !ok {
			t.Fatal("the hook during the reconnect wasn't taken")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the tab never reconnected")
	}
	eventually(t, 5*time.Second, "the reconnect to finish", func() bool { return ts.Get(id).Gen == 1 })
	r := ts.Get(id).Record
	if r.Kind != "claude" || r.ClaudeSession != "mid" || r.Claude == nil || r.Claude.PID != pid {
		t.Fatalf("the reconnect undid the hook: %+v", r)
	}
}

// ctrlZ is Ctrl+Z as the app sends it.
var ctrlZ = protocol.Key{Code: 'z', Mod: int(uv.ModCtrl)}

// Ctrl+Z in a tab with no shell can't suspend its program, which may then
// wait for a SIGCONT: the server sends one and says so.
func TestCtrlZWithNoShellCarriesOn(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts)
	t.Cleanup(srv.close)
	go srv.readEvents()
	// Like Claude Code: on Ctrl+Z it says suspended, stops itself (which an
	// orphaned group can't), and only redraws once it is continued.
	prog := pidScript(t, dir, "waits", `trap 'echo woke up' CONT; echo ready; while :; do sleep 0.1; done`)
	tab, err := ts.New("command", dir, "", []string{"sh", prog})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.waitScreen(id, "the program ready", func(rows []string) bool { return hasRow(rows, "ready") })
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &ctrlZ})
	m := c.next("the notice", isType(protocol.TypeError))
	if m.Text != "Ctrl+Z suspends with no shell to resume it - carried on" {
		t.Fatalf("notice %q", m.Text)
	}
	c.waitScreen(id, "the program continued", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "woke up") })
}

// In a shell tab Ctrl+Z is the shell's: job control stops the job, and the
// server sends nothing.
func TestCtrlZInShellIsLeftAlone(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts)
	t.Cleanup(srv.close)
	go srv.readEvents()
	prog := pidScript(t, dir, "job", `trap 'echo woke up' CONT; echo ready; while :; do sleep 0.1; done`)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	typeInShell(t, ts, id, "sh "+prog)
	c.waitScreen(id, "the job ready", func(rows []string) bool { return hasRow(rows, "ready") })
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &ctrlZ})
	deadline := time.After(time.Second)
	for {
		select {
		case m := <-c.msgs:
			if m.Type == protocol.TypeError {
				t.Fatalf("a shell tab got %q", m.Text)
			}
			continue
		case <-deadline:
		}
		break
	}
	if rows := c.screenText(id); strings.Contains(strings.Join(rows, "\n"), "woke up") {
		t.Fatalf("the stopped job was continued: %q", rows)
	}
}
