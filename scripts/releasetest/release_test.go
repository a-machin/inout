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
	cmd.Env = append(append(os.Environ(), "HOME="+filepath.Dir(r.dir),
		"PATH="+filepath.Join(filepath.Dir(r.dir), "bin")+":"+os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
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
	// Stand-ins: one builds a file, and the other keeps what gh was told.
	r.write("scripts/release-files", "#!/bin/sh\nmkdir -p bin/release && echo built >bin/release/inout-$1.gz\n")
	r.write(".gitignore", "bin/\n")
	if err := os.Mkdir(filepath.Join(at, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	// It has an old account that's signed out beside the one in use, and says so
	// unless it's asked about that one alone.
	gh := "#!/bin/sh\necho \"$*\" >>\"$HOME/gh.log\"\ncase \"$*\" in *--active) exit ;; auth*) exit 1 ;; esac\n[ ! -e \"$HOME/gh.fails\" ]\n"
	if err := os.WriteFile(filepath.Join(at, "bin", "gh"), []byte(gh), 0o755); err != nil {
		t.Fatal(err)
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

func (r repo) commitHere(name, text string) {
	r.t.Helper()
	r.write(name, text)
	r.git("add", name)
	r.git("commit", "-qm", "Add "+name)
}

// commit puts a file on main and on origin, as when a batch is merged.
func (r repo) commit(name, text string) {
	r.t.Helper()
	r.commitHere(name, text)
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

// told is what gh was told, a line each.
func (r repo) told() string {
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(r.dir), "gh.log"))
	return string(b)
}

// A dry run tells gh nothing. A release goes up as a draft, and is shown to
// people once its files are all there.
func TestReleasePutsItsFilesUp(t *testing.T) {
	r := newRepo(t)
	if out, err := r.run(nil, "scripts/release", "--dry-run"); err != nil || r.told() != "" {
		t.Fatalf("a dry run: %v, told gh %q\n%s", err, r.told(), out)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "bin/release/inout-v0.1.0.gz")); err != nil {
		t.Errorf("a dry run built nothing: %v", err)
	}
	if out, err := r.run(nil, "scripts/release"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	told := strings.Split(strings.TrimSpace(r.told()), "\n")
	if len(told) != 3 || !strings.HasPrefix(told[1], "release create v0.1.0 bin/release/inout-v0.1.0.gz ") ||
		!strings.Contains(told[1], "--draft") || !strings.HasPrefix(told[2], "release edit v0.1.0 ") || !strings.Contains(told[2], "--draft=false") {
		t.Errorf("gh was told %q", told)
	}
}

// When the files don't go up the tag is out already, so it says how to finish,
// and that works.
func TestReleaseFilesCanGoUpLater(t *testing.T) {
	r := newRepo(t)
	fails := filepath.Join(filepath.Dir(r.dir), "gh.fails")
	os.WriteFile(fails, nil, 0o644)
	out, err := r.run(nil, "scripts/release")
	if err == nil || !strings.Contains(out, "scripts/release --files v0.1.0") || strings.Contains(out, "Released v0.1.0") {
		t.Fatalf("%v\n%s", err, out)
	}
	os.Remove(fails)
	if out, err := r.run(nil, "scripts/release", "--files", "v0.1.0"); err != nil || !strings.Contains(out, "Released v0.1.0") {
		t.Errorf("%v\n%s", err, out)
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
		"one in a message, in a list": {func(r repo) {
			r.git("commit", "-q", "--allow-empty", "-m", "More", "-m", "- the token is gh"+"p_abc")
			r.git("push", "-q", "origin", "main")
		}, "p_abc"},
		"one a merge added": {func(r repo) {
			r.git("switch", "-qc", "till")
			r.commitHere("b.txt", "one")
			r.git("switch", "-q", "main")
			r.commitHere("c.txt", "two")
			r.git("merge", "-q", "--no-ff", "--no-commit", "till")
			r.write("b.txt", "one\ngh"+"p_abc")
			r.git("add", "b.txt")
			r.git("commit", "-qm", "Merge")
			r.git("push", "-q", "origin", "main")
		}, "p_abc"},
		"one past a stray byte":     {func(r repo) { r.commit("a.txt", strings.Repeat("till\n", 2000)+"\x00\ncaf\xe9 gh"+"p_abc") }, "p_abc"},
		"one beside something fine": {func(r repo) { r.commit("a.txt", "sam@example.com EXAMPLE_KEY=gh"+"p_abc") }, "p_abc"},
		"one in a name, only renamed": {func(r repo) {
			r.commit("a.txt", "till")
			r.git("push", "-q", "github", "main")
			r.git("mv", "a.txt", "gh"+"p_abc.txt")
			r.git("commit", "-qm", "More")
			r.git("push", "-q", "origin", "main")
		}, "p_abc"},
		"one in the name of an empty file": {func(r repo) {
			r.write("gh"+"p_abc.txt", "")
			r.git("add", "-A")
			r.git("commit", "-qm", "More")
			r.git("push", "-q", "origin", "main")
		}, "p_abc"},
		"one in a name, only its mode": {func(r repo) {
			r.commit("gh"+"p_abc.txt", "till")
			r.git("push", "-q", "github", "main")
			r.git("update-index", "--chmod=-x", "gh"+"p_abc.txt")
			r.git("commit", "-qm", "More")
			r.git("reset", "-q", "--hard")
			r.git("push", "-q", "origin", "main")
		}, "p_abc"},
		"a host that starts like github": {func(r repo) { r.commit("a.txt", "git"+"@github.com.till.co:sam/till") }, "till.co"},
		"an author github doesn't have": {func(r repo) {
			r.git("commit", "-q", "--allow-empty", "--author", "Kim <kim@till.example>", "-m", "More")
			r.git("push", "-q", "origin", "main")
		}, "kim@till.example"},
		"a tag that never got to github": {func(r repo) {
			r.git("tag", "-a", "v0.1.0", "-m", "x")
			r.commit("a.txt", "more")
		}, "github doesn't have it"},
		"github with commits of its own": {func(r repo) {
			r.git("commit", "-q", "--allow-empty", "-m", "Theirs")
			r.git("push", "-q", "github", "main")
			r.git("reset", "-q", "--hard", "HEAD~1")
		}, "github's main has commits"},
		"a commit released already": {func(r repo) { r.git("tag", "-a", "v0.1.0", "-m", "x") }, "already tagged v0.1.0"},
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
	read := "READ=" + r.git("rev-parse", "--short", "HEAD")
	r.commit("b.txt", "more")
	for _, no := range []string{read, "READ=1"} {
		if out, err := r.run([]string{no}, "scripts/release"); err == nil || r.git("tag") != "" {
			t.Errorf("%s, and main is past it: %s", no, out)
		}
	}
	read = "READ=" + r.git("rev-parse", "--short", "HEAD")
	if out, err := r.run([]string{read}, "scripts/release"); err != nil || !strings.Contains(out, "Released v0.1.0") {
		t.Errorf("%v\n%s", err, out)
	}
}

// A commit that lands on main while the tests run hasn't been checked, so it
// isn't tagged or pushed.
func TestReleaseStopsIfMainMoves(t *testing.T) {
	r := newRepo(t)
	r.commit("scripts/test", "#!/bin/sh\ngit commit -q --allow-empty -m Late\n")
	out, err := r.run([]string{"SKIP_TESTS=", "SKIP_LINUX=1"}, "scripts/release")
	if err == nil || !strings.Contains(out, "main moved while this ran") || r.git("tag") != "" {
		t.Errorf("%v\n%s", err, out)
	}
}

// Someone else's push to origin while the tests run stops it before there's a
// tag, which origin would have taken without main.
func TestReleaseStopsIfOriginMoves(t *testing.T) {
	r := newRepo(t)
	r.commit("scripts/test", `#!/bin/sh
git push -q origin "$(git commit-tree -p HEAD -m Theirs 'HEAD^{tree}'):refs/heads/main"
`)
	out, err := r.run([]string{"SKIP_TESTS=", "SKIP_LINUX=1"}, "scripts/release")
	if err == nil || !strings.Contains(out, "origin's main moved") || r.git("tag") != "" || r.git("ls-remote", "--tags", "origin") != "" {
		t.Errorf("%v\n%s", err, out)
	}
}

// A github with nothing in it has every commit looked at.
func TestReleaseReadsAllForAnEmptyGithub(t *testing.T) {
	r := newRepo(t)
	r.commit("a.txt", "token = gh"+"p_abc")
	r.git("push", "-q", "github", "main")
	github := filepath.Join(filepath.Dir(r.dir), "github")
	if err := os.RemoveAll(github); err != nil {
		t.Fatal(err)
	}
	r.git("init", "-q", "--bare", github)
	if out, err := r.run(nil, "scripts/release"); err == nil || !strings.Contains(out, "p_abc") {
		t.Errorf("%v\n%s", err, out)
	}
}
