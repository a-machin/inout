package server

// This file reads and replaces what A has typed in a Claude's prompt box,
// through Claude's own ctrl+g (see draftedit): the server presses it, and the
// editor Claude then runs asks here what to do.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/term"
)

// Swapped by tests.
var (
	// draftOpens is how long Claude has to run its editor.
	draftOpens = 10 * time.Second
	// draftLate is how long after giving up an editor is still taken for
	// the server's: it then changes nothing, rather than A's editor opening.
	draftLate = 30 * time.Second
	// draftSaves is how long the editor has to say it saved.
	draftSaves = 5 * time.Second
	// draftSettles is how long Claude has to load the file and take keys
	// again once the editor has saved it.
	draftSettles = 200 * time.Millisecond
)

var (
	errDraftOld     = errors.New("this Claude started before InOut could read its draft. Reload the tab (prefix then L) and try again")
	errDraftBusy    = errors.New("InOut is already reading this draft")
	errDraftShell   = errors.New("that's a shell command, not a prompt")
	errDraftNoBox   = errors.New("Claude's prompt box isn't open. Answer what it's asking first")
	errDraftSilent  = errors.New("Claude didn't hand over its draft. It may be asking you something")
	errDraftChanged = errors.New("the draft in Claude's box has changed since, so it was left alone")
	errDraftUnsure  = errors.New("Claude hasn't said whether it took the brief. Look at its box before you type")
	errDraftGone    = errors.New("that session isn't running")
)

// draftSwap is one press of ctrl+g by the server and what it's for.
type draftSwap struct {
	was, now *string // what to replace and with what, nil to only read
	opened   chan draftOpened
	saved    chan error
	quitAt   time.Time // when the server gave up on it, zero while it waits
	owed     int       // earlier presses given up on whose editor may still open
}

type draftOpened struct {
	text string
	err  error
}

// readDraft is what's typed in tab's Claude, exactly.
func (s *Server) readDraft(ctx context.Context, tab string) (string, error) {
	return s.pressEditor(ctx, tab, &draftSwap{})
}

// replaceDraft puts now in tab's Claude in place of was, unsent. It changes
// nothing when was isn't what's there.
func (s *Server) replaceDraft(ctx context.Context, tab, was, now string) error {
	_, err := s.pressEditor(ctx, tab, &draftSwap{was: &was, now: &now})
	return err
}

func (s *Server) pressEditor(ctx context.Context, tab string, d *draftSwap) (string, error) {
	t := s.tabs.Get(tab)
	switch {
	case t == nil || s.tabs.isReturning(tab):
		return "", errDraftGone
	case !t.Term.Drafts():
		return "", errDraftOld
	case t.Record.Claude == nil: // starting, or asking whether to trust the folder
		return "", errDraftNoBox
	case !claudeAtPrompt(t):
		return "", errDraftGone
	case inShellMode(t.Term):
		return "", errDraftShell
	}
	d.opened, d.saved = make(chan draftOpened, 1), make(chan error, 1)
	s.draftMu.Lock()
	if old := s.drafts[tab]; old != nil && old.quitAt.IsZero() {
		s.draftMu.Unlock()
		return "", errDraftBusy
	} else if old != nil && s.clock().Sub(old.quitAt) < draftLate {
		d.owed = old.owed + 1
	}
	s.drafts[tab] = d
	s.draftMu.Unlock()

	if !s.input(tab, "ctrl+g", func(in *tabInput) {
		in.withTerm(s, func(tm *term.Term) { tm.SendKey(uv.Key{Code: 'g', Mod: uv.ModCtrl}) })
	}) {
		s.draftDone(tab, d)
		return "", errDraftGone
	}
	wait := time.NewTimer(draftOpens)
	defer wait.Stop()
	var got draftOpened
	select {
	case got = <-d.opened:
	case <-wait.C:
		return "", s.giveUp(tab, d, errDraftSilent)
	case <-ctx.Done():
		return "", s.giveUp(tab, d, ctx.Err())
	}
	if got.err != nil || d.now == nil {
		if s.draftDone(tab, d); got.err == nil && strings.TrimSpace(got.text) != "" {
			s.drafting(tab, true) // nothing may be typed over it
		}
		return got.text, got.err
	}
	// The editor has the brief. Whatever happens now, it's told of.
	defer s.draftDone(tab, d)
	s.drafting(tab, true)
	select {
	case err := <-d.saved:
		if err != nil {
			return "", err
		}
	case <-time.After(draftSaves):
		return "", errDraftUnsure
	}
	time.Sleep(draftSettles)
	return "", nil
}

// draftDone forgets d, but for the editors still owed to earlier presses.
func (s *Server) draftDone(tab string, d *draftSwap) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	if s.drafts[tab] != d {
		return
	}
	if delete(s.drafts, tab); d.owed > 0 {
		s.drafts[tab] = &draftSwap{quitAt: s.clock(), owed: d.owed - 1}
	}
}

// giveUp stops waiting for d's editor, and returns why. d stays known for
// draftLate, in case it opens after all.
func (s *Server) giveUp(tab string, d *draftSwap, why error) error {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	if s.drafts[tab] == d {
		d.quitAt = s.clock()
	}
	return why
}

// registerDraft adds the calls the editor makes.
func (s *Server) registerDraft() {
	s.calls["draft-open"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Box  bool   `json:"box"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		mine, text := s.draftOpen(caller, a.Box, a.Text)
		return struct {
			Mine bool    `json:"mine"`
			Text *string `json:"text,omitempty"`
		}{mine, text}, nil
	}
	s.calls["draft-saved"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		s.draftMu.Lock()
		d := s.drafts[caller]
		s.draftMu.Unlock()
		if d != nil && d.now != nil {
			var err error
			if a.Error != "" {
				err = errors.New("the brief couldn't be saved: " + a.Error)
			}
			select {
			case d.saved <- err:
			default:
			}
		}
		return nil, nil
	}
}

// draftOpen is tab's Claude having opened its editor, on its prompt box (box)
// with text in it, or on something else. mine says the server pressed the
// key; now is what to put in the box, nil to leave it.
func (s *Server) draftOpen(tab string, box bool, text string) (mine bool, now *string) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	d := s.drafts[tab]
	switch {
	case d == nil:
		return false, nil
	case !d.quitAt.IsZero():
		// Late: one press opens one editor, so once they've all opened the
		// next is A's.
		if d.owed--; d.owed < 0 {
			delete(s.drafts, tab)
		}
		return s.clock().Sub(d.quitAt) < draftLate, nil
	}
	got := draftOpened{text: text}
	switch {
	case !box:
		got.err = errDraftNoBox
	case d.was != nil && *d.was != text:
		got.err = errDraftChanged
	default:
		now = d.now
	}
	select {
	case d.opened <- got:
	default:
		return false, nil // it has had its editor already
	}
	return true, now
}

// inShellMode reports whether the Claude on tm's screen has its box in shell
// mode (!), which its editor isn't told: the box is what's between the last
// two rules across the screen.
func inShellMode(tm *term.Term) bool {
	lines, _, _ := tm.Screen()
	return shellBox(tm.PlainLines(tm.HistoryLen(), len(lines)))
}

func shellBox(rows []term.Plain) bool {
	last := -1
	for i := len(rows) - 1; i >= 0; i-- {
		if !strings.HasPrefix(strings.TrimSpace(rows[i].Text), "────") {
			continue
		}
		if last >= 0 {
			return last > i+1 && strings.HasPrefix(rows[i+1].Text, "!")
		}
		last = i
	}
	return false
}
