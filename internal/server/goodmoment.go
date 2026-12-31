package server

// This file says when it's a good moment to get up: something is working,
// nothing needs the user and nothing has for a while. The window has one quiet
// line for it (internal/app/goodmoment.go). It says how long nothing has needed
// them and never how long nothing will, as past sessions don't tell that well
// enough (see 2026-12-31-good-moment-design.md in docs). When in
// doubt it says nothing. It costs no tokens: all of it is what the tab list
// says already.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	momentEvery = 10 * time.Second // how often it looks
	// momentQuiet is how long nothing has to have needed the user. Of the times
	// tried on past sessions it's the shortest after which nothing did for five
	// more minutes, each time.
	momentQuiet = 25 * time.Minute
	// It's said between momentStill and momentLate after they last pressed
	// something: sooner they may be typing, later they may have got up already
	// and would come back to it.
	momentStill = 3 * time.Minute
	momentLate  = 5 * time.Minute
	momentGone  = 10 * time.Minute // pressing nothing for this long is having got up
	momentBack  = 30 * time.Minute // how long they're back after that before it's said again
	momentAgain = time.Hour        // the least time between two
	momentStays = 5 * time.Minute  // how long the line stays
	// momentDay is when the day it's stopped for ends, after midnight.
	momentDay = 4 * time.Hour
)

// momentFacts is what one look goes by.
type momentFacts struct {
	on, window bool      // the setting is on, and a window of the user's is open
	needs      bool      // something needs them
	answering  bool      // a session is on a message of theirs, so its answer is due
	working    bool      // a session is at work
	used       time.Time // when they last pressed or clicked something, zero for not known
}

// savedMoments is good-moment.json.
type savedMoments struct {
	Said int64  `json:"said,omitempty"` // when it was last said, unix seconds
	Off  string `json:"off,omitempty"`  // the day it's stopped for
}

// moments decides when to say so. It reads no clock and no file while it looks.
type moments struct {
	saved savedMoments
	up    bool
	busy  time.Time // when something last needed the user, or was answering them
	used  time.Time // when they last pressed something, as the last look had it
	back  time.Time // when they came back from being gone
}

// look takes what's so at at, and changes up to whether the line shows.
func (m *moments) look(at time.Time, f momentFacts) {
	if m.busy.IsZero() || f.needs || f.answering {
		m.busy = at
	}
	if !m.used.IsZero() && f.used.Sub(m.used) >= momentGone {
		m.back = f.used
	}
	m.used = f.used
	said, still := time.Unix(m.saved.Said, 0), at.Sub(f.used)
	may := f.on && f.window && f.working && m.busy.Before(at) && !m.stopped(at)
	if m.up {
		m.up = may && f.used.Before(said) && at.Sub(said) < momentStays
		return
	}
	if may && at.Sub(m.busy) >= momentQuiet && still >= momentStill && still < momentLate &&
		(m.back.IsZero() || at.Sub(m.back) >= momentBack) && at.Sub(said) >= momentAgain {
		m.up, m.saved.Said = true, at.Unix()
	}
}

func momentToday(at time.Time) string { return at.Add(-momentDay).Format(time.DateOnly) }

// stop has it say nothing more today.
func (m *moments) stop(at time.Time) { m.up, m.saved.Off = false, momentToday(at) }

func (m *moments) stopped(at time.Time) bool { return m.saved.Off == momentToday(at) }

func momentFile() string { return filepath.Join(paths.StateDir(), "good-moment.json") }

// load reads what was kept. A file that can't be read is as if it had just been
// said, and stopped for today, so a fault never has it said more often.
func (m *moments) load(at time.Time) {
	data, err := os.ReadFile(momentFile())
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var saved savedMoments
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err != nil {
		log.Printf("server: can't read when it last said it's a good moment to get up: %v", err)
		saved = savedMoments{Said: at.Unix(), Off: momentToday(at)}
	}
	m.saved = saved
}

func (m *moments) save() error {
	data, err := json.Marshal(m.saved)
	if err != nil {
		return err
	}
	return store.WriteFile(momentFile(), data)
}

// goodMoments is moments with its lock, which is held while the file is written:
// only the look and the user stopping it take it.
type goodMoments struct {
	mu sync.Mutex
	moments
	started time.Time // when the server did
}

// watchMoments looks every momentEvery until the server stops.
func (s *Server) watchMoments() {
	defer s.wg.Done()
	tick := time.NewTicker(momentEvery)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
		}
		s.lookForMoment()
	}
}

// lookForMoment looks once.
func (s *Server) lookForMoment() {
	f := s.momentNow()
	at := s.now()
	s.moments.mu.Lock()
	defer s.moments.mu.Unlock()
	f.used = s.away.lastUsed() // a key pressed meanwhile
	was, said := s.moments.up, s.moments.saved.Said
	s.moments.look(at, f)
	if s.moments.saved.Said != said {
		if err := s.moments.save(); err != nil {
			// Not said, as a restart would have it said again within the hour.
			log.Printf("server: can't save that it's a good moment to get up, so it isn't said: %v", err)
			s.moments.up = false
		}
	}
	if s.moments.up != was {
		s.sendMoment()
	}
}

