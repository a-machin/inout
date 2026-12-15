package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// gitIn runs git in dir, with an identity so commits work.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// gitRepo makes a repo with one commit, on branch name.
func gitRepo(t *testing.T, name string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "first")
	gitIn(t, dir, "checkout", "-q", "-b", name)
	return dir
}

func TestBranchOfCheckout(t *testing.T) {
	dir := gitRepo(t, "dr-textbox")
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := branchOf(sub); got != "dr-textbox" {
		t.Fatalf("branchOf(subfolder) = %q", got)
	}
}

func TestBranchOfWorktree(t *testing.T) {
	dir := gitRepo(t, "main2")
	wt := filepath.Join(filepath.Dir(dir), filepath.Base(dir)+"-wt")
	gitIn(t, dir, "worktree", "add", "-q", wt, "-b", "feat")
	if got := branchOf(wt); got != "feat" {
		t.Fatalf("branchOf(worktree) = %q", got)
	}
}

func TestBranchOfDetached(t *testing.T) {
	dir := gitRepo(t, "x")
	gitIn(t, dir, "checkout", "-q", "--detach")
	if got := branchOf(dir); len(got) != 7 {
		t.Fatalf("branchOf(detached) = %q, want 7 characters", got)
	}
}

func TestBranchOfNotGitAndMissing(t *testing.T) {
	if got := branchOf(t.TempDir()); got != "" {
		t.Errorf("a plain folder gave %q", got)
	}
	gone := filepath.Join(t.TempDir(), "gone")
	if got := branchOf(gone); got != "" {
		t.Errorf("a missing folder gave %q", got)
	}
	dir := gitRepo(t, "x")
	wt := filepath.Join(filepath.Dir(dir), filepath.Base(dir)+"-wt")
	gitIn(t, dir, "worktree", "add", "-q", wt, "-b", "feat")
	if err := os.RemoveAll(filepath.Join(dir, ".git", "worktrees")); err != nil {
		t.Fatal(err)
	}
	if got := branchOf(wt); got != "" {
		t.Errorf("a worktree with its gitdir gone gave %q", got)
	}
}
