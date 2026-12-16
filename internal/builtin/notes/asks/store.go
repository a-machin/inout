// Package asks keeps the Asks: questions for a Claude in a tab of its own.
// It has the record of each Ask (asks.json), the floatterm's earlier Asks
// read into it once, the system prompt an Ask starts with, and when an Ask
// closes.
package asks

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// maxKept is how many Asks the store keeps, the newest.
const maxKept = 500

// Ask is one Ask. Times are unix seconds, 0 for never. AnsweredAt is the
// closing clock (keeping and letting go restarts it); RepliedAt is when
// Claude last answered and SeenAt when A last went to it, so it's unread
// while RepliedAt is later. Open is whether its tab is open now: an Ask
// that isn't is an earlier one, found again in the Asks list.
type Ask struct {
	Tab        string `json:"tab"`
	Session    string `json:"session"`
	Question   string `json:"question"`
	Cwd        string `json:"cwd"`
	AskedAt    int64  `json:"askedAt"`
	AnsweredAt int64  `json:"answeredAt"`
	RepliedAt  int64  `json:"repliedAt"`
	SeenAt     int64  `json:"seenAt"`
	Kept       bool   `json:"kept"`
	Open       bool   `json:"open"`
}

// Unread says whether Claude has answered since A last went to the Ask.
func (a Ask) Unread() bool { return a.RepliedAt > a.SeenAt }

// file is asks.json: the Asks, newest first, and whether the floatterm's
// were read in.
type file struct {
	Imported bool  `json:"imported"`
	Asks     []Ask `json:"asks"`
}

// Store is the Asks, kept in a file. Each change is written straight away,
// through a temp file and a rename, so a reader never sees half of it. A
// Store with no path keeps them in memory only.
type Store struct {
	path string

	mu   sync.Mutex
	data file
}

// Open reads the store at path (<data>/asks.json). A file that isn't there
// is an empty store; one that can't be read is an error.
func Open(path string) (*Store, error) {
	st := &Store{path: path}
	if path == "" {
		return st, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &st.data); err != nil {
		return nil, err
	}
	return st, nil
}

// Add keeps a new Ask.
func (st *Store) Add(a Ask) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.data.Asks = append(st.data.Asks, a)
	return st.saveLocked()
}

// Update changes the open Ask in tab with f, and says whether there was one.
func (st *Store) Update(tab string, f func(*Ask)) (bool, error) {
	return st.update(func(a Ask) bool { return a.Open && a.Tab == tab }, f)
}

// Reopen has the closed Ask in tab open again, and says whether there was one.
func (st *Store) Reopen(tab string) (bool, error) {
	return st.update(func(a Ask) bool { return !a.Open && a.Tab == tab }, func(a *Ask) { a.Open = true })
}

// UpdateSession changes the Ask with Claude session with f, and says
// whether there was one.
func (st *Store) UpdateSession(session string, f func(*Ask)) (bool, error) {
	return st.update(func(a Ask) bool { return session != "" && a.Session == session }, f)
}

func (st *Store) update(match func(Ask) bool, f func(*Ask)) (bool, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	i := slices.IndexFunc(st.data.Asks, match)
	if i < 0 {
		return false, nil
	}
	f(&st.data.Asks[i])
	return true, st.saveLocked()
}

// ByTab is the open Ask in tab.
func (st *Store) ByTab(tab string) (Ask, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	i := slices.IndexFunc(st.data.Asks, func(a Ask) bool { return a.Open && a.Tab == tab })
	if i < 0 {
		return Ask{}, false
	}
	return st.data.Asks[i], true
}

// Open is the open Asks, newest first.
func (st *Store) Open() []Ask { return st.list(true) }

// Earlier is the Asks whose tabs have closed, newest first.
func (st *Store) Earlier() []Ask { return st.list(false) }

func (st *Store) list(open bool) []Ask {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []Ask
	for _, a := range st.data.Asks {
		if a.Open == open {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, newestFirst)
	return out
}

func newestFirst(a, b Ask) int {
	switch {
	case a.AskedAt > b.AskedAt:
		return -1
	case a.AskedAt < b.AskedAt:
		return 1
	}
	return 0
}

// saveLocked keeps the newest maxKept Asks (dropping earlier ones before
// open ones) and writes them. st.mu must be held.
func (st *Store) saveLocked() error {
	slices.SortStableFunc(st.data.Asks, newestFirst)
	for i := len(st.data.Asks) - 1; i >= 0 && len(st.data.Asks) > maxKept; i-- {
		if !st.data.Asks[i].Open {
			st.data.Asks = slices.Delete(st.data.Asks, i, i+1)
		}
	}
	if st.path == "" {
		return nil
	}
	b, err := json.Marshal(st.data)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(st.path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(st.path), ".asks-*.json")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), st.path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// floattermAsk is one Ask the floatterm remembered.
type floattermAsk struct {
	Session string `json:"session_id"`
	Title   string `json:"title"`
	Cwd     string `json:"cwd"`
	AskedAt int64  `json:"asked_at"`
}

// Import reads the floatterm's remembered Asks (floatterm-asks.json) into
// st as earlier ones, once: the store notes that it has. The floatterm's
// file is only read. One that isn't there or can't be read adds nothing
// and isn't an error, and is read the next time instead.
func Import(st *Store, floatterm string) error {
	st.mu.Lock()
	imported := st.data.Imported
	st.mu.Unlock()
	if imported || floatterm == "" {
		return nil
	}
	b, err := os.ReadFile(floatterm)
	if err != nil {
		return nil
	}
	var list []json.RawMessage
	if json.Unmarshal(b, &list) != nil {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, raw := range list {
		var f floattermAsk
		if json.Unmarshal(raw, &f) != nil || f.Session == "" {
			continue
		}
		if slices.ContainsFunc(st.data.Asks, func(a Ask) bool { return a.Session == f.Session }) {
			continue
		}
		st.data.Asks = append(st.data.Asks, Ask{Session: f.Session, Question: f.Title, Cwd: f.Cwd, AskedAt: f.AskedAt})
	}
	st.data.Imported = true
	return st.saveLocked()
}
