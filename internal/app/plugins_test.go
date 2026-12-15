package app

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

var tallyCommands = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "tally.reset", Title: "Tally: reset this tab", When: []string{"tab.claude"}, Plugin: "tally", PluginName: "Tally"},
		{ID: "tally.float", Title: "Tally: float only", When: []string{"float"}, Plugin: "tally", PluginName: "Tally"},
	},
	Keys: []protocol.PluginKey{
		{Key: "prefix T", Command: "tally.reset", When: []string{"tab.claude"}},
		{Key: "ctrl+shift+y", Command: "tally.float", When: []string{"float"}},
	},
}

func startTally(t *testing.T, info *protocol.PluginsInfo) *harness {
	t.Helper()
	tabs := slices.Clone(threeTabs)
	tabs[1].State = "working" // tab b has a Claude state
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, tabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
	h.srv.take()
	return h
}

func (h *harness) focusTab(id string) {
	h.t.Helper()
	h.m.setFocus(id)
	h.srv.take()
}

func commands(h *harness) []protocol.Message {
	var out []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeCommand {
			out = append(out, m)
		}
	}
	return out
}

func TestPaletteListsPluginCommands(t *testing.T) {
	h := startTally(t, tallyCommands)

	h.focusTab("a")
	h.press("ctrl+b", "/")
	h.press("T", "a", "l", "l", "y")
	if strings.Contains(h.plain(), "Tally: reset this tab") {
		t.Fatalf("shown on a shell tab:\n%s", h.plain())
	}
	h.m.closePalette()

	h.focusTab("b")
	h.press("ctrl+b", "/")
	h.press("T", "a", "l", "l", "y")
	if row := h.plain(); !strings.Contains(row, "Tally: reset this tab") || !strings.Contains(row, "ctrl+b T") {
		t.Fatalf("not shown on a Claude tab:\n%s", row)
	}
	h.press("enter")
	got := commands(h)
	if len(got) != 1 || got[0].Name != "tally.reset" || got[0].Tab != "b" {
		t.Fatalf("picking sent %+v", got)
	}

	// A stopped plugin's entry says so, and still sends.
	stopped := *tallyCommands
	stopped.Commands = []protocol.PluginCommand{{ID: "tally.reset", Title: "Tally: reset this tab",
		When: []string{"tab.claude"}, Plugin: "tally", PluginName: "Tally", Stopped: true}}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &stopped})
	h.srv.take()
	h.press("ctrl+b", "/")
	h.press("T", "a", "l", "l", "y")
	if !strings.Contains(h.plain(), "stopped") {
		t.Fatalf("no stopped:\n%s", h.plain())
	}
	h.press("enter")
	if got := commands(h); len(got) != 1 || got[0].Name != "tally.reset" {
		t.Fatalf("stopped one sent %+v", got)
	}
}

func TestPluginKeyWhen(t *testing.T) {
	h := startTally(t, tallyCommands)

	h.focusTab("b")
	h.press("ctrl+b", "T")
	if got := commands(h); len(got) != 1 || got[0].Name != "tally.reset" || got[0].Tab != "b" {
		t.Fatalf("on a Claude tab sent %+v", got)
	}

	h.focusTab("a")
	h.press("ctrl+b", "T")
	sent := h.srv.take()
	for _, m := range sent {
		if m.Type == protocol.TypeCommand || m.Type == protocol.TypeKey {
			t.Fatalf("on a shell tab sent %+v", m)
		}
	}

	h.press("ctrl+shift+y")
	sent = h.srv.take()
	if len(sent) != 1 || sent[0].Type != protocol.TypeKey || sent[0].Tab != "a" {
		t.Fatalf("a key whose when fails should reach the tab: %+v", sent)
	}
}

func TestContexts(t *testing.T) {
	cases := []struct {
		name  string
		setup func(m *Model)
		ctx   []string
		want  bool
	}{
		{"claude tab", func(m *Model) { m.setFocus("b"); m.tabs[1].State = "working" }, []string{"tab.claude"}, true},
		{"claude on shell", func(m *Model) { m.setFocus("a") }, []string{"tab.claude"}, false},
		{"shell tab", func(m *Model) { m.setFocus("a") }, []string{"tab.shell"}, true},
		{"shell with Claude state", func(m *Model) { m.setFocus("a"); m.tabs[0].State = "working" }, []string{"tab.shell"}, false},
		{"needs you by state", func(m *Model) { m.setFocus("a"); m.tabs[0].State = "needs_you" }, []string{"tab.needs-you"}, true},
		{"needs you by look", func(m *Model) { m.setFocus("a"); m.tabs[0].State, m.tabs[0].Look = "working", "see this" }, []string{"tab.needs-you"}, true},
		{"not needing you", func(m *Model) { m.setFocus("a"); m.tabs[0].State = "working" }, []string{"tab.needs-you"}, false},
		{"no float", func(m *Model) {}, []string{"float"}, false},
		{"float shows", func(m *Model) { m.floatShown = true }, []string{"float"}, true},
		{"panel closed", func(m *Model) {}, []string{"panel.tally.open"}, false},
		{"panel open unfocused", func(m *Model) { m.dock = "tally" }, []string{"panel.tally.open"}, true},
		{"panel open not focused", func(m *Model) { m.dock = "tally" }, []string{"panel.tally.focused"}, false},
		{"panel focused", func(m *Model) { m.dock, m.panelFocused = "tally", true }, []string{"panel.tally.open", "panel.tally.focused"}, true},
		{"another panel", func(m *Model) { m.dock = "tally" }, []string{"panel.other.open"}, false},
		{"unknown context", func(m *Model) {}, []string{"nonsense"}, false},
		{"every context must hold", func(m *Model) { m.setFocus("a") }, []string{"tab.shell", "tab.claude"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.want && strings.HasPrefix(c.ctx[0], "panel.") {
				offScreen(t, "the docked panel")
			}
			h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, append(threeTabs[:3:3], tallyTab))
			h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: tallyInfo})
			c.setup(h.m)
			if got := h.m.holds("", c.ctx); got != c.want {
				t.Fatalf("holds(%v) = %v", c.ctx, got)
			}
		})
	}
}

