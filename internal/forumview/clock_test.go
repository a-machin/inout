package forumview

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/timetext"
	"github.com/AaronMachin/inout/internal/work"
)

// A change to the clock setting shows in an open forum at its next look for
// posts, in the list and in an open post.
func TestTheClockSettingChangesAnOpenForum(t *testing.T) {
	t.Cleanup(func() { timetext.Use("24h") })
	setting := "24h"
	m := view(t, &fakeServer{posts: []work.Post{{ID: "p1", At: at(9, 5), From: work.From{Key: "1B1"}, Kind: "status", Text: "Done.\n\nAll of it."}}}, 100, 30)
	m.Clock = func() string { return setting }
	shows := func(want string) {
		t.Helper()
		m.Update(tickMsg{})
		if got := m.View().Content; !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	shows("09:05")
	setting = "12h"
	shows("9:05am")
	m.show("p1")
	shows("9:05am")
	setting = "24h"
	shows("09:05")
}
