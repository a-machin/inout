package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// answeredTabs has a finished session with its closing answers.
func answeredTabs() []protocol.TabInfo {
	tabs := sessionTabs()
	i := slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == "k" })
	tabs[i].State, tabs[i].Since, tabs[i].Tool = "done", ago(50*time.Minute), ""
	tabs[i].Closing = &protocol.Closing{At: ago(4 * time.Minute), Answers: []string{"Pasting over 5 lines, and the box in a narrow pane", "esc closes the pane while the box is empty", ""}}
	return tabs
}

func TestClosingAnswersInTheBlock(t *testing.T) {
	golden(t, sessionWindowSize(t, 200, 50, "k", answeredTabs()), "session-closing")
	tab := func(c protocol.Closing) sessionFacts {
		return sessionFacts{Tab: withTab(textBoxTab(), func(t *protocol.TabInfo) { t.State, t.Closing = "done", &c }), Now: sessionNow}
	}
	has := func(f sessionFacts, want string) bool {
		return strings.Contains(strings.Join(lineTexts(f, 60), "\n"), want)
	}
	if f := tab(protocol.Closing{Answers: []string{"All of it, whole"}}); !has(f, "Closing answers: All of it, whole") {
		t.Errorf("%q", lineTexts(f, 60))
	}
	if f := tab(protocol.Closing{Asking: true}); !has(f, "Answering closing questions") {
		t.Errorf("%q", lineTexts(f, 60))
	}
	f := tab(protocol.Closing{Worked: true})
	if has(f, "Closing questions") {
		t.Errorf("says something with nothing to say: %q", lineTexts(f, 60))
	}
	if f.Low = true; !has(f, "Closing questions off: token use is low") {
		t.Errorf("%q", lineTexts(f, 60))
	}
}

// What the session asks is never pushed out by them.
func TestClosingLinesGiveWay(t *testing.T) {
	f := sessionFacts{Now: sessionNow, Tab: withTab(textBoxTab(), func(t *protocol.TabInfo) {
		t.State, t.Closing = "done", &protocol.Closing{Answers: []string{"One", "Two", "Three"}}
	})}
	rows := func(h int) string {
		var out []string
		for _, l := range blockLines(theme.Default(), f, 40, h) {
			out = append(out, l.text())
		}
		return strings.Join(out, "\n")
	}
	if got := rows(9); strings.Contains(got, "Not tested") || !strings.Contains(got, "3 closing answers") {
		t.Errorf("a short block has more than a row of them:\n%s", got)
	}
	f.Tab.State, f.Tab.NeedsYou = "needs_you", "Drop the old box?"
	for _, h := range []int{5, 10, 18} {
		if got := rows(h); strings.Contains(got, "losing") || strings.Contains(got, "Not tested") || !strings.Contains(got, "Drop the old box?") {
			t.Errorf("%d rows:\n%s", h, got)
		}
	}
}

// The window says what closing waits for until it's over, whatever is typed, and
// esc closes at once.
func TestClosingHeld(t *testing.T) {
	h := sessionWindowSize(t, 200, 50, "k", answeredTabs())
	const line = "Waiting for Login page's closing answers, up to a minute"
	h.server(protocol.Message{Type: protocol.TypeClosingHold, Text: line})
	if !strings.Contains(h.plain(), line+" · esc closes now") {
		t.Fatalf("it doesn't say so:\n%s", h.plain())
	}
	h.press("a", "esc") // the esc is for the program typed into
	h.srv.none(t, protocol.TypeClosingHold)
	if out := h.plain(); !strings.Contains(out, line) || strings.Contains(out, "esc closes now") {
		t.Fatalf("once something is typed:\n%s", out)
	}
	h.server(protocol.Message{Type: protocol.TypeClosingHold})
	h.server(protocol.Message{Type: protocol.TypeClosingHold, Text: line})
	h.m.do(keys.Help)
	h.press("esc") // the esc is the help's
	h.srv.none(t, protocol.TypeClosingHold)
	h.server(protocol.Message{Type: protocol.TypeClosingHold})
	h.server(protocol.Message{Type: protocol.TypeClosingHold, Text: line})
	h.press("esc")
	h.srv.last(t, protocol.TypeClosingHold)
	if strings.Contains(h.plain(), line) {
		t.Error("it still says so after esc")
	}
	h.server(protocol.Message{Type: protocol.TypeClosingHold, Text: line})
	h.server(protocol.Message{Type: protocol.TypeClosingHold})
	if strings.Contains(h.plain(), line) {
		t.Error("it still says so once it's over")
	}
}

func TestTheBlockSaysItCloses(t *testing.T) {
	f := sessionFacts{Now: sessionNow, Tab: withTab(textBoxTab(), func(t *protocol.TabInfo) {
		t.State, t.Closing = "done", &protocol.Closing{Asking: true, Ends: true}
	})}
	if got := strings.Join(lineTexts(f, 60), "\n"); !strings.Contains(got, "Closes once it has answered") {
		t.Errorf("%q", got)
	}
}