var twoKeys = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "tally.reset", Title: "Tally: reset this tab", Plugin: "tally", PluginName: "Tally"},
	},
	Keys: []protocol.PluginKey{
		{Key: "prefix T", Command: "tally.reset", When: []string{"tab.claude"}},
		{Key: "ctrl+shift+y", Command: "tally.reset", When: []string{"float"}},
	},
}

func TestPluginKeyWhenIsThePressedKeys(t *testing.T) {
	h := startTally(t, twoKeys)
	h.focusTab("b") // a Claude tab, no float
	h.press("ctrl+b", "T")
	if got := commands(h); len(got) != 1 || got[0].Name != "tally.reset" {
		t.Fatalf("prefix T was held back by the other key's when: %+v", got)
	}
	// Other key's entry doesn't count, only its own: the float key's fails here.
	if h.m.pluginKeyHolds(h.m.contextTab(), "tally.reset", "ctrl+shift+y") {
		t.Fatal("float key held without a float")
	}
	if !h.m.pluginKeyHolds(h.m.contextTab(), "tally.reset", "prefix T") {
		t.Fatal("prefix T should hold on a Claude tab")
	}
	h.m.floatShown = true
	if !h.m.pluginKeyHolds(h.m.contextTab(), "tally.reset", "ctrl+shift+y") {
		t.Fatal("float key should hold with a float")
	}
}

func TestPaletteKeyColumnFollowsKeyWhen(t *testing.T) {
	info := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: "tally.reset", Title: "Tally: reset this tab", Plugin: "tally", PluginName: "Tally"}},
		Keys:     []protocol.PluginKey{{Key: "prefix T", Command: "tally.reset", When: []string{"tab.claude"}}},
	}
	h := startTally(t, info)
	h.focusTab("a") // shell: the command shows, its key doesn't hold
	items := h.m.pluginPaletteItems("")
	if len(items) != 1 || items[0].right != "" {
		t.Fatalf("shell tab: %+v", items)
	}
	h.focusTab("b")
	items = h.m.pluginPaletteItems("")
	if len(items) != 1 || items[0].right != "ctrl+b T" {
		t.Fatalf("Claude tab: %+v", items)
	}
}

func TestPanelCommandTogglesPanel(t *testing.T) {
	offScreen(t, "the docked panel")
	info := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: "tally.panel", Title: "Tally: show panel", Panel: "tally", Plugin: "tally", PluginName: "Tally"}},
		Panels:   tallyInfo.Panels,
	}
	h := startTally(t, info)
	h.press("ctrl+b", "/")
	h.press("T", "a", "l", "l", "y")
	h.press("enter")
	var panel bool
	for _, m := range h.srv.take() {
		switch m.Type {
		case protocol.TypeCommand:
			t.Fatalf("a panel command sent %+v", m)
		case protocol.TypePanel:
			panel = m.Name == "tally" && m.Open
		}
	}
	if !panel || h.m.dock != "tally" {
		t.Fatalf("panel not docked (dock %q)", h.m.dock)
	}
}

func TestKeymapRebuildKeepsPluginKeys(t *testing.T) {
	h := startTally(t, tallyCommands)
	if !h.m.keymap.IsPlugin("tally.reset") {
		t.Fatal("plugin key missing after the plugins message")
	}
	h.m.rebuildKeymap()
	if a, ok := h.m.keymap.AfterPrefix("T"); !ok || a != "tally.reset" || !h.m.keymap.IsPlugin(a) {
		t.Fatalf("rebuild lost the plugin key: %q %v", a, ok)
	}
}

var directAndPrefix = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "tally.reset", Title: "Tally: reset this tab", Plugin: "tally", PluginName: "Tally"},
	},
	Keys: []protocol.PluginKey{
		{Key: "ctrl+shift+y", Command: "tally.reset", When: []string{"float"}},
		{Key: "prefix T", Command: "tally.reset", When: []string{"tab.claude"}},
	},
}

func TestEveryKeyOfACommandIsBoundAndGatedByItsOwnWhen(t *testing.T) {
	h := startTally(t, directAndPrefix)
	h.focusTab("b") // Claude tab, no float
	h.press("ctrl+b", "T")
	if got := commands(h); len(got) != 1 {
		t.Fatalf("prefix T sent %+v", got)
	}
	h.press("ctrl+shift+y") // its when (float) fails: the tab gets it
	sent := h.srv.take()
	if len(sent) != 1 || sent[0].Type != protocol.TypeKey {
		t.Fatalf("direct key without a float sent %+v", sent)
	}
	h.focusTab("a") // shell tab: prefix T's when fails, nothing reaches the tab
	h.press("ctrl+b", "T")
	for _, m := range h.srv.take() {
		t.Fatalf("prefix T on a shell tab sent %+v", m)
	}
}

func TestSettingReplacesDirectKeyButPrefixKeyStays(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"tally.reset": "ctrl+alt+k"}
	tabs := slices.Clone(threeTabs)
	tabs[1].State = "working"
	h := startWith(t, Options{Settings: s}, 120, 30, tabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: directAndPrefix})
	h.srv.take()
	h.focusTab("b")
	h.press("ctrl+b", "T")
	if got := commands(h); len(got) != 1 {
		t.Fatalf("prefix T sent %+v", got)
	}
	if _, ok := h.m.keymap.Direct("ctrl+shift+y"); ok {
		t.Fatal("the manifest's direct key still acts")
	}
	if a, ok := h.m.keymap.Direct("ctrl+alt+k"); !ok || a != "tally.reset" {
		t.Fatalf("the setting's key = %q", a)
	}
	// The setting's key has no entry of its own, so the command's when alone gates it.
	h.press("ctrl+alt+k")
	if got := commands(h); len(got) != 1 {
		t.Fatalf("the setting's key sent %+v", got)
	}
}

