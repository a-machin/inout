package server

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	notesbuiltin "github.com/AaronMachin/inout/internal/builtin/notes"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// notesOfProject is project's notes tabs.
func notesOfProject(ts *Tabs, project string) (ids []string) {
	for _, tab := range ts.List() {
		if tab.Record.Kind == "notes" && tab.Record.ProjectID == project {
			ids = append(ids, tab.Record.ID)
		}
	}
	return ids
}

// openedNotes is project's notes tab, opened if need be, with its editor up.
func openedNotes(t *testing.T, srv *Server, project string) *Tab {
	t.Helper()
	id, err := srv.ensureNotesTab(project)
	if err != nil {
		t.Fatal(err)
	}
	tab := srv.tabs.Get(id)
	upNotes(t, tab)
	return tab
}

// upNotes waits for the editor in tab to be up.
func upNotes(t *testing.T, tab *Tab) {
	t.Helper()
	eventually(t, 10*time.Second, "the editor to be ready", func() bool { return strings.Contains(lastLines(tab.Term, 24), "saved") })
}

func showsNotes(t *testing.T, tab *Tab, text string) {
	t.Helper()
	eventually(t, 10*time.Second, "the editor to show "+text, func() bool { return strings.Contains(lastLines(tab.Term, 24), text) })
}

// newNotesTabs is newTabs with reopenTabs off.
func newNotesTabs(t *testing.T) *Tabs {
	t.Helper()
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, ReopenTabs: false})
	ts.claudeHome = t.TempDir()
	t.Cleanup(ts.CloseAll)
	return ts
}

func TestNotesTabPerProject(t *testing.T) {
	srv, ts, _ := notesProjects(t)
	beta, alpha := openedNotes(t, srv, "beta"), openedNotes(t, srv, "alpha")
	r := beta.Record
	want := []string{os.Getenv("INOUT_BIN"), "builtin", "notes", "notebook"}
	if r.Kind != "notes" || r.ProjectID != "beta" || r.Name != "Notes" || !r.InBar() || r.Parent != "" || !slices.Equal(r.Argv, want) ||
		realDir(r.Cwd) != realDir(paths.ProjectDir("beta")) || !slices.Contains(r.Env, "INOUT_COLOUR_TEXT=#d7d9e6") ||
		!slices.Contains(r.Env, "INOUT_NOTES_DIR="+paths.ProjectDir("beta")) {
		t.Fatalf("notes tab %+v", r)
	}
	if again, err := srv.ensureNotesTab("beta"); err != nil || again != r.ID || alpha.Record.ID == r.ID {
		t.Fatalf("asked again: %q, %v; want %s", again, err, r.ID)
	}
	w := windowOn(t, srv, r.ID)
	typeKeys(w, r.ID, "milk")
	typeKeys(w, alpha.Record.ID, "eggs")
	notesSaved(t, "beta", "milk")
	notesSaved(t, "alpha", "eggs")
	if got := notesTabs(ts); len(got) != 2 {
		t.Fatalf("notes tabs %v, want two", got)
	}
}

func TestTopLevelHasNotes(t *testing.T) {
	srv, ts, _ := notesProjects(t)
	if err := os.MkdirAll(paths.Harness(), 0o700); err != nil {
		t.Fatal(err)
	}
	tab := openedNotes(t, srv, "")
	if r := tab.Record; r.Kind != "notes" || r.ProjectID != "" || realDir(r.Cwd) != realDir(paths.Harness()) ||
		!slices.Contains(r.Env, "INOUT_NOTES_DIR="+paths.Harness()) {
		t.Fatalf("the top level's notes %+v", r)
	}
	w := windowOn(t, srv, tab.Record.ID)
	typeKeys(w, tab.Record.ID, "ring the bank")
	path := filepath.Join(paths.Harness(), "notes.md")
	eventually(t, 10*time.Second, "them to be saved in "+path, func() bool {
		b, _ := os.ReadFile(path)
		return string(b) == "ring the bank"
	})
	if got := notesOfProject(ts, ""); len(got) != 1 {
		t.Fatalf("the top level's notes tabs %v", got)
	}
}

func TestTwoAsksOneNotesTab(t *testing.T) {
	srv, ts, _ := notesProjects(t)
	got := make(chan string, 8)
	for range cap(got) {
		go func() {
			id, err := srv.ensureNotesTab("beta")
			if err != nil {
				t.Error(err)
			}
			got <- id
		}()
	}
	first := <-got
	for range cap(got) - 1 {
		if id := <-got; id != first {
			t.Fatalf("asked at once, the notes are in %s and %s", first, id)
		}
	}
	if ids := notesTabs(ts); len(ids) != 1 {
		t.Fatalf("notes tabs %v, want one", ids)
	}
}

