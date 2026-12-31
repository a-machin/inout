package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// writeLog is session's transcript from now on. With sameStamp it's as old as
// the one it replaces.
func writeLog(h *harness, session, data string, sameStamp bool) {
	h.t.Helper()
	path := filepath.Join(h.m.home, ".claude", "projects", "-home-me-inout", session+".jsonl")
	was, err := os.Stat(path)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		h.t.Fatal(err)
	}
	if !sameStamp {
		return
	}
	if was.Size() != int64(len(data)) {
		h.t.Fatalf("%d bytes in place of %d", len(data), was.Size())
	}
	if err := os.Chtimes(path, was.ModTime(), was.ModTime()); err != nil {
		h.t.Fatal(err)
	}
}

// freshChanges opens Changes with tab on open and nothing read, and gives what
// reads its first session.
func freshChanges(h *harness, on string) (*changesFloat, tea.Cmd) {
	h.t.Helper()
	h.press("esc")
	h.m.SelectTab(on)
	h.m.editsKept, h.m.changes = nil, nil
	f := &changesFloat{project: "p"}
	h.m.OpenFloat(f)
	edits, _ := f.reads(h.m)
	return f, edits
}

// readNext reads one session, and gives what reads the one after.
func readNext(h *harness, read tea.Cmd) changesRead {
	h.t.Helper()
	msg, ok := read().(changesRead)
	if !ok {
		h.t.Fatal("nothing was read")
	}
	h.update(msg)
	return msg
}

// The session the user is on is read and listed first, though another comes before
// it and has newer edits, and it shows while the rest are read.
func TestChangesShowsEachSessionAsItIsRead(t *testing.T) {
	h := changesWindow(t)
	_, read := freshChanges(h, "f")
	if got := h.plain(); !strings.Contains(got, "Reading what the sessions did…") {
		t.Fatalf("with nothing read:\n%s", got)
	}
	msg := readNext(h, read)
	got := h.plain()
	inTurn(t, got, "Read 1 of 2 sessions…", "feat/drag", "beta.go")
	if strings.Contains(got, "alpha.go") || msg.next == nil {
		t.Fatalf("both sessions were read at once:\n%s", got)
	}
	if msg = readNext(h, msg.next); msg.next != nil {
		t.Fatal("there's more to read after the last session")
	}
	got = h.plain()
	inTurn(t, got, "Claude sessions in open tabs", "feat/drag", "beta.go", "feat/palette", "alpha.go")
	if strings.Contains(got, "Read 2 of 2") {
		t.Fatalf("still reading:\n%s", got)
	}
}

// Opened for a session, from Catch me up or the timeline, that one is first.
func TestChangesOpenedForASessionHasItFirst(t *testing.T) {
	h := changesWindow(t)
	h.press("esc")
	h.m.SelectTab("a")
	loadActivity(h, h.m.goToChanges("p", "session-f"))
	inTurn(t, h.plain(), "beta.go", "alpha.go")
}

// Opened again, the page shows what it read last time at once, and reads only
// the session that has changed since.
func TestChangesReadsAgainOnlyWhatChanged(t *testing.T) {
	h := changesWindow(t)
	h.press("esc")
	// Changed without a sign of it, so it shows only if the file is read.
	writeLog(h, "session-a", editLog("session-a", "/home/me/inout/gamma.go", 9, 1), true)
	writeLog(h, "session-f", editLog("session-f", "/home/me/inout/delta.go", 8, 3), false)
	cmd := h.press("ctrl+b", "V")
	inTurn(t, h.plain(), "Read 0 of 2 sessions…", "alpha.go", "beta.go")
	loadActivity(h, cmd)
	got := h.plain()
	inTurn(t, got, "alpha.go", "delta.go", "delta.go", "delta.go")
	if strings.Contains(got, "gamma.go") || strings.Contains(got, "beta.go") {
		t.Fatalf("read again:\n%s", got)
	}
	// r goes by the same rule.
	loadActivity(h, h.press("r"))
	if got := h.plain(); !strings.Contains(got, "alpha.go") || strings.Contains(got, "gamma.go") {
		t.Fatalf("after r:\n%s", got)
	}
}

