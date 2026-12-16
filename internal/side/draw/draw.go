// Package draw turns a side view into styled lines for a width: markdown
// parsed with goldmark and drawn here, text as it is. Prose wraps to the
// width. Code, tables and text don't, because wrapping breaks a diagram, so
// their lines can be wider than the width and the window cuts them.
package draw

import (
	"bytes"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/side"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Styles are the four a view is drawn in. Bold, italic and strikethrough
// are added to them where the text asks for it.
type Styles struct{ Text, Muted, Heading, Code lipgloss.Style }

// maxDepth is how many levels of quote and list indent a line. Deeper ones
// are drawn at the same indent.
const maxDepth = 8

// Lines is v as lines for a view w cells wide. Lines from code, tables and
// text can be wider than w; the caller cuts them. Each line stands alone:
// its styles are closed at its end. There is no blank line at the end, and
// an empty view has no lines.
func Lines(v side.View, w int, s Styles) []string {
	if w < 1 {
		w = 1
	}
	r := &drawer{w: w, styles: s}
	if v.Format == side.Text {
		r.text(v.Text)
	} else {
		r.markdown([]byte(v.Text))
	}
	for len(r.lines) > 0 && strings.TrimSpace(ansi.Strip(r.lines[len(r.lines)-1])) == "" {
		r.lines = r.lines[:len(r.lines)-1]
	}
	return r.lines
}

// base is which of the four styles a piece starts from.
type base uint8

const (
	baseText base = iota
	baseMuted
	baseHeading
	baseCode
)

// key is how a piece is styled.
type key struct {
	base                 base
	bold, italic, strike bool
}

func (k key) index() int {
	i := int(k.base) << 3
	if k.bold {
		i |= 1
	}
	if k.italic {
		i |= 2
	}
	if k.strike {
		i |= 4
	}
	return i
}

// piece is some text in one style.
type piece struct {
	text string
	k    key
}

// pieces is a line's pieces: its text, or a prefix to it.
type pieces []piece

func (p pieces) width() int {
	n := 0
	for _, x := range p {
		n += ansi.StringWidth(x.text)
	}
	return n
}

// ctx is where a block is drawn: what each of its lines starts with, how
// deep it is in quotes and lists, and the style its prose starts from.
type ctx struct {
	prefix pieces
	width  int // of prefix
	depth  int
	base   base
}

// drawer is one call of Lines.
type drawer struct {
	w      int
	styles Styles
	src    []byte
	lines  []string
	// lead replaces the prefix on the next line: a list item's marker.
	lead  pieces
	leadW int
	// codes holds, for each key, the escape sequences its style writes
	// before and after text. They are found once, by drawing a sample.
	codes [32]struct {
		set        bool
		pre, after string
	}
}

func (d *drawer) style(b base) lipgloss.Style {
	switch b {
	case baseMuted:
		return d.styles.Muted
	case baseHeading:
		return d.styles.Heading
	case baseCode:
		return d.styles.Code
	}
	return d.styles.Text
}

// write adds the text in k's style to b. The style is closed after it, so
// a line never leaks one.
func (d *drawer) write(b *strings.Builder, k key, s string) {
	if s == "" {
		return
	}
	c := &d.codes[k.index()]
	if !c.set {
		c.set = true
		st := d.style(k.base).Bold(k.bold).Italic(k.italic).Strikethrough(k.strike)
		out := st.Render("x")
		if i := strings.Index(out, "x"); i >= 0 {
			c.pre, c.after = out[:i], out[i+1:]
		}
	}
	b.WriteString(c.pre)
	b.WriteString(s)
	b.WriteString(c.after)
}

// render is the pieces as one line, neighbours in the same style sharing
// one set of escapes.
func (d *drawer) render(ps ...pieces) string {
	var b strings.Builder
	var run strings.Builder
	var cur key
	have := false
	flush := func() {
		if have {
			d.write(&b, cur, run.String())
			run.Reset()
			have = false
		}
	}
	for _, p := range ps {
		for _, x := range p {
			if x.text == "" {
				continue
			}
			if have && x.k != cur {
				flush()
			}
			cur, have = x.k, true
			run.WriteString(x.text)
		}
	}
	flush()
	return b.String()
}

// takeLead is what the next line starts with: the lead, once, else the
// context's prefix.
func (d *drawer) takeLead(c ctx) pieces {
	if d.lead != nil {
		p := d.lead
		d.lead, d.leadW = nil, 0
		return p
	}
	return c.prefix
}

// blank adds an empty line inside c: its prefix with the spaces cut off the
// end, so a quote's bar runs through it.
func (d *drawer) blank(c ctx) {
	p := append(pieces(nil), c.prefix...)
	for len(p) > 0 {
		last := &p[len(p)-1]
		last.text = strings.TrimRight(last.text, " ")
		if last.text != "" {
			break
		}
		p = p[:len(p)-1]
	}
	d.lines = append(d.lines, d.render(p))
}

// ---- text

func (d *drawer) text(s string) {
	st := key{}
	for len(s) > 0 {
		line, rest, _ := strings.Cut(s, "\n")
		s = rest
		if strings.TrimSpace(line) == "" {
			d.lines = append(d.lines, "")
			continue
		}
		var b strings.Builder
		d.write(&b, st, line)
		d.lines = append(d.lines, b.String())
	}
}

// ---- markdown

func (d *drawer) markdown(src []byte) {
	d.src = src
	md := goldmark.New(goldmark.WithExtensions(extension.Table, extension.TaskList, extension.Strikethrough))
	doc := md.Parser().Parse(text.NewReader(src))
	d.children(doc, ctx{}, true)
}

// children draws the blocks inside parent, with a blank line between them
// when blanks is true (a tight list item has none). A
// block that draws nothing doesn't leave its blank line behind.
func (d *drawer) children(parent ast.Node, c ctx, blanks bool) {
	drawn := false
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		before := len(d.lines)
		if drawn && blanks {
			d.blank(c)
		}
		mark := len(d.lines)
		d.block(n, c)
		if len(d.lines) == mark {
			d.lines = d.lines[:before]
			continue
		}
		drawn = true
	}
}

