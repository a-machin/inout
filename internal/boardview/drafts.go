package boardview

import (
	"encoding/json"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/store"
)

// This file is what keeps what A types in the editor until it's on a card:
// a file for each card, written while they type. So the tab closing, InOut
// stopping or the Mac going leaves it there, for the next time that card is
// edited.

// draftEvery is how long after a key what's typed is written, with all that
// was typed meanwhile. A var so tests needn't wait.
var draftEvery = 400 * time.Millisecond

// Draft is what has been typed for a card and isn't on it yet.
type Draft struct {
	Project string     `json:"project"`
	ID      string     `json:"id,omitempty"` // "" for a card still to be added
	Title   string     `json:"title"`
	Notes   string     `json:"notes"`
	Was     board.Text `json:"was"` // the card when the edit began
}

// Drafts keeps drafts, one for each card and one new card for each project.
type Drafts interface {
	Load() []Draft
	Save(d Draft) error
	Drop(d Draft)
}

// draftDir is Drafts as files in a folder.
type draftDir string

func (dir draftDir) path(d Draft) string {
	id := d.ID
	if id == "" {
		id = "new"
	}
	return filepath.Join(string(dir), url.PathEscape(d.Project)+"."+url.PathEscape(id)+".json")
}

func (dir draftDir) Load() []Draft {
	paths, _ := filepath.Glob(filepath.Join(string(dir), "*.json"))
	var out []Draft
	for _, p := range paths {
		var d Draft
		data, err := os.ReadFile(p)
		if err == nil {
			err = json.Unmarshal(data, &d)
		}
		if err != nil {
			log.Printf("board: can't read the draft %s: %v", p, err)
			continue
		}
		out = append(out, d)
	}
	return out
}

func (dir draftDir) Save(d Draft) error {
	if err := os.MkdirAll(string(dir), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return store.WriteFile(dir.path(d), data)
}

func (dir draftDir) Drop(d Draft) { os.Remove(dir.path(d)) }

// noDrafts keeps none, for a Model given no Drafts.
type noDrafts struct{}

func (noDrafts) Load() []Draft    { return nil }
func (noDrafts) Save(Draft) error { return nil }
func (noDrafts) Drop(Draft)       {}

// draftMsg is time to write what has been typed.
type draftMsg struct{}

// typedSome has what's in the editor written soon.
func (m *Model) typedSome() tea.Cmd {
	if m.edit == nil || m.edit.saving {
		return nil
	}
	m.edit.saving = true
	return tea.Tick(draftEvery, func(time.Time) tea.Msg { return draftMsg{} })
}

// keepDraft writes what's in the editor, or takes the draft away when there
// is nothing in it that isn't on the card.
func (m *Model) keepDraft() {
	e := m.edit
	if e == nil {
		return
	}
	e.saving = false
	if !e.changed() {
		m.dropDraft(e.draft())
		return
	}
	d := e.draft()
	m.kept[e.ref] = d
	if err := m.Drafts.Save(d); err != nil {
		m.status = "What you've typed can't be kept if InOut stops: " + err.Error()
	}
}

// dropDraft forgets d, which is on its card or thrown away.
func (m *Model) dropDraft(d Draft) {
	ref := ""
	if d.ID != "" {
		ref = refOf(d.Project, d.ID)
	}
	if _, ok := m.kept[ref]; ok {
		delete(m.kept, ref)
		m.Drafts.Drop(d)
	}
}

// loadDrafts takes up what was left from before for the projects shown. One
// whose card has gone is a new card's, unless there's one of those already.
func (m *Model) loadDrafts() {
	m.kept = map[string]Draft{}
	for _, d := range m.Drafts.Load() {
		here := false
		for i := range m.lanes {
			here = here || m.lanes[i].Project == d.Project && m.lanes[i].Err == ""
		}
		if !here {
			continue
		}
		if d.ID == "" {
			m.kept[""] = d
			continue
		}
		if ref := refOf(d.Project, d.ID); m.has(ref) {
			m.kept[ref] = d
		}
	}
	for _, d := range m.Drafts.Load() {
		if d.ID == "" || m.has(refOf(d.Project, d.ID)) || m.kept[""] != (Draft{}) {
			continue
		}
		for i := range m.lanes {
			if m.lanes[i].Project == d.Project && m.lanes[i].Err == "" {
				gone := d
				d.ID, d.Was = "", board.Text{}
				if m.Drafts.Save(d) == nil {
					m.Drafts.Drop(gone)
				}
				m.kept[""] = d
				break
			}
		}
	}
}

func (m *Model) has(ref string) bool {
	_, ok := m.card(ref)
	return ok
}

// draftLine is what the foot says of a new card begun and not added.
func (m *Model) draftLine() string {
	d, ok := m.kept[""]
	if !ok {
		return ""
	}
	return "draft › " + strings.Join(strings.Fields(clean(strings.ReplaceAll(d.Title+" "+d.Notes, "\n", " "))), " ")
}

// Close keeps what is being typed, for the program ending however it ends.
func (m *Model) Close() { m.keepDraft() }
