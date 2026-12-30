package server

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/side"
	"github.com/AaronMachin/inout/internal/store"
)

// sideAnswer is what side-open answers.
type sideAnswer struct {
	OnScreen *bool   `json:"onScreen"`
	Replaced *string `json:"replaced"`
}

// trySide opens a side view from tab caller, returning the answer or the error.
func trySide(t *testing.T, srv *Server, caller, title, text string) (onScreen bool, replaced, fail string) {
	t.Helper()
	args, _ := json.Marshal(map[string]string{"title": title, "text": text, "format": "markdown"})
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "side-open", Caller: caller, Args: args})
	if reply.Error != "" {
		return false, "", reply.Error
	}
	var a sideAnswer
	if err := json.Unmarshal(reply.Data, &a); err != nil || a.OnScreen == nil || a.Replaced == nil {
		t.Fatalf("the answer %s: %v", reply.Data, err)
	}
	return *a.OnScreen, *a.Replaced, ""
}

// openSide is trySide for one that has to work.
func openSide(t *testing.T, srv *Server, caller, title, text string) (onScreen bool, replaced string) {
	t.Helper()
	onScreen, replaced, fail := trySide(t, srv, caller, title, text)
	if fail != "" {
		t.Fatalf("side-open %q: %s", title, fail)
	}
	return onScreen, replaced
}

// closeSide is the side-close call from tab caller: the title closed.
func closeSide(t *testing.T, srv *Server, caller string) string {
	t.Helper()
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "side-close", Caller: caller})
	var a struct {
		Closed *string `json:"closed"`
	}
	if err := json.Unmarshal(reply.Data, &a); reply.Error != "" || err != nil || a.Closed == nil {
		t.Fatalf("side-close: %q %s %v", reply.Error, reply.Data, err)
	}
	return *a.Closed
}

// sideNow is the title of tab id's side view as the server has it, "" for none.
func sideNow(srv *Server, id string) string {
	v, _ := srv.sides.get(id)
	return v.Title
}

// sideSaved is tab id's side view as its file has it, "" for no file.
func sideSaved(t *testing.T, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(paths.StateDir(), "side", id+".json"))
	if os.IsNotExist(err) {
		return ""
	}
	var v side.View
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	if err != nil {
		t.Fatal(err)
	}
	return v.Title
}

// sideIn is tab id's SideInfo in a tabs message.
func sideIn(m protocol.Message, id string) *protocol.SideInfo {
	for _, tab := range m.Tabs {
		if tab.ID == id {
			return tab.Side
		}
	}
	return nil
}

// tabsWithSide waits for a tab list in which tab id's side view is title,
// "" for none.
func (c *testClient) tabsWithSide(id, title string) *protocol.SideInfo {
	c.t.Helper()
	m := c.next(fmt.Sprintf("the tab list with side view %q", title), func(m protocol.Message) bool {
		s := sideIn(m, id)
		return m.Type == protocol.TypeTabs && (s == nil && title == "" || s != nil && s.Title == title)
	})
	return sideIn(m, id)
}

// sidesUntilQuiet is the titles of the side views the window is sent for tab
// id until it has answered for everything sent to it so far.
func (c *testClient) sidesUntilQuiet(id string) []string {
	c.t.Helper()
	time.Sleep(150 * time.Millisecond) // for anything still being queued
	c.send(protocol.Message{Type: protocol.TypeClosedTabs, ID: "quiet"})
	var got []string
	c.next("the window to be up to date", func(m protocol.Message) bool {
		if m.Type == protocol.TypeSide && m.Tab == id {
			got = append(got, m.Side.Title)
		}
		return m.Type == protocol.TypeClosedTabs && m.ID == "quiet"
	})
	return got
}

// sideWindows is a server with two tabs and a window on each.
func sideWindows(t *testing.T) (srv *Server, ts *Tabs, first, second string, on, off *testClient) {
	t.Helper()
	srv, ts, first, second, on, _, _ = offerServer(t)
	off = pipeClient(t, srv)
	off.hello()
	off.goes(srv, second)
	return srv, ts, first, second, on, off
}

// goes shows tab id and waits for its screen.
func (c *testClient) goes(srv *Server, id string) {
	c.t.Helper()
	c.show(id, 80, 24, id)
	c.next("the screen of "+id, func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == id })
}

