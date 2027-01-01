package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/AaronMachin/inout/internal/work"
)

// inoutFrom is who InOut's own forum posts come from.
var inoutFrom = work.From{Key: "InOut"}

// wakeLine is the most characters of a post's first line a wake prompt
// carries, "..." included.
const wakeLine = 100

// projectForum is one project's forum as the server holds it: the forum,
// opened once so its lock covers every post to the project, and which posts
// each tab has been given (delivered) or woken for, kept in delivered.json
// in the project's folder so a restart gives no post twice.
type projectForum struct {
	forum *work.Forum
	path  string // delivered.json

	mu    sync.Mutex // guards marks; held while a post's sessions are woken
	marks map[string]*tabMarks

	// heldNext is when a held post may next be due (see wakeForHeld): zero is
	// now. heldReads is how often it has looked, for tests.
	heldNext  time.Time
	heldReads int

	// stopHeld is the tabs with a post that didn't wake them as they were asked
	// to stop (see stopHolds).
	stopHeld map[string]bool

	// offered is when each tab was last offered each correction, by the tab's id
	// and the correction's (see offerFor).
	offered map[[2]string]time.Time
}

// holdForStop reports whether p waits as r was asked to stop, and notes it for
// wakeAfterStop. pf.mu must be held.
func (s *Server) holdForStop(pf *projectForum, r store.TabRecord, p work.Post) bool {
	if !s.stopHolds(r, p) {
		return false
	}
	if pf.stopHeld == nil {
		pf.stopHeld = map[string]bool{}
	}
	pf.stopHeld[r.ID] = true
	return true
}

// wakeAfterStop wakes the sessions in project that a post has waited for, once
// they're no longer asked to stop. It's asked every few seconds, as nothing is
// said when a budget's week ends, and reads no file until then.
func (s *Server) wakeAfterStop(pf *projectForum) {
	pf.mu.Lock()
	defer pf.mu.Unlock()
	for tab := range pf.stopHeld {
		if r, ok := s.tabs.listedRecord(tab); ok && s.stopHolds(r, work.Post{}) {
			continue
		}
		delete(pf.stopHeld, tab)
		go s.wakeWaiting(tab)
	}
}

// tabMarks is the posts one tab has been given, by id, and those held for it,
// given since or not (see later.go).
type tabMarks struct {
	Delivered []string `json:"delivered,omitempty"`
	Woken     []string `json:"woken,omitempty"`
	Held      []string `json:"held,omitempty"`
	// Read is the posts forum_read showed it, or that it was told corrected one,
	// that it wasn't given. They count only for corrections (see corrected.go).
	Read []string `json:"read,omitempty"`
	// Was is the ids the tab had before it was closed and reopened, which posts
	// made until then name it by when it has no key.
	Was []string `json:"was,omitempty"`
}

// forumFor is project's forum, opened the first time it is asked for.
func (s *Server) forumFor(project string) (*projectForum, error) {
	if project == "" {
		return nil, fmt.Errorf("no project given")
	}
	s.forumMu.Lock()
	defer s.forumMu.Unlock()
	if pf := s.forums[project]; pf != nil {
		return pf, nil
	}
	dir := paths.ProjectDir(project)
	f, err := work.OpenForum(dir)
	if err != nil {
		return nil, err
	}
	pf := &projectForum{forum: f, path: filepath.Join(dir, "delivered.json"), marks: map[string]*tabMarks{}}
	data, err := os.ReadFile(pf.path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &pf.marks); err != nil {
			log.Printf("server: %s can't be read, so posts may be given again: %v", pf.path, err)
			pf.marks = map[string]*tabMarks{}
		}
	case !os.IsNotExist(err):
		return nil, err
	}
	s.forums[project] = pf
	return pf, nil
}

// postToForum appends p to project's forum and then wakes each stopped
// session it names (see wake). The project's first post opens its forum
// tab. It returns the post as written, with its id.
func (s *Server) postToForum(project string, p work.Post) (work.Post, error) {
	posted, err := s.addPost(project, p, "")
	if err == nil {
		s.wake(project, posted)
	}
	return posted, err
}

// addPost is postToForum waking nobody now. quiet is a tab that isn't to be
// woken for it later either, "" for none: it has it with its next prompt.
func (s *Server) addPost(project string, p work.Post, quiet string) (work.Post, error) {
	pf, err := s.forumFor(project)
	if err != nil {
		return work.Post{}, err
	}
	pf.mu.Lock() // so nobody finds the post before its mark
	posted, err := pf.forum.Post(p, s.now())
	if err == nil && quiet != "" {
		pf.markWoken(quiet, posted.ID)
	}
	pf.mu.Unlock()
	if err != nil {
		return work.Post{}, err
	}
	if s.work != nil {
		// A post is activity in its project (a project that has gone has
		// no clock to keep).
		_ = s.work.Touch(project, s.now())
	}
	if s.refreshForumFacts(project) {
		s.resendTabs()
	}
	if posted.ID == "p1" || s.forumTabFailedFor(project) {
		// The project's first post, or a later one when the tab couldn't
		// be opened for an earlier post.
		s.openForumFor(project)
	}
	return posted, nil
}

