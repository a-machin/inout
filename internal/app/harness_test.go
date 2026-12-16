package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// harnessUp is the open float when it shows a harness, nil when none does.
func harnessUp(h *harness) *scopeFloat {
	if f := h.m.openScope(); f != nil && f.on == "harness" {
		return f
	}
	return nil
}

// openHarness presses keys, which ask for a harness, and has the server
// answer that it is tab.
func openHarness(t *testing.T, h *harness, tab string, keys ...string) *scopeFloat {
	t.Helper()
	ask := askedHarness(t, h, keys...)
	if ask.ID == "" {
		t.Fatalf("the harness message has no id: %+v", ask)
	}
	answerHarness(h, ask, tab)
	f := harnessUp(h)
	if f == nil || f.Tab() != tab {
		t.Fatalf("open float %+v, want the harness on %s", h.m.OpenFloatNow(), tab)
	}
	return f
}

// answerHarness is the server's answer to ask: the harness is tab.
func answerHarness(h *harness, ask protocol.Message, tab string) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: tab})
}

// askedHarness presses keys and gives the harness message they sent.
func askedHarness(t *testing.T, h *harness, keys ...string) protocol.Message {
	t.Helper()
	h.srv.take()
	h.press(keys...)
	return h.srv.last(t, protocol.TypeHarness)
}

// mainWindow is a window in project on the shell sh, with SD-616's main
// agent (tab main) named planner.
func mainWindow(t *testing.T, project string) *harness {
	t.Helper()
	tabs := slices.Clone(treeTabs)
	for i := range tabs {
		if tabs[i].ID == "main" {
			tabs[i].Name = "planner"
		}
	}
	return treeWindow(t, Options{}, project, "sh", tabs)
}

// wantHarness checks which float is open, by name, "" for none.
func wantHarness(t *testing.T, h *harness, when, name string) {
	t.Helper()
	got := ""
	if f := h.m.OpenFloatNow(); f != nil {
		got = f.Name()
	}
	if got != name {
		t.Fatalf("%s: %q is open, want %q", when, got, name)
	}
}

// harnessTitle is the row the open harness's title is on: its top border.
func harnessTitle(h *harness) string {
	return strings.Split(h.plain(), "\n")[h.m.slotRect(harnessUp(h)).Y]
}

// harnessState lists listTabs again with tab id's Claude in state.
func harnessState(h *harness, id, state string) {
	h.t.Helper()
	tabs := slices.Clone(listTabs)
	for i := range tabs {
		if tabs[i].ID == id {
			tabs[i].State = state
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: h.m.project})
}

// clocked gives h a clock that only moves when the test moves it.
func clocked(h *harness) *time.Time {
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	h.m.now = func() time.Time { return now }
	return &now
}

func TestMainHarnessOpens(t *testing.T) {
	h := listWindow(t, "a1")
	ask := askedHarness(t, h, "ctrl+space")
	if ask.Project != "" {
		t.Fatalf("asked for project %q, want the main harness", ask.Project)
	}
	// It's up at once, saying it's starting, and nothing is shown as it yet.
	wantHarness(t, h, "before the answer", "global-float")
	if !strings.Contains(h.plain(), harnessStarting) {
		t.Fatalf("no line while the harness starts:\n%s", h.plain())
	}
	if got := showsIn(h.srv.take()); len(got) != 0 {
		t.Fatalf("sent shows %q before the server answered", got)
	}
	answerHarness(h, ask, "h")
	wantShows(t, h, "at the answer", "a1+h:h")
	wantHarness(t, h, "at the answer", "global-float")
	f := harnessUp(h)
	if got, want := h.m.slotRect(f), FloatFrame(Rect{W: 200, H: 50}); got != want {
		t.Errorf("the harness is at %+v, want %+v", got, want)
	}
	if !f.Dims() {
		t.Error("the harness doesn't dim what's under it")
	}
	title := harnessTitle(h)
	if !strings.Contains(title, "╭ Global › Main harness ──") {
		t.Errorf("title row %q", title)
	}
	h.server(screenOf("h", 46, map[int]string{0: "harness first"}))
	p := h.plain()
	if !strings.Contains(p, "harness first") || strings.Contains(p, harnessStarting) {
		t.Errorf("the harness's screen isn't in the float:\n%s", p)
	}
}

