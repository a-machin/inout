package server

// This file keeps the tabs that closed recently, as a browser does, so one
// can be reopened: the newest with ctrl+shift+t, any from the tab history.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"golang.org/x/sys/unix"
)

// closedKept is how many closed tabs the list keeps; older ones are only in
// the permanent record.
const closedKept = 200

// closedTab is a tab that closed: what it was, its project's colour then,
// the bar tab it sat after ("" when it was first), when it closed (unix
// milliseconds), and why ("" for one an older build closed). Its record keeps only what reopening it needs, what the
// list shows, and what is A's own: its notes file and its pins.
type closedTab struct {
	Record store.TabRecord `json:"record"`
	Colour string          `json:"colour,omitempty"`
	After  string          `json:"after,omitempty"`
	At     int64           `json:"at"`
	Reason string          `json:"reason,omitempty"`
	// Retry has the next start reopen it, once (retryResumes).
	Retry bool `json:"retry,omitempty"`

	order int  // its place in the bar, for the permanent record
	inBar bool // it was in the bar, so it's kept in the permanent record
}

// errNoClosed is a reopen with no closed tabs to reopen. Its text is what
// the window says.
var errNoClosed = errors.New("No closed tabs")

// ClosedTabs is the closed tabs, newest first.
func (ts *Tabs) ClosedTabs() []closedTab { return ts.closedTabs.list() }

// closedNow is e's tab closing now, for reason. order is the bar as it was
// with the tab in it. ts.mu must be held.
func closedNow(e *entry, order []*entry, reason string) closedTab {
	r := e.tab.Record
	c := closedTab{Record: closedRecord(r), Colour: e.tab.Colour, At: time.Now().UnixMilli(), Reason: reason, order: r.Order, inBar: r.InBar()}
	for i, o := range order {
		if o == e && i > 0 {
			c.After = order[i-1].tab.Record.ID
		}
	}
	return c
}

// keepClosedLocked adds c, e's tab closing, to the front of the closed tabs,
// when it is a tab in the bar that closed while the Tabs runs: quitting InOut
// doesn't count, but for one closed before Start had brought it back. One whose program ends as the server lets go of its tabs (the
// Mac shutting down) does, as the next server won't have it. ts.mu must be held.
func (ts *Tabs) keepClosedLocked(e *entry, c closedTab) {
	quit := ts.closed && !ts.detaching && !e.tab.Record.Closing
	if quit || !c.inBar || ownKind(c.Record) {
		return
	}
	if ts.fromHistory[c.Record.ID] && !e.hungUp && e.quickEnd() {
		// Reopened, and its Claude's resume exited straight away: its
		// session can't be resumed, so reopening it again would only do the
		// same. The permanent record still has it.
		return
	}
	c.Retry = ts.failedResume(e)
	ts.closedTabs.push(c)
	if ts.lostKept > 0 {
		ts.lostKept++ // the next one Start puts there still goes after the last
	}
	ts.closedChanged = true
}

// ownKind reports whether r is one of InOut's own tabs, which the window's
// forum and notes keys and board row open again: the tab history leaves
// them out.
func ownKind(r store.TabRecord) bool {
	return r.Kind == "forum" || r.Kind == "board" || r.Kind == "notes"
}

// keepLostLocked adds rec, a tab Start won't bring back for the reason given,
// to the closed tabs, and returns it for recordClosed. after is the bar tab
// above it in the saved order ("" when it was first). The ones one Start keeps
// go in at the front in bar order, the top one newest, so reopening them one
// after another puts them back in the order they had. Past closedKept they
// are only in the permanent record. All closed as the server started, so
// they sort in bar order there too. retry has the next start try it again.
// ts.mu must be held.
func (ts *Tabs) keepLostLocked(rec store.TabRecord, after, reason string, retry bool) closedTab {
	c := closedTab{Record: closedRecord(rec), After: after, At: ts.startedAt, Reason: reason, Retry: retry, order: rec.Order, inBar: rec.InBar()}
	if !c.inBar || ownKind(rec) {
		return c
	}
	if ts.lostKept >= closedKept {
		log.Printf("server: the tab history is full, so tab %s is only in the permanent record (inout tab closed --all)", rec.ID)
		return c
	}
	// They come back in another order than the bar's (see comebackOrder).
	at := ts.lostKept
	for i, k := range ts.closedTabs.list()[:ts.lostKept] {
		if k.At == ts.startedAt && k.order > c.order {
			at = i
			break
		}
	}
	ts.closedTabs.insert(at, c)
	ts.lostKept++
	ts.closedChanged = true
	return c
}

