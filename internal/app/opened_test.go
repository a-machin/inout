package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

var openedProjects = []protocol.ProjectInfo{{ID: "recipe", Name: "Recipe app", Main: "m"}, {ID: "login", Name: "Login page"}}

// openedHarness is a 120×30 window on a shell, with a main agent at work and
// nothing waiting on the user. The clock is step's.
func openedHarness(t *testing.T) (h *harness, step func(time.Duration)) {
	t.Helper()
	h = start(t, testSettings(t), 120, 30, []protocol.TabInfo{
		{ID: "d", Name: "zsh", Kind: "shell", Order: 0},
		{ID: "m", Name: "main Recipe app", Kind: "claude", Order: 1, Key: "main", ProjectID: "recipe", State: "working"},
	})
	step = h.clock()
	h.listsAlso()
	if h.m.focused != "d" {
		t.Fatalf("on %q", h.m.focused)
	}
	return h, step
}

// listsAlso sends the tab list with more after the ones there now.
func (h *harness) listsAlso(more ...protocol.TabInfo) {
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: openedProjects, Tabs: append(slices.Clone(h.m.allTabs), more...)})
}

// byAgent is a session in the Recipe app an agent opens now.
func (h *harness) byAgent(id, name string) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: name, Kind: "claude", Order: len(h.m.allTabs), ProjectID: "recipe",
		State: "working", ByAgent: true, Created: h.m.now().Unix()}
}

// sixOpened has the agent open six sessions, one after another.
func (h *harness) sixOpened() {
	for i := 1; i <= 6; i++ {
		h.listsAlso(h.byAgent(fmt.Sprintf("s%d", i), fmt.Sprintf("Recipe step %d", i)))
	}
}

func wantBar(t *testing.T, h *harness, want string) {
	t.Helper()
	if got := shellBarText(h); !strings.Contains(got, want) {
		t.Fatalf("the bar is %q, want %q in it", got, want)
	}
}

func wantNoLine(t *testing.T, h *harness, when string) {
	t.Helper()
	if got := shellBarText(h); strings.Contains(got, "just opened") {
		t.Fatalf("%s the bar still says %q", when, got)
	}
}

func TestOneOpenedByAnAgentIsAKeyAway(t *testing.T) {
	h, _ := openedHarness(t)
	h.listsAlso(h.byAgent("s1", "Photo prototype"))
	wantBar(t, h, "just opened Photo prototype ^⇧g go there")
	if h.m.focused != "d" {
		t.Fatalf("the window moved to %q by itself", h.m.focused)
	}
	h.press("ctrl+b", "g")
	if h.m.focused != "s1" {
		t.Fatalf("the key went to %q, want s1", h.m.focused)
	}
	wantNoLine(t, h, "once there")
	if h.m.reviewFrom != "d" {
		t.Errorf("the way back goes to %q, want d", h.m.reviewFrom)
	}
	h.press("ctrl+b", "1")
	wantNoLine(t, h, "after having been there")
}

func TestSixOpenedByAnAgentAreAListNotAJump(t *testing.T) {
	h, _ := openedHarness(t)
	h.sixOpened()
	wantBar(t, h, "just opened 6 sessions in Recipe app ^⇧g pick one")
	barGolden(t, h, "just-opened-six")
	h.press("ctrl+shift+g")
	if h.m.mode != modeOpened || h.m.focused != "d" {
		t.Fatalf("mode %v on %q, want the list and no move", h.m.mode, h.m.focused)
	}
	if want := []string{"s6", "s5", "s4", "s3", "s2", "s1"}; !slices.Equal(h.m.opened.rows, want) {
		t.Fatalf("rows %v, want newest first", h.m.opened.rows)
	}
	golden(t, h, "just-opened-120x30")
	h.press("down", "enter")
	if h.m.focused != "s5" || h.m.mode != modeTab {
		t.Fatalf("went to %q in mode %v, want s5", h.m.focused, h.m.mode)
	}
	wantBar(t, h, "just opened 5 sessions")
}

// A project goes by its own name, not its main agent's.
func TestAProjectOpenedGoesByItsName(t *testing.T) {
	h, _ := openedHarness(t)
	main := h.byAgent("s1", "main Login page")
	main.ProjectID, main.Key, main.Title = "login", "main", "Login page"
	h.listsAlso(main)
	wantBar(t, h, "just opened Login page ^⇧g go there")
}