// A session that can't be read any more doesn't go on showing what it had.
func TestChangesDropsASessionItCannotRead(t *testing.T) {
	h := changesWindow(t)
	if err := os.Remove(filepath.Join(h.m.home, ".claude", "projects", "-home-me-inout", "session-f.jsonl")); err != nil {
		t.Fatal(err)
	}
	loadActivity(h, h.press("r"))
	got := h.plain()
	inTurn(t, got, "1 couldn't be read", "alpha.go")
	if strings.Contains(got, "beta.go") {
		t.Fatalf("it still shows:\n%s", got)
	}
}

// rowShowing is the row of the window with want in it.
func rowShowing(h *harness, want string) int {
	h.t.Helper()
	at := slices.IndexFunc(strings.Split(h.plain(), "\n"), func(l string) bool { return strings.Contains(l, want) })
	if at < 0 {
		h.t.Fatalf("no %q:\n%s", want, h.plain())
	}
	return at
}

// Edits that come above the highlighted one don't move it.
func TestChangesStaysPutAsEditsCome(t *testing.T) {
	h := changesWindow(t)
	writeLog(h, "session-a", editLog("session-a", "/home/me/inout/alpha.go", 9, 59), false)
	writeLog(h, "session-f", editLog("session-f", "/home/me/inout/beta.go", 10, 59), false)
	f, read := freshChanges(h, "main") // which has no edits of its own
	msg := readNext(h, read)
	h.press("j", "enter")
	was, pick := rowShowing(h, "old57"), f.state(h.m).pick
	readNext(h, msg.next)
	if now := rowShowing(h, "old57"); now != was || f.state(h.m).pick != pick {
		t.Fatalf("the open edit went from row %d to %d:\n%s", was, now, h.plain())
	}
	h.press("g", "g")
	inTurn(t, h.plain(), "feat/drag", "beta.go")
}

// The edit that was highlighted last time is again once its session is read,
// and until then the highlight isn't taken to be the user's choice.
func TestChangesFindsItsEditOnceItIsRead(t *testing.T) {
	h := changesWindow(t)
	h.press("j")
	pick := changesPageOf(h).state(h.m).pick
	h.press("esc")
	h.m.editsKept = nil
	cmd := h.press("ctrl+b", "V")
	h.plain()
	loadActivity(h, cmd)
	h.plain()
	if got := changesPageOf(h).state(h.m).pick; got != pick {
		t.Fatalf("the highlight went from %q to %q", pick, got)
	}
}

// A file git lists could be one a session still to be read has changed.
func TestChangesHoldsGitsPartBackUntilAllAreRead(t *testing.T) {
	h := changesWindow(t)
	f, read := freshChanges(h, "a")
	msg := readNext(h, read)
	file := func(name string) gitFile { return gitFile{"M", "/home/me/inout/" + name, name, "/home/me/inout"} }
	h.update(changesGit{f: f, ctx: msg.ctx, answer: gitAnswer{files: []gitFile{file("beta.go"), file("go.sum")}}})
	got := h.plain()
	inTurn(t, got, "alpha.go", "ALSO CHANGED", "Listed once every session's edits are read")
	if strings.Contains(got, "go.sum") || strings.Contains(got, "beta.go") {
		t.Fatalf("git's part shows too soon:\n%s", got)
	}
	readNext(h, msg.next)
	got = h.plain()
	inTurn(t, got, "beta.go", "ALSO CHANGED", "M go.sum")
	if strings.Contains(got, "M beta.go") {
		t.Fatalf("a recorded file is in git's part:\n%s", got)
	}
}

