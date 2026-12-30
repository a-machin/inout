package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// looseEndTabs is sessionTabs with loose ends in the finished one, f.
func looseEndTabs(ends ...string) []protocol.TabInfo {
	tabs := sessionTabs()
	tabs[4].LooseEnds = &protocol.LooseEnds{Ends: ends, At: ago(2 * time.Minute)}
	return tabs
}

var twoEnds = []string{"debug logging still on in overlay.go", "no test for a narrow window"}

func TestRowSaysMostlyDone(t *testing.T) {
	row := func(h *harness) string {
		for _, l := range strings.Split(h.plain(), "\n") {
			if strings.Contains(l, "Dashboard") && strings.Contains(l, "✓2") {
				return l
			}
		}
		return ""
	}
	if got := row(sessionWindowSize(t, 200, 50, "k", looseEndTabs(twoEnds...))); !strings.Contains(got, "mostly done ✓2") {
		t.Errorf("wide: %q", got)
	}
	tabs := looseEndTabs(twoEnds...)
	tabs[4].Title = "Dashboard of every decision still open in the project"
	tabs[4].Name = "2F1 " + tabs[4].Title
	if got := row(sessionWindowSize(t, 200, 50, "k", tabs)); got == "" || strings.Contains(got, "mostly done") {
		t.Errorf("a long name: %q", got)
	}
	for name, set := range map[string]func(*protocol.TabInfo){
		"working":   func(t *protocol.TabInfo) { t.State = "working" },
		"needs you": func(t *protocol.TabInfo) { t.NeedsYou = "Which one?" },
		"decision":  func(t *protocol.TabInfo) { t.Attention = []protocol.Attention{{Source: "decisions", Mark: "◆"}} },
		"flagged":   func(t *protocol.TabInfo) { t.Look = "Which one?" },
	} {
		tabs := looseEndTabs(twoEnds...)
		set(&tabs[4])
		if got := mostlyDone(tabs[4]); got != 0 {
			t.Errorf("%s: %d show", name, got)
		}
	}
}

// One whose program has started again has no state, and still has them.
func TestLooseEndsOutliveARestart(t *testing.T) {
	tabs := looseEndTabs(twoEnds...)
	tabs[4].State, tabs[4].Since = "", 0
	if s := strings.Join(lineTexts(sessionFacts{Tab: tabs[4], Now: sessionNow}, 60), "\n"); mostlyDone(tabs[4]) != 2 || !strings.Contains(s, "2 loose ends") {
		t.Errorf("%d show:\n%s", mostlyDone(tabs[4]), s)
	}
}

func TestClosingAsksAboutLooseEnds(t *testing.T) {
	h := sessionWindow(t, "f", looseEndTabs(twoEnds...))
	h.m.shell.session.AskClose(h.m, "f")
	if got := h.plain(); !strings.Contains(got, "It left 2 loose ends.") {
		t.Errorf("closes without asking:\n%s", got)
	}
}

// Its count is a warning's colour, and the count of finished sessions isn't.
func TestMostlyDoneIsntGreen(t *testing.T) {
	h := sessionWindow(t, "k", looseEndTabs(twoEnds...))
	tab, _ := h.m.tabInfo("f")
	draw := func(r listRow) string { return h.m.drawListRow(r, 60, false, false, false) }
	loose := draw(listRow{Kind: lrSession, Group: "sessions", Tab: tab.ID, Left: "x", Right: "✓2"})
	green := draw(listRow{Kind: lrSession, Group: "sessions", Tab: "k", Left: "x", Right: "✓2"})
	if loose == green {
		t.Error("it's the colour of a finished session")
	}
}

