package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

// This file is what one thing InOut does to a session must not be taken for by
// another.

// InOut's closing questions have three numbers in them, and the answers have
// too: neither is the user's list or an answer to it.
func TestClosingQuestionsArentHisPoints(t *testing.T) {
	_, hook, lists := pointsTab(t, false)
	hook(hisPrompt(threeThings))
	hook(itsReply("1. Done\n2. Disagree - four is the fewest"))
	before := lists()
	if note := hook(hisPrompt(claude.ClosingAsk)); note != "" {
		t.Errorf("the closing questions got a note: %q", note)
	}
	hook(itsReply("1. Done\n2. Done\n3. Done"))
	if l := lists(); len(l) != 1 || statesOf(l[0]) != statesOf(before[0]) || l[0].Current != before[0].Current {
		t.Errorf("from %+v\nto %+v", before, l)
	}
}

// A session waiting for something has ended its turn and isn't finished.
func TestOneWaitingIsntFinished(t *testing.T) {
	srv, ts, id, _ := quietOne(t)
	if !srv.closingDue(ts.Get(id), time.Now()) {
		t.Fatal("it isn't due without the wait")
	}
	srv.waits.mu.Lock()
	srv.waits.list = append(srv.waits.list, &wait{ID: "w1", Tab: id})
	srv.waits.mu.Unlock()
	if srv.closingDue(ts.Get(id), time.Now()) {
		t.Error("it's asked its closing questions part way through its work")
	}
	if holds, _ := srv.leftInTab(ts.Get(id)); !slices.Contains(holds, "it's waiting for something, which InOut wakes it for") {
		t.Errorf("held by %q", holds)
	}
}

// A Claude in a float is in the project of the tab under it.
func TestAFloatsWaitIsHeldWithItsProject(t *testing.T) {
	srv, ts, dir := forumServer(t)
	login, _ := sessionTab(t, ts, dir, "1A1", claude.Done)
	sessionTab(t, ts, dir, "1C1", claude.Working)
	float, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	ts.update(float, func(r *store.TabRecord) bool { r.FloatOf, r.ProjectID = login, ""; return true })
	r, _ := ts.listedRecord(float)
	owner, _ := ts.listedRecord(login)
	if owner.ProjectID == "" || srv.carryProject(r) != owner.ProjectID {
		t.Fatalf("the float is in %q, its tab in %q", srv.carryProject(r), owner.ProjectID)
	}
	srv.finishUp()
	if !waitsHeld(srv, float) {
		t.Error("its wait isn't held while its project is stopped")
	}
	srv.finish.mu.Lock()
	srv.finish.free = map[string]bool{owner.ProjectID: true}
	srv.finish.mu.Unlock()
	if waitsHeld(srv, float) {
		t.Error("its wait is still held once its project was let carry on")
	}
}

// A forum post that can wait doesn't wake a session in a project that was asked
// to stop, and wakes it once it's let carry on.
func TestAHeldPostDoesntWakeAStoppedSession(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	sessionTab(t, ts, dir, "1C1", claude.Working)
	p := laterPost(t, srv, "One")
	srv.finishUp()
	if !srv.stopsNow(forumProject) {
		t.Fatal("nothing was asked to stop")
	}
	after(srv, laterWait+time.Minute)
	srv.wakeForHeld(forumProject)
	leftAlone(t, srv, id, out, "its project was asked to stop")
	srv.finishUndo()
	after(srv, laterWait+laterLook+2*time.Minute)
	srv.wakeForHeld(forumProject)
	eventually(t, 10*time.Second, "it to be woken", func() bool { return typed(out) == wakeText(p)+"\n" })
}

// An agent's carry on leaves out a project that its budget stopped, in the
// question and after the yes, and says why when that leaves none. The user's
// own starts them all.
func TestAnAgentsCarryOnLeavesAStoppedProject(t *testing.T) {
	srv, ts, _, one, out := budgetServer(t, "85", "now")
	two, other := sessionTab(t, ts, t.TempDir(), "1C1", claude.Working)
	signOut(t, srv, ts, one)
	week(t, srv, 85, time.Now().Add(48*time.Hour))
	carryOn := actArgs{"action": "carry-on"}
	if _, asked, fail := yesCall(t, srv, "act", two, askYes, carryOn); len(asked) != 0 || !strings.Contains(fail, "a budget has asked to stop") {
		t.Errorf("with only the stopped project's it gave %q, asked %+v", fail, asked)
	}
	signOut(t, srv, ts, two)
	said, asked, fail := yesCall(t, srv, "act", two, askYes, carryOn)
	askedOnce(t, asked, "Carry on the stopped sessions?", "are left out")
	if fail != "" || !strings.Contains(said, "Carrying on 1 session") || strings.Contains(asked[0].Body, srv.whichTab(ts.Get(one).Record)) {
		t.Errorf("gave %q, %q, asked %q", said, fail, asked[0].Body)
	}
	eventually(t, busy, "the other project's to carry on", func() bool { return typed(other) == "carry on\n" })
	if got := typed(out); got != "" {
		t.Errorf("typed %q into the stopped project's", got)
	}
	srv.carryOnStopped()
	eventually(t, busy, "the user's own to start it", func() bool { return typed(out) == "carry on\n" })
}

