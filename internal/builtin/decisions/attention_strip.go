package decisions

import (
	"path/filepath"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func (h *panes) showBlocked(window, tab string) {
	if tab == "" || window == "" {
		return
	}
	w := h.build()
	record, ok := w.tabs[tab]
	if !ok || w.failed || record.Session == "" {
		return
	}
	d, ok := waitingDecision(w, record.Session)
	if ok {
		h.selectStrip(window, tab, d.Folder, d.ID)
	}
}

func waitingDecision(w world, session string) (pane.Decision, bool) {
	var first store.Located
	found := false
	for _, l := range w.every {
		if l.Decision.Session != session {
			continue
		}
		if !waitsForUser(l.Decision) || l.Decision.Checking || w.held[holdKey(w.root, l)] {
			continue
		}
		if l.Decision.Waiting == "blocked" {
			return paneOf(w, l), true
		}
		if !found {
			first, found = l, true
		}
	}
	if !found {
		return pane.Decision{}, false
	}
	return paneOf(w, first), true
}

// OpenStrip is ctrl+shift+d: the window's strip for tab shows, waiting or
// not, and takes the keys.
func (h *panes) OpenStrip(window, tab string) {
	if tab == "" || window == "" {
		return
	}
	h.mu.Lock()
	h.stripViews[tab] = stripView{window: window, view: "open"}
	h.mu.Unlock()
	h.Request()
}

func (h *panes) selectStrip(window, tab, folder, id string) {
	h.mu.Lock()
	h.stripViews[tab] = stripView{window: window, view: "decision:" + filepath.Clean(folder) + "/" + id}
	h.mu.Unlock()
	h.Request()
}
