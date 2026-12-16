package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// overlayInfo is a decisions plugin with the popover decisions.overlay,
// 100 by 30, its key ctrl+shift+d, and a plain space decisions.log.
var overlayInfo = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "decisions.overlay", Title: "Decisions", Space: "decisions.overlay", Plugin: "decisions", PluginName: "Decisions"},
		{ID: "decisions.log", Title: "Log", Space: "decisions.log", Plugin: "decisions", PluginName: "Decisions"},
	},
	Keys: []protocol.PluginKey{
		{Key: "ctrl+shift+d", Command: "decisions.overlay"},
		{Key: "prefix D", Command: "decisions.log"},
	},
	Spaces: []protocol.PluginSpace{
		{ID: "decisions.overlay", Title: "Decisions", Kind: "popover", Width: 100, Height: 30},
		{ID: "decisions.log", Title: "Decision log", Icon: "◆"},
	},
}

// overlayOf and logOf are owner's space tabs of the two.
func overlayOf(id, owner string) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: "Decisions", Kind: "command", FloatOf: owner, Running: true, Space: "decisions/decisions.overlay"}
}
func logOf(id, owner string) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: "Log", Kind: "command", FloatOf: owner, Running: true, Space: "decisions/decisions.log"}
}

// spaceWindow is a 200×50 window on tab on, with the decisions plugin.
func spaceWindow(t *testing.T, on string) *harness {
	t.Helper()
	h := listWindow(t, on)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: overlayInfo})
	h.srv.take()
	return h
}

// bring has the server list the tabs with extra after them, the window in
// the project it is in.
func bring(h *harness, extra ...protocol.TabInfo) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(listTabs), extra...), Projects: listProjects, Project: h.m.project})
}

// openOverlay presses the overlay's key on tab a1 and brings it as ov.
func openOverlay(t *testing.T, h *harness) *spaceFloat {
	t.Helper()
	h.press("ctrl+shift+d")
	bring(h, overlayOf("ov", "a1"))
	f, _ := h.m.OpenFloatNow().(*spaceFloat)
	if f == nil || f.Tab() != "ov" {
		t.Fatalf("open float %+v, want the overlay on ov", h.m.OpenFloatNow())
	}
	h.srv.take()
	return f
}

// wantNoFloat checks nothing is open, and that the last show among sent no
// longer lists tab, focuses on, and that nothing was closed.
func wantNoFloat(t *testing.T, h *harness, sent []protocol.Message, tab, on string) {
	t.Helper()
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s is still open", f.Name())
	}
	var show *protocol.Message
	for i, m := range sent {
		switch m.Type {
		case protocol.TypeClose:
			t.Fatalf("closed %q, want it only hidden", m.Tab)
		case protocol.TypeShow:
			show = &sent[i]
		}
	}
	if show == nil || show.Focused != on || slices.ContainsFunc(show.Shown, func(s protocol.ShownTab) bool { return s.Tab == tab }) {
		t.Fatalf("last show %+v, want %s focused and %s gone", show, on, tab)
	}
}

// keysTo is the tabs the keys among sent went to.
func keysTo(sent []protocol.Message) []string {
	var out []string
	for _, m := range sent {
		if m.Type == protocol.TypeKey {
			out = append(out, m.Tab)
		}
	}
	return out
}

// escTick runs cmd as Bubble Tea would and gives the window the esc tick it
// makes, if any.
func escTick(t *testing.T, h *harness, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("esc started no timer")
	}
	msgs := []tea.Msg{cmd()}
	for len(msgs) > 0 {
		msg := msgs[0]
		msgs = msgs[1:]
		switch msg := msg.(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				if c != nil {
					msgs = append(msgs, c())
				}
			}
		case spaceEscMsg:
			h.update(msg)
			return
		}
	}
	t.Fatal("esc started no timer")
}

func TestPopoverRectCaps(t *testing.T) {
	term := Rect{X: 70, Y: 0, W: 130, H: 49}
	large := inset(term)
	for _, c := range []struct {
		w, h int
		want Rect
	}{
		{100, 30, Rect{X: 70 + 15, Y: 1, W: 100, H: 30}},
		{40, 8, Rect{X: 70 + 45, Y: 1, W: 40, H: 8}},
		{200, 60, Rect{X: large.X, Y: 1, W: large.W, H: large.H}},
	} {
		if got := popoverFloatRect(term, c.w, c.h); got != c.want {
			t.Errorf("%dx%d: %+v, want %+v", c.w, c.h, got, c.want)
		}
	}
}

