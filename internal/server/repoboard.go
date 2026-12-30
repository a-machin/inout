package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// The board A sees is their repo's: the boards of all its projects, a lane
// each. The cards stay in each project's own board.json. This file is which
// projects those are, and which of them an op is about.

var errOnlyBoardLanes = errors.New("only the board itself asks for this")

// boardNotes is what the server remembers for the boards, in boards.json:
// the projects whose lanes are folded, and the repo each project was last
// known to be in. A project's repo is worked out from its open tabs, so
// without that one with none open would have no lane.
type boardNotes struct {
	Folded map[string]bool   `json:"folded"`
	Repos  map[string]string `json:"repos"`
}

// changeBoardNotes has change look at or change the notes, which are saved if
// it says it changed them. A file that can't be read is started again: what's
// in it is soon worked out or folded again.
func (s *Server) changeBoardNotes(change func(n *boardNotes) bool) error {
	s.boardNotesMu.Lock()
	defer s.boardNotesMu.Unlock()
	if s.boardNotes == nil {
		n := &boardNotes{}
		data, err := os.ReadFile(paths.BoardsFile())
		if err == nil {
			err = json.Unmarshal(data, n)
		}
		if err != nil && !os.IsNotExist(err) {
			log.Printf("server: can't read %s, so it is started again: %v", paths.BoardsFile(), err)
			n = &boardNotes{}
		}
		if n.Folded == nil {
			n.Folded = map[string]bool{}
		}
		if n.Repos == nil {
			n.Repos = map[string]string{}
		}
		s.boardNotes = n
	}
	if !change(s.boardNotes) {
		return nil
	}
	data, err := json.MarshalIndent(s.boardNotes, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteFile(paths.BoardsFile(), data)
}

// repoIsSure reports whether repo, which repoOfProject gave for p, is worth
// remembering: it was chosen, or an agent's session of p works in it. A shell
// that is only passing through a repo doesn't put the project there for good.
func repoIsSure(p work.Project, repo string, list []*Tab) bool {
	return repo == p.Home || repo == p.Repo || slices.ContainsFunc(list, func(t *Tab) bool {
		r := t.Record
		return r.ProjectID == p.ID && (r.Kind == "claude" || r.Kind == agentKind) && r.InBar() && t.RepoGit && r.Repo == repo
	})
}

// forgetBoardRepo has the board work out project's repo afresh, for when A
// takes back the one they chose.
func (s *Server) forgetBoardRepo(project string) {
	err := s.changeBoardNotes(func(n *boardNotes) bool {
		_, had := n.Repos[project]
		delete(n.Repos, project)
		return had
	})
	if err != nil {
		log.Printf("server: can't save %s: %v", paths.BoardsFile(), err)
	}
}

// boardRepos is each project's repo: the one chosen or that its sessions work
// in, else the one it was last known to be in, else what any tab of it says
// (see repoOfProject). One in none isn't in it.
func (s *Server) boardRepos(projects []work.Project) map[string]string {
	list := s.tabs.List()
	repos, sure := map[string]string{}, map[string]string{}
	for _, p := range projects {
		if repo := repoOfProject(p, list); repo != "" {
			repos[p.ID] = repo
			if repoIsSure(p, repo, list) {
				sure[p.ID] = repo
			}
		}
	}
	err := s.changeBoardNotes(func(n *boardNotes) bool {
		was := maps.Clone(n.Repos)
		maps.Copy(n.Repos, sure)
		for _, p := range projects {
			if repo := n.Repos[p.ID]; repo != "" {
				repos[p.ID] = repo
			}
		}
		return !maps.Equal(was, n.Repos)
	})
	if err != nil {
		log.Printf("server: can't save %s: %v", paths.BoardsFile(), err)
	}
	s.factsMu.Lock()
	changed := !maps.Equal(s.boardRepo, repos)
	s.boardRepo = repos
	s.factsMu.Unlock()
	if changed {
		s.resendTabs() // the counts are the repo's
	}
	return maps.Clone(repos)
}

// repoBoardFacts gives how many cards the board of a project has to do and
// doing: those of every one of projects in its repo that isn't archived, or
// its own when it is in none. It goes by what was last read, with no I/O.
func (s *Server) repoBoardFacts(projects []work.Project) func(project string) (todo, doing int) {
	s.factsMu.Lock()
	repos := maps.Clone(s.boardRepo)
	s.factsMu.Unlock()
	sums := map[string][2]int{}
	for _, p := range projects {
		if repo := repos[p.ID]; repo != "" && !p.Archived {
			todo, doing := s.boardFacts(p.ID)
			sums[repo] = [2]int{sums[repo][0] + todo, sums[repo][1] + doing}
		}
	}
	return func(project string) (int, int) {
		if repo := repos[project]; repo != "" {
			return sums[repo][0], sums[repo][1]
		}
		return s.boardFacts(project)
	}
}

// boardProjects is the projects whose cards are on project's board: all of
// its repo's, the home first, those that are archived apart. A project in no
// repo has a board of its own, and so has one the store doesn't list.
func (s *Server) boardProjects(project string) (live, archived []work.Project) {
	var all []work.Project
	if s.work != nil {
		all = s.work.List()
	}
	i := slices.IndexFunc(all, func(p work.Project) bool { return p.ID == project })
	if i < 0 {
		return []work.Project{{ID: project, Name: project}}, nil
	}
	repos := s.boardRepos(all)
	repo := repos[project]
	if repo == "" {
		return []work.Project{all[i]}, nil
	}
	for _, p := range all {
		switch {
		case repos[p.ID] != repo:
		case p.Archived && p.ID != project:
			archived = append(archived, p)
		case p.Home == repo:
			live = slices.Insert(live, 0, p)
		default:
			live = append(live, p)
		}
	}
	return live, archived
}

// lane is project p's lane, with the cards that match.
func (s *Server) lane(p work.Project, search, column string) board.Lane {
	l := board.Lane{Project: p.ID, Name: p.Name, Home: p.Home != "", Archived: p.Archived, Cards: []board.Card{}}
	b, err := s.boardFor(p.ID)
	if err == nil {
		var cards []board.Card
		if cards, err = b.List(search, column); len(cards) > 0 {
			l.Cards = cards
		}
	}
	if err != nil {
		l.Err = err.Error()
	}
	for i, c := range l.Cards {
		l.Cards[i].Waiting = s.isHeld(p.ID, c)
	}
	return l
}

// boardLanes is project's board with the cards that match: the home's lane
// first, then the project whose cards changed last (whichever of them
// match). Archived projects with cards to do or doing are counted, and with
// archived are lanes at the end too.
func (s *Server) boardLanes(project, search, column string, archived bool) board.Lanes {
	live, old := s.boardProjects(project)
	out := board.Lanes{From: project}
	last := map[string]int64{}
	for _, p := range live {
		l := s.lane(p, search, column)
		out.Lanes = append(out.Lanes, l)
		last[p.ID] = board.LastChange(l.Cards)
		if search != "" || column != "" {
			last[p.ID] = board.LastChange(s.lane(p, "", "").Cards)
		}
	}
	slices.SortStableFunc(out.Lanes, func(a, b board.Lane) int {
		switch {
		case a.Home != b.Home:
			if a.Home {
				return -1
			}
			return 1
		case last[a.Project] != last[b.Project]:
			if last[a.Project] > last[b.Project] {
				return -1
			}
			return 1
		}
		return 0
	})
	for _, p := range old {
		s.refreshBoardFacts(p.ID, false)
		todo, doing := s.boardFacts(p.ID)
		if todo+doing == 0 {
			continue
		}
		out.Archived++
		out.Unfinished += todo + doing
		if archived {
			out.Lanes = append(out.Lanes, s.lane(p, search, column))
		}
	}
	return out
}

// whatTheyDo puts in each lane which of the sessions on its cards in progress
// are working or need A.
func (s *Server) whatTheyDo(lanes []board.Lane) {
	states := map[string]string{}
	for _, t := range s.tabs.List() {
		r := t.Record
		if r.Key == "" || r.ProjectID == "" {
			continue
		}
		c := doing(r)
		if c == nil {
			continue
		}
		switch state, _ := c.Shows(); state {
		case claude.Working:
			states[board.Ref(r.ProjectID, r.Key)] = board.OnWorking
		case claude.NeedsYou, claude.Error:
			states[board.Ref(r.ProjectID, r.Key)] = board.OnNeedsYou
		}
	}
	for i := range lanes {
		l := &lanes[i]
		for _, c := range l.Cards {
			if c.Column != board.Doing || c.On == "" {
				continue
			}
			who := c.On
			if !strings.Contains(who, "/") { // one of another project has its name already
				who = board.Ref(l.Project, who)
			}
			if state := states[who]; state != "" {
				if l.Now == nil {
					l.Now = map[string]string{}
				}
				l.Now[c.On] = state
			}
		}
	}
}

// isBoardTab reports whether an op from tab caller, speaking for r, is the
// board's own: A's, that is, and not a float's over it.
func isBoardTab(caller string, r store.TabRecord) bool { return r.Kind == "board" && r.ID == caller }

// boardTarget is the project and the card an op from r is about: ref is "b1"
// or "<project>/b1", and named a project by id or name. With neither it is the caller's own project, never another's that
// has a card of the same id. Only a project of the same repo can be named,
// or by the harness, which has to name one, any project. An archived one can
// be named only with old set.
func (s *Server) boardTarget(r store.TabRecord, named, ref string, old bool) (project, id string, err error) {
	of, id := board.SplitRef(ref)
	project = r.ProjectID
	for _, name := range []string{of, strings.TrimSpace(named)} {
		if name == "" {
			continue
		}
		p, err := s.boardNamed(r, name, old)
		if err != nil {
			return "", "", err
		}
		if of != "" && project != p && name != of {
			return "", "", fmt.Errorf("card %s isn't one of project %s", ref, name)
		}
		project = p
	}
	if project == "" {
		return "", "", errNameTheProject
	}
	return project, id, nil
}

// boardNamed is the id of the project name says, by id or else by name, among
// those boardTarget allows.
func (s *Server) boardNamed(r store.TabRecord, name string, old bool) (string, error) {
	if name != "" && name == r.ProjectID {
		return name, nil
	}
	var live, archived []work.Project
	of, how := "of this repo ", "board_list with repo true gives them"
	if r.ProjectID != "" {
		live, archived = s.boardProjects(r.ProjectID)
	} else if of, how = "", "projects_list gives them"; s.work != nil {
		for _, p := range s.work.List() {
			if p.Archived {
				archived = append(archived, p)
			} else {
				live = append(live, p)
			}
		}
	}
	if old {
		live = append(live, archived...)
	}
	for _, same := range []func(p work.Project) bool{
		func(p work.Project) bool { return p.ID == name },
		func(p work.Project) bool { return strings.EqualFold(p.Name, name) },
	} {
		var found []work.Project
		for _, p := range live {
			if same(p) && (len(found) == 0 || !p.Archived) { // an open one before an archived
				found = append(found, p)
			}
		}
		if len(found) > 1 {
			return "", fmt.Errorf("more than one project %sis called %q, so give its id", of, name)
		}
		if len(found) == 1 {
			return found[0].ID, nil
		}
	}
	return "", fmt.Errorf("no open project %sis called %q (%s)", of, name, how)
}

// registerLaneCalls adds the ops only the board tab uses, and board-move.
func (s *Server) registerLaneCalls() {
	fromBoard := func(op, caller string, raw json.RawMessage, a any, refusal error) (store.TabRecord, error) {
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, a); err != nil {
				return store.TabRecord{}, err
			}
		}
		r, err := s.projectCaller(op, caller)
		if err == nil && !isBoardTab(caller, r) {
			err = refusal
		}
		return r, err
	}
	s.calls["board-lanes"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Archived bool `json:"archived"`
		}
		r, err := fromBoard("board-lanes", caller, raw, &a, errOnlyBoardLanes)
		if err != nil {
			return nil, err
		}
		out := s.boardLanes(r.ProjectID, "", "", a.Archived)
		for i, l := range out.Lanes {
			if l.Home {
				out.Lanes[i].Name = s.projectLabel(l.Project)
			}
		}
		s.whatTheyDo(out.Lanes)
		s.changeBoardNotes(func(n *boardNotes) bool {
			for i, l := range out.Lanes {
				out.Lanes[i].Folded = n.Folded[l.Project]
			}
			return false
		})
		return out, nil
	}
	s.calls["board-fold"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Project string `json:"project"`
			Folded  bool   `json:"folded"`
		}
		r, err := fromBoard("board-fold", caller, raw, &a, errOnlyBoardLanes)
		if err != nil {
			return nil, err
		}
		project, _, err := s.boardTarget(r, a.Project, "", true)
		if err != nil {
			return nil, err
		}
		return nil, s.changeBoardNotes(func(n *boardNotes) bool {
			if n.Folded[project] == a.Folded {
				return false
			}
			if n.Folded[project] = a.Folded; !a.Folded {
				delete(n.Folded, project)
			}
			return true
		})
	}
	s.calls["board-move"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			ID      string `json:"id"`
			From    string `json:"from"` // the project it's in, unless ID says
			Project string `json:"project"`
			Column  string `json:"column"`
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
		}
		r, err := s.boardCaller("board-move", caller)
		if err != nil {
			return nil, err
		}
		from, id, err := s.boardTarget(r, a.From, a.ID, isBoardTab(caller, r))
		if err != nil {
			return nil, err
		}
		dest, err := s.boardNamed(r, strings.TrimSpace(a.Project), false)
		if err != nil {
			return nil, err
		}
		b, err := s.boardFor(from)
		if err != nil {
			return nil, err
		}
		to, err := s.boardFor(dest)
		if err != nil {
			return nil, err
		}
		mover := "" // the user's own moves on the board put nobody on it
		if !isBoardTab(caller, r) {
			who, err := boardActor(caller, r, dest)
			if err != nil {
				return nil, err
			}
			mover = who.Key
		}
		card, err := b.MoveTo(to, id, from, a.Column, mover, s.itsCard(caller, r), s.clock())
		if err != nil {
			return nil, err
		}
		s.dropHeld(from, id)
		s.boardChanged(from)
		s.boardChanged(dest)
		return struct {
			board.Card
			Undo string `json:"undo"`
		}{card, fmt.Sprintf("board_update with id %s and moveTo %s moves it back, with a new id", board.Ref(dest, card.ID), from)}, nil
	}
}
