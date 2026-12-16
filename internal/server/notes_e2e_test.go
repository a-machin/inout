package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	notesbuiltin "github.com/AaronMachin/inout/internal/builtin/notes"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// Importing notes registers it, which would start it in every test here
// that loads plugins. Only the notes tests want it, so they register it
// themselves.
func init() { plugin.ForgetBuiltin("notes") }

// notesServer is a server listening on the test's socket, with the notes
// built-in registered and running: a space tab's program reaches it through
// INOUT_SOCKET, as in a real InOut. Claude's record runs fakeClaude, or a
// program that isn't there when it's "": never the real claude.
func notesServer(t *testing.T, fakeClaude string) (*Server, *Tabs) {
	t.Helper()
	return notesServerWith(t, fakeClaude, nil)
}

// notesServerWith is notesServer with projects, which it has from the start:
// a plugin reads them as it starts.
func notesServerWith(t *testing.T, fakeClaude string, projects *work.Store) (*Server, *Tabs) {
	t.Helper()
	plugin.RegisterBuiltin(notesbuiltin.Builtin())
	t.Cleanup(func() { plugin.ForgetBuiltin("notes") })
	if fakeClaude == "" {
		fakeClaude = filepath.Join(t.TempDir(), "no-claude")
	}
	// The floatterm's Asks are read from a file that isn't there: never A's.
	notes, err := json.Marshal(map[string]string{"claude": fakeClaude, "floattermAsks": filepath.Join(t.TempDir(), "no-asks.json")})
	if err != nil {
		t.Fatal(err)
	}
	ts := newTabs(t)
	set := ts.cfg()
	set.Plugins = map[string]json.RawMessage{"notes": notes}
	ts.setSettings(set)
	srv := newServer(ts, "test")
	srv.work = projects
	t.Cleanup(srv.close)
	go srv.readEvents()
	srv.loadPlugins()
	ln, err := listen(paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	srv.wg.Add(1)
	go srv.accept(ln)
	t.Cleanup(func() { ln.Close() })
	waitPlugin(t, srv, "notes", plugin.StateRunning)
	return srv, ts
}

// TestNotesE2EOpenNotesSpace: a window opens the notes space, and its tab is
// inout builtin notes notebook, the editor, which saves what's typed. At the
// top level that's the main harness's notes file.
func TestNotesE2EOpenNotesSpace(t *testing.T) {
	dir := setup(t)
	srv, ts := notesServer(t, "")
	for _, d := range srv.host.Catalogue().Dropped {
		if d.Plugin == "notes" {
			t.Errorf("notes lost %s: %s", d.What, d.Reason)
		}
	}

	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	x := tab.Record.ID
	w := windowOn(t, srv, x)
	w.send(protocol.Message{Type: protocol.TypeNew, FloatOf: x, Space: "notes.project"})
	var f *Tab
	eventually(t, 10*time.Second, "the Notes space tab", func() bool {
		f = spaceTabOf(ts, x, "notes/notes.project")
		return f != nil
	})
	want := []string{os.Getenv("INOUT_BIN"), "builtin", "notes", "notebook"}
	if !slices.Equal(f.Record.Argv, want) || f.Record.Name != "Notes" {
		t.Fatalf("the space tab runs %q, named %q; want %q", f.Record.Argv, f.Record.Name, want)
	}
	screen := func() string { return lastLines(f.Term, 24) }
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the Notes tab shows %q", screen())
		}
	})
	eventually(t, 10*time.Second, "the editor to be ready", func() bool { return strings.Contains(screen(), "saved") })
	w.send(protocol.Message{Type: protocol.TypePaste, Tab: f.Record.ID, Text: "ring the bank"})
	path := filepath.Join(paths.Harness(), "notes.md")
	eventually(t, 10*time.Second, "the notes to be saved in "+path, func() bool {
		b, err := os.ReadFile(path)
		return err == nil && strings.Contains(string(b), "ring the bank")
	})
}

