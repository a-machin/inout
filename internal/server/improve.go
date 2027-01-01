package server

// This file runs the weekly suggestions: it commits hand edits to the
// user's instruction files every few minutes, and gives the weekly run
// (internal/improve/run) its session, its notifications and its clock.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/improve/repo"
	weekly "github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/work"
)

// improverRole is the role a weekly run's session starts in.
const improverRole = "improver"

// commitEvery is how long between looks for hand edits. A look can take
// seconds on a busy machine. Tests shorten it.
var commitEvery = 5 * time.Minute

// improveAfter is how long after the server starts it first looks at the
// weekly suggestions and the hand edits: nobody waits for either, and the
// tabs are coming back.
var improveAfter = time.Minute

// startImprove adds the op `inout improve run` asks for, and starts the two
// loops. Called before the server takes clients, as calls is read without a
// lock from then on.
func (s *Server) startImprove() {
	runner := s.registerImprove()
	if why := othersFiles(); why != nil {
		log.Printf("server: no weekly suggestions: %v", why)
		return
	}
	ctx := s.untilClosed()
	s.every(improveAfter, weekly.Every, func() {
		if othersFiles() == nil {
			runner.Tick(ctx)
		}
	})
	// Looked at as soon as token use changes: on low one InOut started ends, and
	// back on high only what fell due until now has gone by.
	stop := s.spend.Changed(func(spend.Level) {
		if s.begin() {
			go func() {
				defer s.wg.Done()
				runner.Tick(ctx)
			}()
		}
	})
	context.AfterFunc(ctx, stop)
	left, trouble := "", commitTrouble{}
	s.every(improveAfter, commitEvery, func() {
		if othersFiles() != nil {
			return
		}
		c, err := repo.Open().Commit(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("server: committing hand edits: %v", err)
			if trouble.look(err, s.clock()) {
				why, _, _ := strings.Cut(err.Error(), "\n") // git's can go on; the log has it all
				s.tellImprove("InOut can't keep the history of your instruction files: " + why)
			}
			return
		}
		trouble.look(nil, s.clock())
		// The same files are left out every time, so said when that changes.
		if now := fmt.Sprint(c.Skipped); now != left {
			left = now
			for _, f := range c.Skipped {
				log.Printf("server: not kept in the instructions repo: %s: %s", f.Path, f.Reason)
			}
		}
	})
}

// commitTrouble is what has gone wrong committing hand edits lately.
type commitTrouble struct {
	fails int       // in a row
	same  int       // of those, how many of the latest have the same error
	last  string    // the latest error
	told  string    // the one the user was last told of, "" when none
	at    time.Time // when that was
}

// look takes in how a commit went, and says whether to tell the user: once it
// has failed three times in a row, as git's own leftovers are cleared up within
// two. It's said again for another error that lasts as long, and otherwise once
// a day.
func (t *commitTrouble) look(err error, now time.Time) bool {
	if err == nil {
		t.fails, t.same, t.last = 0, 0, ""
		return false
	}
	t.fails++
	if err.Error() != t.last {
		t.same, t.last = 0, err.Error()
	}
	t.same++
	if t.fails > 2 && (t.told == "" || now.Sub(t.at) >= 24*time.Hour) || t.same > 2 && t.told != t.last {
		t.told, t.at = t.last, now
		return true
	}
	return false
}

// improveRunOp starts a weekly run for an agent, or whoever isn't known to be
// the user, and improveRunOwn for the user. Which it is goes by the process
// that asked (client.answer), as anything can say it's from another tab.
const (
	improveRunOp  = "improve-run"
	improveRunOwn = "improve-run-own"
)

