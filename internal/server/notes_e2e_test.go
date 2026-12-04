package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	notesbuiltin "github.com/AaronMachin/inout/internal/builtin/notes"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// Importing notes registers it, which would start it in every test here
// that loads plugins. Only the notes tests want it, so they register it
// themselves.
func init() { plugin.ForgetBuiltin("notes") }

// notesServer is a server listening on the test's socket, with the notes
// built-in registered and running: a space tab's program reaches it through
// INOUT_SOCKET, as in a real InOut.
func notesServer(t *testing.T) (*Server, *Tabs) {
	t.Helper()
	plugin.RegisterBuiltin(notesbuiltin.Builtin())
	t.Cleanup(func() { plugin.ForgetBuiltin("notes") })
	srv, ts := pluginServer(t)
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
	srv, ts := notesServer(t)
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
