package server

import (
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A project's summary has its own cards and no other's, and what finished last
// of its cards and status posts, newest first.
func TestSumUp(t *testing.T) {
	s := &Server{
		boardState: map[string]boardState{
			"p": {todo: 2, doing: 1, done: 4, next: "Swap a meal", finished: []protocol.Finished{{Text: "Cards", At: 30}, {Text: "Old", At: 5}}},
			"q": {todo: 9},
		},
		forumState: map[string]forumState{"p": {finished: []protocol.Finished{{Text: "Post", At: 40}, {Text: "Older post", At: 20}}}},
	}
	info := protocol.ProjectInfo{ID: "p"}
	s.sumUp(&info)
	if info.CardsTodo != 2 || info.CardsDoing != 1 || info.CardsDone != 4 || info.NextCard != "Swap a meal" {
		t.Errorf("cards: %+v", info)
	}
	if f := info.Finished; len(f) != maxFinished || f[0].Text != "Post" || f[1].Text != "Cards" || f[2].Text != "Older post" {
		t.Errorf("finished: %+v", f)
	}
}
