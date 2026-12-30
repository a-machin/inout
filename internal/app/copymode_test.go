package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"

	"github.com/AaronMachin/inout/internal/clipboard"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// screenRows is 41 rows of history ("history 1"…) then the given screen
// rows, padded to the tab area's height.
func screenRows(screen ...string) []protocol.PlainLine {
	rows := make([]protocol.PlainLine, 0, 41+testTabH)
	for i := range 41 {
		rows = append(rows, protocol.PlainLine{Text: fmt.Sprintf("history %d", i+1)})
	}
	for i := range testTabH {
		text := ""
		if i < len(screen) {
			text = screen[i]
		}
		rows = append(rows, protocol.PlainLine{Text: text})
	}
	return rows
}

// copyKeys presses each key, answering history requests after each.
func (h *harness) copyKeys(names ...string) {
	h.t.Helper()
	for _, n := range names {
		h.update(key(n))
		h.pump()
	}
}

func (h *harness) wantCopied(want ...string) {
	h.t.Helper()
	if !slices.Equal(h.copied, want) {
		h.t.Fatalf("copied %q, want %q", h.copied, want)
	}
	h.copied = nil
}

func copyHarness(t *testing.T, s settings.Settings, rows []protocol.PlainLine, cursor protocol.Cursor) *harness {
	t.Helper()
	h := start(t, s, 120, testWinH, threeTabs)
	h.fill(rows, cursor)
	h.copyKeys("ctrl+x")
	if h.m.mode != modeCopy {
		t.Fatal("ctrl+x didn't start copy mode")
	}
	return h
}

func TestCopyLinesWithACount(t *testing.T) {
	h := copyHarness(t, testSettings(t), numbered(50), protocol.Cursor{Y: 8})
	h.copyKeys("5", "k", "V", "2", "j", "y")
	h.wantCopied("line 45\nline 46\nline 47")
	if h.m.mode != modeTab {
		t.Fatal("y didn't leave copy mode")
	}
	if p := h.plain(); !strings.Contains(p, "Copied 3 lines") || !strings.Contains(p, "line 50") {
		t.Fatalf("after copying:\n%s", p)
	}
}

func TestCopyModeFreezesTheView(t *testing.T) {
	h := copyHarness(t, testSettings(t), numbered(50), protocol.Cursor{Y: 8})
	h.server(screenOf("a", testTabH, map[int]string{0: "new output"}))
	if p := h.plain(); strings.Contains(p, "new output") || !strings.Contains(p, "line 42") {
		t.Fatalf("copy mode showed new output:\n%s", p)
	}
	h.copyKeys("q")
	if !strings.Contains(h.plain(), "new output") {
		t.Fatal("leaving copy mode didn't show the live screen")
	}
}

func TestCopyModeKeysStayOutOfTheTab(t *testing.T) {
	h := copyHarness(t, testSettings(t), numbered(50), protocol.Cursor{Y: 8})
	h.srv.take()
	h.copyKeys("j", "k", "x", "a", "enter")
	h.srv.none(t, protocol.TypeKey)
	if p := h.plain(); strings.Contains(p, termFocusNote) || !strings.Contains(p, " copy mode ") {
		t.Errorf("the title says the keys go to the program:\n%s", p)
	}
	h.copyKeys("esc")
	if h.m.mode != modeTab || !strings.Contains(h.plain(), termFocusNote) {
		t.Fatal("esc didn't leave copy mode")
	}
}

func TestBlockCopyTakesTheSameColumns(t *testing.T) {
	h := copyHarness(t, testSettings(t), screenRows("abcdef", "ghijkl", "mnopqr"), protocol.Cursor{})
	h.copyKeys("l", "l", "ctrl+v", "j", "j", "l", "y")
	h.wantCopied("cd\nij\nop")
}

