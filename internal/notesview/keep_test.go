package notesview

// These tests are about not losing notes: a save that fails, and a file
// that changed elsewhere since it was read.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// stuckFiles is files on disk whose saves fail with writeErr while it's set.
type stuckFiles struct {
	diskFiles
	writeErr error
}

func (s *stuckFiles) Write(name, text string) (time.Time, error) {
	if s.writeErr != nil {
		return time.Time{}, s.writeErr
	}
	return s.diskFiles.Write(name, text)
}

// Place is the start of the notes unless one was kept, as these tests are
// about the text and type before it.
func (s *stuckFiles) Place(name string) *Place {
	if p := s.diskFiles.Place(name); p != nil {
		return p
	}
	text, _, _ := s.Read(name)
	return startOf(text)
}

// onDisk is an editor of notes.md, with text in it, and mine.md in a folder.
func onDisk(t *testing.T, text string) (m *Model, f *stuckFiles, dir string) {
	t.Helper()
	dir = t.TempDir()
	put(t, dir, "notes.md", text)
	f = &stuckFiles{diskFiles: diskFiles{"project": filepath.Join(dir, "notes.md"), "mine": filepath.Join(dir, "mine.md")}}
	return opened(f), f, dir
}

// opened is an editor on f that has read its files.
func opened(f Files) *Model {
	m := New(f, "project", "mine")
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 20})
	m.Update(m.read()())
	return m
}

func put(t *testing.T, dir, file, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// folder is what's in dir, by file name.
func folder(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}
	return out
}

// besides is the files in dir other than notes.md, sorted.
func besides(t *testing.T, dir string) (names []string, texts map[string]string) {
	t.Helper()
	texts = folder(t, dir)
	delete(texts, "notes.md")
	for n := range texts {
		names = append(names, n)
	}
	slices.Sort(names)
	return names, texts
}

func wantOnly(t *testing.T, dir, text string) {
	t.Helper()
	if got := folder(t, dir); len(got) != 1 || got["notes.md"] != text {
		t.Fatalf("the folder has %q, want only notes.md with %q", got, text)
	}
}

func save(m *Model) { m.Update(saveMsg{gen: m.gen}) }

// A save that failed is tried again every 2 seconds, with nothing typed.
func TestFailedSaveIsTriedAgain(t *testing.T) {
	m, f, dir := onDisk(t, "old")
	f.writeErr = errors.New("no space left")
	press(m, "!")
	save(m)
	m.Update(pollMsg{})
	if got := footer(m); !strings.Contains(got, "can't save the notes: no space left") || !strings.Contains(got, "saving") {
		t.Fatalf("footer %q", got)
	}
	f.writeErr = nil
	m.Update(pollMsg{})
	wantOnly(t, dir, "!old")
	if got := footer(m); got != "saved" {
		t.Fatalf("footer %q", got)
	}
}

// Still failing as the editor ends, the text goes in a file beside the
// notes, and the next open takes it up and saves it.
func TestUnsavedTextIsKeptForTheNextOpen(t *testing.T) {
	m, f, dir := onDisk(t, "old")
	f.writeErr = errors.New("no space left")
	press(m, "!")
	if err := m.FlushNow(); err == nil {
		t.Fatal("the failed save wasn't given back")
	}
	if got := folder(t, dir); got["notes.md.unsaved"] != "!old" || got["notes.md"] != "old" {
		t.Fatalf("the folder has %q", got)
	}

	// Open while saves still fail: it's there to see, and its file stays.
	m = opened(f)
	if got := m.tabs[0].text(); got != "!old" {
		t.Fatalf("opened with %q, want the unsaved text", got)
	}
	if got := folder(t, dir); got["notes.md.unsaved"] != "!old" {
		t.Fatalf("the folder has %q", got)
	}
	press(m, "?") // the cursor is where it was left, after the !
	m.FlushNow()
	if names, texts := besides(t, dir); len(names) != 1 || texts[names[0]] != "!?old" {
		t.Fatalf("beside the notes %q, want one file with all of it", texts)
	}

	f.writeErr = nil
	opened(f)
	wantOnly(t, dir, "!?old")
}

