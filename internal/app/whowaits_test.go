package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// waitingTabs is Photo upload, which needs A, with Merging waiting for it and
// Offline mode waiting for Merging, and Release notes waiting for a branch.
func waitingTabs() []protocol.TabInfo {
	at := col1Now.Unix()
	wait := func(id, what, on string, mins int64) []protocol.Wait {
		return []protocol.Wait{{ID: id, What: what, On: on, Since: at - mins*60, Until: at + 1800}}
	}
	return []protocol.TabInfo{
		{ID: "n", Name: "Release notes", Kind: "claude", Running: true, ProjectID: "p", Order: 0, State: "done", Waits: wait("w1", "offline-mode to reach main", "", 8)},
		{ID: "o", Name: "Offline mode", Kind: "claude", Running: true, ProjectID: "p", Order: 1, State: "done", Waits: wait("w2", "Merging to finish", "m", 22)},
		{ID: "m", Name: "Merging", Kind: "claude", Running: true, ProjectID: "p", Order: 2, State: "done", Waits: wait("w3", "Photo upload to finish", "u", 55)},
		{ID: "u", Name: "Photo upload", Kind: "claude", Running: true, ProjectID: "p", Order: 3, State: "needs_you", NeedsYou: "Keep the old photo sizes?", Since: at - 60},
	}
}

func TestARowSaysItWaits(t *testing.T) {
	tabs := waitingTabs()
	if symbol, right := stateRight(tabs[1], col1Now); symbol != "◷" || right != "◷22m" {
		t.Errorf("waiting is %q, %q", symbol, right)
	}
	working := tabs[1]
	working.State = "working"
	if symbol, _ := stateRight(working, col1Now); symbol != "◌" {
		t.Errorf("one still in its turn is %q", symbol)
	}
	asking := tabs[1]
	asking.State, asking.NeedsYou = "needs_you", "Push?"
	if symbol, _ := stateRight(asking, col1Now); symbol != "●" {
		t.Errorf("one that needs A is %q", symbol)
	}
	lines := strings.Join(waitLines(tabs[1], col1Now), "\n")
	if !strings.HasPrefix(lines, "Waiting for Merging to finish · 22m, until ") {
		t.Errorf("the block says %q", lines)
	}
	tabs[1].Waits[0].Ended, tabs[1].Waits[0].Held = true, true
	if got := waitLines(tabs[1], col1Now); len(got) != 1 || !strings.Contains(got[0], "held until you let them carry on") {
		t.Errorf("a held one says %q", got)
	}
}

func TestWhoWaitsTree(t *testing.T) {
	var got []string
	for _, r := range whoWaits(waitingTabs()) {
		name := r.tab.Name
		if r.id == "" {
			name = r.thing
		}
		got = append(got, strings.Repeat(" ", r.depth)+name)
	}
	want := "Photo upload\n Merging\n  Offline mode\n\noffline-mode to reach main\n Release notes"
	if s := strings.Join(got, "\n"); s != want {
		t.Errorf("the page is\n%s\nwant\n%s", s, want)
	}
	rows := whoWaits(waitingTabs())
	if rows[0].frees != 2 || rows[1].frees != 1 {
		t.Errorf("Photo upload frees %d and Merging %d", rows[0].frees, rows[1].frees)
	}
}

// A branch checked out by an open session stands under that session, and a
// circle made that way still shows.
func TestWhoWaitsThroughABranch(t *testing.T) {
	tabs := waitingTabs()
	tabs[1].Branch, tabs[0].Waits[0].Branch = "offline-mode", "offline-mode"
	if rows := whoWaits(tabs); len(rows) != 4 || rows[3].id != "n" || rows[3].depth != 3 || rows[0].frees != 3 {
		t.Errorf("rows %+v", rows)
	}
	tabs[3].Waits = []protocol.Wait{{ID: "w4", What: "Release notes to finish", On: "n"}}
	if rows := whoWaits(tabs); len(rows) < 4 {
		t.Errorf("a circle shows %+v", rows)
	}
}

// A session under one that waits for two things is there twice, and the
// arrows go past both.
func TestWhoWaitsMovesPastASessionThatIsThereTwice(t *testing.T) {
	tabs := waitingTabs()
	tabs[2].Waits = append(tabs[2].Waits, protocol.Wait{ID: "w5", What: "15:00"})
	h := col1Window(t, overviewProjects, tabs, "n")
	h.m.do(keys.WhoWaits)
	p := h.m.shell.float.(*whoPage)
	sessions := 0
	for _, r := range p.rows(h.m) {
		if r.id != "" {
			sessions++
		}
	}
	for range sessions - 1 {
		h.press("down")
	}
	if rows := p.rows(h.m); p.at(rows) != len(rows)-1 {
		t.Errorf("the arrows stop at row %d of %d", p.at(rows), len(rows))
	}
}

