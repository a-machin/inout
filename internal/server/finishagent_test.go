package server

import (
	"os"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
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

// One that has started on something else as InOut comes to type is told at the
// end of that instead, however long it takes.
func TestFinishUpTriesAnotherAgentAgain(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id := codexTab(t, ts, dir, "1B1", true)
	signals(t, dir, id, "state=working")
	saidIs(t, ts, id, true, claude.Working)
	srv.finishUp()
	if srv.finishType(id) {
		t.Fatal("it typed while Codex worked")
	}
	if r, ok := finishRowOf(srv, id); !ok || r.Told != 0 || r.Cant != "" || r.Does != protocol.FinishWorking {
		t.Fatalf("its row is %+v, %v", r, ok)
	}
	srv.finish.mu.Lock()
	srv.finish.row(id).Asked = time.Now().Add(-finishReach - time.Hour)
	srv.finish.sweep(time.Now())
	srv.finish.mu.Unlock()
	signals(t, dir, id, "state=done")
	eventually(t, busy, "the request", func() bool { return strings.Contains(typedAt(dir, id), "Commit your own changes") })
}

// A main agent that isn't Claude and was idle isn't woken by a report from a
// session that was asked, nor told to finish what A gives it next.
func TestFinishUpLeavesAnIdleMainAgentBe(t *testing.T) {
	srv, ts, dir := forumServer(t)
	boss := codexTab(t, ts, dir, "main", true)
	signals(t, dir, boss, "state=done")
	saidIs(t, ts, boss, true, claude.Done)
	ts.update(boss, func(r *store.TabRecord) bool { r.Claude = &claude.Session{}; return true }) // as a flag leaves it
	worker, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	if n := srv.finishUp(); n != 1 {
		t.Fatalf("it asked %d", n)
	}
	if r, ok := finishRowOf(srv, boss); ok {
		t.Errorf("the idle one has a row: %+v", r)
	}
	_, err := srv.postToForum(forumProject, work.Post{From: work.From{Tab: worker, Key: "1B1"}, Kind: "status", Text: "Stopped here", Affects: []string{"main"}})
	must(t, err)
	time.Sleep(300 * time.Millisecond)
	if got := typedAt(dir, boss); got != "" {
		t.Fatalf("the report woke it: %q", got)
	}
}

// toldCodex is a stand-in Codex that was asked to finish up, was told as its
// turn ended, and has had the turn that started.
func toldCodex(t *testing.T) (*Server, *Tabs, string, string) {
	t.Helper()
	srv, ts, dir := forumServer(t)
	id := codexTab(t, ts, dir, "1B1", true)
	signals(t, dir, id, "state=working")
	saidIs(t, ts, id, true, claude.Working)
	srv.finishUp()
	signals(t, dir, id, "state=done")
	eventually(t, busy, "the request", func() bool { return strings.HasSuffix(typedAt(dir, id), "\x1b[201~\r") })
	signals(t, dir, id, "state=working")
	saidIs(t, ts, id, true, claude.Working)
	return srv, ts, dir, id
}

// goesOnTo has A press Enter in Codex and its turn run and end.
func goesOnTo(t *testing.T, srv *Server, ts *Tabs, dir, id string) {
	t.Helper()
	srv.keyTyped(id, uv.Key{Code: uv.KeyEnter})
	signals(t, dir, id, "state=working")
	saidIs(t, ts, id, true, claude.Working)
	signals(t, dir, id, "state=done")
	saidIs(t, ts, id, true, claude.Done)
}

func neverTyped(t *testing.T, dir, id, text string) {
	t.Helper()
	time.Sleep(drawWait + time.Second)
	if got := typedAt(dir, id); strings.Contains(got, text) {
		t.Fatalf("typed %q", got)
	}
}

// One that couldn't be told to carry on, as A had something half typed there,
// isn't told once it has done that instead.
func TestCarryOnDoesntFollowWhatAGaveAnotherAgent(t *testing.T) {
	t.Run("a draft when they said so", func(t *testing.T) {
		srv, ts, dir, id := toldCodex(t)
		signals(t, dir, id, "state=done")
		wantFinish(t, srv, id, "it to have stopped", func(r protocol.FinishRow) bool { return r.Over() })
		srv.keyTyped(id, uv.Key{Code: 'h', Text: "h"})
		if got := srv.finishUndo(); !strings.Contains(got, "it couldn't be told: something was typed there and not sent") {
			t.Errorf("it says %q", got)
		}
		goesOnTo(t, srv, ts, dir, id)
		neverTyped(t, dir, id, finishUndoText)
	})
	t.Run("a prompt of theirs while it stopped", func(t *testing.T) {
		srv, ts, dir, id := toldCodex(t)
		srv.finishUndo()
		goesOnTo(t, srv, ts, dir, id)
		neverTyped(t, dir, id, finishUndoText)
	})
}

// A turn that A stopped with esc, or that failed, is never followed by
// anything InOut types: Codex says idle then, and done for one that finished.
func TestATurnThatDidntEndByItselfIsLeftAlone(t *testing.T) {
	for state, why := range map[string]string{
		"idle":  "its turn may have been stopped part way",
		"error": "", // the page says it stopped on an error
	} {
		t.Run(state, func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			id := codexTab(t, ts, dir, "1B1", true)
			signals(t, dir, id, "state=working")
			saidIs(t, ts, id, true, claude.Working)
			srv.finishUp()
			signals(t, dir, id, "state="+state)
			wantFinish(t, srv, id, "it to say why", func(r protocol.FinishRow) bool { return r.Over() && r.Told == 0 && r.Cant == why })
			neverTyped(t, dir, id, "finish up")
		})
		t.Run(state+", told to carry on", func(t *testing.T) {
			srv, _, dir, id := toldCodex(t)
			srv.finishUndo()
			signals(t, dir, id, "state="+state)
			neverTyped(t, dir, id, finishUndoText)
		})
	}
	t.Run("finished and seen at once", func(t *testing.T) {
		srv, ts, dir := forumServer(t)
		id := codexTab(t, ts, dir, "1B1", true)
		signals(t, dir, id, "state=working")
		saidIs(t, ts, id, true, claude.Working)
		srv.finishUp()
		signals(t, dir, id, "state=done", "state=idle")
		eventually(t, busy, "the request", func() bool { return strings.Contains(typedAt(dir, id), "finish up") })
	})
}