func TestOperatorCopies(t *testing.T) {
	rows := screenRows("hello brave world", "", "para one a", "para one b", "", "next")
	for _, c := range []struct {
		keys []string
		want string
	}{
		{[]string{"y", "i", "w"}, "brave"},
		{[]string{"y", "$"}, "brave world"},
		{[]string{"y", "y"}, "hello brave world"},
		{[]string{"2", "j", "y", "i", "p"}, "para one a\npara one b"},
		{[]string{"5", "j", "y", "i", "p"}, "next"},
		{[]string{"v", "e", "o", "y"}, "brave"},
	} {
		h := copyHarness(t, testSettings(t), rows, protocol.Cursor{X: 6})
		h.copyKeys(c.keys...)
		if !slices.Equal(h.copied, []string{c.want}) {
			t.Errorf("%v copied %q, want %q", c.keys, h.copied, c.want)
		}
	}
}

func TestCopyModeMoves(t *testing.T) {
	rows := screenRows("foo bar.baz qux", "", "", "", "after the gap")
	h := copyHarness(t, testSettings(t), rows, protocol.Cursor{})
	at := func(keys []string, row, col int) {
		t.Helper()
		h.copyKeys(keys...)
		// Rows here count from the screen's first row (line 41).
		if c := h.m.copy.cur; c.row-41 != row || c.col != col {
			t.Fatalf("after %v: row %d col %d, want %d %d", keys, c.row-41, c.col, row, col)
		}
	}
	at([]string{"3", "w"}, 0, 8)
	at([]string{"e"}, 0, 10)
	at([]string{"b"}, 0, 8)
	at([]string{"f", "q"}, 0, 12)
	at([]string{"0"}, 0, 0)
	at([]string{"t", "z"}, 0, 9)
	at([]string{"F", "."}, 0, 7)
	at([]string{"$"}, 0, 14)
	at([]string{"}"}, 1, 0)
	at([]string{"}"}, 5, 0)
	at([]string{"{"}, 3, 0)
	at([]string{"L"}, 8, 0)
	at([]string{"M"}, 4, 0)
	at([]string{"H"}, 0, 0)
	at([]string{"g", "g"}, -41, 0)
	if !strings.Contains(h.plain(), "history 1") {
		t.Fatalf("gg didn't show the oldest line:\n%s", h.plain())
	}
	at([]string{"G"}, 8, 0)
	at([]string{"1", "2", "k"}, -4, 0)
}

func TestShiftArrowsSelectWithVimOff(t *testing.T) {
	s := testSettings(t)
	s.Vim = false
	h := copyHarness(t, s, screenRows("abcdef"), protocol.Cursor{})
	h.copyKeys("shift+right", "shift+right", "shift+right", "enter")
	h.wantCopied("abc")
	if !strings.Contains(h.plain(), "Copied 1 line") {
		t.Fatalf("strip:\n%s", h.plain())
	}
}

func TestWrappedRowsCopyAsOneLine(t *testing.T) {
	// A wrapped row in the history comes marked by the server; on the screen
	// a row that fills the width runs on into the next.
	rows := screenRows(strings.Repeat("x", testTabW), "y", "own line  ")
	rows[39] = protocol.PlainLine{Text: "first half of a long ", Wrapped: true}
	rows[40] = protocol.PlainLine{Text: "second half"}
	h := copyHarness(t, testSettings(t), rows, protocol.Cursor{})
	h.copyKeys("k", "k", "V", "j", "j", "j", "j", "y")
	h.wantCopied("first half of a long second half\n" + strings.Repeat("x", testTabW) + "y\nown line")
}

func TestCopyNeedsTheClipboard(t *testing.T) {
	h := copyHarness(t, testSettings(t), numbered(50), protocol.Cursor{Y: 8})
	h.m.clipboard = func(string) error { return errors.New("no pbcopy") }
	h.copyKeys("y", "y")
	if p := h.plain(); !strings.Contains(p, "Couldn't copy: no pbcopy") {
		t.Fatalf("strip:\n%s", p)
	}
}

