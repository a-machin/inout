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

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/term"
)

// Swapped by tests.
var (
	// draftOpens is how long Claude has to run its editor.
	draftOpens = 10 * time.Second
	// draftLate is how long after giving up an editor is still taken for
	// the server's: it then changes nothing, rather than A's editor opening.
	draftLate = 30 * time.Second
	// draftCloses is how long the editor has to say it's done, and then to
	// end.
	draftCloses = 5 * time.Second
	// draftSettles is how long Claude has to load the file and draw its box
	// again once the editor has ended, and draftQuiet how long its screen
	// stays the same when it has.
	draftSettles = 2 * time.Second
	draftQuiet   = 150 * time.Millisecond
)

// draftMax is the longest draft that's read, in bytes.
const draftMax = 500_000

var (
	errDraftOld     = errors.New("this Claude started before InOut could read its draft. Copy your draft, then close the session and reopen it from \"" + keys.TabHistory.Label() + "\" in the palette: it carries on where it was")
	errDraftShell   = errors.New("that's a shell command, not a prompt")
	errDraftNoBox   = errors.New("Claude's prompt box isn't open. Answer what it's asking first")
	errDraftSilent  = errors.New("Claude didn't hand over its draft. It may be asking you something")
	errDraftChanged = errors.New("the draft in Claude's box has changed since, so it was left alone")
	errDraftUnsure  = errors.New("Claude hasn't said whether it took the brief. Look at its box before you type")
	errDraftGone    = errors.New("that session isn't running")
	errDraftLong    = errors.New("that draft is too long to improve")
)

// draftSwap is one press of ctrl+g by the server and what it's for.
type draftSwap struct {
	was, now *string // what to replace and with what, nil to only read
	opened   chan draftOpened
	closed   chan draftClosed
	over     chan struct{} // closed once Claude takes keys again
	quitAt   time.Time     // when the server gave up on it, zero while it waits
	owed     int           // earlier presses given up on whose editor may still open
}

// draftOpened is what the editor was opened on.
type draftOpened struct {
	text string
	err  error
}

