package decisions

import (
	"encoding/json"
	"errors"
	"log"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// A decision stops counting as waiting on the user, and leaves Waiting and the big
// picture for a folded group under them, when its session has no tab open and
// either its InOut project is archived or the tab went a day ago. InOut archives
// a quiet project by itself and leaves its tabs open: those still count. Nothing is written to the decision: the
// project coming back, or the session, brings it back.

const (
	offArchived = pane.OffArchived
	offEnded    = pane.OffEnded
)

const (
	// endedAfter is how long a session has had no tab open when it is over.
	endedAfter = 24 * time.Hour
	// askEvery is how often InOut is asked for its projects when no tab has
	// changed: archiving one with no tab open changes none.
	askEvery = 10 * time.Second
	// seenEvery is how often the times sessions were seen are written down
	// when nothing else about them changed.
	seenEvery = 10 * time.Minute
	// restoreWait is how long after serve starts a session that was open when it
	// stopped may still be on its way back: InOut opens its tabs one by one.
	restoreWait = 5 * time.Minute
	// forgetAfter is how long a session with no tab is remembered.
	forgetAfter = 90 * 24 * time.Hour
)

// seenSession is what is kept about a session after its tab goes.
type seenSession struct {
	// Project is its tab's InOut project id, "" at the top level.
	Project string    `json:"project,omitempty"`
	Seen    time.Time `json:"seen"`
	// Open is whether it had a tab when last heard of.
	Open bool `json:"open,omitempty"`
}

// inoutProject is one of InOut's projects, as its projects-list gives it.
type inoutProject struct {
	ID       string `json:"id"`
	Archived bool   `json:"archived"`
}

// sessionBook remembers each session's InOut project and when it last had a
// tab open, and which projects are archived, in sessions.json in the plugin's
// data folder.
type sessionBook struct {
	path  string
	began time.Time // when serve started
	// ask gets InOut's projects over its socket, as the tab caller. InOut has
	// no plugin method for it.
	ask func(socket, caller string) ([]inoutProject, error)

	mu       sync.Mutex
	socket   string
	sessions map[string]seenSession
	archived map[string]bool
	saved    time.Time
	dirty    bool      // something but a time has changed since the last write
	asked    time.Time // when InOut was last asked, zero to ask again now
	asking   bool
}

type bookFile struct {
	Sessions map[string]seenSession `json:"sessions"`
	Archived []string               `json:"archived"`
}

func newSessionBook(dir string) *sessionBook {
	b := &sessionBook{path: filepath.Join(dir, "sessions.json"), began: time.Now(), sessions: map[string]seenSession{}, archived: map[string]bool{},
		ask: func(socket, caller string) ([]inoutProject, error) {
			var ps []inoutProject
			err := pane.AskInOut(socket, caller, "projects-list", &ps)
			return ps, err
		}}
	raw, err := store.ReadFile(b.path)
	if err != nil {
		return b
	}
	var f bookFile
	if json.Unmarshal(raw, &f) != nil {
		return b
	}
	if f.Sessions != nil {
		b.sessions = f.Sessions
	}
	for _, id := range f.Archived {
		b.archived[id] = true
	}
	return b
}

// Socket is InOut's socket, as a pane InOut started was given it. Serve isn't.
func (b *sessionBook) Socket(path string) {
	if b == nil || path == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.socket != path {
		b.socket, b.asked = path, time.Time{}
	}
}

// See takes in the tabs open now.
func (b *sessionBook) See(tabs map[string]tabRecord, now time.Time) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, t := range tabs {
		if t.Session == "" {
			continue
		}
		old, had := b.sessions[t.Session]
		if !had || old.Project != t.ProjectID || !old.Open {
			b.dirty = true
		}
		b.sessions[t.Session] = seenSession{Project: t.ProjectID, Seen: now, Open: true}
	}
	if b.dirty || now.Sub(b.saved) >= seenEvery {
		b.save(now)
	}
}