// Closed and asked for again at once, the second editor starts after the
// first has ended, and has what that one saved as it went.
func TestNotesWaitForAClosingEditor(t *testing.T) {
	srv, ts, _ := notesProjects(t)
	first := openedNotes(t, srv, "beta")
	pid := first.Term.ProgramPID()
	w := windowOn(t, srv, first.Record.ID)
	typeKeys(w, first.Record.ID, "milk")
	showsNotes(t, first, "milk")
	ts.Close(first.Record.ID)
	stillRan := false
	launchedHook(func(string) { stillRan = isRunning(pid) })
	t.Cleanup(func() { addLaunched.Store(nil) })
	id, err := srv.ensureNotesTab("beta")
	if err != nil {
		t.Fatal(err)
	}
	if id == first.Record.ID || stillRan {
		t.Fatalf("asked for %s after %s, whose editor was running: %v", id, first.Record.ID, stillRan)
	}
	showsNotes(t, ts.Get(id), "milk")
	if ids := notesTabs(ts); !slices.Equal(ids, []string{id}) {
		t.Fatalf("notes tabs %v, want %s", ids, id)
	}
}

// What was typed just before they're closed is in the file, though the
// editor hadn't saved it, or hadn't even started.
func TestClosingSavesWhatWasJustTyped(t *testing.T) {
	for name, ready := range map[string]bool{"the editor up": true, "the editor starting": false} {
		t.Run(name, func(t *testing.T) {
			srv, ts, shell := notesProjects(t)
			w := windowOn(t, srv, shell("b1", "beta"))
			f, _ := openNotes(t, ts, w, "beta")
			if ready {
				upNotes(t, f)
			}
			want := "milk and eggs, and bread" // well inside the 1024 bytes a terminal holds unread
			typeKeys(w, f.Record.ID, want)
			w.send(protocol.Message{Type: protocol.TypeClose, Tab: f.Record.ID})
			eventually(t, 10*time.Second, "the notes to close", func() bool { return ts.Get(f.Record.ID) == nil })
			notesSaved(t, "beta", want)
		})
	}
}

func TestMovingASessionLeavesTheNotes(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1 := shell("b1", "beta")
	w := windowOn(t, srv, b1)
	f := readyNotes(t, ts, w, "beta")
	pid := f.Term.ProgramPID()
	w.send(protocol.Message{Type: protocol.TypeMoveTab, Tab: b1, Project: "alpha"})
	eventually(t, 10*time.Second, "b1 to move", projectIs(ts, b1, "alpha"))
	typeKeys(w, f.Record.ID, "milk")
	notesSaved(t, "beta", "milk")
	if now := ts.Get(f.Record.ID); now == nil || now.Record.ProjectID != "beta" || now.Term.ProgramPID() != pid {
		t.Fatalf("the notes after the move: %+v", now)
	}
}

// A project whose last session is moved out goes to the archive, but not
// while a window shows its notes: they'd close as A types in them.
func TestMovingTheLastSessionLeavesNotesOnScreen(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1 := shell("b1", "beta")
	w := windowOn(t, srv, b1)
	f := readyNotes(t, ts, w, "beta")
	harness := shell("harness", "")
	ts.update(harness, func(r *store.TabRecord) bool { r.Role = "harness"; return true })
	if _, fail := opCall(t, srv, "move-tab", harness, map[string]any{"id": b1, "project": "alpha"}); fail != "" {
		t.Fatal(fail)
	}
	if p, _ := srv.work.Get("beta"); p.Archived {
		t.Fatal("the project was archived with its notes on screen")
	}
	if ts.Get(f.Record.ID) == nil {
		t.Fatal("the notes closed")
	}
}

func TestArchivingSavesTheNotes(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	w := windowOn(t, srv, shell("b1", "beta"))
	f := readyNotes(t, ts, w, "beta")
	typeKeys(w, f.Record.ID, "half a li")
	w.send(protocol.Message{Type: protocol.TypeArchiveProject, Project: "beta"})
	eventually(t, 10*time.Second, "the notes to close", func() bool { return ts.Get(f.Record.ID) == nil })
	notesSaved(t, "beta", "half a li")
}

// A restart leaves the editor running, with the line that was being typed.
func TestRestartKeepsHalfTypedNotes(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	shell("b1", "beta")
	f := openedNotes(t, srv, "beta")
	id, pid := f.Record.ID, f.Term.ProgramPID()
	w := windowOn(t, srv, id)
	typeKeys(w, id, "half a li")
	showsNotes(t, f, "half a li")
	ts.DetachAll()
	next, tabs := startAgain(t)
	if got, err := next.ensureNotesTab("beta"); err != nil || got != id {
		t.Fatalf("after the restart the notes are in %q, %v; want %s", got, err, id)
	}
	back := tabs.Get(id)
	if back.Term.ProgramPID() != pid {
		t.Fatal("the editor was started again")
	}
	showsNotes(t, back, "half a li")
	notesSaved(t, "beta", "half a li")
}

