package app

// This file marks what changed between a draft and the brief written from it,
// word by word, and wraps both to be drawn side by side.

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// markedWord is a word and the space before it. changed says the other text
// doesn't have it, and asks that it's part of a question for A.
type markedWord struct {
	space, text   string
	changed, asks bool
}

// markMax is the most word pairs compared: past it (two very long texts) the
// texts are compared by line.
const markMax = 4_000_000

// markChanges is the draft's lines and the brief's, each word marked if the
// other doesn't have it in its place.
func markChanges(draft, brief string) (was, now [][]markedWord) {
	was, now = markedLines(draft), markedLines(brief)
	a, b := wordsOf(was), wordsOf(now)
	if len(a)*len(b) > markMax {
		markByLine(was, now)
	} else {
		markWords(a, b)
	}
	asking := false
	for _, w := range b {
		if strings.HasPrefix(w.text, "(Question:") {
			asking = true
		}
		w.asks = asking
		if strings.Contains(w.text, ")") {
			asking = false
		}
	}
	return was, now
}

func markedLines(text string) [][]markedWord {
	var out [][]markedWord
	for _, l := range patchSource(text) {
		var line []markedWord
		for l != "" {
			word := strings.TrimLeft(l, " ")
			space := l[:len(l)-len(word)]
			end := strings.IndexByte(word, ' ')
			if end < 0 {
				end = len(word)
			}
			if end > 0 {
				line = append(line, markedWord{space: space, text: word[:end]})
			}
			l = word[end:]
		}
		out = append(out, line)
	}
	return out
}

func wordsOf(lines [][]markedWord) []*markedWord {
	var out []*markedWord
	for i := range lines {
		for j := range lines[i] {
			out = append(out, &lines[i][j])
		}
	}
	return out
}

// sameWord is w as it's compared: a capital to start with, or the
// punctuation after it, isn't a change worth marking.
func sameWord(w string) string {
	if t := strings.TrimRight(w, ".,;:!?"); t != "" {
		w = t
	}
	r, n := utf8.DecodeRuneInString(w)
	return string(unicode.ToLower(r)) + w[n:]
}

// markWords marks what isn't in the longest run of words a and b share, in
// order.
func markWords(a, b []*markedWord) {
	keyA, keyB := make([]string, len(a)), make([]string, len(b))
	for i, w := range a {
		keyA[i], w.changed = sameWord(w.text), true
	}
	for i, w := range b {
		keyB[i], w.changed = sameWord(w.text), true
	}
	// best[i][j] is how many words a[i:] and b[j:] share.
	wide := len(b) + 1
	best := make([]int32, (len(a)+1)*wide)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if keyA[i] == keyB[j] {
				best[i*wide+j] = best[(i+1)*wide+j+1] + 1
			} else {
				best[i*wide+j] = max(best[(i+1)*wide+j], best[i*wide+j+1])
			}
		}
	}
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case keyA[i] == keyB[j]:
			a[i].changed, b[j].changed = false, false
			i, j = i+1, j+1
		case best[(i+1)*wide+j] >= best[i*wide+j+1]:
			i++
		default:
			j++
		}
	}
}

// markByLine marks every word of the lines the other text doesn't have.
func markByLine(was, now [][]markedWord) {
	text := func(line []markedWord) string {
		var b strings.Builder
		for _, w := range line {
			b.WriteString(w.space + w.text)
		}
		return b.String()
	}
	mark := func(lines, other [][]markedWord) {
		has := map[string]bool{}
		for _, l := range other {
			has[text(l)] = true
		}
		for _, l := range lines {
			for i := range l {
				l[i].changed = !has[text(l)]
			}
		}
	}
	mark(was, now)
	mark(now, was)
}

// markStyles draws the words of one side.
type markStyles struct{ plain, changed, asks lipgloss.Style }

func (s markStyles) of(w markedWord) lipgloss.Style {
	switch {
	case w.asks:
		return s.asks
	case w.changed:
		return s.changed
	}
	return s.plain
}

// wrapMarked is lines drawn at most w cells wide. A word too long for a row
// is cut across rows, and a line's own indent is kept.
func wrapMarked(lines [][]markedWord, w int, s markStyles) []string {
	w = max(w, 2)
	var out []string
	for _, line := range lines {
		row, used := "", 0
		for i, word := range line {
			space := word.space
			if i == 0 {
				space = ansi.Truncate(space, w/2, "")
			} else if used+len(space)+ansi.StringWidth(word.text) > w && used > 0 {
				out, row, used, space = append(out, row), "", 0, ""
			}
			style := s.of(word)
			if i > 0 && s.of(line[i-1]).GetForeground() == style.GetForeground() {
				row += style.Render(space)
			} else {
				row += space
			}
			used += len(space)
			parts := strings.Split(ansi.Hardwrap(word.text, max(w-used, 1), true), "\n")
			if len(parts) > 1 {
				rest := strings.Split(ansi.Hardwrap(strings.Join(parts[1:], ""), w, true), "\n")
				out = append(out, row+style.Render(parts[0]))
				for _, p := range rest[:len(rest)-1] {
					out = append(out, style.Render(p))
				}
				row, used, parts = "", 0, rest[len(rest)-1:]
			}
			row += style.Render(parts[0])
			used += ansi.StringWidth(parts[0])
		}
		out = append(out, row)
	}
	return out
}
