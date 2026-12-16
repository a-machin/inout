package app

// These tests are about the project's notes as a float (notesfloat.go).

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// notesTabOf is owner's notes tab, running the notes editor.
func notesTabOf(id, owner string) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: "Notes", Kind: "command", FloatOf: owner, Running: true, Space: "notes/notes.project", Command: "/bin/inout builtin notes notebook"}
}

// notesWindow is a 200×50 window on tab on, with the notes plugin.
func notesWindow(t *testing.T, on string) *harness {
	t.Helper()
	h := listWindow(t, on)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: builtinNotes})
	h.srv.take()
	return h
}

// askedNotes presses ctrl+shift+e and gives the tab it asked for the notes of.
func askedNotes(t *testing.T, h *harness) string {
	t.Helper()
	h.srv.take()
	h.press("ctrl+shift+e")
	n := h.srv.last(t, protocol.TypeNew)
	if n.Space != "notes.project" || n.ID == "" {
		t.Fatalf("asked for %+v, want the notes space", n)
	}
	return n.FloatOf
}

// openNotesFloat opens the notes of owner's project, whose tab comes as nt.
func openNotesFloat(t *testing.T, h *harness, owner string) *spaceFloat {
	t.Helper()
	if of := askedNotes(t, h); of != owner {
		t.Fatalf("asked for notes of %q, want %q", of, owner)
	}
	bring(h, notesTabOf("nt", owner))
	wantFloat(t, h, "the notes", "space:notes.project")
	f := h.m.openSpaceFloat()
	if f.Tab() != "nt" {
		t.Fatalf("the notes show tab %q, want nt", f.Tab())
	}
	h.srv.take()
	return f
}

// notesTitle is the notes float's top border.
func notesTitle(h *harness) string {
	r := h.m.slotRect(h.m.OpenFloatNow())
	return ansi.Cut(strings.Split(h.plain(), "\n")[r.Y], r.X, r.X+r.W)
}

func typedTo(sent []protocol.Message, tab string) string {
	var out strings.Builder
	for _, m := range sent {
		switch {
		case m.Tab != tab:
		case m.Type == protocol.TypeKey:
			out.WriteString(m.Key.Text)
		case m.Type == protocol.TypePaste:
			out.WriteString("<" + m.Text + ">")
		}
	}
	return out.String()
}

func TestNotesOpensForProject(t *testing.T) {
	for _, on := range []string{"a1", "a2", "am", "fa"} { // anywhere in Alpha
		h := notesWindow(t, on)
		f := openNotesFloat(t, h, "am")
		if r, term := h.m.slotRect(f), termRect(h); r != term || !f.Dims() {
			t.Fatalf("on %s: at %+v, dims %v, want the terminal area %+v dimmed", on, r, f.Dims(), term)
		}
		if top := notesTitle(h); !strings.HasPrefix(top, "╭ Notes · Alpha ─") || !strings.HasSuffix(top, "─ ^⇧e close ╮") {
			t.Fatalf("on %s: top border %q", on, top)
		}
	}
}

func TestNotesAfterThePrefix(t *testing.T) {
	h := notesWindow(t, "a1")
	h.press("ctrl+b", "e")
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "am" || n.Space != "notes.project" {
		t.Fatalf("prefix e asked for %+v, want am's notes", n)
	}
	h.press("ctrl+b", "e")
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("prefix e again left %s up", f.Name())
	}
}

// The palette has one row for the notes, with their key, and it opens them.
func TestNotesFromThePalette(t *testing.T) {
	h := notesWindow(t, "a1")
	h.press("ctrl+alt+p")
	typeText(h, "notes for this project")
	var rows []string
	for _, l := range strings.Split(h.plain(), "\n") {
		if strings.Contains(l, "Notes for this project") {
			rows = append(rows, l)
		}
	}
	if len(rows) != 1 || !strings.Contains(rows[0], "^⇧e") {
		t.Fatalf("the palette's rows for the notes are %q, want one with their key", rows)
	}
	h.srv.take()
	h.press("enter")
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "am" || n.Space != "notes.project" {
		t.Fatalf("the palette asked for %+v, want am's notes", n)
	}
}

