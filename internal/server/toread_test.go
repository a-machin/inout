package server

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/shellmarks"
)

// commandToRead is goShell with a command typed in a new shell, id, and past
// the server's own wait. other is another window, on another tab.
func commandToRead(t *testing.T) (srv *Server, ts *Tabs, c, other *testClient, id, made string) {
	t.Helper()
	return commandToReadWith(t, "")
}

// commandToReadWith has rc in the shell's .zshrc too.
func commandToReadWith(t *testing.T, rc string) (srv *Server, ts *Tabs, c, other *testClient, id, made string) {
	t.Helper()
	srv, ts, c, dir, open := goShell(t, "PROMPT='ready> '\n"+rc)
	on := srv.windows()[0]
	on.mu.Lock()
	first := on.focused
	on.mu.Unlock()
	other = readingWindow(t, srv, first)
	id = open("touch made").Record.ID
	eventually(t, busy, "the command to be typed", func() bool {
		return strings.Contains(lastLines(ts.Get(id).Term, 24), "ready> touch made")
	})
	time.Sleep(readWait + 100*time.Millisecond)
	return srv, ts, c, other, id, filepath.Join(dir, "made")
}

// readingWindow is a window that marks an enter once a command has been read.
func readingWindow(t *testing.T, srv *Server, on string) *testClient {
	t.Helper()
	w := pipeClient(t, srv)
	w.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version, MarksRead: true})
	w.next("welcome", isType(protocol.TypeWelcome))
	w.show(on, 80, 24, on)
	return w
}

func pressed(c *testClient, tab string, keys ...protocol.Key) {
	for _, k := range keys {
		c.send(protocol.Message{Type: protocol.TypeKey, Tab: tab, Key: &k})
	}
}

// pressedRead is pressed in a window where the command has been read.
func pressedRead(c *testClient, tab string, keys ...protocol.Key) {
	for _, k := range keys {
		c.send(protocol.Message{Type: protocol.TypeKey, Tab: tab, Key: &k, Read: true})
	}
}

var (
	enterKey = protocol.Key{Code: uv.KeyEnter}
	ctrlC    = protocol.Key{Code: 'c', Mod: int(uv.ModCtrl)}
)

func isTyped(tab, text string) func(protocol.Message) bool {
	return func(m protocol.Message) bool {
		return m.Type == protocol.TypeTyped && m.Tab == tab && m.Text == text && m.ID == "" && m.Read
	}
}

// An enter held as another window goes to the shell, long after the command was
// typed there.
func TestAnEnterInAnotherWindowDoesntRunAnUnreadCommand(t *testing.T) {
	_, _, _, other, id, made := commandToRead(t)
	for _, k := range []protocol.Key{{Code: uv.KeyEnter}, {Code: uv.KeyKpEnter}, {Code: 'j', Mod: int(uv.ModCtrl)}, {Code: 'm', Mod: int(uv.ModCtrl | uv.ModCapsLock)}, {Code: 'm', Mod: int(uv.ModCtrl | uv.ModShift)}, {Code: uv.KeyEnter, Mod: int(uv.ModShift)},
		{Code: 'o', Mod: int(uv.ModCtrl)}, {Code: 'a', Mod: int(uv.ModAlt)}} { // zsh's own keys that enter a line
		pressed(other, id, k, k, k)
		other.next("why", func(m protocol.Message) bool {
			return m.Type == protocol.TypeInfo && m.Tab == id && strings.Contains(m.Text, "Read")
		})
		other.next("the command", isTyped(id, "touch made"))
	}
	time.Sleep(300 * time.Millisecond)
	if there(made) {
		t.Fatal("an enter nobody had read it for ran it")
	}
	other.send(protocol.Message{Type: protocol.TypePaste, Tab: id, Text: "x"})
	other.next("that a paste did nothing either", isTyped(id, "touch made"))
	pressedRead(other, id, enterKey)
	eventually(t, busy, "one that's marked to run it", func() bool { return there(made) })
}

// A window that goes to the shell is told, so the first enter there can do.
func TestAWindowThatGoesToAnUnreadCommandIsTold(t *testing.T) {
	srv, _, _, other, id, _ := commandToRead(t)
	other.pick(id, 80, 24, id)
	other.next("the command", isTyped(id, "touch made"))
	later := readingWindow(t, srv, id)
	later.next("the command, in a window opened since", isTyped(id, "touch made"))
}

