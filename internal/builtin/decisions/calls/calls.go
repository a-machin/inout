// Package calls is the list of decisions Claude took as its own call, the user
// agreeing with one or overruling it, and when the user last looked at the list.
package calls

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/unseen"
)

// CreatedAt is when the decision was added, or the zero time when the file
// has no readable time.
func CreatedAt(d *store.Decision) time.Time {
	t, err := time.Parse(time.RFC3339Nano, d.CreatedAt)
	if err != nil {
		return time.Time{}
	}
	return t
}

// TakenAt is when Claude took the call: when it was settled, which for one a
// check first moved to the person can be long after it was added.
func TakenAt(d *store.Decision) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, d.TakenAt); err == nil {
		return t
	}
	return CreatedAt(d)
}

// Since returns the decisions Claude took itself, including those the user has since
// overruled, that were taken after t, newest first. A project limits it to that project's calls.
func Since(every []store.Located, t time.Time, project string) []store.Located {
	var out []store.Located
	for _, l := range every {
		d := l.Decision
		if (d.DecidedBy != "claude" && !d.Overruled) || (project != "" && d.Project != project) {
			continue
		}
		if at := TakenAt(d); at.IsZero() || !at.After(t) {
			continue
		}
		out = append(out, l)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return TakenAt(out[i].Decision).After(TakenAt(out[j].Decision))
	})
	return out
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

// call reads a decision Claude took and hasn't had overruled.
func call(st *store.Store, id string) (*store.Decision, error) {
	d, err := st.Read(id)
	if err != nil {
		return nil, fmt.Errorf("%s: no such decision", id)
	}
	if d.Overruled {
		return nil, fmt.Errorf("%s is already overruled", id)
	}
	if d.DecidedBy != "claude" {
		return nil, fmt.Errorf("%s was not Claude's call", id)
	}
	return d, nil
}

// Agree marks the user as agreeing with Claude's call.
func Agree(st *store.Store, id string) error {
	d, err := call(st, id)
	if err != nil {
		return err
	}
	if d.AgreedAt != "" {
		return nil
	}
	d.AgreedAt = now()
	return st.Write(d)
}

// Overrule replaces Claude's call with the user's answer: option, or text when option
// is 0, with reason as why the user went against the call ("" when the user skipped it).
// The decision goes back to ready in needs-you with the call kept in its
// thread, and the caller delivers it as an overrule.
func Overrule(st *store.Store, id string, option int, text, reason string) (*store.Decision, error) {
	d, err := call(st, id)
	if err != nil {
		return nil, err
	}
	at := now()
	answer := &store.Answer{AnsweredAt: at, OverruleReason: unseen.Typed(reason)}
	switch {
	case option != 0:
		found := false
		for _, o := range d.Options {
			found = found || o.ID == option
		}
		if !found {
			return nil, fmt.Errorf("option %d is not one of %s's options", option, id)
		}
		answer.Option = &option
	case text != "":
		answer.Text = text
	default:
		return nil, errors.New("give an option or text")
	}
	was, label := 0, ""
	call := ""
	if d.Answer != nil && d.Answer.Option == nil {
		call = d.Answer.Text
	}
	if d.Answer != nil && d.Answer.Option != nil {
		was = *d.Answer.Option
		for _, o := range d.Options {
			if o.ID == was {
				label = o.Label
			}
		}
	}
	d.Answer = answer
	d.Overruled = true
	d.DecidedBy = ""
	d.AgreedAt = ""
	d.State = "ready"
	d.Section = "needs-you"
	d.SentAt = ""
	d.HeldFor, d.ToldAt, d.ToldTo = nil, "", ""
	if call == "" {
		call = fmt.Sprintf("option %d, %s", was, label)
	}
	d.Thread = append(d.Thread, store.ThreadEntry{Who: "person", Text: "Overruled Claude's call (was " + call + ").", At: at})
	if err := st.Write(d); err != nil {
		return nil, err
	}
	return d, nil
}

// Seen keeps when the user last looked at the list, in seen.json in the plugin's
// data folder.
type Seen struct {
	mu   sync.Mutex
	path string
}

// NewSeen keeps the time in dir/seen.json.
func NewSeen(dir string) *Seen { return &Seen{path: filepath.Join(dir, "seen.json")} }

// LastLooked is when the user last looked, or the zero time when they never have (or the
// file can't be read).
func (s *Seen) LastLooked() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastLooked()
}

// Look records that the user looked at t and returns when the user had looked before, in
// one step, so two looks at once never both get the same earlier time.
func (s *Seen) Look(t time.Time) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.lastLooked()
	return was, s.looked(t)
}

func (s *Seen) lastLooked() time.Time {
	b, err := store.ReadFile(s.path)
	if err != nil {
		return time.Time{}
	}
	var f struct {
		LastLooked string `json:"lastLooked"`
	}
	if json.Unmarshal(b, &f) != nil {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339Nano, f.LastLooked)
	return t
}

// Looked records that the user looked at t.
func (s *Seen) Looked(t time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.looked(t)
}

func (s *Seen) looked(t time.Time) error {
	b, err := json.Marshal(map[string]string{"lastLooked": t.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "seen-*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
