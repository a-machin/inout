package repo

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
)

// fixture is a made-up home folder and its instructions repo.
type fixture struct {
	t    *testing.T
	home string
	*Repo
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("INOUT_INSTRUCTIONS_HOME", home)
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	return fixture{t, home, Open()}
}

func (f fixture) path(rel string) string { return filepath.Join(f.home, filepath.FromSlash(rel)) }

func (f fixture) write(rel, text string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(f.path(rel)), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(f.path(rel), []byte(text), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) read(rel string) string {
	f.t.Helper()
	data, err := os.ReadFile(f.path(rel))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

func (f fixture) commit() Committed {
	f.t.Helper()
	c, err := f.Commit(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

// git runs git on the instructions repo the way a person would.
func (f fixture) git(args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", append([]string{"--git-dir=" + paths.Instructions(), "--work-tree=" + f.home}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func (f fixture) tracked() []string {
	f.t.Helper()
	return strings.FieldsFunc(f.git("ls-tree", "-r", "-z", "--name-only", "main"), func(r rune) bool { return r == 0 })
}

func (f fixture) subjects() []string {
	f.t.Helper()
	return strings.Split(strings.TrimSpace(f.git("log", "--format=%s", "main")), "\n")
}

func skippedPaths(list []Skipped) []string {
	var out []string
	for _, s := range list {
		out = append(out, s.Path)
	}
	return out
}

func TestHandEditsAreCommitted(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/CLAUDE.md", "one\n")
	f.write(".config/inout/roles/builder.md", "build\n")
	f.write("notes.txt", "not listed\n")
	first := f.commit()
	if first.Commit == "" || first.Message != "Initial snapshot" {
		t.Fatalf("first commit %+v", first)
	}
	if got, want := f.tracked(), []string{".claude/CLAUDE.md", ".config/inout/roles/builder.md"}; !slices.Equal(got, want) {
		t.Errorf("tracked %q, not %q", got, want)
	}
	if again := f.commit(); again.Commit != "" {
		t.Errorf("a commit with nothing changed: %+v", again)
	}

	f.write(".claude/CLAUDE.md", "two\n")
	f.write(".claude/skills/new/SKILL.md", "a skill\n")
	if err := os.Remove(f.path(".config/inout/roles/builder.md")); err != nil {
		t.Fatal(err)
	}
	c := f.commit()
	if want := "Hand edit: .claude/CLAUDE.md, .claude/skills/new/SKILL.md, .config/inout/roles/builder.md"; c.Message != want {
		t.Errorf("message %q, not %q", c.Message, want)
	}
	if got := f.git("show", "main:.claude/CLAUDE.md"); got != "two\n" {
		t.Errorf("committed %q", got)
	}
	if got := f.git("show", "main~1:.config/inout/roles/builder.md"); got != "build\n" {
		t.Errorf("the deleted role's history is %q", got)
	}
	if got := f.git("status", "--porcelain"); got != "" {
		t.Errorf("git status after a commit: %q", got)
	}
}

func TestALongCommitMessageIsCutShort(t *testing.T) {
	f := newFixture(t)
	f.commit()
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		f.write(".config/inout/roles/"+n+".md", n)
	}
	want := "Hand edit: .config/inout/roles/a.md, .config/inout/roles/b.md, .config/inout/roles/c.md, .config/inout/roles/d.md, .config/inout/roles/e.md and 2 more"
	if got := f.commit().Message; got != want {
		t.Errorf("message %q", got)
	}
}

func TestSecretsAndTranscriptsStayOutAndAreNamed(t *testing.T) {
	f := newFixture(t)
	memory := ".claude/projects/-Users-ash-token-service/memory/"
	f.write(memory+"MEMORY.md", "kept: only the folder's own name says token\n")
	f.write(memory+"old.jsonl", "{}\n")
	f.write(".claude/projects/-Users-ash-token-service/session.jsonl", "{}\n")
	f.write(".claude/skills/bot/SKILL.md", "kept\n")
	secret := []string{
		".claude/skills/bot/.env",
		".claude/skills/bot/My-Token.txt",
		".claude/skills/bot/client_secret.json",
		".claude/skills/bot/credentials",
		".claude/skills/bot/prod.ENV",
		".claude/skills/bot/secrets/a.md",
		".claude/skills/bot/telegram.env",
	}
	for _, p := range secret {
		f.write(p, "x")
	}
	f.write(".claude/hooks/hook.sh", "x")
	f.write(".claude/skills/synced/app/SKILL.md", "the app's\n")
	c := f.commit()
	if got, want := f.tracked(), []string{memory + "MEMORY.md", ".claude/skills/bot/SKILL.md"}; !slices.Equal(got, want) {
		t.Errorf("tracked %q, not %q", got, want)
	}
	got := skippedPaths(c.Skipped)
	for _, p := range append(secret, memory+"old.jsonl") {
		if !slices.Contains(got, p) && !slices.Contains(got, filepath.Dir(p)) {
			t.Errorf("%s was left out without a word: %q", p, got)
		}
	}
}

// Whatever the list says, these never go in.
func TestTheListCannotLetSecretsIn(t *testing.T) {
	f := newFixture(t)
	f.commit()
	f.list("telegram.env\n.claude/hooks/**\n.claude/projects/**\n")
	f.write("telegram.env", "x")
	f.write(".claude/hooks/hook.sh", "x")
	f.write(".claude/projects/p/s.jsonl", "{}\n")
	f.write(".claude/projects/p/notes.md", "ok\n")
	c := f.commit()
	if got := f.tracked(); !slices.Equal(got, []string{".claude/projects/p/notes.md"}) {
		t.Errorf("tracked %q", got)
	}
	if got := skippedPaths(c.Skipped); !slices.Contains(got, "telegram.env") || !slices.Contains(got, ".claude/hooks") {
		t.Errorf("skipped %q", got)
	}
}

func (f fixture) list(text string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(paths.Instructions(), "track"), []byte(text), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func TestTheListIsEditable(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/CLAUDE.md", "one\n")
	f.write("docs/a.md", "a\n")
	f.write("docs/private/b.md", "b\n")
	f.commit()
	f.list("# mine\n\ndocs/**\n!docs/private/**\n")
	f.commit()
	if got := f.tracked(); !slices.Equal(got, []string{"docs/a.md"}) {
		t.Errorf("tracked %q", got)
	}
	if f.read(".claude/CLAUDE.md") != "one\n" {
		t.Error("a file taken off the list was changed")
	}
}

func TestABadLineInTheListStopsTheCommit(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/CLAUDE.md", "one\n")
	f.commit()
	f.write(".claude/CLAUDE.md", "two\n")
	f.list(".claude/CLAUDE.md\n../x\n")
	if _, err := f.Commit(context.Background()); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("%v", err)
	}
	for _, line := range []string{"/etc/passwd", "a/../../x", "**", "**/x.md", "*/x.md", "a/**/b", "a/[", ".", "!../x"} {
		if _, err := parseList(line); err == nil {
			t.Errorf("%q is a good line", line)
		}
	}
}

func TestSymlinksBigFilesAndGitFoldersStayOut(t *testing.T) {
	f := newFixture(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "SKILL.md"), []byte("elsewhere"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.write(".claude/skills/own/SKILL.md", "own\n")
	f.write(".claude/skills/own/.DS_Store", "x")
	f.write(".claude/skills/own/node_modules/x/README.md", "x")
	f.write(".claude/skills/own/big.bin", strings.Repeat("x", maxSize+1))
	if err := os.Symlink(outside, f.path(".claude/skills/floatterm")); err != nil {
		t.Fatal(err)
	}
	// A skill that is its own git repo with no commit makes git add fail.
	f.write(".claude/skills/cloned/SKILL.md", "cloned\n")
	if out, err := exec.Command("git", "init", "-q", f.path(".claude/skills/cloned")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	c := f.commit()
	if got, want := f.tracked(), []string{".claude/skills/cloned/SKILL.md", ".claude/skills/own/SKILL.md"}; !slices.Equal(got, want) {
		t.Errorf("tracked %q, not %q", got, want)
	}
	want := []string{".claude/skills/cloned/.git", ".claude/skills/floatterm", ".claude/skills/own/big.bin"}
	if got := skippedPaths(c.Skipped); !slices.Equal(got, want) {
		t.Errorf("skipped %q, not %q", got, want)
	}
}

// A file that can't be tracked any more isn't recorded as deleted.
func TestASkippedFileKeepsItsLastVersion(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/CLAUDE.md", "one\n")
	f.write(".config/inout/roles/a.md", "a\n")
	f.write(".claude/skills/x/SKILL.md", "x\n")
	f.commit()
	f.write(".claude/CLAUDE.md", strings.Repeat("x", maxSize+1))
	moved := t.TempDir()
	if err := os.Rename(f.path(".config/inout"), filepath.Join(moved, "inout")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(moved, "inout"), f.path(".config/inout")); err != nil {
		t.Fatal(err)
	}
	c := f.commit()
	if c.Commit != "" || len(f.tracked()) != 3 {
		t.Errorf("%+v, tracked %q", c, f.tracked())
	}
	if got := skippedPaths(c.Skipped); !slices.Contains(got, ".claude/CLAUDE.md") || !slices.Contains(got, ".config/inout") {
		t.Errorf("skipped %q", got)
	}
}

func TestAnUnreadableFolderIsNotADeletion(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	f := newFixture(t)
	f.write(".claude/skills/x/SKILL.md", "x\n")
	f.write(".claude/CLAUDE.md", "one\n")
	f.commit()
	dir := f.path(".claude/skills/x")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	f.write(".claude/CLAUDE.md", "two\n")
	c := f.commit()
	if c.Message != "Hand edit: .claude/CLAUDE.md" || !slices.Equal(skippedPaths(c.Skipped), []string{".claude/skills/x"}) {
		t.Errorf("%+v", c)
	}
}

func TestAFileCanBecomeAFolderAndBack(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/skills/x", "a file\n")
	f.commit()
	os.Remove(f.path(".claude/skills/x"))
	f.write(".claude/skills/x/SKILL.md", "x\n")
	f.commit()
	if got := f.tracked(); !slices.Equal(got, []string{".claude/skills/x/SKILL.md"}) {
		t.Errorf("tracked %q", got)
	}
	os.RemoveAll(f.path(".claude/skills/x"))
	f.write(".claude/skills/x", "a file\n")
	f.commit()
	if got := f.tracked(); !slices.Equal(got, []string{".claude/skills/x"}) {
		t.Errorf("tracked %q", got)
	}
}

// hostile is git config and environment that would change a commit if it
// were followed.
func hostile(t *testing.T, home string) {
	t.Helper()
	hooks := filepath.Join(home, "githooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"pre-commit", "commit-msg", "post-checkout", "reference-transaction"} {
		if err := os.WriteFile(filepath.Join(hooks, h), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	config := "[commit]\n\tgpgsign = true\n[gpg]\n\tprogram = /nonexistent\n[core]\n\tautocrlf = true\n\thooksPath = " + hooks +
		"\n\texcludesFile = " + filepath.Join(home, "ignore") + "\n[diff]\n\tcontext = 0\n\tnoprefix = true\n\tmnemonicPrefix = true\n\texternal = /bin/false\n[apply]\n\twhitespace = fix\n[color]\n\tui = always\n[user]\n\tuseConfigOnly = true\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "ignore"), []byte("*.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", "/nonexistent")
	t.Setenv("GIT_INDEX_FILE", "/nonexistent")
	t.Setenv("GIT_DIFF_OPTS", "-u0")
}

func TestGitConfigAndEnvironmentChangeNothing(t *testing.T) {
	f := newFixture(t)
	hostile(t, f.home)
	f.write(".claude/CLAUDE.md", "one\r\ntwo  \nno final newline")
	f.commit()
	os.Unsetenv("GIT_DIR")
	os.Unsetenv("GIT_INDEX_FILE")
	if got := f.git("cat-file", "blob", "main:.claude/CLAUDE.md"); got != "one\r\ntwo  \nno final newline" {
		t.Errorf("committed %q", got)
	}
}

func TestTheHomeFoldersOwnRepoIsLeftAlone(t *testing.T) {
	f := newFixture(t)
	if out, err := exec.Command("git", "init", "-q", f.home).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	snapshot := func() string {
		var b bytes.Buffer
		filepath.Walk(f.path(".git"), func(p string, info os.FileInfo, err error) error {
			b.WriteString(p + info.ModTime().String() + "\n")
			return err
		})
		return b.String()
	}
	before := snapshot()
	f.write(".claude/CLAUDE.md", "one\n")
	f.commit()
	f.write(".claude/CLAUDE.md", "two\n")
	f.commit()
	if snapshot() != before {
		t.Error("~/.git changed")
	}
}

func TestExecutableFilesStayExecutable(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/skills/x/run.sh", "#!/bin/sh\n")
	f.commit()
	if err := os.Chmod(f.path(".claude/skills/x/run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if c := f.commit(); c.Commit == "" || !strings.HasPrefix(f.git("ls-tree", "-r", "main"), "100755") {
		t.Errorf("%+v %s", c, f.git("ls-tree", "-r", "main"))
	}
}

func TestTheRepoIsPrivate(t *testing.T) {
	f := newFixture(t)
	f.commit()
	info, err := os.Stat(paths.Instructions())
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("mode %v, %v", info.Mode(), err)
	}
}

// The rest of the home folder is never read, so its size doesn't matter.
func TestTheRestOfHomeIsNotRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	f := newFixture(t)
	f.write(".claude/CLAUDE.md", "one\n")
	f.write("private/x", "x")
	if err := os.Chmod(f.path("private"), 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(f.path("private"), 0o755)
	if c := f.commit(); len(c.Skipped) != 0 {
		t.Errorf("skipped %q", skippedPaths(c.Skipped))
	}
}

func TestCommitsAtOnceDoNotClash(t *testing.T) {
	f := newFixture(t)
	f.write(".claude/CLAUDE.md", "one\n")
	errs := make(chan error)
	for range 8 {
		go func() { _, err := Open().Commit(context.Background()); errs <- err }()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if got := f.subjects(); !slices.Equal(got, []string{"Initial snapshot"}) {
		t.Errorf("commits %q", got)
	}
}
