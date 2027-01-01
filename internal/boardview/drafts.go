package boardview

import (
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/unseen"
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
	// Began is when a card still to be added was begun, in nanoseconds: it
	// tells one from another, as there can be several.
	Began int64 `json:"began,omitempty"`
}

// key is what d is kept under: its card's ref, or one no card has.
func (d Draft) key() string {
	if d.ID == "" {
		return "+" + strconv.FormatInt(d.Began, 10)
	}
	return refOf(d.Project, d.ID)
}

// Drafts keeps drafts, one for each card, and any number of new ones.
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
		id = "new-" + strconv.FormatInt(d.Began, 10)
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
	m.kept[d.key()] = d
	if err := m.Drafts.Save(d); err != nil {
		m.status = "What you've typed can't be kept if InOut stops: " + err.Error()
	}
}

// dropDraft forgets d, which is on its card or thrown away.
func (m *Model) dropDraft(d Draft) {
	if _, ok := m.kept[d.key()]; ok {
		delete(m.kept, d.key())
		m.Drafts.Drop(d)
	}
}

// changeDraft has what was kept as old be kept as now, never as neither.
func (m *Model) changeDraft(old, now Draft) {
	if err := m.Drafts.Save(now); err != nil {
		return
	}
	delete(m.kept, old.key())
	m.kept[now.key()] = now
	m.Drafts.Drop(old)
}

// sortDrafts takes up what was left from before for the projects that show
// for the first time, and sees to the drafts whose cards have gone.
func (m *Model) sortDrafts() {
	var fresh []string
	for i := range m.lanes {
		if l := &m.lanes[i]; l.Err == "" && !m.drafted[l.Project] {
			m.drafted[l.Project] = true
			fresh = append(fresh, l.Project)
		}
	}
	if len(fresh) > 0 {
		for _, d := range m.Drafts.Load() {
			if _, ok := m.kept[d.key()]; !ok && slices.Contains(fresh, d.Project) {
				m.kept[d.key()] = d
			}
		}
	}
	if e := m.edit; e != nil && e.ref != "" && !m.has(e.ref) {
		if ref, ok := m.movedTo(e.ref); ok {
			if m.reading == e.ref {
				m.reading = ref
			}
			old := e.draft()
			e.ref = ref
			e.project, _ = board.SplitRef(ref)
			if _, ok := m.kept[old.key()]; ok {
				m.changeDraft(old, e.draft())
			}
		}
	}
	for key, d := range m.kept {
		if l := m.laneOf(d.Project); l == nil || l.Err != "" || m.edit != nil && key == m.edit.draft().key() {
			continue // it can't be told yet, or save sees to it
		}
		if d.ID == "" {
			if _, ok := m.added(d); ok { // the add went through as the board stopped
				m.dropDraft(d)
			}
			continue
		}
		if m.has(key) {
			continue
		}
		now := d
		if ref, ok := m.movedTo(key); ok {
			now.Project, now.ID = board.SplitRef(ref)
		} else {
			now.ID, now.Was, now.Began = "", board.Text{}, m.beginning()
		}
		m.changeDraft(d, now)
	}
}

// movedTo is what card ref is called now that it is in another project.
func (m *Model) movedTo(ref string) (string, bool) {
	for i := range m.lanes {
		for _, c := range m.lanes[i].Cards {
			if c.Was == ref {
				return refOf(m.lanes[i].Project, c.ID), true
			}
		}
	}
	return "", false
}

// added is the card that a new one's draft went on the board as.
func (m *Model) added(d Draft) (ref string, ok bool) {
	l := m.laneOf(d.Project)
	if l == nil {
		return "", false
	}
	title := unseen.TypedLine(d.Title)
	for _, c := range l.Cards {
		if c.Title == title && c.Notes == strings.TrimSpace(d.Notes) && c.Added >= d.Began/int64(time.Second) {
			return refOf(l.Project, c.ID), true
		}
	}
	return "", false
}

// beginning is the time for a new card begun now, later than any other's.
func (m *Model) beginning() int64 {
	at := m.now().UnixNano()
	for _, d := range m.kept {
		at = max(at, d.Began+1)
	}
	return at
}

// newDraft is the first new card begun and not added.
func (m *Model) newDraft() (first Draft, ok bool) {
	for _, d := range m.kept {
		if d.ID == "" && (!ok || d.Began < first.Began) {
			first, ok = d, true
		}
	}
	return first, ok
}

func (m *Model) has(ref string) bool {
	_, ok := m.card(ref)
	return ok
}

// draftLine is what the foot says of the new cards begun and not added.
func (m *Model) draftLine() string {
	d, ok := m.newDraft()
	if !ok {
		return ""
	}
	n := 0
	for _, d := range m.kept {
		if d.ID == "" {
			n++
		}
	}
	line := "draft › "
	if n > 1 {
		line = fmt.Sprintf("1 of %d drafts › ", n)
	}
	return line + strings.Join(strings.Fields(clean(strings.ReplaceAll(d.Title+" "+d.Notes, "\n", " "))), " ")
}

// Close keeps what is being typed, for the program ending however it ends.
func (m *Model) Close() { m.keepDraft() }
