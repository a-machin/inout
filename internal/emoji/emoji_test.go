package emoji

import (
	"math/rand"
	"os"
	"regexp"
	"testing"
)

func rng() *rand.Rand { return rand.New(rand.NewSource(1)) }

func TestSetMatchesFloatterm(t *testing.T) {
	data, err := os.ReadFile(os.ExpandEnv("$HOME/.config/nvim/lua/floatterm/emoji.lua"))
	if err != nil {
		t.Skip("the floatterm's emoji.lua isn't here")
	}
	text := string(data)
	start := regexp.MustCompile(`M\.SET = \{`).FindStringIndex(text)
	end := regexp.MustCompile(`M\.SHAPES`).FindStringIndex(text)
	var want []string
	for _, m := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(text[start[1]:end[0]], -1) {
		want = append(want, m[1])
	}
	if len(want) != len(Set) {
		t.Fatalf("Set has %d emoji, the floatterm's has %d", len(Set), len(want))
	}
	for i := range want {
		if Set[i] != want[i] {
			t.Fatalf("Set[%d] = %q, floatterm has %q", i, Set[i], want[i])
		}
	}
}

func TestPickAvoidsUsed(t *testing.T) {
	used := map[string]bool{}
	for _, e := range Set[1:] {
		used[e] = true
	}
	for range 20 {
		if got := Pick(used, rng()); got != Set[0] {
			t.Fatalf("Pick = %q, want the only free one %q", got, Set[0])
		}
	}
}

func TestPickAllUsed(t *testing.T) {
	used := map[string]bool{}
	for _, e := range Set {
		used[e] = true
	}
	got := Pick(used, rng())
	found := false
	for _, e := range Set {
		found = found || e == got
	}
	if !found {
		t.Fatalf("Pick = %q, not in Set", got)
	}
}

func TestDedupeKeepsFirst(t *testing.T) {
	in := []string{Set[0], Set[0], "", "x", Set[1], Set[0]}
	out := Dedupe(in, rng())
	if out[0] != Set[0] || out[4] != Set[1] {
		t.Fatalf("kept ones changed: %v", out)
	}
	seen := map[string]bool{}
	for _, e := range out {
		if seen[e] || !inSet[e] {
			t.Fatalf("not unique or not in Set: %v", out)
		}
		seen[e] = true
	}
}

func TestPickForSymbolGivesDistinctSlots(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	used := map[string]bool{}
	slots := map[int]bool{}
	for i := 0; i < 20; i++ {
		e := PickForSymbol(used, r)
		if slots[Slot(e)] {
			t.Fatalf("tab %d got %q, whose slot %d is already used", i, e, Slot(e))
		}
		slots[Slot(e)] = true
		used[e] = true
	}
}
