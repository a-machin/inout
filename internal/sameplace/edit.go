package sameplace

import (
	"slices"
	"strings"
)

// mostSpans is how many places one edit is looked up at.
const mostSpans = 50

// Replaced are the lines of content, the text of file, that putting new in
// place of old changes: each place old is with all, else the first. Lines old
// and new share at either end are left out, as they're only there to say
// where. It's nil when old isn't there.
func Replaced(file, content, old, new string, all bool) []Span {
	if old == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	was, now := strings.Split(old, "\n"), strings.Split(new, "\n")
	var out []Span
	for at, line := 0, 1; len(out) < mostSpans; {
		i := strings.Index(content[at:], old)
		if i < 0 {
			break
		}
		line += strings.Count(content[at:at+i], "\n")
		out = append(out, changed(file, lines, line, was, now))
		if !all {
			break
		}
		at += i + len(old)
		line += strings.Count(old, "\n")
	}
	return out
}

// Rewritten are the lines of content, the text of file, that writing new over
// it changes. It's nil when they're the same.
func Rewritten(file, content, new string) []Span {
	if content == new {
		return nil
	}
	lines := strings.Split(content, "\n")
	return []Span{changed(file, lines, 1, lines, strings.Split(new, "\n"))}
}

// changed is the lines that differ when was, which starts at line start of
// lines, becomes now. With lines only added it's the one before them.
func changed(file string, lines []string, start int, was, now []string) Span {
	most := min(len(was), len(now))
	head := 0
	for head < most && was[head] == now[head] {
		head++
	}
	tail := 0
	for tail < most-head && was[len(was)-1-tail] == now[len(now)-1-tail] {
		tail++
	}
	s := Span{First: start + head, Last: start + len(was) - 1 - tail}
	if s.Last < s.First {
		s.First = max(s.First-1, 1)
		s.Last = s.First
	}
	if strings.HasSuffix(file, ".go") {
		s.Func = funcAt(lines, s.First)
	}
	return s
}

// funcAt is the Go function that line at (from 1) is in, "" for none.
func funcAt(lines []string, at int) string {
	at = min(at, len(lines))
	if at < 1 || strings.HasPrefix(lines[at-1], "}") {
		return ""
	}
	for _, l := range slices.Backward(lines[:at]) {
		if name := funcName(l); name != "" {
			return name
		}
		// A function's lines are indented, but for the end of a long list of
		// parameters and a label. A comment above one belongs to what's below it.
		if l != "" && !indented(l) && !strings.HasPrefix(l, ")") && !strings.HasPrefix(l, "//") && !strings.HasSuffix(l, ":") {
			return ""
		}
	}
	return ""
}
