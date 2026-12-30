package server

// These tests join a window to a server, with real shells, and have
// something else move the window, or end what A types in, mid-sentence.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A goto while A types in a float's shell goes to its tab under it, and
// the two agree on both.
func TestAGotoUnderAFloatAIsTypingIn(t *testing.T) {
	j := join(t, false)
	j.put(false)
	j.shells()
	float := j.opened()
	j.typed("zq")
	j.goTo(j.ids["b1"])
	j.typed("zq")
	want := standing{tab: j.ids["b1"], project: "pb", float: float}
	if w, s := j.agree(); w != want || s != want {
		t.Fatalf("the window is at %+v, the server at %+v, want %+v", w, s, want)
	}
	eventually(t, 5*time.Second, "what A typed to show", func() bool { return len(j.typedInto("zqzq")) > 0 })
	if in := j.typedInto("zq"); !slices.Equal(in, []string{float}) {
		t.Errorf("what A typed is in %v, want only %s", in, float)
	}
	j.ctrl('|')
	want.float = ""
	if w, s := j.agree(); w != want || s != want {
		t.Fatalf("once it's hidden the window is at %+v, the server at %+v, want %+v", w, s, want)
	}
	j.tidy()
}

// exiting is a shell that ends after the wait, a number of seconds.
func exiting(t *testing.T, wait string) string {
	path := filepath.Join(t.TempDir(), "exits")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nsleep "+wait+"\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// keepTyping types q every 30 ms until what the caller does is done, and for
// half a second after, as A does who hasn't seen the screen change.
func (j *joined) keepTyping(during func()) {
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			case <-time.After(30 * time.Millisecond):
				j.typed("q")
			}
		}
	}()
	during()
	time.Sleep(500 * time.Millisecond)
	close(stop)
	<-stopped
}

// answers is the tabs the server says the window's asks got, from here on.
func (j *joined) answers() chan string {
	ids := make(chan string, 100)
	heard := func(m protocol.Message) {
		if m.Type == protocol.TypeNew {
			ids <- m.Tab
		}
	}
	j.heard.Store(&heard)
	return ids
}

// shellEnds waits for the shell just asked for to have been answered, then
// to have gone. A busy Mac may take a while over either, and until then the
// two sides agree on where they are.
func (j *joined) shellEnds(answers chan string) {
	select {
	case id := <-answers:
		for end := time.Now().Add(20 * time.Second); j.ts.Get(id) != nil; time.Sleep(2 * time.Millisecond) {
			if time.Now().After(end) {
				j.t.Error("the shell didn't end")
				return
			}
		}
	case <-time.After(20 * time.Second):
		j.t.Error("the shell was never answered")
	}
}

// withNext puts a shell after tab a2 in its project, then another, and
// leaves the window on the first, so what's typed in either shows.
func (j *joined) withNext() (on standing) {
	j.t.Helper()
	j.put(false)
	var ids []string
	for range 2 {
		tab, err := j.ts.Open(j.ids["a2"], Opening{Kind: "shell", Unowned: true})
		if err != nil {
			j.t.Fatal(err)
		}
		ids = append(ids, tab.Record.ID)
	}
	on = standing{tab: ids[0], project: "pa"}
	if rows := barTrees(j.ts.Listed())["pa"]; slices.Index(rows, ids[0]) > slices.Index(rows, ids[1]) {
		on.tab = ids[1]
	}
	j.do(func() tea.Cmd { return j.m.SelectTab(on.tab) })
	j.still(on)
	return on
}