func TestPaletteShowsTheSecondKeyWhenTheFirstsWhenFails(t *testing.T) {
	h := startTally(t, directAndPrefix)
	h.focusTab("b") // the first key (float) fails, the second (tab.claude) holds
	items := h.m.pluginPaletteItems("")
	if len(items) != 1 || items[0].right != "ctrl+b T" {
		t.Fatalf("second key: %+v", items)
	}
	h.m.floatShown = true
	items = h.m.pluginPaletteItems("")
	if items[0].right != "ctrl+shift+y" {
		t.Fatalf("first key: %+v", items)
	}
	h.m.floatShown = false
	h.focusTab("a")
	if items = h.m.pluginPaletteItems(""); items[0].right != "" {
		t.Fatalf("no key holds: %+v", items)
	}
}

// badgeHarness is the 120×30 mock-up of plugin badges and strip text: a
// Claude tab with a long name and both plugins' badges (focused, with the
// strip text), a Claude tab with the second plugin's, and a shell.
func badgeHarness(t *testing.T) *harness {
	t.Helper()
	badge := func(plugin, text, style string) protocol.Decoration {
		return protocol.Decoration{Plugin: plugin, Slot: "tab.badge", Text: text, Style: style}
	}
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "a very long tab name that goes on and on", Kind: "claude", Cwd: "/home/me/inout", Repo: "/home/me/inout", Colour: "#ff7eb6", Running: true, Order: 0, Emoji: "🦊",
			Decorations: []protocol.Decoration{
				badge("tally", "#4", "muted"), badge("decisions", "◆ 2", "needs-you"),
				{Plugin: "tally", Slot: "strip", Text: "4 turns · prefix T resets", Style: "muted"},
				{Plugin: "decisions", Slot: "strip", Text: "2 decisions waiting · prefix D", Style: "needs-you"},
			}},
		{ID: "b", Name: "ring buffer", Kind: "claude", Cwd: "/home/me/inout", Repo: "/home/me/inout", Colour: "#ff7eb6", Running: true, Order: 1, Emoji: "🐝",
			Decorations: []protocol.Decoration{badge("decisions", "◆ 2", "needs-you")}},
		{ID: "c", Name: "zsh", Kind: "shell", Cwd: "/home/me/notes", Repo: "/home/me/notes", Colour: "#7dcfff", Order: 2},
	}
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	h := start(t, s, 120, 30, tabs)
	h.m.now = func() time.Time { return claudeNow }
	h.press("ctrl+b", "1")
	return h
}

func TestBadgeGolden(t *testing.T) {
	offScreen(t, "the tab bar")
	h := badgeHarness(t)
	golden(t, h, "plugin-badges-120x30")
	th := theme.Default()
	buf := screenOfView(h)
	x, y := at(t, h, "#4")
	wantCell(t, buf, "the muted badge", x, y, th.Muted, nil)
	x, y = at(t, h, "◆ 2")
	wantCell(t, buf, "the needs-you badge", x, y, th.NeedsYou, nil)
}

func TestRailBadgeGolden(t *testing.T) {
	offScreen(t, "the rail")
	h := badgeHarness(t)
	h.press("ctrl+b", "R")
	golden(t, h, "plugin-badges-rail")
	// Tab a's rail symbol is its first badge's first character, in its colour.
	x, y := at(t, h, "#")
	wantCell(t, screenOfView(h), "the badge in the rail", x, y, theme.Default().Muted, nil)
	// A tab with a Claude state keeps its own symbol.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: func() []protocol.TabInfo {
		tabs := slices.Clone(h.m.tabs)
		tabs[1].State = "working"
		return tabs
	}()})
	if sym, _ := h.m.railSymbol(h.m.tabs[1]); sym != "◌" {
		t.Fatalf("a working tab's rail symbol is %q", sym)
	}
}

func TestStripTextGolden(t *testing.T) {
	h := badgeHarness(t)
	golden(t, h, "plugin-strip-120x30")
	last := func() string { l := strings.Split(h.plain(), "\n"); return l[len(l)-1] }
	if !strings.Contains(last(), "4 turns · prefix T resets · 2 decisions waiting · prefix D") {
		t.Fatalf("strip %q", last())
	}
	// It is the focused tab's: tab c has none.
	h.press("ctrl+b", "3")
	if strings.Contains(last(), "decisions waiting") {
		t.Fatalf("strip %q", last())
	}
}

// Review Focus 5: nothing a plugin sends moves the bar's columns or the
// strip's height.
func TestBadgeCut(t *testing.T) {
	cases := map[string]string{
		"emoji":   "🎉🎉🎉🎉",
		"10 KB":   strings.Repeat("x", 10*1024),
		"newline": "ab\ncd",
		"escape":  "\x1b[31mred\x1b[0m\x1b]0;title\x07",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			h := badgeHarness(t)
			tabs := slices.Clone(h.m.tabs)
			tabs[0].Decorations = []protocol.Decoration{
				{Plugin: "tally", Slot: "tab.badge", Text: text, Style: "accent"},
				{Plugin: "tally", Slot: "strip", Text: text + text, Style: "accent"},
			}
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
			if texts, _ := h.m.badges(h.m.tabs[0]); len(texts) != 1 || ansi.StringWidth(texts[0]) > 6 || strings.ContainsAny(texts[0], "\n\x1b") {
				t.Fatalf("badge %q", texts)
			}
			lines := strings.Split(h.plain(), "\n")
			if len(lines) != 30 {
				t.Fatalf("%d rows", len(lines))
			}
			for i, l := range lines[:29] {
				if w := ansi.StringWidth(l); w != 120 {
					t.Fatalf("row %d is %d wide: %q", i, w, l)
				}
			}
			if last := lines[29]; ansi.StringWidth(last) > 120 || strings.ContainsAny(last, "\x1b\x07") {
				t.Fatalf("strip %q", last)
			}
			if st := h.m.stripText(); ansi.StringWidth(ansi.Strip(st)) > 40 {
				t.Fatalf("strip text %q is %d wide", st, ansi.StringWidth(ansi.Strip(st)))
			}
		})
	}
	h := badgeHarness(t)
	tabs := slices.Clone(h.m.tabs)
	tabs[0].Decorations = []protocol.Decoration{{Slot: "tab.badge", Text: "🎉🎉🎉🎉", Style: "accent"}}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	if texts, _ := h.m.badges(h.m.tabs[0]); texts[0] != "🎉🎉🎉" {
		t.Fatalf("cut to %q", texts[0])
	}
}

