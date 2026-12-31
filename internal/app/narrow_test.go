package app

// Narrow windows (S12): the strip, the rail, the columns that slide out, and
// what happens on the way between them.

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// narrowWindow is S01's window on 1A1, w×50, focus on the terminal.
func narrowWindow(t *testing.T, w int) *harness {
	t.Helper()
	h := col1Window(t, s01Projects(), s01Tabs(), "1a1")
	h.resize(w, 50)
	h.m.Focus(BlockTerminal)
	h.srv.take()
	return h
}

func (h *harness) resize(w, rows int) { h.update(tea.WindowSizeMsg{Width: w, Height: rows}) }

// leftOf is the first w columns of the view, a string a row.
func (h *harness) leftOf(w int) []string {
	rows := strings.Split(h.plain(), "\n")
	for i := range rows {
		rows[i] = strings.TrimRight(ansi.Cut(rows[i], 0, w), " ")
	}
	return rows
}

func wantFocusAt(t *testing.T, h *harness, what string, want BlockID) {
	t.Helper()
	if got := h.m.FocusedBlock(); got != want {
		t.Errorf("%s: focus is on %d, want %d", what, got, want)
	}
}

func TestNarrowGoldens(t *testing.T) {
	for _, c := range []struct {
		name  string
		w     int
		focus BlockID
	}{
		{"narrow-strip-130", 130, BlockTerminal},
		{"narrow-strip-120-list", 120, BlockList},
		{"narrow-rail-100", 100, BlockTerminal},
		{"narrow-rail-100-projects", 100, BlockProjects},
		{"narrow-rail-100-list", 100, BlockList},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := narrowWindow(t, c.w)
			h.m.Focus(c.focus)
			wantFocusAt(t, h, c.name, c.focus)
			golden(t, h, c.name)
		})
	}
}

func TestShortLabel(t *testing.T) {
	for name, want := range map[string]string{
		"Decisions revamp": "DecR", "AB-616 Session policy": "A616", "RFC-117 Shopping API": "R117",
		"Dev Env tooling": "DevE", "InOut": "InOu", "InOut plugins": "InOP", "AB-1616": "A616", "PR-7 fix": "P7",
		"my big app": "myBA", "book-clue": "book", "x": "x", "": "", "--- !": "--- ", "日本語のメモ": "日本", "a b": "aB",
	} {
		if got := shortLabel(name); got != want {
			t.Errorf("shortLabel(%q) = %q, want %q", name, got, want)
		}
		if w := ansi.StringWidth(shortLabel(name)); w > 4 {
			t.Errorf("shortLabel(%q) is %d wide", name, w)
		}
	}
}

// j/k on the strip switch projects and carry on into All, h from column 2
// goes to it, and a folded repo's projects stay on it.
func TestStripKeys(t *testing.T) {
	h := narrowWindow(t, 130)
	h.m.col1Folded[repoRow("/src/inout")] = true
	h.press("ctrl+shift+h")
	wantFocusAt(t, h, "left from the terminal", BlockList)
	h.press("h")
	wantFocusAt(t, h, "h from column 2", BlockProjects)
	if got := h.m.shell.projects.list.key; got != projectRow("dec") {
		t.Fatalf("the strip's cursor is on %q, want the window's project", got)
	}
	h.press("j")
	h.answer()
	if h.m.project != "plug" {
		t.Errorf("j went to %q, want plug: the next project under the same folded repo", h.m.project)
	}
	h.press("5")
	h.answer()
	if h.m.project != "redes" || !h.m.col1Folded[repoRow("/src/inout")] {
		t.Errorf("5 went to %q, folded %v; want redes with its repo left folded", h.m.project, h.m.col1Folded)
	}
	h.press("g", "g", "k")
	wantFocusAt(t, h, "k from the top", BlockEverything)
	if h.m.Selection().Scope != ScopeEverything {
		t.Error("k onto All didn't pick Everything")
	}
	h.press("esc")
	wantFocusAt(t, h, "esc", BlockTerminal)
}

