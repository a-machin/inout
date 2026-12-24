package vt

import (
	"encoding/binary"
	"image/color"
	"slices"
	"unique"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// How the scrollback keeps its lines (InOut patch, see PATCHES.md). A
// [uv.Cell] is 112 bytes, nearly all of it style and link, which runs of
// cells share. A packed line keeps each cell's content and width as a few
// bytes of text, and each run's style and link once.

// packedLine is one line of the scrollback.
type packedLine struct {
	// text is the cells' contents and widths, one after the other:
	//
	//	0x00 to 0x7F    that one character, 1 wide
	//	0x80 to 0xBF    0b10wwllll, w wide, and l bytes of content after it
	//	0xFF            the width and the content's length as varints, then it
	text  string
	cells int
	// runs may be shared with other lines, so it is never changed.
	runs []styleRun
	// direct is the runs instead when the style changes every few cells, as
	// in a picture drawn with half blocks.
	direct []directRun
	// full is what Scrollback.Full says of it.
	full bool
}

// styleRun is a run of cells with the same style and link, from the column
// from to the next run's, or the line's end.
type styleRun struct {
	style unique.Handle[cellStyle]
	from  int
}

// cellStyle is what a cell has besides its content and width.
type cellStyle struct {
	style uv.Style
	link  uv.Link
}

// directRun is a styleRun with its style written out rather than shared: 16
// bytes, where a shared style used once costs a few hundred. It has no room
// for a link, an underline colour or an unusual kind of colour.
type directRun struct {
	fg, bg           uint32
	from             uint32
	attrs, underline uint8
	fgKind, bgKind   colorKind
}

type colorKind uint8

const (
	noColor colorKind = iota
	basicColor
	indexedColor
	rgbaColor
)

// directColor is c as a directRun keeps it, or false if it can't.
func directColor(c color.Color) (uint32, colorKind, bool) {
	switch c := c.(type) {
	case nil:
		return 0, noColor, true
	case ansi.BasicColor:
		return uint32(c), basicColor, true
	case ansi.IndexedColor:
		return uint32(c), indexedColor, true
	case color.RGBA:
		return uint32(c.R)<<24 | uint32(c.G)<<16 | uint32(c.B)<<8 | uint32(c.A), rgbaColor, true
	}
	return 0, noColor, false
}

func (k colorKind) color(v uint32) color.Color {
	switch k {
	case basicColor:
		return ansi.BasicColor(v)
	case indexedColor:
		return ansi.IndexedColor(v)
	case rgbaColor:
		return color.RGBA{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}
	}
	return nil
}

// directRuns is the runs of line that start at starts, or nil if a
// directRun can't hold one of them.
func directRuns(line uv.Line, starts []int) []directRun {
	runs := make([]directRun, len(starts))
	for i, from := range starts {
		c := &line[from]
		fg, fgKind, ok := directColor(c.Style.Fg)
		bg, bgKind, ok2 := directColor(c.Style.Bg)
		if !ok || !ok2 || c.Style.UnderlineColor != nil || c.Link != (uv.Link{}) {
			return nil
		}
		runs[i] = directRun{fg, bg, uint32(from), c.Style.Attrs, c.Style.Underline, fgKind, bgKind}
	}
	return runs
}

const (
	shortCell = 0x80
	longCell  = 0xFF
)

// ascii is each one-byte character as a string, so reading one back shares
// it rather than making it.
var ascii = func() (s [shortCell]string) {
	for i := range s {
		s[i] = string(rune(i))
	}
	return s
}()

// packer packs lines, reusing its memory between them.
type packer struct {
	text   []byte
	starts []int // where each run starts
	runs   []styleRun
	// last is the run style packed last and its handle: a line often starts
	// as the one before it did.
	last   cellStyle
	handle unique.Handle[cellStyle]
	any    bool
	// shared is the runs of the line packed last, for the next to use when
	// they are the same, as they are for plain text.
	shared []styleRun
}

func (p *packer) pack(line uv.Line) packedLine {
	if len(line) == 0 {
		return packedLine{}
	}
	p.text, p.starts, p.runs = p.text[:0], p.starts[:0], p.runs[:0]
	for i := range line {
		c := &line[i]
		if i == 0 || !sameStyle(c, &line[i-1]) {
			p.starts = append(p.starts, i)
		}
		n := len(c.Content)
		switch {
		case n == 1 && c.Width == 1 && c.Content[0] < shortCell:
			p.text = append(p.text, c.Content[0])
			continue
		case n < 16 && c.Width >= 0 && c.Width < 4:
			p.text = append(p.text, shortCell|byte(c.Width)<<4|byte(n))
		default:
			p.text = append(p.text, longCell)
			p.text = binary.AppendVarint(p.text, int64(c.Width))
			p.text = binary.AppendUvarint(p.text, uint64(n))
		}
		p.text = append(p.text, c.Content...)
	}
	if len(p.starts) > 8 && len(p.starts) > len(line)/4 {
		if direct := directRuns(line, p.starts); direct != nil {
			return packedLine{text: string(p.text), cells: len(line), direct: direct}
		}
	}
	for _, from := range p.starts {
		p.runs = append(p.runs, styleRun{p.styleOf(&line[from]), from})
	}
	if !slices.Equal(p.runs, p.shared) {
		p.shared = append(make([]styleRun, 0, len(p.runs)), p.runs...)
	}
	return packedLine{text: string(p.text), cells: len(line), runs: p.shared}
}

// sameStyle says whether a and b have the same style and link. Most cells
// have no colours, and checking for that first is much quicker than
// comparing them.
func sameStyle(a, b *uv.Cell) bool {
	return a.Style.Attrs == b.Style.Attrs && a.Style.Underline == b.Style.Underline &&
		sameColor(a.Style.Fg, b.Style.Fg) && sameColor(a.Style.Bg, b.Style.Bg) &&
		sameColor(a.Style.UnderlineColor, b.Style.UnderlineColor) && a.Link == b.Link
}

func sameColor(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a == b
}

func (p *packer) styleOf(c *uv.Cell) unique.Handle[cellStyle] {
	s := cellStyle{c.Style, c.Link}
	if !p.any || s != p.last {
		p.last, p.handle, p.any = s, unique.Make(s), true
	}
	return p.handle
}

// appendTo adds the line's cells to line.
func (l packedLine) appendTo(line uv.Line) uv.Line {
	text := l.text
	for i, run := range l.runs {
		s, end := run.style.Value(), l.cells
		if i+1 < len(l.runs) {
			end = l.runs[i+1].from
		}
		line, text = appendCells(line, uv.Cell{Style: s.style, Link: s.link}, end-run.from, text)
	}
	for i, run := range l.direct {
		end := l.cells
		if i+1 < len(l.direct) {
			end = int(l.direct[i+1].from)
		}
		style := uv.Style{Fg: run.fgKind.color(run.fg), Bg: run.bgKind.color(run.bg), Attrs: run.attrs, Underline: run.underline}
		line, text = appendCells(line, uv.Cell{Style: style}, end-int(run.from), text)
	}
	return line
}

// appendCells adds n cells like c to line, with the contents and widths at
// the start of text, and gives the rest of text.
func appendCells(line uv.Line, c uv.Cell, n int, text string) (uv.Line, string) {
	for range n {
		b := text[0]
		text = text[1:]
		if b < shortCell {
			c.Content, c.Width = ascii[b], 1
		} else {
			size := int(b & 0x0F)
			if b == longCell {
				var width int64
				width, text = varint(text)
				var long uint64
				long, text = uvarint(text)
				c.Width, size = int(width), int(long)
			} else {
				c.Width = int(b>>4) & 0x03
			}
			c.Content, text = text[:size], text[size:]
		}
		line = append(line, c)
	}
	return line, text
}

// varint and uvarint read a number from the start of s and give the rest.
func varint(s string) (int64, string) {
	u, rest := uvarint(s)
	v := int64(u >> 1)
	if u&1 != 0 {
		v = ^v
	}
	return v, rest
}

func uvarint(s string) (uint64, string) {
	var v uint64
	for i := 0; ; i++ {
		b := s[i]
		v |= uint64(b&0x7F) << (7 * i)
		if b < 0x80 {
			return v, s[i+1:]
		}
	}
}
