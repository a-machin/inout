package app

import (
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// panelsInfo is the tally plugin's panel on ctrl+shift+u, the decisions
// plugin's on ctrl+shift+y, and a panel with no key, besides the decisions
// popover and log of overlayInfo.
func panelsInfo() *protocol.PluginsInfo {
	info := &protocol.PluginsInfo{
		Commands: slices.Clone(overlayInfo.Commands),
		Keys:     slices.Clone(overlayInfo.Keys),
		Spaces:   slices.Clone(overlayInfo.Spaces),
	}
	info.Commands = append(info.Commands,
		protocol.PluginCommand{ID: "tally.panel", Title: "Tally: show panel", Panel: "tally", Plugin: "tally", PluginName: "Tally"},
		protocol.PluginCommand{ID: "decisions.panel", Title: "Decisions: panel", Panel: "decisions", Plugin: "decisions", PluginName: "Decisions"},
		protocol.PluginCommand{ID: "quiet.panel", Title: "Quiet: panel", Panel: "quiet", Plugin: "quiet", PluginName: "Quiet"})
	info.Keys = append(info.Keys,
		protocol.PluginKey{Key: "ctrl+shift+u", Command: "tally.panel"},
		protocol.PluginKey{Key: "ctrl+shift+y", Command: "decisions.panel"})
	info.Panels = []protocol.PluginPanel{
		{ID: "tally", Title: "Tally", Width: "40%", Plugin: "tally", PluginName: "Tally"},
		{ID: "decisions", Title: "Decisions", Width: "40%", Plugin: "decisions", PluginName: "Decisions"},
		{ID: "quiet", Plugin: "quiet", PluginName: "Quiet"},
	}
	return info
}

var (
	tallyPanelTab = protocol.TabInfo{ID: "pt", Name: "tally", Kind: "shell", PanelOf: "tally/tally", Running: true}
	decPanelTab   = protocol.TabInfo{ID: "dt", Name: "decisions", Kind: "shell", PanelOf: "decisions/decisions@client-1", Running: true}
)

// tallyInfo is a plugin's one panel, and tallyTab its tab.
var tallyInfo = &protocol.PluginsInfo{Panels: []protocol.PluginPanel{
	{ID: "tally", Title: "Tally", Width: "40%", Plugin: "tally", PluginName: "Tally"},
}}

var tallyTab = protocol.TabInfo{ID: "p", Name: "tally", Kind: "shell", PanelOf: "tally/tally", Order: 9}

// panelWindow is a window on a1 with the panels' plugins in.
func panelWindow(t *testing.T) *harness {
	t.Helper()
	h := listWindow(t, "a1")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: panelsInfo()})
	h.srv.take()
	return h
}

// openTally presses tally's key and brings its tab.
func openTally(t *testing.T, h *harness) *spaceFloat {
	t.Helper()
	h.press("ctrl+shift+u")
	bring(h, tallyPanelTab)
	f, _ := h.m.OpenFloatNow().(*spaceFloat)
	if f == nil || f.Tab() != "pt" {
		t.Fatalf("open float %+v, want the tally panel on pt", h.m.OpenFloatNow())
	}
	h.srv.take()
	return f
}

// panelSent is the panel messages among sent for panel name.
func panelSent(sent []protocol.Message, name string) []protocol.Message {
	var out []protocol.Message
	for _, m := range sent {
		if m.Type == protocol.TypePanel && m.Name == name {
			out = append(out, m)
		}
	}
	return out
}

func TestPanelOpensMedium(t *testing.T) {
	h := panelWindow(t)
	h.press("ctrl+shift+u")
	sent := h.srv.take()
	if p := panelSent(sent, "tally"); len(p) != 1 || !p[0].Open || !p[0].Focus {
		t.Fatalf("opening sent %+v, want one open with focus", p)
	}
	// Up at once, with a starting line, before its tab exists.
	f, _ := h.m.OpenFloatNow().(*spaceFloat)
	if f == nil || f.Name() != "space:tally/tally" || !f.Dims() {
		t.Fatalf("open float %+v, want space:tally/tally", h.m.OpenFloatNow())
	}
	if !strings.Contains(h.plain(), spaceStarting) {
		t.Fatalf("no starting line while the tab is made:\n%s", h.plain())
	}
	bring(h, tallyPanelTab)
	if f.Tab() != "pt" {
		t.Fatalf("tab %q, want pt", f.Tab())
	}
	window, term := h.m.floatAreas()
	if got := f.Rect(h.m, window, term); got != FloatMedium(term) {
		t.Fatalf("rect %+v, want %+v", got, FloatMedium(term))
	}
	if f.title != "Tally" {
		t.Fatalf("title %q", f.title)
	}
	if plain := h.plain(); !strings.Contains(plain, " Tally ") || !strings.Contains(plain, "^⇧u close") {
		t.Fatalf("frame lacks the title or its key:\n%s", plain)
	}
	show := h.srv.last(t, protocol.TypeShow)
	in := f.Inner(h.m)
	if n := len(show.Shown); n != 2 || show.Shown[0].Tab != "a1" || show.Shown[1] != (protocol.ShownTab{Tab: "pt", Cols: in.W, Rows: in.H}) {
		t.Fatalf("show %+v, want a1 then the panel at its inner size %+v", show.Shown, in)
	}
	if strings.Contains(h.plain(), spaceStarting) {
		t.Fatal("the starting line stayed once the tab came")
	}
}

