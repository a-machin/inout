package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

var paneKeys = []string{"ctrl+alt+h", "ctrl+alt+j", "ctrl+alt+k", "ctrl+alt+l", "ctrl+alt+f"}

// splitPrefixKeys is every key of the prefix menu's Split group.
func splitPrefixKeys(t *testing.T, h *harness) []string {
	t.Helper()
	for _, g := range h.m.keymap.Menu() {
		if g.Title == keys.GroupSplit {
			var out []string
			for _, it := range g.Items {
				out = append(out, it.Keys...)
			}
			return out
		}
	}
	t.Fatal("no Split group")
	return nil
}

// apart is h in a terminal that has said it names every key it sends.
func apart(h *harness) *harness {
	h.t.Helper()
	h.update(tea.KeyboardEnhancementsMsg{Flags: 1})
	return h
}

// builderWindow is a window on builder b of project p, with its main agent m,
// its board and another session c open.
func builderWindow(t *testing.T, w, h int) *harness {
	t.Helper()
	list := []protocol.TabInfo{
		{ID: "m", Name: "main", Kind: "claude", Role: "planner", Key: "main", ProjectID: "p"},
		{ID: "b", Name: "builder", Kind: "claude", Role: "builder", Key: "1B1", ProjectID: "p"},
		{ID: "c", Name: "zsh", Kind: "shell", ProjectID: "p"},
		{ID: "board", Name: "Board", Kind: "board", ProjectID: "p"},
	}
	win := start(t, testSettings(t), w, h, list)
	win.server(protocol.Message{Type: protocol.TypeTabs, Project: "p", Tabs: list, Projects: []protocol.ProjectInfo{{ID: "p", Name: "Books", Main: "m"}}})
	win.m.focusAsInput("b")
	win.update(nil)
	win.srv.take()
	return win
}

func (h *harness) wantTabs(when string, want ...string) {
	h.t.Helper()
	var got []string
	if s, ok := h.m.shownSplit(); ok {
		got = s.Tabs()
	}
	if !slices.Equal(got, want) {
		h.t.Fatalf("%s: panes %v, want %v (notice %q)", when, got, want, h.m.notice)
	}
}

func (h *harness) wantSaid(when, want string) {
	h.t.Helper()
	if h.m.notice != want {
		h.t.Errorf("%s: notice %q, want %q", when, h.m.notice, want)
	}
}

// With no split the ctrl+alt keys are the program's, as they were.
func TestPaneKeysReachTheProgramWithNoSplit(t *testing.T) {
	h := apart(start(t, testSettings(t), 200, 50, threeTabs))
	for _, k := range paneKeys {
		h.srv.take()
		h.press(k)
		if got := h.srv.last(t, protocol.TypeKey); got.Tab != "a" && got.Tab != "" {
			t.Errorf("%s went to %+v", k, got)
		}
		h.wantSaid(k, "")
	}
	// A tab outside the split has them too.
	h = apart(splitWindow(t))
	h.m.focusAsInput("c")
	h.srv.take()
	h.press("ctrl+alt+h")
	h.srv.last(t, protocol.TypeKey)
}

func TestPaneKeysReachNoProgramInASplit(t *testing.T) {
	h := apart(splitWindow(t))
	h.press(paneKeys...)
	h.press(paneKeys...) // filled for the first four
	h.wantNoKeys()
	h.press("ctrl+b", "ctrl+alt+h")
	h.srv.last(t, protocol.TypeKey) // the prefix sends it through
}

// In a float over a split they're the float's program's.
func TestPaneKeysReachAFloatsProgram(t *testing.T) {
	h := apart(splitWindow(t))
	for _, k := range paneKeys {
		if !h.m.windowKey(k) {
			t.Fatalf("%s isn't the window's in a split", k)
		}
	}
	h.press("ctrl+shift+?")
	for _, k := range paneKeys {
		if h.m.windowKey(k) {
			t.Errorf("%s is the window's with a float up", k)
		}
	}
}

