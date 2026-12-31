package decisions

import (
	"path/filepath"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
)

// claimStrip only takes answers named by this strip. In particular,
// answering the last question must not send an older answer or overrule
// left ready by another view. Leave the whole batch alone on a conflict.
func (h *panes) claimStrip(a pane.Action) (ready []toSend, claimed []string) {
	want := map[pane.Ref]bool{}
	for _, ref := range a.Decisions {
		want[ref] = true
	}
	h.locked(func() {
		for _, l := range h.sessionReady(a.Session) {
			dir := filepath.Join(h.deps.root, l.Repo)
			d := l.Decision
			if !want[pane.Ref{Folder: dir, ID: d.ID}] || pane.SettledOverrule(d.Overruled, d.ReopenedBy != nil) || d.Answer == nil || !h.claim(dir, d.ID) {
				continue
			}
			claimed = append(claimed, dir+"/"+d.ID)
			ready = append(ready, toSend{dir, d})
		}
	})
	if len(ready) != len(want) {
		h.release(claimed)
		return nil, nil
	}
	return ready, claimed
}

// The newest hold globally can be another session's. Only cancel the
// exact hold the strip was showing when the user pressed u.
func (h *panes) undoStrip(window string, a pane.Action) {
	if h.deps.holds == nil || a.Session == "" {
		return
	}
	for _, hd := range h.deps.holds.Running() {
		if hd.ID == a.ID && (hd.Session == a.Session || hd.Was == a.Session) {
			if held, ok := h.deps.holds.Undo(hd.ID); ok {
				h.putBack(window, held)
				return
			}
		}
	}
	h.Notice(window, "The undo window has closed.")
}
