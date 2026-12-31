package notesview

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/tabprog"
)

// startOf is the cursor at the start of text.
func startOf(text string) *Place {
	line, _, _ := strings.Cut(plainBreaks(text), "\n")
	return &Place{Line: line}
}

// fakeFiles is two notes held in memory, as Files.
type fakeFiles struct {
	mu     sync.Mutex
	text   map[string]string
	mtime  map[string]time.Time
	writes []string // "name=text", in order
	places map[string]*Place
}

func newFakeFiles() *fakeFiles {
	return &fakeFiles{text: map[string]string{}, mtime: map[string]time.Time{}}
}

func (f *fakeFiles) Read(name string) (string, time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.text[name], f.mtime[name], nil
}

func (f *fakeFiles) Write(name, text string) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.text[name] = text
	f.writes = append(f.writes, name+"="+text)
	f.mtime[name] = time.Now()
	return f.mtime[name], nil
}

// The in-memory files are never left unsaved, and keep other versions in text.
func (f *fakeFiles) Keep(name, kind, text string) (string, error) {
	f.text[name+"."+kind] = text
	return name + "." + kind, nil
}
func (f *fakeFiles) Leave(string, string, time.Time) (string, error) {
	return "", errors.New("not here")
}
func (f *fakeFiles) Left(string) []Unsaved { return nil }
func (f *fakeFiles) Drop(string) error     { return nil }

// Place is the start of the notes unless one was kept, as most tests here
// are about something else than where the cursor starts.
func (f *fakeFiles) Place(name string) *Place {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.places[name]; ok {
		return p
	}
	return startOf(f.text[name])
}

func (f *fakeFiles) SetPlace(name string, p Place) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.places == nil {
		f.places = map[string]*Place{}
	}
	f.places[name] = &p
	return nil
}

// failingRead is files whose reads fail.
type failingRead struct{ *fakeFiles }

func (failingRead) Read(string) (string, time.Time, error) {
	return "", time.Time{}, errors.New("permission denied")
}

// editor is a notes editor on f, w by h, that has read its files.
func editor(t *testing.T, f *fakeFiles, w, h int) *Model {
	t.Helper()
	m := New(f, "project", "mine")
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.Update(m.read()())
	return m
}

var named = map[string]tea.KeyPressMsg{
	"enter":     {Code: tea.KeyEnter},
	"tab":       {Code: tea.KeyTab},
	"backspace": {Code: tea.KeyBackspace},
	"delete":    {Code: tea.KeyDelete},
	"left":      {Code: tea.KeyLeft},
	"right":     {Code: tea.KeyRight},
	"up":        {Code: tea.KeyUp},
	"down":      {Code: tea.KeyDown},
	"home":      {Code: tea.KeyHome},
	"end":       {Code: tea.KeyEnd},
	"pgup":      {Code: tea.KeyPgUp},
	"pgdown":    {Code: tea.KeyPgDown},
	"ctrl+c":    {Code: 'c', Mod: tea.ModCtrl},
}