func TestResizeKeys(t *testing.T) {
	h := apart(splitWindow(t))
	h.press("ctrl+alt+l")
	h.wantWidths("l", 69, 62)
	h.press("ctrl+alt+h", "ctrl+alt+h")
	h.wantWidths("h twice", 61, 70)
	h.press("ctrl+alt+j")
	h.wantSaid("j side by side", noPaneAbove)
	for range 20 {
		h.press("ctrl+alt+l")
	}
	h.wantWidths("held", 89, 42)
	h.wantSaid("held", noFurther)
	h.wantNoKeys()
	h.press("x")
	if got := h.srv.last(t, protocol.TypeKey); got.Tab != "a" && got.Tab != "" {
		t.Errorf("typing straight after goes to %+v", got)
	}
}

// The bytes a terminal sends, read as the window reads them. One that hasn't
// said it names each key may send ctrl+alt+backspace as ctrl+alt+h, so the resize
// keys are the program's there. One that has sends each of them as itself.
func TestResizeKeysByTheirBytes(t *testing.T) {
	press := func(h *harness, raw string) string {
		t.Helper()
		var dec uv.EventDecoder
		n, ev := dec.Decode([]byte(raw))
		k, ok := ev.(uv.KeyPressEvent)
		if n != len(raw) || !ok {
			t.Fatalf("%q is %v", raw, ev)
		}
		h.update(tea.KeyPressMsg(k))
		return k.String()
	}
	old := splitWindow(t)
	for _, raw := range []string{"\x1b\x08", "\x1b\n", "\x1b\x0b", "\x1b\x0c", "\x1b\x7f", "\x1b\r"} {
		old.srv.take()
		name := press(old, raw)
		if got := old.srv.last(t, protocol.TypeKey); got.Tab != "a" && got.Tab != "" {
			t.Errorf("%s went to %+v", name, got)
		}
		old.wantWidths(name, 65, 66)
	}
	old.srv.take()
	press(old, "\x1b\x06") // ctrl+alt+f, which nothing else is sent as
	old.wantAlone("filled", "a")
	old.wantNoKeys()

	named := apart(splitWindow(t))
	press(named, "\x1b[108;7u")
	named.wantWidths("ctrl+alt+l", 69, 62)
	named.wantNoKeys()
	for _, raw := range []string{"\x1b[127;3u", "\x1b\x7f", "\x1b[13;3u", "\x1b[13;2u", "\x1b[127;7u"} {
		named.srv.take()
		name := press(named, raw)
		named.srv.last(t, protocol.TypeKey)
		named.wantWidths(name, 69, 62)
	}
}

func TestResizeKeysMoveRows(t *testing.T) {
	h := apart(splitWindow(t))
	h.m.AddPane("c", "b", layout.SideDown)
	h.press("ctrl+shift+l", "ctrl+alt+j")
	if p := h.m.panes(); p[1].H != 26 || p[2].H != 23 {
		t.Fatalf("panes %v", p)
	}
	h.press("ctrl+alt+k")
	if p := h.m.panes(); p[1].H != 24 {
		t.Fatalf("panes %v", p)
	}
}

// The keys do what they do outside it while the user arranges too.
func TestPaneKeysWhileArranging(t *testing.T) {
	h := apart(arranging(t))
	h.press("ctrl+alt+l")
	h.wantWidths("arranging", 69, 62)
	h.press("ctrl+alt+f")
	h.wantAlone("filled", "a")
	if h.m.mode != modeArrange {
		t.Errorf("mode %d", h.m.mode)
	}
	h.wantNoKeys()
}

func TestFillAndBack(t *testing.T) {
	for _, press := range [][]string{{"ctrl+alt+f"}, {"ctrl+b", "F"}} {
		h := apart(splitWindow(t))
		h.press(press...)
		h.wantAlone("filled", "a")
		for _, k := range [][]string{{"ctrl+alt+l"}, {"ctrl+b", "="}, {"ctrl+b", "}"}} {
			h.press(k...)
			h.wantSaid(k[len(k)-1], paneFills)
		}
		h.press(press...)
		h.wantTabs("and back", "a", "b")
		h.wantWidths("nothing moved meanwhile", 65, 66)
		h.wantNoKeys()
	}
}

