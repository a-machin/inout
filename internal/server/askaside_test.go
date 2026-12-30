package server

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// asksOf is what tab id's row says InOut asks for its session.
func asksOf(srv *Server, id string) string {
	for _, t := range srv.tabsMessage(srv.tabs.Listed()).Tabs {
		for _, a := range t.Attention {
			if t.ID == id && a.Source == protocol.AttentionAsks {
				return a.Text
			}
		}
	}
	return ""
}

// A question says which session asked, whose row needs the user until it's
// answered.
func TestAQuestionShowsOnTheSessionThatAsked(t *testing.T) {
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	id := ids["agent"]
	callsFrom(t, ts.Get(id).Term.ProgramPID())
	reply := askThere(t, dial())
	q := win.next("the question", isType(protocol.TypeAsk))
	if q.Tab != id {
		t.Errorf("it's from %q, want %q", q.Tab, id)
	}
	if got := asksOf(srv, id); got != "InOut asks: Install Tally 0.1.0?" {
		t.Errorf("the row says %q", got)
	}
	if !srv.calledFor()[id] {
		t.Error("the session could be put to sleep or closed as finished")
	}
	win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "y"})
	reply()
	if got := asksOf(srv, id); got != "" || srv.calledFor()[id] {
		t.Errorf("once answered the row says %q", got)
	}
}

// Going to the session answers nothing: every window sets the question aside, it
// has longer, and a window that opens meanwhile has it set aside too.
func TestAQuestionSetAsideWaits(t *testing.T) {
	was, wasAside := askWait, askAsideWait
	t.Cleanup(func() { askWait, askAsideWait = was, wasAside })
	askWait = 3 * time.Second
	srv, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	other := newTestClient(t, dial())
	other.greetAsking()
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	reply := askThere(t, dial())
	q := win.next("the question", isType(protocol.TypeAsk))
	win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: protocol.AskAside})
	aside := func(m protocol.Message) bool {
		return m.Type == protocol.TypeAsk && m.ID == q.ID && m.Open && m.Choice == protocol.AskAside
	}
	other.next("it set aside", aside)
	callsAs.Store(0) // the window is the user's, not the session's
	late := newTestClient(t, dial())
	late.greetAsking()
	late.next("it set aside in a new window", aside)
	time.Sleep(askWait + time.Second)
	if questionsUp(srv) != 1 {
		t.Fatal("it didn't wait")
	}
	win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "y"})
	if got := string(reply().Data); got != `"yes"` {
		t.Errorf("answered %s", got)
	}
}

func TestAQuestionSetAsideDoesntWaitForEver(t *testing.T) {
	was := askAsideWait
	t.Cleanup(func() { askAsideWait = was })
	askAsideWait = 200 * time.Millisecond
	_, ts, ids, dial, win := askServer(t)
	win.greetAsking()
	callsFrom(t, ts.Get(ids["agent"]).Term.ProgramPID())
	reply := askThere(t, dial())
	q := win.next("the question", isType(protocol.TypeAsk))
	win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: protocol.AskAside})
	if got := string(reply().Data); got != `"late"` {
		t.Errorf("answered %s", got)
	}
}

// Every call says what it's for, or that it only reports, so the question about
// a program that can't be placed is one the user can answer.
func TestEveryCallHasWordsForTheQuestion(t *testing.T) {
	srv, _, _, _, _ := harnessServer(t)
	ops := slices.Collect(maps.Keys(srv.calls))
	for _, op := range slices.AppendSeq(ops, maps.Keys(srv.callsBy)) {
		if _, ok := callWants[op]; !ok {
			t.Errorf("callWants has nothing for %q: say what it does, for \"A program wants to ...\", or \"\" if it only reports", op)
		}
	}
	for op, words := range callWants {
		if strings.HasPrefix(words, "to ") || strings.HasSuffix(words, ".") {
			t.Errorf("%s: %q doesn't follow \"wants to\"", op, words)
		}
	}
}

// Results of tests, a hook's news and the like are left out when it can't be
// told whose they are. Nobody is asked, and a Claude is told what to do.
func TestAReportIsNeverAskedAbout(t *testing.T) {
	srv, _, ids, _, win := askServer(t)
	win.greetAsking()
	pid := aProgramApart(t)
	callsFrom(t, pid)
	for op, words := range callWants {
		if words != "" || slices.Contains(anyTab, op) {
			continue
		}
		raw, _ := json.Marshal(map[string]any{})
		if err := srv.notItsTab(protocol.Message{Op: op, Caller: ids["agent"], Args: raw}, nil); err == nil {
			t.Errorf("%s was taken", op)
		}
	}
	if questionsUp(srv) != 0 {
		t.Fatal("the user was asked")
	}
	err := srv.placeCaller(pid, ids["agent"], "hook")
	if err == nil || !strings.Contains(err.Error(), "whoami") {
		t.Errorf("a Claude is told %v", err)
	}
	if srv.placeCaller(pid, ids["agent"], "forum-read") == nil {
		t.Error("one that wants something was taken")
	}
	eventually(t, busy, "the question about one that wants something", func() bool { return questionsUp(srv) == 1 })
}
