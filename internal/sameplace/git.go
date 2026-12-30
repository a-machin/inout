package sameplace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/starting"
)

const (
	// gitLimit is how long one question to git may take.
	gitLimit = 10 * time.Second
	// pipeWait is how long git's output is read for once git has ended.
	pipeWait = 500 * time.Millisecond
	// mostOutput and mostFiles are the most changes a branch can have and
	// still be compared.
	mostOutput = 16 << 20
	mostFiles  = 3000
	// mostCommits is how many of a branch's own commits are looked at.
	mostCommits = 5000
	// filesAtOnce is how many files one git command is asked about.
	filesAtOnce = 400
)

// ErrTooBig is a tree with too much changed to compare. Trying again is no
// use until it or main has changed.
var ErrTooBig = errors.New("there's too much changed to compare")

// Find is the root of the working tree that path is in, and the git folder
// that every working tree of its repo shares; both "" outside git. path need
// not exist. It reads files and runs nothing.
func Find(path string) (root, repo string) {
	if !filepath.IsAbs(path) {
		return "", ""
	}
	for dir := Real(path); ; dir = filepath.Dir(dir) {
		dotgit := filepath.Join(dir, ".git")
		if info, err := os.Lstat(dotgit); err == nil {
			if info.IsDir() {
				return dir, dotgit
			}
			if repo := sharedBy(dir, dotgit); repo != "" {
				return dir, repo
			}
			return "", ""
		}
		if dir == filepath.Dir(dir) {
			return "", ""
		}
	}
}

// sharedBy is the git folder shared by the working tree at dir, whose .git is
// a file naming its own.
func sharedBy(dir, dotgit string) string {
	data, err := os.ReadFile(dotgit)
	if err != nil {
		return ""
	}
	own, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return ""
	}
	if own = strings.TrimSpace(own); !filepath.IsAbs(own) {
		own = filepath.Join(dir, own)
	}
	data, err = os.ReadFile(filepath.Join(own, "commondir"))
	if err != nil {
		return Real(own) // a submodule: it shares its with no one
	}
	common := strings.TrimSpace(string(data))
	if !filepath.IsAbs(common) {
		common = filepath.Join(own, common)
	}
	return Real(common)
}

