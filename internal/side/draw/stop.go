package draw

import (
	"regexp"
	"sync/atomic"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// stopper stops goldmark, which has no way to be stopped, by panicking with
// itself from inside it once now is set. What goldmark calls while it works is
// wrapped to check: the reader of blocks, each inline parser with the reader
// it's given, and what pairs up emphasis. Parse recovers the panic.
type stopper struct{ now atomic.Bool }

func (s *stopper) check() {
	if s.now.Load() {
		panic(s)
	}
}

// parser is goldmark's for markdown with tables, task boxes and strikethrough.
func (s *stopper) parser() parser.Parser {
	inline := append(parser.DefaultInlineParsers(),
		util.Prioritized(extension.NewTaskCheckBoxParser(), 0),
		util.Prioritized(extension.NewStrikethroughParser(), 500))
	for i, p := range inline {
		w := stopInline{p.Value.(parser.InlineParser), s}
		if c, ok := p.Value.(parser.CloseBlocker); ok {
			inline[i].Value = stopCloser{w, c}
		} else {
			inline[i].Value = w
		}
	}
	return parser.NewParser(
		parser.WithBlockParsers(parser.DefaultBlockParsers()...),
		parser.WithInlineParsers(inline...),
		parser.WithParagraphTransformers(append(parser.DefaultParagraphTransformers(), util.Prioritized(tables{}, 200))...),
		parser.WithASTTransformers(util.Prioritized(extension.NewTableASTTransformer(), 0)),
	)
}

// stopInline is an inline parser that checks at every place it's tried.
type stopInline struct {
	parser.InlineParser
	stop *stopper
}

func (p stopInline) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	p.stop.check()
	n := p.InlineParser.Parse(parent, p.stop.reader(block), pc)
	if d, ok := n.(*parser.Delimiter); ok {
		d.Processor = stopPairs{d.Processor, p.stop}
	}
	return n
}

// stopCloser is one that is also told when a block ends.
type stopCloser struct {
	stopInline
	parser.CloseBlocker
}

// stopPairs checks at each two delimiters, such as *, that may be a pair.
type stopPairs struct {
	parser.DelimiterProcessor
	stop *stopper
}

func (p stopPairs) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	p.stop.check()
	return p.DelimiterProcessor.CanOpenCloser(opener, closer)
}

// reader is r, checking at each read that goldmark's loops go by.
func (s *stopper) reader(r text.Reader) text.Reader { return stopReader{r, s} }

type stopReader struct {
	text.Reader
	stop *stopper
}

func (r stopReader) PeekLine() ([]byte, text.Segment) {
	r.stop.check()
	return r.Reader.PeekLine()
}

func (r stopReader) Advance(n int) {
	r.stop.check()
	r.Reader.Advance(n)
}

func (r stopReader) ReadRune() (rune, int, error) {
	r.stop.check()
	return r.Reader.ReadRune()
}

func (r stopReader) Match(reg *regexp.Regexp) bool {
	r.stop.check()
	return r.Reader.Match(reg)
}
