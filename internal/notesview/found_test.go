package notesview

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
)

// The server gives the editor its folder as it starts it, so there's nothing
// to ask.
func TestRunTakesTheFolderItIsGiven(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", "/state")
	for dir, want := range map[string][2]string{
		"/state/projects/p7":  {"/state/projects/p7/notes.md", "/state/notes/p7.md"},
		"/state/projects/top": {"/state/projects/top/notes.md", "/state/notes/top_.md"},
		paths.Harness():       {filepath.Join(paths.Harness(), "notes.md"), "/state/notes/top.md"},
	} {
		files, err := find("tab9", dir, func(string, string) (string, error) {
			t.Fatal("the server was asked")
			return "", nil
		})
		if err != nil || files["project"] != want[0] || files["mine"] != want[1] {
			t.Errorf("in %s the files are %q (%v), want %q", dir, files, err, want)
		}
	}
	files, err := find("tab9", "", func(string, string) (string, error) { return "/state/projects/p7", nil })
	if err != nil || files["project"] != "/state/projects/p7/notes.md" {
		t.Errorf("given no folder it found %q (%v)", files, err)
	}
}

// The server still hasn't said where the notes are as the editor ends. What
// was typed is put by before the tab's program is killed, 3 seconds after it
// was told to end.
func TestTypedWhileTheServerIsSlowIsKept(t *testing.T) {
	state := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", state)
	answer := make(chan struct{})
	t.Cleanup(func() { close(answer) })
	files := &foundFiles{find: func() (diskFiles, error) {
		<-answer
		return nil, errors.New("too late")
	}}
	m := New(files, "project", "mine")
	go m.read()() // under way, as when the editor is up
	press(m, "milk")
	start := time.Now()
	files.endSoon()
	m.FlushNow()
	if took := time.Since(start); hangUpMost+took > 2500*time.Millisecond {
		t.Errorf("it took %v after the %v it has to end", took, hangUpMost)
	}
	var got []string
	for name, text := range folder(t, filepath.Join(state, "notes", "unsaved")) {
		if strings.HasPrefix(name, "typed-") {
			got = append(got, text)
		}
	}
	if len(got) != 1 || got[0] != "milk" {
		t.Fatalf("kept %q", got)
	}
}

// An answer that comes in the time it has left is used: the text is put by
// for these notes, and the next editor takes it up.
func TestTypedAsTheServerAnswersInTime(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	f, dir := diskNotes(t, "", "")
	files := &foundFiles{find: func() (diskFiles, error) {
		time.Sleep(100 * time.Millisecond)
		return f, nil
	}}
	m := New(files, "project", "mine")
	go m.read()()
	press(m, "milk")
	files.endSoon()
	m.FlushNow()
	startOn(f)
	if got := folder(t, dir); got["notes.md"] != "milk" {
		t.Fatalf("the folder has %q", got)
	}
}
