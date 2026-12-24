// Package repo keeps the history of the user's instruction files (CLAUDE.md,
// skills, memory, roles, settings) in a git repo of its own, and holds what a
// weekly run proposes for them until the user accepts it.
//
// The git folder is paths.Instructions and the work tree is the home folder,
// so the files stay where they are. The home folder's own ~/.git, if it has
// one, is never used.
package repo

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/paths"
)

// Repo is the instructions repo.
type Repo struct {
	dir, home string
}

// Open is the instructions repo the environment names. Nothing is made until
// the first Commit.
func Open() *Repo { return &Repo{dir: paths.Instructions(), home: paths.InstructionsHome()} }

const mainRef = "refs/heads/main"

// environ is the environment git runs in: none of the caller's git
// variables, and none of the user's git config, so signing, hooks and diff
// settings can't change what is committed or how changes are numbered.
func environ(extra ...string) []string {
	var env []string
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			env = append(env, v)
		}
	}
	return append(append(env,
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "LC_ALL=C",
		"GIT_AUTHOR_NAME=InOut", "GIT_AUTHOR_EMAIL=inout@localhost",
		"GIT_COMMITTER_NAME=InOut", "GIT_COMMITTER_EMAIL=inout@localhost"), extra...)
}

// command is one run of git.
type command struct {
	in  []byte
	env []string
}

// git runs git on the repo and returns what it printed.
func (r *Repo) git(ctx context.Context, args ...string) ([]byte, error) {
	return r.run(ctx, command{}, args...)
}

func (r *Repo) run(ctx context.Context, c command, args ...string) ([]byte, error) {
	return runGit(ctx, c, r.home, append([]string{"--git-dir=" + r.dir, "--work-tree=" + r.home}, args...)...)
}

func runGit(ctx context.Context, c command, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.Env, cmd.Stdin = dir, environ(c.env...), bytes.NewReader(c.in)
	// git is asked to stop rather than killed, so it clears its lock files,
	// and a ctrl+c in the terminal reaches InOut alone, which decides.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		var name string
		for _, a := range args {
			if !strings.HasPrefix(a, "-") {
				name = a
				break
			}
		}
		return out.Bytes(), fmt.Errorf("git %s: %w: %s", name, err, strings.TrimSpace(errOut.String()))
	}
	return out.Bytes(), nil
}

// repoConfig is added to the config git init writes. It is for a session
// committing on a run's branch, and for the user running git by hand: it
// overrules their own config where that would sign, run hooks, rewrite line
// endings or leave a new file out. File names are kept byte for byte too.
const repoConfig = `[core]
	bare = false
	autocrlf = false
	hooksPath = /dev/null
	excludesFile = /dev/null
	quotePath = false
	precomposeUnicode = false
[commit]
	gpgSign = false
[user]
	name = InOut
	email = inout@localhost
[status]
	showUntrackedFiles = no
[extensions]
	worktreeConfig = true
`

// lock takes the repo for writing.
func (r *Repo) lock(ctx context.Context) (func(), error) {
	return improve.Lock(ctx, paths.InstructionsLock())
}

// setUp makes the repo if it isn't there. It is made beside its place and
// moved in, so a half-made one is never used.
func (r *Repo) setUp(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(r.dir, "HEAD")); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	parent := filepath.Dir(r.dir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".instructions-") // 0700: settings files can hold tokens
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if _, err := runGit(ctx, command{}, tmp, "init", "--quiet", "--bare", "--object-format=sha1", "--template=", tmp); err != nil {
		return err
	}
	config, err := os.OpenFile(filepath.Join(tmp, "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = config.WriteString(repoConfig)
	if err := errors.Join(err, config.Close()); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "HEAD"), []byte("ref: "+mainRef+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(tmp, "info"), 0o700); err != nil {
		return err
	}
	// Files go in and come out byte for byte, whatever a .gitattributes says.
	attributes := "* -text -eol -filter -ident -working-tree-encoding !diff\n"
	if err := os.WriteFile(filepath.Join(tmp, "info", "attributes"), []byte(attributes), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "track"), []byte(defaultList), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.dir)
}

// clearLocks removes the lock files of a git that was killed while moving
// main, which would stop every commit from then on. InOut's own lock is held,
// so only the user running git by hand could have one in use, and not for
// this long.
func (r *Repo) clearLocks() {
	for _, name := range []string{"HEAD.lock", "refs/heads/main.lock"} {
		full := filepath.Join(r.dir, name)
		if info, err := os.Stat(full); err == nil && time.Since(info.ModTime()) > 10*time.Minute {
			os.Remove(full)
		}
	}
}