func TestEvenPanes(t *testing.T) {
	h := apart(splitWindow(t))
	h.m.AddPane("c", "b", layout.SideDown)
	h.press("ctrl+alt+l", "ctrl+alt+l", "ctrl+shift+l", "ctrl+alt+j")
	h.press("ctrl+b", "=")
	p := h.m.panes()
	if len(p) != 3 || p[0].W != 65 || p[1].W != 66 || max(p[1].H-p[2].H, p[2].H-p[1].H) > 1 {
		t.Fatalf("panes %v", p)
	}
	h.wantNoKeys()
}

func TestSwapKeys(t *testing.T) {
	h := splitWindow(t)
	h.m.AddPane("c", "b", layout.SideDown)
	for _, c := range []struct {
		key  string
		want []string
	}{{"}", []string{"b", "a", "c"}}, {"}", []string{"b", "c", "a"}}, {"}", []string{"a", "c", "b"}}, {"{", []string{"b", "c", "a"}}, {"{", []string{"b", "a", "c"}}} {
		h.press("ctrl+b", c.key)
		h.wantTabs(c.key, c.want...)
		if h.m.focused != "a" {
			t.Fatalf("on %s", h.m.focused)
		}
	}
	h.wantNoKeys()
}

func TestTakeOutKey(t *testing.T) {
	h := splitWindow(t)
	h.press("ctrl+b", "!")
	h.wantAlone("a out", "b")
	if len(h.m.splits) != 0 || !h.m.isTab("a") {
		t.Errorf("splits %v", h.m.splits)
	}
	h.srv.none(t, protocol.TypeClose)
	h.wantNoKeys()
}

// Without a split, or with nothing open, the keys that need one say so.
func TestSplitKeysWithNoSplit(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs)
	for _, k := range []string{"F", "!", "=", ";", "{", "}"} {
		h.press("ctrl+b", k)
		h.wantSaid(k, notSplit+" · ^b s splits it")
	}
	h.wantAlone("still", "a")
	h.wantNoKeys()
}

func TestSplitKeysInAWindowTooNarrow(t *testing.T) {
	h := apart(splitWindow(t))
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	for _, k := range [][]string{{"ctrl+alt+l"}, {"ctrl+alt+f"}, {"ctrl+b", "="}, {"ctrl+b", "{"}} {
		h.press(k...)
		h.wantSaid(k[len(k)-1], noSplitRoom)
	}
	h.press("ctrl+b", ";")
	h.wantAlone("the other pane", "b")
	h.press("ctrl+b", "!")
	h.wantAlone("out", "a")
	h.wantNoKeys()
}

func TestSplitWithTheLastSession(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs)
	h.press("ctrl+b", "-")
	h.wantSaid("nowhere been", noLastToAdd)
	h.m.goToTab("b")
	h.update(nil)
	h.m.goToTab("a")
	h.update(nil)
	h.press("ctrl+b", "-")
	h.wantTabs("b was last", "a", "b")
	if h.m.focused != "a" {
		t.Errorf("on %s", h.m.focused)
	}
	h.press("ctrl+b", "-")
	h.wantSaid("both are panes", noLastToAdd)
	h.wantNoKeys()
}

func TestSplitWithTheLastSessionFromAnotherSplit(t *testing.T) {
	h := splitWindow(t) // a and b
	h.m.goToTab("b")
	h.update(nil)
	h.m.goToTab("c")
	h.update(nil)
	h.press("ctrl+b", "-")
	h.wantTabs("b moved", "c", "b")
	if len(h.m.splits) != 1 || !strings.HasSuffix(h.m.notice, " moved here from another split") {
		t.Errorf("splits %v, notice %q", h.m.splits, h.m.notice)
	}
}

