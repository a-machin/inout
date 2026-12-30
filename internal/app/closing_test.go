package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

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
	if f.Low = true; has(f, "Closing questions") {
		t.Errorf("says they're off when they were never turned on: %q", lineTexts(f, 60))
	}
	if f.AsksClosing = true; !has(f, "Closing questions off: token use is low") {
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
	h.m.Update(tea.PasteMsg{Content: "half a line"})
	h.press("esc") // the esc is for what was pasted into
	h.srv.none(t, protocol.TypeClosingHold)
	h.server(protocol.Message{Type: protocol.TypeClosingHold})
	h.server(protocol.Message{Type: protocol.TypeClosingHold, Text: line})
	h.m.Update(tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft})
	h.press("esc")
	h.srv.none(t, protocol.TypeClosingHold)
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

func TestWhatAnsweringCostShows(t *testing.T) {
	facts := func(cost *protocol.ClosingCost) sessionFacts {
		return sessionFacts{Now: sessionNow, Tab: withTab(textBoxTab(), func(t *protocol.TabInfo) {
			t.State, t.Closing = "done", &protocol.Closing{Answers: []string{"The refund", "", ""}, At: ago(3 * time.Minute), Cost: cost}
		})}
	}
	priced := facts(&protocol.ClosingCost{Read: 60000, Write: 100, Output: 200, About: 4202, At: ago(4 * time.Minute)})
	if got := strings.Join(lineTexts(priced, 60), "\n"); !strings.Contains(got, "asked at "+clockTime(ago(4*time.Minute), sessionNow)+" · about 4,200 tokens") {
		t.Errorf("%q", got)
	}
	if got := closingCostText(priced.Tab); got != "60,000 tokens read from the cache, 100 written to it and 200 in the reply. By price that's about 4,200 tokens of new input." {
		t.Errorf("the record says %q", got)
	}
	other := facts(&protocol.ClosingCost{Read: 60000, Write: 100, Output: 200})
	for _, f := range []sessionFacts{other, facts(nil)} {
		if got := strings.Join(lineTexts(f, 60), "\n"); strings.Contains(got, "asked at") {
			t.Errorf("it guesses: %q", got)
		}
	}
	if got := closingCostText(other.Tab); !strings.HasSuffix(got, "in the reply.") {
		t.Errorf("the record guesses: %q", got)
	}
	if got := closingCostText(facts(nil).Tab); got != "" {
		t.Errorf("the record says %q", got)
	}
}

// It's the first thing a short block drops, and never costs an answer its row.
func TestTheCostGivesWayFirst(t *testing.T) {
	f := sessionFacts{Now: sessionNow, Tab: withTab(textBoxTab(), func(t *protocol.TabInfo) {
		t.State, t.Closing = "done", &protocol.Closing{Answers: []string{"The refund", "", ""},
			Cost: &protocol.ClosingCost{Read: 60000, Output: 200, About: 4000, At: ago(4 * time.Minute)}}
	})}
	bare := f
	bare.Tab.Closing = &protocol.Closing{Answers: f.Tab.Closing.Answers}
	rows := func(f sessionFacts, h int) []string {
		var out []string
		for _, l := range blockLines(theme.Default(), f, 40, h) {
			out = append(out, l.text())
		}
		return out
	}
	shown := false
	for h := 3; h <= 40; h++ {
		with, without := rows(f, h), rows(bare, h)
		left := slices.DeleteFunc(slices.Clone(with), func(l string) bool { return strings.HasPrefix(l, "asked at") })
		shown = shown || len(left) < len(with)
		if !slices.Equal(left, without) {
			t.Errorf("at %d rows it changes the rest:\n%s\nwithout it:\n%s", h, strings.Join(with, "\n"), strings.Join(without, "\n"))
		}
	}
	if !shown {
		t.Error("it never shows")
	}
}

// The block goes by the window's own settings.
func TestTheBlockKnowsTheClosingSetting(t *testing.T) {
	m := &Model{now: time.Now}
	m.set.AskClosingQuestions, m.set.TokenUse = true, "low"
	if f := m.factsOf(protocol.TabInfo{ID: "t"}); !f.AsksClosing || !f.Low {
		t.Errorf("on and low gives %v, %v", f.AsksClosing, f.Low)
	}
	m.set.AskClosingQuestions = false
	if m.factsOf(protocol.TabInfo{ID: "t"}).AsksClosing {
		t.Error("off reads as on")
	}
}

// In a narrow block the words get fewer before any that matter are cut. 33 is
// what a window 180 wide has.
func TestClosingLinesSayItInFewerWords(t *testing.T) {
	cost := sessionFacts{Now: sessionNow, Tab: withTab(textBoxTab(), func(t *protocol.TabInfo) {
		t.State, t.Closing = "done", &protocol.Closing{Answers: []string{"The refund"}, Cost: &protocol.ClosingCost{Read: 1, About: 4500, At: ago(4 * time.Minute)}}
	})}
	at := clockTime(ago(4*time.Minute), sessionNow)
	off := sessionFacts{Now: sessionNow, Low: true, AsksClosing: true, Tab: withTab(textBoxTab(), func(t *protocol.TabInfo) {
		t.State, t.Closing = "done", &protocol.Closing{Worked: true}
	})}
	for _, c := range []struct {
		f    sessionFacts
		w    int
		want string
	}{
		{cost, 60, "asked at " + at + " · about 4,500 tokens"},
		{cost, 33, "asked " + at + " · about 4,500 tokens"},
		{cost, 28, at + " · about 4,500 tokens"},
		{cost, 20, "about 4,500 tokens"},
		{off, 60, "Closing questions off: token use is low"},
		{off, 33, "Questions off: token use is low"},
		{off, 24, "Off: token use is low"},
	} {
		if got := lineTexts(c.f, c.w); !slices.Contains(got, c.want) {
			t.Errorf("%d wide has no %q:\n%s", c.w, c.want, strings.Join(got, "\n"))
		}
	}
}