// tip is the commit ref points at, or "" when there is no such ref.
func (r *Repo) tip(ctx context.Context, ref string) (string, error) {
	out, err := r.git(ctx, "rev-parse", "--quiet", "--verify", "--end-of-options", ref+"^{commit}")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) == 0 {
		return "", nil
	}
	return strings.TrimSpace(string(out)), err
}

// entry is a file in a commit.
type entry struct{ mode, blob string }

// tree is the files of a commit.
func (r *Repo) tree(ctx context.Context, commit string) (map[string]entry, error) {
	files := map[string]entry{}
	if commit == "" {
		return files, nil
	}
	out, err := r.git(ctx, "ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		what, name, ok := strings.Cut(line, "\t")
		if f := strings.Fields(what); ok && len(f) == 3 {
			files[name] = entry{f[0], f[2]}
		}
	}
	return files, nil
}

// blobID is the id git gives a file's content.
func blobID(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// scratchIndex is an index file of its own holding commit's files, for
// building a commit without touching the repo's index.
func (r *Repo) scratchIndex(ctx context.Context, commit string) (env string, done func(), err error) {
	dir, err := os.MkdirTemp("", "inout-index-")
	if err != nil {
		return "", nil, err
	}
	done = func() { os.RemoveAll(dir) }
	env = "GIT_INDEX_FILE=" + filepath.Join(dir, "index")
	from := []string{"read-tree", "--empty"}
	if commit != "" {
		from = []string{"read-tree", commit}
	}
	if _, err := r.run(ctx, command{env: []string{env}}, from...); err != nil {
		done()
		return "", nil, err
	}
	return env, done, nil
}

// store puts the content of files in the repo, in one run of git: a first
// commit can have hundreds. It goes by way of copies with plain names, as git
// reads the names one a line, and so it is what was read before, whatever
// has happened to the files since.
func (r *Repo) store(ctx context.Context, files map[string]*file) error {
	dir, err := os.MkdirTemp(r.dir, "store-") // private, like the repo
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	var names bytes.Buffer
	for _, f := range files {
		if f == nil {
			continue
		}
		name := filepath.Join(dir, blobID(f.data))
		if err := os.WriteFile(name, f.data, 0o600); err != nil {
			return err
		}
		names.WriteString(name + "\n")
	}
	if names.Len() == 0 {
		return nil
	}
	_, err = r.run(ctx, command{in: names.Bytes()}, "hash-object", "-w", "--no-filters", "--stdin-paths")
	return err
}

// commitFiles commits changes on top of main, whose tip is parent, and moves
// main to it. A nil file is one that is gone.
func (r *Repo) commitFiles(ctx context.Context, parent string, changes map[string]*file, message string) (string, error) {
	tree, err := r.writeTree(ctx, parent, changes)
	if err != nil {
		return "", err
	}
	commit, err := r.commitTree(ctx, tree, parent, message)
	if err != nil {
		return "", err
	}
	old := parent
	if parent == "" {
		old = strings.Repeat("0", 40)
	}
	if _, err := r.git(ctx, "update-ref", "-m", message, mainRef, commit, old); err != nil {
		return "", err
	}
	// The repo's own index is only for the user running git by hand, so the
	// commit stands even if it can't be brought up to date.
	_, _ = r.git(ctx, "read-tree", commit)
	return commit, nil
}

// commitTree makes a commit of tree on top of parent, or with none before it
// when parent is "". No branch is moved to it.
func (r *Repo) commitTree(ctx context.Context, tree, parent, message string) (string, error) {
	args := []string{"commit-tree", tree}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	out, err := r.run(ctx, command{in: []byte(message + "\n")}, args...)
	return strings.TrimSpace(string(out)), err
}

// writeTree is the files of the commit parent with changes made to them.
func (r *Repo) writeTree(ctx context.Context, parent string, changes map[string]*file) (string, error) {
	index, done, err := r.scratchIndex(ctx, parent)
	if err != nil {
		return "", err
	}
	defer done()
	// Files that are gone come first, or a folder now where a file was
	// can't be added.
	var gone, there bytes.Buffer
	for p, f := range changes {
		if f == nil {
			fmt.Fprintf(&gone, "0 %040d\t%s\x00", 0, p)
			continue
		}
		fmt.Fprintf(&there, "%s %s\t%s\x00", f.mode, blobID(f.data), p)
	}
	if err := r.store(ctx, changes); err != nil {
		return "", err
	}
	env := []string{index}
	gone.Write(there.Bytes())
	if _, err := r.run(ctx, command{in: gone.Bytes(), env: env}, "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	tree, err := r.run(ctx, command{env: env}, "write-tree")
	return strings.TrimSpace(string(tree)), err
}
