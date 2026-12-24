package vt

import (
	uv "github.com/charmbracelet/ultraviolet"
)

// DefaultScrollbackSize is the default maximum number of lines in the scrollback buffer.
const DefaultScrollbackSize = 10000

// Scrollback represents a scrollback buffer that stores lines scrolled off the screen.
//
// It is a ring buffer: once full, each new line replaces the oldest one in
// place, so adding a line costs the same however many lines are kept.
type Scrollback struct {
	// lines holds the lines, oldest at head once the buffer is full. Until
	// then head is 0 and new lines are appended.
	// Each is packed (InOut patch, see PATCHES.md).
	lines    []packedLine
	packer   packer
	head     int
	maxLines int
	// dropped counts the lines that have left the buffer (InOut patch, see
	// PATCHES.md).
	dropped int
}

// NewScrollback creates a new scrollback buffer with the given maximum number of lines.
func NewScrollback(maxLines int) *Scrollback {
	if maxLines <= 0 {
		maxLines = DefaultScrollbackSize
	}
	return &Scrollback{
		lines:    make([]packedLine, 0, min(maxLines, 1000)), // Pre-allocate reasonable capacity
		maxLines: maxLines,
	}
}

// Push adds a line to the scrollback buffer.
// If the buffer is full, the oldest line is removed.
//
// The line is copied, so the caller may reuse it.
func (s *Scrollback) Push(line uv.Line) {
	s.pushRow(line, len(line), fills(line, len(line)))
}

// pushRow is Push for a line that is known to be blank from column used on,
// which saves looking at the blank cells to trim them. full is whether it
// filled its screen (InOut patch, see PATCHES.md).
func (s *Scrollback) pushRow(line uv.Line, used int, full bool) {
	if s == nil || s.maxLines <= 0 {
		return
	}

	// Trim trailing empty cells. This helps with wrapping and window
	// resizing.
	n := min(used, len(line))
	for n > 0 && isBlank(&line[n-1]) {
		n--
	}

	packed := s.packer.pack(line[:n])
	packed.full = full
	if len(s.lines) < s.maxLines {
		s.lines = append(s.lines, packed)
		return
	}
	s.lines[s.head] = packed
	s.dropped++
	s.head++
	if s.head == len(s.lines) {
		s.head = 0
	}
}

// isBlank reports whether c is a zero cell or equal to [uv.EmptyCell]. It is
// the same as checking c.IsZero() || c.Equal(&uv.EmptyCell), without
// comparing colors.
func isBlank(c *uv.Cell) bool {
	switch c.Width {
	case 1:
		if len(c.Content) != 1 || c.Content[0] != ' ' {
			return false
		}
	case 0:
		if len(c.Content) != 0 {
			return false
		}
	default:
		return false
	}
	return c.Style.Fg == nil && c.Style.Bg == nil && c.Style.UnderlineColor == nil &&
		c.Style.Attrs == 0 && c.Style.Underline == uv.UnderlineNone &&
		len(c.Link.URL) == 0 && len(c.Link.Params) == 0
}

// PushN adds n lines from the buffer starting at line y to the scrollback.
func (s *Scrollback) PushN(buf *uv.RenderBuffer, y, n int) {
	if s == nil || buf == nil || n <= 0 {
		return
	}

	for i := range min(n, buf.Height()-y) {
		if line := buf.Line(y + i); line != nil {
			s.Push(line)
		}
	}
}

// Len returns the number of lines in the scrollback buffer.
func (s *Scrollback) Len() int {
	if s == nil {
		return 0
	}
	return len(s.lines)
}

// Dropped returns how many lines have left the buffer, by being pushed out
// when it was full, by SetMaxLines or by Clear. A line's number counted
// from the first line ever pushed is Dropped() plus its index, which
// doesn't change as lines are added (InOut patch, see PATCHES.md).
func (s *Scrollback) Dropped() int {
	if s == nil {
		return 0
	}
	return s.dropped
}

// MaxLines returns the maximum number of lines the scrollback buffer can hold.
func (s *Scrollback) MaxLines() int {
	if s == nil {
		return 0
	}
	return s.maxLines
}

// SetMaxLines sets the maximum number of lines in the scrollback buffer.
// If the current number of lines exceeds the new maximum, oldest lines are removed.
func (s *Scrollback) SetMaxLines(maxLines int) {
	if s == nil || maxLines <= 0 {
		return
	}

	lines := s.ordered()
	if len(lines) > maxLines {
		// Remove oldest lines
		s.dropped += len(lines) - maxLines
		lines = lines[len(lines)-maxLines:]
	}
	// Copy the lines in order into a new buffer, which also lets go of the
	// lines that were removed.
	s.lines = append(make([]packedLine, 0, max(len(lines), min(maxLines, 1000))), lines...)
	s.head = 0
	s.maxLines = maxLines
}

// Line returns the line at the given index.
// Index 0 is the oldest line, Len()-1 is the most recent.
// Returns nil if index is out of bounds.
//
// The line is a copy. To read many, AppendLine can reuse one line's memory.
func (s *Scrollback) Line(index int) uv.Line {
	l, ok := s.packed(index)
	if !ok {
		return nil
	}
	return l.appendTo(make(uv.Line, 0, l.cells))
}

// AppendLine adds the cells of the line at the given index to line, which
// is given back as it was if index is out of bounds.
func (s *Scrollback) AppendLine(line uv.Line, index int) uv.Line {
	l, ok := s.packed(index)
	if !ok {
		return line
	}
	return l.appendTo(line)
}

func (s *Scrollback) packed(index int) (packedLine, bool) {
	if s == nil || index < 0 || index >= len(s.lines) {
		return packedLine{}, false
	}
	index += s.head
	if index >= len(s.lines) {
		index -= len(s.lines)
	}
	return s.lines[index], true
}

// Lines returns a copy of all lines in the scrollback buffer.
// Index 0 is the oldest line.
func (s *Scrollback) Lines() []uv.Line {
	if s == nil {
		return nil
	}
	lines := make([]uv.Line, 0, len(s.lines))
	for i := range s.lines {
		lines = append(lines, s.Line(i))
	}
	return lines
}

// ordered is the packed lines, oldest first.
func (s *Scrollback) ordered() []packedLine {
	if s.head == 0 {
		return s.lines
	}
	lines := make([]packedLine, 0, len(s.lines))
	lines = append(lines, s.lines[s.head:]...)
	return append(lines, s.lines[:s.head]...)
}

// Full reports whether the line at the given index filled the screen it was on
// when it was written, as one that ran on into the next did (InOut patch, see
// PATCHES.md).
func (s *Scrollback) Full(index int) bool {
	l, _ := s.packed(index)
	return l.full
}

// Clear removes all lines from the scrollback buffer.
func (s *Scrollback) Clear() {
	if s == nil {
		return
	}
	s.dropped += len(s.lines)
	clear(s.lines)
	s.lines = s.lines[:0]
	s.head = 0
}

// CellAt returns a copy of the cell at the given position in the scrollback buffer.
// x is the column, y is the line index (0 = oldest).
// Returns nil if position is out of bounds.
func (s *Scrollback) CellAt(x, y int) *uv.Cell {
	line := s.Line(y)
	if line == nil || x < 0 || x >= len(line) {
		return nil
	}
	return &line[x]
}
