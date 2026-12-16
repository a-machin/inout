package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// harnessUp is the open harness float, nil when none is.
func harnessUp(h *harness) *harnessFloat { return h.m.openHarnessFloat() }

// openHarness presses keys, which ask for a harness, and has the server
// answer that it is tab.
func openHarness(t *testing.T, h *harness, tab string, keys ...string) *harnessFloat {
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
	wantHarness(t, h, "before the answer", "harness:main")
	if !strings.Contains(h.plain(), harnessStarting) {
		t.Fatalf("no line while the harness starts:\n%s", h.plain())
	}
	if got := showsIn(h.srv.take()); len(got) != 0 {
		t.Fatalf("sent shows %q before the server answered", got)
	}
	answerHarness(h, ask, "h")
	wantShows(t, h, "at the answer", "a1+h:h")
	wantHarness(t, h, "at the answer", "harness:main")
	f := harnessUp(h)
	if got, want := h.m.slotRect(f), FloatHarness(Rect{W: 200, H: 50}); got != want {
		t.Errorf("the harness is at %+v, want %+v", got, want)
	}
	if !f.Dims() {
		t.Error("the harness doesn't dim what's under it")
	}
	title := harnessTitle(h)
	if !strings.Contains(title, "╭ ✳ Harness ─") || !strings.Contains(title, "─ keys go to the harness · ^space close ╮") {
		t.Errorf("title row %q", title)
	}
	h.server(screenOf("h", 46, map[int]string{0: "harness first"}))
	p := h.plain()
	if !strings.Contains(p, "harness first") || strings.Contains(p, harnessStarting) {
		t.Errorf("the harness's screen isn't in the float:\n%s", p)
	}
}

func TestProjectHarnessOpens(t *testing.T) {
	h := s01Window(t, "1a1")
	ask := askedHarness(t, h, "ctrl+shift+s")
	if ask.Project != "dec" {
		t.Fatalf("asked for project %q, want dec", ask.Project)
	}
	answerHarness(h, ask, "dm")
	wantHarness(t, h, "at the answer", "harness:dec")
	title := harnessTitle(h)
	if !strings.Contains(title, "╭ Decisions revamp › ✳ Harness ─") || !strings.Contains(title, "─ keys go to the harness · ^⇧s close ╮") {
		t.Errorf("title row %q", title)
	}
}