// A click on the strip goes to the project under it, and one on a gap
// between repos goes nowhere.
func TestStripClicks(t *testing.T) {
	h := narrowWindow(t, 130)
	for y, l := range h.leftOf(10) {
		if strings.Contains(l, "A616") {
			h.clicked(3, y-1)
			if h.m.project != "dec" {
				t.Errorf("a click on the gap went to %q", h.m.project)
			}
			h.clicked(3, y)
			break
		}
	}
	h.answer()
	if h.m.project != "ab616" {
		t.Errorf("the click went to %q, want ab616", h.m.project)
	}
	wantFocusAt(t, h, "a click on a project", BlockTerminal)
}

// With more projects than rows, the arrow at the end they're past says so,
// in purple when one of them needs A.
func TestStripArrowsShowWhatIsHidden(t *testing.T) {
	h := narrowWindow(t, 130)
	h.resize(130, 16)
	h.press("ctrl+shift+h", "h", "g", "g")
	col := h.leftOf(10)
	last := col[len(col)-3]
	if !strings.Contains(last, "↓") || !strings.Contains(last, "✦") {
		t.Fatalf("the last row is %q, want an arrow with book's ✦:\n%s", last, strings.Join(col, "\n"))
	}
	h.clicked(3, len(col)-3)
	if col = h.leftOf(10); !strings.Contains(col[4], "↑") || !strings.Contains(col[4], "●") {
		t.Errorf("scrolled down, the first row is %q, want an arrow with dec's ●:\n%s", col[4], strings.Join(col, "\n"))
	}
	// The cursor is never under an arrow.
	for range 15 {
		h.press("j")
		h.answer()
		r, _ := h.m.shell.projects.cursor(h.m.col1Shown())
		if !slices.ContainsFunc(h.leftOf(10), func(l string) bool { return strings.Contains(l, stripName(r)) }) {
			t.Fatalf("the cursor's on %s, which isn't drawn:\n%s", stripName(r), strings.Join(h.leftOf(10), "\n"))
		}
	}
}

// Search and a name being typed have column 1 at its full width, and the
// strip comes back after.
func TestStripSlidesOutToType(t *testing.T) {
	h := narrowWindow(t, 130)
	h.press("ctrl+shift+h", "/")
	if h.m.searching() == nil {
		t.Fatal("/ didn't open search")
	}
	h.typed("decis")
	if r, _ := h.m.blockRect(BlockProjects); r.W != layout.Col1Max {
		t.Errorf("search is %d wide", r.W)
	}
	if !strings.Contains(h.plain(), "Decisions revamp") {
		t.Errorf("no hit on screen:\n%s", h.plain())
	}
	h.press("esc")
	wantFocusAt(t, h, "esc from search", BlockList)
	if !h.m.col1Strip() {
		t.Error("the strip didn't come back")
	}
	h.m.col1Folded[repoRow("/src/inout")] = true
	h.press("h", "r")
	if e := h.m.shell.projects.edit; e == nil || !strings.Contains(h.plain(), "Decisions revamp") {
		t.Fatalf("r on the strip has no field:\n%s", h.plain())
	}
	h.press("esc")
	h.press("n")
	h.typed("New one")
	if !strings.Contains(h.plain(), "New project: New one") {
		t.Errorf("no name being typed:\n%s", h.plain())
	}
	h.press("esc")
	if !h.m.col1Strip() {
		t.Error("the strip didn't come back after n")
	}
}