func TestPopoverRectSmallWindow(t *testing.T) {
	h := start(t, testSettings(t), 90, 20, slices.Clone(listTabs))
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: overlayInfo})
	h.m.focusAsInput("l1")
	h.press("ctrl+shift+d")
	f := h.m.OpenFloatNow()
	if f == nil {
		t.Fatal("the overlay didn't open")
	}
	window, term := h.m.floatAreas()
	r := f.Rect(h.m, window, term)
	if r != clip(r, window) || r.W < 22 || r.H < 5 {
		t.Fatalf("rect %+v doesn't fit window %+v", r, window)
	}
}

func TestSpaceFloatOpensOnArrival(t *testing.T) {
	h := spaceWindow(t, "a1")
	h.press("ctrl+shift+d")
	// It's up at once, before the server has made its tab.
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "a1" || n.Space != "decisions.overlay" {
		t.Fatalf("new %+v, want a1's overlay", n)
	}
	if h.m.OpenFloatNow() == nil || !strings.Contains(h.plain(), spaceStarting) {
		t.Fatalf("no starting line while it's made:\n%s", h.plain())
	}
	bring(h, overlayOf("ov", "a1"))
	f := h.m.OpenFloatNow()
	if f == nil || f.Name() != "space:decisions.overlay" || !f.Dims() {
		t.Fatalf("open float %+v, want space:decisions.overlay, dimming", f)
	}
	show := h.srv.last(t, protocol.TypeShow)
	want := protocol.ShownTab{Tab: "ov", Cols: 100, Rows: 30}
	if len(show.Shown) != 2 || show.Shown[0].Tab != "a1" || show.Shown[1] != want {
		t.Fatalf("show %+v, want a1 then %+v", show, want)
	}
	if strings.Contains(h.plain(), spaceStarting) {
		t.Fatal("the starting line stayed once the tab came")
	}
}

// A space a plugin opens itself (space/open) is a float too.
func TestSpaceFloatOpenedByItsPlugin(t *testing.T) {
	h := spaceWindow(t, "a1")
	bring(h, logOf("lg", "a1"), logOf("other", "a2"))
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s opened unasked", f.Name())
	}
	h.server(protocol.Message{Type: protocol.TypeSpace, Tab: "other"})
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("another tab's %s opened", f.Name())
	}
	h.server(protocol.Message{Type: protocol.TypeSpace, Tab: "lg"})
	if f := h.m.OpenFloatNow(); f == nil || f.Name() != "space:decisions.log" {
		t.Fatalf("open float %v, want the log", f)
	}
}

func TestSpaceFloatKeepsEveryKey(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	h.press("ctrl+shift+j", "5", "j")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"ov", "ov", "ov"}) {
		t.Fatalf("keys went to %v, want all three to ov", got)
	}
	wantFocus(t, h, BlockTerminal, "keys in a space float")
	if h.m.focused != "a1" {
		t.Fatalf("on %q, want a1", h.m.focused)
	}
	// The prefix twice is the prefix itself, for the program.
	h.press("ctrl+b", "ctrl+b")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"ov"}) {
		t.Fatalf("the prefix twice went to %v, want ov", got)
	}
}

// Keys and pastes while the tab is being made wait for it, in order, and
// never reach the session under it.
func TestSpaceFloatHoldsKeysUntilItComes(t *testing.T) {
	h := spaceWindow(t, "a1")
	h.press("ctrl+shift+d")
	h.srv.take()
	h.press("l")
	h.update(tea.PasteMsg{Content: "pasted"})
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
			t.Fatalf("%+v was sent before the tab came", m)
		}
	}
	bring(h, overlayOf("ov", "a1"))
	var got []string
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
			got = append(got, m.Type+" "+m.Tab)
		}
	}
	if !slices.Equal(got, []string{protocol.TypeKey + " ov", protocol.TypePaste + " ov"}) {
		t.Fatalf("held input went %v, want the key then the paste to ov", got)
	}

	// Closed while it's made: what was typed is let go, and the tab shows
	// nothing when it comes.
	h = spaceWindow(t, "a1")
	h.press("ctrl+shift+d", "l", "ctrl+shift+d")
	bring(h, overlayOf("ov", "a1"))
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s opened after being closed", f.Name())
	}
	if got := keysTo(h.srv.take()); len(got) != 0 {
		t.Fatalf("the key typed went to %v", got)
	}
}

