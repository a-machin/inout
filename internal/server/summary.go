package server

// This file is what the server tells the windows for a project's summary: how
// far its own cards have got, which is next and what finished last. All of it is
// counted from the board and the forum as they were last read.

import (
	"cmp"
	"slices"

	"github.com/AaronMachin/inout/internal/protocol"
)

// maxFinished is how many finished things a project's summary can have.
const maxFinished = 3

// sumUp puts those in info. It does no I/O, as it's for a tabs message.
func (s *Server) sumUp(info *protocol.ProjectInfo) {
	s.factsMu.Lock()
	cards, posts := s.boardState[info.ID], s.forumState[info.ID]
	s.factsMu.Unlock()
	info.CardsDone, info.CardsDoing, info.CardsTodo, info.NextCard = cards.done, cards.doing, cards.todo, cards.next
	all := slices.Concat(cards.finished, posts.finished)
	slices.SortStableFunc(all, func(a, b protocol.Finished) int { return cmp.Compare(b.At, a.At) })
	info.Finished = all[:min(len(all), maxFinished)]
}