func TestBlockHasLooseEnds(t *testing.T) {
	tab := looseEndTabs(twoEnds...)[4]
	f := sessionFacts{Tab: tab, Now: sessionNow}
	got := lineTexts(f, 60)
	at := slices.Index(got, "✓ mostly done · 2 loose ends · "+clockTime(tab.Since, sessionNow))
	if at < 0 || !slices.Contains(got, "- "+twoEnds[0]) || !slices.Contains(got, "- "+twoEnds[1]) {
		t.Fatalf("%q", got)
	}
	// Short of room the first line says it alone.
	var few []string
	for _, l := range blockLines(theme.Default(), f, 36, 6) {
		few = append(few, l.text())
	}
	if s := strings.Join(few, "\n"); !strings.Contains(s, "2 loose ends") || strings.Contains(s, twoEnds[0][:12]) {
		t.Errorf("in 6 rows:\n%s", s)
	}
	// What it didn't test is a closing answer's row already.
	tab.LooseEnds = &protocol.LooseEnds{NotTested: "The refund"}
	tab.Closing = &protocol.Closing{Answers: []string{"The refund", "", ""}}
	s := strings.Join(lineTexts(sessionFacts{Tab: tab, Now: sessionNow}, 60), "\n")
	if !strings.Contains(s, "1 loose end ") || strings.Count(s, "The refund") != 1 {
		t.Errorf("not tested:\n%s", s)
	}
	tab.State = "working"
	if s := strings.Join(lineTexts(sessionFacts{Tab: tab, Now: sessionNow}, 60), "\n"); strings.Contains(s, "loose") {
		t.Errorf("while it works:\n%s", s)
	}
}

func TestLooseEndsPopup(t *testing.T) {
	open := func() *harness {
		h := sessionWindow(t, "f", looseEndTabs(twoEnds...))
		h.press("ctrl+b", "&")
		if _, ok := h.m.shell.float.(*looseFloat); !ok {
			t.Fatal("the key didn't open it")
		}
		return h
	}
	sent := func(h *harness) []string {
		var out []string
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeLooseEnds {
				out = append(out, m.Tab+" "+m.Name)
			}
		}
		return out
	}
	h := open()
	for _, want := range append(slices.Clone(twoEnds), "f finish these", "fine as it is") {
		if !strings.Contains(h.plain(), want) {
			t.Errorf("it hasn't %q:\n%s", want, h.plain())
		}
	}
	if strings.Contains(h.plain(), "whole conversation") {
		t.Error("warns of the cost of one that has just finished")
	}
	h.press("f")
	if got := sent(h); len(got) != 0 {
		t.Fatalf("a key as it opened did %q", got)
	}
	for key, want := range map[string]string{"f": "f finish", "enter": "f fine", "esc": ""} {
		h := open()
		h.m.now = func() time.Time { return sessionNow.Add(offerArm) }
		h.press(key)
		if got := strings.Join(sent(h), ","); got != want || h.m.shell.float != nil {
			t.Errorf("%s sent %q, open %v", key, got, h.m.shell.float != nil)
		}
	}
	h = open()
	h.m.now = func() time.Time { return sessionNow.Add(offerArm) }
	f := h.m.shell.float.(*looseFloat)
	r := h.m.slotRect(f)
	for i, want := range []string{"f finish", "f fine"} {
		f.Mouse(h.m, BlockMouse{Kind: MousePress, Button: tea.MouseLeft, X: 3 + i*20, Y: r.H - 2})
		if got := strings.Join(sent(h), ","); got != want {
			t.Errorf("button %d sent %q", i, got)
		}
	}
	tabs := looseEndTabs(twoEnds...)
	tabs[4].Since = ago(3 * time.Hour)
	h = sessionWindow(t, "f", tabs)
	h.press("ctrl+b", "&")
	if !strings.Contains(h.plain(), "whole conversation") {
		t.Errorf("no word of the cost after 3 hours:\n%s", h.plain())
	}
}

func TestNoLooseEndsSaysSo(t *testing.T) {
	h := sessionWindow(t, "f", sessionTabs())
	h.press("ctrl+b", "&")
	if h.m.shell.float != nil || h.m.notice != noLooseEnds {
		t.Errorf("says %q", h.m.notice)
	}
}

func TestRecordAndCatchUpHaveLooseEnds(t *testing.T) {
	h := sessionWindow(t, "f", looseEndTabs(twoEnds...))
	tab, _ := h.m.tabInfo("f")
	if got, want := h.m.catchupLine(tab), "2 loose ends: "+twoEnds[0]; got != want {
		t.Errorf("Catch me up says %q", got)
	}
	h.m.OpenRecord("f")
	if got := h.plain(); !strings.Contains(got, "LOOSE ENDS") || !strings.Contains(got, "no test for a narrow window") {
		t.Errorf("the record:\n%s", got)
	}
}
