package server

// This file is a session whose git worktree has gone. Started in the repo's main
// folder instead, it would be on another branch with a conversation that says
// otherwise, and could edit or commit there. So nothing starts it by itself: it
// stays asleep, says why, and the user picks where it opens when they go to it.

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

// goneLook is what a session's flag says while its worktree has gone.
const goneLook = "Its worktree has gone, so it stays asleep until you say where it opens"

// errTreeGone answers what would have woken such a session for an agent.
var errTreeGone = errors.New("that session's worktree has gone, so it stays asleep until the user goes to it and says where it opens")

// errUsersToOpen is a closed one that something other than the user's window
// asked to reopen.
var errUsersToOpen = errors.New("its worktree has gone, so only the user can open it: Closed tabs asks them where")

// worktreeOf is the git worktree folder cwd is in, when that isn't its repo's
// main folder, nil when it is or cwd is in no repo.
func worktreeOf(cwd string) *store.Worktree { return gitPlaceOf(cwd).worktree() }

// worktree is worktreeOf, of the folder p is for.
func (p gitPlace) worktree() *store.Worktree {
	if filepath.Base(filepath.Dir(p.gitdir)) != "worktrees" {
		return nil
	}
	w := &store.Worktree{Dir: p.top}
	if !shortCommit(p.branch) {
		w.Branch = p.branch
	}
	return w
}

// keepTree notes in tab id's record tree, the worktree its folder cwd is in, which
// can't be asked once that has gone. One being removed loses its files before
// its folder, so a worktree isn't forgotten while the tab is where it was.
func (ts *Tabs) keepTree(id, cwd string, tree *store.Worktree) {
	if tree == nil && !isFolder(cwd) {
		return
	}
	ts.update(id, func(r *store.TabRecord) bool {
		was := r.Worktree
		same := was == tree || was != nil && tree != nil && *was == *tree
		if same || r.Cwd != cwd || tree == nil && under(cwd, was.Dir) {
			return false
		}
		r.Worktree = tree
		return true
	})
}

// under reports whether path is dir or in it.
func under(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// goneTree is the worktree r's folder is in, and whether that has gone. One git
// is part way through making again still has.
func goneTree(r store.TabRecord) (w store.Worktree, gone bool) {
	switch {
	case r.Cwd == "":
		return store.Worktree{}, false
	case r.Worktree != nil && under(r.Cwd, r.Worktree.Dir):
		return *r.Worktree, !treeThere(r.Worktree.Dir)
	case isFolder(r.Cwd) && !beingMade(r.Cwd):
		return store.Worktree{}, false
	}
	// From before it was kept.
	if w := worktreeOf(r.Cwd); w != nil {
		return *w, beingMade(w.Dir) // only the folder in it has gone
	}
	if r.Repo == "" {
		return store.Worktree{}, false
	}
	cwd, repo := sameplace.Real(r.Cwd), sameplace.Real(r.Repo)
	if !under(cwd, repo) {
		return store.Worktree{Dir: r.Cwd}, true // it can only have been a worktree
	}
	claudes := filepath.Join(repo, ".claude", "worktrees") // where Claude Code makes its own
	if rel, err := filepath.Rel(claudes, cwd); err == nil && rel != "." && under(cwd, claudes) {
		name, _, _ := strings.Cut(rel, string(filepath.Separator))
		return store.Worktree{Dir: filepath.Join(claudes, name)}, true
	}
	return store.Worktree{}, false
}

// treeThere reports whether the worktree at dir is, whole. A folder something
// else left there isn't one: with it inside its repo, git there would mean the
// main checkout.
func treeThere(dir string) bool { return !beingMade(dir) && isTree(dir) }

// isTree reports whether dir is the top of a checkout that git isn't still
// making.
func isTree(dir string) bool {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		return false
	}
	_, record := gitDirOf(dir)
	if record == "" {
		return false // there's nothing of use in its .git
	}
	why, err := os.ReadFile(filepath.Join(record, "locked"))
	if err != nil {
		return true
	}
	// Git has it locked, saying so in the user's language, until it's done, and
	// writes the index when the files are all there.
	_, err = os.Lstat(filepath.Join(record, "index"))
	return err == nil && strings.TrimSpace(string(why)) != "initializing"
}

