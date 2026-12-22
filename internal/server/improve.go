package server

// This file runs the weekly improvements: it commits hand edits to the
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
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/improve/repo"
	weekly "github.com/AaronMachin/inout/internal/improve/run"
	"github.com/AaronMachin/inout/internal/settings"
)

// improverRole is the role a weekly run's session starts in.
const improverRole = "improver"

// commitEvery is how long between looks for hand edits. A look can take
// seconds on a busy machine. Tests shorten it.
var commitEvery = 5 * time.Minute

// startImprove adds the op `inout improve run` asks for, and starts the two
// loops. Called before the server takes clients, as calls is read without a
// lock from then on.
func (s *Server) startImprove() {
	runner := s.registerImprove()
	if why := othersFiles(); why != nil {
		log.Printf("server: no weekly improvements: %v", why)
		return
	}
	ctx := s.untilClosed()
	s.every(weekly.Every, func() { runner.Tick(ctx) })
	left := ""
	s.every(commitEvery, func() {
		c, err := repo.Open().Commit(ctx)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("server: committing hand edits: %v", err)
			}
			return
		}
		// The same files are left out every time, so said when that changes.
		if now := fmt.Sprint(c.Skipped); now != left {
			left = now
			for _, f := range c.Skipped {
				log.Printf("server: not kept in the instructions repo: %s: %s", f.Path, f.Reason)
			}
		}
	})
}

// registerImprove adds the improve-run op and gives the Runner behind it.
func (s *Server) registerImprove() *weekly.Runner {
	runner := &weekly.Runner{
		Now:      s.clock,
		Settings: s.savedSettings,
		Open:     s.openImprover,
		Look:     s.lookImprover,
		Close:    s.closeImprover,
		Notify: func(text string) {
			s.toast(text)
			if s.tabs.cfg().Notify {
				s.notify(notifyTitle, text)
			}
		},
	}
	ctx := s.untilClosed()
	s.calls["improve-run"] = func(_ string, raw json.RawMessage) (any, error) {
		var a struct {
			Force bool `json:"force"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if err := othersFiles(); err != nil {
			return nil, err
		}
		id, err := runner.Start(ctx, a.Force)
		if err != nil {
			return nil, err
		}
		return id, nil
	}
	return runner
}

// untilClosed is a context that ends when the server stops.
func (s *Server) untilClosed() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-s.done; cancel() }()
	return ctx
}

// every calls f now and then every d, in a goroutine close waits for, until
// the server stops.
func (s *Server) every(d time.Duration, f func()) {
	if !s.begin() {
		return
	}
	go func() {
		defer s.wg.Done()
		for {
			f()
			if !s.sleep(d) {
				return
			}
		}
	}()
}

// savedSettings is settings.json as it is now, or the settings the server
// has when it was given no file.
func (s *Server) savedSettings() (settings.Settings, error) {
	if s.settingsFile == "" {
		return s.tabs.cfg(), nil
	}
	return settings.Load(s.settingsFile)
}

// othersFiles is why this server mustn't touch the instruction files, if it
// mustn't: one with a state folder of its own (a throwaway, a test) but the
// account's real home folder would be reading files that aren't its to read.
func othersFiles() error {
	if os.Getenv("INOUT_STATE_DIR") == "" || os.Getenv("INOUT_INSTRUCTIONS_HOME") != "" {
		return nil
	}
	real, err := realHome()
	if err != nil {
		return err
	}
	if home, err := os.UserHomeDir(); err != nil || filepath.Clean(home) == filepath.Clean(real) {
		return errors.New("this InOut has its own INOUT_STATE_DIR but your real home folder, so it leaves your instruction files alone. " +
			"Set INOUT_INSTRUCTIONS_HOME to the home folder it should use")
	}
	return nil
}

// realHome is the account's home folder, whatever HOME says.
func realHome() (string, error) {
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
	p, ok := s.work.Get(weekly.Project())
	if !ok {
		p, ok = s.work.FindByName(weekly.ProjectName)
	}
	if !ok {
		p, err = s.work.Create(weekly.ProjectName, "", s.clock())
	} else if p.Archived {
		err = s.work.Restore(p.ID)
	}
	if err != nil {
		return improve.Session{}, err
	}
	tab, err := s.openSession("", role, Opening{Cwd: o.Cwd, Prompt: o.Prompt, Key: o.Key, Title: o.Title, Project: p.ID, Root: true})
	if err != nil {
		return improve.Session{}, err
	}
	return improve.Session{Tab: tab.Record.ID, Project: p.ID, Key: o.Key}, nil
}

// lookImprover is what the session in tab id is doing.
func (s *Server) lookImprover(id string) weekly.Tab {
	tab := s.tabs.Get(id)
	if tab == nil {
		return weekly.Tab{}
	}
	t := weekly.Tab{Open: true, Changed: tab.LastOutput}
	if c := tab.Record.Claude; c != nil {
		t.Working, t.Waiting = c.State == claude.Working, c.State == claude.NeedsYou
	}
	return t
}

// closeImprover closes a finished run's session, unless it's doing something
// or a window is on it. It can be reopened from the tab history.
func (s *Server) closeImprover(id string) {
	tab := s.tabs.Get(id)
	if tab == nil || tab.Record.Role != improverRole || len(s.windowsOn(id)) > 0 {
		return
	}
	if c := tab.Record.Claude; c != nil && (c.State == claude.Working || c.State == claude.NeedsYou) {
		return
	}
	s.tabs.Close(id)
}