// registerImprove adds the ops that start a run and gives the Runner behind them.
func (s *Server) registerImprove() *weekly.Runner {
	runner := &weekly.Runner{
		Now:      s.clock,
		Settings: s.savedSettings,
		Open:     s.openImprover,
		Look:     s.lookImprover,
		Close:    s.closeImprover,
		Notify:   s.tellImprove,
		CanStart: func() bool { return s.tabs.plainClaude() == nil },
		Spend:    s.spend,
		End:      s.endImprover,
	}
	ctx := s.untilClosed()
	start := func(byHand bool, asker weekly.Asker, raw json.RawMessage) (any, error) {
		var a struct {
			Force bool `json:"force"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if err := othersFiles(); err != nil {
			return nil, err
		}
		var id string
		var err error
		if byHand {
			id, err = runner.Start(ctx, a.Force, true)
		} else {
			id, err = runner.StartFor(ctx, a.Force, asker)
		}
		if errors.Is(err, spend.ErrLow) && !byHand {
			return nil, errors.New("token use is low, so only the user can start a run: tell them, and they can run inout improve run in a shell")
		}
		if err != nil {
			return nil, err
		}
		return id, nil
	}
	s.callsBy[improveRunOp] = func(caller string, pid int, raw json.RawMessage) (any, error) {
		if caller != "" {
			if _, err := s.callerRecord(improveRunOp, caller); err != nil {
				return nil, err
			}
		}
		asker := weekly.Asker{Agent: true, Tab: s.whoseDoing(caller, pid)}
		if caller != "" && asker.Tab == "" {
			// A shell the user opened from another of theirs: not one that may do what
			// only they can (usersShell), but what it starts is theirs, as with new-tab.
			asker = weekly.Asker{}
		}
		return start(false, asker, raw)
	}
	s.calls[improveRunOwn] = func(_ string, raw json.RawMessage) (any, error) { return start(true, weekly.Asker{}, raw) }
	return runner
}

// tellImprove tells the user something about the suggestions, on the desktop
// too when that's on and it isn't quiet time.
func (s *Server) tellImprove(text string) {
	s.toast(text)
	s.tellDesktop("", "", text)
}

// untilClosed is a context that ends when the server stops.
func (s *Server) untilClosed() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-s.done; cancel() }()
	return ctx
}

// every calls f now and then every d, in a goroutine close waits for, until
// the server stops.
func (s *Server) every(first, d time.Duration, f func()) {
	if !s.begin() {
		return
	}
	go func() {
		defer s.wg.Done()
		for wait := first; s.sleep(wait); wait = d {
			f()
		}
	}()
}

// savedSettings is settings.json as it is now, or the settings the server
// has when it was given no file.
func (s *Server) savedSettings() (settings.Settings, error) {
	if s.settingsFile == "" {
		return s.tabs.cfg(), nil
	}
	set, err := settings.Reload(s.settingsFile, s.tabs.cfg())
	if err != nil {
		set.Improvements.Enabled = false // it may be one just switched off
	}
	return set, err
}

// othersFiles is why this server mustn't touch the instruction files or read
// the transcripts, if it mustn't: one with a state folder of its own (a
// throwaway, a test) but the account's real home folder isn't the user's
// InOut, so they aren't its to read.
func othersFiles() error {
	if os.Getenv("INOUT_STATE_DIR") == "" {
		return nil
	}
	real, err := realHome()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir() // where the transcripts are
	if err != nil {
		return err
	}
	if sameFolder(home, real) || sameFolder(paths.InstructionsHome(), real) {
		return errors.New("this InOut has its own INOUT_STATE_DIR but your real home folder, so it leaves your instruction files " +
			"and transcripts alone. Give it a HOME of its own too")
	}
	return nil
}

// sameFolder is whether a and b are one folder, links followed.
func sameFolder(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

// realHome is the account's home folder, whatever HOME says. Tests stand in
// for it.
var realHome = func() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.HomeDir, nil
}

// openImprover starts a weekly run's session in its project, which is made
// the first time and brought back when it was archived. The project has no
// main agent: nothing would be there for one to do between runs.
func (s *Server) openImprover(o weekly.Opening) (improve.Session, error) {
	if s.work == nil {
		return improve.Session{}, errors.New("InOut has no projects")
	}
	role, err := startableRole(improverRole)
	if err != nil {
		return improve.Session{}, err
	}
	p, ok := s.weeklyProject()
	if ok {
		s.renameWeekly(p)
	}
	if !ok {
		p, err = s.newProject(weekly.ProjectName, "", s.clock())
	} else if p.Archived {
		err = s.bringBackProject(p.ID)
	}
	if err != nil {
		return improve.Session{}, err
	}
	tab, err := s.openSession("", role, Opening{Cwd: o.Cwd, Prompt: o.Prompt, Key: o.Key, Title: o.Title, Project: p.ID, Root: true,
		PlacedBy: o.Asker.Tab, ByUser: !o.Asker.Agent})
	if err != nil {
		return improve.Session{}, err
	}
	return improve.Session{Tab: tab.Record.ID, Project: p.ID, Key: o.Key}, nil
}

// weeklyProject is the project the weekly runs' sessions go in, if there's one:
// by the id the runs keep, as the user may have renamed it, then by its name,
// the one it had before included.
func (s *Server) weeklyProject() (work.Project, bool) {
	p, ok := s.work.Get(weekly.Project())
	for _, name := range []string{weekly.ProjectName, weekly.OldProjectName} {
		if !ok {
			p, ok = s.work.FindByName(name)
		}
	}
	return p, ok
}

// renameWeeklyAtStart gives the weekly runs' project its name of now, when the
// runs keep its id: one that only has the name could be the user's own. It's
// called before the standing projects are made sure of, so an entry with the
// new name finds it rather than making another.
func (s *Server) renameWeeklyAtStart() {
	if s.work == nil {
		return
	}
	if p, ok := s.work.Get(weekly.Project()); ok {
		s.renameWeekly(p)
	}
}

// renameWeekly gives p, that project, its name of now when it still has exactly
// the one InOut gave it before. One the user renamed is left alone, and so is
// one their standingProjects has by the old name: the next start would make
// another by it. p.Standing says so when their settings can't be read.
func (s *Server) renameWeekly(p work.Project) {
	if _, listed := s.standingEntry(p.Name); p.Name != weekly.OldProjectName || p.Standing || listed {
		return
	}
	if err := s.work.Rename(p.ID, weekly.ProjectName); err != nil {
		log.Printf("server: %q keeps its name: %v", p.Name, err)
		return
	}
	s.resendTabs()
}

// lookImprover is what the session in tab id is doing, in the tab it has now
// when that one was closed and reopened.
func (s *Server) lookImprover(id string) weekly.Tab {
	id = s.tabs.record.Now(id)
	tab := s.tabs.Get(id)
	if tab == nil {
		// One still to be brought back, or out of reach until the next start,
		// isn't closed. What its Claude was last doing may no longer be so.
		for _, r := range s.tabs.allRecords() {
			if r.ID == id && !r.Closing {
				return weekly.Tab{Open: true, ID: id, Begun: r.Claude != nil && r.Claude.LastPrompt != ""}
			}
		}
		return weekly.Tab{}
	}
	t := weekly.Tab{Open: true, ID: id, Changed: tab.LastOutput}
	if c := tab.Record.Claude; c != nil {
		// Most states are forgotten when the program goes, but its last prompt isn't.
		// One asking whether to trust its folder hasn't begun.
		t.Begun = c.State != "" && !c.AtStart || c.LastPrompt != ""
		t.Working, t.Waiting = c.State == claude.Working, c.State == claude.NeedsYou && !c.AtStart || c.State == claude.Error || c.InChat() != ""
	}
	return t
}

// closeImprover closes a finished run's session, unless it's doing something
// or a window is on it. One that low token use ended is asleep, and closes too. It can be reopened from the tab history.
func (s *Server) closeImprover(id string) {
	id = s.tabs.record.Now(id)
	tab := s.tabs.Get(id)
	if tab == nil || tab.Record.Role != improverRole || len(s.windowsOn(id)) > 0 || s.shownInWindow(id) {
		return
	}
	if c := tab.Record.Claude; c != nil && (c.State == claude.Working || c.State == claude.NeedsYou || c.State == claude.Error || c.State == claude.Paused && !tab.Record.Asleep) {
		return
	}
	s.tabs.Close(id)
}
