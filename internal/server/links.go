package server

import (
	"net/url"
	"sort"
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
// that wrap are joined (see joinRows), so a long URL comes back whole. The
// OSC 8 link targets are placed by the row they were last seen on (see
// hyperlinkTarget for which of them count). A link seen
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
		if text, kind, ok := hyperlinkTarget(tg.URL); ok {
			all = append(all, tabLink{text, kind, 0, row})
		}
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

// hyperlinkTarget is an OSC 8 target as a link: http and https as they are,
// classified as text links are; a file:// URL on this machine (no host, or
// localhost) as its path, decoded, so it is a file link like a path on
// screen (ls --hyperlink, eza, rg and delta print these). Any other target
// isn't one the plugin can open, so ok is false.
func hyperlinkTarget(raw string) (text, kind string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return raw, string(linkscan.Classify(raw)), true
	case "file":
		if (u.Host != "" && u.Host != "localhost") || u.Path == "" {
			return "", "", false
		}
		return u.Path, string(linkscan.File), true
	}
	return "", "", false
}