// The same for notes that had no file yet.
func TestUnsavedTextWithNoNotesFile(t *testing.T) {
	m, f, dir := onDisk(t, "")
	os.Remove(filepath.Join(dir, "notes.md"))
	m = opened(f)
	f.writeErr = errors.New("no space left")
	press(m, "milk")
	m.FlushNow()
	f.writeErr = nil
	opened(f)
	wantOnly(t, dir, "milk")
}

// Unsaved text that can't be read doesn't stop the notes opening.
func TestUnreadableUnsavedText(t *testing.T) {
	_, f, dir := onDisk(t, "old")
	if err := os.Mkdir(filepath.Join(dir, "notes.md.unsaved"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := opened(f).tabs[0]; !got.loaded || got.text() != "old" {
		t.Fatalf("opened with %q, loaded %v", got.text(), got.loaded)
	}
}

// The notes changed after the text couldn't be saved: they stay as they
// are, and the text is kept beside them under a name that says so.
func TestUnsavedTextWithNewerNotes(t *testing.T) {
	m, f, dir := onDisk(t, "old")
	f.writeErr = errors.New("no space left")
	press(m, "!")
	m.FlushNow()
	f.writeErr = nil
	put(t, dir, "notes.md", "newer")
	m = opened(f)
	if got := m.tabs[0].text(); got != "newer" || folder(t, dir)["notes.md"] != "newer" {
		t.Fatalf("opened with %q", got)
	}
	names, texts := besides(t, dir)
	if len(names) != 1 || !strings.HasPrefix(names[0], "notes.never-saved-") || texts[names[0]] != "!old" {
		t.Fatalf("beside the notes %q", texts)
	}
	if got := footer(m); !strings.Contains(got, names[0]) {
		t.Fatalf("footer %q doesn't say where it is", got)
	}
	opened(f)
	if again, _ := besides(t, dir); !slices.Equal(again, names) {
		t.Fatalf("a second open left %q", again)
	}
}

// Two editors whose saves both fail each keep their text.
func TestTwoEditorsUnsaved(t *testing.T) {
	a, f, dir := onDisk(t, "")
	b := opened(f)
	f.writeErr = errors.New("no space left")
	press(a, "one")
	press(b, "two")
	a.FlushNow()
	b.FlushNow()
	all := func() string {
		var out []string
		for _, text := range folder(t, dir) {
			out = append(out, text)
		}
		return strings.Join(out, "|")
	}
	if got := all(); !strings.Contains(got, "one") || !strings.Contains(got, "two") {
		t.Fatalf("the folder has %q", got)
	}
	f.writeErr = nil
	opened(f)
	if got := all(); !strings.Contains(got, "one") || !strings.Contains(got, "two") {
		t.Fatalf("after the next open the folder has %q", got)
	}
	if names, _ := besides(t, dir); slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, ".unsaved") }) {
		t.Fatalf("still unsaved: %q", names)
	}
}

// A Claude adds lines at the end while A types above them: both are kept, in
// the one file.
func TestLinesAddedElsewhereAreKept(t *testing.T) {
	for name, c := range map[string]struct{ read, typed, disk, want string }{
		"after a line break":  {"one\n", "!", "one\ntwo\n", "!one\ntwo\n"},
		"with no line break":  {"one", "!", "one\ntwo", "!one\ntwo"},
		"to an empty file":    {"", "mine", "theirs\n", "mine\ntheirs\n"},
		"A added there too":   {"one\n", "end", "one\ntwo\n", "one\nmine\ntwo\n"},
		"with Windows breaks": {"one\r\n", "!", "one\r\ntwo\r\n", "!one\r\ntwo\r\n"},
		"Windows, no break":   {"one", "!", "one\r\ntwo", "!one\r\ntwo"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, dir := onDisk(t, c.read)
			if c.typed == "end" {
				press(m, "down", "end", "mine")
			} else {
				press(m, c.typed)
			}
			row, col := m.tabs[0].row, m.tabs[0].col
			put(t, dir, "notes.md", c.disk)
			save(m)
			wantOnly(t, dir, c.want)
			if m.tabs[0].text() != c.want || m.tabs[0].row != row || m.tabs[0].col != col {
				t.Fatalf("the editor has %q with the cursor at %d,%d, want it at %d,%d", m.tabs[0].text(), m.tabs[0].row, m.tabs[0].col, row, col)
			}
		})
	}
}

