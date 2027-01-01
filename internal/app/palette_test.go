package app

import (
	"image/color"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

func noVim(t *testing.T) (s settings.Settings) {
	t.Helper()
	s = testSettings(t)
	s.Vim = false
	return s
}

func typeText(h *harness, s string) {
	for _, r := range s {
		// A real terminal sends a space with its text.
		h.update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// rowsOf is the palette box's rows, without the columns beside it or the
// frame above it.
func rowsOf(h *harness) []string {
	x, y, w, ht := h.m.paletteRect()
	var out []string
	for _, l := range strings.Split(h.plain(), "\n")[y : y+ht] {
		r := []rune(l)
		out = append(out, string(r[min(x, len(r)):min(x+w, len(r))]))
	}
	return out
}

func indexOfRow(rows []string, sub string) int {
	for i, r := range rows {
		if strings.Contains(r, sub) {
			return i
		}
	}
	return -1
}

func TestPaletteListsSessionsThenActions(t *testing.T) {
	h := start(t, testSettings(t), 120, 70, threeTabs)
	h.press("ctrl+alt+p")
	if !h.m.paletteUp() {
		t.Fatal("ctrl+alt+p should open the palette")
	}
	rows := rowsOf(h)
	zsh, claude, logs := indexOfRow(rows, "zsh"), indexOfRow(rows, "claude"), indexOfRow(rows, "logs")
	newTab := indexOfRow(rows, "New shell")
	if zsh < 0 || claude < 0 || logs < 0 || newTab < 0 {
		t.Fatalf("missing rows:\n%s", h.plain())
	}
	if !(zsh < claude && claude < logs && logs < newTab) {
		t.Fatalf("tabs then actions, in order:\n%s", h.plain())
	}
	if !strings.Contains(rows[newTab], "^t") {
		t.Fatalf("an action shows its key: %q", rows[newTab])
	}
	if at := indexOfRow(rows, "Close tab"); at < 0 || !strings.Contains(rows[at], "^b x") {
		t.Fatalf("an action with no direct key shows the prefix form:\n%s", h.plain())
	}
	if !strings.Contains(rows[zsh], "· Top level") {
		t.Fatalf("a loose tab is under Top level: %q", rows[zsh])
	}
	if !strings.HasPrefix(rows[1], "│ ⌕ ") {
		t.Fatalf("the title row isn't the query after its mark: %q", rows[1])
	}
}

func TestPaletteScrollsToTheSelection(t *testing.T) {
	h := start(t, testSettings(t), 120, 20, threeTabs)
	h.press("ctrl+alt+p", "esc", "G")
	if !strings.Contains(strings.Join(rowsOf(h), "\n"), "Stop InOut and every tab") {
		t.Fatalf("the last row scrolls into view:\n%s", h.plain())
	}
	h.press("g", "g")
	if !strings.Contains(strings.Join(rowsOf(h), "\n"), "SESSIONS") {
		t.Fatalf("and back up with its title:\n%s", h.plain())
	}
}

func TestPaletteShowsOverriddenKeys(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"new-tab": "ctrl+n"}
	h := start(t, s, 120, 40, threeTabs)
	h.press("ctrl+alt+p")
	rows := rowsOf(h)
	if r := rows[indexOfRow(rows, "New shell")]; !strings.Contains(r, "^n") || strings.Contains(r, "^t") {
		t.Fatalf("the user's key: %q", r)
	}
}

func TestPaletteOpensFromThePrefix(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+b", "/")
	if !h.m.paletteUp() || h.m.palette.command {
		t.Fatalf("prefix / opens it, not for commands:\n%s", h.plain())
	}
	h.press("esc", "esc")
	if h.m.mode != modeTab || h.m.OpenFloatNow() != nil {
		t.Fatal("esc twice closes with vim on")
	}
	h.press("ctrl+b", ":")
	if !h.m.paletteUp() || !h.m.palette.command {
		t.Fatalf("prefix : opens it for commands:\n%s", h.plain())
	}
}

func TestPaletteFuzzyMatch(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "zsh", Kind: "shell", Order: 0},
		{ID: "b", Name: "Kitty key encoding", Kind: "shell", Order: 1},
		{ID: "c", Name: "keep it tidy", Kind: "shell", Order: 2},
	}
	h := start(t, testSettings(t), 120, 40, tabs)
	h.press("ctrl+alt+p")
	typeText(h, "kit")
	rows := rowsOf(h)
	kitty := indexOfRow(rows, "Kitty key encoding")
	if kitty < 0 || indexOfRow(rows, "zsh") >= 0 {
		t.Fatalf("non-matches go:\n%s", h.plain())
	}
	if other := indexOfRow(rows, "keep it tidy"); other >= 0 && other < kitty {
		t.Fatalf("the best match is first:\n%s", h.plain())
	}
	h.press("enter")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "b" {
		t.Fatalf("enter opens the highlighted tab: %+v", s)
	}
	if h.m.mode != modeTab || h.m.OpenFloatNow() != nil {
		t.Fatal("it closes")
	}
}

func TestPaletteEnterRunsAction(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.srv.take()
	h.press("ctrl+alt+p")
	typeText(h, "new tab")
	h.press("enter")
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "shell" {
		t.Fatalf("New shell: %+v", n)
	}
	h.press("ctrl+alt+p")
	typeText(h, "new cl")
	h.press("enter")
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "claude" {
		t.Fatalf("New Claude: %+v", n)
	}
}

// "new tab" finds the action by its name from before, over a session whose
// name has the words in it.
func TestPaletteNewTabIsAShell(t *testing.T) {
	tabs := slices.Clone(threeTabs)
	tabs[1].Name = "Fix new tab keys"
	h := start(t, testSettings(t), 120, 40, tabs)
	h.srv.take()
	for _, words := range []string{"new tab", "new shell", "shell"} {
		h.press("ctrl+alt+p")
		typeText(h, words)
		h.press("enter")
		if n := h.srv.last(t, protocol.TypeNew); n.Kind != "shell" {
			t.Fatalf("%q: %+v", words, n)
		}
		h.srv.take()
	}
}

func TestPaletteActionDoesWhatItsKeyDoes(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.srv.take()
	h.press("ctrl+alt+p")
	typeText(h, "next")
	h.press("enter")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "b" {
		t.Fatalf("Next tab: %+v", s)
	}
	// Close tab on a running tab asks first, as its key does.
	h.press("ctrl+alt+p")
	typeText(h, "close")
	h.press("enter")
	if h.m.mode != modeConfirm {
		t.Fatalf("mode %v", h.m.mode)
	}
	h.arm()
	h.press("n")
	if h.m.mode != modeTab || h.m.OpenFloatNow() != nil {
		t.Fatal("back to the tab")
	}
	// An action with no handler yet is listed and does nothing.
	h.press("ctrl+alt+p")
	typeText(h, "zoom")
	h.press("enter")
	if h.m.mode != modeTab || h.m.OpenFloatNow() != nil {
		t.Fatal("it closes")
	}
}

func TestPaletteArgumentsOnlyFromTheColon(t *testing.T) {
	h := start(t, testSettings(t), 120, 60, threeTabs)
	h.srv.take()
	h.press("ctrl+alt+p")
	typeText(h, "tab left")
	if indexOfRow(rowsOf(h), "tab left") < 0 {
		t.Fatal("the query stays whole")
	}
	h.press("enter")
	h.srv.none(t, protocol.TypeRename)
	h.m.CloseFloat()
	// With the : key, a first word that isn't the start of the action's name isn't a command.
	h.press("ctrl+b", ":")
	typeText(h, "tab left")
	h.press("enter")
	h.srv.none(t, protocol.TypeRename)
	h.m.CloseFloat()
	// And a prefix of it is.
	h.press("ctrl+b", ":")
	typeText(h, "ren x")
	h.press("enter")
	if r := h.srv.last(t, protocol.TypeRename); r.Name != "x" {
		t.Fatalf("%+v", r)
	}
}