// making is the folders git is filling, each with whether it was told to stop
// and hasn't.
var making struct {
	sync.Mutex
	dirs map[string]bool
}

// markMaking has dir be one of those until over is called. When ended, git
// having ended, isn't closed by then, it stays one until that is.
func markMaking(dir string) (over func(ended <-chan struct{})) {
	set := func(there, late bool) {
		making.Lock()
		defer making.Unlock()
		if !there {
			delete(making.dirs, dir)
			return
		}
		if making.dirs == nil {
			making.dirs = map[string]bool{}
		}
		making.dirs[dir] = late
	}
	set(true, false)
	return func(ended <-chan struct{}) {
		select {
		case <-ended:
			set(false, false)
		default:
			set(true, true)
			go func() {
				<-ended
				set(false, false)
			}()
		}
	}
}

// beingMade reports whether path is in one of those.
func beingMade(path string) bool { return inMaking(path, false) }

// wontStop reports whether path is in one that git was told to stop filling and
// hasn't.
func wontStop(path string) bool { return inMaking(path, true) }

func inMaking(path string, late bool) bool {
	making.Lock()
	defer making.Unlock()
	for dir, is := range making.dirs {
		if (is || !late) && under(path, dir) {
			return true
		}
	}
	return false
}

// stranded reports whether r is a session that would carry on its conversation
// with its worktree gone.
func (ts *Tabs) stranded(r store.TabRecord) bool {
	if _, gone := goneTree(r); !gone {
		return false
	}
	r = asClaude(r)
	if agentConversation(r) != "" {
		return true
	}
	r.ClaudeSession = resumes(r)
	return r.ClaudeSession != "" && ts.hasConversation(r)
}

// strandedArgv is asleepArgv for one that came back with its worktree gone.
var strandedArgv = waitingProgram("Asleep, as its worktree has gone. Press a key to say where it opens.")

// strandedRecord is r, whose worktree has gone, asleep where it was, in Claude
// conversation session unless it's another agent's. One that wasn't asleep has
// lost its program, and needs the user to have it back.
func strandedRecord(r store.TabRecord, session string) store.TabRecord {
	r = asClaude(r)
	if r.Kind != agentKind && !(r.Asleep && r.Claude != nil) {
		c, was := claude.Session{}, r.Claude
		if was != nil {
			c = *was
		}
		c.ID = session
		r.Kind, r.ClaudeSession, r.Resume, r.Claude = "claude", c.ID, "", &c
		forgetClaudeProcess(&r)
		stillStopped(&r, was)
	}
	if !r.Asleep {
		c := claude.Session{}
		if r.Claude != nil {
			c = *r.Claude
		}
		_, told := c.Flags()
		c.SetFlags(goneLook, told)
		c.LookFlagged, c.LookSeen, c.LookAt = true, false, time.Now()
		r.Claude = &c
	}
	r.Argv, r.Modes, r.Asleep, r.Waking = strandedArgv, store.Modes{}, true, false
	return r
}

// keptAsleep is something having come for tab id, asleep with its worktree
// gone. What came stays waiting. The user is told once, not for each.
func (s *Server) keptAsleep(id string) {
	if s.shownInWindow(id) {
		return // they've been asked
	}
	told := false
	s.setWakeFact(id, func(f *wakeFacts) { told, f.ToldGone = f.ToldGone, true })
	if t := s.tabs.Get(id); told || t == nil || t.Record.Claude != nil && t.Record.Claude.LookUnseen() {
		return
	}
	if _, err := s.look(id, goneLook, false); err != nil {
		log.Printf("server: can't flag tab %s: %v", id, err)
	}
}

// whyAsleep wakes tab id for something that can't wait for it, and is what to
// answer that with.
func (s *Server) whyAsleep(id string) error {
	s.wakeAsleep(id)
	if t := s.tabs.Get(id); t != nil && t.Record.Asleep {
		if _, gone := goneTree(t.Record); gone {
			return errTreeGone
		}
	}
	return errAsleep
}

