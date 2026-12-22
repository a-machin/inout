package vt

import (
	"image/color"
	"math/rand"
	"reflect"
	"runtime"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// What comes out of the scrollback is, cell for cell, what went in, whatever
// is in the cells (InOut patch, see PATCHES.md).
func TestScrollbackKeepsEveryCell(t *testing.T) {
	contents := []uv.Cell{
		{}, {Content: " ", Width: 1}, {Content: "a", Width: 1}, {Content: "~", Width: 1},
		{Content: "\x01", Width: 1}, {Content: "\x7f", Width: 1}, {Content: "a", Width: 0}, {Content: "a", Width: 2},
		{Content: "é", Width: 1}, {Content: "e\u0301", Width: 1}, {Content: "─", Width: 1}, {Content: "中", Width: 2},
		{Content: "👩‍👩‍👧‍👦", Width: 2}, {Content: "\xff", Width: 1}, {Content: "", Width: 1}, {Content: "", Width: -1},
		{Content: string(make([]byte, 300)), Width: 70},
	}
	styles := []uv.Style{
		{}, {Fg: ansi.Red}, {Fg: ansi.IndexedColor(200), Bg: ansi.IndexedColor(3)},
		{Fg: color.RGBA{1, 2, 3, 255}, Attrs: uv.AttrBold | uv.AttrItalic},
		{UnderlineColor: color.RGBA{9, 8, 7, 255}, Underline: uv.UnderlineCurly}, {Attrs: uv.AttrReverse},
	}
	links := []uv.Link{{}, {}, {}, {URL: "https://example.com/a"}, {URL: "https://example.com/a", Params: "id=1"}}
	r := rand.New(rand.NewSource(1))
	sb := NewScrollback(150)
	var want []uv.Line
	for range 400 {
		line := make(uv.Line, r.Intn(120))
		style, link := styles[0], links[0]
		for i := range line {
			if r.Intn(6) == 0 {
				style, link = styles[r.Intn(len(styles))], links[r.Intn(len(links))]
			}
			line[i] = contents[r.Intn(len(contents))]
			line[i].Style, line[i].Link = style, link
		}
		if n := len(line); n > 0 {
			line[n-1] = uv.Cell{Content: "x", Width: 1} // so nothing is trimmed
		}
		want = append(want, line)
		sb.Push(line)
	}
	want = want[len(want)-150:]
	var buf uv.Line
	for y, line := range want {
		got := sb.Line(y)
		buf = sb.AppendLine(buf[:0], y)
		if len(got) != len(line) || len(buf) != len(line) {
			t.Fatalf("line %d has %d and %d cells, want %d", y, len(got), len(buf), len(line))
		}
		for x := range line {
			if got[x] != line[x] || buf[x] != line[x] {
				t.Fatalf("line %d cell %d is %#v and %#v, want %#v", y, x, got[x], buf[x], line[x])
			}
		}
	}
}

// A line read stays as it was while more are added.
func TestScrollbackLineIsACopy(t *testing.T) {
	sb := NewScrollback(1)
	sb.Push(testLine("old", 5))
	line := sb.Line(0)
	sb.Push(testLine("new", 5))
	if got := lineText(line); got != "old" {
		t.Fatalf("the line read is now %q", got)
	}
}

// History is most of what a server with many tabs holds, so a line costs
// about its text, not a [uv.Cell] of 112 bytes for each column.
func TestScrollbackIsSmall(t *testing.T) {
	line := make(uv.Line, 100)
	for i := range line {
		line[i] = uv.Cell{Content: "a", Width: 1}
		if i/10%2 == 0 {
			line[i].Style.Fg = ansi.IndexedColor(i / 10)
		}
	}
	heap := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	const lines = 5000
	sb := NewScrollback(lines)
	before := heap()
	for range lines {
		sb.Push(line)
	}
	each := (heap() - before) / lines
	runtime.KeepAlive(sb)
	t.Logf("%d bytes a line", each)
	if each > 600 {
		t.Fatalf("a line of 100 cells takes %d bytes, want at most 600", each)
	}
}

// A picture in half blocks has its own colours in every cell. Kept as shared
// styles it would take several times what plain cells do.
func TestScrollbackPictureIsSmall(t *testing.T) {
	heap := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	r := rand.New(rand.NewSource(1))
	rgb := func() color.Color {
		v := r.Uint32()
		return color.RGBA{uint8(v), uint8(v >> 8), uint8(v >> 16), 0xFF}
	}
	const lines, width = 2000, 100
	sb := NewScrollback(lines)
	before := heap()
	line := make(uv.Line, width)
	for range lines {
		for i := range line {
			line[i] = uv.Cell{Content: "\u2580", Width: 1, Style: uv.Style{Fg: rgb(), Bg: rgb()}}
		}
		sb.Push(line)
	}
	each := (heap() - before) / (lines * width)
	runtime.KeepAlive(sb)
	t.Logf("%d bytes a cell", each)
	if each > 32 {
		t.Fatalf("a cell of a picture takes %d bytes, want at most 32", each)
	}
	if got := sb.Line(lines - 1); !reflect.DeepEqual(got, line) {
		t.Fatal("the picture came back different")
	}
}

// Lines whose style changes often are kept another way (see directRun), and
// come back the same whatever is in them.
func TestScrollbackKeepsBusyLines(t *testing.T) {
	colors := []color.Color{nil, ansi.Red, ansi.BrightBlue, ansi.IndexedColor(1), ansi.IndexedColor(200), color.RGBA{1, 2, 3, 0xFF}, color.RGBA{}, color.Transparent, color.CMYK{1, 2, 3, 4}, color.RGBA{1, 2, 3, 4}}
	r := rand.New(rand.NewSource(2))
	pick := func(n int) color.Color { return colors[r.Intn(n)] }
	sb := NewScrollback(1)
	for n := range 3000 {
		kinds := 7 // colours a directRun can hold
		if n%3 == 0 {
			kinds = len(colors)
		}
		line := make(uv.Line, 1+r.Intn(60))
		for i := range line {
			line[i] = uv.Cell{Content: "x", Width: 1, Style: uv.Style{Fg: pick(kinds), Bg: pick(kinds), Attrs: uint8(r.Intn(256)), Underline: uv.Underline(r.Intn(6))}}
			if n%5 == 0 && r.Intn(9) == 0 {
				line[i].Link.URL = "https://example.com"
			}
			if n%7 == 0 && r.Intn(9) == 0 {
				line[i].Style.UnderlineColor = pick(kinds)
			}
		}
		sb.Push(line)
		if got := sb.Line(0); !reflect.DeepEqual(got, line) {
			t.Fatalf("line %d came back as\n%v\nwant\n%v", n, got, line)
		}
	}
}
