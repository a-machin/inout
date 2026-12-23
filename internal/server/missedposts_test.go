package server

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/work"
)

func postToMain(t *testing.T, srv *Server, text string) work.Post {
	t.Helper()
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "1C1"}, Kind: "status", Text: text, Affects: []string{"main"}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func file(t *testing.T, dir, name, text string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A main agent that ends its turn with something still running in the
// background (a command watching the forum, say) is at its prompt though it
// says working: it is woken for the post that waited, and for each after it.
func TestPostWakesWithWorkInTheBackground(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := boxedTab(t, ts, dir, "main", emptyBox)
	hook := func(e claude.Event) {
		t.Helper()
		e.SessionID = "s-main"
		hookVia(t, srv, id, pidOf(ts, id), e)
	}
	first := postToMain(t, srv, "First")
	time.Sleep(200 * time.Millisecond)
	if got := typed(out); got != "" {
		t.Fatalf("typed into the middle of a turn: %q", got)
	}
	hook(claude.Event{Name: "Stop", Running: 1})
	want := wakeText(first) + "\n"
	eventually(t, busy, "the post that waited", func() bool { return typed(out) == want })
	if got := claudeState(ts.Get(id).Record); got != claude.Working {
		t.Fatalf("it says %q with work still running", got)
	}
	// Its turn on that post ends the same way, having never been done.
	hook(claude.Event{Name: "UserPromptSubmit", Prompt: wakeText(first)})
	hook(claude.Event{Name: "Stop", Running: 1})
	second := postToMain(t, srv, "Second")
	want += wakeText(second) + "\n"
	eventually(t, busy, "a post while it is idle", func() bool { return typed(out) == want })
	stillTyped(t, srv, id, out, want)
	eventually(t, busy, "the notes", func() bool { return slices.Equal(notes(t), []string{"woke main", "woke main"}) })
}

// Work in the background can put a question up with no turn going, and Enter
// would answer it: nothing is typed until the prompt box is back.
func TestPostWaitsForAQuestionFromTheBackground(t *testing.T) {
	old := lookAgain
	lookAgain = 50 * time.Millisecond
	t.Cleanup(func() { lookAgain = old })
	srv, ts, dir := forumServer(t)
	asked := filepath.Join(dir, "answered")
	id, out := boxedTab(t, ts, dir, "main", permAsk, "(while [ ! -e "+asked+" ]; do sleep 0.05; done; printf '\\033[2J\\033[H'; cat "+file(t, dir, "box", emptyBox+"\n")+") & true")
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "Stop", SessionID: "s-main", Running: 1})
	p := postToMain(t, srv, "Done")
	time.Sleep(300 * time.Millisecond)
	if got := typed(out); got != "" {
		t.Fatalf("typed at a question: %q", got)
	}
	file(t, dir, "answered", "")
	eventually(t, busy, "the post once the question has gone", func() bool { return typed(out) == wakeText(p)+"\n" })
}

// A card sent to a main agent with work in the background goes at once.
func TestCardGoesWithWorkInTheBackground(t *testing.T) {
	srv, ts, dir := forumServer(t)
	tab := boardTab(t, ts, dir)
	id, out := boxedTab(t, ts, dir, "main", emptyBox)
	card := addCard(t, srv, tab, map[string]any{"title": "Retry"})
	holdsCard(t, srv, tab, card)
	hookVia(t, srv, id, pidOf(ts, id), claude.Event{Name: "Stop", SessionID: "s-main", Running: 1})
	eventually(t, busy, "the card", func() bool { return typed(out) == boardPrompt(card)+"\n" })
}

// A session left saying working, by a server that didn't keep that its turn
// was over or by a Stop hook that never arrived, is found out from its
// transcript, and given what waited. One whose transcript stops part way
// through a turn is left alone, however long it has been quiet.
func TestStuckSessionRecovers(t *testing.T) {
	const (
		reply = `{"type":"assistant","message":{"content":[]},"timestamp":"2026-12-23T06:00:05Z"}` + "\n"
		ended = `{"type":"system","subtype":"turn_duration","timestamp":"2026-12-23T06:00:07Z"}` + "\n"
	)
	for _, tc := range []struct {
		name, transcript string
		age              time.Duration
		prompted         bool // sent a prompt since the transcript was written
		woken            bool
	}{
		{"its turn ended", reply + ended, time.Minute, false, true},
		{"quiet part way through a turn", ended + reply, time.Hour, false, false},
		{"only just ended", reply + ended, 0, false, false},
		{"a new turn has just begun", reply + ended, time.Minute, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ts, dir := forumServer(t)
			id, out := boxedTab(t, ts, dir, "main", emptyBox)
			path := file(t, dir, "transcript.jsonl", tc.transcript)
			at := time.Now().Add(-tc.age)
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
			changeClaude(ts, id, func(c *claude.Session) {
				c.Transcript = path
				if tc.prompted {
					c.PromptAt = time.Now()
				}
			})
			p := postToMain(t, srv, "Done")
			ts.checkClaudesOnce()
			if tc.woken {
				eventually(t, busy, "the wake", func() bool { return typed(out) == wakeText(p)+"\n" })
				return
			}
			time.Sleep(300 * time.Millisecond)
			if got := typed(out); got != "" {
				t.Fatalf("typed into a session in a turn: %q", got)
			}
		})
	}
}

