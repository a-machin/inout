package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
)

// A command the user typed in a shell of their own is left to ask there, as it
// always did. A session's, or one in a shell a session opened or typed into, is
// asked about in the window.
func TestAskIsLeftToTheUsersOwnShell(t *testing.T) {
	srv, ts, ids, _, _ := askServer(t)
	open := func(opener string, o Opening) string {
		t.Helper()
		tab, err := ts.Open(opener, o)
		if err != nil {
			t.Fatal(err)
		}
		return tab.Record.ID
	}
	own, helper := open("", Opening{Kind: "shell", Cwd: t.TempDir()}), open(ids["agent"], Opening{Kind: "shell", Cwd: t.TempDir()})
	pid := func(id string) int { return ts.Get(id).Term.ProgramPID() }
	ts.mu.Lock()
	ts.tabs[ids["agent"]].tab.Record.Kind = "claude"
	ts.mu.Unlock()
	mine := []string{paths.ConfigDir()}
	enter := uv.Key{Code: uv.KeyEnter}
	// What a session types waits its turn: this is once it has been.
	typed := func(text string, enter bool) error {
		err := srv.typeInto(own, text, enter)
		srv.holdInput(own)()
		return err
	}
	check := func(what string, want bool, pid int, claimed string, changes []string) {
		t.Helper()
		if got := srv.usersOwn(pid, claimed, changes); got != want {
			t.Errorf("%s: the user's own is %v", what, got)
		}
	}
	check("a shell the user opened", true, pid(own), own, mine)
	check("a session's own tab", false, pid(ids["agent"]), ids["agent"], mine)
	check("a shell a session opened", false, pid(helper), helper, mine)
	check("one that says it's in the user's shell", false, pid(helper), own, mine)
	check("a program left behind by a session", false, os.Getpid(), ids["agent"], mine)
	check("a program outside InOut", true, os.Getpid(), "", mine)
	check("nothing said about what it changes", false, pid(helper), helper, nil)

	// Enter pressed there by the user is theirs, whoever opened it or not.
	if err := typed("echo hello", true); err != nil {
		t.Fatal(err)
	}
	check("a line a session sent to the user's shell", false, pid(own), own, mine)
	pressed := func() bool {
		srv.keyTyped(own, uv.Key{Code: 'l', Text: "l"})
		srv.keyTyped(own, enter)
		return srv.usersOwn(pid(own), own, mine)
	}
	eventually(t, busy, "the user's enter at the prompt makes it theirs", pressed)
	if err := typed("echo one\necho two", false); err != nil {
		t.Fatal(err)
	}
	check("two lines sent without enter", false, pid(own), own, mine)
	eventually(t, busy, "it's theirs again", pressed)

	// "Press enter to go on" is still the session's line.
	if err := typed("\nread answer", true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	srv.keyTyped(own, enter)
	check("a bare enter that a session's line waits for", false, pid(own), own, mine)
	if err := typed("x", true); err != nil {
		t.Fatal(err)
	}

	// In a shell a session began there, what the user types is theirs.
	if err := typed("/bin/sh -i", true); err != nil {
		t.Fatal(err)
	}
	eventually(t, busy, "what they type in an inner shell is theirs", pressed)
	if err := typed("\nexit", true); err != nil {
		t.Fatal(err)
	}
	eventually(t, busy, "the inner shell has gone", func() bool { return shellAtPrompt(ts.Get(own).Record, ts.Get(own).Term) })

	// An enter while the session's line still runs doesn't make that theirs.
	if err := typed("\nsleep 60", true); err != nil {
		t.Fatal(err)
	}
	eventually(t, busy, "the line is running", func() bool { return slices.Contains(proc.Args(proc.Front(pid(own))), "sleep") })
	srv.keyTyped(own, uv.Key{Code: 'l', Text: "l"})
	srv.keyTyped(own, enter)
	check("enter during a session's line", false, pid(own), own, mine)
	if saved, _ := json.Marshal(ts.Get(own).Record); !strings.Contains(string(saved), `"sent":true`) {
		t.Errorf("a restart would forget whose line it is: %s", saved)
	}
	check("a tab that's gone, or not back yet", false, os.Getpid(), "gone", mine)

	// Another InOut's folders, as in a test or a throwaway one.
	other := t.TempDir()
	check("a session changing another InOut", true, pid(ids["agent"]), ids["agent"], []string{other})
	link := filepath.Join(t.TempDir(), "link")
	if err := os.MkdirAll(paths.ConfigDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(paths.ConfigDir(), link); err != nil {
		t.Fatal(err)
	}
	check("this InOut's folder by another name", false, pid(helper), helper, []string{other, link})
}

// The ask call says so, with no question put to anyone.
func TestAskAnswersOwn(t *testing.T) {
	srv, ts, _, _, _ := askServer(t)
	tab, err := ts.Open("", Opening{Kind: "shell", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for own, want := range map[bool]string{true: askOwn, false: ""} {
		raw, _ := json.Marshal(questionArgs{Title: "Load it?", Yes: "load it", Own: own, Changes: []string{paths.ConfigDir()}})
		if got, _ := srv.ask(protocol.Message{Args: raw}, tab.Term.ProgramPID(), nil); got != want {
			t.Errorf("own %v: %q", own, got)
		}
	}
}

// An agent the user started in their own shell is one too, though InOut has
// heard nothing from it.
func TestAskKnowsAnAgentThatHasSaidNothing(t *testing.T) {
	srv, ts, _, _, _ := askServer(t)
	tab, err := ts.Open("", Opening{Kind: "shell", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	codex, at := filepath.Join(dir, "codex"), filepath.Join(dir, "pid")
	if err := os.WriteFile(codex, []byte("#!/bin/sh\nsleep 60 &\necho $! > "+at+"\nwait\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	srv.typeInto(tab.Record.ID, codex, true)
	srv.tabs.sent(tab.Record.ID, false) // as if the user had typed it
	var pid int
	eventually(t, busy, "it's running", func() bool {
		data, _ := os.ReadFile(at)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		return pid > 0
	})
	if srv.usersOwn(pid, tab.Record.ID, []string{paths.ConfigDir()}) {
		t.Error("what an agent runs is the user's own")
	}
}
