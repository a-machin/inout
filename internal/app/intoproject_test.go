package app

import (
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// intoWays are the ways to pick a project other than walking the lists.
var intoWays = map[string]func(h *harness, project, name string){
	"the palette": func(h *harness, _, name string) {
		h.press("ctrl+alt+p")
		typeText(h, name)
		h.press("enter")
	},
	"the project picker": func(h *harness, project, _ string) { pick(h, project) },
	"search": func(h *harness, _, name string) {
		h.m.Focus(BlockProjects)
		h.press("/")
		searchFor(h, name)
		h.press("enter")
	},
	"a click": func(h *harness, project, _ string) {
		pressRow(h, 6, slices.IndexFunc(h.m.col1Shown(), func(r col1Row) bool { return r.Project == project && r.isProject() }))
	},
}

// What's typed straight after a project is picked goes to what it opens, from
// the first letter: in the sessions list, "hell" of "hello" is moves.
func TestTypingStraightAfterPickingAProject(t *testing.T) {
	for how, do := range intoWays {
		t.Run(how, func(t *testing.T) {
			h := stepWindow(t, "a1")
			h.srv.take()
			do(h, "pb", "beta")
			wantFocus(t, h, BlockTerminal, how)
			h.srv.take()
			typeText(h, "hello")
			if to := typedFor(h.srv.take()); len(to) != 1 || to[h.m.focused] != "hello" || h.m.projectOf(h.m.focused) != "pb" {
				t.Errorf("it went to %v, with %s open", to, h.m.focused)
			}
		})
	}
}

// With nothing open in the project, the sessions list has the keys.
func TestPickingAnEmptyProject(t *testing.T) {
	for how, do := range intoWays {
		t.Run(how, func(t *testing.T) {
			h := stepWindow(t, "a1")
			oneList(h, emptyProject, "pa")
			h.answerAll()
			do(h, "pe", "empty")
			wantFocus(t, h, BlockList, how)
			h.srv.take()
			h.press("j", "2", "enter") // the list still has the project left
			h.srv.none(t, protocol.TypeShow)
		})
	}
}

// From a project with nothing open, the server's list is still to come as the
// first letters are typed.
func TestTypingOnTheWayOutOfAnEmptyProject(t *testing.T) {
	h := stepWindow(t, "a1")
	oneList(h, emptyProject, "pa")
	h.answerAll()
	h.m.SelectProject("pe")
	h.answerAll()
	pick(h, "pb")
	h.srv.take()
	typeText(h, "hello")
	if to := typedFor(h.srv.take()); len(to) != 1 || to[h.m.focused] != "hello" {
		t.Errorf("it went to %v, with %s open", to, h.m.focused)
	}
}

// The bottom bar has the key for the sessions list until the user types, and the
// key goes there.
func TestTheWayBackToTheList(t *testing.T) {
	for _, w := range []int{200, 80} {
		h := stepWindow(t, "a1")
		h.resize(w, 50)
		if _, ok := h.m.listHint(); ok {
			t.Fatalf("%d wide: it's there with no project picked", w)
		}
		pick(h, "pb")
		h.answerAll()
		_, hs, _ := h.m.barParts()
		i := slices.IndexFunc(hs, func(h Hint) bool { return h.Label == "sessions list" })
		if i < 0 {
			t.Fatalf("%d wide: the bar has %+v", w, hs)
		}
		h.m.do(hs[i].Action)
		wantFocus(t, h, BlockList, "its key")
		h.press("esc")
		wantFocus(t, h, BlockTerminal, "esc")
		typeText(h, "x")
		if _, ok := h.m.listHint(); ok {
			t.Errorf("%d wide: it's still there after typing", w)
		}
	}
}

// Walking the projects list keeps the keys in the lists.
func TestWalkingTheProjectsListKeepsTheKeys(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.Focus(BlockProjects)
	h.press("j")
	wantFocus(t, h, BlockProjects, "j")
	h.press("2")
	wantFocus(t, h, BlockProjects, "2")
	h.press("enter")
	wantFocus(t, h, BlockList, "enter")
}

// With no room for the sessions list, a click on the rail brings it out.
func TestAClickOnTheRailBringsOutTheList(t *testing.T) {
	h := stepWindow(t, "a1")
	h.resize(100, 40)
	at := slices.IndexFunc(h.m.railRows(), func(r col1Row) bool { return r.Project == "pb" })
	sh := h.m.shellLayout()
	h.clicked(sh.Rail.X+1, sh.Rail.Y+1+at)
	wantFocus(t, h, BlockList, "the click")
}

// The last project key goes into what opens too.
func TestLastProjectFromTheList(t *testing.T) {
	h := stepWindow(t, "a1")
	goPick(h, "pb")
	h.m.Focus(BlockList)
	h.m.do(keys.LastProject)
	h.answerAll()
	wantPlace(t, h, "the last project", ScopeProject, "pa", "a1", BlockTerminal)
	h.srv.none(t, protocol.TypeKey)
}
