package server

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/work"
)

// codexTab is a stand-in Codex in the forum's project, at its prompt.
func codexTab(t *testing.T, ts *Tabs, dir, key string, paste bool) string {
	t.Helper()
	talker(t, dir, "codex", paste)
	codex, err := agent.Shipped().Choose(agent.Levels{Session: agent.Pick{Agent: "codex"}})
	must(t, err)
	made, err := ts.Open("", Opening{Cwd: dir, Choice: &codex, Project: forumProject, Key: key})
	must(t, err)
	ready(t, ts, made.Record.ID)
	return made.Record.ID
}

// Another agent is typed to once its turn is over, has stopped once it has had
// the turn that starts, and carries on when A says so.
func TestFinishUpAsksAnotherAgentAsItsTurnEnds(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id := codexTab(t, ts, dir, "1B1", true)
	signals(t, dir, id, "state=working")
	saidIs(t, ts, id, true, claude.Working)
	if n := srv.finishUp(); n != 1 {
		t.Fatalf("it asked %d", n)
	}
	time.Sleep(200 * time.Millisecond)
	if got := typedAt(dir, id); got != "" {
		t.Fatalf("typed %q while it worked", got)
	}
	signals(t, dir, id, "state=done")
	eventually(t, busy, "the request", func() bool { return strings.HasSuffix(typedAt(dir, id), "\x1b[201~\r") })
	if got := typedAt(dir, id); !strings.Contains(got, "Commit your own changes") || strings.Count(got, "\r") != 1 {
		t.Errorf("typed %q", got)
	}
	wantFinish(t, srv, id, "it to have been told and not count as stopped", func(r protocol.FinishRow) bool { return r.Told > 0 && r.Does == protocol.FinishWorking })
	signals(t, dir, id, "state=working")
	saidIs(t, ts, id, true, claude.Working)
	signals(t, dir, id, "state=done")
	wantFinish(t, srv, id, "it to have stopped", func(r protocol.FinishRow) bool { return r.Over() && r.Stopped > 0 && r.Cant == "" })
	// A session's post doesn't start it again.
	_, err := srv.postToForum(forumProject, work.Post{From: work.From{Tab: "else", Key: "1C1"}, Kind: "note", Text: "One thing", Affects: []string{"1B1"}})
	must(t, err)
	time.Sleep(300 * time.Millisecond)
	if got := typedAt(dir, id); strings.Contains(got, "One thing") || strings.Count(got, "\r") != 1 {
		t.Fatalf("a post woke it: %q", got)
	}
	srv.finishUndo()
	eventually(t, busy, "it to carry on", func() bool { return strings.Contains(typedAt(dir, id), carryOnText+"\x1b[201~\r") })
}

// One that can't be typed to safely as its turn ends says why, and counts as
// stopped.
func TestFinishUpSaysWhenAnotherAgentCantBeTold(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id := codexTab(t, ts, dir, "1B1", false)
	signals(t, dir, id, "state=working")
	saidIs(t, ts, id, true, claude.Working)
	srv.finishUp()
	signals(t, dir, id, "state=done")
	wantFinish(t, srv, id, "it to say why it couldn't be asked", func(r protocol.FinishRow) bool {
		return r.Over() && r.Told == 0 && r.Cant == "Codex hasn't turned on pasting"
	})
	if got := typedAt(dir, id); got != "" {
		t.Errorf("typed %q", got)
	}
}

// One that has never said what it's doing is named, not asked. A budget is of
// the Claude plan, and leaves other agents be.
func TestFinishUpNamesThoseItCantAsk(t *testing.T) {
	srv, ts, dir := forumServer(t)
	silent := codexTab(t, ts, dir, "1B1", true)
	busyOne := codexTab(t, ts, dir, "1C1", true)
	signals(t, dir, busyOne, "state=working")
	saidIs(t, ts, busyOne, true, claude.Working)
	if got := srv.finishAsk(func(string) bool { return true }, false); len(got) != 0 {
		t.Errorf("a budget asked %v", got)
	}
	if n := srv.finishUp(); n != 1 {
		t.Fatalf("it asked %d", n)
	}
	missed := srv.finishMessage().Finish.Missed
	if len(missed) != 1 || missed[0].Tab != silent || missed[0].Why != "Codex hasn't said what it's doing" {
		t.Errorf("missed %+v", missed)
	}
	if got := saidMissed(missed); !strings.HasPrefix(got, "InOut couldn't ask ") || !strings.HasSuffix(got, ": Codex hasn't said what it's doing") {
		t.Errorf("it says %q", got)
	}
}
