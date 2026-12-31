package server

import (
	"encoding/base64"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/progstatus"
	"github.com/AaronMachin/inout/internal/store"
)

// promptedClaude is a talker in a Claude's tab whose first hooks have come.
func promptedClaude(t *testing.T) (srv *Server, ts *Tabs, dir, id string, pid int) {
	t.Helper()
	dir = setup(t)
	ts = newTabs(t)
	srv = newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	talker(t, dir, "claude", false)
	tab, err := ts.New("claude", dir, "", []string{"claude"})
	must(t, err)
	id = tab.Record.ID
	ready(t, ts, id)
	pid = pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1"})
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "test it"})
	mustTake(t, ts, id, pid, claude.Event{Name: "PreToolUse", SessionID: "s1", ToolName: "Bash", ToolSummary: "Run the tests", Does: "Run the tests"})
	return srv, ts, dir, id, pid
}

func claudeIs(t *testing.T, ts *Tabs, id string, state claude.State) *claude.Session {
	t.Helper()
	var r store.TabRecord
	eventually(t, 10*time.Second, "Claude to be "+string(state), func() bool {
		r = ts.Get(id).Record
		return r.Claude != nil && r.Claude.State == state
	})
	return r.Claude
}

const claudeSays = ":app=claude-code"

// A Claude's box is told the moment it's up and cleared the moment it's
// answered, however it was, and Claude's own notice about it isn't told again.
func TestAClaudesBoxIsToldAtOnce(t *testing.T) {
	_, ts, dir, id, pid := promptedClaude(t)
	news := newsOf(ts)
	signals(t, dir, id, "state=working"+claudeSays, "state=blocked"+claudeSays+":kind=permission:msg="+base64.StdEncoding.EncodeToString([]byte("approve Bash: make test KEY=abc")))
	if c := claudeIs(t, ts, id, claude.NeedsYou); c.NeedsYou != "Claude needs your permission to use Bash: Run the tests" {
		t.Fatalf("it asks %q", c.NeedsYou)
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", NotificationType: "permission_prompt", Message: "Claude needs your permission"})

	// A key that only moves the choice leaves it up.
	ts.Answered(id)
	claudeIs(t, ts, id, claude.NeedsYou)

	signals(t, dir, id, "state=working"+claudeSays)
	claudeIs(t, ts, id, claude.Working)

	signals(t, dir, id, "state=blocked"+claudeSays+":kind=question:msg="+base64.StdEncoding.EncodeToString([]byte("answer: Red or blue? (Red · Blue)")))
	if c := claudeIs(t, ts, id, claude.NeedsYou); c.NeedsYou != "Red or blue? (Red · Blue)" {
		t.Fatalf("it asks %q", c.NeedsYou)
	}
	if got := news.got(); !slices.Equal(got, []claudeNews{newsNeedsYou, newsNeedsYou}) {
		t.Errorf("the news was %v, want one for each box", got)
	}
}

// Only a box is taken from what Claude prints. Its hooks say the rest, and what
// another program in its tab prints is nothing to do with it.
func TestOnlyABoxIsTakenFromWhatAClaudePrints(t *testing.T) {
	_, ts, dir, id, _ := promptedClaude(t)
	news := newsOf(ts)
	signals(t, dir, id, "state=done"+claudeSays, "state=error"+claudeSays, "state=idle"+claudeSays, "state=blocked:app=codex:kind=permission", "state=blocked:kind=permission")
	seq := ts.Get(id).Term.Signal().Seq
	eventually(t, 10*time.Second, "it all to be read", func() bool { return ts.Get(id).Term.Signal().Seq >= max(seq, 5) })
	ts.readSignal(id)
	if c := ts.Get(id).Record.Claude; c.State != claude.Working || len(news.got()) != 0 || ts.Get(id).Record.Said != nil {
		t.Errorf("it's %s, with news %v", c.State, news.got())
	}
}

// A Claude is told its reports are read, or it makes none.
func TestAClaudeIsToldItsReportsAreRead(t *testing.T) {
	_, _, dir, id, _ := promptedClaude(t)
	signals(t, dir, id, "?")
	eventually(t, 10*time.Second, "the answer", func() bool { return strings.Contains(typedAt(dir, id), "]7501;?:states=") })
}

// After a lost connection or a restart Claude's last words are read again: they
// put the row right, and nobody is told twice.
func TestABoxIsRightAfterALostConnection(t *testing.T) {
	_, ts, dir, id, _ := promptedClaude(t)
	news := newsOf(ts)
	signals(t, dir, id, "state=blocked"+claudeSays+":kind=permission")
	claudeIs(t, ts, id, claude.NeedsYou)
	replayed := func(state progstatus.State) {
		ts.mu.Lock()
		e := ts.tabs[id]
		was := e.signal.Status
		e.signal.Status.State, e.signal.Status.From.State, e.signal.Status.From.Replayed = state, state, true
		b := e.boxLocked(time.Now())
		e.signal.Status = was
		ts.mu.Unlock()
		ts.tellBox(id, b)
	}
	replayed(progstatus.Working)
	claudeIs(t, ts, id, claude.Working)
	replayed(progstatus.Blocked)
	claudeIs(t, ts, id, claude.NeedsYou)
	if got := news.got(); len(got) != 1 {
		t.Errorf("told %v", got)
	}
}

// A Claude that takes down all it said, or resets its terminal, has no box up.
func TestABoxGoesWhenAClaudeClearsWhatItSaid(t *testing.T) {
	_, ts, dir, id, _ := promptedClaude(t)
	for how, clear := range map[string]func(){
		"cleared": func() { signals(t, dir, id, "state=clear") },
		"forgot":  func() { ts.Get(id).Term.SignalForget(); ts.readSignal(id) }, // as a full reset does
	} {
		signals(t, dir, id, "state=blocked"+claudeSays+":kind=permission")
		claudeIs(t, ts, id, claude.NeedsYou)
		clear()
		if c := claudeIs(t, ts, id, claude.Working); c.NeedsYou != "" || c.Box != "" {
			t.Errorf("%s: it still asks %q", how, c.NeedsYou)
		}
	}
}

// A session that had finished before a box came up is still finished once it's
// answered, when InOut restarted in between.
func TestABoxOverAFinishedClaudeLeavesItSoAfterARestart(t *testing.T) {
	_, first, dir, id, pid := promptedClaude(t)
	mustTake(t, first, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	signals(t, dir, id, "state=blocked"+claudeSays+":kind=question")
	claudeIs(t, first, id, claude.NeedsYou)
	first.DetachAll()

	second := newTabs(t)
	srv := newServer(second, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	Start(second, saved(t))
	eventually(t, 10*time.Second, "the box to be read again", func() bool {
		tab := second.Get(id)
		return tab != nil && tab.Record.Claude != nil && tab.Record.Claude.Box != ""
	})
	signals(t, dir, id, "state=idle"+claudeSays)
	claudeIs(t, second, id, claude.Done)
}