// sayStopped tells project's main agent, in the forum, that session r of
// theirs stopped on an error: once for each prompt, as turns Claude starts
// itself can go on failing the same way. At a usage limit the main agent has
// reached it too, so it isn't woken: it has the post with its next prompt.
func (s *Server) sayStopped(r store.TabRecord) {
	main := s.mainOf(r.ProjectID)
	if main == "" {
		return // nobody to tell
	}
	why, prompt := stoppedWhy(r), time.Time{}
	if r.Claude != nil {
		prompt = r.Claude.PromptAt
	}
	if r.Said != nil {
		prompt = r.Said.Since // it doesn't say when it was given a prompt
	}
	s.wakeMu.Lock()
	last, said := s.saidStopped[r.ID]
	if s.saidStopped == nil {
		s.saidStopped = map[string]time.Time{}
	}
	s.saidStopped[r.ID] = prompt
	s.wakeMu.Unlock()
	if said && last.Equal(prompt) {
		return
	}
	limit := strings.HasPrefix(why, claude.UsageLimit)
	who := claude.OneLine(r.Name)
	if !strings.HasPrefix(who, r.Key) {
		who = r.Key + " " + who
	}
	text := fmt.Sprintf("%s stopped part way through: %s. ", who, why)
	if atLimit(r) {
		text += "It should carry on by itself when the limit lifts. If it's still stopped ten minutes after, "
	} else if limit {
		text += "Once the limit is over, "
	} else {
		text += "Look at it with read_tab, and if nothing there needs the user, "
	}
	text += fmt.Sprintf("start it again with send_to_tab id %s, text \"carry on\", enter. If it stops the same way again, tell the user rather than starting it again.", r.ID)
	post, err := work.Post{From: inoutFrom, Kind: "status", Text: text, Affects: []string{"main"}}, error(nil)
	if limit {
		_, err = s.addPost(r.ProjectID, post, main)
	} else {
		_, err = s.postToForum(r.ProjectID, post)
	}
	if err != nil {
		log.Printf("server: couldn't say in %s that tab %s stopped: %v", r.ProjectID, r.ID, err)
	}
}

// wake types a prompt into each session in project that p names and that
// mayWake allows, and posts "woke <key>" (or its title, with no key) for each. A session it doesn't
// wake gets p through the hook (pendingPosts), or when A stops looking at
// it (wakeWaiting). One with nothing to do about p now isn't woken for it
// (see later.go).
func (s *Server) wake(project string, p work.Post) {
	pf, err := s.forumFor(project)
	if err != nil {
		log.Printf("server: can't wake anyone for %s in %s: %v", p.ID, project, err)
		return
	}
	var posts []work.Post // for what p replies to
	if len(p.Later) > 0 && p.ReplyTo != "" {
		if posts, err = pf.forum.Read("", ""); err != nil {
			log.Printf("server: can't read the forum of %s, so %s waits for nobody: %v", project, p.ID, err)
			p.Later = nil
		}
	}
	pf.mu.Lock()
	records := projectRecords(s.tabs.List(), project)
	var woken []store.TabRecord
	held := false
	for _, r := range records {
		newest := newestOnWorkstream(records, r.Key)
		if !p.Names(r.ID, r.Key, newest) {
			continue
		}
		if canHold(posts, r, p, newest) {
			m := pf.marksOf(r.ID)
			m.Held = append(m.Held, p.ID)
			held = true
			pf.lookBy(s.dueAt(r, p))
			continue
		}
		if s.claimWake(pf, r, p) {
			woken = append(woken, r)
		}
	}
	if held {
		pf.save()
	}
	pf.mu.Unlock()
	for _, r := range woken {
		s.typeWake(pf, r, p)
	}
}

// wakeWaiting wakes tab, once A has stopped looking at it or its Claude
// has stopped, for the oldest post naming it that it hasn't been given: a
// post that waited because a window held the tab, or because it was
// working and its turn ended before a hook gave it the post. The rest
// reach it through the hook once it starts.
func (s *Server) wakeWaiting(tab string) {
	t := s.tabs.Get(tab)
	if t == nil || t.Record.ProjectID == "" {
		return
	}
	project := t.Record.ProjectID
	pf, err := s.forumFor(project)
	if err != nil {
		return
	}
	posts, err := pf.forum.Read("", "")
	if err != nil {
		log.Printf("server: can't read the forum for tab %s: %v", tab, err)
		return
	}
	pf.mu.Lock()
	records := projectRecords(s.tabs.List(), project)
	i := slices.IndexFunc(records, func(r store.TabRecord) bool { return r.ID == tab })
	if i < 0 {
		pf.mu.Unlock()
		return
	}
	r := records[i]
	newest := newestOnWorkstream(records, r.Key)
	for _, p := range posts {
		if p.From.Tab == tab || pf.has(tab, p.ID, false) || pf.has(tab, p.ID, true) || !pf.isFor(r, p, newest) {
			continue
		}
		named := pf.names(r, p, newest || pf.heldFor(tab, p.ID))
		if !named && (r.Key == "" || slices.Contains(p.Affects, "all")) || s.pastFor(r, p, named) {
			continue // to all, which isn't worth a turn, or old
		}
		if pf.heldFor(tab, p.ID) && s.heldStill(r, p) {
			if at := s.dueAt(r, p); s.now().Before(at) {
				pf.lookBy(at)
			}
			continue
		}
		if s.holdForStop(pf, r, p) {
			continue // one from the user may come after it
		}
		claimed := s.claimWake(pf, r, p)
		pf.mu.Unlock()
		if claimed {
			s.typeWake(pf, r, p)
		}
		return
	}
	pf.mu.Unlock()
}

