package app

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// savingWindow is a window that saves as the real program does, this long
// after it's asked, and how many times it has read or written its file.
func savingWindow(t *testing.T, after time.Duration) (h *harness, touched *atomic.Int32) {
	t.Helper()
	h = startWith(t, Options{Settings: testSettings(t), AppState: filepath.Join(t.TempDir(), "app.json")}, 120, 30, threeTabs)
	touched = &atomic.Int32{}
	h.m.saver.after = after
	h.m.saver.read = func(path string) (appState, bool, error) {
		touched.Add(1)
		return readAppState(path)
	}
	h.m.saver.write = func(path string, st appState) error {
		touched.Add(1)
		return saveAppState(path, st)
	}
	return h, touched
}

// Nothing is drawn until a key has been handled, so nothing touches a file
// while it is: not a switch, a fold or a notification read. All of them are
// one save.
func TestSwitchingTabsTouchesNoFileUntilLater(t *testing.T) {
	h, touched := savingWindow(t, time.Hour)
	before := loadAppState(h.m.appStatePath)
	visit(h, "2")
	visit(h, "3")
	h.m.col1Fold(repoRow("/src/inout"))
	h.m.col1Fold(archivedRow)
	h.m.shell.list.fold(h.m, "sessions")
	at := h.m.reads.Visited[h.m.focused] + 5000
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{{At: at, Tab: h.m.focused, Name: "c", Kind: protocol.NotifyDone, Text: "done"}}})
	if h.m.reads.Visited[h.m.focused] != at {
		t.Fatal("the notification wasn't read as it came")
	}
	if n := touched.Load(); n != 0 {
		t.Fatalf("app.json was read or written %d times while the window was handling keys", n)
	}
	h.m.Left()
	if n := touched.Load(); n != 2 {
		t.Fatalf("app.json was read or written %d times as the window closed, want one of each", n)
	}
	st := loadAppState(h.m.appStatePath)
	if !slices.Equal(st.Recent, h.m.recent) || slices.Equal(st.Recent, before.Recent) {
		t.Errorf("the visits saved are %v, want %v", st.Recent, h.m.recent)
	}
	for _, id := range []string{"b", "c"} {
		if st.NotesVisited[id] == 0 || st.NotesVisited[id] != h.m.reads.Visited[id] {
			t.Errorf("%s was last visited at %d in the file, want %d", id, st.NotesVisited[id], h.m.reads.Visited[id])
		}
	}
	if !slices.Contains(st.Col1Folded, repoRow("/src/inout")) {
		t.Errorf("the folds saved are %v", st.Col1Folded)
	}
	if want := foldKey(h.m, "sessions"); !slices.Contains(st.Col2Folded, want) {
		t.Errorf("column 2's folds saved are %v, want %s", st.Col2Folded, want)
	}
	if !st.ArchivedOpen {
		t.Error("Archived was opened, and that isn't saved")
	}
	h.m.Left()
	if n := touched.Load(); n != 2 {
		t.Errorf("with nothing to save it was read or written again")
	}
}

// The save comes by itself, and what's asked for after it has its own.
func TestVisitsAreSavedAMomentLater(t *testing.T) {
	h, _ := savingWindow(t, time.Millisecond)
	for _, to := range []string{"2", "3", "2"} {
		visit(h, to)
		want := h.m.focused
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			if st := loadAppState(h.m.appStatePath); len(st.Recent) > 0 && st.Recent[0] == want {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("the visit to %s was never saved", want)
			}
		}
	}
	h.m.Left()
}

