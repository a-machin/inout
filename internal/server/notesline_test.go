package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// notesOver has w show the project float on tab notes over tab under.
func notesOver(t *testing.T, srv *Server, w *testClient, under, notes string) {
	t.Helper()
	w.send(protocol.Message{Type: protocol.TypeShow, Focused: notes, Input: true,
		Shown: []protocol.ShownTab{{Tab: under, Cols: 120, Rows: 40}, {Tab: notes, Cols: 90, Rows: 30}}})
	eventually(t, busy, "the notes to show over the tab", func() bool {
		l := srv.lastUsed()
		if l == nil {
			return false
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.focused == notes && l.base == under
	})
}

// The real editor: ctrl+enter puts the line in the session's prompt without
// sending it, and has the window close the float.
func TestCtrlEnterInTheNotesTypesTheLine(t *testing.T) {
	srv, ts, dir := forumServer(t)
	ln, err := listen(paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	srv.wg.Add(1)
	go srv.accept(ln)
	t.Cleanup(func() { ln.Close() })
	id, out := sessionTab(t, ts, dir, "1A1", claude.Done)
	notes := openedNotes(t, srv, forumProject).Record.ID
	w := pipeClient(t, srv)
	w.hello()
	notesOver(t, srv, w, id, notes)
	w.typeText(notes, "ship it")
	eventually(t, 10*time.Second, "the note", func() bool { return strings.Contains(lastLines(ts.Get(notes).Term, 60), "ship it") })
	w.send(protocol.Message{Type: protocol.TypeKey, Tab: notes, Key: &protocol.Key{Code: uv.KeyEnter, Mod: int(uv.ModCtrl)}})
	if m := w.next("the float to be closed", isType(protocol.TypeUncover)); m.Tab != id || !m.Input {
		t.Fatalf("got %+v", m)
	}
	eventually(t, 5*time.Second, "the line at the prompt", func() bool { return strings.Contains(lastLines(ts.Get(id).Term, 60), "ship it") })
	if got := typed(out); got != "" {
		t.Fatalf("it was sent: %q", got)
	}
	if !ts.Get(id).Record.Draft {
		t.Error("the line doesn't count as typed and not sent")
	}
	w.typeText(id, "\r")
	eventually(t, 5*time.Second, "the user's enter to send it", func() bool { return typed(out) == "ship it\n" })
}

func TestALineOfTheNotesIsRefused(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1A1", claude.Done)
	notes := mustNew(t, ts, "command", dir, "Notes", "sleep", "60")
	ts.update(notes, func(r *store.TabRecord) bool { r.Kind, r.ProjectID = "notes", forumProject; return true })
	shell := mustNew(t, ts, "shell", dir, "sh")
	busy := mustNew(t, ts, "shell", dir, "busy")
	typeInShell(t, ts, busy, "sleep 60")
	eventually(t, 10*time.Second, "the shell to be busy", func() bool { return srv.takesLine(busy) != nil })
	line := func(caller, text string) string {
		_, errText := opCallAny(t, srv, "notes-line", caller, map[string]any{"text": text})
		return errText
	}
	refused := func(what, errText, want string) {
		t.Helper()
		if !strings.Contains(errText, want) {
			t.Errorf("%s: %q, want %q", what, errText, want)
		}
	}
	refused("no window", line(notes, "x"), "no session is behind")
	w := pipeClient(t, srv)
	w.hello()
	notesOver(t, srv, w, id, notes)
	refused("another tab", line(shell, "x"), "only the notes")
	refused("an empty line", line(notes, " \t "), "nothing on this line")

	ts.setDraft(id, true)
	refused("half typed", line(notes, "x"), "typed and not sent")
	ts.setDraft(id, false)
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.NeedsYou })
	refused("asking", line(notes, "x"), "asking you something")
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Working })
	if errText := line(notes, "one\nrm \x1b[201~two"); errText != "" {
		t.Errorf("a working Claude: %s", errText)
	}
	refused("a second line", line(notes, "x"), "typed and not sent")
	eventually(t, 5*time.Second, "the line", func() bool { return strings.Contains(lastLines(ts.Get(id).Term, 60), "one rm two") })
	if got := typed(out); got != "" {
		t.Errorf("sent %q", got)
	}

	notesOver(t, srv, w, busy, notes)
	refused("a busy shell", line(notes, "x"), "isn't at a prompt")
	notesOver(t, srv, w, shell, notes)
	if errText := line(notes, "echo hi"); errText != "" {
		t.Errorf("a shell at its prompt: %s", errText)
	}

	// The notes in the main area, and a page over the session.
	w.show(notes, 80, 24, notes)
	eventually(t, 5*time.Second, "the notes on their own", func() bool { return strings.Contains(line(notes, "x"), "no session is behind") })
	w.send(protocol.Message{Type: protocol.TypeShow, Focused: notes,
		Shown: []protocol.ShownTab{{Tab: id, Cols: 120, Rows: 40, Hidden: true}, {Tab: notes, Cols: 90, Rows: 30}}})
	ts.setDraft(id, false)
	time.Sleep(200 * time.Millisecond)
	refused("a page over it", line(notes, "x"), "no session is behind")
}

// What the user types while the line waits its turn is seen, and one given up on is
// never typed later.
func TestALineOfTheNotesLooksAgainAtItsTurn(t *testing.T) {
	was := sendWait
	sendWait = 300 * time.Millisecond
	t.Cleanup(func() { sendWait = was })
	srv, ts, dir := forumServer(t)
	id, _ := sessionTab(t, ts, dir, "1A1", claude.Done)
	notes := mustNew(t, ts, "command", dir, "Notes", "sleep", "60")
	ts.update(notes, func(r *store.TabRecord) bool { r.Kind, r.ProjectID = "notes", forumProject; return true })
	w := pipeClient(t, srv)
	w.hello()
	notesOver(t, srv, w, id, notes)
	raw, _ := json.Marshal(map[string]string{"text": "late"})

	release := heldInput(t, srv, id)
	if _, err := srv.notesLine(notes, raw); err == nil || !strings.Contains(err.Error(), "isn't taking input") {
		t.Errorf("held: %v", err)
	}
	release()
	drained(t, srv, id)
	if ts.Get(id).Record.Draft || strings.Contains(lastLines(ts.Get(id).Term, 60), "late") {
		t.Error("it was typed after being given up on")
	}

	sendWait = 5 * time.Second
	release = heldInput(t, srv, id)
	done := make(chan error, 1)
	go func() { _, err := srv.notesLine(notes, raw); done <- err }()
	queuedFor(t, srv, id)
	ts.setDraft(id, true)
	release()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "typed and not sent") {
		t.Errorf("typed meanwhile: %v", err)
	}
}

// A command an agent typed for the user to run isn't added to.
func TestALineOfTheNotesIsntAddedToAnAgentsCommand(t *testing.T) {
	srv, ts, dir := forumServer(t)
	shell := mustNew(t, ts, "shell", dir, "sh")
	eventually(t, 10*time.Second, "the prompt", func() bool { return srv.takesLine(shell) == nil })
	srv.typeInto(shell, "echo deploy", false)
	drained(t, srv, shell)
	if err := srv.takesLine(shell); err == nil || !strings.Contains(err.Error(), "typed and not sent") {
		t.Errorf("got %v", err)
	}
	srv.typeInto(shell, "", true)
	drained(t, srv, shell)
	eventually(t, 5*time.Second, "the prompt again", func() bool { return srv.takesLine(shell) == nil })
}
