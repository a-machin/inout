package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// filterInfo is plugin x's list x.links, which typing filters, with the
// groups URLs and Files and ctrl+p (kept open) for pin.
var filterInfo = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{{ID: "x.links", Title: "Links", List: "x.links", Plugin: "x", PluginName: "X"}},
	Keys:     []protocol.PluginKey{{Key: "prefix O", Command: "x.links"}},
	Lists: []protocol.PluginList{{ID: "x.links", Title: "Links", Empty: "No links yet", MarkKey: "ctrl+p", Filter: true,
		Groups: []protocol.PluginListGroup{{ID: "urls", Label: "URLs"}, {ID: "files", Label: "Files"}},
		Keys:   []protocol.PluginListKey{{Key: "ctrl+p", Label: "pin", Stay: true}}}},
}

var filterRows = []protocol.ListRow{
	{ID: "l1", Text: "github.com/x/y/pull/41", Group: "urls", Mark: "📌"},
	{ID: "l2", Text: "internal/app/view.go:12", Group: "files", Mark: "📌"},
	{ID: "l3", Text: "claude.ai/artifact/abc", Group: "urls", Mark: "📌"},
	{ID: "l4", Text: "docs/plugins.md", Group: "files", Mark: "📌"},
}

// filterHarness is a window on tab a with x.links open on filterRows.
func filterHarness(t *testing.T) *harness {
	t.Helper()
	h := startTally(t, filterInfo)
	h.focusTab("a")
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.links", ListRows: filterRows})
	openPicker(t, h)
	h.srv.take()
	return h
}

// shownIDs is the ids of the rows the open list shows.
func shownIDs(h *harness) string {
	var ids []string
	for _, r := range h.m.visibleRows(h.m.plist.id) {
		ids = append(ids, r.ID)
	}
	return strings.Join(ids, " ")
}

func TestPluginListTypingNarrows(t *testing.T) {
	h := filterHarness(t)
	h.press("down", "down") // the highlight goes back to the top match
	// j and k type, even with vim on, and the match ignores case.
	h.press("I", "n")
	if got := shownIDs(h); got != "l2 l4" {
		t.Fatalf("after typing In: %q", got)
	}
	if h.m.plist.sel != 0 {
		t.Fatalf("highlight on row %d after typing", h.m.plist.sel)
	}
	if !strings.Contains(h.plain(), "Links › In") {
		t.Fatalf("no filter in the title:\n%s", h.plain())
	}
	if strings.Contains(h.plain(), "claude.ai") {
		t.Fatalf("a row that doesn't match still shows:\n%s", h.plain())
	}
	h.press("t")
	if got := shownIDs(h); got != "l2" {
		t.Fatalf("after typing Int: %q", got)
	}
	// Nothing went to the plugin while typing.
	if got := chosen(h); len(got) != 0 {
		t.Fatalf("typing sent %+v", got)
	}
	// Enter opens the match.
	h.press("enter")
	if got := chosen(h); len(got) != 1 || got[0].Row != "l2" || got[0].ListKey != "enter" {
		t.Fatalf("enter sent %+v", got)
	}
}

func TestPluginListBackspaceWidens(t *testing.T) {
	h := filterHarness(t)
	h.press("i", "n", "t")
	h.press("backspace")
	if got := shownIDs(h); got != "l2 l4" {
		t.Fatalf("after backspace: %q", got)
	}
	h.press("backspace", "backspace")
	if got := shownIDs(h); got != "l1 l2 l3 l4" {
		t.Fatalf("with the filter empty: %q", got)
	}
	// A backspace on an empty filter does nothing, and doesn't close.
	h.press("backspace")
	if h.m.mode != modePluginList {
		t.Fatalf("backspace on an empty filter left mode %v", h.m.mode)
	}
}

