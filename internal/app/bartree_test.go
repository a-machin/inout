package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// shape parses "id:depth" words into tabs; forum and main are the project's
// forum and main agent.
func shape(s string) []protocol.TabInfo {
	var tabs []protocol.TabInfo
	for _, w := range strings.Fields(s) {
		id, d, _ := strings.Cut(w, ":")
		var depth int
		fmt.Sscan(d, &depth)
		t := protocol.TabInfo{ID: id, Depth: depth}
		switch id {
		case "forum":
			t.Kind = "forum"
		case "main":
			t.Key = "main"
		}
		tabs = append(tabs, t)
	}
	return tabs
}

func shapeOf(tabs []protocol.TabInfo) string {
	var w []string
	for _, t := range tabs {
		w = append(w, fmt.Sprintf("%s:%d", t.ID, t.Depth))
	}
	return strings.Join(w, " ")
}

func TestSectionTabs(t *testing.T) {
	cases := []struct {
		name, in, out string
		own           int
	}{
		{"planned project", "forum:0 ask:0 main:0 1B1:1 1B1x:2 2A1:1 zsh:0", "forum:0 main:0 1B1:0 1B1x:1 2A1:0 ask:0 zsh:0", 2},
		{"no forum", "main:0 a:1 zsh:0", "main:0 a:0 zsh:0", 1},
		{"no main", "forum:0 zsh:0", "forum:0 zsh:0", 1},
		{"only main and forum", "forum:0 main:0", "forum:0 main:0", 0},
		{"neither", "zsh:0 c:1", "zsh:0 c:1", 0},
		{"only main", "main:0", "main:0", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := shape(c.in)
			before := slices.Clone(in)
			out, own := sectionTabs(in)
			if got := shapeOf(out); got != c.out || own != c.own {
				t.Errorf("sectionTabs(%q) = %q, %d; want %q, %d", c.in, got, own, c.out, c.own)
			}
			if shapeOf(in) != shapeOf(before) {
				t.Errorf("input changed: %q", shapeOf(in))
			}
		})
	}
}

func TestBarOwnFollowsTheBarsTabs(t *testing.T) {
	m := &Model{project: "p"}
	for _, tb := range shape("forum:0 ask:0 main:0 a:1 zsh:0") {
		tb.ProjectID = "p"
		m.allTabs = append(m.allTabs, tb)
	}
	m.setBarTabs("p")
	if got := shapeOf(m.tabs); got != "forum:0 main:0 a:0 ask:0 zsh:0" || m.barOwn != 2 {
		t.Errorf("tabs %q own %d", got, m.barOwn)
	}
	m.setBarTabs("")
	if len(m.tabs) != 0 || m.barOwn != 0 {
		t.Errorf("top level: tabs %q own %d", shapeOf(m.tabs), m.barOwn)
	}
}
