package view

// This file reads what the view draws: the record beside the tab's notes,
// which of its folds are open, and the tabs.

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// recordKind is what the record is.
type recordKind int

const (
	kindNone    recordKind = iota // no record yet
	kindDossier                   // a tab's record
	kindAsk                       // an Ask's answer card
	kindText                      // only the plain text could be read
)

// snapshot is everything the view draws, read at once.
type snapshot struct {
	path    string // the note
	err     error  // why the note couldn't be found
	kind    recordKind
	dossier record.Dossier
	card    record.AskCard
	text    string
	folds   map[string]bool
	self    Tab
	parent  *Tab
	streams []workstream
	ask     askInfo
}

// read is everything the view draws: the note (asked for until it's
// known), its record, which folds are open, and the tabs.
func read(src Source, o Options, path string) snapshot {
	s := snapshot{path: path}
	tabs, listErr := src.Tabs()
	for i := range tabs {
		t := &tabs[i]
		t.Name, t.NeedsYou = notesfile.Clean(t.Name), notesfile.Clean(t.NeedsYou)
		if t.ID == o.Owner {
			s.self = *t
		}
	}
	// The tab's note can change while this runs (the notes picker attaches
	// another, or moves this one off), so the list's is taken each time.
	// A tab with no note is given one by InOut.
	if s.self.Notes != "" {
		s.path = s.self.Notes
	} else if s.path == "" || (listErr == nil && s.self.ID != "") {
		if s.path, s.err = src.NotesPath(); s.err != nil {
			return s
		}
	}
	if rec, ok := notesfile.ReadRecord(s.path); ok && rec.Ask {
		s.kind, s.card = kindAsk, rec.Card
	} else if ok {
		s.kind, s.dossier = kindDossier, rec.Dossier
	} else if b, err := os.ReadFile(notesfile.ClaudeMD(s.path)); err == nil && strings.TrimSpace(string(b)) != "" {
		s.kind, s.text = kindText, strings.TrimRight(string(b), "\n")
	}
	s.folds = readFolds(notesfile.Folds(s.path))
	if listErr != nil {
		return s
	}
	for _, t := range tabs {
		if s.self.Parent != "" && t.ID == s.self.Parent {
			s.parent = &t
		}
	}
	if s.kind == kindAsk {
		s.ask = readAsk(o.DataDir, o.Owner, s.self.State, o.AskHours, o.Now())
	} else {
		s.streams = workstreamsOf(tabs, o.Owner)
	}
	return s
}

// readFolds is which folds a folds file says are open: only those set to
// true, so one of another type is closed.
func readFolds(path string) map[string]bool {
	open := map[string]bool{}
	b, err := os.ReadFile(path)
	if err != nil {
		return open
	}
	var raw map[string]json.RawMessage
	json.Unmarshal(b, &raw)
	for _, f := range folds {
		open[f.name] = string(raw[f.name]) == "true"
	}
	return open
}

// writeFolds keeps which folds are open beside the note, {} when none
// are, through a temporary file and a rename.
func writeFolds(path string, open map[string]bool) error {
	keep := map[string]bool{}
	for name, isOpen := range open {
		if isOpen {
			keep[name] = true
		}
	}
	b, _ := json.Marshal(keep)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