func toastWith(h *harness, msg protocol.Message) {
	h.t.Helper()
	msg.Type = protocol.TypeToast
	h.server(msg)
}

func TestPluginToast(t *testing.T) {
	h, now := toastHarness(t) // on tab d, 120×30
	cmd := h.update(serverMsg{gen: h.m.gen, msg: protocol.Message{Type: protocol.TypeToast, Tab: "a", Name: "Tally", Text: "Test notification\nfrom the plugin build tab"}})
	if cmd == nil {
		t.Fatal("no timer")
	}
	if h.m.toast == nil {
		t.Fatal("no toast")
	}
	x, y, rows := toastRows(t, h)
	if rows[0] != edgeGlyph+"🐳 access logs PR  Tally" || rows[1] != edgeGlyph+"Test notification from the plugin build tab" {
		t.Fatalf("rows %q", rows)
	}
	ox, oy := h.m.tabOrigin()
	tabW, _ := h.m.tabArea()
	box, _, _ := h.m.toastBox(h.m.toast)
	if y != oy || x != ox+(tabW-lipgloss.Width(box))/2 {
		t.Fatalf("at %d,%d", x, y)
	}
	if strings.Contains(h.plain(), "go there") {
		t.Fatal("a key hint")
	}
	if h.m.toast.tab != "a" || h.m.toast.kind != toastPlugin {
		t.Fatalf("toast %+v", h.m.toast)
	}
	// Nothing took the keyboard: a key goes to the tab.
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "d" {
		t.Fatalf("key went to %+v", k)
	}
	// A newer toast replaces it, one with no tab shows too.
	toastWith(h, protocol.Message{Name: "Tally", Text: "second"})
	if _, _, rows = toastRows(t, h); rows[0] != edgeGlyph+"Tally" || rows[1] != edgeGlyph+"second" {
		t.Fatalf("rows %q", rows)
	}
	*now = now.Add(3900 * time.Millisecond)
	h.update(toastGoneMsg{})
	if !toastShows(h) {
		t.Fatal("gone before 4 s")
	}
	*now = now.Add(100 * time.Millisecond)
	h.update(toastGoneMsg{})
	if toastShows(h) || h.m.toast != nil {
		t.Fatalf("still there after 4 s:\n%s", h.plain())
	}
}

func TestToastTopCentreGolden(t *testing.T) {
	h, _ := toastHarness(t)
	toastWith(h, protocol.Message{Tab: "a", Name: "Setup", Text: "Test notification from the plugin build tab"})
	golden(t, h, "toast-top-centre-120x30")
}

func TestToastBesideDockedPanelStaysClear(t *testing.T) {
	h := startPlugins(t, Options{}, 120, 30)
	h.m.togglePanel("tally")
	h.serverDocks(true)
	toastWith(h, protocol.Message{Name: "Tally", Text: "hello"})
	box, x, _ := h.m.toastBox(h.m.toast)
	if box == "" || x+lipgloss.Width(box) > 120-h.m.panelWidth() {
		t.Fatalf("toast at %d wide %d over the panel at %d", x, lipgloss.Width(box), 120-h.m.panelWidth())
	}
}

func popupMessage(tab, id string, open bool) protocol.Message {
	return protocol.Message{Type: protocol.TypePopup, Tab: tab, ID: id, Open: open, Name: "Push the fix?",
		Text: "Claude wants to push\nthe branch.", Choices: []protocol.Choice{{Key: "y", Label: "Yes"}, {Key: "n", Label: "No"}}}
}

func answers(h *harness) []protocol.Message {
	var out []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypePopupAnswer {
			out = append(out, m)
		}
	}
	return out
}

func popupHarness(t *testing.T) (*harness, *time.Time) {
	t.Helper()
	h, now := toastHarness(t) // on tab d
	h.srv.take()
	return h, now
}

func TestPluginPopup(t *testing.T) {
	h, now := popupHarness(t)
	h.server(popupMessage("d", "p1", true))
	if h.m.mode != modePluginPopup {
		t.Fatalf("mode %v", h.m.mode)
	}
	plain := h.plain()
	for _, want := range []string{"Push the fix?", "Claude wants to push", "the branch.", "y  Yes", "n  No"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("no %q in\n%s", want, plain)
		}
	}
	// The screen is dimmed behind it: the strip's key text is not, the bar's is.
	if h.m.View().Content == "" {
		t.Fatal("empty")
	}
	if _, dims := h.m.overDimmed(); !dims {
		t.Fatal("not dimmed")
	}

	*now = now.Add(100 * time.Millisecond)
	h.press("y")
	if got := answers(h); len(got) != 0 {
		t.Fatalf("a key at 100 ms answered %+v", got)
	}
	*now = now.Add(400 * time.Millisecond)
	h.press("y")
	got := answers(h)
	if len(got) != 1 || got[0].ID != "p1" || got[0].Choice != "y" {
		t.Fatalf("answers %+v", got)
	}
	if h.m.mode != modeTab {
		t.Fatal("still open")
	}

	// Enter on the highlighted row, moved with down.
	h.server(popupMessage("d", "p2", true))
	*now = now.Add(time.Second)
	h.press("down", "enter")
	if got := answers(h); len(got) != 1 || got[0].ID != "p2" || got[0].Choice != "n" {
		t.Fatalf("answers %+v", got)
	}

	// Esc answers "".
	h.server(popupMessage("d", "p3", true))
	*now = now.Add(time.Second)
	h.press("esc")
	if got := answers(h); len(got) != 1 || got[0].ID != "p3" || got[0].Choice != "" {
		t.Fatalf("answers %+v", got)
	}

	// Open: false closes it without sending.
	h.server(popupMessage("d", "p4", true))
	h.server(popupMessage("d", "p4", false))
	if h.m.mode != modeTab || len(answers(h)) != 0 {
		t.Fatalf("mode %v", h.m.mode)
	}

	// One for another tab waits until the window goes there.
	h.server(popupMessage("b", "p5", true))
	if h.m.mode != modeTab {
		t.Fatal("shown for another tab")
	}
	h.press("ctrl+b", "2")
	if h.m.mode != modePluginPopup || h.m.pluginPop.id != "p5" {
		t.Fatalf("mode %v after going to the tab", h.m.mode)
	}
	// Leaving the tab puts it away; coming back brings it again.
	h.m.setFocus("d")
	h.update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if h.m.mode != modeTab {
		t.Fatal("still showing on another tab")
	}
	h.m.setFocus("b")
	h.update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if h.m.mode != modePluginPopup {
		t.Fatal("did not come back")
	}
}

