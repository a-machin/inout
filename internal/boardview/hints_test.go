package boardview

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/tabprog"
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
	const list = "⏎ open · a add · e edit · s send to main · H/L move · / search"
	for _, tt := range []struct {
		name   string
		keys   []string
		want   string
		bottom string // the last line, "" for the rule
	}{
		{"the list", nil, list, ""},
		{"a column with no cards", []string{"/", "Retry", "enter", "l"}, "a add · / search · esc clear search", "/ Retry"},
		{"a new card", []string{"a"}, "⏎ add · tab notes · ^c throw away · esc back", ""},
		{"a new card with text", []string{"a", "x"}, "⏎ add · tab notes · ^c throw away · esc keep as draft", ""},
		{"a draft", []string{"a", "x", "esc"}, strings.Replace(list, "a add", "a go on with draft", 1), "draft › x"},
		{"an edit", []string{"e"}, "⏎ save · tab notes · ^c throw away · esc save and go back", ""},
		{"an edit's notes", []string{"e", "tab"}, "^s save · tab title · ^c throw away · esc save and go back", ""},
		{"throwing it away", []string{"e", "!", "ctrl+c"}, "y throw away · n go on typing", "throw away what you've typed? y/n"},
		{"an open card", []string{"enter"}, "e edit · H/L move · s send to main · t put me on it · d delete · ←/→ next card · esc back", ""},
		{"typing a search", []string{"/", "sock"}, "⏎ done · esc clear search", "/ sock▏"},
		{"a search", []string{"/", "sock", "enter"}, list + " · esc clear search", "/ sock"},
		{"the delete question", []string{"d"}, "y delete · n keep it", "delete b14? y/n"},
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
	if !strings.Contains(plain(empty), "No cards yet. Make one with a.") {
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
	if found := regexp.MustCompile(`⏎|\besc\b|\benter\b`).FindString(strings.Replace(text, "esc ×", "", 1)); found != "" {
		t.Errorf("it draws %q, which is the bar's", found)
	}
}

// A click on a hint presses a key that does what the hint says, and the
// hints fit what the server takes.
func TestHintsPress(t *testing.T) {
	for _, tt := range []struct {
		name  string
		state []string
		does  map[string]func(*Model, *fakeServer) bool // each hint, and whether it did it
	}{
		{"the list", nil, map[string]func(*Model, *fakeServer) bool{
			"⏎":   func(m *Model, _ *fakeServer) bool { return m.reading == "b14" },
			"a":   func(m *Model, _ *fakeServer) bool { return m.edit != nil && m.edit.ref == "" },
			"e":   func(m *Model, _ *fakeServer) bool { return m.edit != nil && m.edit.ref == "b14" },
			"s":   func(_ *Model, srv *fakeServer) bool { return srv.last() == "Send(b14)" },
			"/":   func(m *Model, _ *fakeServer) bool { return m.box != nil },
			"H/L": nil, // two keys, so a click does nothing
		}},
		{"a new card", []string{"a", "Try it"}, map[string]func(*Model, *fakeServer) bool{
			"⏎":   func(m *Model, srv *fakeServer) bool { return m.edit == nil && srv.last() == "Add(Try it||todo)" },
			"tab": func(m *Model, _ *fakeServer) bool { return m.edit.inNotes },
			"^c":  func(m *Model, _ *fakeServer) bool { return m.discard },
			"esc": func(m *Model, srv *fakeServer) bool {
				return m.edit == nil && len(srv.calls) == 0 && m.draftLine() == "draft › Try it"
			},
		}},
		{"an edit", []string{"e", "!"}, map[string]func(*Model, *fakeServer) bool{
			"⏎": func(m *Model, srv *fakeServer) bool {
				return m.edit == nil && srv.last() == "Update(b14 title=Retry on socket close!)"
			},
			"tab": nil, "^c": nil, // as for a new card
			"esc": func(m *Model, srv *fakeServer) bool {
				return m.edit == nil && srv.last() == "Update(b14 title=Retry on socket close!)"
			},
		}},
		{"an open card", []string{"enter"}, map[string]func(*Model, *fakeServer) bool{
			"e":   func(m *Model, _ *fakeServer) bool { return m.edit != nil && m.edit.ref == "b14" },
			"s":   func(_ *Model, srv *fakeServer) bool { return srv.last() == "Send(b14)" },
			"t":   func(_ *Model, srv *fakeServer) bool { return srv.last() == "Update(b14 take=true)" },
			"d":   func(m *Model, _ *fakeServer) bool { return m.confirm == "b14" },
			"esc": func(m *Model, _ *fakeServer) bool { return m.reading == "" },
			"H/L": nil, "←/→": nil,
		}},
		{"typing a search", []string{"/", "sock"}, map[string]func(*Model, *fakeServer) bool{
			"⏎":   func(m *Model, _ *fakeServer) bool { return m.box == nil && m.filter == "sock" },
			"esc": func(m *Model, _ *fakeServer) bool { return m.box == nil && m.filter == "" },
		}},
		{"a search", []string{"/", "sock", "enter"}, map[string]func(*Model, *fakeServer) bool{
			"⏎": nil, "a": nil, "e": nil, "s": nil, "/": nil, "H/L": nil, // as in the list
			"esc": func(m *Model, _ *fakeServer) bool { return m.filter == "" },
		}},
		{"the delete question", []string{"d"}, map[string]func(*Model, *fakeServer) bool{
			"y": func(m *Model, srv *fakeServer) bool { return m.confirm == "" && srv.last() == "Delete(b14)" },
			"n": func(m *Model, srv *fakeServer) bool { return m.confirm == "" && len(srv.calls) == 0 },
		}},
	} {
		open := func() (*Model, *fakeServer) {
			srv := &fakeServer{cards: sample()}
			m := view(t, srv, 120, 30)
			press(m, tt.state...)
			return m, srv
		}
		m, _ := open()
		hints := m.Hints()
		if len(hints) > 8 || len(hints) != len(tt.does) {
			t.Errorf("%s: %d hints, want %d, and the server takes 8", tt.name, len(hints), len(tt.does))
		}
		for _, h := range hints {
			did, ok := tt.does[h.Key]
			if !ok {
				t.Errorf("%s: nothing says what %q does", tt.name, h)
			}
			if len([]rune(h.Key)) > 20 || len([]rune(h.Label)) > 20 {
				t.Errorf("%s: %q is too long for the server", tt.name, h)
			}
			if (h.Press == "") != (h.Key == "H/L" || h.Key == "←/→") || h.Press != "" && !keys.ValidName(h.Press) {
				t.Errorf("%s: %q presses %q", tt.name, h.Key, h.Press)
			}
			if did == nil {
				continue
			}
			m, srv := open()
			if press(m, h.Press); !did(m, srv) {
				t.Errorf("%s: %s %s didn't: box %v, question %q, search %q, calls %q", tt.name, h.Key, h.Label, m.typing(), m.confirm, m.filter, srv.calls)
			}
		}
	}
}

// A read or a change the server didn't answer says so to WithHints, which
// then sends the hints again.
func TestFailedCallsAreAnswers(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	change := func() tea.Cmd {
		return m.call("", func() (string, error) { _, err := m.srv.Send("b14"); return "", err })
	}
	for _, fail := range []error{nil, errors.New("no server")} {
		srv.listErr, srv.sendErr = fail, fail
		for name, cmd := range map[string]tea.Cmd{"a read": m.read(), "a read after a change": m.reread(), "a change": change()} {
			if a, ok := cmd().(tabprog.Answer); !ok || a.Failed() != (fail != nil) {
				t.Errorf("%s with the error %v: an answer %v", name, fail, ok)
			}
		}
	}
}
