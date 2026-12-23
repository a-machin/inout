package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// placeTabs is listTabs with Beta's main agent and Alpha's board open too, and
// the notes of Alpha (na) and of the top level (nl).
// Alpha's sessions are a2 then a1, as a2 is working. Beta has no forum open.
func placeTabs() []protocol.TabInfo {
	return append(slices.Clone(listTabs),
		protocol.TabInfo{ID: "ba", Name: "board", Kind: "board", ProjectID: "pa"},
		protocol.TabInfo{ID: "bm", Name: "planner", Kind: "claude", ProjectID: "pb", Key: "main"},
		protocol.TabInfo{ID: "na", Name: "Notes", Kind: "notes", ProjectID: "pa"},
		protocol.TabInfo{ID: "nl", Name: "Notes", Kind: "notes"})
}

// placesWindow is listWindow on tab on, with placeTabs.
func placesWindow(t *testing.T, on string) *harness {
	t.Helper()
	h := listWindow(t, on)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: placeTabs(), Projects: listProjects, Project: h.m.project})
	if h.m.focused != on {
		h.m.SelectTab(on) // one listTabs doesn't have
		h.follow(placeTabs())
	}
	h.srv.take()
	return h
}

// goes presses keys and has the server answer each, as follow does.
func (h *harness) goes(keys ...string) {
	h.t.Helper()
	for _, k := range keys {
		h.press(strings.Fields(k)...)
		h.follow(placeTabs())
	}
}

// wantPlace checks where the window is, with no float up.
func wantPlace(t *testing.T, h *harness, after string, scope Scope, project, tab string, focus BlockID) {
	t.Helper()
	if s := h.m.Selection(); s != (Selection{Scope: scope, Project: project, Tab: tab}) {
		t.Fatalf("after %s the window is at %+v, want %s in %q, scope %v", after, s, tab, project, scope)
	}
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("after %s %s is up", after, f.Name())
	}
	wantFocus(t, h, focus, after)
}

// harnessKey is the project's harness's, and forumKey the forum's, which has
// none without the prefix.
const (
	harnessKey = "ctrl+shift+s"
	forumKey   = "ctrl+b f"
)

func TestHarnessKeyGoesToTheMainAreaAndBack(t *testing.T) {
	for _, from := range []BlockID{BlockTerminal, BlockList, BlockSession, BlockProjects} {
		h := placesWindow(t, "a1")
		h.m.Focus(from)
		h.goes(harnessKey)
		h.srv.none(t, protocol.TypeHarness)
		wantPlace(t, h, "S", ScopeProject, "pa", "am", BlockTerminal)
		wantKeyTo(t, h, "S", "am")
		h.goes(harnessKey)
		wantPlace(t, h, "S again", ScopeProject, "pa", "a1", from)
	}
	// After the prefix too.
	h := placesWindow(t, "a1")
	h.goes("ctrl+b S")
	wantPlace(t, h, "prefix S", ScopeProject, "pa", "am", BlockTerminal)
	h.goes("ctrl+b S")
	wantPlace(t, h, "prefix S again", ScopeProject, "pa", "a1", BlockTerminal)
}

func TestFixedKeysGoBackOneAtATime(t *testing.T) {
	h := placesWindow(t, "a1")
	h.goes(harnessKey, forumKey)
	wantPlace(t, h, "S f", ScopeProject, "pa", "fa", BlockTerminal)
	h.goes(forumKey)
	wantPlace(t, h, "S f f", ScopeProject, "pa", "am", BlockTerminal)
	h.goes(harnessKey)
	wantPlace(t, h, "S f f S", ScopeProject, "pa", "a1", BlockTerminal)
}

func TestFixedKeysDontLoop(t *testing.T) {
	h := placesWindow(t, "a1")
	h.goes(harnessKey, forumKey, harnessKey)
	wantPlace(t, h, "S f S", ScopeProject, "pa", "am", BlockTerminal)
	h.goes(harnessKey)
	wantPlace(t, h, "S f S S", ScopeProject, "pa", "a1", BlockTerminal)
}

func TestGoingElsewhereForgetsTheWayBack(t *testing.T) {
	h := placesWindow(t, "a2")
	h.goes(harnessKey)
	h.goes("ctrl+b 2")
	wantPlace(t, h, "S 2", ScopeProject, "pa", "a1", BlockTerminal)
	h.goes(harnessKey, harnessKey)
	wantPlace(t, h, "S 2 S S", ScopeProject, "pa", "a1", BlockTerminal)
	if n := len(h.m.shell.places.left); n != 0 {
		t.Fatalf("%d places still kept, want none", n)
	}

	// Stepped onto, the harness has no way back but the last session open.
	h = placesWindow(t, "a1")
	h.goes(harnessKey, forumKey)
	h.m.Focus(BlockList)
	h.goes("k", "k")
	wantPlace(t, h, "S f, k k in column 2", ScopeProject, "pa", "am", BlockList)
	h.goes(harnessKey)
	wantPlace(t, h, "and S", ScopeProject, "pa", "a1", BlockTerminal)
}

