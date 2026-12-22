package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// eightSteps is a session eight steps in, the fifth active and the sixth
// blocked.
func eightSteps() sessionFacts {
	tab := textBoxTab()
	tab.State, tab.NeedsYou, tab.Tool = "working", "", ""
	rec := *tab.Record
	rec.Plan = nil
	for i := range 8 {
		s := protocol.PlanStep{Text: "step " + strconv.Itoa(i+1), Status: "todo"}
		switch {
		case i < 4:
			s.Status = "done"
		case i == 4:
			s.Status = "active"
		case i == 5:
			s.Status, s.Note = "blocked", "no token"
		}
		rec.Plan = append(rec.Plan, s)
	}
	rec.PlanDone, rec.PlanTotal = 4, 8
	tab.Record, tab.AgentNotes = &rec, nil
	return sessionFacts{Tab: tab, Now: sessionNow}
}

func blockText(f sessionFacts, h int) string {
	var out []string
	for _, l := range blockLines(theme.Default(), f, 33, h) {
		out = append(out, l.text())
	}
	return strings.Join(out, "\n")
}

func TestSessionBlockListsPlanSteps(t *testing.T) {
	all := blockText(eightSteps(), unbounded)
	for _, want := range []string{"✓ 1 step 1", "◌ 5 step 5", "! 6 step 6 · no token", "  8 step 8"} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in\n%s", want, all)
		}
	}
	full := len(strings.Split(all, "\n"))
	short := blockText(eightSteps(), full-4)
	if got := len(strings.Split(short, "\n")); got > full-4 {
		t.Fatalf("%d lines in %d:\n%s", got, full-4, short)
	}
	for _, want := range []string{"◌ 5 step 5", "+5 more", "Plan "} {
		if !strings.Contains(short, want) {
			t.Errorf("short of room the steps round the active one stay, no %q in\n%s", want, short)
		}
	}
	none := blockText(eightSteps(), full-8)
	if strings.Contains(none, "step 5") || !strings.Contains(none, "Plan ") {
		t.Errorf("with no room for steps the bar stays:\n%s", none)
	}
}

func spacers(rows []listRow) int {
	n := 0
	for _, r := range rows {
		if r.spacer() {
			n++
		}
	}
	return n
}

func TestColumnTwoHasSpaceBetweenItsParts(t *testing.T) {
	h := sessionWindow(t, "a", sessionTabs())
	rows := h.m.shell.list.rows(h.m)
	if spacers(rows) != 2 {
		t.Fatalf("spacers: %d of %q", spacers(rows), colLefts(rows))
	}
	at := slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == lrHeading })
	if !rows[at-1].spacer() {
		t.Errorf("no blank row over SESSIONS: %q", colLefts(rows))
	}
	short := sessionWindowSize(t, 200, 14, "a", sessionTabs())
	if n := spacers(short.m.shell.list.rows(short.m)); n != 0 {
		t.Errorf("%d spacers where the rows don't fit", n)
	}
}

func TestSessionsHeadingOpensAShell(t *testing.T) {
	h := sessionWindow(t, "a", sessionTabs())
	x, y := cellOf(t, h, "^t +new")
	h.srv.take()
	h.clicked(x+1, y)
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "shell" {
		t.Fatalf("+new sent %+v", n)
	}
	x, y = cellOf(t, h, "SESSIONS")
	h.clicked(x, y)
	if !strings.Contains(h.plain(), "▸ SESSIONS") {
		t.Fatalf("a click on the heading still folds:\n%s", h.plain())
	}
}
