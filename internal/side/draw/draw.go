// Package draw turns a side view into styled lines. Parse reads the markdown,
// with goldmark, and does all that doesn't depend on a width. Lay gives the
// lines for one, as often as the window changes. Prose wraps to the width.
// Code, tables and text don't, because wrapping breaks a diagram, so their
// lines can be wider than the width and the window cuts them.
package draw

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/side"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Styles are the four a view is drawn in. Bold, italic and strikethrough
// are added to them where the text asks for it.
type Styles struct{ Text, Muted, Heading, Code lipgloss.Style }

// maxDepth is how many levels of quote and list indent a line. Deeper ones
// are drawn at the same indent.
const maxDepth = 8

const (
	// maxTables is the most that a view's tables come to, in bytes before
	// styling. One row can be all of the text and set the width of the rest,
	// so a table that would go over shows as its source.
	maxTables = 4 << 20
	// maxRefs is the most of reference links' addresses that show, in bytes.
	maxRefs = side.MaxText
)

// Doc is a view read and styled, ready to be laid out at any width. Nothing
// changes it once it's made.
type Doc struct {
	items []item
	size  int // of the text it's from, in bytes
	plain bool
	codes codes
}

// Formatted reports whether it's from Parse, not Plain.
func (d *Doc) Formatted() bool { return !d.plain }

// item is one line that is the same at every width, or, with flow, rule or
// raw set, what the width decides the lines of.
type item struct {
	line string
	wide int // line's width in cells
	at   int // where in the text it's from, -1 when nothing says
	flow *flow
	rule *ctx
	raw  bool // line is text with no style yet, and wraps with its spaces kept
}

// Parse is v ready to be laid out. Markdown can take far longer than its
// length suggests, so it stops soon after ctx is done, with ctx's error. Any
// other error is goldmark or this package having panicked on the text.
func Parse(ctx context.Context, v side.View, s Styles) (doc *Doc, err error) {
	stop := &stopper{}
	defer context.AfterFunc(ctx, func() { stop.now.Store(true) })()
	defer func() {
		switch p := recover(); p {
		case nil:
		case stop:
			doc, err = nil, ctx.Err()
		default:
			doc, err = nil, fmt.Errorf("it panicked: %v\n%s", p, debug.Stack())
		}
	}()
	d := &drawer{codes: newCodes(s)}
	if v.Format == side.Text {
		d.text(v.Text)
	} else {
		d.markdown([]byte(v.Text), stop)
	}
	return &Doc{items: d.items, size: len(v.Text), codes: d.codes}, nil
}

// Plain is v's text as it is, wrapped: what shows while Parse is at work, and
// instead of what it gives when it takes too long. note, when there is one,
// is a muted line before it. It's quick whatever the text is.
func Plain(v side.View, s Styles, note string) *Doc {
	d := &drawer{codes: newCodes(s)}
	if note != "" {
		d.at = 0
		d.prose(pieces{{note, key{base: baseMuted}}}, ctx{})
	}
	for off, rest := 0, v.Text; len(rest) > 0; {
		line, after, _ := strings.Cut(rest, "\n")
		d.items = append(d.items, item{line: line, wide: width(line), at: off, raw: true})
		off += len(rest) - len(after)
		rest = after
	}
	return &Doc{items: d.items, size: len(v.Text), plain: true, codes: d.codes}
}

// Layout is a Doc's lines at one width.
type Layout struct {
	// Lines each stand alone: a line's styles are closed at its end. There's
	// no blank line at the end, and an empty view has no lines.
	Lines []string
	Wide  int // the widest of Lines, in cells

	places []place
	size   int
}

// place is a line and where in the text it's from.
type place struct{ line, at int }