func TestSpaceFloatRefusedCloses(t *testing.T) {
	h := spaceWindow(t, "a1")
	h.press("ctrl+shift+d")
	n := h.srv.last(t, protocol.TypeNew)
	h.server(protocol.Message{Type: protocol.TypeError, ID: n.ID, Text: "no such space"})
	if h.m.OpenFloatNow() != nil || h.m.notice != "no such space. "+typeAgain {
		t.Fatalf("float %v, notice %q; want it gone and the server's words", h.m.OpenFloatNow(), h.m.notice)
	}
}

// A new connection forgets what the old one was asked: a float still
// waiting for its tab closes, and one with its tab stays.
func TestSpaceFloatOverAReconnect(t *testing.T) {
	h := spaceWindow(t, "a1")
	h.press("ctrl+shift+d")
	h.update(reconnectedMsg{h.srv})
	if h.m.OpenFloatNow() != nil {
		t.Fatal("a float waiting on the old server stayed up")
	}
	f := openOverlay(t, h)
	h.update(reconnectedMsg{h.srv})
	if h.m.OpenFloatNow() != f {
		t.Fatal("a float with its tab went with the connection")
	}
}

func TestSpaceFloatEscHidesIfProgramDoesnt(t *testing.T) {
	h := spaceWindow(t, "a1")
	f := openOverlay(t, h)
	cmd := h.press("esc")
	sent := h.srv.take()
	if got := keysTo(sent); !slices.Equal(got, []string{"ov"}) {
		t.Fatalf("esc went to %v, want ov", got)
	}
	if h.m.OpenFloatNow() != f {
		t.Fatal("the window hid it before the program had its chance")
	}
	escTick(t, h, cmd)
	wantNoFloat(t, h, h.srv.take(), "ov", "a1")

	// The program hides itself first: the timer then finds nothing to do.
	h = spaceWindow(t, "a1")
	openOverlay(t, h)
	cmd = h.press("esc")
	h.server(protocol.Message{Type: protocol.TypeSpaceHide, Tab: "ov"})
	wantNoFloat(t, h, h.srv.take(), "ov", "a1")
	escTick(t, h, cmd)
	h.srv.none(t, protocol.TypeShow)
}

// The timer closes only the float esc was pressed in: not one opened since,
// nor the same space opened again.
func TestSpaceFloatEscTickLeavesALaterFloat(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	cmd := h.press("esc")
	h.server(protocol.Message{Type: protocol.TypeSpaceHide, Tab: "ov"})
	h.press("ctrl+shift+d")
	again := h.m.OpenFloatNow()
	if again == nil {
		t.Fatal("the overlay didn't open again")
	}
	escTick(t, h, cmd)
	if h.m.OpenFloatNow() != again {
		t.Fatal("the first esc's timer closed the space opened again")
	}
	// Opened again by its plugin while it's still up.
	cmd = h.press("esc")
	h.server(protocol.Message{Type: protocol.TypeSpace, Tab: "ov"})
	escTick(t, h, cmd)
	if h.m.OpenFloatNow() != again {
		t.Fatal("the timer closed a space its plugin had just opened again")
	}
}

func TestSpaceFloatClickOutsideHides(t *testing.T) {
	h := spaceWindow(t, "a1")
	blk := &testBlock{}
	stand(h, BlockProjects, blk)
	openOverlay(t, h)
	r, ok := h.m.blockRect(BlockProjects)
	if !ok {
		t.Fatal("no column 1")
	}
	h.update(click(r.X+2, r.Y+2))
	wantNoFloat(t, h, h.srv.take(), "ov", "a1")
	wantFocus(t, h, BlockProjects, "a press in column 1")
}

func TestSpaceFloatIsFocusedTab(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	if _, on := h.m.shown(); on != "ov" {
		t.Fatalf("the show focuses %q, want ov", on)
	}
	h.press("ctrl+shift+d") // its own key closes it
	wantNoFloat(t, h, h.srv.take(), "ov", "a1")
	if tabs, on := h.m.shown(); on != "a1" || len(tabs) != 1 {
		t.Fatalf("after closing: %+v on %q, want a1 alone", tabs, on)
	}
}

