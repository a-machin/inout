package app

import (
	"math/rand"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

// randomRow is a row as programs and blocks write them: colours, wide
// characters, links, and now and then a style or link left open.
func randomRow(r *rand.Rand) string {
	parts := []string{"plain words", " ", "日本", "🦢", "👨‍👩‍👧", "é", "\x1b[m", "\x1b[0m", "\x1b[1m", "\x1b[31mred", "\x1b[48;2;40;40;60mon blue",
		"\x1b[38;2;1;2;3m", "\x1b[7mback to front\x1b[27m", "\x1b[4:3m", "\x1b]8;;https://example.test\x07link", "\x1b]8;;\x07", "      ", "│", "\x1b[m"}
	var b strings.Builder
	for range r.Intn(9) {
		b.WriteString(parts[r.Intn(len(parts))])
	}
	if r.Intn(3) > 0 {
		b.WriteString("\x1b[m\x1b]8;;\x07")
	}
	return b.String()
}

func randomLayer(r *rand.Rand) *lipgloss.Layer {
	rows := make([]string, r.Intn(8))
	for i := range rows {
		rows[i] = randomRow(r)
	}
	return lipgloss.NewLayer(strings.Join(rows, "\n")).X(r.Intn(40) - 5).Y(r.Intn(14) - 2).Z(r.Intn(3))
}

// Drawing after drawing on one canvas, each a little different from the last,
// gives what lipgloss gives on a new one.
func TestCanvasDrawsWhatLipglossDoes(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	const w, h = 40, 12
	kept := newCanvas(w, h)
	var layers []*lipgloss.Layer
	for i := range 6000 {
		switch n := r.Intn(8); {
		case n == 0 && len(layers) > 0:
			layers = layers[:len(layers)-1]
		case n == 1 && len(layers) < 8 || len(layers) == 0:
			layers = append(layers, randomLayer(r))
		case n == 2:
			at := r.Intn(len(layers))
			layers[at].X(r.Intn(40) - 5)
		case n == 3: // lit by the pointer, for this drawing alone
			for x := range 5 {
				if c := kept.CellAt(x, 3); c != nil && c.Width > 0 {
					lit := *c
					lit.Style.Bg = lipgloss.Color("#ff0000")
					kept.SetCell(x, 3, &lit)
				}
			}
			kept.Render()
		case n > 4: // one row of one layer, as a program printing does
			l := layers[r.Intn(len(layers))]
			rows := strings.Split(l.GetContent(), "\n")
			rows[r.Intn(len(rows))] = randomRow(r)
			at := 0
			for layers[at] != l {
				at++
			}
			layers[at] = lipgloss.NewLayer(strings.Join(rows, "\n")).X(l.GetX()).Y(l.GetY()).Z(l.GetZ())
		}
		kept.draw(layers)
		want := lipgloss.NewCanvas(w, h).Compose(lipgloss.NewCompositor(layers...)).Render()
		if got := kept.Render(); got != want {
			t.Fatalf("drawing %d\n got %q\nwant %q", i, got, want)
		}
	}
}

// A row of a layer changing redraws that row alone.
func TestCanvasRedrawsOnlyTheRowsThatDiffer(t *testing.T) {
	c := newCanvas(20, 5)
	side := lipgloss.NewLayer("a\nb\nc\nd\ne")
	c.draw([]*lipgloss.Layer{side, lipgloss.NewLayer("1\n2\n3\n4\n5").X(5)})
	c.Render()
	c.draw([]*lipgloss.Layer{side, lipgloss.NewLayer("1\n2\nX\n4\n5").X(5)})
	for y, old := range c.old {
		if old != (y == 2) {
			t.Errorf("row %d redrawn: %v", y, old)
		}
	}
}