func TestAddingWithNoRoom(t *testing.T) {
	h := builderWindow(t, 80, 14)
	h.m.recent = []string{"b", "c"}
	for _, k := range []string{"-", "M", "%", `"`, "+"} {
		h.press("ctrl+b", k)
		h.wantSaid(k, noPaneRoom)
	}
	if len(h.m.splits) != 0 {
		t.Errorf("splits %v", h.m.splits)
	}
	h.srv.none(t, protocol.TypeNew)
	h.wantNoKeys()
}

func TestSplitWithTheMainAgent(t *testing.T) {
	h := builderWindow(t, 200, 50)
	h.press("ctrl+b", "M")
	h.wantTabs("M", "m", "b")
	if h.m.focused != "b" || h.m.splits[0].Stacked {
		t.Fatalf("on %s, %+v", h.m.focused, h.m.splits)
	}
	h.press("ctrl+b", "M")
	h.wantAlone("M again", "b")
	h.m.goToTab("m")
	h.press("ctrl+b", "M")
	h.wantSaid("in it", isMainAgent)

	h = start(t, testSettings(t), 200, 50, threeTabs)
	h.press("ctrl+b", "M")
	h.wantSaid("none open", noMainOpen)
	h.wantNoKeys()
}

func TestNewTabInAPane(t *testing.T) {
	for _, c := range []struct {
		key, kind string
		stacked   bool
	}{{"%", "shell", false}, {`"`, "shell", true}, {"+", "claude", false}} {
		h := builderWindow(t, 200, 50)
		h.press("ctrl+b", c.key)
		ask := h.srv.last(t, protocol.TypeNew)
		if ask.Kind != c.kind {
			t.Fatalf("%s asks for %+v", c.key, ask)
		}
		h.press("l", "s") // typed before it's there
		h.wantNoKeys()
		list := append(slices.Clone(h.m.allTabs), protocol.TabInfo{ID: "new", Name: "zsh", Kind: c.kind, ProjectID: "p"})
		h.server(protocol.Message{Type: protocol.TypeTabs, Project: "p", Tabs: list, Projects: h.m.projects})
		h.server(protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: "new"})
		h.wantTabs(c.key, "b", "new")
		if h.m.focused != "new" || h.m.splits[0].Stacked != c.stacked {
			t.Fatalf("%s: on %s, %+v", c.key, h.m.focused, h.m.splits)
		}
		var typed []string
		for _, msg := range h.srv.take() {
			if msg.Type == protocol.TypeKey {
				typed = append(typed, msg.Tab)
			}
		}
		if !slices.Equal(typed, []string{"new", "new"}) {
			t.Errorf("%s: what was typed went to %v", c.key, typed)
		}
	}
}

// The pane it was for may close, or its room go, before a new tab comes.
func TestNewTabWhosePaneHasGone(t *testing.T) {
	for name, c := range map[string]struct {
		gone func(h *harness)
		want string
	}{
		"closed": {func(h *harness) {
			h.server(protocol.Message{Type: protocol.TypeTabs, Project: "p", Tabs: slices.DeleteFunc(slices.Clone(h.m.allTabs), func(t protocol.TabInfo) bool { return t.ID == "b" }), Projects: h.m.projects})
		}, paneHadGone},
		"no room": {func(h *harness) { h.update(tea.WindowSizeMsg{Width: 80, Height: 14}) }, paneRoomGone},
	} {
		h := builderWindow(t, 200, 50)
		h.srv.silent = true // the answer is the test's to give
		h.press("ctrl+b", "%")
		ask := h.srv.last(t, protocol.TypeNew)
		h.server(protocol.Message{Type: protocol.TypeTabs, Project: "p", Tabs: append(slices.Clone(h.m.allTabs), protocol.TabInfo{ID: "new", Name: "zsh", Kind: "shell", ProjectID: "p"}), Projects: h.m.projects})
		c.gone(h)
		h.server(protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: "new"})
		if h.m.focused != "new" || len(h.m.splits) != 0 {
			t.Errorf("%s: on %s, %v", name, h.m.focused, h.m.splits)
		}
		h.wantSaid(name, c.want)
	}
}

