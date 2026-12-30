package server

// This file is the notes tab: a project's notes, or the top level's, in the
// notes editor. It's a tab of kind "notes" running `inout builtin notes
// notebook`, pinned in its project's bar after the forum and the board, and at
// the top level after the harness. There is never more than one for a
// project, as two editors would write the same file: one that's closing is
// waited for before another starts. It opens when A goes to it, and closing
// it is allowed.

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/notesview"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/theme"
)

// notesTabName is a notes tab's name in the bar.
const notesTabName = "Notes"

// notesSpaceID is the notes plugin's space that had a project's notes in it
// before they were a tab, which a program can still ask for (space-open).
// projectNotesSpace is the Space such a tab has. A notes tab's record has it
// too, so that an older build doesn't start a second editor on the same file.
const (
	notesSpaceID      = "notes.project"
	projectNotesSpace = "notes/" + notesSpaceID
)

// notesEndWait is how long a notes editor has to end once it has been hung up.
// It's more than its holder gives it before killing it, 3 seconds.
var notesEndWait = 5 * time.Second // shorter in some tests

// notesDrawWait is how long one that has just started has to take the
// screen over before it's asked to end: until then it may not listen for that,
// and would go with what was typed at it.
const notesDrawWait = 2 * time.Second

// notesAskWait is how long an ask for the notes waits for an editor that's
// closing: both of those, and some over. A window gives up on its ask after
// 10 seconds.
func (ts *Tabs) notesAskWait() time.Duration { return notesDrawWait + ts.notesEnd + time.Second }

// Why a project's notes can't be opened now. The first two pass, and an editor
// that's held aside is tried again only when InOut starts.
var (
	errNotesClosing = errors.New("the notes are still closing")
	errNotesPending = errors.New("the notes are still being brought back")
	errNotesHeld    = errors.New("their editor is running but can't be reached. Restart InOut to try it again")
)

// errArchivedMeanwhile is why a project's notes, forum or board didn't stay
// open: it was archived as the tab started.
var errArchivedMeanwhile = errors.New("the project was archived")

// asNotes is rec, a notes tab's record, running this build's notes editor
// with the theme's colours and the folder of rec's project in its environment.
// Restore and reload use it too, so a notes tab comes back as the notes.
func asNotes(rec store.TabRecord) store.TabRecord {
	rec.Kind, rec.Space, rec.FloatOf = "notes", projectNotesSpace, ""
	rec.Argv = []string{inoutBin(), "builtin", "notes", "notebook"}
	rec.Env = append(theme.Env(theme.Current()), notesview.DirEnv+"="+notesDir(rec.ProjectID))
	rec.Name, rec.Renamed, rec.MovesItself = notesTabName, true, true
	return rec
}

// notesDir is the folder project's notes are in, "" being the top level.
func notesDir(project string) string {
	if project == "" {
		return paths.Harness()
	}
	return paths.ProjectDir(project)
}

// runsNotes reports whether rec's program is the editor of a project's notes:
// a notes tab, or a space with them open from before they were a tab.
func runsNotes(rec store.TabRecord) bool {
	return rec.Kind == "notes" || rec.Space == projectNotesSpace
}

// anyProject is whose notes an old space has open when its tab has gone:
// they may be any project's.
const anyProject = "*"

// oldNotes is records, which are in Order, with the spaces that have a
// project's notes open, as builds before this had them, made its notes tab.
// Their editors run on as they were. Of two for one project the first is
// kept, and a notes tab that's there already before either. Two notes tabs of
// one project are there when an older build moved one in, and the first of
// those is kept. The ids of the others, and of any space whose tab has gone,
// are in extra: they're left as they were, for restore to end. Done again it
// changes nothing more, so a start that stops part-way is safe.
func oldNotes(records []store.TabRecord) (all []store.TabRecord, extra []string) {
	owners := map[string]store.TabRecord{}
	has := map[string]bool{} // the projects with a notes tab
	for _, r := range records {
		owners[r.ID] = r
		if r.Kind == "notes" {
			has[r.ProjectID] = true
		}
	}
	all = slices.Clone(records)
	kept := map[string]bool{} // the projects whose notes tab has been reached
	for i, r := range all {
		if r.Kind == "notes" {
			if kept[r.ProjectID] {
				extra = append(extra, r.ID)
			}
			kept[r.ProjectID] = true
			continue
		}
		if r.Space != projectNotesSpace {
			continue
		}
		owner, there := owners[r.FloatOf]
		if !there || has[owner.ProjectID] {
			extra = append(extra, r.ID)
			continue
		}
		has[owner.ProjectID] = true
		r.ProjectID = owner.ProjectID
		all[i] = asNotes(r)
	}
	return all, extra
}

// extraNotes is whose notes an editor restore is to end has open: project's,
// or with any set maybe some other's, so that every project's wait for it.
type extraNotes struct {
	project string
	any     bool
}

