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
	"time"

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

// notesEndWait is how long a notes editor that was asked to end has. It's
// more than its holder gives it before killing it.
const notesEndWait = 5 * time.Second

// notesDrawWait is how long one that has just started has to take the
// screen over before it's asked to end: until then it may not listen for that,
// and would go with what was typed at it.
const notesDrawWait = 2 * time.Second

// Why a project's notes can't be opened now. The first two pass.
var (
	errNotesClosing  = errors.New("the notes are still closing")
	errNotesPending  = errors.New("the notes are still being brought back")
	errNotesHeld     = errors.New("the notes are open but can't be reached")
	errNotesArchived = errors.New("the project was archived")
)

// asNotes is rec, a notes tab's record, running this build's notes editor
// with the theme's colours in its environment. Restore and reload use it too,
// so a notes tab comes back as the notes.
func asNotes(rec store.TabRecord) store.TabRecord {
	rec.Kind, rec.Space, rec.FloatOf = "notes", projectNotesSpace, ""
	rec.Argv = []string{inoutBin(), "builtin", "notes", "notebook"}
	rec.Env = theme.Env(theme.Default())
	rec.Name, rec.Renamed = notesTabName, true
	return rec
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
// kept, and a notes tab that's there already before either. The ids of the
// others, and of any whose tab has gone, are in extra: they're left as they
// were, for restore to end. Done again it changes nothing more, so a start
// that stops part-way is safe.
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
	for i, r := range all {
		if r.Kind == "notes" || r.Space != projectNotesSpace {
			continue
		}
		owner, there := owners[r.FloatOf]
		if !there || has[owner.ProjectID] {
			extra = append(extra, r.ID)
			continue
		}
		has[owner.ProjectID] = true
		all[i] = asNotes(r)
		all[i].ProjectID = owner.ProjectID
	}
	return all, extra
}

// extraProjects is the project whose notes each of extra (see oldNotes) has
// open, by id.
func extraProjects(records []store.TabRecord, extra []string) map[string]string {
	projectOf, floatOf := map[string]string{}, map[string]string{}
	for _, r := range records {
		projectOf[r.ID], floatOf[r.ID] = r.ProjectID, r.FloatOf
	}
	out := map[string]string{}
	for _, id := range extra {
		project, there := projectOf[floatOf[id]]
		if !there {
			project = anyProject
		}
		out[id] = project
	}
	return out
}

// OpenNotes starts the notes tab of project ("" is the top level), in the
// project's folder, at its root with no parent, opened by nobody, so no
// session may type into or close it. The caller makes sure there isn't one
// already (notesOf).
func (ts *Tabs) OpenNotes(project string) (*Tab, error) {
	dir := paths.Harness()
	if project != "" {
		dir = paths.ProjectDir(project)
	}
	return ts.add(asNotes(store.TabRecord{ID: newID(), ProjectID: project, Cwd: usableDir(dir)}), "", false)
}

// notesOf is the id of project's notes tab, or "" when it has none. One
// that's on its way out is waited for, so that the next editor reads what it
// saved, and so is one still to be brought back. ts.notesMu must be held.
func (ts *Tabs) notesOf(project string) (string, error) {
	for until := time.Now().Add(notesEndWait); ; {
		id, ending, err := ts.lookForNotes(project)
		if id != "" || err == nil || err == errNotesHeld {
			return id, err
		}
		select {
		case <-ending:
		case <-time.After(100 * time.Millisecond): // it may be given up on (see leaveLocked)
			if time.Now().After(until) {
				return "", err
			}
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
		if of != project && of != anyProject {
			continue
		}
		if e := ts.tabs[id]; e != nil {
			return "", e.done, errNotesClosing // restore asks it to end
		}
		if _, ok := ts.pending[id]; ok {
			return "", nil, errNotesPending
		}
		if _, ok := ts.heldAside[id]; ok && of == project {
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
	for _, r := range ts.pending {
		if is(r) {
			return "", nil, errNotesPending
		}
	}
	for _, r := range ts.heldAside {
		if is(r) {
			return "", nil, errNotesHeld
		}
	}
	return "", nil, nil
}

// ensureNotesTab is the id of project's notes tab ("" is the top level),
// opened when it has none. Asks are taken one at a time, so two never open
// two. It can wait for an editor that's closing, so it's never called on a
// window's reader.
func (s *Server) ensureNotesTab(project string) (string, error) {
	s.tabs.notesMu.Lock()
	defer s.tabs.notesMu.Unlock()
	if id, err := s.tabs.notesOf(project); id != "" || err != nil {
		return id, err
	}
	tab, err := s.tabs.OpenNotes(project)
	if err != nil {
		return "", err
	}
	if s.tabs.inArchived(project) {
		s.tabs.Close(tab.Record.ID) // archived while it started, so nothing else closes it
		return "", errNotesArchived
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
// goes to the notes of the project it's in.
func (s *Server) openNotesFrom(caller string) error {
	from, err := s.callerRecord("space-open", s.lookTab(caller))
	if err != nil {
		return err
	}
	windows := s.windowsOn(from.ID)
	if from.FloatShell {
		windows = s.windowsIn(from.ID) // it's over a tab, and isn't that tab's
	}
	if len(windows) == 0 {
		return errors.New("no window is showing that tab")
	}
	tab, err := s.notesTabFor(from.ProjectID)
	if err != nil {
		return err
	}
	s.sendTabsTo(windows)
	for _, w := range windows {
		w.goTo(tab)
	}
	return nil
}

// leaveLocked takes e, told to close, out of the list windows are sent if
// it's a notes tab: keys sent to its editor as it ends would be lost. One that
// hasn't ended after notesEndWait is listed and used as before. ts.mu must be
// held.
func (ts *Tabs) leaveLocked(e *entry) {
	if e.tab.Record.Kind != "notes" || e.leaving {
		return
	}
	e.leaving = true
	id := e.tab.Record.ID
	ts.events.push(Event{EventClosing, id})
	time.AfterFunc(notesEndWait, func() {
		ts.mu.Lock()
		still := ts.tabs[id] == e && !ts.closed
		if still {
			e.leaving, e.hungUp = false, false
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
// screen over, or has had notesDrawWait to.
func hangUpNotes(e *entry, tm *term.Term) {
	for until := time.Now().Add(notesDrawWait); !tm.Modes().AltScreen && time.Now().Before(until); {
		select {
		case <-e.done:
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
	tm.Close()
}
