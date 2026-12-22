package server

import (
	"errors"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/theme"
)

// A project's board tab is where A works the project's cards: a tab of kind
// "board" running `inout board <project id>`, pinned in its project's bar
// right after the forum. There is at most one per project. Unlike the
// forum's, the server never opens it for its own reasons: it opens when A
// goes to it, and closing it is allowed. Its ops come from A (see
// boardActor).

// boardTabName is a board tab's name in the bar.
const boardTabName = "Board"

// errNoBoardAtTop is the window's board message at the top level.
var errNoBoardAtTop = errors.New("The top level has no board")

// boardArgv is the program a board tab of project runs: this build's
// `inout board <project>`.
func boardArgv(project string) []string {
	return []string{inoutBin(), "board", project}
}

// asBoard is rec, a board tab's record, running this build's board program
// with the theme's colours in its environment. Restore and reload use it
// too, so a board tab comes back as the board.
func asBoard(rec store.TabRecord) store.TabRecord {
	rec.Kind = "board"
	rec.Argv = boardArgv(rec.ProjectID)
	rec.Env = theme.Env(theme.Current())
	rec.Name, rec.Renamed = boardTabName, true
	return rec
}

// OpenBoard starts project's board tab, in the project's folder, at its
// root with no parent, opened by nobody, so no session may type into or
// close it. The caller makes sure there isn't one already (boardOf).
func (ts *Tabs) OpenBoard(project string) (*Tab, error) {
	rec := asBoard(store.TabRecord{ID: newID(), ProjectID: project, Cwd: usableDir(paths.ProjectDir(project))})
	return ts.add(rec, "", false)
}

// boardOf is the id of project's board tab, open or waiting to be brought
// back, or "" when it has none.
func (ts *Tabs) boardOf(project string) string {
	return ts.tabOfKind("board", project)
}

// ensureBoardTab is the id of project's board tab, opened when it has none.
// Asks for one project are taken one at a time, so two never open two.
func (s *Server) ensureBoardTab(project string) (string, error) {
	if project == "" {
		return "", errNoBoardAtTop
	}
	s.boardTabMu.Lock()
	defer s.boardTabMu.Unlock()
	if id := s.tabs.boardOf(project); id != "" {
		return id, nil
	}
	tab, err := s.tabs.OpenBoard(project)
	if err != nil {
		return "", err
	}
	return tab.Record.ID, nil
}

// goToBoard moves window c to the board tab of the project m names, opening
// it when it isn't open, or only opens it with m's Stay. The top level and an
// archived project have none.
func (c *client) goToBoard(m protocol.Message) {
	if m.Project == "" {
		c.fail(m.ID, errNoBoardAtTop.Error())
		return
	}
	p, err := c.srv.project(m.Project)
	switch {
	case err != nil:
		c.fail(m.ID, err.Error())
		return
	case p.Archived:
		c.fail(m.ID, p.Name+" is archived, so its board can't be opened")
		return
	}
	tab, err := c.srv.ensureBoardTab(m.Project)
	if err != nil {
		c.fail(m.ID, "The board couldn't be opened: "+err.Error())
		return
	}
	c.goToOrStay(m, tab)
}
