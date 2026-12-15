package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// errOnlyBoardDeletes is why a delete from anywhere but the board tab is
// refused.
var errOnlyBoardDeletes = errors.New("Only A can delete cards, from the board.")

// boardState is a project's card counts as a tabs message says them, with
// the file's time and size when they were read, so the file is read again
// only when either changes.
type boardState struct {
	todo, doing int
	mod         time.Time
	size        int64
}

// boardFor is project's board, opened the first time it is asked for, so
// one lock covers every card written to it.
func (s *Server) boardFor(project string) (*board.Board, error) {
	if project == "" {
		return nil, errors.New("no project given")
	}
	s.boardMu.Lock()
	defer s.boardMu.Unlock()
	if b := s.boards[project]; b != nil {
		return b, nil
	}
	b, err := board.Open(paths.ProjectDir(project))
	if err != nil {
		return nil, err
	}
	s.boards[project] = b
	return b, nil
}

// boardFile is the file project's board is kept in.
func boardFile(project string) string {
	return filepath.Join(paths.ProjectDir(project), "board.json")
}

// boardFacts is how many cards project's board has to do and doing, as last
// read by refreshBoardFacts. It does no I/O, so a tabs message can ask for it.
func (s *Server) boardFacts(project string) (todo, doing int) {
	s.factsMu.Lock()
	defer s.factsMu.Unlock()
	st := s.boardState[project]
	return st.todo, st.doing
}

// refreshBoardFacts reads project's board again when its file's time or
// size has changed (a card from another process, say), or when force is
// set, and reports whether its counts are now different.
func (s *Server) refreshBoardFacts(project string, force bool) bool {
	b, err := s.boardFor(project)
	if err != nil {
		return false
	}
	var next boardState
	switch fi, err := os.Stat(boardFile(project)); {
	case err == nil:
		next.mod, next.size = fi.ModTime(), fi.Size()
	case !os.IsNotExist(err):
		return false
	}
	s.factsMu.Lock()
	old, known := s.boardState[project]
	s.factsMu.Unlock()
	if !force && known && old.mod.Equal(next.mod) && old.size == next.size {
		return false
	}
	next.todo, next.doing, _ = b.Counts()
	s.factsMu.Lock()
	s.boardState[project] = next
	s.factsMu.Unlock()
	return old.todo != next.todo || old.doing != next.doing
}

// boardChanged re-reads project's counts after a change to its board and
// sends the windows the tab list when they differ.
func (s *Server) boardChanged(project string) {
	if s.refreshBoardFacts(project, true) {
		s.resendTabs()
	}
}

// boardActor is who a board op from tab caller, speaking for r (see
// projectCaller), is: the key a card it adds comes from, and its row. The
// board tab's program is A's, so it acts as A, with no tab. Nothing else
// acts as A: a float over the board tab isn't the board, and a tab with A's
// key is refused.
func boardActor(caller string, r store.TabRecord) (board.From, error) {
	if r.Kind == "board" {
		if r.ID != caller {
			return board.From{}, errors.New("only the board itself acts from the board tab")
		}
		return board.From{Key: aKey}, nil
	}
	if strings.EqualFold(r.Key, aKey) {
		return board.From{}, errors.New("only A acts as A")
	}
	return board.From{Tab: r.ID, Key: r.Key, Title: r.Title}, nil
}

// boardArgs is what the board ops are sent. A nil field wasn't sent.
type boardArgs struct {
	ID     string  `json:"id"`
	Title  *string `json:"title"`
	Notes  *string `json:"notes"`
	Column *string `json:"column"`
	Take   *bool   `json:"take"`
	Search string  `json:"search"`
}

func (s *Server) registerBoardCalls() {
	// start decodes a board op's arguments and finds its project's board
	// and who is calling.
	start := func(op, caller string, raw json.RawMessage) (a boardArgs, b *board.Board, r store.TabRecord, err error) {
		if len(raw) > 0 {
			if err = json.Unmarshal(raw, &a); err != nil {
				return
			}
		}
		if r, err = s.projectCaller(op, caller); err != nil {
			return
		}
		b, err = s.boardFor(r.ProjectID)
		return
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	s.calls["board-add"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, r, err := start("board-add", caller, raw)
		if err != nil {
			return nil, err
		}
		from, err := boardActor(caller, r)
		if err != nil {
			return nil, err
		}
		c := board.Card{Title: str(a.Title), Notes: str(a.Notes), Column: str(a.Column), By: from}
		if c.Column == board.Doing {
			c.On = from.Key
		}
		card, err := b.Add(c, s.clock())
		if err != nil {
			return nil, err
		}
		s.boardChanged(r.ProjectID)
		return card, nil
	}
	s.calls["board-list"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, _, err := start("board-list", caller, raw)
		if err != nil {
			return nil, err
		}
		cards, err := b.List(a.Search, str(a.Column))
		if err != nil {
			return nil, err
		}
		if cards == nil {
			cards = []board.Card{}
		}
		return cards, nil
	}
	s.calls["board-update"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, r, err := start("board-update", caller, raw)
		if err != nil {
			return nil, err
		}
		who, err := boardActor(caller, r)
		if err != nil {
			return nil, err
		}
		ch := board.Change{Column: a.Column, Title: a.Title, Notes: a.Notes}
		switch {
		case a.Take != nil && *a.Take:
			ch.On = &who.Key
		case a.Take != nil:
			none := ""
			ch.On = &none
		case a.Column != nil && *a.Column == board.Doing:
			// Moved to doing with nobody on it: the mover is on it.
			cards, err := b.List("", "")
			if err != nil {
				return nil, err
			}
			for _, c := range cards {
				if c.ID == a.ID && c.On == "" {
					ch.On = &who.Key
				}
			}
		}
		card, err := b.Update(a.ID, ch, s.clock())
		if err != nil {
			return nil, err
		}
		s.boardChanged(r.ProjectID)
		return card, nil
	}
	s.calls["board-delete"] = func(caller string, raw json.RawMessage) (any, error) {
		a, b, r, err := start("board-delete", caller, raw)
		if err != nil {
			return nil, err
		}
		if r.Kind != "board" || r.ID != caller {
			return nil, errOnlyBoardDeletes
		}
		if err := b.Delete(a.ID); err != nil {
			return nil, err
		}
		s.boardChanged(r.ProjectID)
		return nil, nil
	}
}