// Closed takes in a tab that has just gone.
func (b *sessionBook) Closed(t tabRecord, now time.Time) {
	if b == nil || t.Session == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sessions[t.Session] = seenSession{Project: t.ProjectID, Seen: now}
	b.dirty, b.asked = true, time.Time{} // archiving a project closes its tabs
}

// Heard is a call from session, which may be one InOut doesn't say the tab of
// (a Claude in a float over another).
func (b *sessionBook) Heard(session string, now time.Time) {
	if b == nil || session == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.sessions[session]
	s.Seen = now
	b.sessions[session] = s
}

// Stale has InOut asked for its projects at the next look: a tab changed.
func (b *sessionBook) Stale() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.asked = time.Time{}
	b.mu.Unlock()
}

// Ask gets InOut's projects, when they are due, and runs changed when which are
// archived isn't as before. It doesn't wait. With no answer, what was known
// stays.
func (b *sessionBook) Ask(caller string, now time.Time, changed func()) {
	if b == nil || caller == "" {
		return
	}
	b.mu.Lock()
	if b.asking || b.socket == "" || now.Sub(b.asked) < askEvery {
		b.mu.Unlock()
		return
	}
	b.asking, b.asked = true, now
	socket := b.socket
	b.mu.Unlock()
	go func() {
		ps, err := b.ask(socket, caller)
		b.mu.Lock()
		b.asking = false
		if err != nil {
			b.mu.Unlock()
			return
		}
		archived := map[string]bool{}
		for _, p := range ps {
			if p.Archived {
				archived[p.ID] = true
			}
		}
		same := maps.Equal(archived, b.archived)
		if !same {
			// A project brought back has its sessions back for a day, however
			// long ago their tabs went.
			for id, s := range b.sessions {
				if b.archived[s.Project] && !archived[s.Project] {
					s.Seen = now
					b.sessions[id] = s
				}
			}
			b.archived = archived
			b.save(now)
		}
		b.mu.Unlock()
		if !same {
			changed()
		}
	}()
}

// Off is why each session with a decision waiting doesn't count, for those that
// don't. A decision with no session always counts.
func (b *sessionBook) Off(every []store.Located, tabs map[string]tabRecord, now time.Time) map[string]string {
	if b == nil {
		return nil
	}
	open := bySession(tabs)
	waiting := map[string]bool{}
	newest := map[string]time.Time{}
	for _, l := range every {
		d := l.Decision
		if d.Session == "" {
			continue
		}
		waiting[d.Session] = waiting[d.Session] || waitsForUser(d)
		at, err := time.Parse(time.RFC3339Nano, d.CreatedAt)
		if err != nil {
			at = now // it may be new
		}
		if at.After(newest[d.Session]) {
			newest[d.Session] = at
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[string]string{}
	for session, waits := range waiting {
		if _, isOpen := open[session]; isOpen || !waits {
			continue
		}
		was := b.sessions[session]
		// A session from before the book was kept was at least there when it
		// last added a decision.
		seen := was.Seen
		if at := newest[session]; at.After(seen) {
			seen = at
		}
		switch {
		case was.Project != "" && b.archived[was.Project]:
			out[session] = offArchived
		case was.Open && now.Sub(b.began) < restoreWait:
		case now.Sub(seen) >= endedAfter:
			out[session] = offEnded
		}
	}
	return out
}

// Close writes down what isn't yet.
func (b *sessionBook) Close(now time.Time) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.save(now)
}

// save writes the book. The caller holds mu.
func (b *sessionBook) save(now time.Time) {
	b.saved, b.dirty = now, false
	f := bookFile{Sessions: map[string]seenSession{}, Archived: []string{}}
	for id, s := range b.sessions {
		if now.Sub(s.Seen) < forgetAfter {
			f.Sessions[id] = s
		}
	}
	for id := range b.archived {
		f.Archived = append(f.Archived, id)
	}
	raw, err := json.Marshal(f)
	if err == nil {
		err = writeWhole(b.path, raw)
	}
	if err != nil {
		log.Printf("sessions seen: %v", err)
	}
}

// writeWhole writes a file beside path and renames it into place, so a reader
// never sees half of it.
func writeWhole(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	err = errors.Join(werr, cerr)
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