func TestPaletteLeftRightMoveTheQuery(t *testing.T) {
	for _, vim := range []bool{true, false} {
		s := testSettings(t)
		s.Vim = vim
		h := start(t, s, 120, 40, threeTabs)
		h.press("ctrl+alt+p")
		typeText(h, "ab")
		h.press("left")
		typeText(h, "x")
		if got := h.m.palette.input.Value(); got != "axb" {
			t.Fatalf("vim %v: left: %q", vim, got)
		}
		h.press("right", "right")
		typeText(h, "y")
		if got := h.m.palette.input.Value(); got != "axby" {
			t.Fatalf("vim %v: right: %q", vim, got)
		}
	}
}

func TestPaletteHasNoGoToTabActions(t *testing.T) {
	h := start(t, testSettings(t), 120, 60, threeTabs)
	h.press("ctrl+alt+p")
	if strings.Contains(h.plain(), "Go to tab") {
		t.Fatal("the tab section opens tabs")
	}
}

func TestPaletteLeavesAScrolledBackTabAlone(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+alt+p")
	h.m.scroll.on = true
	typeText(h, "ab")
	if !h.m.scroll.on {
		t.Fatal("a key typed in the palette sent the tab under it back to live")
	}
}

func TestPaletteRenameArgument(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.srv.take()
	h.press("ctrl+b", ":")
	typeText(h, "rename holder ring")
	h.press("enter")
	r := h.srv.last(t, protocol.TypeRename)
	if r.Tab != "a" || r.Name != "holder ring" {
		t.Fatalf("rename: %+v", r)
	}
	if h.m.mode != modeTab || h.m.OpenFloatNow() != nil {
		t.Fatal("closed")
	}
	// Without an argument it opens the rename field, as its key does.
	h.press("ctrl+alt+p")
	typeText(h, "rename")
	h.press("enter")
	if h.m.mode != modeRename {
		t.Fatalf("mode %v", h.m.mode)
	}
}

func TestPaletteLettersGoToQuery(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+alt+p")
	h.press("j", "k", "g")
	if got := h.m.palette.input.Value(); got != "jkg" {
		t.Fatalf("query %q", got)
	}
	before := h.m.palette.sel
	h.press("ctrl+j")
	h.press("ctrl+k")
	h.press("down")
	h.press("up")
	if h.m.palette.sel != before {
		// jkg matches little, but the moves must not change the query.
		t.Logf("sel moved %d -> %d", before, h.m.palette.sel)
	}
	if got := h.m.palette.input.Value(); got != "jkg" {
		t.Fatalf("the move keys leave the query: %q", got)
	}
}

func TestPaletteMovesWithAlwaysKeysAndCtrlJK(t *testing.T) {
	for _, vim := range []bool{true, false} {
		s := testSettings(t)
		s.Vim = vim
		h := start(t, s, 120, 40, threeTabs)
		h.press("ctrl+alt+p")
		if h.m.palette.sel != 0 {
			t.Fatal("starts on the first row")
		}
		h.press("down")
		h.press("ctrl+j")
		h.press("ctrl+n")
		if h.m.palette.sel != 3 {
			t.Fatalf("vim %v: sel %d", vim, h.m.palette.sel)
		}
		h.press("ctrl+k")
		h.press("up")
		h.press("ctrl+p")
		if h.m.palette.sel != 0 {
			t.Fatalf("vim %v: sel %d", vim, h.m.palette.sel)
		}
		h.press("pgdown")
		if h.m.palette.sel == 0 {
			t.Fatal("pgdown")
		}
		h.press("pgup")
		if h.m.palette.sel != 0 {
			t.Fatal("pgup")
		}
	}
}

func TestPaletteTabJumpsSection(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+alt+p", "tab")
	if got := h.m.paletteResults()[h.m.palette.sel]; got.here == "" {
		t.Fatalf("tab goes to what can be done here: %+v", got)
	}
	h.press("tab")
	if got := h.m.paletteResults()[h.m.palette.sel]; got.kind != palAction || got.action != keys.NewTab {
		t.Fatalf("tab goes to the first action (there are no projects): %+v", got)
	}
	h.press("tab")
	if h.m.palette.sel != 0 {
		t.Fatal("and round again to the sessions")
	}
	h.press("shift+tab")
	if got := h.m.paletteResults()[h.m.palette.sel]; got.kind != palAction {
		t.Fatalf("shift+tab goes back round to the actions: %+v", got)
	}
}

func TestPaletteEscWithVimOff(t *testing.T) {
	h := start(t, noVim(t), 120, 40, threeTabs)
	h.press("ctrl+alt+p", "esc")
	if h.m.mode != modeTab || h.m.OpenFloatNow() != nil {
		t.Fatal("esc closes at once with vim off")
	}
	h.press("ctrl+alt+p")
	typeText(h, "j")
	if h.m.palette.input.Value() != "j" {
		t.Fatal("letters go to the query")
	}
}

func TestPaletteVimNormalMoves(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+alt+p")
	typeText(h, "tab")
	h.press("esc")
	if !h.m.paletteUp() || !h.m.palette.input.Normal() {
		t.Fatal("esc in insert goes to normal")
	}
	last := len(h.m.paletteResults()) - 1
	h.press("j")
	if h.m.palette.sel != 1 || h.m.palette.input.Value() != "tab" {
		t.Fatalf("j moves the results: sel %d", h.m.palette.sel)
	}
	h.press("j", "k")
	if h.m.palette.sel != 1 {
		t.Fatalf("k: %d", h.m.palette.sel)
	}
	h.press("G")
	if h.m.palette.sel != last {
		t.Fatalf("G: %d want %d", h.m.palette.sel, last)
	}
	h.press("g", "g")
	if h.m.palette.sel != 0 {
		t.Fatal("gg")
	}
	h.press("i", "s")
	if h.m.palette.input.Value() != "tasb" {
		t.Fatalf("i goes back to insert, where letters type: %q", h.m.palette.input.Value())
	}
	h.press("esc", "esc")
	if h.m.mode != modeTab || h.m.OpenFloatNow() != nil {
		t.Fatal("esc in normal closes")
	}
}

func TestPaletteVimNormalEditsTheQuery(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+alt+p")
	typeText(h, "ab cd")
	h.press("esc", "0", "x")
	if got := h.m.palette.input.Value(); got != "b cd" {
		t.Fatalf("0 x: %q", got)
	}
	h.press("d", "w")
	if got := h.m.palette.input.Value(); got != "cd" {
		t.Fatalf("dw: %q", got)
	}
	h.press("c", "w")
	typeText(h, "z")
	if got := h.m.palette.input.Value(); got != "z" || h.m.palette.input.Normal() {
		t.Fatalf("cw: %q", got)
	}
	h.press("esc", "h", "i", "y")
	if got := h.m.palette.input.Value(); got != "yz" {
		t.Fatalf("h then i: %q", got)
	}
	h.press("esc", "$", "a")
	typeText(h, "!")
	if got := h.m.palette.input.Value(); got != "yz!" {
		t.Fatalf("$ then a: %q", got)
	}
	h.press("esc", "b", "x")
	if got := h.m.palette.input.Value(); got != "z!" {
		t.Fatalf("b x: %q", got)
	}
}

