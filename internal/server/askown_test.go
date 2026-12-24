package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/paths"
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
	own, helper := open("", Opening{Kind: "shell"}), open(ids["agent"], Opening{Kind: "shell"})
	pid := func(id string) int { return ts.Get(id).Term.ProgramPID() }
	mine := []string{paths.ConfigDir()}
	enter := uv.Key{Code: uv.KeyEnter}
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
	if err := srv.typeInto(own, "echo hello", true); err != nil {
		t.Fatal(err)
	}
	check("a line a session sent to the user's shell", false, pid(own), own, mine)
	srv.keyTyped(own, enter)
	check("once the user has pressed enter there", true, pid(own), own, mine)
	if err := srv.typeInto(own, "echo one\necho two", false); err != nil {
		t.Fatal(err)
	}
	check("two lines sent without enter", false, pid(own), own, mine)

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
	tab, err := ts.Open("", Opening{Kind: "shell"})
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
