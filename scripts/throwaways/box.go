package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

// box is the stand-in's prompt box, drawn as Claude Code draws its own: InOut reads
// what's typed between its two rules before it types or presses Enter there.
type box struct {
	out   io.Writer
	raw   bool // the terminal is raw, so a new line needs its return
	width int

	text    string
	held    []byte // what was typed so far of a key or a paste that isn't whole
	pasting bool
	rows    int // the rows of text drawn, 0 for no box on the screen
}

// boxRows is the most rows of text shown: the rest is past the upper rule's arrow.
const boxRows = 10

const (
	pasteOn    = "\x1b[?2004h"
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// take is b typed: the prompts sent with Enter, and whether ctrl+d ended it.
func (b *box) take(typed []byte) (sent []string, end bool) {
	in := append(b.held, typed...)
	b.held = nil
	for len(in) > 0 {
		if b.pasting {
			i := bytes.Index(in, []byte(pasteEnd))
			if i < 0 {
				b.held = in
				return sent, false
			}
			b.text += strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(in[:i]))
			b.pasting, in = false, in[i+len(pasteEnd):]
			continue
		}
		switch c := in[0]; {
		case bytes.HasPrefix(in, []byte(pasteStart)):
			b.pasting, in = true, in[len(pasteStart):]
		case bytes.HasPrefix(in, []byte("\x1b\r")): // shift+enter
			b.text, in = b.text+"\n", in[2:]
		case bytes.HasPrefix(in, []byte("\x1b[")):
			i := bytes.IndexFunc(in[2:], func(r rune) bool { return r >= 0x40 && r <= 0x7e })
			if i < 0 {
				b.held = in
				return sent, false
			}
			in = in[2+i+1:]
		case c == 0x1b && len(in) == 1 && len(typed) > 1: // the rest of a key or a paste is to come
			b.held = in
			return sent, false
		case bytes.HasPrefix(in, []byte("\x1b\x1b")):
			in = in[1:]
		case c == 0x1b: // esc, or alt and a key
			in = in[min(2, len(in)):]
		case c == '\r' || c == '\n':
			if strings.TrimSpace(b.text) != "" {
				sent = append(sent, b.text)
			}
			b.text, in = "", in[1:]
		case c == 0x7f || c == 0x08:
			_, n := utf8.DecodeLastRuneInString(b.text)
			b.text, in = b.text[:len(b.text)-n], in[1:]
		case c == 0x03 || c == 0x15: // ctrl+c and ctrl+u empty it
			b.text, in = "", in[1:]
		case c == 0x04 && b.text == "":
			return sent, true
		case c < 0x20:
			in = in[1:]
		case !utf8.FullRune(in):
			b.held = in
			return sent, false
		default:
			r, n := utf8.DecodeRune(in)
			b.text, in = b.text+string(r), in[n:]
		}
	}
	return sent, false
}

// shown is text with nothing in it that moves the cursor but its line ends.
func shown(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}

func (b *box) write(s string) {
	if b.raw {
		s = strings.ReplaceAll(s, "\n", "\r\n")
	}
	io.WriteString(b.out, s)
}

// clear takes the box off the screen, leaving the cursor where it began.
func (b *box) clear() {
	if b.rows > 0 {
		b.write(fmt.Sprintf("\r\x1b[%dA\x1b[J", b.rows))
		b.rows = 0
	}
}

func (b *box) print(text string) {
	b.clear()
	b.write(shown(text) + "\n")
}

func (b *box) draw() {
	b.clear()
	if w, _, err := term.GetSize(os.Stdout.Fd()); err == nil && w > 0 {
		b.width = w
	}
	width := max(b.width, 12)
	rows := strings.Split(ansi.Hardwrap(shown(b.text), width-2, true), "\n")
	rule := strings.Repeat("─", width)
	top, mark := rule, "❯ "
	if len(rows) > boxRows {
		rows = rows[len(rows)-boxRows:]
		top, mark = "─── ↑ "+strings.Repeat("─", width-6), "  "
	}
	b.rows = len(rows)
	last := rows[len(rows)-1]
	b.write(pasteOn + top + "\n" + mark + strings.Join(rows, "\n  ") + "\n" + rule +
		fmt.Sprintf("\x1b[1A\r\x1b[%dC", 2+ansi.StringWidth(last)))
}