func TestPaletteTakesAPaste(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.srv.take()
	h.press("ctrl+alt+p")
	h.update(tea.PasteMsg{Content: "hello"})
	if h.m.palette.input.Value() != "hello" {
		t.Fatal("the paste goes to the query")
	}
	h.srv.none(t, protocol.TypePaste)
}

func TestPaletteKeysNeverReachTheTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.srv.take()
	h.press("ctrl+alt+p")
	typeText(h, "abc")
	h.press("esc", "esc")
	h.srv.none(t, protocol.TypeKey)
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "x" {
		t.Fatal("once closed, keys go to the tab again")
	}
}

func TestPaletteFitsSmallWindows(t *testing.T) {
	h := start(t, testSettings(t), 40, 8, threeTabs)
	h.press("ctrl+alt+p")
	rows := h.view()
	if len(rows) != 8 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, r := range rows {
		if w := ansi.StringWidth(r); w > 40 {
			t.Fatalf("row %d is %d wide: %q", i, w, r)
		}
	}
	if !strings.Contains(h.plain(), "│ ⌕ ") {
		t.Fatal("still shows the query")
	}
	// Tall and wide: 100 by 30, centred on the terminal area.
	h = start(t, testSettings(t), 200, 50, threeTabs)
	h.press("ctrl+alt+p")
	_, term := h.m.floatAreas()
	box := rowsOf(h)
	if r := h.m.slotRect(h.m.OpenFloatNow()); r != FloatMedium(term) || r.W != 100 || r.H != 30 {
		t.Fatalf("the palette is at %+v", r)
	}
	if !strings.HasPrefix(box[0], "╭") || !strings.HasSuffix(box[0], "╮") || !strings.HasPrefix(box[29], "╰") || !strings.HasSuffix(box[29], "╯") {
		t.Fatalf("its border isn't at its edges:\n%s", strings.Join(box, "\n"))
	}
}

// sgrColours reads the colours a styled string sets, as "38;2;r;g;b" runs.
func firstSGR(t *testing.T, s string) string {
	t.Helper()
	s = strings.TrimPrefix(s, "\x1b[38;2;150;155;178m") // the muted colour Dim starts with
	i := strings.Index(s, "\x1b[")
	if i < 0 {
		t.Fatalf("no escape in %q", s)
	}
	j := strings.IndexByte(s[i:], 'm')
	return s[i+2 : i+j]
}

func TestDimLowersColours(t *testing.T) {
	red := "\x1b[38;2;200;100;50mred\x1b[0m"
	got := Dim(red, 0.3)
	if ansi.Strip(got) != "red" {
		t.Fatalf("text changed: %q", got)
	}
	if p := firstSGR(t, got); p != "38;2;140;70;35" {
		t.Fatalf("fg %q", p)
	}
	// Background, 256-colour and the basic 16 all go to truecolour, darker.
	if p := firstSGR(t, Dim("\x1b[48;2;100;100;100mx", 0.5)); p != "48;2;50;50;50" {
		t.Fatalf("bg %q", p)
	}
	if p := firstSGR(t, Dim("\x1b[38;5;196mx", 0.5)); p != "38;2;128;0;0" {
		t.Fatalf("256: %q", p)
	}
	if p := firstSGR(t, Dim("\x1b[1;31mx", 0.5)); !strings.HasPrefix(p, "1;38;2;") || strings.Contains(p, "31") {
		t.Fatalf("basic: %q", p)
	}
	if p := firstSGR(t, Dim("\x1b[101mx", 0.5)); !strings.HasPrefix(p, "48;2;") {
		t.Fatalf("bright bg: %q", p)
	}
}

func TestDimPlainCellsBecomeMuted(t *testing.T) {
	got := Dim("plain \x1b[1mbold\x1b[0m again", 0.3)
	if ansi.Strip(got) != "plain bold again" {
		t.Fatalf("text changed: %q", got)
	}
	// 969bb2 is the muted colour: 150,155,178.
	if !strings.HasPrefix(got, "\x1b[38;2;150;155;178m") || strings.Count(got, "38;2;150;155;178") != 2 {
		t.Fatalf("plain text and the text after a reset take the muted colour: %q", got)
	}
}

// Behind a float a light window gets paler, not darker.
func TestDimInTheLightTheme(t *testing.T) {
	got := dimWith("\x1b[38;2;0;0;0;48;2;200;200;200mx", 0.5, theme.Light())
	if !strings.Contains(got, "38;2;128;128;128;48;2;228;228;228") {
		t.Fatalf("%q", got)
	}
}

func TestDimKeepsWideCharactersAligned(t *testing.T) {
	row := "\x1b[38;2;200;0;0m日本語\x1b[0m ab \x1b[48;5;21m界\x1b[0m"
	got := Dim(row, 0.3)
	if ansi.Strip(got) != ansi.Strip(row) || ansi.StringWidth(got) != ansi.StringWidth(row) {
		t.Fatalf("width %d vs %d: %q", ansi.StringWidth(got), ansi.StringWidth(row), got)
	}
}

func TestDimLeavesOtherSequencesAlone(t *testing.T) {
	in := "\x1b]8;;http://x\x07link\x1b]8;;\x07\x1b[2J"
	got := Dim(in, 0.3)
	if !strings.Contains(got, "\x1b]8;;http://x\x07link\x1b]8;;\x07") || !strings.Contains(got, "\x1b[2J") {
		t.Fatalf("%q", got)
	}
}

func TestPaletteDimsTheTabUnderneath(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 39, Full: true,
		Lines: map[int]string{0: "\x1b[38;2;255;0;0mhello"}})
	if !strings.Contains(h.m.View().Content, "255;0;0") {
		t.Fatal("the tab is bright without the palette")
	}
	h.press("ctrl+alt+p")
	c := h.m.View().Content
	if strings.Contains(c, "255;0;0") || !strings.Contains(c, "hello") {
		t.Fatal("dimmed but still there")
	}
	// It keeps updating underneath.
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 39,
		Lines: map[int]string{0: "world"}})
	if !strings.Contains(h.plain(), "world") {
		t.Fatal("the screen keeps updating under the palette")
	}
}

// manyTabs is n tabs named after letters, so a typed number can only match
// by position unless a name is given a digit.
func manyTabs(n int, names map[int]string) []protocol.TabInfo {
	var out []protocol.TabInfo
	for i := 0; i < n; i++ {
		name := "tab" + strings.Repeat("x", i+1)
		if s, ok := names[i+1]; ok {
			name = s
		}
		out = append(out, protocol.TabInfo{ID: "id" + strconv.Itoa(i+1), Name: name, Kind: "shell", Order: i})
	}
	return out
}

func TestPaletteNumberFindsTheTab(t *testing.T) {
	for _, vim := range []bool{true, false} {
		for _, c := range []struct {
			query string
			want  int
		}{{"2", 2}, {"12", 12}, {" 2 ", 2}, {"1", 1}} {
			s := testSettings(t)
			s.Vim = vim
			h := start(t, s, 120, 60, manyTabs(12, map[int]string{5: "AB-2 work"}))
			h.press("ctrl+alt+p")
			typeText(h, c.query)
			res := h.m.paletteResults()
			if len(res) == 0 || res[0].tabID != "id"+strconv.Itoa(c.want) {
				t.Fatalf("vim %v %q: first result %+v, want tab %d", vim, c.query, res[:min(len(res), 1)], c.want)
			}
			if h.m.palette.sel != 0 {
				t.Fatalf("vim %v %q: highlight on row %d", vim, c.query, h.m.palette.sel)
			}
		}
	}
}