// Several that come in one list are newest first too, and two projects are
// named by neither.
func TestOpenedInTwoProjects(t *testing.T) {
	h, _ := openedHarness(t)
	a, b := h.byAgent("s1", "Photo prototype"), h.byAgent("s2", "Sign-in form")
	b.ProjectID, b.Key = "login", "main"
	a.Order++ // further down the bar, but opened before
	a.Created -= 5
	h.listsAlso(a, b)
	if want := []string{"s2", "s1"}; !slices.Equal(h.m.opened.tabs, want) {
		t.Fatalf("opened %v, want %v", h.m.opened.tabs, want)
	}
	wantBar(t, h, "just opened 2 sessions ^⇧g pick one")
	h.press("ctrl+shift+g")
	box, _, _ := h.m.openedBox()
	if got := ansi.Strip(box); !strings.Contains(got, "Recipe app") || !strings.Contains(got, "Login page") || strings.Contains(got, "harness") {
		t.Fatalf("want both projects by their own names in the list:\n%s", got)
	}
}

func TestAShellAmongThemMakesThemTabs(t *testing.T) {
	h, _ := openedHarness(t)
	sh := h.byAgent("s2", "logs")
	sh.Kind, sh.State = "shell", ""
	h.listsAlso(h.byAgent("s1", "Photo prototype"), sh)
	wantBar(t, h, "just opened 2 tabs in Recipe app")
}

func TestNoLineForWhatNoAgentJustOpened(t *testing.T) {
	for name, change := range map[string]func(*protocol.TabInfo){
		"opened by the user":    func(tab *protocol.TabInfo) { tab.ByAgent = false },
		"open longer than that": func(tab *protocol.TabInfo) { tab.Created -= int64(openedFor/time.Second) + 1 },
	} {
		h, _ := openedHarness(t)
		tab := h.byAgent("s1", "Photo prototype")
		change(&tab)
		h.listsAlso(tab)
		wantNoLine(t, h, name)
		h.press("ctrl+shift+g")
		if h.m.focused != "d" || h.m.mode != modeTab {
			t.Errorf("%s: the key went to %q", name, h.m.focused)
		}
	}
	h := start(t, testSettings(t), 120, 30, []protocol.TabInfo{
		{ID: "d", Name: "zsh", Kind: "shell"},
		{ID: "s1", Name: "Photo prototype", Kind: "claude", Order: 1, ByAgent: true, Created: time.Now().Unix()},
	})
	wantNoLine(t, h, "with the first list a window has")
}

func TestTheOpenedLineGoesAfterAMinute(t *testing.T) {
	h, step := openedHarness(t)
	h.listsAlso(h.byAgent("s1", "Photo prototype"))
	first := h.m.opened.seq
	step(40 * time.Second)
	h.listsAlso(h.byAgent("s2", "Shopping list"))
	step(30 * time.Second)
	h.update(openedGoneMsg{seq: first}) // the first one's timer
	wantBar(t, h, "just opened 2 sessions")
	step(30 * time.Second)
	h.update(openedGoneMsg{seq: h.m.opened.seq})
	wantNoLine(t, h, "a minute after the last")
	h.listsAlso(h.byAgent("s3", "Oven timer"))
	wantBar(t, h, "just opened Oven timer")
}

// What waits on the user keeps the key: the line shows without it, and a
// click on it still goes.
func TestAWaitingQuestionKeepsTheKey(t *testing.T) {
	h, _ := openedHarness(t)
	h.listsAlso(h.byAgent("s1", "Photo prototype"))
	tabs := slices.Clone(h.m.allTabs)
	tabs[1].State, tabs[1].NeedsYou, tabs[1].Since = "needs_you", "push it?", h.m.now().Unix()
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: openedProjects, Tabs: tabs})
	h.m.clearToast()
	bar := shellBarText(h)
	if !strings.Contains(bar, "just opened Photo prototype") || strings.Contains(bar, "go there") || !strings.Contains(bar, "need") {
		t.Fatalf("the bar is %q, want the line without its key, and what waits", bar)
	}
	at := h.m.shellLayout().Bar
	x := at.X + ansi.StringWidth(bar[:strings.Index(bar, "Photo")])
	h.press("ctrl+shift+g")
	if h.m.focused != "m" {
		t.Fatalf("the key went to %q, want m, which waits", h.m.focused)
	}
	// On the one that waits it still isn't a way to anywhere else.
	h.press("ctrl+shift+g")
	if h.m.focused != "m" {
		t.Fatalf("the key left the question for %q", h.m.focused)
	}
	if bar := shellBarText(h); strings.Contains(bar, "go there") {
		t.Fatalf("the bar gives the key to both: %q", bar)
	}
	h.update(tea.MouseClickMsg{X: x, Y: at.Y, Button: tea.MouseLeft})
	if h.m.focused != "s1" {
		t.Fatalf("a click on the line went to %q, want s1", h.m.focused)
	}
}