// keepClosingLocked adds rec, a tab closed before it was brought back, to
// the closed tabs, as keepClosedLocked does for one that closed running, and
// returns it for recordClosed. after is the bar tab above it in the saved
// order. ts.mu must be held.
func (ts *Tabs) keepClosingLocked(rec store.TabRecord, after string) closedTab {
	why := rec.ClosingWhy
	if why == "" {
		why = whyInOut
	}
	c := closedTab{Record: closedRecord(rec), After: after, At: time.Now().UnixMilli(), Reason: why, order: rec.Order, inBar: rec.InBar()}
	if !c.inBar || ownKind(rec) {
		return c
	}
	ts.closedTabs.push(c)
	if ts.lostKept > 0 {
		ts.lostKept++ // the next lost one still goes after the last
	}
	ts.closedChanged = true
	return c
}

// closedRecord is the part of r the closed tabs keep: what reopening it
// needs (its project, the role it was started as among it, and its place
// in the tree: its parent, who opened it and when it was made), what the
// list shows, and what is A's own (its notes file, its pins and Claude's notes).
func closedRecord(r store.TabRecord) store.TabRecord {
	return store.TabRecord{
		ID: r.ID, Name: r.Name, Renamed: r.Renamed, Kind: r.Kind, Cwd: r.Cwd, Repo: r.Repo,
		ProjectID: r.ProjectID, Role: r.Role, Key: r.Key, Title: r.Title,
		Argv: r.Argv, ClaudeSession: r.ClaudeSession, Resume: r.Resume, Emoji: r.Emoji, Group: r.Group, Parent: r.Parent,
		OpenedBy: r.OpenedBy, OpenedFor: r.OpenedFor, WhenStuck: r.WhenStuck, Created: r.Created, NoteID: r.NoteID, Pins: r.Pins, AgentNotes: r.AgentNotes, LooseEnds: r.LooseEnds, Tour: r.Tour, ClosingAnswers: r.ClosingAnswers,
		ClaudeArgs: r.ClaudeArgs, First: r.First, LastRan: r.LastRan, RanBefore: r.RanBefore, Agent: r.Agent, AgentSession: r.AgentSession,
		Worktree: r.Worktree, StartNote: r.StartNote, Placed: r.Placed,
	}
}

// closedNews tells the server the closed tabs changed, if they did.
func (ts *Tabs) closedNews() {
	ts.mu.Lock()
	changed, tell := ts.closedChanged, ts.onClosed
	ts.closedChanged = false
	ts.mu.Unlock()
	if changed && tell != nil {
		tell()
	}
}

// onHarness has Reopen ask harness for the live harness tab, which it
// opens when there is none, rather than reopen a closed one.
func (ts *Tabs) onHarness(harness func() string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.harness = harness
}

// onProjects has Reopen ask live whether a project is still there, so a
// tab of one that has gone comes back at the top level.
func (ts *Tabs) onProjects(live func(id string) bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.projectLive = live
}

// onReopening has Reopen call carry before it starts the tab was again as now,
// in project, and back when it couldn't.
func (ts *Tabs) onReopening(carry func(project, was, now string) (back func())) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.carryOver = carry
}

// onArchived has archived say whether a project is there and archived, so its
// float's shells are closed. One that can't be found isn't: the projects may
// not have been readable, which mustn't end what runs in them.
func (ts *Tabs) onArchived(archived func(id string) bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.projectArchived = archived
}

// onProjectClosed has closed say whether a project was archived by hand, so
// its tabs are closed as a start brings them back. One that archived itself
// keeps them.
func (ts *Tabs) onProjectClosed(closed func(id string) bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.projectClosed = closed
}

// inClosed reports whether project was archived by hand.
func (ts *Tabs) inClosed(project string) bool {
	ts.mu.Lock()
	closed := ts.projectClosed
	ts.mu.Unlock()
	return project != "" && closed != nil && closed(project)
}

// onClosedTabs has f told whenever the closed tabs change.
func (ts *Tabs) onClosedTabs(f func()) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.onClosed = f
}

// Reopened is what Reopen did: Tab is the tab now open, which is the one
// already in the closed tab's Claude conversation when Existing is set;
// Was is the id the tab had before it closed; Moved is the closed tab's
// folder when it had gone, so it opened in $HOME.
type Reopened struct {
	Tab      *Tab
	Existing bool
	Was      string
	Moved    string
}

