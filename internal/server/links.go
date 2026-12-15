package server

import (
	"sort"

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
// that wrap are joined (see joinRows), so a long URL comes back whole. The
// OSC 8 link targets are placed by the row they were last seen on. A link seen
// more than once (same text and line) appears once, where it last appeared.
func tabLinks(tm *term.Term) []tabLink {
	// Read the rows and targets once each, then scan with the term's lock
	// free.
	rows := tm.PlainLines(0, 1<<30)
	targets := tm.LinkTargets()
	lines, rowLine := joinRows(rows)

	var all []tabLink
	for row, l := range lines {
		for _, f := range linkscan.Find(l) {
			all = append(all, tabLink{f.Text, string(f.Kind), f.Line, row})
		}
	}
	for _, tg := range targets {
		row := max(len(lines)-1, 0)
		if tg.Row >= 0 && tg.Row < len(rowLine) {
			row = rowLine[tg.Row] // the two reads can differ a little if output arrived between
		}
		all = append(all, tabLink{tg.URL, string(linkscan.Classify(tg.URL)), 0, row})
	}
	// Stable, so on one row the links found in text keep their place and a
	// target found on it follows them.
	sort.SliceStable(all, func(i, j int) bool { return all[i].Row < all[j].Row })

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