func TestPopupTextIsCleaned(t *testing.T) {
	h, _ := popupHarness(t)
	msg := popupMessage("d", "p1", true)
	msg.Name = "T\x1b[31mi\ntle"
	msg.Text = "one\x1b[31m red\x1b[0m\n" + strings.Repeat("word ", 2000)
	h.server(msg)
	for i, l := range strings.Split(h.plain(), "\n") {
		if ansi.StringWidth(l) > 120 || strings.Contains(l, "\x1b") {
			t.Fatalf("row %d: %q", i, l)
		}
	}
	if strings.Contains(h.plain(), "[31m") {
		t.Fatal("an escape code's text showed")
	}
}

// A choice keyed j or k answers; the arrows move.
func TestPopupChoiceKeysBeatNavigation(t *testing.T) {
	h, now := popupHarness(t)
	msg := popupMessage("d", "p1", true)
	msg.Choices = []protocol.Choice{{Key: "y", Label: "Yes"}, {Key: "k", Label: "Keep"}, {Key: "j", Label: "Join"}}
	h.server(msg)
	*now = now.Add(time.Second)
	h.press("k")
	if got := answers(h); len(got) != 1 || got[0].Choice != "k" {
		t.Fatalf("answers %+v", got)
	}
	h.server(msg)
	msg.ID = "p2"
	h.server(msg)
	*now = now.Add(time.Second)
	h.press("j")
	if got := answers(h); len(got) != 1 || got[0].Choice != "j" {
		t.Fatalf("answers %+v", got)
	}
}

// With no choice on j or k, they move the highlight, and the arrows always do.
func TestPopupNavigationKeys(t *testing.T) {
	h, now := popupHarness(t)
	h.server(popupMessage("d", "p1", true))
	*now = now.Add(time.Second)
	h.press("j")
	if h.m.pluginPop.sel != 1 {
		t.Fatalf("sel %d", h.m.pluginPop.sel)
	}
	h.press("up")
	if h.m.pluginPop.sel != 0 {
		t.Fatalf("sel %d", h.m.pluginPop.sel)
	}
}

// A plugin's toast shows on the tab the window is on; Claude's own don't.
func TestPluginToastOnYourOwnTab(t *testing.T) {
	h, _ := toastHarness(t) // on d
	toastWith(h, protocol.Message{Tab: "d", Name: "Tally", Text: "20 turns"})
	if _, _, rows := toastRows(t, h); rows[1] != edgeGlyph+"20 turns" {
		t.Fatalf("rows %q", rows)
	}
	// Going elsewhere and back does not clear it.
	h.press("ctrl+b", "2")
	h.press("ctrl+b", "4")
	if !toastShows(h) {
		t.Fatal("a plugin toast about the tab was cleared by moving")
	}
	// Claude's own toast for the tab you're on is still skipped.
	h2, _ := toastHarness(t)
	change(h2, waitTabs(), "d", func(tab *protocol.TabInfo) { tab.State = "done" })
	if toastShows(h2) || h2.m.toast != nil {
		t.Fatal("a Claude toast for the tab the window is on")
	}
}

// Ctrl+Shift+g goes to a plugin toast's tab; a tabless one falls through to
// the tab waiting longest.
func TestGoToNeedsYouWithPluginToasts(t *testing.T) {
	h, _ := toastHarness(t)
	toastWith(h, protocol.Message{Tab: "b", Name: "Tally", Text: "hi"})
	h.press("ctrl+shift+g")
	if h.m.focused != "b" {
		t.Fatalf("went to %q, want b", h.m.focused)
	}
	h2, _ := toastHarness(t)
	toastWith(h2, protocol.Message{Name: "Tally", Text: "hi"})
	h2.press("ctrl+shift+g")
	if h2.m.focused != "c" {
		t.Fatalf("a tabless toast: went to %q, want c", h2.m.focused)
	}
}

func TestPopupLongBodyKeepsChoicesOnScreen(t *testing.T) {
	h, _ := popupHarness(t)
	msg := popupMessage("d", "p1", true)
	msg.Text = strings.Repeat("a line of the body\n", 600) // about 10 KB
	msg.Choices = []protocol.Choice{{Key: "y", Label: "Yes " + strings.Repeat("long ", 40)}, {Key: "n", Label: "No"}}
	h.server(msg)
	lines := strings.Split(h.plain(), "\n")
	var yes, no = -1, -1
	for i, l := range lines {
		if strings.Contains(l, "y  Yes") {
			yes = i
		}
		if strings.Contains(l, "n  No") {
			no = i
		}
	}
	if yes < 0 || no < 0 || no >= len(lines)-1 {
		t.Fatalf("choices at %d, %d of %d rows:\n%s", yes, no, len(lines), h.plain())
	}
	if !strings.Contains(h.plain(), "…") {
		t.Fatal("the cut body has no …")
	}
}

