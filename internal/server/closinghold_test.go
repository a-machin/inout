package server

import (
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// answeringOne is a session that's answering its closing questions, with hook
// to send its hooks.
func answeringOne(t *testing.T) (srv *Server, ts *Tabs, id string, hook func(claude.Event)) {
	t.Helper()
	srv, ts, id, _ = quietOne(t)
	if got := srv.askQuiet(time.Now()); !slices.Equal(got, []string{id}) {
		t.Fatalf("asked %v", got)
	}
	c := ts.Get(id).Record.Claude
	hook = func(e claude.Event) {
		t.Helper()
		e.SessionID = c.ID
		if !ts.Hook(id, c.PID, e) {
			t.Fatalf("%s wasn't taken", e.Name)
		}
	}
	return srv, ts, id, hook
}

// holdLines is what window c was told of what it waits for, in order.
func holdLines(c *client) (out []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.queue {
		if m.Type == protocol.TypeClosingHold || m.Type == protocol.TypeInfo {
			out = append(out, m.Text)
		}
	}
	return out
}

func aWindow() *client { return &client{wake: make(chan struct{}, 1)} }

func closed(ts *Tabs, id string) func() bool { return func() bool { return ts.Get(id) == nil } }

// It's held from the moment it's asked, before its hook has come, and what it
// answered is kept with the closed tab.
func TestClosingWaitsForTheAnswers(t *testing.T) {
	srv, ts, id, hook := answeringOne(t)
	c := aWindow()
	if !srv.closeSoon(id, whyWindow, c, false, nil) {
		t.Fatal("closed under it")
	}
	hook(claude.Event{Name: "UserPromptSubmit", Prompt: claude.ClosingAsk})
	time.Sleep(closingKept + 500*time.Millisecond)
	if ts.Get(id) == nil {
		t.Fatal("closed before it answered")
	}
	if got := srv.closingOf(ts.Get(id).Record); got == nil || !got.Ends {
		t.Errorf("the block doesn't say it closes after: %+v", got)
	}
	if got := holdLines(c); len(got) != 1 || !strings.HasPrefix(got[0], "Waiting for ") || !strings.HasSuffix(got[0], "'s closing answers, up to a minute") {
		t.Errorf("the window says %q", got)
	}
	hook(claude.Event{Name: "Stop", Reply: "1. The refund\n2. The old table is still read\n3. Nothing"})
	eventually(t, 5*time.Second, "it to close once it has answered", closed(ts, id))
	var kept *store.ClosingAnswers
	eventually(t, 5*time.Second, "Closed tabs to have it", func() bool {
		for _, c := range ts.ClosedTabs() {
			if c.Record.ID == id {
				kept = c.Record.ClosingAnswers
				return true
			}
		}
		return false
	})
	if kept == nil || len(kept.Answers) != 3 || kept.Answers[0] != "The refund" {
		t.Errorf("kept %+v", kept)
	}
	if got := holdLines(c); got[len(got)-1] != "" {
		t.Errorf("the window still says it's waiting: %q", got)
	}
}

func TestClosingWaitsNoLongerThanItMay(t *testing.T) {
	srv, ts, id, _ := answeringOne(t)
	srv.holdMost = 300 * time.Millisecond
	if !srv.closeSoon(id, whyWindow, nil, false, nil) {
		t.Fatal("closed under it")
	}
	eventually(t, 5*time.Second, "it to close anyway", closed(ts, id))
}

func TestClosingAtOnce(t *testing.T) {
	for name, now := range map[string]func(*Server, string, *client){
		"a second press": func(srv *Server, id string, c *client) { srv.closeSoon(id, whyWindow, c, false, nil) },
		"esc":            func(srv *Server, _ string, c *client) { srv.closeHolds(c) },
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, id, _ := answeringOne(t)
			c := aWindow()
			srv.closeSoon(id, whyWindow, c, false, nil)
			srv.closeHolds(aWindow())                          // another window's esc
			srv.closeSoon(id, "closed by 1A", nil, false, nil) // an agent asking again
			time.Sleep(300 * time.Millisecond)
			if ts.Get(id) == nil {
				t.Fatal("closed by someone else's")
			}
			now(srv, id, c)
			eventually(t, 2*time.Second, "it to close at once", closed(ts, id))
		})
	}
}

// One the user has typed something else into meanwhile stays, unless its
// project is being archived.
func TestClosingLeavesOneThatWentOn(t *testing.T) {
	for _, archived := range []bool{false, true} {
		srv, ts, id, hook := answeringOne(t)
		c := aWindow()
		srv.closeSoon(id, whyWindow, c, archived, nil)
		hook(claude.Event{Name: "UserPromptSubmit", Prompt: "Do the refund too"})
		if archived {
			eventually(t, 5*time.Second, "it to close with its project", closed(ts, id))
			continue
		}
		eventually(t, 5*time.Second, "the window to hear it isn't closed", func() bool {
			got := holdLines(c)
			return strings.HasPrefix(got[len(got)-1], "Not closed: ")
		})
		if ts.Get(id) == nil || srv.closesAfter(id) {
			t.Error("closed, or still about to be")
		}
	}
}