func TestBackToASessionThatClosed(t *testing.T) {
	h := placesWindow(t, "a1")
	h.goes(harnessKey)
	left := slices.DeleteFunc(placeTabs(), func(t protocol.TabInfo) bool { return t.ID == "a1" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: left, Projects: listProjects, Project: "pa"})
	h.press(harnessKey)
	wantPlace(t, h, "S, a1 closed, S", ScopeProject, "pa", "a2", BlockTerminal)

	// With none left the key has nowhere to go.
	h = placesWindow(t, "a1")
	h.goes(harnessKey)
	left = slices.DeleteFunc(left, func(t protocol.TabInfo) bool { return t.ID == "a2" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: left, Projects: listProjects, Project: "pa"})
	h.press(harnessKey)
	wantPlace(t, h, "S, every session closed, S", ScopeProject, "pa", "am", BlockTerminal)
}

func TestBackToEverything(t *testing.T) {
	h := placesWindow(t, "a1")
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	h.goes(harnessKey)
	wantPlace(t, h, "S from Everything", ScopeProject, "pa", "am", BlockTerminal)
	h.goes(harnessKey)
	wantPlace(t, h, "S again", ScopeEverything, "pa", "a1", BlockList)
}

// palettePick opens the palette, types query and picks the row it finds.
func (h *harness) palettePick(query string) {
	h.t.Helper()
	h.press("ctrl+alt+p")
	for _, r := range query {
		if r == ' ' {
			h.press("space")
			continue
		}
		h.press(string(r))
	}
	h.press("enter")
}

func TestAnotherProjectsHarnessGoesToThatProject(t *testing.T) {
	h := placesWindow(t, "a1")
	projects := slices.Clone(listProjects)
	projects[0].Main, projects[1].Main = "am", "bm"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: placeTabs(), Projects: projects, Project: "pa"})
	h.m.SelectEverything()
	h.srv.take()
	h.palettePick("betaharness")
	if sent := h.follow(placeTabs()); slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeHarness }) {
		t.Error("asked for a harness that's open already")
	}
	wantPlace(t, h, "Open Beta's harness", ScopeProject, "pb", "bm", BlockTerminal)

	// Its board has no tab yet, so the server is asked for it.
	h.palettePick("betaboard")
	if ask := h.srv.last(t, protocol.TypeBoard); ask.Project != "pb" {
		t.Fatalf("asked for the board of %q, want Beta's", ask.Project)
	}
	h.palettePick("betanotes")
	if ask := h.srv.last(t, protocol.TypeNotes); ask.Project != "pb" {
		t.Fatalf("asked for the notes of %q, want Beta's", ask.Project)
	}
}

// The key starts a project's harness that isn't running, and the window stays
// where it is until it has.
func TestProjectWithNoHarness(t *testing.T) {
	h := listWindow(t, "b1") // listTabs has none for Beta
	h.srv.take()
	h.press(harnessKey)
	if ask := h.srv.last(t, protocol.TypeHarness); ask.Project != "pb" || ask.ID == "" {
		t.Errorf("it sent %+v, want Beta's harness", ask)
	}
	wantPlace(t, h, "S in Beta", ScopeProject, "pb", "b1", BlockTerminal)
}

// One an agent closed, as its work was finished, is asked about first, from
// its key and its row. No starts nothing and yes starts it.
func TestHarnessAnAgentClosedIsAskedAbout(t *testing.T) {
	for _, how := range []string{"key", "row"} {
		h := listWindow(t, "b1")
		projects := append([]protocol.ProjectInfo(nil), listProjects...)
		for i := range projects {
			projects[i].MainFinished = projects[i].ID == "pb"
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: projects, Project: "pb"})
		h.srv.take()
		open := func() {
			t.Helper()
			if how == "key" {
				h.press(harnessKey)
			} else {
				h.m.GoToFixed("pb", "harness")
			}
			if h.m.confirm == nil || h.m.confirm.title != "Start Beta's harness again?" {
				t.Fatalf("%s: confirm %+v", how, h.m.confirm)
			}
			h.srv.none(t, protocol.TypeHarness)
			h.m.confirm.shown = h.m.confirm.shown.Add(-offerArm)
		}
		open()
		h.press("n")
		h.srv.none(t, protocol.TypeHarness)
		wantPlace(t, h, how+" then n", ScopeProject, "pb", "b1", BlockTerminal)
		open()
		h.press("y")
		if ask := h.srv.last(t, protocol.TypeHarness); ask.Project != "pb" {
			t.Errorf("%s: it sent %+v, want Beta's harness", how, ask)
		}
	}
}

func TestTopLevelHasNoForumOrBoard(t *testing.T) {
	for which, want := range map[string]string{"forum": "The top level has no forum", "board": "The top level has no board"} {
		h := placesWindow(t, "l1")
		key := map[string]string{"forum": "f", "board": "B"}[which]
		h.press("ctrl+b", key)
		if h.m.notice != want {
			t.Errorf("%s: notice %q, want %q", which, h.m.notice, want)
		}
		if sent := h.srv.take(); len(sent) != 0 {
			t.Errorf("%s sent %+v", which, sent)
		}
		wantPlace(t, h, which, ScopeProject, "", "l1", BlockTerminal)
	}
}

