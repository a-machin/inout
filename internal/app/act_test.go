package app

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/acts"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// acts has an agent ask the window for a, and is the window's answer.
func (h *harness) acts(a protocol.Act) protocol.Act {
	h.t.Helper()
	a.By = "Builder"
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeAct, ID: "act-1", Act: &a})
	h.srv.mu.Lock()
	defer h.srv.mu.Unlock()
	for _, m := range h.srv.sent {
		if m.Type == protocol.TypeAct && m.ID == "act-1" && m.Act != nil {
			return *m.Act
		}
	}
	h.t.Fatalf("%s wasn't answered; sent %+v", a.Name, h.srv.sent)
	return protocol.Act{}
}

// done is acts for one that has to work.
func (h *harness) done(a protocol.Act) protocol.Act {
	h.t.Helper()
	got := h.acts(a)
	if got.Why != "" || got.Busy || got.Said == "" {
		h.t.Fatalf("%s: %+v", a.Name, got)
	}
	return got
}

// "Put these two side by side": the tabs share the panel, and the keys stay
// where they were, whichever of the two that is.
func TestAnAgentSplitsTwoTabsAndTheKeysStay(t *testing.T) {
	for _, on := range []string{"a", "b", "c"} {
		h := start(t, testSettings(t), 200, 50, threeTabs)
		h.m.SelectTab(on)
		got := h.done(protocol.Act{Name: "split-pane", Tab: "b", Beside: "a"})
		if i := h.m.splitWith("a"); i < 0 || !h.m.splits[i].Has("b") {
			t.Fatalf("on %s: splits %+v", on, h.m.splits)
		}
		if h.m.focused != on || h.m.shell.focus != BlockTerminal {
			t.Errorf("on %s: the keys went to %s, block %v", on, h.m.focused, h.m.shell.focus)
		}
		if got.Undo != "take-out-pane b" {
			t.Errorf("undo %q", got.Undo)
		}
		if on == "c" && !strings.Contains(got.Said, "isn't on screen") {
			t.Errorf("the user is on c, and it says %q", got.Said)
		}
		if !strings.HasPrefix(h.m.notice, "Builder: ") {
			t.Errorf("the bar says %q, not who did it", h.m.notice)
		}
		h.done(protocol.Act{Name: "take-out-pane", Tab: "b"})
		if len(h.m.splits) != 0 {
			t.Errorf("on %s: splits %+v after taking b out", on, h.m.splits)
		}
	}
}

func TestATabTakenFromAnotherSplitSaysWhereItWas(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs)
	h.done(protocol.Act{Name: "split-pane", Tab: "b", Beside: "a"})
	if got := h.done(protocol.Act{Name: "split-pane", Tab: "b", Beside: "c"}); got.Undo != "split-pane b --beside a" {
		t.Errorf("undo %q", got.Undo)
	}
}

func TestASplitThatCantBeMadeSaysWhy(t *testing.T) {
	h := start(t, testSettings(t), 60, 20, threeTabs)
	if got := h.acts(protocol.Act{Name: "split-pane", Tab: "b", Beside: "a"}); got.Why != noPaneRoom {
		t.Errorf("in a small window: %+v", got)
	}
	if got := h.acts(protocol.Act{Name: "take-out-pane", Tab: "b"}); got.Why == "" {
		t.Errorf("a tab in no split: %+v", got)
	}
	if got := h.acts(protocol.Act{Name: "swap-panes", Tab: "b", Beside: "a"}); got.Why == "" {
		t.Errorf("swapping with no split: %+v", got)
	}
}

func TestAnAgentSwapsPanes(t *testing.T) {
	h := splitWindow(t)
	was := h.m.splits[0].Tabs()
	h.done(protocol.Act{Name: "swap-panes", Tab: "a", Beside: "b"})
	if now := h.m.splits[0].Tabs(); now[0] != was[1] || now[1] != was[0] {
		t.Errorf("%v became %v", was, now)
	}
	if h.m.focused != "a" {
		t.Errorf("the keys went to %s", h.m.focused)
	}
}

