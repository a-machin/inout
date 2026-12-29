package server

// This file is a window having the draft in a Claude's box rewritten as a
// brief (see protocol.TypeImprove).

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/AaronMachin/inout/internal/activity"
	"github.com/AaronMachin/inout/internal/prompt"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/spend"
)

const (
	// improveModel writes the briefs. haiku, which writes the session
	// records, added asks of its own to them.
	improveModel = "sonnet"
	// recentMessages is how many of a session's last prompts and replies the
	// model is shown, and recentText how much of them.
	recentMessages = 6
	recentText     = 8000
	// styleText is how much of A's own CLAUDE.md it's shown.
	styleText = 40000
)

// improve acts on a window's improve message. The window has one at a time.
func (c *client) improve(m protocol.Message) {
	if m.Improve == nil {
		c.fail(m.ID, "an improve message needs what to do")
		return
	}
	say := func(a protocol.Improve, err error) {
		if err != nil {
			a = protocol.Improve{State: protocol.ImproveFailed, Error: err.Error()}
		}
		c.send(protocol.Message{Type: protocol.TypeImprove, ID: m.ID, Tab: m.Tab, Improve: &a})
	}
	switch m.Improve.Do {
	case protocol.ImproveStart:
		if c.improving != nil {
			c.improving()
		}
		ctx, stop := context.WithCancel(context.Background())
		c.improving, c.improveID = stop, m.ID
		if !c.srv.begin() {
			return
		}
		go func() {
			defer c.srv.wg.Done()
			defer stop()
			go func() { // the model goes with the server
				select {
				case <-c.srv.done:
					stop()
				case <-ctx.Done():
				}
			}()
			draft, err := c.srv.readDraft(ctx, m.Tab)
			if err == nil && strings.TrimSpace(draft) == "" {
				err = prompt.ErrNothing
			}
			if ctx.Err() != nil {
				return
			}
			if say(protocol.Improve{State: protocol.ImproveDraft, Draft: draft}, err); err != nil {
				return
			}
			var got prompt.Brief
			permit, err := c.srv.spend.Asked(ctx, spend.ImprovePrompt)
			if err == nil {
				defer permit.Done()
				j := c.srv.improveJob(ctx, m.Tab, draft)
				j.Permit = permit
				got, err = prompt.Improve(j)
			}
			if ctx.Err() == nil {
				say(protocol.Improve{State: protocol.ImproveBrief, Draft: draft, Brief: got.Text, Strange: got.Strange}, err)
			}
		}()
	case protocol.ImproveStop:
		if c.improving != nil && c.improveID == m.ID {
			c.improving()
			c.improving = nil
		}
	case protocol.ImproveTake:
		if strings.TrimSpace(m.Improve.Brief) == "" {
			say(protocol.Improve{}, errors.New("there's no brief to use"))
			return
		}
		go func() {
			// Not stopped with the window: it's changing A's box.
			err := c.srv.replaceDraft(context.Background(), m.Tab, m.Improve.Draft, m.Improve.Brief)
			say(protocol.Improve{State: protocol.ImproveTaken}, err)
		}()
	default:
		c.fail(m.ID, "unknown improve step "+m.Improve.Do)
	}
}

// improveJob is what the model is given for draft in tab: only what the
// session already shows, and how A likes things written.
func (s *Server) improveJob(ctx context.Context, tab, draft string) prompt.Job {
	j := prompt.Job{Draft: draft, Model: improveModel, Claude: s.smallClaude(), Style: ownStyle()}
	t := s.tabs.Get(tab)
	if t == nil {
		return j
	}
	r := t.Record
	j.Cwd = r.Cwd
	if info, err := os.Stat(r.Cwd); err != nil || !info.IsDir() {
		j.Cwd = os.TempDir()
	}
	j.Shown = prompt.Shown{Branch: branchOf(r.Cwd), Title: r.Title}
	if r.Repo != "" {
		j.Shown.Repo = filepath.Base(r.Repo)
	}
	if s.work != nil {
		if p, ok := s.work.Get(r.ProjectID); ok {
			j.Shown.Project = p.Name
		}
	}
	path, session := s.tabs.autoSource(tab)
	if path != "" {
		if rec, from, err := readAuto(path); err == nil && rec != nil && (from == "" || from == session) {
			j.Shown.Summary = strings.TrimSpace(rec.Summary + "\n" + rec.Now)
		}
	}
	if home, err := os.UserHomeDir(); err == nil && session != "" {
		if s.tabs.claudeHome != "" {
			home = s.tabs.claudeHome
		}
		if got, err := activity.Read(ctx, readers.Claude(home), session); err == nil {
			j.Shown.Recent = recent(got.Events)
		}
	}
	return j
}

// recent is the last few prompts and replies in events (newest first),
// oldest first.
func recent(events []activity.Event) string {
	out, n := "", 0
	for _, e := range events {
		who := map[string]string{"Prompt": "User", "Reply": "Agent"}[e.Label]
		if who == "" || strings.TrimSpace(e.Detail) == "" {
			continue
		}
		line := who + ": " + strings.TrimSpace(e.Detail) + "\n"
		if n == recentMessages || len(out)+len(line) > recentText {
			break
		}
		out, n = line+out, n+1
	}
	return out
}

// smallClaude is the claude program the session records run, which the notes
// plugin's settings can name, "" for the usual one.
func (s *Server) smallClaude() string {
	var in struct {
		Claude string `json:"claude"`
	}
	json.Unmarshal(s.tabs.cfg().Plugins["notes"], &in)
	return in.Claude
}

// ownStyle is A's own CLAUDE.md, which says how A likes things written.
func ownStyle() string {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".claude")
	}
	b, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if err != nil {
		return ""
	}
	return strings.ToValidUTF8(string(b[:min(len(b), styleText)]), "")
}