// What another window saves while a save waits is still there after it.
func TestASaveThatWaitedKeepsWhatAnotherWindowSaved(t *testing.T) {
	h, _ := savingWindow(t, time.Hour)
	visit(h, "2")
	other := loadAppState(h.m.appStatePath)
	other.Col1Folded, other.EverythingSeen = []string{"repo:/other"}, 77
	other.Recent = []string{"elsewhere"}
	other.NotesVisited = map[string]int64{"elsewhere": 88}
	if err := saveAppState(h.m.appStatePath, other); err != nil {
		t.Fatal(err)
	}
	h.m.Left()
	st := loadAppState(h.m.appStatePath)
	if !slices.Equal(st.Col1Folded, other.Col1Folded) || st.EverythingSeen != 77 {
		t.Errorf("the other window's folds are gone: %+v", st)
	}
	if st.Recent[0] != h.m.focused || !slices.Contains(st.Recent, "elsewhere") {
		t.Errorf("the visits saved are %v", st.Recent)
	}
}

// Two windows on one file. Each saves only what was changed in it, so the
// other's stays, and of the same thing changed in both the later save wins.
func TestTwoWindowsKeepEachOthersFolds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	a, b, c := repoRow("/src/a"), repoRow("/src/b"), repoRow("/src/c")
	if err := saveAppState(path, appState{Col1Folded: []string{a, c}}); err != nil {
		t.Fatal(err)
	}
	open := func() *Model {
		m := New(newFake(), Options{Settings: testSettings(t), AppState: path})
		m.saver.after = time.Hour
		return m
	}
	one, two := open(), open()
	folded := func(when string, want ...string) {
		t.Helper()
		if got := loadAppState(path).Col1Folded; !slices.Equal(got, want) {
			t.Errorf("%s: folded %v, want %v", when, got, want)
		}
	}
	one.col1Fold(a) // unfolds it
	one.Left()
	two.col1Fold(b) // two still has a folded
	two.Left()
	folded("different ones", b, c)
	one.col1Fold(archivedRow)
	one.Left()
	two.col1Fold(b)
	two.Left()
	folded("one of its own again", c)
	if !loadAppState(path).ArchivedOpen {
		t.Error("Archived is shut again by a window that never touched it")
	}
	one.col1Fold(c) // unfolds it
	one.Left()
	two.col1Fold(c)
	two.col1Fold(c) // unfolds it and folds it again
	two.Left()
	folded("the same one", c)
}

// The visits in a save that failed are saved with the next one. Its folds
// aren't: another window may have changed the same heading since.
func TestAFailedSaveIsTriedAgainWithoutItsFolds(t *testing.T) {
	h, _ := savingWindow(t, time.Hour)
	works, path, a := h.m.saver.write, h.m.appStatePath, repoRow("/src/a")
	h.m.saver.write = func(string, appState) error { return errors.New("no room") }
	visit(h, "2")
	h.m.col1Fold(a)
	h.m.col1Fold(archivedRow)
	h.m.saver.save()
	h.m.saver.write = works

	other := New(newFake(), Options{Settings: testSettings(t), AppState: path})
	other.saver.after = time.Hour
	other.col1Fold(a)
	other.col1Fold(a) // folds it and unfolds it again
	other.recent = []string{"newer"}
	other.saveRecent()
	other.Left()

	h.m.col1Fold(repoRow("/src/b"))
	h.m.Left()
	st := loadAppState(path)
	if !slices.Equal(st.Col1Folded, []string{repoRow("/src/b")}) || st.ArchivedOpen {
		t.Errorf("a fold that failed to save came back: %+v", st)
	}
	if len(st.Recent) < 2 || st.Recent[0] != "newer" || st.Recent[1] != h.m.focused || st.NotesVisited[h.m.focused] == 0 {
		t.Errorf("the visit that failed to save is lost: %+v", st)
	}
}

