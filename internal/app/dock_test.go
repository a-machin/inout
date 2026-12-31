package app

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/side"
)

// A plugin's strip under the terminal asks for rows. It gets them up to 70%
// of the session's box, always leaving 4 rows of chat, and two more for its own
// border; the program in the terminal is told the rest.
func TestDockTakesItsRowsFromTheTerminal(t *testing.T) {
	for _, c := range []struct {
		w, h, ask, rows, chat int
	}{
		{140, 40, 0, 0, 37},   // no strip: the whole box
		{140, 40, 10, 10, 25}, // 37 inside, less 10 and its border
		{140, 40, 99, 25, 10}, // 70% of 37 is 25
		{100, 30, 99, 18, 7},  // 70% of 27 is 18
		{100, 14, 99, 5, 4},   // 11 inside: 70% is 7, but 4 chat rows come first
		{100, 8, 99, 0, 5},    // 5 inside: no room for a strip at all
	} {
		h := start(t, testSettings(t), c.w, c.h, lookTabs)
		h.m.setDock("strip1", c.ask)
		h.m.dock.in = true
		if got := h.m.dockRows(); got != c.rows {
			t.Errorf("%dx%d asking %d: strip is %d rows, want %d", c.w, c.h, c.ask, got, c.rows)
		}
		if _, ch := h.m.sessionArea(); ch != c.chat {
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
		{ID: "strip", Title: "Decisions strip", Plugin: "decisions", PluginName: "Decisions", Dock: "below"},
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
	h.press("ctrl+shift+j")
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Leave: true, Text: "It was\u200b taken."})
	if !strings.Contains(h.m.notice, "It was taken. (1 hidden character taken out)") {
		t.Errorf("why it handed them back says %+q", h.m.notice)
	}
}

// dockWindow is a window on a1 with a strip of 6 rows on tab dt.
func dockWindow(t *testing.T) *harness {
	t.Helper()
	h := listWindow(t, "a1")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{Panels: []protocol.PluginPanel{
		{ID: "strip", Title: "Decisions strip", Plugin: "decisions", PluginName: "Decisions", Dock: "below"}}}})
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "strip", Open: true, Tab: "dt"})
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focused: "a1"})
	h.srv.take()
	return h
}

// The strip is a box of its own under the session's: its screen is inside its
// own border, and the server is told the size inside each.
func TestDockIsItsOwnBox(t *testing.T) {
	h := dockWindow(t)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "dt", Rows: 6, Full: true,
		Lines: map[int]string{0: "2 decisions · billing waits", 1: "[1] Keep the column"}})
	if v := h.plain(); !strings.Contains(v, "billing waits") || strings.Contains(v, "Keep the column") {
		t.Fatalf("idle strip should show only the tabs: %s", v)
	}
	h.press("ctrl+shift+j")
	view := strings.Split(h.plain(), "\n")
	chat, box := h.m.mainSplit().Term, dockBox(h)
	if box != (Rect{X: chat.X, Y: chat.Y + chat.H, W: chat.W, H: 8}) || box.Y+box.H != h.m.shellLayout().Term.H {
		t.Fatalf("the box is %+v under the session's %+v: want it as wide, right under it and down to the bar", box, chat)
	}
	row := func(y int) string { return ansi.Cut(view[y], box.X, box.X+box.W) }
	for y, want := range map[int][2]string{
		box.Y - 1:         {"╰", "╯"}, // the session's own
		box.Y:             {"╭ ◆ Decisions ", "╮"},
		box.Y + 1:         {"│2 decisions · billing waits", "│"},
		box.Y + 2:         {"│[1] Keep the column", "│"},
		box.Y + box.H - 1: {"╰", "╯"},
	} {
		if got := row(y); !strings.HasPrefix(got, want[0]) || !strings.HasSuffix(got, want[1]) {
			t.Errorf("row %d is %q, want %q to %q", y, got, want[0], want[1])
		}
	}
	shown, _ := h.m.shown()
	w, ch := h.m.sessionArea()
	if len(shown) != 2 || shown[0].Tab != "a1" || shown[0].Rows != ch || shown[1] != (protocol.ShownTab{Tab: "dt", Cols: w, Rows: 6}) {
		t.Errorf("shown %+v: want the session at %d rows, then the strip at 6", shown, ch)
	}
}