func TestSpaceFloatClosesWhenTabGoes(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	bring(h)
	wantNoFloat(t, h, h.srv.take(), "ov", "a1")
	wantFocus(t, h, BlockTerminal, "the space tab going")
	if h.m.focused != "a1" {
		t.Fatalf("on %q, want a1", h.m.focused)
	}
}

// A hide or a show for a tab that isn't the open float's changes nothing.
func TestSpaceFloatStrayHideLeavesIt(t *testing.T) {
	h := spaceWindow(t, "a1")
	f := openOverlay(t, h)
	h.server(protocol.Message{Type: protocol.TypeSpaceHide, Tab: "lg"})
	if h.m.OpenFloatNow() != f {
		t.Fatal("a hide for another space closed this one")
	}
	h.srv.none(t, protocol.TypeShow)
}

func TestOpenFloatClosesOther(t *testing.T) {
	h := spaceWindow(t, "a1")
	dummy := &testFloat{name: "global-float", pass: map[string]bool{"ctrl+shift+d": true}}
	h.m.OpenFloat(dummy)
	openOverlay(t, h)
	if dummy.closed != 1 || len(h.m.shell.under) != 0 {
		t.Fatalf("the other float closed %d times, %d under; want only the overlay open", dummy.closed, len(h.m.shell.under))
	}
}

func TestRunCommandOverReturns(t *testing.T) {
	h := spaceWindow(t, "a1")
	record := &testFloat{name: "record"}
	h.m.OpenFloat(record)
	h.m.RunCommandOver("decisions", "decisions.overlay")
	bring(h, overlayOf("ov", "a1"))
	if f := h.m.OpenFloatNow(); f == nil || f.Name() != "space:decisions.overlay" || record.closed != 0 {
		t.Fatalf("open %v, record closed %d times; want the overlay over the record", f, record.closed)
	}
	cmd := h.press("esc")
	escTick(t, h, cmd)
	if h.m.OpenFloatNow() != record || record.closed != 0 {
		t.Fatalf("open %v, want the record back", h.m.OpenFloatNow())
	}
	// Only that one opens over: the next closes the record.
	h.m.RunCommandOver("decisions", "no.such")
	h.m.toggleSpace("decisions.overlay")
	if record.closed != 1 {
		t.Fatal("a space opened later was put over the record")
	}
}

// A command its plugin answers with space/open goes over the float too.
func TestRunCommandOverForAPluginsOwnOpen(t *testing.T) {
	info := *overlayInfo
	info.Commands = append(slices.Clone(info.Commands), protocol.PluginCommand{ID: "decisions.go", Title: "Go", Plugin: "decisions"})
	h := spaceWindow(t, "a1")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &info})
	record := &testFloat{name: "record"}
	h.m.OpenFloat(record)
	h.m.RunCommandOver("decisions", "decisions.go")
	if c := h.srv.last(t, protocol.TypeCommand); c.Name != "decisions.go" {
		t.Fatalf("command %+v", c)
	}
	bring(h, overlayOf("ov", "a1"))
	h.server(protocol.Message{Type: protocol.TypeSpace, Tab: "ov"})
	if h.m.OpenFloatNow() == record || record.closed != 0 {
		t.Fatalf("open %v, record closed %d times; want the overlay over it", h.m.OpenFloatNow(), record.closed)
	}
}

