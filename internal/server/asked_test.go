package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// These tests are about a tab A asks for in the real window: the server
// says which it is, so nobody else's is taken for it.

// typedInto is the ids of the tabs whose screen has text on it.
func (j *joined) typedInto(text string) []string {
	var in []string
	for _, tab := range j.ts.List() {
		if strings.Contains(strings.Join(tab.Term.View().Lines, "\n"), text) {
			in = append(in, tab.Record.ID)
		}
	}
	return in
}

// An agent opens a shell at about the moment A does. A ends in their own,
// and so does what they typed while it was coming.
func TestTheNewTabIsTheOneAAsked(t *testing.T) {
	if testing.Short() {
		t.Skip("some seconds")
	}
	j := join(t, false)
	for _, ms := range []time.Duration{-20, -5, -2, 0, 0, 2, 5, 20} {
		d := ms * time.Millisecond
		j.put(false)
		before := openIDs(j.ts)
		agent := make(chan string, 1)
		opens := func() {
			tab, err := j.ts.Open(j.ids["a2"], Opening{Kind: "shell", Unowned: true})
			if err != nil {
				t.Error(err)
				agent <- ""
				return
			}
			agent <- tab.Record.ID
		}
		if d <= 0 {
			go opens()
			time.Sleep(-d)
		}
		j.ctrl('t')
		j.typed("zqzq")
		if d > 0 {
			time.Sleep(d)
			go opens()
		}
		theirs, mine := <-agent, ""
		eventually(t, 5*time.Second, "A's tab", func() bool {
			for _, id := range openIDs(j.ts) {
				if id != theirs && !slices.Contains(before, id) {
					mine = id
				}
			}
			return mine != ""
		})
		eventually(t, 5*time.Second, "what A typed to show", func() bool { return len(j.typedInto("zqzq")) > 0 })
		want := standing{tab: mine, project: "pa"}
		if w, s := j.agree(); w != want || s != want {
			t.Errorf("%v apart: the window is at %+v, the server at %+v, want %+v (the agent's is %s)", d, w, s, want, theirs)
		}
		if in := j.typedInto("zqzq"); !slices.Equal(in, []string{mine}) {
			t.Errorf("%v apart: what A typed is in %v, want only %s", d, in, mine)
		}
		j.tidy()
	}
}

func openIDs(ts *Tabs) []string {
	var ids []string
	for _, tab := range ts.List() {
		ids = append(ids, tab.Record.ID)
	}
	return ids
}

// A shell that exits at once, many times over, leaves A where they were with
// the keys working, and takes no later tab for itself.
func TestANewTabThatExitsAtOnce(t *testing.T) {
	if testing.Short() {
		t.Skip("some seconds")
	}
	j := join(t, false)
	j.put(false)
	on := standing{tab: j.ids["a2"], project: "pa"}
	exits := filepath.Join(t.TempDir(), "exits")
	if err := os.WriteFile(exits, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	answers, before := j.answers(), len(j.ts.List())
	// On a busy computer one is asked for while the last is still starting. It's
	// refused, which is an answer too.
	heard := *j.heard.Load()
	refused := func(m protocol.Message) {
		if heard(m); m.Type == protocol.TypeError && strings.Contains(m.Text, "still starting") {
			answers <- ""
		}
	}
	j.heard.Store(&refused)
	j.setShell(exits)
	for range 25 {
		j.ctrl('t')
		j.settle(60 * time.Millisecond)
	}
	// And once ended before any list could have it.
	launched, unlisted := make(chan string, 20), 0
	launchedHook(func(id string) { launched <- id })
	t.Cleanup(func() { addLaunched.Store(nil) })
	for range 5 {
		j.srv.tabsMu.Lock()
		j.ctrl('t')
		select {
		case id := <-launched:
			time.Sleep(50 * time.Millisecond)
			for end := time.Now().Add(2 * time.Second); j.ts.Get(id) != nil && time.Now().Before(end); time.Sleep(time.Millisecond) {
			}
			if j.ts.Get(id) == nil {
				unlisted++
			}
		case <-time.After(2 * time.Second):
		}
		j.srv.tabsMu.Unlock()
		j.settle(60 * time.Millisecond)
	}
	addLaunched.Store(nil)
	if unlisted == 0 {
		t.Error("none ended before it could be listed")
	}
	// A busy server is some way behind: one it has yet to open would be a
	// shell that stays.
	for range 25 + 5 {
		select {
		case <-answers:
		case <-time.After(20 * time.Second):
			t.Fatal("a new tab was never answered")
		}
	}
	eventually(t, 20*time.Second, "them all to end", func() bool { return len(j.ts.List()) == before })
	j.setShell("/bin/sh")
	if w, s := j.agree(); w != on || s != on {
		t.Fatalf("the window is at %+v, the server at %+v, want %+v", w, s, on)
	}
	if _, err := j.ts.Open(on.tab, Opening{Kind: "shell", Unowned: true}); err != nil {
		t.Fatal(err)
	}
	j.skip(1100 * time.Millisecond) // the keys work again once A has paused
	j.typed("zqzq")
	eventually(t, 5*time.Second, "what A typed to show", func() bool { return len(j.typedInto("zqzq")) > 0 })
	if w, s := j.agree(); w != on || s != on {
		t.Errorf("with another's tab open the window is at %+v, the server at %+v, want %+v", w, s, on)
	}
	if in := j.typedInto("zqzq"); !slices.Equal(in, []string{on.tab}) {
		t.Errorf("what A typed is in %v, want only %s", in, on.tab)
	}
	j.tidy()
}

func (j *joined) setShell(path string) {
	set := j.ts.cfg()
	set.Shell = path
	j.ts.setSettings(set)
}

// A types exit, asks for the last closed tab again and goes on typing: that
// goes to the reopened one, not to the session next to the one that ended.
func TestAReopenedTabGetsWhatsTypedForIt(t *testing.T) {
	if testing.Short() {
		t.Skip("some seconds")
	}
	j := join(t, false)
	for range 6 {
		j.extra("pa") // next to it, and to A's
		closed, err := j.ts.Open(j.ids["a2"], Opening{Kind: "shell", Name: "closed", Unowned: true})
		if err != nil {
			t.Fatal(err)
		}
		mine, err := j.ts.Open(j.ids["a2"], Opening{Kind: "shell", Name: "mine", Unowned: true})
		if err != nil {
			t.Fatal(err)
		}
		j.ts.Close(closed.Record.ID)
		eventually(t, 5*time.Second, "it to close", func() bool { return j.ts.Get(closed.Record.ID) == nil })
		j.do(func() tea.Cmd { return j.m.SelectTab(mine.Record.ID) })
		j.still(standing{tab: mine.Record.ID, project: "pa"})
		j.typed("exit\r")
		j.give(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl | tea.ModShift})
		j.typed("zqzq")
		eventually(t, 8*time.Second, "what A typed to show", func() bool { return len(j.typedInto("zqzq")) > 0 })
		w, s := j.agree()
		if in := j.typedInto("zqzq"); w != s || !slices.Equal(in, []string{w.tab}) || slices.Contains([]string{j.ids["a2"], mine.Record.ID}, w.tab) {
			t.Errorf("the window is at %+v, the server at %+v, and what A typed is in %v", w, s, in)
		}
		j.tidy()
	}
}