func TestNotesTopLevel(t *testing.T) {
	h := notesWindow(t, "l1")
	openNotesFloat(t, h, "h")
	if top := notesTitle(h); !strings.HasPrefix(top, "╭ Notes · ⌂ Top level ─") {
		t.Fatalf("top border %q", top)
	}
}

// Beta has no main agent: its notes belong to its first session, whichever
// is open. The editor finds the project's file from any of them.
func TestNotesWithNoMainAgent(t *testing.T) {
	h := notesWindow(t, "b2")
	openNotesFloat(t, h, "b1")
	if top := notesTitle(h); !strings.HasPrefix(top, "╭ Notes · Beta ─") {
		t.Fatalf("top border %q", top)
	}
	h.press("esc")
	h.m.SelectTab("b3")
	h.srv.take()
	h.press("ctrl+shift+e")
	h.srv.none(t, protocol.TypeNew)
	if f := h.m.openSpaceFloat(); f == nil || f.Tab() != "nt" {
		t.Fatalf("on b3 float %+v, want b1's notes tab", f)
	}
}

// Asked for again before their tab has come, from another session or in
// another window, the notes are asked for of the same tab: the server has
// one editor for it, where two would write the same file.
func TestNotesHaveOneEditorAskedForTwice(t *testing.T) {
	h := notesWindow(t, "b2")
	first := askedNotes(t, h)
	h.press("esc")
	h.m.SelectTab("b1")
	if again := askedNotes(t, h); again != first {
		t.Fatalf("asked for the notes of %q, then of %q", first, again)
	}
	for _, on := range []string{"b1", "b2", "b3"} {
		if other := askedNotes(t, notesWindow(t, on)); other != first {
			t.Fatalf("a window on %s asked for the notes of %q, want %q", on, other, first)
		}
	}
}

// Once their tab is there it's used, though the project has a main agent now.
func TestNotesKeepTheirEditor(t *testing.T) {
	h := notesWindow(t, "a1")
	bring(h, notesTabOf("nt", "a2"))
	h.srv.take()
	h.press("ctrl+shift+e")
	h.srv.none(t, protocol.TypeNew)
	if f := h.m.openSpaceFloat(); f == nil || f.Tab() != "nt" {
		t.Fatalf("float %+v, want a2's notes tab", f)
	}
}

// A notes tab from before the notes were the project's runs nvim on one
// session's note. It isn't taken for the project's, even when it's on the
// project's only tab.
func TestNotesLeaveAnOldNotesTabAlone(t *testing.T) {
	h := notesWindow(t, "b1")
	old := notesTabOf("old", "b1")
	old.Space, old.Command = "notes/notes.notes", "nvim /work/.nvim/fterm/notes/20261201-aaaa.md"
	only := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == "b2" || t.ID == "b3" })
	list := func(more ...protocol.TabInfo) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(only), more...), Projects: listProjects, Project: "pb"})
	}
	list(old)
	if of := askedNotes(t, h); of != "b1" {
		t.Fatalf("asked for notes of %q, want b1", of)
	}
	if f := h.m.openSpaceFloat(); f == nil || f.Tab() != "" {
		t.Fatalf("float %+v, want one waiting for its own tab", f)
	}
	list(old, notesTabOf("nt", "b1"))
	if f := h.m.openSpaceFloat(); f == nil || f.Tab() != "nt" {
		t.Fatalf("float %+v, want the new tab", f)
	}
	h.srv.take()
	h.press("esc")
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("esc left %s up", f.Name())
	}
}