// claimWake asks mayWake whether r may be woken for p and, when it may,
// marks it woken and starting, so nothing else wakes it meanwhile. A main
// agent that has just stopped is given the card waiting for it first. pf.mu
// must be held. The caller then types the prompt with typeWake, with no
// lock held.
func (s *Server) claimWake(pf *projectForum, r store.TabRecord, p work.Post) bool {
	facts := s.wakeFactsOf(r.ID)
	facts.Held = s.heldByWindow(r.ID)
	facts.Woken = pf.has(r.ID, p.ID, true) || pf.has(r.ID, p.ID, false)
	if facts.Sleeping || r.Waking || mayWake(r, p, r.ProjectID, facts) != nil || s.holdForStop(pf, r, p) {
		return false
	}
	if r.Asleep {
		s.wakeAsleep(r.ID) // awoken looks for the post again once it is up
		return false
	}
	if t := s.tabs.Get(r.ID); t != nil && boxHeld(t) {
		if t.Record.Kind == agentKind || claudeAtPrompt(t) { // a suspended one would be looked at for ever
			s.lookLater(r.ID)
		}
		return false
	}
	if s.cardFirst(r) || !s.claimStart(r.ID) {
		return false
	}
	pf.markWoken(r.ID, p.ID)
	return true
}

// lookAgain is how long after finding a Claude whose turn is over not at an
// open, empty prompt box the server looks whether it is. A var
// so tests can shorten it.
var lookAgain = 5 * time.Second

// typeWake types the prompt for p into r, claimed by claimWake, and says
// so in the forum. It looks again just before typing, on the tab's input
// goroutine: if a window has come to hold the tab, A has started typing
// in it, or its Claude is in a turn (something else started it) or
// doesn't have the terminal (Ctrl+Z gave it to the shell),
// nothing is typed and the claim is let go, so the post waits for the
// hook, and a card that waited because of the claim is sent. A window that
// held the tab may have let go of it while the claim still stood, so that is
// looked at again at once, and a prompt box that isn't open and empty after
// a while (lookLater). No other reason is, or a suspended Claude that is
// done would be tried for ever.
func (s *Server) typeWake(pf *projectForum, r store.TabRecord, p work.Post) {
	text := wakeText(p)
	release := func() {
		pf.mu.Lock()
		pf.unmarkWoken(r.ID, p.ID)
		pf.mu.Unlock()
		s.setWakeFact(r.ID, func(f *wakeFacts) { f.Starting = false })
		go s.sendHeld(r.ID)
	}
	queued := s.input(r.ID, "a forum wake", func(in *tabInput) {
		s.tabs.readSignal(r.ID)
		t := s.tabs.Get(r.ID)
		if t == nil || !takesWake(t) || s.wakeFactsOf(r.ID).Draft || !s.up(r.ID) {
			release()
			return
		}
		if s.heldByWindow(r.ID) {
			release()
			s.letGo([]string{r.ID})
			return
		}
		if boxHeld(t) {
			release()
			s.lookLater(r.ID)
			return
		}
		in.withTerm(s, func(tm *term.Term) {
			s.tabs.typedByInOut(r.ID, text)
			tm.Paste(text)
			s.tabs.entered(r.ID)
			tm.SendKey(uv.Key{Code: uv.KeyEnter})
		})
		posted, err := pf.forum.Post(work.Post{From: inoutFrom, Kind: "note", Text: "woke " + sessionName(r)}, s.now())
		if err != nil {
			log.Printf("server: woke %s for %s but couldn't say so in the forum: %v", sessionName(r), p.ID, err)
			return
		}
		// In the history like any forum post, InOut's own included.
		s.recordIn(r.ProjectID, protocol.NotifyForum, "", posted.Kind+": "+firstLineOf(posted.Text), "")
	})
	if !queued {
		release()
	}
}

// boxHeld reports whether tab's Claude, its turn over, has anything but its
// empty prompt box up: work in the background can ask a permission at any
// time, and A can have a menu open, either of which Enter would answer, and
// what is typed in the box would go with what InOut types. So would what a
// key A has just pressed brings up (an old prompt, a menu), which Claude
// takes a moment to draw.
func boxHeld(tab *Tab) bool {
	return time.Since(tab.Keyed) < drawWait || typingHeld(tab, false) != nil
}

// lookLater has tab given what waits for it after lookAgain, as no hook says
// that a question or a menu has gone. One look at a time is enough.
func (s *Server) lookLater(tab string) {
	first := false
	s.setWakeFact(tab, func(f *wakeFacts) { first, f.Looking = !f.Looking, true })
	if !first {
		return
	}
	go func() {
		select {
		case <-time.After(lookAgain):
			s.setWakeFact(tab, func(f *wakeFacts) { f.Looking = false })
			s.stopped(tab)
		case <-s.done:
		}
	}()
}