func TestPluginListGroupsCycle(t *testing.T) {
	h := filterHarness(t)
	if !strings.Contains(h.plain(), "[All]") || !strings.Contains(h.plain(), "URLs") || !strings.Contains(h.plain(), "Files") {
		t.Fatalf("no groups in the box's edge:\n%s", h.plain())
	}
	for _, step := range []struct {
		key, want, label string
	}{
		{"tab", "l1 l3", "[URLs]"},
		{"tab", "l2 l4", "[Files]"},
		{"tab", "l1 l2 l3 l4", "[All]"},
		{"shift+tab", "l2 l4", "[Files]"},
	} {
		h.press(step.key)
		if got := shownIDs(h); got != step.want {
			t.Fatalf("%s: shows %q, want %q", step.key, got, step.want)
		}
		if !strings.Contains(h.plain(), step.label) {
			t.Fatalf("%s: no %s in\n%s", step.key, step.label, h.plain())
		}
	}
	// The group and the filter both apply.
	h.press("d", "o", "c")
	if got := shownIDs(h); got != "l4" {
		t.Fatalf("Files and doc: %q", got)
	}
}

func TestPluginListNoMatches(t *testing.T) {
	h := filterHarness(t)
	h.press("z", "z")
	if got := shownIDs(h); got != "" {
		t.Fatalf("zz shows %q", got)
	}
	if !strings.Contains(h.plain(), `Nothing matches "zz"`) {
		t.Fatalf("no empty-state line:\n%s", h.plain())
	}
	if strings.Contains(h.plain(), "No links yet") {
		t.Fatalf("the list's own empty line shows for no matches:\n%s", h.plain())
	}
	h.press("tab")
	if !strings.Contains(h.plain(), `Nothing matches "zz" in URLs`) {
		t.Fatalf("no group in the empty-state line:\n%s", h.plain())
	}
	// Enter with nothing showing sends nothing.
	h.press("enter")
	if got := chosen(h); len(got) != 0 {
		t.Fatalf("enter on no rows sent %+v", got)
	}
}

func TestPluginListEmptyGroup(t *testing.T) {
	h := startTally(t, filterInfo)
	h.focusTab("a")
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.links", ListRows: filterRows[:1]})
	openPicker(t, h)
	h.press("tab", "tab")
	if !strings.Contains(h.plain(), "Nothing in Files") {
		t.Fatalf("no empty-state line for the group:\n%s", h.plain())
	}
}

func TestPluginListEscClearsThenCloses(t *testing.T) {
	h := filterHarness(t)
	h.press("p", "u")
	h.press("esc")
	if h.m.mode != modePluginList || shownIDs(h) != "l1 l2 l3 l4" {
		t.Fatalf("first esc: mode %v, rows %q", h.m.mode, shownIDs(h))
	}
	h.press("esc")
	if h.m.mode != modeTab || h.m.plist != nil {
		t.Fatalf("second esc left mode %v", h.m.mode)
	}
	// It opens again with no filter and on All.
	openPicker(t, h)
	if got := shownIDs(h); got != "l1 l2 l3 l4" {
		t.Fatalf("reopened on %q", got)
	}
}

func TestPluginListFilteredKeysAndClicks(t *testing.T) {
	h := filterHarness(t)
	h.press("tab") // URLs: l1, l3
	h.press("down", "ctrl+p")
	if got := chosen(h); len(got) != 1 || got[0].Row != "l3" || got[0].ListKey != "ctrl+p" {
		t.Fatalf("ctrl+p sent %+v", got)
	}
	// A click on the second row shown is l3, not the unfiltered l2.
	x, y := at(t, h, "claude.ai/artifact")
	h.clicked(x+2, y)
	if got := chosen(h); len(got) != 1 || got[0].Row != "l3" || got[0].ListKey != "enter" {
		t.Fatalf("the click sent %+v", got)
	}
	// And a click on its pin pins it.
	openPicker(t, h)
	h.press("tab")
	h.srv.take()
	mx, my := markAt(t, h, "claude.ai/artifact", "📌")
	h.clicked(mx, my)
	if got := chosen(h); len(got) != 1 || got[0].Row != "l3" || got[0].ListKey != "ctrl+p" {
		t.Fatalf("the pin click sent %+v", got)
	}
}

