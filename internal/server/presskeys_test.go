package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// takesKeys is a program that takes each key as it comes, as vim does, and shows it.
const takesKeys = "stty raw -echo; printf 'ready\\r\\n'; exec cat -v"

// keysShell is a shell tab, id, that the session in tab caller opened, at its prompt.
func keysShell(t *testing.T) (srv *Server, ts *Tabs, caller, id, dir string) {
	t.Helper()
	named := keyPrograms
	keyPrograms = append(slices.Clone(named), keyProgram{name: "cat", files: []string{"cat"}}, keyProgram{name: "script", files: []string{"script"}})
	t.Cleanup(func() { keyPrograms = named })
	srv, ts, ids, dir := callServer(t, "caller", "plain")
	caller = ids["caller"]
	withSession(ts, caller, "sess-1")
	id, _ = startID(t, srv, "new-tab", caller, map[string]any{"kind": "shell"})
	waitPrompt(t, ts, id)
	return srv, ts, caller, id, dir
}

func waitPrompt(t *testing.T, ts *Tabs, id string) {
	t.Helper()
	eventually(t, busy, "the shell to be at its prompt", func() bool {
		tab := ts.Get(id)
		return tab != nil && shellAtPrompt(tab.Record, tab.Term)
	})
}

// runIn has the session run script in tab id, as a file called name, until it shows
// shown.
func runIn(t *testing.T, srv *Server, caller, id, dir, name, script, shown string) {
	t.Helper()
	path := filepath.Join(dir, name)
	must(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700))
	if _, fail := opCall(t, srv, "send-tab", caller, map[string]any{"id": id, "text": path, "enter": true}); fail != "" {
		t.Fatalf("running %s: %s", name, fail)
	}
	waitScreen(t, srv.tabs.Get(id), shown)
}

func press(t *testing.T, srv *Server, caller, id string, keys ...string) (fail string) {
	t.Helper()
	_, fail = opCall(t, srv, "send-tab", caller, map[string]any{"id": id, "keys": keys})
	return fail
}

func TestASessionPressesKeysInItsOwnShell(t *testing.T) {
	srv, ts, caller, id, dir := keysShell(t)
	runIn(t, srv, caller, id, dir, "editor", takesKeys, "ready")
	if fail := press(t, srv, caller, id, "escape", ":", "w", "Q", "é", "space", "up", "enter", "ctrl+c"); fail != "" {
		t.Fatal(fail)
	}
	waitScreen(t, ts.Get(id), "^[:wQM-CM-) ^[[A^M^C")
	if _, fail := opCall(t, srv, "send-tab", caller, map[string]any{"id": id, "keys": []string{"x"}, "text": "y"}); !strings.Contains(fail, "either text or keys") {
		t.Errorf("both at once gave %q", fail)
	}
}

// Where a key could answer something that's the user's, none goes.
func TestNoKeyAnswersWhatIsTheUsers(t *testing.T) {
	for name, c := range map[string]struct {
		script, shown string // "" for the shell's own prompt
		says          string
		stops         bool // ctrl+c goes all the same
	}{
		"at the prompt":           {"", "", "at a shell's prompt", true},
		"a password":              {"stty -echo; printf 'Password: '; exec cat", "Password:", "a whole line", true},
		"a question":              {"stty raw -echo; printf 'Delete it? '; exec cat -v", "Delete it?", "a question", true},
		"a choice":                {"stty raw -echo; printf 'Go live\\r\\n  ❯ Yes\\r\\n    No\\r\\n'; exec cat -v", "No", "a question", true},
		"a program not named":     {"stty raw -echo; printf 'ready\\r\\n'; exec tail -f /dev/null", "ready", "nvim, nano, less", true},
		"cat, with one not named": {"stty raw -echo; printf 'ready\\r\\n'; tail -f /dev/null | cat -v", "ready", "nvim, nano, less", true},
		"a full-screen question":  {"stty raw -echo; printf '\\033[?1049hDelete it? '; exec cat -v", "Delete it?", "a question", true},
		"a shell in the shell":    {"printf 'ready\\n'; exec bash --norc", "ready", "at a shell's prompt", true},
		"an agent in the program": {"stty raw -echo; ./codex", "ready", "codex running in it", false},
		"tmux":                    {"stty raw -echo; ./tmux", "ready", "tmux running in it", false},
		"InOut":                   {"stty raw -echo; ./inout-new", "ready", "InOut running in it", false},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, caller, id, dir := keysShell(t)
			for _, other := range []string{"codex", "tmux", "inout-new"} {
				must(t, os.WriteFile(filepath.Join(dir, other), []byte("#!/bin/sh\nprintf 'ready\\r\\n'; cat -v\n"), 0o700))
			}
			if c.script != "" {
				runIn(t, srv, caller, id, dir, "program", "cd "+dir+"; "+c.script, c.shown)
			}
			if name == "a shell in the shell" {
				eventually(t, busy, "bash to be in front", func() bool { return shellInFront(ts.Get(id)) })
			}
			if fail := press(t, srv, caller, id, "y"); !strings.HasPrefix(fail, "nothing was pressed: ") || !strings.Contains(fail, c.says) || !strings.Contains(fail, "read_tab") {
				t.Errorf("y gave %q, want it to say %q", fail, c.says)
			}
			// ctrl+c may go there, but not as part of more than that.
			if fail := press(t, srv, caller, id, "ctrl+c", "y"); !strings.HasPrefix(fail, "nothing was pressed: ") {
				t.Errorf("ctrl+c and y gave %q", fail)
			}
			if fail := press(t, srv, caller, id, "ctrl+c"); (fail == "") != c.stops {
				t.Errorf("ctrl+c gave %q", fail)
			}
		})
	}
}

