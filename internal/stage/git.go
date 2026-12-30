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
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "--no-optional-locks", "-c", "core.splitIndex=false"}, args...)...)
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

// ErrMoved is that the worktree was committed to as it was looked at.
var ErrMoved = errors.New("it was committed to meanwhile")

// Looker looks at worktrees, and keeps what git said of each one's commits until
// it or a branch work is merged into moves. The zero Looker is ready to use, by
// one goroutine at a time.
type Looker struct{ kept map[string]*answers }

// answers is what git said, by what it was asked, while a worktree and those
// branches were at the commits in at.
type answers struct {
	at   string
	said map[string]string
}

// ask is git in root, answered from a when it was asked before.
func (a *answers) ask(ctx context.Context, root string, args ...string) (string, error) {
	key := strings.Join(args, "\x00")
	if out, ok := a.said[key]; ok {
		return out, nil
	}
	out, err := git(ctx, root, nil, args...)
	if err == nil {
		a.said[key] = out
	}
	return out, err
}

// Forget drops what's kept of every worktree but those in roots.
func (l *Looker) Forget(roots map[string]int) {
	for root := range l.kept {
		if roots[root] == 0 {
			delete(l.kept, root)
		}
	}
}

// Look is what git says of the linked worktree at root, for a session that
// began at since. The tree of files that aren't committed takes longest, so
// it's only worked out when tested, there being a run of tests to compare it
// with, is set.
func (l *Looker) Look(ctx context.Context, root string, since time.Time, tested bool) (Facts, error) {
	// The branch whole, as a tag of the same name changes a short one.
	out, err := git(ctx, root, nil, "rev-parse", "--path-format=absolute", "--git-dir", "HEAD", "HEAD^{tree}", "--symbolic-full-name", "HEAD")
	said := strings.Split(out, "\n")
	if err != nil || len(said) != 4 {
		return Facts{}, errors.Join(errors.New("git doesn't say what's checked out"), err)
	}
	gitDir, head := said[0], said[1]
	f := Facts{Tree: said[2], Branch: strings.TrimPrefix(said[3], "refs/heads/")}
	if trunk(f.Branch) || isBatch(f.Branch) {
		return f, nil
	}
	began := moves(gitDir)
	files, err := changed(ctx, root)
	if err != nil {
		return Facts{}, err
	}
	f.Files = len(files)
	f.Mid = mid(gitDir)
	made, err := readLog(gitDir)
	if err != nil {
		return Facts{}, err
	}
	// Committed to since head was read, before began was. The reflog alone can
	// be behind, as when a fetch moved the branch.
	if made.tip != head {
		if now, err := git(ctx, root, nil, "rev-parse", "HEAD"); err != nil || now != head {
			return Facts{}, errors.Join(ErrMoved, err)
		}
	}
	if len(made.commits) > 0 {
		if err := f.committed(ctx, l, root, head, since, made, files); err != nil {
			return Facts{}, err
		}
	} else {
		f.Docs = f.Files > 0 && docs(files)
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
	if moves(gitDir) != began {
		return Facts{}, ErrMoved
	}
	return f, nil
}

// moves is the size of the reflog in gitDir, which grows each time the worktree
// goes to another commit.
func moves(gitDir string) int64 {
	info, err := os.Stat(filepath.Join(gitDir, "logs", "HEAD"))
	if err != nil {
		return 0
	}
	return info.Size()
}

// committed fills in f from the commits made here. Those that are merged count
// for nothing once there's newer work: only what isn't merged is still going.
func (f *Facts) committed(ctx context.Context, l *Looker, root, head string, since time.Time, made log, files []string) error {
	into, at, err := gathers(ctx, root)
	if err != nil {
		return err
	}
	at += head
	a := l.kept[root]
	if a == nil || a.at != at {
		if l.kept == nil {
			l.kept = map[string]*answers{}
		}
		a = &answers{at: at, said: map[string]string{}}
		l.kept[root] = a
	}
	on := func(not ...string) ([]string, error) {
		args := []string{"rev-list", "--since=" + strconv.FormatInt(made.oldest-86400, 10), head}
		if len(not) > 0 {
			args = append(append(args, "--not"), not...)
		}
		out, err := a.ask(ctx, root, append(args, "--")...)
		if err != nil {
			return nil, err
		}
		has := map[string]bool{}
		for c := range strings.FieldsSeq(out) {
			has[c] = true
		}
		var own []string
		for _, c := range slices.Backward(made.commits) {
			if has[c] && len(own) < ownMost {
				has[c] = false
				own = append(own, c)
			}
		}
		return own, nil
	}
	own, err := on(into...)
	if err != nil {
		return err
	}
	if len(own) > 0 || f.Files > 0 {
		f.Made = len(own) > 0
		names, err := changedBy(ctx, a, root, own)
		f.Docs = docs(append(names, files...))
		return err
	}
	// Nothing is going, so its last work is merged, if this session did it and
	// has begun nothing since: another branch, or its files put back.
	if made.back || made.last < since.Unix() {
		return nil
	}
	if own, err = on(); err != nil || len(own) == 0 {
		return err
	}
	names, err := changedBy(ctx, a, root, own)
	if err != nil {
		return err
	}
	f.Made, f.Docs = true, docs(names)
	if !f.Docs {
		f.In, err = holds(ctx, a, root, head, into)
	}
	return err
}

// docs is whether names are of .md files alone.
func docs(names []string) bool {
	return !slices.ContainsFunc(names, func(name string) bool {
		name = strings.TrimSpace(name)
		return name != "" && !strings.HasSuffix(strings.ToLower(name), ".md")
	})
}

// changedBy is the files commits changed. A merge among them lists none.
func changedBy(ctx context.Context, a *answers, root string, commits []string) ([]string, error) {
	if len(commits) == 0 {
		return nil, nil
	}
	out, err := a.ask(ctx, root, append([]string{"show", "--format=", "--name-only", "--no-renames", "-z"}, commits...)...)
	return strings.Split(out, "\x00"), err
}

// gathers is the branches finished work is merged into that root's repo has:
// main, here and on origin as it was last fetched, and the batches. at says which
// commit each is at.
func gathers(ctx context.Context, root string) (into []string, at string, err error) {
	out, err := git(ctx, root, nil, "for-each-ref", "--format=%(refname) %(objectname)",
		"refs/heads/main", "refs/heads/master", "refs/remotes/origin/main", "refs/remotes/origin/master", "refs/heads/batch-*")
	for line := range strings.Lines(out) {
		if ref, _, _ := strings.Cut(line, " "); trunk(short(ref)) || isBatch(short(ref)) {
			into = append(into, ref)
		}
	}
	return into, out, err
}

func short(ref string) string {
	return strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/remotes/origin/")
}

// holds is the one of into that has everything root is on: main before a batch.
func holds(ctx context.Context, a *answers, root, head string, into []string) (string, error) {
	if len(into) == 0 {
		return "", nil
	}
	out, err := a.ask(ctx, root, append([]string{"for-each-ref", "--contains", head, "--format=%(refname)"}, into...)...)
	if err != nil {
		return "", err
	}
	in := ""
	for ref := range strings.FieldsSeq(out) {
		if in = short(ref); trunk(in) {
			break
		}
	}
	return in, nil
}

// ownMost is how many of the commits made in a worktree are looked at, newest
// first.
const ownMost = 200

// log is what a worktree's reflog says was made there on the branch it's on now:
// its commits, oldest first, when the first and last were made (unix seconds),
// whether its files were put back since the last, as git stash does, and tip.
type log struct {
	commits      []string
	oldest, last int64
	back         bool
	tip          string // the commit the worktree went to last
}

// readLog reads the reflog of the worktree with git folder gitDir. Commits that
// came with a merge, or were there when it was made, aren't among its commits,
// and nor are those made on another branch, which this one may be on top of.
func readLog(gitDir string) (log, error) {
	data, err := os.ReadFile(filepath.Join(gitDir, "logs", "HEAD"))
	if errors.Is(err, os.ErrNotExist) {
		return log{}, nil
	}
	if err != nil {
		return log{}, err
	}
	tip := ""
	branch := "" // where it began, which is only named when it leaves
	logs := map[string]*log{"": {}}
	subjects := map[string]string{} // of the commits made here: the branch each was made on
	tips := map[string]string{}     // the commit each branch was left on
	named := func(name string) {    // where it began is name
		if branch != "" || logs[name] != nil {
			return
		}
		logs[name] = logs[""]
		for subject, on := range subjects {
			if on == "" {
				subjects[subject] = name
			}
		}
	}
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
		tip = fields[1]
		on := branch
		how, subject, _ := strings.Cut(what, ": ")
		switch how {
		case "commit", "commit (initial)", "commit (amend)", "commit (cherry-pick)", "cherry-pick":
			subjects[subject] = branch
		case "rebase (pick)", "rebase (continue)":
			// Commits made here again, on another base. A branch on top of another
			// has that one's put there too, which stay that one's.
			made, ok := subjects[subject]
			if !ok {
				continue
			}
			on = made
		case "checkout": // "moving from login-page to next-page"
			from, to, _ := strings.Cut(strings.TrimPrefix(subject, "moving from "), " to ")
			named(from)
			tips[from] = fields[0]
			// One that isn't where it was left was made again, or moved.
			if tip, ok := tips[to]; logs[to] == nil || ok && tip != fields[1] {
				logs[to] = &log{}
			}
			branch = to
			continue
		case "rebase (finish)":
			// "returning to refs/heads/next-page", which git rebase main next-page
			// takes it to from another.
			if to, ok := strings.CutPrefix(subject, "returning to refs/heads/"); ok {
				named(to)
				if logs[to] == nil {
					logs[to] = &log{}
				}
				branch = to
			}
			continue
		case "branch": // "Reset to main": made again, as git switch -C does
			logs[branch] = &log{}
			continue
		case "reset":
			logs[branch].back = true
			continue
		default:
			continue
		}
		l := logs[on]
		if l == nil {
			continue
		}
		if len(l.commits) == 0 {
			l.oldest = at
		}
		l.commits, l.last, l.back = append(l.commits, fields[1]), at, false
	}
	logs[branch].tip = tip
	return *logs[branch], nil
}

// mid is whether a merge, a rebase or the like isn't finished.
func mid(gitDir string) bool {
	return slices.ContainsFunc([]string{"rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer"}, func(f string) bool {
		_, err := os.Stat(filepath.Join(gitDir, f))
		return err == nil
	})
}