func TestHarnessSameKeyCloses(t *testing.T) {
	for _, c := range []struct {
		keys []string
		tab  string
	}{
		{[]string{"ctrl+space"}, "h"},
		{[]string{"ctrl+b", "space"}, "h"},
	} {
		h := listWindow(t, "a1")
		openHarness(t, h, c.tab, c.keys...)
		h.srv.take()
		h.press(c.keys...)
		wantHarness(t, h, strings.Join(c.keys, " ")+" again", "")
		sent := h.srv.take()
		if slices.ContainsFunc(sent, func(m protocol.Message) bool { return m.Type == protocol.TypeHarness }) {
			t.Errorf("%v again asked for a harness", c.keys)
		}
		if got := showsIn(sent); !slices.Equal(got, []string{"a1:a1"}) {
			t.Errorf("%v again sent shows %q, want a1 alone", c.keys, got)
		}
		wantKeyTo(t, h, "closed", "a1")
	}
}

// The main harness comes up over the project's, which is in the main area. The
// project's key then only puts it away, and the next press goes back.
func TestHarnessOverTheProjects(t *testing.T) {
	h := listWindow(t, "a1")
	h.press("ctrl+shift+s")
	openHarness(t, h, "h", "ctrl+space")
	h.press("ctrl+shift+s")
	wantHarness(t, h, "ctrl+shift+s from the main one", "")
	wantKeyTo(t, h, "ctrl+shift+s from the main one", "am")
	h.press("ctrl+shift+s")
	wantKeyTo(t, h, "and again", "a1")
}

// An answer to the main harness A left for the project's shows nothing.
func TestHarnessLeftBeforeTheAnswer(t *testing.T) {
	h := listWindow(t, "a1")
	ask := askedHarness(t, h, "ctrl+space")
	h.press("ctrl+shift+s")
	h.srv.take()
	answerHarness(h, ask, "h")
	wantHarness(t, h, "at the answer", "")
	wantShows(t, h, "at the answer", "am:am") // the server counted h as shown
}

// From the top level, the project highlighted in column 1 is the one whose
// harness opens.
func TestHarnessTopLevelHighlighted(t *testing.T) {
	h := listWindow(t, "l1")
	h.press("ctrl+shift+h", "ctrl+shift+h", "j", "j") // the heading, then Alpha
	h.follow(listTabs)
	if s := h.m.Selection(); s.Project != "pa" {
		t.Fatalf("j j from the top level: %+v, want Alpha", s)
	}
	h.press("ctrl+shift+s")
	h.follow(listTabs)
	wantOn(t, h, "pa", "am", "ctrl+shift+s with Alpha highlighted")
}

// At the top level ctrl+shift+s only says there's no project harness, and puts
// an open main harness away.
func TestHarnessTopLevelNone(t *testing.T) {
	h := listWindow(t, "l1")
	for _, keys := range [][]string{{"ctrl+shift+s"}, {"ctrl+b", "S"}} {
		h.srv.take()
		h.press(keys...)
		h.srv.none(t, protocol.TypeHarness)
		wantHarness(t, h, "at the top level", "")
		if !strings.Contains(h.plain(), "The top level has no project harness") {
			t.Fatalf("%v gave no notice:\n%s", keys, h.plain())
		}
	}
	openHarness(t, h, "h", "ctrl+space")
	h.press("ctrl+shift+s")
	wantHarness(t, h, "over the main harness", "")
	if h.m.notice != "The top level has no project harness" {
		t.Fatalf("over the main harness the notice is %q", h.m.notice)
	}
}

