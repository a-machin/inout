package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
)

// serverRows is a project's dev servers (inout dev) in the sessions list, over
// the sessions, nothing for a project with none. The keys pass over them, as each
// one's tab is with the sessions, and a click opens it. Each has two rows whatever
// it's doing, so the sessions under them stay where they are as one starts or stops.
func serverRows(m *Model, p protocol.ProjectInfo) []listRow {
	if len(p.Servers) == 0 {
		return nil
	}
	rows := []listRow{{Kind: lrText}, {Kind: lrHeading, Group: "servers", Left: "SERVERS " + strconv.Itoa(len(p.Servers)), Selectable: true}}
	for _, s := range p.Servers {
		row := listRow{Kind: lrNote, Left: cleanLine(s.Name)}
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
				from = "none up, one for each worktree"
			}
		}
		if m.isTab(s.Tab) { // not while its holder can't be reached, say
			row.Opens = s.Tab
		}
		rows = append(rows, row, listRow{Kind: lrNote, Left: "  " + cleanLine(from), Dim: true, Opens: row.Opens})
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