// Notes still to be brought back as their project was archived are closed once
// they are, with what was typed in them saved.
func TestStartClosesAnArchivedProjectsNotes(t *testing.T) {
	srv, ts, _ := notesProjects(t)
	f, others := openedNotes(t, srv, "beta"), openedNotes(t, srv, "alpha")
	id := f.Record.ID
	typeKeys(windowOn(t, srv, id), id, "half a li")
	showsNotes(t, f, "half a li")
	ts.DetachAll()
	if err := srv.work.Archive("beta"); err != nil {
		t.Fatal(err)
	}
	_, tabs := startAgain(t)
	eventually(t, 10*time.Second, "the notes to close", func() bool { return tabs.Get(id) == nil })
	notesSaved(t, "beta", "half a li")
	wantKept(t, tabs, "the start", others.Record.ID)
}

// oldSpace starts a notes editor as builds before this had them, a space of
// tab owner, and waits for it to be up.
func oldSpace(t *testing.T, ts *Tabs, owner string) *Tab {
	t.Helper()
	rec := asNotes(store.TabRecord{ID: newID(), Cwd: os.TempDir()})
	rec.Kind, rec.FloatOf = "command", owner
	rec.Env = slices.DeleteFunc(rec.Env, func(v string) bool { return strings.HasPrefix(v, "INOUT_NOTES_DIR=") }) // they asked for it
	rec.Env = append(rec.Env, "INOUT_SPACE_OWNER="+owner, "INOUT_SPACE_ID="+notesSpaceID)
	tab, err := ts.add(rec, "", false)
	if err != nil {
		t.Fatal(err)
	}
	upNotes(t, tab)
	return tab
}

func TestOldNotesSpaceBecomesTheTab(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1, b2 := shell("b1", "beta"), shell("b2", "beta")
	f := oldSpace(t, ts, b1)
	w := windowOn(t, srv, b1)
	typeKeys(w, f.Record.ID, "milk")
	notesSaved(t, "beta", "milk")
	second := oldSpace(t, ts, b2)
	top := oldSpace(t, ts, shell("top", ""))
	typeKeys(w, f.Record.ID, " and ha")
	showsNotes(t, f, "milk and ha")
	id, pid := f.Record.ID, f.Term.ProgramPID()
	ts.DetachAll()

	next, tabs := startAgain(t)
	if got, err := next.ensureNotesTab("beta"); err != nil || got != id {
		t.Fatalf("Beta's notes are in %q, %v; want %s", got, err, id)
	}
	if tabs.Get(second.Record.ID) != nil || isRunning(second.Term.ProgramPID()) {
		t.Fatal("Beta's notes were given out while a second editor had them open")
	}
	r := tabs.Get(id).Record
	if r.Kind != "notes" || r.ProjectID != "beta" || r.FloatOf != "" || !r.InBar() || r.Name != "Notes" || tabs.Get(id).Term.ProgramPID() != pid {
		t.Fatalf("the notes came back as %+v", r)
	}
	if got, err := next.ensureNotesTab(""); err != nil || got != top.Record.ID {
		t.Fatalf("the top level's notes are in %q, %v; want %s", got, err, top.Record.ID)
	}
	notesSaved(t, "beta", "milk and ha")

	// They're the project's now, so the tab they were opened in can go.
	closeAndWait(t, tabs, b1)
	wantKept(t, tabs, "b1 closed", id)
}

func TestOldNotes(t *testing.T) {
	space := func(id, owner string, order int) store.TabRecord {
		return store.TabRecord{ID: id, Kind: "command", FloatOf: owner, Space: projectNotesSpace, Order: order}
	}
	old := []store.TabRecord{
		{ID: "b1", Kind: "shell", ProjectID: "beta"},
		{ID: "a1", Kind: "shell", ProjectID: "alpha"},
		space("first", "b1", 2), space("second", "b1", 3), space("ofAlpha", "a1", 4), space("ofGone", "gone", 5),
		{ID: "record", Kind: "command", FloatOf: "b1", Space: "notes/notes.record", Order: 6},
	}
	given := slices.Clone(old)
	all, extra := oldNotes(old)
	if !reflect.DeepEqual(old, given) {
		t.Fatal("the records given were changed")
	}
	if !slices.Equal(extra, []string{"second", "ofGone"}) {
		t.Fatalf("extra %v", extra)
	}
	for i, r := range all {
		switch r.ID {
		case "first", "ofAlpha":
			want := map[string]string{"first": "beta", "ofAlpha": "alpha"}[r.ID]
			if r.Kind != "notes" || r.ProjectID != want || r.FloatOf != "" || r.Order != old[i].Order || r.Space != projectNotesSpace {
				t.Errorf("%s became %+v", r.ID, r)
			}
		default:
			if !reflect.DeepEqual(r, old[i]) {
				t.Errorf("%s became %+v", r.ID, r)
			}
		}
	}
	// Again it changes nothing, and the same two are extra: the project has
	// its notes tab.
	again, extra := oldNotes(all)
	if !reflect.DeepEqual(again, all) || !slices.Equal(extra, []string{"second", "ofGone"}) {
		t.Fatalf("done again: %+v, extra %v", again, extra)
	}
	if got, want := extraProjects(all, extra), map[string]extraNotes{"second": {project: "beta"}, "ofGone": {project: anyProject, any: true}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("whose notes the extra ones have: %v, want %v", got, want)
	}
}

