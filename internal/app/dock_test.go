package app

import (
	tea "charm.land/bubbletea/v2"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A plugin's strip under the terminal asks for rows. It gets them up to 70%
// of the session's box, always leaving 4 rows of chat, and a row more for the
// line between them; the program in the terminal is told the rest.
func TestDockTakesItsRowsFromTheTerminal(t *testing.T) {
	for _, c := range []struct {
		w, h, ask, rows, chat int
	}{
		{140, 40, 0, 0, 37},   // no strip: the whole box
		{140, 40, 10, 10, 26}, // 37 inside, less 10 and the line
		{140, 40, 99, 25, 11}, // 70% of 37 is 25
		{100, 30, 99, 18, 8},  // 70% of 27 is 18
		{100, 14, 99, 6, 4},   // 11 inside: 70% is 7, but 4 chat rows come first
		{100, 8, 99, 0, 5},    // 5 inside: no room for a strip at all
	} {
		h := start(t, testSettings(t), c.w, c.h, lookTabs)
		h.m.setDock("strip1", c.ask)
		h.m.dock.in = true // Expanded, before switching to the full box.
		if got := h.m.dockRows(); got != c.rows {
			t.Errorf("%dx%d asking %d: strip is %d rows, want %d", c.w, c.h, c.ask, got, c.rows)
		}
		if _, ch := h.m.tabArea(); ch != c.chat {
			t.Errorf("%dx%d asking %d: chat is %d rows, want %d", c.w, c.h, c.ask, ch, c.chat)
		}
	}
}

// A panel docked below is opened by the window itself, not as a float: when
// the plugins arrive it says it is open here, and when the server gives it
// its tab that becomes the strip. The plugin then asks for its rows.
func TestDockPanelOpensItselfAndTakesRows(t *testing.T) {
	h := listWindow(t, "a1")
	info := &protocol.PluginsInfo{Panels: []protocol.PluginPanel{
		{ID: "strip", Title: "Decisions", Plugin: "decisions", PluginName: "Decisions", Dock: "below"},
	}}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
	open := h.srv.last(t, protocol.TypePanel)
	if open.Name != "strip" || !open.Open || open.Focus {
		t.Fatalf("the window sent %+v, want strip open without the keys", open)
	}
	if h.m.OpenFloatNow() != nil {
		t.Fatal("a below panel opened a float")
	}
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt"})
	if h.m.dock.tab != "dt" || h.m.OpenFloatNow() != nil {
		t.Fatalf("dock tab %q, float %v; want the strip on dt and no float", h.m.dock.tab, h.m.OpenFloatNow())
	}
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focused: "a1"})
	if got := h.m.dockRows(); got != 1 {
		t.Fatalf("idle strip has %d rows", got)
	}
	h.press("ctrl+shift+j")
	if got := h.m.dockRows(); got != 6 {
		t.Errorf("the strip has %d rows, want the 6 it asked for", got)
	}
}

// ctrl+shift+j steps into the strip, and keys then go to its program, not
// the session's. ctrl+shift+k always steps out, whatever the strip does.
func TestDockKeysGoInAndOut(t *testing.T) {
	h := dockWindow(t)
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a1" {
		t.Fatalf("x went to %q, want the session a1", k.Tab)
	}
	h.press("ctrl+shift+j")
	if !h.m.dock.in {
		t.Fatal("ctrl+shift+j didn't step into the strip")
	}
	h.press("y")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "dt" {
		t.Errorf("y went to %q, want the strip's dt", k.Tab)
	}
	h.press("esc")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "dt" || !h.m.dock.in {
		t.Errorf("esc went to %q with the strip in=%v: the plugin gets esc first", k.Tab, h.m.dock.in)
	}
	h.press("ctrl+shift+k")
	if h.m.dock.in {
		t.Fatal("ctrl+shift+k didn't leave the strip")
	}
	h.press("z")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a1" {
		t.Errorf("z went to %q, want the session a1", k.Tab)
	}
	// The plugin handing the keys back leaves it too.
	h.press("ctrl+shift+j")
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Leave: true})
	if h.m.dock.in {
		t.Error("dock/leave didn't hand the keys back")
	}
}

