package server

// These tests join a window to a server, with real shells, and have
// something else move the window, or end what A types in, mid-sentence.

import (
	"slices"
	"testing"
	"time"
)

// A goto while A types in the floating space goes to its tab under it, and
// the two agree on both.
func TestAGotoUnderAFloatAIsTypingIn(t *testing.T) {
	j := join(t, false)
	j.put(false)
	j.ctrl('\\')
	float := j.opened()
	j.typed("zq")
	j.goTo(j.ids["b1"])
	j.typed("zq")
	want := standing{tab: j.ids["b1"], project: "pb", float: float}
	if w, s := j.agree(); w != want || s != want {
		t.Fatalf("the window is at %+v, the server at %+v, want %+v", w, s, want)
	}
	eventually(t, 5*time.Second, "what A typed to show", func() bool { return len(j.typedInto("zqzq")) > 0 })
	if in := j.typedInto("zq"); !slices.Equal(in, []string{float}) {
		t.Errorf("what A typed is in %v, want only %s", in, float)
	}
	j.ctrl('\\')
	want.float = ""
	if w, s := j.agree(); w != want || s != want {
		t.Fatalf("once it's hidden the window is at %+v, the server at %+v, want %+v", w, s, want)
	}
	j.tidy()
}
