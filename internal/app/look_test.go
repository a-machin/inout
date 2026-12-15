package app

import (
	"flag"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// update rewrites the golden views: go test ./internal/app -run TestLook -update
var update = flag.Bool("update", false, "rewrite the golden views in testdata")

// lookTabs are four tabs in two repos, one with a CJK name.
var lookTabs = []protocol.TabInfo{
	{ID: "a", Name: "zsh", Kind: "shell", Cwd: "/home/me/inout", Repo: "/home/me/inout", Colour: "#ff7eb6", Order: 0},
	{ID: "b", Name: "stage 1 plan", Kind: "claude", Cwd: "/home/me/inout", Repo: "/home/me/inout", Colour: "#ff7eb6", Running: true, Order: 1},
	{ID: "c", Name: "日本語のメモ", Kind: "shell", Cwd: "/home/me/notes/日記", Repo: "/home/me/notes", Colour: "#7dcfff", Order: 2},
	{ID: "d", Name: "make test", Kind: "shell", Cwd: "/home/me/notes", Repo: "/home/me/notes", Colour: "#7dcfff", Running: true, Order: 3},
}

// lookScreen is what tab b's program shows.
var lookScreen = []string{
	"> write the stage 1 plan, keep it to signatures and tests",
	"",
	"⏺ I'm using the writing-plans skill to create the implementation plan.",
	"",
	"\x1b[38;2;158;206;106m⏺\x1b[m Read(docs/specs/inout-design.md)",
	"  ⎿ Read 171 lines",
}

// lookHarness is the 120×30 window of the mockup, on tab b with its screen.
func lookHarness(t *testing.T) *harness {
	t.Helper()
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	h := start(t, s, 120, 30, lookTabs)
	h.press("ctrl+b", "2")
	_, rows := h.m.tabArea()
	lines := map[int]string{}
	for i, l := range lookScreen {
		lines[i] = l
	}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "b", Rows: rows, Full: true, Lines: lines,
		Cursor: &protocol.Cursor{X: 2, Y: len(lookScreen)}})
	return h
}

// golden compares the plain view with testdata/<name>.golden, or writes it with -update.
func golden(t *testing.T, h *harness, name string) {
	t.Helper()
	got := h.plain() + "\n"
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to write it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from the golden view (run with -update after checking it):\n--- got\n%s--- want\n%s", name, got, want)
	}
	// Wide characters keep every border in its column: each row the
	// terminal's frame spans is the window's width, ending on its border.
	term := h.m.shellLayout().Term
	for i, l := range strings.Split(h.plain(), "\n")[term.Y : term.Y+term.H] {
		if w := ansi.StringWidth(l); w != h.m.w || !strings.ContainsAny(ansi.Cut(l, h.m.w-1, h.m.w), "│╮╯") {
			t.Errorf("%s: row %d is %d wide: %q", name, i, w, l)
		}
	}
}

// screenOfView draws the view into a 120×30 cell buffer, to read each cell's colours.
func screenOfView(h *harness) uv.ScreenBuffer {
	buf := uv.NewScreenBuffer(h.m.w, h.m.winH)
	uv.NewStyledString(h.m.View().Content).Draw(buf, buf.Bounds())
	return buf
}

// at finds the first cell showing text in the view, as x, y.
func at(t *testing.T, h *harness, text string) (int, int) {
	t.Helper()
	for y, l := range strings.Split(h.plain(), "\n") {
		if i := strings.Index(l, text); i >= 0 {
			return ansi.StringWidth(l[:i]), y
		}
	}
	t.Fatalf("%q isn't on screen:\n%s", text, h.plain())
	return 0, 0
}

func sameColour(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == b
	}
	r1, g1, b1, _ := a.RGBA()
	r2, g2, b2, _ := b.RGBA()
	return r1 == r2 && g1 == g2 && b1 == b2
}

// wantCell checks the colours of the cell at x, y; a nil colour isn't checked.
func wantCell(t *testing.T, buf uv.ScreenBuffer, what string, x, y int, fg, bg color.Color) {
	t.Helper()
	c := buf.CellAt(x, y)
	if c == nil {
		t.Fatalf("%s: no cell at %d,%d", what, x, y)
	}
	if fg != nil && !sameColour(c.Style.Fg, fg) {
		t.Errorf("%s at %d,%d (%q): foreground %v, want %v", what, x, y, c.Content, c.Style.Fg, fg)
	}
	if bg != nil && !sameColour(c.Style.Bg, bg) {
		t.Errorf("%s at %d,%d (%q): background %v, want %v", what, x, y, c.Content, c.Style.Bg, bg)
	}
}

func TestLookMain(t *testing.T) {
	h := lookHarness(t)
	golden(t, h, "main")

	th := theme.Default()
	pink, blue := lipgloss.Color("#ff7eb6"), lipgloss.Color("#7dcfff")
	buf := screenOfView(h)
	// 120 columns has no room for the columns: the terminal takes the
	// window, its border blue while it has focus, with its title on the
	// top edge.
	wantCell(t, buf, "the frame's corner", 0, 0, focusBorder, nil)
	wantCell(t, buf, "the frame's side", 119, 5, focusBorder, nil)
	x, y := at(t, h, "Top level › stage 1 plan")
	if y != 0 {
		t.Errorf("the frame's title is on row %d, want the top edge", y)
	}
	wantCell(t, buf, "the frame's title", x, y, th.Text, nil)
	x, y = at(t, h, "keys go to the program")
	wantCell(t, buf, "the focus note", x, y, th.Muted, nil)
	x, y = at(t, h, "^b prefix")
	wantCell(t, buf, "a key in the bottom bar", x, y, th.Accent, nil)
	wantCell(t, buf, "its label", x+len("^b "), y, th.Muted, nil)

	// With focus elsewhere the frame takes the tab's repo colour.
	h.m.shell.focus = BlockList // a terminal-only window, where no key can put it
	buf = screenOfView(h)
	wantCell(t, buf, "the unfocused frame's corner", 0, 0, pink, nil)
	h.press("ctrl+b", "3")
	wantCell(t, screenOfView(h), "the other repo's frame", 0, 0, blue, nil)
}