// Real is path with links resolved as far as it exists.
func Real(path string) string {
	path = filepath.Clean(path)
	rest := ""
	for dir := path; ; dir = filepath.Dir(dir) {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(real, rest)
		}
		if dir == filepath.Dir(dir) {
			return path
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

// Read reads what the working tree at root has that main doesn't, committed
// or not. It asks git and changes nothing.
func Read(ctx context.Context, root string) (*Tree, error) {
	main, err := Main(ctx, root)
	if err != nil {
		return nil, err
	}
	base, err := git(ctx, root, "merge-base", main, "HEAD")
	if err != nil {
		return nil, err
	}
	own, err := git(ctx, root, "rev-list", "--max-count="+strconv.Itoa(mostCommits), "HEAD", "--not", main)
	if err != nil {
		return nil, err
	}
	t := &Tree{Root: root, Main: main, base: strings.TrimSpace(string(base)), commits: map[string]bool{}, edited: map[string]time.Time{}}
	for i, c := range strings.Fields(string(own)) {
		if i == 0 {
			t.head = c
		}
		t.commits[c] = true
	}
	if t.files, err = diff(ctx, root, t.base); err != nil {
		return nil, err
	}
	if len(t.files) > mostFiles {
		return nil, ErrTooBig
	}
	t.stamp()
	return t, nil
}

// stamp notes when each file the tree has changed was last written.
func (t *Tree) stamp() {
	for f := range t.files {
		if info, err := os.Lstat(filepath.Join(t.Root, f)); err == nil {
			t.edited[f] = info.ModTime()
		}
	}
}

// Split is the last commit that t and o, which are related, both have. When
// each has merged main in there's one of main's and one of their shared
// branch's, and it's the branch's: from main's, the branch's changes would
// count as each one's own.
func (t *Tree) Split(ctx context.Context, o *Tree) (string, error) {
	out, err := git(ctx, t.Root, "merge-base", "--all", t.head, o.head)
	if err != nil {
		return "", err
	}
	all := strings.Fields(string(out))
	for _, c := range all {
		if t.commits[c] {
			return c, nil
		}
	}
	if len(all) == 0 {
		return "", errors.New("they share no commit")
	}
	return all[0], nil
}

// From is t as it differs from commit, in place of main. What it has from main
// since then, up to when it last took main in, is left out as not its own.
func (t *Tree) From(ctx context.Context, commit string) (*Tree, error) {
	files, err := diff(ctx, t.Root, commit)
	if err != nil {
		return nil, err
	}
	if len(files) > mostFiles {
		return nil, ErrTooBig
	}
	if _, err := git(ctx, t.Root, "merge-base", "--is-ancestor", t.base, commit); err != nil {
		mains, err := diff(ctx, t.Root, commit, t.base, "--")
		if err != nil {
			return nil, err
		}
		for f, changes := range files {
			for i, c := range changes {
				changes[i].Mains = slices.ContainsFunc(mains[f], func(m change) bool {
					return m.Sum == c.Sum && m.Old == c.Old && m.OldN == c.OldN
				})
			}
		}
	}
	from := &Tree{Root: t.Root, Main: commit, base: commit, files: files, edited: map[string]time.Time{}}
	from.stamp()
	return from, nil
}

// Follow is t knowing also what main has changed in files since t left it. was
// is the tree as it was last read, or nil: what it knows that still holds is
// kept.
func (t *Tree) Follow(ctx context.Context, was *Tree, files []string) (*Tree, error) {
	if t.base == t.Main {
		return t, nil
	}
	moved := maps.Clone(t.moved)
	if moved == nil {
		moved = map[string][]change{}
	}
	if was != nil && was.base == t.base && was.Main == t.Main {
		maps.Copy(moved, was.moved)
	}
	var ask []string
	for _, f := range files {
		if _, ok := moved[f]; !ok {
			ask = append(ask, f)
		}
	}
	for len(ask) > 0 {
		some := ask[:min(len(ask), filesAtOnce)]
		ask = ask[len(some):]
		got, err := diff(ctx, t.Root, t.base, append([]string{t.Main, "--"}, some...)...)
		if err != nil {
			return nil, err
		}
		for _, f := range some {
			moved[f] = got[f]
		}
	}
	next := *t
	next.moved = moved
	return &next, nil
}

// diff is what changed from commit from to the working tree, or as rest says.
func diff(ctx context.Context, root, from string, rest ...string) (map[string][]change, error) {
	if len(rest) == 0 {
		rest = []string{"--"}
	}
	// Spelled out, as the user's own git settings can change each of these.
	args := []string{"diff", "-U0", "--inter-hunk-context=0", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames",
		"--no-relative", "--ignore-submodules", "--src-prefix=a/", "--dst-prefix=b/", from}
	out, err := git(ctx, root, append(args, rest...)...)
	if err != nil {
		return nil, err
	}
	return parseDiff(bytes.NewReader(out))
}

// Main is main's commit: that of main or master, or of what origin's HEAD
// names. origin's copy is used when it's ahead of the local one.
func Main(ctx context.Context, root string) (string, error) {
	const format = "--format=%(refname) %(objectname) %(symref)"
	refs := func(names ...string) (map[string]string, string, error) {
		out, err := git(ctx, root, append([]string{"for-each-ref", format}, names...)...)
		at, points := map[string]string{}, ""
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Fields(line)
			if len(f) < 2 {
				continue
			}
			at[f[0]] = f[1]
			if len(f) > 2 {
				points = f[2]
			}
		}
		return at, points, err
	}
	const local, remote = "refs/heads/", "refs/remotes/origin/"
	at, points, err := refs(remote+"HEAD", local+"main", local+"master", remote+"main", remote+"master")
	if err != nil {
		return "", err
	}
	name, ok := strings.CutPrefix(points, remote)
	switch {
	case ok && name != "main" && name != "master":
		if at, _, err = refs(local+name, remote+name); err != nil {
			return "", err
		}
	case ok:
	case at[local+"main"] != "" || at[remote+"main"] != "":
		name = "main"
	default:
		name = "master"
	}
	here, there := at[local+name], at[remote+name]
	switch {
	case here == "" && there == "":
		return "", errors.New("it has no main branch")
	case here == "" || here == there:
		return there, nil
	case there == "":
		return here, nil
	}
	if _, err := git(ctx, root, "merge-base", "--is-ancestor", here, there); err == nil {
		return there, nil
	}
	return here, nil
}

// git is what git says, run in root. It takes no locks, so it's never in the
// way of a session's own git.
func git(ctx context.Context, root string, args ...string) ([]byte, error) {
	defer perflog.Ran("git")()
	type said struct {
		out []byte
		err error
	}
	got := make(chan said, 1)
	go func() {
		out, err := runGit(ctx, root, args)
		got <- said{out, err}
	}()
	late := time.NewTimer(gitLimit + 2*pipeWait)
	defer late.Stop()
	select {
	case s := <-got:
		return s.out, s.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-late.C:
		// It never started, as its own limit begins once it has (see starting).
		starting.EndFrozen(gitLimit * 3 / 4)
		return nil, errors.New("git didn't start")
	}
}

func runGit(ctx context.Context, root string, args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, gitLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root, "--no-optional-locks", "--literal-pathspecs", "-c", "core.quotePath=false"}, args...)...)
	var out capped
	var said bytes.Buffer
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &out, &said, pipeWait
	if err := cmd.Run(); err != nil {
		if out.full {
			return nil, ErrTooBig
		}
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(said.String()))
	}
	return out.buf.Bytes(), nil
}

// capped is a buffer that refuses more than mostOutput. The buffer isn't
// embedded, as io.Copy would then use its ReadFrom and go round Write.
type capped struct {
	buf  bytes.Buffer
	full bool
}

func (c *capped) Write(p []byte) (int, error) {
	if c.buf.Len()+len(p) > mostOutput {
		c.full = true
		return 0, errors.New("too much output")
	}
	return c.buf.Write(p)
}
