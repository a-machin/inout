package app

import (
	"strings"
	"unicode"
)

// InputResult is what a key did to an Input.
type InputResult int

const (
	Editing InputResult = iota
	Accepted
	Cancelled
)

// Input is a one-line text field: the rename field and the palette's query. With vim
// on it has insert and normal modes and starts in insert; with vim off it is
// plain editing.
type Input struct {
	text   []rune
	pos    int
	vim    bool
	normal bool
	op     string // a pending d or c in normal mode
	undo   *inputState
}

type inputState struct {
	text []rune
	pos  int
}

// NewInput starts an input holding text, with the cursor at its end.
func NewInput(text string, vim bool) *Input {
	r := []rune(text)
	return &Input{text: r, pos: len(r), vim: vim}
}

func (in *Input) Value() string { return string(in.text) }
func (in *Input) Cursor() int   { return in.pos }
func (in *Input) Normal() bool  { return in.normal }

// Pending reports whether a d or c in normal mode is waiting for its motion.
func (in *Input) Pending() bool { return in.op != "" }

// escStays reports whether esc would leave the field open: it ends vim's
// insert mode, or drops a d or c waiting for its motion.
func (in *Input) escStays() bool { return in.vim && (!in.normal || in.Pending()) }

// Insert puts s at the cursor (a paste). Newlines become spaces: it is one line.
func (in *Input) Insert(s string) {
	s = strings.TrimRight(s, "\r\n")
	s = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ").Replace(s)
	if s == "" {
		return
	}
	in.save()
	in.insert(s)
}

// Feed takes one key: key as Bubble Tea names it ("a", "esc", "ctrl+w") and
// text as what it types, if anything.
func (in *Input) Feed(key, text string) InputResult {
	if key == "enter" {
		return Accepted
	}
	if in.normal {
		return in.feedNormal(key)
	}
	switch key {
	case "esc":
		if !in.vim {
			return Cancelled
		}
		in.normal = true
		in.pos--
		in.clampNormal()
	case "left":
		in.pos = max(in.pos-1, 0)
	case "right":
		in.pos = min(in.pos+1, len(in.text))
	// Cmd comes as super from a kitty terminal and as meta from others, and
	// Option and an arrow as alt and the arrow or as Esc b and Esc f.
	case "home", "ctrl+a", "super+left", "meta+left":
		in.pos = 0
	case "end", "ctrl+e", "super+right", "meta+right":
		in.pos = len(in.text)
	case "alt+left", "alt+b":
		in.pos = in.spacedBack(in.pos)
	case "alt+right", "alt+f":
		in.pos = in.spacedEnd(in.pos)
	case "backspace":
		if in.pos > 0 {
			in.save()
			in.delete(in.pos-1, in.pos)
		}
	case "delete":
		if in.pos < len(in.text) {
			in.save()
			in.delete(in.pos, in.pos+1)
		}
	case "ctrl+u", "super+backspace", "meta+backspace":
		in.save()
		in.delete(0, in.pos)
	case "alt+backspace":
		in.save()
		in.delete(in.spacedBack(in.pos), in.pos)
	case "ctrl+w":
		in.save()
		in.delete(in.wordBack(in.pos), in.pos)
	default:
		if text != "" {
			in.Insert(text)
		}
	}
	return Editing
}