// openNotes has w open tab owner's notes, and gives their tab and what its
// screen shows.
func openNotes(t *testing.T, ts *Tabs, w *testClient, owner string) (*Tab, func() string) {
	t.Helper()
	w.send(protocol.Message{Type: protocol.TypeNew, FloatOf: owner, Space: "notes.project"})
	var f *Tab
	eventually(t, 10*time.Second, "the Notes space tab", func() bool {
		f = spaceTabOf(ts, owner, "notes/notes.project")
		return f != nil
	})
	screen := func() string { return lastLines(f.Term, 24) }
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the Notes tab shows %q", screen())
		}
	})
	return f, screen
}

// typeKeys types text in tab as a window does, a key each, "\n" as Enter.
func typeKeys(w *testClient, tab, text string) {
	for _, r := range text {
		k := protocol.Key{Code: r, Text: string(r)}
		if r == '\n' {
			k = protocol.Key{Code: '\r'}
		}
		w.send(protocol.Message{Type: protocol.TypeKey, Tab: tab, Key: &k})
	}
}

// TestNotesE2EOpenAgain: A types in the notes, closes them at once (the
// window then shows only the tab under them) and opens them again: the text
// is there, and in the file though nothing showed the editor as it saved.
func TestNotesE2EOpenAgain(t *testing.T) {
	dir := setup(t)
	srv, ts := notesServer(t, "")
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	x := tab.Record.ID
	w := windowOn(t, srv, x)
	f, screen := openNotes(t, ts, w, x)
	w.show(x, 80, 24, f.Record.ID)
	eventually(t, 10*time.Second, "the editor to be ready", func() bool { return strings.Contains(screen(), "saved") })
	typeKeys(w, f.Record.ID, "ring the bank")
	w.show(x, 80, 24, x)
	path := filepath.Join(paths.Harness(), "notes.md")
	eventually(t, 10*time.Second, "the notes to be saved in "+path, func() bool {
		b, err := os.ReadFile(path)
		return err == nil && string(b) == "ring the bank"
	})
	again, screen := openNotes(t, ts, w, x)
	if again.Record.ID != f.Record.ID {
		t.Fatalf("opening them again made tab %s, want %s", again.Record.ID, f.Record.ID)
	}
	eventually(t, 5*time.Second, "the text to show", func() bool { return strings.Contains(screen(), "ring the bank") })
}

// TestNotesE2ETypedAsTheyOpen: what A types before the editor is up is all
// there once it is: the window sends what it held as soon as the tab is
// listed, when its program has only just started.
func TestNotesE2ETypedAsTheyOpen(t *testing.T) {
	dir := setup(t)
	srv, ts := notesServer(t, "")
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	x := tab.Record.ID
	w := windowOn(t, srv, x)
	f, _ := openNotes(t, ts, w, x)
	long := strings.Repeat("a long line pasted ", 150) // past a terminal's 1024 bytes for a line
	typeKeys(w, f.Record.ID, "one\ntwo\n")
	w.send(protocol.Message{Type: protocol.TypePaste, Tab: f.Record.ID, Text: long + "\nend"})
	want := "one\ntwo\n" + long + "\nend"
	path := filepath.Join(paths.Harness(), "notes.md")
	var got string
	eventually(t, 10*time.Second, "all that was typed to be saved", func() bool {
		b, _ := os.ReadFile(path)
		got = string(b)
		if got != want && len(got) > 0 {
			t.Logf("the file holds %d bytes: %.30q…%q", len(got), got, got[max(len(got)-30, 0):])
		}
		return got == want
	})
}

