package testqueue

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// keeper makes the script's go one that acts as scripts/testkeep: it leaves
// code, and a note, as that would.
func (s *script) keeper(t *testing.T, code string) {
	t.Helper()
	fake := `#!/bin/sh
echo "go $*"
case "$*" in "run ./scripts/testkeep"*) ;; *) exit 7 ;; esac
while [ "$1" != -files ]; do shift; done
printf '` + code + `' >"$2/code"
echo "a note" >"$2/notes"
`
	if err := os.WriteFile(filepath.Join(s.dir, "go"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
}

// A run that failed still ends in go's exit code, with the note last.
func TestScriptEndsWithGosCodeAndTheNote(t *testing.T) {
	s := newScript(t)
	s.env = append(s.env, "TMPDIR="+s.dir)
	for code, want := range map[string]int{"0": 0, "1": 1, "2": 2, "started": 1, "": 1} {
		s.keeper(t, code)
		out, got := s.run("./internal/some", "-run", "X")
		if got != want || !strings.HasSuffix(out, "a note\n") || strings.Contains(out, "\ngo test") {
			t.Errorf("%s: exit %d, want %d:\n%s", code, got, want, out)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(s.dir, "inout-testkeep.*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestScriptRunsWithoutTheKeeper(t *testing.T) {
	s := newScript(t) // whose go does nothing
	if out, code := s.run("./internal/some"); code != 7 || !strings.Contains(out, "\ngo test") {
		t.Errorf("when it can't start: exit %d:\n%s", code, out)
	}
	s.env = append(s.env, "INOUT_TEST_KEEP=off")
	if out, code := s.run("./internal/some"); code != 7 || strings.Contains(out, "testkeep") {
		t.Errorf("turned off: exit %d:\n%s", code, out)
	}
}

// A run on another commit never falls back to one on this.
func TestScriptOnTheBase(t *testing.T) {
	s := newScript(t)
	if out, code := s.run("-base", "./internal/some", "-run", "X"); code != 1 || !strings.Contains(out, "Not run") || strings.Contains(out, "\ngo test") {
		t.Errorf("when it can't start: exit %d:\n%s", code, out)
	}
	if out, code := s.run("-base", "./internal/some"); code != 2 || !strings.Contains(out, "-run '^TestX$'") {
		t.Errorf("with no test: exit %d:\n%s", code, out)
	}
	s.keeper(t, "0")
	out, code := s.run("-base", "./internal/some", "-run", "X")
	if code != 0 || !strings.Contains(out, " -base env ") || !strings.Contains(out, "go test -timeout 90m ./internal/some -run X\n") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}