func TestSearchFindsALine500RowsBack(t *testing.T) {
	rows := make([]protocol.PlainLine, 600)
	for i := range rows {
		rows[i] = protocol.PlainLine{Text: fmt.Sprintf("row %d", i)}
	}
	rows[60].Text = "the needle here"
	rows[20].Text = "an older needle"
	h := copyHarness(t, testSettings(t), rows, protocol.Cursor{Y: 8})
	h.copyKeys("/", "n", "e", "e", "d", "l", "e", "enter")
	if c := h.m.copy.cur; c.row != 60 || c.col != 4 {
		t.Fatalf("cursor line %d col %d, want line 60 col 4", c.row, c.col)
	}
	if !strings.Contains(h.plain(), "the needle here") {
		t.Fatalf("the match isn't shown:\n%s", h.plain())
	}
	if n := len(h.m.scroll.plain) + len(h.m.scroll.styled); n > 4*testTabH {
		t.Fatalf("holds %d rows after searching", n)
	}
	h.copyKeys("n")
	if c := h.m.copy.cur; c.row != 20 || c.col != 9 {
		t.Fatalf("n: line %d col %d", c.row, c.col)
	}
	h.copyKeys("N")
	if c := h.m.copy.cur; c.row != 60 {
		t.Fatalf("N: line %d", c.row)
	}
	h.copyKeys("y", "y")
	h.wantCopied("the needle here")

	h.copyKeys("ctrl+x", "/", "h", "a", "y", "enter")
	if !strings.Contains(h.plain(), "No match for hay") {
		t.Fatalf("no match:\n%s", h.plain())
	}
}

func TestCopyModeStripListsTheKeys(t *testing.T) {
	h := copyHarness(t, testSettings(t), numbered(50), protocol.Cursor{Y: 8})
	p := h.plain()
	for _, want := range []string{"COPY", "select", "copy", "pin", "search", "leave"} {
		if !strings.Contains(p, want) {
			t.Errorf("strip lacks %q:\n%s", want, p)
		}
	}
}

func TestPrefixBracketStartsCopyMode(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	h.copyKeys("ctrl+b", "[")
	if h.m.mode != modeCopy {
		t.Fatal("prefix [ didn't start copy mode")
	}
}

func TestMouseDragCopies(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.fill(screenRows("abcdef", "ghijkl"), protocol.Cursor{})
	h.update(tea.MouseClickMsg{X: testTabX + 1, Y: testTabY, Button: tea.MouseLeft})
	h.pump()
	g := h.m.gutter
	h.update(tea.MouseMotionMsg{X: testTabX + g + 2, Y: testTabY + 1, Button: tea.MouseLeft})
	h.update(tea.MouseReleaseMsg{X: testTabX + g + 2, Y: testTabY + 1, Button: tea.MouseLeft})
	h.pump()
	h.wantCopied("bcdef\nghi")
	if h.m.mode != modeTab {
		t.Fatal("still in copy mode after the drag")
	}

	// A click without a drag copies nothing and leaves nothing behind, and
	// never resizes the tab for a gutter.
	h.srv.take()
	h.update(tea.MouseClickMsg{X: testTabX + 1, Y: testTabY, Button: tea.MouseLeft})
	h.update(tea.MouseReleaseMsg{X: testTabX + 1, Y: testTabY, Button: tea.MouseLeft})
	h.pump()
	h.wantCopied()
	if h.m.mode != modeTab || h.m.gutter != 0 {
		t.Fatal("a click left copy mode on")
	}
	h.srv.none(t, protocol.TypeShow)
}

