package work

import (
	"slices"
	"testing"
)

func TestConversation(t *testing.T) {
	posts := []Post{{ID: "p1"}, {ID: "p2", ReplyTo: "p1"}, {ID: "p3"}, {ID: "p4", ReplyTo: "p2"},
		{ID: "p5", ReplyTo: "p5"}, {ID: "p6", ReplyTo: "p9"}, {ID: "p7", ReplyTo: "gone"}, {ID: "p9", ReplyTo: "p6"}}
	if got, want := Roots(posts), []int{0, 0, 2, 0, 4, 5, 6, 5}; !slices.Equal(got, want) {
		t.Errorf("roots %v, want %v", got, want)
	}
	for id, want := range map[string]int{"p1": 3, "p4": 3, "p3": 1, "p6": 2, "nope": 0} {
		if got := Conversation(posts, id); len(got) != want {
			t.Errorf("%s: %d posts, want %d", id, len(got), want)
		}
	}
}
