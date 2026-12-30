package stage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// notes is where InOut keeps a repo's notes, which aren't the session's work.
const notes = ":(exclude).nvim/fterm"

// Worktree is the top of the linked worktree dir is in, "" when it's in none: a
// repo's main checkout, a submodule or no repo. It only reads the .git file.
func Worktree(dir string) string {
	at, err := filepath.EvalSymlinks(dir)
	if dir == "" || err != nil {
		return ""
	}
	for {
		dotgit := filepath.Join(at, ".git")
		if info, err := os.Lstat(dotgit); err == nil {
			if info.IsDir() {
				return ""
			}
			data, err := os.ReadFile(dotgit)
			if err != nil || filepath.Base(filepath.Dir(strings.TrimSpace(string(data)))) != "worktrees" {
				return ""
			}
			return at
		}
		up := filepath.Dir(at)
		if up == at {
			return ""
		}
		at = up
	}
}

func command(ctx context.Context, dir string, env []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "--no-optional-locks"}, args...)...)
	cmd.Env = append(append(os.Environ(), "LC_ALL=C"), env...)
	cmd.WaitDelay = time.Second // a program git started may keep its output open
	return cmd
}

func git(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	out, err := command(ctx, dir, env, args...).Output()
	return strings.TrimRight(string(out), "\n"), err
}

// changed is the files in root with changes that aren't committed, new ones too.
func changed(ctx context.Context, root string) ([]string, error) {
	out, err := git(ctx, root, nil, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all", "--", ".", notes)
	if err != nil {
		return nil, err
	}
	var files []string
	for f := range strings.SplitSeq(out, "\x00") {
		if len(f) > 3 {
			files = append(files, f[3:])
		}
	}
	return files, nil
}

// Tree is git's tree of the files in the checkout at root as they are now,
// committed or not, less those git ignores. It changes nothing in the repo: what
// git has to write goes in a folder of its own that is then removed.
func Tree(ctx context.Context, root string) (string, error) {
	files, err := changed(ctx, root)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return git(ctx, root, nil, "rev-parse", "HEAD^{tree}")
	}
	return workTree(ctx, root, files)
}

// workTree is the tree of what root has committed with files, those changed, as
// they are now.
func workTree(ctx context.Context, root string, files []string) (string, error) {
	out, err := git(ctx, root, nil, "rev-parse", "--path-format=absolute", "--git-path", "index", "--git-path", "objects")
	paths := strings.Split(out, "\n")
	if err != nil || len(paths) != 2 {
		return "", errors.Join(errors.New("git doesn't say where its index is"), err)
	}
	tmp, err := os.MkdirTemp("", "inout-tree-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	index := filepath.Join(tmp, "index")
	info, err := os.Stat(paths[0])
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		return "", err
	}
	// With its own time: git looks again at files changed since the index was
	// written, so a copy that looked newer would miss some.
	if err := errors.Join(os.WriteFile(index, data, 0o600), os.Chtimes(index, info.ModTime(), info.ModTime())); err != nil {
		return "", err
	}
	env := []string{"GIT_INDEX_FILE=" + index, "GIT_OBJECT_DIRECTORY=" + tmp, "GIT_ALTERNATE_OBJECT_DIRECTORIES=" + strconv.Quote(paths[1])}
	// Not git add with notes left out, which fails where they're ignored too.
	var now, gone []string
	for _, f := range files {
		path := filepath.Join(root, f)
		_, notRepo := os.Lstat(filepath.Join(path, ".git"))
		switch info, err := os.Lstat(path); {
		case strings.HasSuffix(f, "/"): // a repo inside this one, which isn't part of it
		case err == nil && info.IsDir() && notRepo != nil: // a file that is a folder now
			gone = append(gone, f)
		default:
			now = append(now, f)
		}
	}
	for _, c := range []struct {
		files []string
		how   []string
	}{{gone, []string{"--force-remove"}}, {now, []string{"--add", "--remove", "--replace"}}} {
		if len(c.files) == 0 {
			continue
		}
		cmd := command(ctx, root, env, append(append([]string{"update-index", "-z"}, c.how...), "--stdin")...)
		cmd.Stdin = strings.NewReader(strings.Join(c.files, "\x00") + "\x00")
		if err := cmd.Run(); err != nil {
			return "", err
		}
	}
	return git(ctx, root, env, "write-tree")
}

