package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
)

func withServers(t *testing.T, servers ...protocol.ServerInfo) *harness {
	return keyedWindow(t, nil, func(_ []protocol.TabInfo, p *protocol.ProjectInfo) { p.Servers = servers })
}

// serversDrawn is column 2 as drawn, w cells wide, from the row starting with first
// to the one before the row starting with last.
func serversDrawn(h *harness, first, last string, w int) string {
	var out []string
	for _, r := range colRows(h) {
		if strings.HasPrefix(r.Left, last) {
			break
		}
		if len(out) > 0 || strings.HasPrefix(r.Left, first) {
			out = append(out, strings.TrimRight(ansi.Strip(h.m.drawListRow(r, w, false, false, false)), " "))
		}
	}
	return strings.Join(out, "\n")
}

func TestServersShowOverTheSessions(t *testing.T) {
	h := withServers(t,
		protocol.ServerInfo{Name: "web", State: "up", Port: 5173, Where: "tag-filter", Commit: "1a2b3c4", By: "1B1 Tag filter"},
		protocol.ServerInfo{Name: "api", State: "stopped", Why: "its program exited with status 1 (hangup)"},
		protocol.ServerInfo{Name: "mail", State: "off", Port: 8025},
		protocol.ServerInfo{Name: "docs", State: "silent", Port: 4000, Where: "main", By: "the user"})
	want := strings.Join([]string{
		" SERVERS 4",
		" ✓ web :5173             tag-filter",
		"   1a2b3c4, by 1B1 Tag filter",
		" ✗ api                      stopped",
		"   exited with status 1 (hangup)",
		" ○ mail :8025",
		"   not running",
		" ✗ docs :4000                  main",
		"   not answering, by you",
		"",
	}, "\n")
	if got := serversDrawn(h, "SERVERS", "SESSIONS", 35); got != want {
		t.Errorf("drew\n%s\nwant\n%s", got, want)
	}
}

func TestNoServersNoHeading(t *testing.T) {
	for _, r := range colRows(withServers(t)) {
		if strings.HasPrefix(r.Left, "SERVERS") {
			t.Error("a project with no servers has the heading")
		}
	}
}

// A server that starts or stops leaves the sessions under it where they were.
func TestAServersRowsStayAsMany(t *testing.T) {
	n := len(colRows(withServers(t, protocol.ServerInfo{Name: "web", State: "off"})))
	for _, state := range []string{"starting", "up", "silent", "stopped"} {
		if got := len(colRows(withServers(t, protocol.ServerInfo{Name: "web", State: state, By: "Sam"}))); got != n {
			t.Errorf("%s has %d rows, and off %d", state, got, n)
		}
	}
}

func TestServersSayTheLineIsOffOnLow(t *testing.T) {
	h := withServers(t, protocol.ServerInfo{Name: "web", State: "off"})
	h.m.set.TokenUse = "low"
	if got := serversDrawn(h, "SERVERS", "SESSIONS", 35); !strings.Contains(got, "Sessions aren't told of these\n") || !strings.Contains(got, spend.Off) {
		t.Errorf("drew\n%s", got)
	}
}

// A click on either row of a server opens its tab, which is under the sessions
// and may be out of sight. One that isn't running, or whose tab the window hasn't
// got, does nothing and lights nothing.
func TestAClickOnAServerOpensItsTab(t *testing.T) {
	h := withServers(t, protocol.ServerInfo{Name: "web", State: "up", By: "the user"}, protocol.ServerInfo{Name: "api", State: "off"}, protocol.ServerInfo{Name: "gone", State: "silent", Tab: "nowhere", By: "Sam"})
	other := h.m.tabs[len(h.m.tabs)-1].ID
	if other == h.m.focused {
		t.Fatal("it's the open one already")
	}
	h.m.projects[slices.IndexFunc(h.m.projects, func(p protocol.ProjectInfo) bool { return p.ID == h.m.viewed() })].Servers[0].Tab = other
	area, _ := h.m.blockRect(BlockList)
	at := func(first string) (x, y int) {
		for i, r := range colRows(h) {
			if strings.HasPrefix(r.Left, first) {
				return area.X + 5, area.Y + 1 + i - h.m.shell.list.top
			}
		}
		t.Fatalf("no row %q", first)
		return 0, 0
	}
	was := h.m.focused
	for _, row := range []string{"api", "  not running", "gone", "  not answering, by Sam"} {
		x, y := at(row)
		h.clicked(x, y)
		if h.m.focused != was || h.m.shell.list.HoverAt(h.m, 4, y-area.Y-1) != (hoverSpot{}) {
			t.Errorf("%q does something", row)
		}
	}
	for _, row := range []string{"web", "  by you"} {
		h.m.SelectTab(was)
		h.plain()
		x, y := at(row)
		if h.m.shell.list.HoverAt(h.m, 4, y-area.Y-1) == (hoverSpot{}) {
			t.Errorf("%q doesn't light up", row)
		}
		h.clicked(x, y)
		if h.m.focused != other || h.m.FocusedBlock() != BlockTerminal {
			t.Errorf("%q: on %q, the keys on %v", row, h.m.focused, h.m.FocusedBlock())
		}
	}
}

