package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// Two shells brought back in one folder say what last ran in each, in column
// 2, the Session block and the project's float.
func TestARestoredShellSaysWhatRan(t *testing.T) {
	h := keyedWindow(t, nil, nil)
	h.server(protocol.Message{Type: protocol.TypeTabs, Project: "p", Projects: h.m.projects, Tabs: append(h.m.allTabs,
		protocol.TabInfo{ID: "s1", Kind: "shell", Name: "zsh", ProjectID: "p", RanBefore: "npm run dev"},
		protocol.TabInfo{ID: "s2", Kind: "shell", Name: "zsh", ProjectID: "p", RanBefore: "mysql …"},
		protocol.TabInfo{ID: "s3", Kind: "shell", Name: "zsh", ProjectID: "p"},
		protocol.TabInfo{ID: "f1", Kind: "shell", Name: "zsh", ProjectID: "p", FloatShell: true, RanBefore: "make"})})
	col2 := columnText(h, 32, 37)
	lineWith(t, col2, "zsh · ran npm run dev")
	lineWith(t, col2, "zsh · ran mysql …")
	if got := tabLabel(protocol.TabInfo{Name: "zsh"}) + ranBefore(protocol.TabInfo{Name: "zsh"}); got != "zsh" {
		t.Errorf("a shell that wasn't brought back is %q", got)
	}
	var block []string
	for _, l := range blockLines(theme.Default(), sessionFacts{Tab: protocol.TabInfo{Kind: "shell", Name: "zsh", Cwd: "/srv", RanBefore: "npm run dev"}, Now: sessionNow}, 40, unbounded) {
		block = append(block, l.text())
	}
	if got := strings.Join(block, "|"); got != "zsh · shell|Last ran: npm run dev|/srv" {
		t.Errorf("the block: %s", got)
	}
	h.press("ctrl+\\")
	if !strings.Contains(h.plain(), "zsh · ran make") {
		t.Errorf("the float:\n%s", h.plain())
	}
}

// The tab history says it too, after the folder.
func TestTabHistorySaysWhatRan(t *testing.T) {
	h := historyHarness(t)
	list := closedList()
	list[2].LastRan = "npm run dev"
	h.server(protocol.Message{Type: protocol.TypeClosedTabs, ID: closedAsk, Closed: list})
	if got, want := historyRows(t, h)[3], "1 Dec      logs            /var/log · ran npm run dev"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