// What's copied is what the pointer went over: with line numbers in copy mode
// they don't come up part-way through a drag and push the text along. Scrolled
// back, where they show already, they stay.
func TestADragCopiesTheColumnsUnderThePointer(t *testing.T) {
	set := testSettings(t)
	set.LineNumbers = "copy"
	pointer := func(h *harness, from, to int) {
		h.update(tea.MouseClickMsg{X: testTabX + from, Y: testTabY, Button: tea.MouseLeft})
		h.pump()
		for x := from + 1; x <= to; x++ {
			h.update(tea.MouseMotionMsg{X: testTabX + x, Y: testTabY, Button: tea.MouseLeft})
			h.pump()
		}
		h.update(tea.MouseReleaseMsg{X: testTabX + to, Y: testTabY, Button: tea.MouseLeft})
		h.pump()
	}
	h := start(t, set, 120, testWinH, threeTabs)
	h.fill(screenRows("0123456789abcdefghij"), protocol.Cursor{X: 20})
	h.srv.take()
	pointer(h, 10, 13)
	h.wantCopied("abcd")

	h = start(t, set, 120, testWinH, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	for range 4 {
		h.update(wheel(true, 40, 3))
		h.pump()
	}
	g := h.m.gutter
	if g == 0 {
		t.Fatal("no line numbers scrolled back")
	}
	row := h.textAt(0)
	h.srv.take()
	pointer(h, g, g+3)
	h.wantCopied(row[:4])
}

func TestPasteInCopyModeIsDropped(t *testing.T) {
	h := copyHarness(t, testSettings(t), numbered(50), protocol.Cursor{Y: 8})
	h.srv.take()
	h.update(tea.PasteMsg{Content: "hello"})
	h.srv.none(t, protocol.TypePaste)
	if h.m.mode != modeCopy {
		t.Fatal("a paste left copy mode")
	}
}

func TestCopyModeStartsWhereTheViewIs(t *testing.T) {
	for _, keys := range [][]string{{"ctrl+x"}, {"ctrl+b", "["}} {
		h := start(t, testSettings(t), 120, testWinH, threeTabs)
		h.fill(numbered(50), protocol.Cursor{Y: 8})
		for range 4 {
			h.update(wheel(true, 40, 3))
			h.pump()
		}
		h.copyKeys(keys...)
		if h.m.mode != modeCopy || h.textAt(0) != "line 30" {
			t.Fatalf("%v: copy mode on %q, want the scrolled view kept\n%s", keys, h.textAt(0), h.plain())
		}
		// The cursor sits on the view's last row, so V y takes a row you could see.
		h.copyKeys("V", "y")
		h.wantCopied("line 38")
	}
}

func TestStreamingWhileInCopyModeCopiesWhatYouSelected(t *testing.T) {
	h := copyHarness(t, testSettings(t), numbered(50), protocol.Cursor{Y: 8})
	h.copyKeys("1", "0", "k", "V")
	h.stream("a", "b", "c", "d", "e")
	h.copyKeys("j", "j")
	h.stream("f", "g", "h", "i", "j", "k", "l", "m", "n", "o")
	// 10k from line 50 put line 40 at the top; output since hasn't moved it.
	if got := h.textAt(0); got != "line 40" {
		t.Fatalf("copy mode's view moved to %q", got)
	}
	h.copyKeys("y")
	h.wantCopied("line 40\nline 41\nline 42")
}

// clearHistory is the program clearing the scrollback (CSI 3 J): every
// history line is dropped and only the screen is held.
func (h *harness) clearHistory() {
	h.t.Helper()
	hist := len(h.rows) - testTabH
	h.dropped += hist
	h.fill(h.rows[hist:], protocol.Cursor{Y: testTabH - 1})
}

// The frozen screen is the window's own copy, so a program clearing its
// scrollback underneath copy mode doesn't move it.
func TestClearingTheScrollbackLeavesCopyModeStill(t *testing.T) {
	h := copyHarness(t, testSettings(t), numbered(50), protocol.Cursor{Y: 8})
	before := make([]string, testTabH)
	for y := range before {
		before[y] = h.textAt(y)
	}
	h.stream("line 51", "line 52", "line 53", "line 54", "line 55")
	h.clearHistory()
	h.pump()
	for y, want := range before {
		if got := h.textAt(y); got != want {
			t.Fatalf("row %d shows %q after the clear, was %q\n%s", y, got, want, h.plain())
		}
	}
	// The top of the frozen screen can still be reached, is numbered as the
	// first line, and copies.
	h.copyKeys("g", "g")
	if got := h.gutterAt(0); got != "1" {
		t.Fatalf("the frozen screen's first row is numbered %q, want 1", got)
	}
	h.copyKeys("V", "y")
	h.wantCopied("line 42")
}

func TestCopyWithAFullHistory(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.keep = 100
	h.fill(numbered(109), protocol.Cursor{Y: 8})
	for i := range 300 {
		h.stream(fmt.Sprintf("line %d", 110+i))
	}
	if h.dropped != 300 {
		t.Fatalf("dropped %d", h.dropped)
	}
	h.copyKeys("ctrl+x", "5", "0", "k")
	// Lines go on dropping off the top while you select.
	h.stream("more 1", "more 2", "more 3")
	h.copyKeys("V", "k", "y")
	h.wantCopied("line 358\nline 359")
	h.copyKeys("ctrl+x", "g", "g")
	if c := h.m.copy.cur; c.row != h.dropped {
		t.Fatalf("gg went to line %d, the oldest held is %d", c.row, h.dropped)
	}
	if got := h.gutterAt(0); got != "1" {
		t.Fatalf("the oldest line held is numbered %q", got)
	}
}

func TestWideCharacterSelections(t *testing.T) {
	cases := []struct {
		row  string
		keys []string
		want string
	}{
		{"a中bc", []string{"l", "v", "y"}, "中"},                  // v on the first half
		{"a中bc", []string{"l", "l", "v", "y"}, "中"},             // v on the second half
		{"a中bc", []string{"v", "l", "y"}, "a中"},                 // ends on the first half
		{"中ab", []string{"v", "y"}, "中"},                        // at the start of the row
		{"ab😀", []string{"$", "v", "y"}, "😀"},                   // in the last columns
		{"x😀y\nz😀w", []string{"l", "ctrl+v", "j", "y"}, "😀\n😀"}, // a block
	}
	for _, c := range cases {
		h := copyHarness(t, testSettings(t), screenRows(strings.Split(c.row, "\n")...), protocol.Cursor{})
		h.copyKeys(c.keys[:len(c.keys)-1]...)
		row := ansi.Strip(h.tabRow(0))
		if w := ansi.StringWidth(row); w > testTabW {
			t.Errorf("%q %v: the row is %d wide", c.row, c.keys, w)
		}
		if !strings.Contains(row, strings.Split(c.row, "\n")[0]) {
			t.Errorf("%q %v: the row drew as %q", c.row, c.keys, row)
		}
		h.copyKeys(c.keys[len(c.keys)-1])
		if !slices.Equal(h.copied, []string{c.want}) {
			t.Errorf("%q %v copied %q, want %q", c.row, c.keys, h.copied, c.want)
		}
	}
}

// TestCellsMatchEmulator checks cells puts each character in the column
// the emulator gave it, so copy mode's cursor lines up with the screen.
func TestCellsMatchEmulator(t *testing.T) {
	for _, s := range []string{"👍🏽x", "❤️x", "👨‍👩‍👧x", "éx", "中x", "🇬🇧x"} {
		e := vt.NewEmulator(20, 1)
		if _, err := e.WriteString(s); err != nil {
			t.Fatal(err)
		}
		want := -1
		for x := range 20 {
			if c := e.CellAt(x, 0); c != nil && c.Content == "x" {
				want = x
				break
			}
		}
		if want < 0 {
			t.Fatalf("%q: the emulator has no x", s)
		}
		if got := slices.Index(cells(s), "x"); got != want {
			t.Errorf("%q: cells puts x in column %d, the emulator in %d", s, got, want)
		}
	}
}

func TestCopyWordAfterZWJEmoji(t *testing.T) {
	h := copyHarness(t, testSettings(t), screenRows("👨‍👩‍👧 word"), protocol.Cursor{})
	h.copyKeys("w", "y", "i", "w")
	h.wantCopied("word")
}

func TestSearchFindsAMatchOnTheCursorsRow(t *testing.T) {
	h := copyHarness(t, testSettings(t), screenRows("one cat two cat"), protocol.Cursor{X: 12})
	h.copyKeys("/", "c", "a", "t", "enter")
	if c := h.m.copy.cur; c.row != 41 || c.col != 4 {
		t.Fatalf("/cat from col 12: %+v", c)
	}
	h.copyKeys("N")
	if c := h.m.copy.cur; c.col != 12 {
		t.Fatalf("N: %+v", c)
	}
}

// withPrompts sends tab a again with A's prompts on lines.
func (h *harness) withPrompts(lines ...int) {
	h.t.Helper()
	tabs := slices.Clone(threeTabs)
	tabs[0].Prompts = lines
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
}

func TestPromptJumpsInCopyMode(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.withPrompts(120, 340)
	// 400 lines of history, so the cursor's screen row 0 is line 400.
	h.fill(numbered(409), protocol.Cursor{Y: 0})
	h.copyKeys("ctrl+x")
	if h.m.copy == nil || h.m.copy.cur.row != 400 {
		t.Fatalf("copy mode cursor %+v", h.m.copy)
	}
	for _, step := range []struct {
		key  string
		want int
	}{{"[", 340}, {"[", 120}, {"[", 120}, {"]", 340}, {"]", 340}} {
		h.copyKeys(step.key)
		if c := h.m.copy; c == nil || c.cur.row != step.want || c.cur.col != 0 {
			t.Fatalf("after %s the cursor is %+v, want line %d", step.key, h.m.copy, step.want)
		}
	}
	// Line 340 is "line 341": the view shows it, beside the cursor.
	if !strings.Contains(h.plain(), "line 341") {
		t.Fatalf("the view doesn't show the prompt:\n%s", h.plain())
	}
	h.srv.none(t, protocol.TypeKey)
}

func TestPromptJumpSkipsDroppedLines(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.withPrompts(20, 120, 340)
	h.dropped = 100 // line 20 has left the history
	h.fill(numbered(309), protocol.Cursor{Y: 0})
	h.copyKeys("ctrl+x", "[", "[")
	if c := h.m.copy; c.cur.row != 120 {
		t.Fatalf("cursor on %d, want 120", c.cur.row)
	}
	h.copyKeys("[")
	if c := h.m.copy; c.cur.row != 120 {
		t.Fatalf("went to a dropped line: %d", c.cur.row)
	}
}

// setClipboardSeen runs cmd (and the commands in a batch) and reports
// whether one gave Bubble Tea's set-clipboard message.
func setClipboardSeen(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				if setClipboardSeen(c) {
					return true
				}
			}
			return false
		}
		return fmt.Sprintf("%T", msg) == "tea.setClipboardMsg"
	case <-time.After(50 * time.Millisecond):
		return false // a timer, not a copy
	}
}

