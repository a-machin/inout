package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// decisionsTab is what the decisions plugin adds with its tab in the global
// float, and decisionsPopover what it added before that.
func decisionsTab() *protocol.PluginsInfo {
	return &protocol.PluginsInfo{
		Spaces: []protocol.PluginSpace{{ID: "decisions.overlay", Title: "Decisions", Icon: "◆", Kind: "tab", Scope: "global", Plugin: "decisions"}},
		Commands: []protocol.PluginCommand{{ID: "decisions.overlay", Title: "Decisions: answer", Space: "decisions.overlay",
			Plugin: "decisions", PluginName: "Decisions"}},
		Keys: []protocol.PluginKey{{Key: "ctrl+shift+d", Command: "decisions.overlay", Group: "Global"},
			{Key: "prefix D", Command: "decisions.overlay", Group: "Global"}},
	}
}

func decisionsPopover() *protocol.PluginsInfo {
	info := decisionsTab()
	info.Spaces[0] = protocol.PluginSpace{ID: "decisions.overlay", Title: "Decisions", Kind: "popover", Width: 92, Height: 30, Plugin: "decisions"}
	return info
}

var decisionsTopbar = []protocol.Decoration{{Plugin: "decisions", Slot: "topbar", Text: "◆3 ◇2", Command: "decisions.overlay"}}

const decisionsTabName = "decisions.overlay"

// pluginTabOf is the plugin's tab of space, in project's float or "" for the
// global one.
func pluginTabOf(id, space, project string) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: "Decisions", Kind: "command", Space: space, ProjectID: project, Running: true}
}

// decisionsTabWindow is a window on session a1 with the plugin's tab, and what
// its top bar says.
func decisionsTabWindow(t *testing.T, info *protocol.PluginsInfo) *harness {
	t.Helper()
	h := listWindow(t, "a1")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
	h.m.topbar = decisionsTopbar
	h.srv.take()
	return h
}

// openDecisionsTab opens the global float on Decisions, which comes as d.
func openDecisionsTab(t *testing.T, h *harness) {
	t.Helper()
	h.press("ctrl+shift+d")
	wantScope(t, h, "the key", GlobalFloat, decisionsTabName)
	ask := h.srv.last(t, protocol.TypeSpaceTab)
	bring(h, pluginTabOf("d", "decisions/decisions.overlay", ""))
	h.server(protocol.Message{Type: protocol.TypeSpaceTab, ID: ask.ID, Tab: "d"})
	if got := h.m.openScope().Tab(); got != "d" {
		t.Fatalf("the float shows %q, want d", got)
	}
	h.srv.take()
}

// Each of its keys, its row in column 1 and a click on that open the global
// float on Decisions, and the key closes it.
func TestDecisionsTabOpens(t *testing.T) {
	h := decisionsTabWindow(t, decisionsTab())
	for name, open := range map[string]func(){
		"ctrl+shift+d":  func() { h.press("ctrl+shift+d") },
		"prefix D":      func() { h.press("ctrl+b", "D") },
		"its row":       func() { h.m.shell.everything.open(h.m, evRow{kind: evDecisions}) },
		"the session's": func() { h.m.openDecisions() },
	} {
		open()
		wantScope(t, h, name, GlobalFloat, decisionsTabName)
		ask := h.srv.last(t, protocol.TypeSpaceTab)
		if ask.Space != decisionsTabName || ask.Project != "" || ask.ID == "" {
			t.Fatalf("%s asked for %+v", name, ask)
		}
		h.press("ctrl+shift+d")
		wantNone(t, h, name+", then its key")
	}
	h.srv.none(t, protocol.TypeNew)

	openDecisionsTab(t, h)
	wantKeyTo(t, h, "in the tab", "d")
	h.press("esc")
	wantScope(t, h, "esc is the program's", GlobalFloat, decisionsTabName)
	h.server(protocol.Message{Type: protocol.TypeEscUnused, Tab: "d"})
	wantNone(t, h, "esc it had no use for")
	// There now, so nothing is asked for.
	h.srv.take()
	h.press("ctrl+shift+d")
	wantScope(t, h, "again", GlobalFloat, decisionsTabName)
	h.srv.none(t, protocol.TypeSpaceTab)
	if got := h.m.openScope().Tab(); got != "d" {
		t.Errorf("it shows %q, want d", got)
	}
}