// The window on the tab gets the view, and every window gets its title.
func TestSideReachesWindowsOnTheTab(t *testing.T) {
	srv, _, first, second, on, off := sideWindows(t)
	onScreen, replaced := openSide(t, srv, first, "How sign-in works", "## Sign-in\x1b[31m\n\tbrowser")
	if !onScreen || replaced != "" {
		t.Errorf("answered onScreen %v, replaced %q", onScreen, replaced)
	}
	var info *protocol.SideInfo
	var got *side.View
	on.next("the side view and the tab list", func(m protocol.Message) bool {
		if m.Type == protocol.TypeSide && m.Tab == first {
			got = m.Side
		}
		if s := sideIn(m, first); s != nil {
			info = s
		}
		return got != nil && info != nil
	})
	if got.Title != "How sign-in works" || got.Text != "## Sign-in\n    browser" || got.Format != side.Markdown || got.At.IsZero() {
		t.Errorf("sent %+v", got)
	}
	if info.Title != got.Title || info.Rev != got.Rev || info.Rev == 0 {
		t.Errorf("the tab list says %+v for %+v", info, got)
	}
	if s := off.tabsWithSide(first, "How sign-in works"); s.Rev != got.Rev {
		t.Errorf("the other window's tab list says %+v", s)
	}
	if got := off.sidesUntilQuiet(first); len(got) != 0 {
		t.Errorf("the window on another tab was sent %q", got)
	}

	if _, replaced = openSide(t, srv, first, "Plan", "x"); replaced != "How sign-in works" {
		t.Errorf("replaced %q", replaced)
	}
	if got := on.sidesUntilQuiet(first); !slices.Equal(got, []string{"Plan"}) {
		t.Errorf("after a second one the window was sent %q", got)
	}
	// With no window on the tab it isn't on screen.
	on.goes(srv, second)
	if onScreen, _ = openSide(t, srv, first, "Plan 2", "x"); onScreen {
		t.Error("on screen with no window on the tab")
	}
	if got := closeSide(t, srv, first); got != "Plan 2" {
		t.Errorf("closed %q", got)
	}
	on.tabsWithSide(first, "")
	if got := closeSide(t, srv, first); got != "" {
		t.Errorf("closed %q when there was none", got)
	}
}

// A window going to the tab gets the view once for each revision.
func TestSideOnArriving(t *testing.T) {
	srv, _, first, second, _, off := sideWindows(t)
	openSide(t, srv, first, "One", "x")
	check := func(when string, want ...string) {
		t.Helper()
		if got := off.sidesUntilQuiet(first); !slices.Equal(got, want) {
			t.Errorf("%s: sent %q, want %q", when, got, want)
		}
	}
	// arrive is a visit, with what was sent during it.
	arrive := func(when string, want ...string) {
		t.Helper()
		off.show(first, 80, 24, first)
		check(when, want...)
		off.goes(srv, second)
	}
	arrive("arriving", "One")
	arrive("back at the same revision")
	openSide(t, srv, first, "Two", "x")
	check("set while away")
	arrive("back at a new revision", "Two")
	closeSide(t, srv, first)
	openSide(t, srv, first, "Three", "x")
	arrive("closed and opened again", "Three")

	fresh := pipeClient(t, srv)
	fresh.hello()
	fresh.show(first, 80, 24, first)
	if got := fresh.sidesUntilQuiet(first); !slices.Equal(got, []string{"Three"}) {
		t.Errorf("a new connection was sent %q", got)
	}
}

// Each view set on a tab has a higher revision than the last, whatever the
// clock says, so a window never takes new content for old.
func TestSideRevAlwaysIncreases(t *testing.T) {
	var ss sides
	at := time.Now()
	var last int64
	for i, when := range []time.Time{at, at, at.Add(-time.Hour), at.Add(time.Second), at} {
		if i == 2 {
			ss.remove("a", nil)
		}
		v, err := side.New("Plan", "x", side.Text, when)
		if err != nil {
			t.Fatal(err)
		}
		if _, v = ss.set("a", v); v.Rev <= last {
			t.Errorf("set %d has revision %d, after %d", i, v.Rev, last)
		}
		last = v.Rev
	}
}

