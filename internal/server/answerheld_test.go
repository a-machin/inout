package server

import (
	"strings"
	"syscall"
	"testing"

	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

func sendText(t *testing.T, srv *Server, caller, id, text string) (fail string) {
	t.Helper()
	_, fail = opCall(t, srv, "send-tab", caller, map[string]any{"id": id, "text": text, "enter": true})
	return fail
}

// A password is the user's to type, whoever ran what asks for it.
func TestNoTextIsTypedAtAPassword(t *testing.T) {
	for name, script := range map[string]string{
		"hidden as it's typed": "stty -echo; echo ready; exec cat",
		"asked key by key":     "stty raw -echo; printf 'ready\\r\\nPassword for till: '; exec cat -v",
		"a token":              "printf 'ready\\nAPI token: '; exec cat",
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, caller, id, dir := keysShell(t)
			runIn(t, srv, caller, id, dir, "asks", script, "ready")
			eventually(t, busy, "it to ask", func() bool { return answerHeld(ts.Get(id)) != nil })
			for _, text := range []string{"swordfish", ""} {
				if fail := sendText(t, srv, caller, id, text); !strings.Contains(fail, "only the user types") {
					t.Errorf("%q gave %q", text, fail)
				}
			}
			if screenHas(ts.Get(id), "swordfish") {
				t.Error("it was typed")
			}
		})
	}
}

// A session answers what its own last command there asks, until the user types there.
func TestASessionAnswersOnlyItsOwnProgram(t *testing.T) {
	srv, ts, caller, id, dir := keysShell(t)
	const asks = "echo ready; while :; do printf 'Go on? [y/N] '; read a; echo \"got $a\"; done"
	runIn(t, srv, caller, id, dir, "installer", asks, "[y/N]")
	if fail := sendText(t, srv, caller, id, "y1"); fail != "" {
		t.Fatalf("its own program: %s", fail)
	}
	waitScreen(t, ts.Get(id), "got y1")

	w := readingWindow(t, srv, caller)
	pressed(w, id, protocol.Key{Code: 'n', Text: "n"}, enterKey)
	waitScreen(t, ts.Get(id), "got n")
	eventually(t, busy, "it to ask again", func() bool { return showsAsk(rowsOf(ts.Get(id).Term)) })
	if fail := sendText(t, srv, caller, id, "y2"); !strings.Contains(fail, "theirs to answer") {
		t.Errorf("once the user has answered there: %q", fail)
	}

	must(t, syscall.Kill(proc.Front(ts.Get(id).Term.ProgramPID()), syscall.SIGKILL))
	waitPrompt(t, ts, id)
	runIn(t, srv, caller, id, dir, "another", strings.Replace(asks, "ready", "again", 1), "again")
	if fail := sendText(t, srv, caller, id, "y3"); fail != "" {
		t.Errorf("the next program it ran: %s", fail)
	}
	waitScreen(t, ts.Get(id), "got y3")
	if screenHas(ts.Get(id), "got y2") {
		t.Error("the refused answer was typed")
	}
}

// Words the user has begun aren't sent with the session's enter.
func TestTheUsersHalfTypedAnswerIsntSent(t *testing.T) {
	srv, ts, caller, id, dir := keysShell(t)
	runIn(t, srv, caller, id, dir, "installer", "printf 'ready\\nGo on? [y/N] '; read a; echo \"got $a\"", "[y/N]")
	pressed(readingWindow(t, srv, caller), id, protocol.Key{Code: 'y', Text: "y"})
	eventually(t, busy, "the user's key", func() bool { return ts.Get(id).Record.Draft })
	if fail := sendText(t, srv, caller, id, "es"); !strings.Contains(fail, "typed and not sent") {
		t.Errorf("it gave %q", fail)
	}
}

// A shell's own question after a command of the user's is theirs.
func TestAShellsOwnQuestionIsTheUsers(t *testing.T) {
	srv, ts, caller, id, _ := keysShell(t)
	if fail := sendText(t, srv, caller, id, "PS1='delete all 3 files [yn]? '; PROMPT=$PS1"); fail != "" {
		t.Fatal(fail)
	}
	eventually(t, busy, "the question", func() bool { return shellQuestion(ts.Get(id).Term) })
	ts.userIn(id, true)
	if fail := sendText(t, srv, caller, id, "yarn build"); !strings.Contains(fail, "theirs to answer") {
		t.Errorf("it gave %q", fail)
	}
}

// A key a program took isn't left unsent once it has ended, so what the session runs
// next is its own to answer.
func TestAKeyAProgramTookLeavesNoDraft(t *testing.T) {
	srv, ts, caller, id, dir := keysShell(t)
	runIn(t, srv, caller, id, dir, "pager", "stty raw -echo; echo ready; exec head -c 1", "ready")
	pressed(readingWindow(t, srv, caller), id, protocol.Key{Code: 'q', Text: "q"})
	eventually(t, busy, "the user's key", func() bool { return ts.Get(id).Record.UserIn })
	waitPrompt(t, ts, id)
	if !ts.Get(id).Record.Draft || usersDraft(ts.Get(id)) {
		t.Error("the q counts as left unsent")
	}
	runIn(t, srv, caller, id, dir, "installer", "stty sane; printf 'again\\nIs this OK? (yes) '; read a; echo \"got $a\"", "(yes)")
	if fail := sendText(t, srv, caller, id, "yes"); fail != "" {
		t.Errorf("its own installer: %s", fail)
	}
}

