package server

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/acts"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// A tab with no number (a main agent's, a forum's, a floating shell's) is
// called by its name in what InOut asks and refuses, and a shell nobody has
// named by its folder. Its id means nothing to the user.
func TestATabWithNoNumberIsCalledByItsName(t *testing.T) {
	srv, ts, ids, _, win := askServer(t)
	win.greetAsking()
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	id := ids["agent"]
	if n := srv.numberOf(id); n == "" || srv.calledTab(id) != "tab "+n {
		t.Fatalf("one with the number %q is %q", n, srv.calledTab(id))
	}
	cwd, err := filepath.EvalSymlinks(ts.Get(id).Record.Cwd)
	must(t, err)
	t.Setenv("HOME", filepath.Dir(cwd))
	for _, c := range []struct {
		name    string
		renamed bool
		called  string
	}{
		{"kitchen", true, "kitchen"},
		{"zsh", false, "~/" + filepath.Base(cwd)}, // named after its program
	} {
		ts.update(id, func(r *store.TabRecord) bool {
			r.Name, r.Renamed, r.Kind, r.Cwd, r.FloatShell = c.name, c.renamed, "shell", cwd, true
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
		says("the refusal", srv.placeCaller(pid, id, "forum-read").Error(), "running in the tab "+c.called+",")
		q := answerApart(t, win, "n")
		says("the question's title", q.Name, "Let a program use InOut as the session "+c.called+"?")
		says("the question", q.Text, "It says it's part of "+c.called+" at the top level, and")
		says("who asks", srv.whoAsks(ts.Get(id).Term.ProgramPID()), c.called)
		says("one of several", srv.whichTab(r), c.called)
		says("a tab that isn't the caller's", srv.mayTouchNow("close-tab", store.TabRecord{ID: "other"}, r).Error(), "the tab "+c.called+" ")
		ts.update(id, func(r *store.TabRecord) bool { r.ProjectID = p.ID; return true })
		withState(ts, id, "s1", claude.Working)
		says("what holds up archiving", strings.Join(srv.closeBlocked(p.ID, "", false), ", "), c.called+" ")
		ts.update(id, func(r *store.TabRecord) bool { r.ProjectID, r.Claude = "", nil; return true })
	}
	if got := srv.calledTab("gone"); got != "tab gone" {
		t.Errorf("one that isn't there is %q", got)
	}
}

// The agent is given the id of a tab it opened, to use in its next call. The
// user, who is told of it in the window, isn't.
func TestTheWindowIsntToldATabsID(t *testing.T) {
	srv, _, ids, _, win := askServer(t)
	win.greetAsking()
	said, why := opCall(t, srv, "act", ids["harness"], actArgs{"action": acts.FloatShell})
	if why != "" || !strings.Contains(said, ", as tab ") {
		t.Fatalf("the agent is told %q, %q", said, why)
	}
	m := win.next("the notice", func(m protocol.Message) bool {
		return m.Type == protocol.TypeInfo && strings.Contains(m.Text, "started a shell in")
	})
	if !strings.HasSuffix(m.Text, "started a shell in the global float") {
		t.Errorf("the user is told %q", m.Text)
	}
}
