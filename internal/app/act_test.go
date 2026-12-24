package app

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/acts"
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
			t.Errorf("Ash is on c, and it says %q", got.Said)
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
	key := foldKey(h.m, "project")
	h.done(protocol.Act{Name: "fold", Heading: "project"})
	if !h.m.shell.list.folded[key] {
		t.Error("PROJECT isn't folded")
	}
	h.done(protocol.Act{Name: "unfold", Heading: "PROJECT"})
	if h.m.shell.list.folded[key] {
		t.Error("PROJECT is still folded")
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

// "Go back to the session I was in", but not with Ash in the middle of a line.
func TestGoingBackWaitsForAshToStopTyping(t *testing.T) {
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

// With "Close?" up, Ash's y would be typed into wherever they were taken.
func TestGoingWaitsForTheCloseQuestion(t *testing.T) {
	h := stepWindow(t, "a1")
	h.m.shell.session.asking = true
	if got := h.acts(protocol.Act{Name: "board", Project: "pa"}); !got.Busy {
		t.Errorf("%+v", got)
	}
}

// What can't be opened leaves the page Ash is reading.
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