// A plain space covers the terminal area in the frame, its title at the
// left of the top border and how to close it at the right, and it isn't in
// the floating space's row.
func TestPlainSpaceOpensInTheFrame(t *testing.T) {
	h := spaceWindow(t, "a1")
	h.press("ctrl+b", "D")
	bring(h, logOf("lg", "a1"))
	f := h.m.OpenFloatNow()
	if f == nil || f.Name() != "space:decisions.log" {
		t.Fatalf("open float %v, want the log", f)
	}
	term := FloatFrame(Rect{W: h.m.w, H: h.m.h})
	if r := h.m.slotRect(f); r != term {
		t.Fatalf("rect %+v, want the floats' frame %+v", r, term)
	}
	h.server(screenOf("lg", term.H-2, map[int]string{0: "log-first"}))
	rows := strings.Split(h.plain(), "\n")
	top := ansi.Cut(rows[term.Y], term.X, term.X+term.W)
	if !strings.HasPrefix(top, "╭ Decision log ─") || !strings.HasSuffix(top, "──╮") {
		t.Fatalf("top border %q", top)
	}
	if got := ansi.Cut(rows[term.Y+1], term.X+1, term.X+10); got != "log-first" {
		t.Fatalf("first row %q, want the program's", got)
	}
	if space := h.m.FloatingSpaceTabs(); len(space) != 0 {
		t.Fatalf("the floating space's row lists %+v", space)
	}
	h.press("ctrl+b", "D")
	if h.m.OpenFloatNow() != nil {
		t.Fatal("its key didn't close it")
	}
}

// Copy mode, scrolling back and the line numbers work on the float.
func TestSpaceFloatCopyScrollAndGutter(t *testing.T) {
	h := spaceWindow(t, "a1")
	h.m.set.LineNumbers = "always"
	openOverlay(t, h)
	g := h.m.gutterFor(100, 30)
	if show, _ := h.m.shown(); show[1] != (protocol.ShownTab{Tab: "ov", Cols: 100 - g, Rows: 30}) {
		t.Fatalf("shown %+v, want ov less the %d columns of line numbers", show, g)
	}
	msg := screenOf("ov", 30, map[int]string{0: "first", 29: "last"})
	msg.History = 50
	h.server(msg)
	in := h.m.openTabFloat().Inner(h.m)
	h.update(wheel(true, in.X+5, in.Y+3))
	if !h.m.scroll.on || h.m.scroll.tab != "ov" {
		t.Fatalf("the wheel scrolled %q (on %v), want ov", h.m.scroll.tab, h.m.scroll.on)
	}
	h.m.toLive()
	h.m.startCopy()
	if h.m.copy == nil || h.m.scroll.tab != "ov" {
		t.Fatal("copy mode didn't start on the float")
	}
	// Closing the float ends copy mode with it.
	h.m.CloseFloat()
	if h.m.copy != nil || h.m.mode != modeTab {
		t.Fatal("copy mode outlived the float")
	}
}

// A tab arriving that takes the window (a new tab, a goto) closes the
// float and stays on the new tab.
func TestMovingTheWindowDropsASpaceFloat(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "b3", Focused: "b3", Rows: 1, Lines: map[int]string{}})
	if h.m.focused != "b3" {
		t.Fatalf("on %q, want b3", h.m.focused)
	}
	wantNoFloat(t, h, h.srv.take(), "ov", "b3")
}

func TestSpaceOwner(t *testing.T) {
	// The open session.
	h := spaceWindow(t, "a1")
	if o := h.m.spaceOwner(); o != "a1" {
		t.Fatalf("owner %q, want a1", o)
	}
	// Nothing open in an empty project: the top harness.
	h = spaceWindow(t, "b1")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pc"})
	if !h.m.nothingOpen() {
		t.Fatal("something is open")
	}
	if o := h.m.spaceOwner(); o != "h" {
		t.Fatalf("owner %q, want the harness", o)
	}
	// No tab to show at all, in a project with a main agent: that.
	h.m.focused, h.m.project = "", "pa"
	if o := h.m.spaceOwner(); o != "am" {
		t.Fatalf("owner %q, want the project's main agent", o)
	}
	// Nothing anywhere.
	h = start(t, testSettings(t), 120, 30, nil)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: overlayInfo})
	h.press("ctrl+shift+d")
	if h.m.OpenFloatNow() != nil || h.m.notice != "Nothing is open yet, so there's nowhere to open this." {
		t.Fatalf("float %v, notice %q", h.m.OpenFloatNow(), h.m.notice)
	}
}

