package server

import (
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/work"
)

// paneWake is session 1B1 (id), done unless said, with 1A1 (other) working
// beside it, and a window.
type paneWake struct {
	t         *testing.T
	srv       *Server
	ts        *Tabs
	c         *testClient
	dir       string
	id, other string
	out       string
}

func newPaneWake(t *testing.T, state claude.State) *paneWake {
	t.Helper()
	srv, ts, dir := forumServer(t)
	p := &paneWake{t: t, srv: srv, ts: ts, dir: dir}
	p.id, p.out = sessionTab(t, ts, dir, "1B1", state)
	p.other, _ = sessionTab(t, ts, dir, "1A1", claude.Working)
	p.c = pipeClient(t, srv)
	p.c.hello()
	return p
}

func (p *paneWake) post() work.Post {
	p.t.Helper()
	posted, err := p.srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "One thing", Affects: []string{"1B1"}})
	if err != nil {
		p.t.Fatal(err)
	}
	return posted
}

func (p *paneWake) woken(why string, post work.Post) {
	p.t.Helper()
	eventually(p.t, 10*time.Second, "1B1 to be woken "+why, func() bool { return typed(p.out) == wakeText(post)+"\n" })
}

func (p *paneWake) notWoken(why string, post work.Post) {
	p.t.Helper()
	time.Sleep(100 * time.Millisecond) // for a wake on its way from another goroutine
	inputSettled(p.t, p.srv, p.id)
	if got := typed(p.out); got != "" {
		p.t.Fatalf("%s: typed into: %q", why, got)
	}
	if got := notes(p.t); len(got) != 0 {
		p.t.Fatalf("%s: InOut's notes %q, want none", why, got)
	}
	if got := p.srv.unseenPosts(p.id); len(got) != 1 || got[0].ID != post.ID {
		p.t.Fatalf("%s: the posts waiting are %+v, want %s", why, got, post.ID)
	}
}

func TestAPostWakesAPaneWithoutTheKeys(t *testing.T) {
	p := newPaneWake(t, claude.Done)
	p.c.showPanes(p.other, p.id)
	p.woken("in view without the keys", p.post())
}

func TestAPaneThatFinishesIsWokenForAWaitingPost(t *testing.T) {
	p := newPaneWake(t, claude.Working)
	p.c.showPanes(p.other, p.id)
	post := p.post()
	p.notWoken("while it works", post)
	hookVia(t, p.srv, p.id, pidOf(p.ts, p.id), claude.Event{Name: "Stop", SessionID: "s-1B1"})
	p.woken("once it finished", post)
}

func TestAPostWaitsForThePaneWithTheKeys(t *testing.T) {
	p := newPaneWake(t, claude.Done)
	p.c.showPanes(p.id, p.other)
	post := p.post()
	p.notWoken("with the keys", post)
	p.c.showPanes(p.other, p.id)
	p.woken("once the keys moved to the other pane", post)
}

// The window is moved by the server and has said nothing since.
func TestAGotoToAnotherPaneLetsAPostIn(t *testing.T) {
	p := newPaneWake(t, claude.Done)
	p.c.showPanes(p.id, p.other)
	post := p.post()
	p.notWoken("with the keys", post)
	window(p.srv).goTo(p.other)
	p.c.focusedOn(p.other)
	p.woken("once a goto moved the keys", post)
}

func TestAHalfTypedPaneIsntWoken(t *testing.T) {
	p := newPaneWake(t, claude.Done)
	p.c.showPanes(p.id, p.other)
	p.c.typeText(p.id, "let's")
	eventually(t, 10*time.Second, "the draft to be noted", func() bool { return p.srv.wakeFactsOf(p.id).Draft })
	p.c.showPanes(p.other, p.id)
	p.notWoken("half typed", p.post())
}

func TestAPaneWithTheKeysInAnotherWindowIsHeld(t *testing.T) {
	p := newPaneWake(t, claude.Done)
	p.c.showPanes(p.other, p.id)
	second := pipeClient(t, p.srv)
	second.hello()
	second.showPanes(p.id)
	post := p.post()
	p.notWoken("with the keys in the second window", post)
	second.showPanes(p.other)
	p.woken("once no window has the keys in it", post)
}

// A float over the pane with the keys holds that pane, as it does with no
// split, and none beside it.
func TestAFloatOverTheSplitChangesNothing(t *testing.T) {
	p := newPaneWake(t, claude.Done)
	overSplit := func(owner, pane string) {
		t.Helper()
		fl, err := ownedShell(p.ts, owner, p.dir)
		if err != nil {
			t.Fatal(err)
		}
		p.c.send(protocol.Message{Type: protocol.TypeShow, Focused: fl.Record.ID, Input: true, Shown: []protocol.ShownTab{
			{Tab: owner, Cols: 60, Rows: 20}, {Tab: fl.Record.ID, Cols: 50, Rows: 15}, {Tab: pane, Cols: 60, Rows: 20, Pane: true}}})
		p.c.took()
	}
	overSplit(p.id, p.other)
	post := p.post()
	p.notWoken("under its own float", post)
	overSplit(p.other, p.id)
	p.woken("beside the tab the float is over", post)
}