// block draws one block.
func (d *drawer) block(n ast.Node, c ctx) {
	switch n := n.(type) {
	case *ast.Heading:
		c.base = baseHeading
		d.prose(n, c, key{base: baseHeading, bold: true})
	case *ast.Paragraph, *ast.TextBlock:
		d.prose(n, c, key{base: c.base})
	case *ast.ThematicBreak:
		avail := max(1, min(d.w-c.width, 40))
		d.emit(c, pieces{{strings.Repeat("─", avail), key{base: baseMuted}}})
	case *ast.FencedCodeBlock, *ast.CodeBlock:
		d.codeLines(n, c)
	case *ast.HTMLBlock:
		d.codeLines(n, c)
		if n.HasClosure() {
			d.emit(c, pieces{{d.clean(string(n.ClosureLine.Value(d.src))), key{base: baseCode}}})
		}
	case *ast.Blockquote:
		inner := c
		inner.base = baseMuted
		inner.depth++
		if c.depth < maxDepth {
			inner.prefix = append(append(pieces(nil), c.prefix...), piece{"│ ", key{base: baseMuted}})
			inner.width += 2
		}
		d.children(n, inner, true)
	case *ast.List:
		d.list(n, c)
	case *east.Table:
		d.table(n, c)
	default:
		d.children(n, c, true)
	}
}

// emit adds a line that isn't wrapped: the prefix, then ps.
func (d *drawer) emit(c ctx, ps pieces) {
	d.lines = append(d.lines, d.render(d.takeLead(c), ps))
}

func (d *drawer) codeLines(n ast.Node, c ctx) {
	ls := n.Lines()
	last := ls.Len()
	for last > 0 && blankSegment(ls.At(last-1), d.src) {
		last--
	}
	for i := 0; i < last; i++ {
		seg := ls.At(i)
		line := strings.TrimRight(string(seg.Value(d.src)), "\r\n")
		d.emit(c, pieces{{d.clean(line), key{base: baseCode}}})
	}
}

