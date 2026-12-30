package app

import (
	"slices"
	"strings"
	"testing"
	"time"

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
	if f.Low = true; !has(f, "Closing questions · Off: token use is low") {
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
