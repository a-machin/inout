package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// floatOf is a float tab of owner.
func floatOf(id, owner string, order int) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: "sh", Kind: "shell", Cwd: "/home/me/one", FloatOf: owner, Order: order}
}

// withFloats is threeTabs with the floats given.
func withFloats(floats ...protocol.TabInfo) []protocol.TabInfo {
	return append(threeTabs[:3:3], floats...)
}

// openFloat presses ctrl+\ on tab a and has the server make its float fa.
func openFloat(t *testing.T, h *harness) {
	t.Helper()
	h.srv.take()
	h.press(`ctrl+\`)
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "a" {
		t.Fatalf(`ctrl+\ sent %+v, want new with floatOf a`, n)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3))})
}

func TestFloatOpensAndHides(t *testing.T) {
	h := start(t, testSettings(t), 120, 32, threeTabs)
	openFloat(t, h)
	// Tab area 118×29 inside its frame: the box is inset 9 columns each
	// side, 2 rows at the top and 2 at the bottom, so 100×25; inside its
	// border and its top and bottom rows, the float is 98×21.
	show := h.srv.last(t, protocol.TypeShow)
	want := []protocol.ShownTab{{Tab: "a", Cols: 118, Rows: 29}, {Tab: "fa", Cols: 98, Rows: 21}}
	if show.Focused != "fa" || len(show.Shown) != 2 || show.Shown[0] != want[0] || show.Shown[1] != want[1] {
		t.Fatalf("show %+v, want %+v focused on fa", show, want)
	}
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "fa" {
		t.Fatalf("a key went to %q, want the float", k.Tab)
	}

	h.press(`ctrl+\`)
	show = h.srv.last(t, protocol.TypeShow)
	if show.Focused != "a" || len(show.Shown) != 1 || show.Shown[0] != want[0] {
		t.Fatalf("after hiding: show %+v", show)
	}
	// Showing it again makes no second float.
	h.press(`ctrl+\`)
	sent := h.srv.take()
	for _, m := range sent {
		if m.Type == protocol.TypeNew {
			t.Fatalf("a second new: %+v", m)
		}
	}
	if s := sent[len(sent)-1]; s.Type != protocol.TypeShow || s.Focused != "fa" || len(s.Shown) != 2 {
		t.Fatalf("showing it again: %+v", sent)
	}
}

func TestFloatExitingHidesIt(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openFloat(t, h)
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs})
	show := h.srv.last(t, protocol.TypeShow)
	if show.Focused != "a" || len(show.Shown) != 1 {
		t.Fatalf("show %+v", show)
	}
	h.srv.none(t, protocol.TypeNew)
	// The next ctrl+\ makes a new one.
	h.press(`ctrl+\`)
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "a" {
		t.Fatalf("sent %+v", n)
	}
}

func TestTabBarListsOwnersAndMarksTheirFloats(t *testing.T) {
	offScreen(t, "the tab bar")
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(
		protocol.TabInfo{ID: "fb", Name: "floaty", Kind: "shell", FloatOf: "b", Order: 3})})
	bar := barColumns(h, 28)
	all := strings.Join(bar, "\n")
	if strings.Contains(all, "floaty") {
		t.Fatalf("the bar lists a float:\n%s", all)
	}
	for _, row := range bar {
		has := strings.Contains(row, "⌗")
		if strings.Contains(row, "claude") != has {
			t.Fatalf("only b's row should have ⌗:\n%s", all)
		}
	}
	if !strings.Contains(all, " 3  logs") {
		t.Fatalf("logs is still tab 3:\n%s", all)
	}
}

func TestPrefixThenFloatKeySendsItToTheTerminal(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+b", `ctrl+\`)
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a" || k.Key.Code != '\\' || tea.KeyMod(k.Key.Mod) != tea.ModCtrl {
		t.Fatalf("sent %+v", k)
	}
	openFloat(t, h)
	h.press("ctrl+b", `ctrl+\`)
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "fa" || k.Key.Code != '\\' {
		t.Fatalf("with the float showing, sent %+v", k)
	}
}

func TestFloatViewDrawsBothTerminals(t *testing.T) {
	h := start(t, testSettings(t), 120, 32, threeTabs)
	openFloat(t, h)
	h.server(screenOf("a", 29, map[int]string{0: "main-top", 28: "main-bottom"}))
	h.server(screenOf("fa", 21, map[int]string{0: "float-first"}))
	rows := strings.Split(h.plain(), "\n")
	// The tab starts a row down, inside its frame.
	if !strings.Contains(rows[1], "main-top") || !strings.Contains(rows[29], "main-bottom") {
		t.Fatalf("the main tab shows round the box:\n%s", strings.Join(rows, "\n"))
	}
	// The box starts 2 rows into the tab: its border, its row of floats, then the float.
	if !strings.Contains(rows[4], "⌗ 1 sh") || !strings.Contains(rows[5], "float-first") || !strings.Contains(rows[26], "hide") {
		t.Fatalf("the box:\n%s", strings.Join(rows, "\n"))
	}
	// The main tab keeps updating under it.
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 29, Lines: map[int]string{0: "main-new"}})
	if !strings.Contains(h.plain(), "main-new") {
		t.Fatal("the main tab didn't update")
	}
	// The cursor is in the float.
	if c := h.m.View().Cursor; c == nil || c.X != 1+9+1 || c.Y != 1+2+2 {
		t.Fatalf("cursor %+v, want the float's top left", c)
	}
	// The border is a's repo colour.
	if !strings.Contains(h.view()[3], "38;2;125;207;255") {
		t.Fatalf("border row %q", h.view()[3])
	}
}

func TestFloatFitsASmallWindow(t *testing.T) {
	h := start(t, testSettings(t), 40, 8, threeTabs)
	openFloat(t, h)
	show := h.srv.last(t, protocol.TypeShow)
	if len(show.Shown) != 2 || show.Shown[1].Cols < 1 || show.Shown[1].Rows < 1 {
		t.Fatalf("show %+v", show)
	}
	h.server(screenOf("fa", show.Shown[1].Rows, map[int]string{0: "small"}))
	rows := h.view()
	if len(rows) != 8 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, r := range rows {
		if w := ansi.StringWidth(r); w > 40 {
			t.Fatalf("row %d is %d wide: %q", i, w, ansi.Strip(r))
		}
	}
	p := h.plain()
	if !strings.Contains(p, "small") || !strings.Contains(p, "hide") || !strings.Contains(p, "⌗") {
		t.Fatalf("small window:\n%s", p)
	}
}

func TestCopyModeWorksOnTheFloat(t *testing.T) {
	h := start(t, testSettings(t), 120, 32, threeTabs)
	openFloat(t, h)
	h.server(screenOf("a", 29, map[int]string{0: "main-line"}))
	h.server(screenOf("fa", 21, map[int]string{0: "float-line"}))
	h.press("ctrl+x")
	if h.m.copy == nil || !strings.Contains(h.m.copy.snapshot[0], "float-line") || len(h.m.copy.snapshot) != 21 {
		t.Fatalf("copy mode didn't freeze the float: %+v", h.m.copy)
	}
	if h.m.scroll.tab != "fa" {
		t.Fatalf("scrolled back in %q", h.m.scroll.tab)
	}
}

func TestPasteGoesToTheFloat(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openFloat(t, h)
	h.update(tea.PasteMsg{Content: "hello"})
	if p := h.srv.last(t, protocol.TypePaste); p.Tab != "fa" {
		t.Fatalf("paste went to %q", p.Tab)
	}
}

func TestLineNumbersAndScrollingBackWorkOnTheFloat(t *testing.T) {
	h := start(t, withLineNumbers(t, "always"), 120, 32, threeTabs)
	openFloat(t, h)
	// Each terminal gives up the gutter's 6 columns (5 digits and a space).
	show := h.srv.last(t, protocol.TypeShow)
	if show.Shown[0].Cols != 118-6 || show.Shown[1].Cols != 98-6 {
		t.Fatalf("show %+v", show)
	}
	msg := screenOf("fa", 21, map[int]string{0: "float-line"})
	msg.History = 50
	h.server(msg)
	h.update(wheel(true, 60, 10))
	if !h.m.scroll.on || h.m.scroll.tab != "fa" {
		t.Fatalf("the wheel scrolled %q back (on %v)", h.m.scroll.tab, h.m.scroll.on)
	}
	if q := h.srv.last(t, protocol.TypeHistory); q.Tab != "fa" {
		t.Fatalf("history asked of %q", q.Tab)
	}
}

func TestKeysTypedWhileTheFloatStartsReachIt(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press(`ctrl+\`, "l", "s", "enter")
	h.update(tea.PasteMsg{Content: "pasted"})
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
			t.Fatalf("sent before the float came: %+v", m)
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3))})
	var got []string
	showFirst := false
	for _, m := range h.srv.take() {
		switch m.Type {
		case protocol.TypeShow:
			showFirst = len(got) == 0
		case protocol.TypeKey:
			if m.Tab != "fa" {
				t.Fatalf("key went to %q", m.Tab)
			}
			got = append(got, m.Key.Text+string(m.Key.Code))
		case protocol.TypePaste:
			if m.Tab != "fa" {
				t.Fatalf("paste went to %q", m.Tab)
			}
			got = append(got, "paste:"+m.Text)
		}
	}
	want := []string{"ll", "ss", string(tea.KeyEnter), "paste:pasted"}
	if !showFirst || strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("sent %q (show first %v), want %q", got, showFirst, want)
	}
}

func TestKeysHeldForAFloatAreDroppedWhenItHides(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press(`ctrl+\`, "l", `ctrl+\`)
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3))})
	h.srv.none(t, protocol.TypeKey)
}

func TestKeysHeldForAFloatAreCapped(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press(`ctrl+\`, "l")
	h.update(tea.PasteMsg{Content: strings.Repeat("x", 5000)})
	if !strings.Contains(h.plain(), "dropped") {
		t.Fatalf("no strip message:\n%s", h.plain())
	}
	h.press("s")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3))})
	var keys []string
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypePaste {
			t.Fatal("the paste past the limit was sent")
		}
		if m.Type == protocol.TypeKey {
			keys = append(keys, m.Key.Text)
		}
	}
	if strings.Join(keys, "") != "ls" {
		t.Fatalf("keys %q", keys)
	}
}

func TestClosingTheOwnerWithItsFloatShowingHidesIt(t *testing.T) {
	for _, floatFirst := range []bool{true, false} {
		h := start(t, testSettings(t), 120, 30, threeTabs)
		openFloat(t, h)
		withoutA := threeTabs[1:3:3]
		if floatFirst {
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs})
		} else {
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(withoutA, floatOf("fa", "a", 3))})
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withoutA})
		if h.m.floatShown || h.m.focused != "b" {
			t.Fatalf("float first %v: shown %v, focused %q", floatFirst, h.m.floatShown, h.m.focused)
		}
		h.srv.none(t, protocol.TypeNew)
	}
}

func TestNoFloatInATinyWindow(t *testing.T) {
	h := start(t, testSettings(t), 40, 5, threeTabs)
	h.srv.take()
	h.press(`ctrl+\`)
	h.srv.none(t, protocol.TypeNew)
	if h.m.floatShown || !strings.Contains(h.plain(), "too small") {
		t.Fatalf("shown %v:\n%s", h.m.floatShown, h.plain())
	}
	// Shrinking the window while it shows hides it.
	h = start(t, testSettings(t), 40, 8, threeTabs)
	openFloat(t, h)
	h.update(tea.WindowSizeMsg{Width: 40, Height: 5})
	if h.m.floatShown {
		t.Fatal("still shown in a tiny window")
	}
	for i, r := range h.view() {
		if i < 4 && strings.Contains(ansi.Strip(r), "hide") {
			t.Fatalf("box drawn:\n%s", h.plain())
		}
	}
}

func TestCloseTabWithTheFloatShowingClosesTheFloat(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openFloat(t, h)
	h.srv.take()
	h.press("ctrl+b", "x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "fa" {
		t.Fatalf("closed %q, want the float", c.Tab)
	}
	if h.m.floatShown || h.m.focused != "a" {
		t.Fatalf("shown %v, focused %q", h.m.floatShown, h.m.focused)
	}

	// Something running in it: asked first.
	busy := floatOf("fa", "a", 3)
	busy.Running = true
	h = start(t, testSettings(t), 120, 30, threeTabs)
	openFloat(t, h)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(busy)})
	h.srv.take()
	h.press("ctrl+b", "x")
	h.srv.none(t, protocol.TypeClose)
	if !strings.Contains(h.plain(), "Close ⌗ 1 sh?") {
		t.Fatalf("no question:\n%s", h.plain())
	}
	h.arm()
	h.press("y")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "fa" {
		t.Fatalf("closed %q", c.Tab)
	}
}

func TestTabBarCloseWithTheFloatShowingClosesTheTab(t *testing.T) {
	offScreen(t, "the tab bar")
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openFloat(t, h)
	h.srv.take()
	h.press("ctrl+shift+b", "x") // tab a is idle, so it closes without asking
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "a" {
		t.Fatalf("closed %q, want the tab", c.Tab)
	}
}

// lastOf is the last message of type typ in sent, which must hold one and
// no new message.
func lastOf(t *testing.T, sent []protocol.Message, typ string) protocol.Message {
	t.Helper()
	for _, m := range sent {
		if m.Type == protocol.TypeNew {
			t.Fatalf("a new message was sent: %+v", m)
		}
	}
	for i := len(sent) - 1; i >= 0; i-- {
		if sent[i].Type == typ {
			return sent[i]
		}
	}
	t.Fatalf("no %s message sent; sent %+v", typ, sent)
	return protocol.Message{}
}

// openSpace presses ctrl+\ on tab a and has the server bring back two
// floats of a, fa1 and fa2, as after a restart.
func openSpace(t *testing.T, h *harness) {
	t.Helper()
	h.srv.take()
	h.press(`ctrl+\`)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3), floatOf("fa2", "a", 4))})
	if f := h.m.shownFloat(); f != "fa1" {
		t.Fatalf("the space opened on %q, want fa1", f)
	}
}

func TestSpaceSwitchesOwnTabs(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openSpace(t, h)
	for _, step := range []struct{ key, want string }{
		{"ctrl+shift+n", "fa2"}, {"ctrl+shift+n", "fa1"}, {"ctrl+shift+p", "fa2"},
	} {
		h.press(step.key)
		if show := h.srv.last(t, protocol.TypeShow); show.Focused != step.want || show.Shown[0].Tab != "a" {
			t.Fatalf("%s: show %+v, want %s over a", step.key, show, step.want)
		}
		if h.m.focused != "a" {
			t.Fatalf("%s moved the main tab to %q", step.key, h.m.focused)
		}
	}
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "fa2" {
		t.Fatalf("a key went to %q, want fa2", k.Tab)
	}
}

func TestSpaceNewTerminal(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openSpace(t, h)
	h.srv.take()
	h.press("ctrl+t")
	sent := h.srv.take()
	var news []protocol.Message
	for _, m := range sent {
		if m.Type == protocol.TypeNew {
			news = append(news, m)
		}
	}
	if len(news) != 1 || news[0].FloatOf != "a" || !news[0].Another {
		t.Fatalf("ctrl+t sent %+v, want one new with floatOf a and another", news)
	}
	// Until it comes, the one showing stays.
	if f := h.m.shownFloat(); f != "fa1" {
		t.Fatalf("showing %q while the new one is made", f)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3), floatOf("fa2", "a", 4), floatOf("fa3", "a", 5))})
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "fa3" || h.m.focused != "a" {
		t.Fatalf("show %+v, focused %q; want fa3 over a", show, h.m.focused)
	}
}

func TestSpaceTwoQuickNewTerminals(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openSpace(t, h)
	h.press("ctrl+t", "ctrl+t")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3), floatOf("fa2", "a", 4), floatOf("fa3", "a", 5))})
	if f := h.m.shownFloat(); f != "fa3" {
		t.Fatalf("the first new one: showing %q", f)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3), floatOf("fa2", "a", 4), floatOf("fa3", "a", 5), floatOf("fa4", "a", 6))})
	if f := h.m.shownFloat(); f != "fa4" {
		t.Fatalf("the second new one: showing %q", f)
	}
	// Both asks are answered: another float coming later doesn't take over.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3), floatOf("fa2", "a", 4), floatOf("fa3", "a", 5), floatOf("fa4", "a", 6), floatOf("fa5", "a", 7))})
	if f := h.m.shownFloat(); f != "fa4" {
		t.Fatalf("an unasked float took over: showing %q", f)
	}
}

func TestSpaceRemembersLast(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openSpace(t, h)
	h.press("ctrl+shift+n", `ctrl+\`)
	if h.m.floatShown {
		t.Fatal("ctrl+\\ didn't hide the space")
	}
	h.srv.take()
	h.press(`ctrl+\`)
	if show := lastOf(t, h.srv.take(), protocol.TypeShow); show.Focused != "fa2" {
		t.Fatalf("reopened on %+v, want fa2", show)
	}
}

func TestSpaceHidesOnTabChange(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openSpace(t, h)
	h.srv.take()
	h.press("ctrl+b", "2")
	if h.m.floatShown || h.m.focused != "b" {
		t.Fatalf("after going to tab 2: shown %v, focused %q", h.m.floatShown, h.m.focused)
	}
	if show := lastOf(t, h.srv.take(), protocol.TypeShow); show.Focused != "b" || len(show.Shown) != 1 {
		t.Fatalf("show %+v", show)
	}

	// The server moving the window (a goto, a toast's go-to) hides it too.
	h = start(t, testSettings(t), 120, 30, threeTabs)
	openSpace(t, h)
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "c", Focused: "c"})
	if h.m.floatShown || h.m.focused != "c" {
		t.Fatalf("after the server's move: shown %v, focused %q", h.m.floatShown, h.m.focused)
	}
	h.srv.none(t, protocol.TypeNew)
}

func TestSpaceRowListsOnlyOwnTabs(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press(`ctrl+\`)
	fb := floatOf("fb", "b", 5)
	fb.Name = "bfloat"
	fa2 := floatOf("fa2", "a", 4)
	fa2.Name = "go"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3), fa2, fb)})
	_, by, _, _ := h.m.floatRect()
	row := ansi.Strip(h.view()[by+1])
	if !strings.Contains(row, "⌗ 1 sh") || !strings.Contains(row, "⌗ 2 go") || strings.Contains(row, "bfloat") || strings.Contains(row, "⌗ 3") {
		t.Fatalf("space row %q", row)
	}
	_, rows := h.m.floatInner()
	keys := ansi.Strip(h.view()[by+2+rows])
	if !strings.Contains(keys, `ctrl+\ hide  ctrl+shift+n/p switch  ^t new  ^b x close`) {
		t.Fatalf("keys row %q", keys)
	}
}

func TestSpaceRowShowsPins(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press(`ctrl+\`)
	pin := floatOf("fa2", "a", 4)
	pin.Name, pin.Pin = "panic: runtime error", "p1"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3), pin)})
	_, by, _, _ := h.m.floatRect()
	if row := ansi.Strip(h.view()[by+1]); !strings.Contains(row, "⌗ 1 sh") || !strings.Contains(row, "📌 2 panic") || strings.Count(row, "📌") != 1 {
		t.Fatalf("space row %q", row)
	}
}

func TestSpaceRowClickPicksTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openSpace(t, h)
	bx, by, _, _ := h.m.floatRect()
	row := ansi.Strip(h.view()[by+1])
	x := strings.Index(row, "⌗ 2")
	if x < 0 {
		t.Fatalf("space row %q", row)
	}
	h.srv.take()
	h.clicked(ansi.StringWidth(row[:x])+1, by+1)
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "fa2" {
		t.Fatalf("clicking ⌗ 2 at column %d (box at %d): show %+v", x, bx, show)
	}
	h.srv.none(t, protocol.TypeKey)
}

func TestSpaceCloseLastHides(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press(`ctrl+\`)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3))})
	h.srv.take()
	h.press("ctrl+b", "x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "fa1" {
		t.Fatalf("closed %q, want fa1", c.Tab)
	}
	if h.m.floatShown || h.m.focused != "a" {
		t.Fatalf("shown %v, focused %q", h.m.floatShown, h.m.focused)
	}
}

func TestSpaceCloseShowsNext(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openSpace(t, h)
	h.srv.take()
	h.press("ctrl+b", "x")
	sent := h.srv.take()
	if c := lastOf(t, sent, protocol.TypeClose); c.Tab != "fa1" {
		t.Fatalf("closed %q, want fa1", c.Tab)
	}
	if show := lastOf(t, sent, protocol.TypeShow); !h.m.floatShown || show.Focused != "fa2" {
		t.Fatalf("shown %v, show %+v; want fa2", h.m.floatShown, show)
	}
}

func TestSpaceTabExitingShowsNext(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press(`ctrl+\`)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3), floatOf("fa2", "a", 4), floatOf("fa3", "a", 5))})
	h.press("ctrl+shift+n")
	// fa2's shell exits: the next one, fa3, shows.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3), floatOf("fa3", "a", 5))})
	if f := h.m.shownFloat(); f != "fa3" || !h.m.floatShown {
		t.Fatalf("showing %q", f)
	}
	// fa3, the last, exits: the one before it shows.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3))})
	if f := h.m.shownFloat(); f != "fa1" {
		t.Fatalf("showing %q", f)
	}
	// fa1 exits too: nothing is left, so the space hides.
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs})
	if h.m.floatShown {
		t.Fatal("the empty space still shows")
	}
	h.srv.none(t, protocol.TypeNew)
}

func TestARefusalOnlyCancelsItsOwnAsk(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press(`ctrl+\`)
	first := h.srv.last(t, protocol.TypeNew)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3))})
	h.press("ctrl+t")
	second := h.srv.last(t, protocol.TypeNew)
	h.server(protocol.Message{Type: protocol.TypeError, ID: first.ID, Text: "no"})
	h.server(protocol.Message{Type: protocol.TypeError, ID: second.ID, Text: "no"})
	if !h.m.floatShown || h.m.shownFloat() != "fa1" {
		t.Fatalf("a refused new terminal hid the space (shown %v, %q)", h.m.floatShown, h.m.shownFloat())
	}
	// The refused ask is forgotten: a float made elsewhere doesn't take over.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa1", "a", 3), floatOf("fa2", "a", 4))})
	if f := h.m.shownFloat(); f != "fa1" {
		t.Fatalf("showing %q", f)
	}

	// The first float refused: the space hides.
	h = start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press(`ctrl+\`)
	h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(t, protocol.TypeNew).ID, Text: "no"})
	if h.m.floatShown {
		t.Fatal("its own refusal didn't hide it")
	}
}

// A pin's space tab is a read-only view, so closing it asks nothing.
func TestSpaceClosePinAsksNothing(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press(`ctrl+\`)
	pin := floatOf("fa1", "a", 3)
	pin.Name, pin.Pin, pin.Kind, pin.Running = "panic: runtime error", "p1", "command", true
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(pin)})
	h.srv.take()
	h.press("ctrl+b", "x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "fa1" {
		t.Fatalf("closed %q, want fa1 straight away", c.Tab)
	}
	if strings.Contains(h.plain(), "Its program stops") || h.m.floatShown {
		t.Fatalf("closing a pin asked or left the space showing (shown %v):\n%s", h.m.floatShown, h.plain())
	}
}

// peekInfo is a plugin tally with the popover tally.peek, 40 by 20.
var peekInfo = &protocol.PluginsInfo{
	Spaces: []protocol.PluginSpace{{ID: "tally.peek", Title: "Tally", Kind: "popover", Width: 40, Height: 20}},
}

// peekOf is owner's popover tab of tally.peek.
func peekOf(id, owner string, order int) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: "Tally", Kind: "command", Cwd: "/plugins/tally", FloatOf: owner, Order: order,
		Running: true, Space: "tally/tally.peek"}
}

// showPeek starts a 120x32 window with tab a's popover pp showing.
func showPeek(t *testing.T) *harness {
	t.Helper()
	h := start(t, testSettings(t), 120, 32, threeTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: peekInfo})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(peekOf("pp", "a", 3))})
	h.m.spaceFromServer("pp")
	if !h.m.shownPopover() {
		t.Fatal("the popover isn't showing")
	}
	return h
}

// cell is the plain text of view row y from column x, n cells wide.
func cell(h *harness, x, y, n int) string {
	return ansi.Strip(ansi.Cut(h.view()[y], x, x+n))
}

func TestPopoverRect(t *testing.T) {
	for _, c := range []struct {
		tw, th           int
		x, y, w, h, rows int
		ok               bool
	}{
		{200, 50, 49, 1, 102, 8, 24, true},
		{90, 29, 1, 1, 88, 8, 24, true},
		{40, 10, 1, 1, 38, 8, 7, true},
		{22, 10, 0, 0, 0, 0, 0, false},
	} {
		x, y, w, h, rows, ok := popoverRect(c.tw, c.th, 100, 24, 6)
		if ok != c.ok || ok && (x != c.x || y != c.y || w != c.w || h != c.h || rows != c.rows) {
			t.Errorf("%dx%d: got %d,%d %dx%d rows %d ok %v, want %d,%d %dx%d rows %d ok %v",
				c.tw, c.th, x, y, w, h, rows, ok, c.x, c.y, c.w, c.h, c.rows, c.ok)
		}
	}
}

func TestDrawnRows(t *testing.T) {
	blank := make([]string, 24)
	if n := drawnRows(blank, 24); n != 3 {
		t.Errorf("all blank: %d, want 3", n)
	}
	five := make([]string, 24)
	five[4] = "hello"
	if n := drawnRows(five, 24); n != 5 {
		t.Errorf("text on row 5: %d, want 5", n)
	}
	last := make([]string, 24)
	last[23] = "end"
	if n := drawnRows(last, 24); n != 24 {
		t.Errorf("text on the last row: %d, want 24", n)
	}
	coloured := make([]string, 24)
	coloured[0] = "x"
	coloured[10] = "\x1b[41m      \x1b[m"
	if n := drawnRows(coloured, 24); n != 3 {
		t.Errorf("a coloured row of spaces: %d, want 3", n)
	}
}

func TestPopoverDrawsWithoutTabsOrKeysRow(t *testing.T) {
	h := showPeek(t)
	// Tab area 118x29 at 1,1: the popover is 40 wide and 20 rows, so the
	// box is 42 wide, centred at 38 in, one row down.
	tw, th := h.m.tabArea()
	_, _, bw, _, ch, ok := popoverRect(tw, th, 40, 20, 3)
	if !ok {
		t.Fatal("doesn't fit")
	}
	show := h.srv.last(t, protocol.TypeShow)
	if show.Focused != "pp" || len(show.Shown) != 2 || show.Shown[1] != (protocol.ShownTab{Tab: "pp", Cols: bw - 2, Rows: ch}) {
		t.Fatalf("show %+v, want pp at %dx%d", show, bw-2, ch)
	}
	h.server(screenOf("a", 29, map[int]string{1: "under-left"}))
	h.server(screenOf("pp", ch, map[int]string{0: "pop-first"}))
	bx, by, _, _ := h.m.floatRect()
	if bx != 1+38 || by != 1+1 {
		t.Fatalf("box at %d,%d, want 39,2", bx, by)
	}
	rows := strings.Split(h.plain(), "\n")
	edge := h.m.theme.Edge
	if got := cell(h, bx, by, 1); got != edge.TopLeft {
		t.Fatalf("row %d at %d is %q, want the top border:\n%s", by, bx, got, strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[by+1], "pop-first") || strings.Contains(rows[by+1], "Tally") {
		t.Fatalf("row under the border %q, want the program's first line", rows[by+1])
	}
	keysRow := strings.TrimSpace(ansi.Strip(h.m.floatKeysRow(80)))
	for i, r := range rows {
		if strings.Contains(r, keysRow) {
			t.Fatalf("row %d has the keys row: %q", i, r)
		}
	}
	if !strings.Contains(rows[2], "under-left") {
		t.Fatalf("the tab doesn't show beside the box: %q", rows[2])
	}
}

func TestPopoverHeightFollowsContent(t *testing.T) {
	h := showPeek(t)
	h.server(screenOf("pp", 20, map[int]string{0: "one", 1: "two"}))
	bx, by, _, bh := h.m.floatRect()
	if bh != 5 {
		t.Fatalf("box %d rows, want 5", bh)
	}
	if got := cell(h, bx, by+4, 1); got != h.m.theme.Edge.BottomLeft {
		t.Fatalf("row %d at %d is %q, want the bottom border", by+4, bx, got)
	}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "pp", Rows: 20, Lines: map[int]string{9: "ten"}})
	if _, _, _, bh = h.m.floatRect(); bh != 12 {
		t.Fatalf("box %d rows, want 12", bh)
	}
	if got := cell(h, bx, by+11, 1); got != h.m.theme.Edge.BottomLeft {
		t.Fatalf("row %d at %d is %q, want the bottom border", by+11, bx, got)
	}
	// The terminal's size doesn't follow: it stays 40x20.
	if w, th := h.m.floatInner(); w != 40 || th != 20 {
		t.Fatalf("terminal %dx%d, want 40x20", w, th)
	}
}

func TestPopoverNotInSpaceTabs(t *testing.T) {
	h := start(t, testSettings(t), 120, 32, threeTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: peekInfo})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3), peekOf("pp", "a", 4))})
	space := h.m.spaceTabs("a")
	if len(space) != 1 || space[0].ID != "fa" {
		t.Fatalf("space tabs %+v, want only fa", space)
	}
}

func TestPopoverCursorHiddenBelowBox(t *testing.T) {
	h := showPeek(t)
	msg := screenOf("pp", 20, map[int]string{0: "one", 1: "two"})
	msg.Cursor = &protocol.Cursor{X: 0, Y: 10}
	h.server(msg)
	if c := h.m.View().Cursor; c != nil {
		t.Fatalf("cursor %+v, want none below the box", c)
	}
	msg.Cursor = &protocol.Cursor{X: 3, Y: 1}
	h.server(msg)
	bx, by, _, _ := h.m.floatRect()
	if c := h.m.View().Cursor; c == nil || c.X != bx+1+3 || c.Y != by+1+1 {
		t.Fatalf("cursor %+v, want %d,%d", c, bx+4, by+2)
	}
}

// A popover's box is only as tall as its program has drawn, so the mouse
// below it isn't on the popover: a click there does nothing, as beside any
// float, and the wheel does nothing either, while inside the box both reach
// it.
func TestPopoverMouseOnlyInsideTheBox(t *testing.T) {
	h := showPeek(t)
	msg := screenOf("pp", 20, map[int]string{0: "one", 1: "two"})
	msg.WantsWheel = true
	h.server(msg)
	under := screenOf("a", 29, map[int]string{0: "vim"})
	under.WantsWheel = true
	h.server(under)
	bx, by, _, bh := h.m.floatRect()
	if bh != 5 {
		t.Fatalf("box %d rows, want 5", bh)
	}
	h.srv.take()

	below := by + bh + 1
	h.update(wheel(true, bx+3, below))
	h.srv.none(t, protocol.TypeWheel)
	if h.m.scroll.on {
		t.Fatal("the wheel below the box scrolled the popover")
	}
	h.update(click(bx+3, below))
	if h.m.copy != nil {
		t.Fatal("a press below the box started a selection in the popover")
	}
	h.update(release(bx+3, below))

	h.update(wheel(true, bx+3, by+2))
	if w := h.srv.last(t, protocol.TypeWheel); w.Tab != "pp" || w.Y != 1 {
		t.Fatalf("wheel %+v, want pp row 1", w)
	}
	h.update(click(bx+3, by+1))
	if h.m.copy == nil || !h.m.copy.dragging {
		t.Fatal("a press inside the box didn't start a selection")
	}
	// Selecting, the box takes all its rows; a drag that goes below it
	// stops at its last row.
	_, _, _, bh = h.m.floatRect()
	h.update(drag(bx+3, by+bh+3))
	if r := h.m.copy.cur.row - h.m.scroll.top; r != bh-3 {
		t.Fatalf("drag below the box is at row %d, want %d", r, bh-3)
	}
}