func foldWindow(t *testing.T) *harness {
	h := start(t, testSettings(t), 200, 50, nil)
	h.tabs(s01Projects(), s01Tabs(), "l1")
	return h
}

// "Fold inout", twice, leaves it folded: the key would unfold it.
func TestAnAgentFoldsARepoByItsHeading(t *testing.T) {
	h := foldWindow(t)
	for range 2 {
		if got := h.done(protocol.Act{Name: "fold", Heading: "InOut"}); got.Undo != "unfold inout" && got.Undo != "" {
			t.Errorf("undo %q", got.Undo)
		}
		if !h.m.col1Folded["repo:/src/inout"] {
			t.Fatal("inout isn't folded")
		}
	}
	h.done(protocol.Act{Name: "unfold", Heading: "inout"})
	if h.m.col1Folded["repo:/src/inout"] {
		t.Fatal("inout is still folded")
	}
	got := h.acts(protocol.Act{Name: "fold", Heading: "nothing like it"})
	if !strings.Contains(got.Why, "inout") {
		t.Errorf("a heading that isn't there: %q, want the ones that are", got.Why)
	}
}

func TestAnAgentFoldsAHeadingInColumnTwo(t *testing.T) {
	h := stepWindow(t, "a1")
	key := foldKey(h.m, "sessions")
	h.done(protocol.Act{Name: "fold", Heading: "sessions"})
	if !h.m.shell.list.folded[key] {
		t.Error("SESSIONS isn't folded")
	}
	h.done(protocol.Act{Name: "unfold", Heading: "SESSIONS"})
	if h.m.shell.list.folded[key] {
		t.Error("SESSIONS is still folded")
	}
}

// A name being typed in a row isn't lost to a fold.
func TestAFoldWaitsForANameBeingTyped(t *testing.T) {
	h := foldWindow(t)
	h.m.Focus(BlockProjects)
	h.press("n", "x")
	if !h.m.typing() {
		t.Fatal("no name is being typed")
	}
	if got := h.acts(protocol.Act{Name: "fold", Heading: "inout"}); !got.Busy || h.m.col1Folded["repo:/src/inout"] {
		t.Errorf("%+v", got)
	}
	if !h.m.typing() {
		t.Error("the name is gone")
	}
}

// "Go back to the session I was in", but not with the user in the middle of a line.
func TestGoingBackWaitsForTheUserToStopTyping(t *testing.T) {
	h := stepWindow(t, "a1")
	now := time.Now()
	h.m.now = func() time.Time { return now }
	h.m.SelectTab("a2")
	h.answerAll()
	h.press("l", "s")
	if got := h.acts(protocol.Act{Name: "previous-session"}); !got.Busy {
		t.Errorf("while typing: %+v", got)
	}
	if h.m.focused != "a2" {
		t.Fatalf("the window went to %s under the keys", h.m.focused)
	}
	now = now.Add(typingFor + time.Second)
	h.done(protocol.Act{Name: "previous-session"})
	if h.m.focused != "a1" {
		t.Errorf("on %s, want a1", h.m.focused)
	}
}

// A line half typed is left alone while its program has the keys. In a list
// they aren't typing it, so there the window goes.
func TestGoingWaitsForAHalfTypedLine(t *testing.T) {
	for _, on := range []BlockID{BlockTerminal, BlockList} {
		h := stepWindow(t, "a1")
		h.m.Focus(on)
		got := h.acts(protocol.Act{Name: acts.GoToProject, Project: "pb", Unsent: true})
		if waits := on == BlockTerminal; got.Busy != waits || got.Unsent != waits || (h.m.focused == "a1") != waits {
			t.Errorf("with the keys in %v: %+v, on %s", on, got, h.m.focused)
		}
	}
}