// wakeFactsOf is what the server keeps in memory about tab for waking:
// whether A left something unsent in it, and whether a wake is on its way.
func (s *Server) wakeFactsOf(tab string) wakeFacts {
	s.wakeMu.Lock()
	f := s.wakeState[tab]
	s.wakeMu.Unlock()
	if t := s.tabs.Get(tab); t != nil {
		f.Draft = t.Record.Draft // kept there, over a server swap
		f.Starting = f.Starting && f.StartedAt.Equal(finishedAt(t.Record, f))
	}
	f.Sleeping = f.Sleeping || s.tabs.wasLeftHalf(tab) // by the server before
	return f
}

// setWakeFact changes what wakeFactsOf says about tab.
func (s *Server) setWakeFact(tab string, change func(*wakeFacts)) {
	s.wakeMu.Lock()
	defer s.wakeMu.Unlock()
	f := s.wakeState[tab]
	change(&f)
	if !f.Starting {
		f.StartedAt = time.Time{}
	}
	if f == (wakeFacts{}) {
		delete(s.wakeState, tab)
	} else {
		s.wakeState[tab] = f
	}
}

// claimStart marks tab as starting on something about to be typed into it,
// and reports false when it already was: a wake and a card are never both
// typed for one stop.
func (s *Server) claimStart(tab string) bool {
	t := s.tabs.Get(tab)
	if t == nil || s.answering(t.Record) { // it's given what waits after that
		return false
	}
	claimed := false
	s.setWakeFact(tab, func(f *wakeFacts) {
		stop := finishedAt(t.Record, *f)
		claimed = !(f.Starting && f.StartedAt.Equal(stop)) && !f.Sleeping
		if claimed {
			f.Starting, f.StartedAt = true, stop
		}
	})
	return claimed
}

// keyTyped notes a key A typed into tab: Enter (with no modifier) or
// ctrl+c leaves its prompt empty, while any other enter may have sent it or
// only started a new line, which the next prompt tells (claudeMoved); a key
// that types text leaves a draft. While its Claude is waiting on A each only
// answers what it asked (a permission prompt's "2", say), and changes nothing
// about what was half typed under the question.
func (s *Server) keyTyped(tab string, k uv.Key) {
	mod := k.Mod &^ (uv.ModCapsLock | uv.ModNumLock)
	ownEditor := k.Code == 'g' && mod == uv.ModCtrl
	if ownEditor {
		s.ownEditorKey(tab)
	}
	enter, stop := k.Code == uv.KeyEnter || k.Code == uv.KeyKpEnter, k.Code == 'c' && mod == uv.ModCtrl
	if enter && mod == 0 {
		if t := s.tabs.Get(tab); t != nil && t.Term != nil && t.Record.Claude != nil && t.Record.Claude.PID > 0 && !proc.Alive(t.Record.Claude.PID) {
			s.tabs.endGone(tab, t.Record.Claude.PID, t.Record.Claude.PID == t.Term.ProgramPID()) // before this line, which is the user's
		}
		if t := s.tabs.Get(tab); t != nil && t.Record.Sent && entersOwn(t) {
			s.tabs.sent(tab, false)
		}
		s.tabs.entered(tab)
		s.enterAnswers(tab)
	}
	if enter {
		s.finishEnter(tab)
	}
	asks := false
	if t := s.tabs.Get(tab); t != nil {
		does := doing(t.Record)
		asks = does != nil && does.State == claude.NeedsYou
	}
	if asks && (enter || stop || k.Text != "") {
		return
	}
	switch {
	case enter && mod == 0, stop:
		s.drafting(tab, false)
	case enter:
		s.setWakeFact(tab, func(f *wakeFacts) { f.Entered = true })
	case k.Text != "":
		s.drafting(tab, true)
	case recalls(k.Code, mod), ownEditor:
		t := s.tabs.Get(tab)
		if t == nil {
			return
		}
		// Either can put something of A's where a session left its own text. Of
		// another agent's box InOut sees only the keys, as of a shell's.
		if t.Record.DraftLeft || !ownEditor && (t.Record.Kind == "shell" && t.Record.Claude == nil || t.Record.Kind == agentKind && !asks) {
			s.drafting(tab, true)
		}
	}
}

// entersOwn is whether an enter A presses in t sends a command of theirs, and
// doesn't only answer or wait out a line a session sent: there's something of
// theirs to send, and a shell is what takes it, the tab's own or one begun in it.
func entersOwn(t *Tab) bool {
	if !t.Record.Draft {
		return false
	}
	if !hasShell(t.Record.Argv) || shellAtPrompt(t.Record, t.Term) {
		return true
	}
	if t.Record.Claude == nil && t.Record.SentBy == t.Record.ID && t.Record.Placed.ByUser() {
		// A Claude's that has ended, so whatever is in front (tmux, say) isn't it. After
		// one an agent started, it can be the rest of that agent's line.
		return true
	}
	if t.Term == nil {
		return false
	}
	front := proc.Args(proc.Front(t.Term.ProgramPID()))
	return len(front) > 0 && hasShell(append([]string{strings.TrimPrefix(front[0], "-")}, front[1:]...))
}

