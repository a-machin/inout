package links

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/linkscan"
)

// pinsFile is the pins' file in the built-in's data folder.
const pinsFile = "pins.json"

// pinRecord is one pin as pins.json keeps it.
type pinRecord struct {
	Text   string        `json:"text"`
	Kind   linkscan.Kind `json:"kind"`
	Line   int           `json:"line"`
	Pinned int64         `json:"pinned"` // unix seconds
}

// pinStore is the pinned links, by key: session:<id> for a tab with a
// Claude session, which outlives the tab's id, else tab:<id>. Each change
// is written straight away.
type pinStore struct {
	path string // "" when there's no data folder: pins last until InOut stops
	log  *log.Logger

	mu    sync.Mutex
	byKey map[string][]pinRecord
}

// pinKey is the key a tab's pins are kept under.
func pinKey(tab, session string) string {
	if session != "" {
		return "session:" + session
	}
	return "tab:" + tab
}

// loadPins reads the pins kept in dir. A missing or broken file is no
// pins, the reason logged.
func loadPins(dir string, l *log.Logger) *pinStore {
	if l == nil {
		l = log.New(os.Stderr, "", 0)
	}
	s := &pinStore{log: l, byKey: map[string][]pinRecord{}}
	if dir == "" {
		return s
	}
	s.path = filepath.Join(dir, pinsFile)
	b, err := os.ReadFile(s.path)
	if err != nil {
		if !os.IsNotExist(err) {
			l.Printf("reading the pins: %v", err)
		}
		return s
	}
	if err := json.Unmarshal(b, &s.byKey); err != nil {
		l.Printf("reading the pins: %v", err)
		s.byKey = map[string][]pinRecord{}
	}
	return s
}

// toggle pins e under key, or unpins it if it was pinned, and says
// whether it's pinned now.
func (s *pinStore) toggle(key string, e entry, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	// A file is kept by its absolute path, so its pin holds when the tab's
	// folder changes. A file pinned by the path it was shown as, before
	// pins kept the absolute one, still unpins.
	text := e.Text
	if e.Abs != "" {
		text = e.Abs
	}
	list := s.byKey[key]
	if i := slices.IndexFunc(list, func(r pinRecord) bool { return (r.Text == text || r.Text == e.Text) && r.Line == e.Line }); i >= 0 {
		list = slices.Delete(list, i, i+1)
		if len(list) == 0 {
			delete(s.byKey, key)
		} else {
			s.byKey[key] = list
		}
		s.save()
		return false
	}
	s.byKey[key] = append(list, pinRecord{Text: text, Kind: e.Kind, Line: e.Line, Pinned: now.Unix()})
	s.save()
	return true
}

// pins are the links pinned under key.
func (s *pinStore) pins(key string) []entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []entry
	for _, r := range s.byKey[key] {
		out = append(out, entry{Text: r.Text, Kind: r.Kind, Line: r.Line, Pinned: time.Unix(r.Pinned, 0)})
	}
	return out
}

// forgetTab drops the pins of a closed tab kept under its tab id. Pins
// kept under a session stay, so resuming the session brings them back.
func (s *pinStore) forgetTab(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byKey["tab:"+id]; !ok {
		return
	}
	delete(s.byKey, "tab:"+id)
	s.save()
}

// save writes the pins to a temp file and renames it over pins.json, so
// the file is never left half written. Held under s.mu.
func (s *pinStore) save() {
	if s.path == "" {
		return
	}
	b, err := json.Marshal(s.byKey)
	if err == nil {
		err = writeAtomic(s.path, b)
	}
	if err != nil {
		s.log.Printf("saving the pins: %v", err)
	}
}

func writeAtomic(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+strings.TrimSuffix(filepath.Base(path), ".json")+"-*")
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(f.Name())
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		os.Remove(f.Name())
		return err
	}
	return nil
}