// Reopen takes a closed tab off the list and opens it again: the one whose
// old id is id, or with id "", the one at index (0 the newest). A Claude
// tab resumes its conversation as restore does, and so does another agent's
// whose conversation is known; any other comes back as a
// fresh shell in its folder. It goes after the tab it sat after, else under
// its parent, else after tab focused (as a new tab does). The tabs under
// it, and the tabs it opened, are its again under its new id. A tab whose
// project has gone comes back at the top level; one whose project was
// archived comes back in it, and the server brings the project back (see
// Server.reopened). When its
// conversation is open in another tab already, nothing opens and Reopened
// names that tab. A closed harness never comes back as a second harness:
// reopening it goes to the live one (opened if there is none), or with no
// server to ask, reopens it as plain Claude at the top level. An id no longer
// on the list is looked for in the permanent record (see fromRecord).
func (ts *Tabs) Reopen(id string, index int, focused string) (Reopened, error) {
	return ts.reopen(id, index, focused, false, whereItWas, "")
}

// goneFolder is why a tab isn't reopened by a caller that asks first: its
// folder, Was, has gone. Dir is where it can open instead (see insteadOf).
type goneFolder struct {
	Tab, Name, Was, Dir string
	Tree                *treeState // of the worktree it was, nil when it wasn't one
}

// question asks the user where it opens.
func (e *goneFolder) question() protocol.Message {
	m := protocol.Message{Type: protocol.TypeFolderGone, Tab: e.Tab, Name: e.Name, Text: e.offer(), Path: e.Dir}
	if e.Tree != nil {
		m.Choices = []protocol.Choice{{Key: protocol.OpenInMain, Label: "open it in the main folder"}}
		if e.Tree.back {
			m.Choices = slices.Insert(m.Choices, 0, protocol.Choice{Key: protocol.OpenInWorktree, Label: "make the worktree again"})
		}
	}
	return m
}

func (e *goneFolder) Error() string {
	was := tildePath(e.Was, os.Getenv("HOME"))
	if e.Tree != nil {
		return "The worktree " + was + " has gone" // its folder may not have
	}
	return was + " has gone"
}

// offer says where it can open instead.
func (e *goneFolder) offer() string {
	to := inFolder(e.Dir)
	switch {
	case e.Tree != nil:
		to += ", the main folder of its repo"
		if e.Tree.main != "" {
			to += ", which is on " + e.Tree.main
		}
		if e.Tree.back {
			return e.Error() + ".\n" + e.Tree.said + "\nOr it can open in " + to + "."
		}
		return e.Error() + ".\n" + e.Tree.said + "\nIt can open in " + to + "."
	case to != yourHome:
		to += ", the main folder of its repo"
	}
	return e.Error() + ". It can open in " + to + "."
}

const yourHome = "your home folder"

// inFolder is dir as a sentence has it.
func inFolder(dir string) string {
	if home, _ := os.UserHomeDir(); dir == home {
		return yourHome
	}
	return tildePath(dir, os.Getenv("HOME"))
}

// insteadOf is where closed tab rec opens when its folder has gone: its repo's
// main folder, for one that was in a worktree or a folder inside it, else the
// home folder. One in a worktree that's still there opens at the top of that.
// gone is false while its folder is there.
func insteadOf(rec store.TabRecord) (dir string, gone bool) {
	w, treeGone := goneTree(rec)
	switch {
	case rec.Cwd == "" || !treeGone && isFolder(rec.Cwd):
		return rec.Cwd, false
	case !treeGone && w.Dir != "" && isFolder(w.Dir):
		return w.Dir, true // only the folder in it has gone
	}
	if rec.Repo != "" && isFolder(rec.Repo) {
		return rec.Repo, true
	}
	return usableDir(rec.Cwd), true
}

// openWhere is where a tab whose folder has gone opens.
type openWhere string

const (
	// whereItWas is nobody having said: its repo's main folder or the home
	// folder, but not for a session whose worktree has gone.
	whereItWas openWhere = ""
	// whereAsked has it stay closed, with a goneFolder for the error.
	whereAsked  openWhere = "ask"
	whereInMain openWhere = protocol.OpenInMain
	whereInTree openWhere = protocol.OpenInWorktree // made again
)

// settle is rec in the folder it opens in, and the one it was in when that has
// gone.
func (ts *Tabs) settle(rec store.TabRecord, where openWhere) (_ store.TabRecord, moved string, err error) {
	dir, gone := insteadOf(rec)
	_, tree := goneTree(rec)
	switch {
	case !gone:
		return rec, "", nil
	case where == whereAsked:
		return rec, "", ts.whereGone(rec, dir)
	case where == whereInTree && tree:
		ts.treeMu.Lock()
		defer ts.treeMu.Unlock()
		made, err := ts.remakeTree(rec, nil)
		return made, "", err
	case ts.stranded(rec):
		if where != whereInMain {
			return rec, "", errUsersToOpen
		}
		return inMainFolder(rec, dir), rec.Cwd, nil
	}
	moved, rec.Cwd = rec.Cwd, dir
	return rec, moved, nil
}

