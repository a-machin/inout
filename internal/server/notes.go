package server

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// noteChars are what a note id's last four characters are drawn from.
const noteChars = "abcdefghijklmnopqrstuvwxyz0123456789"

// noteSuffix is four random characters of noteChars. Swapped by tests.
var noteSuffix = func() string {
	b := make([]byte, 4)
	rand.Read(b)
	for i := range b {
		b[i] = noteChars[int(b[i])%len(noteChars)]
	}
	return string(b)
}

// registerNotesCalls adds the op that finds a tab's notes.
func (s *Server) registerNotesCalls() {
	s.calls["notes-path"] = func(caller string, _ json.RawMessage) (any, error) {
		if caller == "" {
			return nil, errors.New("notes have to be asked for from an InOut tab")
		}
		return s.notesPath(caller)
	}
}

// notesPath is the full path of tab id's notes file, <note id>.md in the
// folder paths.Notes gives for its repo, which is the main checkout for a
// worktree. A float's notes are its tab's. The tab is given
// a note id if it has none, and the file is made, headed with the tab's
// name, if it isn't there.
func (s *Server) notesPath(id string) (string, error) {
	if s.tabs.Get(id) == nil {
		return "", errors.New("no such tab")
	}
	id = s.lookTab(id)
	tab := s.tabs.Get(id)
	if tab == nil {
		return "", errors.New("no such tab")
	}
	repo, known := s.tabs.repoForNotes(tab.Record)
	if !known || worktreeCutOff(repo) {
		return "", errors.New("its notes go with its git repo, which can't be found just now: try again in a moment")
	}
	dir := paths.Notes(repo)
	if _, err := os.Stat(dir); err != nil {
		// Never made on a disk that isn't there now.
		if _, err := os.Stat(repo); err != nil {
			return "", fmt.Errorf("the folder its notes go with can't be read: %w", err)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := paths.KeepNotes(repo); err != nil {
		return "", err
	}
	noteID := tab.Record.NoteID
	if noteID == "" {
		fresh := newNoteID(dir)
		s.tabs.update(id, func(r *store.TabRecord) bool {
			if r.NoteID != "" {
				return false // another call gave it one meanwhile
			}
			r.NoteID = fresh
			return true
		})
		if tab = s.tabs.Get(id); tab == nil {
			return "", errors.New("no such tab")
		}
		noteID = tab.Record.NoteID
	}
	path := filepath.Join(dir, noteID+".md")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	switch {
	case errors.Is(err, os.ErrExist):
	case err != nil:
		return "", err
	default:
		_, werr := f.WriteString("# " + tab.Record.Name + "\n")
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return "", werr
		}
	}
	return path, nil
}

// attachNote gives tab id the note noteID, taking it off any other tab in
// the same repo that has it, or with "" leaves the tab with no note (its
// next notes are a new one). Ids are only unique within one repo's notes
// folder, so a tab in another repo keeps its own note of the same id; one
// whose repo isn't known yet loses it, so two tabs never write one note. A
// repo known by a link to it is the same repo.
// The change is all done under one hold of the tabs, so two at once can't
// leave two tabs with one note.
func (ts *Tabs) attachNote(id, noteID string) {
	repo := ""
	if t := ts.Get(id); t != nil {
		repo, _ = ts.repoForNotes(t.Record) // may ask git, so not under ts.mu
	}
	real := map[string]string{"": "", repo: linksFollowed(repo)}
	var changed []string
	for {
		unknown := ""
		changed, unknown = ts.moveNote(id, noteID, repo, real)
		if unknown == "" {
			break
		}
		real[unknown] = linksFollowed(unknown) // reads the disk, so not under ts.mu either
	}
	for _, c := range changed {
		ts.events.push(Event{EventChanged, c})
	}
	if len(changed) > 0 {
		ts.markDirty()
	}
}

// moveNote is attachNote's change, for tab id in repo, and the tabs it
// changed. real is where the paths of repos lead: when that of one with the
// note isn't in it, nothing is changed and unknown is the repo.
func (ts *Tabs) moveNote(id, noteID, repo string, real map[string]string) (changed []string, unknown string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	if e == nil {
		return nil, ""
	}
	var from []string
	for other, o := range ts.tabs {
		if other == id || noteID == "" || o.tab.Record.NoteID != noteID {
			continue
		}
		at, known := real[o.tab.Record.Repo]
		if !known {
			return nil, o.tab.Record.Repo
		}
		if at == "" || real[repo] == "" || at == real[repo] {
			from = append(from, other)
		}
	}
	for _, other := range from {
		ts.tabs[other].tab.Record.NoteID = ""
	}
	changed = from
	if e.tab.Record.NoteID != noteID {
		e.tab.Record.NoteID = noteID
		changed = append(changed, id)
	}
	return changed, ""
}

// linksFollowed is path with its links followed, or path itself when that can't be
// told.
func linksFollowed(path string) string {
	if at, err := filepath.EvalSymlinks(path); err == nil && path != "" {
		return at
	}
	return path
}

// repoForNotes is repoOf for making or giving a note. A tab whose repo is its
// own folder may only be put down as that because git couldn't say, so git is
// asked again, or the note would be left behind once it does.
func (ts *Tabs) repoForNotes(rec store.TabRecord) (repo string, known bool) {
	if rec.Repo == rec.Cwd {
		rec.Repo = ""
	}
	if rec.Repo != "" {
		return rec.Repo, true
	}
	root, answered := ts.roots.atOnce(rec.Cwd)
	return cmp.Or(root, rec.Cwd), answered
}

// worktreeCutOff is whether dir is in a git worktree whose main checkout isn't
// there now, on a disk that's unplugged say. git then says it isn't a repo.
func worktreeCutOff(dir string) bool {
	for {
		git := filepath.Join(dir, ".git")
		if info, err := os.Lstat(git); err == nil {
			if !info.Mode().IsRegular() {
				return false
			}
			b, _ := os.ReadFile(git)
			at, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
			if !ok {
				return false
			}
			if !filepath.IsAbs(at) {
				at = filepath.Join(dir, at)
			}
			_, err = os.Stat(at)
			return err != nil
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// newNoteID is a note id, YYYYMMDD-xxxx, whose file isn't in dir yet.
func newNoteID(dir string) string {
	day := time.Now().Format("20060102")
	for {
		id := day + "-" + noteSuffix()
		// Anything but a file that's there will do: one that can't be
		// checked fails when it's made.
		if _, err := os.Lstat(filepath.Join(dir, id+".md")); err != nil {
			return id
		}
	}
}

// repoOf is rec's repo: its git root (the main checkout for a
// worktree), or its folder outside git. It asks git when the tab's repo
// isn't known yet (just after it started).
func (ts *Tabs) repoOf(rec store.TabRecord) string {
	if rec.Repo != "" {
		return rec.Repo
	}
	if root, _ := ts.roots.atOnce(rec.Cwd); root != "" {
		return root
	}
	return rec.Cwd
}
