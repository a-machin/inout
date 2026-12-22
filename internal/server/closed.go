package server

// This file keeps the tabs that closed recently, as a browser does, so one
// can be reopened: the newest with ctrl+shift+t, any from the tab history.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// closedKept is how many closed tabs are kept; older ones are dropped.
const closedKept = 50

// closedTab is a tab that closed: what it was, its project's colour then,
// the bar tab it sat after ("" when it was first), and when it closed (unix
// milliseconds). Its record keeps only what reopening it needs, what the
// list shows, and what is A's own: its notes file and its pins.
type closedTab struct {
	Record store.TabRecord `json:"record"`
	Colour string          `json:"colour,omitempty"`
	After  string          `json:"after,omitempty"`
	At     int64           `json:"at"`
}

// errNoClosed is a reopen with no closed tabs to reopen. Its text is what
// the window's toast says.
var errNoClosed = errors.New("No closed tabs")

// ClosedTabs is the closed tabs, newest first.
func (ts *Tabs) ClosedTabs() []closedTab { return ts.closedTabs.list() }

// keepClosedLocked adds e's tab to the front of the closed tabs, when it is
// a tab in the bar that closed while the Tabs runs: quitting InOut and a
// restart don't count, as those tabs come back through restore. order is
// the bar as it was with the tab in it. ts.mu must be held.
func (ts *Tabs) keepClosedLocked(e *entry, order []*entry) {
	r := e.tab.Record
	if ts.closed || !r.InBar() || r.Kind == "forum" || r.Kind == "board" || r.Kind == "notes" {
		return // the window's forum and notes keys and board row open those again
	}
	if !e.hungUp && !e.resumedAt.IsZero() && time.Since(e.resumedAt) < quickExit {
		// A Claude whose resume exited straight away: its session can't be
		// resumed, so reopening it again would only do the same.
		return
	}
	c := closedTab{Record: closedRecord(r), Colour: e.tab.Colour, At: time.Now().UnixMilli()}
	for i, o := range order {
		if o == e && i > 0 {
			c.After = order[i-1].tab.Record.ID
		}
	}
	ts.closedTabs.push(c)
	ts.closedChanged = true
}

// keepLostLocked adds rec, a tab in the bar whose program was lost while no
// server ran (a Mac restart, say), to the closed tabs, for Start when
// reopenTabs is off. after is the bar tab above it in the saved order ("" when
// it was first). The ones one Start keeps go in at the front in bar order,
// the top one newest, so reopening them one after another puts them back
// in the order they had. ts.mu must be held.
func (ts *Tabs) keepLostLocked(rec store.TabRecord, after string) {
	if ts.lostKept >= closedKept {
		log.Printf("server: tab %s's program was lost and the tab history is full, so it isn't kept", rec.ID)
		return
	}
	c := closedTab{Record: closedRecord(rec), After: after, At: time.Now().UnixMilli()}
	ts.closedTabs.insert(ts.lostKept, c)
	ts.lostKept++
	ts.closedChanged = true
}