func TestArchivingWaitsForTheAnswers(t *testing.T) {
	srv, ts, id, hook := answeringOne(t)
	hook(claude.Event{Name: "UserPromptSubmit", Prompt: claude.ClosingAsk})
	if _, err := srv.work.Create("AB-616", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	project := ts.Get(id).Record.ProjectID
	c := aWindow()
	if err := srv.archiveProject(project, c); err != nil {
		t.Fatal(err)
	}
	time.Sleep(closingKept + 500*time.Millisecond)
	if ts.Get(id) == nil {
		t.Fatal("closed before it answered")
	}
	if p, _ := srv.work.Get(project); !p.Archived {
		t.Error("the project itself waits")
	}
	hook(claude.Event{Name: "Stop", Reply: "1. The refund\n2. Nothing\n3. Nothing"})
	eventually(t, 5*time.Second, "it to close once it has answered", closed(ts, id))
	if p, _ := srv.work.Get(project); !p.Archived {
		t.Error("the project came back")
	}
}

// One that's closing, or was asked to finish up, isn't asked.
func TestAClosingSessionIsntAsked(t *testing.T) {
	srv, ts, id, _ := quietOne(t)
	srv.closingMu.Lock()
	srv.closing[id] = closingTab{why: whyArchived}
	srv.closingMu.Unlock()
	if got := srv.askQuiet(time.Now()); len(got) != 0 {
		t.Errorf("asked %v while it closes", got)
	}
	for _, by := range []closingBy{byAgent, byUser} {
		if err := srv.askClosing(id, by); err == nil {
			t.Errorf("asked by %d while it closes", by)
		}
	}
	srv, ts, id, _ = quietOne(t)
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Working })
	if srv.finishUp() != 1 {
		t.Fatal("not asked to finish up")
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Done })
	if got := srv.askQuiet(time.Now()); len(got) != 0 {
		t.Errorf("asked %v while it finishes up", got)
	}
	if err := srv.askClosing(id, byAgent); err == nil {
		t.Error("an agent asked one that finishes up")
	}
}

// Two that answer in one project: the line is gone once both are over, however
// they end, and nothing typed in one meanwhile is lost to a close by hand.
func TestTwoThatAnswer(t *testing.T) {
	srv, ts, id, _ := answeringOne(t)
	other, _ := sessionTab(t, ts, t.TempDir(), "1B2", claude.Done)
	changeClaude(ts, other, func(c *claude.Session) { c.Closing = time.Now() })
	c := aWindow()
	srv.closeSoon(id, whyWindow, c, true, nil)
	srv.closeSoon(other, whyWindow, c, true, nil)
	if got := holdLines(c); got[len(got)-1] != "Waiting for 2 sessions' closing answers, up to a minute" {
		t.Errorf("the window says %q", got)
	}
	srv.closeHolds(c)
	eventually(t, 5*time.Second, "both to close", func() bool { return ts.Get(id) == nil && ts.Get(other) == nil })
	if got := holdLines(c); got[len(got)-1] != "" {
		t.Errorf("the window still says it's waiting: %q", got)
	}
}

// What an agent's close_tab does as a main agent's tab closes isn't done when
// it stays open after all.
func TestClosingDoesTheRestOnlyWhenItCloses(t *testing.T) {
	for _, on := range []bool{false, true} {
		srv, ts, id, hook := answeringOne(t)
		var did atomic.Bool
		srv.closeSoon(id, "closed by 1A", nil, false, func() { did.Store(true) })
		if on {
			hook(claude.Event{Name: "UserPromptSubmit", Prompt: "Do the refund too"})
		} else {
			hook(claude.Event{Name: "UserPromptSubmit", Prompt: claude.ClosingAsk})
			hook(claude.Event{Name: "Stop", Reply: "1. The refund\n2. Nothing\n3. Nothing"})
		}
		eventually(t, 5*time.Second, "the wait to be over", func() bool { return !srv.closesAfter(id) })
		if !on {
			eventually(t, 5*time.Second, "it to close", closed(ts, id))
		}
		if did.Load() == on {
			t.Errorf("gone on %v: the rest was done: %v", on, did.Load())
		}
	}
}

// Something half typed while it waits is never closed over.
func TestClosingLeavesOneHalfTypedIn(t *testing.T) {
	srv, ts, id, hook := answeringOne(t)
	hook(claude.Event{Name: "UserPromptSubmit", Prompt: claude.ClosingAsk})
	c := aWindow()
	srv.closeSoon(id, whyWindow, c, false, nil)
	paint(t, srv, id, strings.Replace(idleBox, "❯ ", "❯ half a line", 1))
	hook(claude.Event{Name: "Stop", Reply: "1. The refund\n2. Nothing\n3. Nothing"})
	eventually(t, 5*time.Second, "the window to hear it isn't closed", func() bool {
		got := holdLines(c)
		return strings.HasSuffix(got[len(got)-1], "has something typed and not sent")
	})
	if ts.Get(id) == nil {
		t.Error("closed over it")
	}
}
