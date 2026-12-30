package server

// This file is a session whose git worktree has gone. Started in the repo's main
// folder instead, it would be on another branch with a conversation that says
// otherwise, and could edit or commit there. So nothing starts it by itself: it
// stays asleep, says why, and the user picks where it opens when they go to it.

import (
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

// treeThere reports whether the worktree at dir is. A folder something else
// left there isn't one: with it inside its repo, git there would mean the main
// checkout.
func treeThere(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil && !beingMade(dir)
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
	listed bool // git still has it down as a worktree
	locked bool
}

// treeNow asks git about w, a worktree of the repo whose main folder is repo.
// last is the branch it was last seen on, for one kept without.
func treeNow(repo string, w store.Worktree, last string) treeState {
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
		case sameplace.Real(dir) == at, i > 0 && !isFolder(dir) && under(at, sameplace.Real(dir)): // or a folder in it, from before it was kept
			st.dir, st.listed, st.locked, st.branch = dir, true, locked, cmp.Or(st.branch, branch)
			continue
		case i == 0:
			st.main = branch
		}
		if branch != "" {
			in[branch] = dir
		}
	}
	st.branch = cmp.Or(st.branch, last)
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
		// Made again, git would forget what it has on the one that's out of reach.
		st.said = "The folder it was in, " + tildePath(up, os.Getenv("HOME")) + ", isn't there either. That can be a disk that isn't connected, so InOut won't make the worktree again."
	case st.branch == "":
		st.said = "InOut doesn't know which branch it was on, so it can't make the worktree again."
	case in[st.branch] != "":
		st.said = "Its branch " + st.branch + " is checked out in " + tildePath(in[st.branch], os.Getenv("HOME")) + ", so it can't have a worktree too."
	default:
		if _, err := gitSays(ctx, repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+st.branch); err != nil {
			st.said = "Its branch " + st.branch + " has gone too."
			break
		}
		st.back, st.said = true, "Its branch "+st.branch+" is still there, so the worktree can be made again."
		if st.listed { // deleted or moved without git, which can't say which
			st.said += " If you moved it, leave this and run git worktree repair in it instead."
		}
	}
	return st
}

// whereGone is what to ask the user about rec, whose folder has gone, dir being
// the one it can open in instead.
func (ts *Tabs) whereGone(rec store.TabRecord, dir string) *goneFolder {
	e := &goneFolder{Tab: rec.ID, Name: tabTitle(rec), Was: rec.Cwd, Dir: dir}
	w, gone := goneTree(rec)
	if gone && rec.Repo != "" && isFolder(rec.Repo) {
		st := treeNow(rec.Repo, w, ts.lastBranch(rec.ID))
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

// lastBranch is the branch tab id was last seen on, "" when it isn't known.
func (ts *Tabs) lastBranch(id string) string {
	ts.mu.Lock()
	f := ts.branchSeen
	ts.mu.Unlock()
	if f == nil {
		return ""
	}
	return f(id)
}

// remakeTree makes the worktree rec was in again, on its own branch, and gives
// rec there with a note of it for its session. Nothing starts in it until keep,
// when it isn't nil, has kept that. Call it with ts.treeMu held.
func (ts *Tabs) remakeTree(rec store.TabRecord, keep func(store.TabRecord)) (store.TabRecord, error) {
	w, gone := goneTree(rec)
	if !gone {
		return rec, nil // another window had it made
	}
	session := rec.Asleep || ts.stranded(rec)
	st := treeNow(rec.Repo, w, ts.lastBranch(rec.ID))
	if !st.back {
		return rec, errors.New(st.said)
	}
	w.Dir = st.dir
	defer markMaking(w.Dir)()
	if st.listed {
		// Git refuses the folder while it has the old one down as there. This
		// takes away no files: git won't remove a worktree with changes in it.
		if err := changeTrees(rec.Repo, "remove", w.Dir); err != nil {
			return rec, err
		}
	}
	if err := changeTrees(rec.Repo, "add", w.Dir, st.branch); err != nil {
		return rec, err
	}
	rec.Worktree = &store.Worktree{Dir: w.Dir, Branch: st.branch}
	if !isFolder(rec.Cwd) {
		rec.Cwd = w.Dir // it was in a folder the branch doesn't have
	}
	if session {
		rec.StartNote = fmt.Sprintf("This session's worktree %s had gone, and InOut has made it again on its branch %s. What was committed is there. Anything that wasn't, and files git ignores, are not, so look before you carry on.", w.Dir, st.branch)
	}
	if keep != nil {
		keep(rec)
	}
	return rec, nil
}

// changeTrees is git worktree with args, in repo. An error is what git said.
func changeTrees(repo string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), worktreeWait)
	defer cancel()
	defer perflog.Ran("git")()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo, "worktree"}, args...)...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) } // git takes away what it had half made
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("git worktree %s took longer than %v, so it was stopped", args[0], worktreeWait)
	case err != nil:
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if said := strings.TrimPrefix(lines[len(lines)-1], "fatal: "); said != "" {
			return errors.New("git says: " + said)
		}
	}
	return err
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