// reopen is Reopen, with retry for the second try of a Claude whose resume
// failed, and where for one whose folder has gone.
// by is the tab of the agent that asked, "" for the user.
func (ts *Tabs) reopen(id string, index int, focused string, retry bool, where openWhere, by string) (Reopened, error) {
	c, end, ok := ts.closedTabs.lend(func(i int, c closedTab) bool {
		return id != "" && c.Record.ID == id || id == "" && i == index
	})
	if ok && !ts.claim(c.Record.ID) {
		end(true)
		return Reopened{}, errReopening
	}
	if !ok && id != "" {
		var open *Tab
		var err error
		if c, open, ok, err = ts.fromRecord(id); err != nil {
			return Reopened{}, err
		} else if open != nil {
			return Reopened{Tab: open, Existing: true}, nil
		}
		end = func(bool) {} // it isn't on the list to put back
	}
	if !ok {
		switch {
		case id != "":
			return Reopened{}, fmt.Errorf("no closed tab had the id %s", id)
		case len(ts.closedTabs.list()) == 0:
			return Reopened{}, errNoClosed
		}
		return Reopened{}, fmt.Errorf("there is no closed tab %d", index)
	}
	defer ts.closedNews()
	back, now := false, "" // now is the id of the tab it is once reopened
	var opened store.TabRecord
	was := c.Record
	defer func() {
		if now != "" {
			ts.record.Reopened(was, now, forRecord([]store.TabRecord{opened})...)
		}
		end(back)
		ts.release(was.ID)
	}()
	ts.mu.Lock()
	ts.closedChanged = true
	harness := ts.harness
	ts.mu.Unlock()

	// Only ensureHarness gives a tab the harness's role, as it may read
	// every tab.
	if c.Record.Role == roles.Harness {
		if harness != nil {
			id := harness()
			if tab := ts.Get(id); tab != nil {
				now, opened = tab.Record.ID, tab.Record
				return Reopened{Tab: tab, Existing: true}, nil
			}
			back = true
			if id != "" { // it's still being brought back
				return Reopened{}, errors.New("the harness couldn't be opened")
			}
			return Reopened{}, ts.noHarness()
		}
		c.Record.Role, c.Record.Key, c.Record.Title, c.Record.ProjectID = "", "", "", ""
	}

	// Looked for before restored, which would start a fresh Claude under a
	// new session when it finds no transcript (one open elsewhere may not
	// have written it yet).
	if session := resumes(c.Record); session != "" {
		if tab := ts.inSession(session); tab != nil {
			now, opened = tab.Record.ID, tab.Record
			return Reopened{Tab: tab, Existing: true}, nil
		}
		if ts.comingIn(session) {
			back = true
			return Reopened{}, errStillComing
		}
	}
	got := Reopened{Was: c.Record.ID}
	var err error
	if c.Record, got.Moved, err = ts.settle(c.Record, where); err != nil {
		back = true
		return Reopened{}, err
	}
	rec, _ := ts.restored(c.Record)
	rec.ID, rec.Order = newID(), 0
	rec.Reopened = got.Was
	if !retry { // which nobody asked for, so it's still whoever's it was
		rec.Placed = ts.placing(by)
	}
	ts.mu.Lock()
	live := ts.projectLive
	ts.mu.Unlock()
	topLevel := rec.ProjectID != "" && live != nil && !live(rec.ProjectID)
	if topLevel {
		rec.ProjectID, rec.Key, rec.Parent = "", "", ""
	}
	// A project has one main agent: if it has another since this one was
	// closed (the standing check opens a fresh one), this comes back as an
	// ordinary session.
	if rec.Key == "main" && rec.ProjectID != "" && ts.mainID(rec.ProjectID) != "" {
		rec.Key = ""
	}
	// The tabs it was among may have been reopened before it, under new ids.
	rec.Parent, c.After = ts.record.Now(rec.Parent), ts.record.Now(c.After)
	if rec.OpenedBy != nil {
		next := *rec.OpenedBy // Get hands out the pointer
		next.Tab = ts.record.Now(next.Tab)
		rec.OpenedBy = &next
	}
	ts.mu.Lock()
	inBar := func(id string) bool { e := ts.tabs[id]; return id != "" && e != nil && e.tab.Record.InBar() }
	orphaned := "" // the closed tab it was under
	_, held := ts.heldAside[rec.Parent]
	if rec.Parent != "" && !inBar(rec.Parent) && !ts.comingLocked(rec.Parent) && !held {
		orphaned, rec.Parent = rec.Parent, ""
	}
	after, family := focused, true
	switch {
	case topLevel:
		// Last in the bar: after any other tab it would take that tab's
		// project.
		after = ""
	case inBar(c.After):
		after, family = c.After, false
	case rec.Parent != "":
		after = rec.Parent
	case orphaned != "" && inBar(focused) && ts.tabs[focused].tab.Record.ProjectID == rec.ProjectID:
		// Its parent has gone: beside the focused tab, as Open does.
		rec.Parent = ts.tabs[focused].tab.Record.Parent
	}
	ts.fromHistory[rec.ID] = true // before it starts, as it may exit at once
	if retry {
		ts.retried[rec.ID] = true
	}
	if ts.cfg().TabIcons == "off" || ts.emojiUsedLocked()[rec.Emoji] {
		rec.Emoji = "" // add picks another, unless icons are off
	}
	carry, carryBack := ts.carryOver, func() {}
	ts.mu.Unlock()
	if carry != nil && rec.ProjectID != "" {
		carryBack = carry(rec.ProjectID, was.ID, rec.ID)
	}
	tab, err := ts.addIn(rec, after, family)
	if err != nil {
		if back = !errors.Is(err, errLeftRunning); back {
			carryBack()
		}
		if !back {
			now, opened = rec.ID, rec
		} else if rec.Kind == "claude" && rec.Key == "main" && !errors.Is(err, errStopping) && cantRun("", rec.Argv[0]) != nil {
			if why := ts.harnessNeeds(); why != nil {
				err = why
			}
		}
		return Reopened{}, err
	}
	now, opened = rec.ID, tab.Record
	if orphaned != "" {
		ts.mu.Lock()
		ts.orphans[rec.ID] = orphan{orphaned, rec.Parent}
		ts.mu.Unlock()
	}
	ts.adopt(c.Record.ID, rec.ID)
	got.Tab = tab
	return got, nil
}