// The server tells the plugin which tab the panel was opened over from the
// window's focused tab, so the opening goes before the show naming the
// panel's tab.
func TestPanelOpeningComesBeforeTheShowNamingItsTab(t *testing.T) {
	h := panelWindow(t)
	bring(h, tallyPanelTab)
	h.srv.take()
	h.press("ctrl+shift+u")
	panel, show := -1, -1
	for i, m := range h.srv.take() {
		switch {
		case m.Type == protocol.TypePanel && m.Open && panel < 0:
			panel = i
		case m.Type == protocol.TypeShow && show < 0 && slices.ContainsFunc(m.Shown, func(s protocol.ShownTab) bool { return s.Tab == "pt" }):
			show = i
		}
	}
	if panel < 0 || show < 0 || panel > show {
		t.Fatalf("panel message at %d, show naming pt at %d; want the panel first", panel, show)
	}
}

func TestDecisionsPanelOpensLarge(t *testing.T) {
	h := panelWindow(t)
	h.press("ctrl+shift+y")
	bring(h, decPanelTab)
	f, _ := h.m.OpenFloatNow().(*spaceFloat)
	if f == nil || f.Name() != "space:decisions/decisions" {
		t.Fatalf("open float %+v", h.m.OpenFloatNow())
	}
	window, term := h.m.floatAreas()
	if got := f.Rect(h.m, window, term); got != FloatLarge(term) {
		t.Fatalf("rect %+v, want %+v", got, FloatLarge(term))
	}
	if got := panelFloatRect(term, "tally", "tally"); got != FloatMedium(term) {
		t.Fatalf("tally's rect %+v, want medium", got)
	}
}

func TestPanelOwnKeyCloses(t *testing.T) {
	h := panelWindow(t)
	openTally(t, h)
	h.press("ctrl+shift+u")
	sent := h.srv.take()
	wantNoFloat(t, h, sent, "pt", "a1")
	if p := panelSent(sent, "tally"); len(p) != 1 || p[0].Open {
		t.Fatalf("closing sent %+v, want one closed", p)
	}
	if keys := keysTo(sent); len(keys) != 0 {
		t.Fatalf("the key went to %v", keys)
	}
}

// Every way of closing tells the server once.
func TestPanelClosedOnceWhateverClosesIt(t *testing.T) {
	closers := map[string]func(h *harness){
		"another space": func(h *harness) { h.press("ctrl+shift+d") },
		"close float":   func(h *harness) { h.m.CloseFloat() },
		"server":        func(h *harness) { h.server(protocol.Message{Type: protocol.TypePanel, Name: "tally"}) },
		"another panel": func(h *harness) { h.press("ctrl+shift+y") },
		"click outside": func(h *harness) { h.update(click(0, 0)); h.update(release(0, 0)) },
		"too small":     func(h *harness) { h.update(tea.WindowSizeMsg{Width: 40, Height: 6}) },
		"its tab goes":  func(h *harness) { bring(h) },
	}
	for name, closeIt := range closers {
		h := panelWindow(t)
		openTally(t, h)
		closeIt(h)
		got := panelSent(h.srv.take(), "tally")
		if len(got) != 1 || got[0].Open {
			t.Errorf("%s: sent %+v, want one closed", name, got)
		}
	}
}

// panel/focus {focused:false} is the server sending Open without Focus.
func TestPanelFocusFalseCloses(t *testing.T) {
	h := panelWindow(t)
	openTally(t, h)
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "tally", Open: true, Tab: "pt"})
	wantNoFloat(t, h, h.srv.take(), "pt", "a1")

	// {focused:true} opens it: the server's message names the tab.
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "tally", Open: true, Focus: true, Tab: "pt"})
	f, _ := h.m.OpenFloatNow().(*spaceFloat)
	if f == nil || f.Tab() != "pt" || f.Name() != "space:tally/tally" {
		t.Fatalf("open float %+v, want the tally panel", h.m.OpenFloatNow())
	}
}