// extraProjects is whose notes each of extra (see oldNotes) has open, by id.
// An editor finds its files as it starts, so a notes tab moved to another
// project since may still have the notes of the one it was in.
func extraProjects(records []store.TabRecord, extra []string) map[string]extraNotes {
	byID := map[string]store.TabRecord{}
	for _, r := range records {
		byID[r.ID] = r
	}
	out := map[string]extraNotes{}
	for _, id := range extra {
		r := byID[id]
		owner, there := byID[r.FloatOf]
		switch {
		case r.Kind == "notes":
			out[id] = extraNotes{project: r.ProjectID, any: true}
		case there:
			out[id] = extraNotes{project: owner.ProjectID}
		default:
			out[id] = extraNotes{project: anyProject, any: true}
		}
	}
	return out
}

// OpenNotes starts the notes tab of project ("" is the top level), in the
// project's folder, at its root with no parent, opened by nobody, so no
// session may type into or close it. The caller makes sure there isn't one
// already (notesOf).
func (ts *Tabs) OpenNotes(project string) (*Tab, error) {
	return ts.add(asNotes(store.TabRecord{ID: newID(), ProjectID: project, Cwd: usableDir(notesDir(project))}), "", false)
}

// notesOf is the id of project's notes tab, open or waiting to be brought
// back, or "" when it has none. One that's on its way out is waited for, so
// that the next editor reads what it saved. lockNotes(project) must be held.
func (ts *Tabs) notesOf(project string) (string, error) {
	ts.endExtraNotes(project)
	last := false
	for until := time.Now().Add(ts.notesAskWait()); ; {
		id, ending, err := ts.lookForNotes(project)
		if id != "" || err == nil || err == errNotesHeld {
			return id, err
		}
		select {
		case <-ending:
		case <-time.After(100 * time.Millisecond): // it may be given up on (see stillHere)
			if !time.Now().After(until) {
				continue
			}
			// Another project's ask may have given up on it since this one
			// looked, so it always looks once more.
			if last {
				return "", err
			}
			ts.giveUpOnExtraNotes()
			last = true
		}
	}
}

// endExtraNotes tells the editors project's notes wait for to end, again if
// they have been told: restore tells each once, and that can be lost with the
// connection to its holder.
func (ts *Tabs) endExtraNotes(project string) {
	ts.mu.Lock()
	var extra []string
	for id, of := range ts.extraNotes {
		if ts.tabs[id] != nil && (of.any || of.project == project || of.project == anyProject) {
			extra = append(extra, id)
		}
	}
	ts.mu.Unlock()
	for _, id := range extra {
		ts.Close(id)
	}
}

// giveUpOnExtraNotes has the notes no longer wait for an editor that may have
// any project's open and hasn't ended when told to, or no project's would open
// until InOut restarts. One that's known to have a project's is still waited
// for by that project.
func (ts *Tabs) giveUpOnExtraNotes() {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for id, of := range ts.extraNotes {
		if of.any && ts.tabs[id] != nil {
			of.any = false
			ts.extraNotes[id] = of
			log.Printf("server: the notes open in tab %s were told to close and haven't, and whose they are isn't known, so other notes open without waiting for it", id)
		}
	}
}

// lookForNotes is the id of project's notes tab, "" for none. With an error
// there's an editor of them that can't be used, and ending, unless it's nil,
// is closed once it has ended.
func (ts *Tabs) lookForNotes(project string) (id string, ending chan struct{}, err error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for id, of := range ts.extraNotes {
		if of.project != project && !of.any {
			continue
		}
		if e := ts.tabs[id]; e != nil {
			return "", e.done, errNotesClosing // it's told to end by restore, and by each ask
		}
		if _, ok := ts.pending[id]; ok {
			return "", nil, errNotesPending
		}
		// One that can't be reached and may have any project's open isn't
		// waited for, on purpose. It can't be ended before InOut starts again,
		// so every project's notes would be refused until then, for an editor
		// that most likely has none of theirs. A can't type in it either.
		// Restore logs it.
		if _, ok := ts.heldAside[id]; ok && of.project == project {
			return "", nil, errNotesHeld
		}
	}
	is := func(r store.TabRecord) bool { return r.Kind == "notes" && r.ProjectID == project }
	for id, e := range ts.tabs {
		switch {
		case !is(e.tab.Record):
		case e.hungUp:
			return "", e.done, errNotesClosing
		default:
			return id, nil, nil
		}
	}
	for id, r := range ts.pending {
		if is(r) {
			return id, nil, nil
		}
	}
	for _, r := range ts.heldAside {
		if is(r) {
			return "", nil, errNotesHeld
		}
	}
	return "", nil, nil
}