// press sends keys: a name from named, or else the text typed.
func press(m *Model, keys ...string) tea.Cmd {
	var last tea.Cmd
	for _, k := range keys {
		if msg, ok := named[k]; ok {
			_, last = m.Update(msg)
			continue
		}
		for _, r := range k {
			_, last = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
	}
	return last
}

func plain(m *Model) string { return ansi.Strip(m.View().Content) }

func rows(m *Model) []string { return strings.Split(plain(m), "\n") }

func footer(m *Model) string {
	r := rows(m)
	return strings.TrimSpace(r[len(r)-1])
}

func TestNotesTypesAndSaves(t *testing.T) {
	f := newFakeFiles()
	m := editor(t, f, 80, 10)
	press(m, "h", "i", "enter", "t", "h", "e", "r", "e")
	if got := footer(m); got != "saving" {
		t.Fatalf("footer before the tick = %q", got)
	}
	if len(f.writes) != 0 {
		t.Fatalf("wrote before the tick: %v", f.writes)
	}
	m.Update(saveMsg{gen: m.gen})
	if len(f.writes) != 1 || f.writes[0] != "project=hi\nthere" {
		t.Fatalf("writes = %q", f.writes)
	}
	if got := footer(m); got != "saved" {
		t.Fatalf("footer after the tick = %q", got)
	}
}

func TestNotesStaleSaveTickIsIgnored(t *testing.T) {
	f := newFakeFiles()
	m := editor(t, f, 80, 10)
	press(m, "a")
	old := m.gen
	press(m, "b")
	m.Update(saveMsg{gen: old})
	if len(f.writes) != 0 {
		t.Fatalf("a tick from before the last change saved: %v", f.writes)
	}
}

func TestNotesTabSwitches(t *testing.T) {
	f := newFakeFiles()
	m := editor(t, f, 80, 10)
	press(m, "a")
	press(m, "tab")
	press(m, "b")
	if top := rows(m)[0]; !strings.HasPrefix(top, " project | mine ") {
		t.Fatalf("tab row = %q", top)
	}
	// Mine is the highlighted one: reverse video on its label.
	if !strings.Contains(m.View().Content, "\x1b[7m mine \x1b[m") && !strings.Contains(m.View().Content, "\x1b[7m mine ") {
		t.Fatalf("mine isn't highlighted: %q", strings.Split(m.View().Content, "\n")[0])
	}
	m.Update(saveMsg{gen: m.gen})
	if f.text["project"] != "a" || f.text["mine"] != "b" {
		t.Fatalf("project=%q mine=%q", f.text["project"], f.text["mine"])
	}
	press(m, "tab")
	if !strings.Contains(plain(m), "a") {
		t.Fatalf("project text not back: %q", plain(m))
	}
}

func TestNotesEditing(t *testing.T) {
	f := newFakeFiles()
	m := editor(t, f, 80, 10)
	text := func() string { return m.tabs[0].text() }

	press(m, "a", "b", "c", "backspace")
	if text() != "ab" {
		t.Fatalf("backspace: %q", text())
	}
	press(m, "left", "left", "delete")
	if text() != "b" {
		t.Fatalf("delete: %q", text())
	}
	press(m, "home", "x", "end", "y")
	if text() != "xby" {
		t.Fatalf("home/end: %q", text())
	}
	press(m, "left", "enter")
	if text() != "xb\ny" {
		t.Fatalf("enter splits: %q", text())
	}
	press(m, "up", "right", "right", "right")
	// right at a line's end goes to the next line's start.
	press(m, "z")
	if text() != "xb\nzy" {
		t.Fatalf("right across lines: %q", text())
	}
	press(m, "left", "backspace")
	if text() != "xbzy" {
		t.Fatalf("backspace joins lines: %q", text())
	}

	// Page up and down on 100 lines, 10 high (8 body rows).
	m = editor(t, newFakeFiles(), 80, 10)
	for i := 0; i < 100; i++ {
		press(m, "enter")
	}
	if m.tabs[0].row != 100 {
		t.Fatalf("row = %d", m.tabs[0].row)
	}
	press(m, "pgup")
	if m.tabs[0].row != 92 {
		t.Fatalf("pgup row = %d", m.tabs[0].row)
	}
	press(m, "pgdown", "pgdown")
	if m.tabs[0].row != 100 {
		t.Fatalf("pgdown row = %d", m.tabs[0].row)
	}
	press(m, "up", "up")
	if r := rows(m); len(r) != 10 {
		t.Fatalf("view has %d rows", len(r))
	}
}

func TestNotesWraps(t *testing.T) {
	f := newFakeFiles()
	f.text["project"] = strings.Repeat("x", 300)
	m := editor(t, f, 80, 12)
	n := 0
	for _, r := range rows(m)[1 : len(rows(m))-1] {
		if strings.Contains(r, "x") {
			n++
		}
	}
	if n != 4 {
		t.Fatalf("300 chars at width 80 show on %d rows:\n%s", n, plain(m))
	}
}

func TestNotesReloadsWhenClean(t *testing.T) {
	f := newFakeFiles()
	t0 := time.Now()
	f.text["project"], f.mtime["project"] = "old", t0
	m := editor(t, f, 80, 10)
	f.text["project"], f.mtime["project"] = "new from disk", t0.Add(time.Minute)
	m.Update(pollMsg{})
	if !strings.Contains(plain(m), "new from disk") {
		t.Fatalf("not reloaded:\n%s", plain(m))
	}
}

// Whether the file changed is told by its text: one with the same text and a
// newer time leaves the notes as they are, and one with another text is
// taken in whatever its time (cp -p puts an older file there as it was).
func TestNotesReloadGoesByTheText(t *testing.T) {
	f := newFakeFiles()
	t0 := time.Now()
	f.text["project"], f.mtime["project"] = "old\r\ntext", t0
	m := editor(t, f, 80, 10)
	press(m, "down", "end")
	f.mtime["project"] = t0.Add(time.Minute)
	m.Update(pollMsg{})
	if n := m.tabs[0]; n.text() != "old\r\ntext" || n.row != 1 || n.col != 4 {
		t.Fatalf("a newer time alone left %q with the cursor at %d,%d", n.text(), n.row, n.col)
	}
	f.text["project"], f.mtime["project"] = "older", t0.Add(-time.Hour)
	m.Update(pollMsg{})
	if got := m.tabs[0].text(); got != "older" {
		t.Fatalf("an older file with other text left %q", got)
	}
}

func TestNotesKeepsTypingOverDiskChange(t *testing.T) {
	f := newFakeFiles()
	t0 := time.Now()
	f.text["project"], f.mtime["project"] = "old", t0
	m := editor(t, f, 80, 10)
	press(m, "!")
	f.text["project"], f.mtime["project"] = "disk change", t0.Add(time.Minute)
	m.Update(pollMsg{})
	if m.tabs[0].text() != "!old" {
		t.Fatalf("typing lost: %q", m.tabs[0].text())
	}
	m.Update(saveMsg{gen: m.gen})
	if f.text["project"] != "!old" {
		t.Fatalf("saved %q, want what was typed", f.text["project"])
	}
	if got := f.text["project.other-version"]; got != "disk change" {
		t.Fatalf("the disk's version was kept as %q", got)
	}
}

func TestNotesSavesOnQuit(t *testing.T) {
	f := newFakeFiles()
	m := editor(t, f, 80, 10)
	press(m, "h", "i")
	cmd := press(m, "ctrl+c")
	if f.text["project"] != "hi" {
		t.Fatalf("not saved on quit: %q", f.text["project"])
	}
	if cmd == nil {
		t.Fatal("no quit command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("ctrl+c didn't quit")
	}
}

func TestRunFindsProjectDir(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", "/state")
	var gotOp, gotCaller string
	call := func(op, caller string) (string, error) {
		gotOp, gotCaller = op, caller
		return "/state/projects/p7", nil
	}
	project, mine, err := locate("tab9", call)
	if err != nil {
		t.Fatal(err)
	}
	if gotOp != "project-path" || gotCaller != "tab9" {
		t.Fatalf("called %q as %q", gotOp, gotCaller)
	}
	if project != "/state/projects/p7/notes.md" || mine != filepath.Join("/state", "notes", "p7.md") {
		t.Fatalf("project %q mine %q", project, mine)
	}
}

func TestRunTopLevel(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", "/state")
	call := func(string, string) (string, error) { return "", errors.New("this tab isn't in a project") }
	project, mine, err := locate("tab9", call)
	if err != nil {
		t.Fatal(err)
	}
	if project != filepath.Join(paths.Harness(), "notes.md") || mine != filepath.Join("/state", "notes", "top.md") {
		t.Fatalf("project %q mine %q", project, mine)
	}
}

// A project whose folder is called top has notes of A's own apart from the
// top level's: in one file they'd have two editors.
func TestRunProjectCalledTop(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", "/state")
	_, project, err1 := locate("tab9", func(string, string) (string, error) { return "/state/projects/top", nil })
	_, top, err2 := locate("tab9", func(string, string) (string, error) { return "", errors.New("this tab isn't in a project") })
	if err1 != nil || err2 != nil || project == top {
		t.Fatalf("project top's are %q and the top level's %q (%v, %v)", project, top, err1, err2)
	}
}

// Asked to end, as its tab closes, the editor first takes in what has been
// typed at it and is still coming, and the notes being read if they are.
func TestHangUpWaitsForWhatWasTyped(t *testing.T) {
	f := newFakeFiles()
	m := New(f, "project", "mine")
	now := time.Now()
	m.now = func() time.Time { return now }
	ends := func(cmd tea.Cmd) bool {
		if cmd == nil {
			return false
		}
		_, is := cmd().(tea.QuitMsg)
		return is
	}
	_, cmd := m.Update(tabprog.HangUp{})
	press(m, "h")
	now = now.Add(200 * time.Millisecond)
	if _, cmd = m.Update(endMsg{}); ends(cmd) {
		t.Fatal("ended with text typed and the notes still being read")
	}
	m.Update(m.read()())
	press(m, "i")
	if _, cmd = m.Update(endMsg{}); ends(cmd) {
		t.Fatal("ended as A typed")
	}
	now = now.Add(200 * time.Millisecond)
	if _, cmd = m.Update(endMsg{}); !ends(cmd) {
		t.Fatal("didn't end once A had stopped")
	}
	m.FlushNow()
	if f.text["project"] != "hi" {
		t.Fatalf("saved %q", f.text["project"])
	}

	// Never read, or typed at for ever, it ends all the same.
	m = New(f, "project", "mine")
	m.now = func() time.Time { return now }
	m.Update(tabprog.HangUp{})
	now = now.Add(hangUpMost)
	press(m, "x")
	if _, cmd = m.Update(endMsg{}); !ends(cmd) {
		t.Fatal("didn't end in time for the tab")
	}
}

// The server starts a tab's program before it lists the tab, so the editor
// can ask about itself too soon.
func TestRunAsksAgainUntilItsTabIsListed(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", "/state")
	asked := 0
	call := func(string, string) (string, error) {
		if asked++; asked < 3 {
			return "", errors.New("no tab has the id tab9")
		}
		return "/state/projects/p7", nil
	}
	project, _, err := locate("tab9", call)
	if err != nil || project != "/state/projects/p7/notes.md" {
		t.Fatalf("project %q (%v), want p7's notes", project, err)
	}
}

func TestRunOtherFailureIsAnError(t *testing.T) {
	call := func(string, string) (string, error) { return "", errors.New("no InOut server is running") }
	if _, _, err := locate("tab9", call); err == nil {
		t.Fatal("a failed call was taken as top level")
	}
}

func TestFilesReadWrite(t *testing.T) {
	dir := t.TempDir()
	fs := diskFiles{"project": filepath.Join(dir, "a", "b", "notes.md")}
	text, mt, err := fs.Read("project")
	if err != nil || text != "" || !mt.IsZero() {
		t.Fatalf("missing file: %q %v %v", text, mt, err)
	}
	wmt, err := fs.Write("project", "hello")
	if err != nil {
		t.Fatal(err)
	}
	text, mt, err = fs.Read("project")
	if err != nil || text != "hello" || mt.IsZero() || !mt.Equal(wmt) {
		t.Fatalf("after write: %q %v %v", text, mt, err)
	}
}

func TestNotesNoSaveBeforeLoad(t *testing.T) {
	f := newFakeFiles()
	f.text["project"] = "precious"
	m := New(f, "project", "mine")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
	if cmd := press(m, "x"); cmd != nil {
		t.Fatal("typing before the first read was taken")
	}
	if got := footer(m); got != "loading" {
		t.Fatalf("footer = %q", got)
	}
	m.Update(saveMsg{gen: m.gen})
	m.FlushNow()
	if len(f.writes) != 0 {
		t.Fatalf("wrote a tab never read: %v", f.writes)
	}
}

// What's typed and pasted before the files have been read goes in once they
// have, each in the tab it was typed in, and is saved.
func TestNotesTypedBeforeTheFirstReadIsKept(t *testing.T) {
	f := newFakeFiles()
	m := New(f, "project", "mine")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
	press(m, "o", "n", "enter")
	m.Update(tea.PasteMsg{Content: "two"})
	m.Update(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl}) // Enter before the program had the terminal
	press(m, "tab", "m", "e", "tab")
	_, cmd := m.Update(m.read()())
	if cmd == nil {
		t.Fatal("nothing waits to save it")
	}
	press(m, "x")
	m.FlushNow()
	if p, a := f.text["project"], f.text["mine"]; p != "on\ntwo\nx" || a != "me" {
		t.Fatalf("saved %q and %q, want all that was typed", p, a)
	}
}

// Typed while the file can't be read, it's put in and saved once it can.
func TestNotesTypedWhileTheFileCantBeRead(t *testing.T) {
	broken := true
	files := &foundFiles{find: func() (diskFiles, error) {
		if broken {
			return nil, errors.New("no InOut server is running")
		}
		dir := t.TempDir()
		return diskFiles{"project": filepath.Join(dir, "notes.md"), "mine": filepath.Join(dir, "mine.md")}, nil
	}}
	m := New(files, "project", "mine")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
	m.Update(m.read()())
	press(m, "h", "i")
	broken = false
	m.Update(pollMsg{})
	if err := m.FlushNow(); err != nil {
		t.Fatal(err)
	}
	if text, _, err := files.Read("project"); err != nil || text != "hi" {
		t.Fatalf("saved %q (%v), want hi", text, err)
	}
}

func TestNotesNoSaveAfterReadError(t *testing.T) {
	f := failingRead{newFakeFiles()}
	m := New(f, "project", "mine")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
	m.Update(m.read()())
	press(m, "x")
	m.Update(saveMsg{gen: m.gen})
	m.Update(pollMsg{})
	if len(f.writes) != 0 {
		t.Fatalf("wrote over a file that couldn't be read: %v", f.writes)
	}
	if got := footer(m); !strings.Contains(got, "permission denied") {
		t.Fatalf("footer = %q", got)
	}
}

func TestNotesReadClearsError(t *testing.T) {
	f := newFakeFiles()
	m := New(f, "project", "mine")
	m.Update(readMsg{errs: [2]error{errors.New("boom"), nil}})
	m.Update(readMsg{})
	if got := footer(m); got != "saved" {
		t.Fatalf("footer = %q", got)
	}
}

func TestNotesFlushNowSavesLoadedDirtyTabs(t *testing.T) {
	f := newFakeFiles()
	m := editor(t, f, 80, 10)
	press(m, "h", "i")
	if err := m.FlushNow(); err != nil {
		t.Fatal(err)
	}
	if f.text["project"] != "hi" || len(f.writes) != 1 {
		t.Fatalf("writes = %q", f.writes)
	}
	if got := footer(m); got != "saved" {
		t.Fatalf("footer = %q", got)
	}
	// Never read: left alone.
	g := newFakeFiles()
	n := New(g, "project", "mine")
	n.tabs[0].dirty = true
	if err := n.FlushNow(); err != nil || len(g.writes) != 0 {
		t.Fatalf("flushed a tab never read: %v %v", err, g.writes)
	}
}

// runProgram runs p, the program of m, as Run does: what is unsaved as it
// ends is saved.
func runProgram(p *tea.Program, m *Model) error {
	_, err := p.Run()
	return errors.Join(err, m.FlushNow())
}

func TestRunProgramSavesAfterQuit(t *testing.T) {
	f := newFakeFiles()
	m := New(f, "project", "mine")
	p := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(io.Discard))
	done := make(chan error, 1)
	go func() { done <- runProgram(p, m) }()
	p.Send(tea.WindowSizeMsg{Width: 80, Height: 10})
	p.Send(readMsg{})
	p.Send(tea.KeyPressMsg{Code: 'h', Text: "h"})
	p.Send(tea.KeyPressMsg{Code: 'i', Text: "i"})
	p.Quit() // before the 300ms save tick
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the program didn't end")
	}
	if f.text["project"] != "hi" {
		t.Fatalf("not written after the program ended: %q", f.text["project"])
	}
}

