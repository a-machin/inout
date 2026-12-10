package app

import (
	"fmt"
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
