package vt

import (
	"encoding/binary"
	"image/color"
	"slices"
	"unique"

	uv "github.com/charmbracelet/ultraviolet"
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
	text []byte
	runs []styleRun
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
	p.text, p.runs = p.text[:0], p.runs[:0]
	for i := range line {
		c := &line[i]
		if i == 0 || !sameStyle(c, &line[i-1]) {
			p.runs = append(p.runs, styleRun{p.styleOf(c), i})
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
		for range end - run.from {
			c := uv.Cell{Style: s.style, Link: s.link}
			b := text[0]
			text = text[1:]
			if b < shortCell {
				c.Content, c.Width = ascii[b], 1
			} else {
				n := int(b & 0x0F)
				if b == longCell {
					var width int64
					width, text = varint(text)
					var size uint64
					size, text = uvarint(text)
					c.Width, n = int(width), int(size)
				} else {
					c.Width = int(b>>4) & 0x03
				}
				c.Content, text = text[:n], text[n:]
			}
			line = append(line, c)
		}
	}
	return line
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