// Without the focus a panel that's shut stays shut: a float would take A's
// keys mid-typing.
func TestPanelAskedToShowWithoutFocusOnlyNotices(t *testing.T) {
	h := panelWindow(t)
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "tally", Open: true, Tab: "pt"})
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s opened without the focus", f.Name())
	}
	if want := "Tally wants to show its panel. ^⇧u opens it."; h.m.notice != want {
		t.Fatalf("notice %q, want %q", h.m.notice, want)
	}
	h.srv.none(t, protocol.TypeShow)
	// The panel has no key: the notice stops at the first sentence, and
	// names the panel by its id.
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "quiet", Open: true})
	if want := "quiet wants to show its panel."; h.m.notice != want {
		t.Fatalf("notice %q, want %q", h.m.notice, want)
	}
}

func TestPanelShowAndHide(t *testing.T) {
	h := panelWindow(t)
	openOverlay(t, h)
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "decisions", Open: true, Focus: true, Tab: "dt"})
	f, _ := h.m.OpenFloatNow().(*spaceFloat)
	if f == nil || f.Name() != "space:decisions/decisions" || f.Tab() != "dt" {
		t.Fatalf("open float %+v, want the decisions panel on dt", h.m.OpenFloatNow())
	}
	if len(h.m.shell.under) != 0 {
		t.Fatalf("the popover is still under the panel")
	}
	if p := panelSent(h.srv.take(), "decisions"); len(p) != 1 || !p[0].Open || !p[0].Focus {
		t.Fatalf("the window answered %+v, want its open state once", p)
	}
	// Asked again while it's up, it stays and answers.
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "decisions", Open: true, Focus: true, Tab: "dt"})
	if h.m.OpenFloatNow() != Float(f) {
		t.Fatal("asking again opened a second float")
	}
	if p := panelSent(h.srv.take(), "decisions"); len(p) != 1 || !p[0].Open {
		t.Fatalf("the window answered %+v", p)
	}
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "decisions"})
	wantNoFloat(t, h, h.srv.take(), "dt", "a1")
}

// A space hidden by its plugin is not the panel.
func TestStrayHideLeavesFloat(t *testing.T) {
	h := panelWindow(t)
	f := openTally(t, h)
	h.server(protocol.Message{Type: protocol.TypeSpaceHide, Tab: "ov"})
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "decisions"}) // another panel closing
	if h.m.OpenFloatNow() != Float(f) || h.m.focused != "a1" {
		t.Fatalf("float %v, focus %q: want the panel and a1", h.m.OpenFloatNow(), h.m.focused)
	}
}

// Focus the panel is a docked panel's action, and nothing docks any more.
func TestPaletteHasNoFocusThePanel(t *testing.T) {
	h := panelWindow(t)
	h.press("ctrl+b", ":", "f", "o", "c", "u", "s")
	if strings.Contains(h.plain(), "Focus the panel") {
		t.Fatalf("the palette lists Focus the panel:\n%s", h.plain())
	}
}

func TestNoPanelNotice(t *testing.T) {
	h := panelWindow(t)
	h.m.runPlugin("tally.panel")
	if p := panelSent(h.srv.take(), "tally"); len(p) != 1 || !p[0].Open {
		t.Fatalf("sent %+v, want it opened", p)
	}
	if strings.Contains(h.plain(), "Plugin panels open as floats") || strings.Contains(h.m.notice, "floats with 1F") {
		t.Fatalf("the old notice is showing: %q", h.m.notice)
	}
}

// Keys and pastes typed before the panel's tab exists wait for it, and
// never reach the session under it.
func TestPanelHoldsKeysUntilItsTabComes(t *testing.T) {
	h := panelWindow(t)
	h.press("ctrl+shift+u")
	h.srv.take()
	h.press("l")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey {
			t.Fatalf("a key went to %q before the tab came", m.Tab)
		}
	}
	bring(h, tallyPanelTab)
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"pt"}) {
		t.Fatalf("held key went to %v, want pt", got)
	}
	h.press("j")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"pt"}) {
		t.Fatalf("keys went to %v, want pt", got)
	}
}