// Over an empty project the float's show has no tab under it, so the
// server leaves the window's project alone, and so does the show after it
// closes: naming the tab left behind would take the window to its project.
func TestSpaceFloatOverAnEmptyProjectStaysThere(t *testing.T) {
	h := spaceWindow(t, "b1")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pc"})
	h.srv.take()
	h.press("ctrl+shift+d")
	bring(h, overlayOf("ov", "h"))
	show := h.srv.last(t, protocol.TypeShow)
	if show.Focused != "ov" || len(show.Shown) != 2 || show.Shown[0] != (protocol.ShownTab{}) {
		t.Fatalf("show %+v, want nothing under ov", show)
	}
	if to := keyTo(t, h); to != "ov" {
		t.Fatalf("a key went to %q, want ov", to)
	}
	h.press("ctrl+shift+d")
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "" || len(show.Shown) != 0 {
		t.Fatalf("show after closing %+v, want nothing", show)
	}
	// Going back to the tab left behind still shows it.
	h.m.SelectTab("b1")
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "b1" {
		t.Fatalf("show %+v, want b1", show)
	}
}

// With no tab at all in the terminal, the float's tab still shows.
func TestTabFloatShownWithNoSessionOpen(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, nil)
	f := &testTabFloat{testFloat: testFloat{name: "global-float"}, tab: "h", inner: Rect{X: 3, Y: 3, W: 90, H: 30}}
	h.m.OpenFloat(f)
	show := h.srv.last(t, protocol.TypeShow)
	want := []protocol.ShownTab{{}, {Tab: "h", Cols: 90, Rows: 30}}
	if show.Focused != "h" || !slices.Equal(show.Shown, want) {
		t.Fatalf("show %+v, want %+v on h", show, want)
	}
}

// Opening a new tab from a space float closes it and asks for the tab.
func TestNewTabFromASpaceFloat(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	h.press("ctrl+b", "t")
	sent := h.srv.take()
	if n := newIn(t, sent); n.FloatOf != "" {
		t.Fatalf("new %+v, want a new tab", n)
	}
	wantNoFloat(t, h, sent, "ov", "a1")
}

// The bottom bar offers the space's own key while it's up.
func TestSpaceFloatHints(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	if row := drawnHints(h); !strings.HasPrefix(ansi.Strip(row), "^⇧d close · ") {
		t.Fatalf("hints %q", ansi.Strip(row))
	}
	h.clicked(0, h.m.shellLayout().Bar.Y)
	if h.m.OpenFloatNow() != nil {
		t.Fatal("clicking the hint didn't close it")
	}
}

// Copy mode in the session ends as a float opens, or the float's keys
// would move its cursor.
func TestOpeningAFloatEndsCopyMode(t *testing.T) {
	h := shellHarness(t)
	h.server(screenOf("a", 48, map[int]string{0: "one"}))
	h.m.startCopy()
	if h.m.mode != modeCopy {
		t.Fatal("copy mode didn't start")
	}
	f := &testFloat{name: "f"}
	h.m.OpenFloat(f)
	h.press("j")
	if h.m.copy != nil || !slices.Equal(f.keys, []string{"j"}) {
		t.Fatalf("the float got %v, copy mode on: %v", f.keys, h.m.copy != nil)
	}
}

// A float on the very tab focus was left on gets its keys, though the
// terminal has nothing open.
func TestTabFloatOnTheTabLeftBehindGetsKeys(t *testing.T) {
	h := spaceWindow(t, "b1")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pc"})
	h.m.OpenFloat(&spaceFloat{tab: "b1", space: "x", kind: spacePlain})
	if h.m.OpenFloatNow() == nil {
		t.Fatal("the float isn't open")
	}
	if to := keyTo(t, h); to != "b1" {
		t.Fatalf("a key went to %q, want b1", to)
	}
}

// moveTo has the server say the window is in project.
func moveTo(h *harness, project string, extra ...protocol.TabInfo) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(listTabs), extra...), Projects: listProjects, Project: project})
}

// wantNotPulledTo checks no show among sent focuses a tab, which would take
// the window to that tab's project.
func wantNotPulledTo(t *testing.T, sent []protocol.Message) {
	t.Helper()
	for _, m := range sent {
		if m.Type == protocol.TypeShow && m.Focused != "" {
			t.Fatalf("show %+v would move the window back", m)
		}
	}
}

// Picking a project with no tabs from over a popover closes it first, and
// the window stays in the project picked.
func TestPickingAnEmptyProjectDropsAFloat(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	h.press("ctrl+b", "o")
	i := slices.IndexFunc(h.m.picker.rows, func(r pickRow) bool { return r.project == "pc" })
	h.m.pickProject(i)
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s is still open", f.Name())
	}
	sent := h.srv.take()
	if last := sent[len(sent)-1]; last.Type != protocol.TypeProject || last.Project != "pc" {
		t.Fatalf("sent %+v, want the project last", sent)
	}
	moveTo(h, "pc", overlayOf("ov", "a1"))
	wantNotPulledTo(t, h.srv.take())
}