// TestPluginsMessageReadsTheKeysSettingAgain: a key install saved to the
// settings works in a window that was already open once the plugins message
// that follows the install comes, and the rest of the window's settings stay
// as they were.
func TestPluginsMessageReadsTheKeysSettingAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"topBar": true, "vim": false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tabs := slices.Clone(threeTabs)
	h := startWith(t, Options{Settings: testSettings(t), SettingsFile: path}, 120, 30, tabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: tallyCommands})
	h.srv.take()
	if _, ok := h.m.keymap.Direct("ctrl+shift+u"); ok {
		t.Fatal("ctrl+shift+u bound before the settings named it")
	}

	// inout plugin install saves the answer, then tells the server, which
	// sends every window the plugins again.
	if err := os.WriteFile(path, []byte(`{"topBar": true, "vim": false, "keys": {"tally.float": "ctrl+shift+u"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: tallyCommands})
	h.srv.take()
	if a, ok := h.m.keymap.Direct("ctrl+shift+u"); !ok || a != "tally.float" {
		t.Errorf("ctrl+shift+u is %q (%v), want tally.float", a, ok)
	}
	if h.m.set.TopBar || !h.m.set.Vim {
		t.Errorf("other settings changed: topBar %v, vim %v", h.m.set.TopBar, h.m.set.Vim)
	}

	// A settings file that no longer reads keeps the keys the window has.
	if err := os.WriteFile(path, []byte(`{nope`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: tallyCommands})
	h.srv.take()
	if a, _ := h.m.keymap.Direct("ctrl+shift+u"); a != "tally.float" {
		t.Errorf("a broken file lost the key: ctrl+shift+u is %q", a)
	}
}

// TestPrefixLeavesAPluginPopup: the prefix gets past a plugin's popup, so a
// plugin that shows its popup again after every Esc can't keep A on its tab.
// The popup goes back to waiting and shows again on coming back.
func TestPrefixLeavesAPluginPopup(t *testing.T) {
	h, now := popupHarness(t)
	h.focusTab("b")
	h.server(popupMessage("b", "p1", true))
	if h.m.mode != modePluginPopup {
		t.Fatalf("mode %v", h.m.mode)
	}
	// Even in the dead time after it shows, as the prefix isn't an answer.
	h.press("ctrl+b", "n")
	if h.m.focused != "c" {
		t.Fatalf("focused %q after the prefix then n, want c", h.m.focused)
	}
	if h.m.mode != modeTab {
		t.Fatalf("mode %v after moving off the popup's tab", h.m.mode)
	}
	if got := answers(h); len(got) != 0 {
		t.Fatalf("leaving answered the popup: %+v", got)
	}

	// Back on b it shows again and still takes its answer.
	h.press("ctrl+b", "p")
	if h.m.mode != modePluginPopup || h.m.pluginPop.id != "p1" {
		t.Fatalf("mode %v on coming back", h.m.mode)
	}
	*now = now.Add(time.Second)
	h.press("y")
	if got := answers(h); len(got) != 1 || got[0].ID != "p1" || got[0].Choice != "y" {
		t.Fatalf("answers %+v", got)
	}

	// The prefix then a key that doesn't move leaves the popup showing.
	h.server(popupMessage("b", "p2", true))
	*now = now.Add(time.Second)
	h.press("ctrl+b", "esc")
	if h.m.mode != modePluginPopup || h.m.pluginPop.id != "p2" {
		t.Fatalf("mode %v after the prefix then esc", h.m.mode)
	}
}

// asksInfo is a built-in's tab bar key: p keeps the highlighted tab, when
// that tab is one the plugin opened.
var asksInfo = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "builtin-asks.keep", Title: "Keep this Ask", When: []string{"tab.mine"}, Plugin: "builtin-asks", PluginName: "Asks", Builtin: true},
		{ID: "builtin-asks.any", Title: "Anything", Plugin: "builtin-asks", PluginName: "Asks", Builtin: true},
	},
	Keys: []protocol.PluginKey{
		{Key: "bar p", Command: "builtin-asks.keep", When: []string{"tab.mine"}, Group: "Claude"},
		{Key: "bar u", Command: "builtin-asks.any", Group: "Claude"},
	},
}

func TestBarKeyShortLabel(t *testing.T) {
	offScreen(t, "the tab bar")
	info := *asksInfo
	info.Keys = []protocol.PluginKey{{Key: "bar p", Command: "builtin-asks.keep", When: []string{"tab.mine"}, Label: "keep"}}
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, asksTabs())
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &info})
	h.focusTab("a")
	h.press("ctrl+shift+b", "down")
	if p := h.plain(); !strings.Contains(p, "p keep") || strings.Contains(p, "keep this ask") {
		t.Errorf("the tab's box doesn't use the short label:\n%s", p)
	}
}

// asksTabs are threeTabs with tab b opened by the asks plugin.
func asksTabs() []protocol.TabInfo {
	tabs := slices.Clone(threeTabs)
	tabs[1].OpenedBy = "builtin-asks"
	return tabs
}

func TestBarKeyRunsOnHighlighted(t *testing.T) {
	offScreen(t, "the tab bar")
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, asksTabs())
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: asksInfo})
	h.focusTab("a")
	h.press("ctrl+shift+b", "down", "down", "u")
	got := commands(h)
	if len(got) != 1 || got[0].Name != "builtin-asks.any" || got[0].Tab != "c" {
		t.Fatalf("bar u sent %+v, want builtin-asks.any for the highlighted tab c", got)
	}
	if h.m.mode != modeTabBar {
		t.Errorf("mode %v after a tab bar key, want the tab bar still", h.m.mode)
	}
	if h.m.focused != "a" {
		t.Errorf("focus moved to %q", h.m.focused)
	}
	// Outside the tab bar, p and m are the tab's.
	h.press("esc", "m")
	if got := commands(h); len(got) != 0 {
		t.Fatalf("m outside the tab bar sent %+v", got)
	}
}

func TestBarKeyWhenMine(t *testing.T) {
	offScreen(t, "the tab bar")
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, asksTabs())
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: asksInfo})
	h.focusTab("a")
	h.press("ctrl+shift+b", "p")
	if got := commands(h); len(got) != 0 {
		t.Fatalf("p on a tab the plugin didn't open sent %+v", got)
	}
	if strings.Contains(h.plain(), "p keep this ask") {
		t.Errorf("the tab's box offers p on a tab it doesn't work on:\n%s", h.plain())
	}
	h.press("down")
	if !strings.Contains(h.plain(), "p keep this ask") {
		t.Errorf("the tab's box doesn't list p:\n%s", h.plain())
	}
	h.press("p")
	if got := commands(h); len(got) != 1 || got[0].Name != "builtin-asks.keep" || got[0].Tab != "b" {
		t.Fatalf("p on the plugin's tab sent %+v", got)
	}
}

func TestTabMineContext(t *testing.T) {
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 30, asksTabs())
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: asksInfo})
	mine := []string{"tab.mine"}
	h.focusTab("b")
	if !h.m.holds("builtin-asks", mine) {
		t.Error("tab.mine fails on the tab the plugin opened")
	}
	if h.m.holds("other", mine) {
		t.Error("tab.mine holds for another plugin")
	}
	h.focusTab("a")
	if h.m.holds("builtin-asks", mine) {
		t.Error("tab.mine holds on a tab the plugin didn't open")
	}
}

func TestHelpShowsTheWholeTitleOfALabelledKey(t *testing.T) {
	// Free keys: the window's notes action holds the notes plugin's own.
	info := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: "builtin-notes.open", Title: "Notes for this tab", Plugin: "builtin-notes", PluginName: "Notes", Builtin: true}},
		Keys:     []protocol.PluginKey{{Key: "prefix w", Command: "builtin-notes.open", Group: "View", Label: "notes"}},
	}
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 40, threeTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
	h.press("ctrl+b")
	h.m.popupShown = true
	if p := h.plain(); !regexp.MustCompile(`\bw +notes\b`).MatchString(p) || strings.Contains(p, "Notes for this tab") {
		t.Errorf("the key popup doesn't use the short label:\n%s", p)
	}
	h.press("esc")
	h.m.openHelp()
	help := strings.Join(h.m.helpLines().plain, "\n")
	if !strings.Contains(help, "Notes for this tab") {
		t.Errorf("help doesn't use the whole title:\n%s", help)
	}
}

func TestHelpListsGroupedPluginKeys(t *testing.T) {
	info := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: "builtin-notes.open", Title: "Notes for this tab", Plugin: "builtin-notes", PluginName: "Notes", Builtin: true}},
		Keys: []protocol.PluginKey{
			{Key: "ctrl+shift+w", Command: "builtin-notes.open", Group: "View"},
			{Key: "prefix w", Command: "builtin-notes.open", Group: "View"},
		},
	}
	h := startWith(t, Options{Settings: testSettings(t)}, 120, 40, threeTabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
	h.m.openHelp()
	lines := h.m.helpLines().plain
	view, row := -1, -1
	for i, l := range lines {
		if strings.TrimSpace(l) == "VIEW" {
			view = i
		}
		if strings.Contains(l, "Notes for this tab") {
			row = i
		}
	}
	if view < 0 || row < view || !strings.Contains(lines[row], "ctrl+shift+w") || !strings.Contains(lines[row], "ctrl+b w") {
		t.Fatalf("help doesn't list the notes keys under View:\n%s", strings.Join(lines, "\n"))
	}
	if slices.ContainsFunc(lines, func(l string) bool { return strings.TrimSpace(l) == "PLUGINS" }) {
		t.Error("help has a Plugins group")
	}
}

// A typing popup shows its text whole, long lines included, and its yes
// does nothing while the window is too small to show all of it.
func TestTypingPopupShowsAllOrRefusesYes(t *testing.T) {
	h, now := popupHarness(t)
	long := strings.Repeat("a", 230) + "; tail-of-it"
	typingPopup := func(id, body string) protocol.Message {
		return protocol.Message{Type: protocol.TypePopup, Tab: "d", ID: id, Open: true, Typing: true, Name: "Asks wants to type here",
			Text: body, Choices: []protocol.Choice{{Key: "n", Label: "Don't type it"}, {Key: "y", Label: "Type it, then press Enter"}}}
	}
	h.server(typingPopup("t1", long))
	if !strings.Contains(strings.ReplaceAll(strings.ReplaceAll(h.plain(), "│", ""), "\n", ""), "tail-of-it") {
		t.Fatalf("the end of a long line was cut:\n%s", h.plain())
	}
	if !strings.Contains(h.plain(), typingFooter) {
		t.Fatalf("no footer a plugin's popup can't have:\n%s", h.plain())
	}
	// No is highlighted first: Enter says no.
	*now = now.Add(time.Second)
	h.press("enter")
	if got := answers(h); len(got) != 1 || got[0].Choice != "n" {
		t.Fatalf("answers %+v", got)
	}

	h.server(typingPopup("t2", strings.Repeat("line⏎\n", 40)+"last"))
	if !strings.Contains(h.plain(), typingTooBig) {
		t.Fatalf("a cut body didn't say so:\n%s", h.plain())
	}
	*now = now.Add(time.Second)
	h.press("y")
	h.press("down", "enter")
	if got := answers(h); len(got) != 0 {
		t.Fatalf("yes answered a cut body: %+v", got)
	}
	h.press("n")
	if got := answers(h); len(got) != 1 || got[0].Choice != "n" {
		t.Fatalf("answers %+v", got)
	}

	// Too narrow to say Enter follows in full: yes does nothing, even for
	// a short body.
	h.update(tea.WindowSizeMsg{Width: 30, Height: 30})
	h.server(typingPopup("t3", "ls"))
	*now = now.Add(time.Second)
	if tabW, _ := h.m.tabArea(); tabW-4 >= len("y  Type it, then press Enter") {
		t.Fatalf("tab area %d isn't narrow enough for the test", tabW)
	}
	h.press("y")
	if got := answers(h); len(got) != 0 {
		t.Fatalf("yes answered with its Enter warning cut: %+v", got)
	}
}

// A command with a typed title is the palette's last row once something is
// typed, sending what was typed; ctrl+s runs it from anywhere in the list.
func TestPaletteTypedRow(t *testing.T) {
	info := &protocol.PluginsInfo{Commands: []protocol.PluginCommand{
		{ID: "notes.ask", Title: "Ask a question", Typed: "✳ Ask Claude", Plugin: "notes", PluginName: "Notes", Builtin: true},
	}}
	h := startTally(t, info)
	h.focusTab("a")

	h.press("ctrl+b", "/")
	if strings.Contains(h.plain(), "Ask Claude") {
		t.Fatalf("a typed row with nothing typed:\n%s", h.plain())
	}
	for _, k := range strings.Split("why zq", "") {
		h.press(k)
	}
	screen := h.plain()
	if !strings.Contains(screen, "✳ Ask Claude: “why zq”") || !strings.Contains(screen, "ctrl+s") || strings.Contains(screen, "No matches") {
		t.Fatalf("no typed row:\n%s", screen)
	}
	h.press("enter")
	got := commands(h)
	if len(got) != 1 || got[0].Name != "notes.ask" || got[0].Tab != "a" || got[0].Text != "why zq" {
		t.Fatalf("enter on the only row sent %+v", got)
	}

	// With a tab matching, that tab is highlighted and the typed row is
	// last; ctrl+s still asks.
	h.press("ctrl+b", "/")
	h.press("b")
	res := h.m.paletteResults()
	if len(res) < 2 || !res[len(res)-1].typed || res[h.m.palette.sel].typed {
		t.Fatalf("rows %+v, highlighted %d", res, h.m.palette.sel)
	}
	h.press("ctrl+s")
	got = commands(h)
	if len(got) != 1 || got[0].Name != "notes.ask" || got[0].Text != "b" {
		t.Fatalf("ctrl+s sent %+v", got)
	}
	if h.m.palette != nil {
		t.Fatal("the palette stayed open")
	}
}

// A plugin's direct key, such as the decisions overlay's ctrl+shift+d,
// works while the tab bar has the keys: it leaves the tab bar and runs for
// the focused tab, as it would from the tab.
func TestPluginDirectKeyWorksFromTheTabBar(t *testing.T) {
	info := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{
			{ID: "tally.open", Title: "Tally: open", Plugin: "tally", PluginName: "Tally"},
		},
		Keys: []protocol.PluginKey{{Key: "ctrl+shift+u", Command: "tally.open"}},
	}
	h := startTally(t, info)
	h.focusTab("a")
	h.press("ctrl+shift+b", "down", "ctrl+shift+u")
	got := commands(h)
	if len(got) != 1 || got[0].Name != "tally.open" || got[0].Tab != "a" {
		t.Fatalf("ctrl+shift+u in the tab bar sent %+v, want tally.open for the focused tab a", got)
	}
	if h.m.mode != modeTab {
		t.Errorf("mode %v after a plugin's direct key in the tab bar, want back on the tab", h.m.mode)
	}
}

// A plugin's direct key in the tab bar is gated on the focused tab, the
// one it runs for, not the highlighted one.
func TestPluginDirectKeyInTheTabBarKeepsItsWhen(t *testing.T) {
	offScreen(t, "the tab bar")
	info := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{
			{ID: "tally.claude", Title: "Tally: Claude tabs", When: []string{"tab.claude"}, Plugin: "tally", PluginName: "Tally"},
		},
		Keys: []protocol.PluginKey{{Key: "ctrl+shift+u", Command: "tally.claude", When: []string{"tab.claude"}}},
	}
	h := startTally(t, info) // tab b is the Claude tab
	h.focusTab("a")
	h.press("ctrl+shift+b", "down", "ctrl+shift+u") // highlight b
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeCommand || m.Type == protocol.TypeKey {
			t.Fatalf("ctrl+shift+u for the shell tab a sent %+v from the tab bar", m)
		}
	}
	if h.m.mode != modeTabBar {
		t.Errorf("mode %v, want the tab bar still", h.m.mode)
	}

	h.press("esc")
	h.focusTab("b")
	h.press("ctrl+shift+b", "up", "ctrl+shift+u") // highlight a, focused b
	got := commands(h)
	if len(got) != 1 || got[0].Name != "tally.claude" || got[0].Tab != "b" {
		t.Fatalf("ctrl+shift+u with Claude tab b focused sent %+v", got)
	}
}

// A plugin's direct key that is also one of the tab bar's movement keys
// (ctrl+p) still moves the highlight in the tab bar.
func TestPluginDirectKeyLeavesTabBarMovementAlone(t *testing.T) {
	offScreen(t, "the tab bar")
	info := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{
			{ID: "tally.open", Title: "Tally: open", Plugin: "tally", PluginName: "Tally"},
		},
		Keys: []protocol.PluginKey{{Key: "ctrl+p", Command: "tally.open"}},
	}
	h := startTally(t, info)
	h.focusTab("a")
	h.press("ctrl+shift+b", "down", "down")
	before := h.m.barSel
	h.press("ctrl+p")
	if got := commands(h); len(got) != 0 {
		t.Fatalf("ctrl+p in the tab bar ran %+v, want it to move the highlight", got)
	}
	if h.m.mode != modeTabBar || h.m.barSel != before-1 {
		t.Errorf("after ctrl+p: mode %v, highlight %d, want the tab bar with highlight %d", h.m.mode, h.m.barSel, before-1)
	}
}
