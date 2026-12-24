// Package points splits a message into the separate things it says, and reads
// from a reply which of them it says are done. It goes by rules alone: no model
// is asked, and where the rules aren't sure there are no points.
package points

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Least and Most are how many points a message has to have to be a list. Two
// are easy to check by eye, and more than Most is nearly always something
// pasted.
const (
	Least = 3
	Most  = 20
)

// List is a message as points.
type List struct {
	Intro  string   // what comes before the first, "" for nothing
	Points []string // each in full, the first being number 1
	// Own is that the numbers are the message's own, so whoever has it can go
	// by them.
	Own bool
}

var (
	numbered = regexp.MustCompile(`^(\s*)(\d{1,2})[.)]\s+(\S.*)$`)
	bulleted = regexp.MustCompile(`^(\s*)[-*•]\s+(\S.*)$`)
	inside   = regexp.MustCompile(`(?:^|\s)\(?(\d{1,2})[.)]\s+`)
	signOff  = regexp.MustCompile(`(?i)^(thanks|thank you|thx|cheers|ta)( (so much|very much|a lot|again|in advance))?[ .!:)]*$`)
)

// line is one line of a message. In a code block or a quote only its text is
// set, so nothing in it is taken for a point.
type line struct {
	text   string
	indent int
	num    int    // the number it starts with, 0 for none
	bullet bool   // it starts with a bullet
	rest   string // what follows the number or the bullet
	blank  bool
	plain  bool // in a code block or a quote
}

func linesOf(message string) []line {
	var out []line
	fence := ""
	for _, text := range strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(text)
		l := line{text: text, blank: trimmed == ""}
		switch {
		case fence != "":
			l.plain, l.blank = true, false
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
		case strings.HasPrefix(trimmed, "```"), strings.HasPrefix(trimmed, "~~~"):
			l.plain, fence = true, trimmed[:3]
		case strings.HasPrefix(trimmed, ">"):
			l.plain = true
		default:
			l.indent = len(text) - len(strings.TrimLeft(text, " \t"))
			if m := numbered.FindStringSubmatch(text); m != nil {
				l.num, _ = strconv.Atoi(m[2])
				l.rest = m[3]
			} else if m := bulleted.FindStringSubmatch(text); m != nil {
				l.bullet, l.rest = true, m[2]
			}
		}
		out = append(out, l)
	}
	return out
}

// Split is message as a list, false when it has fewer than Least points or more
// than Most, or it isn't certain where one ends.
func Split(message string) (List, bool) {
	lines := linesOf(message)
	first, tops := -1, 0
	for i, l := range lines {
		if l.num == 0 && !startsBare(l) {
			continue
		}
		if first < 0 {
			first = i
		}
		if l.indent <= lines[first].indent {
			tops++
		}
	}
	var list List
	var ok bool
	if in, marks := splitInside(lines); marks > tops {
		list, ok = in, true
	} else if tops > 0 {
		list, ok = splitLines(lines, func(l line) bool { return (l.num > 0 || startsBare(l)) && l.indent <= lines[first].indent }, true)
	} else {
		list, ok = splitBullets(lines)
	}
	if !ok || len(list.Points) < Least || len(list.Points) > Most || slices.Contains(list.Points, "") {
		return List{}, false
	}
	return list, true
}

// startsBare reports whether l is a number with nothing after it ("2."), which
// is an item whose text is on the lines under it.
func startsBare(l line) bool {
	if l.plain || l.num > 0 {
		return false
	}
	_, ok := bareNumber(l.text)
	return ok
}

func bareNumber(text string) (int, bool) {
	t := strings.TrimSpace(text)
	if len(t) < 2 || len(t) > 3 || t[len(t)-1] != '.' && t[len(t)-1] != ')' {
		return 0, false
	}
	n, err := strconv.Atoi(t[:len(t)-1])
	return n, err == nil && n > 0
}

func splitBullets(lines []line) (List, bool) {
	first := -1
	for i, l := range lines {
		if l.bullet {
			first = i
			break
		}
	}
	if first < 0 {
		return List{}, false
	}
	return splitLines(lines, func(l line) bool { return l.bullet && l.indent <= lines[first].indent }, false)
}