// Any other change elsewhere is kept beside A's text, once, and the footer
// says where.
func TestOtherVersionIsKeptBeside(t *testing.T) {
	for name, disk := range map[string]string{"a line changed": "ONE\ntwo", "the last line carried on": "one\ntwo and a half"} {
		t.Run(name, func(t *testing.T) {
			m, _, dir := onDisk(t, "one\ntwo")
			press(m, "!")
			put(t, dir, "notes.md", disk)
			save(m)
			names, texts := besides(t, dir)
			if folder(t, dir)["notes.md"] != "!one\ntwo" {
				t.Fatalf("notes.md has %q, want A's text", folder(t, dir)["notes.md"])
			}
			if len(names) != 1 || !strings.HasPrefix(names[0], "notes.other-version-") || !strings.HasSuffix(names[0], ".md") || texts[names[0]] != disk {
				t.Fatalf("beside the notes %q, want the other version", texts)
			}
			if got := footer(m); !strings.Contains(got, "also changed elsewhere, kept in "+names[0]) || !strings.Contains(got, "saved") {
				t.Fatalf("footer %q", got)
			}
			press(m, "?")
			save(m)
			if again, _ := besides(t, dir); len(again) != 1 || folder(t, dir)["notes.md"] != "!?one\ntwo" {
				t.Fatalf("after the next save the folder has %q", folder(t, dir))
			}
		})
	}
}

// The footer's line goes once A has had time to read it.
func TestOtherVersionFooterGoes(t *testing.T) {
	m, _, dir := onDisk(t, "one")
	now := time.Now()
	m.now = func() time.Time { return now }
	press(m, "!")
	put(t, dir, "notes.md", "two")
	save(m)
	press(m, "a")
	if got := footer(m); !strings.Contains(got, "also changed elsewhere") {
		t.Fatalf("footer %q at the next key", got)
	}
	now = now.Add(time.Hour)
	if got := footer(m); !strings.Contains(got, "also changed elsewhere") {
		t.Fatalf("footer %q, gone before A was back", got)
	}
	press(m, "b")
	if got := footer(m); strings.Contains(got, "also changed elsewhere") {
		t.Fatalf("footer %q an hour later", got)
	}
}

// The other version can't be kept: nothing is written over it.
func TestOtherVersionNotKeptStopsTheSave(t *testing.T) {
	m, f, dir := onDisk(t, "one")
	files := &noKeeping{stuckFiles: f, err: errors.New("no space left")}
	m.files = files
	press(m, "!")
	put(t, dir, "notes.md", "two")
	save(m)
	wantOnly(t, dir, "two")
	if got := footer(m); !strings.Contains(got, "can't save the notes: no space left") {
		t.Fatalf("footer %q", got)
	}
	files.err = nil
	m.Update(pollMsg{})
	if names, texts := besides(t, dir); len(names) != 1 || texts[names[0]] != "two" || folder(t, dir)["notes.md"] != "!one" {
		t.Fatalf("the folder has %q", folder(t, dir))
	}
}

type noKeeping struct {
	*stuckFiles
	err error
}

func (n *noKeeping) Keep(name, kind, text string) (string, error) {
	if n.err != nil {
		return "", n.err
	}
	return n.stuckFiles.Keep(name, kind, text)
}

