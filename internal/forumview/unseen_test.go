package forumview

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/work"
)

func TestCleanSaysWhatWasHidden(t *testing.T) {
	if got := clean("hello\U000e0072\U000e0075"); got != "hello (2 hidden characters taken out)" {
		t.Errorf("%+q", got)
	}
}

// The list has only a post's first sentence, and still says what the rest hid.
func TestAPostsLineSaysWhatWasHidden(t *testing.T) {
	m := view(t, &fakeServer{posts: []work.Post{{ID: "p1", At: at(9, 0), Kind: "note", Text: "The build passed on every machine. More\u200b here.", From: work.From{Key: "1A\u200b"}}}}, 160, 20)
	if got := plain(m); !strings.Contains(got, "The build passed on every machine. (1 hidden character taken out)") {
		t.Errorf("the list is\n%s", got)
	}
}
