package app

import (
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A panel that was up, with its tab, stays up when the connection drops again
// before the new server has named its tab, and keys never fall through to the
// session behind it.
func TestPanelSurvivesASecondDrop(t *testing.T) {
	list := func(h *harness, extra ...protocol.TabInfo) {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(listTabs), extra...), Projects: listProjects, Project: "pa"})
	}
	plugins := func(h *harness) {
		h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: panelsInfo()})
	}
	perWindow := func(h *harness) {
		h.press("ctrl+shift+y")
		h.server(protocol.Message{Type: protocol.TypePanel, Name: "decisions", Open: true, Focus: true, Tab: "dt"})
		bring(h, decPanelTab)
	}
	shared := func(h *harness) { h.press("ctrl+shift+u"); bring(h, tallyPanelTab) }
	for name, c := range map[string]struct {
		open    func(h *harness)
		between func(h *harness) // what the first new server got to say
	}{
		"per window, nothing said":          {perWindow, func(h *harness) {}},
		"per window, the list said":         {perWindow, func(h *harness) { list(h) }},
		"per window, list and plugins said": {perWindow, func(h *harness) { list(h); plugins(h) }},
		"per window, its new tab named": {perWindow, func(h *harness) {
			list(h)
			plugins(h)
			h.server(protocol.Message{Type: protocol.TypePanel, Name: "decisions", Open: true, Focus: true, Tab: "dt2"})
		}},
		"shared, nothing said":               {shared, func(h *harness) {}},
		"shared, the list with its tab said": {shared, func(h *harness) { list(h, tallyPanelTab) }},
	} {
		for _, typing := range []bool{true, false} {
			name := name
			if typing {
				name += ", typing"
			}
			t.Run(name, func(t *testing.T) {
				h := panelWindow(t)
				c.open(h)
				f := h.m.openPanelFloat()
				if f == nil || f.Tab() == "" {
					t.Fatalf("the panel isn't up: %+v", f)
				}
				drop := func() {
					h.update(serverGoneMsg{gen: h.m.gen})
					srv := newFake()
					h.update(reconnectedMsg{srv: srv})
					h.srv = srv
				}
				drop()
				if h.m.openPanelFloat() != f {
					t.Fatal("gone after the first drop")
				}
				c.between(h)
				if typing {
					h.press("l") // held for the panel
				}
				drop()
				if h.m.openPanelFloat() != f {
					t.Errorf("gone after the second drop, notice %q", h.m.notice)
				}
				list(h)
				h.srv.take()
				h.press("x")
				if to := keysTo(h.srv.take()); len(to) != 0 {
					t.Errorf("the next key went to %q, the session behind the panel", to)
				}
			})
		}
	}
}

// One the palette covers as the connection drops again isn't asked for, so it
// goes rather than staying up with nothing in it.
func TestPanelUnderThePaletteAtASecondDrop(t *testing.T) {
	h := panelWindow(t)
	h.press("ctrl+shift+y")
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "decisions", Open: true, Focus: true, Tab: "dt"})
	bring(h, decPanelTab)
	for _, over := range []bool{false, true} {
		if over {
			h.m.openPalette(true)
		}
		h.update(serverGoneMsg{gen: h.m.gen})
		srv := newFake()
		h.update(reconnectedMsg{srv: srv})
		h.srv = srv
	}
	h.m.CloseFloat()
	if f := h.m.openPanelFloat(); f != nil {
		t.Errorf("the panel is up with tab %q and was asked for: %+v", f.Tab(), panelSent(h.srv.take(), "decisions"))
	}
}