// recalls reports whether a key brings back an earlier command at a shell's
// prompt, which is then there unsent though nothing was typed.
func recalls(code rune, mod uv.KeyMod) bool {
	return code == uv.KeyUp && mod == 0 || mod == uv.ModCtrl && (code == 'p' || code == 'r' || code == 'y')
}

// drafting says whether tab holds something A typed and didn't send.
func (s *Server) drafting(tab string, on bool) {
	s.setWakeFact(tab, func(f *wakeFacts) { f.Entered = false })
	s.tabs.setDraft(tab, on)
}

// claudeMoved is told of every hook a tab's Claude sends, with its state
// before (was) and after (now). A prompt sent means nothing A typed is left
// unsent, if an enter came after it: with none the prompt is one that was
// queued, and the words typed since are still there. A answering what it
// asked doesn't: text A typed before the prompt may still be waiting under
// it. Any change of state but to done means what was typed to start it has
// been taken up, as does a prompt; one to done may come after a wake has
// already claimed that stop. A Claude whose turn is now over is given what
// waited for it (stopped), away from the hook's goroutine. One with work in
// the background stays working through every turn, so its Stop says that, or
// no hook at all (see checkTurns), as does one found at rest (findClaudes).
func (s *Server) claudeMoved(tab string, e claude.Event, was, now claude.State) {
	stateChanged := was != now
	t := s.tabs.Get(tab)
	idle := now != claude.Done && t != nil && t.Record.Claude != nil && t.Record.Claude.TurnOver()
	ended := idle && (stateChanged || e.Name == "Stop" || e.Name == "")
	if e.Name != "UserPromptSubmit" && !stateChanged && !ended {
		return
	}
	if e.Name == "UserPromptSubmit" {
		if s.wakeFactsOf(tab).Entered {
			s.drafting(tab, false)
		}
		s.tabs.update(tab, func(r *store.TabRecord) bool {
			changed := r.Replacing != "" || r.Waking // it is up, and in use
			r.Replacing, r.Waking = "", false
			return changed
		})
	}
	s.setWakeFact(tab, func(f *wakeFacts) {
		if stateChanged && now != claude.Done || e.Name == "UserPromptSubmit" {
			f.Starting = false
		}
	})
	if stateChanged && now == claude.Done || ended {
		go s.stopped(tab)
	}
}

// stopped gives tab, whose Claude has finished its turn, what waited for
// that: for a project's main agent the card that has waited longest, whether
// or not a window shows it, as A asked for it to go. With no card typed, and
// no window holding the tab, it is woken for a post that came while it
// worked and that no hook gave it.
func (s *Server) stopped(tab string) {
	if s.finishType(tab) {
		return // that turn comes first
	}
	s.carrySoon(tab)
	s.sendHeld(tab)
	if !s.heldByWindow(tab) {
		s.wakeWaiting(tab)
	}
}

// stoppedShowing is told the tabs a window has stopped showing, base being
// the one under them, and lets go of them.
func (s *Server) stoppedShowing(ids []string, base string) {
	if len(ids) == 0 {
		return
	}
	s.harnessLeft(ids, base)
	s.letGo(ids)
}

// letGo is told the tabs a window has let go of (see heldByWindow). Each that
// no window holds now (a float's owner included) is woken for a post that
// waited for it, away from the caller's goroutine.
func (s *Server) letGo(ids []string) {
	if len(ids) == 0 {
		return
	}
	go func() {
		seen := map[string]bool{}
		for _, id := range ids {
			for _, tab := range []string{id, s.lookTab(id)} {
				if seen[tab] {
					continue
				}
				seen[tab] = true
				if !s.heldByWindow(tab) {
					s.wakeWaiting(tab)
				}
			}
		}
	}()
}

// pendingPosts is the posts in tab's project that name it, or all, made
// since the tab was, and not given to it yet, oldest first. They are
// marked as given. Its own posts are never its to be given.
func (s *Server) pendingPosts(tab string) []work.Post {
	out := s.unseenPosts(tab)
	var ids []string
	for _, p := range out {
		ids = append(ids, p.ID)
	}
	s.markDelivered(tab, ids)
	return out
}

// unseenPosts is pendingPosts without marking: a post stays on offer until
// markDelivered says the tab was given it.
func (s *Server) unseenPosts(tab string) []work.Post {
	posts, err := s.readUnseen(tab)
	if err != nil {
		log.Printf("server: can't read the forum for tab %s: %v", tab, err)
	}
	return posts
}

// readUnseen is unseenPosts, saying when the forum can't be read.
func (s *Server) readUnseen(tab string) ([]work.Post, error) {
	t := s.tabs.Get(tab)
	if t == nil || t.Record.ProjectID == "" || t.Record.Kind == "forum" || t.Record.Kind == "board" || t.Record.Kind == "notes" {
		return nil, nil // the forum tab shows every post itself, and the other two read none
	}
	rec := t.Record
	pf, err := s.forumFor(rec.ProjectID)
	if err != nil {
		return nil, err
	}
	posts, err := pf.forum.Read("", "")
	if err != nil {
		return nil, err
	}
	pf.mu.Lock()
	defer pf.mu.Unlock()
	records := projectRecords(s.tabs.List(), rec.ProjectID)
	newest := newestOnWorkstream(records, rec.Key)
	var out []work.Post
	for _, p := range posts {
		if p.From.Tab != tab && !pf.has(tab, p.ID, false) && pf.isFor(rec, p, newest) {
			out = append(out, p)
		}
	}
	return out, nil
}