// Its row in the float says how many wait, in purple, with its key, and the
// title names it. It isn't among the shells.
func TestDecisionsTabRow(t *testing.T) {
	h := decisionsTabWindow(t, decisionsTab())
	openDecisionsTab(t, h)
	h.m.topbar = decisionsTopbar // as the list that brought it had none
	var row floatRow
	for _, r := range h.m.openScope().rows(h.m) {
		if r.Key == decisionsTabName {
			row = r
		}
		if r.Key == "d" {
			t.Errorf("it's a shell too: %+v", r)
		}
	}
	if row.Title != "Decisions" || row.Count != 3 || !row.Waiting || row.Mark != "◆" || row.Hint != h.m.rowKey(keys.Action(decisionsTabName)) || row.Hint == "" {
		t.Errorf("its row: %+v", row)
	}
	if got := scopeTitle(h); !strings.Contains(got, "Global › Decisions ") {
		t.Errorf("the title: %s", got)
	}
	h.m.topbar = nil
	if strings.Contains(h.plain(), "Decisions 3") {
		t.Error("the count stays with nothing in the top bar")
	}
}

// With the plugin as it was, its key opens the popover of the session, and
// the float has no tab of it. With no plugin there's none either.
func TestDecisionsPopoverStays(t *testing.T) {
	h := decisionsTabWindow(t, decisionsPopover())
	h.press("ctrl+shift+d")
	if f := h.m.openSpaceFloat(); f == nil || f.space != decisionsTabName || f.owner != "a1" {
		t.Fatalf("the key opened %v", h.m.OpenFloatNow())
	}
	h.srv.last(t, protocol.TypeNew)
	for _, info := range []*protocol.PluginsInfo{decisionsPopover(), {}} {
		h := decisionsTabWindow(t, info)
		h.press("ctrl+|")
		for _, tab := range h.m.openScope().tabs(h.m) {
			if tab.Name == decisionsTabName {
				t.Error("the float has a Decisions tab")
			}
		}
	}
}

// It closes, saying why, as its plugin goes while A is on it; another tab
// of the float stays.
func TestDecisionsTabPluginGone(t *testing.T) {
	h := decisionsTabWindow(t, decisionsTab())
	openDecisionsTab(t, h)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: decisionsTab()})
	wantScope(t, h, "its plugin said the same again", GlobalFloat, decisionsTabName)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{}})
	wantNone(t, h, "its plugin has gone")
	if !strings.Contains(h.m.notice, "Decisions closed") {
		t.Errorf("the notice: %q", h.m.notice)
	}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: decisionsTab()})
	h.press("ctrl+|")
	f := h.m.openScope()
	f.show(h.m, "harness")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{}})
	wantScope(t, h, "on the harness", GlobalFloat, "harness")
}

// What a program asks for (d12 in the forum) opens the tab and never closes
// it, and d in the record opens it over the record, which comes back.
func TestDecisionsTabFromElsewhere(t *testing.T) {
	h := decisionsTabWindow(t, decisionsTab())
	ask := protocol.Message{Type: protocol.TypeOpenSpace, Tab: "a1", Space: decisionsTabName}
	h.server(ask)
	wantScope(t, h, "a program's ask", GlobalFloat, decisionsTabName)
	h.server(ask)
	wantScope(t, h, "asked again", GlobalFloat, decisionsTabName)
	h.m.CloseFloat()

	h.m.OpenFloat(&recordFloat{tab: "a1"})
	h.press("d")
	wantScope(t, h, "d in the record", GlobalFloat, decisionsTabName)
	h.press("ctrl+shift+d")
	if f := h.m.OpenFloatNow(); f == nil || f.Name() != "record" {
		t.Errorf("then its key: %v is open, want the record", f)
	}
}

