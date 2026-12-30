package server

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	weekly "github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/store"
)

// repoAsk is Claude Code's question at the start of a session in a repo it
// hasn't been told to trust. Until it's answered no hook runs.
const repoAsk = "────────────────────\n Trust this repository?\n\n /home/sam/recipes\n Opened from /home/sam/recipes-filter-go-1\n\n" +
	" Files here can run code without asking.\n\n ❯ No, exit\n   Yes, I trust this repository\n\n enter to confirm · esc to cancel\n"

// A new session stopped at a question before its first turn has no hooks to
// say so. Its first hook may be a long way off, so that isn't waited for.
func TestAQuestionBeforeTheFirstTurnNeedsTheUser(t *testing.T) {
	start := func(t *testing.T) (*Server, *Tabs, string, string) {
		srv, ts, id, out, _ := unheard(t)
		hookLimit = time.Hour
		ts.update(id, func(r *store.TabRecord) bool {
			r.Claude, r.Argv = nil, []string{"claude", "--session-id", "s-1B1", "--", "Filter the list"}
			return true
		})
		paint(t, srv, id, repoAsk)
		return srv, ts, id, out
	}
	asks := func(ts *Tabs, id string) bool {
		c := ts.Get(id).Record.Claude
		return c != nil && c.State == claude.NeedsYou && c.NeedsYou == "Trust this repository?"
	}

	t.Run("not at the first look", func(t *testing.T) {
		_, ts, id, _ := start(t)
		ts.findStartAsks()
		if asks(ts, id) {
			t.Fatal("it may have been drawn on the way to something else")
		}
	})
	t.Run("marked, and nothing typed", func(t *testing.T) {
		_, ts, id, out := start(t)
		before := typed(out)
		ts.findStartAsks()
		ts.findStartAsks()
		if !asks(ts, id) {
			t.Fatalf("got %+v", ts.Get(id).Record.Claude)
		}
		if typed(out) != before {
			t.Errorf("typed %q", strings.TrimPrefix(typed(out), before))
		}
		if order := ts.waitingOrder(); len(order) != 1 || order[0] != id {
			t.Errorf("needing the user: %q", order)
		}
	})
	t.Run("told of once, however long it's up", func(t *testing.T) {
		_, ts, _, _ := start(t)
		var told []string
		ts.listen(func(_ string, news claudeNews, r store.TabRecord) { told = append(told, newsText(r, news, false)) })
		for range 6 {
			ts.findStartAsks()
		}
		if len(told) != 1 || !strings.HasSuffix(told[0], "needs you: Trust this repository?") {
			t.Errorf("told %q", told)
		}
	})
	t.Run("a key only moves the choice", func(t *testing.T) {
		_, ts, id, _ := start(t)
		ts.findStartAsks()
		ts.findStartAsks()
		ts.Answered(id)
		if !asks(ts, id) {
			t.Errorf("got %+v", ts.Get(id).Record.Claude)
		}
	})
	t.Run("answered, by its first hook", func(t *testing.T) {
		srv, ts, id, _ := start(t)
		ts.findStartAsks()
		ts.findStartAsks()
		if !asks(ts, id) {
			t.Fatal("it never asked")
		}
		hookVia(t, srv, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "startup", SessionID: "s-1B1"})
		if c := ts.Get(id).Record.Claude; c == nil || c.State != "" || c.NeedsYou != "" {
			t.Errorf("got %+v", c)
		}
	})
	t.Run("gone from the screen", func(t *testing.T) {
		srv, ts, id, _ := start(t)
		ts.findStartAsks()
		ts.findStartAsks()
		if !asks(ts, id) {
			t.Fatal("it never asked")
		}
		paint(t, srv, id, strings.Repeat("\n", 80)+idleBox)
		ts.findStartAsks()
		if !asks(ts, id) {
			t.Error("taken off at the first look, which may be part way through drawing")
		}
		ts.findStartAsks()
		if c := ts.Get(id).Record.Claude; c != nil {
			t.Errorf("got %+v, want it as it was", c)
		}
	})
	t.Run("a flag stays when it's gone", func(t *testing.T) {
		srv, ts, id, _ := start(t)
		ts.findStartAsks()
		ts.findStartAsks()
		if _, ok := ts.changeClaude(id, func(c *claude.Session) bool { c.SetFlags("", "Look at this"); return true }); !ok {
			t.Fatal("it never asked")
		}
		paint(t, srv, id, strings.Repeat("\n", 80)+idleBox)
		ts.findStartAsks()
		ts.findStartAsks()
		if c := ts.Get(id).Record.Claude; c == nil || c.Look != "Look at this" || c.State != "" {
			t.Errorf("got %+v", c)
		}
	})
	t.Run("refused, so its program exits", func(t *testing.T) {
		_, ts, id, _ := start(t)
		ts.findStartAsks()
		ts.findStartAsks()
		if !asks(ts, id) {
			t.Fatal("it never asked")
		}
		var told []claudeNews
		ts.listen(func(_ string, news claudeNews, _ store.TabRecord) { told = append(told, news) })
		ts.mu.Lock()
		e := ts.tabs[id]
		why := closeReason(e, "its program exited")
		ts.mu.Unlock()
		ts.dropped(e)
		if len(told) != 0 || why != "its program exited" {
			t.Errorf("told %v, and it closed because %q", told, why)
		}
	})
	t.Run("one that was paused is again once it's answered", func(t *testing.T) {
		srv, ts, id, _ := start(t)
		since := time.Unix(100, 0)
		ts.update(id, func(r *store.TabRecord) bool {
			r.Claude = &claude.Session{ID: "s-1B1", State: claude.Paused, Since: since, LastPrompt: "Filter the list"}
			return true
		})
		ts.findStartAsks()
		ts.findStartAsks()
		if !asks(ts, id) {
			t.Fatalf("got %+v", ts.Get(id).Record.Claude)
		}
		back := store.TabRecord{Claude: &claude.Session{}}
		if stillStopped(&back, ts.Get(id).Record.Claude); back.Claude.State != claude.Paused {
			t.Errorf("started again while it asks, it's %+v", back.Claude)
		}
		if r := asleepRecord(ts.Get(id).Record); r.Claude.State != claude.Paused || r.Claude.AtStart {
			t.Errorf("put to sleep while it asks, it's %+v", r.Claude)
		}
		hookVia(t, srv, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
		if c := ts.Get(id).Record.Claude; c.State != claude.Paused || !c.Since.Equal(since) || c.NeedsYou != "" {
			t.Errorf("got %+v", c)
		}
	})
}

