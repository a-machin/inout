package app

import (
	"math/rand"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/unseen"
)

// Text given back as it is, is what cleaning it would have given.
func TestCleaningPlainTextChangesNothing(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	parts := []string{"words", " ", "  ", "日本", "🦢", "👨‍👩‍👧", "é", "\u00a0", "\u3000", "…", "\ufffd", "\u200d",
		"\n", "\r", "\t", "\x00", "\x7f", "\u0085", "\u009b1m", "\x1b[31m", "\x1b]0;t\x07", "\xff", "\u200b", "\u202e", "\u2028", strings.Repeat("long ", 30)}
	plain := 0
	for range 20000 {
		n := len(parts)
		if r.Intn(2) == 0 {
			n = 12 // only what needs no cleaning
		}
		var b strings.Builder
		for range r.Intn(6) {
			b.WriteString(parts[r.Intn(n)])
		}
		s := b.String()
		if isPlain(s) {
			plain++
		}
		out, n := noneHidden(s)
		if got, want := cleanLine(s), claude.OneLine(out)+unseen.Note(n); got != want {
			t.Fatalf("cleanLine(%q) = %q, want %q", s, got, want)
		}
		if got, want := cleanWhole(s), claude.OneLineWhole(out)+unseen.Note(n); got != want {
			t.Fatalf("cleanWhole(%q) = %q, want %q", s, got, want)
		}
	}
	if plain < 1000 {
		t.Fatalf("only %d were plain", plain)
	}
}

// Every tab's name is cleaned at each drawing of the columns.
func TestCleaningPlainTextCopiesNothing(t *testing.T) {
	for _, s := range []string{"Session 4 with a name", " 🦢 日本 "} {
		if n := testing.AllocsPerRun(100, func() { cleanLine(s) }); n > 0 {
			t.Errorf("cleaning %q makes %.0f allocations", s, n)
		}
	}
}

func TestOnBackground(t *testing.T) {
	bg := lipgloss.Color("#010203")
	const set = "\x1b[48;2;1;2;3m"
	row := "a\x1b[31mb\x1b[mc\x1b[0md\x1b[10me"
	if got, want := onBackground(row, bg), set+"a\x1b[31mb\x1b[m"+set+"c\x1b[0m"+set+"d\x1b[10me\x1b[m"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if n := testing.AllocsPerRun(100, func() { onBackground(row, bg) }); n > 8 {
		t.Fatalf("%.0f allocations for one row", n)
	}
}