func TestHarnessSameKeyCloses(t *testing.T) {
	for _, c := range []struct {
		keys []string
		tab  string
	}{
		{[]string{"ctrl+space"}, "h"},
		{[]string{"ctrl+b", "S"}, "h"},
		{[]string{"ctrl+shift+s"}, "am"},
		{[]string{"ctrl+b", "space"}, "am"},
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

func TestHarnessSwap(t *testing.T) {
	h := listWindow(t, "a1")
	openHarness(t, h, "am", "ctrl+shift+s")
	openHarness(t, h, "h", "ctrl+space")
	wantHarness(t, h, "ctrl+space from the project's", "harness:main")
	openHarness(t, h, "am", "ctrl+shift+s")
	wantHarness(t, h, "ctrl+shift+s from the main one", "harness:pa")
	h.press("ctrl+shift+s")
	wantHarness(t, h, "closing after the swaps", "")
	wantKeyTo(t, h, "closing after the swaps", "a1")
}

// An answer to the harness swapped away from shows nothing.
func TestHarnessSwapBeforeTheAnswer(t *testing.T) {
	h := listWindow(t, "a1")
	first := askedHarness(t, h, "ctrl+shift+s")
	second := askedHarness(t, h, "ctrl+space")
	answerHarness(h, first, "am")
	if f := harnessUp(h); f.Tab() != "" {
		t.Fatalf("the main harness took tab %q", f.Tab())
	}
	wantShows(t, h, "at the first answer", "a1:a1") // the server counted am as shown
	answerHarness(h, second, "h")
	wantShows(t, h, "at the second", "a1+h:h")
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
	if ask := askedHarness(t, h, "ctrl+shift+s"); ask.Project != "pa" {
		t.Fatalf("asked for %q, want Alpha", ask.Project)
	}
	wantHarness(t, h, "with Alpha highlighted", "harness:pa")
}

// With nothing highlighted ctrl+shift+s only says so, and an open main
// harness stays.
func TestHarnessTopLevelNone(t *testing.T) {
	for _, everything := range []bool{false, true} {
		on := "l1"
		if everything {
			on = "a1"
		}
		h := listWindow(t, on)
		if everything {
			h.m.SelectEverything()
		}
		for _, keys := range [][]string{{"ctrl+shift+s"}, {"ctrl+b", "space"}} {
			h.srv.take()
			h.press(keys...)
			h.srv.none(t, protocol.TypeHarness)
			wantHarness(t, h, "with nothing highlighted", "")
			if !strings.Contains(h.plain(), "No project highlighted. Pick one in column 1 for its harness.") {
				t.Fatalf("%v gave no notice:\n%s", keys, h.plain())
			}
		}
		f := openHarness(t, h, "h", "ctrl+space")
		h.srv.take()
		h.press("ctrl+shift+s")
		if harnessUp(h) != f || h.m.notice != harnessNoProject {
			t.Fatalf("over the main harness: %v open, notice %q", h.m.OpenFloatNow(), h.m.notice)
		}
		h.srv.none(t, protocol.TypeHarness)
	}
}

func TestHarnessNoMainAgent(t *testing.T) {
	h := listWindow(t, "b1") // Beta has none
	ask := askedHarness(t, h, "ctrl+shift+s")
	if ask.Project != "" {
		t.Fatalf("asked for %q, want the main harness", ask.Project)
	}
	const notice = "Beta has no harness yet, so this is the main one."
	if !strings.Contains(h.plain(), notice) {
		t.Fatalf("no notice:\n%s", h.plain())
	}
	answerHarness(h, ask, "h")
	wantHarness(t, h, "in Beta", "harness:main")
	h.press("ctrl+shift+s")
	wantHarness(t, h, "the same key again", "")
	if h.m.notice != "" {
		t.Fatalf("closing it says %q", h.m.notice)
	}
	// The main one opened with its own key is the same harness.
	openHarness(t, h, "h", "ctrl+space")
	h.press("ctrl+shift+s")
	wantHarness(t, h, "ctrl+shift+s over the main one", "")
}

// The project's main agent went as it was asked for, so the server gives
// the main harness: the float is that.
func TestHarnessIsWhatCame(t *testing.T) {
	h := listWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+shift+s")
	wantHarness(t, h, "the main one came", "harness:main")
	if title := harnessTitle(h); !strings.Contains(title, "╭ ✳ Harness ─") || !strings.Contains(title, "^space close") {
		t.Errorf("title row %q", title)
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
	wantHarness(t, h, "after them", "harness:main")
}

// What's typed as it starts is the harness's, sent once it comes.
func TestHarnessHoldsKeysUntilItComes(t *testing.T) {
	h := listWindow(t, "a1")
	ask := askedHarness(t, h, "ctrl+space")
	h.press("h", "i")
	h.srv.none(t, protocol.TypeKey)
	answerHarness(h, ask, "h")
	typed := ""
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey {
			if m.Tab != "h" {
				t.Fatalf("a held key went to %q", m.Tab)
			}
			typed += string(rune(m.Key.Code))
		}
	}
	if typed != "hi" {
		t.Fatalf("sent %q once the harness came, want hi", typed)
	}
}

func TestHarnessEscEscClosesWhenIdle(t *testing.T) {
	// Whatever the second esc sees: the first one counted.
	for _, after := range []string{"done", "working"} {
		h := listWindow(t, "a1")
		now := clocked(h)
		openHarness(t, h, "h", "ctrl+space")
		h.srv.take()
		h.press("esc")
		harnessState(h, "h", after)
		*now = now.Add(300 * time.Millisecond)
		h.press("esc")
		wantHarness(t, h, "esc esc", "")
		sent := h.srv.take()
		if got := keysTo(sent); !slices.Equal(got, []string{"h"}) {
			t.Errorf("the escs went to %q, want only the first, to h", got)
		}
		if got := showsIn(sent); !slices.Equal(got, []string{"a1:a1"}) {
			t.Errorf("sent shows %q, want a1 alone", got)
		}
	}
	h := listWindow(t, "a1")
	now := clocked(h)
	openHarness(t, h, "h", "ctrl+space")
	h.press("esc")
	*now = now.Add(500 * time.Millisecond)
	h.press("esc")
	wantHarness(t, h, "escs 500ms apart", "harness:main")
	*now = now.Add(100 * time.Millisecond)
	h.press("x", "esc")
	wantHarness(t, h, "a key between two escs", "harness:main")
}

func TestHarnessEscEscWhileBusyGoesToClaude(t *testing.T) {
	for _, state := range []string{"working", "needs_you"} {
		h := listWindow(t, "a1")
		now := clocked(h)
		openHarness(t, h, "h", "ctrl+space")
		harnessState(h, "h", state)
		h.srv.take()
		h.press("esc")
		*now = now.Add(100 * time.Millisecond)
		h.press("esc")
		wantHarness(t, h, "esc esc while "+state, "harness:main")
		if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"h", "h"}) {
			t.Errorf("%s: the escs went to %q, want both to h", state, got)
		}
		// Its own key still closes it, and once it's done so does esc esc.
		h.press("ctrl+space")
		wantHarness(t, h, "its key while "+state, "")
		openHarness(t, h, "h", "ctrl+space")
		harnessState(h, "h", "done")
		h.press("esc", "esc")
		wantHarness(t, h, "esc esc once done", "")
	}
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

// Shrinking below what it needs takes it down, and it doesn't open there.
func TestHarnessInATooSmallWindow(t *testing.T) {
	h := listWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+space")
	h.srv.take()
	h.update(tea.WindowSizeMsg{Width: 120, Height: 6})
	wantHarness(t, h, "at 6 rows", "")
	if h.m.notice != tooSmallFor(theHarness) {
		t.Fatalf("notice %q", h.m.notice)
	}
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "a1" || len(show.Shown) != 1 {
		t.Fatalf("show %+v, want a1 alone", show)
	}
	h.press("ctrl+space")
	h.srv.none(t, protocol.TypeHarness)
	if harnessUp(h) != nil || h.m.notice != tooSmallFor(theHarness) {
		t.Fatalf("opened %v, notice %q", harnessUp(h), h.m.notice)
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

func TestHarnessInnerSized(t *testing.T) {
	h := listWindow(t, "a1")
	f := openHarness(t, h, "h", "ctrl+space")
	r, in := h.m.slotRect(f), f.Inner(h.m)
	if want := (Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}); in != want {
		t.Fatalf("inner %+v, want %+v: the title is on the border", in, want)
	}
	shown, _ := h.m.shown()
	if shown[1].Cols != in.W || shown[1].Rows != in.H {
		t.Fatalf("shown at %dx%d, want %dx%d", shown[1].Cols, shown[1].Rows, in.W, in.H)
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

// The harness opens over itself when it's what the terminal shows, at the
// float's size, and what's under it stays inside the terminal.
func TestHarnessOverItsOwnTab(t *testing.T) {
	for _, c := range []struct{ on, key string }{{"h", "ctrl+space"}, {"am", "ctrl+shift+s"}} {
		h := listWindow(t, c.on)
		f := openHarness(t, h, c.on, c.key)
		shown, focused := h.m.shown()
		if in := f.Inner(h.m); focused != c.on || len(shown) != 2 || shown[0].Tab != c.on || shown[1] != (protocol.ShownTab{Tab: c.on, Cols: in.W, Rows: in.H}) {
			t.Fatalf("shown %+v focused %q", shown, focused)
		}
		if h.m.notice != "" {
			t.Errorf("notice %q", h.m.notice)
		}
		h.server(screenOf(c.on, 46, map[int]string{0: strings.Repeat("w", 194)}))
		for i, row := range strings.Split(h.plain(), "\n")[1:47] {
			if !strings.HasSuffix(row, "│") {
				t.Fatalf("row %d of the terminal's border is drawn over: %q", i+1, row)
			}
		}
		h.press(c.key)
		wantHarness(t, h, "its key again", "")
		wantKeyTo(t, h, "its key again", c.on)
	}
}

// Another project's harness takes the window to that project and stays up;
// closing it goes back to the tab A came from. With Everything picked, the
// pick stays.
func TestOpenHarnessOfAnotherProject(t *testing.T) {
	for _, everything := range []bool{false, true} {
		h := listWindow(t, "b1")
		scope := ScopeProject
		if everything {
			h.m.SelectEverything()
			scope = ScopeEverything
		}
		h.srv.take()
		h.m.OpenHarness("pa")
		ask := h.srv.last(t, protocol.TypeHarness)
		if ask.Project != "pa" {
			t.Fatalf("asked for %q, want Alpha", ask.Project)
		}
		answerHarness(h, ask, "am")
		wantShows(t, h, "opening it", "b1+am:am")
		moveTo(h, "pa") // the server follows the tab shown
		wantHarness(t, h, "in Alpha", "harness:pa")
		wantKeyTo(t, h, "in Alpha", "am")
		if s := h.m.Selection(); s.Scope != scope || s.Project != "pa" {
			t.Fatalf("selection %+v, want Alpha and the pick as it was", s)
		}
		// Its own key closes it, though Everything highlights no project.
		h.srv.take()
		h.press("ctrl+shift+s")
		wantHarness(t, h, "its key again", "")
		wantShows(t, h, "closing it", "b1:b1")
		moveTo(h, "pb")
		wantShows(t, h, "back in Beta")
		wantKeyTo(t, h, "back in Beta", "b1")
		if s := h.m.Selection(); s != (Selection{Scope: scope, Project: "pb", Tab: "b1"}) {
			t.Fatalf("selection %+v, want b1 in Beta and the pick as it was", s)
		}
	}
}

// OpenHarness leaves the harness it's asked for up when it's there already.
func TestOpenHarnessTwice(t *testing.T) {
	h := listWindow(t, "a1")
	f := openHarness(t, h, "h", "ctrl+space")
	h.srv.take()
	h.m.OpenHarness("")
	h.srv.none(t, protocol.TypeHarness)
	if harnessUp(h) != f {
		t.Fatalf("open %v, want the same harness", h.m.OpenFloatNow())
	}
}

func TestHarnessClosesWhenItsTabGoes(t *testing.T) {
	for _, c := range []struct{ tab, key string }{{"h", "ctrl+space"}, {"am", "ctrl+shift+s"}} {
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

// A reconnect keeps the harness up, unless it was waiting on the old
// server's answer.
func TestHarnessOverAReconnect(t *testing.T) {
	h := listWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+space")
	h.srv.take()
	h.update(reconnectedMsg{h.srv})
	wantShows(t, h, "reconnecting", "a1+h:h")
	moveTo(h, "")
	moveTo(h, "pa")
	wantHarness(t, h, "reconnected", "harness:main")

	h = listWindow(t, "a1")
	h.press("ctrl+space")
	h.update(reconnectedMsg{h.srv})
	wantHarness(t, h, "reconnected while it waits", "")
}

// The floating space and a harness never show together.
func TestHarnessAndFloatTakeTurns(t *testing.T) {
	h := listWindow(t, "a1")
	openHarness(t, h, "h", "ctrl+space")
	h.press(`ctrl+\`)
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
	h.press(`ctrl+\`)
	wantHarness(t, h, `ctrl+\`, "harness:main")
	if h.m.notice != "The window is too small for the floating space" {
		t.Errorf("notice %q", h.m.notice)
	}
	h.srv.none(t, protocol.TypeShow)
}

// Next and previous go on from the tab under the harness, which closes.
func TestHarnessClosesAsTheWindowMovesOn(t *testing.T) {
	// Column 2 lists the working a2, then a1.
	for _, key := range []string{"ctrl+shift+n", "ctrl+shift+p"} {
		h := listWindow(t, "a1")
		openHarness(t, h, "h", "ctrl+space")
		h.press(key)
		wantHarness(t, h, key, "")
		wantKeyTo(t, h, key, "a2")
	}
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
	wantHarness(t, h, "a click inside", "harness:main")
	h.clicked(1, 9) // Beta's row in column 1
	h.follow(listTabs)
	wantHarness(t, h, "a click on Beta", "")
	wantOn(t, h, "pb", "b3", "a click on Beta")
}

// Its own line says how to close it, so the bottom bar has only the
// window's keys.
func TestHarnessHints(t *testing.T) {
	h := listWindow(t, "a1")
	want := h.m.terminalHints()
	openHarness(t, h, "h", "ctrl+space")
	if got := h.m.barHints(); !slices.Equal(got, want) {
		t.Fatalf("hints %+v, want %+v", got, want)
	}
}

// Column 1's ✳ Harness row is marked while the main harness is up only.
func TestHarnessRowIsOpen(t *testing.T) {
	h := listWindow(t, "a1")
	if h.m.col1Rows()[0].Open {
		t.Fatal("✳ Harness is marked open with nothing up")
	}
	openHarness(t, h, "am", "ctrl+shift+s")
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

// mainScreen, projectScreen and sessionScreen are what the goldens' two
// harnesses and the session under them show.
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

var projectScreen = []string{
	"> where are we with the revamp?",
	"",
	"⏺ Three builders are on it:",
	"",
	"  1A1 Sending            writing the tests for send",
	"  5J1 Esc back to Claude waiting on you",
	"",
	"  Nothing is ready to merge yet.",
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
	t.Run("float-harness-project", func(t *testing.T) {
		h := onSession(t, "1a1")
		open(t, h, "dm", "ctrl+shift+s", projectScreen)
		check(t, h, "float-harness-project")
	})
	// The main one swapped in over the project's, with 5J1 under both.
	t.Run("float-harness-swap", func(t *testing.T) {
		h := onSession(t, "5j1")
		open(t, h, "dm", "ctrl+shift+s", projectScreen)
		open(t, h, "h", "ctrl+space", mainScreen)
		check(t, h, "float-harness-swap")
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

// Every esc is Claude's when the first declined what it asked and it went
// back to work before the second.
func TestHarnessEscEscAsClaudeGoesBackToWork(t *testing.T) {
	h := listWindow(t, "a1")
	now := clocked(h)
	openHarness(t, h, "h", "ctrl+space")
	harnessState(h, "h", "needs_you")
	h.srv.take()
	h.press("esc")
	harnessState(h, "h", "working")
	*now = now.Add(100 * time.Millisecond)
	h.press("esc")
	wantHarness(t, h, "esc esc", "harness:main")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"h", "h"}) {
		t.Errorf("the escs went to %q, want both to h", got)
	}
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
