package gitstate

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// git runs git in dir as Sam. One that's meant to stop on a conflict may fail.
func git(t *testing.T, dir string, mayFail bool, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Sam", "GIT_AUTHOR_EMAIL=sam@example.com",
		"GIT_COMMITTER_NAME=Sam", "GIT_COMMITTER_EMAIL=sam@example.com", "GIT_EDITOR=true",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil && !mayFail {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// repo is a checkout with soup.txt committed on main, and changed another way
// on main and on the branch salt, so that the two conflict.
func repo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, false, "init", "-q", "-b", "main")
	write(t, dir, "soup.txt", "water\n")
	git(t, dir, false, "add", ".")
	git(t, dir, false, "commit", "-qm", "Soup")
	git(t, dir, false, "checkout", "-qb", "salt")
	write(t, dir, "soup.txt", "salt\n")
	git(t, dir, false, "commit", "-qam", "Salt")
	git(t, dir, false, "checkout", "-q", "main")
	write(t, dir, "soup.txt", "pepper\n")
	git(t, dir, false, "commit", "-qam", "Pepper")
	return dir
}

func of(t *testing.T, dir, home string) State {
	t.Helper()
	s, err := Of(t.Context(), dir, home)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCommitted(t *testing.T) {
	dir := repo(t)
	write(t, dir, ".gitignore", "built\n")
	git(t, dir, false, "add", ".")
	git(t, dir, false, "commit", "-qm", "Ignore what's built")
	write(t, dir, "built/soup", "x")
	if s := of(t, dir, ""); s != (State{Repo: true}) || !s.Clean() {
		t.Errorf("with everything committed: %+v", s)
	}
}

func TestNotCommitted(t *testing.T) {
	dir := repo(t)
	write(t, dir, "soup.txt", "cream\n")   // changed
	write(t, dir, "bread/rye.txt", "rye")  // new, in a folder of its own
	write(t, dir, "bread/oat.txt", "oats") // each file counts
	want := State{Repo: true, Files: 3}
	if s := of(t, dir, ""); s != want || s.Clean() {
		t.Errorf("%+v, want %+v", s, want)
	}
	if s := of(t, filepath.Join(dir, "bread"), ""); s != want {
		t.Errorf("from a folder inside it: %+v, want %+v", s, want)
	}
	if s := of(t, dir, dir); s.Files != 1 {
		t.Errorf("in the home folder it counts %d, want the changed one alone", s.Files)
	}
}

// A file that was renamed is one file, though git gives both names.
// InOut keeps its notes in the checkout, and not everyone's git ignores them.
func TestInOutsNotesDontCount(t *testing.T) {
	dir := repo(t)
	git(t, dir, false, "config", "core.excludesFile", "/dev/null") // this computer's may hide .nvim
	notes := filepath.Join(dir, ".nvim", "fterm", "notes")
	if err := os.MkdirAll(notes, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, notes, "20261224-ab12.md", "salt the soup")
	if s := of(t, dir, ""); !s.Clean() {
		t.Errorf("a note counts: %+v", s)
	}
	write(t, filepath.Join(dir, ".nvim"), "init.lua", "-- theirs")
	write(t, dir, "bread.txt", "flour")
	if s := of(t, dir, ""); s.Files != 2 {
		t.Errorf("their own two files give %+v", s)
	}
}

func TestARenameIsOneFile(t *testing.T) {
	dir := repo(t)
	git(t, dir, false, "mv", "soup.txt", "stew.txt")
	if s := of(t, dir, ""); s.Files != 1 {
		t.Errorf("%+v, want 1 file", s)
	}
}

func TestInTheMiddleOfSomething(t *testing.T) {
	for want, args := range map[string][]string{
		"merge":       {"merge", "salt"},
		"rebase":      {"rebase", "salt"},
		"cherry-pick": {"cherry-pick", "salt"},
	} {
		dir := repo(t)
		git(t, dir, true, args...)
		if s := of(t, dir, ""); s.Mid != want || s.Files != 1 || s.Clean() {
			t.Errorf("%s: %+v", want, s)
		}
	}
	// With the conflict settled the same way as main has it, no file has
	// changed, but the merge still isn't committed.
	dir := repo(t)
	git(t, dir, true, "merge", "salt")
	git(t, dir, false, "checkout", "--ours", "soup.txt")
	git(t, dir, false, "add", "soup.txt")
	if s := of(t, dir, ""); s.Mid != "merge" || s.Files != 0 || s.Clean() {
		t.Errorf("a merge with nothing left to change: %+v", s)
	}
}

// A worktree has its own answer, and its own merge.
func TestWorktree(t *testing.T) {
	dir := repo(t)
	tree := filepath.Join(t.TempDir(), "salty")
	git(t, dir, false, "worktree", "add", "-q", tree, "salt")
	write(t, dir, "soup.txt", "cream\n")
	if s := of(t, tree, ""); !s.Clean() {
		t.Errorf("the other checkout's change counts in it: %+v", s)
	}
	git(t, tree, true, "merge", "main")
	if s := of(t, tree, ""); s.Mid != "merge" {
		t.Errorf("part way through a merge: %+v", s)
	}
	if s := of(t, dir, ""); s.Mid != "" {
		t.Errorf("the other checkout says it too: %+v", s)
	}
}

func TestNotInGit(t *testing.T) {
	if s := of(t, t.TempDir(), ""); s.Repo || s.Clean() {
		t.Errorf("%+v", s)
	}
	if _, err := Of(t.Context(), filepath.Join(t.TempDir(), "gone"), ""); err == nil {
		t.Error("a folder that has gone gives no error")
	}
	dir := t.TempDir()
	write(t, dir, ".git", "nonsense")
	if s, err := Of(t.Context(), dir, ""); err == nil {
		t.Errorf("a repo git can't read gives %+v", s)
	}
}