// markDelivered records that tab was given the posts with ids.
func (s *Server) markDelivered(tab string, ids []string) {
	t := s.tabs.Get(tab)
	if t == nil || t.Record.ProjectID == "" || len(ids) == 0 {
		return
	}
	pf, err := s.forumFor(t.Record.ProjectID)
	if err != nil {
		return
	}
	pf.mu.Lock()
	defer pf.mu.Unlock()
	m := pf.marksOf(tab)
	for _, id := range ids {
		if !slices.Contains(m.Delivered, id) {
			m.Delivered = append(m.Delivered, id)
		}
	}
	pf.save()
}

// has is whether tab was woken for post (woken) or given it at all. pf.mu
// must be held.
func (pf *projectForum) has(tab, post string, woken bool) bool {
	m := pf.marks[tab]
	if m == nil {
		return false
	}
	if woken {
		return slices.Contains(m.Woken, post)
	}
	return slices.Contains(m.Delivered, post)
}

// markWoken records that tab was woken for post. It isn't given it yet: the
// hook of the prompt that wakes it does that. pf.mu must be held.
func (pf *projectForum) markWoken(tab, post string) {
	m := pf.marksOf(tab)
	if !slices.Contains(m.Woken, post) {
		m.Woken = append(m.Woken, post)
	}
	pf.save()
}

// unmarkWoken takes back markWoken: nothing was typed after all. A hook that
// gave tab the post meanwhile still counts. pf.mu must be held.
func (pf *projectForum) unmarkWoken(tab, post string) {
	m := pf.marksOf(tab)
	m.Woken = slices.DeleteFunc(m.Woken, func(id string) bool { return id == post })
	pf.save()
}

// marksOf is tab's marks, made if it has none. pf.mu must be held.
func (pf *projectForum) marksOf(tab string) *tabMarks {
	m := pf.marks[tab]
	if m == nil {
		m = &tabMarks{}
		pf.marks[tab] = m
	}
	return m
}

// save writes the marks to delivered.json. pf.mu must be held. A save that
// fails is logged: the marks still hold until the server restarts.
func (pf *projectForum) save() {
	data, err := json.Marshal(pf.marks)
	if err == nil {
		err = store.WriteFile(pf.path, data)
	}
	if err != nil {
		log.Printf("server: can't save %s: %v", pf.path, err)
	}
}

// wakeText is the prompt typed into a session to wake it for p: who wrote it,
// its kind and first line. The prompt's hook gives Claude the whole post, as
// a call to read it costs a session with a long conversation far more than
// the post does; how to read it is there for when the hook couldn't.
func wakeText(p work.Post) string {
	from := p.From.Name()
	if from == "A" {
		from = "the user" // the key their posts are stored under
	}
	from, kind := typedLine(from), typedLine(p.Kind)
	first, _, _ := strings.Cut(strings.TrimSpace(p.Text), "\n")
	hidden := 0
	if !p.From.Users() {
		first, hidden = unseen.Text(first)
	}
	first = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) { // one could end the paste, and the next press Enter
			return ' '
		}
		return r
	}, first)
	first = strings.TrimRight(strings.TrimSpace(first), ".")
	end := "."
	if r := []rune(first); len(r) > wakeLine {
		first = strings.TrimSpace(string(r[:wakeLine-3])) + "..."
		end = ""
	} else if strings.HasSuffix(first, "?") || strings.HasSuffix(first, "!") {
		end = ""
	}
	return fmt.Sprintf("New forum post for you from %s, %s: %s%s The post comes with this message, so carry on from it. If it isn't there, read it with %s.", from, kind, first+unseen.Note(hidden), end, work.ReadFrom(p.ID))
}

// typedLine is others' words on one line, for InOut to type into a session: no
// character of theirs can press a key there, and what doesn't show is taken out
// and said to be.
func typedLine(text string) string {
	text, hidden := unseen.Text(text)
	return claude.OneLineWhole(text) + unseen.Note(hidden)
}

// usersLine and usersWhole are typedLine and typedWhole for the user's own words,
// which lose only what could press a key: control characters, and codes that move the
// cursor or colour what's after them. Those have no words in them, and the words in
// any other code stay.
func usersLine(text string) string {
	var out []string
	for _, l := range strings.Split(usersWhole(text), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, " ")
}

func usersWhole(text string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t' || r == '\r':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, strings.ReplaceAll(unseen.Wordless.ReplaceAllString(text, ""), "\r\n", "\n")))
}

// typedWhole is typedLine with all of it and its line breaks.
func typedWhole(text string) string {
	text, hidden := unseen.Text(text)
	return unseen.With(claude.Lines(text, math.MaxInt), hidden)
}

// projectRecords is the records of the tabs in project.
func projectRecords(tabs []*Tab, project string) []store.TabRecord {
	var out []store.TabRecord
	for _, tab := range tabs {
		if tab.Record.ProjectID == project {
			out = append(out, tab.Record)
		}
	}
	return out
}