// Of two notes tabs of one project the first is kept. The other may have the
// notes of the project it was in before, so it's waited for by them all.
func TestOldNotesTabsOfOneProject(t *testing.T) {
	records := []store.TabRecord{
		{ID: "b1", Kind: "shell", ProjectID: "beta"},
		{ID: "space", Kind: "command", FloatOf: "b1", Space: projectNotesSpace},
		asNotes(store.TabRecord{ID: "kept", ProjectID: "beta"}),
		asNotes(store.TabRecord{ID: "ofAlpha", ProjectID: "alpha"}),
		asNotes(store.TabRecord{ID: "moved", ProjectID: "beta"}),
	}
	all, extra := oldNotes(records)
	if !reflect.DeepEqual(all, records) || !slices.Equal(extra, []string{"space", "moved"}) {
		t.Fatalf("became %+v, extra %v", all, extra)
	}
	want := map[string]extraNotes{"space": {project: "beta"}, "moved": {project: "beta", any: true}}
	if got := extraProjects(all, extra); !reflect.DeepEqual(got, want) {
		t.Fatalf("whose notes the extra ones have: %v, want %v", got, want)
	}
}

// An older build looks for the notes by their record's space, so it still
// finds them open and doesn't start a second editor.
func TestOlderBuildFindsTheNotesOpen(t *testing.T) {
	srv, _, _ := notesProjects(t)
	id := openedNotes(t, srv, "beta").Record.ID
	savedSoon(t, "the notes with their space", func(recs []store.TabRecord) bool {
		return slices.ContainsFunc(recs, func(r store.TabRecord) bool {
			return r.ID == id && r.Space == "notes/notes.project" && r.FloatOf == ""
		})
	})
}

// A notes tab whose program was lost comes back as this build's editor, even
// with reopenTabs off, as the other tabs of InOut's own do.
func TestNotesComeBackWithReopenOff(t *testing.T) {
	dir := setup(t)
	ts := newNotesTabs(t)
	rec := store.TabRecord{ID: "gonenotes", Kind: "notes", Cwd: dir, Argv: []string{"/old/inout", "builtin", "notes", "notebook"},
		ProjectID: "ab-616", Name: "Notes", Renamed: true, Space: projectNotesSpace}
	Start(ts, []store.TabRecord{rec})
	back := ts.Get(rec.ID)
	if back == nil {
		t.Fatalf("the notes weren't brought back; tab history %+v", ts.ClosedTabs())
	}
	if r := back.Record; r.Kind != "notes" || r.ProjectID != "ab-616" || !slices.Equal(r.Argv, asNotes(rec).Argv) {
		t.Fatalf("brought back as %+v", r)
	}
}

func TestNotesCannotMove(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	w := windowOn(t, srv, shell("b1", "beta"))
	for _, from := range []string{"beta", ""} {
		id, err := srv.ensureNotesTab(from)
		if err != nil {
			t.Fatal(err)
		}
		w.send(protocol.Message{Type: protocol.TypeMoveTab, ID: "m" + from, Tab: id, Project: "alpha"})
		m := w.next("the move refused", func(m protocol.Message) bool { return m.Type == protocol.TypeError })
		if !strings.Contains(m.Text, "notes tab stays") || ts.Get(id).Record.ProjectID != from {
			t.Fatalf("moving the notes of %q: told %q, and they're %q's", from, m.Text, ts.Get(id).Record.ProjectID)
		}
	}
}

