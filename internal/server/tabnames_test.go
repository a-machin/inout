package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/store"
)

// A tab with no number (a main agent's, a forum's, a floating shell's) is
// called by its name in what InOut asks and refuses, and one with no name by
// its folder. Its id means nothing to the user.
func TestATabWithNoNumberIsCalledByItsName(t *testing.T) {
	srv, ts, ids, _, win := askServer(t)
	win.greetAsking()
	home, err := os.UserHomeDir()
	must(t, err)
	id := ids["agent"]
	if n := srv.numberOf(id); n == "" || srv.calledTab(id) != "tab "+n {
		t.Fatalf("one with the number %q is %q", n, srv.calledTab(id))
	}
	for _, c := range []struct{ name, called string }{
		{"kitchen", "kitchen"},
		{"", "~/egg-cup"},
	} {
		ts.update(id, func(r *store.TabRecord) bool {
			r.Name, r.Cwd, r.FloatShell = c.name, filepath.Join(home, "egg-cup"), true
			return true
		})
		r := ts.Get(id).Record
		says := func(what, got, want string) {
			t.Helper()
			if !strings.Contains(got, want) || strings.Contains(got, id) || strings.Contains(got, "\x00") {
				t.Errorf("%s says %q, want %q and no id", what, got, want)
			}
		}
		pid := aProgramApart(t)
		says("the refusal", srv.placeCaller(pid, id).Error(), "running in the tab "+c.called+",")
		q := answerApart(t, win, "n")
		says("the question's title", q.Name, "Is this program in the tab "+c.called+"?")
		says("the question", q.Text, "It says it runs in "+c.called+" at the top level, and")
		says("who asks", srv.whoAsks(ts.Get(id).Term.ProgramPID()), c.called)
		says("one of several", srv.whichTab(r), c.called)
		says("a tab that isn't the caller's", srv.mayTouchNow("close-tab", store.TabRecord{ID: "other"}, r).Error(), "the tab "+c.called+" ")
	}
	if got := srv.calledTab("gone"); got != "tab gone" {
		t.Errorf("one that isn't there is %q", got)
	}
}