// Closing a server's tab stops the server, which can be started again.
func TestClosingAServersTabSaysHowToStartIt(t *testing.T) {
	h := withServers(t, protocol.ServerInfo{Name: "web", State: "up"})
	tab := h.m.tabs[len(h.m.tabs)-1]
	tab.Kind, tab.State, tab.ProjectID = "command", "", h.m.viewed()
	h.m.projects[slices.IndexFunc(h.m.projects, func(p protocol.ProjectInfo) bool { return p.ID == h.m.viewed() })].Servers[0].Tab = tab.ID
	h.m.askClose(tab, nil)
	if got := h.m.confirm.body; got != `The project's dev server web stops, for every session using it. "inout dev start web" starts it again.` {
		t.Errorf("says %q", got)
	}
}

func TestEachWorktreesServerHasItsRows(t *testing.T) {
	h := withServers(t,
		protocol.ServerInfo{Name: "web", State: "up", Port: 5173, Where: "tag-filter", Commit: "1a2b3c4", By: "1B1 Tag filter", PerWorktree: true},
		protocol.ServerInfo{Name: "web", State: "up", Port: 5174, Where: "photos", Commit: "5d6e7f8", By: "1C1 Photos", PerWorktree: true},
		protocol.ServerInfo{Name: "api", State: "off", Port: 4000, PerWorktree: true})
	want := strings.Join([]string{
		" SERVERS 3",
		" ✓ web :5173             tag-filter",
		"   1a2b3c4, by 1B1 Tag filter",
		" ✓ web :5174                 photos",
		"   5d6e7f8, by 1C1 Photos",
		" ○ api :4000",
		"   none up, one for each worktree",
		"",
	}, "\n")
	if got := serversDrawn(h, "SERVERS", "SESSIONS", 35); got != want {
		t.Errorf("drew\n%s\nwant\n%s", got, want)
	}
}

// Two worktrees' servers have one name, and a click opens the tab of the one
// it's on.
func TestAClickOnAWorktreesServerOpensItsOwnTab(t *testing.T) {
	h := withServers(t,
		protocol.ServerInfo{Name: "web", State: "up", Port: 5173, By: "Sam", PerWorktree: true},
		protocol.ServerInfo{Name: "web", State: "up", Port: 5174, By: "Tom", PerWorktree: true})
	if len(h.m.tabs) < 2 {
		t.Fatal("two tabs are needed")
	}
	first, second := h.m.tabs[0].ID, h.m.tabs[len(h.m.tabs)-1].ID
	servers := h.m.projects[slices.IndexFunc(h.m.projects, func(p protocol.ProjectInfo) bool { return p.ID == h.m.viewed() })].Servers
	servers[0].Tab, servers[1].Tab = first, second
	area, _ := h.m.blockRect(BlockList)
	for _, c := range []struct{ row, from, want string }{{"web :5174", first, second}, {"web :5173", second, first}} {
		h.m.SelectTab(c.from)
		h.plain()
		y := -1
		for i, r := range colRows(h) {
			if strings.HasPrefix(r.Left, c.row) {
				y = area.Y + 1 + i - h.m.shell.list.top
			}
		}
		if y < 0 {
			t.Fatalf("no row %q", c.row)
		}
		h.clicked(area.X+5, y)
		if h.m.focused != c.want {
			t.Errorf("%q opened %q, not %q", c.row, h.m.focused, c.want)
		}
	}
}