func TestTopLevelProjectHarnessKey(t *testing.T) {
	h := placesWindow(t, "l1")
	h.press(harnessKey)
	if h.m.notice != "The top level has no project harness" {
		t.Errorf("notice %q", h.m.notice)
	}
	h.srv.none(t, protocol.TypeHarness)
	wantPlace(t, h, "S at the top level", ScopeProject, "", "l1", BlockTerminal)
}

// The main harness's row shows it in the main area once the server has it
// ready. What A types before that is kept for it, unless they only moved onto
// the row.
func TestMainHarnessRowShowsItInTheMainArea(t *testing.T) {
	for how, c := range map[string]struct {
		do    func(h *harness)
		focus BlockID
	}{
		"enter": {func(h *harness) { h.press("k", "enter") }, BlockTerminal},
		"click": {func(h *harness) { h.clicked(3, harnessRowY(h)) }, BlockTerminal},
		"1":     {func(h *harness) { h.press("1") }, BlockTerminal},
		"k":     {func(h *harness) { h.press("k") }, BlockProjects},
	} {
		t.Run(how, func(t *testing.T) {
			h := placesWindow(t, "l1")
			h.m.Focus(BlockProjects) // on ⌂ Top level, under ✳ Harness
			h.plain()
			c.do(h)
			var asks []protocol.Message
			for _, m := range h.srv.take() {
				if m.Type == protocol.TypeHarness {
					asks = append(asks, m)
				}
			}
			if len(asks) != 1 || asks[0].Project != "" {
				t.Fatalf("asked %+v, want the main harness once", asks)
			}
			wantPlace(t, h, how+", before the answer", ScopeProject, "", "l1", c.focus)
			if c.focus == BlockTerminal {
				h.press("x")
				h.srv.none(t, protocol.TypeKey)
			}
			answerHarness(h, asks[0], "h")
			wantPlace(t, h, how, ScopeProject, "", "h", c.focus)
			sent := h.srv.take()
			if got := showsIn(sent); len(got) == 0 || got[len(got)-1] != "h:h" {
				t.Errorf("sent shows %q, want h alone", got)
			}
			if got := keysTo(sent); c.focus == BlockTerminal && !slices.Equal(got, []string{"h"}) {
				t.Errorf("what was typed meanwhile went to %q, want h", got)
			}
			rows := h.m.col1Rows()
			if !rows[0].Open || rows[1].Open {
				t.Errorf("marked open: ✳ Harness %v, ⌂ Top level %v, want only the harness", rows[0].Open, rows[1].Open)
			}
			if !strings.Contains(col2Text(h), "TOP LEVEL") {
				t.Errorf("column 2 doesn't list the top level:\n%s", col2Text(h))
			}
		})
	}
}

// harnessRowY is the window row ✳ Main harness of column 1 is drawn on.
func harnessRowY(h *harness) int {
	return slices.IndexFunc(strings.Split(h.plain(), "\n"), func(l string) bool { return strings.Contains(cutCells(l, 0, 32), "✳ Main harness") })
}

// From the main harness, Top level's row goes to the loose tab A was on, as
// the harness has a row of its own.
func TestTopLevelRowFromTheMainHarness(t *testing.T) {
	h := placesWindow(t, "l2")
	h.m.Focus(BlockProjects)
	h.press("k")
	answerHarness(h, h.srv.last(t, protocol.TypeHarness), "h")
	h.follow(placeTabs())
	h.m.Focus(BlockTerminal)
	h.m.Focus(BlockProjects)
	if r := cursorLabel(h); r != "Main harness" {
		t.Fatalf("column 1's cursor is on %q, want the harness's row", r)
	}
	h.goes("j")
	wantPlace(t, h, "j off the harness", ScopeProject, "", "l2", BlockProjects)
}

func TestMainHarnessRefused(t *testing.T) {
	h := placesWindow(t, "l1")
	h.m.Focus(BlockProjects)
	h.press("k", "enter")
	ask := h.srv.last(t, protocol.TypeHarness)
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "the harness couldn't be opened"})
	wantPlace(t, h, "a refusal", ScopeProject, "", "l1", BlockProjects)
	if !strings.HasPrefix(h.m.notice, "the harness couldn't be opened") {
		t.Errorf("notice %q", h.m.notice)
	}
}

// onTheWayTo are the fixed tabs that have to be asked for, with where they're
// asked for from l1: the main harness, as always, and those not open.
var onTheWayTo = []struct{ project, which string }{{"", "harness"}, {"pb", "forum"}, {"pb", "board"}, {"pb", "notes"}}

// goesTo goes to project's fixed tab, and gives what the window asked for it
// with.
func (h *harness) goesTo(project, which string) protocol.Message {
	h.t.Helper()
	h.m.GoToFixed(project, which)
	return h.srv.last(h.t, which) // which is the message's type too
}

// answerAsk is the server's answer to ask, for any fixed tab.
func (h *harness) answerAsk(ask protocol.Message) {
	h.t.Helper()
	if ask.Type == protocol.TypeHarness {
		answerHarness(h, ask, "h")
		return
	}
	h.answerFixed(ask)
}