func (d *drawer) list(n *ast.List, c ctx) {
	count := 0
	for it := n.FirstChild(); it != nil; it = it.NextSibling() {
		count++
	}
	number := n.Start
	if !n.IsOrdered() {
		number = 0
	}
	digits := len(strconv.Itoa(max(number+count-1, 1)))
	loose := !n.IsTight
	drawn := false
	for it := n.FirstChild(); it != nil; it = it.NextSibling() {
		before := len(d.lines)
		if drawn && loose {
			d.blank(c)
		}
		mark := len(d.lines)
		marker := "• "
		if n.IsOrdered() {
			marker = strconv.Itoa(number) + "." + strings.Repeat(" ", digits-len(strconv.Itoa(number))) + " "
			number++
		}
		inner := c
		inner.depth++
		held := d.lead
		heldW := d.leadW
		if c.depth < maxDepth {
			first, firstW := c.prefix, c.width
			if d.lead != nil {
				first, firstW = d.lead, d.leadW
			}
			d.lead = append(append(pieces(nil), first...), piece{marker, key{base: baseMuted}})
			d.leadW = firstW + ansi.StringWidth(marker)
			inner.prefix = append(append(pieces(nil), c.prefix...), piece{strings.Repeat(" ", ansi.StringWidth(marker)), key{}})
			inner.width += ansi.StringWidth(marker)
		}
		d.children(it, inner, loose)
		if d.lead != nil && c.depth < maxDepth && len(d.lines) == mark {
			// An empty item still shows its marker.
			d.lines = append(d.lines, d.render(d.lead))
		}
		if len(d.lines) > mark || c.depth < maxDepth {
			d.lead, d.leadW = nil, 0
		}
		if len(d.lines) == mark {
			d.lines = d.lines[:before]
			d.lead, d.leadW = held, heldW
			continue
		}
		drawn = true
	}
}

// ---- prose

// clean is s with every character that isn't safe to show taken out.
// Goldmark decodes entities such as &#27; after the text was cleaned, so
// anything it gives back is checked again.
func (d *drawer) clean(s string) string {
	if !strings.ContainsFunc(s, claude.Unsafe) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if claude.Unsafe(r) {
			return -1
		}
		return r
	}, s)
}

// decode is source text with its backslash escapes and entities resolved.
func (d *drawer) decode(b []byte) string {
	if bytes.IndexByte(b, '\\') >= 0 || bytes.IndexByte(b, '&') >= 0 {
		b = util.UnescapePunctuations(util.ResolveEntityNames(util.ResolveNumericReferences(b)))
	}
	return d.clean(string(b))
}

// prose draws the inline content of n, wrapped to the view.
func (d *drawer) prose(n ast.Node, c ctx, k key) {
	var ps pieces
	d.inline(n, k, &ps)
	d.wrap(ps, c)
}

// inline appends the pieces for n's children, in style k.
func (d *drawer) inline(n ast.Node, k key, out *pieces) {
	for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
		switch ch := ch.(type) {
		case *ast.Text:
			*out = append(*out, piece{d.decode(ch.Segment.Value(d.src)), k})
			if ch.HardLineBreak() {
				*out = append(*out, piece{"\n", k})
			} else if ch.SoftLineBreak() {
				*out = append(*out, piece{" ", k})
			}
		case *ast.String:
			*out = append(*out, piece{d.clean(string(ch.Value)), k})
		case *ast.Emphasis:
			e := k
			if ch.Level == 1 {
				e.italic = true
			} else {
				e.bold = true
			}
			d.inline(ch, e, out)
		case *east.Strikethrough:
			e := k
			e.strike = true
			d.inline(ch, e, out)
		case *ast.CodeSpan:
			var b strings.Builder
			for t := ch.FirstChild(); t != nil; t = t.NextSibling() {
				if t, ok := t.(*ast.Text); ok {
					b.Write(t.Segment.Value(d.src))
				}
			}
			e := k
			e.base = baseCode
			*out = append(*out, piece{d.clean(strings.ReplaceAll(b.String(), "\n", " ")), e})
		case *ast.Link:
			d.inline(ch, k, out)
			dest := d.decode(ch.Destination)
			if dest != "" && dest != d.plain(ch) {
				*out = append(*out, piece{" ", k}, piece{"(" + dest + ")", key{base: baseMuted}})
			}
		case *ast.AutoLink:
			*out = append(*out, piece{d.clean(string(ch.Label(d.src))), k})
		case *ast.Image:
			*out = append(*out, piece{"![" + d.plain(ch) + "](" + d.decode(ch.Destination) + ")", k})
		case *ast.RawHTML:
			var b strings.Builder
			for i := 0; i < ch.Segments.Len(); i++ {
				seg := ch.Segments.At(i)
				b.Write(seg.Value(d.src))
			}
			e := k
			e.base = baseCode
			*out = append(*out, piece{d.clean(strings.ReplaceAll(b.String(), "\n", " ")), e})
		case *east.TaskCheckBox:
			box := "[ ]"
			if ch.IsChecked {
				box = "[x]"
			}
			*out = append(*out, piece{box + " ", k})
		default:
			d.inline(ch, k, out)
		}
	}
}