// The same when the server moves the window itself to one (for a project
// with tabs, see TestFloatWaitsForTheTabTheServerGoesTo).
func TestServerMovingToAnEmptyProjectDropsAFloat(t *testing.T) {
	h := spaceWindow(t, "a1")
	openOverlay(t, h)
	moveTo(h, "pc", overlayOf("ov", "a1"))
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s is still open", f.Name())
	}
	wantShows(t, h, "at the list", ":")
	wantKeyTo(t, h, "at the list", "")
}

// From a float over an empty project, going to the tab focus was left on
// closes the float and shows the tab, though focus doesn't change.
func TestGoingToTheTabLeftBehindDropsAFloat(t *testing.T) {
	over := func() *harness {
		h := spaceWindow(t, "b1")
		moveTo(h, "pc")
		h.press("ctrl+shift+d")
		bring(h, overlayOf("ov", "h"))
		if spaceUp(h) != "ov" {
			t.Fatal("the overlay isn't open")
		}
		h.srv.take()
		return h
	}
	h := over()
	h.m.focusAsInput("b1")
	wantNoFloat(t, h, h.srv.take(), "ov", "b1")

	h = over()
	moveTo(h, "pb", overlayOf("ov", "h")) // the server moves it there
	wantShows(t, h, "at the list")
	land(h, "b1")
	wantNoFloat(t, h, h.srv.take(), "ov", "b1")
}

// A float that itself takes the window into its tab's project (another
// project's harness, say) stays up as the window arrives.
func TestFloatStaysWhenTheWindowFollowsIt(t *testing.T) {
	h := spaceWindow(t, "b1")
	f := &testTabFloat{testFloat: testFloat{name: "project-float"}, tab: "am", inner: Rect{X: 80, Y: 5, W: 50, H: 20}}
	h.m.OpenFloat(f)
	moveTo(h, "pa")
	if h.m.OpenFloatNow() != f || f.closed != 0 {
		t.Fatalf("open %v, closed %d times; want the harness still up", h.m.OpenFloatNow(), f.closed)
	}
	// And a space of a tab there, still being made.
	h = spaceWindow(t, "b1")
	h.m.focusAsInput("a1")
	h.press("ctrl+shift+d")
	moveTo(h, "pa")
	if h.m.OpenFloatNow() == nil {
		t.Fatal("a space opened just before the server moved the window closed")
	}
}

// With Everything picked the terminal shows the tab left behind again, so
// the server is told.
func TestEverythingShowsTheTabLeftBehind(t *testing.T) {
	h := spaceWindow(t, "b1")
	moveTo(h, "pc")
	h.press("ctrl+shift+d")
	bring(h, overlayOf("ov", "h"))
	h.press("ctrl+shift+d")
	h.srv.take()
	h.m.SelectEverything()
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "b1" {
		t.Fatalf("show %+v, want b1", show)
	}
}

// RunCommandOver counts for its own command only.
func TestRunCommandOverEndsWithItsCommand(t *testing.T) {
	info := *overlayInfo
	info.Commands = append(slices.Clone(info.Commands), protocol.PluginCommand{ID: "decisions.go", Title: "Go", Plugin: "decisions"})
	h := spaceWindow(t, "a1")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &info})
	record := &testFloat{name: "record", pass: map[string]bool{"ctrl+shift+d": true}}
	h.m.OpenFloat(record)
	h.m.RunCommandOver("decisions", "decisions.go") // opens nothing
	h.press("ctrl+shift+d")
	if record.closed != 1 || h.m.openSpaceFloat() == nil {
		t.Fatalf("record closed %d times; want the overlay in its place", record.closed)
	}

	h = start(t, testSettings(t), 120, 30, nil) // no tab to own a space
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: overlayInfo})
	h.m.OpenFloat(&testFloat{name: "record"})
	h.m.RunCommandOver("decisions", "decisions.overlay")
	if h.m.notice != spaceNowhere || h.m.spaceOver != nil {
		t.Fatalf("notice %q, over %v; want it forgotten", h.m.notice, h.m.spaceOver)
	}
}