// treeState is what git says of a worktree that has gone: the branch it was on,
// whether it can be made again on it, that in a sentence, and the branch the
// repo's main folder is on.
type treeState struct {
	dir    string
	branch string
	back   bool
	said   string
	main   string
	listed bool   // git still has it down as a worktree
	record string // where git keeps what it has of it, when it's listed
	locked bool
}

// treeNow asks git about w, a worktree of the repo whose main folder is repo.
// older is that it wasn't kept in the tab's record, so w can be a folder in it,
// and last is the branch the tab was last seen on then.
func treeNow(repo string, w store.Worktree, last string, older bool) treeState {
	ctx := context.Background()
	list, err := gitSays(ctx, repo, "worktree", "list", "--porcelain")
	if err != nil {
		return treeState{dir: w.Dir, branch: w.Branch, said: "Git didn't answer, so InOut can't make the worktree again."}
	}
	at := sameplace.Real(w.Dir)
	st := treeState{dir: w.Dir, branch: w.Branch}
	in := map[string]string{} // the folder each branch is checked out in
	for i, entry := range strings.Split(strings.TrimSpace(list), "\n\n") {
		dir, branch, locked := "", "", false
		for _, l := range strings.Split(entry, "\n") {
			if v, ok := strings.CutPrefix(l, "worktree "); ok {
				dir = v
			}
			if v, ok := strings.CutPrefix(l, "branch refs/heads/"); ok {
				branch = v
			}
			locked = locked || l == "locked" || strings.HasPrefix(l, "locked ")
		}
		switch {
		case sameplace.Real(dir) == at, older && i > 0 && !isFolder(dir) && under(at, sameplace.Real(dir)):
			st.dir, st.listed, st.locked, st.branch = dir, true, locked, branch // as git has it: "" for none
			continue
		case i == 0:
			st.main = branch
		}
		if branch != "" {
			in[branch] = dir
		}
	}
	if st.listed {
		st.record = recordOf(repo, st.dir)
	} else {
		st.branch = cmp.Or(st.branch, last)
	}
	left, err := os.ReadDir(st.dir)
	up := filepath.Dir(st.dir)
	switch {
	case wontStop(st.dir):
		st.said = "Git was making it again, was told to stop and hasn't stopped yet, so InOut can't make it now."
	case len(left) > 0:
		st.said = "That folder is there with other files in it, so the worktree can't be made again over them."
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		st.said = "InOut can't read that folder, so it can't make the worktree again."
	case st.locked:
		st.said = "It's locked in git, so it can't be made again."
	case st.listed && !isFolder(up):
		// Made again, it and the one that's out of reach would share git's record.
		st.said = "The folder it was in, " + tildePath(up, os.Getenv("HOME")) + ", isn't there either. That can be a disk that isn't connected, so InOut won't make the worktree again."
	case st.listed && (err == nil || awayDisk(st.dir)):
		st.said = "It can be on a disk that isn't connected, so InOut won't make the worktree again."
	case st.branch != "" && in[st.branch] != "":
		st.said = "Its branch " + st.branch + " is checked out in " + tildePath(in[st.branch], os.Getenv("HOME")) + ", so it can't have a worktree too."
	case st.listed:
		if st.said = st.unfit(repo); st.said != "" {
			break
		}
		st.back = true
		st.said = "Git still has it " + st.on() + ", with what was staged, so the worktree can be made again. Changes that weren't staged won't come back. If you moved it, or it's on a disk that isn't connected, don't: that breaks the one you have. In one you moved, run git worktree repair instead."
	case st.branch == "":
		st.said = "It wasn't on a branch, or InOut doesn't know which, so it can't make the worktree again."
	default:
		if _, err := gitSays(ctx, repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+st.branch); err != nil {
			st.said = "Its branch " + st.branch + " has gone too."
			break
		}
		st.back, st.said = true, "Its branch "+st.branch+" is still there, so the worktree can be made again. What wasn't committed won't come back."
	}
	for _, dir := range leftBeside(st.dir) {
		st.said += " InOut stopped part way through making it before and left " + tildePath(dir, os.Getenv("HOME")) + ", which you can delete."
	}
	return st
}