func TestHarnessFloatKeysGoToHarness(t *testing.T) {
	h := listWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+space")
	h.srv.take()
	h.press("j", "esc", "ctrl+shift+j", "ctrl+shift+k", "ctrl+shift+l", "ctrl+b", `ctrl+\`)
	h.update(tea.PasteMsg{Content: "pasted"})
	sent := h.srv.take()
	if got := strings.Join(keysTo(sent), ","); got != "h,h,h,h,h,h" {
		t.Errorf("the keys went to %q, want all six to h", got)
	}
	if paste := sent[len(sent)-1]; paste.Type != protocol.TypePaste || paste.Tab != "h" {
		t.Errorf("the paste sent %+v, want it to h", paste)
	}
	wantHarness(t, h, "after them", "global-float")
}

func TestHarnessCtrlShiftHFocusesList(t *testing.T) {
	for _, key := range []string{"ctrl+shift+h", "ctrl+shift+left"} {
		h := listWindow(t, "a1")
		openHarness(t, h, "h", "ctrl+space")
		h.srv.take()
		h.press(key)
		wantHarness(t, h, key, "")
		wantFocus(t, h, BlockList, key+" from the harness")
		wantShows(t, h, key, "a1:a1")
	}
}

func TestHarnessTogglePendingCancels(t *testing.T) {
	h := listWindow(t, "a1")
	ask := askedHarness(t, h, "ctrl+space")
	h.press("ctrl+space")
	wantHarness(t, h, "the second press", "")
	h.srv.take()
	answerHarness(h, ask, "h")
	wantHarness(t, h, "the late answer", "")
	wantShows(t, h, "the late answer", "a1:a1") // the server counted it as shown
}

func TestHarnessRefusedCloses(t *testing.T) {
	h := listWindow(t, "a1")
	ask := askedHarness(t, h, "ctrl+space")
	h.press("x")
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "the harness couldn't be opened"})
	wantHarness(t, h, "refused", "")
	if !strings.Contains(h.plain(), "the harness couldn't be opened") {
		t.Fatalf("the bottom bar doesn't say why:\n%s", h.plain())
	}
	h.srv.none(t, protocol.TypeKey) // nor does the session get what was typed
}

func TestHarnessRectSmallWindow(t *testing.T) {
	h := listWindow(t, "a1")
	h.update(tea.WindowSizeMsg{Width: 90, Height: 20})
	f := openHarness(t, h, "h", "ctrl+space")
	r := h.m.slotRect(f)
	if r.X < 0 || r.Y < 0 || r.X+r.W > 90 || r.Y+r.H > 20 || r.W < 80 || r.H < 15 {
		t.Fatalf("at 90x20 the harness is at %+v", r)
	}
}

// The harness has the keys without moving the window from its project, and
// its tab is sized to the inside of the float.
func TestHarnessIsFocusedTab(t *testing.T) {
	h := listWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+space")
	shown, focused := h.m.shown()
	if focused != "h" || len(shown) != 2 || shown[0].Tab != "a1" || shown[1].Tab != "h" {
		t.Fatalf("shown %+v focused %q, want a1 then h, on h", shown, focused)
	}
	if s := h.m.Selection(); s.Project != "pa" || s.Tab != "a1" {
		t.Fatalf("selection %+v, want still a1 in Alpha", s)
	}
}

// With no session open the harness still opens, and the server isn't told
// the window is on it.
func TestHarnessWithNoSessionOpen(t *testing.T) {
	h := listWindow(t, "b1")
	moveTo(h, "pc") // Gamma is empty
	h.srv.take()
	openHarness(t, h, "h", "ctrl+space")
	wantShows(t, h, "opening it", "-+h:h")
}

// OpenScope leaves the tab it's asked for up when it's there already.
func TestOpenScopeTwice(t *testing.T) {
	h := listWindow(t, "a1")
	f := openHarness(t, h, "h", "ctrl+space")
	h.srv.take()
	h.m.OpenScope(GlobalFloat, "harness")
	h.srv.none(t, protocol.TypeHarness)
	if harnessUp(h) != f {
		t.Fatalf("open %v, want the same harness", h.m.OpenFloatNow())
	}
}

func TestHarnessClosesWhenItsTabGoes(t *testing.T) {
	for _, c := range []struct{ tab, key string }{{"h", "ctrl+space"}} {
		h := listWindow(t, "a1")
		openHarness(t, h, c.tab, c.key)
		h.srv.take()
		without := slices.DeleteFunc(slices.Clone(listTabs), func(t protocol.TabInfo) bool { return t.ID == c.tab })
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: without, Projects: listProjects, Project: "pa"})
		wantHarness(t, h, c.tab+" gone", "")
		wantShows(t, h, c.tab+" gone", "a1:a1")
		wantKeyTo(t, h, c.tab+" gone", "a1")
	}
}

// The floating space and a harness never show together.
func TestHarnessAndFloatTakeTurns(t *testing.T) {
	h := listWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+space")
	h.m.toggleFloatSpace()
	if harnessUp(h) != nil || !spaceShown(h) {
		t.Fatalf("harness %v, floating space %v", harnessUp(h), spaceShown(h))
	}
	openHarness(t, h, "h", "ctrl+space")
	if spaceShown(h) {
		t.Fatal("the floating space is still up under the harness")
	}
}

// A floating space the window has no room for leaves the harness up.
func TestFloatTooSmallLeavesTheHarness(t *testing.T) {
	h := treeWindow(t, Options{}, "sd-616", "1b1", treeTabs)
	h.update(tea.WindowSizeMsg{Width: 120, Height: 7})
	openHarness(t, h, "h", "ctrl+space")
	if h.m.floatSpaceFits() {
		t.Fatal("want no room for the floating space")
	}
	h.srv.take()
	h.m.toggleFloatSpace()
	wantHarness(t, h, "the floating space", "global-float")
	if h.m.notice != "The window is too small for the floating space" {
		t.Errorf("notice %q", h.m.notice)
	}
	h.srv.none(t, protocol.TypeShow)
}

// A new tab opened from the harness closes it first, so the server opens it
// beside the tab under it rather than after the harness.
func TestNewTabFromTheHarness(t *testing.T) {
	h := listWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+space")
	h.srv.take()
	h.press("ctrl+b", "t")
	sent := h.srv.take()
	if len(sent) != 2 || sent[0].Type != protocol.TypeShow || sent[0].Focused != "a1" || sent[1].Type != protocol.TypeNew || sent[1].Kind != "shell" {
		t.Fatalf("sent %+v, want a1 shown and then the new tab", sent)
	}
	wantHarness(t, h, "a new tab", "")
}

// The columns' edges show round the harness: a press there closes it and
// goes to the row.
func TestClickBesideTheHarness(t *testing.T) {
	h := listWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+space")
	h.clicked(50, 20)
	wantHarness(t, h, "a click inside", "global-float")
	h.clicked(1, 9) // Beta's row in column 1
	h.follow(listTabs)
	wantHarness(t, h, "a click on Beta", "")
	wantOn(t, h, "pb", "b3", "a click on Beta")
}

// Column 1's ✳ Harness row is marked while the main harness is up only.
func TestHarnessRowIsOpen(t *testing.T) {
	h := listWindow(t, "a1")
	if h.m.col1Rows()[0].Open {
		t.Fatal("✳ Harness is marked open with nothing up")
	}
	h.press("ctrl+shift+s")
	if h.m.col1Rows()[0].Open {
		t.Fatal("✳ Harness is marked open for a project's")
	}
	openHarness(t, h, "h", "ctrl+space")
	if !h.m.col1Rows()[0].Open {
		t.Fatal("✳ Harness isn't marked open")
	}
}

func TestTopHarnessID(t *testing.T) {
	if id := listWindow(t, "a1").m.topHarnessID(); id != "h" {
		t.Errorf("the main harness is %q, want h", id)
	}
	if id := shellHarness(t).m.topHarnessID(); id != "" {
		t.Errorf("with none it's %q", id)
	}
}

// mainScreen and sessionScreen are what the golden's harness and the session
// under it show.
var mainScreen = []string{
	"> what's everyone waiting on?",
	"",
	"⏺ Two sessions need you:",
	"",
	"  - R1 release.sh (paas-code-dev catch-up) can't find the release tag.",
	"  - 5J1 Esc back to Claude (Decisions revamp) wants to run make test.",
	"",
	"  Eleven others are working and don't need anything.",
	"",
	"> tell R1 the tag is v2.4.1",
	"",
	"⏺ Sent. It has picked the release up again.",
	"",
	"────────────────────────────────────────",
	"> ",
	"────────────────────────────────────────",
}

var sessionScreen = []string{
	"> send the ready answers with s",
	"",
	"⏺ I'll write the failing test first.",
	"",
	"⏺ Update(pane/send_test.go)",
	"  ⎿ Added 24 lines",
}

// fillScreen sends tab's screen, rows tall, with text at its top.
func fillScreen(h *harness, tab string, rows int, text []string) {
	h.t.Helper()
	lines := map[int]string{}
	for i, l := range text {
		lines[i] = l
	}
	h.server(screenOf(tab, rows, lines))
}

func TestHarnessGoldens(t *testing.T) {
	onSession := func(t *testing.T, tab string) *harness {
		h := s01Window(t, tab)
		_, rows := h.m.tabArea()
		fillScreen(h, tab, rows, sessionScreen)
		return h
	}
	open := func(t *testing.T, h *harness, tab, key string, text []string) {
		f := openHarness(t, h, tab, key)
		fillScreen(h, tab, f.Inner(h.m).H, text)
	}
	check := func(t *testing.T, h *harness, name string) {
		golden(t, h, name)
		// The goldens are plain text, so colour is checked here: the float's
		// border is blue and what's behind is dimmed.
		buf := screenOfView(h)
		r := h.m.slotRect(harnessUp(h))
		wantCell(t, buf, "the harness's corner", r.X, r.Y, focusBorder, nil)
		behind := buf.CellAt(199, 10).Style.Fg
		h.m.CloseFloat()
		if sameColour(behind, screenOfView(h).CellAt(199, 10).Style.Fg) {
			t.Error("the terminal behind isn't dimmed")
		}
	}
	t.Run("float-harness-main", func(t *testing.T) {
		h := onSession(t, "1a1")
		open(t, h, "h", "ctrl+space", mainScreen)
		check(t, h, "float-harness-main")
	})
}

// What's typed, pasted and clicked as a harness starts is never the
// block's it was opened from.
func TestStartingHarnessKeepsKeysFromTheList(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.Focus(BlockList)
	h.plain()
	cur := h.m.shell.list.on
	ask := askedHarness(t, h, "ctrl+space")
	h.press("j", "x", "r", "2", "enter")
	h.update(tea.PasteMsg{Content: "pasted"})
	h.clicked(50, 20)
	if sent := h.srv.take(); len(sent) != 0 {
		t.Fatalf("sent %+v while the harness starts", sent)
	}
	if h.m.focused != "a1" || h.m.mode != modeTab || h.m.shell.list.on != cur {
		t.Fatalf("on %q in mode %v, the list on %+v: the list had the keys", h.m.focused, h.m.mode, h.m.shell.list.on)
	}
	answerHarness(h, ask, "h")
	sent := h.srv.take()
	if got := strings.Join(keysTo(sent), ","); got != "h,h,h,h,h" {
		t.Errorf("the keys went to %q, want all five to h", got)
	}
	if last := sent[len(sent)-1]; last.Type != protocol.TypePaste || last.Tab != "h" || last.Text != "pasted" {
		t.Errorf("last sent %+v, want the paste", last)
	}
	h.press("ctrl+space")
	wantFocus(t, h, BlockList, "closing it")
}

// Nor the box a project is being renamed in, which is as it was after.
func TestStartingHarnessKeepsKeysFromARename(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.Focus(BlockProjects)
	h.press("r")
	b := h.m.shell.projects
	if b.edit == nil {
		t.Fatal("r opened no box")
	}
	ask := askedHarness(t, h, "ctrl+space")
	h.press("x", "enter", "esc")
	h.update(tea.PasteMsg{Content: "pasted"})
	h.clicked(50, 20)
	if sent := h.srv.take(); len(sent) != 0 {
		t.Fatalf("sent %+v while the harness starts", sent)
	}
	answerHarness(h, ask, "h")
	if got := strings.Join(keysTo(h.srv.take()), ","); got != "h,h,h" {
		t.Errorf("the keys went to %q, want all three to h", got)
	}
	h.press("ctrl+space")
	if b.edit == nil || b.edit.box.Value() != "Alpha" {
		t.Fatalf("the box holds %+v, want Alpha", b.edit)
	}
	wantFocus(t, h, BlockProjects, "closing it")
}

// The terminal says keys go to its program only while they do.
func TestTerminalNoteGoesUnderAFloat(t *testing.T) {
	h := listWindow(t, "a1")
	if !strings.Contains(h.plain(), termFocusNote) {
		t.Fatal("the terminal doesn't say keys go to it")
	}
	h.m.OpenFloat(&testFloat{name: "f"})
	if strings.Contains(h.plain(), termFocusNote) {
		t.Fatal("the terminal says keys go to it under a float")
	}
	h.m.CloseFloat()
	if !strings.Contains(h.plain(), termFocusNote) {
		t.Fatal("the note didn't come back")
	}
}