// Column 2 beside the strip: no Session block, one line of the harness, the
// Harness row's key, and no context figure.
func TestStripColumn2(t *testing.T) {
	tabs := s01Tabs()
	for i := range tabs {
		switch tabs[i].ID {
		case "dm":
			tabs[i].State = "working"
			tabs[i].Record = &protocol.SessionRecord{Now: "nine of 12 workstreams done, and the last three are in review."}
		case "1a1":
			tabs[i].ContextUsed, tabs[i].ContextWindow = 41, 100
		}
	}
	projects := s01Projects()
	for i := range projects {
		if projects[i].ID == "dec" {
			projects[i].ForumNew = 3
		}
	}
	h := narrowWindow(t, 200)
	h.tabs(projects, tabs, "1a1")
	if !strings.Contains(h.plain(), "41%") {
		t.Fatal("no context figure at 200 columns")
	}
	h.resize(120, 50)
	view := h.plain()
	for _, want := range []string{"Now: nine of 12", "^⇧s", "3 new"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q in column 2:\n%s", want, view)
		}
	}
	for _, not := range []string{"SESSION ", "41%", "Harness: "} {
		if strings.Contains(view, not) {
			t.Errorf("%q is on screen:\n%s", not, view)
		}
	}
}

// ctrl+shift+b on the rail slides column 1 out without resizing the
// terminal, enter goes on to column 2, and esc puts it away.
func TestRailSlidesTheColumnsOut(t *testing.T) {
	h := narrowWindow(t, 100)
	w, _ := h.m.tabArea()
	h.press("ctrl+shift+b")
	wantFocusAt(t, h, "ctrl+shift+b", BlockProjects)
	if !strings.Contains(h.plain(), "PROJECTS") {
		t.Errorf("column 1 isn't out:\n%s", h.plain())
	}
	h.press("enter")
	wantFocusAt(t, h, "enter on a project", BlockList)
	if view := h.plain(); !strings.Contains(view, "SESSIONS") || strings.Contains(view, "PROJECTS") {
		t.Errorf("column 2 isn't out in column 1's place:\n%s", view)
	}
	h.press("esc")
	wantFocusAt(t, h, "esc", BlockTerminal)
	if strings.Contains(h.plain(), "SESSIONS") {
		t.Errorf("esc didn't put column 2 away:\n%s", h.plain())
	}
	h.press("ctrl+shift+h", "h")
	wantFocusAt(t, h, "ctrl+shift+h then h", BlockProjects)
	h.press("ctrl+shift+b")
	wantFocusAt(t, h, "ctrl+shift+b again", BlockTerminal)
	h.srv.none(t, protocol.TypeShow)
	if got, _ := h.m.tabArea(); got != w {
		t.Errorf("the terminal went from %d to %d wide", w, got)
	}
	// With Everything picked it's the row the screen is on.
	h.m.SelectEverything()
	h.press("ctrl+shift+b")
	wantFocusAt(t, h, "ctrl+shift+b with Everything picked", BlockEverything)
}

// At full width and beside the strip ctrl+shift+b goes to column 2.
func TestFocusListWithColumns(t *testing.T) {
	for _, w := range []int{200, 130} {
		h := narrowWindow(t, w)
		h.press("ctrl+shift+b")
		wantFocusAt(t, h, "ctrl+shift+b", BlockList)
	}
}

// The rail's dots: a project that needs A, a folded repo's too, and the
// harness and the top level when something there does.
func TestRailShowsWhatNeedsYou(t *testing.T) {
	h := narrowWindow(t, 100)
	h.m.col1Folded[repoRow("/src/inout")] = true
	rail := strings.Join(h.leftOf(4), "")
	for _, want := range []string{"✳", "⌂", "●", "✦", "━"} {
		if !strings.Contains(rail, want) {
			t.Errorf("no %s in the rail: %s", want, rail)
		}
	}
	tabs := s01Tabs()
	tabs[0].State, tabs[1].Look = "needs_you", "look"
	h.tabs(s01Projects(), tabs, "1a1")
	if rail := h.leftOf(4); rail[1] != "│ ●│" || rail[2] != "│ ✦│" {
		t.Errorf("the harness and the top level waiting show as %q and %q", rail[1], rail[2])
	}
	if bar := shellBarText(h); !strings.Contains(bar, "need you") {
		t.Errorf("the bottom bar has no waiting count: %q", bar)
	}
	// Too short for every project, an arrow stands for the ones out of
	// sight, purple as one of them is flagged.
	h.resize(100, 12)
	y := h.m.shellLayout().Rail.H - 2
	if rail := h.leftOf(4); rail[y] != "│ ↓│" {
		t.Fatalf("the rail's last row is %q:\n%s", rail[y], strings.Join(rail, "\n"))
	}
	wantCell(t, screenOfView(h), "the arrow", 2, y, h.m.theme.NeedsYou, nil)
}