func TestPaletteNumberStillMatchesNames(t *testing.T) {
	for _, vim := range []bool{true, false} {
		s := testSettings(t)
		s.Vim = vim
		h := start(t, s, 120, 60, manyTabs(12, map[int]string{5: "AB-2 work"}))
		h.press("ctrl+alt+p")
		typeText(h, "2")
		var seen bool
		for _, it := range h.m.paletteResults() {
			seen = seen || it.tabID == "id5"
		}
		if !seen {
			t.Fatalf("vim %v: AB-2 should still match the number 2", vim)
		}
	}
}

func TestPaletteNumberWithNoSuchTabIsFuzzy(t *testing.T) {
	for _, vim := range []bool{true, false} {
		s := testSettings(t)
		s.Vim = vim
		h := start(t, s, 120, 60, manyTabs(12, map[int]string{5: "AB-13 work"}))
		h.press("ctrl+alt+p")
		typeText(h, "13")
		res := h.m.paletteResults()
		if len(res) != 1 || res[0].tabID != "id5" {
			t.Fatalf("vim %v: 13 has no tab, so only the name match: %+v", vim, res)
		}
	}
}

func TestPaletteNumberEnterOpensTheTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 60, manyTabs(12, nil))
	h.press("ctrl+alt+p")
	typeText(h, "12")
	h.press("enter")
	if h.m.focused != "id12" {
		t.Fatalf("focused %q, want id12", h.m.focused)
	}
}

// ---- the palette across projects (S09) ----

var palNow = time.Unix(1_800_000_000, 0)

var palProjects = []protocol.ProjectInfo{
	{ID: "sd", Name: "Picnic weekend", Ticket: "AB-642", Repo: "/work/kitchen-timer", Main: "sdm", Working: 1},
	{ID: "dr", Name: "Decisions revamp", Repo: "/work/inout", Main: "drm", NeedsYou: 1, Working: 3},
	{ID: "old", Name: "Old work", Archived: true},
}

var palTabs = []protocol.TabInfo{
	{ID: "h", Name: "harness", Kind: "claude", Role: "harness"},
	{ID: "loose", Name: "scratch shell", Kind: "shell"},
	{ID: "sdf", Name: "Forum", Kind: "forum", ProjectID: "sd"},
	{ID: "sdm", Name: "main", Kind: "claude", ProjectID: "sd", Key: "main"},
	{ID: "ab1c", Name: "1C Picnic weekend prompt", Kind: "claude", ProjectID: "sd", Key: "1C", Title: "Picnic weekend prompt",
		State: "working", Since: palNow.Add(-3 * time.Hour).Unix()},
	{ID: "ab1b", Name: "1B Expired sign-in prompt", Kind: "claude", ProjectID: "sd", Key: "1B", Title: "Expired sign-in prompt", State: "done"},
	{ID: "drf", Name: "Forum", Kind: "forum", ProjectID: "dr"},
	{ID: "drm", Name: "main", Kind: "claude", ProjectID: "dr", Key: "main"},
	{ID: "dr5k", Name: "5K Text box", Kind: "claude", ProjectID: "dr", Key: "5K", Title: "Text box", State: "needs_you"},
	{ID: "dr5f", Name: "5F Flagged one", Kind: "claude", ProjectID: "dr", Key: "5F", Title: "Flagged one", Look: "look at me"},
}

// palWindow is a 200×50 window in project (palette closed), with the
// clock fixed.
func palWindow(t *testing.T, project, on string) *harness {
	t.Helper()
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	h := start(t, s, 200, 50, nil)
	h.m.now = func() time.Time { return palNow }
	h.m.openOn = on
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: palTabs, Projects: palProjects, Project: project})
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{Commands: []protocol.PluginCommand{
		{ID: "notes.ask", Title: "Ask a question", Typed: "✳ Ask Claude", Plugin: "notes", PluginName: "Notes", Builtin: true},
	}}})
	h.srv.take()
	return h
}

func palLabels(res []palItem, kind palKind) []string {
	var out []string
	for _, it := range res {
		if it.kind == kind {
			out = append(out, it.label+"|"+it.right)
		}
	}
	return out
}

func TestPaletteGroups(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.press("ctrl+alt+p")
	res := h.m.paletteResults()
	var heads []int
	for _, it := range res {
		if len(heads) == 0 || heads[len(heads)-1] != it.group() {
			heads = append(heads, it.group())
		}
	}
	if !slices.Equal(heads, []int{paletteSessions, paletteHere, paletteProjects, paletteActions}) {
		t.Fatalf("groups %v", heads)
	}
	got := palLabels(res, palProject)
	want := []string{"AB-642 Picnic weekend · kitchen-timer|◌1", "Decisions revamp · inout|●1"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("projects %q, want %q (column 1's order, not the archived one)", got, want)
	}
	got = palLabels(res, palSession)
	want = []string{"Picnic weekend prompt 1C · AB-642|◌3h", "Expired sign-in prompt 1B · AB-642|✓",
		"Text box 5K · Decisions revamp|●", "Flagged one 5F · Decisions revamp|✦", "scratch shell · Top level|"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("sessions %q, want %q", got, want)
	}
	h.press("ctrl+alt+p", "esc")
	h = palWindow(t, "dr", "dr5k")
	h.press("ctrl+alt+p")
	if got := palLabels(h.m.paletteResults(), palSession); !strings.HasPrefix(got[0], "Text box 5K") || !strings.HasPrefix(got[len(got)-1], "scratch") {
		t.Fatalf("the window's project's sessions lead, the top level's come last: %q", got)
	}
	screen := strings.Join(rowsOf(h), "\n")
	for _, w := range []string{"PROJECTS", "SESSIONS", "ACTIONS"} {
		if !strings.Contains(screen, w) {
			t.Errorf("no %s heading:\n%s", w, screen)
		}
	}
}

func TestPaletteQuery(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.press("ctrl+alt+p")
	typeText(h, "ab642")
	var got []string
	for _, it := range h.m.paletteResults() {
		got = append(got, it.label+"|"+it.right)
	}
	want := []string{
		"AB-642 Picnic weekend · kitchen-timer|◌1",
		"Picnic weekend prompt 1C · AB-642|◌3h",
		"Expired sign-in prompt 1B · AB-642|✓",
		"Open AB-642's harness|^⇧s",
		"Open AB-642's forum|^b f",
		"Open AB-642's board|^b B",
		"Open AB-642's notes|^⇧e",
		"Open AB-642's changes|^b V",
		"Open AB-642's project settings|^b .",
		"✳ Ask Claude: “ab642”|^s",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows:\n%s\nwant:\n%s\n(a scattered-letter match must not flood the list)", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestPaletteOtherProjectHarnessNoKey(t *testing.T) {
	h := palWindow(t, "dr", "dr5k")
	h.press("ctrl+alt+p")
	typeText(h, "harness")
	find := func(res []palItem, label string) *palItem {
		for i := range res {
			if res[i].label == label {
				return &res[i]
			}
		}
		return nil
	}
	got := find(h.m.paletteResults(), "Open AB-642's harness")
	if got == nil || got.right != "" {
		t.Fatalf("another project's harness has no key: %+v", got)
	}
	if own := find(h.m.paletteResults(), "Open Decisions revamp's harness"); own == nil || own.right != "^⇧s" {
		t.Fatalf("the window's own harness has the key: %+v", own)
	}
}

func TestPaletteNoMainAgent(t *testing.T) {
	projects := []protocol.ProjectInfo{{ID: "sd", Name: "No agent", Ticket: "AB-1"}}
	h := start(t, testSettings(t), 200, 50, nil)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: palTabs[:2], Projects: projects, Project: "sd"})
	h.press("ctrl+alt+p")
	for _, it := range h.m.paletteResults() {
		if it.kind == palHarness {
			t.Fatalf("a project with no main agent has a harness row: %+v", it)
		}
	}
	if got := palLabels(h.m.paletteResults(), palForum); len(got) != 1 {
		t.Fatalf("its forum row stays: %q", got)
	}
}

