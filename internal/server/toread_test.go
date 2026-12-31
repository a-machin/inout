package server

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/protocol"
)

// commandToRead is goShell with a command typed in a new shell, id, and past
// the server's own wait. other is another window, on another tab.
func commandToRead(t *testing.T) (srv *Server, ts *Tabs, c, other *testClient, id, made string) {
	t.Helper()
	srv, ts, c, dir, open := goShell(t, "PROMPT='ready> '\n")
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

func isTyped(tab, text string) func(protocol.Message) bool {
	return func(m protocol.Message) bool {
		return m.Type == protocol.TypeTyped && m.Tab == tab && m.Text == text && m.ID == ""
	}
}

// An enter held as another window goes to the shell, long after the command was
// typed there.
func TestAnEnterInAnotherWindowDoesntRunAnUnreadCommand(t *testing.T) {
	_, _, _, other, id, made := commandToRead(t)
	for _, k := range []protocol.Key{{Code: uv.KeyEnter}, {Code: uv.KeyKpEnter}, {Code: 'j', Mod: int(uv.ModCtrl)}, {Code: 'm', Mod: int(uv.ModCtrl | uv.ModCapsLock)}, {Code: uv.KeyEnter, Mod: int(uv.ModShift)}} {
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
	pressed(other, id, protocol.Key{Code: uv.KeyEnter, Read: true})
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

// Once it's entered or cleared, in any window, the shell is like any other.
func TestAShellIsOrdinaryOnceItsCommandIsDealtWith(t *testing.T) {
	line := func(c *testClient, id, text string) {
		for _, r := range text {
			pressed(c, id, protocol.Key{Code: r, Text: string(r)})
		}
		pressed(c, id, protocol.Key{Code: uv.KeyEnter})
	}
	for name, deal := range map[string]func(ts *Tabs, other *testClient, id string){
		"entered":      func(_ *Tabs, w *testClient, id string) { pressed(w, id, protocol.Key{Code: uv.KeyEnter, Read: true}) },
		"cleared":      func(_ *Tabs, w *testClient, id string) { pressed(w, id, protocol.Key{Code: 'c', Mod: int(uv.ModCtrl)}) },
		"run some way": func(ts *Tabs, _ *testClient, id string) { ts.Get(id).Term.SendKey(uv.Key{Code: uv.KeyEnter}) },
	} {
		t.Run(name, func(t *testing.T) {
			_, ts, c, other, id, made := commandToRead(t)
			deal(ts, other, id)
			eventually(t, busy, "the mark to go", func() bool { return !ts.Get(id).Record.ToRead })
			line(other, id, "touch "+made+"-2")
			eventually(t, busy, "the user's own command to run", func() bool { return there(made + "-2") })
			c.none("a word about it", 100*time.Millisecond, isType(protocol.TypeInfo))
		})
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