// Asked whether it may be taken somewhere, the window only answers.
func TestMayGoOnlyAnswers(t *testing.T) {
	h := stepWindow(t, "a1")
	was := h.m.notice
	if got := h.done(protocol.Act{Name: protocol.ActMayGo}); got.Undo != "" || h.m.focused != "a1" || h.m.notice != was {
		t.Errorf("%+v, on %s, the bar says %q", got, h.m.focused, h.m.notice)
	}
	h.press("l", "s")
	if got := h.acts(protocol.Act{Name: protocol.ActMayGo}); !got.Busy {
		t.Errorf("while typing: %+v", got)
	}
}

// Something may be half written in a plugin's strip or float, so an agent
// elsewhere waits for it. One asked in there is let through.
func TestGoingWaitsForAPluginsStripAndFloat(t *testing.T) {
	strip := dockWindow(t)
	strip.press("ctrl+shift+j")
	float := spaceWindow(t, "a1")
	f := openOverlay(t, float)
	float.m.lastTyped = lastTyped{}
	for in, h := range map[string]*harness{"dt": strip, f.tab: float} {
		if got := h.acts(protocol.Act{Name: protocol.ActMayGo, From: "elsewhere"}); !got.Busy {
			t.Errorf("in %s, from elsewhere: %+v", in, got)
		}
		if got := h.acts(protocol.Act{Name: protocol.ActMayGo, From: in}); got.Busy || got.Said == "" {
			t.Errorf("in %s, from there: %+v", in, got)
		}
	}
}

func TestNowhereToGoBackToIsSaid(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs[:1])
	if got := h.acts(protocol.Act{Name: "previous-session"}); got.Why != "No previous session" {
		t.Errorf("%+v", got)
	}
}

// Asked for twice, the board stays: the key would go back.
func TestAnAgentOpensTheBoardAndItStays(t *testing.T) {
	h := stepWindow(t, "a1")
	for range 2 {
		h.m.lastTyped = lastTyped{}
		h.server(protocol.Message{Type: protocol.TypeAct, ID: "b", Act: &protocol.Act{Name: "board", Project: "pa"}})
		h.answerAll()
		if tb, _ := h.m.tabInfo(h.m.focused); tb.Kind != protocol.TypeBoard || tb.ProjectID != "pa" {
			t.Fatalf("on %+v", tb)
		}
	}
}

func TestAnAgentOpensAPageAndItStays(t *testing.T) {
	h := stepWindow(t, "a1")
	for range 2 {
		h.done(protocol.Act{Name: "overview"})
		if at, up := h.m.pageShowing(); !up || at != lrOverview {
			t.Fatal("the overview isn't up")
		}
	}
}

// Zoomed from a list, the next key would be typed into a session.
func TestZoomLeavesTheKeysInAList(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.Focus(BlockList)
	if got := h.acts(protocol.Act{Name: "zoom"}); got.Why == "" || h.m.zoomed {
		t.Errorf("%+v, zoomed %v", got, h.m.zoomed)
	}
	h.m.Focus(BlockTerminal)
	h.done(protocol.Act{Name: "zoom"})
	if !h.m.zoomed {
		t.Error("it isn't zoomed")
	}
}

// Every action the window is sent has code here.
func TestTheWindowKnowsEveryAction(t *testing.T) {
	h := stepWindow(t, "a1")
	if got := h.acts(protocol.Act{Name: "quit-all"}); !strings.Contains(got.Why, "doesn't know") {
		t.Errorf("quit-all: %+v", got)
	}
	for _, a := range acts.All() {
		if a.Server {
			continue
		}
		h := stepWindow(t, "a1")
		if got := h.acts(protocol.Act{Name: a.Name, Tab: "a1", Beside: "a2", Project: "pa", Heading: "x"}); got.Busy || strings.Contains(got.Why, "doesn't know") {
			t.Errorf("%s: %+v", a.Name, got)
		}
	}
}

// With "Close?" up, the user's y would be typed into wherever they were taken.
func TestGoingWaitsForTheCloseQuestion(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.shell.session.asking = true
	if got := h.acts(protocol.Act{Name: "board", Project: "pa"}); !got.Busy {
		t.Errorf("%+v", got)
	}
}