// A prompt taken up by a turn that says nothing of it (one a Stop hook kept
// going, say) holds up what comes after only until that turn is over.
func TestAWakeTakenUpUnheardHoldsNothingUp(t *testing.T) {
	for _, running := range []int{0, 1} {
		srv, ts, dir := forumServer(t)
		id, out := boxedTab(t, ts, dir, "main", emptyBox)
		hook := func(e claude.Event) {
			t.Helper()
			e.SessionID = "s-main"
			hookVia(t, srv, id, pidOf(ts, id), e)
		}
		hook(claude.Event{Name: "Stop", Running: 1})
		first := postToMain(t, srv, "First")
		want := wakeText(first) + "\n"
		eventually(t, busy, "the first wake", func() bool { return typed(out) == want })
		hook(claude.Event{Name: "PreToolUse", ToolName: "Read"})
		hook(claude.Event{Name: "Stop", Running: running})
		second := postToMain(t, srv, "Second")
		want += wakeText(second) + "\n"
		eventually(t, busy, "the second wake", func() bool { return typed(out) == want })
	}
}

// A post that wakes main as it stops, before the server is told of the stop,
// has that stop: one that waited isn't typed as well.
func TestOneWakeForAStopWithWorkInTheBackground(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := boxedTab(t, ts, dir, "main", emptyBox)
	postToMain(t, srv, "Waited")
	changeClaude(ts, id, func(c *claude.Session) { c.TurnEnded = time.Now() })
	p := postToMain(t, srv, "As it stopped")
	want := wakeText(p) + "\n"
	eventually(t, busy, "the wake", func() bool { return typed(out) == want })
	srv.claudeMoved(id, claude.Event{Name: "Stop"}, claude.Working, claude.Working)
	stillTyped(t, srv, id, out, want)
}

// A turn Claude starts itself, as its work in the background finishes, has no
// prompt, and its hook can come before the transcript says anything of it.
func TestATurnItStartedItselfIsNotOver(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, _ := boxedTab(t, ts, dir, "main", emptyBox)
	path := file(t, dir, "transcript.jsonl", `{"type":"system","subtype":"turn_duration","timestamp":"2026-12-23T06:00:07Z"}`+"\n")
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	hook := func(e claude.Event) {
		t.Helper()
		e.SessionID, e.TranscriptPath = "s-main", path
		hookVia(t, srv, id, pidOf(ts, id), e)
	}
	hook(claude.Event{Name: "Stop", Running: 1})
	hook(claude.Event{Name: "UserPromptSubmit"})
	ts.checkClaudesOnce()
	if ts.Get(id).Record.Claude.TurnOver() {
		t.Fatal("the turn it has just started was taken as over")
	}
}

// A server that takes over from one that was waiting for a question to go
// looks for itself.
func TestPostStillWaitsAfterAServerSwap(t *testing.T) {
	old := lookAgain
	lookAgain = time.Second
	t.Cleanup(func() { lookAgain = old })
	srv, ts, dir := forumServer(t)
	id, out := boxedTab(t, ts, dir, "main", emptyBox)
	p := postToMain(t, srv, "Done")
	changeClaude(ts, id, func(c *claude.Session) { c.TurnEnded = time.Now() })
	other, _ := sessionTab(t, ts, dir, "1A1", claude.Working)
	srv.cameBackAsleep(id)
	c := pipeClient(t, srv) // the window is back while it waits
	c.hello()
	c.show(id, 80, 24, id)
	eventually(t, busy, "the look", func() bool {
		return srv.shownInWindow(id) && !srv.wakeFactsOf(id).Looking
	})
	drained(t, srv, id)
	if got := typed(out); got != "" {
		t.Fatalf("typed while the window that came back shows it: %q", got)
	}
	c.show(other, 80, 24, other)
	eventually(t, busy, "the wake once the window left", func() bool { return typed(out) == wakeText(p)+"\n" })
}