// dockWindow is a window on a1 with a strip of 6 rows on tab dt.
func dockWindow(t *testing.T) *harness {
	t.Helper()
	h := listWindow(t, "a1")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{Panels: []protocol.PluginPanel{
		{ID: "strip", Title: "Decisions", Plugin: "decisions", PluginName: "Decisions", Dock: "below"}}}})
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt"})
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focused: "a1"})
	h.srv.take()
	return h
}

// The strip's screen is drawn under the session inside the same block, the
// server is told its size, and the block's border is purple while A is in it.
func TestDockIsDrawnInTheBlock(t *testing.T) {
	h := dockWindow(t)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "dt", Rows: 6, Full: true,
		Lines: map[int]string{0: "2 decisions · billing waits", 1: "[1] Keep the column"}})
	if v := h.plain(); !strings.Contains(v, "billing waits") || strings.Contains(v, "Keep the column") {
		t.Fatalf("idle strip should show only the tabs: %s", v)
	}
	if h.m.frameColour() == h.m.theme.Look {
		t.Fatal("purple before entry")
	}
	h.press("ctrl+shift+j")
	view := h.plain()
	if !strings.Contains(view, "billing waits") || !strings.Contains(view, "[1] Keep the column") {
		t.Fatalf("the strip isn't drawn:\n%s", view)
	}
	shown, _ := h.m.shown()
	w, ch := h.m.tabArea()
	if len(shown) != 2 || shown[0].Tab != "a1" || shown[0].Rows != ch || shown[1] != (protocol.ShownTab{Tab: "dt", Cols: w, Rows: 6}) {
		t.Errorf("shown %+v: want the session at %d rows, then the strip at 6", shown, ch)
	}

	if h.m.frameColour() != h.m.theme.Look {
		t.Error("the border isn't purple with A in the strip")
	}
}

// A click in the strip steps into it, a click on the chat steps out.
func TestDockClicks(t *testing.T) {
	h := dockWindow(t)
	ox, oy := h.m.sessionOrigin()
	_, ch := h.m.tabArea()
	h.clicked(ox+3, oy+ch+1)
	if !h.m.dock.in {
		t.Fatal("a click in the strip didn't step into it")
	}
	h.clicked(ox+3, oy+1)
	if h.m.dock.in {
		t.Fatal("a click on the chat didn't step out")
	}
}

// With A in the strip the bottom bar says the strip's own keys.
func TestDockHintsShowInTheBar(t *testing.T) {
	h := dockWindow(t)
	h.m.panelTabs = []protocol.TabInfo{{ID: "dt", Kind: "panel", Hints: []protocol.TabHint{{Key: "j/k", Label: "options"}, {Key: "⏎", Label: "send"}}}}
	if got := h.bar(); strings.Contains(got, "options") {
		t.Fatalf("the bar says the strip's keys before A is in it: %q", got)
	}
	h.press("ctrl+shift+j")
	if got := h.bar(); !strings.Contains(got, "j/k options") || !strings.Contains(got, "⏎ send") {
		t.Errorf("the bar is %q, want the strip's keys", got)
	}
	// Then the keys that work anywhere, as everywhere else.
	if got := h.bar(); !strings.Contains(got, "⏎ send · ^b prefix") || !strings.Contains(got, "help") {
		t.Errorf("the bar is %q, want it to end with the prefix and help", got)
	}
}

