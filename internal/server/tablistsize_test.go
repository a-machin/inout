package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// maxListPerTab is the most a role-started Claude may take in the tab list,
// in bytes. It's sent for all of them when a window opens.
const maxListPerTab = 1200

// roleClaudes is n working Claudes, each started with a role's instructions
// on its command line, as a list has them.
func roleClaudes(n int) []*Tab {
	role := strings.Repeat("You build one piece of work, é end to end. ", 200) // 8 KB
	var out []*Tab
	for i := range n {
		id := fmt.Sprintf("%016x", i+1)
		out = append(out, &Tab{
			Command: "claude --append-system-prompt '" + role + "' --session-id " + id,
			Branch:  "a-branch-name",
			Record: store.TabRecord{ID: id, Kind: "claude", Name: fmt.Sprintf("1B%d Expired sign-in", i), Order: i,
				Cwd: "/Users/someone/code/worktrees/expired-sign-in", Repo: "/Users/someone/code/shop", Key: fmt.Sprintf("1B%d", i),
				Title: "Expired sign-in", Role: "builder", Emoji: "💎", Created: 1798000000,
				Claude: &claude.Session{ID: "2fd58d09-d189-4420-b66f-11b7d28ac5d7", State: claude.Working, Since: time.Unix(1798000000, 0),
					LastAction: "Edit internal/server/tabs.go", Tool: "Bash scripts/test ./internal/server",
					LastPrompt: strings.Repeat("Fix it. ", 10), PromptAt: time.Unix(1798000000, 0), Prompts: []int{3, 90, 1200}}},
		})
	}
	return out
}

func TestTabListOfRoleClaudesStaysSmall(t *testing.T) {
	setup(t)
	const n = 100
	b, err := json.Marshal(listMessage(roleClaudes(n), "dev"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d tabs take %d bytes, %d each", n, len(b), len(b)/n)
	if len(b) > n*maxListPerTab {
		t.Errorf("the list of %d tabs is %d bytes, over %d a tab", n, len(b), maxListPerTab)
	}
}

func TestOneTabChangingSendsOnlyThatTab(t *testing.T) {
	setup(t)
	tabs := roleClaudes(100)
	var out protocol.TabChanges
	out.Next(listMessage(tabs, "dev"))
	tabs[40].Record.Claude.Tool = "Read internal/server/server.go"
	b, err := json.Marshal(out.Next(listMessage(tabs, "dev")))
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > 2*maxListPerTab {
		t.Errorf("one tab changing sends %d bytes, want one tab's worth", len(b))
	}
}

func TestWindowsAreSentTheStartOfALongCommand(t *testing.T) {
	setup(t)
	short := strings.Repeat("é", shownCommand)
	for _, c := range []struct{ command, want string }{
		{"sleep 30", "sleep 30"},
		{short, short},
		{short + "x", strings.Repeat("é", shownCommand-1) + "…"},
	} {
		tab := &Tab{Command: c.command, Record: store.TabRecord{ID: "a", Kind: "shell"}}
		if got := listMessage([]*Tab{tab}, "").Tabs[0].Command; got != c.want {
			t.Errorf("sent %q, want %q", got, c.want)
		}
	}
}

// A window that says it takes changes gets them, joined up into the list any
// other window gets. One that doesn't say is only sent whole lists.
func TestWindowIsSentOnlyTheTabsThatChanged(t *testing.T) {
	srv, ts, ids, old := projectWindow(t)
	now := pipeClient(t, srv)
	now.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version, TakesTabChanges: true})
	first := now.next("the whole list", isType(protocol.TypeTabs))
	if first.Changes {
		t.Fatal("the first list is only changes")
	}
	var lists protocol.TabLists
	lists.Whole(first)
	a := ids["b1"]
	var whole, part protocol.Message
	var name string
	named := func(m protocol.Message) bool {
		return slices.ContainsFunc(m.Tabs, func(t protocol.TabInfo) bool { return t.ID == a && t.Name == name })
	}
	// On a busy Mac another tab's program can still be starting, and what's
	// found out about it goes in the same message, so it has a few goes.
	for try := range 5 {
		name = fmt.Sprintf("renamed %d", try)
		ts.update(a, func(r *store.TabRecord) bool { r.Name, r.Renamed = name, true; return true })
		part = now.next("the renamed tab", func(m protocol.Message) bool {
			if m.Type != protocol.TypeTabs {
				return false
			}
			sent := m
			whole = lists.Whole(m)
			return named(sent)
		})
		if part.Changes && len(part.Tabs) == 1 {
			break
		}
	}
	if !part.Changes || len(part.Tabs) != 1 {
		t.Errorf("renaming one tab sent %d tabs, changes only %v", len(part.Tabs), part.Changes)
	}
	if len(whole.Tabs) != len(first.Tabs) || !named(whole) {
		t.Errorf("the window has %d tabs", len(whole.Tabs))
	}
	old.next("a whole list", func(m protocol.Message) bool {
		if m.Changes {
			t.Error("an older window was sent only changes")
		}
		return m.Type == protocol.TypeTabs && named(m) && len(m.Tabs) == len(whole.Tabs)
	})
}