// errStillComing is Reopen of a conversation that a saved tab not back yet has.
var errStillComing = errors.New("that conversation is in a tab that's still to be brought back")

// orphan is a tab reopened before the tab it was under: of is that tab's id
// as it was last open, and under what it was put under instead ("" for
// nothing).
type orphan struct{ of, under string }

// adopt makes the tabs whose parent or opener was tab was (closed, and now
// reopened as tab now) name now instead, those reopened before it included,
// unless they have been put under another tab, or in another project, since.
func (ts *Tabs) adopt(was, now string) {
	var changed []string
	project := ""
	if tab := ts.Get(now); tab != nil {
		project = tab.Record.ProjectID
	}
	ts.mu.Lock()
	for id, e := range ts.tabs {
		r := &e.tab.Record
		moved := false
		if o, ok := ts.orphans[id]; ok && o.of == was {
			delete(ts.orphans, id)
			if r.Parent == o.under && r.ProjectID == project && id != now {
				r.Parent, moved = now, true
			}
		}
		if r.Parent == was {
			r.Parent, moved = now, true
		}
		if o := r.OpenedBy; o != nil && o.Tab == was {
			// Copied, not changed in place: Get hands out the pointer.
			next := *o
			next.Tab = now
			r.OpenedBy, moved = &next, true
		}
		if moved {
			changed = append(changed, id)
		}
	}
	ts.mu.Unlock()
	for _, id := range changed {
		ts.events.push(Event{EventChanged, id})
	}
	if len(changed) > 0 {
		ts.markDirty()
	}
}

// inSession is the listed tab in the bar (or the tab of a float, or a float's
// own shell) whose agent is in conversation session (see resumes), or nil.
func (ts *Tabs) inSession(session string) *Tab {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for _, e := range ts.ordered() {
		r := e.tab.Record
		if e.hungUp || r.PanelOf != "" {
			continue
		}
		if r.ClaudeSession == session || r.Claude != nil && r.Claude.ID == session || r.Kind == agentKind && resumes(r) == session {
			owner := e
			if r.FloatOf != "" {
				if owner = ts.tabs[r.FloatOf]; owner == nil {
					continue
				}
			}
			tab := owner.tab
			return &tab
		}
	}
	return nil
}

// closedInfo is the closed tabs as windows are told of them, newest first.
func (ts *Tabs) closedInfo() []protocol.ClosedTab {
	var out []protocol.ClosedTab
	for _, c := range ts.ClosedTabs() {
		out = append(out, c.info())
	}
	return out
}

