package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// sendsEnter sends text to tab id for caller and gives why Enter was left out,
// "" when it was pressed.
func sendsEnter(t *testing.T, srv *Server, caller, id string) string {
	t.Helper()
	said, fail := opCall(t, srv, "send-tab", caller, map[string]any{"id": id, "text": "hi", "enter": true})
	srv.drafting(id, false)
	if fail != "" {
		return fail
	}
	return strings.TrimPrefix(said, "ok")
}

// An agent in a shell that takes back what it said, as Codex does while an
// editor has the terminal, is still an agent InOut can't see into.
func TestAnAgentInAShellThatClearsItsState(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	talker(t, dir, "codex", true)
	withSession(ts, ids["caller"], "sess-1")
	id, _ := startID(t, srv, "new-tab", ids["caller"], map[string]any{"kind": "shell"})
	tab := ts.Get(id)
	tab.Term.Paste("codex\r")
	ready(t, ts, id)
	signals(t, dir, id, "state=idle:app=Codex")
	saidIs(t, ts, id, true, "")
	if why := sendsEnter(t, srv, ids["caller"], id); why != "" {
		t.Errorf("idle: %s", why)
	}
	signals(t, dir, id, "state=clear")
	saidIs(t, ts, id, false, "")
	if why := sendsEnter(t, srv, ids["caller"], id); !strings.Contains(why, "can't see what the program there is doing") {
		t.Errorf("cleared: %q", why)
	}
}

// An agent that only says when it has finished has said nothing of what was
// sent since, however long ago that was.
func TestAReportFromBeforeEnterIsOld(t *testing.T) {
	srv, ts, ids, _, id := talking(t, true)
	report := func(state string) {
		t.Helper()
		_, err := ts.Report(id, reportArgs{State: state})
		must(t, err)
	}
	report("done")
	if why := sendsEnter(t, srv, ids["caller"], id); why != "" {
		t.Fatalf("done: %s", why)
	}
	ts.mu.Lock()
	e := ts.tabs[id]
	e.tab.Entered, e.report.at = e.tab.Entered.Add(-time.Hour), e.report.at.Add(-time.Hour)
	e.sayLocked()
	ts.mu.Unlock()
	if why := sendsEnter(t, srv, ids["caller"], id); !strings.Contains(why, "hasn't said what it's doing since it was last sent something") {
		t.Errorf("an hour on: %q", why)
	}
	report("done")
	if why := sendsEnter(t, srv, ids["caller"], id); why != "" {
		t.Errorf("done again: %s", why)
	}
}

// Codex goes from done to idle when it takes the result as seen, which says
// nothing of what was just sent to it.
func TestIdleRightAfterEnterIsNoAnswer(t *testing.T) {
	srv, ts, ids, dir, id := talking(t, true)
	signals(t, dir, id, "state=working", "state=done")
	saidIs(t, ts, id, true, claude.Done)
	if why := sendsEnter(t, srv, ids["caller"], id); why != "" {
		t.Fatalf("done: %s", why)
	}
	signals(t, dir, id, "state=idle")
	saidIs(t, ts, id, true, "")
	ts.mu.Lock()
	e := ts.tabs[id]
	e.tab.Entered = e.tab.Record.Said.At.Add(-time.Millisecond) // however slow this machine is
	since := time.Since(e.tab.Entered)
	ts.mu.Unlock()
	if since > caughtUp/2 {
		t.Skip("too slow to tell")
	}
	if why := sendsEnter(t, srv, ids["caller"], id); !strings.Contains(why, "a moment ago") {
		t.Errorf("idle at once: %q", why)
	}
	signals(t, dir, id, "state=working", "state=done")
	saidIs(t, ts, id, true, claude.Done)
	if why := sendsEnter(t, srv, ids["caller"], id); why != "" {
		t.Errorf("a whole turn since: %s", why)
	}
}

// Work an agent left running shows as a Claude's does, and it can ask something.
func TestAnotherAgentsBackgroundWork(t *testing.T) {
	srv, ts, ids, dir, id := talking(t, true)
	news := newsOf(ts)
	signals(t, dir, id, "state=working", "id=a:state=working", "state=done")
	eventually(t, 5*time.Second, "the background work", func() bool {
		l := listedState(t, srv, ids["caller"], id)
		return l.State == "working" && l.Background == 1
	})
	if why := sendsEnter(t, srv, ids["caller"], id); !strings.Contains(why, "Codex is working") {
		t.Errorf("%q", why)
	}
	if got := sessionBusy(ts.Get(id).Record); got != " is working" {
		t.Errorf("closing: %q", got)
	}
	if got := news.got(); len(got) != 0 {
		t.Errorf("told of %v", got)
	}
	signals(t, dir, id, "id=a:state=done")
	saidIs(t, ts, id, true, claude.Done)
	eventually(t, 5*time.Second, "the news", func() bool { return slices.Equal(news.got(), []claudeNews{newsDone}) })
}