// Gamma has no tabs, so nothing in it can own its notes: they don't open,
// and nor do the top level's, where A could write in the wrong file.
func TestNotesInAnEmptyProject(t *testing.T) {
	h := notesWindow(t, "b1")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pc"})
	h.srv.take()
	h.press("ctrl+shift+e")
	sent := h.srv.take()
	if f := h.m.OpenFloatNow(); f != nil || len(newsIn(sent)) != 0 {
		t.Fatalf("float %v, asked for %+v, want neither", f, newsIn(sent))
	}
	if want := "Gamma has no sessions yet, so it has no notes to open."; h.m.notice != want {
		t.Fatalf("notice %q, want %q", h.m.notice, want)
	}
}

// emptyTop is a window at the top level with no tabs there.
func emptyTop(t *testing.T) (h *harness, list func(extra ...protocol.TabInfo)) {
	t.Helper()
	h = notesWindow(t, "b1")
	list = func(extra ...protocol.TabInfo) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(listTabs[3:]), extra...), Projects: listProjects})
	}
	list()
	return h, list
}

// The top level with no tabs: the main harness is asked for first, and
// what's typed meanwhile waits, whether or not A closes the notes before it
// comes.
func TestNotesWithNoHarnessYet(t *testing.T) {
	for _, closes := range []bool{false, true} {
		h, list := emptyTop(t)
		ask := askedHarness(t, h, "ctrl+shift+e")
		if ask.Project != "" || ask.ID == "" {
			t.Fatalf("asked for %+v, want the main harness", ask)
		}
		h.srv.none(t, protocol.TypeNew)
		wantFloat(t, h, "while the harness is made", "space:notes.project")
		typeText(h, "milk")
		list()
		wantFloat(t, h, "after another list of tabs", "space:notes.project")
		if closes {
			h.press("esc")
		}
		list(listTabs[0])
		h.srv.take()
		answerHarness(h, ask, "h")
		sent := h.srv.take()
		if n := newsIn(sent); len(n) != 1 || n[0].FloatOf != "h" || n[0].Space != "notes.project" {
			t.Fatalf("closed %v: at the harness sent %+v, want one ask for h's notes", closes, n)
		}
		if shows := showsIn(sent); len(shows) == 0 || strings.HasSuffix(shows[len(shows)-1], ":h") {
			t.Fatalf("closed %v: shows %q, want the server told the harness isn't shown", closes, shows)
		}
		list(listTabs[0], notesTabOf("nt", "h"))
		if got := typedTo(h.srv.take(), "nt"); got != "milk" {
			t.Fatalf("closed %v: the notes got %q, want milk", closes, got)
		}
		if up := h.m.OpenFloatNow() != nil; up == closes {
			t.Fatalf("closed %v, and a float up %v", closes, up)
		}
	}
}

func TestNotesHarnessRefused(t *testing.T) {
	h, _ := emptyTop(t)
	ask := askedHarness(t, h, "ctrl+shift+e")
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "the harness couldn't be opened"})
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s is still up", f.Name())
	}
}

// Esc closes the notes: it isn't the editor's, and the editor keeps running.
func TestNotesEscCloses(t *testing.T) {
	h := notesWindow(t, "a1")
	openNotesFloat(t, h, "am")
	h.press("esc")
	sent := h.srv.take()
	if to := keysTo(sent); len(to) != 0 {
		t.Fatalf("esc went to %v", to)
	}
	wantNoFloat(t, h, sent, "nt", "a1")
}

func TestNotesOwnKeyCloses(t *testing.T) {
	h := notesWindow(t, "a1")
	openNotesFloat(t, h, "am")
	h.press("ctrl+shift+e")
	wantNoFloat(t, h, h.srv.take(), "nt", "a1")
	h.press("ctrl+shift+e")
	h.srv.none(t, protocol.TypeNew)
	if f := h.m.openSpaceFloat(); f == nil || f.Tab() != "nt" {
		t.Fatalf("opened again as %+v, want the same tab", f)
	}
}

func TestNotesClosesHarness(t *testing.T) {
	h := notesWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+space")
	openNotesFloat(t, h, "am")
	h.press("esc")
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s came back", f.Name())
	}
}