func TestWhoWaitsPage(t *testing.T) {
	h := col1Window(t, overviewProjects, waitingTabs(), "n")
	h.m.do(keys.WhoWaits)
	out := h.plain()
	for _, want := range []string{"Global › What sessions are waiting for", "Photo upload holds up 2 sessions.", "Keep the old photo sizes?", "frees 2", "└ ◷ Merging", "offline-mode to reach main", "Release notes"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q on\n%s", want, out)
		}
	}
	h.press("down", "x")
	var ended []string
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeEndWaits {
			ended = append(ended, m.Tab+" "+m.ID)
		}
	}
	if len(ended) != 1 || ended[0] != "m w3" {
		t.Errorf("x ended %q", ended)
	}
	h.press("esc")
	if h.m.shell.float != nil {
		t.Error("esc left it up")
	}
	h.srv.take() // the session behind it shows again
	h.m.do(keys.EndWait)
	if sent := h.srv.take(); len(sent) != 1 || sent[0].Type != protocol.TypeEndWaits || sent[0].Tab != "n" {
		t.Errorf("the palette's action sent %+v", sent)
	}
}

func TestWhoWaitsWithNobodyWaiting(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	h.m.do(keys.WhoWaits)
	h.press("down", "enter", "x")
	if out := h.plain(); !strings.Contains(out, "No session is waiting for anything.") {
		t.Errorf("it says\n%s", out)
	}
}

// In a short block it takes one row, and none while the session asks something,
// so the question is there to read.
func TestTheWaitLineGivesWay(t *testing.T) {
	tab := protocol.TabInfo{Kind: "claude", Name: "Login page", State: "done", Record: &protocol.SessionRecord{Summary: strings.Repeat("Adding the sign-in form. ", 6)}, Waits: []protocol.Wait{{ID: "w1", What: "the offline-mode branch and zebra to reach main", Since: sessionNow.Unix(), Until: sessionNow.Unix() + 1800}}}
	block := func(h int) string {
		var out []string
		for _, l := range blockLines(theme.Default(), sessionFacts{Tab: tab, Now: sessionNow}, 33, h) {
			out = append(out, l.text())
		}
		return strings.Join(out, "\n")
	}
	if got := block(5); !strings.Contains(got, "Waiting for") || strings.Contains(got, "zebra") {
		t.Errorf("5 rows, want one of them:\n%s", got)
	}
	if got := block(12); !strings.Contains(got, "zebra") {
		t.Errorf("12 rows, want all of it:\n%s", got)
	}
	tab.State, tab.NeedsYou = "needs_you", "Push it?"
	if got := block(5); !strings.Contains(got, "Push it?") || strings.Contains(got, "Waiting for") {
		t.Errorf("5 rows, asking:\n%s", got)
	}
	if got := block(12); !strings.Contains(got, "Push it?") || !strings.Contains(got, "Waiting for") {
		t.Errorf("12 rows, asking:\n%s", got)
	}
}

// What a wait is for stands above those waiting for it, so their rows don't
// say it again, and a time isn't given twice.
func TestAWaitIsSaidOnce(t *testing.T) {
	tabs := waitingTabs()
	tabs[0].Waits[0].What, tabs[0].Waits[0].Time = "15:00", true
	if got := waitLines(tabs[0], col1Now); len(got) != 1 || got[0] != "Waiting for 15:00 · 8m" {
		t.Errorf("the block says %q", got)
	}
	h := col1Window(t, overviewProjects, tabs, "n")
	h.m.do(keys.WhoWaits)
	if n := strings.Count(h.plain(), "15:00"); n != 1 {
		t.Errorf("the page says it %d times:\n%s", n, h.plain())
	}
}

// With nobody to go to, the page counts the sessions waiting, each once.
func TestWhoWaitsCountsSessions(t *testing.T) {
	tabs := waitingTabs()[:2]
	tabs[0].Waits = append(tabs[0].Waits, protocol.Wait{ID: "w5", What: "15:00", Time: true})
	tabs[1].Waits = []protocol.Wait{{ID: "w2", What: "15:00", Time: true}}
	h := col1Window(t, overviewProjects, tabs, "n")
	h.m.do(keys.WhoWaits)
	if out := h.plain(); !strings.Contains(out, "2 sessions waiting.") {
		t.Errorf("the headline:\n%s", out)
	}
}
