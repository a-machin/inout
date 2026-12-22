package server

import (
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// sendHints sends hints as the program in tab caller, and gives the error.
func sendHints(t *testing.T, srv *Server, caller string, hints ...protocol.TabHint) string {
	t.Helper()
	_, errText := opCall(t, srv, "tab-hints", caller, map[string]any{"hints": hints})
	return errText
}

// hintsOf is the hints windows are sent for tab id.
func hintsOf(srv *Server, id string) []protocol.TabHint {
	list := srv.tabsMessage(srv.tabs.forWindows()).Tabs
	if i := slices.IndexFunc(list, func(t protocol.TabInfo) bool { return t.ID == id }); i >= 0 {
		return list[i].Hints
	}
	return nil
}

var addHint = protocol.TabHint{Key: "a", Label: "add", Press: "a"}

// A program's hints are its own tab's, whatever id it names, and windows hear
// of them when they change and not when they're sent again as they were.
func TestTabHintsAreTheCallersOwn(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "board", "other")
	board, other := ids["board"], ids["other"]
	w := windowOn(t, srv, other)
	if _, errText := opCall(t, srv, "tab-hints", board, map[string]any{"id": other, "tab": other, "hints": []protocol.TabHint{addHint}}); errText != "" {
		t.Fatal(errText)
	}
	want := []protocol.TabHint{addHint}
	has := func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && slices.ContainsFunc(m.Tabs, func(t protocol.TabInfo) bool { return len(t.Hints) > 0 })
	}
	w.next("tabs with the board's hints", has)
	if got := hintsOf(srv, board); !slices.Equal(got, want) {
		t.Errorf("the board's hints %v, want %v", got, want)
	}
	if got := hintsOf(srv, other); len(got) != 0 {
		t.Errorf("the tab it named has hints %v", got)
	}

	if changed, err := ts.SetHints(board, want, "", ""); changed || err != nil {
		t.Errorf("the same hints again: changed %v, %v", changed, err)
	}

	for name, caller := range map[string]string{"no tab": "", "a tab that's gone": "nosuchtab"} {
		if errText := sendHints(t, srv, caller, addHint); errText == "" {
			t.Errorf("%s: its hints were taken", name)
		}
	}
	if errText := sendHints(t, srv, board); errText != "" {
		t.Fatal(errText)
	}
	if got := hintsOf(srv, board); len(got) != 0 {
		t.Errorf("sent none, it still has %v", got)
	}
}

// At most eight, each key and label one plain line of at most 24 characters.
func TestTabHintsLimits(t *testing.T) {
	srv, _, ids, _ := callServer(t, "board")
	board := ids["board"]
	if errText := sendHints(t, srv, board,
		protocol.TabHint{Key: "\x1b[31ma\x1b[0m", Label: "add\na\tcard\x07", Press: "a"},
		protocol.TabHint{Key: strings.Repeat("k", 30), Label: strings.Repeat("é", 30), Press: strings.Repeat("p", 30)},
		protocol.TabHint{Key: "\x1b[2J", Label: "no key"},
		protocol.TabHint{Key: "x", Label: " \n "},
		protocol.TabHint{Key: "z", Label: "z" + strings.Repeat("\u0301", 5000)},
	); errText != "" {
		t.Fatal(errText)
	}
	want := []protocol.TabHint{
		{Key: "a", Label: "add a card", Press: "a"},
		{Key: strings.Repeat("k", 23) + "…", Label: strings.Repeat("é", 23) + "…"},
		{Key: "z", Label: "z" + strings.Repeat("\u0301", 95)},
	}
	if got := hintsOf(srv, board); !slices.Equal(got, want) {
		t.Errorf("hints %q, want %q", got, want)
	}

	if errText := sendHints(t, srv, board, slices.Repeat([]protocol.TabHint{addHint}, 12)...); errText != "" {
		t.Fatal(errText)
	}
	if got := hintsOf(srv, board); len(got) != 8 {
		t.Errorf("%d hints, want 8", len(got))
	}
}