func TestCopyUsesTheTerminalWithNoClipboardTool(t *testing.T) {
	h := copyHarness(t, testSettings(t), numbered(50), protocol.Cursor{Y: 8})
	h.m.clipboard = func(string) error { return clipboard.ErrNoTool }
	h.update(key("y"))
	cmd := h.update(key("y"))
	if !setClipboardSeen(cmd) {
		t.Fatal("no set-clipboard command came back")
	}
	if p := h.plain(); !strings.Contains(p, "Copied 1 line") {
		t.Fatalf("strip:\n%s", p)
	}
	if setClipboardSeen(h.update(key("x"))) {
		t.Fatal("the copy was sent a second time")
	}
}

// notesSelection is a built-in's copy mode key: Y sends the selection to
// its add command.
var notesSelection = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "builtin-notes.add", Title: "Add the selection to the notes", Plugin: "builtin-notes", PluginName: "Notes", Builtin: true},
	},
	Selections: []protocol.PluginSelection{{Key: "Y", Command: "builtin-notes.add"}},
}

func TestSelectionKeySendsText(t *testing.T) {
	rows := screenRows(strings.Repeat("x", testTabW), "y", "own line  ")
	rows[39] = protocol.PlainLine{Text: "first half of a long ", Wrapped: true}
	rows[40] = protocol.PlainLine{Text: "second half"}
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSelection})
	h.srv.take()
	h.fill(rows, protocol.Cursor{})
	h.copyKeys("ctrl+x")
	if strings.Contains(h.plain(), "Y add the selection") {
		t.Errorf("copy mode's strip lists Y with nothing selected:\n%s", h.plain())
	}
	h.copyKeys("k", "k", "V", "j", "j", "j", "j")
	if !strings.Contains(h.plain(), "p pin · Y add the selection to the notes") {
		t.Errorf("copy mode's strip doesn't list Y after pin:\n%s", h.plain())
	}
	h.copyKeys("Y")
	got := commands(h)
	want := "first half of a long second half\n" + strings.Repeat("x", testTabW) + "y\nown line"
	if len(got) != 1 || got[0].Name != "builtin-notes.add" || got[0].Tab != "a" || got[0].Text != want || got[0].Source != "zsh" {
		t.Fatalf("Y sent %+v, want the add command with %q from zsh", got, want)
	}
	if h.m.mode != modeTab || h.m.copy != nil {
		t.Errorf("still in copy mode")
	}
	h.wantCopied() // nothing went to the clipboard
	if h.m.notice != "" {
		t.Errorf("the strip says %q; the plugin says what happened", h.m.notice)
	}

	// The tab's running command is where it came from, when one runs.
	tabs := slices.Clone(threeTabs)
	tabs[0].Running, tabs[0].Command = true, "go test ./..."
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	h.srv.take()
	h.copyKeys("ctrl+x", "v", "Y")
	if got := commands(h); len(got) != 1 || got[0].Source != "go test ./..." {
		t.Fatalf("Y sent %+v, want the source go test ./...", got)
	}
}