func (in *Input) feedNormal(key string) InputResult {
	if in.op != "" {
		op := in.op
		in.op = ""
		switch {
		case key == op: // dd, cc: clear the line
			in.save()
			in.text, in.pos = nil, 0
			in.normal = op == "d"
		case key == "w" && op == "d":
			in.save()
			in.delete(in.pos, in.wordNext(in.pos))
			in.clampNormal()
		case key == "w" && op == "c": // as in vim, cw changes to the end of the word
			in.save()
			in.delete(in.pos, min(in.wordEnd(in.pos)+1, len(in.text)))
			in.normal = false
		}
		return Editing
	}
	switch key {
	case "esc":
		return Cancelled
	case "i":
		in.normal = false
	case "a":
		in.normal = false
		in.pos = min(in.pos+1, len(in.text))
	case "I":
		in.normal, in.pos = false, 0
	case "A":
		in.normal, in.pos = false, len(in.text)
	case "h", "left":
		in.pos = max(in.pos-1, 0)
	case "l", "right":
		in.pos++
		in.clampNormal()
	case "0", "home":
		in.pos = 0
	case "$", "end":
		in.pos = len(in.text)
		in.clampNormal()
	case "w":
		in.pos = in.wordNext(in.pos)
		in.clampNormal()
	case "b":
		in.pos = in.wordBack(in.pos)
	case "e":
		in.pos = in.wordEnd(in.pos)
	case "x":
		if in.pos < len(in.text) {
			in.save()
			in.delete(in.pos, in.pos+1)
			in.clampNormal()
		}
	case "d", "c":
		in.op = key
	case "u":
		if in.undo != nil {
			in.text, in.pos, in.undo = in.undo.text, in.undo.pos, nil
			in.clampNormal()
		}
	}
	return Editing
}

// save keeps the text before a change, for u.
func (in *Input) save() {
	in.undo = &inputState{text: append([]rune(nil), in.text...), pos: in.pos}
}

func (in *Input) insert(s string) {
	r := []rune(s)
	in.text = append(in.text[:in.pos], append(r, in.text[in.pos:]...)...)
	in.pos += len(r)
}

func (in *Input) delete(from, to int) {
	in.text = append(in.text[:from], in.text[to:]...)
	in.pos = from
}

// clampNormal keeps the cursor on a character, as normal mode does.
func (in *Input) clampNormal() {
	in.pos = max(min(in.pos, len(in.text)-1), 0)
}

// class sorts characters for word moves: spaces, word characters, and
// punctuation, each run of one class being a word.
func class(r rune) int {
	switch {
	case unicode.IsSpace(r):
		return 0
	case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
		return 1
	}
	return 2
}

// wordNext is where the next word starts after pos (or the end).
func (in *Input) wordNext(pos int) int {
	n := len(in.text)
	if pos >= n {
		return n
	}
	c := class(in.text[pos])
	for pos < n && c != 0 && class(in.text[pos]) == c {
		pos++
	}
	for pos < n && class(in.text[pos]) == 0 {
		pos++
	}
	return pos
}

// wordBack is where the word before pos starts.
func (in *Input) wordBack(pos int) int {
	for pos > 0 && class(in.text[pos-1]) == 0 {
		pos--
	}
	if pos == 0 {
		return 0
	}
	c := class(in.text[pos-1])
	for pos > 0 && class(in.text[pos-1]) == c {
		pos--
	}
	return pos
}

// spacedBack is where the word before pos starts, a word being anything
// between spaces: the Option keys' words, as in the shared text box.
func (in *Input) spacedBack(pos int) int {
	for pos > 0 && unicode.IsSpace(in.text[pos-1]) {
		pos--
	}
	for pos > 0 && !unicode.IsSpace(in.text[pos-1]) {
		pos--
	}
	return pos
}

// spacedEnd is just after the word at or after pos, by spacedBack's words.
func (in *Input) spacedEnd(pos int) int {
	for pos < len(in.text) && unicode.IsSpace(in.text[pos]) {
		pos++
	}
	for pos < len(in.text) && !unicode.IsSpace(in.text[pos]) {
		pos++
	}
	return pos
}

// wordEnd is the last character of the word at or after pos+1.
func (in *Input) wordEnd(pos int) int {
	n := len(in.text)
	if n == 0 {
		return 0
	}
	pos++
	for pos < n && class(in.text[pos]) == 0 {
		pos++
	}
	if pos >= n {
		return n - 1
	}
	c := class(in.text[pos])
	for pos+1 < n && class(in.text[pos+1]) == c {
		pos++
	}
	return pos
}
