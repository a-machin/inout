package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/projectfolder"
)

func projectRun(t *testing.T) (projectCmd, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("INOUT_STATE_DIR", filepath.Join(home, "state", "inout"))
	t.Setenv("INOUT_CONFIG_DIR", filepath.Join(home, "config"))
	state := filepath.Join(home, "state", "inout")
	if err := os.MkdirAll(filepath.Join(state, "projects", "recipe-app"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "work.json"), []byte(`[{"id":"recipe-app","name":"Recipe app"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	none := func(string) string { return "" }
	c := projectCmd{out: &out, err: &errs, home: home, source: projectfolder.Source{State: state, Now: time.Now(), Branch: none, Remote: none}}
	return c, &out, &errs
}

func TestProjectExportWritesAFolderAndNeverOverOne(t *testing.T) {
	c, out, errs := projectRun(t)
	if code := c.run([]string{"export", "Recipe app"}); code != 0 {
		t.Fatal(code, errs)
	}
	to := filepath.Join(c.home, "recipe-app-project")
	if _, err := os.Stat(filepath.Join(to, "data", "project.json")); err != nil || !strings.Contains(out.String(), "~/recipe-app-project") || !strings.Contains(out.String(), "can miss one") {
		t.Errorf("%v, said:\n%s", err, out)
	}
	if code := c.run([]string{"export", "Recipe app"}); code != 1 || !strings.Contains(errs.String(), "has something in it already") {
		t.Errorf("again: %d, %s", code, errs)
	}
	errs.Reset()
	out.Reset()
	if code := c.run([]string{"export", "Recipe app", "~/odd\x1b[2J"}); code != 0 || strings.Contains(out.String(), "\x1b") {
		t.Errorf("a folder with escape codes: %d, %q", code, out)
	}
	if code := c.run([]string{"export", "Nobody's"}); code != 1 || !strings.Contains(errs.String(), "no project called") {
		t.Errorf("one that isn't there: %d, %s", code, errs)
	}
}

// The folders InOut keeps things in are its own, whichever they are.
func TestProjectExportStaysOutOfInOutsFolders(t *testing.T) {
	c, _, errs := projectRun(t)
	elsewhere := t.TempDir()
	c.source.Decisions = filepath.Join(c.home, "decisions")
	for _, dir := range []string{filepath.Join(c.home, "config"), c.source.Decisions} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(elsewhere, filepath.Join(c.home, "config", "roles")); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{filepath.Join(c.home, "config", "x"), filepath.Join(c.source.State, "x"), filepath.Join(c.source.Decisions, "x"), filepath.Join(elsewhere, "x")} {
		errs.Reset()
		if code := c.run([]string{"export", "Recipe app", to}); code != 1 || !strings.Contains(errs.String(), "Nothing was written") {
			t.Errorf("%s: %d, %s", to, code, errs)
		}
		if _, err := os.Lstat(to); err == nil {
			t.Errorf("it wrote %s", to)
		}
	}
}

func TestProjectSaysHowItsRun(t *testing.T) {
	for _, args := range [][]string{nil, {"export"}, {"export", "a", "b", "c"}, {"export", "a", "--name", "b"}, {"import", "a"}} {
		c, _, errs := projectRun(t)
		if code := c.run(args); code != 2 || !strings.Contains(errs.String(), "usage: inout project") {
			t.Errorf("%v: %d, %s", args, code, errs)
		}
	}
}