func (c closedTab) info() protocol.ClosedTab {
	return protocol.ClosedTab{ID: c.Record.ID, Name: c.Record.Name, Emoji: c.Record.Emoji,
		Kind: c.Record.Kind, Cwd: c.Record.Cwd, At: c.At, Reason: c.Reason,
		LastRan: cmp.Or(c.Record.LastRan, c.Record.RanBefore)}
}

// closedTabsChanged sends every window the closed tabs.
func (s *Server) closedTabsChanged() {
	msg := protocol.Message{Type: protocol.TypeClosedTabs, Closed: s.tabs.closedInfo()}
	for _, w := range s.windows() {
		w.send(msg)
	}
}

// reopen reopens the closed tab m names (by its old id in Tab, else by
// Index), or opens the conversation in Session, for window c, and moves c to it. With
// nothing to reopen it answers the ask with that, and a folder that had gone is
// said in a toast.
func (c *client) reopen(m protocol.Message) {
	var got Reopened
	var err error
	where := openWhere(m.Choice)
	switch {
	case m.AskFolder:
		where = whereAsked
	case where == "" && m.Path != "":
		where = whereInMain // a window of another build
	}
	if m.Session != "" {
		got, err = c.srv.tabs.reopenConversation(m.Session, c.onNow(), where, "")
	} else {
		got, err = c.srv.tabs.reopen(m.Tab, m.Index, c.onNow(), false, where, "")
	}
	var gone *goneFolder
	switch {
	case errors.As(err, &gone):
		q := gone.question()
		q.ID, q.Session = m.ID, m.Session
		c.send(q)
		return
	case errors.Is(err, errNoClosed):
		c.fail(m.ID, err.Error())
		return
	case err != nil:
		c.failFor(m.ID, "Can't reopen that tab: ", err)
		return
	}
	c.srv.reopened(got)
	if r := got.Tab.Record; r.FloatShell {
		// No tab comes for the window to wait for.
		c.fail(m.ID, "That conversation is open in the shell "+tabTitle(r))
		c.showShell(r)
		return
	}
	// The window learns of the tab before it goes there.
	c.srv.sendTabsTo([]*client{c})
	c.answerNew(m.ID, got.Tab.Record.ID)
	c.goTo(got.Tab.Record.ID)
	if cwd := got.Tab.Record.Cwd; got.Moved != "" && cwd != m.Path { // else the user has just said yes to it
		c.send(protocol.Message{Type: protocol.TypeToast, Name: "InOut",
			Text: tildePath(got.Moved, os.Getenv("HOME")) + " has gone, so it opened in " + inFolder(cwd)})
	}
}

// reopenArgs is what the reopen-tab call is sent: the closed tab's old ID,
// or its Index in the list.
type reopenArgs struct {
	Index int    `json:"index"`
	ID    string `json:"id"`
}

// registerClosedCalls adds the ops inout tab closed and inout tab reopen use.
func (s *Server) registerClosedCalls() {
	s.callsBy["closed-tabs"] = func(caller string, pid int, raw json.RawMessage) (any, error) {
		var a struct {
			All bool `json:"all"` // the permanent record's too
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
		}
		from, err := s.callerRecord("closed-tabs", caller)
		if err != nil {
			return nil, err
		}
		list := []protocol.ClosedTab{}
		for _, c := range s.closedFor(from, pid, a.All) {
			list = append(list, c.info())
		}
		return list, nil
	}
	s.callsBy["reopen-tab"] = func(caller string, pid int, raw json.RawMessage) (any, error) {
		var a reopenArgs
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
		}
		from, err := s.callerRecord("reopen-tab", caller)
		if err != nil {
			return nil, err
		}
		return s.reopenFor(from, pid, a)
	}
}

// reopenFor opens again the closed tab that a names, for process pid in from.
func (s *Server) reopenFor(from store.TabRecord, pid int, a reopenArgs) (map[string]any, error) {
	id, err := s.closedToOpen(from, pid, a)
	if err != nil {
		return nil, err
	}
	got, err := s.tabs.reopen(id, 0, s.lookTab(from.ID), false, whereItWas, s.agentTab(from, pid))
	if err != nil {
		return nil, err
	}
	s.reopened(got)
	out := map[string]any{"id": got.Tab.Record.ID, "existing": got.Existing}
	if got.Moved != "" {
		out["moved"], out["folder"] = got.Moved, got.Tab.Record.Cwd
	}
	return out, nil
}