// A command that failed in a shell now at its prompt has nothing to cut short.
func TestAFailedCommandDoesntHoldAProject(t *testing.T) {
	srv, ts, ids, dir, _ := harnessServer(t, "m", "s")
	p, _ := closingProject(t, srv, ts, ids["m"], ids["s"])
	tab, err := ts.New("shell", dir, "sh", nil)
	must(t, err)
	id := tab.Record.ID
	inProject(ts, id, p, "", "", "")
	tab.Term.Paste("printf '\\033]7501;state=error\\007'\r")
	saidIs(t, ts, id, true, claude.Error)
	eventually(t, 5*time.Second, "the prompt", func() bool { return shellAtPrompt(ts.Get(id).Record, tab.Term) })
	srv.drafting(id, false)
	if _, fail := opCall(t, srv, "project-close", ids["m"], nil); fail != "" {
		t.Errorf("refused: %q", fail)
	}
}

// Two posts wait for an agent that only says when it has finished: it gets one
// each time it says so.
func TestTwoPostsForAnAgentThatOnlySaysDone(t *testing.T) {
	srv, ts, dir := forumServer(t)
	talker(t, dir, "codex", true)
	codex, err := agent.Shipped().Choose(agent.Levels{Session: agent.Pick{Agent: "codex"}})
	must(t, err)
	made, err := ts.Open("", Opening{Cwd: dir, Choice: &codex, Project: forumProject, Key: "1B1"})
	must(t, err)
	id := made.Record.ID
	ready(t, ts, id)
	for n := 1; n <= 2; n++ {
		_, err = srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "One\x1b[201~\rthing", Affects: []string{"1B1"}})
		must(t, err)
		time.Sleep(200 * time.Millisecond)
		if got := strings.Count(typedAt(dir, id), "\r"); got != n-1 {
			t.Fatalf("%d sent before it said done %d times", got, n)
		}
		_, err = ts.Report(id, reportArgs{State: "done"})
		must(t, err)
		eventually(t, 10*time.Second, "the post", func() bool { return strings.Count(typedAt(dir, id), "\r") == n })
	}
	if got := typedAt(dir, id); strings.Count(got, "\x1b[201~") != 2 {
		t.Errorf("a post ended its own paste: %q", got)
	}
}

func TestADifferentQuestionIsNews(t *testing.T) {
	_, ts, _, _, id := talking(t, true)
	news := newsOf(ts)
	for _, ask := range []string{"Run the tests?", "Run the tests?", "Delete the file?"} {
		_, err := ts.Report(id, reportArgs{State: "needs_you", Message: ask})
		must(t, err)
	}
	if got := news.got(); len(got) != 2 {
		t.Errorf("told of %v, want each question once", got)
	}
}

// How long one from before a restart has waited isn't known, so it isn't
// taken for the longest.
func TestWaitingFromBeforeARestartComesLast(t *testing.T) {
	_, ts, ids, _ := callServer(t, "old", "new")
	ts.mu.Lock()
	ts.tabs[ids["old"]].tab.Record.Said = &store.Said{State: claude.NeedsYou, Replayed: true}
	ts.tabs[ids["new"]].tab.Record.Said = &store.Said{State: claude.NeedsYou, Since: time.Now()}
	ts.mu.Unlock()
	if got := ts.waitingOrder(); !slices.Equal(got, []string{ids["new"], ids["old"]}) {
		t.Errorf("order %v", got)
	}
}

// Text a plugin sends has only the look just before typing to go by.
func TestAPluginsTextWaitsForAQuestion(t *testing.T) {
	srv, ts, _, dir, id := talking(t, true)
	signals(t, dir, id, "state=idle")
	saidIs(t, ts, id, true, "")
	gate := make(chan struct{})
	if !srv.input(id, "a test's hold", func(*tabInput) { <-gate }) {
		t.Fatal("the tab isn't taking input")
	}
	must(t, srv.typeInto(id, "hi", true))
	signals(t, dir, id, "state=blocked")
	saidIs(t, ts, id, true, claude.NeedsYou)
	ts.mu.Lock() // as if this server hadn't got to it
	e := ts.tabs[id]
	e.tab.Record.Said, e.signal.Seq = &store.Said{}, 0
	ts.mu.Unlock()
	close(gate)
	after := make(chan struct{})
	srv.input(id, "a test's end", func(*tabInput) { close(after) })
	<-after
	time.Sleep(100 * time.Millisecond)
	if got := typedAt(dir, id); got != "" {
		t.Errorf("%q was typed at a question", got)
	}
}
