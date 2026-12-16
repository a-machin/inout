package boardview

import (
	"regexp"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
)

// hintText is the hints m sends, as the bottom bar writes them.
func hintText(m *Model) string {
	var out []string
	for _, h := range m.Hints() {
		out = append(out, h.Key+" "+h.Label)
	}
	return strings.Join(out, " · ")
}

// Each state of the board sends the keys that work in it, which aren't drawn
// in the board itself, with no line left empty for them.
func TestHints(t *testing.T) {
	const list = "a add · e edit · s send to main · d delete · / search · H/L move"
	for _, tt := range []struct {
		name   string
		keys   []string
		want   string
		bottom string // the last line, "" for the rule
	}{
		{"the list", nil, list, ""},
		{"a column with no cards", []string{"/", "Retry", "enter", "l"}, "a add · / search · esc clear search", "/ Retry"},
		{"a new card", []string{"a"}, "⏎ add · esc cancel", "new card › ▏"},
		{"an edit", []string{"e"}, "⏎ save · esc cancel", "edit b14 › Retry on socket close▏"},
		{"typing a search", []string{"/", "sock"}, "⏎ done · esc clear search", "/ sock▏"},
		{"a search", []string{"/", "sock", "enter"}, list + " · esc clear search", "/ sock"},
		{"the delete question", []string{"d"}, "y delete · n keep", "delete b14? y/n"},
		{"a question answered", []string{"d", "n"}, list, ""},
		{"a status", []string{"t"}, list, "You're on b14."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := view(t, &fakeServer{cards: sample()}, 120, 30)
			press(m, tt.keys...)
			if got := hintText(m); got != tt.want {
				t.Errorf("hints %q, want %q", got, tt.want)
			}
			got := bottomLine(m)
			if tt.bottom == "" && !isRule(got) || tt.bottom != "" && got != tt.bottom {
				t.Errorf("the last line is %q, want %q", got, tt.bottom)
			}
			drawsNoHint(t, m)
		})
	}

	empty := view(t, &fakeServer{}, 120, 30)
	if got := hintText(empty); got != "a add · / search" {
		t.Errorf("with no cards %q", got)
	}
	if !strings.Contains(plain(empty), "no cards yet") {
		t.Errorf("an empty board doesn't say so:\n%s", plain(empty))
	}
	drawsNoHint(t, empty)
}

// drawsNoHint fails t when the board draws a hint it sends, or any other way
// of saying what enter or esc does.
func drawsNoHint(t *testing.T, m *Model) {
	t.Helper()
	text := strings.Join(strings.Fields(plain(m)), " ")
	for _, h := range m.Hints() {
		verb, _, _ := strings.Cut(h.Label, " ")
		if found := regexp.MustCompile(`(^|\W)` + regexp.QuoteMeta(h.Key) + ` (to )?` + verb).FindString(text); found != "" {
			t.Errorf("it draws %q, which is the bar's", found)
		}
	}
	if found := regexp.MustCompile(`⏎|\besc\b|\benter\b`).FindString(text); found != "" {
		t.Errorf("it draws %q, which is the bar's", found)
	}
}

// A click on a hint presses a key that does what the hint says, and the
// hints fit what the server takes.
func TestHintsPress(t *testing.T) {
	for _, state := range [][]string{nil, {"a"}, {"e"}, {"/", "sock"}, {"/", "sock", "enter"}, {"d"}} {
		m := view(t, &fakeServer{cards: sample()}, 120, 30)
		press(m, state...)
		if n := len(m.Hints()); n > 8 {
			t.Errorf("%v: %d hints, and the server takes 8", state, n)
		}
		for _, h := range m.Hints() {
			if len([]rune(h.Key)) > 20 || len([]rune(h.Label)) > 20 {
				t.Errorf("%v: %q is too long for the server", state, h)
			}
			if h.Press == "" {
				if h.Key != "H/L" {
					t.Errorf("%v: %q can't be clicked", state, h)
				}
				continue
			}
			if !keys.ValidName(h.Press) {
				t.Errorf("%v: %q isn't a key", state, h.Press)
			}
			m := view(t, &fakeServer{cards: sample()}, 120, 30)
			press(m, state...)
			was := plain(m)
			if press(m, h.Press); plain(m) == was {
				t.Errorf("%v: %s does nothing", state, h.Press)
			}
		}
	}
}