func TestRailClicks(t *testing.T) {
	h := narrowWindow(t, 100)
	rows := h.m.railRows()
	y := 1 + slices.IndexFunc(rows, func(r col1Row) bool { return r.ID == "ab616" })
	h.clicked(2, y-1)
	wantFocusAt(t, h, "a click on a repo's bar", BlockProjects)
	h.clicked(60, 10)
	wantFocusAt(t, h, "a click on the terminal", BlockTerminal)
	h.clicked(2, y)
	h.answer()
	if h.m.project != "ab616" {
		t.Errorf("a click on a project went to %q", h.m.project)
	}
	wantFocusAt(t, h, "a click on a project", BlockList)
	h = narrowWindow(t, 100)
	h.clicked(2, 1)
	answerHarness(h, h.srv.last(t, protocol.TypeHarness), h.m.topHarnessID())
	if f := h.m.OpenFloatNow(); h.m.focused != h.m.topHarnessID() || f != nil {
		t.Errorf("a click on the harness is on %q with %v up", h.m.focused, f)
	}
	wantFocusAt(t, h, "a click on the harness", BlockTerminal)
}

// Focus as the window gets narrower: a block that goes gives it to the
// terminal, and one that stays keeps it.
func TestResizeMovesFocus(t *testing.T) {
	for _, c := range []struct {
		from, to    int
		focus, want BlockID
	}{
		{200, 130, BlockSession, BlockTerminal},
		{200, 130, BlockList, BlockList},
		{200, 130, BlockProjects, BlockProjects},
		{200, 130, BlockEverything, BlockEverything},
		{200, 100, BlockSession, BlockTerminal},
		{130, 100, BlockList, BlockTerminal},
		{130, 100, BlockProjects, BlockTerminal},
		{130, 80, BlockEverything, BlockTerminal},
		{100, 80, BlockList, BlockList},
		{100, 200, BlockList, BlockList},
	} {
		h := narrowWindow(t, c.from)
		h.m.Focus(c.focus)
		wantFocusAt(t, h, "before", c.focus)
		h.resize(c.to, 50)
		if got := h.m.FocusedBlock(); got != c.want {
			t.Errorf("%d to %d with focus on %d: it's on %d, want %d", c.from, c.to, c.focus, got, c.want)
		}
	}
}

// Zoom is the terminal alone at every width, with nothing to slide out.
func TestZoomNarrow(t *testing.T) {
	for _, w := range []int{130, 100} {
		h := narrowWindow(t, w)
		h.press("ctrl+shift+h")
		h.press("ctrl+b", "z")
		wantFocusAt(t, h, "zoomed", BlockTerminal)
		if got, _ := h.m.tabArea(); got != w-2 {
			t.Errorf("zoomed at %d, the program gets %d", w, got)
		}
		h.press("ctrl+shift+b")
		h.press("ctrl+shift+h")
		wantFocusAt(t, h, "ctrl+shift+b zoomed", BlockTerminal)
	}
}

// Under 86 columns the terminal is alone, and the columns still slide out.
func TestSlideOutUnderTheRail(t *testing.T) {
	h := narrowWindow(t, 80)
	h.press("ctrl+shift+b")
	if !strings.Contains(h.plain(), "PROJECTS") {
		t.Errorf("column 1 isn't out:\n%s", h.plain())
	}
}

