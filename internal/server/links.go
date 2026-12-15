package server

import (
	"strings"

	"github.com/AaronMachin/inout/internal/linkscan"
	"github.com/AaronMachin/inout/internal/term"
)

// tabLink is one entry of tab/links: a link seen in a tab, what it points
// at, the line number it carried (0 when none) and the joined row it was
// found on.
type tabLink struct {
	Text string `json:"text"`
	Kind string `json:"kind"`
	Line int    `json:"line"`
	Row  int    `json:"row"`
}

// tabLinks is every link in tm's scrollback and screen, oldest first. Rows
// that wrap are joined as lastLines joins them, so a long URL comes back
// whole. The OSC 8 link targets follow, on the last row. A link seen more than
// once (same text and line) appears once, where it last appeared.
func tabLinks(tm *term.Term) []tabLink {
	// Read the rows and targets in one go each, then scan with the term's
	// lock free.
	rows := tm.PlainLines(0, 1<<30)
	targets := tm.LinkTargets()

	var lines []string
	var line strings.Builder
	for _, r := range rows {
		line.WriteString(r.Text)
		if !r.Wrapped {
			lines = append(lines, strings.TrimRight(line.String(), " "))
			line.Reset()
		}
	}
	if line.Len() > 0 {
		lines = append(lines, strings.TrimRight(line.String(), " "))
	}

	var all []tabLink
	for row, l := range lines {
		for _, f := range linkscan.Find(l) {
			all = append(all, tabLink{f.Text, string(f.Kind), f.Line, row})
		}
	}
	last := max(len(lines)-1, 0)
	for _, u := range targets {
		all = append(all, tabLink{u, string(linkscan.Classify(u)), 0, last})
	}

	type key struct {
		text string
		line int
	}
	at := make(map[key]int, len(all))
	for i, l := range all {
		at[key{l.Text, l.Line}] = i
	}
	out := []tabLink{}
	for i, l := range all {
		if at[key{l.Text, l.Line}] == i {
			out = append(out, l)
		}
	}
	return out
}
