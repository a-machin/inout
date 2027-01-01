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
	"github.com/AaronMachin/inout/internal/tabprog"
)

// maxTabHints is the most hints a tab has, tabHintLength the most
// characters in a hint's key, and in its label, and tabTitleLength in a
// crumb or what goes beside it.
const maxTabHints, tabHintLength, tabTitleLength = 8, 24, 80

// registerHintCalls adds tab-hints, which is about the calling tab and no
// other: an id among its arguments is ignored. It adds build too.
func (s *Server) registerHintCalls() {
	// The build the server runs, for a tab's program to see that it's an older
	// one (tabprog.Swap).
	build := tabprog.Installed(s.build, inoutBin())
	s.calls["build"] = func(string, json.RawMessage) (any, error) { return build, nil }
	s.calls["tab-hints"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Hints []protocol.TabHint `json:"hints"`
			Crumb string             `json:"crumb"`
			Aside string             `json:"aside"`
			About *protocol.TabAbout `json:"about"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if _, err := s.callerRecord("tab-hints", caller); err != nil {
			return nil, err
		}
		changed, err := s.tabs.SetHints(caller, plainHints(a.Hints), plainLine(a.Crumb, tabTitleLength), plainLine(a.Aside, tabTitleLength))
		if err != nil {
			return nil, err
		}
		if a.About != nil {
			a.About = &protocol.TabAbout{Tab: plainLine(a.About.Tab, tabTitleLength), Project: plainLine(a.About.Project, tabTitleLength)}
		}
		if s.tabs.setAbout(caller, a.About) {
			changed = true
		}
		if changed {
			// Not a changed event: plugins and the tab's screen have nothing
			// new.
			s.resendTabs()
		}
		return "ok", nil
	}
}

// plainLine is s as one line of plain text of at most length characters.
func plainLine(s string, length int) string {
	s = claude.OneLineWhole(ansi.Strip(s))
	// A character can have any number of accents on it.
	if r := []rune(s); len(r) > 4*length {
		s = string(r[:4*length])
	}
	return claude.Shorten(s, length)
}

// plainHints is hints as plain text within the limits: one with no key or no
// label goes, and a press too long to be a key is none.
func plainHints(hints []protocol.TabHint) []protocol.TabHint {
	var out []protocol.TabHint
	for _, h := range hints {
		h.Key, h.Label = plainLine(h.Key, tabHintLength), plainLine(h.Label, tabHintLength)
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

// SetHints gives tab id's program those hints and title, and reports whether
// they're new. A shell's or a Claude's tab has none: what runs in it can end with the
// tab still there, and would leave its hints behind.
func (ts *Tabs) SetHints(id string, hints []protocol.TabHint, crumb, aside string) (changed bool, err error) {
	ts.mu.Lock()
	e := ts.tabs[id]
	switch {
	case e == nil:
		err = fmt.Errorf("no tab has the id %s", id)
	case e.tab.Record.Kind == "shell" || e.tab.Record.Kind == "claude":
		err = errors.New("only a tab's own program has hints, not what runs in a shell or a Claude")
	case !slices.Equal(e.tab.Record.Hints, hints) || e.tab.Record.Crumb != crumb || e.tab.Record.Aside != aside:
		e.tab.Record.Hints, e.tab.Record.Crumb, e.tab.Record.Aside = hints, crumb, aside
		changed = true
	}
	ts.mu.Unlock()
	if changed {
		ts.markDirty()
	}
	return changed, err
}

// setAbout keeps what tab id's program says it's showing, and reports whether
// that's new. As with its hints, no event goes with it.
func (ts *Tabs) setAbout(id string, about *protocol.TabAbout) (changed bool) {
	ts.mu.Lock()
	if e := ts.tabs[id]; e != nil {
		was := e.tab.Record.About
		e.tab.Record.About = about
		changed = (was == nil) != (about == nil) || was != nil && *was != *about
	}
	ts.mu.Unlock()
	if changed {
		ts.markDirty()
	}
	return changed
}

// forgetHints drops tab id's hints as its program has ended, before another
// starts in its place and sends its own.
func (ts *Tabs) forgetHints(id string) {
	ts.update(id, func(r *store.TabRecord) bool {
		had := len(r.Hints) > 0 || r.Crumb != "" || r.Aside != "" || r.About != nil
		r.Hints, r.Crumb, r.Aside, r.About = nil, "", "", nil
		return had
	})
}