// With one waiting, the click still lands on the part it's over.
func TestTheWaitingCountIsStillClickedWhereItsDrawn(t *testing.T) {
	h, _ := openedHarness(t)
	tabs := append(slices.Clone(h.m.allTabs), h.byAgent("s1", "Photo prototype"))
	tabs[1].State, tabs[1].Since = "needs_you", h.m.now().Unix()
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: openedProjects, Tabs: tabs})
	h.m.clearToast()
	bar, at := shellBarText(h), h.m.shellLayout().Bar
	i := strings.Index(bar, "●")
	if i < 0 {
		t.Fatalf("no count in %q", bar)
	}
	h.update(tea.MouseClickMsg{X: at.X + ansi.StringWidth(bar[:i]), Y: at.Y, Button: tea.MouseLeft})
	if h.m.focused != "m" {
		t.Fatalf("a click on the count went to %q, want m", h.m.focused)
	}
}

func TestTheOpenedListKeepsItsRowsWhileItsUp(t *testing.T) {
	h, step := openedHarness(t)
	h.listsAlso(h.byAgent("s1", "Photo prototype"), h.byAgent("s2", "Shopping list"), h.byAgent("s3", "Oven timer"))
	h.press("ctrl+shift+g", "down")
	on := h.m.opened.rows[1]
	h.listsAlso(h.byAgent("s4", "Meal plan"))
	if len(h.m.opened.rows) != 3 || h.m.opened.rows[h.m.opened.list.sel] != on {
		t.Fatalf("one more opened: rows %v, on %d", h.m.opened.rows, h.m.opened.list.sel)
	}
	step(2 * openedFor)
	h.update(openedGoneMsg{seq: h.m.opened.seq})
	first := h.m.opened.rows[0]
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: openedProjects,
		Tabs: slices.DeleteFunc(slices.Clone(h.m.allTabs), func(tab protocol.TabInfo) bool { return tab.ID == first })})
	if len(h.m.opened.rows) != 2 || h.m.opened.rows[h.m.opened.list.sel] != on {
		t.Fatalf("the first closed: rows %v, on %d", h.m.opened.rows, h.m.opened.list.sel)
	}
	h.press("enter")
	if h.m.focused != on {
		t.Fatalf("went to %q, want %q", h.m.focused, on)
	}
}

func TestEscAndAClickOutsideCloseTheOpenedList(t *testing.T) {
	h, _ := openedHarness(t)
	h.sixOpened()
	h.press("ctrl+shift+g", "esc")
	if h.m.mode != modeTab || h.m.focused != "d" {
		t.Fatalf("esc: mode %v on %q", h.m.mode, h.m.focused)
	}
	h.press("ctrl+shift+g")
	term := h.m.shellLayout().Term
	h.update(tea.MouseClickMsg{X: term.X + 2, Y: term.Y + term.H - 3, Button: tea.MouseLeft})
	if h.m.mode != modeTab || h.m.focused != "d" {
		t.Fatalf("a click outside: mode %v on %q", h.m.mode, h.m.focused)
	}
}

// The palette has it first, but opens on the row it always does.
func TestThePaletteStartsWithWhatWasJustOpened(t *testing.T) {
	h, _ := openedHarness(t)
	h.m.openPalette(false)
	if slices.ContainsFunc(h.m.paletteResults(), func(it palItem) bool { return it.kind == palOpened }) {
		t.Fatal("a row with nothing opened")
	}
	h.press("esc")
	h.listsAlso(h.byAgent("s1", "Photo prototype"))
	h.m.openPalette(false)
	res := h.m.paletteResults()
	if res[0].kind != palOpened || res[0].label != "Just opened: Photo prototype" {
		t.Fatalf("the first row is %+v", res[0])
	}
	if h.m.palette.sel != 1 {
		t.Fatalf("the highlight starts on row %d, want the one after it", h.m.palette.sel)
	}
	h.press("up", "enter")
	if h.m.focused != "s1" {
		t.Fatalf("the row went to %q, want s1", h.m.focused)
	}
}

func TestTheOpenedLineFitsANarrowBar(t *testing.T) {
	h, _ := openedHarness(t)
	h.listsAlso(h.byAgent("s1", strings.Repeat("Photo prototype ", 5)))
	for w := 200; w >= 40; w -= 7 {
		h.resize(w, 30)
		if got, want := ansi.StringWidth(shellBarText(h)), h.m.shellLayout().Bar.W; got != want {
			t.Fatalf("%d wide: the bar is %d columns, want %d", w, got, want)
		}
	}
	muted := h.m.openedBar(24, true)
	if got := ansi.Strip(muted); strings.Contains(got, "go there") || !strings.HasPrefix(got, "just opened Photo") {
		t.Errorf("in 24 columns it's %q, want the name and no key", got)
	}
	if got := h.m.openedBar(15, true); got != "" {
		t.Errorf("in 15 columns it's %q, want none", got)
	}
}
