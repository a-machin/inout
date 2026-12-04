package app

import (
	"fmt"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// emojiPair finds two different emoji that prefer the same slot.
func emojiPair(t *testing.T) (string, string) {
	t.Helper()
	seen := map[int]string{}
	for r := rune(0x1F300); r < 0x1F9FF; r++ {
		e := string(r)
		if prev, ok := seen[symbolSlot(e)]; ok {
			return prev, e
		}
		seen[symbolSlot(e)] = e
	}
	t.Fatal("no clash found")
	return "", ""
}

func TestSymbolsClashGetsDifferentSymbols(t *testing.T) {
	a, b := emojiPair(t)
	tabs := []protocol.TabInfo{{ID: "1", Emoji: a}, {ID: "2", Emoji: b}}
	got := tabSymbols(tabs, theme.Default())
	if got["1"] == got["2"] || got["1"] == "" || got["2"] == "" {
		t.Fatalf("clashing tabs share a symbol: %q %q", got["1"], got["2"])
	}
}

func TestSymbolsAreStable(t *testing.T) {
	a, b := emojiPair(t)
	tabs := []protocol.TabInfo{{ID: "1", Emoji: a}, {ID: "2", Emoji: b}, {ID: "3", Emoji: "🦊"}}
	x, y := tabSymbols(tabs, theme.Default()), tabSymbols(tabs, theme.Default())
	for id := range x {
		if x[id] != y[id] {
			t.Fatalf("tab %s changed: %q then %q", id, x[id], y[id])
		}
	}
}

func TestSymbols64TabsAllDiffer(t *testing.T) {
	var tabs []protocol.TabInfo
	for i := 0; i < 64; i++ {
		tabs = append(tabs, protocol.TabInfo{ID: fmt.Sprint(i), Emoji: "🦊"}) // all prefer one slot
	}
	seen := map[string]bool{}
	for _, s := range tabSymbols(tabs, theme.Default()) {
		seen[s] = true
	}
	if len(seen) != 64 {
		t.Fatalf("got %d different symbols, want 64", len(seen))
	}
}

func TestSymbolsKeepWhenLaterTabsChange(t *testing.T) {
	tabs := []protocol.TabInfo{{ID: "1", Emoji: "🦊"}, {ID: "2", Emoji: "🦊"}}
	before := tabSymbols(tabs, theme.Default())
	after := tabSymbols(append(tabs, protocol.TabInfo{ID: "3", Emoji: "🦊"}), theme.Default())
	if before["1"] != after["1"] || before["2"] != after["2"] {
		t.Fatal("a later tab moved earlier tabs' symbols")
	}
}