// isFor reports whether p is one for session r to be given: held for it, or
// made since it was and naming it. newest is whether r is the newest on its
// workstream now, which it needn't be still for what was held for it. pf.mu
// must be held.
func (pf *projectForum) isFor(r store.TabRecord, p work.Post, newest bool) bool {
	if pf.heldFor(r.ID, p.ID) {
		return true
	}
	if p.At < r.Created {
		return false
	}
	return slices.Contains(p.Affects, "all") || pf.names(r, p, newest)
}

// names is whether p names r, by an id it had before it was reopened too. pf.mu
// must be held.
func (pf *projectForum) names(r store.TabRecord, p work.Post, newest bool) bool {
	m := pf.marks[r.ID]
	return p.Names(r.ID, r.Key, newest) || m != nil && slices.ContainsFunc(m.Was, func(id string) bool { return slices.Contains(p.Tabs, id) })
}

// newestOnWorkstream is whether key, a session such as "1B2", is the newest
// open session on its workstream ("1B") among records: no other has the
// same workstream and a higher number. A key that isn't a session is
// never newest.
func newestOnWorkstream(records []store.TabRecord, key string) bool {
	ws, n, ok := splitSession(key)
	if !ok {
		return false
	}
	for _, r := range records {
		if ows, on, ok := splitSession(r.Key); ok && ows == ws && on > n {
			return false
		}
	}
	return true
}

// splitSession splits a session key such as "1B2" into its workstream
// ("1B") and number (2). ok is false for a key not ending in digits after
// a workstream that ends in a letter.
func splitSession(key string) (string, int, bool) {
	i := len(key)
	for i > 0 && key[i-1] >= '0' && key[i-1] <= '9' {
		i--
	}
	if i == 0 || i == len(key) {
		return "", 0, false
	}
	n, err := strconv.Atoi(key[i:])
	if err != nil {
		return "", 0, false
	}
	return key[:i], n, true
}

// shownInWindow is whether any window shows tab id (a float included), or
// a float over it: a float over another tab doesn't show its owner. A harness a
// window was just told to drop down counts. A window whose own page covers its
// tabs (Covered) shows none of them, and one with a float over the page only
// the float's (Hidden).
func (s *Server) shownInWindow(id string) bool {
	return s.inAWindow(id, (*client).inViewLocked)
}

// heldByWindow is whether a window keeps tab id from being typed into by a
// wake: it shows the tab as shownInWindow means it, and not just as a pane
// without the keys, where A sees it but isn't about to type.
func (s *Server) heldByWindow(id string) bool {
	return s.inAWindow(id, (*client).heldLocked)
}

// inAWindow is whether tab id is one of a window's tabs, as tabs gives them
// with the window's mu held, or under one that is a float.
func (s *Server) inAWindow(id string, tabs func(*client) []string) bool {
	for _, c := range s.usersWindows() {
		c.mu.Lock()
		shown := tabs(c)
		if c.dropping != "" {
			shown = append(shown, c.dropping)
		}
		base, hidden := c.base, c.hidden
		c.mu.Unlock()
		for _, v := range shown {
			if v == id || !hidden[id] && s.onTab(v, base) == id {
				return true
			}
		}
	}
	return false
}

// forumState is a project's forum as a tabs message says it: its latest
// post, how many posts it has and which are for reading, with the file's time and size when they
// were read, so the file is read again only when either changes.
type forumState struct {
	latest *protocol.ForumPost
	count  int
	// finished is its last status posts in a line each, newest first.
	finished []protocol.Finished
	real     []realPost // all but InOut's own "woke" notes, oldest first
	mod      time.Time
	size     int64
}

// realPost is a post that is for reading: where it is among all the posts,
// from 0, its id and when it was made.
type realPost struct {
	at   int
	id   string
	made int64
}

// unseen is the posts for reading after the first seen of all the posts.
func (f forumState) unseen(seen int) []realPost {
	i := sort.Search(len(f.real), func(i int) bool { return f.real[i].at >= seen })
	return f.real[i:]
}

// forumFile is the file project's forum is kept in (see work.OpenForum).
func forumFile(project string) string {
	return filepath.Join(paths.ProjectDir(project), "forum.jsonl")
}

// forumFacts is p's latest forum post and how many are new to A, as last read
// by refreshForumFacts: nil and 0 for a forum with none, or not read yet. It
// does no I/O, so a tabs message can ask for it.
func (s *Server) forumFacts(p work.Project) (*protocol.ForumPost, int) {
	st := s.forumStateOf(p.ID)
	return st.latest, len(st.unseen(p.ForumSeen))
}

func (s *Server) forumStateOf(project string) forumState {
	s.factsMu.Lock()
	defer s.factsMu.Unlock()
	return s.forumState[project]
}

// forumWaited is how long the first new post has to have waited for A to have
// been away. A forum on show has its posts marked as seen as they come.
const forumWaited = 10 * time.Second

// forumNewFrom is the id of the first post of p's forum that is new to A, or
// was when they last came to it: "" for none. It stays while they read, and
// as posts come under their eyes, until some have waited for them.
func (s *Server) forumNewFrom(p work.Project) string {
	new := s.forumStateOf(p.ID).unseen(p.ForumSeen)
	if len(new) > 0 && (p.ForumNewFrom == "" || s.clock().Sub(time.Unix(new[0].made, 0)) >= forumWaited) {
		return new[0].id
	}
	return p.ForumNewFrom
}