func TestNotesPollClearsErrorWithoutNewerFile(t *testing.T) {
	f := newFakeFiles()
	m := editor(t, f, 80, 10)
	m.tabs[0].err = "can't read the notes: boom"
	m.Update(pollMsg{})
	if got := footer(m); got != "saved" {
		t.Fatalf("footer = %q", got)
	}
}

func TestNotesInterruptSaves(t *testing.T) {
	f := newFakeFiles()
	m := editor(t, f, 80, 10)
	press(m, "h")
	_, cmd := m.Update(tea.InterruptMsg{})
	if f.text["project"] != "h" || cmd == nil {
		t.Fatalf("saved %q, cmd %v", f.text["project"], cmd)
	}
}

func click(m *Model, x, y int) { m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}) }

// A click puts the cursor where it is, in a line that's wrapped too, and
// at the end of what's there when it's past that.
func TestNotesClickPlacesTheCursor(t *testing.T) {
	f := newFakeFiles()
	f.text["project"] = "one\n" + strings.Repeat("x", 25) + "\nthree"
	m := editor(t, f, 10, 12)
	for _, c := range []struct{ x, y, row, col int }{
		{1, 1, 0, 1},
		{9, 1, 0, 3},  // past the end of the line
		{4, 2, 1, 4},  // the long line's first row
		{4, 3, 1, 14}, // its second
		{9, 4, 1, 25}, // past the end of its last
		{2, 5, 2, 2},
		{3, 9, 2, 5}, // under the text
	} {
		click(m, c.x, c.y)
		if n := m.tabs[0]; n.row != c.row || n.col != c.col {
			t.Errorf("a click at %d,%d put the cursor at %d,%d, want %d,%d", c.x, c.y, n.row, n.col, c.row, c.col)
		}
	}
	click(m, 1, 1)
	press(m, "!")
	if got := m.tabs[0].text(); !strings.HasPrefix(got, "o!ne\n") {
		t.Fatalf("typed after the click: %q", got)
	}
	m.Update(tea.MouseClickMsg{X: 0, Y: 5, Button: tea.MouseRight})
	click(m, 0, 11) // the footer
	if n := m.tabs[0]; n.row != 0 || n.col != 2 {
		t.Fatalf("another button or the footer moved the cursor to %d,%d", n.row, n.col)
	}
}