// Typed as the notes open, it's held for them and goes nowhere else.
func TestNotesHoldsKeysUntilItComes(t *testing.T) {
	h := notesWindow(t, "a1")
	askedNotes(t, h)
	typeText(h, "mi")
	h.update(tea.PasteMsg{Content: "lk"})
	if sent := h.srv.take(); len(keysTo(sent)) != 0 {
		t.Fatalf("keys went to %v before the notes came", keysTo(sent))
	}
	bring(h, notesTabOf("nt", "am"))
	if got := typedTo(h.srv.take(), "nt"); got != "mi<lk>" {
		t.Fatalf("the notes got %q", got)
	}
}

// What A types as the notes open is theirs even when A closes them before
// their tab comes, whichever way, and it's sent once.
func TestNotesClosedBeforeTheyComeKeepWhatWasTyped(t *testing.T) {
	for how, closes := range map[string]func(h *harness){
		"esc":           func(h *harness) { h.press("esc") },
		"its key":       func(h *harness) { h.press("ctrl+shift+e") },
		"a click":       func(h *harness) { h.clicked(5, 5) },
		"another float": func(h *harness) { h.m.OpenHarness("") },
		"the palette":   func(h *harness) { h.press("ctrl+alt+p") },
		"another tab":   func(h *harness) { h.m.SelectTab("b1") },
		"open again":    func(h *harness) { h.press("esc", "ctrl+shift+e"); typeText(h, "!") },
	} {
		t.Run(how, func(t *testing.T) {
			h := notesWindow(t, "a1")
			askedNotes(t, h)
			typeText(h, "milk")
			closes(h)
			if sent := h.srv.take(); len(keysTo(sent)) != 0 {
				t.Fatalf("keys went to %v", keysTo(sent))
			}
			want := "milk"
			if how == "open again" {
				want = "milk!"
			}
			bring(h, notesTabOf("nt", "am"))
			if got := typedTo(h.srv.take(), "nt"); got != want {
				t.Fatalf("the notes got %q, want %q", got, want)
			}
			bring(h, notesTabOf("nt", "am"))
			if got := typedTo(h.srv.take(), "nt"); got != "" {
				t.Fatalf("the notes got %q a second time", got)
			}
		})
	}
}

// The same when the server goes before their tab comes: it's sent to the
// notes A opens next in that project, and no other's.
func TestNotesKeepWhatWasTypedOverAReconnect(t *testing.T) {
	h := notesWindow(t, "a1")
	askedNotes(t, h)
	typeText(h, "milk")
	h.update(reconnectedMsg{h.srv})
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: builtinNotes})
	bring(h, notesTabOf("top", "h"))
	if got := typedTo(h.srv.take(), "top"); got != "" {
		t.Fatalf("the top level's notes got %q", got)
	}
	askedNotes(t, h)
	bring(h, notesTabOf("top", "h"), notesTabOf("nt", "am"))
	if got := typedTo(h.srv.take(), "nt"); got != "milk" {
		t.Fatalf("the notes got %q, want milk", got)
	}
}

// alphaWithout lists the tabs without id, with extra after them, A in Alpha.
func alphaWithout(h *harness, id string, extra ...protocol.TabInfo) {
	tabs := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == id })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(tabs, extra...), Projects: listProjects, Project: "pa"})
}

// The tab they're asked for of closes before they come: they're asked for of
// the project's next one, and have what A typed.
func TestNotesKeepWhatWasTypedAsTheirOwnerGoes(t *testing.T) {
	h := notesWindow(t, "a1")
	askedNotes(t, h)
	typeText(h, "mi")
	h.srv.take()
	alphaWithout(h, "am", notesTabOf("top", "h"))
	sent := h.srv.take()
	n := newsIn(sent)
	if len(n) != 1 || n[0].FloatOf != "fa" || n[0].Space != "notes.project" {
		t.Fatalf("asked for %+v, want the notes of Alpha's next tab", n)
	}
	typeText(h, "lk")
	alphaWithout(h, "am", notesTabOf("top", "h"), notesTabOf("nt", "fa"))
	sent = h.srv.take()
	if nt, top := typedTo(sent, "nt"), typedTo(sent, "top"); nt != "milk" || top != "" {
		t.Fatalf("Alpha's notes got %q and the top level's %q", nt, top)
	}
}