func dockBox(h *harness) Rect {
	_, box := h.m.dockSplit(h.m.dockOver())
	return box
}

// Only the box the keys go to is lit, as with every other block, and only the
// session's says keys go to the program.
func TestOnlyTheBoxWithTheKeysIsLit(t *testing.T) {
	h := dockWindow(t)
	th := h.m.theme
	check := func(when string, session, strip color.Color, note bool) {
		t.Helper()
		buf := screenOfView(h)
		chat, box := h.m.mainSplit().Term, dockBox(h)
		wantCell(t, buf, when+", the session's corner", chat.X, chat.Y, session, nil)
		wantCell(t, buf, when+", the strip's corner", box.X, box.Y, strip, nil)
		if got := strings.Contains(h.plain(), termFocusNote); got != note {
			t.Errorf("%s: says %q: %v", when, termFocusNote, got)
		}
	}
	check("in the session", th.Focus, th.Border, true)
	h.press("ctrl+shift+j")
	check("in the strip", th.Border, th.Focus, false)
	h.press("ctrl+shift+k")
	check("back in the session", th.Focus, th.Border, true)
	h.m.Focus(BlockList)
	check("in a column", th.Border, th.Border, false)
}

// The strip's border says how many decisions wait, by the count on the
// session's badge, and which key goes in or back.
func TestDockTitle(t *testing.T) {
	h := dockWindow(t)
	top := func() string {
		box := dockBox(h)
		return ansi.Cut(strings.Split(h.plain(), "\n")[box.Y], box.X, box.X+box.W)
	}
	want := func(left, right string) {
		t.Helper()
		if got := top(); !strings.HasPrefix(got, "╭ "+left+" ─") || !strings.HasSuffix(got, "─ "+right+" ╮") {
			t.Errorf("the border says %q, want %q and %q", got, left, right)
		}
	}
	want("◆ Decisions", "^⇧j to answer") // no command of its own
	stripKey(h)
	want("◆ Decisions", "^⇧d to answer")
	for i, n := range map[string]string{"a1": "◆ 3", "a2": "◆ 5"} {
		h.m.allTabs[tabIndex(h.m.allTabs, i)].Decorations = []protocol.Decoration{{Slot: "tab.badge", Text: n}}
	}
	want("◆ Decisions · 3 waiting", "^⇧d to answer")
	h.press("ctrl+shift+j")
	want("◆ Decisions · 3 waiting", "^⇧d or esc back to Claude")
}

// stripKey gives the strip its command on ctrl+shift+d, as the plugin does.
func stripKey(h *harness) {
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{
		Panels:   []protocol.PluginPanel{{ID: "strip", Title: "Decisions strip", Plugin: "decisions", PluginName: "Decisions", Dock: "below"}},
		Commands: []protocol.PluginCommand{{ID: "decisions.session", Title: "This session", Plugin: "decisions", Panel: "strip"}},
		Keys:     []protocol.PluginKey{{Key: "ctrl+shift+d", Command: "decisions.session", Group: "Global"}}}})
	h.srv.take()
}

// ctrl+shift+d asks the plugin for the strip, and in the strip steps out by
// itself: the plugin isn't asked, so one that hangs can't hold the keys.
func TestTheStripsKeyStepsOutAgain(t *testing.T) {
	h := dockWindow(t)
	stripKey(h)
	h.press("ctrl+shift+d")
	if c := h.srv.last(t, protocol.TypeCommand); c.Name != "decisions.session" {
		t.Fatalf("sent %+v", c)
	}
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 6, Focus: true, Focused: "a1"})
	if !h.m.dockKeys() {
		t.Fatal("not in the strip")
	}
	h.srv.take()
	h.press("ctrl+shift+d")
	if h.m.dock.in {
		t.Fatal("still in the strip")
	}
	h.srv.none(t, protocol.TypeCommand)
	h.srv.none(t, protocol.TypeKey)
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a1" {
		t.Errorf("x went to %q, want the session", k.Tab)
	}
}