// The strip's details card is drawn over the bottom of the chat, only as
// tall as leaves the chat 6 rows, and goes when the strip sends none.
func TestDockCardOverTheChat(t *testing.T) {
	h := dockWindow(t)
	card := "Kind: choice\nProblem: which column to keep\nScenario: billing has two"
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Text: card, Rows: 6, Card: true, Focused: "a1"})
	if strings.Contains(h.plain(), "which column") {
		t.Fatal("idle strip covered the chat")
	}
	h.press("ctrl+shift+j")
	if v := h.plain(); !strings.Contains(v, "which column to keep") || !strings.Contains(v, "billing has two") {
		t.Fatalf("the card isn't drawn:\n%s", v)
	}
	long := strings.Repeat("line\n", 60)
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Text: long, Rows: 6, Card: true, Focused: "a1"})
	if got := h.m.dockCardRows(); got > _chatBudget(h)-6 || got <= 0 {
		t.Errorf("the card has %d rows, want at most the chat less 6", got)
	}
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Text: "", Rows: 6, Card: true, Focused: "a1"})
	if v := h.plain(); strings.Contains(v, "which column to keep") {
		t.Error("the card stayed after the strip sent none")
	}
}

func _chatBudget(h *harness) int { _, ch := h.m.tabArea(); return ch }

// A decision that won't fit in the strip's share gets the whole session box
// when A steps in, drawn over the chat without resizing the session's
// program, and esc (the plugin handing back the keys) puts the chat back.
func TestDockStepInGivesTheWholeBox(t *testing.T) {
	h := dockWindow(t)
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 99, Focused: "a1"})
	_, chat := h.m.tabArea()
	h.press("ctrl+shift+j")
	if !h.m.dock.full {
		t.Fatal("stepping in to a strip that wants more than it has didn't take the box")
	}
	if _, after := h.m.tabArea(); after != chat {
		t.Errorf("the session's program went from %d to %d rows", chat, after)
	}
	_, inner := h.m.inFrame(h.m.shellLayout().Term)
	if shown, _ := h.m.dockShown(); shown.Rows != inner {
		t.Errorf("the strip is %d rows, want the whole box of %d", shown.Rows, inner)
	}
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Leave: true})
	if h.m.dock.full || h.m.dock.in {
		t.Error("the box wasn't given back")
	}
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 3, Focused: "a1"})
	h.press("ctrl+shift+j")
	if h.m.dock.full {
		t.Error("a strip that fits took the whole box")
	}
}

// A click in the strip goes to its program as a mouse press at the cell
// under it, so an option can be picked with the mouse.
func TestDockClickReachesTheProgram(t *testing.T) {
	h := dockWindow(t)
	h.press("ctrl+shift+j")
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "dt", Rows: 6, Full: true, WantsMouse: true,
		Lines: map[int]string{0: "[1] Keep", 1: "[2] Drop"}})
	h.srv.take()
	ox, oy := h.m.sessionOrigin()
	_, ch := h.m.tabArea()
	h.clicked(ox+4, oy+ch+1+1) // the strip's second row, past the line
	press := h.srv.last(t, protocol.TypeMouse)
	if press.Tab != "dt" || press.Mouse == nil || press.Mouse.X != 4 || press.Mouse.Y != 1 {
		t.Fatalf("the press went %+v, want dt at 4,1", press)
	}
	if !h.m.dock.in {
		t.Error("the click didn't step into the strip")
	}
}

func TestDockOpenAndPaste(t *testing.T) {
	h := dockWindow(t)
	h.m.jumpAsked = h.m.now() // as after a jump they asked for
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focus: true, Focused: "a1"})
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "dt" {
		t.Fatalf("a key escaped the dock: %+v", k)
	}
	h.update(tea.PasteMsg{Content: "question"})
	if got := h.srv.last(t, protocol.TypePaste); got.Tab != "dt" || got.Text != "question" {
		t.Fatalf("paste went to %+v", got)
	}
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 0, Focused: "a1"})
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focused: "a1"})
	if h.m.dockKeys() || h.m.dockRows() != 1 {
		t.Fatal("a new decision took the keys")
	}
}

