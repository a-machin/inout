package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	weekly "github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

// On low the harness opens and waits, with nothing sent to it.
func TestLowSendsTheHarnessNothing(t *testing.T) {
	srv, ts, _ := harnessTabServer(t)
	srv.spend.Set(spend.Low)
	id := srv.ensureHarness()
	if id == "" {
		t.Fatal("ensureHarness opened no harness")
	}
	if argv := strings.Join(ts.Get(id).Record.Argv, " "); strings.Contains(argv, harnessPrompt) {
		t.Errorf("it was sent its first message: %s", argv)
	}
}

func TestLowSendsAStandingProjectNothing(t *testing.T) {
	srv, ts, _ := standingServer(t)
	srv.spend.Set(spend.Low)
	srv.ensureStanding([]settings.StandingProject{{Name: "General", Prompt: "say hello"}})
	tabs := mainTabs(ts, srv.work.List()[0].ID)
	if len(tabs) != 1 {
		t.Fatalf("main tabs = %d, want 1", len(tabs))
	}
	if argv := strings.Join(tabs[0].Record.Argv, " "); strings.Contains(argv, "say hello") {
		t.Errorf("it was sent its first message: %s", argv)
	}
}

// One not asked on low is asked once it's high.
func TestLowPutsOffAskingWhatAProjectIsAbout(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "main")
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	inProject(ts, ids["main"], p.ID, "planner", "main", "")
	asked := func() bool {
		return strings.Contains(srv.handOver(ids["main"], claude.Event{Name: "UserPromptSubmit"}).Context, askAbout)
	}
	srv.spend.Set(spend.Low)
	if asked() {
		t.Error("asked on low")
	}
	srv.spend.Set(spend.High)
	if !asked() {
		t.Error("not asked on high")
	}
}

// An agent can't start the weekly run on low, whatever tab it says it's in,
// and is told who can. The user can.
func TestOnlyTheUserStartsTheWeeklyRunOnLow(t *testing.T) {
	srv, _, _, _ := improveServer(t)
	srv.registerImprove()
	srv.spend.Set(spend.Low)
	raw, _ := json.Marshal(map[string]bool{"force": true})
	if _, err := srv.callsBy[improveRunOp]("", 0, raw); err == nil || !strings.Contains(err.Error(), "only the user") {
		t.Errorf("an agent's start gave %v", err)
	}
	if _, err := srv.calls[improveRunOwn]("", raw); err != nil {
		t.Errorf("the user's start gave %v", err)
	}
}

// Whose it is goes by the process, so nothing can ask for the user's own.
func TestNobodyCanSayTheWeeklyRunIsTheUsers(t *testing.T) {
	srv, _, _, _ := improveServer(t)
	srv.registerImprove()
	c := pipeClient(t, srv)
	c.send(protocol.Message{Type: protocol.TypeCall, ID: "1", Op: improveRunOwn})
	if m := c.next("the answer", isType(protocol.TypeReply)); !strings.Contains(m.Error, "whose a call is") {
		t.Errorf("it was answered %+v", m)
	}
}

// Ending the weekly run's session ends its program and keeps its tab and
// conversation.
func TestEndingTheImproverKeepsItsTab(t *testing.T) {
	srv, ts, _, _ := improveServer(t)
	s, err := srv.openImprover(weekly.Opening{Key: "W52", Title: "x", Cwd: t.TempDir(), Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	ts.update(s.Tab, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: "sess-1", State: claude.Working}
		return true
	})
	if err := srv.endImprover(s.Tab); err != nil {
		t.Fatal(err)
	}
	tab := ts.Get(s.Tab)
	if tab == nil || !tab.Record.Asleep || tab.Record.ClaudeSession != "sess-1" || tab.Record.Claude.State != claude.Paused {
		t.Fatalf("after ending it: %+v", tab)
	}
}

// A session whose Claude goes just as it's being ended isn't started again.
func TestEndingTheImproverNeverStartsItAgain(t *testing.T) {
	srv, ts, _, _ := improveServer(t)
	s, err := srv.openImprover(weekly.Opening{Key: "W52", Title: "x", Cwd: t.TempDir(), Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	ts.update(s.Tab, func(r *store.TabRecord) bool { r.Claude = nil; return true })
	program := ts.Get(s.Tab).Term.ProgramPID()
	if err := ts.Renew(s.Tab, srv.pausedImprover); err == nil {
		t.Error("it said the session had been ended")
	}
	if tab := ts.Get(s.Tab); tab == nil || tab.Term.ProgramPID() != program {
		t.Error("its program was started again")
	}
}

// Low ends what InOut started, leaves what the user asked for, and on high
// nothing starts again by itself.
func TestLowEndsWhatIsGoing(t *testing.T) {
	srv, _, _ := harnessTabServer(t)
	own, err := srv.spend.Start(context.Background(), spend.Weekly)
	if err != nil {
		t.Fatal(err)
	}
	defer own.Done()
	asked, err := srv.spend.Asked(context.Background(), spend.ImprovePrompt)
	if err != nil {
		t.Fatal(err)
	}
	defer asked.Done()
	srv.spend.Set(spend.Low)
	if own.Context().Err() == nil {
		t.Error("what InOut started carries on")
	}
	if asked.Context().Err() != nil {
		t.Error("what the user asked for was ended")
	}
	srv.spend.Set(spend.High)
	if own.Context().Err() == nil {
		t.Error("high brought it back")
	}
}
