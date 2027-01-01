// Package work keeps the projects: pieces of work, each with its own folder.
package work

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/unseen"
)

// Project is a piece of work with its own folder.
type Project struct {
	ID      string `json:"id"` // slug of Name
	Name    string `json:"name"`
	Created int64  `json:"created"`        // unix seconds
	Main    string `json:"main,omitempty"` // main agent's tab id
	// MainFinished is set when an agent closed the project's main agent and
	// left the project open. Until it has another, a window asks before
	// starting one.
	MainFinished bool   `json:"mainFinished,omitempty"`
	Ticket       string `json:"ticket,omitempty"`
	Archived     bool   `json:"archived,omitempty"`
	// Active is when a session in the project last started, woke or finished
	// (unix seconds). Zero in older files; LastActive falls back to Created.
	Active int64 `json:"active,omitempty"`
	// ArchivedAt is when the project was archived (unix seconds).
	ArchivedAt int64 `json:"archivedAt,omitempty"`
	// TabsKept is set on a project that archived itself for being quiet: its
	// tabs are still open, hidden with it, and stay so over a restart. One
	// archived by hand had them closed.
	TabsKept bool `json:"tabsKept,omitempty"`
	// Standing is set on a project the settings have InOut keep (see
	// SetStanding), so it's known as one when they can't be read.
	Standing bool `json:"standing,omitempty"`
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
	// ForumNewFrom is the id of the first post that was new when A last came
	// to the forum after some had waited, which is where its list of what's
	// new starts.
	ForumNewFrom string `json:"forumNewFrom,omitempty"`
	// LastTab is the id of the project's tab A was last on.
	LastTab string `json:"lastTab,omitempty"`
	// AboutAsked is set once the project's main agent has been asked to say
	// what the project is about, so it's asked only once.
	AboutAsked bool `json:"aboutAsked,omitempty"`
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
	return s.CreateAfter(name, ticket, now, func(string) {})
}

