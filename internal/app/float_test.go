package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// floatOf is a float tab of owner.
func floatOf(id, owner string, order int) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: "sh", Kind: "shell", Cwd: "/home/me/one", FloatOf: owner, Order: order}
}

// withFloats is threeTabs with the floats given.
func withFloats(floats ...protocol.TabInfo) []protocol.TabInfo {
	return append(threeTabs[:3:3], floats...)
}

// withShells is threeTabs and the main harness, top, with the floats given.
func withShells(floats ...protocol.TabInfo) []protocol.TabInfo {
	return append(append(threeTabs[:3:3], protocol.TabInfo{ID: "top", Name: "harness", Kind: "claude", Role: "harness"}), floats...)
}

// scratchWindow is a window on tab a, w×hh, with a main harness to own the
// floating space's shells.
func scratchWindow(t *testing.T, s settings.Settings, w, hh int) *harness {
	t.Helper()
	h := start(t, s, w, hh, threeTabs)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells()})
	return h
}

// spaceShown reports whether the floating space is the open float, and
// spaceShows is the tab it shows.
func spaceShown(h *harness) bool { return h.m.openFloatSpace() != nil }

func spaceShows(h *harness) string {
	if f := h.m.openFloatSpace(); f != nil {
		return f.shown
	}
	return ""
}