// plain is the text of n's inline content, with no styling.
func (d *drawer) plain(n ast.Node) string {
	var b strings.Builder
	var walk func(ast.Node)
	walk = func(n ast.Node) {
		for ch := n.FirstChild(); ch != nil; ch = ch.NextSibling() {
			switch ch := ch.(type) {
			case *ast.Text:
				b.WriteString(d.decode(ch.Segment.Value(d.src)))
				if ch.SoftLineBreak() || ch.HardLineBreak() {
					b.WriteByte(' ')
				}
			case *ast.String:
				b.WriteString(d.clean(string(ch.Value)))
			default:
				walk(ch)
			}
		}
	}
	walk(n)
	return b.String()
}

// clip is p cut to at most n cells.
func clip(p pieces, n int) pieces {
	var out pieces
	for _, x := range p {
		w := ansi.StringWidth(x.text)
		if w > n {
			x.text = ansi.Truncate(x.text, n, "")
			w = ansi.StringWidth(x.text)
		}
		n -= w
		out = append(out, x)
	}
	return out
}

// wrapper lays words out in lines no wider than the view.
type wrapper struct {
	d        *drawer
	first    pieces // what the first line starts with
	rest     pieces // and every other
	firstW   int
	restW    int
	cur      pieces
	curW     int
	lineNo   int
	word     pieces
	wordW    int
	spaceKey key
	any      bool // a line has been added
}

// avail is how much room line n's text has.
func (w *wrapper) avail() int {
	if w.lineNo == 0 {
		return max(1, w.d.w-w.firstW)
	}
	return max(1, w.d.w-w.restW)
}

func (w *wrapper) endLine() {
	prefix := w.rest
	if w.lineNo == 0 {
		prefix = w.first
	}
	w.d.lines = append(w.d.lines, w.d.render(prefix, w.cur))
	w.cur, w.curW = w.cur[:0], 0
	w.lineNo++
}

// flushWord places the word just read.
func (w *wrapper) flushWord() {
	if len(w.word) == 0 {
		return
	}
	if w.curW > 0 {
		if w.curW+1+w.wordW <= w.avail() {
			w.cur = append(w.cur, piece{" ", w.spaceKey})
			w.curW++
			w.add(w.word, w.wordW)
			w.word, w.wordW = w.word[:0], 0
			return
		}
		w.endLine()
	}
	if w.wordW <= w.avail() {
		w.add(w.word, w.wordW)
	} else {
		w.split()
	}
	w.word, w.wordW = w.word[:0], 0
}

func (w *wrapper) add(p pieces, n int) {
	w.cur = append(w.cur, p...)
	w.curW += n
}

// split places a word that is wider than a line, a character at a time.
func (w *wrapper) split() {
	for _, p := range w.word {
		s, start := p.text, 0
		off := 0
		for off < len(s) {
			c, cw := ansi.FirstGraphemeCluster(s[off:], ansi.GraphemeWidth)
			avail := w.avail()
			if w.curW+cw > avail {
				if off > start {
					w.cur = append(w.cur, piece{s[start:off], p.k})
				}
				start = off
				if w.curW > 0 {
					w.endLine()
					avail = w.avail()
				}
				if cw > avail {
					// A wide character in a one cell line.
					w.cur = append(w.cur, piece{"…", p.k})
					w.curW++
					off += len(c)
					start = off
					continue
				}
			}
			w.curW += cw
			off += len(c)
		}
		if off > start {
			w.cur = append(w.cur, piece{s[start:off], p.k})
		}
	}
}