func TestLateAnswerDoesntMoveTheWindow(t *testing.T) {
	for _, to := range onTheWayTo {
		for name, c := range map[string]struct {
			away func(h *harness)
			want Selection
		}{
			"session 2":  {func(h *harness) { h.press("ctrl+b", "2") }, Selection{Project: "", Tab: "l2"}},
			"Everything": {func(h *harness) { h.m.SelectEverything() }, Selection{Scope: ScopeEverything, Tab: "l1"}},
			"a float":    {func(h *harness) { h.press(`ctrl+\`) }, Selection{Tab: "l1"}},
		} {
			h := placesWindow(t, "l1")
			ask := h.goesTo(to.project, to.which)
			c.away(h)
			up := h.m.OpenFloatNow()
			h.srv.take()
			h.answerAsk(ask)
			if s := h.m.Selection(); s != c.want || h.m.OpenFloatNow() != up {
				t.Errorf("%s, %s: a late answer moved the window to %+v, float %v", to.which, name, s, h.m.OpenFloatNow())
			}
			if to.which == "harness" { // the server counts it as shown from its answer
				h.srv.last(t, protocol.TypeShow)
			} else if sent := h.srv.take(); len(sent) != 0 {
				t.Errorf("%s, %s: a late answer sent %+v", to.which, name, sent)
			}
		}
	}
}

func TestFixedTabsDontClose(t *testing.T) {
	for tab, want := range map[string]string{
		"fa": "The forum is always there", "ba": "The board is always there",
		"na": "The notes are always there", "nl": "The notes are always there",
		"am": "The harness is always there", "h": "The harness is always there",
	} {
		for _, k := range []string{"x", "r", "m"} {
			h := placesWindow(t, tab)
			h.srv.take()
			h.press("ctrl+b", k)
			want := want
			switch {
			case k != "x" || strings.HasPrefix(want, "The harness"):
			case strings.HasPrefix(want, "The notes"):
				want += ". ctrl+b L starts them again"
			default:
				want += ". ctrl+b L starts it again"
			}
			if h.m.notice != want || h.m.mode != modeTab || h.m.OpenFloatNow() != nil {
				t.Errorf("%s on %s: notice %q, mode %v, float %v", k, tab, h.m.notice, h.m.mode, h.m.OpenFloatNow())
			}
			if sent := h.srv.take(); len(sent) != 0 {
				t.Errorf("%s on %s sent %+v", k, tab, sent)
			}
		}
	}
}

// A project key puts an open float away first, and the way back is to the
// block the float was over.
func TestFixedKeyClosesTheFloat(t *testing.T) {
	h := placesWindow(t, "a1")
	h.m.Focus(BlockList)
	openHarness(t, h, "h", "ctrl+space")
	h.goes(harnessKey)
	wantPlace(t, h, "S over the main harness", ScopeProject, "pa", "am", BlockTerminal)
	h.goes(harnessKey)
	wantPlace(t, h, "S again", ScopeProject, "pa", "a1", BlockList)
}

// A forum that isn't open is asked for. The key again before it has come goes
// back, and so it does once it has.
func TestFixedKeyForATabNotOpen(t *testing.T) {
	h := placesWindow(t, "b1")
	h.press("ctrl+b", "f")
	if ask := h.srv.last(t, protocol.TypeForum); ask.Project != "pb" {
		t.Fatalf("asked for the forum of %q, want Beta's", ask.Project)
	}
	if p, which, ok := h.m.fixedComing(); !ok || p != "pb" || which != "forum" {
		t.Fatalf("coming: %q %q %v", p, which, ok)
	}
	tabs := append(placeTabs(), protocol.TabInfo{ID: "fb", Name: "forum", Kind: "forum", ProjectID: "pb"})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pb"})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "fb", Focused: "fb"})
	wantPlace(t, h, "f", ScopeProject, "pb", "fb", BlockTerminal)
	h.goes(forumKey)
	wantPlace(t, h, "f again", ScopeProject, "pb", "b1", BlockTerminal)

	h = placesWindow(t, "b1")
	h.m.Focus(BlockList)
	h.goes(forumKey, forumKey)
	wantPlace(t, h, "f f before it came", ScopeProject, "pb", "b1", BlockList)
	if _, _, ok := h.m.fixedComing(); ok {
		t.Error("the forum is still waited for")
	}
}

// Going through Everything's lists keeps them up, a harness's row among them.
// Enter on it goes to its project.
func TestHarnessRowInEverything(t *testing.T) {
	tabs := placeTabs()
	tabs[slices.IndexFunc(tabs, func(tab protocol.TabInfo) bool { return tab.ID == "bm" })].State = "working"
	h := placesWindow(t, "a1")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pa"})
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	cursorTo(t, h, "WORKING")
	for range 5 {
		if onRow(t, h).Tab == "bm" {
			break
		}
		h.press("j")
	}
	h.follow(tabs)
	wantPlace(t, h, "j onto Beta's harness", ScopeEverything, "pb", "bm", BlockList)
	h.press("enter")
	h.follow(tabs)
	wantPlace(t, h, "enter on it", ScopeProject, "pb", "bm", BlockTerminal)
}

// Left for an empty project, the main harness is still the tab focus is on.
// Its row shows it again.
func TestMainHarnessRowFromAnEmptyProject(t *testing.T) {
	h := listWindow(t, "h")
	h.m.SelectProject("pc")
	h.follow(listTabs)
	if s := h.m.Selection(); s.Tab != "" {
		t.Fatalf("%q is open in an empty project", s.Tab)
	}
	h.m.GoToFixed("", "harness")
	answerHarness(h, h.srv.last(t, protocol.TypeHarness), "h")
	h.follow(listTabs)
	wantPlace(t, h, "the harness's row", ScopeProject, "", "h", BlockTerminal)
}

// A project's key ends search, as going anywhere does.
func TestFixedKeyFromSearch(t *testing.T) {
	h := placesWindow(t, "a1")
	h.m.Focus(BlockProjects)
	h.press("/")
	h.goes(harnessKey)
	if h.m.searching() != nil {
		t.Error("search is still up")
	}
	wantPlace(t, h, "S from search", ScopeProject, "pa", "am", BlockTerminal)
	h.goes(harnessKey)
	wantPlace(t, h, "S again", ScopeProject, "pa", "a1", BlockTerminal)
}

// Stepped onto in Everything's lists and then entered before it's ready, the
// main harness still shows, with what was typed for it.
func TestMainHarnessSteppedOntoThenEntered(t *testing.T) {
	h := placesWindow(t, "a1")
	tabs := placeTabs()
	tabs[0].State = "needs_you"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pa"})
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	h.press("g", "g")
	for range 6 {
		if onRow(t, h).Tab == "h" {
			break
		}
		h.press("j")
	}
	ask := h.srv.last(t, protocol.TypeHarness)
	h.press("enter", "x")
	if sent := h.srv.take(); len(keysTo(sent)) != 0 || slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeHarness }) {
		t.Fatalf("enter x sent %+v, want nothing until the answer", sent)
	}
	answerHarness(h, ask, "h")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"h"}) {
		t.Errorf("x went to %q, want h", got)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: ""})
	wantPlace(t, h, "the answer", ScopeProject, "", "h", BlockTerminal)
	if h.m.notice != "" {
		t.Errorf("notice %q", h.m.notice)
	}
}

// A project's key pressed before the server has said the window is in the
// project is about the project A is in by then, not the one they left.
func TestFixedKeyBeforeTheProjectIsListed(t *testing.T) {
	beta := func(from string) *harness {
		h := placesWindow(t, from)
		h.m.GoToFixed("pb", "harness") // as the palette does
		return h
	}
	h := beta("a1")
	h.press(harnessKey)
	if h.m.focused != "b3" { // Beta's first, as there's nowhere to go back to
		t.Errorf("S at once is on %q, want Beta's b3", h.m.focused)
	}
	h = beta("a1")
	h.srv.take()
	h.press("ctrl+b", "f")
	if ask := h.srv.last(t, protocol.TypeForum); ask.Project != "pb" {
		t.Errorf("f at once asked for the forum of %q, want Beta's", ask.Project)
	}

	// From a project with nothing open.
	h = placesWindow(t, "a1")
	h.m.SelectProject("pc")
	h.follow(placeTabs())
	h.m.GoToFixed("pb", "harness")
	h.press(harnessKey)
	if h.m.focused != "b3" {
		t.Errorf("from Gamma, S at once is on %q, want Beta's b3", h.m.focused)
	}
}

// Everything picked before the main harness answers is A going elsewhere:
// what they type next is for the session that's open.
func TestEverythingLetsTheMainHarnessGo(t *testing.T) {
	h := placesWindow(t, "l1")
	h.m.GoToFixed("", "harness")
	ask := h.srv.last(t, protocol.TypeHarness)
	h.m.SelectEverything()
	h.srv.take()
	h.press("x")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"l1"}) {
		t.Errorf("x went to %q, want l1", got)
	}
	answerHarness(h, ask, "h")
	wantPlace(t, h, "the answer", ScopeEverything, "", "l1", BlockTerminal)
	if h.m.notice != "" {
		t.Errorf("notice %q", h.m.notice)
	}
}

// In the columns too, the keys that close, rename and move say why they don't.
func TestFixedRowsSayTheyStay(t *testing.T) {
	for row, want := range map[string]string{"Project harness": "The harness is always there", "# Forum": "The forum is always there", "Board": "The board is always there", "Notes": "The notes are always there"} {
		for _, k := range []string{"x", "r", "m"} {
			h := keysWindow(t, "b") // whose board and notes aren't open
			cursorTo(t, h, row)
			h.m.notice = ""
			h.srv.take()
			h.press(k)
			if h.m.notice != want || h.m.mode != modeTab || h.m.OpenFloatNow() != nil {
				t.Errorf("%s on %s: notice %q, mode %v, float %v", k, row, h.m.notice, h.m.mode, h.m.OpenFloatNow())
			}
			h.srv.none(t, protocol.TypeClose)
		}
	}
	h := onHarness(t)
	h.m.Focus(BlockSession)
	h.press("x")
	if h.m.notice != "The harness is always there" {
		t.Errorf("x in the Session block: notice %q", h.m.notice)
	}
}

// A main harness that takes longer than a tab may is still waited for, with
// what's typed, until the server says it can't be had.
func TestSlowMainHarnessIsWaitedFor(t *testing.T) {
	for _, refused := range []bool{false, true} {
		h := placesWindow(t, "l1")
		now := clocked(h)
		h.m.GoToFixed("", "harness")
		ask := h.srv.last(t, protocol.TypeHarness)
		h.press("x")
		*now = now.Add(awaitFor + time.Minute)
		h.update(tabLateMsg{})
		if h.m.lateTicking {
			t.Error("the window keeps waking for a tab that has no time limit")
		}
		h.press("y")
		h.srv.none(t, protocol.TypeKey)
		if refused {
			h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "the harness couldn't be opened"})
			wantPlace(t, h, "a refusal", ScopeProject, "", "l1", BlockTerminal)
			h.srv.none(t, protocol.TypeKey)
			continue
		}
		answerHarness(h, ask, "h")
		wantPlace(t, h, "a late answer", ScopeProject, "", "h", BlockTerminal)
		if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"h", "h"}) {
			t.Errorf("what was typed went to %q, want both to h", got)
		}
	}
}

// The bottom bar says the main harness is starting while keys are kept for
// it, once that has taken long enough to notice.
func TestMainHarnessSaysItsStarting(t *testing.T) {
	says := func(h *harness) bool { return strings.Contains(h.plain(), harnessStarting) }
	begin := func() (*harness, *time.Time, protocol.Message) {
		h := placesWindow(t, "l1")
		now := clocked(h)
		h.m.Focus(BlockProjects)
		h.press("k")
		return h, now, h.srv.last(t, protocol.TypeHarness)
	}
	h, now, ask := begin()
	*now = now.Add(harnessSlow)
	if says(h) {
		t.Error("it says so with the keys still in column 1")
	}
	h, now, ask = begin()
	h.press("enter")
	if says(h) {
		t.Error("it says so at once")
	}
	if !h.m.slowTicking {
		t.Error("nothing wakes the window to say so")
	}
	*now = now.Add(harnessSlow)
	h.update(harnessSlowMsg{})
	if !says(h) {
		t.Fatalf("it doesn't say so:\n%s", h.plain())
	}
	if h.m.slowTicking {
		t.Error("the window goes on waking")
	}
	h.press("x")
	if !says(h) {
		t.Error("typing for it took the line away")
	}
	answerHarness(h, ask, "h")
	if says(h) {
		t.Error("it's still said once the harness is here")
	}

	for name, away := range map[string]func(h *harness){
		"another session": func(h *harness) { h.press("ctrl+b", "2") },
		"Everything":      func(h *harness) { h.m.SelectEverything() },
		"column 2":        func(h *harness) { h.m.Focus(BlockList) },
		"the float":       func(h *harness) { h.press(`ctrl+\`) },
	} {
		h, now, _ := begin()
		h.press("enter")
		*now = now.Add(harnessSlow)
		away(h)
		if h.m.barNotice() == harnessStarting {
			t.Errorf("gone to %s, it's still said", name)
		}
	}
}

// However A leaves while a fixed tab is on its way, the wait for it ends: what
// they type goes to the tab they're on, and the late answer moves nothing.
func TestLeavingEndsTheWaitForAFixedTab(t *testing.T) {
	project := func(h *harness) {
		h.m.Focus(BlockProjects)
		h.press("n")
		typeText(h, "Delta")
		h.press("enter")
	}
	for name, c := range map[string]struct {
		leave func(h *harness)
		on    string // the tab A is on then
	}{
		"a new tab": {func(h *harness) {
			h.press("ctrl+b", "c")
			ask := h.srv.last(t, protocol.TypeNew)
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(placeTabs(), protocol.TabInfo{ID: "new"}), Projects: listProjects})
			h.server(protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: "new"})
		}, "new"},
		"a reopened tab": {func(h *harness) {
			h.press("ctrl+shift+t")
			ask := h.srv.last(t, protocol.TypeReopen)
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(placeTabs(), protocol.TabInfo{ID: "again"}), Projects: listProjects})
			h.server(protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: "again"})
			h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "again", Focused: "again"})
		}, "again"},
		"a project that can't be made": {func(h *harness) {
			project(h)
			h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(t, protocol.TypeNewProject).ID, Text: "no"})
			h.m.Focus(BlockTerminal)
		}, "l1"},
		"the notes, opened and closed":        {func(h *harness) { h.press("ctrl+shift+e", "ctrl+shift+e") }, "l1"},
		"the harness's float, opened, closed": {func(h *harness) { h.press("ctrl+space", "ctrl+space") }, "l1"},
		"Claude's record, opened and closed":  {func(h *harness) { h.m.OpenFloat(&recordFloat{tab: "l1"}); h.m.CloseFloat() }, "l1"},
		"search, then esc":                    {func(h *harness) { h.m.openSearch(); h.press("esc") }, "l1"},
		"stepping on":                         {func(h *harness) { h.press("ctrl+shift+n") }, "l2"},
		"stepping back to the open tab":       {func(h *harness) { h.press("ctrl+shift+super+n") }, "l1"},
	} {
		for _, to := range onTheWayTo {
			if strings.HasPrefix(name, "stepping") && to.which != "harness" {
				continue // on the way to Beta, next waits for its list, and the next place isn't l1's
			}
			t.Run(to.which+"/"+name, func(t *testing.T) {
				h := placesWindow(t, "l1")
				ask := h.goesTo(to.project, to.which)
				c.leave(h)
				if h.m.OpenFloatNow() != nil || h.m.searching() != nil || h.m.shell.focus != BlockTerminal {
					t.Fatalf("not back on the terminal: float %v, focus %v", h.m.OpenFloatNow(), h.m.shell.focus)
				}
				h.srv.take()
				h.press("x")
				h.answerAsk(ask)
				if got := keysTo(h.srv.take()); !slices.Equal(got, []string{c.on}) {
					t.Errorf("x went to %q, want %s", got, c.on)
				}
				if s := h.m.Selection(); s.Tab != c.on {
					t.Errorf("the late answer moved the window to %+v, want %s", s, c.on)
				}
			})
		}
	}
}

// The answer coming while a float is up ends nothing more than the float's
// opening did: the float stays, and closing it is back on the tab under it,
// with nothing said. The palette and help are no leaving.
func TestMainHarnessAnswersUnderAFloat(t *testing.T) {
	for name, c := range map[string]struct {
		open func(h *harness)
		on   string
	}{
		"Claude's record": {func(h *harness) { h.m.OpenFloat(&recordFloat{tab: "l1"}) }, "l1"},
		"help":            {func(h *harness) { h.press("ctrl+b", "?") }, "h"},
		"the palette":     {func(h *harness) { h.press("super+k") }, "h"},
	} {
		h := placesWindow(t, "l1")
		h.m.GoToFixed("", "harness")
		ask := h.srv.last(t, protocol.TypeHarness)
		c.open(h)
		if up := h.m.harnessComing(); up != (c.on == "h") {
			t.Errorf("%s: waiting for the harness is %v", name, up)
		}
		up := h.m.OpenFloatNow()
		answerHarness(h, ask, "h")
		if up == nil || h.m.OpenFloatNow() == nil {
			t.Fatalf("%s: float %v then %v", name, up, h.m.OpenFloatNow())
		}
		h.m.CloseFloat()
		h.srv.take()
		h.press("x")
		if got := keysTo(h.srv.take()); !slices.Equal(got, []string{c.on}) || h.m.Selection().Tab != c.on || h.m.notice != "" {
			t.Errorf("%s: x went to %q on %q with notice %q, want %s", name, got, h.m.Selection().Tab, h.m.notice, c.on)
		}
	}
}

// The main harness's own float over the wait for it still fills, from its own
// answer and not the main area's.
func TestHarnessFloatFillsOverTheWait(t *testing.T) {
	h := placesWindow(t, "l1")
	h.m.GoToFixed("", "harness")
	first := h.srv.last(t, protocol.TypeHarness)
	own := askedHarness(t, h, "ctrl+space")
	if own.ID == first.ID {
		t.Fatalf("both asks are %q", own.ID)
	}
	h.press("x")
	answerHarness(h, first, "h")
	answerHarness(h, own, "h")
	f := h.m.openTabFloat()
	if f == nil || f.Tab() != "h" || h.m.Selection().Tab != "l1" {
		t.Fatalf("float %v over %q, want the harness over l1", f, h.m.Selection().Tab)
	}
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"h"}) {
		t.Errorf("x went to %q, want the float's h", got)
	}
}

// A's way back from a project they've since left for an empty one is gone: the
// same key again doesn't take them out of the empty one to it.
func TestFixedKeyOnTheWayToAnEmptyProjectForgetsTheWayBack(t *testing.T) {
	h := placesWindow(t, "b1")
	h.press(harnessKey) // Beta's harness, with b1 to go back to
	if n := len(h.m.shell.places.left); n != 1 {
		t.Fatalf("%d places to go back to, want b1", n)
	}
	h.press("ctrl+b", "J")
	if !h.m.goingEmpty() {
		t.Fatalf("not on the way to Gamma: %+v", h.m.Selection())
	}
	h.press(strings.Fields(forumKey)...)
	if left := h.m.shell.places.left; len(left) != 0 {
		t.Errorf("the way back is %+v, and Gamma has none", left)
	}
}

// On the way to a project with no tabs, the list still has the window in the
// one A left. The project's keys are for the one they picked.
func TestFixedKeysOnTheWayToAnEmptyProject(t *testing.T) {
	ways := map[string]func(*harness){
		"the picker": func(h *harness) {
			h.press("ctrl+b", "o")
			h.m.pickProject(slices.IndexFunc(h.m.picker.rows, func(r pickRow) bool { return r.project == "pc" }))
		},
		"the next place": func(h *harness) { h.press("ctrl+b", "J") },
	}
	for way, pick := range ways {
		for key, asks := range map[string]string{harnessKey: protocol.TypeHarness, forumKey: protocol.TypeForum, "ctrl+b B": protocol.TypeBoard} {
			t.Run(way+"/"+key, func(t *testing.T) {
				h := placesWindow(t, "b1") // Beta, the project above Gamma
				pick(h)
				if !h.m.goingEmpty() || h.m.pickedTo != "pc" {
					t.Fatalf("not on the way to Gamma: %+v", h.m.Selection())
				}
				h.srv.take()
				h.press(strings.Fields(key)...)
				sent := h.srv.take()
				wantNotPulledTo(t, sent)
				var asked []string
				for _, m := range sent {
					switch m.Type {
					case protocol.TypeForum, protocol.TypeBoard, protocol.TypeHarness:
						asked = append(asked, m.Type+" "+m.Project)
					}
				}
				if !slices.Equal(asked, []string{asks + " pc"}) {
					t.Fatalf("asked for %q, want Gamma's %s", asked, asks)
				}
				if n := len(h.m.shell.places.left); n != 0 {
					t.Errorf("%d places to go back to, and Gamma has none", n)
				}
			})
		}
	}
}

// A forum, board or notes that isn't open is asked for without the server
// moving the window, and the window goes there itself with the answer. What A
// types meanwhile is for that tab. An older server moves the window instead,
// and answers nothing.
func TestFixedTabNotOpenComes(t *testing.T) {
	for _, to := range onTheWayTo[1:] {
		for _, older := range []bool{false, true} {
			h := placesWindow(t, "l1")
			ask := h.goesTo(to.project, to.which)
			if !ask.Stay || ask.ID == "" {
				t.Fatalf("asked with %+v, want Stay and an id", ask)
			}
			h.press("x")
			h.srv.none(t, protocol.TypeKey)
			if older {
				h.movedFixed(ask)
			} else {
				h.answerFixed(ask)
			}
			sent := h.srv.take()
			id := "new-" + to.which
			if got := keysTo(sent); !slices.Equal(got, []string{id}) {
				t.Errorf("%s, older %v: x went to %q", to.which, older, got)
			}
			if got := showsIn(sent); !older && !slices.Contains(got, id+":"+id) {
				t.Errorf("%s: shows %q, want one of %s", to.which, got, id)
			}
			h.tabs(h.m.projects, h.m.allTabs, id)
			wantPlace(t, h, to.which, ScopeProject, "pb", id, BlockTerminal)
			if h.m.forumAsked != "" {
				t.Errorf("%s, older %v: still waited for", to.which, older)
			}
		}
	}
}

// A project's key pressed while another project's forum is on its way is for
// the project on screen, and the forum's answer doesn't take A off it. With
// that tab not open either, the two answers may come in either order.
func TestFixedKeyWhileAnotherProjectsForumComes(t *testing.T) {
	h := placesWindow(t, "a1")
	ask := h.goesTo("pb", "forum")
	h.press(harnessKey)
	h.answerFixed(ask)
	h.answerAll()
	wantPlace(t, h, "S", ScopeProject, "pa", "am", BlockTerminal)

	for _, forumFirst := range []bool{true, false} {
		h := stepWindow(t, "a1", "ba")
		forum := h.goesTo("pb", "forum")
		h.press("ctrl+b", "B")
		asks := []protocol.Message{forum, h.srv.last(t, protocol.TypeBoard)}
		if asks[1].Project != "pa" {
			t.Fatalf("B asked for the board of %q, want Alpha's", asks[1].Project)
		}
		if !forumFirst {
			slices.Reverse(asks)
		}
		for _, ask := range asks {
			h.answerFixed(ask)
		}
		h.answerAll()
		wantPlace(t, h, "B", ScopeProject, "pa", "new-board", BlockTerminal)
	}
}

// Moving a fixed tab or its row says why nothing happens, as x, r and m do.
func TestMovingAFixedTabSaysItStays(t *testing.T) {
	says := map[string]string{"am": "The harness is always there", "fa": "The forum is always there",
		"ba": "The board is always there", "na": "The notes are always there"}
	for tab, want := range says {
		for _, c := range []struct {
			focus BlockID
			keys  []string
		}{
			{BlockTerminal, []string{"ctrl+b", "<"}}, {BlockTerminal, []string{"ctrl+b", ">"}}, {BlockTerminal, []string{"ctrl+alt+down"}},
			{BlockList, []string{"J"}}, {BlockList, []string{"K"}},
		} {
			h := placesWindow(t, tab)
			h.m.Focus(c.focus)
			h.press(c.keys...)
			if h.m.notice != want {
				t.Errorf("%v with %s open: notice %q, want %q", c.keys, tab, h.m.notice, want)
			}
			h.srv.none(t, protocol.TypeMove)
		}
	}
	// A row whose tab isn't open, with a session open.
	for row, want := range map[string]string{"# Forum": says["fa"], "Board": says["ba"], "Notes": says["na"]} {
		h := keysWindow(t, "b")
		h.m.allTabs = slices.DeleteFunc(slices.Clone(h.m.allTabs), func(t protocol.TabInfo) bool { return t.Kind == "forum" || t.Kind == "board" || t.Kind == "notes" })
		cursorTo(t, h, row)
		h.srv.take()
		h.press("J")
		if h.m.notice != want {
			t.Errorf("J on %s: notice %q, want %q", row, h.m.notice, want)
		}
		h.srv.none(t, protocol.TypeMove)
	}
}