func TestSelectionShortLabel(t *testing.T) {
	info := *notesSelection
	info.Selections = []protocol.PluginSelection{{Key: "Y", Command: "builtin-notes.add", Label: "add to notes"}}
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &info})
	h.fill(screenRows("one"), protocol.Cursor{})
	h.copyKeys("ctrl+x", "V")
	if !strings.Contains(h.plain(), "p pin · Y add to notes · ") {
		t.Errorf("copy mode's strip doesn't use the short label:\n%s", h.plain())
	}
}

func TestSelectionKeyWithoutSelection(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSelection})
	h.srv.take()
	h.fill(screenRows("one"), protocol.Cursor{})
	h.copyKeys("ctrl+x", "Y")
	if got := commands(h); len(got) != 0 {
		t.Fatalf("Y with nothing selected sent %+v", got)
	}
	if h.m.mode != modeCopy {
		t.Error("Y with nothing selected left copy mode")
	}
}

func TestSelectionCommandNotInPalette(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: notesSelection})
	h.press("ctrl+b", "/")
	h.press("A", "d", "d")
	if strings.Contains(h.plain(), "Add the selection") {
		t.Fatalf("a selection's command is in the palette:\n%s", h.plain())
	}
}

// A tab's command is said as one line with no escape codes, and only while
// it runs.
func TestRunningCommand(t *testing.T) {
	tab := protocol.TabInfo{ID: "a", Name: "sh", Kind: "shell", Running: true, Command: "printf '\x1b[31mred\x1b[0m\nnext\a'"}
	if got, want := runningCommand(tab), "printf 'red next'"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	tab.Running = false
	if got := runningCommand(tab); got != "" {
		t.Errorf("an idle shell runs %q", got)
	}
}