func TestPluginListRowsArriveWhileFiltered(t *testing.T) {
	h := filterHarness(t)
	h.press("v", "i", "e", "w")
	rows := append([]protocol.ListRow{{ID: "l0", Text: "internal/app/view_test.go", Group: "files"}}, filterRows...)
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.links", ListRows: rows})
	if got := shownIDs(h); got != "l0 l2" {
		t.Fatalf("after new rows: %q", got)
	}
	if h.m.plist.sel != 0 {
		t.Fatalf("highlight on %d", h.m.plist.sel)
	}
}

// A list without filter or groups keeps its letter keys, vim's moves and
// its look.
func TestPluginListWithoutFilterUnchanged(t *testing.T) {
	h := listHarness(t, pickerRows(3))
	openPicker(t, h)
	if strings.Contains(h.plain(), "[All]") || strings.Contains(h.plain(), "Notes ›") {
		t.Fatalf("an unfiltered list draws filter furniture:\n%s", h.plain())
	}
	h.press("j", "d")
	if got := chosen(h); len(got) != 1 || got[0].Row != "r2" || got[0].ListKey != "d" {
		t.Fatalf("j then d sent %+v", got)
	}
	h.press("esc")
	if h.m.mode != modeTab {
		t.Fatalf("esc left mode %v", h.m.mode)
	}
}

// hintLabels is the bottom bar's buttons while the list shows, as
// "key label".
func hintLabels(h *harness) string {
	var out []string
	for _, x := range h.m.pluginListHints() {
		out = append(out, x.Key+" "+x.Label)
	}
	return strings.Join(out, " · ")
}

func TestPluginListFilterHints(t *testing.T) {
	h := filterHarness(t)
	if got := hintLabels(h); got != "⏎ open · ^p pin · ⇥ URLs · ↑/↓ move · esc close" {
		t.Fatalf("hints %q", got)
	}
	// With something typed Esc clears it, and with nothing matching Tab
	// still goes to the next group.
	h.press("z", "z")
	if got := hintLabels(h); got != "⇥ URLs · esc clear" {
		t.Fatalf("hints with no matches %q", got)
	}
}

// The plugin's manifest changing while the list shows: fewer groups, or
// filter turned on or off, doesn't crash the window.
func TestPluginListManifestChangesWhileOpen(t *testing.T) {
	h := filterHarness(t)
	h.press("tab", "tab", "d") // Files, "d" typed
	fewer := *filterInfo
	fewer.Lists = []protocol.PluginList{filterInfo.Lists[0]}
	fewer.Lists[0].Groups = fewer.Lists[0].Groups[:1]
	fewer.Lists[0].Filter = false
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &fewer})
	_ = h.plain()
	_ = h.m.pluginListHints()
	if got := shownIDs(h); got != "l1 l2 l3 l4" {
		t.Fatalf("after the change: %q", got)
	}
	if strings.Contains(h.plain(), "Links ›") || !strings.Contains(h.plain(), "[All]") {
		t.Fatalf("drawn as before the change:\n%s", h.plain())
	}
	// And back on: typing filters.
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: filterInfo})
	_ = h.m.pluginListHints()
	h.press("v", "i", "e", "w")
	if got := shownIDs(h); got != "l2" {
		t.Fatalf("filter turned on while open: %q", got)
	}
}

func TestPluginListPasteFilters(t *testing.T) {
	h := filterHarness(t)
	h.update(tea.PasteMsg{Content: "view.go\n"})
	if got := shownIDs(h); got != "l2" || h.m.mode != modePluginList {
		t.Fatalf("after pasting: %q, mode %v", got, h.m.mode)
	}
	// A list that doesn't filter still drops a paste.
	h2 := listHarness(t, pickerRows(3))
	openPicker(t, h2)
	h2.update(tea.PasteMsg{Content: "row 2"})
	if got := len(h2.m.visibleRows("x.picker")); got != 3 || h2.m.mode != modePluginList {
		t.Fatalf("an unfiltered list after a paste: %d rows, mode %v", got, h2.m.mode)
	}
}
