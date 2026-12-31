package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/cli"
	inout "github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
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
	// Bash 5.1 and later turn bracketed paste on, so a pasted newline is text
	// and doesn't run the line. Enter is a key, as it is for a person.
	ts.Get(id).Term.Paste(line)
	ts.Get(id).Term.SendKey(uv.Key{Code: uv.KeyEnter})
	ts.setDraft(id, false) // as the server does for a key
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
	srv := newServer(ts, "")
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
	tabs := c.hello()
	c.show(id, 80, 24, id)
	c.send(protocol.Message{Type: protocol.TypeWheel, Tab: id, Up: true})
	c.send(protocol.Message{Type: protocol.TypePaste, Tab: id, Text: "x"})
	time.Sleep(300 * time.Millisecond)
	if got := state(ts, id); got != claude.NeedsYou {
		t.Fatalf("after a wheel notch and a paste %q", got)
	}
	// The hello's tabs already say it. No later tabs message is guaranteed:
	// one only comes if the repo lookup finishes after hello.
	if len(tabs) != 1 {
		t.Fatalf("hello listed %+v, want one tab", tabs)
	}
	if info := tabs[0]; info.State != "needs_you" || info.NeedsYou != "Approve?" || info.Since == 0 {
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
	callsFrom(t, pid)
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
	asTheUser()
	c = dial(t)
	tabs := c.helloRestored(id)
	callsFrom(t, pid)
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

// A hook that comes once the server answers but before it has brought the tab
// back waits for the tab: a Claude that finished then would go on being
// listed as it was before the restart.
func TestHookWaitsForATabStillComingBack(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	id := mustNew(t, first, "command", dir, "", "sleep", "60")
	pid := first.Get(id).Term.ProgramPID()
	if !first.Hook(id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go"}) {
		t.Fatal("the first hook wasn't taken")
	}
	first.DetachAll()
	_, records, err := loadState(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ts := newTabs(t)
	records = prepareStart(ts, records)
	srv := newServer(ts, "test")
	t.Cleanup(srv.close)
	restored := make(chan struct{})
	time.AfterFunc(200*time.Millisecond, func() { ts.restore(records); close(restored) })
	args, err := json.Marshal(hookArgs{PID: pid, Event: claude.Event{Name: "Stop", SessionID: "s1"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := srv.calls["hook"](id, args)
	<-restored
	if a, ok := got.(hookAnswer); err != nil || !ok || !a.Taken {
		t.Fatalf("answered %+v, %v, want it taken", got, err)
	}
	if st := state(ts, id); st != claude.Done {
		t.Fatalf("the tab is %q, want done", st)
	}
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
	srv := newServer(ts, "")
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
	m := c.next("the notice", isType(protocol.TypeInfo))
	if m.Text != "Ctrl+Z can't pause this tab, so it was carried on" {
		t.Fatalf("notice %q", m.Text)
	}
	c.waitScreen(id, "the program continued", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "woke up") })
}

// A busy Claude can handle Ctrl+Z after the first SIGCONT has gone, and only
// listens for one once it has: the server sends it again, so the program
// still comes back. The program here counts every SIGCONT it gets, so the
// test only passes if more than one is sent.
func TestCtrlZCarriesOnMoreThanOnce(t *testing.T) {
	was := carryOnAt
	// Far enough apart for a busy Mac: a second signal that comes before the
	// script has dealt with the first is counted as the same one.
	carryOnAt = []time.Duration{100 * time.Millisecond, 2100 * time.Millisecond}
	t.Cleanup(func() { carryOnAt = was })
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	prog := pidScript(t, dir, "counts", `n=0; trap 'n=$((n+1)); echo continued $n' CONT; echo ready; while :; do sleep 0.1; done`)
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
	m := c.next("the notice", isType(protocol.TypeInfo))
	if m.Text != "Ctrl+Z can't pause this tab, so it was carried on" {
		t.Fatalf("notice %q", m.Text)
	}
	c.waitScreen(id, "the program continued twice", func(rows []string) bool { return hasRow(rows, "continued 2") })
}

// A command tab whose program starts an interactive shell underneath (poetry
// shell, nix-shell): Ctrl+Z stops a job in that inner shell, and continuing
// the program's own group leaves the job stopped.
func TestCtrlZLeavesJobInInnerShellStopped(t *testing.T) {
	dir := setup(t)
	t.Setenv("HOME", dir)
	t.Setenv("BASH_SILENCE_DEPRECATION_WARNING", "1")
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	job := pidScript(t, dir, "job", `trap 'echo woke up' CONT; echo ready; while :; do sleep 0.1; done`)
	outer := pidScript(t, dir, "outer", "bash --norc --noprofile -i; :")
	tab, err := ts.New("command", dir, "", []string{"sh", outer})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	scriptPID(t, dir, "outer")
	typeInShell(t, ts, id, "sh "+job)
	c.waitScreen(id, "the job ready", func(rows []string) bool { return hasRow(rows, "ready") })
	// The tab's last word on its foreground group names the job, as it
	// would for a while after any refresh.
	eventually(t, 5*time.Second, "the job in the foreground", func() bool {
		group, _, _ := ts.Get(id).Term.Info()
		return group != 0 && group != ts.Get(id).Term.ProgramPID()
	})
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &ctrlZ})
	c.waitScreen(id, "the inner shell to stop the job", func(rows []string) bool {
		return strings.Contains(strings.Join(rows, "\n"), "Stopped")
	})
	time.Sleep(carryOnAt[0] + 300*time.Millisecond) // the first SIGCONT has gone
	if rows := c.screenText(id); strings.Contains(strings.Join(rows, "\n"), "woke up") {
		t.Fatalf("the job stopped in the inner shell was continued: %q", rows)
	}
}

// In a shell tab Ctrl+Z is the shell's: job control stops the job, and the
// server sends nothing.
func TestCtrlZInShellIsLeftAlone(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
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

// writeTranscript writes one main-chain assistant message that used used
// tokens (all of them as input) to a new transcript in dir, and returns its path.
func writeTranscript(t *testing.T, dir string, used int) string {
	t.Helper()
	path := filepath.Join(dir, "transcript.jsonl")
	line := `{"type":"user","message":{"content":"hi"}}` + "\n" +
		`{"type":"assistant","isSidechain":false,"message":{"model":"claude-test","usage":{"input_tokens":` +
		strconv.Itoa(used) + `,"cache_creation_input_tokens":0,"cache_read_input_tokens":0}}}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func contextOf(ts *Tabs, id string) claude.Context {
	tab := ts.Get(id)
	if tab == nil || tab.Record.Claude == nil {
		return claude.Context{}
	}
	return tab.Record.Claude.Context
}

func TestStopReadsContextFromTranscript(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	path := writeTranscript(t, dir, 42000)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir, TranscriptPath: path})
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1", TranscriptPath: path})
	eventually(t, 5*time.Second, "the context figure", func() bool {
		return contextOf(ts, id) == claude.Context{Used: 42000, Window: 200000}
	})
	// The tab shows it to the windows.
	var got protocol.TabInfo
	for _, i := range listMessage(ts.List(), "").Tabs {
		if i.ID == id {
			got = i
		}
	}
	if got.ContextUsed != 42000 || got.ContextWindow != 200000 {
		t.Fatalf("info has %d of %d", got.ContextUsed, got.ContextWindow)
	}

	// Review Focus 3: the transcript has gone, so the last figure stays.
	os.Remove(path)
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1", TranscriptPath: path})
	time.Sleep(300 * time.Millisecond)
	if c := contextOf(ts, id); c.Used != 42000 || c.Window != 200000 {
		t.Fatalf("figure lost: %+v", c)
	}
}

func TestPostToolUseReadsContextOncePerFiveSeconds(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	path := writeTranscript(t, dir, 1000)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir, TranscriptPath: path})
	mustTake(t, ts, id, pid, claude.Event{Name: "PostToolUse", ToolName: "Bash"})
	eventually(t, 5*time.Second, "the first read", func() bool { return contextOf(ts, id).Used == 1000 })

	writeTranscript(t, dir, 2000)
	mustTake(t, ts, id, pid, claude.Event{Name: "PostToolUse", ToolName: "Bash"})
	time.Sleep(300 * time.Millisecond)
	if u := contextOf(ts, id).Used; u != 1000 {
		t.Fatalf("read again within 5 s: %d", u)
	}
	// A Stop always reads.
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	eventually(t, 5*time.Second, "the read at Stop", func() bool { return contextOf(ts, id).Used == 2000 })
}

// Review Focus 3: a transcript that blocks when opened (a pipe here) never
// holds the tabs lock, so the tab and the server stay usable.
func TestBlockedTranscriptNeverHoldsTheTabsLock(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	fifo := filepath.Join(dir, "pipe.jsonl")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: dir, TranscriptPath: fifo})
	done := make(chan struct{})
	go func() {
		mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1", TranscriptPath: fifo})
		ts.List()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a Stop with an unreadable transcript held up the tabs")
	}
	if c := contextOf(ts, id); c != (claude.Context{}) {
		t.Fatalf("got %+v from a pipe", c)
	}
}

// lookCall makes the look call from tab caller with text, as inout look does.
func lookCall(t *testing.T, srv *Server, caller, text string) (string, string) {
	t.Helper()
	args, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		t.Fatal(err)
	}
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "look", Caller: caller, Args: args})
	if reply.Error != "" {
		return "", reply.Error
	}
	var got string
	if err := json.Unmarshal(reply.Data, &got); err != nil {
		t.Fatalf("the answer %s: %v", reply.Data, err)
	}
	return got, ""
}

// look is the tab's look line and whether Claude flagged it this turn.
func look(ts *Tabs, id string) (string, bool) {
	tab := ts.Get(id)
	if tab == nil || tab.Record.Claude == nil {
		return "", false
	}
	return tab.Record.Claude.Look, tab.Record.Claude.LookFlagged
}

// calling is the tab's look line while nobody has been to it since: after that it
// only counts as needing the user.
func calling(ts *Tabs, id string) string {
	if tab := ts.Get(id); tab != nil && tab.Record.Claude != nil && tab.Record.Claude.LookUnseen() {
		return tab.Record.Claude.Look
	}
	return ""
}

// lookServer is a server with one tab running sleep, and a window showing
// another tab.
func lookServer(t *testing.T) (*Server, *Tabs, string, string, *testClient) {
	t.Helper()
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	flagged, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	c := pipeClient(t, srv)
	c.hello()
	c.show(other.Record.ID, 80, 24, other.Record.ID)
	return srv, ts, flagged.Record.ID, other.Record.ID, c
}

// A look on a tab no window is on lights it up, and going to the tab shows
// the line and puts the tab out.
func TestLookFlagsATabNobodyIsOn(t *testing.T) {
	srv, ts, id, _, c := lookServer(t)
	got, fail := lookCall(t, srv, id, "Needs your OK to push")
	if fail != "" || got != "flagged" {
		t.Fatalf("look answered %q, %q", got, fail)
	}
	if line, flagged := look(ts, id); line != "Needs your OK to push" || !flagged {
		t.Fatalf("look %q, flagged %v", line, flagged)
	}
	c.next("the tabs with the look line", func(m protocol.Message) bool {
		if m.Type != protocol.TypeTabs {
			return false
		}
		for _, tab := range m.Tabs {
			if tab.ID == id && tab.Look == "Needs your OK to push" {
				return true
			}
		}
		return false
	})

	c.show(id, 80, 24, id)
	m := c.next("the note", isType(protocol.TypeNote))
	if m.Tab != id || m.Text != "Needs your OK to push" {
		t.Fatalf("note %+v", m)
	}
	eventually(t, 5*time.Second, "the look to be seen", func() bool { return calling(ts, id) == "" })
	if _, flagged := look(ts, id); !flagged {
		t.Fatal("going to the tab forgot that Claude flagged it this turn")
	}

	// Going back to it shows nothing again.
	c.show("", 80, 24)
	c.show(id, 80, 24, id)
	select {
	case m := <-c.msgs:
		if m.Type == protocol.TypeNote {
			t.Fatalf("a second note %+v", m)
		}
	case <-time.After(300 * time.Millisecond):
	}
}

// A look on the tab a window is on only shows the line there, in every
// window on it.
func TestLookOnTheTabYoureOnShowsTheNote(t *testing.T) {
	srv, ts, _, id, c := lookServer(t)
	c2 := pipeClient(t, srv)
	c2.hello()
	c2.show(id, 80, 24, id)
	c2.next("the second window's screen", isType(protocol.TypeScreen))
	got, fail := lookCall(t, srv, id, "Which region?")
	if fail != "" || got != "shown" {
		t.Fatalf("look answered %q, %q", got, fail)
	}
	for _, w := range []*testClient{c, c2} {
		m := w.next("the note", isType(protocol.TypeNote))
		if m.Tab != id || m.Text != "Which region?" {
			t.Fatalf("note %+v", m)
		}
	}
	if line, flagged := look(ts, id); line != "" || !flagged {
		t.Fatalf("look %q, flagged %v: want no line, flagged", line, flagged)
	}
}

// A window on a tab's float is on the tab.
func TestLookOnATabWhoseFloatShows(t *testing.T) {
	srv, ts, _, id, c := lookServer(t)
	f, err := ownedShell(ts, id, os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.show(f.Record.ID, 80, 24, id, f.Record.ID)
	if got, fail := lookCall(t, srv, id, "Over the float"); got != "shown" {
		t.Fatalf("look answered %q, %q", got, fail)
	}
	c.next("the note", func(m protocol.Message) bool { return m.Type == protocol.TypeNote && m.Tab == id })
}

// Claude in a plugin's space is in its tab: its look lights the tab up, shows to a
// window on the tab or the space, and is put out by going there.
func TestLookFromAFloat(t *testing.T) {
	srv, ts, id, _, c := lookServer(t)
	f, err := ts.OpenSpace(id, "fake", os.TempDir(), notesSpace, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, fail := lookCall(t, srv, f.Record.ID, "From the float"); fail != "" || got != "flagged" {
		t.Fatalf("look answered %q, %q", got, fail)
	}
	if line, flagged := look(ts, id); line != "From the float" || !flagged {
		t.Fatalf("the tab's look %q, flagged %v", line, flagged)
	}
	if line, _ := look(ts, f.Record.ID); line != "" {
		t.Fatalf("the float kept the look %q", line)
	}
	c.show(f.Record.ID, 80, 24, id, f.Record.ID)
	m := c.next("the note", isType(protocol.TypeNote))
	if m.Tab != id || m.Text != "From the float" {
		t.Fatalf("note %+v", m)
	}
	eventually(t, 5*time.Second, "the look to be seen", func() bool { return calling(ts, id) == "" })

	// Already there: only the note, for the tab.
	if got, _ := lookCall(t, srv, f.Record.ID, "Again"); got != "shown" {
		t.Fatalf("a look from the float A is on answered %q", got)
	}
	m = c.next("the second note", isType(protocol.TypeNote))
	if m.Tab != id || m.Text != "Again" {
		t.Fatalf("note %+v", m)
	}
}

func TestLookRefuses(t *testing.T) {
	srv, _, _, _, _ := lookServer(t)
	if _, fail := lookCall(t, srv, "", "hi"); fail == "" {
		t.Error("a look from no tab was taken")
	}
	if _, fail := lookCall(t, srv, "nope", "hi"); fail == "" {
		t.Error("a look from a tab that doesn't exist was taken")
	}
}

// Review Focus 4: whatever Claude sends is kept as one line of at most 200
// characters, the last "…" when it was cut.
func TestLookTextIsOneShortLine(t *testing.T) {
	srv, ts, id, _, _ := lookServer(t)
	cases := map[string]string{
		"  it said \"no\"\n\n   and 'stopped' 👨‍👩‍👧 \r\n ok \x00 ": "it said \"no\" and 'stopped' 👨‍👩‍👧 ok",
		// Other control characters would upset the tab bar's columns.
		"tabs\tand \x1b[31mcolour\x1b[m": "tabs and [31mcolour[m",
	}
	for in, want := range cases {
		lookCall(t, srv, id, in)
		if line, _ := look(ts, id); line != want {
			t.Errorf("look %q kept as %q, want %q", in, line, want)
		}
	}

	var b strings.Builder
	for b.Len() < 10<<10 {
		b.WriteString("Claude said \"stop\"\nthen ❤️ and 👨‍👩‍👧 again\x00 ")
	}
	lookCall(t, srv, id, b.String())
	line, _ := look(ts, id)
	if strings.ContainsAny(line, "\n\r\x00") || !strings.HasSuffix(line, "…") || !utf8.ValidString(line) {
		t.Fatalf("10 KB kept as %q", line)
	}
	if n := graphemes(line); n != 200 {
		t.Fatalf("10 KB kept as %d characters, want 200: %q", n, line)
	}
	if !strings.HasPrefix(line, "Claude said \"stop\" then ❤️ and 👨‍👩‍👧 again Claude said") {
		t.Fatalf("10 KB kept as %q", line)
	}
}

// graphemes counts the characters in s as the terminal shows them.
func graphemes(s string) int {
	n := 0
	for s != "" {
		c, _ := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		s = s[len(c):]
		n++
	}
	return n
}

// A prompt from A starts a new turn: Claude hasn't flagged it yet, but the
// line stays lit until A goes to the tab.
func TestLookStaysThroughAPrompt(t *testing.T) {
	srv, ts, id, _, _ := lookServer(t)
	pid := ts.Get(id).Term.ProgramPID()
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1"})
	if got, _ := lookCall(t, srv, id, "Pick one"); got != "flagged" {
		t.Fatalf("look answered %q", got)
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "go on"})
	if line, flagged := look(ts, id); line != "Pick one" || flagged {
		t.Fatalf("after a prompt look %q, flagged %v", line, flagged)
	}
}

// offerCall makes the offer call from tab caller, as inout offer does,
// returning the offer's id or the error.
func offerCall(t *testing.T, srv *Server, caller, path string, line int) (string, string) {
	t.Helper()
	args, err := json.Marshal(map[string]any{"path": path, "line": line})
	if err != nil {
		t.Fatal(err)
	}
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "offer", Caller: caller, Args: args})
	if reply.Error != "" {
		return "", reply.Error
	}
	var id string
	if err := json.Unmarshal(reply.Data, &id); err != nil || id == "" {
		t.Fatalf("the answer %s: %v", reply.Data, err)
	}
	return id, ""
}

// offerResult is what offer-result answers for id.
func offerResult(t *testing.T, srv *Server, id string) string {
	t.Helper()
	args, _ := json.Marshal(map[string]string{"id": id})
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "offer-result", Args: args})
	if reply.Error != "" {
		t.Fatalf("offer-result %s: %s", id, reply.Error)
	}
	var got string
	if err := json.Unmarshal(reply.Data, &got); err != nil {
		t.Fatalf("the answer %s: %v", reply.Data, err)
	}
	return got
}

// offerServer is a server whose view program is a stand-in nvim (it sleeps),
// with two tabs and a window on the first. It returns the server, the tabs,
// the two tab ids, the window, and a file to offer (by a path through a
// symlink, and as it really is).
func offerServer(t *testing.T) (srv *Server, ts *Tabs, first, second string, c *testClient, link, real string) {
	t.Helper()
	dir := setup(t)
	nvim := filepath.Join(dir, "nvim")
	if err := os.WriteFile(nvim, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ts = NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, View: []string{nvim, "-R"}, Edit: []string{nvim}})
	t.Cleanup(ts.CloseAll)
	srv = newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	var ids []string
	for range 2 {
		tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tab.Record.ID)
	}
	files := filepath.Join(dir, "files")
	os.Mkdir(files, 0o700)
	real = filepath.Join(files, "plan.md")
	if err := os.WriteFile(real, []byte("# plan\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	real, _ = filepath.EvalSymlinks(real) // /tmp is /private/tmp
	link = filepath.Join(dir, "plan-link.md")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	c = pipeClient(t, srv)
	c.hello()
	c.show(ids[0], 80, 24, ids[0])
	c.next("the first tab's screen", isType(protocol.TypeScreen))
	return srv, ts, ids[0], ids[1], c, link, real
}

// orderOf is the ids of the tabs that aren't floats, by order.
func orderOf(ts *Tabs) []string {
	var ids []string
	for _, tab := range ts.List() {
		if tab.Record.FloatOf == "" {
			ids = append(ids, tab.Record.ID)
		}
	}
	return ids
}

// An offer reaches the window on the tab; picking View opens the file in
// the view program at the line, in a tab right after the offering one, which
// the window that picked goes to.
func TestOfferThenViewOpensATabAfterIt(t *testing.T) {
	srv, ts, first, second, c, link, real := offerServer(t)
	id, fail := offerCall(t, srv, first, link, 12)
	if fail != "" {
		t.Fatalf("offer failed: %s", fail)
	}
	m := c.next("the offer", isType(protocol.TypeOffer))
	if m.Tab != first || m.ID != id || m.Path != real || m.Line != 12 {
		t.Fatalf("offer %+v, want tab %s id %s path %s line 12", m, first, id, real)
	}
	if got := offerResult(t, srv, id); got != "" {
		t.Fatalf("before a pick the result is %q", got)
	}
	tab := ts.Get(first)
	if f := tab.Record.Found; len(f) != 1 || f[0].ID != id || f[0].Path != real || f[0].Line != 12 || f[0].Picked != "" {
		t.Fatalf("found %+v", f)
	}

	c.send(protocol.Message{Type: protocol.TypePick, Tab: first, ID: id, Choice: "view"})
	eventually(t, 5*time.Second, "the result", func() bool { return offerResult(t, srv, id) == "viewed" })
	var opened string
	eventually(t, 5*time.Second, "the view tab", func() bool {
		order := orderOf(ts)
		if len(order) != 3 || order[0] != first || order[2] != second {
			return false
		}
		opened = order[1]
		return true
	})
	rec := ts.Get(opened).Record
	nvim := ts.cfg().View[0]
	if want := []string{nvim, "-R", "+12", real}; !slices.Equal(rec.Argv, want) || rec.Kind != "command" {
		t.Fatalf("the view tab runs %q (%s), want %q", rec.Argv, rec.Kind, want)
	}
	if rec.Cwd != filepath.Dir(real) {
		t.Fatalf("the view tab is in %s, want %s", rec.Cwd, filepath.Dir(real))
	}
	c.next("the window going to the view tab", func(m protocol.Message) bool {
		return m.Type == protocol.TypeScreen && m.Tab == opened && m.Focused == opened
	})
	if f := ts.Get(first).Record.Found; f[0].Picked != "viewed" {
		t.Fatalf("found %+v", f)
	}
}

// Copy and Don't open open nothing; Edit with no line runs the edit program
// on the path alone (last: the window goes to that tab).
func TestOfferEditCopyAndDontOpen(t *testing.T) {
	srv, ts, first, _, c, _, real := offerServer(t)
	for _, tc := range []struct{ choice, result string }{{"copy", "copied"}, {"no", "not opened"}, {"edit", "edited"}} {
		id, fail := offerCall(t, srv, first, real, 0)
		if fail != "" {
			t.Fatal(fail)
		}
		c.next("the offer", func(m protocol.Message) bool { return m.Type == protocol.TypeOffer && m.ID == id })
		before := len(orderOf(ts))
		c.send(protocol.Message{Type: protocol.TypePick, Tab: first, ID: id, Choice: tc.choice})
		eventually(t, 5*time.Second, tc.choice, func() bool { return offerResult(t, srv, id) == tc.result })
		if tc.choice != "edit" {
			time.Sleep(200 * time.Millisecond)
			if len(orderOf(ts)) != before {
				t.Fatalf("%s opened a tab", tc.choice)
			}
			continue
		}
		eventually(t, 5*time.Second, "the edit tab", func() bool { return len(orderOf(ts)) == before+1 })
		rec := ts.Get(orderOf(ts)[1]).Record
		if want := []string{ts.cfg().Edit[0], real}; !slices.Equal(rec.Argv, want) {
			t.Fatalf("the edit tab runs %q, want %q", rec.Argv, want)
		}
	}
}

// An offer from a Claude in a floating terminal is the float's tab's: it
// joins the tab's Found and the window on the tab shows it.
func TestOfferFromAFloat(t *testing.T) {
	srv, ts, first, _, c, _, real := offerServer(t)
	f, err := ownedShell(ts, first, os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, fail := offerCall(t, srv, f.Record.ID, real, 3)
	if fail != "" {
		t.Fatalf("offer failed: %s", fail)
	}
	m := c.next("the offer", isType(protocol.TypeOffer))
	if m.Tab != first || m.ID != id || m.Path != real || m.Line != 3 {
		t.Fatalf("offer %+v, want tab %s id %s", m, first, id)
	}
	if found := ts.Get(first).Record.Found; len(found) != 1 || found[0].ID != id {
		t.Fatalf("the tab's found %+v", found)
	}
	if found := ts.Get(f.Record.ID).Record.Found; len(found) != 0 {
		t.Fatalf("the float kept the offer %+v", found)
	}
}

func TestOfferRefuses(t *testing.T) {
	srv, _, first, _, _, link, _ := offerServer(t)
	missing := filepath.Join(filepath.Dir(link), "nope.md")
	if _, fail := offerCall(t, srv, first, missing, 0); fail != "no file at "+missing {
		t.Errorf("a missing file: %q", fail)
	}
	dir := filepath.Dir(link)
	if _, fail := offerCall(t, srv, first, dir, 0); fail != "no file at "+dir {
		t.Errorf("a folder: %q", fail)
	}
	if _, fail := offerCall(t, srv, "", link, 0); fail == "" {
		t.Error("an offer from no tab was taken")
	}
	if _, fail := offerCall(t, srv, "nope", link, 0); fail == "" {
		t.Error("an offer from a tab that doesn't exist was taken")
	}
	args, _ := json.Marshal(map[string]string{"id": "nope"})
	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "offer-result", Args: args}); reply.Error == "" {
		t.Error("offer-result of an offer that doesn't exist answered")
	}
}

// A tab keeps its last 10 found files, newest last, and the tab list says
// how many wait and which A hasn't acted on.
func TestFoundKeepsTen(t *testing.T) {
	srv, ts, first, _, c, _, real := offerServer(t)
	var ids []string
	for range 12 {
		id, fail := offerCall(t, srv, first, real, len(ids)+1)
		if fail != "" {
			t.Fatal(fail)
		}
		ids = append(ids, id)
	}
	found := ts.Get(first).Record.Found
	if len(found) != 10 || found[0].ID != ids[2] || found[9].ID != ids[11] {
		t.Fatalf("found keeps %d, from %s to %s; want 10 from %s to %s", len(found), found[0].ID, found[len(found)-1].ID, ids[2], ids[11])
	}
	c.next("the tabs with ten found", func(m protocol.Message) bool {
		for _, tab := range m.Tabs {
			if tab.ID == first && tab.Offering && tab.Found == 10 && len(tab.FoundItems) == 10 && tab.FoundItems[9].ID == ids[11] {
				return true
			}
		}
		return false
	})
	// The oldest offer has gone, so it has no result to give.
	args, _ := json.Marshal(map[string]string{"id": ids[0]})
	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "offer-result", Args: args}); reply.Error == "" {
		t.Error("an offer dropped from Found still answers")
	}

	// Picking every one: "not opened" still counts as not acted on.
	for i, id := range ids[2:] {
		choice := "copy"
		if i < 3 {
			choice = "no"
		}
		c.send(protocol.Message{Type: protocol.TypePick, Tab: first, ID: id, Choice: choice})
	}
	c.next("the tabs with three not opened", func(m protocol.Message) bool {
		for _, tab := range m.Tabs {
			if tab.ID == first && !tab.Offering && tab.Found == 3 {
				return true
			}
		}
		return false
	})
}

// Review Focus 5: two windows on the tab both get the offer; the first pick
// wins, the other window is told so its pop-up closes, a later pick there
// changes nothing, and inout offer prints the first pick.
func TestOfferTwoWindowsFirstPickWins(t *testing.T) {
	dir := setup(t)
	t.Setenv("INOUT_SOCKET", "")
	runServer(t, dir)
	c1 := dial(t)
	c1.hello()
	id := c1.newTab("command", "sleep", "60")
	c2 := dial(t)
	c2.hello()
	callsFrom(t, programOf(t, id))
	c1.show(id, 80, 24, id)
	c2.show(id, 80, 24, id)
	c1.next("window 1's screen", isType(protocol.TypeScreen))
	c2.next("window 2's screen", isType(protocol.TypeScreen))
	file := filepath.Join(dir, "notes.md")
	os.WriteFile(file, []byte("x"), 0o600)

	t.Setenv("INOUT_OFFER_WAIT", "5")
	var out, errOut strings.Builder
	done := make(chan int)
	go func() {
		done <- cli.Offer([]string{file}, &out, &errOut, func(k string) string {
			if k == "INOUT_TAB_ID" {
				return id
			}
			return os.Getenv(k)
		})
	}()
	o1 := c1.next("window 1's offer", isType(protocol.TypeOffer))
	o2 := c2.next("window 2's offer", isType(protocol.TypeOffer))
	if o1.ID == "" || o1.ID != o2.ID || o1.Tab != id || o2.Tab != id {
		t.Fatalf("offers %+v and %+v", o1, o2)
	}
	c1.send(protocol.Message{Type: protocol.TypePick, Tab: id, ID: o1.ID, Choice: "copy"})
	p := c2.next("the pick that closes window 2's pop-up", isType(protocol.TypePick))
	if p.ID != o1.ID || p.Tab != id || p.Choice != "copy" {
		t.Fatalf("pick %+v", p)
	}
	c2.send(protocol.Message{Type: protocol.TypePick, Tab: id, ID: o2.ID, Choice: "no"})
	select {
	case code := <-done:
		if code != 0 || out.String() != "copied\n" {
			t.Fatalf("inout offer exit %d, stdout %q, stderr %q", code, out.String(), errOut.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("inout offer didn't finish")
	}
	time.Sleep(200 * time.Millisecond) // the late pick, had it counted
	var got string
	if err := inout.Call(context.Background(), "offer-result", "", map[string]string{"id": o1.ID}, &got); err != nil || got != "copied" {
		t.Fatalf("after the late pick the result is %q, %v", got, err)
	}
}

// An offer waiting when the server restarts is still waiting after it, and
// a window going to the tab is offered it again.
func TestOffersSurviveRestart(t *testing.T) {
	dir := setup(t)
	t.Setenv("INOUT_SOCKET", "")
	r := runServer(t, dir)
	c := dial(t)
	c.hello()
	id := c.newTab("command", "sleep", "60")
	callsFrom(t, programOf(t, id))
	file := filepath.Join(dir, "notes.md")
	os.WriteFile(file, []byte("x"), 0o600)
	real, _ := filepath.EvalSymlinks(file)
	var offer string
	if err := inout.Call(context.Background(), "offer", id, map[string]any{"path": file, "line": 3}, &offer); err != nil {
		t.Fatal(err)
	}
	c.next("the tabs with the offer", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && len(m.Tabs) == 1 && m.Tabs[0].Offering
	})
	time.Sleep(saveDelay + 200*time.Millisecond)
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, r)

	runServer(t, dir)
	asTheUser()
	c = dial(t)
	tabs := c.helloRestored(id)
	if len(tabs) != 1 || !tabs[0].Offering || tabs[0].Found != 1 || len(tabs[0].FoundItems) != 1 || tabs[0].FoundItems[0].Path != real {
		t.Fatalf("after the restart %+v", tabs)
	}
	c.show(id, 80, 24, id)
	m := c.next("the offer again", isType(protocol.TypeOffer))
	if m.ID != offer || m.Path != real || m.Line != 3 {
		t.Fatalf("offer %+v", m)
	}
	c.send(protocol.Message{Type: protocol.TypePick, Tab: id, ID: offer, Choice: "no"})
	eventually(t, 5*time.Second, "not opened", func() bool {
		var got string
		inout.Call(context.Background(), "offer-result", "", map[string]string{"id": offer}, &got)
		return got == "not opened"
	})
}

// promptTab is a tab running a script that prints first lines, waits for
// <dir>/go, then prints then lines and sleeps. It returns the tab's id and
// the script's pid (the tab's program).
func promptTab(t *testing.T, ts *Tabs, dir string, first, then int) (string, int) {
	t.Helper()
	body := fmt.Sprintf("seq 1 %d; while [ ! -f %s ]; do sleep 0.05; done; seq 1 %d; exec sleep 60",
		first, filepath.Join(dir, "go"), then)
	tab, err := ts.New("command", dir, "", []string{"/bin/sh", pidScript(t, dir, "prompts", body)})
	if err != nil {
		t.Fatal(err)
	}
	return tab.Record.ID, scriptPID(t, dir, "prompts")
}

// prompts is tab id's Claude's prompt lines.
func prompts(ts *Tabs, id string) []int {
	if c := ts.Get(id).Record.Claude; c != nil {
		return c.Prompts
	}
	return nil
}

func TestPromptLinesAreRecorded(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id, pid := promptTab(t, ts, dir, 100, 300)
	term := ts.Get(id).Term
	eventually(t, 10*time.Second, "100 lines printed", func() bool { return term.CursorLine() == 100 })
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "one"})
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "300 more lines printed", func() bool { return term.CursorLine() == 400 })
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "two"})
	if got := prompts(ts, id); !reflect.DeepEqual(got, []int{100, 400}) {
		t.Fatalf("prompt lines %v, want [100 400]", got)
	}
	// A tool or a Stop records no line.
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	if got := prompts(ts, id); len(got) != 2 {
		t.Fatalf("after Stop %v", got)
	}
	for _, info := range listMessage(ts.List(), "").Tabs {
		if info.ID == id && !reflect.DeepEqual(info.Prompts, []int{100, 400}) {
			t.Fatalf("sent as %v", info.Prompts)
		}
	}
}

func TestPromptLineDroppedWithItsHistory(t *testing.T) {
	dir := setup(t)
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 50})
	t.Cleanup(ts.CloseAll)
	id, pid := promptTab(t, ts, dir, 10, 200)
	term := ts.Get(id).Term
	eventually(t, 10*time.Second, "10 lines printed", func() bool { return term.CursorLine() == 10 })
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "one"})
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "200 more lines printed", func() bool { return term.CursorLine() == 210 })
	if v := term.View(); v.Dropped <= 10 {
		t.Fatalf("only %d lines dropped", v.Dropped)
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "two"})
	if got := prompts(ts, id); !reflect.DeepEqual(got, []int{210}) {
		t.Fatalf("prompt lines %v, want [210]", got)
	}
}

func TestPromptLinesKeepTheLast200(t *testing.T) {
	r := store.TabRecord{}
	var lines []int
	for i := range 205 {
		lines = append(lines, i)
	}
	r.Claude = &claude.Session{Prompts: lines}
	got := keepPrompt(r.Claude.Prompts, 999, 0)
	if len(got) != promptsKept || got[0] != 6 || got[len(got)-1] != 999 {
		t.Fatalf("kept %d, first %d, last %d", len(got), got[0], got[len(got)-1])
	}
}

// A Claude in a float prints into the float's terminal, so its prompt lines
// are the float's, read from the float's terminal.
func TestPromptLineFromAFloat(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id, _ := promptTab(t, ts, dir, 100, 0)
	eventually(t, 10*time.Second, "100 lines printed", func() bool { return ts.Get(id).Term.CursorLine() == 100 })
	f, err := ownedShell(ts, id, dir)
	if err != nil {
		t.Fatal(err)
	}
	fid := f.Record.ID
	typeInShell(t, ts, fid, "seq 1 30")
	eventually(t, 10*time.Second, "the float's output", func() bool { return ts.Get(fid).Term.CursorLine() >= 31 })
	line := ts.Get(fid).Term.CursorLine()
	mustTake(t, ts, fid, f.Term.ProgramPID(), claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "hi"})
	if got := prompts(ts, fid); !reflect.DeepEqual(got, []int{line}) {
		t.Fatalf("the float's prompt lines %v, want [%d]", got, line)
	}
	if got := prompts(ts, id); got != nil {
		t.Fatalf("the tab under the float got %v", got)
	}
}

// A reconnect gives the tab a new terminal, whose line numbers start again
// from what the holder replays, so the prompt lines numbered against the old
// one go rather than point at other lines.
func TestReconnectForgetsPromptLines(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	id, pid := promptTab(t, ts, dir, 100, 0)
	eventually(t, 10*time.Second, "100 lines printed", func() bool { return ts.Get(id).Term.CursorLine() == 100 })
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "one"})
	if got := prompts(ts, id); !reflect.DeepEqual(got, []int{100}) {
		t.Fatalf("prompt lines %v", got)
	}
	nc, err := net.Dial("unix", paths.HolderSocket(id))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	eventually(t, 5*time.Second, "the reconnect to finish", func() bool { return ts.Get(id).Gen == 1 })
	r := ts.Get(id).Record
	if r.Claude == nil || r.Claude.PID != pid {
		t.Fatalf("the reconnect lost the Claude: %+v", r.Claude)
	}
	if got := prompts(ts, id); got != nil {
		t.Fatalf("prompt lines kept across a new terminal: %v", got)
	}
}