// The session the open notes are in ends, or moves to another project: they
// open again in the project's next one, and what A goes on typing waits for
// them. None of it goes to the old editor or the session underneath.
func TestNotesOpenAgainUnderTheNextOwner(t *testing.T) {
	for _, on := range []string{"a1", "am"} { // beside the owner, and on it
		h := notesWindow(t, on)
		openNotesFloat(t, h, "am")
		alphaWithout(h, "am", notesTabOf("nt", "am")) // the server still has the editor for a moment
		wantFloat(t, h, "on "+on+" as the owner ends", "space:notes.project")
		if n := newsIn(h.srv.take()); len(n) != 1 || n[0].FloatOf != "fa" {
			t.Fatalf("on %s asked for %+v, want the notes of fa", on, n)
		}
		typeText(h, "milk")
		alphaWithout(h, "am")
		if to := keysTo(h.srv.take()); len(to) != 0 {
			t.Fatalf("on %s keys went to %v", on, to)
		}
		alphaWithout(h, "am", notesTabOf("n2", "fa"))
		if got := typedTo(h.srv.take(), "n2"); got != "milk" {
			t.Fatalf("on %s the new editor got %q", on, got)
		}
		if f := h.m.openSpaceFloat(); f == nil || f.Tab() != "n2" || h.m.focused == "am" {
			t.Fatalf("on %s float %+v over %s", on, f, h.m.focused)
		}
	}
}

// The owner moves to another project: the notes stay their own project's.
func TestNotesStayTheirProjectsAsTheOwnerMoves(t *testing.T) {
	h := notesWindow(t, "b2")
	openNotesFloat(t, h, "b1")
	typeText(h, "x")
	tabs := slices.Clone(listTabs)
	for i := range tabs {
		if tabs[i].ID == "b1" {
			tabs[i].ProjectID = "pa"
		}
	}
	h.srv.take()
	list := func(extra ...protocol.TabInfo) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(tabs), extra...), Projects: listProjects, Project: "pb"})
	}
	list(notesTabOf("alpha", "b1"))
	if n := newsIn(h.srv.take()); len(n) != 1 || n[0].FloatOf != "b2" {
		t.Fatalf("asked for %+v, want Beta's notes of b2", n)
	}
	list(notesTabOf("alpha", "b1"), notesTabOf("n2", "b2"))
	if f := h.m.openSpaceFloat(); f == nil || f.Tab() != "n2" || !strings.HasPrefix(notesTitle(h), "╭ Notes · Beta ─") {
		t.Fatalf("float %+v", f)
	}
}

// With no session left in the project there's nowhere for them to open: they
// close, and say what became of what A typed.
func TestNotesCloseWithTheLastSession(t *testing.T) {
	h := notesWindow(t, "b1")
	openNotesFloat(t, h, "b1")
	tabs := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ProjectID == "pb" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pb"})
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s is still up", f.Name())
	}
	if want := "The notes closed, as Beta has no sessions now. What you typed is saved."; h.m.notice != want {
		t.Fatalf("notice %q, want %q", h.m.notice, want)
	}
}