func TestAnOrdinaryNewTabIsNoPane(t *testing.T) {
	h := builderWindow(t, 200, 50)
	h.press("ctrl+b", "t")
	ask := h.srv.last(t, protocol.TypeNew)
	h.server(protocol.Message{Type: protocol.TypeTabs, Project: "p", Tabs: append(slices.Clone(h.m.allTabs), protocol.TabInfo{ID: "new", Name: "zsh", Kind: "shell", ProjectID: "p"}), Projects: h.m.projects})
	h.server(protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: "new"})
	h.wantAlone("prefix t", "new")
}

func TestLastPane(t *testing.T) {
	h := builderWindow(t, 200, 50)
	h.m.AddPane("m", "b", layout.SideLeft)
	h.m.AddPane("board", "b", layout.SideDown)
	h.press("ctrl+b", ";")
	if h.m.focused == "b" {
		t.Fatal("straight after adding, it goes nowhere")
	}
	h.m.goToTab("board") // a board counts, though it's no session
	h.update(nil)
	h.m.goToTab("m")
	h.update(nil)
	h.m.goToTab("c") // outside the split
	h.update(nil)
	h.m.goToTab("m")
	h.update(nil)
	for _, want := range []string{"board", "m", "board"} {
		h.press("ctrl+b", ";")
		if h.m.focused != want {
			t.Fatalf("on %s, want %s (visited %v)", h.m.focused, want, h.m.visited)
		}
	}
	h.wantNoKeys()
}

func TestVisitedIsCappedAndForgetsClosedTabs(t *testing.T) {
	h := splitWindow(t)
	for range 3 * recentKept {
		h.press("ctrl+b", ";")
	}
	if len(h.m.visited) > 3 {
		t.Errorf("visited %v", h.m.visited)
	}
	h.m.visited = append(h.m.visited, "gone")
	h.press("ctrl+b", ";")
	if slices.Contains(h.m.visited, "gone") {
		t.Errorf("visited %v", h.m.visited)
	}
}

// Over a float none of them changes the split under it.
func TestSplitKeysInAFloatChangeNoSplit(t *testing.T) {
	h := splitWindow(t)
	was := h.m.splits[0]
	h.press("ctrl+shift+?")
	for _, a := range keys.All() {
		if slices.Contains([]keys.Action{keys.SplitPane, keys.ArrangePanes, keys.SplitLast, keys.SplitMain, keys.ShellRight, keys.ShellBelow, keys.ClaudeBeside}, a) || a.InSplitOnly() {
			h.m.do(a)
		}
	}
	if len(h.m.splits) != 1 || !slices.Equal(h.m.splits[0].Tabs(), was.Tabs()) || h.m.filled["a"] || h.m.focused != "a" {
		t.Errorf("splits %+v, on %s", h.m.splits, h.m.focused)
	}
	h.srv.none(t, protocol.TypeNew)
}

// Every key of the menu's Split group is given to no program.
func TestSplitMenuKeysReachNoProgram(t *testing.T) {
	for _, split := range []bool{true, false} {
		h := start(t, testSettings(t), 200, 50, threeTabs)
		for _, k := range splitPrefixKeys(t, h) {
			h = start(t, testSettings(t), 200, 50, threeTabs)
			if split {
				h = splitWindow(t)
			}
			h.press("ctrl+b", k)
			h.wantNoKeys()
		}
	}
}

