package decisions

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/calls"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// Looked keeps when the user last looked at each session's decisions, in
// looked.json in the plugin's data folder (beside calls' seen.json): a
// session id to a time. The decisions tab's two lists mark the sessions
// whose groups were drawn when they hide, and opening a decision marks its
// session. Nothing is written to the store.
type Looked struct {
	mu   sync.Mutex
	path string
}

// NewLooked keeps the times in dir/looked.json.
func NewLooked(dir string) *Looked { return &Looked{path: filepath.Join(dir, "looked.json")} }

// At is when the user last looked at session, or the zero time when they never have
// (or the file can't be read).
func (l *Looked) At(session string) time.Time {
	return l.All()[session]
}

// All is every session's time, empty when the file can't be read.
func (l *Looked) All() map[string]time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.read()
}

func (l *Looked) read() map[string]time.Time {
	out := map[string]time.Time{}
	b, err := store.ReadFile(l.path)
	if err != nil {
		return out
	}
	var f map[string]string
	if json.Unmarshal(b, &f) != nil {
		return out
	}
	for s, at := range f {
		if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
			out[s] = t
		}
	}
	return out
}

// Mark records that the user looked at sessions at t, keeping every other
// session's time. The file is written whole and renamed into place, so a
// reader never sees half of it.
func (l *Looked) Mark(sessions []string, t time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	all := l.read()
	for _, s := range sessions {
		if s != "" {
			all[s] = t
		}
	}
	f := make(map[string]string, len(all))
	for s, at := range all {
		f[s] = at.UTC().Format(time.RFC3339Nano)
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return writeWhole(l.path, b)
}

// SinceLine is what moved in a session's decisions ds since the user looked at
// it at at, as its heading ends: "since 2h: 1 new · 2 Claude's calls · 1
// replaced · 1 outcome". all is where a decision that replaced one of ds
// is looked for (the session's store folder). Counted, each after at:
// decisions added that still wait for the user (not one answered already, nor one
// still being checked), Claude's calls added, decisions
// replaced by one added, and outcomes recorded. "" when nothing moved, or
// the user never looked (at is zero).
func SinceLine(ds []*store.Decision, all []*store.Decision, at, now time.Time) string {
	if at.IsZero() {
		return ""
	}
	after := func(t time.Time) bool { return !t.IsZero() && t.After(at) }
	byID := map[string]*store.Decision{}
	for _, d := range all {
		byID[d.ID] = d
	}
	for _, d := range ds {
		byID[d.ID] = d
	}
	var news, claudes, replaced, outcomes int
	for _, d := range ds {
		if after(calls.TakenAt(d)) && d.WithdrawnBy != "check" {
			switch {
			case d.DecidedBy == "claude" || d.Section == "claudes-call" || d.Overruled:
				claudes++
			case waitsForUser(d) && !d.Checking:
				news++
			}
		}
		if d.SupersededBy != "" {
			if by := byID[d.SupersededBy]; by != nil && after(calls.CreatedAt(by)) {
				replaced++
			}
		}
		for _, o := range d.Outcomes {
			if t, err := time.Parse(time.RFC3339Nano, o.At); err == nil && after(t) {
				outcomes++
			}
		}
	}
	var parts []string
	if news > 0 {
		parts = append(parts, fmt.Sprintf("%d new", news))
	}
	if claudes > 0 {
		parts = append(parts, plural(claudes, "Claude's call", "Claude's calls"))
	}
	if replaced > 0 {
		parts = append(parts, fmt.Sprintf("%d replaced", replaced))
	}
	if outcomes > 0 {
		parts = append(parts, plural(outcomes, "outcome", "outcomes"))
	}
	if len(parts) == 0 {
		return ""
	}
	return "since " + sinceAgo(now.Sub(at)) + ": " + strings.Join(parts, " · ")
}

// sinceAgo is how long since a look, shortly: minutes under an hour, hours
// under two days, else days.
func sinceAgo(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", max(1, int(d.Minutes())))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}
