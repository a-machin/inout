package notesview

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
)

// callWait is the longest Run waits for the server to say where the
// project's folder is.
const callWait = 5 * time.Second

// notInProject is the text of the server's answer when the tab's owner
// isn't in a project (the top level); client.Call gives the text of an
// error the server answers with, not a value to compare.
const notInProject = "isn't in a project"

// Run is `inout builtin notes notebook`, the program of the notes space
// the server runs for a harness's float. The server knows the project from
// the tab (INOUT_TAB_ID, the space tab, which it maps to its owner).
func Run(args []string, getenv func(string) string) error {
	tab := getenv("INOUT_TAB_ID")
	if tab == "" {
		return errors.New("the notes editor runs in a notes tab, which InOut opens")
	}
	project, mine, err := locate(tab, socketPath)
	if err != nil {
		return err
	}
	files := diskFiles{"project": project, "mine": mine}
	m := New(files, "project", "mine")
	p := tea.NewProgram(m)
	// The tab closing hangs the program up. Bubble Tea doesn't listen for
	// that, so ask it to quit; the save happens once it has.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGHUP)
	defer signal.Stop(sig)
	go func() {
		if _, ok := <-sig; ok {
			p.Quit()
		}
	}()
	return runProgram(p)
}

// runProgram runs p and then saves whatever the editor still holds
// unsaved, whether p ended by a key, a signal Bubble Tea handles itself
// (SIGTERM, which gives it no chance to save from inside) or an error.
func runProgram(p *tea.Program) error {
	final, err := p.Run()
	if m, ok := final.(*Model); ok {
		if ferr := m.FlushNow(); ferr != nil && err == nil {
			err = ferr
		}
	}
	return err
}

// locate gives the files of the project's notes and A's own for the tab:
// notes.md in the project's folder (call asks the server for it), and
// notes/<the folder's name>.md in InOut's folder for A's own. At the top
// level (no project) these are the harness's notes.md and notes/top.md.
func locate(tab string, call func(op, caller string) (string, error)) (project, mine string, err error) {
	dir, err := call("project-path", tab)
	switch {
	case err == nil:
		return filepath.Join(dir, "notes.md"),
			filepath.Join(paths.StateDir(), "notes", filepath.Base(dir)+".md"), nil
	case strings.Contains(err.Error(), notInProject):
		return filepath.Join(paths.Harness(), "notes.md"),
			filepath.Join(paths.StateDir(), "notes", "top.md"), nil
	}
	return "", "", err
}

// socketPath asks the server for project-path as the tab caller.
func socketPath(op, caller string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	var dir string
	err := client.Call(ctx, op, caller, nil, &dir)
	return dir, err
}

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

// Write goes through a temporary file in the same folder and a rename, so
// whoever reads the notes never sees half of them.
func (d diskFiles) Write(name, text string) (time.Time, error) {
	path := d[name]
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
	if err := tmp.Close(); err != nil {
		return time.Time{}, err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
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