// With one pane filling the panel the keys that move between panes still reach
// the others, which all show again. From the outermost they go to the columns.
func TestMovingFromAPaneThatFillsThePanel(t *testing.T) {
	h := splitWindow(t)
	h.press("ctrl+alt+f", "ctrl+shift+l")
	h.wantTabs("right from a", "a", "b")
	if h.m.focused != "b" {
		t.Fatalf("on %s", h.m.focused)
	}
	h.press("ctrl+alt+f")
	h.wantAlone("b filled", "b")
	h.press("ctrl+shift+h")
	h.wantTabs("left from b", "a", "b")
	h.press("ctrl+b", "Z", "z", "ctrl+shift+l", "esc")
	h.wantTabs("while arranging too", "a", "b")
	h.press("ctrl+shift+h")
	h.press("ctrl+alt+f", "ctrl+shift+h")
	if h.m.shell.focus != BlockList || h.m.focused != "a" || !h.m.filled["a"] {
		t.Errorf("left from the outermost: block %d, on %s", h.m.shell.focus, h.m.focused)
	}
	h.wantNoKeys()
}

// A server from before it said which tab is new: the one that fits in the list
// goes in the pane.
func TestNewTabInAPaneFromAnOlderServer(t *testing.T) {
	h := builderWindow(t, 200, 50)
	h.srv.old = true
	h.press("ctrl+b", "%")
	h.server(protocol.Message{Type: protocol.TypeTabs, Project: "p", Tabs: append(slices.Clone(h.m.allTabs), protocol.TabInfo{ID: "new", Name: "zsh", Kind: "shell", ProjectID: "p"}), Projects: h.m.projects})
	h.wantTabs("from the list", "b", "new")
	if h.m.focused != "new" {
		t.Errorf("on %s", h.m.focused)
	}
}

// While typing is stopped, what's typed is sent once the user pauses. A pane key
// isn't typing, so it's never among that.
func TestPaneKeysWhileTypingIsStopped(t *testing.T) {
	h := apart(splitWindow(t))
	step := h.clock()
	h.m.stopTyping("Copying stopped")
	h.m.stopped.tab = h.m.focused
	h.press("ctrl+alt+h", "x", "ctrl+alt+f")
	step(typingPause + time.Second)
	h.m.stopTicking = false
	h.update(stopOverMsg{})
	var sent []rune
	for _, msg := range h.srv.take() {
		if msg.Type == protocol.TypeKey {
			sent = append(sent, msg.Key.Code)
		}
	}
	if string(sent) != "x" {
		t.Errorf("sent %q, want only the x", string(sent))
	}
	h.wantWidths("held", 65, 66)
}

// A new tab asked for in a pane is in a split when it comes, so a pane key
// pressed before then isn't its program's.
func TestPaneKeysWhileAPanesTabIsComing(t *testing.T) {
	h := apart(builderWindow(t, 200, 50))
	h.srv.silent = true // the answer is the test's to give
	h.press("ctrl+b", "%")
	ask := h.srv.last(t, protocol.TypeNew)
	h.press("ctrl+alt+h", "l")
	h.server(protocol.Message{Type: protocol.TypeTabs, Project: "p", Tabs: append(slices.Clone(h.m.allTabs), protocol.TabInfo{ID: "new", Name: "zsh", Kind: "shell", ProjectID: "p"}), Projects: h.m.projects})
	h.server(protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: "new"})
	h.wantTabs("%", "b", "new")
	n := 0
	for _, msg := range h.srv.take() {
		if msg.Type == protocol.TypeKey {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the new shell got %d keys, want only the l", n)
	}
}

// Going to the last pane while arranging leaves you arranging, as the keys
// that move between panes do.
func TestLastPaneWhileArranging(t *testing.T) {
	h := arranging(t)
	from := h.m.focused
	h.m.splitKey(keys.LastPane)
	if h.m.focused == from || h.m.mode != modeArrange {
		t.Errorf("on %s from %s, mode %v", h.m.focused, from, h.m.mode)
	}
}

// Column 2 can list another project than the open session's. A new tab in a
// pane is still the open session's neighbour, in its project and folder.
func TestNewTabInAPaneIsInThatPanesProject(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.m.goToRepoAgent("in")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: repoProjects, Project: "in"})
	if h.m.focused != "inm" || h.m.viewed() != "pb" {
		t.Fatalf("on %q listing %q, want inm listing Beta", h.m.focused, h.m.viewed())
	}
	h.srv.silent = true
	h.press("ctrl+b", "%")
	if ask := h.srv.last(t, protocol.TypeNew); ask.Tab != "inm" || ask.Project != "" {
		t.Errorf("asks for %+v, want it opened from inm", ask)
	}
}