// One whose project is asked to stop after it was picked isn't typed into.
func TestCarryOnLooksAgainBeforeItTypes(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Working)
	signOut(t, srv, ts, id)
	var stopped atomic.Bool
	tabs, errs := srv.carryOnLeft(func(store.TabRecord) bool { return !stopped.Swap(true) })
	if len(tabs) != 1 || errs[0] == nil || !strings.Contains(errs[0].Error(), "just been asked to stop") {
		t.Errorf("picked %d, and said %v", len(tabs), errs)
	}
	leftAlone(t, srv, id, out, "asked to stop meanwhile")
}

// An agent asks its own session, or any as a main agent. For another's the user
// is asked, and one the user stopped with esc isn't for an agent to start.
func TestClosingQuestionsNeedAYesInAnothersTab(t *testing.T) {
	srv, ts, id, _ := quietOne(t)
	stranger, _ := sessionTab(t, ts, t.TempDir(), "9Z1", claude.Done)
	args := actArgs{"action": "closing-questions", "on": id}
	_, asked, fail := yesCall(t, srv, "act", stranger, askNo, args)
	if len(asked) != 1 || !strings.Contains(asked[0].Title, "its closing questions?") || !strings.Contains(fail, "said no") {
		t.Fatalf("a no gave %q, asked %+v", fail, asked)
	}
	if srv.answering(ts.Get(id).Record) {
		t.Fatal("it was asked without a yes")
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Paused })
	if _, asked, fail := yesCall(t, srv, "act", stranger, askYes, args); len(asked) != 0 || !strings.Contains(fail, "stopped part way by the user") {
		t.Errorf("one stopped with esc gave %q, asked %+v", fail, asked)
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Done })
	srv.spend.Set(spend.Low)
	if _, asked, fail := yesCall(t, srv, "act", stranger, askYes, args); len(asked) != 0 || fail == "" {
		t.Errorf("on low it gave %q, asked %+v", fail, asked)
	}
	srv.spend.Set(spend.High)
	if _, asked, fail := yesCall(t, srv, "act", stranger, askYes, args); len(asked) != 1 || fail != "" || !srv.answering(ts.Get(id).Record) {
		t.Errorf("a yes gave %q, asked %+v", fail, asked)
	}
}

// A null in the waits kept, as from an edit by hand, isn't one.
func TestANullWaitIsLeftOut(t *testing.T) {
	setup(t)
	must(t, os.MkdirAll(filepath.Dir(waitsFile()), 0o700))
	must(t, os.WriteFile(waitsFile(), []byte(`{"last":3,"waits":[null,{"id":"w3","tab":"a"}]}`), 0o600))
	var w waitList
	w.load()
	if len(w.list) != 1 || w.list[0].ID != "w3" || w.next != 3 {
		t.Errorf("%+v, last %d", w.list, w.next)
	}
}

// As the server stops, a tab held back for its closing answers stays when the
// user has given it something else to do.
func TestAHeldTabWithNewWorkOutlivesTheServer(t *testing.T) {
	srv, ts, id, hook := answeringOne(t)
	hook(claude.Event{Name: "UserPromptSubmit", Prompt: claude.ClosingAsk})
	hook(claude.Event{Name: "UserPromptSubmit", Prompt: "now the till"})
	for _, sure := range []bool{false, true} { // sure is that its project was archived
		srv.holdMu.Lock() // as it's in the moment before its own watcher looks
		srv.holds = map[string]*closingHold{id: {why: whyWindow, sure: sure}}
		srv.holdMu.Unlock()
		srv.closeMains()
		ts.mu.Lock()
		e := ts.tabs[id] // gone once its program has ended
		closes := e == nil || e.hungUp
		ts.mu.Unlock()
		if closes != sure {
			t.Errorf("sure %v: closes %v", sure, closes)
		}
	}
}
