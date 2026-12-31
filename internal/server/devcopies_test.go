package server

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
)

// callAs makes call op as tab from, by its program.
func (w *devWorld) callAs(op, from string, args any) (any, error) {
	w.t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		w.t.Fatal(err)
	}
	pid := w.pid
	if tab := w.ts.Get(from); pid == 0 && tab != nil && tab.Term != nil {
		pid = tab.Term.ProgramPID()
	}
	return w.srv.run(protocol.Message{Op: op, Caller: from, Args: raw, PID: pid})
}

func (w *devWorld) known(from string) []devservers.Known {
	w.t.Helper()
	got, err := w.callAs("dev-running", from, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	return got.([]devservers.Known)
}

func (w *devWorld) worktree() string {
	w.t.Helper()
	dir := filepath.Join(w.t.TempDir(), "recipe-photos")
	if out, err := exec.Command("git", "-C", w.repo, "worktree", "add", "-q", "-b", "photos", dir).CombinedOutput(); err != nil {
		w.t.Fatalf("%v: %s", err, out)
	}
	return dir
}

// The brief's: a session that runs the server's own command in a tab while the
// server is up starts no second copy.
func TestASessionsOwnCommandStartsNoSecondCopy(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	argv := w.entry().Command
	line := strings.Join(argv, " ")
	photos := w.worktree()

	if got := w.known(w.b); got != nil {
		t.Fatalf("with none running it's compared with %+v", got)
	}
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.isUp(w.a)
	if k, in := devservers.Typed("cd "+photos+" && "+line, w.repo, w.known(w.b)); k.Name != "web" || in != photos {
		t.Errorf("typed in another worktree it's %q in %s", k.Name, in)
	}

	tabs := len(w.ts.List())
	for _, cwd := range []string{w.repo, photos} {
		_, err := w.callAs("new-tab", w.b, newTabArgs{Kind: "command", Argv: argv, Cwd: cwd})
		if err == nil || !strings.Contains(err.Error(), "web is running already") || !strings.Contains(err.Error(), "http://localhost") {
			t.Errorf("a tab with it in %s: %v", cwd, err)
		}
	}
	if n := len(w.ts.List()); n != tabs {
		t.Errorf("%d tabs, and there were %d", n, tabs)
	}

	shell, err := w.ts.Open(w.b, Opening{Kind: "shell", Cwd: photos})
	if err != nil {
		t.Fatal(err)
	}
	type sent struct {
		ID    string `json:"id"`
		Text  string `json:"text"`
		Enter bool   `json:"enter"`
	}
	if _, err := w.callAs("send-tab", w.b, sent{shell.Record.ID, line, true}); err == nil || !strings.Contains(err.Error(), "web is running already") {
		t.Errorf("typed in a shell: %v", err)
	}
	// The folder is the command's, wherever the shell is.
	if err := w.srv.noDevCopyTyped(w.b, 0, shell.Record.ID, "cd "+w.repo+" && "+line, true); err == nil || !strings.Contains(err.Error(), "Use that one") {
		t.Errorf("typed for the server's own checkout: %v", err)
	}
	if err := w.srv.noDevCopyTyped(w.b, 0, shell.Record.ID, line, true); err == nil || !strings.Contains(err.Error(), "isn't the checkout your command is for") {
		t.Errorf("typed for another: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if n := w.started(); n != 1 {
		t.Errorf("%d copies were started", n)
	}
	if r, _ := w.srv.dev.run(w.project, "web"); len(r.Users) != 2 {
		t.Errorf("used by %v, and the session told of it uses it too", r.Users)
	}

	// Something else is let through, and so is one it asks for by name.
	if _, err := w.callAs("send-tab", w.b, sent{shell.Record.ID, "echo hello", true}); err != nil && strings.Contains(err.Error(), "running already") {
		t.Errorf("another command: %v", err)
	}
	if err := w.srv.noDevCopyTyped(w.b, 0, shell.Record.ID, ownCopy+" "+line, true); err != nil {
		t.Errorf("one it needs of its own: %v", err)
	}
	if err := w.srv.noDevCopyTyped(w.b, 0, shell.Record.ID, line, false); err != nil {
		t.Errorf("left for the user to send: %v", err)
	}

	w.must("dev-stop", w.a, devArgs{Name: "web"})
	if got := w.known(w.b); got != nil {
		t.Errorf("once stopped it's compared with %+v", got)
	}
}

func TestWhatASessionIsToldOfTheRunningCopy(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	photos := w.worktree()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.isUp(w.a)
	say := func(from, cwd string) string {
		t.Helper()
		got, err := w.callAs("dev-copy", from, devArgs{Name: "web", Cwd: cwd})
		if err != nil {
			t.Fatal(err)
		}
		return got.(devReply).Text
	}
	has := func(what, text string, words ...string) {
		t.Helper()
		for _, word := range words {
			if !strings.Contains(text, word) {
				t.Errorf("%s: no %q in %q", what, word, text)
			}
		}
	}
	same := say(w.b, w.repo)
	has("the same checkout", same, "before any of it ran", "Use that one, or `inout dev restart web`", "(branch recipe, started at ")
	other := say(w.b, photos)
	has("another worktree", other, "isn't the checkout your command is for", "inout dev restart web", "once the user agrees, as 1 other is using it", ownCopy)

	w.srv.spend.Set(spend.Low)
	has("on low, the same checkout", say(w.b, w.repo), "http://localhost", "inout dev restart web", ownCopy)
	short := say(w.b, photos)
	has("on low", short, "http://localhost", "inout dev restart web", ownCopy)
	if len(short) >= len(other) || w.known(w.b) == nil {
		t.Errorf("on low it's stopped the same, in fewer words: %q", short)
	}

	off := w.ts.cfg()
	off.StopServerCopies = false
	w.ts.setSettings(off)
	if got := w.known(w.b); got != nil {
		t.Errorf("turned off, it's compared with %+v", got)
	}
}

// What the user types in a shell of theirs is never stopped.
func TestTheUsersOwnCopyIsLetThrough(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.isUp(w.a)
	mine := w.usersShell()
	pid := w.ts.Get(mine).Term.ProgramPID()
	if err := w.srv.noDevCopyOpened(mine, pid, w.entry().Command, w.repo); err != nil {
		t.Errorf("the user's: %v", err)
	}
	if err := w.srv.noDevCopyOpened(w.b, w.ts.Get(w.b).Term.ProgramPID(), w.entry().Command, w.repo); err == nil {
		t.Error("a session's is let through")
	}
}

// One that has stopped since the command was compared is no reason to stop it.
func TestACopyIsLetThroughOnceTheServerHasStopped(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.isUp(w.a)
	w.must("dev-stop", w.a, devArgs{Name: "web"})
	got, err := w.callAs("dev-copy", w.b, devArgs{Name: "web", Cwd: w.repo})
	if err != nil || got.(devReply).Text != "" {
		t.Errorf("said %+v, %v", got, err)
	}
}

// What the spend list says of its length holds for the longest there can be.
func TestWhatASessionIsToldOfACopyIsShort(t *testing.T) {
	for _, long := range []string{strings.Repeat("recipe-photos/", 20), strings.Repeat("é", 70), strings.Repeat("🥨", 70), "it's " + strings.Repeat("a b", 40)} {
		copyTextIsShort(t, long)
	}
}

func copyTextIsShort(t *testing.T, long string) {
	t.Helper()
	for i, state := range []string{devUp, devStarting, devSilent, devUnsure, devUp, devStarting, devSilent, devUnsure, devUnsure} {
		c := devCopyText{noCheckout: i == 8, name: strings.Repeat("w", 24), state: state, at: strings.Repeat("a", 36), from: long, branch: long, commit: "1a2b3c4", elsewhere: i < 4, others: 12}
		if n := len(c.full()); n > 600 {
			t.Errorf("%s: %d characters, over 150 tokens: %s", state, n, c.full())
		}
		if n := len(c.short()); n > 200 {
			t.Errorf("%s: %d characters, over 50 tokens on low: %s", state, n, c.short())
		}
	}
}

// A shell's folder is the one it's in as the text is sent, and what another
// program there does with it isn't InOut's to say.
func TestOnlyWhatAShellRunsIsACopy(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.isUp(w.a)
	line := strings.Join(w.entry().Command, " ")
	shell, err := w.ts.Open(w.b, Opening{Kind: "shell", Cwd: w.repo})
	if err != nil {
		t.Fatal(err)
	}
	id := shell.Record.ID
	refused := func() bool { return w.srv.noDevCopyTyped(w.b, 0, id, line, true) != nil }
	eventually(t, busy, "the shell's own copy to be refused", refused)
	if _, err := w.srv.sendFor(w.b, w.b, id, "cd /", true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // less than an answer about its folder is kept
	if refused() {
		t.Error("refused in a folder it has just left for")
	}
	if _, err := w.srv.sendFor(w.b, w.b, id, "cd "+w.repo+"; sleep 60", true); err != nil {
		t.Fatal(err)
	}
	eventually(t, busy, "what's typed at another program to be let through", func() bool { return !refused() })
}