func TestNotesClickPicksATab(t *testing.T) {
	m := editor(t, newFakeFiles(), 80, 10)
	for _, c := range []struct{ x, cur int }{{12, 1}, {0, 0}, {10, 1}, {8, 0}, {15, 1}, {9, 1}, {16, 1}} {
		click(m, c.x, 0) // " project | mine ": the bar between them and what's after pick none
		if m.cur != c.cur {
			t.Fatalf("a click at %d shows tab %d, want %d", c.x, m.cur, c.cur)
		}
	}
	if v := m.View(); v.MouseMode != tea.MouseModeCellMotion {
		t.Fatal("the editor doesn't ask for the mouse")
	}
}

// The wheel scrolls and leaves the cursor, through checks of the files
// too; typing shows it again.
func TestNotesWheelScrolls(t *testing.T) {
	f := newFakeFiles()
	for i := range 40 {
		f.text["project"] += fmt.Sprintf("line %d\n", i)
	}
	m := editor(t, f, 20, 10) // 8 rows of notes
	wheel := func(b tea.MouseButton, n int) {
		for range n {
			m.Update(tea.MouseWheelMsg{Button: b})
		}
	}
	wheel(tea.MouseWheelDown, 4)
	m.Update(pollMsg{})
	if n := m.tabs[0]; n.row != 0 || n.col != 0 || strings.TrimSpace(rows(m)[1]) != "line 12" {
		t.Fatalf("four notches show %q with the cursor at %d,%d", rows(m)[1], n.row, n.col)
	}
	if c := m.View().Cursor; c != nil {
		t.Fatalf("a cursor shows at %+v, off the line it's in", c)
	}
	click(m, 0, 2)
	if n := m.tabs[0]; n.row != 13 || m.View().Cursor == nil {
		t.Fatalf("a click after scrolling put the cursor in line %d", n.row)
	}
	wheel(tea.MouseWheelDown, 50)
	if got := m.tabs[0].top; got != 33 {
		t.Fatalf("scrolled to row %d, want the last 8 of 41", got)
	}
	wheel(tea.MouseWheelUp, 50)
	if got := m.tabs[0].top; got != 0 {
		t.Fatalf("scrolled back to row %d", got)
	}
	press(m, "x")
	if m.View().Cursor == nil || !strings.Contains(plain(m), "xline 13") {
		t.Fatalf("typing didn't bring the cursor back:\n%s", plain(m))
	}
}

// Empty notes say what they're for until something is typed, and none of that
// is kept as notes.
func TestEmptyNotesSayWhatTheyreFor(t *testing.T) {
	f := newFakeFiles()
	m := editor(t, f, 60, 10)
	if got := plain(m); !strings.Contains(got, "Nothing yet. What you type here is saved as you go, and your") {
		t.Fatalf("the project's:\n%s", got)
	}
	press(m, "h")
	if got := plain(m); strings.Contains(got, "Nothing yet") {
		t.Errorf("once something is typed:\n%s", got)
	}
	if got := m.tabs[0].text(); got != "h" {
		t.Errorf("the notes are %q", got)
	}
	press(m, "tab")
	if got := plain(m); !strings.Contains(got, "yours alone") {
		t.Errorf("their own:\n%s", got)
	}
	if n := New(f, "project", "mine"); strings.Contains(n.View().Content, "Nothing yet") {
		t.Error("it says so before it has read them")
	}
}