// besideIt is what's after a worktree's name in that of the folder it's filled
// in.
const besideIt = "-being-made-"

// leftBeside is the folders an InOut that ended was filling for the worktree at
// dir.
func leftBeside(dir string) (left []string) {
	up := filepath.Dir(dir)
	in, _ := os.ReadDir(up)
	for _, e := range in {
		if at := filepath.Join(up, e.Name()); e.IsDir() && strings.HasPrefix(e.Name(), filepath.Base(dir)+besideIt) && !beingMade(at) {
			left = append(left, at)
		}
	}
	return left
}

// on is where the worktree's commits are, in words.
func (st treeState) on() string {
	if st.branch == "" {
		return "on no branch"
	}
	return "on its branch " + st.branch
}

// whereGone is what to ask the user about rec, whose folder has gone, dir being
// the one it can open in instead.
func (ts *Tabs) whereGone(rec store.TabRecord, dir string) *goneFolder {
	e := &goneFolder{Tab: rec.ID, Name: tabTitle(rec), Was: rec.Cwd, Dir: dir}
	w, gone := goneTree(rec)
	if gone && rec.Repo != "" && isFolder(rec.Repo) {
		st := treeNow(rec.Repo, w, ts.branchBefore(rec), rec.Worktree == nil)
		e.Was, e.Tree = st.dir, &st
	}
	return e
}

// onBranches has ts ask last for the branch a tab was last seen on, and gate
// before it tells a session anything.
func (ts *Tabs) onBranches(last func(id string) string, gate *spend.Gate) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.branchSeen, ts.gate = last, gate
}

// branchBefore is the branch rec's tab was last seen on, when its worktree isn't
// kept in it, "" when it isn't known. One that's kept says itself, and has no
// branch for commits on none.
func (ts *Tabs) branchBefore(rec store.TabRecord) string {
	if rec.Worktree != nil {
		return ""
	}
	ts.mu.Lock()
	f := ts.branchSeen
	ts.mu.Unlock()
	if f == nil {
		return ""
	}
	return f(rec.ID)
}

// remakeTree makes the worktree rec was in again, where it was, and gives
// rec there with a note of it for its session. Nothing starts in it until keep,
// when it isn't nil, has kept that. Call it with ts.treeMu held.
func (ts *Tabs) remakeTree(rec store.TabRecord, keep func(store.TabRecord)) (store.TabRecord, error) {
	w, gone := goneTree(rec)
	if !gone {
		return rec, nil // another window had it made
	}
	session := rec.Asleep || ts.stranded(rec)
	st := treeNow(rec.Repo, w, ts.branchBefore(rec), rec.Worktree == nil)
	if !st.back {
		return rec, errors.New(st.said)
	}
	w.Dir = st.dir
	over, ended := markMaking(w.Dir), atOnce()
	defer func() { over(ended) }()
	lost := "What was committed is there. Anything that wasn't, and files git ignores, are not"
	var err error
	if st.listed {
		err = st.refill()
		lost = "What was committed or staged is there. Other changes, files git ignores and submodules' files are not"
	} else {
		cmd := exec.Command("git", "-C", rec.Repo, "worktree", "add", w.Dir, st.branch)
		cmd.Env = gitEnv()
		ended, err = runGit(cmd)
		if err != nil && isTree(w.Dir) {
			err = nil // it's there: only a hook of the user's failed
		}
	}
	if err != nil {
		return rec, err
	}
	rec.Worktree = &store.Worktree{Dir: w.Dir, Branch: st.branch}
	if !isFolder(rec.Cwd) {
		rec.Cwd = w.Dir // it was in a folder the branch doesn't have
	}
	if session {
		rec.StartNote = fmt.Sprintf("This session's worktree %s had gone, and InOut has made it again %s. %s, so look before you carry on.", w.Dir, st.on(), lost)
	}
	if keep != nil {
		keep(rec)
	}
	return rec, nil
}