// lockNotes holds project's notes until unlock is called, so one ask at a time
// finds or opens its tab.
func (ts *Tabs) lockNotes(project string) (unlock func()) {
	ts.mu.Lock()
	l := ts.notesLocks[project]
	if l == nil {
		if ts.notesLocks == nil {
			ts.notesLocks = map[string]*sync.Mutex{}
		}
		l = &sync.Mutex{}
		ts.notesLocks[project] = l
	}
	ts.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// ensureNotesTab is the id of project's notes tab ("" is the top level),
// opened when it has none. A project's asks are taken one at a time, so two
// never open two, and another project's don't wait for them. It can wait for an editor that's closing, so it's never called on a
// window's reader.
func (s *Server) ensureNotesTab(project string) (string, error) {
	defer s.tabs.lockNotes(project)()
	if id, err := s.tabs.notesOf(project); id != "" || err != nil {
		return id, err
	}
	tab, err := s.tabs.OpenNotes(project)
	if err != nil {
		return "", err
	}
	if s.tabs.inArchived(project) {
		s.tabs.Close(tab.Record.ID) // archived while it started, so nothing else closes it
		return "", errArchivedMeanwhile
	}
	return tab.Record.ID, nil
}

// notesTabFor is ensureNotesTab for A or a program asking for the notes: an
// archived project has none to open.
func (s *Server) notesTabFor(project string) (string, error) {
	if project != "" {
		p, err := s.project(project)
		if err != nil {
			return "", err
		}
		if p.Archived {
			return "", fmt.Errorf("%s is archived, so its notes can't be opened", p.Name)
		}
	}
	tab, err := s.ensureNotesTab(project)
	if err != nil {
		return "", fmt.Errorf("The notes couldn't be opened: %w", err)
	}
	return tab, nil
}

// goToNotes moves window c to the notes tab of the project m names ("" is the
// top level), opening it when it isn't open, or only opens it with m's Stay.
func (c *client) goToNotes(m protocol.Message) {
	tab, err := c.srv.notesTabFor(m.Project)
	if err != nil {
		c.fail(m.ID, err.Error())
		return
	}
	c.goToOrStay(m, tab)
}

// openNotesFrom is space-open for the notes: every window showing tab caller
// goes to the notes of the project it's in. Opening them can take seconds, so
// a window that has left the tab by then stays where it is.
func (s *Server) openNotesFrom(caller string) error {
	from, err := s.callerRecord("space-open", s.lookTab(caller))
	if err != nil {
		return err
	}
	showing := s.windowsOn
	if from.FloatShell || from.SpaceTab() {
		showing = s.windowsIn // it's over a tab, and isn't that tab's
	}
	windows := showing(from.ID)
	if len(windows) == 0 {
		return s.notOnTab(from.ID)
	}
	tab, err := s.notesTabFor(from.ProjectID)
	if err != nil {
		return err
	}
	still := showing(from.ID)
	windows = slices.DeleteFunc(windows, func(c *client) bool { return !slices.Contains(still, c) })
	s.sendTabsTo(windows)
	for _, w := range windows {
		w.goTo(tab)
	}
	return nil
}

// leaveLocked takes e, told to close, out of the list windows are sent if
// it's a notes tab: keys sent to its editor as it ends would be lost. One that
// doesn't end is listed again by stillHere. ts.mu must be held.
func (ts *Tabs) leaveLocked(e *entry) {
	if e.tab.Record.Kind != "notes" {
		return
	}
	e.closes++
	if e.leaving {
		return
	}
	e.leaving = true
	ts.events.push(Event{EventClosing, e.tab.Record.ID})
}

// stillHere lists e, a notes tab that is about to be hung up, again if it
// hasn't ended after notesEndWait, and it's used as before. That's counted
// from the hangup and not from A closing it, as its holder counts the time to
// killing it from there: keys typed in one about to be killed would be lost.
// One told to close again since is left to that one's count.
func (ts *Tabs) stillHere(e *entry) {
	ts.mu.Lock()
	closes := e.closes
	ts.mu.Unlock()
	time.AfterFunc(ts.notesEnd, func() {
		ts.mu.Lock()
		id := e.tab.Record.ID
		still := ts.tabs[id] == e && e.leaving && e.closes == closes && !ts.closed
		if still {
			e.leaving, e.hungUp, e.why = false, false, ""
		}
		ts.mu.Unlock()
		if still {
			log.Printf("server: the notes in tab %s were told to close and haven't, so they're listed again", id)
			ts.events.push(Event{EventClosing, id})
		}
	})
}

// forWindows is Listed without the notes that are closing.
func (ts *Tabs) forWindows() []*Tab {
	ts.mu.Lock()
	leaving := map[string]bool{}
	for id, e := range ts.tabs {
		leaving[id] = e.leaving
	}
	ts.mu.Unlock()
	return slices.DeleteFunc(ts.Listed(), func(tab *Tab) bool { return leaving[tab.Record.ID] })
}

// hangUpNotes hangs up tm, the notes editor of e, once it has taken the
// screen over, or has had notesDrawWait to. When its holder is stuck and what
// was sent to it has filled its socket, neither asking tm its modes nor closing
// it returns, so listing the editor again (stillHere) waits for neither.
func (ts *Tabs) hangUpNotes(e *entry, tm *term.Term) {
	drawn := make(chan struct{})
	go func() {
		defer close(drawn)
		for until := time.Now().Add(notesDrawWait); !tm.Modes().AltScreen && time.Now().Before(until); {
			time.Sleep(10 * time.Millisecond)
		}
	}()
	select {
	case <-e.done:
		return
	case <-drawn:
	case <-time.After(notesDrawWait):
	}
	ts.stillHere(e) // before Close, which may never return
	tm.Close()
}
