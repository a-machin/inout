package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

var decisionsCommands = []protocol.PluginCommand{
	{ID: "decisions.open", Title: "Decisions: open", Plugin: "decisions", PluginName: "Decisions"},
}

func decisionsKeymap(t *testing.T, key string) keys.Keymap {
	t.Helper()
	km := keys.Resolve(testSettings(t))
	pk := []keys.PluginKey{{Key: key, Command: "decisions.open", Label: "open"}}
	return km.WithPlugins(pk, keys.PluginCommand{ID: "decisions.open", Label: "open", Plugin: "decisions"})
}

func TestPrefixPopupRows(t *testing.T) {
	rows := prefixPopupRows(decisionsKeymap(t, "prefix D"), decisionsCommands)
	c := func(k, l string) popupCell { return popupCell{k, l} }
	want := []popupRow{
		{Left: c("c", "new Claude"), Right: c("f", "forum")},
		{Left: c("space", "harness float"), Right: c("S", "main harness")},
		{Left: c("D", "decisions float"), Right: c("g", "what needs me")},
		{Left: c("1–9", "session"), Right: c("o", "switch project")},
		{Left: c(`\`, "floating space"), Right: c("N", "notifications")},
		{Dim: "x close · r rename · L reload · ? help"},
	}
	if len(rows) != len(want) {
		t.Fatalf("%d rows, want %d: %+v", len(rows), len(want), rows)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d: %+v, want %+v", i, rows[i], want[i])
		}
	}
}

// Settings can't move a key after the prefix today, so the remap is tested
// on the lookup the rows are built from.
func TestPrefixPopupRemapped(t *testing.T) {
	km := keys.Resolve(testSettings(t))
	lookup := func(moved map[keys.Action]string) func(keys.Action) string {
		return func(a keys.Action) string {
			if k, ok := moved[a]; ok {
				if k == "" {
					return ""
				}
				return km.Prefix() + " " + k
			}
			return km.PrefixKeyFor(a)
		}
	}
	rows := prefixPopupRowsFrom(km.Prefix(), lookup(map[keys.Action]string{keys.Forum: "F", keys.Notifications: ""}), "D", "")
	if got := rows[0].Right; got != (popupCell{"F", "forum"}) {
		t.Errorf("forum cell %+v", got)
	}
	last := rows[4]
	if last.Right != (popupCell{}) || last.Left.Key != `\` {
		t.Errorf("notifications cell isn't dropped: %+v", last)
	}
	// every cell of a row gone drops the row
	rows = prefixPopupRowsFrom(km.Prefix(), lookup(map[keys.Action]string{keys.Float: "", keys.Notifications: ""}), "D", "")
	if len(rows) != 5 {
		t.Errorf("%d rows, want 5 (the empty line dropped): %+v", len(rows), rows)
	}
}

func TestPrefixPopupNoDecisionsPlugin(t *testing.T) {
	for name, km := range map[string]keys.Keymap{"no plugin": keys.Resolve(testSettings(t)), "plugin without a prefix key": decisionsKeymap(t, "ctrl+shift+d")} {
		rows := prefixPopupRows(km, decisionsCommands)
		if rows[2].Left != (popupCell{}) || rows[2].Right.Key != "g" {
			t.Errorf("%s: row 3 is %+v", name, rows[2])
		}
	}
	// another plugin's prefix key isn't the decisions one
	km := decisionsKeymap(t, "prefix D")
	other := []protocol.PluginCommand{{ID: "decisions.open", Plugin: "tally"}}
	if rows := prefixPopupRows(km, other); rows[2].Left != (popupCell{}) {
		t.Errorf("another plugin's command took the D cell: %+v", rows[2])
	}
}

// The links built-in's key has its own line under S14's, from its manifest.
func TestPrefixPopupLinks(t *testing.T) {
	km := keys.Resolve(testSettings(t)).WithPlugins([]keys.PluginKey{{Key: "prefix l", Command: "links.show"}}, keys.PluginCommand{ID: "links.show", Label: "Links", Plugin: "links"})
	rows := prefixPopupRows(km, []protocol.PluginCommand{{ID: "links.show", Title: "Links", Plugin: "links"}})
	if got := rows[5]; got != (popupRow{Left: popupCell{"l", "links"}}) {
		t.Errorf("the line after S14's is %+v, want l links", got)
	}
	if rows[6].Dim == "" {
		t.Errorf("the dim line isn't last: %+v", rows)
	}
}

func TestLookPrefixPopup(t *testing.T) {
	h := shellHarness(t)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{
		Commands: decisionsCommands,
		Keys:     []protocol.PluginKey{{Key: "prefix D", Command: "decisions.open"}},
	}})
	h.press("ctrl+b")
	golden(t, h, "prefix-popup")
	plain := h.plain()
	for _, want := range []string{"PREFIX", "esc cancel", "decisions float", "x close · r rename · L reload · ? help"} {
		if !strings.Contains(plain, want) {
			t.Errorf("%q isn't on screen:\n%s", want, plain)
		}
	}
	x, y, _, ht := h.m.popupRect()
	wantCell(t, screenOfView(h), "the popup's corner", x, y, focusBorder, nil)
	if bar := h.m.shellLayout().Bar.Y; x != 0 || y+ht != bar {
		t.Errorf("the popup's bottom border is on row %d, want %d (x=%d)", y+ht-1, bar-1, x)
	}
	rows := strings.Split(plain, "\n")
	if got := strings.TrimSpace(rows[len(rows)-1]); !strings.HasPrefix(got, "prefix › waiting for a key") {
		t.Errorf("the bottom bar reads %q", got)
	}
}

func TestPrefixPopupFallsBackToOneColumn(t *testing.T) {
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	h := start(t, s, 30, 30, lookTabs)
	h.press("ctrl+b")
	x, y, w, ht := h.m.popupRect()
	if w > 30 || x != 0 || y < 0 {
		t.Fatalf("the popup doesn't fit: x=%d y=%d w=%d h=%d", x, y, w, ht)
	}
	plain := h.plain()
	for _, want := range []string{"new Claude", "forum", "notifications"} {
		if !strings.Contains(plain, want) {
			t.Errorf("%q is cut off:\n%s", want, plain)
		}
	}
	for _, l := range strings.Split(plain, "\n") {
		if strings.Contains(l, "new Claude") && strings.Contains(l, "forum") {
			t.Errorf("still two columns: %q", l)
		}
	}
}

// In a window too narrow for the dim line it goes on to more lines, broken
// between two keys, with nothing cut off.
func TestPrefixPopupWrapsTheDimLine(t *testing.T) {
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	for w, want := range map[int][]string{
		50: {"x close · r rename · L reload · ? help"},
		30: {"x close · r rename", "L reload · ? help"},
	} {
		h := start(t, s, w, 30, lookTabs)
		h.press("ctrl+b")
		x, y, pw, ht := h.m.popupRect()
		var got []string
		for _, l := range strings.Split(h.plain(), "\n")[y+1 : y+ht-1] {
			l = strings.TrimSpace(ansi.Cut(l, x+1, x+pw-1))
			if strings.Contains(l, " · ") {
				got = append(got, l)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%d wide: %q, want %q\n%s", w, got, want, h.plain())
		}
	}
}