func TestPaletteEnterProject(t *testing.T) {
	h := palWindow(t, "dr", "dr5k")
	h.press("ctrl+alt+p")
	typeText(h, "ab642")
	h.press("enter")
	h.follow(palTabs)
	if sel := h.m.Selection(); sel.Project != "sd" {
		t.Fatalf("selection %+v, want project sd", sel)
	}
	wantFocus(t, h, BlockTerminal, "picking a project")
}

func TestPaletteEnterSession(t *testing.T) {
	h := palWindow(t, "dr", "dr5k")
	h.m.Focus(BlockList)
	if h.m.shell.focus != BlockList {
		t.Fatalf("focus %v, want column 2 before the palette opens", h.m.shell.focus)
	}
	h.press("ctrl+alt+p")
	typeText(h, "expired")
	h.press("enter")
	h.follow(palTabs)
	if sel := h.m.Selection(); sel.Tab != "ab1b" || sel.Project != "sd" {
		t.Fatalf("selection %+v, want tab ab1b in sd", sel)
	}
	if h.m.shell.focus != BlockTerminal {
		t.Fatalf("focus %v, want the terminal", h.m.shell.focus)
	}
}

func TestPaletteEnterForum(t *testing.T) {
	h := palWindow(t, "dr", "dr5k")
	h.press("ctrl+alt+p")
	typeText(h, "ab642")
	for i, it := range h.m.paletteResults() {
		if it.kind == palForum {
			h.m.palette.sel = i
		}
	}
	h.press("enter")
	h.srv.none(t, protocol.TypeForum) // it's open already
	if s := h.m.Selection(); s.Tab != "sdf" {
		t.Fatalf("on %+v, want AB-642's forum", s)
	}
}

func TestPaletteEmptyGroupHidden(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.press("ctrl+alt+p")
	typeText(h, "quit")
	rows := strings.Join(rowsOf(h), "\n")
	if strings.Contains(rows, "PROJECTS") || strings.Contains(rows, "SESSIONS") {
		t.Fatalf("a group with no rows has a heading:\n%s", rows)
	}
	if !strings.Contains(rows, "ACTIONS") {
		t.Fatal("the actions group is gone")
	}
}

func TestPaletteNotSessions(t *testing.T) {
	h := palWindow(t, "dr", "dr5k")
	h.press("ctrl+alt+p")
	for _, it := range h.m.paletteResults() {
		if it.kind != palSession {
			continue
		}
		switch it.tabID {
		case "h", "sdf", "sdm", "drf", "drm":
			t.Errorf("%q is not a session", it.label)
		}
	}
}

func TestPaletteLongName(t *testing.T) {
	tabs := []protocol.TabInfo{{ID: "a", Name: "a very long session name that cannot possibly fit in a narrow float", Kind: "claude", State: "done"}}
	h := start(t, testSettings(t), 70, 30, nil)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	h.press("ctrl+alt+p")
	rows := rowsOf(h)
	row := rows[indexOfRow(rows, "a very long")]
	if !strings.Contains(row, "…") || !strings.HasSuffix(strings.TrimRight(strings.TrimSuffix(strings.TrimRight(row, " "), "│"), " "), "✓") {
		t.Fatalf("a long name ends … and keeps its state: %q", row)
	}
}

func TestPaletteProjectTicketNotTwice(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, nil)
	projects := []protocol.ProjectInfo{{ID: "p", Name: "AB-642 Picnic weekend", Ticket: "AB-642"}}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: nil, Projects: projects})
	h.press("ctrl+alt+p")
	if got := palLabels(h.m.paletteResults(), palProject); len(got) != 1 || got[0] != "AB-642 Picnic weekend|" {
		t.Fatalf("project %q", got)
	}
}

func TestPaletteMarks(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	th := h.m.theme
	cases := []struct {
		p    protocol.ProjectInfo
		want string
		fg   color.Color
	}{
		{protocol.ProjectInfo{NeedsYou: 2, Working: 1}, "●2", th.NeedsYou},
		{protocol.ProjectInfo{Flagged: 1, Working: 1}, "✦1", th.NeedsYou},
		{protocol.ProjectInfo{Working: 4, Done: 1}, "◌4", th.Working},
		{protocol.ProjectInfo{Done: 3}, "✓", th.Done},
		{protocol.ProjectInfo{}, "", nil},
	}
	for _, c := range cases {
		got, st := h.m.projectMark(c.p)
		if got != c.want {
			t.Errorf("%+v: %q, want %q", c.p, got, c.want)
		}
		if c.fg != nil && !sameColour(st.GetForeground(), c.fg) {
			t.Errorf("%+v: colour %v, want %v", c.p, st.GetForeground(), c.fg)
		}
	}
	tabs := []struct {
		t    protocol.TabInfo
		want string
		fg   color.Color
	}{
		{protocol.TabInfo{State: "needs_you", Look: "x"}, "●", th.NeedsYou},
		{protocol.TabInfo{State: "working", Look: "x", Since: palNow.Unix()}, "✦", th.NeedsYou},
		{protocol.TabInfo{State: "working", Since: palNow.Add(-4 * time.Minute).Unix()}, "◌4m", th.Working},
		{protocol.TabInfo{State: "working"}, "◌", th.Working}, // no start time yet
		{protocol.TabInfo{State: "done"}, "✓", th.Done},
		{protocol.TabInfo{}, "", nil},
	}
	for _, c := range tabs {
		got, st := h.m.stateMark(c.t, palNow)
		if got != c.want {
			t.Errorf("%+v: %q, want %q", c.t, got, c.want)
		}
		if c.fg != nil && !sameColour(st.GetForeground(), c.fg) {
			t.Errorf("%+v: colour %v, want %v", c.t, st.GetForeground(), c.fg)
		}
	}
}

func TestPaletteDrawsMarksInTheirColour(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.press("ctrl+alt+p")
	buf := screenOfView(h)
	x, y, w, _ := h.m.paletteRect()
	for row := y; row < y+20; row++ {
		var line strings.Builder
		for col := x; col < x+w; col++ {
			if c := buf.CellAt(col, row); c != nil {
				line.WriteString(c.Content)
			}
		}
		if !strings.Contains(line.String(), "Text box 5K") {
			continue
		}
		for col := x + w - 2; col > x; col-- {
			if c := buf.CellAt(col, row); c != nil && c.Content == "●" {
				if !sameColour(c.Style.Fg, h.m.theme.NeedsYou) {
					t.Fatalf("the ● is %v, want %v", c.Style.Fg, h.m.theme.NeedsYou)
				}
				return
			}
		}
	}
	t.Fatal("no ● drawn on the Text box row")
}

func TestPaletteFuzzyKeepsEveryMatch(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, nil)
	projects := []protocol.ProjectInfo{{ID: "d", Name: "Decisions revamp"}, {ID: "r", Name: "Dry run"}}
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: projects})
	h.press("ctrl+alt+p")
	typeText(h, "dr")
	got := palLabels(h.m.paletteResults(), palProject)
	if len(got) != 2 || !strings.HasPrefix(got[0], "Dry run") || !strings.HasPrefix(got[1], "Decisions revamp") {
		t.Fatalf("projects %q, want Dry run then Decisions revamp", got)
	}
}

