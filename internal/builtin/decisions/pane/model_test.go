package pane

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case " ":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "home":
		return tea.KeyPressMsg{Code: tea.KeyHome}
	case "end":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "ctrl+u":
		return tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}

// acts is a stand-in for serve: it keeps the actions the pane sends.
// acts keeps the actions a model sends: the looks at sessions (a looked
// naming sessions, sent on every hide and open) in looks, as most tests
// are about the rest, and the rest in got.
type acts struct {
	mu    sync.Mutex
	got   []Action
	looks [][]string
	err   error // what each act but a look comes back with
}

func (a *acts) act(x Action) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if x.Do == "looked" && len(x.Sessions) > 0 {
		a.looks = append(a.looks, x.Sessions)
		return nil
	}
	a.got = append(a.got, x)
	return a.err
}

// press sends keys to the model, running what each returns, as the program
// would. A long wait (a held 1's) returns nothing, as if the next key came
// first (TestMain).
func press(t *testing.T, m tea.Model, keys ...string) tea.Model {
	t.Helper()
	for _, k := range keys {
		var cmd tea.Cmd
		m, cmd = m.Update(key(k))
		if cmd == nil {
			continue
		}
		if msg := cmd(); msg != nil {
			m, _ = m.Update(msg)
		}
	}
	return m
}

func view(m tea.Model) string { return ansi.Strip(m.View().Content) }

func snapshot() Snapshot {
	counter = 0
	return Snapshot{
		Tab: Tab{ID: "t2", Number: 2, Name: "Decisions plugin"}, Session: "s2", Project: "InOut", Step: 2, Decides: "decides the easy ones",
		Decisions: []Decision{mk(func(d *Decision) { d.Folder = "/f/inout" }), mk(), mk(state("ready"), answered(1), func(d *Decision) { d.Folder = "/f/inout" })},
		Every:     everyFixture(),
	}
}

func started(t *testing.T, cfg Config) tea.Model {
	t.Helper()
	var m tea.Model = New(cfg)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	if v := view(m); !strings.Contains(v, "Waiting for decisions") {
		t.Errorf("before a snapshot: %q", v)
	}
	m, _ = m.Update(snapshot())
	return m
}

func TestPaneShowsThisTabThenEverySession(t *testing.T) {
	m := started(t, Config{})
	v := view(m)
	if first := strings.Split(v, "\n")[0]; first != "Decisions · this tab · 2 waiting · decides the easy ones" {
		t.Errorf("header %q", first)
	}
	if !strings.Contains(v, "◆ Config file plan · 2 waiting") {
		t.Errorf("this tab:\n%s", v)
	}
	m = press(t, m, "tab")
	v = view(m)
	if first := strings.Split(v, "\n")[0]; first != "Decisions · every session · 3 waiting" {
		t.Errorf("every header %q", first)
	}
	if !strings.Contains(v, "2 🗳 Decisions plugin · 2 waiting") || !strings.Contains(v, "closed Checkout page plan") {
		t.Errorf("every session:\n%s", v)
	}
	m = press(t, m, "tab")
	if !strings.HasPrefix(view(m), "Decisions · this tab") {
		t.Errorf("tab again:\n%s", view(m))
	}
}

func TestPaneMovesTheRingAndUnfoldsAFoldedGroup(t *testing.T) {
	var m tea.Model = New(Config{})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	counter = 0
	m, _ = m.Update(Snapshot{Tab: Tab{ID: "t1"}, Decisions: []Decision{mk(), mk(group("Done"), state("sent"), answered(1))}})
	if r := m.(Model).list.Ring; r != "row:d1" {
		t.Errorf("ring starts on %q", r)
	}
	m = press(t, m, "j")
	if r := m.(Model).list.Ring; r != "group:g:Done" {
		t.Errorf("after j: %q", r)
	}
	m = press(t, m, "j", "enter")
	if !strings.Contains(view(m), "▾ Done · 1 answered") || !strings.Contains(view(m), "d2  Decision 2") && !strings.Contains(view(m), "d2 Decision 2") {
		t.Errorf("unfolded:\n%s", view(m))
	}
	m = press(t, m, "k", "k", "k")
	if r := m.(Model).list.Ring; r != "row:d1" {
		t.Errorf("k at the top: %q", r)
	}
}