// What's kept is the last page's first, then what was kept of other open
// sessions, and never more than the limit.
func TestChangesKeepsNoMoreThanItsLimit(t *testing.T) {
	kept := func(session string, size int) *sessionEdits { return &sessionEdits{session: session, size: size} }
	m := &Model{}
	for _, s := range []string{"a", "b", "c", "d", "e"} {
		m.allTabs = append(m.allTabs, protocol.TabInfo{ID: s, ClaudeSession: s})
	}
	m.editsKept = []*sessionEdits{kept("a", 1), kept("gone", 1), kept("c", maxEditsKept/2), kept("d", maxEditsKept/2), kept("e", 9)}
	m.keepEdits(&changesFloat{sources: []*changeSource{
		{session: "a", edits: kept("a", maxEditsKept/4)}, {session: "b", edits: kept("b", maxEditsKept+1)}, {session: "x", failed: true},
	}})
	var got []string
	total := 0
	for _, e := range m.editsKept {
		got, total = append(got, e.session), total+e.size
	}
	if !slices.Equal(got, []string{"a", "c", "e"}) || total > maxEditsKept {
		t.Fatalf("kept %q, %d bytes", got, total)
	}
}

// With thousands of edits only those in view are drawn.
func TestChangesDrawsOnlyWhatIsInView(t *testing.T) {
	h := changesWindow(t)
	f := changesPageOf(h)
	for _, l := range f.list(h.m, 100) {
		if (l.head || l.entry >= 0) && l.draw == nil {
			t.Fatalf("an edit's line is worked out before it's in view: %q", l.text)
		}
	}
}

// longLog is a transcript of one edit that adds n lines to file.
func longLog(session, file, hour string, n int) string {
	added := strings.Repeat(`\nmore`, n)
	return fmt.Sprintf(`{"type":"assistant","sessionId":%[1]q,"timestamp":"2026-12-17T%[3]s:00:00Z","message":{"content":[{"type":"tool_use","id":"long","name":"Edit","input":{"file_path":%[2]q,"old_string":"first","new_string":"first%[4]s\nlast"}}]}}
{"type":"user","sessionId":%[1]q,"timestamp":"2026-12-17T%[3]s:00:00Z","message":{"content":[{"type":"tool_result","tool_use_id":"long"}]}}
`, session, file, hour, added)
}