// The weekly run stopped at a question before it began has no conversation to
// keep, so ending it closes its tab.
func TestEndingAnImproverThatNeverBeganClosesIt(t *testing.T) {
	srv, ts, _, _ := improveServer(t)
	s, err := srv.openImprover(weekly.Opening{Key: "W52", Title: "x", Cwd: t.TempDir(), Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	ts.update(s.Tab, func(r *store.TabRecord) bool {
		c := claude.AsksAtStart(claude.Session{ID: "sess-1"}, "Trust this repository?", time.Now())
		r.Claude = &c
		return true
	})
	if look := srv.lookImprover(s.Tab); look.Begun || look.Waiting {
		t.Errorf("it looks like %+v", look)
	}
	if err := srv.endImprover(s.Tab); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "its tab to close", func() bool { return ts.Get(s.Tab) == nil })
}

// What it asks is read off the screen, whatever the question.
func TestStartAsk(t *testing.T) {
	for name, c := range map[string]struct{ screen, want string }{
		"trust":             {repoAsk, "Trust this repository?"},
		"sign in":           {"Select login method:\n\n ❯ 1. Claude account\n   2. Console account", "Select login method:"},
		"a theme, in a box": {"╭──────────────╮\n│ Choose a theme?  │\n│ ❯ 1. Dark    │\n│   2. Light   │", "Choose a theme?"},
		"no question":       {"This session is 5d old.\n\n ❯ 1. Resume from summary\n   2. Resume full session as-is", "a question on its screen"},
		"starting":          {"Loading…", ""},
		"at its prompt":     {repoAsk + "\n" + idleBox, ""},
	} {
		if got := startAsk(strings.Split(c.screen, "\n")); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Only a Claude InOut has had no hook from is looked at.
func TestWhoMayAskAtItsStart(t *testing.T) {
	is := store.TabRecord{Kind: "claude"}
	for name, c := range map[string]struct {
		change func(r *store.TabRecord)
		want   bool
	}{
		"new":            {func(*store.TabRecord) {}, true},
		"brought back":   {func(r *store.TabRecord) { r.Claude = &claude.Session{ID: "s"} }, true},
		"already marked": {func(r *store.TabRecord) { r.Claude = &claude.Session{State: claude.NeedsYou, AtStart: true} }, true},
		"heard from":     {func(r *store.TabRecord) { r.Claude = &claude.Session{PID: 7} }, false},
		"paused":         {func(r *store.TabRecord) { r.Claude = &claude.Session{State: claude.Paused} }, true},
		"on an error":    {func(r *store.TabRecord) { r.Claude = &claude.Session{State: claude.Error} }, false},
		"working":        {func(r *store.TabRecord) { r.Claude = &claude.Session{State: claude.Working} }, false},
		"asleep":         {func(r *store.TabRecord) { r.Asleep = true }, false},
		"waking":         {func(r *store.TabRecord) { r.Waking = true }, false},
		"closing":        {func(r *store.TabRecord) { r.Closing = true }, false},
		"a shell":        {func(r *store.TabRecord) { r.Kind = "shell" }, false},
		"another agent":  {func(r *store.TabRecord) { r.Kind = agentKind }, false},
	} {
		r := is
		c.change(&r)
		if got := mayAskAtStart(r); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