// splitLines is the lines as points, one from each that item says starts one.
// With numbers they have to count up from 1, though a second list may start
// again. A paragraph after the last item is a point of its own, as is one
// between two bullets. Between two numbers it belongs to the first of them.
func splitLines(lines []line, item func(line) bool, numbers bool) (List, bool) {
	var list List
	list.Own = numbers
	var cur []string // the point being read
	open := false    // there is one
	signed := false  // "thanks" has just been read
	extra := false   // it's a paragraph or bullet after the list, not an item of it
	heading := ""    // "Login page:", said again before each point under it
	head := ""       // the heading of the point being read
	var intro []string
	extras := false // there has been one
	end := func() {
		if !open {
			return
		}
		extras = extras || extra
		text := strings.TrimSpace(strings.Join(cur, "\n"))
		if head != "" {
			text = head + " " + text
		}
		list.Points = append(list.Points, text)
		cur, open = nil, false
	}
	start := func(text string) {
		end()
		cur, open, extra, head, signed = []string{text}, true, false, heading, false
	}
	// more is, for each line, whether a later one carries this list on.
	more := make([]bool, len(lines))
	for i, next := len(lines)-1, 0; i >= 0; i-- {
		more[i] = next > 1
		if item(lines[i]) {
			next = numberOf(lines[i])
		}
	}
	// A line straight under the last item is a point of its own, unless the
	// items before it run over lines too.
	lastItem := 0
	for i, l := range lines {
		if item(l) {
			lastItem = i
		}
	}
	runsOver := func(i int) bool {
		l := lines[i]
		return i > 0 && !l.plain && !l.blank && !l.bullet && l.num == 0 && l.indent <= 1 && !lines[i-1].blank && !lines[i-1].plain
	}
	wrapped := false
	for i := slices.IndexFunc(lines, item) + 1; i < lastItem; i++ {
		wrapped = wrapped || !item(lines[i]) && runsOver(i) && !strings.HasSuffix(strings.TrimSpace(lines[i].text), ":")
	}
	last, gap := 0, false
	for i, l := range lines {
		starts := item(l)
		if starts && numbers {
			n := numberOf(l)
			switch {
			case n == last+1:
			case n == 1:
				list.Own = false // a second list, so InOut numbers them
			default:
				return List{}, false
			}
			last = n
		}
		switch {
		case starts:
			start(l.rest)
			gap = false
		case last == 0 && !open && len(list.Points) == 0:
			if numbers && l.bullet {
				return List{}, false // bullets first, then numbers: which are the points?
			}
			intro = append(intro, l.text)
		case l.blank:
			gap = true
			if open {
				cur = append(cur, "")
			}
		case !l.plain && l.indent <= 1 && !more[i] && isHeading(l, lines[i+1:], func(l line) bool { return item(l) || (gap || i > lastItem) && l.bullet }):
			end()
			heading, gap = strings.TrimSpace(l.text), false
		case !gap && i > lastItem && open && !extra && !wrapped && runsOver(i):
			if text := strings.TrimSpace(l.text); signOff.MatchString(text) {
				intro, signed = append(intro, text), true
				end()
			} else {
				heading = ""
				start(text)
				extra = true
			}
		case !gap || l.plain || l.indent > 1 || numbers && more[i]:
			gap = false
			switch {
			case numbers && l.bullet && l.indent <= 1 && !more[i] && (extra || !open):
				start(l.rest) // one of the bullets after the list
				extra = true
			case !open && signed && isName(l.text):
				intro, signed = append(intro, l.text), false
			case !open:
				start(l.text)
				extra = true
			default:
				cur = append(cur, l.text)
			}
		default: // a new paragraph
			text := strings.TrimSpace(l.text)
			gap = false
			switch {
			case signOff.MatchString(text):
				intro, signed = append(intro, text), true
				end()
			default:
				if l.bullet {
					text = l.rest
				}
				heading = ""
				start(text)
				extra = true
			}
		}
	}
	end()
	list.Own = list.Own && !extras
	list.Intro = strings.TrimSpace(strings.Join(intro, "\n"))
	return list, true
}

// isName reports whether text, the line under "thanks", is who it's from: a
// word, or two with capitals.
func isName(text string) bool {
	f := strings.Fields(text)
	return len(f) <= 1 || len(f) == 2 && f[0] != strings.ToLower(f[0]) && f[1] != strings.ToLower(f[1])
}

// isSignOff reports whether p is only "thanks", with or without a name under it.
func isSignOff(p string) bool {
	thanks, name, _ := strings.Cut(p, "\n")
	return signOff.MatchString(strings.TrimSpace(thanks)) && !strings.Contains(name, "\n") && isName(name)
}

// numberOf is the number l starts with, 0 for a bullet.
func numberOf(l line) int {
	if l.num > 0 {
		return l.num
	}
	n, _ := bareNumber(l.text)
	return n
}

// isHeading reports whether l ends in ":" and the next line with anything on it
// is an item, so l is the heading of what follows.
func isHeading(l line, after []line, item func(line) bool) bool {
	if l.bullet || l.num > 0 || !strings.HasSuffix(strings.TrimSpace(l.text), ":") {
		return false
	}
	i := slices.IndexFunc(after, func(l line) bool { return !l.blank })
	return i >= 0 && item(after[i])
}

// splitInside is the points of a message numbered inside its paragraphs ("good!
// but 1. ... 2. ..."), and how many numbers it has: 0 unless every one found counts
// up from 1.
func splitInside(lines []line) (List, int) {
	var text strings.Builder
	type mark struct{ from, to int }
	var marks []mark
	plain := false
	for _, l := range lines {
		at := text.Len()
		text.WriteString(l.text + "\n")
		if l.plain {
			plain = true
			continue
		}
		for _, m := range inside.FindAllStringSubmatchIndex(l.text, -1) {
			n, _ := strconv.Atoi(l.text[m[2]:m[3]])
			if n != len(marks)+1 {
				return List{}, 0
			}
			marks = append(marks, mark{at + m[0], at + m[1]})
		}
	}
	if len(marks) < Least {
		return List{}, 0
	}
	all := text.String()
	list := List{Intro: strings.TrimSpace(all[:marks[0].from]), Own: true}
	for i, m := range marks {
		if i+1 < len(marks) {
			list.Points = append(list.Points, strings.TrimSpace(all[m.to:marks[i+1].from]))
			continue
		}
		rest := strings.TrimSpace(all[m.to:])
		if plain {
			list.Points = append(list.Points, rest) // a blank line may be the code's
			continue
		}
		// As in splitLines, a line straight under the last is a point of its own.
		if !slices.ContainsFunc(list.Points, func(p string) bool { return strings.Contains(p, "\n") }) {
			if first, under, ok := strings.Cut(rest, "\n"); ok && under != "" && !strings.ContainsAny(under[:1], " \t\n-*•") {
				rest = first + "\n\n" + under
			}
		}
		for j, p := range strings.Split(rest, "\n\n") {
			p = strings.TrimSpace(p)
			switch {
			case p == "":
			case j > 0 && isSignOff(p):
				list.Intro = strings.TrimSpace(list.Intro + "\n" + p)
			default:
				list.Points = append(list.Points, p)
				list.Own = list.Own && j == 0
			}
		}
	}
	return list, len(marks)
}