// Beside a side view the strip is under the session alone.
func TestDockBesideASideView(t *testing.T) {
	h := dockWindow(t)
	h.m.sides["a1"] = &sideState{shown: &side.View{Title: "Plan"}}
	split := h.m.mainSplit()
	if !split.Beside {
		t.Fatal("no side view beside the session")
	}
	box := dockBox(h)
	if box.W != split.Term.W || split.Side.H != h.m.shellLayout().Term.H {
		t.Errorf("box %+v, session %+v, view %+v: want the box as wide as the session and the view whole", box, split.Term, split.Side)
	}
	if shown, _ := h.m.dockShown(); shown.Cols != box.W-2 {
		t.Errorf("the strip is told %d columns, want %d", shown.Cols, box.W-2)
	}
}

// A click in the strip steps into it, a click on the chat steps out.
func TestDockClicks(t *testing.T) {
	h := dockWindow(t)
	ox, oy := h.m.sessionOrigin()
	box := dockBox(h)
	for name, y := range map[string]int{"its border": box.Y, "its row": box.Y + 1} {
		h.clicked(ox+3, y)
		if !h.m.dock.in {
			t.Fatalf("a click on %s didn't step into it", name)
		}
		h.clicked(ox+3, oy+1)
		if h.m.dock.in {
			t.Fatal("a click on the chat didn't step out")
		}
	}
}

// The click that steps out is the chat's too, and its program gets it before
// it is told its new size, so it lands on what was under the pointer.
func TestAClickOutOfTheStripReachesTheChat(t *testing.T) {
	h := dockWindow(t)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a1", Rows: 40, Full: true, WantsMouse: true,
		Lines: map[int]string{0: "chat"}})
	h.press("ctrl+shift+j")
	h.srv.take()
	ox, oy := h.m.sessionOrigin()
	h.clicked(ox+3, oy+1)
	var order []string
	for _, s := range h.srv.take() {
		switch {
		case s.Type == protocol.TypeMouse && s.Mouse.Kind == protocol.MousePress:
			if s.Tab != "a1" || s.Mouse.X != 3 || s.Mouse.Y != 1 {
				t.Errorf("the press went to %q at %d,%d", s.Tab, s.Mouse.X, s.Mouse.Y)
			}
			order = append(order, "press")
		case s.Type == protocol.TypeShow:
			order = append(order, "size")
		}
	}
	if strings.Join(order, " ") != "press size" || h.m.dock.in {
		t.Errorf("sent %v, in the strip %v: want one press, then the new size, and out", order, h.m.dock.in)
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
	if got := h.bar(); !strings.Contains(got, "⏎ send · ^b more keys") || !strings.Contains(got, "help") {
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

func _chatBudget(h *harness) int { _, ch := h.m.sessionArea(); return ch }

// A decision that won't fit in the strip's share gets that share and scrolls:
// the chat stays above it.
func TestDockNeverCoversTheChat(t *testing.T) {
	h := dockWindow(t)
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 99, Focused: "a1"})
	h.press("ctrl+shift+j")
	inner := h.m.shellLayout().Term.H - 2
	if shown, _ := h.m.dockShown(); shown.Rows != inner*70/100 {
		t.Errorf("the strip is %d rows, want 70%% of %d", shown.Rows, inner)
	}
	if _, chat := h.m.sessionArea(); chat < dockChatMin {
		t.Errorf("%d rows of chat are left", chat)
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
	ox, _ := h.m.sessionOrigin()
	h.clicked(ox+4, dockBox(h).Y+2) // the strip's second row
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
		{ID: "strip", Title: "Decisions strip", Plugin: "decisions", PluginName: "Decisions", Dock: "below"}}}})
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
		Panels: []protocol.PluginPanel{{ID: "strip", Title: "Decisions strip", Plugin: "decisions", PluginName: "Decisions", Dock: "below"}},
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

