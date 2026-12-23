package server

import (
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
)

// What A has half typed is still known after a server swap, so a card or a
// forum wake can't paste after it and press Enter.
func TestDraftIsKeptOverAServerSwap(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	srv.keyTyped(id, uv.Key{Code: 'a', Text: "a"})
	sent, _ := sessionTab(t, ts, dir, "1A1", claude.Done)
	srv.keyTyped(sent, uv.Key{Code: 'a', Text: "a"})
	srv.keyTyped(sent, uv.Key{Code: uv.KeyEnter})
	ts.DetachAll()

	next, tabs := startAgain(t)
	eventually(t, 10*time.Second, "1B1 to be back", func() bool { return tabs.Get(id) != nil })
	if !next.wakeFactsOf(id).Draft {
		t.Error("the new server doesn't know of the draft")
	}
	if next.wakeFactsOf(sent).Draft {
		t.Error("a line that was sent came back as a draft")
	}
}

// A program started again has nothing typed into it, so a draft left with
// the old one doesn't hold wakes and cards back for good.
func TestARestartedProgramHasNoDraft(t *testing.T) {
	setup(t)
	oldHolderBin(t)
	ts := newTabs(t)
	tab, err := ts.New("shell", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	ts.setDraft(id, true)
	if got, err := ts.Reload(id); err != nil || got != Restarted {
		t.Fatalf("Reload = %q, %v", got, err)
	}
	if ts.Get(id).Record.Draft {
		t.Error("the new program still holds the old one's draft")
	}
}

// A queues one prompt, types half of the next, and the first is taken up.
func TestAQueuedPromptStartingKeepsWhatWasTypedAfterIt(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	for _, k := range []uv.Key{{Code: 'a', Text: "a"}, {Code: uv.KeyEnter}, {Code: 't', Text: "t"}} {
		srv.keyTyped(id, k)
	}
	srv.claudeMoved(id, claude.Event{Name: "UserPromptSubmit"}, claude.Working, claude.Working)
	if !srv.wakeFactsOf(id).Draft {
		t.Fatal("the queued prompt starting let go of what was typed after it")
	}
	srv.keyTyped(id, uv.Key{Code: uv.KeyEnter})
	if srv.wakeFactsOf(id).Draft {
		t.Fatal("a line that was sent is still a draft")
	}
}

// With Claude set to send with ctrl+enter, no plain enter is ever seen.
func TestAPromptSentWithAnotherEnterLeavesNoDraft(t *testing.T) {
	for name, enter := range map[string]uv.Key{
		"ctrl+enter":        {Code: uv.KeyEnter, Mod: uv.ModCtrl},
		"ctrl+keypad enter": {Code: uv.KeyKpEnter, Mod: uv.ModCtrl},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			id, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
			srv.keyTyped(id, uv.Key{Code: 'a', Text: "a"})
			srv.keyTyped(id, enter)
			if !srv.wakeFactsOf(id).Draft {
				t.Fatal("an enter that may only be a new line cleared the draft")
			}
			srv.claudeMoved(id, claude.Event{Name: "UserPromptSubmit"}, claude.Done, claude.Working)
			if srv.wakeFactsOf(id).Draft {
				t.Fatal("a prompt that was sent is still a draft")
			}
		})
	}
}

func TestKeypadEnterSendsADraft(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	srv.keyTyped(id, uv.Key{Code: 'a', Text: "a"})
	srv.keyTyped(id, uv.Key{Code: uv.KeyKpEnter})
	if srv.wakeFactsOf(id).Draft {
		t.Fatal("still a draft after the keypad's enter")
	}
}

// The same as a queued prompt starting, with the server swapped in between.
func TestAQueuedPromptStartingAfterASwapKeepsWhatWasTyped(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.keyTyped(id, uv.Key{Code: 't', Text: "t"})
	ts.DetachAll()

	next, tabs := startAgain(t)
	eventually(t, 10*time.Second, "1B1 to be back", func() bool { return tabs.Get(id) != nil })
	next.claudeMoved(id, claude.Event{Name: "UserPromptSubmit"}, claude.Working, claude.Working)
	if !next.wakeFactsOf(id).Draft {
		t.Fatal("the queued prompt starting let go of what was typed before the swap")
	}
}

// A types half a line, Claude asks for permission, and A's enter or ctrl+c
// answers that: the half line is still under the question.
func TestAnsweringAnAskKeepsWhatWasTypedBeforeIt(t *testing.T) {
	for name, k := range map[string]uv.Key{
		"enter":        {Code: uv.KeyEnter},
		"keypad enter": {Code: uv.KeyKpEnter},
		"ctrl+enter":   {Code: uv.KeyEnter, Mod: uv.ModCtrl},
		"ctrl+c":       {Code: 'c', Mod: uv.ModCtrl},
	} {
		t.Run(name, func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			id, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
			srv.keyTyped(id, uv.Key{Code: 'a', Text: "a"})
			changeClaude(ts, id, func(c *claude.Session) { c.State = claude.NeedsYou })
			srv.keyTyped(id, k)
			srv.claudeMoved(id, claude.Event{Name: "UserPromptSubmit"}, claude.Working, claude.Working)
			if !srv.wakeFactsOf(id).Draft {
				t.Fatal("answering let go of the half line")
			}
			changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Working })
			srv.keyTyped(id, uv.Key{Code: uv.KeyEnter})
			if srv.wakeFactsOf(id).Draft {
				t.Fatal("a line that was sent is still a draft")
			}
		})
	}
}

// A line a session leaves unsent comes after any enter A pressed before it.
func TestAQueuedPromptStartingKeepsALineASessionLeft(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, _ := sessionTab(t, ts, dir, "1B1", claude.Working)
	srv.keyTyped(id, uv.Key{Code: uv.KeyEnter, Mod: uv.ModShift})
	if err := srv.typeInto(id, "a line left for A", false); err != nil {
		t.Fatal(err)
	}
	inputSettled(t, srv, id)
	srv.claudeMoved(id, claude.Event{Name: "UserPromptSubmit"}, claude.Working, claude.Working)
	if !srv.wakeFactsOf(id).Draft {
		t.Fatal("the queued prompt starting let go of the line that was left")
	}
}