// With the file gone or broken, a save writes all the window remembers, not
// only what has just changed. One that can't be read is left alone.
func TestASaveWithNoGoodFileWritesEverything(t *testing.T) {
	for name, spoil := range map[string]func(string) error{
		"gone":   os.Remove,
		"broken": func(path string) error { return os.WriteFile(path, []byte(`{"recent":["`), 0o644) },
	} {
		h, _ := savingWindow(t, time.Hour)
		h.m.col1Fold(repoRow("/src/a"))
		h.m.col1Fold(archivedRow)
		visit(h, "2")
		h.m.Left()
		if err := spoil(h.m.appStatePath); err != nil {
			t.Fatal(err)
		}
		h.m.col1Fold(repoRow("/src/b"))
		h.m.Left()
		st := loadAppState(h.m.appStatePath)
		if !slices.Equal(st.Col1Folded, []string{repoRow("/src/a"), repoRow("/src/b")}) || !st.ArchivedOpen || !slices.Equal(st.Recent, h.m.recent) || st.NotesVisited["b"] == 0 {
			t.Errorf("%s: saved %+v", name, st)
		}
	}
	h, _ := savingWindow(t, time.Hour)
	reads := h.m.saver.read
	h.m.saver.read = func(string) (appState, bool, error) { return appState{}, false, errors.New("too many open files") }
	h.m.saver.write = func(string, appState) error { t.Error("a file that couldn't be read was written over"); return nil }
	visit(h, "2")
	h.m.saver.save()
	h.m.saver.read, h.m.saver.write = reads, saveAppState
	h.m.Left()
	if st := loadAppState(h.m.appStatePath); !slices.Equal(st.Recent, h.m.recent) {
		t.Errorf("once it could be read, saved %+v", st)
	}
}

// A theme picked while a save is being written has its own save after it, and
// neither what that one was writing nor another window's theme is lost.
func TestAThemePickedDuringASave(t *testing.T) {
	h, _ := savingWindow(t, time.Hour)
	writing, carryOn := make(chan struct{}), make(chan struct{})
	first := true
	h.m.saver.write = func(path string, st appState) error {
		if first {
			first = false
			close(writing)
			<-carryOn
		}
		return saveAppState(path, st)
	}
	visit(h, "2")
	h.m.col1Fold(repoRow("/src/a"))
	saved := make(chan struct{})
	go func() { h.m.saver.save(); close(saved) }()
	<-writing
	h.m.takeTheme(settings.NamedTheme("nord")) // which waits for no file
	close(carryOn)
	<-saved
	other := loadAppState(h.m.appStatePath)
	other.LastLight = "solarized-light"
	if err := saveAppState(h.m.appStatePath, other); err != nil {
		t.Fatal(err)
	}
	h.m.Left()
	st := loadAppState(h.m.appStatePath)
	if st.LastDark != "nord" || st.LastLight != "solarized-light" {
		t.Errorf("the last themes saved are %q and %q", st.LastDark, st.LastLight)
	}
	if !slices.Equal(st.Col1Folded, []string{repoRow("/src/a")}) || len(st.Recent) == 0 || st.Recent[0] != h.m.focused {
		t.Errorf("the fold or the visit is lost: %+v", st)
	}
}

// The last themes are written again with the rest when the file has gone.
func TestTheLastThemesOutliveTheFile(t *testing.T) {
	h, _ := savingWindow(t, time.Hour)
	h.m.takeTheme(settings.NamedTheme("solarized-light"))
	h.m.takeTheme(settings.NamedTheme("nord"))
	h.m.saver.save()
	if err := os.Remove(h.m.appStatePath); err != nil {
		t.Fatal(err)
	}
	h.m.col1Fold(repoRow("/src/a"))
	h.m.Left()
	if st := loadAppState(h.m.appStatePath); st.LastDark != "nord" || st.LastLight != "solarized-light" {
		t.Errorf("saved %+v", st)
	}
}

// A window with a new theme at its start, and nothing else yet, loses nothing
// when its file turns out to be gone by the first save.
func TestTheThemeAtTheStartWaitsForTheFirstSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	was := appState{Col1Folded: []string{repoRow("/src/a")}, Recent: []string{"b"}, LastLight: "light"}
	if err := saveAppState(path, was); err != nil {
		t.Fatal(err)
	}
	m := New(newFake(), Options{Settings: testSettings(t), AppState: path})
	if st := loadAppState(path); st.LastDark != "" {
		t.Fatal("it was saved before the window had started")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	m.Left()
	if st := loadAppState(path); st.LastDark == "" || st.LastLight != "light" || !slices.Equal(st.Col1Folded, was.Col1Folded) || !slices.Equal(st.Recent, was.Recent) {
		t.Errorf("saved %+v", st)
	}
}