// The tab can come in the server's panel message, before the list has it.
func TestPanelTabFromTheServersMessage(t *testing.T) {
	h := panelWindow(t)
	h.press("ctrl+shift+u")
	h.press("l")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "tally", Open: true, Focus: true, Tab: "pt"})
	sent := h.srv.take()
	if got := keysTo(sent); !slices.Equal(got, []string{"pt"}) {
		t.Fatalf("held key went to %v, want pt", got)
	}
	if f, _ := h.m.OpenFloatNow().(*spaceFloat); f == nil || f.Tab() != "pt" {
		t.Fatalf("open float %+v", h.m.OpenFloatNow())
	}
}

func TestPanelEscGoesToItsProgramThenCloses(t *testing.T) {
	h := panelWindow(t)
	f := openTally(t, h)
	cmd := h.press("esc")
	sent := h.srv.take()
	if got := keysTo(sent); !slices.Equal(got, []string{"pt"}) {
		t.Fatalf("esc went to %v, want pt", got)
	}
	if h.m.OpenFloatNow() != Float(f) {
		t.Fatal("the window closed it before the program had its chance")
	}
	escTick(t, h, cmd)
	sent = h.srv.take()
	wantNoFloat(t, h, sent, "pt", "a1")
	if p := panelSent(sent, "tally"); len(p) != 1 || p[0].Open {
		t.Fatalf("sent %+v, want one closed", p)
	}
}

func TestPanelFloatRefusedByTheServer(t *testing.T) {
	h := panelWindow(t)
	h.press("ctrl+shift+u")
	// A panel that can't start is answered with it closed.
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "tally"})
	if h.m.OpenFloatNow() != nil {
		t.Fatal("the panel stayed up after the server closed it")
	}
	bring(h, tallyPanelTab)
	if h.m.OpenFloatNow() != nil {
		t.Fatal("a tab that came later opened it")
	}
}

// After a reconnect the new server is told the panel is open; with no
// plugin naming it any more, the float closes.
func TestPanelOverAReconnect(t *testing.T) {
	h := panelWindow(t)
	f := openTally(t, h)
	srv2 := newFake()
	h.update(reconnectedMsg{srv: srv2})
	if h.m.OpenFloatNow() != Float(f) {
		t.Fatal("a panel with its tab went with the connection")
	}
	srv2.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(listTabs), tallyPanelTab), Projects: listProjects, Project: "pa"})
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: panelsInfo()})
	p := panelSent(srv2.take(), "tally")
	if len(p) != 1 || !p[0].Open || !p[0].Focus {
		t.Fatalf("the new server was sent %+v, want the panel open", p)
	}

	// No plugin has it any more.
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{}})
	if h.m.OpenFloatNow() != nil {
		t.Fatal("the panel stayed up with no plugin to have it")
	}
	h.srv.none(t, protocol.TypeError)
}

// A panel still waiting for its tab closes with the old connection.
func TestPanelWaitingOverAReconnect(t *testing.T) {
	h := panelWindow(t)
	h.press("ctrl+shift+u")
	h.update(reconnectedMsg{srv: newFake()})
	if h.m.OpenFloatNow() != nil {
		t.Fatal("a panel waiting on the old server stayed up")
	}
}

func TestPanelClosesWhenItsTabGoes(t *testing.T) {
	h := panelWindow(t)
	openTally(t, h)
	bring(h) // the list without the panel's tab
	wantNoFloat(t, h, h.srv.take(), "pt", "a1")
}

// A panel belongs to no project: the server taking the window to another
// one closes it, as for any float, once the server names the tab.
func TestPanelClosesWhenTheServerMovesTheWindow(t *testing.T) {
	h := panelWindow(t)
	openTally(t, h)
	moveTo(h, "pb", tallyPanelTab)
	wantShows(t, h, "at the list")
	wantKeyTo(t, h, "at the list", "pt")
	h.stoppedTyping()
	land(h, "b3")
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s is still open on b3", f.Name())
	}
	if p := panelSent(h.srv.take(), "tally"); len(p) != 1 || p[0].Open {
		t.Fatalf("sent %+v, want the panel closed once", p)
	}
	wantKeyTo(t, h, "on b3", "b3")
}