// notesProjects is a notes server with the projects Alpha and Beta, and a
// way to open a shell in one ("" is the top level).
func notesProjects(t *testing.T) (srv *Server, ts *Tabs, shell func(name, project string) string) {
	t.Helper()
	dir := setup(t)
	ws, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Alpha", "Beta"} {
		if _, err := ws.Create(name, "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	srv, ts = notesServerWith(t, "", ws)
	return srv, ts, func(name, project string) string {
		t.Helper()
		tab, err := ts.New("shell", dir, name, nil)
		if err != nil {
			t.Fatal(err)
		}
		inProject(ts, tab.Record.ID, project, "", "", "")
		return tab.Record.ID
	}
}

// notesSaved waits for project's notes.md to be want.
func notesSaved(t *testing.T, project, want string) {
	t.Helper()
	path, got := filepath.Join(paths.ProjectDir(project), "notes.md"), ""
	defer func() {
		if t.Failed() {
			t.Logf("%s's notes are %q", project, got)
		}
	}()
	eventually(t, 10*time.Second, project+"'s notes to be "+want, func() bool {
		b, _ := os.ReadFile(path)
		got = string(b)
		return got == want
	})
}

// notesTabs is every tab there is with a project's notes in it.
func notesTabs(ts *Tabs) (ids []string) {
	for _, tab := range ts.List() {
		if tab.Record.Space == "notes/notes.project" {
			ids = append(ids, tab.Record.ID)
		}
	}
	return ids
}

// TestNotesE2EOwnerMovesProject: b1 moves from Beta to Alpha with Beta's
// notes open in it. What was typed is in Beta's file, and Alpha's notes,
// opened from b1 after that, are Alpha's file.
func TestNotesE2EOwnerMovesProject(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1 := shell("b1", "beta")
	w := windowOn(t, srv, b1)
	f, screen := openNotes(t, ts, w, b1)
	eventually(t, 10*time.Second, "the editor to be ready", func() bool { return strings.Contains(screen(), "saved") })
	typeKeys(w, f.Record.ID, "milk")
	eventually(t, 10*time.Second, "milk to show", func() bool { return strings.Contains(screen(), "milk") })
	w.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: b1, Project: "alpha"})
	eventually(t, 10*time.Second, "b1 to move", func() bool { return ts.Get(b1).Record.ProjectID == "alpha" })
	notesSaved(t, "beta", "milk")

	var alpha *Tab
	eventually(t, 10*time.Second, "Alpha's notes to open", func() bool {
		w.send(protocol.Message{Type: protocol.TypeNew, FloatOf: b1, Space: "notes.project"})
		alpha = spaceTabOf(ts, b1, "notes/notes.project")
		if alpha == nil {
			return false
		}
		shows := lastLines(alpha.Term, 24)
		return strings.Contains(shows, "saved") && !strings.Contains(shows, "milk")
	})
	typeKeys(w, alpha.Record.ID, "eggs")
	notesSaved(t, "alpha", "eggs")
	notesSaved(t, "beta", "milk")
}

// TestNotesE2EMoveSavesWhatWasJustTyped: the move comes right behind the
// keys, before the editor has saved them, and even before it has started.
func TestNotesE2EMoveSavesWhatWasJustTyped(t *testing.T) {
	for name, ready := range map[string]bool{"the editor up": true, "the editor starting": false} {
		t.Run(name, func(t *testing.T) {
			srv, ts, shell := notesProjects(t)
			b1 := shell("b1", "beta")
			w := windowOn(t, srv, b1)
			f, screen := openNotes(t, ts, w, b1)
			if ready {
				eventually(t, 10*time.Second, "the editor to be ready", func() bool { return strings.Contains(screen(), "saved") })
			}
			want := "milk and eggs, and bread" // well inside the 1024 bytes a terminal holds unread
			typeKeys(w, f.Record.ID, want)
			w.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: b1, Project: "alpha"})
			eventually(t, 10*time.Second, "b1 to move", func() bool { return ts.Get(b1).Record.ProjectID == "alpha" })
			notesSaved(t, "beta", want)
			if ids := notesTabs(ts); len(ids) != 0 {
				t.Fatalf("moved with notes tabs %v still there", ids)
			}
		})
	}
}