// refill makes a worktree git still has down again from what it has: the commit
// it was on, what was staged and a rebase or merge that was part way through.
// Git's record of it is only read. Taking that away and adding the worktree
// afresh would lose all of those. It's filled beside its place and moved there
// once it's whole, so one that's part filled is never taken for it.
func (st treeState) refill() error {
	new, err := st.told()
	if err != nil {
		return errors.New("git can't read what it has of it")
	}
	dir, ended := st.dir+besideIt+newID(), atOnce()
	if err := os.Mkdir(dir, 0o777); err != nil {
		return err
	}
	over := markMaking(dir)
	defer func() {
		over(ended)
		tidy := func() { <-ended; os.RemoveAll(dir) } // it's only there when this failed
		select {
		case <-ended:
			tidy()
		default:
			go tidy()
		}
	}()
	cmd := exec.Command("git", "checkout-index", "--all")
	cmd.Dir, cmd.Env = dir, append(gitEnv(), "GIT_DIR="+st.record, "GIT_WORK_TREE="+dir)
	if ended, err = runGit(cmd); err != nil {
		return err
	}
	for _, name := range new {
		os.Remove(filepath.Join(dir, name)) // empty, and git would take that for what it had
	}
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+st.record+"\n"), 0o666); err != nil {
		return err
	}
	if _, err := os.Lstat(st.dir); err == nil {
		return errors.New("the folder is back")
	}
	return os.Rename(dir, st.dir) // which refuses one with anything in it
}

// told is the files git was only told of (git add -N): it has their names and
// not what was in them. They're those it lists one way counting that and
// another way not.
func (st treeState) told() ([]string, error) {
	in := func(how string) (map[string]string, error) {
		out, err := gitSays(context.Background(), filepath.Dir(st.record), "--git-dir="+st.record, "--work-tree=.", "diff", "--cached", "--name-status", "--no-renames", "-O/dev/null", "-z", how)
		did := map[string]string{}
		for words := strings.Split(out, "\x00"); len(words) > 1; words = words[2:] {
			did[words[1]] = words[0]
		}
		return did, err
	}
	with, err := in("--ita-visible-in-index")
	if err != nil {
		return nil, err
	}
	without, err := in("--ita-invisible-in-index")
	var names []string
	for name, did := range with {
		if without[name] != did {
			names = append(names, name)
		}
	}
	for name := range without {
		if _, listed := with[name]; !listed { // empty at the last commit, as it looks now
			names = append(names, name)
		}
	}
	return names, err
}

// unfit is why the worktree can't be filled from what git has of it, "" when it
// can. Filled from a record that isn't whole, or that its branch has left
// behind, it would look as if work had been taken out, and the next commit there
// would do so.
func (st treeState) unfit(repo string) string {
	const cant = ", so it can't be made again."
	if st.record == "" {
		return "InOut can't find what git has of it" + cant
	}
	ctx := context.Background()
	if _, err := os.Stat(filepath.Join(st.record, "index")); err != nil {
		return "What git has of it isn't whole" + cant
	}
	unmerged, err := gitSays(ctx, repo, "--git-dir="+st.record, "--work-tree="+repo, "ls-files", "--unmerged")
	switch {
	case err != nil:
		return "Git can't read what it has of it" + cant
	case unmerged != "":
		return "It has a conflict that was being sorted out, and git doesn't have those files as they were" + cant
	case st.branch == "":
		return ""
	}
	tip, err := gitSays(ctx, repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+st.branch)
	if err != nil {
		return "Its branch " + st.branch + " has gone too."
	}
	at := lastAt(st.record)
	switch {
	case at == "":
		return "InOut can't tell whether its branch " + st.branch + " has moved on since, as git no longer has the log of it" + cant
	case rebasedIn(filepath.Dir(filepath.Dir(st.record)), st.branch):
		return "Its branch " + st.branch + " is being rebased in another folder" + cant
	case strings.TrimSpace(tip) != at:
		return "Its branch " + st.branch + " has moved on since, and what git has of the worktree hasn't" + cant
	}
	return ""
}

