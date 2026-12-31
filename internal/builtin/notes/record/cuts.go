package record

import (
	"regexp"
	"strings"
)

// Redact is made of passes, each over what the last one left. To know what they
// take from the text they were first given, each says what it cuts and working
// keeps count, as the text with [redacted] in it can't say what was there.

// span is a part of a text that's taken out, and what's put there.
type span struct {
	from, to int
	with     string
}

// working is a text as the passes so far have left it, and where in the first
// text each byte of it was: -1 for what was put in.
type working struct {
	text string
	was  []int32
}

func workingOn(text string) *working {
	w := &working{text: text, was: make([]int32, len(text))}
	for i := range w.was {
		w.was[i] = int32(i)
	}
	return w
}

// take makes cuts, which are in order and don't overlap.
func (w *working) take(cuts []span) {
	if len(cuts) == 0 {
		return
	}
	var out strings.Builder
	was, from := make([]int32, 0, len(w.was)), 0
	for _, c := range cuts {
		out.WriteString(w.text[from:c.from])
		was = append(was, w.was[from:c.from]...)
		out.WriteString(c.with)
		for range len(c.with) {
			was = append(was, -1)
		}
		from = c.to
	}
	out.WriteString(w.text[from:])
	w.text, w.was = out.String(), append(was, w.was[from:]...)
}

// taken is which bytes of the first text, of size bytes, are gone.
func (w *working) taken(size int) []bool {
	gone := make([]bool, size)
	for i := range gone {
		gone[i] = true
	}
	for _, at := range w.was {
		if at >= 0 {
			gone[at] = false
		}
	}
	return gone
}

// matches are the cuts part makes of re's matches in text.
func matches(re *regexp.Regexp, text string, part func(m []int) (from, to int, ok bool)) []span {
	var cuts []span
	for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
		if from, to, ok := part(m); ok {
			cuts = append(cuts, span{from, to, redacted})
		}
	}
	return cuts
}

func whole(m []int) (from, to int, ok bool)      { return m[0], m[1], true }
func afterFirst(m []int) (from, to int, ok bool) { return m[3], m[1], true }

// harmless are the signs that are fine to leave when they're all that's left
// of what one check took and the other didn't: "x" and x, or a comma after it.
const harmless = " \t\r\n\"'`()[]{}<>,;:.\\=|*"

// saysNothing says whether what the first check alone took is a word of a
// sentence, or what's written where a password would go: null, <yours>.
func saysNothing(left string) bool {
	low := strings.ToLower(left)
	return ordinary()[low] || plainWords()[low] || low == "redacted" || isPlaceholder(left) || standsFor().MatchString(left)
}

// lineBreak says whether the letter at at is the n of \n, as JSON writes a line
// break. Without it the JSON can't be read.
func lineBreak(text string, at int) bool {
	return at > 0 && text[at-1] == '\\' && strings.IndexByte("nrt", text[at]) >= 0
}

// takeBoth is text without what either check took. The first one can take a
// word of a sentence, so signs and words that are harmless stay.
func takeBoth(text string, first, now []bool) string {
	for from := 0; from < len(text); from++ {
		if !first[from] || now[from] {
			continue
		}
		to := from
		for to < len(text) && first[to] && !now[to] {
			to++
		}
		if left := strings.Trim(text[from:to], harmless); left != "" && !saysNothing(left) && !(len(left) == 1 && lineBreak(text, from)) {
			start := from + strings.Index(text[from:to], left)
			for i := start; i < start+len(left); i++ {
				now[i] = true
			}
		}
		from = to
	}
	var out strings.Builder
	for from := 0; from < len(text); {
		to := from
		for to < len(text) && now[to] == now[from] {
			to++
		}
		switch part := text[from:to]; {
		case !now[from]:
			out.WriteString(part)
		case strings.Contains(part, "PRIVATE KEY"):
			out.WriteString(redacted)
		default:
			out.WriteString(gone(part))
		}
		from = to
	}
	return out.String()
}