// A view opening moves no window, and nothing reaches the tab's program.
func TestSideChangesNoFocus(t *testing.T) {
	srv, ts, first, _, _, _, _ := offerServer(t)
	echo := newEcho(t, ts, t.TempDir(), focusEcho)
	waitAsked(t, ts, echo)
	c := pipeClient(t, srv)
	c.hello()
	c.show(echo, 80, 24, echo)
	waitReports(t, ts, echo, "^[[I")
	w := srv.windowsOn(echo)[0]
	before := screenOf(ts, echo)
	openSide(t, srv, echo, "Plan", "# hello")
	openSide(t, srv, first, "Another tab's", "# hello")
	c.next("the side view", isType(protocol.TypeSide))
	waitReports(t, ts, echo, "^[[I")
	if got := w.focusedNow(); got != echo {
		t.Errorf("the window is on %q, want %q", got, echo)
	}
	if cols, rows, _ := w.shownSize(echo); cols != 80 || rows != 24 {
		t.Errorf("shown at %dx%d", cols, rows)
	}
	if got := screenOf(ts, echo); got != before {
		t.Errorf("the screen went from %q to %q", before, got)
	}
}

// A window that stays on the tab through a restart gets the view again when
// it reconnects.
func TestSideSurvivesARestart(t *testing.T) {
	dir := setup(t)
	r := runServer(t, dir)
	c := dial(t)
	c.hello()
	id := c.newTab("command", "sleep", "60")
	if reply := sideCall(t, id, "Plan", "# hello"); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	rev := c.tabsWithSide(id, "Plan").Rev
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, r)

	runServer(t, dir)
	asTheUser()
	c = dial(t)
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	// At once, as a window does: the tab may still be on its way back.
	c.show(id, 80, 24, id)
	var info *protocol.SideInfo
	var got *side.View
	c.next("the side view and the tab list", func(m protocol.Message) bool {
		if m.Type == protocol.TypeSide && m.Tab == id {
			got = m.Side
		}
		if s := sideIn(m, id); s != nil {
			info = s
		}
		return got != nil && info != nil
	})
	if got.Title != "Plan" || got.Text != "# hello" || got.Rev != rev || info.Rev != rev {
		t.Errorf("after the restart %+v, listed as %+v; the revision was %d", got, info, rev)
	}
	c.waitBack(id)
	if reply := sideCall(t, id, "Plan", "# again"); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	if m := c.next("the next one", isType(protocol.TypeSide)); m.Side.Rev <= rev || m.Side.Text != "# again" {
		t.Errorf("the next one is %+v, after revision %d", m.Side, rev)
	}
}

// waitBack waits until tab id has been brought back.
func (c *testClient) waitBack(id string) {
	c.t.Helper()
	c.waitScreen(id, "the tab to be back", func(rows []string) bool { return len(rows) == 24 })
}

// sideCall is side-open over the socket.
func sideCall(t *testing.T, caller, title, text string) protocol.Message {
	t.Helper()
	callsFrom(t, programOf(t, caller))
	c := dial(t)
	args, _ := json.Marshal(map[string]string{"title": title, "text": text, "format": "markdown"})
	c.send(protocol.Message{Type: protocol.TypeCall, Op: "side-open", Caller: caller, Args: args})
	return c.next("the reply", isType(protocol.TypeReply))
}

