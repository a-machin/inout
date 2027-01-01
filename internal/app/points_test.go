package app

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// pointsMade is a list of three with an answer to the first two.
func pointsMade() protocol.PointList {
	return protocol.PointList{ID: "l1", At: clock, Current: true, Ended: true, Asked: true, Points: []protocol.Point{
		{Text: "the map jumps", State: "done", Said: "Done - it stays put"},
		{Text: "fewer colours", State: "disagreed", Said: "Disagree - four is the fewest"},
		{Text: "where did search go"},
	}}
}

func pointsTabs(lists ...protocol.PointList) []protocol.TabInfo {
	tabs := sessionTabs()
	tabs[4].Points = lists // 2F1, which has finished
	return tabs
}

func TestPointsBlock(t *testing.T) {
	h := sessionWindow(t, "f", pointsTabs(pointsMade()))
	h.m.Focus(BlockSession)                                  // the short block leaves them to the mark on its row
	got := strings.Join(strings.Fields(sessionText(h)), " ") // the counts wrap
	for _, want := range []string{"You said 3 things", "1 done", "1 disagreed", "? 3 where did search go"} {
		if !strings.Contains(got, want) {
			t.Errorf("the block hasn't %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "the map jumps") {
		t.Errorf("a settled point shows:\n%s", got)
	}
	if !strings.Contains(strings.Join(listRowsText(h), "\n"), "?1") {
		t.Error("the row has no mark")
	}
	golden(t, h, "points-block")
}

func TestPointsMarkOnlyWhenAskedFinishedAndCurrent(t *testing.T) {
	for name, change := range map[string]func(*protocol.PointList){
		"still working":     func(l *protocol.PointList) { l.Ended = false },
		"never asked":       func(l *protocol.PointList) { l.Asked = false },
		"a message since":   func(l *protocol.PointList) { l.Current = false },
		"dismissed":         func(l *protocol.PointList) { l.Points[2].Gone = true },
		"answered not done": func(l *protocol.PointList) { l.Points[2].State = "not-done" },
	} {
		l := pointsMade()
		change(&l)
		if got := pointsRight(protocol.TabInfo{Points: []protocol.PointList{l}}); got != "" {
			t.Errorf("%s: the row has %q", name, got)
		}
	}
}

func TestPointsAllDoneIsOneLine(t *testing.T) {
	l := pointsMade()
	for i := range l.Points {
		l.Points[i].State = "done"
	}
	h := sessionWindow(t, "f", pointsTabs(l))
	head, open := pointLines(h.m.theme, h.m.allTabs[4], 33)
	if len(head) != 1 || len(open) != 0 || head[0].text() != "You said 3 things · all done" {
		t.Errorf("%d and %d lines: %q", len(head), len(open), head[0].text())
	}
}

func TestPointsOnLowSayWhy(t *testing.T) {
	l := pointsMade()
	l.Asked = false
	h := sessionWindow(t, "f", pointsTabs(l))
	head, open := pointLines(h.m.theme, h.m.allTabs[4], 80)
	if len(head) != 1 || len(open) != 2 || open[0].text() != pointsOff || !strings.Contains(head[0].text(), "1 not matched") {
		t.Errorf("on low: %q, then %d lines", head[0].text(), len(open))
	}
}

func TestPointsListOpensInFullAndDismisses(t *testing.T) {
	old := protocol.PointList{ID: "l0", At: clock, Ended: true, Asked: true, Points: []protocol.Point{
		{Text: "the header", State: "done"}, {Text: "the footer"}, {Text: "the logo", Gone: true}}}
	h := sessionWindow(t, "f", pointsTabs(old, pointsMade()))
	h.m.Focus(BlockSession)
	h.press("p")
	f, ok := h.m.shell.float.(*pointsFloat)
	if !ok {
		t.Fatal("p didn't open the list")
	}
	full := pointsMade()
	full.Message, full.Intro = "good! but\n1. the map jumps\n2. fewer colours\n3. where did search go", "good! but"
	h.server(protocol.Message{Type: protocol.TypePoints, ID: f.ask, Tab: "f", Points: []protocol.PointList{old, full}})
	got := h.plain()
	for _, want := range []string{"the footer", "good! but", "1 the map jumps", "Done - it stays put", "Disagree - four is the fewest", "no answer"} {
		if !strings.Contains(got, want) {
			t.Errorf("the list hasn't %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "the header") || strings.Contains(got, "the logo") {
		t.Errorf("an old list shows what is settled or dismissed:\n%s", got)
	}
	h.srv.take()
	h.press("x")
	h.press("G", "X")
	var sent []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypePointsDismiss {
			sent = append(sent, m)
		}
	}
	if len(sent) != 2 || sent[0].Name != "l0" || sent[0].Index != 2 || sent[1].Name != "l1" || sent[1].Index != 0 {
		t.Errorf("dismissed %+v", sent)
	}
	h.press("m")
	if got := h.plain(); !strings.Contains(got, "3. where did search go") || !strings.Contains(got, "YOUR MESSAGE") {
		t.Errorf("m didn't show the message:\n%s", got)
	}
	h.press("m", "p")
	if h.m.shell.float != nil {
		t.Error("p didn't close the list")
	}
}

// In a short block the points are one row, and they never take a row from what
// the session asks, in a block of any height.
func TestPointsGiveWay(t *testing.T) {
	draw := func(h int, tab protocol.TabInfo) string {
		var out []string
		for _, l := range blockLines(theme.Default(), sessionFacts{Tab: tab, Now: sessionNow}, 36, h) {
			out = append(out, l.text())
		}
		return strings.Join(out, "\n")
	}
	listed := withTab(textBoxTab(), func(tab *protocol.TabInfo) {
		tab.State, tab.Tool = "idle", ""
		tab.Points = []protocol.PointList{{ID: "a", At: ago(time.Minute), Current: true, Asked: true, Answered: true, Ended: true, Points: []protocol.Point{
			{Text: "the map", State: "done"}, {Text: "colours", State: "disagreed"}, {Text: "search"}, {Text: "footer", State: "doing"}}}}
	})
	if got := draw(9, listed); !strings.Contains(got, "\nYou said 4 things · 1 no answer\n") || strings.Contains(got, "3 search") {
		t.Errorf("in 9 rows:\n%s", got)
	}
	const long = "Drop the old box, or keep it beside the new one until everybody has moved over to it?"
	for name, ask := range map[string]func(*protocol.TabInfo){
		"asks":    func(tab *protocol.TabInfo) { tab.State, tab.NeedsYou = "needs_you", long },
		"flagged": func(tab *protocol.TabInfo) { tab.Look = long },
	} {
		with := withTab(listed, ask)
		without := withTab(with, func(tab *protocol.TabInfo) { tab.Points = nil })
		if got := draw(5, with); got != draw(5, without) || !strings.Contains(got, "Drop the old box") {
			t.Errorf("%s, in 5 rows:\n%s", name, got)
		}
		for h := 5; h <= 30; h++ {
			for _, w := range strings.Fields(long) {
				if got := draw(h, with); strings.Contains(draw(h, without), w) && !strings.Contains(got, w) {
					t.Errorf("%s, in %d rows, lost %q:\n%s", name, h, w, got)
					break
				}
			}
		}
	}
}