// A command run over a float that opens nothing lets go of that float after
// a while, or once it closes, so a space its plugin opens later takes the
// float's place. Within that time the space goes over it.
func TestRunCommandOverLetsGoOfTheFloat(t *testing.T) {
	info := *overlayInfo
	info.Commands = append(slices.Clone(info.Commands), protocol.PluginCommand{ID: "decisions.go", Title: "Go", Plugin: "decisions"})
	over := func() (*harness, *testFloat) {
		h := spaceWindow(t, "a1")
		h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &info})
		bring(h, overlayOf("ov", "a1"))
		record := &testFloat{name: "record"}
		h.m.OpenFloat(record)
		return h, record
	}
	asks := protocol.Message{Type: protocol.TypeSpace, Tab: "ov"}

	h, record := over()
	if h.m.RunCommandOver("decisions", "decisions.go") == nil {
		t.Fatal("nothing times the command")
	}
	first := spaceOverMsg{h.m.overSeq}
	h.m.RunCommandOver("decisions", "decisions.go")
	h.update(first) // the second command's time isn't up
	h.server(asks)
	if record.closed != 0 || spaceUp(h) != "ov" {
		t.Fatalf("record closed %d times, %q up; want ov over it", record.closed, spaceUp(h))
	}

	h, record = over()
	h.m.RunCommandOver("decisions", "decisions.go")
	h.update(spaceOverMsg{h.m.overSeq})
	h.server(asks)
	if record.closed != 1 || spaceUp(h) != "ov" {
		t.Fatalf("record closed %d times, %q up; want ov in its place", record.closed, spaceUp(h))
	}

	h, record = over()
	h.m.RunCommandOver("decisions", "decisions.go")
	h.m.CloseFloat()
	h.m.OpenFloat(record) // the same one, opened again
	h.server(asks)
	if record.closed != 2 || spaceUp(h) != "ov" {
		t.Fatalf("record closed %d times, %q up; want ov in its place", record.closed, spaceUp(h))
	}
}

// A space still being made closes when the tab it's for goes.
func TestSpaceFloatClosesWhenItsOwnerGoes(t *testing.T) {
	h := spaceWindow(t, "b1")
	moveTo(h, "pc")
	h.press("ctrl+shift+d") // the harness's, as nothing is open
	without := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == "h" })
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: without, Projects: listProjects, Project: "pc"})
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s still waits for a tab that can't come", f.Name())
	}
}

// A file opened from the links of a harness in a float goes over the float, and
// closing it goes back to that tab of it, whoever opens it: its plugin, or A's
// own key. The next one takes its place.
func TestFileFromAHarnessesLinksGoesBackToIt(t *testing.T) {
	for name, c := range map[string]struct {
		key, harness string
		scope        FloatScope
	}{
		"the main harness": {"ctrl+space", "h", GlobalFloat},
		"a project's":      {`ctrl+\`, "am", ProjectFloat},
	} {
		t.Run(name, func(t *testing.T) {
			h := listWindow(t, "a1")
			if c.scope == GlobalFloat {
				openHarness(t, h, "h", c.key)
			} else {
				h.press(c.key)
			}
			bring(h, logOf("lg", c.harness), logOf("lh", c.harness), logOf("la", "a1"))
			if f := h.m.openScope(); f == nil || f.tab != c.harness {
				t.Fatalf("the float is %+v", f)
			}
			for _, id := range []string{"lg", "lh"} {
				h.server(protocol.Message{Type: protocol.TypeSpace, Tab: id})
				if f := h.m.openSpaceFloat(); f == nil || f.tab != id {
					t.Fatalf("%s didn't open: %T", id, h.m.shell.float)
				}
			}
			h.server(protocol.Message{Type: protocol.TypeSpaceHide, Tab: "lh"})
			if scope, on, ok := h.m.ScopeOpen(); !ok || scope != c.scope || on != "harness" {
				t.Errorf("closing it went to %v %q %v", scope, on, ok)
			}
			wantKeyTo(t, h, "back", c.harness)
			h.m.openSpaceOf("a1", "decisions.log")
			h.m.CloseFloat()
			if _, _, ok := h.m.ScopeOpen(); !ok {
				t.Error("closing the one A opened left the float")
			}
		})
	}
}