// Lay is d's lines for a view w cells wide. Lines from code, tables and text
// can be wider than w; the caller cuts them.
func (d *Doc) Lay(w int) *Layout {
	l := &layer{w: max(w, 1), codes: &d.codes, out: &Layout{size: d.size}}
	for i := range d.items {
		it := &d.items[i]
		if n := len(l.out.places); it.at >= 0 && (n == 0 || it.at > l.out.places[n-1].at) {
			l.out.places = append(l.out.places, place{len(l.out.Lines), it.at})
		}
		switch {
		case it.flow != nil:
			l.wrap(it.flow)
		case it.rule != nil:
			n := max(1, min(l.w-it.rule.width, 40))
			l.add(l.codes.render(it.rule.prefix, pieces{{strings.Repeat("─", n), key{base: baseMuted}}}), it.rule.width+n)
		case it.raw:
			l.raw(it)
		default:
			l.add(it.line, it.wide)
		}
	}
	o := l.out
	for len(o.Lines) > 0 && strings.TrimSpace(ansi.Strip(o.Lines[len(o.Lines)-1])) == "" {
		o.Lines = o.Lines[:len(o.Lines)-1]
	}
	return o
}

// Place is where in the text line n is from, in bytes. Between the lines that
// say, it's as far along as the line is. Line finds the same line by it, as one
// rounds up and the other down, unless there are more lines than bytes.
func (l *Layout) Place(n int) int {
	i, _ := slices.BinarySearchFunc(l.places, n+1, func(p place, n int) int { return cmp.Compare(p.line, n) })
	from, to := l.around(i)
	return between(n, from.line, to.line, from.at, to.at, max(to.line-from.line-1, 0))
}

// Line is the line of the text's byte at, the other way round from Place.
func (l *Layout) Line(at int) int {
	i, _ := slices.BinarySearchFunc(l.places, at+1, func(p place, at int) int { return cmp.Compare(p.at, at) })
	from, to := l.around(i)
	return between(at, from.at, to.at, from.line, to.line, 0)
}

// around is the place before index i and the one at it, or the text's ends.
func (l *Layout) around(i int) (from, to place) {
	to = place{len(l.Lines), l.size}
	if i > 0 {
		from = l.places[i-1]
	}
	if i < len(l.places) {
		to = l.places[i]
	}
	return from, to
}

// between is the number as far from a to b as n is from n0 to n1. round is
// added before dividing: 0 rounds down, and n1-n0-1 up.
func between(n, n0, n1, a, b, round int) int {
	if n1 <= n0 {
		return a
	}
	return a + ((min(max(n, n0), n1)-n0)*(b-a)+round)/(n1-n0)
}

// width is how many cells s takes. Most text is ASCII, where it's the length.
func width(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' || s[i] > '~' {
			return ansi.StringWidth(s)
		}
	}
	return len(s)
}

// Near is the part of a Layout's line that can show from column across, w
// cells wide, and across in that part: a little more than shows at each side,
// so what cuts it sees there's more. It saves reading all of a long line, as
// the window draws every row again when A scrolls.
func Near(line string, across, w int) (string, int) {
	const spare = 4 // the widest character, and over
	style := ""     // what the text at i is styled with
	from, dropped := 0, 0
	before := "" // the style at from
	for i, at := 0, 0; i < len(line); {
		if line[i] == '\x1b' {
			end := i + strings.IndexByte(line[i:], 'm') + 1
			if end <= i {
				break // not one of ours
			}
			style = line[i:end]
			i = end
			continue
		}
		if at >= across+w+spare {
			return before + line[from:i] + "\x1b[m", across - dropped
		}
		if at <= across-spare {
			from, dropped, before = i, at, style
		}
		c, cw := firstChar(line[i:])
		i += len(c)
		at += cw
	}
	return before + line[from:], across - dropped
}