// The save after the other version was kept fails, and is tried again: it's
// kept once.
func TestOtherVersionIsKeptOnce(t *testing.T) {
	m, f, dir := onDisk(t, "one")
	press(m, "!")
	put(t, dir, "notes.md", "two")
	f.writeErr = errors.New("no space left")
	save(m)
	m.Update(pollMsg{})
	f.writeErr = nil
	m.Update(pollMsg{})
	if names, _ := besides(t, dir); len(names) != 1 || folder(t, dir)["notes.md"] != "!one" {
		t.Fatalf("the folder has %q", folder(t, dir))
	}
}

// A typed and took it back: there's nothing of A's to save, so the change
// made elsewhere is taken in.
func TestTypingTakenBackTakesTheOtherVersion(t *testing.T) {
	m, _, dir := onDisk(t, "one")
	press(m, "!", "backspace")
	put(t, dir, "notes.md", "two")
	save(m)
	wantOnly(t, dir, "two")
	if got := m.tabs[0].text(); got != "two" {
		t.Fatalf("the editor has %q", got)
	}
}

// Two editors open on one file: what's typed in each is kept.
func TestTwoEditorsOnOneFile(t *testing.T) {
	a, f, dir := onDisk(t, "shared\n")
	b := opened(f)
	press(a, "down", "from a")
	press(b, "down", "from b")
	save(a)
	save(b)
	a.Update(pollMsg{})
	wantOnly(t, dir, "shared\nfrom b\nfrom a")
	if a.tabs[0].text() != b.tabs[0].text() {
		t.Fatalf("one shows %q and the other %q", a.tabs[0].text(), b.tabs[0].text())
	}
}

// Two versions kept in the same second have a file each.
func TestKeepNeverWritesOver(t *testing.T) {
	_, f, dir := onDisk(t, "")
	one, err1 := f.Keep("project", "other-version", "one")
	two, err2 := f.Keep("project", "other-version", "two")
	if err1 != nil || err2 != nil || one == two {
		t.Fatalf("kept as %q (%v) and %q (%v)", one, err1, two, err2)
	}
	if got := folder(t, dir); got[one] != "one" || got[two] != "two" {
		t.Fatalf("the folder has %q", got)
	}
}

// TestMain keeps the tests off A's own state folder.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "notesview-state-")
	if err != nil {
		panic(err)
	}
	os.Setenv("INOUT_STATE_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// putLater writes file as something else does after the editor's last save.
func putLater(t *testing.T, dir, file, text string) {
	t.Helper()
	put(t, dir, file, text)
	at := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(dir, file), at, at); err != nil {
		t.Fatal(err)
	}
}

// Something that read the notes before A's text was saved writes its whole
// version: the notes are that, and A's are kept beside them, once for each
// stretch of typing.
func TestSavedTextWrittenOverIsKept(t *testing.T) {
	m, _, dir := onDisk(t, "old\n")
	press(m, "milk ")
	save(m)
	wantOnly(t, dir, "milk old\n")
	putLater(t, dir, "notes.md", "old, by Claude\n")
	m.Update(pollMsg{})
	names, texts := besides(t, dir)
	if len(names) != 1 || !strings.HasPrefix(names[0], "notes.your-version-") || texts[names[0]] != "milk old\n" {
		t.Fatalf("beside the notes %q, want A's version", texts)
	}
	if got := m.tabs[0].text(); got != "old, by Claude\n" {
		t.Fatalf("the editor has %q", got)
	}
	if got := footer(m); !strings.Contains(got, "changed elsewhere, yours is kept in "+names[0]) {
		t.Fatalf("footer %q", got)
	}

	at := time.Now().Add(time.Hour)
	put(t, dir, "notes.md", "again, by Claude\n")
	os.Chtimes(filepath.Join(dir, "notes.md"), at, at)
	m.Update(pollMsg{})
	if again, _ := besides(t, dir); !slices.Equal(again, names) {
		t.Fatalf("with nothing typed since, %q are kept", again)
	}
}

