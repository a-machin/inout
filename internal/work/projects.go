// Package work keeps the projects: pieces of work, each with its own folder.
package work

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// Project is a piece of work with its own folder.
type Project struct {
	ID       string `json:"id"` // slug of Name
	Name     string `json:"name"`
	Created  int64  `json:"created"`        // unix seconds
	Main     string `json:"main,omitempty"` // main agent's tab id
	Ticket   string `json:"ticket,omitempty"`
	Archived bool   `json:"archived,omitempty"`
	// Active is when a session in the project last started, woke or finished
	// (unix seconds). Zero in older files; LastActive falls back to Created.
	Active int64 `json:"active,omitempty"`
	// ArchivedAt is when the project was archived (unix seconds).
	ArchivedAt int64 `json:"archivedAt,omitempty"`
}

// LastActive is when the project last had activity, or when it was created
// if no activity was ever recorded.
func (p Project) LastActive() time.Time {
	if p.Active == 0 {
		return time.Unix(p.Created, 0)
	}
	return time.Unix(p.Active, 0)
}

// Store is the projects saved at a path as a JSON list. It is safe for
// concurrent use, but only one process should write the file.
type Store struct {
	path string
	mu   sync.Mutex
	list []Project
}

// Open reads the store at path. A missing file is an empty store; a file
// that is not a list of projects is an error, so it is never overwritten.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.list); err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return s, nil
}

// Slug is name in lower case with each run of other characters as one "-".
func Slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	return b.String()
}

// Create adds a project and makes its folder with an empty briefs folder.
// A name whose slug is taken gets -2, -3 and so on.
func (s *Store) Create(name, ticket string, now time.Time) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	base := Slug(name)
	if base == "" {
		base = "project"
	}
	id := base
	for n := 2; s.index(id) >= 0; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	if err := os.MkdirAll(filepath.Join(paths.ProjectDir(id), "briefs"), 0o700); err != nil {
		return Project{}, err
	}
	p := Project{ID: id, Name: name, Created: now.Unix(), Ticket: ticket}
	s.list = append(s.list, p)
	if err := s.save(); err != nil {
		s.list = s.list[:len(s.list)-1]
		return Project{}, err
	}
	return p, nil
}

// Get is the project with id.
func (s *Store) Get(id string) (Project, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.index(id); i >= 0 {
		return s.list[i], true
	}
	return Project{}, false
}

// FindByName is the project called name, ignoring case and spaces at either
// end. If several match, it is the oldest one that isn't archived (for the
// same creation time, the earlier in the store). An archived one is
// returned only when every match is archived, and then the oldest of them.
func (s *Store) FindByName(name string) (Project, bool) {
	want := strings.TrimSpace(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	best := -1
	for i, p := range s.list {
		if !strings.EqualFold(strings.TrimSpace(p.Name), want) {
			continue
		}
		if best < 0 {
			best = i
			continue
		}
		b := s.list[best]
		if p.Archived != b.Archived {
			if !p.Archived {
				best = i
			}
			continue
		}
		if p.Created < b.Created {
			best = i
		}
	}
	if best < 0 {
		return Project{}, false
	}
	return s.list[best], true
}

// List is every project in creation order, archived ones last.
func (s *Store) List() []Project {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Project(nil), s.list...)
	sort.SliceStable(out, func(i, j int) bool { return !out[i].Archived && out[j].Archived })
	return out
}

// SetMain records the tab id of the project's main agent.
func (s *Store) SetMain(id, tab string) error {
	return s.change(id, func(p *Project) { p.Main = tab })
}

// Touch records activity in the project at now. It only moves forward, and
// saves nothing when now is not later than the recorded time.
func (s *Store) Touch(id string, now time.Time) error {
	s.mu.Lock()
	i := s.index(id)
	if i >= 0 && s.list[i].Active >= now.Unix() {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	return s.change(id, func(p *Project) {
		if now.Unix() > p.Active {
			p.Active = now.Unix()
		}
	})
}

// Archive marks the project archived now. Its folder stays.
func (s *Store) Archive(id string) error { return s.ArchiveAt(id, time.Now()) }

// ArchiveAt marks the project archived at now. Its folder stays.
func (s *Store) ArchiveAt(id string, now time.Time) error {
	return s.change(id, func(p *Project) {
		p.Archived = true
		p.ArchivedAt = now.Unix()
	})
}

// Restore brings an archived project back, as active now.
func (s *Store) Restore(id string) error { return s.RestoreAt(id, time.Now()) }

// RestoreAt brings an archived project back and counts it as active at now,
// so it is not archived again for being idle straight away.
func (s *Store) RestoreAt(id string, now time.Time) error {
	return s.change(id, func(p *Project) {
		p.Archived = false
		p.ArchivedAt = 0
		p.Active = now.Unix()
	})
}

func (s *Store) change(id string, f func(*Project)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return fmt.Errorf("no project %q", id)
	}
	old := s.list[i]
	f(&s.list[i])
	if err := s.save(); err != nil {
		s.list[i] = old
		return err
	}
	return nil
}

func (s *Store) index(id string) int {
	for i, p := range s.list {
		if p.ID == id {
			return i
		}
	}
	return -1
}

// save writes the list; the caller holds s.mu.
func (s *Store) save() error {
	data, err := json.MarshalIndent(s.list, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(s.path), 0o700)
	}
	if err == nil {
		err = store.WriteFile(s.path, data)
	}
	if err != nil {
		return fmt.Errorf("saving %s: %w", s.path, err)
	}
	return nil
}

// ArchiveIfQuiet archives the project at now, as ArchiveAt does, but only
// while its Active is still active and it isn't archived already. It says
// whether it archived it. Activity recorded since the caller read Active
// wins.
func (s *Store) ArchiveIfQuiet(id string, active int64, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return false, fmt.Errorf("no project %q", id)
	}
	if s.list[i].Archived || s.list[i].Active != active {
		return false, nil
	}
	old := s.list[i]
	s.list[i].Archived = true
	s.list[i].ArchivedAt = now.Unix()
	if err := s.save(); err != nil {
		s.list[i] = old
		return false, err
	}
	return true, nil
}