// firstChar is the first character of s as A sees it, and its width.
func firstChar(s string) (string, int) {
	if s[0] < utf8.RuneSelf && (len(s) == 1 || s[1] < utf8.RuneSelf) {
		return s[:1], 1
	}
	return ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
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
		n += width(x.text)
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

// drawer is one call of Parse or Plain.
type drawer struct {
	src   []byte
	items []item
	at    int // where the block being drawn starts in src, -1 when nothing says
	// lead replaces the prefix on the next line: a list item's marker.
	lead  pieces
	leadW int
	codes codes
	// tables is how much table has been drawn and refs how much of the
	// addresses in reference links, both in bytes (maxTables, maxRefs).
	tables, refs int
}

// codes holds, for each key, the escape sequences its style writes before and
// after text.
type codes [32]struct{ pre, after string }

// newCodes finds them by drawing a sample.
func newCodes(s Styles) (c codes) {
	for b, st := range []lipgloss.Style{baseText: s.Text, baseMuted: s.Muted, baseHeading: s.Heading, baseCode: s.Code} {
		for i := range 8 {
			k := key{base(b), i&1 != 0, i&2 != 0, i&4 != 0}
			out := st.Bold(k.bold).Italic(k.italic).Strikethrough(k.strike).Render("x")
			if i := strings.Index(out, "x"); i >= 0 {
				c[k.index()].pre, c[k.index()].after = out[:i], out[i+1:]
			}
		}
	}
	return c
}

// write adds the text in k's style to b. The style is closed after it, so
// a line never leaks one.
func (c *codes) write(b *strings.Builder, k key, s string) {
	if s == "" {
		return
	}
	b.WriteString(c[k.index()].pre)
	b.WriteString(s)
	b.WriteString(c[k.index()].after)
}

// render is the pieces as one line, neighbours in the same style sharing
// one set of escapes.
func (c *codes) render(ps ...pieces) string {
	var b strings.Builder
	var run strings.Builder
	var cur key
	have := false
	flush := func() {
		if have {
			c.write(&b, cur, run.String())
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

// takeLead is what the next line starts with, and its width: the lead, once,
// else the context's prefix.
func (d *drawer) takeLead(c ctx) (pieces, int) {
	if d.lead != nil {
		p, w := d.lead, d.leadW
		d.lead, d.leadW = nil, 0
		return p, w
	}
	return c.prefix, c.width
}

// fixed adds a line that's the same at every width.
func (d *drawer) fixed(at, wide int, ps ...pieces) {
	d.items = append(d.items, item{line: d.codes.render(ps...), wide: wide, at: at})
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
	d.fixed(-1, p.width(), p)
}

// ---- text

func (d *drawer) text(s string) {
	for off, rest := 0, s; len(rest) > 0; {
		line, after, _ := strings.Cut(rest, "\n")
		if strings.TrimSpace(line) == "" {
			line = ""
		}
		d.fixed(off, width(line), pieces{{line, key{}}})
		off += len(rest) - len(after)
		rest = after
	}
}

// ---- markdown

func (d *drawer) markdown(src []byte, stop *stopper) {
	d.src = src
	doc := stop.parser().Parse(stop.reader(text.NewReader(src)))
	stop.check()
	d.children(doc, ctx{}, true)
}

// children draws the blocks inside parent, with a blank line between them
// when blanks is true (a tight list item has none). A
// block that draws nothing doesn't leave its blank line behind.
func (d *drawer) children(parent ast.Node, c ctx, blanks bool) {
	drawn := false
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		before := len(d.items)
		if drawn && blanks {
			d.blank(c)
		}
		mark := len(d.items)
		d.block(n, c)
		if len(d.items) == mark {
			d.items = d.items[:before]
			continue
		}
		drawn = true
	}
}

// block draws one block.
func (d *drawer) block(n ast.Node, c ctx) {
	d.at = n.Pos()
	switch n := n.(type) {
	case *ast.Heading:
		c.base = baseHeading
		d.prose(d.inlines(n, key{base: baseHeading, bold: true}), c)
	case *ast.Paragraph, *ast.TextBlock:
		d.prose(d.inlines(n, key{base: c.base}), c)
	case *ast.ThematicBreak:
		rule := c
		rule.prefix, rule.width = d.takeLead(c)
		d.items = append(d.items, item{rule: &rule, at: d.at})
	case *ast.FencedCodeBlock, *ast.CodeBlock:
		d.codeLines(n, c)
	case *ast.HTMLBlock:
		d.codeLines(n, c)
		if n.HasClosure() {
			d.at = n.ClosureLine.Start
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
	prefix, w := d.takeLead(c)
	d.fixed(d.at, w+ps.width(), prefix, ps)
}

func (d *drawer) codeLines(n ast.Node, c ctx) {
	d.source(n.Lines(), c)
}

// source is lines of the text as they are, less the blank ones at the end.
func (d *drawer) source(ls *text.Segments, c ctx) {
	last := ls.Len()
	for last > 0 && blankSegment(ls.At(last-1), d.src) {
		last--
	}
	for i := 0; i < last; i++ {
		seg := ls.At(i)
		d.at = seg.Start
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
		before := len(d.items)
		if drawn && loose {
			d.blank(c)
		}
		mark := len(d.items)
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
			d.leadW = firstW + width(marker)
			inner.prefix = append(append(pieces(nil), c.prefix...), piece{strings.Repeat(" ", width(marker)), key{}})
			inner.width += width(marker)
		}
		d.children(it, inner, loose)
		if d.lead != nil && c.depth < maxDepth && len(d.items) == mark {
			// An empty item still shows its marker.
			d.fixed(it.Pos(), d.leadW, d.lead)
		}
		if len(d.items) > mark || c.depth < maxDepth {
			d.lead, d.leadW = nil, 0
		}
		if len(d.items) == mark {
			d.items = d.items[:before]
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
		return d.clean(unseen.Said(string(b))) // the rest was looked at whole
	}
	return d.clean(string(b))
}

// flow is prose: words to put in lines when there's a width.
type flow struct {
	first, rest   pieces // what the first line starts with, and every other
	firstW, restW int
	pieces        pieces // of every word, one after another
	words         []word
}

// word is a flow's pieces from one index to another, with no space in them.
type word struct {
	from, to int
	w        int
	space    key  // the style of the space before it
	brk      bool // the line ends after it
}

// prose adds ps as a flow in c, when there's anything in it to see.
func (d *drawer) prose(ps pieces, c ctx) {
	f := &flow{}
	seen := false
	var cur word
	end := func(brk bool) {
		cur.to, cur.brk = len(f.pieces), brk
		if brk || cur.to > cur.from {
			f.words = append(f.words, cur)
			seen = seen || cur.w > 0
		}
		cur = word{from: len(f.pieces)}
	}
	for _, p := range ps {
		if p.text == "\n" {
			end(true)
			continue
		}
		for s := p.text; s != ""; {
			seg, rest, space := strings.Cut(s, " ")
			if seg != "" {
				f.pieces = append(f.pieces, piece{seg, p.k})
				cur.w += width(seg)
			}
			if space {
				end(false)
				cur.space = p.k
			}
			s = rest
		}
	}
	end(false)
	if !seen {
		return
	}
	f.rest, f.restW = c.prefix, c.width
	f.first, f.firstW = d.takeLead(c)
	d.items = append(d.items, item{flow: f, at: d.at})
}

// inlines is the pieces of n's inline content, in style k.
func (d *drawer) inlines(n ast.Node, k key) pieces {
	var ps pieces
	d.inline(n, k, &ps)
	return ps
}

// address is where a link or image goes. One given once and used by many
// links (a reference) could make the text far longer than what was sent, so
// past maxRefs those are left out.
func (d *drawer) address(dest []byte, ref *ast.ReferenceLink) string {
	if ref != nil {
		if d.refs+len(dest) > maxRefs {
			return ""
		}
		d.refs += len(dest)
	}
	return d.decode(dest)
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
			dest := d.address(ch.Destination, ch.Reference)
			if dest != "" && dest != d.plain(ch) {
				*out = append(*out, piece{" ", k}, piece{"(" + dest + ")", key{base: baseMuted}})
			}
		case *ast.AutoLink:
			*out = append(*out, piece{d.clean(string(ch.Label(d.src))), k})
		case *ast.Image:
			*out = append(*out, piece{"![" + d.plain(ch) + "](" + d.address(ch.Destination, ch.Reference) + ")", k})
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
		w := width(x.text)
		if w > n {
			x.text = ansi.Truncate(x.text, n, "")
			w = width(x.text)
		}
		n -= w
		out = append(out, x)
	}
	return out
}

// layer is one call of Lay.
type layer struct {
	w     int
	codes *codes
	out   *Layout
}

func (l *layer) add(line string, wide int) {
	l.out.Lines = append(l.out.Lines, line)
	l.out.Wide = max(l.out.Wide, wide)
}

// raw wraps a line of text at its spaces, the rest of which stay as they are.
func (l *layer) raw(it *item) {
	s := it.line
	add := func(s string, w int) {
		var b strings.Builder
		l.codes.write(&b, key{}, s)
		l.add(b.String(), w)
	}
	if it.wide <= l.w {
		add(s, it.wide)
		return
	}
	start, w := 0, 0       // of the line being filled
	space, spaceW := -1, 0 // the last space in it after a word
	word := false
	for off := 0; off < len(s); {
		c, cw := firstChar(s[off:])
		if w+cw > l.w {
			switch {
			case c == " ":
				add(s[start:off], w)
				off++
				start = off
			case space >= 0:
				add(s[start:space], spaceW)
				start = space + 1
				off = start
			case off > start:
				add(s[start:off], w)
				start = off
			default: // a wide character in a one cell line
				add("…", 1)
				off += len(c)
				start = off
			}
			w, space, word = 0, -1, false
			continue
		}
		if c != " " {
			word = true
		} else if word {
			space, spaceW = off, w
		}
		w += cw
		off += len(c)
	}
	if start < len(s) {
		add(s[start:], w)
	}
}

// wrapper lays a flow's words out in lines no wider than the view.
type wrapper struct {
	l             *layer
	first, rest   pieces // as the flow's, cut to leave a cell for text
	firstW, restW int
	cur           pieces
	curW          int
	lineNo        int
}

// start is what the line being filled starts with, and its width.
func (w *wrapper) start() (pieces, int) {
	if w.lineNo == 0 {
		return w.first, w.firstW
	}
	return w.rest, w.restW
}

// avail is how much room the line being filled has for text.
func (w *wrapper) avail() int {
	_, n := w.start()
	return max(1, w.l.w-n)
}

func (w *wrapper) endLine() {
	prefix, n := w.start()
	w.l.add(w.l.codes.render(prefix, w.cur), n+w.curW)
	w.cur, w.curW = w.cur[:0], 0
	w.lineNo++
}

// place puts a word on the line, or on the next when it doesn't fit.
func (w *wrapper) place(ps pieces, n int, space key) {
	if w.curW > 0 {
		if w.curW+1+n <= w.avail() {
			w.cur = append(append(w.cur, piece{" ", space}), ps...)
			w.curW += 1 + n
			return
		}
		w.endLine()
	}
	if n <= w.avail() {
		w.cur = append(w.cur, ps...)
		w.curW += n
		return
	}
	w.split(ps)
}

// split places a word that is wider than a line, a character at a time.
func (w *wrapper) split(ps pieces) {
	for _, p := range ps {
		s, start := p.text, 0
		for off := 0; off < len(s); {
			c, cw := firstChar(s[off:])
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
		if start < len(s) {
			w.cur = append(w.cur, piece{s[start:], p.k})
		}
	}
}

// wrap lays f out as lines, breaking at spaces.
func (l *layer) wrap(f *flow) {
	w := &wrapper{l: l, first: f.first, firstW: f.firstW, rest: f.rest, restW: f.restW}
	// A prefix that leaves no room for text is cut so one cell fits.
	if w.firstW > l.w-1 {
		w.first, w.firstW = clip(w.first, l.w-1), l.w-1
	}
	if w.restW > l.w-1 {
		w.rest, w.restW = clip(w.rest, l.w-1), l.w-1
	}
	for _, x := range f.words {
		if x.to > x.from {
			w.place(f.pieces[x.from:x.to], x.w, x.space)
		}
		if x.brk && len(w.cur) > 0 {
			w.endLine()
		}
	}
	if w.curW > 0 {
		w.endLine()
	}
}

// ---- tables

func (d *drawer) table(n *east.Table, c ctx) {
	type cell struct {
		ps    pieces
		width int
		align east.Alignment
		at    int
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
			cl := cell{at: r.Pos()}
			if tc, ok := ce.(*east.TableCell); ok {
				cl.align = tc.Alignment
			}
			cl.ps = d.inlines(ce, k)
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
	// What it comes to, from the widths alone. The last column only has spaces
	// before its text.
	row := 3 * (cols - 1)
	for _, w := range widths[:cols-1] {
		row += w
	}
	if a := rows[0][len(rows[0])-1].align; a == east.AlignRight || a == east.AlignCenter {
		row += widths[cols-1]
	}
	size := (len(rows) + 1) * row
	if src, ok := n.AttributeString(sourceAttr); ok && d.tables+size > maxTables {
		d.source(src.(*text.Segments), c)
		return
	}
	d.tables += size
	bar := key{base: baseMuted}
	for ri, r := range rows {
		d.at = r[0].at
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
			if i < cols-1 {
				line = append(line, piece{strings.Repeat(" ", gap-left), key{}})
			}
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

// sourceAttr is the attribute of a table that has its lines in the text.
const sourceAttr = "source"

// cellsLeft is how many more cells the view's tables can have.
var cellsLeft = parser.NewContextKey()

// tables makes tables of paragraphs as goldmark does, and notes their source.
// goldmark gives every row as many cells as the header, so a few bytes a row
// can be a great many: once a view's tables have more cells than it has bytes,
// and some, the rest of them are code instead.
type tables struct{}

func (tables) Transform(n *ast.Paragraph, r text.Reader, pc parser.Context) {
	left, ok := pc.Get(cellsLeft).(int)
	if !ok {
		left = 4096 + len(r.Source())
	}
	lines := slices.Clone(n.Lines().Sliced(0, n.Lines().Len()))
	for i, l := range lines {
		if cols := delimiters(l.Value(r.Source())); i > 0 && cols*(len(lines)-i) > left {
			asCode(n, i-1, lines[i-1:])
			return
		}
	}
	parent, before := n.Parent(), n.PreviousSibling()
	extension.NewTableParagraphTransformer().Transform(n, r, pc)
	made := n.NextSibling()
	if n.Parent() == nil { // the table was all of it
		if made = parent.FirstChild(); before != nil {
			made = before.NextSibling()
		}
	}
	if t, ok := made.(*east.Table); ok {
		src := text.NewSegments()
		src.AppendAll(lines[len(lines)-t.ChildCount()-1:]) // its rows, and the line under the header
		t.SetAttributeString(sourceAttr, src)
		pc.Set(cellsLeft, left-t.ChildCount()*len(t.Alignments))
	}
}

// delimiters is how many columns a table has by the line under its header, 0
// when line isn't one.
func delimiters(line []byte) int {
	line = bytes.TrimSpace(line)
	if bytes.IndexByte(line, '-') < 0 || len(bytes.Trim(line, "|-: ")) > 0 {
		return 0
	}
	line = bytes.TrimSuffix(bytes.TrimPrefix(line, []byte("|")), []byte("|"))
	return 1 + bytes.Count(line, []byte("|"))
}

// asCode puts a code block of src, n's lines from the given one on, after what
// is left of n.
func asCode(n *ast.Paragraph, from int, src []text.Segment) {
	code := ast.NewCodeBlock()
	code.Lines().AppendAll(src)
	parent := n.Parent()
	parent.InsertAfter(parent, n, code)
	if from == 0 {
		parent.RemoveChild(parent, n)
		return
	}
	n.Lines().SetSliced(0, from)
	last := n.Lines().At(from - 1)
	last.Stop-- // its newline
	n.Lines().Set(from-1, last)
}

func blankSegment(s text.Segment, src []byte) bool {
	return len(bytes.TrimSpace(s.Value(src))) == 0
}