func TestSideGoes(t *testing.T) {
	end := func(reason string) func(*testing.T, *Tabs, string) {
		return func(t *testing.T, ts *Tabs, id string) {
			mustTake(t, ts, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionEnd", SessionID: "s1", Reason: reason})
		}
	}
	for _, tc := range []struct {
		name string
		do   func(*testing.T, *Tabs, string)
		goes bool
	}{
		{"tab closed", func(_ *testing.T, ts *Tabs, id string) { ts.Close(id) }, true},
		{"exit", end("prompt_input_exit"), true},
		{"logout", end("logout"), true},
		{"clear", end("clear"), false},
		{"other", end("other"), false},
		{"no reason", end(""), false},
		{"Claude vanished", func(t *testing.T, ts *Tabs, id string) {
			ts.update(id, func(r *store.TabRecord) bool {
				c := *r.Claude
				c.PID = 1 << 30
				r.Claude = &c
				return true
			})
			ts.checkClaudesOnce()
			if state(ts, id) != "" {
				t.Fatal("the Claude is still there")
			}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ts, first, second, _, off := sideWindows(t)
			mustTake(t, ts, first, ts.Get(first).Term.ProgramPID(), claude.Event{Name: "SessionStart", SessionID: "s1"})
			openSide(t, srv, first, "Plan", "x")
			openSide(t, srv, second, "Other", "x")
			off.tabsWithSide(first, "Plan")
			tc.do(t, ts, first)
			if tc.goes {
				eventually(t, 5*time.Second, "the view and its file to go", func() bool {
					return sideNow(srv, first) == "" && sideSaved(t, first) == ""
				})
				off.tabsWithSide(first, "")
			} else {
				time.Sleep(100 * time.Millisecond)
				if sideNow(srv, first) != "Plan" || sideSaved(t, first) != "Plan" {
					t.Errorf("has %q, saved %q", sideNow(srv, first), sideSaved(t, first))
				}
			}
			if sideNow(srv, second) != "Other" || sideSaved(t, second) != "Other" {
				t.Error("the other tab's view went")
			}
		})
	}
}

// A window closes the view it names, not one the agent has put there since.
func TestSideCloseNamesIt(t *testing.T) {
	srv, _, first, _, on, off := sideWindows(t)
	openSide(t, srv, first, "Old", "x")
	openSide(t, srv, first, "New", "x")
	for _, title := range []string{"Old", ""} {
		on.send(protocol.Message{Type: protocol.TypeSideClose, Tab: first, Title: title})
		on.sidesUntilQuiet(first)
		if sideNow(srv, first) != "New" || sideSaved(t, first) != "New" {
			t.Fatalf("closing %q left %q, saved %q", title, sideNow(srv, first), sideSaved(t, first))
		}
	}
	off.tabsWithSide(first, "New")
	on.send(protocol.Message{Type: protocol.TypeSideClose, Tab: first, Title: "New"})
	off.tabsWithSide(first, "")
	eventually(t, 5*time.Second, "its file to go", func() bool { return sideSaved(t, first) == "" })
}

func TestSideRefusesAFloatShell(t *testing.T) {
	srv, ts, _ := harnessTabServer(t)
	harness := srv.ensureHarness()
	if harness == "" {
		t.Fatal("no harness")
	}
	openSide(t, srv, harness, "Overview", "x")
	if _, _, fail := trySide(t, srv, shellOf(t, ts, harness), "Plan", "x"); fail != "a shell in a float can't have a side view" {
		t.Errorf("a shell in a float: %q", fail)
	}
	if err := sideRefused(store.TabRecord{FloatShell: true}); err == nil || err.Error() != "a shell in a float can't have a side view" {
		t.Errorf("a float's own shell: %v", err)
	}
	for _, rec := range []store.TabRecord{{FloatOf: harness, Space: "notes/notes"}, {PanelOf: "tally/side"}} {
		if err := sideRefused(rec); err == nil || !strings.Contains(err.Error(), "plugin") {
			t.Errorf("%+v: %v", rec, err)
		}
	}
	if _, _, fail := trySide(t, srv, "nope", "Plan", "x"); fail != "no such tab" {
		t.Errorf("an unknown tab: %q", fail)
	}
	if _, _, fail := trySide(t, srv, "", "Plan", "x"); fail != "a side view has to come from an InOut tab" {
		t.Errorf("no tab: %q", fail)
	}
	if _, _, fail := trySide(t, srv, harness, " ", "x"); fail != "give it a title" {
		t.Errorf("no title: %q", fail)
	}
	if got := sideNow(srv, harness); got != "Overview" {
		t.Errorf("a refused view replaced the last: %q", got)
	}
}

// Files that can't be used go at the start, and the good one is kept.
func TestSideBadFile(t *testing.T) {
	setup(t)
	dir := filepath.Join(paths.StateDir(), "side")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	good, broken, empty, held, gone := newID(), newID(), newID(), newID(), newID()
	view := `{"title":"Plan","text":"x","format":"text","rev":5,"at":"2026-12-16T14:02:00Z"}`
	for name, text := range map[string]string{
		good + ".json": view, held + ".json": view, gone + ".json": view, "a b.json": view,
		broken + ".json": "{", empty + ".json": "{}", good + ".json.tmp": "{",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ts := newTabs(t)
	ts.mu.Lock()
	for _, id := range []string{good, broken, empty} {
		ts.pending[id] = store.TabRecord{ID: id}
	}
	ts.heldAside[held] = store.TabRecord{ID: held}
	ts.mu.Unlock()
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	if sideNow(srv, good) != "Plan" || sideNow(srv, held) != "Plan" {
		t.Error("a good file wasn't read")
	}
	for _, id := range []string{broken, empty, gone, "a b"} {
		if got := sideNow(srv, id); got != "" {
			t.Errorf("%s has %q", id, got)
		}
	}
	var left []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	want := []string{good + ".json", held + ".json"}
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Errorf("left %q, want %q", left, want)
	}
}

// A tab whose program exited while no server ran takes its view along.
func TestSideGoesWithATabThatCantComeBack(t *testing.T) {
	setup(t)
	id := newID()
	var ss sides
	v, _ := side.New("Plan", "x", side.Text, time.Now())
	ss.set(id, v)
	ss.save(id)
	if err := os.MkdirAll(filepath.Dir(paths.HolderExit(id)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.HolderExit(id), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ts := newTabs(t)
	records := prepareStart(ts, []store.TabRecord{{ID: id, Kind: "command", Argv: []string{"true"}}})
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	if sideNow(srv, id) != "Plan" {
		t.Fatal("the view of a tab still to come back wasn't read")
	}
	told := false
	ts.onEnded(func(id string) {
		told = true
		if ts.startMu.TryLock() {
			ts.startMu.Unlock()
		} else {
			t.Error("told of the tab ending with startMu held")
		}
		srv.sideTabEnded(id)
	})
	ts.restore(records)
	if !told {
		t.Error("not told of the tab ending")
	}
	if sideNow(srv, id) != "" || sideSaved(t, id) != "" {
		t.Errorf("has %q, saved %q", sideNow(srv, id), sideSaved(t, id))
	}
}

// idleClient is a window's server side that nothing is written from, so what
// waits for it can be looked at. The server doesn't know of it.
func idleClient(t *testing.T, srv *Server) *client {
	t.Helper()
	ours, theirs := net.Pipe()
	t.Cleanup(func() { ours.Close(); theirs.Close() })
	c := newClient(srv, theirs, "idle")
	c.greeted = true
	return c
}

// A tab list made before a view was set never reaches a window after the
// view: without the view in it, it would say the view had closed.
func TestSideNeverBeforeAnOlderList(t *testing.T) {
	for _, tc := range []struct {
		name string
		send func(srv *Server, id string, v side.View, w *client)
	}{
		{"set", func(srv *Server, id string, v side.View, _ *client) { srv.setSide(id, v) }},
		{"arriving", func(srv *Server, id string, v side.View, w *client) {
			srv.sides.set(id, v)
			w.sideFor(id)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, first, _, on, _, _ := offerServer(t)
			w := srv.windowsOn(first)[0]
			on.sidesUntilQuiet(first)
			// The list is made once for every client, then queued for each in
			// turn, which waits for that client's lock: so it waits, made, on
			// either side of the window.
			before, after := idleClient(t, srv), idleClient(t, srv)
			before.mu.Lock()
			after.mu.Lock()
			var wg sync.WaitGroup
			wg.Add(2)
			go func() { defer wg.Done(); srv.sendTabsTo([]*client{before, w, after}) }()
			time.Sleep(200 * time.Millisecond) // for the list to be made
			v, _ := side.New("Plan", "x", side.Text, time.Now())
			go func() { defer wg.Done(); tc.send(srv, first, v, w) }()
			time.Sleep(200 * time.Millisecond) // for the view to be sent, if it doesn't wait
			before.mu.Unlock()
			sent := false
			on.next("the older list", func(m protocol.Message) bool {
				sent = sent || m.Type == protocol.TypeSide
				return m.Type == protocol.TypeTabs
			})
			if sent {
				t.Error("the view was sent before a list made without it")
			}
			after.mu.Unlock()
			wg.Wait()
			if got := on.sidesUntilQuiet(first); !sent && !slices.Equal(got, []string{"Plan"}) {
				t.Errorf("then sent %q", got)
			}
		})
	}
}

// A view still waiting to be written as it closes is dropped: the list that
// says it closed takes the place of one waiting ahead of it.
func TestSideClosedWhileWaitingIsNotSent(t *testing.T) {
	srv, _, first, second, _, _, _ := offerServer(t)
	c := idleClient(t, srv)
	for _, id := range []string{first, second} {
		v, _ := side.New("Plan", "x", side.Text, time.Now())
		srv.sides.set(id, v)
		srv.sendTabsTo([]*client{c})
		c.sideFor(id)
	}
	srv.sides.remove(first, nil)
	srv.sendTabsTo([]*client{c})
	var waiting []string
	for _, m := range c.queue {
		waiting = append(waiting, m.Type+" "+m.Tab)
	}
	if want := []string{"tabs ", "side " + second}; !slices.Equal(waiting, want) {
		t.Errorf("waiting %q, want %q", waiting, want)
	}
}

// A tab that has gone, and so is in no list, has no view sent, though its
// view goes a moment after it does.
func TestSideOfATabThatHasGoneIsNotSent(t *testing.T) {
	srv, _, _, _, _, _, _ := offerServer(t)
	c := idleClient(t, srv)
	v, _ := side.New("Plan", "x", side.Text, time.Now())
	gone := newID()
	srv.sides.set(gone, v)
	c.sideFor(gone)
	if len(c.queue) != 0 {
		t.Errorf("sent %+v", c.queue)
	}
}

// What a window was sent for a tab is forgotten when the tab goes.
func TestSideSentIsForgottenWithTheTab(t *testing.T) {
	srv, ts, first, _, on, _, _ := offerServer(t)
	w := srv.windowsOn(first)[0]
	sent := func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		_, ok := w.sentSide[first]
		return ok
	}
	openSide(t, srv, first, "Plan", "x")
	on.next("the side view", isType(protocol.TypeSide))
	if !sent() {
		t.Fatal("not noted as sent")
	}
	ts.Close(first)
	eventually(t, 5*time.Second, "it to be forgotten", func() bool { return !sent() })
}

// Only an id InOut made names a file.
func TestSideFileIsNeverAPath(t *testing.T) {
	dir := setup(t)
	var ss sides
	for _, id := range []string{"", "..", "../tabs", "a/b", dir + "/x"} {
		v, _ := side.New("Plan", "x", side.Text, time.Now())
		ss.set(id, v)
		ss.save(id)
	}
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			t.Errorf("wrote %s", path)
		}
		return nil
	})
}