// What can't be opened leaves the page the user is reading.
func TestAPlaceThatIsntThereLeavesThePageUp(t *testing.T) {
	h := stepWindow(t, "a1")
	h.done(protocol.Act{Name: "overview"})
	for _, name := range []string{"board", "forum"} {
		if got := h.acts(protocol.Act{Name: name}); !strings.Contains(got.Why, "top level has no "+name) {
			t.Errorf("%s: %+v", name, got)
		}
		if at, up := h.m.pageShowing(); !up || at != lrOverview {
			t.Fatalf("%s closed the overview", name)
		}
	}
}

// What opens over the tab goes with esc, as going to that tab leaves it up.
// Asked for again it stays, though it has the keys.
func TestWhatOpensOverTheTabSaysEscGoesBack(t *testing.T) {
	for _, name := range []string{"settings", "help", "notifications"} {
		h := stepWindow(t, "a1")
		if got := h.done(protocol.Act{Name: name}); got.Undo != protocol.ActUndoEsc {
			t.Errorf("%s: %+v", name, got)
		}
		up := h.m.placeNow()
		if got := h.done(protocol.Act{Name: name}); got.Said != actThere || got.Undo != "" || h.m.placeNow() != up {
			t.Errorf("%s again: %+v", name, got)
		}
	}
}

func TestNothingWaitingIsSaid(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs[:1])
	if got := h.acts(protocol.Act{Name: "go-to-needs-you"}); got.Why == "" {
		t.Errorf("%+v", got)
	}
}

// Only the lists' own counts come off a heading: a repo may end in a number.
func TestHeadingWords(t *testing.T) {
	for label, want := range map[string]string{"SESSIONS 4": "SESSIONS", "Archived (2)": "Archived", "release 2": "release 2", "No repo": "No repo"} {
		if got := headingWords(label); got != want {
			t.Errorf("%q: %q, want %q", label, got, want)
		}
	}
}

// Whose settings are up counts: a project's aren't the main ones.
func TestAnAgentOpensAProjectsSettings(t *testing.T) {
	h := stepWindow(t, "a1")
	if got := h.acts(protocol.Act{Name: "project-settings"}); !strings.Contains(got.Why, "top level") || h.m.placeShowing() {
		t.Errorf("the top level's: %+v", got)
	}
	if got := h.done(protocol.Act{Name: "project-settings", Project: "pa"}); got.Undo != protocol.ActUndoEsc || h.m.settingsPage.group != groupProject || h.m.settingsPage.here != "pa" {
		t.Fatalf("%+v", got)
	}
	if got := h.done(protocol.Act{Name: "project-settings", Project: "pa"}); got.Said != actThere {
		t.Errorf("again: %+v", got)
	}
	if got := h.acts(protocol.Act{Name: "settings"}); !got.Busy {
		t.Errorf("the main ones, with pa's up: %+v", got)
	}
}

// The settings and the notifications are tabs of one float, so going from one
// to the other is going somewhere.
func TestAnAgentGoesFromTheNotificationsToTheSettings(t *testing.T) {
	h := stepWindow(t, "a1")
	h.done(protocol.Act{Name: "notifications"})
	from := h.m.placeNow()
	if cmd, why := h.m.actGo(protocol.Act{Name: "settings"}); why != "" || !h.m.placeShowing() {
		t.Fatalf("%v %q", cmd, why)
	}
	if h.m.placeNow() == from {
		t.Error("it's the same place")
	}
}

// paneOf is tab's pane as its split has it, on screen or not.
func (h *harness) paneOf(tab string) layout.Pane {
	h.t.Helper()
	panes, _ := h.m.splits[h.m.splitWith(tab)].Rects(h.m.splitArea())
	for _, p := range panes {
		if p.Tab == tab {
			return p
		}
	}
	h.t.Fatalf("%s has no pane", tab)
	return layout.Pane{}
}