func TestSlideMotion(t *testing.T) {
	h := narrowWindow(t, 100)
	now := col1Now
	h.m.now = func() time.Time { return now }
	h.m.set.Motion = "on"
	h.press("ctrl+shift+b")
	now = now.Add(30 * time.Millisecond)
	if got := h.m.slideWidth(32); got <= layout.RailCols || got >= 32 {
		t.Errorf("30 ms in, the column is %d wide", got)
	}
	now = now.Add(slideFor)
	h.update(motionTickMsg{})
	if h.m.slide != nil || h.m.slideWidth(32) != 32 {
		t.Error("the slide hasn't ended")
	}
	h.press("esc", "ctrl+shift+b", "esc")
	if h.m.slide != nil {
		t.Error("a column put away is still sliding")
	}
}

// The terminal's cursor isn't drawn through a column over it.
func TestNoCursorThroughASlideOut(t *testing.T) {
	h := narrowWindow(t, 100)
	_, rows := h.m.tabArea()
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "1a1", Rows: rows, Full: true, Lines: map[int]string{0: "hi"}, Cursor: &protocol.Cursor{X: 2, Y: 5}})
	if h.m.View().Cursor == nil {
		t.Fatal("no cursor to start with")
	}
	h.press("ctrl+shift+b")
	if h.m.View().Cursor != nil {
		t.Error("the cursor shows through column 1")
	}
}

// The harness and a shell in its float don't stay over a column
// that slides out.
func TestSlideOutPutsTheBoxesAway(t *testing.T) {
	for _, w := range []int{100, 130} {
		for _, up := range []string{"harness", "float"} {
			h := narrowWindow(t, w)
			h.m.OpenScope(GlobalFloat, "harness")
			if up == "float" {
				h.press("ctrl+t")
			}
			h.update(nil)
			if harnessUp(h) == nil && !shellUp(h) {
				t.Fatalf("at %d no %s opened", w, up)
			}
			h.m.do(keys.Search)
			h.update(nil)
			if f := h.m.OpenFloatNow(); f != nil {
				t.Errorf("at %d the %s is still over search", w, up)
			}
			wantFocusAt(t, h, "search", BlockProjects)
		}
	}
}

// A float open while the window narrows gives focus to the terminal when it
// closes, not to a column that has gone.
func TestResizeUnderAFloat(t *testing.T) {
	h := narrowWindow(t, 200)
	h.press("ctrl+shift+h", "ctrl+shift+?")
	if h.m.shell.float == nil {
		t.Fatal("help isn't up")
	}
	h.resize(100, 50)
	h.press("esc")
	wantFocusAt(t, h, "help closed", BlockTerminal)
}

func TestStripArrowTakesNoDrop(t *testing.T) {
	h := narrowWindow(t, 130)
	h.resize(130, 16)
	r, _ := h.m.blockRect(BlockProjects)
	h.m.shell.projects.Drop(h.m, Drag{From: BlockList, Tab: "1a1"}, 2, r.H-3)
	h.srv.none(t, protocol.TypeMoveTab)
	h.m.shell.projects.Drop(h.m, Drag{From: BlockList, Tab: "1a1"}, 2, 2)
	if got := h.srv.take(); !slices.ContainsFunc(got, func(m protocol.Message) bool { return m.Type == protocol.TypeMoveTab && m.Project == "inout" }) {
		t.Errorf("a drop on InOu sent %+v", got)
	}
}

func TestCopyModePutsTheColumnAway(t *testing.T) {
	h := narrowWindow(t, 100)
	_, rows := h.m.tabArea()
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "1a1", Rows: rows, Full: true, Lines: map[int]string{0: "hi"}, Cursor: &protocol.Cursor{}})
	h.press("ctrl+shift+h", "ctrl+b", "[")
	if h.m.mode != modeCopy {
		t.Fatal("not in copy mode")
	}
	wantFocusAt(t, h, "copy mode", BlockTerminal)
}

// Search from the strip itself slides too, though focus was in column 1.
func TestStripSearchSlides(t *testing.T) {
	h := narrowWindow(t, 130)
	h.m.set.Motion = "on"
	h.press("ctrl+shift+h", "h", "/")
	if h.m.slide == nil {
		t.Error("search didn't slide out")
	}
}