// Look is what git says of the linked worktree at root. The tree of files that
// aren't committed takes longest, so it's only worked out when tested, there
// being a run of tests to compare it with, is set.
func Look(ctx context.Context, root string, tested bool) (Facts, error) {
	out, err := git(ctx, root, nil, "rev-parse", "--path-format=absolute", "--git-dir", "HEAD", "HEAD^{tree}", "--abbrev-ref", "HEAD")
	said := strings.Split(out, "\n")
	if err != nil || len(said) != 4 {
		return Facts{}, errors.Join(errors.New("git doesn't say what's checked out"), err)
	}
	gitDir, head := said[0], said[1]
	f := Facts{Tree: said[2], Branch: said[3]}
	if trunk(f.Branch) || isBatch(f.Branch) {
		return f, nil
	}
	files, err := changed(ctx, root)
	if err != nil {
		return Facts{}, err
	}
	all := slices.Clone(files) // with those its commits changed, below
	f.Files = len(files)
	f.Mid = mid(gitDir)
	own, err := ownCommits(ctx, root, gitDir, head)
	if err != nil {
		return Facts{}, err
	}
	f.Made = len(own) > 0
	f.Docs = f.Made || f.Files > 0
	if f.Made {
		// A merge made here lists no files, and says nothing either way.
		out, err := git(ctx, root, nil, append([]string{"show", "--format=", "--name-only", "--no-renames", "-z"}, own...)...)
		if err != nil {
			return Facts{}, err
		}
		all = append(all, strings.Split(out, "\x00")...)
	}
	for _, name := range all {
		if name = strings.TrimSpace(name); name != "" && !strings.HasSuffix(strings.ToLower(name), ".md") {
			f.Docs = false
		}
	}
	if f.Made && f.Files == 0 && !f.Docs {
		if f.In, err = holds(ctx, root); err != nil {
			return Facts{}, err
		}
	}
	if f.Files > 0 {
		f.Tree = ""
		if tested && !f.Docs {
			if f.Tree, err = workTree(ctx, root, files); err != nil {
				return Facts{}, err
			}
		}
	}
	// It may have moved on meanwhile, and half of each would be neither.
	if now, err := git(ctx, root, nil, "rev-parse", "HEAD"); err != nil || now != head {
		return Facts{}, errors.Join(errors.New("it was committed to meanwhile"), err)
	}
	return f, nil
}

// holds is the branch that has everything root is on: main first, then a batch.
func holds(ctx context.Context, root string) (string, error) {
	out, err := git(ctx, root, nil, "for-each-ref", "--contains", "HEAD", "--format=%(refname)",
		"refs/heads/main", "refs/heads/master", "refs/remotes/origin/main", "refs/remotes/origin/master", "refs/heads/batch-*")
	if err != nil {
		return "", err
	}
	in := ""
	for ref := range strings.FieldsSeq(out) {
		name := strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/remotes/origin/")
		if trunk(name) {
			return name, nil
		}
		in = name
	}
	return in, nil
}

// ownMost is how many of the commits made in a worktree are looked at, newest
// first.
const ownMost = 200

// ownCommits is the commits made in the worktree with git folder gitDir that
// head still has, newest first. They're from its reflog, so commits that came
// with a merge, or were there when it was made, aren't among them.
func ownCommits(ctx context.Context, root, gitDir, head string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(gitDir, "logs", "HEAD"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var made []string
	committed := false
	var oldest int64
	for line := range bytes.Lines(data) {
		who, what, _ := strings.Cut(strings.TrimSpace(string(line)), "\t")
		fields := strings.Fields(who)
		if len(fields) < 4 {
			continue
		}
		at, err := strconv.ParseInt(fields[len(fields)-2], 10, 64)
		if err != nil {
			continue
		}
		switch {
		case strings.HasPrefix(what, "commit: "), strings.HasPrefix(what, "commit (initial): "),
			strings.HasPrefix(what, "commit (amend): "), strings.HasPrefix(what, "cherry-pick: "), strings.HasPrefix(what, "commit (cherry-pick): "):
			committed = true
		case committed && strings.HasPrefix(what, "rebase (") && !strings.HasPrefix(what, "rebase (start)") && !strings.HasPrefix(what, "rebase (finish)"):
			// Its own commits again, on another base.
		default:
			continue
		}
		if len(made) == 0 {
			oldest = at
		}
		made = append(made, fields[1])
	}
	if len(made) == 0 {
		return nil, nil
	}
	out, err := git(ctx, root, nil, "rev-list", "--since="+strconv.FormatInt(oldest-86400, 10), head)
	if err != nil {
		return nil, err
	}
	has := map[string]bool{}
	for c := range strings.FieldsSeq(out) {
		has[c] = true
	}
	slices.Reverse(made)
	var own []string
	for _, c := range made {
		if has[c] && len(own) < ownMost {
			has[c] = false
			own = append(own, c)
		}
	}
	return own, nil
}

// mid is whether a merge, a rebase or the like isn't finished.
func mid(gitDir string) bool {
	return slices.ContainsFunc([]string{"rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD"}, func(f string) bool {
		_, err := os.Stat(filepath.Join(gitDir, f))
		return err == nil
	})
}