func TestLookFrameFollowsTheFocusedTab(t *testing.T) {
	h := lookHarness(t)
	h.m.shell.focus = BlockList // a terminal-only window, where no key can put it
	h.press("ctrl+b", "3")
	buf := screenOfView(h)
	wantCell(t, buf, "the frame", 0, 0, lipgloss.Color("#7dcfff"), nil)
	if _, y := at(t, h, "Top level › 日本語のメモ"); y != 0 {
		t.Errorf("the title is on row %d", y)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(lookTabs),
		protocol.TabInfo{ID: "x", Name: "new", Kind: "shell", Cwd: "/tmp", Order: 9})})
	h.m.shell.focus = BlockList // the server's message put it back in the terminal
	h.press("ctrl+b", "5")
	wantCell(t, screenOfView(h), "a tab with no repo yet", 0, 0, theme.Default().Muted, nil)
}

func TestLookKeyPopup(t *testing.T) {
	h := lookHarness(t)
	h.press("ctrl+b")
	golden(t, h, "popup")
	th := theme.Default()
	x, y, w, ht := h.m.popupRect()
	buf := screenOfView(h)
	wantCell(t, buf, "the popup's border", x, y, th.Accent, nil)
	wantCell(t, buf, "inside the popup", x+w-2, y+ht-2, nil, th.Raised)
	if x != 0 || y+ht != 30-1 {
		t.Errorf("the popup isn't on the strip at the bottom-left: x=%d y=%d w=%d h=%d", x, y, w, ht)
	}
	wantCell(t, buf, "the prefix badge under the popup", 1, 29, nil, th.Accent)
}

func TestLookPalette(t *testing.T) {
	h := lookHarness(t)
	h.press("ctrl+alt+p")
	golden(t, h, "palette")
	th := theme.Default()
	x, y, _, _ := h.m.paletteRect()
	buf := screenOfView(h)
	wantCell(t, buf, "the palette's border", x, y, th.Accent, nil)
	wantCell(t, buf, "the palette's query row", x+1, y+1, nil, th.Raised)
	_, sy := at(t, h, "❯")
	for row := sy + 1; row < 30; row++ {
		if c := buf.CellAt(x+2, row); c != nil && sameColour(c.Style.Bg, th.Highlight) {
			return
		}
	}
	t.Error("no chosen row in the highlight colour")
}

func TestLookRail(t *testing.T) {
	offScreen(t, "the rail")
	h := lookHarness(t)
	h.press("ctrl+b", "R")
	golden(t, h, "rail")
	buf := screenOfView(h)
	wantCell(t, buf, "the frame beside the rail", 4, 0, lipgloss.Color("#ff7eb6"), nil)
}

func TestLookFloat(t *testing.T) {
	h := lookHarness(t)
	h.srv.take()
	h.press(`ctrl+\`)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(lookTabs[:4:4],
		protocol.TabInfo{ID: "fb", Name: "sh", Kind: "shell", Cwd: "/home/me/inout", FloatOf: "b", Order: 4})})
	_, rows := h.m.floatInner()
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "fb", Rows: rows, Full: true,
		Lines: map[int]string{0: "$ git status --short", 1: " M internal/app/view.go"}, Cursor: &protocol.Cursor{Y: 2}})
	golden(t, h, "float")
}

func TestLookCopyMode(t *testing.T) {
	h := lookHarness(t)
	h.press("ctrl+x")
	golden(t, h, "copy")
	th := theme.Default()
	x, y := at(t, h, "COPY")
	wantCell(t, screenOfView(h), "the COPY badge", x, y, th.Background, th.CopyBadge)
}

func TestLookHelp(t *testing.T) {
	h := lookHarness(t)
	h.press("ctrl+shift+?")
	golden(t, h, "help")
	h.press("d")
	if h.m.mode != modeHelp || h.m.dock != "" {
		t.Errorf("d docked help: mode %v, dock %q; help is always its pop-up", h.m.mode, h.m.dock)
	}
}

func TestLookHelpDocked(t *testing.T) {
	offScreen(t, "docked help")
	h := lookHarness(t)
	h.press("ctrl+shift+?", "d")
	// The program redraws at its new width.
	cols, rows := h.m.tabArea()
	lines := map[int]string{}
	for i, l := range lookScreen {
		lines[i] = ansi.Truncate(l, cols, "")
	}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "b", Rows: rows, Full: true, Lines: lines,
		Cursor: &protocol.Cursor{X: 2, Y: len(lookScreen)}})
	golden(t, h, "help-docked")
	th := theme.Default()
	buf := screenOfView(h)
	wantCell(t, buf, "the resting panel's border", 80, 0, th.Border, nil)
	wantCell(t, buf, "the frame beside the panel", 79, 0, lipgloss.Color("#ff7eb6"), nil)
	h.press("ctrl+shift+?")
	wantCell(t, screenOfView(h), "the panel's border while keys go to it", 80, 0, focusBorder, nil)
}