// A shell asked for with ctrl+t that ends as it starts, A typing all the
// while: they're back in the session they asked from, which isn't the last
// of its project, and nothing they typed is in any other.
func TestANewShellThatEndsAsATypes(t *testing.T) {
	for _, wait := range []string{"0", "0.1", "0.4"} {
		t.Run(wait, func(t *testing.T) {
			j := join(t, false)
			on := j.withNext()
			answers := j.answers()
			j.setShell(exiting(t, wait))
			for range 4 {
				j.ctrl('t')
				j.keepTyping(func() { j.shellEnds(answers) })
				if w, s := j.agree(on); w != on || s != on {
					t.Fatalf("the window is at %+v, the server at %+v, want %+v", w, s, on)
				}
				if in := j.typedInto("q"); len(in) != 0 {
					t.Fatalf("what A typed for it is in %v, with A on %s", in, on.tab)
				}
			}
			j.setShell("/bin/sh")
			j.skip(1100 * time.Millisecond)
			j.typed("zz")
			eventually(t, 5*time.Second, "what A types after a pause to show", func() bool { return slices.Equal(j.typedInto("zz"), []string{on.tab}) })
			j.tidy()
		})
	}
}

// The same in a project with nothing else open, which has nothing open again.
func TestANewShellThatEndsInAnEmptyProject(t *testing.T) {
	j := join(t, false)
	j.put(true)
	on := standing{project: "pc"}
	answers := j.answers()
	for _, wait := range []string{"0", "0.3"} {
		j.setShell(exiting(t, wait))
		j.ctrl('t')
		j.keepTyping(func() { j.shellEnds(answers) })
		if w, s := j.agree(on); w != on || s != on {
			t.Fatalf("after %s, the window is at %+v, the server at %+v, want %+v", wait, w, s, on)
		}
		if in := j.typedInto("q"); len(in) != 0 {
			t.Fatalf("what A typed for it is in %v", in)
		}
	}
	j.tidy()
}

// A float's only shell ends as it starts: its harness shows, and nothing typed
// for the shell is in that or in the session under it.
func TestAFloatingShellThatEndsAsATypes(t *testing.T) {
	j := join(t, false)
	on := j.withNext()
	answers := j.answers()
	for _, wait := range []string{"0", "0.3"} {
		j.setShell(exiting(t, wait))
		j.shells()
		j.keepTyping(func() { j.shellEnds(answers) })
		on.float = j.ts.harnessID()
		if w, s := j.agree(on); w != on || s != on {
			t.Fatalf("after %s, the window is at %+v, the server at %+v, want %+v", wait, w, s, on)
		}
		if in := j.typedInto("q"); len(in) != 0 {
			t.Fatalf("what A typed for it is in %v, with A on %s", in, on.tab)
		}
		j.ctrl('|')
	}
	j.tidy()
}

// A session ends by itself as A types in it: the window goes to the next
// one, and none of the rest goes there.
func TestASessionThatEndsAsATypes(t *testing.T) {
	j := join(t, false)
	on := j.withNext()
	j.keepTyping(func() {
		time.Sleep(200 * time.Millisecond)
		j.ts.Close(on.tab) // as another program may
	})
	w, s := j.agree()
	if w != s || w.tab == on.tab || w.project != "pa" {
		t.Fatalf("the window is at %+v, the server at %+v", w, s)
	}
	if in := j.typedInto("q"); len(in) != 0 {
		t.Fatalf("what A typed for it is in %v", in)
	}
	j.tidy()
}

// A ends their own new shell, with exit and enter: the window goes to the
// next session, as for any other, and the keys work at once.
func TestANewShellAEnds(t *testing.T) {
	j := join(t, false)
	on := j.withNext()
	j.ctrl('t')
	var made string
	eventually(t, 10*time.Second, "the new shell", func() bool { made = j.window().tab; return made != on.tab })
	before := barTrees(j.ts.Listed())["pa"]
	j.typed("exit")
	j.give(tea.KeyPressMsg{Code: tea.KeyEnter})
	eventually(t, 10*time.Second, "it to end", func() bool { return j.ts.Get(made) == nil })
	want := standing{tab: neighbour(before, openIDs(j.ts), made), project: "pa"}
	if w, s := j.agree(); w != want || s != want {
		t.Fatalf("the window is at %+v, the server at %+v, want %+v", w, s, want)
	}
	j.tidy()
}
