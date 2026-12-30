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
var errUsersToOpen = errors.New("its worktree has gone, so only the user can open it: Tab history asks them where")

// worktreeOf is the git worktree folder cwd is in, when that isn't its repo's
// main folder, nil when it is or cwd is in no repo.
func worktreeOf(cwd string) *store.Worktree {
	top, gitdir := gitDirOf(cwd)
	if filepath.Base(filepath.Dir(gitdir)) != "worktrees" {
		return nil
	}
	w := &store.Worktree{Dir: top}
	if branch := headOf(gitdir); !shortCommit(branch) {
		w.Branch = branch
	}
	return w
}

// keepTree notes in tab id's record the worktree its folder cwd is in, which
// can't be asked once that has gone. One being removed loses its files before
// its folder, so a worktree isn't forgotten while the tab is where it was.
func (ts *Tabs) keepTree(id, cwd string) {
	tree := worktreeOf(cwd)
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
	why, _ := os.ReadFile(filepath.Join(record, "locked"))
	return strings.TrimSpace(string(why)) != "initializing" // what git has there until it's done
}

// making is the worktrees git is making again, whose folders fill up as it goes.
var making struct {
	sync.Mutex
	dirs []string
}

// markMaking has dir be one of those until done is called.
func markMaking(dir string) (done func()) {
	making.Lock()
	defer making.Unlock()
	making.dirs = append(making.dirs, dir)
	return func() {
		making.Lock()
		defer making.Unlock()
		i := slices.Index(making.dirs, dir)
		making.dirs = slices.Delete(making.dirs, i, i+1)
	}
}

// beingMade reports whether path is in one of those.
func beingMade(path string) bool {
	making.Lock()
	defer making.Unlock()
	return slices.ContainsFunc(making.dirs, func(dir string) bool { return under(path, dir) })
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
		c.LookFlagged, c.LookAt = true, time.Now()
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
	if t := s.tabs.Get(id); told || t == nil || t.Record.Claude != nil && t.Record.Claude.Look != "" {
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
		st.said = "Git still has it " + st.on() + ", with what was staged, so the worktree can be made again. Changes that weren't staged won't come back. If you moved it, don't: that breaks the one you moved. Run git worktree repair in that one instead."
	case st.branch == "":
		st.said = "It wasn't on a branch, or InOut doesn't know which, so it can't make the worktree again."
	default:
		if _, err := gitSays(ctx, repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+st.branch); err != nil {
			st.said = "Its branch " + st.branch + " has gone too."
			break
		}
		st.back, st.said = true, "Its branch "+st.branch+" is still there, so the worktree can be made again. What wasn't committed won't come back."
	}
	return st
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
	defer markMaking(w.Dir)()
	lost := "What was committed is there. Anything that wasn't, and files git ignores, are not"
	var err error
	if st.listed {
		err = st.refill()
		lost = "What was committed or staged is there. Other changes, files git ignores and submodules' files are not"
	} else {
		err = runGit(exec.Command("git", "-C", rec.Repo, "worktree", "add", w.Dir, st.branch))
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
	dir := st.dir + "-being-made-" + newID()
	if err := os.Mkdir(dir, 0o777); err != nil {
		return err
	}
	defer os.RemoveAll(dir) // it's only there when this failed
	cmd := exec.Command("git", "checkout-index", "--all")
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "GIT_DIR="+st.record, "GIT_WORK_TREE="+dir)
	if err := runGit(cmd); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+st.record+"\n"), 0o666); err != nil {
		return err
	}
	if _, err := os.Lstat(st.dir); err == nil {
		return errors.New("the folder is back")
	}
	return os.Rename(dir, st.dir) // which refuses one with anything in it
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
	if strings.TrimSpace(tip) != lastAt(st.record) {
		return "Its branch " + st.branch + " has moved on since, and what git has of the worktree hasn't" + cant
	}
	return ""
}

// lastAt is the commit the checkout git keeps in record was last on, by its log
// of that, "" when it has none.
func lastAt(record string) string {
	b, _ := os.ReadFile(filepath.Join(record, "logs", "HEAD"))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if f := strings.Fields(lines[len(lines)-1]); len(f) > 1 {
		return f[1] // after the one it was on before
	}
	return ""
}

// runGit runs cmd, a git command that can take a while. An error is what git
// said.
func runGit(cmd *exec.Cmd) error {
	defer perflog.Ran("git")()
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	late := time.AfterFunc(worktreeWait, func() { cmd.Process.Signal(syscall.SIGTERM) }) // git takes away what add had half made
	err := cmd.Wait()
	switch {
	case !late.Stop():
		return fmt.Errorf("git took longer than %v, so it was stopped", worktreeWait)
	case errors.Is(err, exec.ErrWaitDelay):
		return nil // it's done, and something a hook of theirs started has its output
	case err != nil:
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if said := strings.TrimPrefix(lines[len(lines)-1], "fatal: "); said != "" {
			return errors.New("git says: " + said)
		}
	}
	return err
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
	if t == nil || !s.asksWhere(id) || beingMade(t.Record.Cwd) {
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
