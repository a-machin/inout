package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// shape parses "id:depth" words into tabs; forum, board and main are the
// project's forum, board and main agent.
func shape(s string) []protocol.TabInfo {
	var tabs []protocol.TabInfo
	for _, w := range strings.Fields(s) {
		id, d, _ := strings.Cut(w, ":")
		var depth int
		fmt.Sscan(d, &depth)
		t := protocol.TabInfo{ID: id, Depth: depth}
		switch id {
		case "forum", "board":
			t.Kind = id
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

// The forum, the board and the main agent keep their places in the bar.
func TestForumBoardAndMainArePinned(t *testing.T) {
	m := &Model{project: "p"}
	for _, tb := range shape("forum:0 board:0 main:0 a:1 zsh:0") {
		tb.ProjectID = "p"
		m.allTabs = append(m.allTabs, tb)
	}
	m.setBarTabs("p")
	var pinned []string
	for i, tb := range m.tabs {
		if m.pinned(i) {
			pinned = append(pinned, tb.ID)
		}
	}
	if got := strings.Join(pinned, " "); got != "forum board main" || m.barOwn != 3 {
		t.Errorf("pinned %q own %d, want forum, board and main", got, m.barOwn)
	}
}