func TestSpaceOpenForNotesOpensTheTab(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1, b2 := shell("b1", "beta"), shell("b2", "beta")
	args := map[string]any{"plugin": "notes", "space": "notes.project"}
	if _, errText := opCall(t, srv, "space-open", b1, args); !strings.Contains(errText, "window") {
		t.Fatalf("with no window on it: %q", errText)
	}
	w := windowOn(t, srv, b1)
	if got, errText := opCall(t, srv, "space-open", b1, args); errText != "" || got != "ok" {
		t.Fatalf("space-open: %q %q", got, errText)
	}
	notes := w.movedTo("", "beta")
	if r := ts.Get(notes).Record; r.Kind != "notes" || r.ProjectID != "beta" {
		t.Fatalf("the window went to %+v", r)
	}

	// A Claude in a shell of Alpha's, over one of Beta's tabs, opens Alpha's.
	its := floatShell(t, ts, "alpha")
	w.pick(its, 80, 24, b2, its)
	eventually(t, 5*time.Second, "the window to be in the shell", func() bool { return len(srv.windowsIn(its)) == 1 })
	if _, errText := opCall(t, srv, "space-open", its, args); errText != "" {
		t.Fatal(errText)
	}
	w.movedTo("", "alpha")
	if got := notesOfProject(ts, "alpha"); len(got) != 1 || len(srv.windowsOn(got[0])) != 1 {
		t.Fatalf("Alpha's notes tabs %v, and the window isn't on them", got)
	}
}

// Of two editors with a project's notes open, the one that's ended writes
// what was typed in it first.
func TestSecondEditorSavesBeforeItEnds(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1, b2 := shell("b1", "beta"), shell("b2", "beta")
	first, second := oldSpace(t, ts, b1), oldSpace(t, ts, b2)
	w := windowOn(t, srv, b1)
	typeKeys(w, second.Record.ID, "only here")
	showsNotes(t, second, "only here")
	pid := second.Term.ProgramPID()
	ts.DetachAll()
	next, tabs := startAgain(t)
	id, err := next.ensureNotesTab("beta")
	if err != nil || id != first.Record.ID || isRunning(pid) {
		t.Fatalf("the notes are in %q, %v; want %s once the second has gone", id, err, first.Record.ID)
	}
	notesSaved(t, "beta", "only here")
	showsNotes(t, tabs.Get(id), "only here")
}

// The notes plugin has no space for the notes now, which isn't a reason to
// close them.
func TestNotesTabIsNotAStraySpace(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	id := openedNotes(t, srv, "beta").Record.ID
	stray := store.TabRecord{ID: newID(), Kind: "command", Cwd: os.TempDir(), Argv: []string{"sleep", "60"}, FloatOf: shell("b1", "beta"), Space: "gone/gone.main"}
	if _, err := ts.add(stray, "", false); err != nil {
		t.Fatal(err)
	}
	srv.closeStraySpaces()
	eventually(t, 10*time.Second, "a stray space to close", func() bool { return ts.Get(stray.ID) == nil })
	wantKept(t, ts, "strays were closed", id)
}

// The window's notes message moves it to its project's notes, opening them
// when they aren't open; the top level has its own.
func TestWindowGoesToTheNotes(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1 := shell("b1", "beta")
	w := windowOn(t, srv, b1)
	w.send(protocol.Message{Type: protocol.TypeNotes, Project: "beta"})
	notes := w.movedTo("", "beta")
	if r := ts.Get(notes).Record; r.Kind != "notes" || r.ProjectID != "beta" {
		t.Fatalf("moved to %+v", r)
	}
	w.pick(b1, 80, 24, b1)
	eventually(t, 5*time.Second, "the window to be on b1", func() bool { return len(srv.windowsOn(b1)) == 1 })
	w.send(protocol.Message{Type: protocol.TypeNotes, Project: "beta"})
	w.focusedOn(notes)
	w.send(protocol.Message{Type: protocol.TypeNotes})
	if top := w.movedTo("", ""); ts.Get(top).Record.Kind != "notes" || top == notes {
		t.Fatalf("the top level's notes are %s", top)
	}
}