// A plugin's tab of a project's float is the project's own.
func TestProjectScopeTab(t *testing.T) {
	info := decisionsTab()
	info.Spaces[0].Scope = "project"
	h := decisionsTabWindow(t, info)
	bring(h, pluginTabOf("other", "decisions/decisions.overlay", "pb"))
	h.srv.take()
	h.press("ctrl+shift+d")
	wantScope(t, h, "the key", ProjectFloat, decisionsTabName)
	if ask := h.srv.last(t, protocol.TypeSpaceTab); ask.Project != "pa" {
		t.Errorf("asked for %+v, want Alpha's", ask)
	}
}

// Help says both of its keys open the one thing.
func TestHelpDecisionsTab(t *testing.T) {
	h := decisionsTabWindow(t, decisionsTab())
	_, by := helpGroups(helpKeyLines(h.m.keymap, h.m.plugins.Commands, true))
	var got []string
	for _, r := range by["FLOATS (WHAT OPENS OVER THE REST)"] {
		got = append(got, r.Keys+": "+r.What)
	}
	if len(got) == 0 || got[0] != "ctrl+shift+d / ctrl+b D: decisions" || strings.Contains(strings.Join(got, "\n"), "big picture") {
		t.Errorf("help's floats: %q", got)
	}
}

// A goes to a decision's session from the tab: the server moves the window,
// then closes the float over it. A goto that came from anywhere else leaves
// the float up, as A may be typing in it.
func TestDecisionsTabGoesToASession(t *testing.T) {
	h := decisionsTabWindow(t, decisionsTab())
	openDecisionsTab(t, h)
	h.press("o")
	land(h, "a2")
	wantScope(t, h, "the window moved", GlobalFloat, decisionsTabName)
	h.server(protocol.Message{Type: protocol.TypeSpaceHide, Tab: "other"})
	wantScope(t, h, "another tab's", GlobalFloat, decisionsTabName)
	h.server(protocol.Message{Type: protocol.TypeSpaceHide, Tab: "d", Focused: "a2"})
	wantNone(t, h, "its own goto")
	if h.m.focused != "a2" {
		t.Fatalf("the window is on %s, want a2", h.m.focused)
	}
	wantKeyTo(t, h, "once it's closed", "a2")
}

// Short of room the bar keeps esc, when that's how A leaves the program, over
// the float's own key.
func TestDecisionsTabKeepsEscInTheBar(t *testing.T) {
	h := decisionsTabWindow(t, decisionsTab())
	openDecisionsTab(t, h)
	tab := pluginTabOf("d", "decisions/decisions.overlay", "")
	tab.Hints = []protocol.TabHint{{Key: "⏎", Label: "open"}, {Key: "s", Label: "send"}, {Key: "esc", Label: "close"}}
	bring(h, tab)
	hs := h.m.barHints()
	if last := hs[len(hs)-1]; last.Key != "esc" || last.Label != "close" {
		t.Fatalf("the last hint is %+v, want esc close: %+v", last, hs)
	}
	if fit := fitHints(hs, 22); len(fit) != 2 || fit[0].Label != "open" || fit[1].Key != "esc" {
		t.Fatalf("in 22 columns the bar has %+v", fit)
	}
	tab.Hints = []protocol.TabHint{{Key: "esc", Label: "stop typing"}}
	bring(h, tab)
	hs = h.m.barHints()
	if last := hs[len(hs)-1]; last.Key != "^|" {
		t.Fatalf("while typing the last hint is %+v, want the float's key", last)
	}
}

