package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A press acts on the row drawn under it, though taking the focus moves the
// rows: the Session block gives its extra ones back, or a blank row returns.
func TestAPressIsForTheRowDrawnThere(t *testing.T) {
	moved := 0
	for _, frames := range []string{"focused", "all"} {
		for rows := 28; rows <= 60; rows += 4 {
			for _, n := range []int{2, 8, 20} {
				window := func() *harness {
					tabs := overviewTabs(n)
					for i := range tabs {
						tabs[i].State, tabs[i].Attention = "working", nil
						tabs[i].LastPrompt = strings.Repeat("do the thing that takes long ", 8)
						tabs[i].AgentNotes = []string{strings.Repeat("a long note ", 14), strings.Repeat("another note ", 14)}
						tabs[i].Record = &protocol.SessionRecord{Now: strings.Repeat("writing the tests ", 6), Summary: strings.Repeat("A long summary of this. ", 14)}
					}
					h := col1Window(t, overviewProjects, tabs, "s0")
					h.m.set.TopBar, h.m.zoomed, h.m.set.Frames = true, false, frames
					h.update(windowSize(160, rows))
					h.m.View()
					return h
				}
				h := window()
				was, _ := h.m.blockRect(BlockList)
				h.m.Focus(BlockSession)
				h.m.View()
				r, _ := h.m.blockRect(BlockList)
				if r == was {
					continue
				}
				moved++
				for i, row := range h.m.shell.list.rows(h.m) {
					y := r.Y + 1 + i - h.m.shell.list.top
					if row.Kind != lrSession || y <= r.Y || y >= r.Y+r.H-1 {
						continue
					}
					at := window()
					at.m.Focus(BlockSession)
					at.m.View()
					at.update(tea.MouseClickMsg{X: r.X + 6, Y: y, Button: tea.MouseLeft})
					if got := at.m.shell.list.on.id; got != row.Tab {
						t.Errorf("%s, %d rows, %d sessions: a press on %s went to %q", frames, rows, n, row.Tab, got)
					}
				}
			}
		}
	}
	if moved == 0 {
		t.Fatal("no window had rows that move")
	}
}

func TestAPressOnEverythingUnderASearch(t *testing.T) {
	h := oneFrameWindow(t, 160, 44)
	h.m.Focus(BlockProjects)
	h.press("/")
	h.m.View()
	x, y := h.inBlock(BlockEverything, "session 4")
	h.clicked(x, y)
	if got := h.m.shell.everything.list.key; got != tabRow("s4") {
		t.Errorf("the press went to %q", got)
	}
}

func TestNoBlankRowsWhileAWaitingSessionIsHidden(t *testing.T) {
	for rows := 14; rows <= 44; rows++ {
		tabs := overviewTabs(8)
		for i := range tabs {
			tabs[i].State = "needs_you"
		}
		h := col1Window(t, overviewProjects, tabs, "s0")
		h.m.set.TopBar, h.m.zoomed, h.m.set.Frames = true, false, "focused"
		h.update(windowSize(160, rows))
		h.m.View()
		_, gap, _ := h.m.blockPlace(BlockEverything)
		if fits := h.m.shell.everything.fits; fits < maxWaiting && gap > 0 {
			t.Errorf("%d rows: %d of %d fit under a blank row", rows, fits, maxWaiting)
		}
	}
}

func TestHoverOnAPanelIsFaint(t *testing.T) {
	h := oneFrameWindow(t, 160, 44)
	x, y := h.inBlock(BlockProjects, "Release")
	h.point(x, y)
	if bg := h.bgAt(x, y); !colourIs(bg, h.m.theme.HoverRow) {
		t.Errorf("a plain row is on %v", bg)
	}
}

func TestTheChosenCardHasAHover(t *testing.T) {
	h := topWindow(t, 160, 50)
	h.press("ctrl+b", "w")
	h.m.View()
	r := overview(h).cardRect(h.m, 0)
	h.point(r.X+5, r.Y+1+5)
	h.m.View()
	if c := h.m.canvas.CellAt(r.X, r.Y+1); !colourIs(c.Style.Fg, h.m.theme.Text) {
		t.Errorf("its frame is %v", c.Style.Fg)
	}
}

func TestLeavingAProgramAfterAResize(t *testing.T) {
	h := topWindow(t, 160, 44)
	s := &screen{}
	if have := h.m.screens[h.m.termID()]; have != nil {
		s = have
	}
	h.m.screens[h.m.termID()] = s
	s.wantsMouse, s.wantsMotion = true, true
	a := h.m.progArea()
	h.point(a.X+5, a.Y+5)
	h.update(windowSize(200, 60))
	h.srv.take()
	h.update(tea.BlurMsg{})
	if e := h.srv.last(t, protocol.TypeMouse).Mouse; e.X >= 0 || e.Y >= 0 {
		t.Errorf("told %d, %d", e.X, e.Y)
	}
}

func TestDecisionRowsArePurpleToo(t *testing.T) {
	h := col1Window(t, overviewProjects, blockedTabs(), "o")
	n := 0
	for _, r := range h.m.shell.list.rows(h.m) {
		if r.Symbol == "◆" {
			n++
			if !r.Purple {
				t.Errorf("%q isn't", r.Left)
			}
		}
	}
	if n != 2 {
		t.Errorf("%d rows wait on a decision", n)
	}
}

func TestNarrowOverviewButtonsAreWhereTheyShow(t *testing.T) {
	for w := 24; w <= 70; w++ {
		h := topWindow(t, 160, 44)
		h.press("ctrl+b", "w")
		h.update(windowSize(w, 44))
		p := overview(h)
		r := h.m.slotRect(p)
		row := ansi.Strip(h.view()[r.Y+1])
		for i, s := range p.filterSpans(h.m) {
			if shown := strings.TrimSuffix(ansi.Cut(row, r.X+1+s.from, r.X+1+s.to), "…"); !strings.HasPrefix(" "+h.m.filterNames()[i]+" ", shown) {
				t.Errorf("%d wide: %q is where %q is", w, shown, h.m.filterNames()[i])
			}
		}
		x := columnOf(ansi.Strip(h.view()[r.Y]), pageClose)
		if on := x >= 0 && h.m.onPageClose(p, x-r.X, 0); on != (x >= 0) || pageCloseAt(r.W) != "" && x < 0 {
			t.Errorf("%d wide: the close button is at %d", w, x)
		}
	}
}