// openFloat presses ctrl+\ on tab a and has the server make the shell fa.
func openFloat(t *testing.T, h *harness) {
	t.Helper()
	h.srv.take()
	h.press(`ctrl+\`)
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "top" {
		t.Fatalf(`ctrl+\ sent %+v, want new with floatOf top`, n)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa", "top", 3))})
}

func TestFloatOpensAndHides(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 32)
	openFloat(t, h)
	// Tab area 118×29 inside its frame: the box fills it, so inside its
	// border the shell is 116×27.
	show := h.srv.last(t, protocol.TypeShow)
	want := []protocol.ShownTab{{Tab: "a", Cols: 118, Rows: 29}, {Tab: "fa", Cols: 116, Rows: 27}}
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

// The global float's keys as terminals send them, decoded as Bubble Tea does:
// kitty's protocol names the key with the modifiers held, or sends the | that
// shift makes, and xterm's modifyOtherKeys sends the |. Until there's a global
// float, each opens the floating space and puts it away.
func TestGlobalFloatKeysReachTheWindow(t *testing.T) {
	for raw, name := range map[string]string{
		"\x1b[92;6u":     `ctrl+shift+\`,
		"\x1b[92:124;6u": `ctrl+shift+\`,
		"\x1b[124;5u":    "ctrl+|",
		"\x1b[124;6u":    "ctrl+shift+|",
		"\x1b[27;5;124~": "ctrl+|",
		"\x1b[27;6;124~": "ctrl+shift+|",
	} {
		var dec uv.EventDecoder
		n, ev := dec.Decode([]byte(raw))
		press, ok := ev.(uv.KeyPressEvent)
		if n != len(raw) || !ok || press.String() != name {
			t.Errorf("%q is %v, want %s", raw, ev, name)
			continue
		}
		h := scratchWindow(t, testSettings(t), 120, 32)
		h.update(tea.KeyPressMsg(press))
		if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "top" {
			t.Errorf("%q sent %+v, want new with floatOf top", raw, n)
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa", "top", 3))})
		if !spaceShown(h) {
			t.Errorf("%q didn't open the floating space", raw)
		}
		h.update(tea.KeyPressMsg(press))
		if spaceShown(h) {
			t.Errorf("%q didn't put the floating space away", raw)
		}
	}
}

func TestFloatExitingHidesIt(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	openFloat(t, h)
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells()})
	show := h.srv.last(t, protocol.TypeShow)
	if show.Focused != "a" || len(show.Shown) != 1 {
		t.Fatalf("show %+v", show)
	}
	h.srv.none(t, protocol.TypeNew)
	// The next ctrl+\ makes a new one.
	h.press(`ctrl+\`)
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "top" {
		t.Fatalf("sent %+v", n)
	}
}

func TestPrefixThenFloatKeySendsItToTheTerminal(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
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

func TestFloatViewDrawsItsTerminal(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 32)
	openFloat(t, h)
	h.server(screenOf("a", 29, map[int]string{0: "main-top"}))
	h.server(screenOf("fa", 27, map[int]string{0: "float-first"}))
	rows := strings.Split(h.plain(), "\n")
	// The box starts a row down, inside the tab's frame, and covers the tab.
	if !strings.Contains(rows[1], "Floating space · sh") || !strings.Contains(rows[2], "float-first") || strings.Contains(h.plain(), "main-top") {
		t.Fatalf("the box:\n%s", strings.Join(rows, "\n"))
	}
	// The cursor is in the float.
	if c := h.m.View().Cursor; c == nil || c.X != 1+1 || c.Y != 1+1 {
		t.Fatalf("cursor %+v, want the float's top left", c)
	}
	// The main tab keeps updating under it.
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 29, Lines: map[int]string{0: "main-new"}})
	h.press(`ctrl+\`)
	if !strings.Contains(h.plain(), "main-new") {
		t.Fatal("the main tab didn't update")
	}
}

func TestFloatFitsASmallWindow(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 40, 8)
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
	if !strings.Contains(p, "small") || !strings.Contains(p, "hide") || !strings.Contains(p, "Floating space") {
		t.Fatalf("small window:\n%s", p)
	}
}

func TestCopyModeWorksOnTheFloat(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 32)
	openFloat(t, h)
	h.server(screenOf("a", 29, map[int]string{0: "main-line"}))
	h.server(screenOf("fa", 27, map[int]string{0: "float-line"}))
	h.press("ctrl+x")
	if h.m.copy == nil || !strings.Contains(h.m.copy.snapshot[0], "float-line") || len(h.m.copy.snapshot) != 27 {
		t.Fatalf("copy mode didn't freeze the float: %+v", h.m.copy)
	}
	if h.m.scroll.tab != "fa" {
		t.Fatalf("scrolled back in %q", h.m.scroll.tab)
	}
}

func TestPasteGoesToTheFloat(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	openFloat(t, h)
	h.update(tea.PasteMsg{Content: "hello"})
	if p := h.srv.last(t, protocol.TypePaste); p.Tab != "fa" {
		t.Fatalf("paste went to %q", p.Tab)
	}
}

func TestLineNumbersAndScrollingBackWorkOnTheFloat(t *testing.T) {
	h := scratchWindow(t, withLineNumbers(t, "always"), 120, 32)
	openFloat(t, h)
	// Each terminal gives up the gutter's 6 columns (5 digits and a space).
	show := h.srv.last(t, protocol.TypeShow)
	if show.Shown[0].Cols != 118-6 || show.Shown[1].Cols != 116-6 {
		t.Fatalf("show %+v", show)
	}
	msg := screenOf("fa", 27, map[int]string{0: "float-line"})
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
	h := scratchWindow(t, testSettings(t), 120, 30)
	h.srv.take()
	h.press(`ctrl+\`, "l", "s", "enter")
	h.update(tea.PasteMsg{Content: "pasted"})
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
			t.Fatalf("sent before the float came: %+v", m)
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa", "top", 3))})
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
	h := scratchWindow(t, testSettings(t), 120, 30)
	h.press(`ctrl+\`, "l", `ctrl+\`)
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa", "top", 3))})
	h.srv.none(t, protocol.TypeKey)
}

func TestKeysHeldForAFloatAreCapped(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	h.press(`ctrl+\`, "l")
	h.update(tea.PasteMsg{Content: strings.Repeat("x", 5000)})
	if !strings.Contains(h.plain(), "dropped") {
		t.Fatalf("no strip message:\n%s", h.plain())
	}
	h.press("s")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa", "top", 3))})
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
		h := scratchWindow(t, testSettings(t), 120, 30)
		openFloat(t, h)
		withoutA := withShells()[1:]
		if floatFirst {
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells()})
		} else {
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(withoutA), floatOf("fa", "a", 3))})
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withoutA})
		if spaceShown(h) || h.m.focused != "b" {
			t.Fatalf("float first %v: shown %v, focused %q", floatFirst, spaceShown(h), h.m.focused)
		}
		h.srv.none(t, protocol.TypeNew)
	}
}

func TestNoFloatInATinyWindow(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 40, 5)
	h.srv.take()
	h.press(`ctrl+\`)
	h.srv.none(t, protocol.TypeNew)
	if spaceShown(h) || !strings.Contains(h.plain(), "too small") {
		t.Fatalf("shown %v:\n%s", spaceShown(h), h.plain())
	}
	// Shrinking the window while it shows hides it.
	h = scratchWindow(t, testSettings(t), 40, 8)
	openFloat(t, h)
	h.update(tea.WindowSizeMsg{Width: 40, Height: 5})
	if spaceShown(h) {
		t.Fatal("still shown in a tiny window")
	}
	for i, r := range h.view() {
		if i < 4 && strings.Contains(ansi.Strip(r), "Floating space") {
			t.Fatalf("box drawn:\n%s", h.plain())
		}
	}
}

func TestCloseTabWithTheFloatShowingClosesTheFloat(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	openFloat(t, h)
	h.srv.take()
	h.press("ctrl+b", "x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "fa" {
		t.Fatalf("closed %q, want the float", c.Tab)
	}
	if spaceShown(h) || h.m.focused != "a" {
		t.Fatalf("shown %v, focused %q", spaceShown(h), h.m.focused)
	}

	// Something running in it: asked first.
	busy := floatOf("fa", "top", 3)
	busy.Running = true
	h = scratchWindow(t, testSettings(t), 120, 30)
	openFloat(t, h)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(busy)})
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
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa1", "top", 3), floatOf("fa2", "top", 4))})
	if f := spaceShows(h); f != "fa1" {
		t.Fatalf("the space opened on %q, want fa1", f)
	}
}

func TestSpaceSwitchesOwnTabs(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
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
	h := scratchWindow(t, testSettings(t), 120, 30)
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
	if len(news) != 1 || news[0].FloatOf != "top" || !news[0].Another {
		t.Fatalf("ctrl+t sent %+v, want one new with floatOf top and another", news)
	}
	// Until it comes nothing shows, so keys aren't the old one's.
	if f := spaceShows(h); !spaceShown(h) || f != "" {
		t.Fatalf("showing %q while the new one is made", f)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa1", "top", 3), floatOf("fa2", "top", 4), floatOf("fa3", "top", 5))})
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "fa3" || h.m.focused != "a" {
		t.Fatalf("show %+v, focused %q; want fa3 over a", show, h.m.focused)
	}
}

func TestSpaceTwoQuickNewTerminals(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	openSpace(t, h)
	h.press("ctrl+t", "ctrl+t")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa1", "top", 3), floatOf("fa2", "top", 4), floatOf("fa3", "top", 5))})
	if f := spaceShows(h); f != "fa3" {
		t.Fatalf("the first new one: showing %q", f)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa1", "top", 3), floatOf("fa2", "top", 4), floatOf("fa3", "top", 5), floatOf("fa4", "top", 6))})
	if f := spaceShows(h); f != "fa4" {
		t.Fatalf("the second new one: showing %q", f)
	}
	// Both asks are answered: another float coming later doesn't take over.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa1", "top", 3), floatOf("fa2", "top", 4), floatOf("fa3", "top", 5), floatOf("fa4", "top", 6), floatOf("fa5", "top", 7))})
	if f := spaceShows(h); f != "fa4" {
		t.Fatalf("an unasked float took over: showing %q", f)
	}
}

func TestSpaceRemembersLast(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	openSpace(t, h)
	h.press("ctrl+shift+n", `ctrl+\`)
	if spaceShown(h) {
		t.Fatal("ctrl+\\ didn't hide the space")
	}
	h.srv.take()
	h.press(`ctrl+\`)
	if show := lastOf(t, h.srv.take(), protocol.TypeShow); show.Focused != "fa2" {
		t.Fatalf("reopened on %+v, want fa2", show)
	}
}

func TestSpaceHidesOnTabChange(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	openSpace(t, h)
	h.srv.take()
	h.press("ctrl+b", "2")
	if spaceShown(h) || h.m.focused != "b" {
		t.Fatalf("after going to tab 2: shown %v, focused %q", spaceShown(h), h.m.focused)
	}
	if show := lastOf(t, h.srv.take(), protocol.TypeShow); show.Focused != "b" || len(show.Shown) != 1 {
		t.Fatalf("show %+v", show)
	}

	// The server moving the window (a goto, a toast's go-to) hides it too.
	h = scratchWindow(t, testSettings(t), 120, 30)
	openSpace(t, h)
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "c", Focused: "c"})
	if spaceShown(h) || h.m.focused != "c" {
		t.Fatalf("after the server's move: shown %v, focused %q", spaceShown(h), h.m.focused)
	}
	h.srv.none(t, protocol.TypeNew)
}

func TestSpaceRowShowsPins(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	h.press(`ctrl+\`)
	pin := floatOf("fa2", "top", 4)
	pin.Name, pin.Pin = "panic: runtime error", "p1"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa1", "top", 3), pin)})
	by := termRect(h).Y
	if row := ansi.Strip(h.view()[by+1]); !strings.Contains(row, "⌗ 1 sh") || !strings.Contains(row, "📌 2 panic") || strings.Count(row, "📌") != 1 {
		t.Fatalf("space row %q", row)
	}
}

func TestSpaceRowClickPicksTab(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	openSpace(t, h)
	by := termRect(h).Y
	row := ansi.Strip(h.view()[by+1])
	x := strings.Index(row, "⌗ 2")
	if x < 0 {
		t.Fatalf("space row %q", row)
	}
	h.srv.take()
	h.clicked(ansi.StringWidth(row[:x])+1, by+1)
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "fa2" {
		t.Fatalf("clicking ⌗ 2 at column %d: show %+v", x, show)
	}
	h.srv.none(t, protocol.TypeKey)
}

func TestSpaceCloseLastHides(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	h.press(`ctrl+\`)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa1", "top", 3))})
	h.srv.take()
	h.press("ctrl+b", "x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "fa1" {
		t.Fatalf("closed %q, want fa1", c.Tab)
	}
	if spaceShown(h) || h.m.focused != "a" {
		t.Fatalf("shown %v, focused %q", spaceShown(h), h.m.focused)
	}
}

func TestSpaceCloseShowsNext(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	openSpace(t, h)
	h.srv.take()
	h.press("ctrl+b", "x")
	sent := h.srv.take()
	if c := lastOf(t, sent, protocol.TypeClose); c.Tab != "fa1" {
		t.Fatalf("closed %q, want fa1", c.Tab)
	}
	if show := lastOf(t, sent, protocol.TypeShow); !spaceShown(h) || show.Focused != "fa2" {
		t.Fatalf("shown %v, show %+v; want fa2", spaceShown(h), show)
	}
}

func TestSpaceTabExitingShowsNext(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	h.press(`ctrl+\`)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa1", "top", 3), floatOf("fa2", "top", 4), floatOf("fa3", "top", 5))})
	h.press("ctrl+shift+n")
	// fa2's shell exits: the next one, fa3, shows.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa1", "top", 3), floatOf("fa3", "top", 5))})
	if f := spaceShows(h); f != "fa3" || !spaceShown(h) {
		t.Fatalf("showing %q", f)
	}
	// fa3, the last, exits: the one before it shows.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa1", "top", 3))})
	if f := spaceShows(h); f != "fa1" {
		t.Fatalf("showing %q", f)
	}
	// fa1 exits too: nothing is left, so the space hides.
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells()})
	if spaceShown(h) {
		t.Fatal("the empty space still shows")
	}
	h.srv.none(t, protocol.TypeNew)
}

func TestARefusalOnlyCancelsItsOwnAsk(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	h.srv.take()
	h.press(`ctrl+\`)
	first := h.srv.last(t, protocol.TypeNew)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa1", "top", 3))})
	h.press("ctrl+t")
	second := h.srv.last(t, protocol.TypeNew)
	h.server(protocol.Message{Type: protocol.TypeError, ID: first.ID, Text: "no"})
	h.server(protocol.Message{Type: protocol.TypeError, ID: second.ID, Text: "no"})
	if !spaceShown(h) || spaceShows(h) != "fa1" {
		t.Fatalf("a refused new terminal hid the space (shown %v, %q)", spaceShown(h), spaceShows(h))
	}
	// The refused ask is forgotten: a float made elsewhere doesn't take over.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(floatOf("fa1", "top", 3), floatOf("fa2", "top", 4))})
	if f := spaceShows(h); f != "fa1" {
		t.Fatalf("showing %q", f)
	}

	// The first float refused: the space hides.
	h = scratchWindow(t, testSettings(t), 120, 30)
	h.srv.take()
	h.press(`ctrl+\`)
	h.server(protocol.Message{Type: protocol.TypeError, ID: h.srv.last(t, protocol.TypeNew).ID, Text: "no"})
	if spaceShown(h) {
		t.Fatal("its own refusal didn't hide it")
	}
}

// A pin's space tab is a read-only view, so closing it asks nothing.
func TestSpaceClosePinAsksNothing(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 120, 30)
	pin := floatOf("fa1", "a", 3)
	pin.Name, pin.Pin, pin.Kind, pin.Running = "panic: runtime error", "p1", "command", true
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withShells(pin)})
	h.press(`ctrl+\`)
	h.srv.take()
	h.press("ctrl+b", "x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "fa1" {
		t.Fatalf("closed %q, want fa1 straight away", c.Tab)
	}
	if strings.Contains(h.plain(), "Its program stops") || spaceShown(h) {
		t.Fatalf("closing a pin asked or left the space showing (shown %v):\n%s", spaceShown(h), h.plain())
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
	if spaceUp(h) != "pp" {
		t.Fatal("the popover isn't showing")
	}
	return h
}

// popBox is where the open float's box is.
func popBox(h *harness) (x, y, w, hh int) {
	r := h.m.slotRect(h.m.OpenFloatNow())
	return r.X, r.Y, r.W, r.H
}

// cell is the plain text of view row y from column x, n cells wide.
func cell(h *harness, x, y, n int) string {
	return ansi.Strip(ansi.Cut(h.view()[y], x, x+n))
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
	const bw, ch = 42, 20
	show := h.srv.last(t, protocol.TypeShow)
	if show.Focused != "pp" || len(show.Shown) != 2 || show.Shown[1] != (protocol.ShownTab{Tab: "pp", Cols: bw - 2, Rows: ch}) {
		t.Fatalf("show %+v, want pp at %dx%d", show, bw-2, ch)
	}
	h.server(screenOf("a", 29, map[int]string{1: "under-left"}))
	h.server(screenOf("pp", ch, map[int]string{0: "pop-first"}))
	bx, by, _, _ := popBox(h)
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
	if strings.Contains(rows[by], "hide") || strings.Contains(rows[by+1], "⌗") {
		t.Fatalf("the popover has the floating space's title or row:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[2], "under-left") {
		t.Fatalf("the tab doesn't show beside the box: %q", rows[2])
	}
}

func TestPopoverHeightFollowsContent(t *testing.T) {
	h := showPeek(t)
	h.server(screenOf("pp", 20, map[int]string{0: "one", 1: "two"}))
	bx, by, _, bh := popBox(h)
	if bh != 5 {
		t.Fatalf("box %d rows, want 5", bh)
	}
	if got := cell(h, bx, by+4, 1); got != h.m.theme.Edge.BottomLeft {
		t.Fatalf("row %d at %d is %q, want the bottom border", by+4, bx, got)
	}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "pp", Rows: 20, Lines: map[int]string{9: "ten"}})
	if _, _, _, bh = popBox(h); bh != 12 {
		t.Fatalf("box %d rows, want 12", bh)
	}
	if got := cell(h, bx, by+11, 1); got != h.m.theme.Edge.BottomLeft {
		t.Fatalf("row %d at %d is %q, want the bottom border", by+11, bx, got)
	}
	// The terminal's size doesn't follow: it stays 40x20.
	if in := h.m.openTabFloat().Inner(h.m); in.W != 40 || in.H != 20 {
		t.Fatalf("terminal %dx%d, want 40x20", in.W, in.H)
	}
}

func TestPopoverNotInSpaceTabs(t *testing.T) {
	h := start(t, testSettings(t), 120, 32, threeTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: peekInfo})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3), peekOf("pp", "a", 4))})
	space := h.m.FloatingSpaceTabs()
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
	bx, by, _, _ := popBox(h)
	if c := h.m.View().Cursor; c == nil || c.X != bx+1+3 || c.Y != by+1+1 {
		t.Fatalf("cursor %+v, want %d,%d", c, bx+4, by+2)
	}
}

// A popover's box is only as tall as its program has drawn, so the mouse
// below it isn't on the popover: the wheel does nothing there and a press
// closes it, as outside any float, while inside the box both reach it.
func TestPopoverMouseOnlyInsideTheBox(t *testing.T) {
	h := showPeek(t)
	msg := screenOf("pp", 20, map[int]string{0: "one", 1: "two"})
	msg.WantsWheel = true
	h.server(msg)
	under := screenOf("a", 29, map[int]string{0: "vim"})
	under.WantsWheel = true
	h.server(under)
	bx, by, _, bh := popBox(h)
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
	_, _, _, bh = popBox(h)
	h.update(drag(bx+3, by+bh+3))
	if r := h.m.copy.cur.row - h.m.scroll.top; r != bh-3 {
		t.Fatalf("drag below the box is at row %d, want %d", r, bh-3)
	}
	// The release out there still ends the drag.
	h.update(release(bx+3, by+bh+3))
	if h.m.copy != nil || len(h.copied) == 0 {
		t.Fatalf("letting go below the box didn't end the drag (copied %q)", h.copied)
	}
	_, _, _, bh = popBox(h)
	h.update(click(bx+3, by+bh+1))
	if h.m.OpenFloatNow() != nil {
		t.Fatal("a press below the box left the popover up")
	}
}