// A main agent can type into any session, but press keys only in what it opened.
func TestKeysAreOnlyForAShellTheSessionOpened(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "caller", "plain")
	caller := ids["caller"]
	withSession(ts, caller, "sess-1")
	ts.update(caller, func(r *store.TabRecord) bool { r.Role = "harness"; return true })
	for id, says := range map[string]string{
		ids["plain"]: "wasn't opened by this session",
		caller:       "wasn't opened by this session",
		openFrom(t, srv, caller, "/bin/sh", "-c", takesKeys): "isn't a shell",
	} {
		if fail := press(t, srv, caller, id, "ctrl+c"); !strings.Contains(fail, says) {
			t.Errorf("%s gave %q, want %q", id, fail, says)
		}
	}
}

// Once the user presses a key in a program there, what it asks is theirs, until the
// session starts another itself.
func TestNoKeyGoesWhereTheUserHasPressedOne(t *testing.T) {
	srv, ts, caller, id, dir := keysShell(t)
	runIn(t, srv, caller, id, dir, "editor", takesKeys, "ready")
	w := readingWindow(t, srv, caller)
	pressed(w, id, protocol.Key{Code: 'k', Text: "k"})
	eventually(t, busy, "the user's key to be noted", func() bool { return ts.Get(id).Record.UserIn })
	for _, key := range []string{"y", "ctrl+c"} {
		if fail := press(t, srv, caller, id, key); !strings.Contains(fail, "by the user") {
			t.Errorf("%s gave %q", key, fail)
		}
	}
	// Stopped and brought back by the session, it's still the user's.
	must(t, syscall.Kill(proc.Front(ts.Get(id).Term.ProgramPID()), syscall.SIGTSTP))
	waitPrompt(t, ts, id)
	srv.drafting(id, false)
	if _, fail := opCall(t, srv, "send-tab", caller, map[string]any{"id": id, "text": "fg", "enter": true}); fail != "" {
		t.Fatal(fail)
	}
	eventually(t, busy, "it to be back", func() bool { return !shellInFront(ts.Get(id)) })
	if fail := press(t, srv, caller, id, "y"); !strings.Contains(fail, "by the user") {
		t.Errorf("after fg, y gave %q", fail)
	}
	// The program ends, and the session runs another.
	must(t, syscall.Kill(proc.Front(ts.Get(id).Term.ProgramPID()), syscall.SIGKILL))
	srv.drafting(id, false)
	waitPrompt(t, ts, id)
	runIn(t, srv, caller, id, dir, "another", strings.Replace(takesKeys, "ready", "again", 1), "again")
	if fail := press(t, srv, caller, id, "z"); fail != "" {
		t.Errorf("in the session's next program: %q", fail)
	}
}

// One that can't be pressed leaves the rest unpressed, and what stops it partway is
// told with what went.
func TestAListOfKeysGoesWholeOrSaysWhatWent(t *testing.T) {
	srv, ts, caller, id, dir := keysShell(t)
	runIn(t, srv, caller, id, dir, "editor", takesKeys, "ready")
	if fail := press(t, srv, caller, id, "a", "b", "ctrl+z"); !strings.HasPrefix(fail, "nothing was pressed: ") || !strings.Contains(fail, "pageup") {
		t.Errorf("a list with ctrl+z gave %q", fail)
	}
	asked, real := 0, waitsForLine
	waitsForLine = func(int) (bool, bool) { asked++; return asked > 3, true } // the list, then two keys
	fail := press(t, srv, caller, id, "c", "d", "e", "f")
	waitsForLine = real
	if !strings.Contains(fail, "first 2 of 4") || !strings.Contains(fail, "(c d), not e") || !strings.Contains(fail, "Read it with read_tab before") {
		t.Errorf("stopped partway it gave %q", fail)
	}
	asked = 0
	waitsForLine = func(int) (bool, bool) { // the user presses one as h goes
		if asked++; asked == 2 {
			srv.userCame(id, 1)
		}
		return false, true
	}
	fail = press(t, srv, caller, id, "h", "i")
	waitsForLine = real
	if !strings.Contains(fail, "nothing was pressed") || !strings.Contains(fail, "by the user") {
		t.Errorf("with a key of the user's waiting it gave %q", fail)
	}
	if fail := press(t, srv, caller, id, "g"); fail != "" {
		t.Fatal(fail)
	}
	waitScreen(t, ts.Get(id), "cdg")
	if screenHas(ts.Get(id), "ab") {
		t.Error("part of a refused list was pressed")
	}
}

