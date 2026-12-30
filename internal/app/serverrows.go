package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
)

// serverRows is a project's dev servers (inout dev) in the sessions list, over
// the sessions, nothing for a project with none. Each has two rows whatever it's
// doing, so the sessions under them stay where they are as one starts or stops. The
// keys stop on the first, and the second ends in what a click does to it.
func serverRows(m *Model, p protocol.ProjectInfo) []listRow {
	if len(p.Servers) == 0 {
		return nil
	}
	rows := []listRow{{Kind: lrText}, {Kind: lrHeading, Group: "servers", Left: "SERVERS " + strconv.Itoa(len(p.Servers)), Selectable: true}}
	for _, s := range p.Servers {
		row := listRow{Kind: lrServer, Server: s.Key, Left: cleanLine(s.Name), Selectable: s.Key != ""}
		if s.Port != 0 {
			row.Left += " :" + strconv.Itoa(s.Port)
		}
		by := s.By
		if by == "the user" {
			by = "you"
		}
		from := fmt.Sprintf("%s, by %s", s.Commit, by)
		if s.Commit == "" {
			from = "by " + by
		}
		switch s.State {
		case "up":
			row.Symbol, row.Right = "✓", cleanLine(s.Where)
		case "starting":
			row.Symbol, row.Right, from = "◌", cleanLine(s.Where), "starting, "+from
		case "silent":
			row.Symbol, row.Right, from = "✗", cleanLine(s.Where), "not answering, "+from
		case "stopped":
			row.Symbol, row.Right, from = "✗", "stopped", strings.TrimPrefix(s.Why, "its program ") // the status is cut off otherwise
		default:
			row.Symbol, row.Dim, from = "○", true, "not running"
			if s.PerWorktree {
				from = "one for each worktree"
			}
		}
		marks := startMark
		if serverRuns(s) {
			marks = restartMark + " " + stopMark
		}
		if s.Key == "" { // an InOut server from before it took these
			marks = ""
		}
		switch {
		case m.isTab(s.Tab):
			row.Opens = s.Tab
		case s.Tab != "" && (s.State == "up" || s.State == "silent"):
			from = "its tab can't be reached"
		}
		rows = append(rows, row, listRow{Kind: lrServer, Server: s.Key, Left: "  " + cleanLine(from), Right: marks, Dim: true, Opens: row.Opens})
	}
	if m.set.TokenUse == string(spend.Low) {
		rows = append(rows, listRow{Kind: lrNote, Left: "Sessions aren't told of these", Dim: true},
			listRow{Kind: lrNote, Left: "  " + spend.Off, Dim: true})
	}
	return rows
}

// serverIn is the dev server that runs in tab.
func (m *Model) serverIn(tab protocol.TabInfo) (protocol.ServerInfo, bool) {
	for _, p := range m.projects {
		if i := slices.IndexFunc(p.Servers, func(s protocol.ServerInfo) bool { return s.Tab == tab.ID }); i >= 0 && p.ID == tab.ProjectID {
			return p.Servers[i], true
		}
	}
	return protocol.ServerInfo{}, false
}

// What a server's second row ends in, to click.
const (
	restartMark = "↻"
	stopMark    = "×"
	startMark   = "start"
)

// What's asked of InOut's server for one, which asks the user first where it has to.
const (
	stopServer    = "dev-stop"
	restartServer = "dev-restart"
	startServer   = "dev-start"
)

func serverRuns(s protocol.ServerInfo) bool {
	return s.State == "up" || s.State == "starting" || s.State == "silent"
}

// serverOf is the dev server row r is of, as it is now.
func (m *Model) serverOf(r listRow) (protocol.ServerInfo, bool) {
	servers := m.projectInfo(m.viewed()).Servers
	i := slices.IndexFunc(servers, func(s protocol.ServerInfo) bool { return s.Key == r.Server })
	if r.Server == "" || i < 0 {
		return protocol.ServerInfo{}, false
	}
	return servers[i], true
}

// doServer has row r's server stopped, or started again. One that isn't running is
// started, and stopping it does nothing.
func (m *Model) doServer(r listRow, op string) {
	s, ok := m.serverOf(r)
	if op == restartServer && !serverRuns(s) {
		op = startServer
	}
	if ok && (op != stopServer || serverRuns(s)) {
		m.send(protocol.Message{Type: protocol.TypeDevServer, Op: op, Project: m.viewed(), Name: s.Key})
	}
}

func (m *Model) serverHints(r listRow) []Hint {
	s, _ := m.serverOf(r)
	if !serverRuns(s) {
		return []Hint{{Key: "r", Label: "start", Action: keys.RenameTab}}
	}
	hints := []Hint{{Key: "x", Label: "stop", Action: keys.CloseTab}, {Key: "r", Label: "restart", Action: keys.RenameTab}}
	if r.Opens != "" {
		hints = slices.Insert(hints, 0, Hint{Key: "⏎", Label: "open", Action: keys.ListOpen})
	}
	return hints
}

// serverMark is what cell x of row i does to its server, "" beside the marks.
func (b *listBlock) serverMark(m *Model, rows []listRow, i, x int) string {
	r := rows[i]
	rect, ok := m.blockRect(BlockList)
	if !ok || r.Kind != lrServer || r.Selectable || r.Right == "" {
		return ""
	}
	w := rect.W - 2
	if len(rows) > rect.H-2 {
		w-- // scrollbar
	}
	from := w - ansi.StringWidth(r.Right)
	switch {
	case x < from || x >= w:
		return ""
	case r.Right == startMark:
		return startServer
	case x == from:
		return restartServer
	case x == w-1:
		return stopServer
	}
	return ""
}

// serverPress is a click at cell x of row i, either of a server's: a mark does
// what it says, and the rest goes to its tab. One with no tab to go to has the
// cursor put on it, for its keys.
func (b *listBlock) serverPress(m *Model, rows []listRow, i, x int) tea.Cmd {
	if op := b.serverMark(m, rows, i, x); op != "" {
		m.doServer(rows[i], op)
		return nil
	}
	if rows[i].Opens != "" {
		return m.goTo(rows[i].Opens)
	}
	if !rows[i].Selectable {
		i--
	}
	if rows[i].Selectable {
		m.Focus(BlockList)
		b.put(rows, i)
	}
	return nil
}