// CreateAfter is Create with first called on the new project's id before
// there's a project with it. An earlier one can have had that id, when the file
// was lost.
func (s *Store) CreateAfter(name, ticket string, now time.Time, first func(id string)) (Project, error) {
	base := Slug(name)
	if base == "" {
		base = "project"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.freeID(base)
	for done := ""; done != id; id = s.freeID(base) {
		done = id
		s.mu.Unlock() // first may wait for something that waits for this
		first(id)
		s.mu.Lock()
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

// freeID is base, or the first of base-2, base-3 and so on that no project has.
// s.mu must be held.
func (s *Store) freeID(base string) string {
	id := base
	for n := 2; s.index(id) >= 0; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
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

// FindByName is the project called name. If several match, it is the oldest one that
// isn't archived (for the same creation time, the earlier in the store). An archived
// one is returned only when every match is archived, and then the oldest of them. One
// that only looks the same (SameName) is found when none has the name itself.
func (s *Store) FindByName(name string) (Project, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	itself := func(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }
	for _, same := range []func(a, b string) bool{itself, SameName} {
		best := -1
		for i, p := range s.list {
			if !same(p.Name, name) {
				continue
			}
			if best < 0 || p.Archived != s.list[best].Archived && !p.Archived ||
				p.Archived == s.list[best].Archived && p.Created < s.list[best].Created {
				best = i
			}
		}
		if best >= 0 {
			return s.list[best], true
		}
	}
	return Project{}, false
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
	return s.change(id, func(p *Project) { p.Main, p.MainFinished = tab, false })
}

// FinishMain records that an agent closed the project's main agent (see
// Project.MainFinished).
func (s *Store) FinishMain(id string) error {
	return s.change(id, func(p *Project) { p.MainFinished = true })
}

// SetAboutAsked records that the project's main agent has been asked what the
// project is about, and reports whether it hadn't been: of two calls at once,
// one is first.
func (s *Store) SetAboutAsked(id string) (first bool, err error) {
	err = s.change(id, func(p *Project) { first, p.AboutAsked = !p.AboutAsked, true })
	return first, err
}

// SetRepo records the git root chosen for the project. It forgets LastRepo,
// so clearing the repo ("") doesn't bring an old one back.
func (s *Store) SetRepo(id, repo string) error {
	return s.change(id, func(p *Project) { p.Repo, p.LastRepo = repo, "" })
}

// KeepRepo is SetRepo for a project with no repo chosen that isn't a repo's
// home, and does nothing to another.
func (s *Store) KeepRepo(id, repo string) error {
	return s.change(id, func(p *Project) {
		if p.Repo == "" && p.Home == "" {
			p.Repo, p.LastRepo = repo, ""
		}
	})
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

// SetForumLook records how many forum posts A has seen, and the first that
// was new to them.
func (s *Store) SetForumLook(id string, n int, newFrom string) error {
	return s.change(id, func(p *Project) { p.ForumSeen, p.ForumNewFrom = n, newFrom })
}

// SetLastTab records the project's tab A was last on.
func (s *Store) SetLastTab(id, tab string) error {
	return s.change(id, func(p *Project) { p.LastTab = tab })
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

// SetStanding marks the projects called one of names (SameName) as standing, and
// no others. With no names it changes
// nothing: settings that can't be read give none.
func (s *Store) SetStanding(names []string) error {
	if len(names) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, changed := append([]Project(nil), s.list...), false
	for i := range s.list {
		p, standing := &s.list[i], false
		for _, name := range names {
			standing = standing || SameName(p.Name, name)
		}
		if p.Standing != standing {
			p.Standing, changed = standing, true
		}
	}
	if !changed {
		return nil
	}
	if err := s.save(); err != nil {
		s.list = old
		return err
	}
	return nil
}

// StartClocks counts every project that has no recorded activity, as in a
// file from before it was kept, as active at now. Going by when it was made
// would have one in use today look long quiet.
func (s *Store) StartClocks(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, changed := append([]Project(nil), s.list...), false
	for i := range s.list {
		if p := &s.list[i]; p.Active == 0 && !p.Archived {
			p.Active, changed = now.Unix(), true
		}
	}
	if !changed {
		return nil
	}
	if err := s.save(); err != nil {
		s.list = old
		return err
	}
	return nil
}

// Archive marks the project archived now. Its folder stays.
func (s *Store) Archive(id string) error { return s.ArchiveAt(id, time.Now()) }

// ArchiveAt marks the project archived at now. Its folder stays.
func (s *Store) ArchiveAt(id string, now time.Time) error {
	return s.change(id, func(p *Project) {
		p.Archived = true
		p.ArchivedAt = now.Unix()
		p.TabsKept = false
	})
}

// ErrNameInUse is a project that can't have a name, or come back with its
// own, because another that isn't archived has it.
var ErrNameInUse = errors.New("rename one of them first")

// RestoreAt brings an archived project back and counts it as active at now,
// so it isn't archived again for being idle straight away. Closed sessions
// aren't reopened. It is refused with ErrNameInUse while another project that
// isn't archived has its name (compared as Rename does), so no two live
// projects share one.
func (s *Store) RestoreAt(id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return fmt.Errorf("no project %q", id)
	}
	if other, taken := s.nameTaken(id, s.list[i].Name); taken {
		return fmt.Errorf("can't restore %q: another project is called %q; %w", s.list[i].Name, other, ErrNameInUse)
	}
	return s.restoreLocked(i, s.list[i].Name, now)
}

// RestoreRenamed is RestoreAt for a project that has to come back, as a
// session in it is working or needs answering: while its name is in use it
// gets the first of "name (2)", "name (3)" and so on that isn't.
func (s *Store) RestoreRenamed(id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return fmt.Errorf("no project %q", id)
	}
	was := strings.TrimSpace(s.list[i].Name)
	name := s.list[i].Name
	for n := 2; ; n++ {
		if _, taken := s.nameTaken(id, name); !taken {
			return s.restoreLocked(i, name, now)
		}
		name = fmt.Sprintf("%s (%d)", was, n)
	}
}

// restoreLocked brings s.list[i] back called name. A repo's home comes back as
// an ordinary project if the repo has another home by now. s.mu must be held.
func (s *Store) restoreLocked(i int, name string, now time.Time) error {
	old := s.list[i]
	p := &s.list[i]
	p.Name, p.Archived, p.ArchivedAt, p.TabsKept, p.MainFinished, p.Active = name, false, 0, false, false, now.Unix()
	for j, other := range s.list {
		if j != i && !other.Archived && p.Home != "" && other.Home == p.Home {
			p.Home = "" // the repo has had another home since
			break
		}
	}
	if err := s.save(); err != nil {
		s.list[i] = old
		return err
	}
	return nil
}

// nameTaken is the name of a project other than id that isn't archived and
// is called name, ignoring case, spaces at either end and what doesn't show, as two
// that look the same couldn't be told apart. s.mu must be held.
func (s *Store) nameTaken(id, name string) (string, bool) {
	for _, p := range s.list {
		if p.ID != id && !p.Archived && SameName(p.Name, name) {
			return p.Name, true
		}
	}
	return "", false
}

// SameName is whether two names are the same to look at.
func SameName(a, b string) bool { return unseen.Alike(a, b) }

// NameTooLong is why name can't be a project's, nil when it can.
func NameTooLong(name string) error {
	if n := utf8.RuneCountInString(name); n > claude.OneLineLength {
		return fmt.Errorf("a project's name is at most %d characters, and this is %d", claude.OneLineLength, n)
	}
	return nil
}

// Rename gives the project a new name (its id stays). The name is kept as it
// was typed, on one line, and can't be empty or the name of another project
// that isn't archived (compared as FindByName does); an archived project's
// name can be reused, and a project can be given its own name again.
func (s *Store) Rename(id, name string) error {
	name = unseen.TypedLine(name)
	if name == "" {
		return fmt.Errorf("a project needs a name")
	}
	if err := NameTooLong(name); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return fmt.Errorf("no project %q", id)
	}
	if other, taken := s.nameTaken(id, name); taken {
		return fmt.Errorf("another project is called %q", other)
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
	s.list[i].TabsKept = true
	if err := s.save(); err != nil {
		s.list[i] = old
		return false, err
	}
	return true, nil
}
