package decisions

import (
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// At /clear InOut first says the tab has no session. Once Claude has started the
// new one it says the tab is on it and that it started, in either order. The
// decisions move when the start is handled (SessionStarted). An answer whose
// time is up in between waits for that, as until then no tab has its session,
// and it would open another.

// clearWait is how long it waits. No session on a tab is also Claude having
// quit, and then none starts.
const clearWait = 10 * time.Second

// tabStart is the last session a tab started, as claude/sessionStart had it.
type tabStart struct {
	session string
	// early is that InOut hasn't said since that the tab is on it.
	early bool
}

// startedOn is tab having started session, its decisions moved.
func (h *panes) startedOn(tab, session string) {
	early := h.tabs()[tab].Session != session
	h.mu.Lock()
	if h.starts == nil {
		h.starts = map[string]tabStart{}
	}
	h.starts[tab] = tabStart{session, early}
	h.mu.Unlock()
	h.moveHolds(tab, session)
}

// TabOn is InOut's word on the session a tab is on, "" for none.
func (h *panes) TabOn(tab string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s, ok := h.starts[tab]; ok {
		s.early = false
		h.starts[tab] = s
	}
}

// startedEarly is the tab that has started session, before InOut's record of it
// says so.
func (h *panes) startedEarly(session string) (tabRecord, bool) {
	tabs := h.tabs()
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, s := range h.starts {
		if t, open := tabs[id]; open && s.early && s.session == session {
			return t, true
		}
	}
	return tabRecord{}, false
}

// clearing is whether hold hd's tab is between two sessions.
func (h *panes) clearing(hd deliver.Hold) bool {
	t, open := h.tabs()[hd.Tab]
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.starts[hd.Tab]
	if !open || s.early {
		return false
	}
	return t.Session == "" || t.Session != hd.Session && t.Session != s.session
}

// betweenSessions is w with tab on the session of an answer on its way there,
// while InOut has the tab between two sessions, so the strip goes on showing the
// answer and u takes it back. Any other time it's w.
func (h *panes) betweenSessions(w world, tab string, running []deliver.Hold) world {
	t, open := w.tabs[tab]
	if !open {
		return w
	}
	for _, hd := range running {
		if hd.Tab != tab || hd.Session == "" || hd.Session == t.Session {
			continue
		}
		if on, early := h.startedEarly(hd.Session); h.clearing(hd) || early && on.ID == tab {
			t.Session = hd.Session
			w.tabs = maps.Clone(w.tabs)
			w.tabs[tab] = t
			return w
		}
	}
	return w
}

// afterClear returns once hold hd's tab isn't between two sessions, or clearWait
// is up. The hold can be undone meanwhile (deliver.Holds.Settle).
func (h *panes) afterClear(hd deliver.Hold) { h.wait(func() bool { return h.clearing(hd) }) }

// wait returns once busy says no, or clearWait is up.
func (h *panes) wait(busy func() bool) {
	for end := time.Now().Add(clearWait); busy() && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
}

// astray is whether no tab has session, while hold hd's tab is still between
// two, or its start hasn't been taken in.
func (h *panes) astray(hd deliver.Hold, session string) bool {
	if _, found := h.sessionTab(session); found || h.isReopening(session) {
		return false
	}
	t, open := h.tabs()[hd.Tab]
	return h.clearing(hd) || open && session != hd.Session && t.Session == hd.Session
}

// moveHolds puts tab's holds under the session it has started, when any of their
// decisions have gone to it, so the countdown and u go on there.
func (h *panes) moveHolds(tab, session string) {
	if h.deps.holds == nil {
		return
	}
	for _, hd := range h.deps.holds.Running() {
		if hd.Tab == tab && hd.Session != session && slices.ContainsFunc(hd.Keys, func(key string) bool {
			d, err := store.Open(filepath.Dir(key)).Read(filepath.Base(key))
			return err == nil && d.Session == session
		}) {
			h.deps.holds.Move(hd.ID, session)
		}
	}
}
