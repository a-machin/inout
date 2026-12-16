package server

// This file is the keys a tab's own program says work in it now, which
// windows show in their bottom bar (the tab-hints call). The forum and the
// board send theirs as they change.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// maxTabHints is the most hints a tab has, and tabHintLength the most
// characters in a hint's key, and in its label.
const maxTabHints, tabHintLength = 8, 20

// registerHintCalls adds tab-hints. It's about the calling tab and no other:
// an id among its arguments is ignored.
func (s *Server) registerHintCalls() {
	s.calls["tab-hints"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Hints []protocol.TabHint `json:"hints"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if _, err := s.callerRecord("tab-hints", caller); err != nil {
			return nil, err
		}
		changed, err := s.tabs.SetHints(caller, plainHints(a.Hints))
		if err != nil {
			return nil, err
		}
		if changed {
			// Not a changed event: plugins and the tab's screen have nothing
			// new.
			s.resendTabs()
		}
		return "ok", nil
	}
}

// plainHints is hints as plain text within the limits: one with no key or no
// label goes, and a press too long to be a key is none.
func plainHints(hints []protocol.TabHint) []protocol.TabHint {
	plain := func(s string) string {
		s = claude.OneLineWhole(ansi.Strip(s))
		// A character can have any number of accents on it.
		if r := []rune(s); len(r) > 4*tabHintLength {
			s = string(r[:4*tabHintLength])
		}
		return claude.Shorten(s, tabHintLength)
	}
	var out []protocol.TabHint
	for _, h := range hints {
		h.Key, h.Label = plain(h.Key), plain(h.Label)
		if h.Key == "" || h.Label == "" {
			continue
		}
		if utf8.RuneCountInString(h.Press) > tabHintLength {
			h.Press = ""
		}
		if out = append(out, h); len(out) == maxTabHints {
			break
		}
	}
	return out
}

// SetHints gives tab id's program those hints, and reports whether they're
// new. A shell's or a Claude's tab has none: what runs in it can end with the
// tab still there, and would leave its hints behind.
func (ts *Tabs) SetHints(id string, hints []protocol.TabHint) (changed bool, err error) {
	ts.mu.Lock()
	e := ts.tabs[id]
	switch {
	case e == nil:
		err = fmt.Errorf("no tab has the id %s", id)
	case e.tab.Record.Kind == "shell" || e.tab.Record.Kind == "claude":
		err = errors.New("only a tab's own program has hints, not what runs in a shell or a Claude")
	case !slices.Equal(e.tab.Record.Hints, hints):
		e.tab.Record.Hints = hints
		changed = true
	}
	ts.mu.Unlock()
	if changed {
		ts.markDirty()
	}
	return changed, err
}

// forgetHints drops tab id's hints as its program has ended, before another
// starts in its place and sends its own.
func (ts *Tabs) forgetHints(id string) {
	ts.update(id, func(r *store.TabRecord) bool {
		had := len(r.Hints) > 0
		r.Hints = nil
		return had
	})
}
