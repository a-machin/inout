package layout

import "testing"

func TestTabArea(t *testing.T) {
	for _, c := range []struct{ cols, rows, w, h int }{
		{100, 30, 70, 27}, // the 28-column bar, the frame and the strip
		{80, 30, 74, 27},  // a 4-column rail
		{60, 30, 54, 27},
		{59, 20, 57, 17}, // too narrow for the sidebar, still framed
		{20, 5, 18, 2},   // the smallest framed tab
		{20, 4, 20, 3},   // too short for the frame
		{12, 30, 12, 29}, // too narrow for the frame
		{1, 1, 1, 1},     // never below 1×1
	} {
		if w, h := TabArea(c.cols, c.rows); w != c.w || h != c.h {
			t.Errorf("TabArea(%d, %d) = %d×%d, want %d×%d", c.cols, c.rows, w, h, c.w, c.h)
		}
	}
}

func TestFrameFollowsTheBar(t *testing.T) {
	// Zoomed (no bar) the frame stays; the tab takes the window less the frame.
	if w, h := TabAreaFor(120, 30, 0, 0); w != 118 || h != 27 {
		t.Errorf("zoomed: %d×%d, want 118×27", w, h)
	}
	if !Framed(120, 30, 0) || Framed(20, 4, 0) {
		t.Error("the frame shows when there's room for it and not otherwise")
	}
	if got := BodyRows(30); got != 29 {
		t.Errorf("BodyRows(30) = %d, want 29: the window less the strip", got)
	}
}

func TestTabAreaForPanel(t *testing.T) {
	// 120 less the 28-column bar and the 40-column panel leaves 52 columns,
	// and the frame takes 2 of those.
	if w, h := TabAreaFor(120, 30, 28, 40); w != 50 || h != 27 {
		t.Errorf("TabAreaFor(120, 30, 28, 40) = %d×%d, want 50×27", w, h)
	}
	for cols, want := range map[int]int{120: 40, 90: 30, 80: 26, 79: 0} {
		if got := PanelCols(cols); got != want {
			t.Errorf("PanelCols(%d) = %d, want %d", cols, got, want)
		}
	}
}

func TestPluginPanelCols(t *testing.T) {
	for _, c := range []struct {
		cols  int
		width string
		want  int
	}{
		{120, "40%", 48},
		{120, "20%", 30}, // never under 30
		{120, "48", 48},
		{120, "90", 72}, // never over 60% of the window
		{120, "", 48},   // no width: 40%
		{120, "wide", 48},
		{80, "40%", 32},
		{70, "40%", 0}, // too narrow for a panel
	} {
		if got := PluginPanelCols(c.cols, c.width); got != c.want {
			t.Errorf("PluginPanelCols(%d, %q) = %d, want %d", c.cols, c.width, got, c.want)
		}
	}
}

func TestBarColsWidth(t *testing.T) {
	for _, c := range []struct {
		cols, width int
		rail, zoom  bool
		want        int
	}{
		{100, 28, false, false, 28},
		{99, 28, false, false, 4},
		{110, 40, false, false, 4}, // a wide bar would leave under 72 columns
		{112, 40, false, false, 40},
		{59, 28, false, false, 0},
		{200, 28, true, false, 4},
		{200, 28, false, true, 0},
		{110, 60, false, false, 4},
	} {
		if got := BarCols(c.cols, c.width, c.rail, c.zoom); got != c.want {
			t.Errorf("BarCols(%d, %d, %v, %v) = %d, want %d", c.cols, c.width, c.rail, c.zoom, got, c.want)
		}
	}
}

func TestShellForWide(t *testing.T) {
	s := ShellFor(200, 50, false)
	want := Shell{
		Mode: ShellFull,
		Col1: Rect{0, 0, 32, 48},
		Col2: Rect{32, 0, 37, 49},
		Foot: Rect{0, 48, 32, 1},
		Bar:  Rect{0, 49, 69, 1},
		Term: Rect{69, 0, 131, 50},
	}
	if s != want {
		t.Errorf("ShellFor(200, 50) = %+v, want %+v", s, want)
	}
}

func TestShellForNarrower(t *testing.T) {
	for _, c := range []struct {
		name         string
		cols         int
		c1, c2, term int
	}{
		{"140", 140, 28, 32, 80},
		{"132", 132, 24, 28, 80},
		{"160", 160, 32, 37, 91},
	} {
		s := ShellFor(c.cols, 40, false)
		if s.Mode != ShellFull || s.Col1.W != c.c1 || s.Col2.W != c.c2 || s.Term.W != c.term {
			t.Errorf("ShellFor(%d): mode %v, col1 %d, col2 %d, term %d; want full, %d, %d, %d",
				c.cols, s.Mode, s.Col1.W, s.Col2.W, s.Term.W, c.c1, c.c2, c.term)
		}
	}
}

func TestShellFor120(t *testing.T) {
	s := ShellFor(120, 30, false)
	if s.Mode != ShellTermOnly || s.Term != (Rect{0, 0, 120, 29}) || s.Bar != (Rect{0, 29, 120, 1}) {
		t.Errorf("ShellFor(120, 30) = %+v", s)
	}
	if s.Col1 != (Rect{}) || s.Col2 != (Rect{}) || s.Foot != (Rect{}) {
		t.Errorf("term-only shell should have no columns: %+v", s)
	}
}

func TestShellForZoom(t *testing.T) {
	if s := ShellFor(200, 50, true); s.Mode != ShellTermOnly || s.Term.W != 200 {
		t.Errorf("zoomed ShellFor = %+v, want the terminal alone", s)
	}
}