// The project's last session ends before the notes have come, with text typed
// for them already: it's kept, and goes in when they next open.
func TestNotesKeepWhatWasTypedAsTheLastSessionEnds(t *testing.T) {
	for _, came := range []bool{false, true} { // nor had the first editor, or it had and was closing
		h := notesWindow(t, "b1")
		if came {
			openNotesFloat(t, h, "b1")
			bring(h)
		} else {
			askedNotes(t, h)
		}
		typeText(h, "milk")
		h.srv.take()
		without := func(extra ...protocol.TabInfo) {
			tabs := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ProjectID == "pb" })
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(tabs, extra...), Projects: listProjects, Project: "pb"})
		}
		without()
		if f := h.m.OpenFloatNow(); f != nil {
			t.Fatalf("%s is still up", f.Name())
		}
		if want := "The notes closed, as Beta has no sessions now. What you typed is kept for when they next open. " + typeAgain; h.m.notice != want {
			t.Fatalf("notice %q, want %q", h.m.notice, want)
		}
		if to := keysTo(h.srv.take()); len(to) != 0 {
			t.Fatalf("keys went to %v", to)
		}
		b9 := protocol.TabInfo{ID: "b9", Name: "new", Kind: "shell", ProjectID: "pb", Running: true}
		without(b9)
		if of := askedNotes(t, h); of != "b9" {
			t.Fatalf("asked for the notes of %q, want b9's", of)
		}
		typeText(h, "!")
		without(b9, notesTabOf("n2", "b9"))
		if got := typedTo(h.srv.take(), "n2"); got != "milk!" {
			t.Fatalf("the new editor got %q, want milk!", got)
		}
	}
}

// The notes go from one session to the next twice in a moment: that isn't
// an editor that can't run, so they stay open.
func TestNotesFollowTwoOwnersInARow(t *testing.T) {
	h := notesWindow(t, "a1")
	openNotesFloat(t, h, "am")
	bring(h) // closing, with am still there
	alphaWithout(h, "am")
	alphaWithout(h, "am", notesTabOf("n2", "fa"))
	alphaWithout(h, "am")
	if f := h.m.openSpaceFloat(); f == nil {
		t.Fatalf("the notes closed: %q", h.m.notice)
	}
}

// The editor stops by itself: it's started again once, and not for ever.
func TestNotesWhoseEditorStops(t *testing.T) {
	h := notesWindow(t, "a1")
	openNotesFloat(t, h, "am")
	bring(h)
	if n := newsIn(h.srv.take()); len(n) != 1 || n[0].FloatOf != "am" {
		t.Fatalf("asked for %+v, want am's notes again", n)
	}
	bring(h, notesTabOf("n2", "am"))
	bring(h)
	if n := newsIn(h.srv.take()); len(n) != 0 || h.m.OpenFloatNow() != nil {
		t.Fatalf("asked for %+v, float %v, want them closed", n, h.m.OpenFloatNow())
	}
	if want := "The notes closed, as their editor stopped. Open them again to see what was saved."; h.m.notice != want {
		t.Fatalf("notice %q, want %q", h.m.notice, want)
	}
}

// Opened by A while a plugin waited to open them, the notes have been
// opened: closing them doesn't bring them back.
func TestNotesThatWaitedOpenOnce(t *testing.T) {
	h := notesWindow(t, "a1")
	h.press("ctrl+alt+p")
	h.server(protocol.Message{Type: protocol.TypeOpenSpace, Tab: "a1", Space: "notes.project"})
	h.m.CloseFloat() // as picking its row does
	h.m.do(keys.Notes)
	h.update(nil)
	wantFloat(t, h, "opened by A", "space:notes.project")
	h.press("esc")
	h.update(nil)
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s came back", f.Name())
	}
}