// "Make the tests wider": whichever side of the split it's on, and the undo
// puts it back.
func TestAnAgentSizesAPane(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs)
	h.m.SelectTab("a")
	h.done(protocol.Act{Name: "split-pane", Tab: "b", Beside: "a"})
	for _, tab := range []string{"a", "b"} {
		was := h.paneOf(tab).W
		got := h.done(protocol.Act{Name: "resize-pane", Tab: tab, Side: "wider"})
		if is := h.paneOf(tab).W; is <= was || got.Undo != "resize-pane "+tab+" --side narrower" {
			t.Errorf("%s was %d wide and is %d, undo %q", tab, was, is, got.Undo)
		}
		h.done(protocol.Act{Name: "resize-pane", Tab: tab, Side: "narrower"})
		if is := h.paneOf(tab).W; is != was {
			t.Errorf("%s was %d wide, and after the undo %d", tab, was, is)
		}
	}
	if h.m.focused != "a" || h.m.shell.focus != BlockTerminal {
		t.Errorf("the keys went to %s", h.m.focused)
	}
	for why, a := range map[string]protocol.Act{
		"no pane is beside": {Tab: "a", Side: "taller"},
		"isn't in a split":  {Tab: "c", Side: "wider"},
		"give side as":      {Tab: "a", Side: "left"},
	} {
		a.Name = "resize-pane"
		if got := h.acts(a); !strings.Contains(got.Why, why) {
			t.Errorf("%+v, want %q", got, why)
		}
	}
	for range 20 {
		h.acts(protocol.Act{Name: "resize-pane", Tab: "a", Side: "wider"})
	}
	if got := h.acts(protocol.Act{Name: "resize-pane", Tab: "a", Side: "wider"}); !strings.Contains(got.Why, "can't be any wider") {
		t.Errorf("%+v", got)
	}
	h.done(protocol.Act{Name: "even-panes", Tab: "a"})
	if a, b := h.paneOf("a").W, h.paneOf("b").W; a-b > 1 || b-a > 1 {
		t.Errorf("even is %d and %d", a, b)
	}
}

func TestAnAgentFillsThePanelWithAPane(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs)
	h.m.SelectTab("a")
	h.done(protocol.Act{Name: "split-pane", Tab: "b", Beside: "a"})
	if got := h.acts(protocol.Act{Name: "fill-panel", Tab: "b"}); !strings.Contains(got.Why, "another pane") || h.m.filled["b"] {
		t.Errorf("it would hide the pane the user is in: %+v", got)
	}
	got := h.done(protocol.Act{Name: "fill-panel", Tab: "a"})
	if _, shown := h.m.shownSplit(); shown || got.Undo != "show-panes a" {
		t.Errorf("the split is still up, %+v", got)
	}
	if got := h.acts(protocol.Act{Name: "resize-pane", Tab: "a", Side: "wider"}); !strings.Contains(got.Why, "show-panes") {
		t.Errorf("resized out of sight: %+v", got)
	}
	h.done(protocol.Act{Name: "show-panes", Tab: "b"})
	if _, shown := h.m.shownSplit(); !shown {
		t.Error("the undo didn't show the panes again")
	}
}

func TestAnAgentOpensAndClosesFloats(t *testing.T) {
	h := stepWindow(t, "a1")
	if got := h.acts(protocol.Act{Name: "close-float"}); !strings.Contains(got.Why, "neither") {
		t.Errorf("%+v", got)
	}
	for range 2 { // open already is left open
		h.done(protocol.Act{Name: "float", Project: "pa"})
		h.answerAll()
		if f := h.m.openScope(); f == nil || f.scope != ProjectFloat || f.project != "pa" {
			t.Fatalf("float %+v", f)
		}
	}
	got := h.done(protocol.Act{Name: "float", Project: "pb"})
	h.answerAll()
	if f := h.m.openScope(); f == nil || f.project != "pb" || got.Undo != "float pa" {
		t.Errorf("another project's: %+v, float %+v", got, f)
	}
	h.done(protocol.Act{Name: "float", Project: "pa"})
	h.answerAll()
	if got := h.done(protocol.Act{Name: "close-float"}); h.m.openScope() != nil || got.Undo != "float pa" {
		t.Errorf("%+v", got)
	}
	if got := h.done(protocol.Act{Name: "global-float"}); got.Undo != "close-float" {
		t.Errorf("%+v", got)
	}
	h.answerAll()
	if got := h.done(protocol.Act{Name: "close-float"}); got.Undo != "global-float" {
		t.Errorf("%+v", got)
	}
	if got := h.acts(protocol.Act{Name: "float"}); !strings.Contains(got.Why, "global-float") {
		t.Errorf("%+v", got)
	}
}

