// Package releasetest tests scripts/release and scripts/check-push, in a repo
// of its own with two folders for remotes.
package releasetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type repo struct {
	t   *testing.T
	dir string
}

func (r repo) run(env []string, name string, args ...string) (string, error) {
	r.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = r.dir
	cmd.Env = append(append(os.Environ(), "HOME="+filepath.Dir(r.dir), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"BUMP=", "READ=", "SKIP_LINUX=", "SKIP_TESTS=1",
		"GIT_AUTHOR_NAME=Sam", "GIT_AUTHOR_EMAIL=sam@till.example", "GIT_COMMITTER_NAME=Sam", "GIT_COMMITTER_EMAIL=sam@till.example"), env...)
	cmd.Stdin = strings.NewReader("y\n")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r repo) git(args ...string) string {
	r.t.Helper()
	out, err := r.run(nil, "git", args...)
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(out)
}

func (r repo) write(name, text string) {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

// newRepo is on main, with the scripts in it, pushed to origin and github.
func newRepo(t *testing.T) repo {
	t.Helper()
	at := t.TempDir()
	r := repo{t, filepath.Join(at, "work")}
	if err := os.Mkdir(r.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"release", "check-push"} {
		text, err := os.ReadFile(filepath.Join("..", s))
		if err != nil {
			t.Fatal(err)
		}
		r.write("scripts/"+s, string(text))
	}
	r.git("init", "-q", "-b", "main")
	r.git("add", "-A")
	r.git("commit", "-qm", "Start")
	for _, name := range []string{"origin", "github"} {
		r.git("init", "-q", "--bare", filepath.Join(at, name))
		r.git("remote", "add", name, filepath.Join(at, name))
		r.git("push", "-q", name, "main")
	}
	return r
}

// commit puts a file on main and on origin, as when a batch is merged.
func (r repo) commit(name, text string) {
	r.t.Helper()
	r.write(name, text)
	r.git("add", name)
	r.git("commit", "-qm", "Add "+name)
	r.git("push", "-q", "origin", "main")
}

func TestReleaseTagsAndPushesBoth(t *testing.T) {
	r := newRepo(t)
	r.write("page.html", "the user's own")
	r.write("notes.md", "the user's own")
	out, err := r.run(nil, "scripts/release", "--dry-run")
	if err != nil || !strings.Contains(out, "Release v0.1.0") || !strings.Contains(out, "page.html") {
		t.Fatalf("a dry run: %v\n%s", err, out)
	}
	if tags := r.git("tag"); tags != "" {
		t.Fatalf("a dry run made %s", tags)
	}
	if out, err = r.run(nil, "scripts/release"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	r.commit("a.txt", "more")
	if out, err = r.run([]string{"BUMP=minor"}, "scripts/release"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, remote := range []string{"origin", "github"} {
		if tags := strings.Fields(r.git("ls-remote", "--tags", "--refs", remote)); len(tags) != 4 || tags[1] != "refs/tags/v0.1.0" || tags[3] != "refs/tags/v0.2.0" {
			t.Errorf("%s has %v", remote, tags)
		}
	}
	for _, own := range []string{"page.html", "notes.md"} {
		if _, err := os.Stat(filepath.Join(r.dir, own)); err != nil {
			t.Errorf("the user's %s: %v", own, err)
		}
	}
}

func TestReleaseRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(r repo)
		says string
	}{
		"a changed file":              {func(r repo) { r.write("scripts/check-push", "exit 0") }, "uncommitted changes"},
		"a file among the source":     {func(r repo) { r.write("internal/till/till.go", "package till") }, "internal/till/till.go"},
		"main not on origin":          {func(r repo) { r.git("commit", "-q", "--allow-empty", "-m", "More") }, "not the same as origin/main"},
		"another branch":              {func(r repo) { r.git("switch", "-qc", "till") }, "Not on main"},
		"something like a credential": {func(r repo) { r.commit("a.txt", "token = gh"+"p_abc") }, "p_abc"},
		"a commit released already":   {func(r repo) { r.git("tag", "-a", "v0.1.0", "-m", "x") }, "already tagged v0.1.0"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRepo(t)
			c.do(r)
			before := r.git("tag")
			out, err := r.run(nil, "scripts/release")
			if err == nil || !strings.Contains(out, c.says) {
				t.Errorf("%v\n%s", err, out)
			}
			if after := r.git("tag"); after != before {
				t.Errorf("it made %s", after)
			}
		})
	}
}

func TestReleaseGoesOnceWhatWasFoundIsRead(t *testing.T) {
	r := newRepo(t)
	r.commit("a.txt", "token = gh"+"p_abc")
	if out, err := r.run([]string{"READ=1"}, "scripts/release"); err != nil || !strings.Contains(out, "Released v0.1.0") {
		t.Errorf("%v\n%s", err, out)
	}
}