// A press that steps out but wasn't on the chat's live screen isn't given to
// the chat's program at its new size, where it would be on some other cell.
func TestAPressOffTheLiveChatOnlyStepsOut(t *testing.T) {
	for name, tc := range map[string]struct {
		before func(*harness)
		y      func(*harness) int
	}{
		"the session's bottom border": {func(*harness) {}, func(h *harness) int { return dockBox(h).Y - 1 }},
		"scrolled back":               {func(h *harness) { h.m.scrollBy(3) }, func(h *harness) int { return 3 }},
	} {
		h := dockWindow(t)
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a1", Rows: 40, Full: true, WantsMouse: true, History: 50,
			Lines: map[int]string{0: "chat"}})
		h.press("ctrl+shift+j")
		tc.before(h)
		h.srv.take()
		ox, _ := h.m.sessionOrigin()
		h.clicked(ox+3, tc.y(h))
		if h.m.dock.in {
			t.Errorf("%s: still in the strip", name)
		}
		h.srv.none(t, protocol.TypeMouse)
	}
}

// The details card is the strip's, so a press on it isn't one on the chat
// under it.
func TestAPressOnTheCardStaysInTheStrip(t *testing.T) {
	h := dockWindow(t)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a1", Rows: 40, Full: true, WantsMouse: true, Lines: map[int]string{0: "chat"}})
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Text: "Kind\nProblem\nScenario", Card: true, Focused: "a1"})
	h.press("ctrl+shift+j")
	h.srv.take()
	ox, _ := h.m.sessionOrigin()
	h.clicked(ox+3, dockBox(h).Y-3)
	if !h.m.dock.in {
		t.Error("a press on the card stepped out")
	}
	h.srv.none(t, protocol.TypeMouse)
}

// The wheel over the strip is its program's, at the cell under the pointer,
// and never the chat's.
func TestTheWheelOverTheStripIsItsOwn(t *testing.T) {
	h := dockWindow(t)
	h.press("ctrl+shift+j")
	for _, id := range []string{"a1", "dt"} {
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: id, Rows: 6, Full: true, WantsWheel: true, Lines: map[int]string{0: id}})
	}
	h.srv.take()
	box := dockBox(h)
	h.update(tea.MouseWheelMsg{X: box.X + 3, Y: box.Y + 3, Button: tea.MouseWheelDown})
	if w := h.srv.last(t, protocol.TypeWheel); w.Tab != "dt" || w.X != 2 || w.Y != 2 || w.Up {
		t.Errorf("sent %+v, want the strip's at 2,2", w)
	}
	h.srv.take()
	h.update(tea.MouseWheelMsg{X: box.X + 3, Y: box.Y, Button: tea.MouseWheelDown})
	h.srv.none(t, protocol.TypeWheel)
	h.m.screens["dt"].wantsWheel = false
	h.update(tea.MouseWheelMsg{X: box.X + 3, Y: box.Y + 3, Button: tea.MouseWheelUp})
	h.srv.none(t, protocol.TypeWheel)
	if h.m.scroll.on {
		t.Error("the chat scrolled")
	}
}

// Going to the strip by its command, as the palette does, never leaves it:
// only its key goes both ways, after the prefix too.
func TestOnlyTheStripsKeyLeavesIt(t *testing.T) {
	h := dockWindow(t)
	stripKey(h)
	h.press("ctrl+shift+j")
	h.m.runPlugin("decisions.session")
	if !h.m.dock.in {
		t.Fatal("the command left the strip")
	}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{
		Panels: h.m.panels, Commands: h.m.plugins.Commands,
		Keys: []protocol.PluginKey{{Key: "prefix D", Command: "decisions.session", Group: "Global"}}}})
	h.srv.take()
	h.press("ctrl+b", "D")
	if h.m.dock.in {
		t.Error("the key after the prefix didn't leave the strip")
	}
	h.srv.none(t, protocol.TypeCommand)
}