// refreshForumFacts reads project's forum again when its file's time or
// size has changed (a post from another process, say), and reports whether
// its latest post or count is now different.
func (s *Server) refreshForumFacts(project string) bool {
	pf, err := s.forumFor(project)
	if err != nil {
		return false
	}
	var next forumState
	switch fi, err := os.Stat(forumFile(project)); {
	case err == nil:
		next.mod, next.size = fi.ModTime(), fi.Size()
	case !os.IsNotExist(err):
		return false
	}
	s.factsMu.Lock()
	old, known := s.forumState[project]
	s.factsMu.Unlock()
	if known && old.mod.Equal(next.mod) && old.size == next.size {
		return false
	}
	posts, err := pf.forum.Read("", "")
	if err != nil {
		log.Printf("server: can't read the forum of %s for its latest post: %v", project, err)
		return false
	}
	next.count = len(posts)
	for i, p := range posts {
		if !p.Woke() {
			next.real = append(next.real, realPost{i, p.ID, p.At})
		}
	}
	for _, p := range slices.Backward(posts) {
		if p.Kind == "status" && len(next.finished) < maxFinished {
			next.finished = append(next.finished, protocol.Finished{Text: p.Headline(), At: p.At})
		}
	}
	if n := len(next.real); n > 0 {
		p := posts[next.real[n-1].at]
		last := forumPostInfo(p)
		last.Text = p.Headline()
		next.latest = &last
	}
	s.factsMu.Lock()
	s.forumState[project] = next
	s.factsMu.Unlock()
	return old.count != next.count || (old.latest == nil) != (next.latest == nil) ||
		(old.latest != nil && old.latest.ID != next.latest.ID)
}

// watchForums checks every infoEvery that each open project's forum file
// and board file haven't changed under it (it watches boards as well as
// forums), and sends the windows the tab list when a project's latest post
// or count, or its to do or doing count, has. It also notes each project's
// repo for the boards, sees that a repo has one board tab, and tells the
// windows of settings that changed, theirs and each project's own, and has the
// theme follow its files and the computer, and wakes sessions for posts that
// have waited long enough. It stops with the server.
func (s *Server) watchForums() {
	if !s.begin() {
		return
	}
	defer s.wg.Done()
	tick := time.NewTicker(infoEvery)
	defer tick.Stop()
	for {
		changed := false
		for _, p := range s.projects() {
			if !p.Archived && s.refreshForumFacts(p.ID) {
				changed = true
			}
			if !p.Archived && s.refreshBoardFacts(p.ID, false) {
				changed = true
			}
			if !p.Archived {
				s.wakeForHeld(p.ID)
			}
		}
		if changed {
			s.resendTabs()
		}
		s.checkSettings()
		s.checkThemes()
		if s.computerDue() {
			s.goAskComputer()
		}
		s.checkProjectSettings()
		s.boardRepos(s.projects()) // while the tabs that say are open
		s.tidyBoardTabs()
		select {
		case <-s.done:
			return
		case <-tick.C:
		}
	}
}

// markForumSeen records that A has seen every post now in project's forum,
// and tells the windows, which show how many are new.
func (s *Server) markForumSeen(project string) error {
	if s.work == nil {
		return errors.New("projects aren't loaded")
	}
	s.refreshForumFacts(project)
	count := s.forumStateOf(project).count
	p, ok := s.work.Get(project)
	if !ok {
		return fmt.Errorf("no project %q", project)
	}
	if p.ForumSeen == count {
		return nil
	}
	if err := s.work.SetForumLook(project, count, s.forumNewFrom(p)); err != nil {
		return err
	}
	s.resendTabs()
	return nil
}

// forumAllCap is the most posts a forum-all reply has.
var forumAllCap = 2000

// allForumPosts is every post in the forum of every project that isn't
// archived, newest first (for the same time, the later post), at most
// forumAllCap. A forum that won't read has none.
func (s *Server) allForumPosts() []protocol.ProjectPost {
	var out []protocol.ProjectPost
	for _, p := range s.projects() {
		if p.Archived {
			continue
		}
		pf, err := s.forumFor(p.ID)
		if err != nil {
			continue
		}
		posts, _ := pf.forum.Read("", "")
		for _, post := range posts {
			out = append(out, protocol.ProjectPost{Project: p.ID, Post: forumPostInfo(post)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Post, out[j].Post
		if a.At != b.At {
			return a.At > b.At
		}
		return postNumber(a.ID) > postNumber(b.ID)
	})
	if len(out) > forumAllCap {
		out = out[:forumAllCap]
	}
	return out
}

// postNumber is the number in a post id ("p12" is 12), 0 for none.
func postNumber(id string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(id, "p"))
	return n
}

// forumPostInfo is p as a window shows it.
func forumPostInfo(p work.Post) protocol.ForumPost {
	return protocol.ForumPost{ID: p.ID, At: p.At, From: p.From.Name(), Kind: p.Kind, Text: p.Text}
}