// Words in a file aren't a question, though the user has been in the editor.
func TestWhatIsInAFileDoesntHoldText(t *testing.T) {
	srv, ts, caller, id, dir := keysShell(t)
	keyPrograms = append(keyPrograms, keyProgram{name: "tail", files: []string{"tail"}, ownText: true})
	runIn(t, srv, caller, id, dir, "editor", "stty raw -echo; printf 'Are you sure?\\r\\npassword:\\r\\n~\\r\\nready'; exec tail -f /dev/null", "ready")
	ts.userIn(id, true)
	if fail := sendText(t, srv, caller, id, "x"); fail != "" {
		t.Errorf("it gave %q", fail)
	}
}

// What a session sends that isn't an answer goes as before, though the user has typed
// there: a command at the prompt, and a line to a program that asks nothing.
func TestTextThatIsNoAnswerGoesAsBefore(t *testing.T) {
	srv, ts, caller, id, dir := keysShell(t)
	ts.userIn(id, true)
	runIn(t, srv, caller, id, dir, "server", "echo ready; exec cat", "ready")
	ts.userIn(id, true)
	if fail := sendText(t, srv, caller, id, "rs"); fail != "" {
		t.Errorf("a line to a program: %s", fail)
	}
}

// Another session's command there isn't the one that opened it's own.
func TestAnotherSessionsCommandIsNotItsOwn(t *testing.T) {
	srv, ts, caller, id, _ := keysShell(t)
	other := ""
	for _, tab := range ts.List() {
		if r := tab.Record; r.ID != caller && r.ID != id {
			other = r.ID
		}
	}
	withSession(ts, other, "sess-2")
	ts.update(other, func(r *store.TabRecord) bool { r.Role = "harness"; return true })
	if fail := sendText(t, srv, other, id, "true"); fail != "" {
		t.Fatal(fail)
	}
	if !ts.Get(id).Record.UserIn {
		t.Error("it counts as the session's that opened the tab")
	}
}

// What an editor asks for itself, on the screen's last row, isn't only a file's words.
func TestWhatAnEditorAsksIsTheUsers(t *testing.T) {
	for asks, c := range map[string]struct {
		userIn bool
		says   string
	}{
		"Enter encryption key: ":                {false, "only the user types"},
		"[O]pen Read-Only, (E)dit, (A)bort: ":   {true, "theirs to answer"},
		"[O]pen Read-Only, (D)elete, (A)bort: ": {false, ""},
	} {
		srv, ts, caller, id, dir := keysShell(t)
		keyPrograms = append(keyPrograms, keyProgram{name: "tail", files: []string{"tail"}, ownText: true})
		runIn(t, srv, caller, id, dir, "editor", "stty raw -echo; printf 'ready\\033[999;1H"+asks+"'; exec tail -f /dev/null", strings.TrimSpace(asks))
		ts.userIn(id, c.userIn)
		if fail := sendText(t, srv, caller, id, "x"); (fail == "") != (c.says == "") || !strings.Contains(fail, c.says) {
			t.Errorf("%q gave %q, want %q", asks, fail, c.says)
		}
	}
}

// What the user left stopped or running behind the shell stays theirs: nothing the
// session types at the prompt then makes it the session's own.
func TestAProgramTheUserLeftBehindStaysTheirs(t *testing.T) {
	t.Run("running, and brought back", func(t *testing.T) {
		srv, ts, caller, id, _ := keysShell(t)
		if fail := sendText(t, srv, caller, id, "sleep 60 &"); fail != "" {
			t.Fatal(fail)
		}
		waitScreen(t, ts.Get(id), "[1]")
		waitPrompt(t, ts, id)
		ts.userIn(id, true)
		if fail := sendText(t, srv, caller, id, "fg"); fail != "" {
			t.Fatal(fail)
		}
		if !ts.Get(id).Record.UserIn {
			t.Error("fg made it the session's")
		}
	})
	t.Run("stopped, and something else run", func(t *testing.T) {
		srv, ts, caller, id, _ := keysShell(t)
		if fail := sendText(t, srv, caller, id, "sleep 60"); fail != "" {
			t.Fatal(fail)
		}
		eventually(t, busy, "it to run", func() bool { return !shellInFront(ts.Get(id)) })
		must(t, syscall.Kill(-proc.Front(ts.Get(id).Term.ProgramPID()), syscall.SIGTSTP))
		waitPrompt(t, ts, id)
		ts.userIn(id, true)
		if fail := sendText(t, srv, caller, id, "true"); fail != "" {
			t.Fatal(fail)
		}
		if !ts.Get(id).Record.UserIn {
			t.Error("another command made it the session's")
		}
	})
}

// Neither text nor a key goes in where a command waits for the user to read it, nor a
// key where they've words half typed.
func TestNothingGoesInBesideWhatWaitsForTheUser(t *testing.T) {
	srv, ts, caller, id, _ := keysShell(t)
	srv.setToRead(id, true, "make clean")
	if fail := sendText(t, srv, caller, id, "ls"); !strings.Contains(fail, errToRead.Error()) {
		t.Errorf("text by a command to read gave %q", fail)
	}
	if fail := press(t, srv, caller, id, "ctrl+c"); !strings.Contains(fail, errToRead.Error()) {
		t.Errorf("a key by a command to read gave %q", fail)
	}
	srv.setToRead(id, false, "")
	pressed(readingWindow(t, srv, caller), id, protocol.Key{Code: 'l', Text: "l"})
	eventually(t, busy, "the user's key", func() bool { return ts.Get(id).Record.Draft })
	if fail := press(t, srv, caller, id, "ctrl+c"); !strings.Contains(fail, errHeldDraft.Error()) {
		t.Errorf("a key by half typed words gave %q", fail)
	}
}