// With no split, the prefix then a pane key does nothing, as before there were
// any. In one it's how the key gets to the program.
func TestPrefixThenAPaneKey(t *testing.T) {
	h := apart(builderWindow(t, 200, 50))
	h.press("ctrl+b", "ctrl+alt+l")
	h.wantNoKeys()
	h.wantSaid("no split", "^b ^⌥l does nothing. ^⇧? shows every key")
	h = apart(splitWindow(t))
	h.press("ctrl+b", "ctrl+alt+l")
	h.srv.last(t, protocol.TypeKey)
	h.wantWidths("sent on", 65, 66)
}

// The decisions box has the pane keys while it has the rest, and a column takes
// them without changing the split.
func TestPaneKeysAwayFromThePanes(t *testing.T) {
	h, _ := stripSplit(t, layout.SideRight)
	apart(h)
	h.press("ctrl+shift+j")
	if !h.m.dockKeys() {
		t.Fatal("the decisions box hasn't the keys")
	}
	for _, k := range paneKeys {
		h.srv.take()
		h.press(k)
		if got := h.srv.last(t, protocol.TypeKey); got.Tab != h.m.dock.tab {
			t.Errorf("%s went to %+v", k, got)
		}
	}
	h = apart(splitWindow(t))
	h.m.Focus(BlockList)
	h.srv.take()
	h.press(paneKeys...)
	h.wantNoKeys()
	h.wantWidths("in column 2", 65, 66)
	if len(h.m.filled) != 0 {
		t.Errorf("filled %v", h.m.filled)
	}
}

// With no room on the side a key asks for first, it takes the next that has some.
func TestAddingOnAnotherSide(t *testing.T) {
	h := builderWindow(t, 80, 50)
	h.press("ctrl+b", "M")
	h.wantTabs("M", "m", "b")
	if !h.m.splits[0].Stacked {
		t.Errorf("M in a narrow window: %+v", h.m.splits)
	}
	h = builderWindow(t, 80, 50)
	h.srv.silent = true
	h.press("ctrl+b", "+")
	if at := h.m.newAsks[0].beside; at == nil || at.side != layout.SideDown {
		t.Errorf("+ in a narrow window is for %+v", at)
	}
	h.press("esc")
	h = builderWindow(t, 80, 50)
	h.press("ctrl+b", "%")
	h.wantSaid("%", noPaneRoom) // it says right, so it's right or not at all
	h.srv.none(t, protocol.TypeNew)
}

// Filling the panel before a new pane's tab comes doesn't hide what was asked for.
func TestNewTabWhosePaneWasFilled(t *testing.T) {
	h := apart(splitWindow(t))
	h.srv.silent = true
	h.press("ctrl+b", "%")
	ask := h.srv.last(t, protocol.TypeNew)
	h.m.fillPanel()
	h.server(protocol.Message{Type: protocol.TypeTabs, Project: "p", Tabs: append(slices.Clone(h.m.allTabs), protocol.TabInfo{ID: "new", Name: "zsh", Kind: "shell", ProjectID: "p"}), Projects: h.m.projects})
	h.server(protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: "new"})
	if len(h.m.panes()) != 3 || h.m.focused != "new" {
		t.Errorf("on %s, %d panes show", h.m.focused, len(h.m.panes()))
	}
}

// heldSent is the keys sent since the last take, as tab:key.
func heldSent(h *harness) []string {
	var out []string
	for _, msg := range h.srv.take() {
		if msg.Type == protocol.TypeKey {
			out = append(out, msg.Tab+":"+string(msg.Key.Code))
		}
	}
	return out
}