// A shell and a Claude run programs that come and go without the tab ending,
// so their tabs have no hints to leave behind.
func TestTabHintsNotFromAShellOrClaude(t *testing.T) {
	srv, ts, _, dir := callServer(t)
	exactClaude(t, dir)
	for _, kind := range []string{"shell", "claude"} {
		id := mustNew(t, ts, kind, dir, kind)
		if errText := sendHints(t, srv, id, addHint); errText == "" {
			t.Errorf("a %s tab's hints were taken", kind)
		}
	}
}

// Hints outlive a server restart, as the program runs on and only sends them
// when they change, but not the program: one started again starts with none.
func TestTabHintsGoWithTheirProgram(t *testing.T) {
	dir := setup(t)
	want := []protocol.TabHint{addHint}
	hints := func(ts *Tabs, id string) []protocol.TabHint { return ts.Get(id).Record.Hints }
	set := func(ts *Tabs, id string) {
		t.Helper()
		if _, err := ts.SetHints(id, want, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	first := newTabs(t)
	id := mustNew(t, first, "command", dir, "board", "sleep", "60")
	set(first, id)
	first.DetachAll()
	second := newTabs(t)
	Start(second, saved(t))
	if got := hints(second, id); !slices.Equal(got, want) {
		t.Fatalf("after a server restart %v, want %v", got, want)
	}

	// Its holder lost with the server running: the tab comes back with
	// another program.
	if err := syscall.Kill(holderPID(t, id), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the tab to come back", func() bool { return second.Get(id).Gen == 1 })
	if got := hints(second, id); len(got) != 0 {
		t.Errorf("its program was started again, with the old one's hints %v", got)
	}

	// And with no server running.
	other := mustNew(t, second, "command", dir, "board", "sleep", "60")
	set(second, other)
	pid := holderPID(t, other)
	second.DetachAll()
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "the holder to go", func() bool { return !isRunning(pid) })
	third := newTabs(t)
	Start(third, saved(t))
	if got := hints(third, other); len(got) != 0 {
		t.Errorf("brought back with the old program's hints %v", got)
	}

	// A closed tab reopened.
	reopened := mustNew(t, third, "command", dir, "board", "sleep", "60")
	set(third, reopened)
	closeAndWait(t, third, reopened)
	got, err := third.Reopen("", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if h := got.Tab.Record.Hints; len(h) != 0 {
		t.Errorf("reopened with the old program's hints %v", h)
	}
}

// A reload that starts the program again drops its hints before the new one
// can send its own, so those stay.
func TestTabHintsReload(t *testing.T) {
	dir := setup(t)
	oldHolderBin(t)
	ts := newTabs(t)
	id := mustNew(t, ts, "command", dir, "board", "sleep", "60")
	if _, err := ts.SetHints(id, []protocol.TabHint{addHint}, "", ""); err != nil {
		t.Fatal(err)
	}
	fresh := []protocol.TabHint{{Key: "b", Label: "new"}}
	t.Cleanup(func() { restartLaunched = nil })
	var during []protocol.TabHint
	restartLaunched = func(id string) {
		during = ts.Get(id).Record.Hints
		ts.SetHints(id, fresh, "", "")
	}
	if got, err := ts.Reload(id); err != nil || got != Restarted {
		t.Fatalf("Reload = %q, %v", got, err)
	}
	if len(during) != 0 {
		t.Errorf("as the new program starts the tab has the old one's %v", during)
	}
	if got := ts.Get(id).Record.Hints; !slices.Equal(got, fresh) {
		t.Errorf("after the reload %v, want the new program's %v", got, fresh)
	}
}

// The forum and board programs themselves send their hints as they start and
// as what works in them changes.
func TestTabHintsFromTheForumAndBoard(t *testing.T) {
	srv, ts, _ := forumServer(t)
	ln, err := listen(paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	srv.wg.Add(1)
	go srv.accept(ln)
	t.Cleanup(func() { ln.Close() })
	board, err := srv.ensureBoardTab(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	forum, err := srv.ensureForumTab(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	first := func(id, key, label string) {
		t.Helper()
		eventually(t, 15*time.Second, key+" "+label+" first in "+id, func() bool {
			h := hintsOf(srv, id)
			return len(h) > 0 && h[0].Key == key && h[0].Label == label
		})
	}
	first(board, "a", "add")
	first(forum, "type", "to post")
	ts.Get(board).Term.SendKey(uv.Key{Code: 'a', Text: "a"})
	first(board, "⏎", "add")
	ts.Get(board).Term.SendKey(uv.Key{Code: uv.KeyEscape})
	first(board, "a", "add")
	ts.Get(forum).Term.SendKey(uv.Key{Code: 'h', Text: "h"})
	first(forum, "⏎", "post")
}

// An esc the board or the forum has no use for reaches the window on it, and
// one that closes its box doesn't.
func TestEscUnusedFromTheForumAndBoard(t *testing.T) {
	srv, ts, _ := forumServer(t)
	ln, err := listen(paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	srv.wg.Add(1)
	go srv.accept(ln)
	t.Cleanup(func() { ln.Close() })
	board, err := srv.ensureBoardTab(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	forum, err := srv.ensureForumTab(forumProject)
	if err != nil {
		t.Fatal(err)
	}
	w := pipeClient(t, srv)
	w.hello()
	isEsc := func(m protocol.Message) bool { return m.Type == protocol.TypeEscUnused }
	for _, v := range []struct{ id, list, box string }{{board, "a", "⏎"}, {forum, "type", "⏎"}} {
		first := func(key string) {
			t.Helper()
			eventually(t, 15*time.Second, key+" first in "+v.id, func() bool {
				h := hintsOf(srv, v.id)
				return len(h) > 0 && h[0].Key == key
			})
		}
		w.show(v.id, 80, 24, v.id)
		first(v.list)
		ts.Get(v.id).Term.SendKey(uv.Key{Code: 'a', Text: "a"})
		first(v.box)
		ts.Get(v.id).Term.SendKey(uv.Key{Code: uv.KeyEscape})
		first(v.list)
		w.none("an esc that closed the box", 200*time.Millisecond, isEsc)
		ts.Get(v.id).Term.SendKey(uv.Key{Code: uv.KeyEscape})
		if m := w.next("the esc with nothing to leave", isEsc); m.Tab != v.id {
			t.Errorf("the window was told of %q, want %q", m.Tab, v.id)
		}
	}
}

// A float's program says where it is and what goes at the far end of its
// title, as plain lines; windows get both, and they go when it sends none.
func TestTabHintsCarryTheFloatsTitle(t *testing.T) {
	srv, _, ids, _ := callServer(t, "board")
	board := ids["board"]
	send := func(args map[string]any) {
		t.Helper()
		if _, errText := opCall(t, srv, "tab-hints", board, args); errText != "" {
			t.Fatal(errText)
		}
	}
	title := func() (string, string) {
		list := srv.tabsMessage(srv.tabs.forWindows()).Tabs
		i := slices.IndexFunc(list, func(t protocol.TabInfo) bool { return t.ID == board })
		return list[i].Crumb, list[i].Aside
	}
	send(map[string]any{"hints": []protocol.TabHint{addHint}, "crumb": "Global › \x1b[31mDecisions\n› d17", "aside": strings.Repeat("a", 200)})
	if crumb, aside := title(); crumb != "Global › Decisions › d17" || aside != strings.Repeat("a", 79)+"…" {
		t.Errorf("crumb %q, aside %q", crumb, aside)
	}
	send(map[string]any{"hints": []protocol.TabHint{addHint}})
	if crumb, aside := title(); crumb != "" || aside != "" {
		t.Errorf("sent none, it still has %q and %q", crumb, aside)
	}
}