func TestNotesOfAnArchivedProjectAreRefused(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	w := windowOn(t, srv, shell("top", ""))
	if err := srv.work.Archive("beta"); err != nil {
		t.Fatal(err)
	}
	w.send(protocol.Message{Type: protocol.TypeNotes, ID: "n1", Project: "beta"})
	m := w.next("an answer", func(m protocol.Message) bool { return m.ID == "n1" })
	if m.Type != protocol.TypeError || m.Text != "Beta is archived, so its notes can't be opened" {
		t.Fatalf("told %+v", m)
	}
	// Archived while the editor starts, it's closed again.
	launchedHook(func(string) {
		if err := srv.work.Archive("alpha"); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(func() { addLaunched.Store(nil) })
	if id, err := srv.ensureNotesTab("alpha"); err == nil {
		t.Fatalf("archived as it started, the notes opened as %s", id)
	}
	eventually(t, 10*time.Second, "the late editor to close", func() bool { return len(notesTabs(ts)) == 0 })
}

// What the forum and board tabs are refused, or left out of, the notes are
// too.
func TestNotesTabIsTreatedAsTheForumIs(t *testing.T) {
	srv, ts, _ := notesProjects(t)
	tab := openedNotes(t, srv, "beta")
	id, r := tab.Record.ID, tab.Record
	if _, err := srv.forumPoster(id, r); err == nil {
		t.Error("the notes may post to the forum")
	}
	if _, err := boardActor(id, r, r.ProjectID); err == nil {
		t.Error("the notes may act on the board")
	}
	opened, err := ts.NewFromWindow(id, "command", os.TempDir(), "x", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	if o := opened.Record; o.Parent != "" || o.ProjectID != "beta" {
		t.Errorf("a tab opened from the notes is under %q in %q", o.Parent, o.ProjectID)
	}
	closeAndWait(t, ts, id)
	if slices.ContainsFunc(ts.ClosedTabs(), func(c closedTab) bool { return c.Record.Kind == "notes" }) {
		t.Error("the notes are in the tab history")
	}
}

func TestTreeOrderPinsNotes(t *testing.T) {
	list := []store.TabRecord{
		{ID: "main", ProjectID: "p", Key: "main", Order: 0},
		{ID: "notes", ProjectID: "p", Kind: "notes", Parent: "main", Order: 1},
		{ID: "board", ProjectID: "p", Kind: "board", Order: 2},
		{ID: "forum", ProjectID: "p", Kind: "forum", Order: 3},
		{ID: "first", ProjectID: "p", First: true, Order: 4},
		{ID: "top", Kind: "shell", Order: 5},
		{ID: "top-notes", Kind: "notes", Order: 6},
		{ID: "harness", Role: "harness", Order: 7},
	}
	for project, want := range map[string][]string{"p": {"forum", "board", "notes", "first", "main"}, "": {"harness", "top-notes", "top"}} {
		order := treeOrder(list, project)
		if got := recordIDs(order); !slices.Equal(got, want) {
			t.Errorf("order of %q = %v, want %v", project, got, want)
		}
		if d := treeDepths(order); d["notes"] != 0 {
			t.Errorf("depths %v", d)
		}
	}
}

// Reloading the notes starts this build's editor, with what was typed.
func TestReloadRunsTheNotesEditor(t *testing.T) {
	srv, ts, _ := notesProjects(t)
	f := openedNotes(t, srv, "beta")
	id, pid := f.Record.ID, f.Term.ProgramPID()
	w := windowOn(t, srv, id)
	typeKeys(w, id, "milk")
	showsNotes(t, f, "milk")
	ts.update(id, func(r *store.TabRecord) bool {
		r.Argv = []string{"/old/inout", "builtin", "notes", "notebook"}
		return true
	})
	if err := ts.Renew(id, restartRecord); err != nil {
		t.Fatal(err)
	}
	now := ts.Get(id)
	if now == nil || now.Term.ProgramPID() == pid || !slices.Equal(now.Record.Argv, asNotes(f.Record).Argv) {
		t.Fatalf("after the reload %+v", now)
	}
	showsNotes(t, now, "milk")
}

// The notes close while A is in the middle of them: the next editor has the
// cursor where it was, so the rest of the sentence goes there, in A's own
// notes as in the project's.
func TestNotesGoOnInTheNextEditor(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	w := windowOn(t, srv, shell("b1", "beta"))
	key := func(tab string, code rune) {
		w.send(protocol.Message{Type: protocol.TypeKey, Tab: tab, Key: &protocol.Key{Code: code}})
	}
	f := openedNotes(t, srv, "beta")
	next := func(shows string) {
		t.Helper()
		w.send(protocol.Message{Type: protocol.TypeClose, Tab: f.Record.ID})
		eventually(t, 10*time.Second, "the notes to close", func() bool { return ts.Get(f.Record.ID) == nil })
		f = openedNotes(t, srv, "beta")
		showsNotes(t, f, shows)
	}
	typeKeys(w, f.Record.ID, "buy milk\nend")
	key(f.Record.ID, uv.KeyUp) // after "buy"
	next("buy milk")
	typeKeys(w, f.Record.ID, " oat")
	notesSaved(t, "beta", "buy oat milk\nend")

	key(f.Record.ID, uv.KeyTab)
	typeKeys(w, f.Record.ID, "call mum\nend")
	key(f.Record.ID, uv.KeyUp) // after "cal"
	key(f.Record.ID, uv.KeyLeft)
	next("call mum")
	typeKeys(w, f.Record.ID, "!")
	path := filepath.Join(paths.StateDir(), "notes", "beta.md")
	eventually(t, 10*time.Second, "A's own notes to go on", func() bool {
		b, _ := os.ReadFile(path)
		return string(b) == "ca!ll mum\nend"
	})
	notesSaved(t, "beta", "buy oat milk\nend")
}

// asksNotes asks for project's notes as a window does, staying where it is or
// not, and gives the answer: the tab it says, or the tab it went to, or why not.
func asksNotes(w *testClient, project string, stay bool) (tab, refused string) {
	w.t.Helper()
	w.send(protocol.Message{Type: protocol.TypeNotes, ID: "ask", Project: project, Stay: stay})
	m := w.next("the notes, or why not", func(m protocol.Message) bool {
		return m.ID == "ask" || !stay && m.Type == protocol.TypeScreen && m.Focused != ""
	})
	if m.Type == protocol.TypeError {
		return "", m.Text
	}
	if stay {
		return m.Tab, ""
	}
	return m.Focused, ""
}

// Notes still to be brought back are gone to at once, as the forum is, and
// not refused: the Claudes before them can take a while.
func TestNotesStillComingBackAreGoneTo(t *testing.T) {
	for name, stay := range map[string]bool{"going": false, "staying": true} {
		t.Run(name, func(t *testing.T) {
			srv, ts, shell := notesProjects(t)
			w := windowOn(t, srv, shell("b1", "beta"))
			rec := asNotes(store.TabRecord{ID: "coming", ProjectID: "beta", Cwd: os.TempDir(), Order: 9})
			records := prepareStart(ts, []store.TabRecord{rec})
			if stay {
				if id, refused := asksNotes(w, "beta", stay); id != rec.ID {
					t.Fatalf("the notes are %q, %q; want %s", id, refused, rec.ID)
				}
			} else {
				// There's no screen to send yet, so it's the server's word for it.
				w.send(protocol.Message{Type: protocol.TypeNotes, Project: "beta"})
				eventually(t, 3*time.Second, "the window to be on the notes", func() bool { return len(srv.windowsOn(rec.ID)) == 1 })
			}
			ts.restore(records)
			if got := notesOfProject(ts, "beta"); !slices.Equal(got, []string{rec.ID}) {
				t.Fatalf("notes tabs %v, want %s", got, rec.ID)
			}
			if !stay {
				w.next("the notes' screen", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == rec.ID })
			}
		})
	}
}

// Notes open in an editor that can't be reached aren't opened in a second
// one, and A is told what helps.
func TestNotesThatCantBeReached(t *testing.T) {
	for name, stay := range map[string]bool{"going": false, "staying": true} {
		t.Run(name, func(t *testing.T) {
			srv, ts, shell := notesProjects(t)
			w := windowOn(t, srv, shell("b1", "beta"))
			id := openedNotes(t, srv, "beta").Record.ID
			ts.holdAside(id, errNotesHeld)
			tab, refused := asksNotes(w, "beta", stay)
			if want := "The notes couldn't be opened: their editor is running but can't be reached. Restart InOut to try it again"; refused != want {
				t.Fatalf("went to %q, told %q, want %q", tab, refused, want)
			}
			if got := notesTabs(ts); len(got) != 0 {
				t.Fatalf("a second editor %v was started", got)
			}
			if tab, refused := asksNotes(w, "alpha", stay); tab == "" {
				t.Fatalf("Alpha's were refused too: %q", refused)
			}
		})
	}
}

// secondEditor is an old space of owner's tab with notes open that restore
// found to be one too many: those of project, or of any.
func secondEditor(t *testing.T, ts *Tabs, owner string, of extraNotes) *Tab {
	t.Helper()
	tab := oldSpace(t, ts, owner)
	ts.mu.Lock()
	ts.extraNotes = map[string]extraNotes{tab.Record.ID: of}
	ts.mu.Unlock()
	return tab
}

// A second editor that was told to end and hasn't, as when the connection to
// its holder was lost just then, is told again by the next ask: the notes
// don't wait for InOut to restart.
func TestSecondEditorIsToldToEndAgain(t *testing.T) {
	for name, stay := range map[string]bool{"going": false, "staying": true} {
		t.Run(name, func(t *testing.T) {
			srv, ts, shell := notesProjects(t)
			b1 := shell("b1", "beta")
			first := openedNotes(t, srv, "beta").Record.ID
			second := secondEditor(t, ts, b1, extraNotes{project: "beta"})
			w := windowOn(t, srv, b1)
			if id, refused := asksNotes(w, "beta", stay); id != first {
				t.Fatalf("the notes are %q, %q; want %s", id, refused, first)
			}
			if isRunning(second.Term.ProgramPID()) {
				t.Fatal("the second editor still runs")
			}
		})
	}
}

// One whose owner has gone may have any project's notes open, so they all wait
// for it, but not for ever.
func TestStuckEditorOfNoProjectIsGivenUpOn(t *testing.T) {
	shortNotesEnd(t)
	srv, ts, shell := notesProjects(t)
	stuck := secondEditor(t, ts, shell("b1", "beta"), extraNotes{project: anyProject, any: true})
	goOn := stopProcess(t, holderOf(t, stuck))
	start := time.Now()
	for _, project := range []string{"beta", "alpha", ""} {
		if _, err := srv.ensureNotesTab(project); err != nil {
			t.Fatalf("the notes of %q: %v", project, err)
		}
		if took := time.Since(start); project == "beta" && took < notesEndWait {
			t.Fatalf("it was given only %v to end", took)
		}
	}
	goOn()
	eventually(t, 10*time.Second, "it to end once it can", func() bool { return ts.Get(stuck.Record.ID) == nil })
}

// Two notes tabs of one project, which an older build can make by moving one
// there: the first is kept, and the other saves and ends.
func TestTwoNotesTabsOfAProject(t *testing.T) {
	srv, ts, _ := notesProjects(t)
	alpha, beta := openedNotes(t, srv, "alpha"), openedNotes(t, srv, "beta")
	w := windowOn(t, srv, beta.Record.ID)
	typeKeys(w, beta.Record.ID, "milk")
	showsNotes(t, beta, "milk")
	ts.MoveToProject(beta.Record.ID, "alpha", "")
	ts.DetachAll()
	next, tabs := startAgain(t)
	if id, err := next.ensureNotesTab("alpha"); err != nil || id != alpha.Record.ID {
		t.Fatalf("Alpha's notes are in %q, %v; want %s", id, err, alpha.Record.ID)
	}
	if isRunning(beta.Term.ProgramPID()) {
		t.Fatal("the other editor still runs")
	}
	// It found its files as it started, so it went on writing Beta's.
	notesSaved(t, "beta", "milk")
	notesSaved(t, "alpha", "")
	if id, err := next.ensureNotesTab("beta"); err != nil || id == beta.Record.ID {
		t.Fatalf("Beta's notes are in %q, %v", id, err)
	}
	if got := notesTabs(tabs); len(got) != 2 {
		t.Fatalf("notes tabs %v, want two", got)
	}
}

// A window that leaves the calling tab while space-open waits for an editor
// to close isn't taken to the notes.
func TestSpaceOpenLeavesAWindowThatMovedOn(t *testing.T) {
	srv, ts, shell := notesProjects(t)
	b1, b2 := shell("b1", "beta"), shell("b2", "beta")
	stays, leaves := windowOn(t, srv, b1), windowOn(t, srv, b1)
	f := openedNotes(t, srv, "beta")
	stopProcess(t, f.Term.ProgramPID()) // killed 3 seconds after it's closed
	ts.Close(f.Record.ID)
	answered := make(chan string, 1)
	go func() {
		_, errText := opCall(t, srv, "space-open", b1, map[string]any{"plugin": "notes", "space": "notes.project"})
		answered <- errText
	}()
	time.Sleep(300 * time.Millisecond)
	leaves.show(b2, 80, 24, b2)
	if errText := <-answered; errText != "" {
		t.Fatal(errText)
	}
	on := notesOfProject(ts, "beta")
	if len(on) != 1 || on[0] == f.Record.ID {
		t.Fatalf("Beta's notes tabs %v after %s", on, f.Record.ID)
	}
	stays.focusedOn(on[0])
	leaves.none("being taken to the notes", 300*time.Millisecond, func(m protocol.Message) bool {
		return m.Type == protocol.TypeScreen && m.Focused == on[0]
	})
}

// A tab of the old notes, from before they were the project's, whose nvim has
// gone as after a restart of the Mac, isn't brought back, as the program it ran
// isn't in this build. One in the same space whose program is here is, so it's
// the program and nothing before it that decides.
func TestOldNoteInNvimIsNotBroughtBack(t *testing.T) {
	dir := setup(t)
	plugin.RegisterBuiltin(notesbuiltin.Builtin())
	t.Cleanup(func() { plugin.ForgetBuiltin("notes") })
	ts := newTabs(t)
	Start(ts, []store.TabRecord{
		{ID: "owner", Kind: "shell", Cwd: dir, Argv: []string{"/bin/sh"}},
		{ID: "oldnote", Kind: "command", Cwd: dir, Argv: []string{inoutBin(), "builtin", "notes", "edit"},
			Name: "Notes", FloatOf: "owner", Space: "notes/notes.notes", Order: 1},
		{ID: "stillhere", Kind: "command", Cwd: dir, Argv: []string{"/bin/cat"},
			Name: "Notes", FloatOf: "owner", Space: "notes/notes.notes", Order: 2},
	})
	eventually(t, 10*time.Second, "the old note's tab to go", func() bool { return ts.Get("oldnote") == nil })
	for _, id := range []string{"owner", "stillhere"} {
		if ts.Get(id) == nil {
			t.Fatalf("%s wasn't brought back", id)
		}
	}
}
