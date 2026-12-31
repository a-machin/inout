package app

// These tests are about going to the notes, which are a tab of the project's.

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// notesTabOf is project's notes tab, running the notes editor.
func notesTabOf(id, project string) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: "Notes", Kind: "notes", ProjectID: project, Running: true, Command: "/bin/inout builtin notes notebook"}
}

// notesCome is the server taking the window to notes tab nt, which it has
// just opened for project.
func notesCome(h *harness, project string) {
	tabs := append(slices.Clone(h.m.allTabs), notesTabOf("nt", project))
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: project})
	land(h, "nt")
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

// The notes key, the prefix then e and the palette's row all ask for the
// notes of the window's project, or the top level's, whatever is open.
func TestNotesKeysGoToTheTab(t *testing.T) {
	ways := map[string]func(h *harness){
		"key":    func(h *harness) { h.press("ctrl+shift+e") },
		"prefix": func(h *harness) { h.press("ctrl+b", "e") },
		"palette": func(h *harness) {
			h.press("ctrl+alt+p")
			typeText(h, "notes for this project")
			h.press("enter")
		},
	}
	for way, press := range ways {
		for on, project := range map[string]string{"a1": "pa", "am": "pa", "b1": "pb", "h": ""} {
			h := listWindow(t, on)
			h.srv.take()
			press(h)
			if n := h.srv.last(t, protocol.TypeNotes); n.Project != project || n.ID == "" {
				t.Errorf("%s on %s asked for %+v, want the notes of %q", way, on, n, project)
			}
			if h.m.OpenFloatNow() != nil || h.m.notice != "" {
				t.Errorf("%s on %s: float %v up, and it says %q", way, on, h.m.OpenFloatNow(), h.m.notice)
			}
		}
	}
}

// What A types straight after the key is for the notes, from a session, a
// column or a float, and gets there once their tab has come.
func TestTypedAsTheNotesOpen(t *testing.T) {
	for from, open := range map[string]func(t *testing.T, h *harness){
		"a session":   func(*testing.T, *harness) {},
		"column 2":    func(_ *testing.T, h *harness) { h.m.Focus(BlockList) },
		"column 1":    func(_ *testing.T, h *harness) { h.m.Focus(BlockProjects) },
		"the harness": func(t *testing.T, h *harness) { openHarness(t, h, "h", "ctrl+space") },
	} {
		t.Run(from, func(t *testing.T) {
			h := listWindow(t, "a1")
			open(t, h)
			h.press("ctrl+shift+e")
			h.srv.take()
			typeText(h, "x milk")
			if to := keysTo(h.srv.take()); len(to) != 0 {
				t.Fatalf("typed before the notes are there, keys went to %v", to)
			}
			notesCome(h, "pa")
			typeText(h, " and eggs")
			sent := h.srv.take()
			if got := typedTo(sent, "nt"); got != "x milk and eggs" {
				t.Fatalf("the notes got %q, keys went to %v", got, keysTo(sent))
			}
			wantFocus(t, h, BlockTerminal, "once the notes are there")
		})
	}
}

// Notes that can't be opened give the keys back, and say why.
func TestNotesRefused(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.Focus(BlockList)
	h.srv.take()
	h.press("ctrl+shift+e")
	ask := h.srv.last(t, protocol.TypeNotes)
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "Alpha is archived, so its notes can't be opened"})
	wantFocus(t, h, BlockList, "once they're refused")
	if !strings.HasPrefix(h.m.notice, "Alpha is archived, so its notes can't be opened") {
		t.Fatalf("it says %q", h.m.notice)
	}

	// Never answered, they're given up on.
	h = listWindow(t, "a1")
	step := h.clock()
	h.press("ctrl+shift+e")
	typeText(h, "milk")
	step(awaitFor)
	h.update(tabLateMsg{})
	if !strings.HasPrefix(h.m.notice, "4 characters not sent. The notes didn't open") {
		t.Fatalf("it says %q", h.m.notice)
	}
}