// The server's word to close the float can come before the window has moved:
// the float goes as it moves, so nothing typed lands in the session it's
// leaving.
func TestDecisionsTabClosesAsTheWindowMoves(t *testing.T) {
	h := decisionsTabWindow(t, decisionsTab())
	openDecisionsTab(t, h)
	h.press("o")
	h.server(protocol.Message{Type: protocol.TypeSpaceHide, Tab: "d", Focused: "a2"})
	wantKeyTo(t, h, "before it has moved", "d")
	land(h, "a2")
	wantNone(t, h, "once it has")
	wantKeyTo(t, h, "once it has", "a2")

	// One that never came says nothing about a later move.
	openDecisionsTabAgain(t, h)
	h.server(protocol.Message{Type: protocol.TypeSpaceHide, Tab: "d", Focused: "a1"})
	h.press("ctrl+shift+d", "ctrl+shift+d", "j")
	land(h, "a1")
	wantScope(t, h, "an agent's goto", GlobalFloat, decisionsTabName)
}

func openDecisionsTabAgain(t *testing.T, h *harness) {
	t.Helper()
	h.press("ctrl+shift+d")
	wantScope(t, h, "the key", GlobalFloat, decisionsTabName)
}

// A program that says where it is has the float's title and the bottom bar to
// itself: its crumb, what it puts at the far end, and only its own keys.
func TestAProgramsCrumbTitlesItsFloat(t *testing.T) {
	h := decisionsTabWindow(t, decisionsTab())
	openDecisionsTab(t, h)
	tab := pluginTabOf("d", "decisions/decisions.overlay", "")
	tab.Crumb, tab.Aside = "Global › Decisions › 5K1 Text box › d17", "esc back to the list"
	tab.Hints = []protocol.TabHint{{Key: "t", Label: "talk", Press: "t"}, {Key: "esc", Label: "back to the list", Press: "esc"}}
	bring(h, tab)
	title := scopeTitle(h)
	if !strings.Contains(title, tab.Crumb) || !strings.Contains(title, tab.Aside+" ") || strings.Index(title, tab.Aside) < strings.Index(title, tab.Crumb) {
		t.Errorf("title %q", title)
	}
	if got := strings.TrimSpace(shellBarText(h)); !strings.HasPrefix(got, "t talk · esc back to the list") || strings.Contains(got, "new shell") {
		t.Errorf("bottom bar %q", got)
	}
}

// The reload key in the float asks about the plugin's tab that shows, and not
// the session under it.
func TestReloadAPluginsTab(t *testing.T) {
	h := decisionsTabWindow(t, decisionsTab())
	openDecisionsTab(t, h)
	h.press("ctrl+b", "L")
	if h.m.confirm == nil {
		t.Fatalf("it doesn't ask: notice %q", h.m.notice)
	}
	h.arm()
	h.press("y")
	if m := h.srv.last(t, protocol.TypeReload); m.Tab != "d" {
		t.Errorf("it reloads %q, want d", m.Tab)
	}
}

// pluginTabWindow is a window with the global or project float open on the
// decisions plugin's tab d, and what the plugin and another can open from there.
func pluginTabWindow(t *testing.T, scope string) *harness {
	t.Helper()
	h := waitWindow(t)
	info, tab := panelsInfo(), decisionsTab()
	tab.Spaces[0].ID, tab.Spaces[0].Scope = "decisions.tab", scope
	tab.Commands[0].ID, tab.Commands[0].Space = "decisions.tab", "decisions.tab"
	info.Spaces[slices.IndexFunc(info.Spaces, func(sp protocol.PluginSpace) bool { return sp.ID == "decisions.overlay" })].Plugin = "decisions"
	info.Spaces = append(info.Spaces, tab.Spaces...)
	info.Commands = append(info.Commands, tab.Commands...)
	info.Panels = append(info.Panels, protocol.PluginPanel{ID: "pane", Title: "Pane", Plugin: "decisions"})
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
	project := ""
	if scope == "project" {
		project = "pa"
	}
	bring(h, overlayOf("ov", "a1"), tallyPanelTab, pluginTabOf("d", "decisions/decisions.tab", project))
	h.m.runPlugin("decisions.tab")
	if f := h.m.openScope(); f == nil || f.Tab() != "d" {
		t.Fatalf("the %s float isn't on the plugin's tab: %+v", scope, f)
	}
	h.srv.take()
	return h
}