func TestPaletteScatteredProjectKeepsItsSessions(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.press("ctrl+alt+p")
	typeText(h, "dcsn")
	var names []string
	for _, it := range h.m.paletteResults() {
		if it.kind == palSession && strings.HasSuffix(it.label, "Decisions revamp") {
			names = append(names, it.label)
		}
	}
	if len(names) == 0 {
		t.Fatal("a project matched by scattered letters lost its sessions")
	}
}

func TestPaletteActionRowsNeedTheQueryWhole(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.press("ctrl+alt+p")
	forums := func(q string) []string {
		h.m.palette.input = NewInput(q, true)
		return palLabels(h.m.paletteResults(), palForum)
	}
	if matchScore("opfm", "Open AB-642's forum") < 0 {
		t.Fatal("opfm isn't scattered in a forum's row: nothing is tested")
	}
	if got := forums("opfm"); len(got) != 0 {
		t.Errorf("opfm lists %q for scattered letters", got)
	}
	if got := forums("Forum"); len(got) != 2 {
		t.Errorf("forum lists %q, want every project's", got)
	}
	if got := forums("dcsn"); len(got) != 1 || !strings.Contains(got[0], "Decisions revamp") {
		t.Errorf("a project that matches keeps its rows: %q", got)
	}
}

func TestPaletteIsFloat(t *testing.T) {
	for _, open := range [][]string{{"ctrl+alt+p"}, {"ctrl+b", ":"}, {"ctrl+b", "/"}} {
		for _, close := range [][]string{{"esc", "esc"}, {"ctrl+alt+p"}} {
			h := shellHarness(t)
			h.m.Focus(BlockList)
			h.press(open...)
			if f := h.m.OpenFloatNow(); f == nil || f.Name() != "palette" {
				t.Fatalf("%v: float %v, want the palette", open, f)
			}
			h.press(close...)
			if h.m.OpenFloatNow() != nil || h.m.palette != nil {
				t.Fatalf("%v didn't close the palette", close)
			}
			wantFocus(t, h, BlockList, "closing the palette")
		}
	}
}

// Typing is never the palette's own key, even when its key is a letter.
func TestPaletteOwnKeyIsNotTyping(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"palette": "p"}
	h := start(t, s, 200, 50, threeTabs)
	h.press("p")
	if !h.m.paletteUp() {
		t.Fatal("p isn't the palette's key: nothing is tested")
	}
	h.press("p")
	if h.m.palette == nil || h.m.palette.input.Value() != "p" {
		t.Fatal("p isn't typed in the palette")
	}
}

func TestPaletteClickOutsideCloses(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+alt+p")
	h.clicked(34, 12) // column 2, under its rows
	if h.m.OpenFloatNow() != nil || h.m.palette != nil {
		t.Fatal("a click outside left the palette open")
	}
	wantFocus(t, h, BlockTerminal, "the click on column 2")
}

func TestPaletteClickRowGoes(t *testing.T) {
	h := palWindow(t, "dr", "dr5k")
	h.press("ctrl+alt+p")
	x, y := inPalette(t, h, "Expired sign-in prompt 1B")
	h.clicked(x, y)
	h.follow(palTabs)
	if sel := h.m.Selection(); sel.Tab != "ab1b" || h.m.OpenFloatNow() != nil {
		t.Fatalf("selection %+v, float %v", sel, h.m.OpenFloatNow())
	}
	wantFocus(t, h, BlockTerminal, "a click on a session's row")
}

func TestBottomBarPaletteHint(t *testing.T) {
	h := shellHarness(t)
	h.clicked(barX(t, h, "^⌥p palette"), 49)
	if !h.m.paletteUp() {
		t.Fatalf("float %v, want the palette", h.m.OpenFloatNow())
	}
}

func TestFootHelpClick(t *testing.T) {
	h := shellHarness(t)
	_, y := at(t, h, "^⇧? help  ")
	h.clicked(2, y)
	if !h.m.helpUp() {
		t.Fatalf("float %v, want help", h.m.OpenFloatNow())
	}
}

// The palette opens over another float, and an action that opens a float from
// it leaves only that one.
func TestPaletteOneFloatAtATime(t *testing.T) {
	h := shellHarness(t)
	h.m.Focus(BlockList)
	f := &testFloat{name: "f"}
	h.m.OpenFloat(f)
	h.m.do(keys.Palette)
	if !h.m.paletteUp() || f.closed != 0 || len(h.m.shell.under) != 1 {
		t.Fatalf("float %v, the one under closed %d times", h.m.OpenFloatNow(), f.closed)
	}
	typeText(h, "help")
	h.press("enter")
	if !h.m.helpUp() || h.m.palette != nil || h.m.help == nil || f.closed != 1 || len(h.m.shell.under) != 0 {
		t.Fatalf("float %v, want help alone", h.m.OpenFloatNow())
	}
	h.press("esc")
	wantFocus(t, h, BlockList, "closing help")
}

func TestPaletteCursorInTheQuery(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+alt+p")
	typeText(h, "日ab")
	h.press("left")
	x, y, _, _ := h.m.paletteRect()
	if c := h.m.View().Cursor; c == nil || c.X != x+2+2+3 || c.Y != y+1 {
		t.Fatalf("cursor %+v, want %d,%d", c, x+7, y+1)
	}
}

func TestPaletteEditingKeys(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+alt+p")
	typeText(h, "one AB-642")
	for _, c := range []struct {
		key, want string
		at        int
	}{
		{"home", "one AB-642", 0}, {"end", "one AB-642", 10}, {"super+left", "one AB-642", 0}, {"super+right", "one AB-642", 10},
		{"alt+left", "one AB-642", 4}, {"alt+right", "one AB-642", 10}, {"alt+backspace", "one ", 4}, {"super+backspace", "", 0},
	} {
		h.press(c.key)
		if in := h.m.palette.input; in.Value() != c.want || in.Cursor() != c.at {
			t.Fatalf("%s: %q at %d, want %q at %d", c.key, in.Value(), in.Cursor(), c.want, c.at)
		}
	}
}

// An offer waits until the palette or help closes: it would take the keys
// being typed.
func TestOfferWaitsForThePalette(t *testing.T) {
	for _, open := range []string{"ctrl+alt+p", "ctrl+shift+?"} {
		h, _ := noteHarness(t)
		h.press(open)
		h.server(offerMsg("o1"))
		if h.m.mode != modeTab || h.m.offer != nil {
			t.Fatalf("%s: the offer came up over the float", open)
		}
		h.press("esc", "esc")
		if h.m.mode != modeOffer {
			t.Fatalf("%s: the offer didn't come up once it closed: mode %v", open, h.m.mode)
		}
	}
}

// Over a scrolled back tab the bottom bar has the palette's hints.
func TestPaletteHintsOverAScrolledBackTab(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+alt+p")
	h.m.scroll.on = true
	if bar := strings.Split(h.plain(), "\n")[49]; !strings.HasPrefix(bar, "⏎ go · tab next group · ^j/k move · ⌥t open only · ⌥s closed only · esc esc close") {
		t.Fatalf("bar %q", bar)
	}
}