// draftClosed is the editor about to end, as process pid.
type draftClosed struct {
	pid int
	err error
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

// pressEditor presses ctrl+g for d. Until Claude takes keys again what's
// typed into the tab, from any window, waits in its input queue.
func (s *Server) pressEditor(ctx context.Context, tab string, d *draftSwap) (string, error) {
	d.opened, d.closed, d.over = make(chan draftOpened, 1), make(chan draftClosed, 1), make(chan struct{})
	if err := s.claimDraft(ctx, tab, d); err != nil {
		return "", err
	}
	t := s.tabs.Get(tab)
	var why error
	switch {
	case t == nil || s.tabs.isReturning(tab):
		why = errDraftGone
	case !t.Term.Drafts():
		why = errDraftOld
	case t.Record.Claude == nil || t.Record.Claude.AtStart: // starting, or asking whether to trust the folder
		why = errDraftNoBox
	case !claudeAtPrompt(t):
		why = errDraftGone
	case inShellMode(t.Term):
		why = errDraftShell
	case !s.input(tab, "ctrl+g", func(in *tabInput) {
		in.withTerm(s, func(tm *term.Term) { tm.SendKey(uv.Key{Code: 'g', Mod: uv.ModCtrl}) })
		<-d.over
	}):
		why = errDraftGone
	}
	if why != nil {
		s.draftDone(tab, d)
		return "", why
	}

	wait := time.NewTimer(draftOpens)
	defer wait.Stop()
	var got draftOpened
	select {
	case got = <-d.opened:
	case <-wait.C:
		why = errDraftSilent
	case <-ctx.Done():
		why = ctx.Err()
	}
	if why != nil {
		var opened bool
		if got, opened = s.giveUp(tab, d); !opened {
			return "", why
		}
	}
	// It has opened, so it's seen through to its end whatever happens now.
	var end draftClosed
	select {
	case end = <-d.closed:
	case <-time.After(draftCloses):
		end.err = errDraftUnsure
		if d.now == nil {
			end.err = errDraftSilent
		}
	}
	if got.err == nil && strings.TrimSpace(got.text) != "" {
		s.drafting(tab, true) // nothing may be typed over it
	}
	settled := func() {
		s.draftSettled(t.Term, end.pid)
		s.draftDone(tab, d)
	}
	if d.now == nil {
		go settled() // the draft is here: no need to wait to rewrite it
	} else {
		settled()
	}
	if got.err != nil {
		return "", got.err
	}
	return got.text, end.err
}

// claimDraft makes d tab's one press, once any before it is over.
func (s *Server) claimDraft(ctx context.Context, tab string, d *draftSwap) error {
	for {
		s.draftMu.Lock()
		old := s.drafts[tab]
		if old == nil || !old.quitAt.IsZero() {
			if old != nil && s.clock().Sub(old.quitAt) < draftLate {
				d.owed = old.owed + 1
			}
			s.drafts[tab] = d
			s.draftMu.Unlock()
			return nil
		}
		s.draftMu.Unlock()
		select {
		case <-old.over:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// draftSettled waits for the editor, process pid (0 when it never said), to
// end and for Claude to have drawn its box again: until then what's typed
// could go under what the editor saved.
func (s *Server) draftSettled(tm *term.Term, pid int) {
	until := time.Now().Add(draftCloses)
	for pid > 0 && proc.Alive(pid) && time.Now().Before(until) {
		time.Sleep(10 * time.Millisecond)
	}
	screen := func() string {
		lines, _, _ := tm.Screen()
		return strings.Join(lines, "\n")
	}
	first := screen()
	last, since, changed := first, time.Now(), false
	for until = time.Now().Add(draftSettles); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		if now := screen(); now != last {
			last, since, changed = now, time.Now(), true
		} else if changed && time.Since(since) >= draftQuiet {
			return
		}
	}
}

// draftDone lets the tab take keys again and forgets d, but for the editors
// still owed to earlier presses.
func (s *Server) draftDone(tab string, d *draftSwap) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	close(d.over)
	if s.drafts[tab] != d {
		return
	}
	if delete(s.drafts, tab); d.owed > 0 {
		s.drafts[tab] = &draftSwap{quitAt: s.clock(), owed: d.owed - 1}
	}
}

// giveUp stops waiting for d's editor, unless it has opened after all, when
// it gives what on. d stays known for draftLate, in case it opens later.
func (s *Server) giveUp(tab string, d *draftSwap) (got draftOpened, opened bool) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	select {
	case got = <-d.opened:
		return got, true
	default:
	}
	d.quitAt = s.clock()
	close(d.over)
	return got, false
}

// ownEditorKey is A pressing ctrl+g in tab: the next editor is A's.
func (s *Server) ownEditorKey(tab string) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	if d := s.drafts[tab]; d != nil && !d.quitAt.IsZero() {
		delete(s.drafts, tab)
	}
}

// registerDraft adds the calls the editor makes.
func (s *Server) registerDraft() {
	s.calls["draft-open"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Box  bool   `json:"box"`
			Long bool   `json:"long"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		got := draftOpened{text: a.Text}
		if !a.Box {
			got.err = errDraftNoBox
		} else if a.Long || len(a.Text) > draftMax {
			got.err = errDraftLong
		}
		mine, text := s.draftOpen(caller, got)
		return struct {
			Mine bool    `json:"mine"`
			Text *string `json:"text,omitempty"`
		}{mine, text}, nil
	}
	s.calls["draft-closed"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			PID   int    `json:"pid"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		end := draftClosed{pid: a.PID}
		if a.Error != "" {
			end.err = errors.New("the brief couldn't be saved: " + a.Error)
		}
		s.draftMu.Lock()
		defer s.draftMu.Unlock()
		if d := s.drafts[caller]; d != nil && d.quitAt.IsZero() {
			select {
			case d.closed <- end:
			default:
			}
		}
		return nil, nil
	}
}

// draftOpen is tab's Claude having opened its editor on got. mine says the
// server pressed the key; now is what to put in the box, nil to leave it.
func (s *Server) draftOpen(tab string, got draftOpened) (mine bool, now *string) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	d := s.drafts[tab]
	switch {
	case d == nil:
		return false, nil
	case !d.quitAt.IsZero():
		if s.clock().Sub(d.quitAt) >= draftLate {
			delete(s.drafts, tab)
			return false, nil
		}
		if got.err == errDraftNoBox {
			return false, nil // some other program's editor
		}
		// Late: one press opens one editor, so once they've all opened the
		// next is A's.
		if d.owed--; d.owed < 0 {
			delete(s.drafts, tab)
		}
		return true, nil
	}
	if got.err == nil && d.was != nil && *d.was != got.text {
		got.err = errDraftChanged
	}
	if got.err == nil {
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
