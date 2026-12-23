package notesview

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

// callWait is the longest the editor waits for the server to say where the
// project's folder is.
const callWait = 5 * time.Second

// askAgainAfter is how long after the server didn't know the tab it's asked
// again.
const askAgainAfter = 20 * time.Millisecond

// notYetATab is the text of the server's answer about a tab it doesn't have.
// It starts a tab's program before it lists the tab, so the editor can ask
// first.
const notYetATab = "no tab has the id"

// DirEnv is the variable the server gives the editor the folder of its notes
// in: the project's, or the harness's for the top level's.
const DirEnv = "INOUT_NOTES_DIR"

// notInProject is the text of the server's answer when the tab's owner
// isn't in a project (the top level); client.Call gives the text of an
// error the server answers with, not a value to compare.
const notInProject = "isn't in a project"

// Run is `inout builtin notes notebook`, the program of a notes tab. The
// server gives it the project's folder (DirEnv).
func Run(args []string, getenv func(string) string) error {
	tab := getenv("INOUT_TAB_ID")
	if tab == "" {
		return errors.New("the notes editor runs in a notes tab, which InOut opens")
	}
	// The files are looked for once the editor is up, so it has the terminal,
	// and all that's typed in it, from the start.
	files := &foundFiles{find: func() (diskFiles, error) { return find(tab, getenv(DirEnv), socketPath) }}
	now := settings.Live(paths.Settings())
	wheelstep.Use(func() int { return now().WheelLines })
	m := New(files, "project", "mine")
	m.typeLine = func(text string) error {
		ctx, cancel := context.WithTimeout(context.Background(), callWait)
		defer cancel()
		return client.Call(ctx, "notes-line", tab, map[string]any{"text": text}, nil)
	}
	p := tabprog.New(tabprog.WithHints(m, tabprog.SendHints(tab)))
	// The tab closing hangs the program up. Bubble Tea doesn't listen for
	// that, so the editor is told; the save happens once it has ended.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGHUP)
	defer signal.Stop(sig)
	go func() {
		if _, ok := <-sig; ok {
			p.Send(hangUpMsg{})
		}
	}()
	return runProgram(p, m)
}

// find is the files of the tab's notes: those of dir, the folder the server
// gave the editor, or of the one it says when asked, for an editor started
// without one by an older server.
func find(tab, dir string, call func(op, caller string) (string, error)) (diskFiles, error) {
	var project, mine string
	var err error
	switch dir {
	case "":
		project, mine, err = locate(tab, call)
	case paths.Harness():
		project, mine = topFiles()
	default:
		project, mine = projectFiles(dir)
	}
	return diskFiles{"project": project, "mine": mine}, err
}

// runProgram runs p and then saves whatever editor m still holds
// unsaved, whether p ended by a key, a signal Bubble Tea handles itself
// (SIGTERM, which gives it no chance to save from inside) or an error.
func runProgram(p *tea.Program, m *Model) error {
	_, err := p.Run()
	if ferr := m.FlushNow(); ferr != nil && err == nil {
		err = ferr
	}
	return err
}

// locate gives the files of the project's notes and A's own for the tab:
// notes.md in the project's folder (call asks the server for it), and
// notes/<the folder's name>.md in InOut's folder for A's own. At the top
// level (no project) these are the harness's notes.md and notes/top.md, so
// for a project whose folder is called top A's own are in notes/top_.md.
func locate(tab string, call func(op, caller string) (string, error)) (project, mine string, err error) {
	dir, err := call("project-path", tab)
	for until := time.Now().Add(callWait); err != nil && strings.Contains(err.Error(), notYetATab) && time.Now().Before(until); {
		time.Sleep(askAgainAfter)
		dir, err = call("project-path", tab)
	}
	switch {
	case err == nil:
		project, mine = projectFiles(dir)
		return project, mine, nil
	case strings.Contains(err.Error(), notInProject):
		project, mine = topFiles()
		return project, mine, nil
	}
	return "", "", err
}

// projectFiles is the notes of the project whose folder is dir, and Ash's own.
func projectFiles(dir string) (project, mine string) {
	own := filepath.Base(dir)
	if own == "top" {
		own = "top_" // no folder of a project's has a _ in its name
	}
	return filepath.Join(dir, "notes.md"), filepath.Join(paths.StateDir(), "notes", own+".md")
}

// topFiles is the top level's.
func topFiles() (project, mine string) {
	return filepath.Join(paths.Harness(), "notes.md"), filepath.Join(paths.StateDir(), "notes", "top.md")
}

