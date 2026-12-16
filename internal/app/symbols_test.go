package app

import (
	"fmt"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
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

// A tab whose preferred symbol is taken gets another, and a later tab never
// moves an earlier one's.
func TestSymbolsClashGetsDifferentSymbols(t *testing.T) {
	a, b := emojiPair(t)
	tabs := []protocol.TabInfo{{ID: "1", Emoji: a}, {ID: "2", Emoji: b}}
	got := symbolSlots(tabs)
	if len(got) != 2 || got["1"] == got["2"] {
		t.Fatalf("clashing tabs share a symbol: %v", got)
	}
	after := symbolSlots(append(tabs, protocol.TabInfo{ID: "3", Emoji: a}))
	if got["1"] != after["1"] || got["2"] != after["2"] {
		t.Fatalf("a later tab moved earlier tabs' symbols: %v then %v", got, after)
	}
}

func TestSymbols64TabsAllDiffer(t *testing.T) {
	var tabs []protocol.TabInfo
	for i := range 64 {
		tabs = append(tabs, protocol.TabInfo{ID: fmt.Sprint(i), Emoji: "🦊"}) // all prefer one slot
	}
	slots := symbolSlots(tabs)
	seen := map[string]bool{}
	for id := range slots {
		shape, slot := symbolFor(slots, id, "🦊")
		seen[fmt.Sprint(shape, slot/8)] = true // a shape in a colour
	}
	if len(seen) != 64 {
		t.Fatalf("got %d different symbols, want 64", len(seen))
	}
}