func TestDockJumpFromGlobalDecisions(t *testing.T) {
	for _, tc := range []struct {
		name, target          string
		lateScreen, latePanel bool
	}{
		{"screen first", "a2", false, false},
		{"strip first", "a2", true, false},
		{"same session", "a1", false, false},
		{"late panel", "a2", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := decisionsTab()
			info.Panels = []protocol.PluginPanel{{ID: "strip", Dock: "below", Plugin: "decisions"}}
			h := decisionsTabWindow(t, info)
			panel := protocol.Message{Type: protocol.TypePanel, Name: "strip", Tab: "dt", Open: true}
			if !tc.latePanel {
				h.server(panel)
			}
			openDecisionsTab(t, h)
			h.press("o")
			if !tc.lateScreen {
				land(h, tc.target)
			}
			h.server(protocol.Message{Type: protocol.TypeSpaceHide, Tab: "d", Focused: tc.target})
			jump := protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 7, Focus: true, Focused: tc.target}
			h.srv.take()
			h.server(jump)
			if tc.lateScreen {
				for _, sent := range h.srv.take() {
					if sent.Type == protocol.TypeShow {
						t.Fatalf("resent the departing tab before the destination screen: %+v", sent)
					}
				}
				if h.m.dock.in {
					t.Fatal("the old session received strip focus")
				}
				land(h, tc.target)
			}
			if tc.latePanel {
				h.server(panel)
			}
			wantNone(t, h, "after the jump")
			wantKeyTo(t, h, "the selected decision", "dt")
			h.press("esc")
			if k := h.srv.last(t, protocol.TypeKey); k.Tab != "dt" {
				t.Fatalf("esc went to %q", k.Tab)
			}
			h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Leave: true})
			wantKeyTo(t, h, "after leaving the strip", tc.target)
		})
	}
}

func TestDockJumpCannotFollowAnUnrelatedMove(t *testing.T) {
	h := dockWindow(t)
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 8, Focus: true, Focused: "a2"})
	land(h, "a2")
	wantKeyTo(t, h, "the later visit", "a2")
}

// The bar says ctrl+shift+g goes to what needs you, so it does from the strip
// too: the keys leave it and it isn't typed into the program.
func TestGoToNeedsYouWorksFromTheStrip(t *testing.T) {
	h := dockWindow(t)
	h.m.jumpAsked = h.m.now() // as after a jump they asked for
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focus: true, Focused: "a1"})
	if !h.m.dockKeys() {
		t.Fatal("the strip hasn't the keys")
	}
	h.srv.take()
	h.press("ctrl+shift+g")
	if h.m.dockKeys() {
		t.Error("the keys stayed in the strip")
	}
	for _, k := range h.srv.take() {
		if k.Type == protocol.TypeKey && k.Tab == "dt" {
			t.Errorf("the strip was sent %+v", k)
		}
	}
}

// A request for the keys that can't be given them still says how tall the
// strip is: the plugin doesn't send its rows again until they change.
func TestDockRefusedFocusStillSizesTheStrip(t *testing.T) {
	h := dockWindow(t)
	h.press("ctrl+space")
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 5, Focus: true, Focused: "a1"})
	if h.m.dock.want != 5 {
		t.Errorf("the strip wants %d rows, want 5", h.m.dock.want)
	}
	if h.m.dockKeys() || h.m.dock.pending != "" {
		t.Error("the keys were taken")
	}
}

// The strip never shows another session's decisions: it goes at once when
// the window moves and comes back with the new session's rows.
func TestDockHidesUntilTheSessionOnScreenSendsRows(t *testing.T) {
	h := dockWindow(t)
	land(h, "a2")
	if h.m.dockRows() != 0 {
		t.Fatal("a1's strip is still up on a2")
	}
	for _, late := range []string{"a1", ""} {
		h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 4, Focused: late})
		if h.m.dockRows() != 0 {
			t.Fatalf("rows for %q drew a strip on a2", late)
		}
	}
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 4, Focused: "a2"})
	if h.m.dockCapacity() != 4 {
		t.Errorf("a2's strip has %d rows, want 4", h.m.dockCapacity())
	}
}