// A project called something ending in s takes only the apostrophe.
func TestPaletteProjectEndingInS(t *testing.T) {
	projects := []protocol.ProjectInfo{{ID: "plug", Name: "InOut plugins", Main: "m"}}
	tabs := []protocol.TabInfo{{ID: "m", Name: "main", Key: "main", Kind: "claude", ProjectID: "plug"}}
	h := col1Window(t, projects, tabs, "m")
	h.press("ctrl+alt+p")
	typeText(h, "inout plugins")
	var got []string
	for _, it := range h.m.paletteResults() {
		if it.kind == palHarness || it.kind == palForum {
			got = append(got, it.label)
		}
	}
	if want := "Open InOut plugins' harness|Open InOut plugins' forum"; strings.Join(got, "|") != want {
		t.Errorf("%q, want %q", strings.Join(got, "|"), want)
	}
}

// A project's forum and harness are found by its name then the word, with no
// apostrophe or s, and enter goes there rather than to Ask Claude.
func TestPaletteProjectThenForumOrHarness(t *testing.T) {
	projects := append(slices.Clone(palProjects), protocol.ProjectInfo{ID: "plug", Name: "InOut plugins", Main: "pm"})
	tabs := append(slices.Clone(palTabs), protocol.TabInfo{ID: "pm", Name: "main", Key: "main", Kind: "claude", ProjectID: "plug"})
	h := palWindow(t, "sd", "ab1c")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "sd"})
	h.press("ctrl+alt+p")
	const sd, plug = "Open AB-642's forum", "Open InOut plugins' forum"
	for _, c := range []struct{ query, want string }{
		{"plugins forum", plug},
		{"pluginsforum", plug},
		{"inout plugins forum", plug},
		{"plugins' forum", plug},
		{"ab642 forum", sd},
		{"ab-642 forum", sd},
		{"ab-642's forum", sd},
		{"open ab642 forum", sd},
		{"picnic weekend forum", sd},
		{"open picnic weekend forum", sd},
		{"ab642 harness", "Open AB-642's harness"},
		{"ab642 notes", "Open AB-642's notes"},
		{"plugins notes", "Open InOut plugins' notes"},
	} {
		h.m.palette.input = NewInput("", false)
		typeText(h, c.query)
		res := h.m.paletteResults()
		var got []string
		ask := -1
		for i, it := range res {
			switch it.kind {
			case palForum, palHarness, palNotes:
				got = append(got, it.label)
				if ask >= 0 {
					t.Errorf("%q lists %q under Ask Claude", c.query, it.label)
				}
			case palTyped:
				ask = i
			}
		}
		if strings.Join(got, "|") != c.want {
			t.Errorf("%q lists %q, want only %q", c.query, got, c.want)
			continue
		}
		if ask < 0 {
			t.Errorf("%q lost Ask Claude", c.query)
		}
		if on := res[h.m.palette.sel].label; on != c.want {
			t.Errorf("%q highlights %q, want %q", c.query, on, c.want)
		}
	}
	// Letters that only meet across two words aren't the name then the word.
	h.m.palette.input = NewInput("sforum", false)
	if got := palLabels(h.m.paletteResults(), palForum); len(got) != 0 {
		t.Errorf("sforum lists %q", got)
	}
}

// Opening a forum from a column puts focus in the terminal, where it opens.
func TestPaletteForumFocusesTheTerminal(t *testing.T) {
	h := findWindow(t, "5k1")
	h.m.Focus(BlockList)
	h.press("ctrl+alt+p")
	typeText(h, "open ab-642's forum")
	h.press("enter")
	if msg := h.srv.last(t, protocol.TypeForum); msg.Project != "sd" {
		t.Fatalf("asked for %q's forum", msg.Project)
	}
	wantFocus(t, h, BlockTerminal, "opening a forum")
}

func TestCmdKOpensThePalette(t *testing.T) {
	h := shellHarness(t)
	h.press("super+k")
	if !h.m.paletteUp() {
		t.Fatalf("float %v, want the palette", h.m.OpenFloatNow())
	}
	h.press("super+k")
	if h.m.OpenFloatNow() != nil {
		t.Fatalf("cmd+k again left %v open", h.m.OpenFloatNow())
	}
}

// Help and the palette show ctrl+alt+p first with cmd+k beside it, and the bar
// only the first: many terminals keep cmd+k for themselves, so it's never the
// only one.
func TestPaletteKeysShowCmdKSecond(t *testing.T) {
	for name, c := range map[string]struct {
		own              map[string]string
		bar, short, help string
	}{
		"default keys":         {nil, "^⌥p", "^⌥p/⌘k", "ctrl+alt+p / cmd+k"},
		"on another key":       {map[string]string{"palette": "ctrl+alt+o"}, "^⌥o", "^⌥o", "ctrl+alt+o"},
		"ctrl+alt+p taken":     {map[string]string{"zoom": "ctrl+alt+p"}, "^b :", "^b :/⌘k", "ctrl+b : / cmd+k"},
		"cmd+k taken":          {map[string]string{"zoom": "cmd+k"}, "^⌥p", "^⌥p", "ctrl+alt+p"},
		"without a direct key": {map[string]string{"palette": ""}, "^b :", "^b :", "ctrl+b :"},
	} {
		s := noVim(t)
		s.Keys = c.own
		h := start(t, s, 200, 50, threeTabs)
		if got := h.m.terminalHints()[1]; got.Key != c.bar || got.Label != "palette" {
			t.Errorf("%s: the bar's hint is %+v, want %q", name, got, c.bar)
		}
		_, by := helpGroups(helpKeyLines(h.m.keymap, nil, true))
		if !slices.Contains(by["FLOATS (WHAT OPENS OVER THE REST)"], helpRow{Keys: c.help, What: "palette, which has every action"}) {
			t.Errorf("%s: help lacks %q: %+v", name, c.help, by["FLOATS (WHAT OPENS OVER THE REST)"])
		}
		h.press("ctrl+b", ":")
		row := slices.IndexFunc(h.m.paletteResults(), func(it palItem) bool { return it.action == keys.Palette })
		if row < 0 || h.m.paletteResults()[row].right != c.short {
			t.Errorf("%s: the palette's own row (%d) doesn't show %q", name, row, c.short)
		}
	}
}

// The keys of a project's places work in the window's project only, so only
// its rows have them.
func TestPalettePlaceKeysAreTheWindowsProject(t *testing.T) {
	h := stepWindow(t, "a1")
	h.press("ctrl+alt+p")
	for _, place := range []string{"harness", "forum", "board", "notes"} {
		got := map[string]string{}
		for _, it := range h.m.paletteProjectActions(place, nil) {
			if strings.HasSuffix(it.label, " "+place) {
				got[it.project] = it.right
			}
		}
		if got["pa"] == "" {
			t.Errorf("Alpha's %s row has no key: %v", place, got)
		}
		if right, ok := got["pb"]; !ok || right != "" {
			t.Errorf("Beta's %s row has %q, listed %v", place, right, ok)
		}
	}
}

// An action picked from a palette opened over a float follows the float's
// rules, never acting on the session hidden behind it.
func TestPaletteOverFloatLeavesTheHiddenSessionAlone(t *testing.T) {
	for _, action := range []keys.Action{keys.CloseTab, keys.RenameTab} {
		h := start(t, testSettings(t), 200, 50, threeTabs)
		h.m.OpenScope(GlobalFloat, notesTab)
		h.m.openPalette(false)
		h.m.palette.sel = slices.IndexFunc(h.m.paletteResults(), func(it palItem) bool { return it.kind == palAction && it.action == action })
		h.srv.take()
		h.press("enter")
		if h.m.mode == modeConfirm || h.m.mode == modeRename {
			t.Errorf("%s asked about the hidden session, mode %v", action, h.m.mode)
		}
		for _, msg := range h.srv.take() {
			if msg.Type == protocol.TypeClose || msg.Type == protocol.TypeRename {
				t.Errorf("%s sent %s for %q", action, msg.Type, msg.Tab)
			}
		}
	}
}