// socketPath asks the server for project-path as the tab caller.
func socketPath(op, caller string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	var dir string
	err := client.Call(ctx, op, caller, nil, &dir)
	return dir, err
}

// foundFiles is Files at the paths find gives, asked for when a file is
// first read, and again at the next read if that fails.
type foundFiles struct {
	find func() (diskFiles, error)

	mu     sync.Mutex
	files  diskFiles     // nil until they're found
	err    error         // why the last ask failed
	asking chan struct{} // closed once the ask under way is answered, nil with none
	until  time.Time     // when to stop waiting for one, zero while the editor runs
}

// endWait is how long the editor waits for its files as it ends, in all. With
// hangUpMost before it, that leaves a second to save in before the tab's
// program is killed.
const endWait = 500 * time.Millisecond

var errStillAsking = errors.New("InOut hasn't said where the notes are")

// endSoon is the editor ending: from endWait on, files that haven't been
// found aren't waited for.
func (f *foundFiles) endSoon() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.until = time.Now().Add(endWait)
}

func (f *foundFiles) found() (diskFiles, error) {
	f.mu.Lock()
	if f.files != nil {
		defer f.mu.Unlock()
		return f.files, nil
	}
	if f.asking == nil {
		asking := make(chan struct{})
		f.asking = asking
		go func() {
			files, err := f.find()
			f.mu.Lock()
			defer f.mu.Unlock()
			if err == nil {
				f.files = files
			}
			f.err, f.asking = err, nil
			close(asking)
		}()
	}
	asking, until := f.asking, f.until
	f.mu.Unlock()
	if until.IsZero() {
		<-asking
	} else {
		select {
		case <-asking:
		case <-time.After(time.Until(until)):
			return nil, errStillAsking
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.files == nil {
		return nil, f.err
	}
	return f.files, nil
}

func (f *foundFiles) Read(name string) (string, time.Time, error) {
	files, err := f.found()
	if err != nil {
		return "", time.Time{}, err
	}
	return files.Read(name)
}

func (f *foundFiles) Write(name, text string) (time.Time, error) {
	files, err := f.found()
	if err != nil {
		return time.Time{}, err
	}
	return files.Write(name, text)
}

func (f *foundFiles) Keep(name, kind, text string) (string, error) {
	files, err := f.found()
	if err != nil {
		return "", err
	}
	return files.Keep(name, kind, text)
}

func (f *foundFiles) Leave(name, text string, read time.Time) (string, error) {
	files, err := f.found()
	if err != nil {
		// Whose notes these are isn't known, so no open takes this up, but
		// it isn't lost.
		return newFile(text, func(i string) string {
			return filepath.Join(unsavedDir(), "typed-"+time.Now().Format("2006-01-02-150405")+i+".md")
		})
	}
	return files.Leave(name, text, read)
}

func (f *foundFiles) Left(name string) []Unsaved {
	files, err := f.found()
	if err != nil {
		return nil
	}
	return files.Left(name)
}

func (f *foundFiles) Drop(path string) error { return diskFiles{}.Drop(path) }

// diskFiles is Files as files at a path for each name.
type diskFiles map[string]string

func (d diskFiles) Read(name string) (string, time.Time, error) {
	b, err := os.ReadFile(d[name])
	if errors.Is(err, os.ErrNotExist) {
		return "", time.Time{}, nil
	}
	if err != nil {
		return "", time.Time{}, err
	}
	st, err := os.Stat(d[name])
	if err != nil {
		return "", time.Time{}, err
	}
	return string(b), st.ModTime(), nil
}

// syncFile flushes a new notes file to disk; a test watches it.
var syncFile = (*os.File).Sync

// Write goes through a temporary file in the same folder and a rename, so
// whoever reads the notes never sees half of them. Notes kept as a link stay a
// link, and the file keeps its mode.
func (d diskFiles) Write(name, text string) (time.Time, error) {
	path := d[name]
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return time.Time{}, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".notes-*.tmp")
	if err != nil {
		return time.Time{}, err
	}
	defer os.Remove(tmp.Name()) // gone already once renamed
	if _, err := tmp.WriteString(text); err != nil {
		tmp.Close()
		return time.Time{}, err
	}
	if err := errors.Join(syncFile(tmp), tmp.Close()); err != nil {
		return time.Time{}, err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return time.Time{}, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return time.Time{}, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return time.Time{}, err
	}
	return st.ModTime(), nil
}