// Under script, a password asked for looks like a program that takes each key.
func TestNoKeyGoesToATerminalInsideTheTerminal(t *testing.T) {
	srv, ts, caller, id, _ := keysShell(t)
	if _, fail := opCall(t, srv, "send-tab", caller, map[string]any{"id": id, "text": "script -q /dev/null", "enter": true}); fail != "" {
		t.Fatal(fail)
	}
	eventually(t, busy, "script to be in front", func() bool { return !shellInFront(ts.Get(id)) })
	fail := ""
	eventually(t, busy, "the shell in it", func() bool {
		fail = press(t, srv, caller, id, "y")
		return strings.Contains(fail, "a terminal of its own")
	})
}

func TestKeyProgramOf(t *testing.T) {
	for line, want := range map[string]string{
		"vim /work/till":                   "vim",
		"vim.basic a":                      "vim",
		"python3.13":                       "a python prompt",
		"Python -q":                        "a python prompt",
		"python3 ask.py":                   "",
		"python3 -c input()":               "",
		"node":                             "a node prompt",
		"node cli.js":                      "",
		"nvim --server /tmp/a --remote-ui": "",
		"vim --remote a":                   "",
		"lazygit":                          "",
		"2.1.0":                            "",
	} {
		args := strings.Fields(line)
		if k, _ := keyProgramOf(args[0], args); k.name != want {
			t.Errorf("%s: %q, want %q", line, k.name, want)
		}
	}
}

func TestKeysCalled(t *testing.T) {
	for _, names := range [][]string{
		{"ctrl+z"}, {"ctrl+s"}, {"ctrl+y"}, {"ctrl+Z"}, {"ctrl+shift+a"}, {"alt+x"}, {"f1"}, {"wq"}, {""}, {"\x1b"}, {"\r"}, {"\u200b"}, {"\u0301"},
		strings.Split(strings.Repeat("x", mostKeys+1), ""),
		strings.Fields(strings.Repeat("escape enter ", mostSlow/2+1)),
	} {
		if _, err := keysCalled(names); err == nil {
			t.Errorf("%q can be pressed", names)
		} else if hidesTags(err.Error()) || strings.ContainsAny(err.Error(), "\x1b\r\u200b") {
			t.Errorf("%q is in the answer as it is: %q", names, err)
		}
	}
	if k, _ := keyCalled("Escape"); k.Code != uv.KeyEscape {
		t.Errorf("Escape is %v", k)
	}
}

func TestShowsAsk(t *testing.T) {
	for screen, want := range map[string]bool{
		"Overwrite it?":                            true,
		"Go on [y/N] ":                             true,
		"Ok to proceed? (y) ":                      true,
		"API token: ":                              true,
		"? Where to put it\n> here":                true,
		"◆  Go live\n│  ● Yes / ○ No":              true,
		"Are you sure?\n\n   Yes     No":           true,
		"  ❯ Yes\n    No":                          true,
		"a file\n~\n(END)":                         false,
		">>> code = 1\n>>> ":                       false,
		"why?\n1\n2\n3\n4\n5\n6\n7\n8\n(gdb)":      false,
		"$ npm start\nListening\nq to quit, r: go": false,
	} {
		if got := showsAsk(strings.Split(screen, "\n")); got != want {
			t.Errorf("%q: %v, want %v", screen, got, want)
		}
	}
}

func TestAgentNamed(t *testing.T) {
	for line, want := range map[string]string{
		"/opt/bin/codex": "codex",
		"node --max-old-space-size=99 /opt/bin/gemini.js": "gemini",
		"/home/till/.local/share/claude/versions/2.1.0":   "claude",
		"node /opt/lib/@example/claude-code/cli.js":       "claude",
		"python3.12 -X dev /opt/bin/aider":                "aider",
		"env TERM=xterm aider":                            "aider",
		"ssh till.example":                                "ssh",
		"/tmp/build/inout attach":                         "InOut",
		"vim codex":                                       "",
		"-zsh":                                            "",
		"git commit -m claude":                            "",
	} {
		if got := agentNamed("", strings.Fields(line), agentPrograms()); got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}

// Escape in text is pasted, so the session is told rather than have it typed as text.
func TestKeysInTextAreRefusedWhereTheyWouldBePasted(t *testing.T) {
	srv, ts, caller, id, dir := keysShell(t)
	runIn(t, srv, caller, id, dir, "editor", "printf '\\033[?2004h'; "+takesKeys, "ready")
	eventually(t, busy, "it to take pastes", func() bool { return ts.Get(id).Term.Modes().BracketedPaste })
	if _, fail := opCall(t, srv, "send-tab", caller, map[string]any{"id": id, "text": "\x1b:wq"}); !strings.Contains(fail, "press them with keys") {
		t.Errorf("Escape in text gave %q", fail)
	}
	if _, fail := opCall(t, srv, "send-tab", caller, map[string]any{"id": id, "text": "a\tb\nc"}); fail != "" {
		t.Errorf("lines gave %q", fail)
	}
}