// Once it's entered in any window, the shell is like any other, and the windows
// are told.
func TestAShellIsOrdinaryOnceItsCommandIsEntered(t *testing.T) {
	for name, enter := range map[string]func(ts *Tabs, other *testClient, id string){
		"with enter": func(_ *Tabs, w *testClient, id string) { pressedRead(w, id, enterKey) },
		"some way":   func(ts *Tabs, _ *testClient, id string) { ts.Get(id).Term.SendKey(uv.Key{Code: 'o', Mod: uv.ModCtrl}) },
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, _, other, id, made := commandToRead(t)
			third := readingWindow(t, srv, id)
			enter(ts, other, id)
			for _, w := range []*testClient{other, third} {
				w.next("that it's over", func(m protocol.Message) bool { return m.Type == protocol.TypeTypedOver && m.Tab == id })
			}
			eventually(t, busy, "it to run", func() bool { return there(made) })
			for _, r := range "touch " + made + "-2" {
				pressed(third, id, protocol.Key{Code: r, Text: string(r)})
			}
			pressed(third, id, enterKey)
			eventually(t, busy, "the user's own command to run", func() bool { return there(made + "-2") })
		})
	}
}

// kittyKeys has a shell take shift+enter as a key of its own, to add a line.
const kittyKeys = "print -n '\\e[>1u'\nadd-line() { LBUFFER+=$'\\n' }\nzle -N add-line\nbindkey '^[[13;2u' add-line\n"

// None of these runs the command, and it can still be at the prompt after.
func TestWhatLeavesACommandAtThePromptLeavesItUnread(t *testing.T) {
	typed := func(text string) (out []protocol.Key) {
		for _, r := range text {
			out = append(out, protocol.Key{Code: r, Text: string(r)})
		}
		return out
	}
	for name, c := range map[string]struct {
		rc   string
		keys []protocol.Key
	}{
		"ctrl+c in a search":           {"", []protocol.Key{{Code: 'r', Mod: int(uv.ModCtrl)}, ctrlC}},
		"alt+enter":                    {"", []protocol.Key{{Code: uv.KeyEnter, Mod: int(uv.ModAlt)}}},
		"cmd+enter":                    {"", []protocol.Key{{Code: uv.KeyEnter, Mod: int(uv.ModSuper)}}},
		"ctrl+keypad enter":            {"", []protocol.Key{{Code: uv.KeyKpEnter, Mod: int(uv.ModCtrl)}}},
		"a backslash":                  {"", append(typed(" \\"), enterKey)},
		"a search in vi mode":          {"bindkey -v\n", append(append([]protocol.Key{{Code: uv.KeyEscape}}, typed("/qq")...), enterKey)},
		"shift+enter for a line":       {kittyKeys, []protocol.Key{{Code: uv.KeyEnter, Mod: int(uv.ModShift)}}},
		"the same, no marks":           {kittyKeys + "precmd_functions=()\n", []protocol.Key{{Code: uv.KeyEnter, Mod: int(uv.ModShift)}}},
		"enter at a line's own prompt": {"", append(append([]protocol.Key{{Code: 'x', Mod: int(uv.ModAlt)}}, typed("redisplay")...), enterKey)},
	} {
		t.Run(name, func(t *testing.T) {
			_, ts, _, other, id, made := commandToReadWith(t, c.rc)
			pressedRead(other, id, c.keys...)
			time.Sleep(500 * time.Millisecond)
			if !ts.Get(id).Record.ToRead {
				t.Fatal("the wait is over")
			}
			pressed(other, id, enterKey)
			other.next("that it's still to be read", isTyped(id, "touch made"))
			time.Sleep(300 * time.Millisecond)
			if there(made) {
				t.Error("an enter nobody had read it for ran it")
			}
		})
	}
}

// A shell that doesn't mark its commands can't say that one ran, so the enter
// that a shell takes for one does.
func TestAShellWithoutMarksEndsTheWaitToo(t *testing.T) {
	for name, k := range map[string]protocol.Key{"enter": enterKey, "keypad enter": {Code: uv.KeyKpEnter}, "ctrl+j": {Code: 'j', Mod: int(uv.ModCtrl)}} {
		t.Run(name, func(t *testing.T) {
			_, _, _, other, id, made := commandToReadWith(t, "precmd_functions=()\n")
			pressedRead(other, id, k)
			other.next("that it's over", func(m protocol.Message) bool { return m.Type == protocol.TypeTypedOver && m.Tab == id })
			eventually(t, busy, "it to run", func() bool { return there(made) })
		})
	}
}