// TestNotesE2EOneEditorForAProject: whichever of a project's tabs the notes
// are asked for of, and however many ask at once, they're in one editor. The
// main agent the project gets later is given the same one, and another
// project's, or the top level's, has its own.
func TestNotesE2EOneEditorForAProject(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1, b2, a1, top := shell("b1", "beta"), shell("b2", "beta"), shell("a1", "alpha"), shell("top", "")
	open := func(owner string) string {
		tab, err := srv.openSpace(owner, "notes.project")
		if err != nil {
			t.Errorf("opening %s's notes: %v", owner, err)
			return ""
		}
		return tab.Record.ID
	}
	got := make(chan string, 8)
	for i := range cap(got) {
		go func() { got <- open([]string{b1, b2}[i%2]) }()
	}
	first := <-got
	for range cap(got) - 1 {
		if id := <-got; id != first {
			t.Fatalf("asked at once, Beta's notes are in %s and %s", first, id)
		}
	}
	main := shell("main", "beta")
	inProject(ts, main, "beta", "planner", "main", "Beta")
	if id := open(main); id != first {
		t.Fatalf("the new main agent's notes are in %s, want %s", id, first)
	}
	if a, o := open(a1), open(top); a == first || o == first || a == o {
		t.Fatalf("Beta's, Alpha's and the top level's notes are in %s, %s and %s", first, a, o)
	}
	if ids := notesTabs(ts); len(ids) != 3 {
		t.Fatalf("notes tabs %v, want three", ids)
	}
}

// TestNotesE2EOwnerEnds: the session the notes are open in ends. What was
// typed is saved, and they open in the next session with it, once the first
// editor has gone.
func TestNotesE2EOwnerEnds(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1, b2 := shell("b1", "beta"), shell("b2", "beta")
	w := windowOn(t, srv, b2)
	f, screen := openNotes(t, ts, w, b1)
	eventually(t, 10*time.Second, "the editor to be ready", func() bool { return strings.Contains(screen(), "saved") })
	typeKeys(w, f.Record.ID, "milk")
	eventually(t, 10*time.Second, "milk to show", func() bool { return strings.Contains(screen(), "milk") })
	ts.Close(b1)
	next, err := srv.openSpace(b2, "notes.project")
	if err != nil {
		t.Fatal(err)
	}
	if ids := notesTabs(ts); len(ids) != 1 || ids[0] != next.Record.ID || next.Record.ID == f.Record.ID {
		t.Fatalf("notes tabs %v, asked for %s after %s", ids, next.Record.ID, f.Record.ID)
	}
	eventually(t, 10*time.Second, "the text to show", func() bool { return strings.Contains(lastLines(next.Term, 24), "milk") })
	notesSaved(t, "beta", "milk")
}

// TestNotesE2EGoesOnInTheNextSession: the session with the notes ends while A
// is in the middle of them. The next editor has the cursor where it was, so
// the rest of the sentence goes there, in A's own notes as in the project's.
func TestNotesE2EGoesOnInTheNextSession(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	owners := []string{shell("b1", "beta"), shell("b2", "beta"), shell("b3", "beta")}
	w := windowOn(t, srv, owners[2])
	key := func(tab string, code rune) {
		w.send(protocol.Message{Type: protocol.TypeKey, Tab: tab, Key: &protocol.Key{Code: code}})
	}
	var f *Tab
	open := func(owner string, shows string) {
		t.Helper()
		var screen func() string
		f, screen = openNotes(t, ts, w, owner)
		eventually(t, 10*time.Second, "the editor to show "+shows, func() bool { return strings.Contains(screen(), shows) })
	}
	open(owners[0], "saved")
	typeKeys(w, f.Record.ID, "buy milk\nend")
	key(f.Record.ID, uv.KeyUp) // after "buy"
	ts.Close(owners[0])
	open(owners[1], "buy milk")
	typeKeys(w, f.Record.ID, " oat")
	notesSaved(t, "beta", "buy oat milk\nend")

	key(f.Record.ID, uv.KeyTab)
	typeKeys(w, f.Record.ID, "call mum\nend")
	key(f.Record.ID, uv.KeyUp) // after "cal"
	key(f.Record.ID, uv.KeyLeft)
	ts.Close(owners[1])
	open(owners[2], "call mum")
	typeKeys(w, f.Record.ID, "!")
	path := filepath.Join(paths.StateDir(), "notes", "beta.md")
	eventually(t, 10*time.Second, "A's own notes to go on", func() bool {
		b, _ := os.ReadFile(path)
		return string(b) == "ca!ll mum\nend"
	})
	notesSaved(t, "beta", "buy oat milk\nend")
}