// lastAt is the commit the checkout git keeps in record was last on, by its log
// of that, "" when it has none. Its branch being given another name is in there
// too, with the commit that's on then, which the checkout may never have had.
func lastAt(record string) string {
	b, _ := os.ReadFile(filepath.Join(record, "logs", "HEAD"))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for _, l := range slices.Backward(lines) {
		who, what, _ := strings.Cut(l, "\t")
		if f := strings.Fields(who); len(f) > 1 && !strings.HasPrefix(what, "Branch: renamed ") {
			return f[1] // after the one it was on before
		}
	}
	return ""
}

// rebasedIn reports whether branch is part way through a rebase in a checkout of
// the repo whose .git is common. Git lists one as on no branch until it's done.
func rebasedIn(common, branch string) bool {
	in := []string{common}
	records, _ := os.ReadDir(filepath.Join(common, "worktrees"))
	for _, r := range records {
		in = append(in, filepath.Join(common, "worktrees", r.Name()))
	}
	for _, dir := range in {
		for _, how := range []string{"rebase-merge", "rebase-apply"} {
			if b, _ := os.ReadFile(filepath.Join(dir, how, "head-name")); strings.TrimSpace(string(b)) == "refs/heads/"+branch {
				return true
			}
		}
	}
	return false
}

// gitEnv is what InOut was started with, without what points git at some other
// repo, index or objects, as it has when a git hook or alias started it.
func gitEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		switch name {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX":
			return true
		}
		return false
	})
}

// atOnce is ended for a command that never ran.
func atOnce() <-chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}

// gitGrace is how long git gets to stop once it has been told to: longer than
// what a hook of the user's started can hold its output for once git has.
var gitGrace = 10 * time.Second

// runGit runs cmd, a git command that can take a while. An error is what git
// said. One that was told to stop and won't isn't waited for: ended is closed
// once cmd has.
func runGit(cmd *exec.Cmd) (ended <-chan struct{}, err error) {
	defer perflog.Ran("git")()
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		return atOnce(), err
	}
	done := make(chan struct{})
	var failed error
	go func() {
		failed = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(worktreeWait):
		cmd.Process.Signal(syscall.SIGTERM) // git takes away what add had half made
		select {
		case <-done:
		case <-time.After(gitGrace):
		}
		return done, fmt.Errorf("git took longer than %v, so it was told to stop", worktreeWait)
	}
	switch err = failed; {
	case errors.Is(err, exec.ErrWaitDelay):
		return done, nil // it's done, and something a hook of theirs started has its output
	case err != nil:
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if said := strings.TrimPrefix(lines[len(lines)-1], "fatal: "); said != "" {
			return done, errors.New("git says: " + said)
		}
	}
	return done, err
}

// recordOf is where git keeps what it has of the worktree at dir, in the repo
// whose main folder is repo, "" when it isn't found.
func recordOf(repo, dir string) string {
	common, err := gitSays(context.Background(), repo, "rev-parse", "--git-common-dir")
	if err != nil {
		return ""
	}
	if common = strings.TrimSpace(common); !filepath.IsAbs(common) {
		common = filepath.Join(repo, common)
	}
	records, _ := os.ReadDir(filepath.Join(common, "worktrees"))
	for _, r := range records {
		f := filepath.Join(common, "worktrees", r.Name(), "gitdir")
		b, _ := os.ReadFile(f)
		at := strings.TrimSpace(string(b)) // its .git file
		if !filepath.IsAbs(at) {
			at = filepath.Join(filepath.Dir(f), at)
		}
		if sameplace.Real(filepath.Dir(at)) == sameplace.Real(dir) {
			return filepath.Dir(f)
		}
	}
	return ""
}

// awayDisk reports whether the worktree at dir, which isn't there, was at the root
// of a disk or straight in one, and that may not be connected.
func awayDisk(dir string) bool {
	up := filepath.Dir(dir)
	in, err := os.ReadDir(up)
	return diskRoot(dir) || diskRoot(up) && err == nil && len(in) == 0
}

// diskRoot reports whether dir is where a disk of its own would be.
func diskRoot(dir string) bool {
	up := filepath.Dir(dir)
	return up == "/Volumes" || up == "/mnt" || filepath.Dir(up) == "/media" || filepath.Dir(up) == "/run/media"
}