// A pane between two others takes from the far one once the near one has no
// more to give, and a step cut short says its undo isn't exact.
func TestAnAgentSizesAPaneBetweenTwo(t *testing.T) {
	h := start(t, testSettings(t), 300, 50, threeTabs)
	h.m.SelectTab("a")
	h.done(protocol.Act{Name: "split-pane", Tab: "b", Beside: "a"})
	h.done(protocol.Act{Name: "split-pane", Tab: "c", Beside: "b"})
	h.acts(protocol.Act{Name: "even-panes", Tab: "a"})
	short := false
	for range 20 {
		a, b := h.paneOf("a").W, h.paneOf("b").W
		got := h.acts(protocol.Act{Name: "resize-pane", Tab: "b", Side: "wider"})
		if got.Why != "" {
			break
		}
		if h.paneOf("b").W <= b {
			t.Fatalf("it says %q, and b went from %d to %d", got.Said, b, h.paneOf("b").W)
		}
		if h.paneOf("a").W < a && !strings.Contains(got.Said, "little different") {
			t.Errorf("a gave the room, and the undo takes it from c: %q", got.Said)
		}
		short = short || strings.Contains(got.Said, "little different")
	}
	panes, _ := h.m.splits[0].Rects(h.m.splitArea())
	least, _ := layout.OnePane("a").Least()
	if !short || panes[0].W != least || panes[2].W != least {
		t.Errorf("b can be no wider, with %+v", panes)
	}
	h.m.notice = ""
	if got := h.done(protocol.Act{Name: "even-panes", Tab: "a"}); !strings.Contains(got.Said, "aren't kept") || !strings.HasPrefix(h.m.notice, "Builder: ") {
		t.Errorf("%+v, and the bar says %q", got, h.m.notice)
	}
	if got := h.done(protocol.Act{Name: "even-panes", Tab: "a"}); !strings.Contains(got.Said, "already") {
		t.Errorf("%+v", got)
	}
}

// A new size would take someone reading back to the end.
func TestSizingWaitsWhileTheUserReadsBack(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs)
	h.m.SelectTab("a")
	h.done(protocol.Act{Name: "split-pane", Tab: "b", Beside: "a"})
	h.done(protocol.Act{Name: "resize-pane", Tab: "a", Side: "wider"})
	h.m.scroll.on, h.m.scroll.tab = true, "a"
	for _, a := range []protocol.Act{{Name: "resize-pane", Tab: "b", Side: "wider"}, {Name: "even-panes", Tab: "b"}, {Name: "fill-panel", Tab: "a"}} {
		if got := h.acts(a); !got.Busy || !h.m.scroll.on {
			t.Errorf("%s: %+v", a.Name, got)
		}
	}
}

func TestFillingTwiceLeavesItFilled(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs)
	h.m.SelectTab("a")
	h.done(protocol.Act{Name: "split-pane", Tab: "b", Beside: "a"})
	for range 2 {
		h.done(protocol.Act{Name: "fill-panel", Tab: "a"})
		if !h.m.filled["a"] {
			t.Fatal("asking again showed the others")
		}
	}
	h.done(protocol.Act{Name: "show-panes", Tab: "a"})
	h.m.SelectTab("c")
	h.done(protocol.Act{Name: "fill-panel", Tab: "a"})
	h.done(protocol.Act{Name: "fill-panel", Tab: "b"})
	if h.m.filled["a"] || !h.m.filled["b"] {
		t.Errorf("filled: %v", h.m.filled)
	}
}