// What's held is judged by the tab it's sent to, not the one it was pressed in.
func TestHeldPaneKeysGoByWhereTheyreSent(t *testing.T) {
	// Pressed out of a split, for a tab in one.
	h := apart(splitWindow(t))
	h.m.focusAsInput("c")
	step := h.clock()
	h.m.stopTyping("It moved")
	h.m.stopped.tab = "a"
	h.press("ctrl+alt+h", "x")
	h.m.setFocus("a")
	step(typingPause + time.Second)
	h.srv.take()
	h.m.stopTicking = false
	h.update(stopOverMsg{})
	if got := heldSent(h); !slices.Equal(got, []string{"a:x"}) {
		t.Errorf("sent %q, want only the x", got)
	}

	// Pressed in a split, for a new tab that won't be.
	h = apart(splitWindow(t))
	h.srv.silent = true
	h.press("ctrl+b", "t")
	ask := h.srv.last(t, protocol.TypeNew)
	h.press("ctrl+alt+h", "l")
	h.wantWidths("while it's coming", 65, 66)
	h.server(protocol.Message{Type: protocol.TypeTabs, Project: "p", Tabs: append(slices.Clone(h.m.allTabs), protocol.TabInfo{ID: "new", Name: "zsh", Kind: "shell", ProjectID: "p"}), Projects: h.m.projects})
	h.server(protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: "new"})
	if got := heldSent(h); !slices.Equal(got, []string{"new:h", "new:l"}) {
		t.Errorf("the new tab got %q, want both", got)
	}
}

// A server that doesn't say which tab an ask made has the window work it out by
// project, which for a pane is its neighbour's.
func TestNewTabInAPaneElsewhereFromAnOlderServer(t *testing.T) {
	h := repoWindow(t, "b1", 200, 60)
	h.m.goToRepoAgent("in")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: repoTabs, Projects: repoProjects, Project: "in"})
	h.srv.silent = true
	h.press("ctrl+b", "%")
	if got := h.m.newAsks[0].project; got != "in" {
		t.Errorf("the ask is for project %q, want in", got)
	}
}

// A pane key set to a letter is still a letter in a box to type in.
func TestAPaneKeyOnALetterTypesInTheMovePicker(t *testing.T) {
	set := testSettings(t)
	set.Keys = map[string]string{string(keys.EvenPanes): "e"}
	h := start(t, set, 200, 50, threeTabs)
	h.press("ctrl+b", "m", "d", "e", "v")
	if v := h.plain(); !strings.Contains(v, "dev") {
		t.Errorf("the box reads:\n%s", v)
	}
}

// A tab may join a split while it's still coming back after a restart. A pane
// key held for it then isn't its program's any more.
func TestPaneKeysHeldForATabComingBack(t *testing.T) {
	h := apart(splitWindow(t))
	key := func(code rune, mod uv.KeyMod) *protocol.Key {
		k := protocol.KeyFrom(uv.Key{Code: code, Mod: mod})
		return &k
	}
	h.srv.take()
	h.m.backHeld = []protocol.Message{
		{Type: protocol.TypeKey, Tab: "a", Key: key('f', uv.ModCtrl|uv.ModAlt)},
		{Type: protocol.TypeKey, Tab: "a", Key: key('x', 0)},
		{Type: protocol.TypeKey, Tab: "c", Key: key('f', uv.ModCtrl|uv.ModAlt)},
	}
	h.m.sendBackHeld()
	if got := heldSent(h); !slices.Equal(got, []string{"a:x", "c:f"}) {
		t.Errorf("sent %q, want the x to a and ctrl+alt+f to c, which is in no split", got)
	}
}

// Twice, the prefix is always sent on, whatever else that key is.
func TestAPaneKeyAsThePrefix(t *testing.T) {
	set := testSettings(t)
	set.Prefix = "ctrl+alt+f"
	h := apart(start(t, set, 200, 50, threeTabs))
	h.press("ctrl+alt+f", "ctrl+alt+f")
	h.srv.last(t, protocol.TypeKey)
}