// A key in a plugin's tab of a float asks for what the plugin opens, so it
// doesn't wait for A to stop typing, and has the next key.
func TestAPluginsTabOpensItsOwnAtOnce(t *testing.T) {
	for _, scope := range []string{"global", "project"} {
		for name, c := range map[string]struct {
			open       protocol.Message
			float, tab string
		}{
			"panel": {protocol.Message{Type: protocol.TypePanel, Name: "pane", Open: true, Focus: true, Tab: "dp"}, "space:decisions/pane", "dp"},
			"space": {pluginOpens["space"].open, pluginOpens["space"].float, "ov"},
			// What a program in the tab asks for with space-open.
			"space-open": {protocol.Message{Type: protocol.TypeOpenSpace, Tab: "d", Space: "decisions.overlay"}, pluginOpens["space"].float, ""},
		} {
			h := pluginTabWindow(t, scope)
			h.clock()
			typeText(h, "p")
			h.srv.take()
			h.server(c.open)
			wantFloat(t, h, "after p in the "+scope+" float, "+name, c.float)
			if c.tab == "" {
				continue // the server has yet to start it, and says which tab it is
			}
			typeText(h, "j")
			if to := typedFor(h.srv.take()); len(to) != 1 || to[c.tab] != "j" || h.m.notice != "" {
				t.Errorf("%s, %s: j went to %v, and it says %q: want it in what opened", scope, name, to, h.m.notice)
			}
		}
	}
}

// Another plugin's still waits there, and so does the plugin's own once the
// float is on another of its tabs.
func TestOnlyAPluginsOwnTabAsks(t *testing.T) {
	for _, scope := range []string{"global", "project"} {
		h := pluginTabWindow(t, scope)
		step := h.clock()
		typeText(h, "p")
		up := h.m.OpenFloatNow().Name()
		h.server(pluginOpens["panel"].open)
		wantFloat(t, h, "another plugin's, "+scope, up)
		step(typingFor)
		h.update(typingOverMsg{})
		wantFloat(t, h, "another plugin's once A has stopped, "+scope, pluginOpens["panel"].float)
	}
	h := pluginTabWindow(t, "global")
	h.clock()
	h.m.runPlugin("decisions.tab")
	floatsTypedIn["the harness"].open(h)
	up := h.m.OpenFloatNow().Name()
	typeText(h, "p")
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "pane", Open: true, Focus: true, Tab: "dp"})
	wantFloat(t, h, "typing to the harness", up)
}

// What the plugin opens long after A's last key in its tab wasn't asked for by
// that key: a key just as it opens isn't meant for it.
func TestAPluginsTabDidntAskLongAfter(t *testing.T) {
	for _, scope := range []string{"global", "project"} {
		for name, come := range map[string]protocol.Message{
			"input": {Type: protocol.TypeInput, ID: "i1", Title: "Name", Plugin: "decisions"},
			"panel": {Type: protocol.TypePanel, Name: "pane", Open: true, Focus: true, Tab: "dp"},
		} {
			h := pluginTabWindow(t, scope)
			step := h.clock()
			typeText(h, "an")
			if name == "input" { // it waits, over a tab of a float
				come.Tab = h.m.focused
				h.server(come)
				step(typingFor)
				h.update(typingOverMsg{})
			} else {
				step(typingFor)
				h.server(come)
			}
			if up := h.m.mode == modePluginInput || h.m.OpenFloatNow().Name() == "space:decisions/pane"; !up {
				t.Fatalf("%s, %s: it isn't up", scope, name)
			}
			h.srv.take()
			step(50 * time.Millisecond)
			typeText(h, "s")
			if to := typedFor(h.srv.take()); len(to) != 0 || h.m.mode == modePluginInput && h.m.plugInput.input.Value() != "" {
				t.Errorf("%s, %s: it took the key: %v", scope, name, to)
			}
		}
	}
}