// stopMoments is the user having it stopped for today.
func (s *Server) stopMoments() {
	s.moments.mu.Lock()
	defer s.moments.mu.Unlock()
	s.moments.stop(s.now())
	if err := s.moments.save(); err != nil {
		log.Printf("server: can't save that good moments to get up are stopped for today: %v", err)
	}
	s.sendMoment()
}

// sendMoment tells the user's windows whether the line shows. moments.mu is held.
func (s *Server) sendMoment() {
	m := protocol.Message{Type: protocol.TypeGoodMoment}
	if s.moments.up {
		m.Moment = &protocol.Moment{Since: s.moments.busy.Unix()}
	}
	for _, w := range s.usersWindows() {
		w.send(m)
	}
}

// momentNow is what a look goes by now. With the setting off or no window it
// counts as something needing the user, so the quiet starts once both are there.
func (s *Server) momentNow() momentFacts {
	f := momentFacts{on: s.tabs.cfg().GoodMoments, window: len(s.usersWindows()) > 0, used: s.away.lastUsed()}
	if !f.on || !f.window {
		f.needs = true
		return f
	}
	from := s.momentFrom(s.tabsMessage(s.tabs.List()))
	f.needs, f.answering, f.working = from.needs || s.questionUp(), from.answering, from.working
	return f
}

// momentFrom is the part of a look that's about the sessions in list.
func (s *Server) momentFrom(list protocol.Message) (f momentFacts) {
	// The top bar's count has the decisions of sessions that have closed too.
	f.needs = slices.ContainsFunc(list.Tabs, tabNeedsUser) || slices.ContainsFunc(list.Topbar, openDecision) ||
		slices.ContainsFunc(list.Projects, func(p protocol.ProjectInfo) bool { return p.BudgetStops && !p.Archived })
	for _, t := range list.Tabs {
		if t.State != "working" || t.Background > 0 {
			continue // or its turn is over, and what it left running may be a server
		}
		f.working = true
		// Whose message it's on isn't known of another agent, or of a turn from
		// before the server started, so those count as the user's.
		f.answering = f.answering || t.OtherAgent != "" || t.Since <= s.moments.started.Unix() || s.tabs.usersTurn(t.ID)
	}
	return f
}

// openDecisions is the decisions plugin's count of open ones.
var openDecisions = regexp.MustCompile(`◆ *[1-9]`)

// tabNeedsUser reports whether anything in t is waiting for the user, a
// decision that holds nothing up included.
func tabNeedsUser(t protocol.TabInfo) bool {
	return t.NeedsAttention() || t.Look != "" || t.AskedAt != 0 || t.Stuck != nil ||
		slices.ContainsFunc(t.Waits, func(w protocol.Wait) bool { return w.Held }) ||
		slices.ContainsFunc(t.Decorations, openDecision)
}

func openDecision(d protocol.Decoration) bool { return openDecisions.MatchString(d.Text) }

// questionUp reports whether InOut itself or a plugin has a question on screen.
func (s *Server) questionUp() bool {
	s.askMu.Lock()
	asks := len(s.asks) > 0
	s.askMu.Unlock()
	return asks || s.popupOpen()
}

// usersTurn reports whether tab's Claude, at work, is on a message of the
// user's. It is too when no prompt started the turn: that's one they sent before
// they pressed esc.
func (ts *Tabs) usersTurn(tab string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[tab]
	return e == nil || !e.answering || e.answersUser
}

// messageSent notes that prompt, just sent to tab's Claude, is one to answer to
// the user, if it is: their own (his, as isHis has it), or news of what Claude
// left running for one of theirs, which it said it would come back to.
func (ts *Tabs) messageSent(tab, prompt string, his bool) {
	text := oneSpace(prompt)
	notice := strings.HasPrefix(text, "<task-notification>")
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[tab]
	switch {
	case e == nil:
	case notice:
		e.answersUser = e.answersUser || e.owesUser
	case (his || e.wroteLocked(text)) && !strings.HasPrefix(text, "Another Claude session sent a message"):
		e.answersUser = true
	}
}

// wroteLocked reports whether text is the user's though isHis leaves it out, as
// there are no points in it: a slash command, or something pasted that starts
// with a tag.
func (e *entry) wroteLocked(text string) bool {
	if !strings.HasPrefix(text, "/") && !strings.HasPrefix(text, "<") || strings.HasPrefix(text, "<command-") || strings.HasPrefix(text, "<local-command-") {
		return false
	}
	if i := slices.Index(e.notHis, text); i >= 0 {
		e.notHis = slices.Delete(e.notHis, i, i+1) // the next one like it may be theirs
		return false
	}
	return e.tab.Record.OpenedBy == nil || !slices.ContainsFunc(e.tab.Record.Argv, func(a string) bool { return oneSpace(a) == text })
}

// messageAnswered notes that tab's Claude has replied, with running commands and
// agents left at work, or is on another conversation. Until then the message is
// still to be answered, as after a turn that failed or was stopped.
func (ts *Tabs) messageAnswered(tab string, running int) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e := ts.tabs[tab]; e != nil {
		e.owesUser = running > 0 && (e.answersUser || e.owesUser)
		e.answersUser = false
	}
}