// TestNotesE2ERecordAfterStop: a turn of a tab's Claude ends (its Stop
// hook), the small Claude (a fake one, from the settings) runs, and its
// record is written beside the tab's note, and the window sees the tab's
// label.
func TestNotesE2ERecordAfterStop(t *testing.T) {
	dir := setup(t)
	repo := filepath.Join(dir, "work")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "fake-claude")
	reply := `{"result":"","structured_output":{"title":"Fix the deploy","summary":"Deploys fail","mark":"review","for_you":""}}`
	if err := os.WriteFile(fake, []byte("#!/bin/sh\ncat > /dev/null\nprintf '%s' '"+reply+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	transcript, err := filepath.Abs("../builtin/notes/record/testdata/latest.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	srv, ts := notesServer(t, fake)

	tab, err := ts.New("command", repo, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	x, pid := tab.Record.ID, tab.Term.ProgramPID()
	w := windowOn(t, srv, x)
	t.Cleanup(func() {
		if t.Failed() {
			b, _ := os.ReadFile(paths.PluginLog("notes"))
			t.Logf("the notes log:\n%s", b)
		}
	})
	hookVia(t, srv, x, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: repo, TranscriptPath: transcript})
	hookVia(t, srv, x, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "fix it"})
	hookVia(t, srv, x, pid, claude.Event{Name: "Stop", SessionID: "s1"})

	w.next("the tab's label", func(m protocol.Message) bool {
		got, _ := decorationsOf(m, x)
		return m.Type == protocol.TypeTabs && slices.ContainsFunc(got, func(d protocol.Decoration) bool {
			return d.Slot == "tab.label" && d.Text == "review" && d.Style == "accent"
		})
	})
	note := ts.Get(x).Record.NoteID
	base := filepath.Join(repo, ".nvim", "fterm", "notes", note)
	if b, err := os.ReadFile(base + ".claude.json"); note == "" || err != nil || !strings.Contains(string(b), `"title":"Fix the deploy"`) {
		t.Fatalf("the record beside note %q holds %q (%v)", note, b, err)
	}
	if b, err := os.ReadFile(base + ".claude.md"); err != nil || !strings.HasPrefix(string(b), "Fix the deploy\nDeploys fail\n") {
		t.Fatalf(".claude.md holds %q (%v)", b, err)
	}
}

// TestNotesE2EAsk: the prefix then a, and a question typed in InOut's text
// field, opens a Claude tab (a fake claude) with the question and the Ask's
// system prompt, in the asking tab's project and first among its tabs,
// labelled Asks, and the window goes there. The Ask is kept in asks.json.
// It's asked from a float over the tab (its ✎ Notes or ✳ Claude tab, say),
// and the Asks list is used from one too: x closes the Ask, and Enter on it
// then reopens it in the tab's project.
func TestNotesE2EAsk(t *testing.T) {
	dir := setup(t)
	exactClaude(t, dir)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	srv, ts := notesServer(t, "")
	t.Cleanup(func() {
		if t.Failed() {
			b, _ := os.ReadFile(paths.PluginLog("notes"))
			t.Logf("the notes log:\n%s", b)
		}
	})
	add := func(r store.TabRecord) string {
		t.Helper()
		r.ID, r.Kind, r.Cwd, r.Argv = newID(), "shell", dir, ts.shellArgv()
		tab, err := ts.add(r, "", false)
		if err != nil {
			t.Fatal(err)
		}
		return tab.Record.ID
	}
	add(store.TabRecord{})
	main := add(store.TabRecord{ProjectID: "p", Key: "main"})
	asker := add(store.TabRecord{ProjectID: "p", Parent: main})
	float := add(store.TabRecord{FloatOf: asker})
	w := windowOn(t, srv, asker)
	typedIn(t, srv, w, asker)

	w.send(protocol.Message{Type: protocol.TypeCommand, Name: "notes.ask", Tab: float})
	in := w.next("the text field", isType(protocol.TypeInput))
	if in.Title != "Ask a question" || in.Text != "" {
		t.Fatalf("the text field %+v", in)
	}
	question := "Which PR fixed the sign-in redirect?"
	w.send(protocol.Message{Type: protocol.TypeInputAnswer, ID: in.ID, Text: question})

	var ask string
	eventually(t, 10*time.Second, "the Ask's tab", func() bool {
		for _, tab := range ts.List() {
			if tab.Record.Group == "Asks" {
				ask = tab.Record.ID
				return true
			}
		}
		return false
	})
	rec := ts.Get(ask).Record
	if rec.Kind != "claude" || rec.ProjectID != "p" || rec.Name != "Which PR fixed the sign-in red" || rec.Cwd != dir {
		t.Fatalf("the Ask's tab %+v", rec)
	}
	if got := recordIDs(treeOrder(tabRecords(ts.List()), "p")); len(got) != 3 || got[0] != ask {
		t.Fatalf("project p's tabs %v: the Ask isn't first", got)
	}
	args := pluginClaudeArgs(t, dir, ask)
	if len(args) < 4 || !strings.HasPrefix(args[2], "--append-system-prompt=You're running in a tab of InOut") ||
		!slices.Equal(args[len(args)-2:], []string{"--", question}) ||
		!slices.Contains(args, filepath.Join(dir, "home", ".claude", "projects")) {
		t.Fatalf("claude got %q", args)
	}
	eventually(t, 5*time.Second, "the window to go to the Ask", func() bool { return len(srv.windowsOn(ask)) == 1 })
	b, err := os.ReadFile(filepath.Join(paths.PluginData("notes"), "asks.json"))
	if err != nil || !strings.Contains(string(b), `"tab":"`+ask+`"`) || !strings.Contains(string(b), question) {
		t.Fatalf("asks.json %s (%v)", b, err)
	}

	// From the float, x in the Asks list closes it, and Enter on it, now an
	// earlier Ask, opens it again, resuming its session.
	session := ts.Get(ask).Record.ClaudeSession
	w.send(protocol.Message{Type: protocol.TypeListChosen, List: "notes.asks", Row: "open/" + ask, ListKey: "x", Tab: float})
	eventually(t, 10*time.Second, "the Ask to close", func() bool { return ts.Get(ask) == nil })
	eventually(t, 10*time.Second, "its earlier row", func() bool {
		srv.plugMu.Lock()
		defer srv.plugMu.Unlock()
		l := srv.lists["notes.asks"]
		return l != nil && slices.ContainsFunc(l.rows, func(r protocol.ListRow) bool { return r.ID == "earlier/"+session })
	})
	w.send(protocol.Message{Type: protocol.TypeListChosen, List: "notes.asks", Row: "earlier/" + session, ListKey: "enter", Tab: float})
	var again string
	eventually(t, 10*time.Second, "the Ask to open again", func() bool {
		for _, tab := range ts.List() {
			if tab.Record.Group == "Asks" {
				again = tab.Record.ID
				return true
			}
		}
		return false
	})
	if got := recordIDs(treeOrder(tabRecords(ts.List()), "p")); got[0] != again {
		t.Fatalf("project p's tabs %v: the reopened Ask isn't first", got)
	}
	if args := pluginClaudeArgs(t, dir, again); len(args) < 2 || !slices.Equal(args[:2], []string{"--resume", session}) {
		t.Fatalf("claude got %q", args)
	}
}