// closedFor is the closed tabs session from may know of when process pid in it asks, newest first, with
// all the permanent record's too: those it opened or could have read, or every
// one for a main agent, or for the user in a shell of their own.
func (s *Server) closedFor(from store.TabRecord, pid int, all bool) []closedTab {
	list := s.tabs.ClosedTabs()
	if all {
		list = s.tabs.everClosedTabs()
	}
	if s.seesEveryClosed(from, pid) {
		return list
	}
	var out []closedTab
	for _, c := range list {
		if s.seesClosed(from, c.Record) {
			out = append(out, c)
		}
	}
	return out
}

// seesEveryClosed is for process pid in from, as an agent may run in a shell
// of the user's.
func (s *Server) seesEveryClosed(from store.TabRecord, pid int) bool {
	return mainAgent(from, s.mainOf) || pid > 0 && s.usersShell(from.ID, pid)
}

func (s *Server) seesClosed(from, r store.TabRecord) bool {
	return openedBy(from, r) || canRead(from, r, s.mainOf) == nil
}

// closedToOpen is the id of the closed tab that a names, when from may open it
// again. Its Index is its place in the list from is given. One that from may
// not know of is refused as one there isn't.
func (s *Server) closedToOpen(from store.TabRecord, pid int, a reopenArgs) (string, error) {
	id := a.ID
	if id == "" {
		switch list := s.closedFor(from, pid, false); {
		case len(list) == 0:
			return "", errNoClosed
		case a.Index < 0 || a.Index >= len(list):
			return "", fmt.Errorf("there is no closed tab %d", a.Index)
		default:
			id = list[a.Index].Record.ID
		}
	}
	if s.seesEveryClosed(from, pid) {
		return id, nil
	}
	var r store.TabRecord
	found := false
	for _, c := range s.tabs.ClosedTabs() {
		if c.Record.ID == id {
			r, found = c.Record, true
			break
		}
	}
	if !found {
		if e, ok := s.tabs.record.Get(s.tabs.record.Now(id)); ok {
			r, found = e.Record, true
		}
	}
	if !found || !s.seesClosed(from, r) {
		return "", fmt.Errorf("no closed tab had the id %s", id)
	}
	return id, s.mayOpenAgain(from, r)
}

// projectOpen is whether project id is there, archived or not. With no
// projects loaded, every project counts as there.
func (s *Server) projectOpen(id string) bool {
	if s.work == nil {
		return true
	}
	_, ok := s.work.Get(id)
	return ok
}

// projectArchived is whether project id is there and archived.
func (s *Server) projectArchived(id string) bool {
	if s.work == nil {
		return false
	}
	p, ok := s.work.Get(id)
	return ok && p.Archived
}

// projectClosed is whether project id was archived by hand, which closes its
// tabs, and not by itself.
func (s *Server) projectClosed(id string) bool {
	if s.work == nil {
		return false
	}
	p, ok := s.work.Get(id)
	return ok && p.Archived && !p.TabsKept
}

// carryMarks moves what project's forum knows of tab was (the posts it was
// given or woken for) to now, its id once it's reopened, so it isn't given them
// again. That's done before its program starts, as an agent that is idle at once
// is typed what it seems not to have had. back undoes it.
func (s *Server) carryMarks(project, was, now string) (back func()) {
	pf, err := s.forumFor(project)
	if err != nil {
		log.Printf("server: can't tell which posts reopened tab %s has had, so it may be given some again: %v", now, err)
		return func() {}
	}
	pf.mu.Lock()
	defer pf.mu.Unlock()
	m := pf.marksOf(was)
	m.Was = append(m.Was, was)
	pf.marks[now] = m
	delete(pf.marks, was)
	pf.save()
	return func() {
		pf.mu.Lock()
		defer pf.mu.Unlock()
		m.Was = slices.DeleteFunc(m.Was, func(id string) bool { return id == was })
		pf.marks[was] = m
		delete(pf.marks, now)
		pf.save()
	}
}

// reopened brings back the archived project a reopened tab came back in, and
// notes a main agent that is back as its project's.
func (s *Server) reopened(got Reopened) {
	if got.Existing && got.Tab != nil {
		s.bringBackKept(got.Tab.Record.ProjectID)
	}
	if !got.Existing && got.Tab != nil && got.Tab.Record.ProjectID != "" && s.work != nil {
		if err := s.bringBackProject(got.Tab.Record.ProjectID); err != nil {
			log.Printf("server: can't bring back %s for reopened tab %s: %v", got.Tab.Record.ProjectID, got.Tab.Record.ID, err)
		}
	}
	if got.Existing || got.Tab == nil || got.Was == "" || got.Tab.Record.ProjectID == "" {
		return
	}
	if r := got.Tab.Record; s.work != nil && s.mainOf(r.ProjectID) == r.ID {
		if err := s.work.SetMain(r.ProjectID, r.ID); err != nil {
			log.Printf("server: can't note that %s's main agent is open again: %v", r.ProjectID, err)
		}
	}
}

