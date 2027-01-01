package boardview

import (
	"testing"

	"github.com/AaronMachin/inout/internal/board"
)

func TestCleanSaysWhatWasHidden(t *testing.T) {
	if got := clean("hello\U000e0072\U000e0075"); got != "hello (2 hidden characters taken out)" {
		t.Errorf("%+q", got)
	}
}

// A title opens as it is, and one that isn't touched isn't changed.
func TestATitleOpensAsItWasTyped(t *testing.T) {
	const typed = "\u8cb7\u3044\u7269\u3000\u30ea\u30b9\u30c8 a  b \u05d0\u200f(1)"
	was := board.Text{Title: typed}
	e := &editor{ref: "p/b1"}
	(&Model{}).begin(e, was)
	e.from(was)
	if e.changed() || e.text().Title != typed {
		t.Errorf("it opens as %+q, changed %v", e.text().Title, e.changed())
	}
}