// The keys go into the pane between the wake being decided and typed.
func TestAWakeThatMetTheKeysGoesInOnceTheyLeave(t *testing.T) {
	p := newPaneWake(t, claude.Done)
	show := func(on, pane string) { // the same size each time, so nothing waits on the held queue
		t.Helper()
		p.c.send(protocol.Message{Type: protocol.TypeShow, Focused: on, Input: true, Shown: []protocol.ShownTab{
			{Tab: on, Cols: 60, Rows: 20}, {Tab: pane, Cols: 60, Rows: 20, Pane: true}}})
		p.c.took()
	}
	show(p.other, p.id)
	inputSettled(t, p.srv, p.id)
	release := heldInput(t, p.srv, p.id)
	post := p.post()
	if !p.srv.wakeFactsOf(p.id).Starting {
		t.Fatal("no wake was on its way")
	}
	show(p.id, p.other)
	release()
	p.notWoken("with the keys by the time of typing", post)
	show(p.other, p.id)
	p.woken("once the keys left", post)
	time.Sleep(200 * time.Millisecond)
	if got := typed(p.out); got != wakeText(post)+"\n" {
		t.Fatalf("woken more than once: %q", got)
	}
}

// Its record says done, and the shell has the terminal.
func TestASuspendedPaneIsntTriedOverAndOver(t *testing.T) {
	srv, ts, dir := forumServer(t)
	other, _ := sessionTab(t, ts, dir, "1A1", claude.Working)
	id, pid, out := claudeInShell(t, ts, dir, "1B1")
	c := pipeClient(t, srv)
	c.hello()
	c.showPanes(other, id)
	suspend(t, ts, id, pid)
	if _, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "note", Text: "One thing", Affects: []string{"1B1"}}); err != nil {
		t.Fatal(err)
	}
	drained(t, srv, id)
	for range 20 {
		if srv.wakeFactsOf(id).Starting {
			t.Fatal("the wake is being tried again")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := typed(out); got != "" {
		t.Fatalf("typed into: %q", got)
	}
}

// A goto to the pane that already has the keys leaves the others panes.
func TestAGotoToThePaneWithTheKeysStillLetsTheOtherBeWoken(t *testing.T) {
	p := newPaneWake(t, claude.Done)
	p.c.showPanes(p.other, p.id)
	window(p.srv).goTo(p.other)
	p.woken("after a goto to the pane with the keys", p.post())
}

func TestASleepingPaneIsGivenItsPostOnceItIsUp(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	wakesInto(t, drawBox+"; "+wokenCat())
	if len(srv.sleepIdle(later2h())) != 1 {
		t.Fatal("it didn't go to sleep")
	}
	other, err := ts.New("command", t.TempDir(), "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	c := pipeClient(t, srv)
	c.hello()
	on := other.Record.ID
	c.send(protocol.Message{Type: protocol.TypeShow, Focused: on, Input: true, Shown: []protocol.ShownTab{
		{Tab: on, Cols: 80, Rows: 24}, {Tab: id, Cols: 80, Rows: 24, Pane: true}}})
	c.took()
	post, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "note", Text: "One thing", Affects: []string{"1B1"}})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 15*time.Second, "it to wake", func() bool { return !asleep(ts, id) })
	hookVia(t, srv, id, ts.Get(id).Term.ProgramPID(), claude.Event{Name: "SessionStart", Source: "resume", SessionID: "s-1B1"})
	waitWoken(t, wakeText(post))
}

// A builder in view without the keys ends its turn with a command still
// running in the background, so it goes on saying working.
func TestAPaneWithWorkInTheBackgroundIsWoken(t *testing.T) {
	start := func(t *testing.T) (p *paneWake, show func(on, other string), hook func(claude.Event)) {
		t.Helper()
		srv, ts, dir := forumServer(t)
		p = &paneWake{t: t, srv: srv, ts: ts, dir: dir}
		p.id, p.out = boxedTab(t, ts, dir, "1B1", emptyBox)
		p.other, _ = sessionTab(t, ts, dir, "1A1", claude.Working)
		p.c = pipeClient(t, srv)
		p.c.hello()
		show = func(on, other string) {
			p.c.send(protocol.Message{Type: protocol.TypeShow, Focused: on, Input: true, Shown: []protocol.ShownTab{
				{Tab: on, Cols: 80, Rows: 24}, {Tab: other, Cols: 80, Rows: 24, Pane: true}}})
			p.c.took()
		}
		hook = func(e claude.Event) {
			t.Helper()
			e.SessionID = "s-1B1"
			hookVia(t, srv, p.id, pidOf(ts, p.id), e)
		}
		return p, show, hook
	}
	t.Run("a post that waited for its turn to end", func(t *testing.T) {
		p, show, hook := start(t)
		show(p.other, p.id)
		post := p.post()
		p.notWoken("in the middle of a turn", post)
		hook(claude.Event{Name: "Stop", Running: 1})
		p.woken("once its turn is over", post)
	})
	t.Run("the keys in it", func(t *testing.T) {
		p, show, hook := start(t)
		show(p.id, p.other)
		hook(claude.Event{Name: "Stop", Running: 1})
		post := p.post()
		p.notWoken("with the keys in it", post)
		show(p.other, p.id)
		p.woken("once the keys leave", post)
	})
	t.Run("half a line typed", func(t *testing.T) {
		p, show, hook := start(t)
		show(p.other, p.id)
		hook(claude.Event{Name: "Stop", Running: 1})
		p.srv.keyTyped(p.id, uv.Key{Code: 'a', Text: "a"})
		post := p.post()
		p.notWoken("with half a line typed", post)
		hook(claude.Event{Name: "UserPromptSubmit"}) // one Claude started itself
		hook(claude.Event{Name: "Stop", Running: 1})
		p.notWoken("with the half line still there", post)
		p.srv.keyTyped(p.id, uv.Key{Code: uv.KeyEnter})
		hook(claude.Event{Name: "UserPromptSubmit", Prompt: "a"})
		hook(claude.Event{Name: "Stop", Running: 1})
		p.woken("once the line was sent", post)
	})
}