// inMainFolder is rec, whose worktree has gone, in dir, with a note of it for
// its session.
func inMainFolder(rec store.TabRecord, dir string) store.TabRecord {
	w, _ := goneTree(rec)
	was, now := "", ""
	if w.Branch != "" {
		was = " (branch " + w.Branch + ")"
	}
	if branch := branchOf(dir); branch != "" {
		now = " It's on " + branch + ", which isn't the branch you were on."
		if branch == w.Branch {
			now = " It's on " + branch + "."
		}
	}
	rec.Cwd, rec.Worktree = dir, nil
	if dir != rec.Repo {
		rec.Repo = ""
	}
	rec.StartNote = fmt.Sprintf("This session's worktree %s%s has gone, and the user has opened it in %s instead.%s Don't edit or commit anything until you've checked where you are and the user has said where this work should go.", w.Dir, was, dir, now)
	return rec
}

// startNote is what rec's session is told as it starts about where it is, ""
// for nothing.
func (ts *Tabs) startNote(rec store.TabRecord) string {
	if rec.StartNote == "" {
		return ""
	}
	ts.mu.Lock()
	gate := ts.gate
	ts.mu.Unlock()
	if gate == nil {
		return rec.StartNote
	}
	return gate.Text(spend.WorktreeGone, rec.StartNote, "")
}

// asksWhere reports whether tab id is asleep with its worktree gone.
func (s *Server) asksWhere(id string) bool {
	t := s.tabs.Get(id)
	if t == nil || !t.Record.Asleep {
		return false
	}
	_, gone := goneTree(t.Record)
	return gone
}

// askWhere asks where tab id, asleep with its worktree gone, opens: in window
// only, or with nil in every one that shows it. It runs git, so call it on a
// goroutine of its own.
func (s *Server) askWhere(id string, only *client) {
	t := s.tabs.Get(id)
	if t == nil || !s.asksWhere(id) || beingMade(t.Record.Cwd) && !wontStop(t.Record.Cwd) {
		return
	}
	dir, _ := insteadOf(t.Record)
	q := s.tabs.whereGone(t.Record, dir).question()
	q.Open = true
	for _, c := range s.usersWindows() {
		c.mu.Lock()
		shows := slices.Contains(c.inViewLocked(), id)
		c.mu.Unlock()
		if shows && (only == nil || c == only) {
			s.tabs.takeLook(id) // it's in front of them
			c.send(q)
		}
	}
}

// openWhere is the user's answer to askWhere.
func (c *client) openWhere(m protocol.Message) {
	s := c.srv
	if !c.putWhere(m) {
		return
	}
	s.tabs.takeLook(m.Tab)
	s.setWakeFact(m.Tab, func(f *wakeFacts) { f.ToldGone = false })
	for _, w := range s.windows() {
		w.send(protocol.Message{Type: protocol.TypeFolderGone, Tab: m.Tab}) // answered
	}
	s.wakeAsleep(m.Tab)
}

// putWhere puts the tab m answers for where m says, and reports whether it's to
// be woken there.
func (c *client) putWhere(m protocol.Message) bool {
	ts := c.srv.tabs
	ts.treeMu.Lock() // two windows can answer at once
	defer ts.treeMu.Unlock()
	t := ts.Get(m.Tab)
	if t == nil || !t.Record.Asleep {
		return false // another window has answered
	}
	rec := t.Record
	if _, gone := goneTree(rec); !gone {
		return true
	}
	keep := func(to store.TabRecord) {
		ts.update(m.Tab, func(r *store.TabRecord) bool {
			if !r.Asleep || r.Cwd != rec.Cwd {
				return false
			}
			r.Cwd, r.Repo, r.Worktree, r.StartNote = to.Cwd, to.Repo, to.Worktree, to.StartNote
			return true
		})
	}
	if m.Choice != protocol.OpenInWorktree {
		dir, _ := insteadOf(rec)
		keep(inMainFolder(rec, dir))
		return true
	}
	if _, err := ts.remakeTree(rec, keep); err != nil {
		c.failFor(m.ID, "Can't make the worktree again: ", err)
		return false
	}
	return true
}