// A panel docked when the window last ran isn't opened at start-up, and
// the state file no longer holds it.
func TestPanelNotRemembered(t *testing.T) {
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{AppState: paths.AppState(), Settings: testSettings(t)}
	h := startWith(t, o, 200, 50, nil)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pa"})
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: panelsInfo()})
	h.press("ctrl+shift+u")
	bring(h, tallyPanelTab)
	h.m.rememberState()
	if data, _ := os.ReadFile(paths.AppState()); strings.Contains(string(data), "tally") {
		t.Fatalf("app.json remembers the panel: %q", data)
	}
	if err := os.WriteFile(paths.AppState(), []byte(`{"helpDocked":false,"panel":"tally"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	again := startWith(t, o, 200, 50, nil)
	again.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(listTabs), tallyPanelTab), Projects: listProjects, Project: "pa"})
	again.server(protocol.Message{Type: protocol.TypePlugins, Plugins: panelsInfo()})
	if f := again.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s opened at start-up", f.Name())
	}
	for _, m := range again.srv.take() {
		if m.Type == protocol.TypePanel {
			t.Fatalf("start-up sent %+v", m)
		}
	}
}

func TestPanelFloatTabsStayOutOfTheTabList(t *testing.T) {
	h := panelWindow(t)
	openTally(t, h)
	for _, tab := range h.m.tabs {
		if tab.PanelOf != "" {
			t.Fatalf("a panel tab is in the tab list: %+v", tab)
		}
	}
}

func TestPanelContexts(t *testing.T) {
	h := panelWindow(t)
	for _, c := range []string{"panel.tally.open", "panel.tally.focused"} {
		if h.m.holds("tally", []string{c}) {
			t.Errorf("%s holds with the panel shut", c)
		}
	}
	openTally(t, h)
	for _, c := range []string{"panel.tally.open", "panel.tally.focused"} {
		if !h.m.holds("tally", []string{c}) {
			t.Errorf("%s doesn't hold with the panel open", c)
		}
	}
	if h.m.holds("tally", []string{"panel.decisions.open"}) {
		t.Error("another panel's context holds")
	}
}

// A window with no room for the panel's float opens none, says so, and
// tells the server it's shut.
func TestPanelInATooSmallWindow(t *testing.T) {
	h := start(t, testSettings(t), 40, 6, slices.Clone(listTabs))
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: panelsInfo()})
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "tally", Open: true, Focus: true, Tab: "pt"})
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s opened in a window too small for it", f.Name())
	}
	if h.m.notice != "The window is too small for Tally" {
		t.Fatalf("notice %q", h.m.notice)
	}
	if p := panelSent(h.srv.take(), "tally"); len(p) != 1 || p[0].Open {
		t.Fatalf("sent %+v, want it closed", p)
	}
}

// Moving the window to another tab closes the panel, as it does any float.
func TestPanelClosesWhenTheWindowMoves(t *testing.T) {
	h := panelWindow(t)
	openTally(t, h)
	h.press("ctrl+b", "n")
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%s stayed up over another tab", f.Name())
	}
	if p := panelSent(h.srv.take(), "tally"); len(p) != 1 || p[0].Open {
		t.Fatalf("sent %+v, want the panel closed once", p)
	}
}

// A per-window panel's tab belongs to one connection ("...@client-1"), so
// after a reconnect it's gone from the new list. The float stays with its
// starting line, holds keys, is announced to the new server, and takes the
// tab the server's panel message names.
func TestPerWindowPanelOverAReconnect(t *testing.T) {
	h := panelWindow(t)
	h.press("ctrl+shift+y")
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "decisions", Open: true, Focus: true, Tab: "dt"})
	bring(h, decPanelTab)
	f, _ := h.m.OpenFloatNow().(*spaceFloat)
	if f == nil || f.Tab() != "dt" {
		t.Fatalf("open float %+v", h.m.OpenFloatNow())
	}
	srv2 := newFake()
	h.update(reconnectedMsg{srv: srv2})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: slices.Clone(listTabs), Projects: listProjects, Project: "pa"})
	if h.m.OpenFloatNow() != Float(f) {
		t.Fatal("the panel closed when its old tab went")
	}
	if !strings.Contains(h.plain(), spaceStarting) {
		t.Fatalf("no starting line while the new tab is made:\n%s", h.plain())
	}
	h.press("l")
	srv2.take()
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: panelsInfo()})
	if p := panelSent(srv2.take(), "decisions"); len(p) != 1 || !p[0].Open || !p[0].Focus {
		t.Fatalf("the new server was sent %+v, want the panel open", p)
	}
	h.server(protocol.Message{Type: protocol.TypePanel, Name: "decisions", Open: true, Focus: true, Tab: "dt2"})
	if f.Tab() != "dt2" {
		t.Fatalf("tab %q, want dt2", f.Tab())
	}
	if got := keysTo(srv2.take()); !slices.Equal(got, []string{"dt2"}) {
		t.Fatalf("held key went to %v, want dt2", got)
	}
	// Another window's tab of the same panel is never this window's.
	other := decPanelTab
	other.ID, other.PanelOf = "dx", "decisions/decisions@client-9"
	f.tab = ""
	bring(h, other)
	if f.Tab() != "" {
		t.Fatalf("took %q, another window's tab", f.Tab())
	}
}
