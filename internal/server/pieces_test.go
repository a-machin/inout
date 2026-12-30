package server

import (
	"slices"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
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