func TestDockDropsAnotherSessionsCard(t *testing.T) {
	h := dockWindow(t)
	h.press("ctrl+shift+j")
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Card: true, Text: "Scenario: someone else's", Focused: "a2"})
	if strings.Contains(h.plain(), "someone else") {
		t.Error("another session's card is drawn")
	}
}

// The strip's program says whose its frame is with a link in it, so a frame
// drawn for the session before is left blank until the new one arrives.
func TestDockBlanksAnotherSessionsFrame(t *testing.T) {
	frame := func(owner, text string) protocol.Message {
		return protocol.Message{Type: protocol.TypeScreen, Tab: "dt", Rows: 6, Full: true,
			Lines: map[int]string{0: "\x1b]8;;inout://strip/" + owner + "\x1b\\" + text[:1] + "\x1b]8;;\x1b\\" + text[1:]}}
	}
	h := dockWindow(t)
	h.server(frame("a1", "Push to main"))
	if v := h.plain(); !strings.Contains(v, "Push to main") {
		t.Fatalf("own frame isn't drawn:\n%s", v)
	}
	if strings.Contains(h.m.View().Content, "inout://") {
		t.Error("the marker reached the terminal")
	}
	land(h, "a2")
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focused: "a2"})
	if strings.Contains(h.plain(), "Push to main") {
		t.Fatal("a1's frame is drawn under a2")
	}
	h.server(frame("a2", "Name the flag"))
	if !strings.Contains(h.plain(), "Name the flag") {
		t.Error("a2's frame isn't drawn")
	}
}

// A server that restarted knows of no strip: the window asks for it again.
func TestDockAsksAgainAfterReconnecting(t *testing.T) {
	h := dockWindow(t)
	h.update(serverGoneMsg{h.m.gen})
	srv := newFake()
	h.update(reconnectedMsg{srv})
	if h.m.dockRows() != 0 {
		t.Error("the old server's strip is still up")
	}
	h.srv = srv
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{Panels: []protocol.PluginPanel{
		{ID: "strip", Title: "Decisions", Plugin: "decisions", PluginName: "Decisions", Dock: "below"}}}})
	if open := srv.last(t, protocol.TypePanel); open.Name != "strip" || !open.Open {
		t.Errorf("sent %+v, want the strip open", open)
	}
}

// A plugin never takes the keys: it gets them only for something the person
// has just asked for, and not once they've typed or clicked since.
func TestDockFocusOnlyAnswersThePerson(t *testing.T) {
	focus := protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focus: true, Focused: "a1"}
	ask := func(h *harness) { h.m.sendCommand("decisions.blocked", "a1") }
	for name, tc := range map[string]struct {
		before func(*harness)
		want   bool
	}{
		"unasked":        {func(*harness) {}, false},
		"they asked":     {ask, true},
		"typed since":    {func(h *harness) { ask(h); h.press("x") }, false},
		"pasted since":   {func(h *harness) { ask(h); h.update(tea.PasteMsg{Content: "mid-sentence"}) }, false},
		"asked long ago": {func(h *harness) { ask(h); h.m.jumpAsked = h.m.jumpAsked.Add(-time.Minute) }, false},
		"used up":        {func(h *harness) { ask(h); h.server(focus); h.press("ctrl+shift+k"); h.m.dockLeave() }, false},
	} {
		h := dockWindow(t)
		tc.before(h)
		h.server(focus)
		if got := h.m.dockKeys(); got != tc.want {
			t.Errorf("%s: the strip has the keys: %v, want %v", name, got, tc.want)
		}
	}
}

