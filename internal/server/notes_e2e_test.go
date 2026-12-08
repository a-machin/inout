package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	notesbuiltin "github.com/AaronMachin/inout/internal/builtin/notes"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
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

// TestNotesE2EOpenNotesSpace: a window runs notes.open, and the tab's ✎
// Notes space tab is inout builtin notes edit, which opens the tab's notes
// file in the edit program.
func TestNotesE2EOpenNotesSpace(t *testing.T) {
	dir := setup(t)
	repo := filepath.Join(dir, "work")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	edited := filepath.Join(dir, "edited")
	edit := filepath.Join(dir, "fake-edit")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + edited + ".tmp && mv " + edited + ".tmp " + edited + "\nexec sleep 60\n"
	if err := os.WriteFile(edit, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.Settings(), []byte(`{"edit": ["`+edit+`", "-R"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, ts := notesServer(t, "")
	for _, d := range srv.host.Catalogue().Dropped {
		if d.Plugin == "notes" {
			t.Errorf("notes lost %s: %s", d.What, d.Reason)
		}
	}

	tab, err := ts.New("shell", repo, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	x := tab.Record.ID
	w := windowOn(t, srv, x)
	// What notes.open does in the window: the command's space, on its tab.
	w.send(protocol.Message{Type: protocol.TypeNew, FloatOf: x, Space: "notes.notes"})
	var f *Tab
	eventually(t, 10*time.Second, "the Notes space tab", func() bool {
		f = spaceTabOf(ts, x, "notes/notes.notes")
		return f != nil
	})
	want := []string{os.Getenv("INOUT_BIN"), "builtin", "notes", "edit"}
	if !slices.Equal(f.Record.Argv, want) || f.Record.Name != "Notes" {
		t.Fatalf("the space tab runs %q, named %q; want %q", f.Record.Argv, f.Record.Name, want)
	}

	var args []string
	t.Cleanup(func() {
		if t.Failed() {
			if g := ts.Get(f.Record.ID); g != nil {
				t.Logf("the Notes tab shows %q", lastLines(g.Term, 20))
			} else {
				t.Logf("the Notes tab has closed")
			}
		}
	})
	eventually(t, 10*time.Second, "the edit program to start", func() bool {
		b, err := os.ReadFile(edited)
		args = strings.Fields(string(b))
		return err == nil && len(args) > 0
	})
	note := ts.Get(x).Record.NoteID
	path := filepath.Join(repo, ".nvim", "fterm", "notes", note+".md")
	if note == "" || !slices.Equal(args, []string{"-R", path}) {
		t.Fatalf("the edit program was given %q; want -R and %s", args, path)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "# "+ts.Get(x).Record.Name+"\n" {
		t.Fatalf("the notes file holds %q (%v)", b, err)
	}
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
