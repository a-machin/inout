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

	"github.com/AaronMachin/inout/internal/claude"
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
	// Repo is the git root A chose for the project, "" until one is stored.
	Repo string `json:"repo,omitempty"`
	// LastRepo is the git root the project's tabs were in when it was last
	// archived. It stands in for Repo while no tab of the project gives one.
	LastRepo string `json:"lastRepo,omitempty"`
	// Home is the git root of the repo this project is the home of, or "".
	// Its main agent is that repo's main agent, and its board the lane for
	// cards about the repo itself. A repo has one home at most.
	Home string `json:"home,omitempty"`
	// ForumSeen is how many forum posts A had seen when a window last
	// opened the project's forum.
	ForumSeen int `json:"forumSeen,omitempty"`
	// LastTab is the id of the project's tab A was last on.
	LastTab string `json:"lastTab,omitempty"`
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

// SetRepo records the git root chosen for the project. It forgets LastRepo,
// so clearing the repo ("") doesn't bring an old one back.
func (s *Store) SetRepo(id, repo string) error {
	return s.change(id, func(p *Project) { p.Repo, p.LastRepo = repo, "" })
}

// SetLastRepo records the git root the project's tabs were in.
func (s *Store) SetLastRepo(id, repo string) error {
	return s.change(id, func(p *Project) { p.LastRepo = repo })
}

// SetHome makes project id the home of repo, or with repo "" of none. It is
// refused while another project that isn't archived is that repo's home.
func (s *Store) SetHome(id, repo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return fmt.Errorf("no project %q", id)
	}
	for _, p := range s.list {
		if repo != "" && p.ID != id && !p.Archived && p.Home == repo {
			return fmt.Errorf("%q is already the home of %s", p.Name, repo)
		}
	}
	old := s.list[i]
	s.list[i].Home = repo
	if err := s.save(); err != nil {
		s.list[i] = old
		return err
	}
	return nil
}

// HomeOf is the project that is repo's home and isn't archived.
func (s *Store) HomeOf(repo string) (Project, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.list {
		if repo != "" && p.Home == repo && !p.Archived {
			return p, true
		}
	}
	return Project{}, false
}

// SetForumSeen records how many forum posts A has seen.
func (s *Store) SetForumSeen(id string, n int) error {
	return s.change(id, func(p *Project) { p.ForumSeen = n })
}

// SetLastTab records the project's tab A was last on.
func (s *Store) SetLastTab(id, tab string) error {
	return s.change(id, func(p *Project) { p.LastTab = tab })
}

// Archive marks the project archived. Its folder stays.
func (s *Store) Archive(id string) error {
	return s.change(id, func(p *Project) { p.Archived = true })
}

// Restore clears the project's archived mark. Its sessions aren't reopened.
// It is refused while another project that isn't archived has its name
// (compared as Rename does), so no two live projects share one. A repo's home
// comes back as an ordinary project if the repo has another home by now.
func (s *Store) Restore(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return fmt.Errorf("no project %q", id)
	}
	name := strings.TrimSpace(s.list[i].Name)
	for _, p := range s.list {
		if p.ID != id && !p.Archived && strings.EqualFold(strings.TrimSpace(p.Name), name) {
			return fmt.Errorf("can't restore %q: another project is called %q; rename one of them first", s.list[i].Name, p.Name)
		}
	}
	old := s.list[i]
	s.list[i].Archived = false
	for _, p := range s.list {
		if p.ID != id && !p.Archived && p.Home != "" && p.Home == s.list[i].Home {
			s.list[i].Home = "" // the repo has had another home since
			break
		}
	}
	if err := s.save(); err != nil {
		s.list[i] = old
		return err
	}
	return nil
}

// Rename gives the project a new name (its id stays). The name is made one
// line with claude.OneLine and can't be empty or the name of another project
// that isn't archived (compared as FindByName does); an archived project's
// name can be reused, and a project can be given its own name again.
func (s *Store) Rename(id, name string) error {
	name = claude.OneLine(name)
	if name == "" {
		return fmt.Errorf("a project needs a name")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return fmt.Errorf("no project %q", id)
	}
	for _, p := range s.list {
		if p.ID != id && !p.Archived && strings.EqualFold(strings.TrimSpace(p.Name), name) {
			return fmt.Errorf("another project is called %q", p.Name)
		}
	}
	old := s.list[i]
	s.list[i].Name = name
	if err := s.save(); err != nil {
		s.list[i] = old
		return err
	}
	return nil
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