// Pop-ups and floats go over the session and the strip together, so an open
// strip doesn't squeeze them.
func TestPopUpsKeepTheirSizeOverTheStrip(t *testing.T) {
	h := dockWindow(t)
	w, before := h.m.tabArea()
	h.server(protocol.Message{Type: protocol.TypeDock, Name: "strip", Rows: 99, Focused: "a1"})
	h.press("ctrl+shift+j")
	if gw, got := h.m.tabArea(); gw != w || got != before || got != h.m.shellLayout().Term.H-2 {
		t.Errorf("%dx%d for pop-ups in the strip, %dx%d before", gw, got, w, before)
	}
	h.update(tea.WindowSizeMsg{Width: 140, Height: 24})
	h.m.openSettings()
	if !strings.Contains(h.plain(), "Settings") {
		t.Errorf("the settings page has the keys but isn't drawn:\n%s", h.plain())
	}
}

// Under a float the strip keeps its colour, as the session does, but its
// border doesn't say esc goes back to Claude: esc is the float's.
func TestDockTitleUnderAFloat(t *testing.T) {
	h := dockWindow(t)
	stripKey(h)
	h.press("ctrl+shift+j")
	h.m.openPalette(false)
	if _, right := h.m.dockTitle(); right != "^⇧d to answer" {
		t.Errorf("under a float it says %q", right)
	}
	if !h.m.dockLit() {
		t.Error("it lost its colour under a float")
	}
}

// A project with nothing open has no strip, whichever tab focus was left on.
func TestNoDockWithNothingOpen(t *testing.T) {
	h := dockWindow(t)
	h.m.project = "empty"
	if !h.m.nothingOpen() {
		t.Fatal("something is open")
	}
	if h.m.dockRows() != 0 || strings.Contains(h.plain(), "◆ Decisions") {
		t.Errorf("a strip is drawn under nothing:\n%s", h.plain())
	}
}

// The strip's program is told when A steps into it and out, which it can't
// see: the server is told in the show.
func TestTheServerIsToldWhenAIsInTheStrip(t *testing.T) {
	h := dockWindow(t)
	stripKey(h)
	strip := func() string { return h.srv.last(t, protocol.TypeShow).Strip }
	h.press("ctrl+shift+j")
	if got := strip(); got != "dt" {
		t.Errorf("in the strip the server is told %q has the keys", got)
	}
	// A float over it closes back to the strip, so it hasn't been left.
	h.m.openPalette(false)
	h.m.syncShow()
	if h.m.dockKeys() || h.m.sentStrip != "dt" {
		t.Errorf("under a float the server is told %q", h.m.sentStrip)
	}
	h.press("esc", "esc")
	h.press("ctrl+shift+d")
	if got := strip(); got != "" {
		t.Errorf("out of it, %q", got)
	}
	h.press("ctrl+shift+j")
	h.m.setFocus("a2")
	if got := strip(); got != "" {
		t.Errorf("on another session, %q", got)
	}
}

// The palette over the strip closes back into it, and nothing sent meanwhile
// says A left: the strip's program would drop the row A was on.
func TestThePaletteOverTheStripClosesBackIntoIt(t *testing.T) {
	h := dockWindow(t)
	stripKey(h)
	h.press("ctrl+shift+j")
	h.srv.take()
	h.press("ctrl+alt+p")
	if h.m.shell.float == nil || h.m.dockKeys() {
		t.Fatal("the palette hasn't the keys")
	}
	h.m.sendShow() // whatever makes the window say what it shows
	h.press("esc", "esc")
	if h.m.shell.float != nil || !h.m.dockKeys() {
		t.Error("closing the palette didn't give the strip its keys back")
	}
	h.m.sendShow()
	n := 0
	for _, msg := range h.srv.take() {
		if msg.Type == protocol.TypeShow {
			n++
			if msg.Strip != "dt" {
				t.Errorf("a show said A is in %q", msg.Strip)
			}
		}
	}
	if n < 2 {
		t.Errorf("%d shows sent, want one with the palette up and one after", n)
	}
}
