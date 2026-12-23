package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// testPage is a page that notes what it gets and takes every key but those
// in pass.
type testPage struct {
	name  string
	pass  string
	keys  []string
	mice  []BlockMouse
	rows  int
	w, h  int
	shown int
}

func (p *testPage) View(m *Model, w, h int) string { p.w, p.h = w, h; return "PAGE " + p.name }
func (p *testPage) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	p.keys = append(p.keys, k.String())
	return k.String() != p.pass, nil
}
func (p *testPage) Mouse(m *Model, e BlockMouse) tea.Cmd { p.mice = append(p.mice, e); return nil }
func (p *testPage) Wheel(m *Model, delta int)            { p.rows += delta }
func (p *testPage) Hints(m *Model) []Hint                { return []Hint{{Key: "p", Label: "page's"}} }
func (p *testPage) Shown(m *Model)                       { p.shown++ }

// addPages gives scope's float a page for each name, after its own tabs.
func addPages(t *testing.T, scope FloatScope, names ...string) map[string]*testPage {
	t.Helper()
	was := permanentTabs[scope]
	t.Cleanup(func() { permanentTabs[scope] = was })
	pages := map[string]*testPage{}
	tabs := slices.Clone(was)
	for _, n := range names {
		pages[n] = &testPage{name: n}
		tabs = append(tabs, FloatTab{Name: n, Mark: "%", Title: "Page " + n, Page: pages[n]})
	}
	permanentTabs[scope] = tabs
	return pages
}

// wantScope checks that scope's float is open on the tab called name.
func wantScope(t *testing.T, h *harness, when string, scope FloatScope, name string) {
	t.Helper()
	if s, tab, ok := h.m.ScopeOpen(); !ok || s != scope || tab != name {
		t.Fatalf("%s: %v is open (float %v on %q, %v), want float %v on %s", when, h.m.OpenFloatNow(), s, tab, ok, scope, name)
	}
}

// wantNone checks that no float is open.
func wantNone(t *testing.T, h *harness, when string) {
	t.Helper()
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s: %s is open, want no float", when, f.Name())
	}
}

// scopeTitle is the open float's top border.
func scopeTitle(h *harness) string {
	r := h.m.slotRect(h.m.openScope())
	return cutCells(strings.Split(h.plain(), "\n")[r.Y], r.X, r.W)
}

