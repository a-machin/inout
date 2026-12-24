package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/shellmarks"
	"github.com/AaronMachin/inout/internal/store"
)

func TestRanInShell(t *testing.T) {
	r := store.TabRecord{Kind: "shell", RanBefore: "make"}
	start := shellmarks.Run{Words: "npm test --token hunter2", Started: 1000}
	if !ranInShell(&r, start) || *r.Ran != (protocol.ShellRun{Command: "npm test …", Started: 1000}) {
		t.Fatalf("started as %+v", r.Ran)
	}
	if r.LastRan != "npm test …" || r.RanBefore != "" {
		t.Errorf("last ran %q, before %q", r.LastRan, r.RanBefore)
	}
	if ranInShell(&r, start) {
		t.Error("the same again is a change")
	}
	// A server that attached after the start was gone from the saved output.
	was := r.Ran
	end := shellmarks.Run{Started: 1000, Ended: true, Exit: 1, Took: 2500}
	if !ranInShell(&r, end) || *r.Ran != (protocol.ShellRun{Command: "npm test …", Started: 1000, Ended: true, Exit: 1, Took: 2500}) {
		t.Errorf("ended as %+v", r.Ran)
	}
	if was.Ended {
		t.Error("the run there was changed, not replaced")
	}
	// A name the shell doesn't know may be a password: nothing is kept of it.
	if !ranInShell(&r, shellmarks.Run{Started: 2000, Ended: true, Exit: 127}) || r.Ran.Command != "" || r.LastRan != "npm test …" {
		t.Errorf("unknown: %+v, last ran %q", r.Ran, r.LastRan)
	}
	if !ranInShell(&r, shellmarks.Run{}) || r.Ran != nil || ranInShell(&r, shellmarks.Run{}) {
		t.Errorf("exec left %+v", r.Ran)
	}
}

// A Claude started in a shell can die without a word. The shell's mark comes
// while the tab is still a Claude's, and it's a shell again some seconds later.
func TestAClaudeThatDiedInAShellIsntStillRunning(t *testing.T) {
	r := store.TabRecord{Kind: "shell"}
	ranInShell(&r, shellmarks.Run{Words: "claude", Started: 1000})
	r.Kind = "claude"
	if shownRun(r) != nil {
		t.Error("a Claude's row has a shell's command")
	}
	ranInShell(&r, shellmarks.Run{Words: "claude", Started: 1000, Ended: true, Exit: 137, Took: 5000})
	r.Kind = "shell"
	if run := shownRun(r); run == nil || !run.Ended || run.Exit != 137 || r.LastRan != "claude" {
		t.Errorf("%+v, last ran %q", run, r.LastRan)
	}
}

