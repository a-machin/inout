package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// hereOf is what the palette offers for where the user is, under its heading.
func hereOf(h *harness) (heading string, actions []keys.Action) {
	h.t.Helper()
	h.m.openPalette(false)
	defer h.m.CloseFloat()
	res := h.m.paletteResults()
	for _, l := range h.m.paletteList(res) {
		if strings.HasPrefix(l.header, "THIS ") {
			heading = l.header
		}
	}
	for _, it := range res {
		if it.here != "" {
			actions = append(actions, it.action)
		}
	}
	return heading, actions
}

// Before anything is typed, what can be done with the session is right under
// where the user was, with its keys. Enter still goes back.
func TestPaletteOpensOnWhatCanBeDoneHere(t *testing.T) {
	h := palWindow(t, "sd", "ab1c")
	visit(h, "2", "1")
	h.press("ctrl+alt+p")
	res := h.m.paletteResults()
	if at := h.m.palette.sel; !res[at].recent {
		t.Errorf("enter is on %+v", res[at])
	}
	var order []int
	for _, it := range res {
		order = append(order, it.group())
	}
	if order = slices.Compact(order); !slices.Equal(order[:3], []int{paletteRecent, paletteHere, paletteSessions}) {
		t.Errorf("the groups are %v", order)
	}
	rows := rowsOf(h)
	if at := indexOfRow(rows, "THIS SESSION"); at < 0 || !strings.Contains(rows[at+1], "Project changes") || !strings.Contains(rows[at+1], "^b V") {
		t.Errorf("no key beside what can be done:\n%s", strings.Join(rows, "\n"))
	}
	n := 0
	for _, it := range res {
		if it.kind == palAction && it.action == keys.CloseTab {
			n++
		}
	}
	if n != 1 {
		t.Errorf("Close tab is there %d times", n)
	}
	typeText(h, "close")
	if slices.ContainsFunc(h.m.paletteResults(), func(it palItem) bool { return it.here != "" }) {
		t.Error("it's still there once something is typed")
	}
}

func TestPaletteHereIsAboutWhatsOpen(t *testing.T) {
	for tab, want := range map[string]struct {
		heading string
		actions []keys.Action
	}{
		"ab1c":  {"THIS SESSION", []keys.Action{keys.Changes, keys.Timeline, keys.SplitPane, keys.RenameTab, keys.CloseTab}},
		"loose": {"THIS SHELL", []keys.Action{keys.CopyMode, keys.Rewind, keys.SplitPane, keys.RenameTab, keys.CloseTab}},
	} {
		project := "sd"
		if tab == "loose" {
			project = ""
		}
		h := palWindow(t, project, tab)
		h.m.SelectTab(tab)
		if heading, got := hereOf(h); heading != want.heading || !slices.Equal(got, want.actions) {
			t.Errorf("on %s it's %q %v, want %q %v", tab, heading, got, want.heading, want.actions)
		}
	}
}

// A harness and a forum are always there, so closing one isn't offered.
func TestPaletteHereOnWhatIsAlwaysThere(t *testing.T) {
	h := placesWindow(t, "a1")
	projects := slices.Clone(listProjects)
	projects[0].Main, projects[1].Main = "am", "bm"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: placeTabs(), Projects: projects, Project: "pa"})
	h.m.SelectTab("am")
	heading, got := hereOf(h)
	if heading != "THIS PROJECT" || len(got) < 4 {
		t.Errorf("on the harness it's %q %v", heading, got)
	}
	for _, a := range []keys.Action{keys.CloseTab, keys.RenameTab, keys.Harness} {
		if slices.Contains(got, a) {
			t.Errorf("on the harness it offers %q", a.Label())
		}
	}
}