// keepClosingLocked adds rec, a tab closed before it was brought back, to
// the closed tabs, as keepClosedLocked does for one that closed running.
// after is the bar tab above it in the saved order. ts.mu must be held.
func (ts *Tabs) keepClosingLocked(rec store.TabRecord, after string) {
	if !rec.InBar() || rec.Kind == "forum" || rec.Kind == "board" || rec.Kind == "notes" {
		return
	}
	ts.closedTabs.push(closedTab{Record: closedRecord(rec), After: after, At: time.Now().UnixMilli()})
	if ts.lostKept > 0 {
		ts.lostKept++ // the next lost one still goes after the last
	}
	ts.closedChanged = true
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
		OpenedBy: r.OpenedBy, Created: r.Created, NoteID: r.NoteID, Pins: r.Pins, AgentNotes: r.AgentNotes,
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
// tab resumes its conversation as restore does; any other comes back as a
// fresh shell in its folder. It goes after the tab it sat after, else under
// its parent, else after tab focused (as a new tab does). The tabs under
// it, and the tabs it opened, are its again under its new id. A tab whose
// project has gone comes back at the top level; one whose project was
// archived comes back in it, and the server brings the project back (see
// Server.reopened). When its
// conversation is open in another tab already, nothing opens and Reopened
// names that tab. A closed harness never comes back as a second harness:
// reopening it goes to the live one (opened if there is none), or with no
// server to ask, reopens it as plain Claude at the top level.
func (ts *Tabs) Reopen(id string, index int, focused string) (Reopened, error) {
	c, end, ok := ts.closedTabs.lend(func(i int, c closedTab) bool {
		return id != "" && c.Record.ID == id || id == "" && i == index
	})
	if !ok {
		switch {
		case len(ts.closedTabs.list()) == 0:
			return Reopened{}, errNoClosed
		case id != "":
			return Reopened{}, fmt.Errorf("no closed tab had the id %s", id)
		}
		return Reopened{}, fmt.Errorf("there is no closed tab %d", index)
	}
	defer ts.closedNews()
	back := false
	defer func() { end(back) }()
	ts.mu.Lock()
	ts.closedChanged = true
	harness := ts.harness
	ts.mu.Unlock()

	// Only ensureHarness gives a tab the harness's role, as it may read
	// every tab.
	if c.Record.Role == roles.Harness {
		if harness != nil {
			if tab := ts.Get(harness()); tab != nil {
				return Reopened{Tab: tab, Existing: true}, nil
			}
			back = true
			return Reopened{}, errors.New("the harness couldn't be opened")
		}
		c.Record.Role, c.Record.Key, c.Record.Title, c.Record.ProjectID = "", "", "", ""
	}

	// Looked for before restored, which would start a fresh Claude under a
	// new session when it finds no transcript (one open elsewhere may not
	// have written it yet).
	if session := resumes(c.Record); session != "" {
		if tab := ts.inSession(session); tab != nil {
			return Reopened{Tab: tab, Existing: true}, nil
		}
	}
	rec, _ := ts.restored(c.Record)
	got := Reopened{Was: c.Record.ID}
	if c.Record.Cwd != "" && rec.Cwd != c.Record.Cwd {
		got.Moved = c.Record.Cwd
	}
	rec.ID, rec.Order = newID(), 0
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
	ts.mu.Lock()
	inBar := func(id string) bool { e := ts.tabs[id]; return id != "" && e != nil && e.tab.Record.InBar() }
	if rec.Parent != "" && !inBar(rec.Parent) {
		rec.Parent = ""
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
	case inBar(focused):
		rec.Parent = ts.tabs[focused].tab.Record.Parent // beside it, as Open does
	}
	if ts.cfg().TabIcons == "off" || ts.emojiUsedLocked()[rec.Emoji] {
		rec.Emoji = "" // add picks another, unless icons are off
	}
	ts.mu.Unlock()
	tab, err := ts.add(rec, after, family)
	if err != nil {
		back = !errors.Is(err, errLeftRunning)
		return Reopened{}, err
	}
	ts.adopt(c.Record.ID, rec.ID)
	got.Tab = tab
	return got, nil
}

// adopt makes the tabs whose parent or opener was tab was (closed, and now
// reopened as tab now) name now instead.
func (ts *Tabs) adopt(was, now string) {
	var changed []string
	ts.mu.Lock()
	for id, e := range ts.tabs {
		r := &e.tab.Record
		moved := false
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
// own shell) whose Claude is in conversation session, or nil.
func (ts *Tabs) inSession(session string) *Tab {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for _, e := range ts.ordered() {
		r := e.tab.Record
		if e.hungUp || r.PanelOf != "" {
			continue
		}
		if r.ClaudeSession == session || r.Claude != nil && r.Claude.ID == session {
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
		out = append(out, protocol.ClosedTab{ID: c.Record.ID, Name: c.Record.Name, Emoji: c.Record.Emoji,
			Kind: c.Record.Kind, Cwd: c.Record.Cwd, At: c.At})
	}
	return out
}

// closedTabsChanged sends every window the closed tabs.
func (s *Server) closedTabsChanged() {
	msg := protocol.Message{Type: protocol.TypeClosedTabs, Closed: s.tabs.closedInfo()}
	for _, w := range s.windows() {
		w.send(msg)
	}
}

// reopen reopens the closed tab m names (by its old id in Tab, else by
// Index) for window c, and moves c to it. Nothing to reopen, or a folder
// that had gone, is said in a toast.
func (c *client) reopen(m protocol.Message) {
	got, err := c.srv.tabs.Reopen(m.Tab, m.Index, c.onNow())
	switch {
	case errors.Is(err, errNoClosed):
		c.send(protocol.Message{Type: protocol.TypeToast, Name: "InOut", Text: err.Error()})
		return
	case err != nil:
		c.fail(m.ID, "Can't reopen that tab: "+err.Error())
		return
	}
	c.srv.reopened(got)
	if r := got.Tab.Record; r.FloatShell {
		// No tab comes for the window to wait for.
		c.fail(m.ID, "That conversation is open in the shell "+claude.OneLine(r.Name))
		c.showShell(r)
		return
	}
	// The window learns of the tab before it goes there.
	c.srv.sendTabsTo([]*client{c})
	c.answerNew(m.ID, got.Tab.Record.ID)
	c.goTo(got.Tab.Record.ID)
	if got.Moved != "" {
		c.send(protocol.Message{Type: protocol.TypeToast, Name: "InOut",
			Text: tildePath(got.Moved, os.Getenv("HOME")) + " has gone, so it opened in your home folder"})
	}
}

// reopenArgs is what the reopen-tab call is sent.
type reopenArgs struct {
	Index int `json:"index"`
}

// registerClosedCalls adds the ops inout tab closed and inout tab reopen use.
func (s *Server) registerClosedCalls() {
	s.calls["closed-tabs"] = func(string, json.RawMessage) (any, error) {
		list := s.tabs.closedInfo()
		if list == nil {
			list = []protocol.ClosedTab{}
		}
		return list, nil
	}
	s.calls["reopen-tab"] = func(caller string, raw json.RawMessage) (any, error) {
		var a reopenArgs
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
		}
		got, err := s.tabs.Reopen("", a.Index, s.lookTab(caller))
		if err != nil {
			return nil, err
		}
		s.reopened(got)
		out := map[string]any{"id": got.Tab.Record.ID, "existing": got.Existing}
		if got.Moved != "" {
			out["moved"] = got.Moved
		}
		return out, nil
	}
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

// reopened brings back the archived project a reopened tab came back in,
// and carries what the forum knows of the tab under its old id (the posts
// it was given or woken for) over to its new one, so the hook doesn't give
// them again.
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
	pf, err := s.forumFor(got.Tab.Record.ProjectID)
	if err != nil {
		return
	}
	pf.mu.Lock()
	defer pf.mu.Unlock()
	if m := pf.marks[got.Was]; m != nil {
		pf.marks[got.Tab.Record.ID] = m
		delete(pf.marks, got.Was)
		pf.save()
	}
}

// tildePath is path with home written as ~.
func tildePath(path, home string) string {
	if home != "" && (path == home || strings.HasPrefix(path, home+"/")) {
		return "~" + path[len(home):]
	}
	return path
}