// The strip comes back after its program exits, though not for ever.
func TestDockAsksAgainWhenItsProgramExits(t *testing.T) {
	h := dockWindow(t)
	gone := protocol.Message{Type: protocol.TypePanel, Name: "strip", Exited: true}
	opens := func() (n int) {
		for _, s := range h.srv.take() {
			if s.Type == protocol.TypePanel && s.Name == "strip" && s.Open {
				n++
			}
		}
		return n
	}
	for i := range 3 {
		h.server(gone)
		if opens() != 1 {
			t.Fatalf("exit %d: not asked for again", i+1)
		}
		h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt"})
	}
	h.server(gone)
	if opens() != 0 {
		t.Error("a program that keeps exiting was started again")
	}
}

// Hidden by its plugin it is closed here too, and panel/show brings it back.
func TestDockHiddenComesBack(t *testing.T) {
	h := dockWindow(t)
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip"})
	if got := h.srv.last(t, protocol.TypePanel); got.Name != "strip" || got.Open {
		t.Fatalf("sent %+v, want the strip closed here", got)
	}
	if h.m.dockRows() != 0 {
		t.Error("the hidden strip is still up")
	}
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true})
	if got := h.srv.last(t, protocol.TypePanel); got.Name != "strip" || !got.Open || got.Focus {
		t.Fatalf("sent %+v, want the strip opened", got)
	}
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt2"})
	if h.m.dock.tab != "dt2" {
		t.Errorf("dock tab %q", h.m.dock.tab)
	}
}

// Typing and pasting an answer in the strip is typing too: nothing asked for
// by itself takes the rest of it.
func TestTypingInTheStripIsTyping(t *testing.T) {
	h := dockWindow(t)
	h.clock()
	h.m.dock.in = true
	h.m.Focus(BlockTerminal)
	offer := func() {
		h.server(protocol.Message{Type: protocol.TypeOffer, Tab: h.m.focused, ID: "o1", Path: "/tmp/x.md"})
	}
	typeText(h, "because")
	offer()
	if h.m.mode == modeOffer {
		t.Fatal("the offer came as A typed in the strip")
	}
	h.m.typedAway()
	h.update(tea.PasteMsg{Content: "pasted"})
	if !h.m.midSentence() {
		t.Fatal("a paste into the strip isn't typing")
	}
}

// The strip's own box, asked for by a key in it, doesn't wait.
func TestTheStripsOwnBoxDoesntWait(t *testing.T) {
	h := dockWindow(t)
	h.clock()
	h.m.dock.in = true
	h.m.Focus(BlockTerminal)
	typeText(h, "d")
	h.server(protocol.Message{Type: protocol.TypeInput, Tab: h.m.focused, ID: "i1", Title: "Name", Plugin: "decisions"})
	if h.m.mode != modePluginInput {
		t.Fatalf("mode %v", h.m.mode)
	}
}

// What A asks for with a key in the strip opens at once: D, the list of every
// decision, is the strip's own plugin opening its float.
func TestTheStripsOwnFloatDoesntWait(t *testing.T) {
	h := dockWindow(t)
	h.clock()
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{
		Panels: []protocol.PluginPanel{{ID: "strip", Title: "Decisions", Plugin: "decisions", PluginName: "Decisions", Dock: "below"}},
		Spaces: []protocol.PluginSpace{
			{ID: "decisions.overlay", Title: "Decisions", Plugin: "decisions"},
			{ID: "x.notes", Title: "Notes", Plugin: "other"},
		}}})
	h.m.dock.in = true
	h.m.Focus(BlockTerminal)
	h.srv.take()
	typeText(h, "D")
	for _, c := range []struct {
		space string
		waits bool
	}{{"decisions.overlay", false}, {"x.notes", true}} {
		msg := protocol.Message{Type: protocol.TypeOpenSpace, Tab: h.m.focused, Space: c.space}
		if got := h.m.pluginFloatWaits(msg); got != c.waits {
			t.Errorf("%s waits %v, want %v", c.space, got, c.waits)
		}
	}
}