// With the user part way down a long patch, edits that come under it or over
// it leave the patch where it is.
func TestChangesHoldsALongPatchStill(t *testing.T) {
	for _, on := range []string{"a", "main"} { // the new edits go under it, and over it
		h := changesWindow(t)
		// One listed under the patch from the start: what comes goes between them.
		for i := range h.m.allTabs {
			if h.m.allTabs[i].ID == "k" {
				h.m.allTabs[i].ClaudeSession = "session-k"
			}
		}
		logs := filepath.Join(h.m.home, ".claude", "projects", "-home-me-inout")
		if err := os.WriteFile(filepath.Join(logs, "session-k.jsonl"), []byte(editLog("session-k", "/home/me/inout/kiln.go", 8, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		writeLog(h, "session-a", longLog("session-a", "/home/me/inout/alpha.go", "09", 90), false)
		writeLog(h, "session-f", editLog("session-f", "/home/me/inout/beta.go", 10, 20), false)
		f, read := freshChanges(h, on)
		msg := readNext(h, readNext(h, read).next)
		if msg.next == nil || len(f.shown(h.m)) != 2 {
			t.Fatalf("%d edits are listed, want alpha.go's and kiln.go's", len(f.shown(h.m)))
		}
		h.press("enter")
		h.plain()
		h.press("j", "j", "j", "j", "j")
		h.plain()
		lines := f.list(h.m, 100)
		if f.top == 0 || lines[f.top].head || lines[f.top].entry != 0 {
			t.Fatalf("on %s: the top line, %d, isn't inside the patch", on, f.top)
		}
		into := func() int {
			w, _ := f.size(h.m)
			lines := f.list(h.m, w)
			return f.top - slices.IndexFunc(lines, func(l changeLine) bool {
				return l.head && strings.HasSuffix(f.shown(h.m)[l.entry].Path, "alpha.go")
			})
		}
		was := into()
		readNext(h, msg.next)
		h.plain()
		if now := into(); now != was {
			t.Fatalf("on %s: the top went from %d lines into the patch to %d", on, was, now)
		}
	}
}

// The pointer can move after a session is read and before the page is drawn
// again, when the highlighted edit has gone up the list by more than the page
// had scrolled.
func TestChangesPointerBeforeTheNextDrawing(t *testing.T) {
	h := changesWindow(t)
	writeLog(h, "session-a", editLog("session-a", "/home/me/inout/alpha.go", 9, 59), false)
	writeLog(h, "session-f", editLog("session-f", "/home/me/inout/beta.go", 8, 5), false)
	f, read := freshChanges(h, "main")
	loadActivity(h, read)
	h.press("G") // beta.go's oldest, under all of alpha.go's
	h.plain()
	top := f.top
	pick := f.shown(h.m)[len(f.shown(h.m))-1]
	// The same edit, now in a session with a newer one.
	log := editLog("session-f", "/home/me/inout/beta.go", 8, 5) + editLog("session-f", "/home/me/inout/beta.go", 10, 1)
	writeLog(h, "session-f", log, false)
	loadActivity(h, h.press("r"))
	if f.state(h.m).pick != pick.key || top == 0 {
		t.Fatalf("the highlight isn't on the last edit, or the page never scrolled: top %d", top)
	}
	_, page := f.size(h.m)
	for y := range page + 3 {
		f.HoverAt(h.m, 5, y) // it mustn't look before the first line
	}
	if f.top < 0 {
		t.Fatalf("the top line is %d", f.top)
	}
	h.plain()
}

// An edit opened from the timeline is in view even when its session's edits
// were on the page already.
func TestShowEditScrollsToAnEditKeptFromBefore(t *testing.T) {
	h := changesWindow(t)
	writeLog(h, "session-a", editLog("session-a", "/home/me/inout/alpha.go", 9, 59), false)
	f, read := freshChanges(h, "a")
	readNext(h, read) // and the page is closed before the second
	last := f.shown(h.m)[58]
	if pick := f.state(h.m).pick; pick != "" {
		t.Fatalf("an edit was picked: %q", pick)
	}
	h.press("esc")
	loadActivity(h, h.m.showEdit("session-a", last.Event))
	if got := h.plain(); !strings.Contains(got, "+ new0") {
		t.Fatalf("the edit isn't in view:\n%s", got)
	}
}

// With the page at its top and nothing opened, what a session has done since
// is seen there, not put out of sight above.
func TestChangesAtTheTopShowsWhatIsNew(t *testing.T) {
	h := changesWindow(t)
	h.press("esc")
	h.m.SelectTab("a")
	writeLog(h, "session-a", editLog("session-a", "/home/me/inout/alpha.go", 9, 50), false)
	loadActivity(h, h.press("ctrl+b", "V"))
	h.press("g", "g")
	h.plain()
	writeLog(h, "session-a", editLog("session-a", "/home/me/inout/alpha.go", 9, 55), false)
	loadActivity(h, h.press("r"))
	h.plain()
	if f := changesPageOf(h); f.top != 0 {
		t.Fatalf("the page went down %d lines", f.top)
	}
}

// Going down a long patch with the keys counts as having scrolled: an edit
// remembered from last time doesn't take the page to it.
func TestChangesScrolledByKeysIsNotTakenAway(t *testing.T) {
	h := changesWindow(t)
	remembered := changesPageOf(h).shown(h.m)[1] // beta.go's
	writeLog(h, "session-a", longLog("session-a", "/home/me/inout/alpha.go", "09", 90), false)
	f, read := freshChanges(h, "a")
	msg := readNext(h, read)
	s := f.state(h.m)
	s.open, s.pick = f.shown(h.m)[0].key, remembered.key
	h.plain()
	h.press("j", "j", "j")
	h.plain()
	top := f.top
	if top == 0 || s.pick != remembered.key {
		t.Fatalf("at line %d, with %q highlighted", top, s.pick)
	}
	readNext(h, msg.next)
	h.plain()
	if f.top != top {
		t.Fatalf("the page went from line %d to %d", top, f.top)
	}
}

// The pointer is never taken to be on a line before the first.
func TestChangesPointerAboveTheList(t *testing.T) {
	h := changesWindow(t)
	f := changesPageOf(h)
	f.top = -5
	for y := range 5 {
		f.HoverAt(h.m, 5, y)
		if y != 1 { // which is the search
			f.Mouse(h.m, BlockMouse{Kind: MousePress, Button: tea.MouseLeft, X: 5, Y: y})
		}
	}
}