// TestStepCyclesFromThePane: t in every session asks serve to cycle the
// highlighted project's step; a repository has no step to cycle.
func TestStepCyclesFromThePane(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m = press(t, m, "tab", "t")
	eq(t, "actions", a.got, []Action{{Do: "step", Project: "p1", Tab: "t2"}})
	m = press(t, m, "j", "j", "j", "j", "j", "t")
	if r := m.(Model).everyRing; r != "row:/f/cp/d33" {
		t.Fatalf("ring on %q", r)
	}
	eq(t, "no more actions", len(a.got), 1)
	if !strings.Contains(view(m), "invoice-tools is a repository, not an InOut project, so it has no step") {
		t.Errorf("view:\n%s", view(m))
	}
	// In this tab t does nothing.
	m = press(t, m, "tab", "t")
	eq(t, "still one action", len(a.got), 1)
}

func TestHHidesAndSSendsTheReadyAnswers(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	press(t, m, "h", "s")
	eq(t, "actions", a.got, []Action{
		{Do: "hide"},
		{Do: "send", Tab: "t2", Session: "s2", Decisions: []Ref{{Folder: "/f/inout", ID: "d3"}}},
	})
}

func TestANoticeFromServeIsShown(t *testing.T) {
	m := started(t, Config{})
	s := snapshot()
	s.Notice = "2 not sent: tab 3 closed. They are back to ready."
	m, _ = m.Update(s)
	if !strings.Contains(view(m), "2 not sent: tab 3 closed. They are back to ready.") {
		t.Errorf("view:\n%s", view(m))
	}
}

// fakeInOut is a stand-in for INOUT_SOCKET: it answers each call with ok and
// passes on what it was sent.
func fakeInOut(t *testing.T) (string, chan map[string]any) {
	t.Helper()
	dir, err := os.MkdirTemp("", "p")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := make(chan map[string]any, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadBytes('\n')
			var m map[string]any
			json.Unmarshal(line, &m)
			got <- m
			c.Write([]byte(`{"type":"reply","data":"ok"}` + "\n"))
			c.Close()
		}
	}()
	return path, got
}

func TestGGoesToTheTabOrSaysItIsClosed(t *testing.T) {
	sock, got := fakeInOut(t)
	m := started(t, Config{Socket: sock, Tab: "panel1"})
	m = press(t, m, "tab", "g")
	select {
	case call := <-got:
		for call["op"] == "tab-hints" {
			call = <-got
		}
		args, _ := call["args"].(map[string]any)
		if call["op"] != "goto" || call["caller"] != "panel1" || args["id"] != "t2" {
			t.Errorf("InOut was sent %v", call)
		}
	case <-time.After(time.Second):
		t.Fatal("nothing reached InOut")
	}
	m = press(t, m, "j", "j", "j", "j", "j", "g")
	if !strings.Contains(view(m), "That session has no tab open.") {
		t.Errorf("view:\n%s", view(m))
	}
	select {
	case c := <-got:
		t.Errorf("a closed session went to InOut: %v", c)
	case <-time.After(50 * time.Millisecond):
	}
}

// The pane never writes a decision file: it doesn't even import the store.
// The images package is the one it may: a pasted image is copied into the
// plugin's data, and that package writes nothing else. The kinds package
// works things out and touches no files, and onuse is only patterns.
func TestPaneDoesNotImportTheStore(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, dep := range strings.Fields(string(out)) {
		if strings.HasPrefix(dep, "github.com/AaronMachin/inout/internal/builtin/decisions/") && !strings.HasSuffix(dep, "/pane") && !strings.HasSuffix(dep, "/images") && !strings.HasSuffix(dep, "/kinds") && !strings.HasSuffix(dep, "/onuse") {
			t.Errorf("the pane imports %s", dep)
		}
	}
}

// s goes to serve even when this snapshot has nothing ready: an answer
// chosen a moment ago may not be in it yet, and serve says when there's
// nothing.
func TestSGoesToServeEvenWithNothingReadyHere(t *testing.T) {
	a := &acts{}
	var m tea.Model = New(Config{Act: a.act})
	m, _ = m.Update(Snapshot{Tab: Tab{ID: "t1"}, Session: "s1", Decisions: []Decision{mk()}})
	press(t, m, "s")
	eq(t, "actions", a.got, []Action{{Do: "send", Tab: "t1", Session: "s1"}})
}

// TestEverySSendsAClosedSession: s on a closed session in every session, or
// on one of its decisions, asks serve to send that session's ready answers;
// on a tab that is open sends that tab's (TestEverySSendsAnOpenTab).
func TestEverySSendsAClosedSession(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m = press(t, m, "tab")
	for m.(Model).everyRing != "closed:s9" {
		m = press(t, m, "j")
	}
	m = press(t, m, "s", "j", "s")
	if r := m.(Model).everyRing; r != "row:/f/cp/d33" {
		t.Fatalf("ring on %q", r)
	}
	eq(t, "actions", a.got, []Action{{Do: "send", Session: "s9"}, {Do: "send", Session: "s9"}})
}