func TestShellFree(t *testing.T) {
	prompt, running := store.Modes{BracketedPaste: true}, store.Modes{}
	for name, c := range map[string]struct {
		args []string
		m    store.Modes
		want bool
	}{
		"at its prompt":        {[]string{"-zsh"}, prompt, true},
		"waiting in the shell": {[]string{"/bin/zsh", "-l"}, running, false},
		"sh in its place":      {[]string{"sh"}, running, true},
		"not known":            {nil, running, false},
	} {
		if got := shellFree(c.args, c.m); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A command whose end is never marked isn't running for ever.
func TestAnUnmarkedEndIsNoticed(t *testing.T) {
	e := &entry{tab: Tab{Record: store.TabRecord{Kind: "shell", Ran: &protocol.ShellRun{Command: "reload", Started: 1000}}}}
	for i, look := range []struct{ free, over bool }{{true, false}, {false, false}, {true, false}, {true, true}} {
		if got := e.ranIdleLocked(look.free); got != look.over {
			t.Errorf("look %d: %v, want %v", i, got, look.over)
		}
	}
	e.tab.Record.Ran = &protocol.ShellRun{Command: "make", Started: 1000, Ended: true}
	for range 3 {
		if e.ranIdleLocked(true) {
			t.Error("a result was taken away")
		}
	}
}

func TestShellEnvIsOnlyForZsh(t *testing.T) {
	dir := setup(t)
	own := filepath.Join(dir, "own")
	t.Setenv("ZDOTDIR", own)
	zsh := store.TabRecord{Kind: "shell", Argv: []string{"/bin/zsh", "-l"}}
	if got, want := strings.Join(shellEnv(zsh), " "), "ZDOTDIR="+paths.Zsh()+" INOUT_ZDOTDIR="+own; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	file := filepath.Join(paths.Zsh(), ".zshenv")
	if err := os.WriteFile(file, []byte("an older build's"), 0o600); err != nil {
		t.Fatal(err)
	}
	shellEnv(zsh)
	if b, _ := os.ReadFile(file); string(b) != string(shellmarks.Zshenv) {
		t.Errorf("the file is still\n%s", b)
	}
	os.Unsetenv("ZDOTDIR") // t.Setenv puts it back
	if got := shellEnv(zsh); len(got) != 1 {
		t.Errorf("with none before: %q", got)
	}
	for name, r := range map[string]store.TabRecord{
		"sh":            {Kind: "shell", Argv: []string{"/bin/sh", "-l"}},
		"bash":          {Kind: "shell", Argv: []string{"/bin/bash", "-l"}},
		"zsh -c":        {Kind: "shell", Argv: []string{"/bin/zsh", "-c", "make"}},
		"a command":     {Kind: "command", Argv: []string{"/bin/zsh"}},
		"its own files": {Kind: "shell", Argv: []string{"/bin/zsh"}, Env: []string{"ZDOTDIR=/x"}},
	} {
		if got := shellEnv(r); got != nil {
			t.Errorf("%s: %q", name, got)
		}
	}
	if err := os.RemoveAll(paths.Zsh()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.Zsh(), nil, 0o600); err != nil { // a file where the folder goes
		t.Fatal(err)
	}
	if got := shellEnv(zsh); got != nil {
		t.Errorf("with no file to read: %q", got)
	}
}

// A zsh says how each command ended. The marks aren't in its text, a secret
// isn't in any file, and another server knows it all when it takes over.
func TestAShellSaysHowItsCommandEnded(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("no zsh here")
	}
	dir := setup(t)
	t.Setenv("HOME", dir)
	if err := os.WriteFile(filepath.Join(dir, ".zshrc"), []byte("PROMPT='ready> '\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ts := newTabs(t)
	tab, err := ts.add(store.TabRecord{ID: newID(), Kind: "shell", Cwd: dir, Argv: []string{zsh, "-l"}}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	ran := func(ts *Tabs) protocol.ShellRun {
		if r := ts.Get(id).Record.Ran; r != nil {
			return *r
		}
		return protocol.ShellRun{}
	}
	typeLine := func(line string) {
		ts.Get(id).Term.Paste(line)
		ts.Get(id).Term.SendKey(uv.Key{Code: uv.KeyEnter})
		ts.setDraft(id, false) // as the server does for a key
	}
	eventually(t, busy, "the prompt", func() bool { return strings.Contains(lastLines(ts.Get(id).Term, 24), "ready>") })
	if r := ran(ts); r != (protocol.ShellRun{}) {
		t.Fatalf("before anything ran: %+v", r)
	}

	typeLine("true one hunter2")
	eventually(t, busy, "true to end", func() bool { r := ran(ts); return r.Ended && r.Exit == 0 && r.Command == "true one …" })
	typeLine("(exit 3)")
	eventually(t, busy, "a failure", func() bool { r := ran(ts); return r.Ended && r.Exit == 3 && r.Command == "" })
	typeLine("sleep 600")
	eventually(t, busy, "sleep to start", func() bool { r := ran(ts); return !r.Ended && r.Command == "sleep …" })
	if r := ran(ts); time.Since(time.UnixMilli(r.Started)) > busy {
		t.Errorf("it started at %d", r.Started)
	}
	if text := lastLines(ts.Get(id).Term, 24); strings.Contains(text, "133;") || strings.Contains(text, "inout=") {
		t.Errorf("the marks show:\n%s", text)
	}
	savedSoon(t, "the run", func(r []store.TabRecord) bool {
		return len(r) == 1 && r[0].Ran != nil && r[0].Ran.Command == "sleep …" && r[0].LastRan == "sleep …"
	})
	if b, err := os.ReadFile(paths.Tabs()); err != nil || strings.Contains(string(b), "hunter2") || strings.Contains(string(b), "sleep 600") {
		t.Errorf("tabs.json: %v\n%s", err, b)
	}

	started := ran(ts).Started
	ts.DetachAll()
	ts = newTabs(t)
	Start(ts, saved(t))
	eventually(t, busy, "the next server to know", func() bool { r := ran(ts); return r.Command == "sleep …" && r.Started == started && !r.Ended })
	ts.Get(id).Term.SendKey(uv.Key{Code: 'c', Mod: uv.ModCtrl})
	eventually(t, busy, "sleep to be stopped", func() bool { r := ran(ts); return r.Ended && r.Exit == 130 && r.Started == started })
}