// The notes aren't a session: no list has them, nothing moves them, and esc
// is theirs.
func TestNotesAreNotASession(t *testing.T) {
	h := listWindow(t, "a1")
	h.press("ctrl+shift+e")
	notesCome(h, "pa")
	if h.m.OpenMovePicker("nt", 4); h.m.OpenFloatNow() != nil {
		t.Error("the move picker opens on the notes")
	}
	i := tabIndex(h.m.tabs, "nt")
	if i < 0 || !h.m.pinned(i) {
		t.Errorf("the notes are tab %d of %v, and aren't pinned", i, h.m.tabs)
	}
	if got := listSessionTabs(h.m, []barorder.Row{{Tab: "a1"}, {Tab: "nt"}}); len(got) != 1 {
		t.Errorf("column 2's sessions are %+v, want a1 alone", got)
	}
	for _, r := range h.m.shell.list.everythingRows(h.m, 40) {
		if r.Tab == "nt" {
			t.Errorf("Everything has the notes: %+v", r)
		}
	}
	h.srv.take()
	h.press("esc")
	if to := keysTo(h.srv.take()); !slices.Equal(to, []string{"nt"}) {
		t.Errorf("esc went to %v, want the notes", to)
	}
	h.m.do(keys.MoveTab)
	if h.m.OpenFloatNow() != nil {
		t.Error("the move key opens the picker on the notes")
	}
}

// The notes key goes to the notes of the session A is on, and pressed again
// goes back to that session.
func TestNotesKeyGoesThereAndBack(t *testing.T) {
	h := listWindow(t, "l1")
	h.press("ctrl+shift+e")
	if n := h.srv.last(t, protocol.TypeNotes); n.Project != h.m.projectOf("l1") {
		t.Fatalf("asked for the notes of %q", n.Project)
	}
	notesCome(h, h.m.projectOf("l1"))
	if s := h.m.Selection(); s.Tab != "nt" || s.Scope != ScopeProject {
		t.Fatalf("on %+v, want the notes", s)
	}
	h.press("ctrl+shift+e")
	if s := h.m.Selection(); s.Tab != "l1" {
		t.Fatalf("on %+v, want back on l1", s)
	}
}

// The notes have one row in column 2: under the harness in a project, first at the
// top level. It's there before they're open, isn't numbered, and isn't among
// the sessions once they are.
func TestNotesRow(t *testing.T) {
	for on, c := range map[string]struct{ over, notes string }{"a1": {"Project harness", "na"}, "l1": {"", "nl"}} {
		for _, open := range []bool{false, true} {
			h := stepWindow(t, on)
			notes := c.notes
			if !open {
				h = stepWindow(t, on, "na", "nl")
				notes = ""
			}
			rows := colRows(h)
			var at []int
			for i, r := range rows {
				if r.Kind == lrNotes || r.Tab != "" && r.Tab == notes {
					at = append(at, i)
				}
			}
			if len(at) != 1 {
				t.Fatalf("on %s, open %v: %d rows for the notes in %q", on, open, len(at), colLefts(rows))
			}
			r := rows[at[0]]
			if r.Tab != notes || r.Num != 0 || r.Left != "Notes" || r.Right != "^⇧e" {
				t.Errorf("on %s, open %v: %+v", on, open, r)
			}
			over := ""
			if at[0] > 0 {
				over = rows[at[0]-1].Left
			}
			if over != c.over {
				t.Errorf("on %s the notes are under %q, want %q", on, over, c.over)
			}
		}
	}
	h := keyedWindow(t, map[string]string{"notes": "ctrl+alt+y"}, nil)
	if r := rowWith(t, colRows(h), "Notes"); r.Right != "^⌥y" {
		t.Errorf("rebound, the row's key is %q", r.Right)
	}
}

// Enter, a click and the key on the notes' row go there, opening them when
// they aren't, and the key again goes back.
func TestNotesRowGoesToTheNotes(t *testing.T) {
	for how, do := range map[string]func(h *harness){
		"enter": func(h *harness) { cursorTo(h.t, h, "Notes"); h.press("enter") },
		"click": func(h *harness) { r, _ := h.m.blockRect(BlockList); h.clicked(r.X+3, rowY(h.t, h, "Notes")) },
		"key":   func(h *harness) { h.press("ctrl+shift+e") },
	} {
		for on, want := range map[string]string{"a1": "na", "l1": "nl"} {
			h := stepWindow(t, on)
			h.m.Focus(BlockList)
			do(h)
			h.answerAll()
			wantPlace(t, h, how, ScopeProject, h.m.projectOf(on), want, BlockTerminal)

			h = stepWindow(t, on, want)
			project := h.m.projectOf(on)
			h.m.Focus(BlockList)
			do(h)
			if r := onRow(t, h); r.Kind != lrNotes {
				t.Errorf("%s on %s: column 2 highlights %q as they open", how, on, r.Left)
			}
			h.press("x")
			h.answerAll()
			wantPlace(t, h, how+", not open", ScopeProject, project, "new-notes", BlockTerminal)
			if how == "key" {
				h.press("ctrl+shift+e")
				h.answerAll()
				wantPlace(t, h, "the key again", ScopeProject, project, on, BlockList)
			}
		}
	}
}