// TestSOnAClosedSessionsDecisionSendsThatSession: s on a decision opened
// from a closed session in every session sends that session's answers, not
// this tab's, and the hint counts that session's.
func TestSOnAClosedSessionsDecisionSendsThatSession(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	s := snapshot()
	closed := &s.Every[1].Tabs[0]
	closed.Decisions[0].Session = "s9"
	closed.Ready = 2
	m, _ = m.Update(s)
	m = press(t, m, "tab")
	for m.(Model).everyRing != "row:/f/cp/d33" {
		m = press(t, m, "j")
	}
	m = press(t, m, "enter")
	if v := view(m); !strings.Contains(v, "s send 2") {
		t.Errorf("hint:\n%s", v)
	}
	press(t, m, "s")
	eq(t, "actions", a.got, []Action{{Do: "send", Session: "s9"}})
}

// Serve asks for the every-session view (the user clicked the top bar): the pane
// goes there from this tab's list, or from a decision it had open.
func TestSnapshotAskingForEverySessionShowsIt(t *testing.T) {
	m := started(t, Config{})
	s := snapshot()
	s.View = "every"
	m, _ = m.Update(s)
	if v := view(m); !strings.Contains(v, "Decisions · every session") {
		t.Errorf("view:\n%s", v)
	}
	m = press(t, m, "tab")
	if v := view(m); strings.Contains(v, "Decisions · every session") {
		t.Fatalf("tab didn't go back to the list:\n%s", v)
	}
	m = press(t, m, "enter")
	m, _ = m.Update(s)
	if v := view(m); !strings.Contains(v, "Decisions · every session") {
		t.Errorf("from a decision, view:\n%s", v)
	}
	// A snapshot with no view asked for leaves it where it is.
	m, _ = m.Update(snapshot())
	if v := view(m); !strings.Contains(v, "Decisions · every session") {
		t.Errorf("a later snapshot moved it:\n%s", v)
	}
}

// The every-session heading counts as the top bar does; what's listed
// beyond that is " · N older".
func TestTheEveryHeadingCountsAsTheTopBar(t *testing.T) {
	m := started(t, Config{})
	s := snapshot()
	s.EveryOlder = 1
	m, _ = m.Update(s)
	m = press(t, m, "tab")
	if first := strings.Split(view(m), "\n")[0]; first != "Decisions · every session · 2 waiting · 1 older" {
		t.Errorf("header %q", first)
	}
}

// TestEverySSendsAnOpenTab: s on an open tab's row or decision in every
// session asks serve to send that tab's session, which has the tab.
func TestEverySSendsAnOpenTab(t *testing.T) {
	a := &acts{}
	m := started(t, Config{Act: a.act})
	m = press(t, m, "tab", "j", "s")
	if r := m.(Model).everyRing; r != "row:/d32" {
		t.Fatalf("ring on %q", r)
	}
	eq(t, "actions", a.got, []Action{{Do: "send", Session: "s2"}})
}

// TestSWithNoTabSaysSo: with the pane not on a Claude tab, s says why
// nothing happened.
func TestSWithNoTabSaysSo(t *testing.T) {
	a := &acts{}
	var m tea.Model = New(Config{Act: a.act})
	m, _ = m.Update(Snapshot{Decisions: []Decision{mk()}})
	m = press(t, m, "s")
	eq(t, "actions", len(a.got), 0)
	if got := m.(Model).status; got != "This pane isn't on a Claude tab, so there's nowhere to send." {
		t.Errorf("status %q", got)
	}
}

// Serve asks for a decision (the user pressed enter on it in the overlay): the
// pane opens it on the decision screen.
func TestPaneOpensADecisionFromView(t *testing.T) {
	m := started(t, Config{})
	s := snapshot()
	s.Decisions = append(s.Decisions, mk(func(d *Decision) { d.ID, d.Folder, d.Title = "d112", "f", "Where the overlay opens" }))
	s.View = "decision:f/d112"
	m, _ = m.Update(s)
	got := m.(Model)
	eq(t, "screen", got.screen, screenDecision)
	eq(t, "decision", got.dv.dec.ID, "d112")
	eq(t, "folder", got.dv.dec.Folder, "f")
}
