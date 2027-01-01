package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// What's drawn says when it had something in it that doesn't show, whichever way
// it's cleaned, and leaves what a language or an emoji is written with.
func TestDrawnTextSaysWhatWasHidden(t *testing.T) {
	const tags = "hello\U000e0072\U000e0075\U000e006e"
	const fine = "\U0001f468\u200d\U0001f373 \u0645\u06cc\u200c\u0634\u0648\u062f"
	for name, clean := range map[string]func(string) string{"cleanLine": cleanLine, "cleanWhole": cleanWhole, "cleanLines": cleanLines} {
		if got := clean(tags); got != "hello (3 hidden characters taken out)" {
			t.Errorf("%s gave %+q", name, got)
		}
		if got := clean("a\u200bb\u202ec"); got != "abc (2 hidden characters taken out)" {
			t.Errorf("%s gave %+q", name, got)
		}
		if got := clean("a\x1b]0;SECRET\x07b"); got != "ab (11 hidden characters taken out)" {
			t.Errorf("%s gave %+q", name, got)
		}
		if got := clean(fine); got != fine {
			t.Errorf("%s made %+q of an emoji and a word", name, got)
		}
	}
}

// What a plugin puts in its box is sent back to it, so what was hidden there is said
// over the box and not in it.
func TestAPluginsBoxHasNoNoteInIt(t *testing.T) {
	m := &Model{}
	m.inputArrived(protocol.Message{ID: "in1", Title: "Name", Text: "hello\u200b"})
	if p := m.plugInputs[0]; p.title != "Name (1 hidden character taken out)" || p.input.Value() != "hello" {
		t.Errorf("%q over %+q", p.title, p.input.Value())
	}
}

// "copy path" copies more than is shown, so the offer says when it does.
func TestAnOfferedPathSaysWhatWasHidden(t *testing.T) {
	h, _ := noteHarness(t)
	h.server(protocol.Message{Type: protocol.TypeOffer, Tab: "b", ID: "o1", Path: "/tmp/a\u200b.md"})
	if p := h.plain(); !strings.Contains(p, "/tmp/a.md (1 hidden character taken out)") {
		t.Errorf("the offer is\n%s", p)
	}
}

// A box opens with a name as it is, and sends what's typed as it's typed. Only what's
// drawn says that something is hidden.
func TestNamesAreSentAsTyped(t *testing.T) {
	const name = "\u05d0\u05d1\u200f (v2) 10\u00a0km"
	projects := []protocol.ProjectInfo{{ID: "p", Name: name}}
	tabs := []protocol.TabInfo{{ID: "a", Kind: "claude", ProjectID: "p", Key: "5K1", Title: name, Name: "5K1 " + name}}

	h := colWindow(t, tabs, projects, "p")
	h.m.Focus(BlockProjects)
	h.press("r", "enter")
	h.srv.none(t, protocol.TypeRenameProject)
	h.press("r")
	h.typed("!")
	h.press("enter")
	if m := h.srv.last(t, protocol.TypeRenameProject); m.Name != name+"!" {
		t.Errorf("the project's is sent as %+q", m.Name)
	}
	h.srv.take()
	h.press("r")
	h.typed(strings.Repeat("a", 201))
	h.press("enter")
	h.srv.none(t, protocol.TypeRenameProject)
	if h.m.shell.projects.edit == nil {
		t.Error("one that's too long is gone from the box")
	}
	h.press("esc")

	h.m.Focus(BlockList)
	cursorTo(t, h, "5K1")
	h.press("r", "enter")
	h.srv.none(t, protocol.TypeRename)
	h.press("r", "!", "enter")
	if m := h.srv.last(t, protocol.TypeRename); m.Name != "5K1 "+name+"!" {
		t.Errorf("the session's is sent as %+q", m.Name)
	}

	h.m.openProjectSettings("p")
	r := h.m.projectPageRows("p")[0]
	if shown := h.m.settingWords(r, r.value); r.value != name || !strings.Contains(shown, "1 hidden character") {
		t.Errorf("the page has %+q, shown as %+q", r.value, shown)
	}
	if got := pastedSearch("a\u200bb\n"); got != "ab" {
		t.Errorf("a search for it is %+q", got)
	}
}

func TestANewProjectsNameIsSentAsTyped(t *testing.T) {
	const name = "\u05d0\u200f (v2)"
	h := moveWindow(t, "5K1")
	cursorTo(t, h, "5J1")
	h.press("m")
	h.update(tea.PasteMsg{Content: name})
	h.press("down", "enter", "enter")
	if n := h.srv.last(t, protocol.TypeNewProject); n.Name != name {
		t.Fatalf("it's sent as %+q", n.Name)
	}
	h.server(moveTabs(h, append(moveProjects(), protocol.ProjectInfo{ID: "new", Name: name, Main: "m2"})))
	wantMoved(t, h, "the project coming", "5J1", "new")
}
