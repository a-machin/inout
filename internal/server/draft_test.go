package server

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// What A has half typed in the forum or on a card is still there after the
// same tab goes from a float, which is smaller, to the main area and back: it's
// one program, and nothing closes it or starts it again on the way. No float
// of the window's shows these two tabs yet, so the shows here are sent as one
// would send them.
func TestDraftSurvivesMovingBetweenFloatAndMainArea(t *testing.T) {
	for _, c := range []struct{ kind, first, draft string }{
		{protocol.TypeForum, "", "half a post"}, {protocol.TypeBoard, "a", "half a card"},
	} {
		t.Run(c.kind, func(t *testing.T) {
			srv, ts, ids, w := projectWindow(t)
			ln, err := listen(paths.Socket()) // which the two read their posts and cards through
			if err != nil {
				t.Fatal(err)
			}
			srv.wg.Add(1)
			go srv.accept(ln)
			t.Cleanup(func() { ln.Close() })
			w.show(ids["a2"], 120, 40, ids["a2"])
			w.inProjectNow("sd-616")
			w.send(protocol.Message{Type: c.kind, ID: "ask", Project: "sd-616", Stay: true})
			id := w.stayedFor("ask").Tab
			tab := ts.Get(id)
			pid := tab.Term.ProgramPID()
			t.Cleanup(func() {
				if t.Failed() {
					t.Logf("it shows %q", lastLines(tab.Term, 60))
				}
			})
			shows := func(when, want string) {
				t.Helper()
				eventually(t, 10*time.Second, when+" the "+c.kind+" to show "+want, func() bool {
					return strings.Contains(lastLines(tab.Term, 60), want)
				})
			}
			float := func() {
				w.send(protocol.Message{Type: protocol.TypeShow, Focused: id,
					Shown: []protocol.ShownTab{{Tab: ids["a2"], Cols: 120, Rows: 40}, {Tab: id, Cols: 90, Rows: 30}}})
			}
			float()
			shows("at first", map[string]string{protocol.TypeForum: "No posts yet", protocol.TypeBoard: "TODO 0"}[c.kind])
			w.typeText(id, c.first+c.draft)
			shows("in the float", c.draft)
			w.show(id, 120, 40, id)
			w.typeText(id, " more")
			shows("in the main area", c.draft+" more")
			float()
			w.typeText(id, "!")
			shows("back in the float", c.draft+" more!")
			if now := tab.Term.ProgramPID(); now != pid || pid == 0 {
				t.Errorf("its program was %d and is %d", pid, now)
			}
		})
	}
}
