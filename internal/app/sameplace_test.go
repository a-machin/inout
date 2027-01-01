package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// The row has the other session's number, two at most, and none for one in
// another project.
func TestSameMarkNumbers(t *testing.T) {
	far := protocol.TabInfo{ID: "far", Name: "Recipe app", Kind: "claude", ProjectID: "q"}
	h := sessionWindow(t, "k", append(sessionTabs(), far))
	for _, c := range []struct {
		with []string
		want string
	}{
		{nil, ""},
		{[]string{"a"}, "≈1"},
		{[]string{"a", "f"}, "≈1,3"},
		{[]string{"a", "f", "z"}, "≈1,3+"},
		{[]string{"far"}, "≈"},
		{[]string{"far", "a"}, "≈1+"},
	} {
		tab := protocol.TabInfo{ID: "k", ProjectID: "p"}
		for _, id := range c.with {
			tab.SamePlace = append(tab.SamePlace, protocol.SamePlace{Tab: id, File: "a.go"})
		}
		if got := sameRight(h.m, tab); got != c.want {
			t.Errorf("with %v: %q, want %q", c.with, got, c.want)
		}
	}
}

// The mark is a warning, never purple.
func TestSameMarkColour(t *testing.T) {
	h := sessionWindow(t, "k", sessionTabs())
	if got := h.m.symbolColour("≈2", h.m.theme.Muted); got != h.m.theme.Running {
		t.Errorf("drawn in %v, want %v", got, h.m.theme.Running)
	}
}

func TestSameLines(t *testing.T) {
	place := func(name, fn string, more int) samePlace {
		return samePlace{name, protocol.SamePlace{File: "src/keys.go", Func: fn, More: more}}
	}
	for _, c := range []struct {
		name string
		same []samePlace
		want []string
	}{
		{"none", nil, nil},
		{"a function", []samePlace{place("2 Photo upload", "handleKey", 0)}, []string{"≈ Same function as 2 Photo upload", "  keys.go, handleKey"}},
		{"lines, and more files", []samePlace{place("Login page", "", 2)}, []string{"≈ Near the same lines as Login page", "  keys.go and 2 more files"}},
		{"more sessions", []samePlace{place("A", "", 0), place("B", "", 1), place("C", "", 0)},
			[]string{"≈ Near the same lines as A", "  keys.go", "≈ Near the same lines as B", "  keys.go and 1 more file", "  and 1 more session"}},
	} {
		var got []string
		for _, l := range sameLines(theme.Default(), c.same, false) {
			got = append(got, l.text())
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// On low the block says no session is told, and a click there opens Settings.
func TestSameLinesOnLowTokenUse(t *testing.T) {
	tabs := sessionTabs()
	tabs[3].SamePlace = []protocol.SamePlace{{Tab: "a", File: "pane/text.go", Func: "drawBox"}}
	tabs[3].SameUntold = true
	h := sessionWindow(t, "k", tabs)
	h.m.Focus(BlockSession)
	if got := sessionText(h); !strings.Contains(got, "text.go, drawBox\n  Off: token use is low") {
		t.Fatalf("the block:\n%s", got)
	}
	clickSession(h, "Off: token use")
	if !h.m.placeShowing() {
		t.Error("the click didn't open Settings")
	}
	if got := sameLines(theme.Default(), nil, true); len(got) != 0 {
		t.Errorf("with nothing in the same place: %v", got)
	}
}

// A session that has gone isn't named.
func TestSamePlaceWithAClosedSession(t *testing.T) {
	tabs := sessionTabs()
	tabs[3].SamePlace = []protocol.SamePlace{{Tab: "gone", File: "a.go"}}
	if got := sessionText(sessionWindow(t, "k", tabs)); strings.Contains(got, sameMark) {
		t.Errorf("the block names a closed session:\n%s", got)
	}
}

// In a short window it's one line, and none while the session asks something.
func TestSameLinesGiveWay(t *testing.T) {
	same := []samePlace{{"2 Photo upload", protocol.SamePlace{File: "src/keys.go", Func: "handleKey"}}}
	draw := func(tab protocol.TabInfo) string {
		var out []string
		for _, l := range blockLines(theme.Default(), sessionFacts{Tab: tab, Now: sessionNow, Same: same}, 40, 5) {
			out = append(out, l.text())
		}
		return strings.Join(out, "\n")
	}
	if got := draw(textBoxTab()); !strings.Contains(got, "≈ Same function") || strings.Contains(got, "keys.go") {
		t.Errorf("in 5 rows:\n%s", got)
	}
	asks := withTab(textBoxTab(), func(tab *protocol.TabInfo) { tab.State, tab.NeedsYou = "needs_you", "Drop the old box?" })
	if got := draw(asks); strings.Contains(got, sameMark) || !strings.Contains(got, "Drop the old box?") {
		t.Errorf("asking, in 5 rows:\n%s", got)
	}
}
