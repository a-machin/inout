package app

import (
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
		protocol.ServerInfo{Name: "api", State: "stopped", Why: "its program exited with status 1"},
		protocol.ServerInfo{Name: "mail", State: "off", Port: 8025},
		protocol.ServerInfo{Name: "docs", State: "silent", Port: 4000, Where: "main", By: "the user"})
	want := strings.Join([]string{
		" SERVERS 4",
		" ✓ web :5173             tag-filter",
		"   1a2b3c4, by 1B1 Tag filter",
		" ✗ api                      stopped",
		"   its program exited with status 1",
		" ○ mail :8025",
		"   not running",
		" ✗ docs :4000                  main",
		"   not answering, by the user",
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
	if got := serversDrawn(h, "SERVERS", "SESSIONS", 50); !strings.Contains(got, spend.Off) {
		t.Errorf("drew\n%s", got)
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