// wrap lays ps out as lines in c, breaking at spaces.
func (d *drawer) wrap(ps pieces, c ctx) {
	w := &wrapper{d: d, rest: c.prefix, restW: c.width, first: c.prefix, firstW: c.width}
	if d.lead != nil {
		w.first, w.firstW = d.lead, d.leadW
	}
	// A prefix that leaves no room for text is cut so one cell fits.
	if w.firstW > d.w-1 {
		w.first, w.firstW = clip(w.first, d.w-1), d.w-1
	}
	if w.restW > d.w-1 {
		w.rest, w.restW = clip(w.rest, d.w-1), d.w-1
	}
	consumed := d.lead != nil
	started := len(d.lines)
	for _, p := range ps {
		s := p.text
		for s != "" {
			if p.text == "\n" {
				w.flushWord()
				if w.curW > 0 || len(w.cur) > 0 {
					w.endLine()
				}
				break
			}
			i := strings.IndexByte(s, ' ')
			seg := s
			if i >= 0 {
				seg = s[:i]
			}
			if seg != "" {
				w.word = append(w.word, piece{seg, p.k})
				w.wordW += ansi.StringWidth(seg)
			}
			if i < 0 {
				break
			}
			w.flushWord()
			w.spaceKey = p.k
			s = s[i+1:]
		}
	}
	w.flushWord()
	if w.curW > 0 {
		w.endLine()
	}
	if consumed && len(d.lines) > started {
		d.lead, d.leadW = nil, 0
	}
}

// ---- tables

func (d *drawer) table(n *east.Table, c ctx) {
	type cell struct {
		ps    pieces
		width int
		align east.Alignment
	}
	var rows [][]cell
	header := 0
	for r := n.FirstChild(); r != nil; r = r.NextSibling() {
		var row []cell
		k := key{}
		if _, ok := r.(*east.TableHeader); ok {
			k = key{base: baseHeading, bold: true}
			header = len(rows) + 1
		}
		for ce := r.FirstChild(); ce != nil; ce = ce.NextSibling() {
			cl := cell{}
			if tc, ok := ce.(*east.TableCell); ok {
				cl.align = tc.Alignment
			}
			d.inline(ce, k, &cl.ps)
			for i := range cl.ps {
				cl.ps[i].text = strings.ReplaceAll(cl.ps[i].text, "\n", " ")
			}
			cl.width = cl.ps.width()
			row = append(row, cl)
		}
		rows = append(rows, row)
	}
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	if cols == 0 {
		return
	}
	widths := make([]int, cols)
	for i := range widths {
		widths[i] = 1
	}
	for _, r := range rows {
		for i, cl := range r {
			widths[i] = max(widths[i], cl.width)
		}
	}
	bar := key{base: baseMuted}
	for ri, r := range rows {
		var line pieces
		for i := 0; i < cols; i++ {
			if i > 0 {
				line = append(line, piece{" │ ", bar})
			}
			var cl cell
			if i < len(r) {
				cl = r[i]
			}
			gap := widths[i] - cl.width
			left := 0
			switch cl.align {
			case east.AlignRight:
				left = gap
			case east.AlignCenter:
				left = gap / 2
			}
			line = append(line, piece{strings.Repeat(" ", left), key{}})
			line = append(line, cl.ps...)
			line = append(line, piece{strings.Repeat(" ", gap-left), key{}})
		}
		d.emit(c, line)
		if ri+1 == header {
			var rule pieces
			for i := 0; i < cols; i++ {
				if i > 0 {
					rule = append(rule, piece{"─┼─", bar})
				}
				rule = append(rule, piece{strings.Repeat("─", widths[i]), bar})
			}
			d.emit(c, rule)
		}
	}
}

func blankSegment(s text.Segment, src []byte) bool {
	return len(bytes.TrimSpace(s.Value(src))) == 0
}
