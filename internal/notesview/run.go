package notesview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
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
	_, err = tea.NewProgram(New(files, "project", "mine")).Run()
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

func (d diskFiles) Write(name, text string) error {
	if err := os.MkdirAll(filepath.Dir(d[name]), 0o755); err != nil {
		return err
	}
	return os.WriteFile(d[name], []byte(text), 0o644)
}