func TestPaletteOverFloatPickingASessionDropsTheFloats(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs)
	h.m.OpenScope(GlobalFloat, notesTab)
	h.m.openPalette(false)
	h.m.palette.sel = slices.IndexFunc(h.m.paletteResults(), func(it palItem) bool { return it.tabID == threeTabs[1].ID })
	h.press("enter")
	if h.m.OpenFloatNow() != nil || h.m.focused != threeTabs[1].ID {
		t.Errorf("float %v, focused %q", h.m.OpenFloatNow(), h.m.focused)
	}
}

// The list changing under the highlight leaves it on the same row, so Enter
// runs what A chose.
func TestPaletteHighlightStaysOnItsItem(t *testing.T) {
	h := start(t, testSettings(t), 120, 70, threeTabs)
	h.press("ctrl+alt+p")
	h.m.palette.sel = slices.IndexFunc(h.m.paletteResults(), func(it palItem) bool { return it.action == keys.RenameTab })
	d := protocol.TabInfo{ID: "d", Name: "agent-started", Kind: "claude", Order: 3, Running: true}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(threeTabs), d)})
	if got := h.m.paletteResults()[h.m.palette.sel].action; got != keys.RenameTab {
		t.Errorf("highlight on %q, want rename-tab", got)
	}
}

// The float the palette is opened over stays drawn under it, so A can see
// what Close tab would close.
func TestPaletteDrawsTheFloatUnderIt(t *testing.T) {
	h := scratchWindow(t, testSettings(t), 200, 50)
	toggled(t, h, globalShell("sh", 3))
	h.server(screenOf("sh", 9, map[int]string{0: "in the float shell"}))
	drawn := func() bool {
		return strings.Contains(ansi.Strip(h.m.View().Content), "in the float shell")
	}
	if !drawn() {
		t.Fatalf("the shell isn't drawn to begin with:\n%s", ansi.Strip(h.m.View().Content))
	}
	h.m.openPalette(false)
	if !drawn() {
		t.Errorf("the float under the palette isn't drawn:\n%s", ansi.Strip(h.m.View().Content))
	}
}

// Pins picked from a palette over a float opens no list: it would be the
// hidden session's.
func TestPaletteOverFloatDoesNotOpenTheHiddenPins(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs)
	h.m.OpenScope(GlobalFloat, notesTab)
	h.m.openPalette(false)
	h.m.palette.sel = slices.IndexFunc(h.m.paletteResults(), func(it palItem) bool { return it.kind == palAction && it.action == keys.Pins })
	if h.m.palette.sel < 0 {
		t.Fatal("the palette has no Pins row")
	}
	h.press("enter")
	if h.m.pins != nil || h.m.mode == modePins {
		t.Errorf("the hidden session's pins opened, mode %v", h.m.mode)
	}
}

// Words from an action's name before it changed still find it.
func TestPaletteFindsActionsByTheirOldNames(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	for words, want := range map[string]keys.Action{"zoom": keys.Zoom, "detach": keys.Detach, "quit": keys.QuitAll, "tab history": keys.TabHistory} {
		h.press("ctrl+alt+p")
		typeText(h, words)
		if !slices.ContainsFunc(h.m.paletteResults(), func(it palItem) bool { return it.kind == palAction && it.action == want }) {
			t.Errorf("%q doesn't find %s", words, want.Label())
		}
		h.press("esc", "esc")
	}
}

// What can't work where the user is isn't offered: a pane to take out of a
// split with none shown, and a project's budget at the top level.
func TestPaletteLeavesOutWhatCantWork(t *testing.T) {
	has := func(h *harness, a keys.Action) bool {
		h.m.openPalette(false)
		typeText(h, a.Label())
		return slices.ContainsFunc(h.m.paletteResults(), func(it palItem) bool { return it.kind == palAction && it.action == a })
	}
	h := palWindow(t, "sd", "ab1c")
	for _, a := range keys.All() {
		if a.InSplitOnly() && has(h, a) {
			t.Errorf("%q is offered with no split", a.Label())
		}
	}
	h.m.openPalette(false)
	typeText(h, "Set a usage budget") // its old name
	if !slices.ContainsFunc(h.m.paletteResults(), func(it palItem) bool { return it.action == keys.UsageBudget }) {
		t.Error("a project isn't offered a budget")
	}
	if top := palWindow(t, "", ""); has(top, keys.UsageBudget) {
		t.Error("the top level is offered a budget")
	}
}

// An action is found by other words for it too, below those named that.
func TestPaletteFindsByOtherWords(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	for query, want := range map[string]keys.Action{"dashboard": keys.Overview, "kanban": keys.GroupByStage, "do not disturb": keys.FocusProject, "holi": keys.Away} {
		h.m.openPalette(false)
		typeText(h, query)
		if !slices.ContainsFunc(h.m.paletteResults(), func(it palItem) bool { return it.kind == palAction && it.action == want }) {
			t.Errorf("%q doesn't find %q", query, want.Label())
		}
	}
	h.m.openPalette(false)
	typeText(h, "away")
	if res := h.m.paletteResults(); len(res) == 0 || !strings.Contains(strings.ToLower(res[h.m.paletteBest(res)].label), "away") {
		t.Errorf("the best for \"away\" is %+v", res)
	}
}

// The words people use for a thing find it, and it's what enter would do when
// nothing is called that.
func TestPaletteHasTheActionForEverydayWords(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: builtinsOn(t)})
	for query, want := range map[string]keys.Action{
		"kill": keys.CloseTab, "delete": keys.CloseTab, "terminate": keys.CloseTab,
		"diff": keys.Changes, "uncommitted": keys.Changes, "review": keys.Changes,
		"theme": keys.Themes, "colors": keys.Themes, "cost": keys.UsageBudget,
		"fullscreen": keys.Zoom, "maximize": keys.Zoom,
		"continue": keys.CarryOnAt, "bookmark": keys.Pins, "upgrade": keys.ReloadTab, "clipboard": keys.CopyMode,
		"log": keys.Timeline, "home": keys.Overview, "unread": keys.Notifications, "jot": "notes.line", "todos": keys.Board,
	} {
		h.m.openPalette(false)
		typeText(h, query)
		res := h.m.paletteResults()
		if at := h.m.palette.sel; at >= len(res) {
			t.Errorf("%q finds nothing", query)
		} else if res[at].action != want {
			t.Errorf("%q is on %q, want %q", query, res[at].label, want.Label())
		}
	}
}

// Letters that only turn up here and there in an action's name don't find it.
// Its initials do.
func TestPaletteActionsNeedMoreThanScatteredLetters(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: builtinsOn(t)})
	found := func(query string) (out []string) {
		h.m.openPalette(false)
		typeText(h, query)
		for _, it := range h.m.paletteResults() {
			if it.kind == palAction {
				out = append(out, it.label)
			}
		}
		return out
	}
	for query, not := range map[string]string{"theme": "Split with the project harness", "cost": "Close tab", "test": "Notes for this project",
		"reset": "Reopen closed tab", "bug": "Stop project at % of account usage", "undo": "Focus on this project, hide others", "quit": "Ask a quick question"} {
		if got := found(query); slices.Contains(got, not) {
			t.Errorf("%q finds %q", query, not)
		}
	}
	for query, want := range map[string]string{"cmu": "Catch me up", "ncb": "New Claude beside this", "gsb": "Group sessions by stage", "savethis": "Save this setup to a file"} {
		if got := found(query); !slices.Contains(got, want) {
			t.Errorf("%q finds %q, not %q", query, got, want)
		}
	}
}