const leavingEnv = "INOUT_TEST_LEAVING"

// What was waiting is saved as the window ends: its program quitting, as each
// key that leaves it has it do, being told to stop, and the terminal's window
// closing. Each is a process of its own, run
// as main.go runs the window.
func TestLeavingSavesWhatIsWaiting(t *testing.T) {
	if path := os.Getenv(leavingEnv); path != "" {
		leavingWindow(t, path)
		return
	}
	for name, end := range map[string]func(*exec.Cmd, io.Writer) error{
		"leaving it":         func(_ *exec.Cmd, in io.Writer) error { _, err := io.WriteString(in, "leave\n"); return err },
		"told to stop":       func(c *exec.Cmd, _ io.Writer) error { return c.Process.Signal(syscall.SIGTERM) },
		"its terminal shuts": func(c *exec.Cmd, _ io.Writer) error { return c.Process.Signal(syscall.SIGHUP) },
	} {
		t.Run(name, func(t *testing.T) {
			if name == "its terminal shuts" && signal.Ignored(syscall.SIGHUP) {
				t.Skip("these tests were started with hangups ignored, and so would it be")
			}
			path := filepath.Join(t.TempDir(), "app.json")
			c := exec.Command(os.Args[0], "-test.run=^TestLeavingSavesWhatIsWaiting$")
			c.Env = append(os.Environ(), leavingEnv+"="+path)
			in, err := c.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			out, err := c.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			late := time.AfterFunc(30*time.Second, func() { _ = c.Process.Kill() })
			defer late.Stop()
			lines := bufio.NewScanner(out)
			for lines.Scan() && !strings.Contains(lines.Text(), "waiting") {
			}
			if _, err := os.Stat(path); err == nil {
				t.Error("it was saved before the window ended, so this shows nothing")
			}
			if err := end(c, in); err != nil {
				t.Fatal(err)
			}
			ended := make(chan struct{})
			go func() {
				_, _ = io.Copy(io.Discard, out)
				close(ended)
			}()
			for open := true; open; {
				select {
				case <-ended:
					open = false
				case <-time.After(200 * time.Millisecond):
					if name == "told to stop" {
						_ = end(c, in) // the first may have come before it was listening
					}
				}
			}
			_ = c.Wait()
			if !late.Stop() {
				t.Fatal("it never ended")
			}
			if st := loadAppState(path); !slices.Equal(st.Col1Folded, []string{repoRow("/src/a")}) {
				t.Fatalf("saved %+v (%v)", st, c.ProcessState)
			}
		})
	}
}

// leavingWindow is the child: a window with a fold waiting to be saved.
func leavingWindow(t *testing.T, path string) {
	m := New(newFake(), Options{Settings: testSettings(t), AppState: path})
	paced := NewPaced(m)
	m.saver.after = time.Hour
	m.col1Fold(repoRow("/src/a"))
	// Bubble Tea may not be listening yet when the signal comes, which would
	// then end the process.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGTERM)
	p := tea.NewProgram(paced, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithFilter(Filter))
	go func() {
		p.Send(nil) // taken once it runs
		_, _ = os.Stdout.WriteString("waiting\n")
		if line, _ := bufio.NewReader(os.Stdin).ReadString('\n'); line != "" {
			p.Quit()
		}
	}()
	_, _ = p.Run()
	m.Left()
}

func TestTheRealProgramSavesLater(t *testing.T) {
	h, _ := savingWindow(t, 0)
	NewPaced(h.m)
	if h.m.saver.after != saveAfter {
		t.Fatalf("it saves after %v, want %v", h.m.saver.after, saveAfter)
	}
}