// The prefix then a and E, over the notes, ask for a box of the notes
// plugin's: A wants that now, so the notes close for it. The same box that
// the plugin opens by itself waits for A to close them.
func TestNotesCloseForACommandRunFromThem(t *testing.T) {
	info := *builtinNotes
	info.Commands = append(slices.Clone(info.Commands),
		protocol.PluginCommand{ID: "notes.ask", Title: "Ask a question", Plugin: "notes", PluginName: "Notes", Builtin: true},
		protocol.PluginCommand{ID: "notes.line", Title: "Add a line to this tab's notes", Plugin: "notes", PluginName: "Notes", Builtin: true})
	info.Keys = append(slices.Clone(info.Keys), protocol.PluginKey{Key: "prefix a", Command: "notes.ask"}, protocol.PluginKey{Key: "prefix E", Command: "notes.line"})
	for key, command := range map[string]string{"a": "notes.ask", "E": "notes.line"} {
		for _, by := range []string{"A", "the plugin"} {
			t.Run("prefix "+key+" by "+by, func(t *testing.T) {
				h := notesWindow(t, "a1")
				h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &info})
				openNotesFloat(t, h, "am")
				box := protocol.Message{Type: protocol.TypeInput, Tab: "a1", ID: "i1", Title: "Note"}
				if by == "the plugin" {
					h.server(box)
					if h.m.mode != modeTab || h.m.OpenFloatNow() == nil {
						t.Fatalf("mode %v, float %v, want the box to wait", h.m.mode, h.m.OpenFloatNow())
					}
					h.press("esc")
				} else {
					h.press("ctrl+b", key)
					if c := h.srv.last(t, protocol.TypeCommand); c.Name != command || c.Tab != "a1" {
						t.Fatalf("sent %+v, want %s on a1", c, command)
					}
					if f := h.m.OpenFloatNow(); f != nil {
						t.Fatalf("%s is still up", f.Name())
					}
					h.server(box)
				}
				if h.m.mode != modePluginInput {
					t.Fatalf("mode %v, want the box", h.m.mode)
				}
			})
		}
	}
}

// Opened from column 2 the notes have the keys, and it has them back after.
func TestNotesFromTheListHaveTheKeys(t *testing.T) {
	h := notesWindow(t, "a1")
	h.m.Focus(BlockList)
	openNotesFloat(t, h, "am")
	h.press("j", "x", "r", "enter")
	sent := h.srv.take()
	if to := strings.Join(keysTo(sent), ","); to != "nt,nt,nt,nt" {
		t.Fatalf("the keys went to %q, want all four to the notes", to)
	}
	h.press("esc")
	wantFocus(t, h, BlockList, "closing them")
}

// A column sliding out of a narrow window closes the notes, which would
// cover it.
func TestNotesCloseForAColumnSlidingOut(t *testing.T) {
	h := narrowWindow(t, 130)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: builtinNotes})
	h.press("ctrl+shift+e")
	wantFloat(t, h, "the notes", "space:notes.project")
	h.m.do(keys.Search)
	h.update(nil)
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s is still over the column", f.Name())
	}
	if h.m.shell.over == 0 {
		t.Fatal("no column slid out, so this tests nothing")
	}
}

func TestNotesHints(t *testing.T) {
	h := notesWindow(t, "a1")
	f := openNotesFloat(t, h, "am")
	if hints := f.Hints(h.m); hints[0] != (Hint{Key: "^⇧e", Label: "close", Action: "notes"}) {
		t.Fatalf("first hint %+v", hints[0])
	}
}

// notesScreen is the editor's screen with a few lines in it.
var notesScreen = []string{
	" project | mine",
	"Release on Thursday, not Friday: Sam is away.",
	"",
	"- ask for the new logo",
	"- the tag is cut from main",
}

func TestNotesGolden(t *testing.T) {
	h := s01Window(t, "1a1")
	_, rows := h.m.tabArea()
	fillScreen(h, "1a1", rows, sessionScreen)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: builtinNotes})
	h.press("ctrl+shift+e")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(s01Tabs()), notesTabOf("nt", "dm")), Projects: s01Projects(), Project: h.m.project})
	f := h.m.openSpaceFloat()
	if f == nil || f.Tab() != "nt" {
		t.Fatalf("float %+v, want the notes", f)
	}
	in := f.Inner(h.m).H
	lines := slices.Clone(notesScreen)
	for len(lines) < in-1 {
		lines = append(lines, "")
	}
	fillScreen(h, "nt", in, append(lines, "saved · ^⇧e or esc close"))
	golden(t, h, "float-notes")
}
