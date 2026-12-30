package server

// This file keeps how far along each session's work is (internal/stage), from
// git and the last run of tests in its tab. It costs no tokens: nothing is asked
// of a model or added to a session. It looks in the background, one tab at a
// time, so nothing that draws or takes a key waits for it.

import (
	"context"
	"errors"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/stage"
	"github.com/AaronMachin/inout/internal/store"
)

const (
	stageTick  = 2 * time.Second  // how often it sees whether a tab needs a look
	stageRest  = 5 * time.Second  // the least between two looks at a tab
	stageAgain = time.Minute      // when a tab is looked at with nothing heard from it, while a window is open
	stageWait  = 20 * time.Second // how long one look may take
)

// noStage are the roles whose sessions change no code of their own.
var noStage = []string{"harness", "improver", "planner", "repo", "reviewer", "scout", "standing", "writer"}

// stages is each tab's stage and when it was last looked at. A tab that isn't
// in shown has none.
type stages struct {
	mu     sync.Mutex
	shown  map[string]stage.Stage
	heard  map[string]bool // something happened in it since its last look
	looked map[string]time.Time
	looker stage.Looker // lookAtStages alone uses it
}

func (g *stages) of(tab string) stage.Stage {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.shown[tab]
}

// look has tab looked at soon.
func (g *stages) look(tab string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.heard == nil {
		g.heard = map[string]bool{}
	}
	g.heard[tab] = true
}

// hook has tab looked at after an event that may have changed its files.
func (g *stages) hook(tab string, e claude.Event) {
	switch e.Name {
	case "SessionStart", "Stop":
	case "PostToolUse":
		if !slices.Contains([]string{"Edit", "Write", "MultiEdit", "NotebookEdit", "Bash"}, e.ToolName) {
			return
		}
	default:
		return
	}
	g.look(tab)
}

// hasStage is whether r is a session that can have a stage, whatever its folder.
func hasStage(r store.TabRecord) bool {
	return r.InBar() && (r.Kind == "claude" || r.Kind == agentKind) && r.Key != "main" && !slices.Contains(noStage, r.Role)
}

// runStages keeps the stages until the server closes.
func (s *Server) runStages() {
	defer s.wg.Done()
	tick := time.NewTicker(stageTick)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
			now, window := time.Now(), len(s.clientsNow()) > 0
			if s.lookAtStages(now, window) {
				s.resendTabs()
			}
			if window {
				s.same.again(now)
			}
		}
	}
}

// lookAtStages looks at each tab that something happened in, and with a window
// open at each not looked at for stageAgain, and reports whether a stage changed.
func (s *Server) lookAtStages(now time.Time, window bool) bool {
	g := &s.stages
	at := map[string]string{} // the worktree of each tab that has one
	in := map[string]int{}    // how many are in each worktree
	var tabs []store.TabRecord
	for _, t := range s.tabs.List() {
		if r := t.Record; hasStage(r) {
			tabs = append(tabs, r)
			if root := stage.Worktree(r.Cwd); root != "" {
				at[r.ID] = root
				in[root]++
			}
		}
	}
	g.looker.Forget(in)
	changed := false
	set := func(tab string, to stage.Stage) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.shown == nil {
			g.shown = map[string]stage.Stage{}
		}
		if g.shown[tab] == to {
			return
		}
		changed = true
		if g.shown[tab] = to; to == (stage.Stage{}) {
			delete(g.shown, tab)
		}
	}
	g.mu.Lock()
	if g.looked == nil {
		g.looked = map[string]time.Time{}
	}
	gone := []string{}
	for tab := range g.looked {
		if !slices.ContainsFunc(tabs, func(r store.TabRecord) bool { return r.ID == tab }) {
			gone = append(gone, tab)
			delete(g.looked, tab)
		}
	}
	g.mu.Unlock()
	for _, tab := range gone {
		set(tab, stage.Stage{})
	}
	for _, r := range tabs {
		select {
		case <-s.done:
			return changed
		default:
		}
		// Two sessions in one worktree: whose work it is can't be told.
		root := at[r.ID]
		if root == "" || in[root] > 1 {
			set(r.ID, stage.Stage{})
			g.mu.Lock()
			g.looked[r.ID] = time.Time{}
			g.mu.Unlock()
			continue
		}
		g.mu.Lock()
		since := now.Sub(g.looked[r.ID])
		due := g.heard[r.ID] && since >= stageRest || window && since >= stageAgain
		if due {
			delete(g.heard, r.ID) // before it looks, so what happens meanwhile has it look again
			g.looked[r.ID] = now
		}
		g.mu.Unlock()
		if !due {
			continue
		}
		// As it is now: a run may have come in while the others were looked at.
		if t := s.tabs.Get(r.ID); t != nil {
			set(r.ID, s.stageOf(t.Record, root))
		}
	}
	return changed
}

// stageOf is r's stage, none when git doesn't say: an old one may no longer hold.
func (s *Server) stageOf(r store.TabRecord, root string) stage.Stage {
	ctx, cancel := context.WithTimeout(context.Background(), stageWait)
	defer cancel()
	looked := make(chan struct{})
	defer close(looked)
	go func() {
		select {
		case <-s.done:
			cancel()
		case <-looked:
		}
	}()
	run := stage.Run{}
	if r.TestRun != nil {
		run = *r.TestRun
	}
	f, err := s.stages.looker.Look(ctx, root, time.Unix(r.Created, 0), run.Tree != "")
	if errors.Is(err, stage.ErrMoved) {
		s.stages.look(r.ID) // again, soon
		return stage.Stage{}
	}
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("server: can't tell how far %s is: %v", r.ID, err)
		}
		return stage.Stage{}
	}
	if run.Tree != "" && f.Tree != "" {
		if run, err = stage.StillFailing(root, f.Tree, run); err != nil {
			log.Printf("server: can't tell which tests fail for %s: %v", r.ID, err)
			return stage.Stage{}
		}
	}
	return stage.Of(f, run)
}