// Work it left in the background ends after its turn did, which is still one
// that ended by itself.
func TestFinishUpAfterAnotherAgentsBackgroundWork(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id := codexTab(t, ts, dir, "1B1", true)
	signals(t, dir, id, "state=working", "state=working:id=a", "state=working:id=b")
	saidIs(t, ts, id, true, claude.Working)
	srv.finishUp()
	signals(t, dir, id, "state=done")
	signals(t, dir, id, "state=done:id=a")
	eventually(t, busy, "one part to be over", func() bool { return ts.Get(id).Record.Said.Background == 1 })
	signals(t, dir, id, "state=done:id=b")
	eventually(t, busy, "the request", func() bool { return strings.Contains(typedAt(dir, id), "finish up") })
}

// One that was to carry on once its turn ended, and couldn't be told, is named.
func TestACarryOnThatCantBeTypedIsSaid(t *testing.T) {
	srv, _, dir, id := toldCodex(t)
	c := pipeClient(t, srv)
	c.hello()
	srv.finishUndo()
	signals(t, dir, id, "state=idle")
	c.next("which couldn't be told", func(m protocol.Message) bool {
		return m.Type == protocol.TypeToast && strings.Contains(m.Text, "Codex couldn't be told to carry on: its turn may have been stopped part way")
	})
}

// One that's busy with something else when it's to be told to carry on is told
// once that is over, as they have given it nothing since.
func TestCarryOnWaitsOutAnotherTurn(t *testing.T) {
	srv, ts, dir, id := toldCodex(t)
	srv.finishUndo()
	srv.setWakeFact(id, func(f *wakeFacts) { f.Entered = false })
	if srv.finishType(id) {
		t.Fatal("it was typed to while it worked")
	}
	saidIs(t, ts, id, true, claude.Working)
	signals(t, dir, id, "state=done")
	eventually(t, busy, "it to carry on", func() bool { return strings.Contains(typedAt(dir, id), finishUndoText) })
}

// Nothing goes in after an old prompt A has just brought back, nor while the
// agent may still be drawing what their last key did.
func TestFinishUpWaitsForAKeyInAnotherAgent(t *testing.T) {
	for name, key := range map[string]uv.Key{"up": {Code: uv.KeyUp}, "left": {Code: uv.KeyLeft}} {
		t.Run(name, func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			id := codexTab(t, ts, dir, "1B1", true)
			signals(t, dir, id, "state=working")
			saidIs(t, ts, id, true, claude.Working)
			srv.finishUp()
			ts.keyed(id)
			srv.keyTyped(id, key)
			pressed := time.Now()
			signals(t, dir, id, "state=done")
			if name == "up" {
				wantFinish(t, srv, id, "it to say why", func(r protocol.FinishRow) bool { return r.Cant == "something was typed there and not sent" })
				neverTyped(t, dir, id, "finish up")
				return
			}
			eventually(t, busy, "the request", func() bool { return strings.Contains(typedAt(dir, id), "finish up") })
			if took := time.Since(pressed); took < drawWait-100*time.Millisecond {
				t.Errorf("typed after only %v", took)
			}
		})
	}
}

// The arrows that pick an answer to what an agent asks leave nothing typed.
func TestPickingAnAnswerIsNoDraftInAnotherAgent(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id := codexTab(t, ts, dir, "1B1", true)
	signals(t, dir, id, "state=working", "state=blocked:kind=permission")
	saidIs(t, ts, id, true, claude.NeedsYou)
	srv.keyTyped(id, uv.Key{Code: uv.KeyUp})
	srv.keyTyped(id, uv.Key{Code: uv.KeyEnter})
	if ts.Get(id).Record.Draft {
		t.Error("it counts as half typed")
	}
}

// An older state that comes late doesn't land last, and one typed to just
// before a restart doesn't show as working for ever.
func TestAnotherAgentsRowIsAsItIsNow(t *testing.T) {
	srv, ts, dir, id := toldCodex(t)
	old := ts.Get(id).Record
	signals(t, dir, id, "state=done")
	wantFinish(t, srv, id, "it to have stopped", func(r protocol.FinishRow) bool { return r.Over() })
	srv.finishSaid(id, old)
	if r, _ := finishRowOf(srv, id); !r.Over() {
		t.Errorf("an old state landed last: %+v", r)
	}
	srv.finish.mu.Lock()
	srv.finish.row(id).Held = true
	srv.finish.mu.Unlock()
	srv.finishSave()
	eventually(t, busy, "it to be saved", func() bool {
		b, _ := os.ReadFile(finishFile())
		return strings.Contains(string(b), `"Held":true`)
	})
	var next Server
	next.loadFinish()
	if next.finish.row(id).Held {
		t.Error("it's still held after a restart")
	}
}