// A view that can't be saved still shows, and the older one's file goes
// rather than coming back after a restart.
func TestSideShowsWhenItCantBeSaved(t *testing.T) {
	srv, _, first, _, on, _ := sideWindows(t)
	openSide(t, srv, first, "Old", "x")
	// WriteFile's temporary file can't be made where there is a folder.
	if err := os.Mkdir(filepath.Join(paths.StateDir(), "side", first+".json.tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	openSide(t, srv, first, "New", "x")
	on.tabsWithSide(first, "New")
	if got := sideNow(srv, first); got != "New" {
		t.Errorf("has %q", got)
	}
	if got := sideSaved(t, first); got != "" {
		t.Errorf("the file has %q", got)
	}
}

// Views set at once, some as the tab closes, leave the file as memory has it
// and the window with the last one.
func TestSideSetAtOnce(t *testing.T) {
	srv, ts, first, second, on, _ := sideWindows(t)
	var wg sync.WaitGroup
	for i := range 20 {
		for _, id := range []string{first, second} {
			wg.Add(1)
			go func() { defer wg.Done(); trySide(t, srv, id, fmt.Sprint("View ", i), "x") }()
		}
		if i == 10 {
			wg.Add(1)
			go func() { defer wg.Done(); ts.exited(second, "its program exited") }()
		}
	}
	wg.Wait()
	now := sideNow(srv, first)
	if got := sideSaved(t, first); got != now || now == "" {
		t.Errorf("has %q, saved %q", now, got)
	}
	if got := on.sidesUntilQuiet(first); len(got) == 0 || got[len(got)-1] != now {
		t.Errorf("has %q, the window was sent %q", now, got)
	}
	if sideNow(srv, second) != "" || sideSaved(t, second) != "" {
		t.Errorf("the closed tab has %q, saved %q", sideNow(srv, second), sideSaved(t, second))
	}
	// One that had passed the first check as the tab went.
	v, _ := side.New("Late", "x", side.Text, time.Now())
	if _, err := srv.setSide(second, v); err == nil || err.Error() != "no such tab" {
		t.Errorf("a view for a tab that has gone: %v", err)
	}
	if sideNow(srv, second) != "" || sideSaved(t, second) != "" {
		t.Error("a view was left for a tab that has gone")
	}
}

// Floats draw no side view, so a tab shown only in one, as a harness is over
// another session, is told its view isn't on screen.
func TestSideIsNotOnScreenInAFloat(t *testing.T) {
	srv, _, first, second, on, _ := sideWindows(t)
	on.show(first, 80, 24, second, first) // first in a float over second
	eventually(t, 10*time.Second, "the float to be noted", func() bool {
		return slices.ContainsFunc(srv.windowsOn(first), func(c *client) bool { return c.focusedNow() == first })
	})
	if onScreen, _ := openSide(t, srv, first, "Plan", "x"); onScreen {
		t.Error("said to be on screen")
	}
}