// A hook that clears ours, after the shell has said that it marks its commands:
// nothing says that one ran, so the third enter is taken for it.
func TestAShellThatStopsMarkingEndsTheWaitToo(t *testing.T) {
	_, ts, _, other, id, made := commandToReadWith(t, "later() { preexec_functions=() }\nprecmd_functions+=(later)\n")
	pressedRead(other, id, enterKey)
	eventually(t, busy, "it to run", func() bool { return there(made) })
	time.Sleep(300 * time.Millisecond)
	if !ts.Get(id).Record.ToRead {
		t.Fatal("the wait is over, so this shell marks its commands after all")
	}
	pressedRead(other, id, enterKey, enterKey)
	other.next("that it's over", func(m protocol.Message) bool { return m.Type == protocol.TypeTypedOver && m.Tab == id })
	if ts.Get(id).Record.ToRead {
		t.Error("the wait is still on")
	}
}

// A window that missed hearing that it's over still marks its keys.
func TestAWindowThatStillWaitsIsToldAgain(t *testing.T) {
	_, ts, _, other, id, _ := commandToRead(t)
	ts.setToRead(id, false, "") // with no word to it, as when the shell is started again
	pressedRead(other, id, protocol.Key{Code: 'l', Text: "l"})
	other.next("that it's over", func(m protocol.Message) bool { return m.Type == protocol.TypeTypedOver && m.Tab == id })
}

// A command's start and end can be read at once, and its words aren't always
// said.
func TestACommandHeardOfAsItEndsEndsTheWait(t *testing.T) {
	srv, ts, _, _, id, _ := commandToRead(t)
	srv.commandRan(id, shellmarks.Run{Started: 1, Ended: true})
	if ts.Get(id).Record.ToRead {
		t.Error("the wait is still on")
	}
}

// Just after the typing, when any other key does nothing.
func TestCtrlCClearsACommandAtOnce(t *testing.T) {
	_, ts, c, _, open := goShell(t, "PROMPT='ready> '\n")
	id := open("touch made").Record.ID
	c.next("that it's typed", func(m protocol.Message) bool { return m.Type == protocol.TypeTyped })
	eventually(t, busy, "it to show", func() bool { return strings.Contains(lastLines(ts.Get(id).Term, 24), "ready> touch made") })
	pressed(c, id, ctrlC)
	eventually(t, readWait-100*time.Millisecond, "a new prompt", func() bool { return strings.Count(lastLines(ts.Get(id).Term, 24), "ready>") == 2 })
}

// The shell may have been started again, or the window away, since it was told.
func TestAWindowThatGoesToAnOrdinaryShellIsTold(t *testing.T) {
	_, ts, _, other, id, _ := commandToRead(t)
	other.pick(id, 80, 24, id)
	other.next("the command", isTyped(id, "touch made"))
	on := ts.List()[0].Record.ID
	other.pick(on, 80, 24, on)
	ts.setToRead(id, false, "") // as a new start does
	other.pick(id, 80, 24, id)
	other.next("that there's none", func(m protocol.Message) bool { return m.Type == protocol.TypeTypedOver && m.Tab == id })
}

// ctrl+c never runs anything, so it needn't wait for the command to be read.
func TestAnUnreadCommandCanBeCleared(t *testing.T) {
	_, ts, _, other, id, made := commandToRead(t)
	pressed(other, id, ctrlC)
	eventually(t, busy, "a new prompt", func() bool { return strings.Count(lastLines(ts.Get(id).Term, 24), "ready>") == 2 })
	pressedRead(other, id, enterKey)
	time.Sleep(300 * time.Millisecond)
	if there(made) {
		t.Error("it ran")
	}
}

// A window from before windows marked their enters has the server's wait only.
func TestAnOlderWindowsEnterStillWorks(t *testing.T) {
	_, _, c, _, id, made := commandToRead(t)
	pressed(c, id, protocol.Key{Code: uv.KeyEnter})
	eventually(t, busy, "it to run", func() bool { return there(made) })
}

// Only that there is one is saved: a blank may hold a password.
func TestWhatIsSavedOfAnUnreadCommand(t *testing.T) {
	_, ts, _, other, id, _ := commandToRead(t)
	r := ts.Get(id).Record
	if !r.ToRead {
		t.Fatal("nothing is saved of it")
	}
	ts.mu.Lock()
	ts.tabs[id].tab.toRead = "" // as after a restart
	ts.mu.Unlock()
	pressed(other, id, protocol.Key{Code: uv.KeyEnter})
	other.next("that there's one", isTyped(id, ""))
}