// tildePath is path with home written as ~.
func tildePath(path, home string) string {
	if home != "" && (path == home || strings.HasPrefix(path, home+"/")) {
		return "~" + path[len(home):]
	}
	return path
}

// placedBy is agent tab by having opened a tab now, or the user with "". A caller
// that can't tell which leaves Placed nil instead (see addInFirst).
func placedBy(by string) *store.Placed {
	if by == "" {
		return &store.Placed{How: store.PlacedUser, At: time.Now().UnixMilli()}
	}
	return &store.Placed{How: store.PlacedStarted, By: by, At: time.Now().UnixMilli()}
}

// placing is placedBy, but unknown where by is a tab with no agent in it: InOut
// knows only that somebody else typed there, and a shell has no step of its own that
// would hold down what it starts. By stays, for InOut itself. One that has closed is
// left as it is, as a plugin holds down what a tab it can't see started.
func (ts *Tabs) placing(by string) *store.Placed {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.placingLocked(by)
}

func (ts *Tabs) placingLocked(by string) *store.Placed {
	p := placedBy(by)
	r, there := ts.pending[by]
	if e := ts.tabs[by]; e != nil {
		r, there = e.tab.Record, true
	}
	if there && !holdsAgent(r) {
		p.How = store.PlacedUnknown
	}
	return p
}

// placedAfter is p with a later At than was has, by which a plugin knows it's new.
func placedAfter(was, p *store.Placed) *store.Placed {
	if was != nil {
		p.At = max(p.At, was.At+1)
	}
	return p
}

// placedBefore is who put r where it is, for one saved by an InOut that kept only
// what agents did. Nobody has just done it, which its At says.
func placedBefore(r store.TabRecord) *store.Placed {
	p := &store.Placed{How: store.PlacedUser, At: store.PlacedBefore}
	o := r.OpenedBy
	switch {
	case r.Server != "" && r.OpenedFor != "":
		p.How = store.PlacedUnknown // as one is now
	case r.OpenedFor != "":
		p.How, p.By = store.PlacedStarted, r.OpenedFor
	case o != nil && o.Plugin != "":
		p.How, p.By = store.PlacedPlugin, o.Plugin
	case o != nil && (r.ByAgent || o.Session != "" || o.Run != ""): // from before OpenedFor was kept
		p.How, p.By = store.PlacedStarted, o.Tab
	case r.ByAgent:
		p.How = store.PlacedUnknown // an agent opened it, and which one wasn't kept
	}
	return p
}

// agentTab is the tab of the agent whose doing the call by process pid in r's tab
// is, "" for the user's own.
func (s *Server) agentTab(r store.TabRecord, pid int) string {
	by := ""
	if tab := s.tabs.Get(r.ID); tab != nil {
		by = agentBehind(tab)
	} else if holdsAgent(r) {
		by = r.ID
	}
	if by == "" && s.runsUnderAnAgent(r.ID, pid) {
		by = r.ID
	}
	if by == "" {
		return ""
	}
	by = s.tabs.record.Now(by)
	if r, ok := s.tabs.listedRecord(by); ok && r.InFloat() {
		return cmp.Or(s.standIn(r), by)
	}
	return by
}

// whoseDoing is agentTab for a call from tab caller, "" for a window. One from a tab
// that has closed meanwhile is that tab's, as nobody can tell any more.
func (s *Server) whoseDoing(caller string, pid int) string {
	tab := s.tabs.Get(caller)
	if tab == nil {
		return s.tabs.record.Now(caller)
	}
	return s.agentTab(tab.Record, pid)
}

// noPID is the process of a call whose program nobody can name any more.
const noPID = -1

// callerPID is the program on the other end of conn, noPID when that can't be told.
func callerPID(conn net.Conn) int {
	if pid := peerPID(conn); pid > 0 {
		return pid
	}
	return noPID
}

// hasGone is whether the program that made a call can't be looked at any more.
// With pid 0 nobody asks which it was.
func hasGone(pid int) bool {
	if pid == 0 {
		return false
	}
	_, err := unix.Getpgid(pid)
	return pid < 0 || err != nil
}

// runsUnderAnAgent is whether a call by process pid from tab id is an agent's, as
// one whose program has gone counts as.
func (s *Server) runsUnderAnAgent(id string, pid int) bool {
	tab := s.tabs.Get(id)
	return tab != nil && (pid > 0 && underAnAgent(pid, tab) || hasGone(pid)) // looked at after, as it may go meanwhile
}
