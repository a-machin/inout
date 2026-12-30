package server

import (
	"errors"
	"slices"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/work"
)

// A repo's board tab is where A works the cards of its projects: a tab of
// kind "board" running `inout board <project id>`, pinned in a project's bar
// right after the forum. There is one per repo, or per project that is in
// none, and it moves to the project it is opened from. Unlike the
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
	rec.MovesItself = true
	return rec
}

// OpenBoard starts project's board tab, in the project's folder, at its
// root with no parent, opened by nobody, so no session may type into or
// close it. The caller makes sure there isn't one already (boardOf).
func (ts *Tabs) OpenBoard(project string) (*Tab, error) {
	rec := asBoard(store.TabRecord{ID: newID(), ProjectID: project, Cwd: usableDir(paths.ProjectDir(project))})
	return ts.add(rec, "", false)
}

// boardTabsOf is the board tabs in the projects of project's repo, open or
// waiting to be brought back, by Order.
func (s *Server) boardTabsOf(project string) []store.TabRecord {
	live, archived := s.boardProjects(project)
	var out []store.TabRecord
	for _, r := range s.tabs.boardTabs() {
		if slices.ContainsFunc(append(live, archived...), func(p work.Project) bool { return p.ID == r.ProjectID }) {
			out = append(out, r)
		}
	}
	return out
}

// boardTabs is every board tab that isn't closing, open or waiting to be
// brought back, by Order.
func (ts *Tabs) boardTabs() []store.TabRecord {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	var out []store.TabRecord
	for _, e := range ts.tabs {
		if r := e.tab.Record; r.Kind == "board" && !e.hungUp {
			out = append(out, r)
		}
	}
	for _, r := range ts.pending {
		if r.Kind == "board" && !r.Closing {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, byOrder)
	return out
}

// tidyBoardTabs closes all but one of a repo's board tabs, leaving any that a
// window shows: tabs saved when each project had its own, or a project with
// one that has joined the repo.
func (s *Server) tidyBoardTabs() {
	s.boardTabMu.Lock()
	defer s.boardTabMu.Unlock()
	tabs := s.tabs.boardTabs()
	if len(tabs) < 2 {
		return
	}
	done := map[string]bool{}
	for _, r := range tabs {
		if done[r.ID] {
			continue
		}
		same := s.boardTabsOf(r.ProjectID)
		keep := max(slices.IndexFunc(same, func(r store.TabRecord) bool { return s.shownInWindow(r.ID) }), 0)
		for i, x := range same {
			done[x.ID] = true
			if i != keep && !s.shownInWindow(x.ID) {
				go s.tabs.Close(x.ID) // it writes to the holder, which may be stuck
			}
		}
	}
}

// ensureBoardTab is the id of the board tab of project's repo, opened when it
// has none, and in project once this returns. Any others the repo has are
// closed. Asks are taken one at a time, so two never open two.
func (s *Server) ensureBoardTab(project string) (string, error) {
	return s.ensureBoardIn(project, "")
}

// ensureBoardIn is ensureBoardTab for a window that has board tab on in a pane:
// that's the one of the repo's that stays, if it's still open.
func (s *Server) ensureBoardIn(project, on string) (string, error) {
	if project == "" {
		return "", errNoBoardAtTop
	}
	s.boardTabMu.Lock()
	defer s.boardTabMu.Unlock()
	if tabs := s.boardTabsOf(project); len(tabs) > 0 {
		keep := slices.IndexFunc(tabs, func(r store.TabRecord) bool { return r.ID == on })
		if keep < 0 {
			keep = max(slices.IndexFunc(tabs, func(r store.TabRecord) bool { return r.ProjectID == project }), 0)
		}
		for i, r := range tabs {
			if i != keep {
				go s.tabs.Close(r.ID)
			}
		}
		s.tabs.moveBoard(tabs[keep].ID, project)
		return tabs[keep].ID, nil
	}
	tab, err := s.tabs.OpenBoard(project)
	if err != nil {
		return "", err
	}
	if s.tabs.inArchived(project) {
		s.tabs.Close(tab.Record.ID) // archived while it started, so nothing else closes it
		return "", errArchivedMeanwhile
	}
	return tab.Record.ID, nil
}

// moveBoard puts board tab id, on its own, in project, and has what it is run
// as say so.
func (ts *Tabs) moveBoard(id, project string) {
	move := func(r *store.TabRecord) bool {
		if r.ProjectID == project {
			return false
		}
		r.ProjectID, r.Argv = project, boardArgv(project)
		return true
	}
	ts.mu.Lock()
	r, waiting := ts.pending[id]
	if waiting = waiting && ts.tabs[id] == nil; waiting && move(&r) {
		ts.pending[id] = r
	}
	ts.mu.Unlock()
	if waiting {
		ts.events.push(Event{EventChanged, id})
		ts.markDirty()
		return
	}
	ts.update(id, move)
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
	tab, err := c.srv.ensureBoardIn(m.Project, m.Tab)
	if err != nil {
		c.fail(m.ID, "The board couldn't be opened: "+err.Error())
		return
	}
	c.goToOrStay(m, tab)
}