// Lines added at the end leave A's text in the notes, so nothing is kept
// then. It's still A's when the file is written over after that.
func TestSavedTextWithLinesAdded(t *testing.T) {
	m, _, dir := onDisk(t, "")
	press(m, "milk")
	save(m)
	putLater(t, dir, "notes.md", "milk\nby Claude\n")
	m.Update(pollMsg{})
	wantOnly(t, dir, "milk\nby Claude\n")
	at := time.Now().Add(time.Hour)
	put(t, dir, "notes.md", "by Claude\n")
	os.Chtimes(filepath.Join(dir, "notes.md"), at, at)
	m.Update(pollMsg{})
	if names, texts := besides(t, dir); len(names) != 1 || texts[names[0]] != "milk\nby Claude\n" {
		t.Fatalf("beside the notes %q", texts)
	}
}

// With nothing typed here, a change made elsewhere is only taken in.
func TestUntypedNotesAreNotKept(t *testing.T) {
	m, _, dir := onDisk(t, "old")
	putLater(t, dir, "notes.md", "new")
	m.Update(pollMsg{})
	wantOnly(t, dir, "new")
}

// The same when A typed again and took it back before the check.
func TestSavedTextWrittenOverAsTypingIsTakenBack(t *testing.T) {
	m, _, dir := onDisk(t, "old")
	press(m, "milk ")
	save(m)
	press(m, "x", "backspace")
	putLater(t, dir, "notes.md", "by Claude")
	save(m)
	names, texts := besides(t, dir)
	if len(names) != 1 || texts[names[0]] != "milk old" || m.tabs[0].text() != "by Claude" {
		t.Fatalf("beside the notes %q, the editor has %q", texts, m.tabs[0].text())
	}
}

// A's version can't be kept yet: the editor still has it, and says so.
func TestSavedTextNotKeptIsNotLetGo(t *testing.T) {
	m, f, dir := onDisk(t, "old")
	files := &noKeeping{stuckFiles: f, err: errors.New("no space left")}
	m.files = files
	press(m, "milk ")
	save(m)
	putLater(t, dir, "notes.md", "by Claude")
	m.Update(pollMsg{})
	if got := m.tabs[0].text(); got != "milk old" || !strings.Contains(footer(m), "no space left") {
		t.Fatalf("the editor has %q, footer %q", got, footer(m))
	}
	files.err = nil
	m.Update(pollMsg{})
	if names, texts := besides(t, dir); len(names) != 1 || texts[names[0]] != "milk old" || m.tabs[0].text() != "by Claude" {
		t.Fatalf("beside the notes %q, the editor has %q", texts, m.tabs[0].text())
	}
}

// The notes' folder can't be written at all: the text goes in InOut's state
// folder, and the next open saves it from there, in these notes only.
func TestUnsavedTextWhenTheFolderCantBeWritten(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	m, f, dir := onDisk(t, "old")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	if os.WriteFile(filepath.Join(dir, "x"), nil, 0o644) == nil {
		t.Skip("this user can write anywhere")
	}
	press(m, "!")
	if err := m.FlushNow(); err == nil {
		t.Fatal("the failed save wasn't given back")
	}
	wantOnly(t, dir, "old")
	if _, _, other := onDisk(t, "another's"); folder(t, other)["notes.md"] != "another's" {
		t.Fatal("another project's notes took it")
	}
	if got := opened(f).tabs[0].text(); got != "!old" {
		t.Fatalf("opened with %q while it still can't be saved", got)
	}
	os.Chmod(dir, 0o755)
	opened(f)
	wantOnly(t, dir, "!old")
	if left := f.Left("project"); len(left) != 0 {
		t.Fatalf("still unsaved: %+v", left)
	}
}

