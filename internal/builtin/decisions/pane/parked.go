package pane

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// A parked decision is one the user left with something typed on it and not sent:
// with b or x, by sending something else on it, or by coming to the tab from
// another session. Its panel is kept as it was, boxes and all, enter on its
// row brings it back, and the row says "draft" until then. Text and images are
// shared on disk. The cursor lasts as long as this program.

// parkedPanel is a panel the user left: the view, and what was typed in its boxes,
// as OverlayModel holds them for the open one.
type parkedPanel struct {
	view   panelView
	was    string
	drafts map[string]string
	boxes  map[string]field
}

// hasTyped is whether any box of the open panel has text or an image in it
// that the user put there. The answer box c opens on the user's stored words is no draft
// until they change, and nor is a condition that is the stored one.
func (m OverlayModel) hasTyped() bool {
	stored := ""
	d, _, ok := m.panelDecision()
	if ok && d.State == "ready" && d.Answer != nil && d.Answer.Option == nil {
		stored = d.Answer.Text
	}
	for name := range m.drafts {
		n, isCondition := strings.CutPrefix(name, conditionPrefix)
		if !isCondition {
			continue
		}
		option, _ := strconv.Atoi(n)
		if typed, _ := m.typedCondition(option); typed != storedCondition(d, option) {
			return true
		}
	}
	for box, f := range m.boxes {
		if strings.HasPrefix(box, conditionPrefix) {
			continue
		}
		if len(f.images) == 0 && (isBlank(f.draft()) || box == "answer" && f.text() == stored) {
			continue
		}
		return true
	}
	return false
}

// park goes back to the list, keeping the open decision when something is
// typed on it.
func (m OverlayModel) park() OverlayModel {
	if m.panel == nil {
		return m
	}
	if m.hasTyped() {
		parked := maps.Clone(m.parked)
		if parked == nil {
			parked = map[string]parkedPanel{}
		}
		v := *m.panel
		if m.readOnly() {
			// Nothing is picked on it now, and u may bring it back.
			fresh := openPanel(m.given.Decision)
			v.Picked, v.Own = fresh.Picked, fresh.Own
		}
		parked[pendingKey(m.panel.Folder, m.panel.ID)] = parkedPanel{view: v, was: m.panelWas, drafts: m.drafts, boxes: m.boxes}
		m.parked = parked
	}
	return m.closePanel()
}

// openDecision opens d in the panel, as the user left it when it is parked.
func (m OverlayModel) openDecision(d Decision) OverlayModel {
	m = m.park()
	key := pendingKey(d.Folder, d.ID)
	if p, ok := m.parked[key]; ok {
		m.parked = maps.Clone(m.parked)
		delete(m.parked, key)
		v := p.view
		m.panel, m.panelWas, m.drafts, m.boxes = &v, d.State, p.drafts, p.boxes
		return m.loadPanelDrafts().itemsInView()
	}
	v := openPanel(d)
	m.panel, m.panelWas = &v, d.State
	return m.loadPanelDrafts().itemsInView()
}

// parkedGone drops what was typed on decisions that no longer wait for the user:
// gone from the list, or answered somewhere else since, as panelGone has it
// for the open one. One that is out of the list only for now is kept.
func (m OverlayModel) parkedGone() OverlayModel {
	if len(m.parked) == 0 || m.snap.Overlay == nil {
		return m
	}
	kept, listed := map[string]parkedPanel{}, map[string]bool{}
	for _, g := range m.snap.Overlay.Groups {
		for _, d := range g.Decisions {
			key := pendingKey(d.Folder, d.ID)
			listed[key] = true
			if p, ok := m.parked[key]; ok && (d.State != "ready" || p.was == "ready") {
				kept[key] = p
			}
		}
	}
	for key, p := range m.parked {
		if !listed[key] && m.mayComeBack(key) {
			kept[key] = p
		}
	}
	m.parked = kept
	return m
}

// mayComeBack is whether the decision under key, which isn't in the list, may
// only be out of it for now: in a hold, which u ends, or in a file that can't
// be read just now.
func (m OverlayModel) mayComeBack(key string) bool {
	if m.snap.Unreadable > 0 {
		return true
	}
	return m.snap.Overlay != nil && slices.ContainsFunc(m.snap.Overlay.Holds, func(h Hold) bool { return slices.Contains(h.Keys, key) })
}

// draftMark is mark, what d's row says at its right, starting with "draft"
// when d is parked.
func (m OverlayModel) draftMark(d Decision, mark string) string {
	if _, ok := m.parked[pendingKey(d.Folder, d.ID)]; !ok && !d.Drafted {
		return mark
	}
	if mark == "" {
		return "draft"
	}
	return "draft · " + mark
}
