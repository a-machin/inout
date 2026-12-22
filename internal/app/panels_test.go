package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// oneFrameWindow is topWindow with frames round only the place with the keys,
// as a new install has it.
func oneFrameWindow(t *testing.T, w, h int) *harness {
	t.Helper()
	hs := topWindow(t, w, h)
	hs.m.set.Frames = "focused"
	return hs
}

func TestOnlyWhatHasTheKeysHasAFrame(t *testing.T) {
	h := oneFrameWindow(t, 160, 44)
	for _, id := range []BlockID{BlockTerminal, BlockProjects, BlockList} {
		h.m.Focus(id)
		if n := strings.Count(h.plain(), "╭"); n != 1 {
			t.Errorf("%v: %d frames\n%s", id, n, h.plain())
		}
	}
	h.m.set.Frames = "all"
	if n := strings.Count(h.plain(), "╭"); n != 5 {
		t.Errorf("all: %d frames", n)
	}
}

func TestPanelsHaveTheirOwnBackground(t *testing.T) {
	h := oneFrameWindow(t, 160, 44)
	h.m.View()
	r, _, _ := h.m.blockPlace(BlockProjects)
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			if h.m.canvas.CellAt(x, y).Style.Bg == nil {
				t.Fatalf("%d,%d has no background", x, y)
			}
		}
	}
	x, y := h.m.tabOrigin()
	if bg := h.m.canvas.CellAt(x+5, y+5).Style.Bg; bg != nil {
		t.Errorf("the terminal's is %v", bg)
	}
}

// rowsOf is a block's rows as text, its title first.
func (h *harness) rowsOf(id BlockID) []string {
	r, _, _ := h.m.blockPlace(id)
	var out []string
	for _, row := range h.view()[r.Y : r.Y+r.H] {
		out = append(out, strings.Trim(ansi.Cut(ansi.Strip(row), r.X, r.X+r.W), "│ "))
	}
	return out
}

// inBlock is where block id says text.
func (h *harness) inBlock(id BlockID, text string) (x, y int) {
	h.t.Helper()
	r, _, _ := h.m.blockPlace(id)
	for i, row := range h.view()[r.Y : r.Y+r.H] {
		if x := columnOf(ansi.Cut(ansi.Strip(row), r.X, r.X+r.W), text); x >= 0 {
			return r.X + x, r.Y + i
		}
	}
	h.t.Fatalf("%v doesn't say %q", id, text)
	return 0, 0
}

func TestSpaceWhereThereIsRoom(t *testing.T) {
	h := oneFrameWindow(t, 160, 60)
	for _, id := range []BlockID{BlockProjects, BlockList, BlockSession} {
		if rows := h.rowsOf(id); rows[1] != "" || rows[2] == "" {
			t.Errorf("%v: %q, want one blank row under the title", id, rows[:3])
		}
	}
	projects := h.rowsOf(BlockProjects)
	for i, r := range projects {
		if strings.HasPrefix(r, "▾") && projects[i-1] != "" {
			t.Errorf("nothing parts %q from %q", r, projects[i-1])
		}
	}
	// A click and the pointer find the row drawn there.
	x, y := h.inBlock(BlockProjects, "Release")
	h.point(x, y)
	if !strings.Contains(h.lit(), "Release") {
		t.Errorf("lit %q", h.lit())
	}
	h.clicked(x, y)
	h.answer()
	if h.m.viewed() != "q" {
		t.Errorf("the click went to %q", h.m.viewed())
	}
}

// Every session shows before there's any space.
func TestSpaceGoesBeforeASessionDoes(t *testing.T) {
	for rows := 60; rows >= 28; rows-- {
		h := col1Window(t, overviewProjects, overviewTabs(24), "s0")
		h.m.set.TopBar, h.m.zoomed, h.m.set.Frames = true, false, "focused"
		h.update(windowSize(160, rows))
		_, gap, _ := h.m.blockPlace(BlockList)
		list := h.rowsOf(BlockList)
		blanks := 0
		for i, r := range list[1:] {
			if r == "" && i+2 < len(list) && list[i+2] != "" {
				blanks++
			}
		}
		all := strings.Contains(strings.Join(list, "\n"), "session 21")
		if !all && (gap > 0 || blanks > 0) {
			t.Fatalf("%d rows: %d blank rows and not every session\n%s", rows, blanks+gap, strings.Join(list, "\n"))
		}
	}
}

func TestOpenAndWaitingRowsStandOut(t *testing.T) {
	h := oneFrameWindow(t, 160, 60)
	x, y := h.inBlock(BlockList, "session 0")
	if c := h.m.canvas.CellAt(x, y); !sameColour(c.Style.Bg, h.m.theme.Open) {
		t.Errorf("the open row is on %v", c.Style.Bg)
	}
	x, y = h.inBlock(BlockEverything, "session 4")
	if c := h.m.canvas.CellAt(x, y); !sameColour(c.Style.Bg, h.m.theme.Waits) {
		t.Errorf("the waiting row is on %v", c.Style.Bg)
	}
}
