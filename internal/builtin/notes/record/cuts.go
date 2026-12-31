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
// text each byte of it was: -1 for what was put in. was is nil until something is
// taken, as nothing is from most texts.
type working struct {
	text string
	was  []int32
	low  string // the text in small letters, once small has made it
}

func workingOn(text string) *working { return &working{text: text} }

// take makes cuts, which are in order and don't overlap.
func (w *working) take(cuts []span) {
	if len(cuts) == 0 {
		return
	}
	if w.was == nil {
		w.was = make([]int32, len(w.text))
		for i := range w.was {
			w.was[i] = int32(i)
		}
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
	w.text, w.was, w.low = out.String(), append(was, w.was[from:]...), ""
}

// takeOf takes parts of the first text, which are in order and don't overlap. What's
// gone from them already is in what's taken with the rest.
func (w *working) takeOf(parts []span) {
	var cuts []span
	at := 0
	for _, p := range parts {
		from, to := p.from, p.to
		if w.was != nil { // what was put in is -1, so it's passed over with what's before it
			for at < len(w.was) && int(w.was[at]) < p.from {
				at++
			}
			from = at
			for at < len(w.was) && int(w.was[at]) < p.to {
				at++
			}
			to = at
		}
		if from < to {
			cuts = append(cuts, span{from, to, gone(w.text[from:to])})
		}
	}
	w.take(cuts)
}

// taken is which bytes of the first text, of size bytes, are gone.
func (w *working) taken(size int) []bool {
	gone := make([]bool, size)
	if w.was == nil {
		return gone
	}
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

// saysNothing says whether what the first check alone took, from start to end, is
// what's written where a password would go, as null or <token>. It has to be all
// that's given: a passphrase can have any word in it.
func saysNothing(text string, start, end int, first, now []bool) bool {
	left := text[start:end]
	if !strings.EqualFold(left, "redacted") && !isPlaceholder(left) && !standsFor().MatchString(left) {
		return false
	}
	for at := start - 1; at >= 0; at-- {
		if strings.IndexByte(harmless, text[at]) < 0 {
			if first[at] || now[at] {
				return false // the rest of it is before
			}
			break
		}
	}
	return endsValue().MatchString(text[end:min(end+100, len(text))])
}

// endsValue is what's after a value: the end of the line or of what it's in, or
// the next name.
var endsValue = onUse("^[\"'`\\\\]*[)}\\]>](?:[^A-Za-z0-9_-]|$)|" +
	"^[ \t\"'`)}\\]>*\\\\]*(?:$|\\.(?:[ \t\r\n]|$)|[\r\n|;&]|,[ \t]*(?:$|[\r\n\"'{\\[]|[A-Za-z_][A-Za-z0-9_.-]*[\"']?[ \t]*[:=]))")

// lineBreak says whether the letter at at is the n of \n, as JSON writes a line
// break. Without it the JSON can't be read.
func lineBreak(text string, at int) bool {
	return at > 0 && text[at-1] == '\\' && strings.IndexByte("nrt", text[at]) >= 0
}

// hideBoth adds what the first check took to now, which is what the newer one
// did, but for harmless signs and words that say nothing.
func hideBoth(text string, first, now []bool) {
	for from := 0; from < len(text); from++ {
		if !first[from] || now[from] {
			continue
		}
		to := from
		for to < len(text) && first[to] && !now[to] {
			to++
		}
		if left := strings.Trim(text[from:to], harmless); left != "" {
			start := from + strings.Index(text[from:to], left)
			end := start + len(left)
			if !(len(left) == 1 && lineBreak(text, from)) && !saysNothing(text, start, end, first, now) {
				for i := start; i < end; i++ {
					now[i] = true
				}
			}
		}
		from = to
	}
}

// without is text with what's hidden taken out.
func without(text string, hidden []bool) string {
	var out strings.Builder
	for from := 0; from < len(text); {
		to := from
		for to < len(text) && hidden[to] == hidden[from] {
			to++
		}
		switch part := text[from:to]; {
		case !hidden[from]:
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