// Each float's key opens it on the tab it was last on, closes it, and swaps
// it for the other. The first time that's the harness.
func TestFloatKeysSwap(t *testing.T) {
	addPages(t, ProjectFloat, "one")
	addPages(t, GlobalFloat, "two")
	for _, k := range []struct{ project, global []string }{
		{[]string{`ctrl+\`}, []string{"ctrl+|"}},
		{[]string{"ctrl+b", `\`}, []string{"ctrl+b", "|"}},
		{[]string{`ctrl+\`}, []string{`ctrl+shift+\`}},
		{[]string{`ctrl+\`}, []string{"ctrl+shift+|"}},
	} {
		h := listWindow(t, "a1")
		h.press(k.project...)
		wantScope(t, h, "the project's key", ProjectFloat, "harness")
		h.srv.none(t, protocol.TypeHarness) // it's there: nothing to ask for
		wantKeyTo(t, h, "the project's key", "am")
		h.press(k.global...)
		wantScope(t, h, "the global one's", GlobalFloat, "harness")
		h.press(k.global...)
		wantNone(t, h, "and again")
		wantKeyTo(t, h, "and again", "a1")

		h.m.OpenScope(ProjectFloat, "one")
		h.m.OpenScope(GlobalFloat, "two")
		wantScope(t, h, "swapped", GlobalFloat, "two")
		h.press(k.project...)
		wantScope(t, h, "swapped back", ProjectFloat, "one")
		h.press(k.project...)
		wantNone(t, h, "closed")
		h.press(k.global...)
		wantScope(t, h, "the global one after a close", GlobalFloat, "two")
		h.press(k.global...)

		// Another project's float has a last tab of its own.
		h.m.goToTab("b1")
		h.follow(listTabs)
		h.press(k.project...)
		wantScope(t, h, "in Beta", ProjectFloat, "harness")
	}
}

// Closing after a swap goes back to the block the first was opened from.
func TestSwappedFloatsGoBackToTheBlock(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.Focus(BlockList)
	h.press(`ctrl+\`, "ctrl+|", `ctrl+\`, `ctrl+\`)
	wantNone(t, h, "closed")
	wantFocus(t, h, BlockList, "closing it")
}

// At the top level there's no project to show, so the project's key is the
// global float's. A tab asked for by name is never the global one's instead.
func TestTopLevelProjectKeyOpensGlobal(t *testing.T) {
	h := listWindow(t, "l1")
	h.press(`ctrl+\`)
	wantScope(t, h, `ctrl+\`, GlobalFloat, "harness")
	h.press(`ctrl+\`)
	wantNone(t, h, "and again")
	h.m.OpenScope(ProjectFloat, "harness")
	wantNone(t, h, "a project's tab by name")
	if h.m.notice != "The top level has no project harness" {
		t.Errorf("notice %q", h.m.notice)
	}
	// A project with nothing open in it is still a project.
	h = listWindow(t, "b1")
	moveTo(h, "pc")
	h.press(`ctrl+\`)
	wantScope(t, h, "in Gamma", ProjectFloat, "harness")
	if !strings.Contains(scopeTitle(h), "Gamma › Project harness") {
		t.Errorf("title %q", scopeTitle(h))
	}
}

// The main harness's key changes to its tab, closes the float when that's
// showing, and takes the project float's place.
func TestPrefixSpaceChangesTab(t *testing.T) {
	addPages(t, GlobalFloat, "one")
	for _, k := range [][]string{{"ctrl+b", "space"}, {"ctrl+space"}} {
		h := listWindow(t, "a1")
		h.m.OpenScope(GlobalFloat, "one")
		h.press(k...)
		wantScope(t, h, "from another tab", GlobalFloat, "harness")
		answerHarness(h, h.srv.last(t, protocol.TypeHarness), "h")
		wantKeyTo(t, h, "from another tab", "h")
		h.press(k...)
		wantNone(t, h, "and again")
		h.press(`ctrl+\`)
		h.press(k...)
		wantScope(t, h, "from the project's", GlobalFloat, "harness")
	}
}

// With the project float open its harness's key changes its tab, or closes
// it. With the global float open it goes there in the main area.
func TestProjectKeyInTheProjectFloat(t *testing.T) {
	addPages(t, ProjectFloat, "one")
	for _, k := range [][]string{{"ctrl+shift+s"}, {"ctrl+b", "S"}} {
		h := listWindow(t, "a1")
		h.m.OpenScope(ProjectFloat, "one")
		h.press(k...)
		wantScope(t, h, "the harness's key", ProjectFloat, "harness")
		wantOn(t, h, "pa", "a1", "the harness's key")
		h.press(k...)
		wantNone(t, h, "and again")
		wantOn(t, h, "pa", "a1", "and again")

		h.press("ctrl+|")
		h.press(k...)
		wantNone(t, h, "over the global float")
		wantOn(t, h, "pa", "am", "over the global float")
	}
}

func TestProjectHarnessNeverInGlobal(t *testing.T) {
	for _, on := range []string{"a1", "am", "b1", "l1"} {
		h := listWindow(t, on)
		openHarness(t, h, "h", "ctrl+|")
		wantKeyTo(t, h, "on "+on, "h")
		if title := scopeTitle(h); !strings.HasPrefix(title, "╭ Global › Main harness ") {
			t.Errorf("on %s the title is %q", on, title)
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: h.m.project})
		wantKeyTo(t, h, "on "+on+" after a list", "h")
	}
}

// A project with no harness says so. What's typed there goes nowhere, then or
// when one comes, and the main harness never shows in its place.
func TestMainHarnessNeverInProject(t *testing.T) {
	h := listWindow(t, "b1")
	late := askedHarness(t, h, "ctrl+space")
	h.press(`ctrl+\`)
	wantScope(t, h, `ctrl+\`, ProjectFloat, "harness")
	h.srv.none(t, protocol.TypeHarness)
	answerHarness(h, late, "h") // to the global float A swapped away from
	wantShows(t, h, "the late answer", "b1:b1")
	if p := h.plain(); !strings.Contains(p, "Beta has no harness.") || !strings.Contains(scopeTitle(h), "Beta › Project harness") {
		t.Fatalf("no line for a project with no harness:\n%s", p)
	}
	h.press("x", "enter", "ctrl+shift+j", "ctrl+b", "ctrl+b")
	h.update(tea.PasteMsg{Content: "pasted"})
	if sent := h.srv.take(); len(sent) != 0 {
		t.Fatalf("sent %+v with nothing there", sent)
	}
	if h.m.notice != "Beta has no harness" {
		t.Errorf("notice %q", h.m.notice)
	}
	bm := protocol.TabInfo{ID: "bm", Name: "planner", Kind: "claude", ProjectID: "pb", Key: "main"}
	bring(h, bm)
	sent := h.srv.take()
	if len(keysTo(sent)) != 0 || !slices.Equal(showsIn(sent), []string{"b1+bm:bm"}) {
		t.Fatalf("as its harness came it sent %+v, want only a show of it", sent)
	}
	h.rests() // it came as A typed
	wantKeyTo(t, h, "once it has one", "bm")

	h = listWindow(t, "b1")
	h.press(`ctrl+\`, "esc")
	wantNone(t, h, "esc with no program")
	wantKeyTo(t, h, "esc with no program", "b1")
}

func TestKeysWaitForTheTab(t *testing.T) {
	h := listWindow(t, "a1")
	ask := askedHarness(t, h, "ctrl+|")
	if !strings.Contains(h.plain(), harnessStarting) {
		t.Fatalf("no line while the harness starts:\n%s", h.plain())
	}
	h.press("h", "i")
	h.update(tea.PasteMsg{Content: "pasted"})
	if sent := h.srv.take(); len(sent) != 0 {
		t.Fatalf("sent %+v before it came", sent)
	}
	answerHarness(h, ask, "h")
	sent := h.srv.take()
	if got := strings.Join(keysTo(sent), ","); got != "h,h" {
		t.Fatalf("the keys went to %q, want both to h", got)
	}
	if last := sent[len(sent)-1]; last.Type != protocol.TypePaste || last.Tab != "h" {
		t.Errorf("last sent %+v, want the paste", last)
	}
}

// What's held for a harness goes nowhere once A has swapped floats or tabs.
func TestSwapDropsHeldKeys(t *testing.T) {
	pages := addPages(t, GlobalFloat, "one")
	for name, c := range map[string]struct {
		away, back func(h *harness)
		on         string
	}{
		"the other float": {away: func(h *harness) { h.press(`ctrl+\`) }, on: "am"},
		"another tab":     {away: func(h *harness) { h.m.OpenScope(GlobalFloat, "one"); h.press("x") }},
	} {
		h := listWindow(t, "a1")
		ask := askedHarness(t, h, "ctrl+|")
		h.press("r", "m")
		c.away(h)
		answerHarness(h, ask, "h")
		if got := keysTo(h.srv.take()); len(got) != 0 {
			t.Errorf("%s: what was held went to %q", name, got)
		}
		wantKeyTo(t, h, name, c.on)
		h.m.OpenScope(GlobalFloat, "harness")
		answerHarness(h, h.srv.last(t, protocol.TypeHarness), "h")
		if got := keysTo(h.srv.take()); len(got) != 0 {
			t.Errorf("%s, then back: what was held went to %q", name, got)
		}
	}
	if !slices.Equal(pages["one"].keys, []string{"x"}) {
		t.Errorf("the page got %q, want only the x typed there", pages["one"].keys)
	}
}

// Every esc is Claude's, whatever it's doing, and closes nothing.
func TestEscEscGoesToClaude(t *testing.T) {
	for _, c := range []struct {
		scope FloatScope
		tab   string
	}{{ProjectFloat, "am"}, {GlobalFloat, "h"}} {
		for _, state := range []string{"done", "working", "needs_you"} {
			h := listWindow(t, "a1")
			h.m.OpenScope(c.scope, "")
			if c.scope == GlobalFloat {
				answerHarness(h, h.srv.last(t, protocol.TypeHarness), "h")
			}
			harnessState(h, c.tab, state)
			h.srv.take()
			h.press("esc", "esc", "esc")
			wantScope(t, h, state, c.scope, "harness")
			if got := keysTo(h.srv.take()); !slices.Equal(got, []string{c.tab, c.tab, c.tab}) {
				t.Errorf("%s: the escs went to %q, want all three to %s", state, got, c.tab)
			}
		}
	}
}

// A float shows the tab that's open behind it at its own size, and what's
// behind stays inside the terminal.
func TestSameTabBehindTheFloat(t *testing.T) {
	for _, c := range []struct {
		on          string
		open, close []string
	}{
		{"h", []string{"ctrl+space"}, []string{"ctrl+space"}},
		{"am", []string{`ctrl+\`}, []string{`ctrl+\`}},
		{"fa", []string{`ctrl+\`, "ctrl+b", "f"}, []string{"ctrl+b", "f"}},
	} {
		h := listWindow(t, c.on)
		before, _ := h.m.shown()
		h.press(c.open...)
		if c.on == "h" {
			answerHarness(h, h.srv.last(t, protocol.TypeHarness), "h")
		}
		f := h.m.openScope()
		shown, focused := h.m.shown()
		if in := f.Inner(h.m); focused != c.on || len(shown) != 2 || shown[0].Tab != c.on || shown[1] != (protocol.ShownTab{Tab: c.on, Cols: in.W, Rows: in.H}) {
			t.Fatalf("shown %+v focused %q", shown, focused)
		}
		h.server(screenOf(c.on, 46, map[int]string{0: strings.Repeat("w", 194)}))
		for i, row := range strings.Split(h.plain(), "\n")[1:47] {
			if !strings.HasSuffix(row, "│") {
				t.Fatalf("row %d of the terminal's border is drawn over: %q", i+1, row)
			}
		}
		h.press(c.close...)
		wantNone(t, h, "its key again")
		if after := h.srv.last(t, protocol.TypeShow).Shown; !slices.Equal(after, before) {
			t.Errorf("closed on %s it shows %+v, want %+v as before", c.on, after, before)
		}
		wantKeyTo(t, h, "its key again", c.on)
	}
}

// An agent taking the window to another project leaves up a float A is
// typing in, with its own project's tabs, and it still closes.
func TestFloatStaysWhileTyping(t *testing.T) {
	h := listWindow(t, "a1")
	h.press(`ctrl+\`, "x")
	moveTo(h, "pb")
	land(h, "b1")
	wantScope(t, h, "in Beta", ProjectFloat, "harness")
	wantKeyTo(t, h, "in Beta", "am")
	if h.m.focused != "b1" || h.m.project != "pb" || h.m.showMoved || h.m.awaiting {
		t.Fatalf("on %q in %q, expecting a move %v, waiting %v; want b1 in pb", h.m.focused, h.m.project, h.m.showMoved, h.m.awaiting)
	}
	if title := scopeTitle(h); !strings.Contains(title, "Alpha › Project harness") {
		t.Errorf("title %q, want still Alpha's", title)
	}
	h.press(`ctrl+\`)
	wantNone(t, h, "its key")
	wantKeyTo(t, h, "its key", "b1")
	h.press(`ctrl+\`)
	if title := scopeTitle(h); !strings.Contains(title, "Beta › Project harness") {
		t.Errorf("title %q, want Beta's", title)
	}
	// At the top level its key still closes it, rather than swap it.
	h = listWindow(t, "a1")
	h.press(`ctrl+\`, "x")
	moveTo(h, "")
	land(h, "l1")
	wantScope(t, h, "at the top level", ProjectFloat, "harness")
	h.press(`ctrl+\`)
	wantNone(t, h, "its key at the top level")
}

func TestFloatClosesWhenTheWindowMoves(t *testing.T) {
	for name, move := range map[string]func(h *harness){
		"an agent, A not typing": func(h *harness) { h.stoppedTyping(); moveTo(h, "pb"); land(h, "b1") },
		"A":                      func(h *harness) { h.m.goToTab("b1") },
	} {
		for _, k := range []string{`ctrl+\`, "ctrl+|"} {
			h := listWindow(t, "a1")
			h.press(k, "x")
			move(h)
			wantNone(t, h, name)
			if h.m.focused != "b1" {
				t.Errorf("%s: on %q, want b1", name, h.m.focused)
			}
		}
	}
}

// A project's harness ending leaves its float up, saying so. The rest of what
// A was typing goes nowhere, and a new harness shows once there is one.
func TestMainAgentEndingLeavesTheFloat(t *testing.T) {
	h := listWindow(t, "a1")
	h.press(`ctrl+\`, "x")
	h.srv.take()
	without(h, "am")
	wantScope(t, h, "am ended", ProjectFloat, "harness")
	wantShows(t, h, "am ended", "a1:a1")
	if !strings.Contains(h.plain(), "Alpha has no harness.") || h.m.notice != "Project harness ended. "+typeAgain {
		t.Fatalf("notice %q:\n%s", h.m.notice, h.plain())
	}
	wantKeyTo(t, h, "am ended", "")
	h.rests()
	wantKeyTo(t, h, "once A has paused", "")
	h.stoppedTyping()
	without(h, "am", protocol.TabInfo{ID: "am2", Name: "planner", Kind: "claude", ProjectID: "pa", Key: "main"})
	wantShows(t, h, "another came", "a1+am2:am2")
	wantKeyTo(t, h, "another came", "am2")
}

// A project growing moves its harness from a session that goes on to a new
// planner, over two lists or in one. What A is typing stops there with a
// notice, whatever they pressed last, and never goes on to the planner.
func TestHarnessChangingStopsTyping(t *testing.T) {
	const another = "Project harness is another session now. " + typeAgain
	was := protocol.TabInfo{ID: "am", Name: "planner", Kind: "claude", ProjectID: "pa"}
	planner := protocol.TabInfo{ID: "pl", Name: "planner", Kind: "claude", ProjectID: "pa", Key: "main"}
	for _, last := range []string{"x", "enter"} {
		h := listWindow(t, "a1")
		h.press(`ctrl+\`, last)
		without(h, "am", was)
		if h.m.notice != "Alpha has no harness. "+typeAgain {
			t.Fatalf("%s, then no harness: notice %q", last, h.m.notice)
		}
		wantKeyTo(t, h, "no harness", "")
		without(h, "am", was, planner)
		wantKeyTo(t, h, "then the planner", "")
		h.rests()
		wantKeyTo(t, h, "once A has paused", "pl")

		h = listWindow(t, "a1")
		h.press(`ctrl+\`, last)
		without(h, "am", was, planner)
		if h.m.notice != another {
			t.Fatalf("%s, then the planner in one list: notice %q", last, h.m.notice)
		}
		wantKeyTo(t, h, "the planner in one list", "")
		h.rests()
		wantKeyTo(t, h, "once A has paused", "pl")
	}

	// Typing on at a float with no harness isn't for the one that comes.
	h := listWindow(t, "a1")
	without(h, "am", was)
	h.press(`ctrl+\`, "x")
	without(h, "am", was, planner)
	if h.m.notice != another {
		t.Errorf("the planner came as A typed: notice %q", h.m.notice)
	}
	wantKeyTo(t, h, "the planner came as A typed", "")

	// With A not typing it's just the new one.
	h = listWindow(t, "a1")
	h.press(`ctrl+\`)
	without(h, "am", was, planner)
	wantKeyTo(t, h, "A not typing", "pl")
}

// Having picked a project with no sessions, A is in it before the list says
// so: its float opens, never that of the project they left.
func TestProjectFloatOnTheWayToAnEmptyProject(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.SelectProject("pc")
	h.srv.take()
	h.press(`ctrl+\`, "x")
	wantScope(t, h, "before the list", ProjectFloat, "harness")
	if got := h.m.openScope().project; got != "pc" {
		t.Fatalf("it's the float of %q, want Gamma's", got)
	}
	sent := h.srv.take()
	if got := keysTo(sent); len(got) != 0 {
		t.Errorf("a key went to %q", got)
	}
	for _, show := range showsIn(sent) {
		if show != ":" {
			t.Errorf("show %q takes the window back", show)
		}
	}
	moveTo(h, "pc")
	wantScope(t, h, "after the list", ProjectFloat, "harness")
	wantKeyTo(t, h, "after the list", "")
	h.press(`ctrl+\`)
	wantNone(t, h, "its key again")

	h = listWindow(t, "a1")
	h.m.SelectProject("pc")
	moveTo(h, "pc")
	h.press(`ctrl+\`)
	if f := h.m.openScope(); f == nil || f.project != "pc" {
		t.Fatalf("opened after the list: %+v, want Gamma's", f)
	}
	wantKeyTo(t, h, "opened after the list", "")
}

// With Everything picked, the project's float is the open session's, and the
// pick is as it was with it open and once it closes.
func TestProjectFloatKeepsEverything(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.SelectEverything()
	want := h.m.Selection()
	if want.Scope != ScopeEverything {
		t.Fatalf("selection %+v, want Everything", want)
	}
	for _, when := range []string{"open", "closed"} {
		h.press(`ctrl+\`)
		moveTo(h, "pa")
		if (h.m.openScope() != nil) != (when == "open") {
			t.Fatalf("%s: %v is open", when, h.m.OpenFloatNow())
		}
		if s := h.m.Selection(); s != want {
			t.Errorf("%s: selection %+v, want %+v", when, s, want)
		}
	}
}

func TestArchivedProjectHasNoFloat(t *testing.T) {
	archived := slices.Clone(listProjects)
	archived[0].Archived = true
	archive := func(h *harness) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: archived, Project: "pa"})
	}
	h := listWindow(t, "a1")
	archive(h)
	h.press(`ctrl+\`)
	wantNone(t, h, "in an archived project")
	if h.m.notice != "Alpha is archived" {
		t.Errorf("notice %q", h.m.notice)
	}
	h.press("ctrl+|", `ctrl+\`)
	wantScope(t, h, "over the global float", GlobalFloat, "harness")

	h = listWindow(t, "a1")
	h.press(`ctrl+\`, "x")
	archive(h)
	wantNone(t, h, "archived with it open")
	if h.m.notice != "Alpha was archived. "+typeAgain {
		t.Errorf("notice %q", h.m.notice)
	}
	wantKeyTo(t, h, "archived as A typed", "")
	// The global float isn't the project's.
	h = listWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+|")
	archive(h)
	wantScope(t, h, "archived under the global float", GlobalFloat, "harness")
}

// Shrinking below what it needs takes a float down, and neither opens there.
func TestTooSmallSaysSo(t *testing.T) {
	for k, why := range map[string]string{
		`ctrl+\`: "The window is too small for the project float",
		"ctrl+|": "The window is too small for the global float",
	} {
		h := listWindow(t, "a1")
		h.press(k)
		h.srv.take()
		h.update(tea.WindowSizeMsg{Width: 120, Height: 6})
		wantNone(t, h, k+" at 6 rows")
		if h.m.notice != why {
			t.Errorf("notice %q, want %q", h.m.notice, why)
		}
		if show := h.srv.last(t, protocol.TypeShow); show.Focused != "a1" || len(show.Shown) != 1 {
			t.Errorf("show %+v, want a1 alone", show)
		}
		h.m.notice = ""
		h.press(k)
		wantNone(t, h, k+" opened at 6 rows")
		h.srv.none(t, protocol.TypeHarness)
		if h.m.notice != why {
			t.Errorf("opening: notice %q, want %q", h.m.notice, why)
		}
	}
}

func TestFocusLeftClosesAndGoesToColumn2(t *testing.T) {
	addPages(t, ProjectFloat, "one")
	addPages(t, GlobalFloat, "one")
	for _, key := range []string{"ctrl+shift+h", "ctrl+shift+left"} {
		for _, on := range []string{"a1", "b1"} { // Beta has no harness
			for _, scope := range []FloatScope{ProjectFloat, GlobalFloat} {
				for _, tab := range []string{"harness", "one"} {
					h := listWindow(t, on)
					h.m.OpenScope(scope, tab)
					h.press(key)
					wantNone(t, h, key)
					wantFocus(t, h, BlockList, key+" from "+tab)
					if got := keysTo(h.srv.take()); len(got) != 0 {
						t.Errorf("%s went to %q too", key, got)
					}
				}
			}
		}
	}
}

// Next and previous go round the float's tabs in the order drawn, and the
// prefix and a number goes to one. Neither moves the window.
func TestNextPreviousAndNumbers(t *testing.T) {
	pages := addPages(t, ProjectFloat, "one", "two")
	h := listWindow(t, "a1")
	h.press(`ctrl+\`)
	for _, c := range []struct {
		keys []string
		want string
	}{
		{[]string{"ctrl+shift+n"}, "notes"}, {[]string{"ctrl+b", "n"}, "forum"}, {[]string{"ctrl+shift+n"}, "board"},
		{[]string{"ctrl+shift+n"}, "one"}, {[]string{"ctrl+b", "n"}, "two"}, {[]string{"ctrl+shift+n"}, "harness"},
		{[]string{"ctrl+shift+p"}, "two"}, {[]string{"ctrl+b", "p"}, "one"},
		{[]string{"ctrl+b", "1"}, "harness"}, {[]string{"ctrl+b", "3"}, "forum"}, {[]string{"ctrl+b", "6"}, "two"},
	} {
		h.press(c.keys...)
		wantScope(t, h, strings.Join(c.keys, " "), ProjectFloat, c.want)
		wantOn(t, h, "pa", "a1", strings.Join(c.keys, " "))
	}
	for n, want := range map[string]string{"6": "Already on Page two", "7": "The project float has no tab 7", "9": "The project float has no tab 9"} {
		h.m.notice = ""
		h.press("ctrl+b", n)
		wantScope(t, h, "ctrl+b "+n, ProjectFloat, "two")
		if h.m.notice != want {
			t.Errorf("ctrl+b %s: notice %q, want %q", n, h.m.notice, want)
		}
	}
	if pages["two"].shown != 3 || pages["one"].shown != 2 {
		t.Errorf("told they show %d and %d times, want 2 and 3", pages["one"].shown, pages["two"].shown)
	}
	// With only the one tab there's nowhere to go, and the bottom bar says so.
	was := permanentTabs[GlobalFloat]
	t.Cleanup(func() { permanentTabs[GlobalFloat] = was })
	permanentTabs[GlobalFloat] = was[:1]
	h.press("ctrl+|", "ctrl+shift+n")
	wantScope(t, h, "next with one tab", GlobalFloat, "harness")
	if h.m.notice != "The global float has only this tab" {
		t.Errorf("notice %q", h.m.notice)
	}
}

// A reconnect keeps a float up on its tab, unless it was waiting on the old
// server's answer.
func TestReconnectWithAFloatOpen(t *testing.T) {
	addPages(t, GlobalFloat, "one")
	again := func(h *harness) {
		h.srv.take()
		h.update(reconnectedMsg{h.srv})
	}
	h := listWindow(t, "a1")
	h.press(`ctrl+\`)
	again(h)
	wantShows(t, h, "reconnecting", "a1+am:am")
	moveTo(h, "")
	moveTo(h, "pa")
	wantScope(t, h, "reconnected", ProjectFloat, "harness")
	wantKeyTo(t, h, "reconnected", "am")

	h = listWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+|")
	again(h)
	wantShows(t, h, "reconnecting", "a1+h:h")
	wantScope(t, h, "reconnected", GlobalFloat, "harness")

	for name, open := range map[string]func(h *harness){
		"a page":     func(h *harness) { h.m.OpenScope(GlobalFloat, "one") },
		"no harness": func(h *harness) { h.m.goToTab("b1"); h.follow(listTabs); h.press(`ctrl+\`) },
	} {
		h = listWindow(t, "a1")
		open(h)
		again(h)
		if h.m.openScope() == nil {
			t.Errorf("%s: the float closed", name)
		}
	}

	h = listWindow(t, "a1")
	h.press("ctrl+|", "x")
	again(h)
	wantNone(t, h, "reconnected while it waits")
	wantKeyTo(t, h, "what A was typing for it", "")
}

// A page gets the keys, the mouse from its own corner and the wheel, and
// nothing in it reaches a tab.
func TestPageInAFloat(t *testing.T) {
	p := addPages(t, GlobalFloat, "one")["one"]
	h := listWindow(t, "a1")
	h.m.OpenScope(GlobalFloat, "one")
	wantShows(t, h, "a page") // it's a float with no tab
	if h.m.openTabFloat() != nil {
		t.Error("a page counts as a float that shows a tab")
	}
	h.press("j", "esc", "ctrl+b", "[")
	if !slices.Equal(p.keys, []string{"j", "esc"}) {
		t.Errorf("the page got %q, want j and esc", p.keys)
	}
	if h.m.mode != modeTab || h.m.notice != "There's nothing to copy here" {
		t.Errorf("copy mode: mode %v, notice %q", h.m.mode, h.m.notice)
	}
	if !strings.Contains(h.plain(), "PAGE one") || !strings.Contains(scopeTitle(h), "Global › Page one") {
		t.Fatalf("the page isn't drawn:\n%s", h.plain())
	}
	in := h.m.openScope().Inner(h.m)
	if p.w != in.W || p.h != in.H {
		t.Errorf("drawn %dx%d, want %dx%d", p.w, p.h, in.W, in.H)
	}
	h.clicked(in.X+2, in.Y+3)
	if len(p.mice) == 0 || p.mice[0].X != 2 || p.mice[0].Y != 3 {
		t.Errorf("the page got mouse %+v, want a press at 2, 3", p.mice)
	}
	h.update(tea.MouseWheelMsg{X: in.X, Y: in.Y, Button: tea.MouseWheelDown})
	h.update(tea.MouseWheelMsg{X: in.X - 2, Y: in.Y, Button: tea.MouseWheelDown}) // the column's
	if p.rows != wheelstep.Lines() {
		t.Errorf("the page scrolled %d, want %d", p.rows, wheelstep.Lines())
	}
	h.update(tea.PasteMsg{Content: "pasted"})
	if sent := h.srv.take(); len(sent) != 0 {
		t.Errorf("sent %+v from a page", sent)
	}
	if h.m.notice != "Page one doesn't take a paste" {
		t.Errorf("a paste into a page: notice %q", h.m.notice)
	}
	p.pass = "esc"
	h.press("esc")
	wantNone(t, h, "an esc the page has no use for")
}

// pastePage is a page that takes a paste.
type pastePage struct {
	testPage
	pasted string
}

type pastedMsg struct{}

func (p *pastePage) Paste(m *Model, text string) tea.Cmd {
	p.pasted += text
	return func() tea.Msg { return pastedMsg{} }
}

// A page that can take a paste gets it, and what it asks for is run.
func TestPasteIntoAPage(t *testing.T) {
	addPages(t, GlobalFloat, "one")
	p := &pastePage{}
	tabs := permanentTabs[GlobalFloat]
	tabs[len(tabs)-1].Page = p
	h := listWindow(t, "a1")
	h.m.OpenScope(GlobalFloat, "one")
	h.srv.take()
	took, cmd := h.m.floatPaste("two\nlines")
	if !took || p.pasted != "two\nlines" || cmd == nil {
		t.Fatalf("taken %v, the page got %q, command %v", took, p.pasted, cmd != nil)
	}
	if _, is := cmd().(pastedMsg); !is {
		t.Error("the page's command isn't the one given back")
	}
	h.update(tea.PasteMsg{Content: "!"})
	if sent := h.srv.take(); p.pasted != "two\nlines!" || h.m.notice != "" || len(sent) != 0 {
		t.Errorf("the page got %q, notice %q, sent %+v", p.pasted, h.m.notice, sent)
	}
}

// What A types in a page doesn't go on to the session when its float is taken
// away.
func TestPageTakenAwayStopsTyping(t *testing.T) {
	addPages(t, ProjectFloat, "one")
	h := listWindow(t, "a1")
	h.m.OpenScope(ProjectFloat, "one")
	h.press("x")
	archived := slices.Clone(listProjects)
	archived[0].Archived = true
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: archived, Project: "pa"})
	wantNone(t, h, "archived")
	wantKeyTo(t, h, "archived as A typed", "")
	// Nor is A stopped when a goto closes one they weren't typing in.
	for _, c := range []struct{ on, tab string }{{"a1", "one"}, {"b1", "harness"}} {
		h = listWindow(t, c.on)
		h.m.OpenScope(ProjectFloat, c.tab)
		land(h, "l1")
		wantNone(t, h, "a goto")
		if !h.m.stoppedAt.IsZero() {
			t.Errorf("a goto over %s stopped A typing: %q", c.tab, h.m.notice)
		}
	}
	// The session under it ending takes nothing away.
	h = listWindow(t, "a1")
	h.m.OpenScope(ProjectFloat, "one")
	h.press("x")
	without(h, "a1")
	wantScope(t, h, "a1 ended", ProjectFloat, "one")
	if h.m.notice != "" || !h.m.stoppedAt.IsZero() {
		t.Errorf("a1 ended under a page: notice %q", h.m.notice)
	}
}

// A click on a tab in the column shows it, at either width, and one outside
// closes the float and counts where it landed.
func TestClicksInAFloat(t *testing.T) {
	addPages(t, ProjectFloat, "one", "two")
	for _, w := range []int{200, 90} {
		h := listWindow(t, "a1")
		h.update(tea.WindowSizeMsg{Width: w, Height: 50})
		h.press(`ctrl+\`)
		col := h.m.openScope().column(h.m)
		h.clicked(col.X+col.W-1, col.Y+5)
		wantScope(t, h, "a click on the sixth", ProjectFloat, "two")
		h.clicked(col.X+1, col.Y)
		wantScope(t, h, "a click on the first", ProjectFloat, "harness")
		h.clicked(col.X+1, col.Y+9)
		wantScope(t, h, "a click on no tab", ProjectFloat, "harness")
		if h.m.mode == modeCopy {
			t.Error("a click in the column started a selection")
		}
	}
	h := listWindow(t, "a1")
	h.press(`ctrl+\`)
	h.clicked(1, 9) // Beta's row in column 1
	h.follow(listTabs)
	wantNone(t, h, "a click on Beta")
	wantOn(t, h, "pb", "b3", "a click on Beta")
}

// The frame, the tab's size and the titles, with the wide column and the
// narrow one, whose title has the tab's key as well.
func TestScopeFloatDrawn(t *testing.T) {
	h := listWindow(t, "a1")
	h.press(`ctrl+\`)
	f := h.m.openScope()
	if r, in := h.m.slotRect(f), f.Inner(h.m); r != (Rect{X: 16, Y: 4, W: 168, H: 42}) || in != (Rect{X: 46, Y: 5, W: 137, H: 40}) {
		t.Errorf("at 200x50 it's at %+v with the tab at %+v", r, in)
	}
	if shown, _ := h.m.shown(); shown[1].Cols != 137 || shown[1].Rows != 40 {
		t.Errorf("shown %+v", shown)
	}
	if !f.Dims() {
		t.Error("it doesn't dim what's under it")
	}
	fillScreen(h, "am", 40, []string{"planner's first"})
	r := h.m.slotRect(f)
	row := cutCells(strings.Split(h.plain(), "\n")[r.Y+1], r.X, r.W)
	if !strings.HasPrefix(row, "│                            │planner's first") {
		t.Errorf("the first row is %q, want the column blank", row)
	}
	if next := cutCells(strings.Split(h.plain(), "\n")[r.Y+2], r.X, r.W); !strings.HasPrefix(next, "│ 1 ✳ Project harness    ^⇧s │") {
		t.Errorf("the second row is %q", next)
	}
	if title := scopeTitle(h); !strings.HasPrefix(title, "╭ Global │ Alpha › Project harness ─") || !strings.HasSuffix(title, "× ╮") {
		t.Errorf("title %q", title)
	}
	h.update(tea.WindowSizeMsg{Width: 90, Height: 30})
	if in := f.Inner(h.m); in.W != 76 {
		t.Errorf("at 90 wide the tab is %+v, want 76 wide", in)
	}
	if title := scopeTitle(h); !strings.HasPrefix(title, "╭ Global │ Alpha › Project harness  ^⇧s ─") {
		t.Errorf("narrow title %q", title)
	}
	openHarness(t, h, "h", "ctrl+|")
	if title := scopeTitle(h); !strings.HasPrefix(title, "╭ Global › Main harness  ^space │ Alpha ─") {
		t.Errorf("narrow title %q", title)
	}
}

// A tab whose Claude waits on A says so in purple in the column.
func TestScopeTabWaiting(t *testing.T) {
	h := listWindow(t, "a1")
	h.press(`ctrl+\`)
	harnessState(h, "am", "needs_you")
	if r := h.m.openScope().rows(h.m)[0]; !r.Waiting || r.Mark != "●" {
		t.Errorf("row %+v, want it waiting", r)
	}
	harnessState(h, "am", "working")
	if r := h.m.openScope().rows(h.m)[0]; r.Waiting || r.Mark != "✳" {
		t.Errorf("row %+v, want it as ever", r)
	}
}

// The bottom bar has the keys about the float's tabs, each with the action a
// click on it runs, and the frame has none.
func TestScopeHints(t *testing.T) {
	h := listWindow(t, "a1")
	window := h.m.terminalHints()
	h.press("ctrl+|")
	newShell := Hint{Key: "^t", Label: "new shell", Action: keys.NewTab}
	next, previous := Hint{Key: "^⇧n", Label: "next tab", Action: keys.NextTab}, Hint{Key: "^⇧p", Label: "previous", Action: keys.PrevTab}
	if got, want := h.m.barHints(), append(append([]Hint{newShell, next, previous}, window...), Hint{Key: "^|", Label: "close", Action: keys.GlobalFloat}); !slices.Equal(got, want) {
		t.Errorf("hints %+v, want %+v", got, want)
	}
	addPages(t, ProjectFloat, "one")
	h.m.OpenScope(ProjectFloat, "one")
	want := append(append([]Hint{{Key: "p", Label: "page's"}, newShell, next, previous}, window...), Hint{Key: `^\`, Label: "close", Action: keys.Float})
	if got := h.m.barHints(); !slices.Equal(got, want) {
		t.Errorf("hints %+v, want %+v", got, want)
	}
	for _, r := range []Hint{want[2], want[3], want[len(want)-1]} {
		h.m.OpenScope(ProjectFloat, "one")
		h.m.runHint(r)
		switch r.Label {
		case "close":
			wantNone(t, h, "a click on close")
		case "previous":
			wantScope(t, h, "a click on previous", ProjectFloat, "board")
		default:
			wantScope(t, h, "a click on "+r.Label, ProjectFloat, "harness")
		}
	}
}

// The keys about a session do nothing to the one behind a float, or to its
// tab, and the bottom bar says so.
func TestSessionKeysInAFloatSaySo(t *testing.T) {
	for _, k := range []string{"r", "L", "m", "<", ">"} {
		h := listWindow(t, "a1")
		h.press(`ctrl+\`, "ctrl+b", k)
		wantScope(t, h, k, ProjectFloat, "harness")
		if h.m.notice != "That key is for a session, not a tab of a float" {
			t.Errorf("%s: notice %q", k, h.m.notice)
		}
	}
}

// Asked for by name, a tab a float doesn't have opens nothing.
func TestOpenScopeOnNoSuchTab(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.OpenScope(GlobalFloat, "decisions")
	wantNone(t, h, "a tab it doesn't have")
	if h.m.notice != "The global float has no decisions" {
		t.Errorf("notice %q", h.m.notice)
	}
}

// With nothing running in the float's tab yet, esc has nowhere to go but the
// float: it closes it.
func TestEscClosesAFloatWhoseTabIsStillToCome(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.OpenScope(GlobalFloat, "harness")
	h.press("esc")
	if f := h.m.OpenFloatNow(); f != nil || len(h.m.floatHeld) != 0 {
		t.Fatalf("float %v, holding %d", f, len(h.m.floatHeld))
	}
}