// Without the columns the bottom bar counts the decisions waiting, whole at
// the narrowest rail with column 2 out.
func TestRailCountsDecisions(t *testing.T) {
	h := narrowWindow(t, layout.RailFrom)
	withDecisions(h, "◆3 ◇2")
	h.m.Focus(BlockList)
	if bar := shellBarText(h); !strings.Contains(bar, "need you") || !strings.Contains(bar, "◆ 3") {
		t.Errorf("the bottom bar is %q, want what waits and ◆ 3", bar)
	}
	h.resize(130, 50)
	if bar := shellBarText(h); !strings.Contains(bar, "◆ 3") {
		t.Errorf("beside the strip the bar lost the decision count: %q", bar)
	}
}

// With vim off the arrows do it all, and the hint names them.
func TestNarrowVimOff(t *testing.T) {
	h := narrowWindow(t, 130)
	h.m.set.Vim = false
	h.m.nav = keys.NewNav(false)
	h.m.Focus(BlockList)
	if got := hintLine(h.m.barHints()); !strings.Contains(got, "← projects · ↑/↓ move") {
		t.Errorf("the hints are %q", got)
	}
	h.press("left")
	wantFocusAt(t, h, "left", BlockProjects)
	h.press("down")
	h.answer()
	if h.m.project != "plug" {
		t.Errorf("down went to %q, want plug", h.m.project)
	}
	h.resize(100, 50)
	h.press("ctrl+shift+b", "right")
	wantFocusAt(t, h, "right from column 1", BlockList)
}

// Column 1 slides out when the window narrows with search being typed in it.
// The palette A opened over search stays, as focus hasn't moved.
func TestResizeKeepsThePaletteOverAColumn(t *testing.T) {
	h := narrowWindow(t, 200)
	h.m.Focus(BlockProjects)
	h.press("/")
	typeText(h, "in")
	h.press("ctrl+alt+p")
	typeText(h, "al")
	if !h.m.paletteUp() {
		t.Fatal("the palette isn't up")
	}
	h.resize(130, 50)
	if h.m.shell.over == 0 {
		t.Fatal("no column is out, so this tests nothing")
	}
	if !h.m.paletteUp() || h.m.palette.input.Value() != "al" {
		t.Fatalf("after the resize palette up %v, want it up with al typed", h.m.paletteUp())
	}
}

// Stepping through column 1 shows where it has got to with the columns
// hidden, or as the strip: the rail and the strip mark what column 1 does.
func TestStepsShowWithoutTheColumns(t *testing.T) {
	for _, c := range []struct{ w, left int }{{100, 4}, {120, 10}} {
		h := stepWindow(t, "a1")
		h.resize(c.w, 50)
		marked := func() string {
			var at []string
			for _, l := range h.leftOf(c.left) {
				if strings.HasPrefix(l, "│▎") {
					at = append(at, strings.Trim(l, "│▎ "))
				}
			}
			return strings.Join(at, ",")
		}
		was := marked() + shellBarText(h)
		for i, want := range []string{"·", "·", "", "✳", "⌂", "·"} { // Beta, Gamma, Everything, ..., Alpha
			h.press(nextPlaceKey)
			h.answerAll()
			got, bar := marked(), shellBarText(h)
			if c.w == 100 && got != want {
				t.Errorf("%d wide, step %d (%s): the rail marks %q, want %q", c.w, i+1, col1Place(h), got, want)
			}
			if everything := col1Place(h) == "Everything"; strings.Contains(bar, "All projects") != (everything && c.w == 100) {
				t.Errorf("%d wide, on %s: the bar is %q", c.w, col1Place(h), bar)
			}
			now := strings.Join(h.leftOf(c.left), "\n") + bar
			if now == was {
				t.Errorf("%d wide: step %d, to %s, changes nothing drawn", c.w, i+1, col1Place(h))
			}
			was = now
		}
	}
}