// The notes could never be read: what A typed is kept at exit, and once
// they can be it's beside them, as they have text of their own.
func TestTypedInNotesNeverReadIsKept(t *testing.T) {
	for name, text := range map[string]string{"with text": "old", "with no file": ""} {
		t.Run(name, func(t *testing.T) {
			m, f, dir := onDisk(t, text)
			if text == "" {
				os.Remove(filepath.Join(dir, "notes.md"))
			}
			m = opened(unreadable{f})
			press(m, "h", "i", "enter", "you")
			if err := m.FlushNow(); err != nil {
				t.Fatal(err)
			}
			if got := folder(t, dir); got["notes.md.unsaved"] != "hi\nyou" {
				t.Fatalf("the folder has %q", got)
			}
			opened(f)
			if text == "" {
				wantOnly(t, dir, "hi\nyou")
				return
			}
			names, texts := besides(t, dir)
			if len(names) != 1 || texts[names[0]] != "hi\nyou" || folder(t, dir)["notes.md"] != "old" {
				t.Fatalf("the folder has %q", folder(t, dir))
			}
		})
	}
}

type unreadable struct{ *stuckFiles }

func (unreadable) Read(string) (string, time.Time, error) {
	return "", time.Time{}, errors.New("permission denied")
}

// Nobody could say where the notes are: what A typed is in the state folder.
func TestTypedInNotesNeverFoundIsKept(t *testing.T) {
	state := t.TempDir()
	t.Setenv("INOUT_STATE_DIR", state)
	m := opened(&foundFiles{find: func() (diskFiles, error) { return nil, errors.New("no InOut server is running") }})
	press(m, "milk")
	m.FlushNow()
	var got []string
	for _, text := range folder(t, filepath.Join(state, "notes", "unsaved")) {
		got = append(got, text)
	}
	if len(got) != 1 || got[0] != "milk" {
		t.Fatalf("kept %q", got)
	}
}

// An older file copied over the notes with its own time: A's text has gone
// from the file, so it's kept beside it and the editor shows what's there.
func TestSavedTextSwappedForAnOlderFile(t *testing.T) {
	m, _, dir := onDisk(t, "old")
	press(m, "milk ")
	save(m)
	put(t, dir, "notes.md", "a copy")
	at := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "notes.md"), at, at); err != nil {
		t.Fatal(err)
	}
	m.Update(pollMsg{})
	names, texts := besides(t, dir)
	if len(names) != 1 || texts[names[0]] != "milk old" || m.tabs[0].text() != "a copy" {
		t.Fatalf("beside the notes %q, the editor has %q", texts, m.tabs[0].text())
	}
}

// A's saved text is written over just before the editor ends, or was
// earlier and couldn't be kept: it's kept as the editor ends, or put by.
func TestVersionStillToKeepAtExit(t *testing.T) {
	for _, full := range []bool{false, true} {
		for _, noticed := range []bool{false, true} {
			m, f, dir := onDisk(t, "old")
			files := &noKeeping{stuckFiles: f}
			m.files = files
			press(m, "milk ")
			save(m)
			putLater(t, dir, "notes.md", "by Claude")
			if full || noticed {
				files.err = errors.New("no space left")
			}
			if noticed {
				m.Update(pollMsg{})
			}
			if !full {
				files.err = nil
			}
			m.FlushNow()
			names, texts := besides(t, dir)
			if len(names) != 1 || texts[names[0]] != "milk old" || folder(t, dir)["notes.md"] != "by Claude" {
				t.Fatalf("full %v, noticed %v: the folder has %q", full, noticed, folder(t, dir))
			}
			m = opened(f)
			if names, texts = besides(t, dir); len(names) != 1 || texts[names[0]] != "milk old" || m.tabs[0].text() != "by Claude" {
				t.Fatalf("full %v, noticed %v: after the next open the folder has %q", full, noticed, folder(t, dir))
			}
		}
	}
}
