package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/away"
	"github.com/AaronMachin/inout/internal/protocol"
)

var (
	awayLeft = time.Date(2026, 12, 9, 18, 0, 0, 0, time.Local).Unix()
	awayBack = time.Date(2026, 12, 24, 9, 0, 0, 0, time.Local).Unix()
)

func awayOn(day int) int64 { return time.Date(2026, 12, day, 14, 2, 0, 0, time.Local).Unix() }

func awayOffered() protocol.Message {
	return protocol.Message{Type: protocol.TypeAway, Away: &protocol.Away{From: awayLeft, To: awayBack}}
}

func awayAnswer() protocol.Message {
	return protocol.Message{Type: protocol.TypeAway, Away: &protocol.Away{From: awayLeft, To: awayBack, Read: true,
		Projects: []protocol.AwayProject{
			{ID: "p", Name: "Recipe app", About: "A site for recipes, with a shopping list",
				Facts: []protocol.AwayItem{
					{Kind: "merged", Text: "Merge login: sign in", At: awayOn(12), Source: "Commit 1a2b3c4 on main in recipe-app, 12 Dec 14:02\nMerge login: sign in"},
					{Kind: "finished", Text: "Login page: no summary was written for this session", At: awayOn(13), Tab: "d", Source: "Its last turn finished 13 Dec 14:02\nNo summary was written for this session."},
				},
				Left: []protocol.AwayItem{{Kind: "todo", Text: "Add a way out", At: awayOn(3), Card: "b1", Source: "Card b1 on the board, there since 3 Dec 14:02"}},
				Questions: []protocol.AwayItem{
					{Kind: "question", Text: "Which colour the button is", At: awayOn(10), Tab: "w1", Source: "Decision d4, asked 10 Dec 14:02 by Login page"},
					{Kind: "question", Text: "Whether to keep the old form", At: awayOn(11), Why: "its branch was merged on 12 Dec", Source: "Decision d5, asked 11 Dec 14:02 by Login page"},
				}},
			{ID: "q", Name: "Photo sorter", Facts: []protocol.AwayItem{{Kind: "finished", Text: "Sort by date: it works", At: awayOn(12), Tab: "g", Source: "Its last turn finished 12 Dec 14:02"}}, Finished: true},
			{ID: "r1", Name: "Garden diary"}, {ID: "r2", Name: "Book club"},
		},
		Repos:   []protocol.AwayProject{{Name: "shared-tools", Facts: []protocol.AwayItem{{Kind: "commit", Text: "Fix a typo", At: awayOn(14), Source: "Commit 9f8e7d6 on main in shared-tools"}}}},
		Loose:   2,
		Missing: []string{"Git didn't answer for old-site, so what was merged there isn't here."},
	}}
}

// awayWindow is a window just opened after the break, the page answered.
func awayWindow(t *testing.T) *harness {
	t.Helper()
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	h.m.touched = false
	h.server(awayOffered())
	h.server(awayAnswer())
	return h
}

func awayShown(h *harness) *awayPage {
	h.t.Helper()
	p, ok := h.m.shell.float.(*awayPage)
	if !ok {
		h.t.Fatalf("the page isn't up:\n%s", h.plain())
	}
	return p
}

func wantText(t *testing.T, h *harness, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(h.plain(), w) {
			t.Errorf("no %q in:\n%s", w, h.plain())
		}
	}
}

func TestAwayOpensByItselfInANewWindow(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	h.m.touched = false
	h.server(awayOffered())
	awayShown(h)
	h.srv.last(t, protocol.TypeAway)
	wantText(t, h, "Reading what happened")
	h.server(awayAnswer())
	wantText(t, h, "You've been away 15 days, 9 Dec to 24 Dec. 1 question is waiting.")
}

// With nothing waiting, a new window opens on the main harness by itself.
func TestAwayOpensOverTheHarnessAWindowStartsOn(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	h.m.touched = false
	h.m.startHarness = true
	h.m.startOnHarness()
	if _, ok := h.m.shell.float.(*scopeFloat); !ok {
		t.Fatalf("the window opened on %T", h.m.shell.float)
	}
	h.server(awayOffered())
	awayShown(h)
}

func TestAwayDoesntOpenByItselfInFocusMode(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	h.m.touched = false
	h.m.focusOn = &protocol.Focus{Project: "recipe"}
	h.server(awayOffered())
	if h.m.awayUp() != nil || h.m.beenAway() == "" {
		t.Fatal("the page, which names every project, opened over the one being focused on")
	}
}

func TestAwayDoesntTakeTheFloatSomethingElseOpened(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	h.m.touched = false
	h.m.OpenScope(GlobalFloat, "harness")
	h.server(awayOffered())
	if h.m.awayUp() != nil || h.m.beenAway() == "" {
		t.Fatal("the page took the place of a float the window didn't start on")
	}
}

// awayRowOf is the key of the row that says text.
func awayRowOf(t *testing.T, p *awayPage, text string) string {
	t.Helper()
	for _, r := range p.rows() {
		if r.text == text && r.key != "" {
			return r.key
		}
	}
	t.Fatalf("no row says %q", text)
	return ""
}

// A window left up, or one InOut opened again by itself, isn't the user being back.
func TestAwayOpeningByItselfIsntBeingBack(t *testing.T) {
	h := awayWindow(t)
	if m := h.srv.last(t, protocol.TypeAway); m.Away == nil || m.Away.From != awayLeft {
		t.Fatalf("it asked %+v, as if opened", m.Away)
	}
	h.press("j")
	if m := h.srv.last(t, protocol.TypeAway); m.Away != nil {
		t.Fatalf("the first key asked %+v", m.Away)
	}
	// Later, with the page still up, the server starts again.
	h.m.awayAgain()
	if m := h.srv.last(t, protocol.TypeAway); m.Away == nil || m.Away.To != awayBack {
		t.Fatalf("a new connection asked %+v, as if opened", m.Away)
	}
	// And another time away is over, or going on.
	later := &protocol.Away{From: awayBack, To: awayBack + 5*24*60*60}
	h.server(protocol.Message{Type: protocol.TypeAway, Away: later})
	if m := h.srv.last(t, protocol.TypeAway); m.Away == nil || m.Away.From != later.From {
		t.Fatalf("the newer time asked %+v", m.Away)
	}
	h.press("j")
	if m := h.srv.last(t, protocol.TypeAway); m.Away != nil {
		t.Fatalf("the key after it asked %+v", m.Away)
	}
}

func TestAwayKeepsItsPlaceWhenReadAgain(t *testing.T) {
	h := awayWindow(t)
	p := awayShown(h)
	p.sel = awayRowOf(t, p, "Which colour the button is")
	again := awayAnswer()
	pr := &again.Away.Projects[0]
	pr.Questions = append([]protocol.AwayItem{{Kind: "question", Text: "Which font", At: awayOn(9), Source: "Decision d3"}}, pr.Questions...)
	h.server(again)
	rows := p.rows()
	if got := rows[p.at(rows)].text; got != "Which colour the button is" {
		t.Fatalf("the highlight moved to %q", got)
	}
	old := awayAnswer()
	old.Away.To--
	h.server(old)
	if p.what.To != awayBack {
		t.Fatal("an answer about an earlier time replaced a later one")
	}
}

func TestAwayNeverTakesTheKeys(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	h.press("x")
	h.server(awayOffered())
	if h.m.shell.float != nil {
		t.Fatalf("it opened over what's being typed:\n%s", h.plain())
	}
	h.press("y")                               // clears the notice; the button still says it
	wantText(t, h, "You've been away 15 days") // with no top bar here, in the bottom one
	x, y := cellOf(t, h, "You've been away")
	h.clicked(x, y)
	awayShown(h)
	h.press("esc")
	h.server(awayOffered())
	h.press("ctrl+b", "y")
	awayShown(h)
	h.press("ctrl+b", "y")
	if h.m.shell.float != nil {
		t.Fatal("the same key closes it")
	}
	if strings.Contains(h.plain(), "You've been away") {
		t.Fatalf("it's still offered once opened:\n%s", h.plain())
	}
	h.press("ctrl+b", "y")
	catchup(h)
}

func TestAwayIsSaidOnTheTopBarsButton(t *testing.T) {
	h := topWindow(t, 160, 50)
	h.press("x")
	h.server(awayOffered())
	h.press("y")
	if top := strings.Split(h.plain(), "\n")[0]; !strings.Contains(top, "You've been away 15 days") {
		t.Fatalf("the top bar says %q", top)
	}
	if n := strings.Count(h.plain(), "You've been away"); n != 1 {
		t.Fatalf("said %d times:\n%s", n, h.plain())
	}
}

func TestAwayGoesWhenAnotherWindowOpenedIt(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	h.press("x")
	h.server(awayOffered())
	h.server(protocol.Message{Type: protocol.TypeAway})
	h.press("y")
	if strings.Contains(h.plain(), "You've been away") {
		t.Fatalf("still offered:\n%s", h.plain())
	}
}

func TestAwayFromCatchMeUp(t *testing.T) {
	h := catchupWindow(t)
	wantText(t, h, "While you were away")
	h.press("w")
	awayShown(h)
	h.press("w")
	catchup(h)
	x, y := cellOf(t, h, "While you were away")
	h.clicked(x, y)
	awayShown(h)
}

func TestAwayShowsFactsAndWhereTheyreFrom(t *testing.T) {
	h := awayWindow(t)
	wantText(t, h, "A site for recipes", "1 merged · 1 session finished", "Left: 1 card to do", "● Which colour the button is",
		"Nobody has said what it's for", "Nothing left that InOut can see", "2 projects where nothing happened",
		"InOut can't tie these to one project", "2 open questions are from sessions InOut has no record of", "Git didn't answer for old-site")
	if strings.Contains(h.plain(), "Garden diary") || strings.Contains(h.plain(), "1a2b3c4") {
		t.Fatalf("what's folded shows:\n%s", h.plain())
	}
	h.press("j", "space", "j", "space")
	wantText(t, h, "Merge login: sign in", "Commit 1a2b3c4 on main in recipe-app", "no summary was written for this session")
	h.press("space")
	if strings.Contains(h.plain(), "1a2b3c4") {
		t.Fatal("space again folds it")
	}
}

func TestAwayOldQuestionsAreOneKeyAway(t *testing.T) {
	h := awayWindow(t)
	wantText(t, h, "1 question that no longer matters")
	if strings.Contains(h.plain(), "Whether to keep the old form") {
		t.Fatal("it isn't folded")
	}
	h.press("z")
	wantText(t, h, "Whether to keep the old form", "its branch was merged on 12 Dec")
	p := awayShown(h)
	p.sel = awayRowOf(t, p, "1 question that no longer matters")
	if got := hintLine(h.m.barHints()); !strings.Contains(got, "space fold ") {
		t.Errorf("on the list z opened, the hints are %q", got)
	}
	h.press("z")
	if strings.Contains(h.plain(), "Whether to keep the old form") {
		t.Fatal("z again folds them")
	}
}

func TestAwayGoesToTheSession(t *testing.T) {
	h := awayWindow(t)
	p := awayShown(h)
	p.sel = awayRowOf(t, p, "Which colour the button is")
	h.press("enter")
	if h.m.shell.float != nil || h.m.focused != "w1" {
		t.Fatalf("enter went to %q", h.m.focused)
	}
}

func TestAwayArchivesOnlyWhatsFinishedAndAsks(t *testing.T) {
	h := awayWindow(t)
	p := awayShown(h)
	h.srv.take()
	h.press("a")
	if h.m.mode == modeConfirm {
		t.Fatal("a project with a question is offered for archiving")
	}
	p.sel = "q"
	h.press("a")
	h.srv.none(t, protocol.TypeArchiveProject)
	if h.m.mode != modeConfirm {
		t.Fatalf("it doesn't ask first:\n%s", h.plain())
	}
	h.arm()
	h.press("y")
	if m := h.srv.last(t, protocol.TypeArchiveProject); m.Project != "q" {
		t.Fatalf("archived %q", m.Project)
	}
}

func TestAwayWithNoBreakSaysSo(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	h.press("ctrl+b", "y", "w")
	m := awayAnswer()
	m.Away.None, m.Away.From = true, awayOn(17)
	h.server(m)
	wantText(t, h, "The last 7 days. No break of three days or more has ended lately.")
}

func TestAwayMovesOverEveryRow(t *testing.T) {
	h := awayWindow(t)
	p := awayShown(h)
	var want []string
	for _, r := range p.rows() {
		if r.key != "" {
			want = append(want, r.key)
		}
	}
	var got []string
	for range want {
		got = append(got, p.rows()[p.at(p.rows())].key)
		h.press("down")
	}
	if !slices.Equal(got, want) {
		t.Fatalf("went over %v, want %v", got, want)
	}
}

func TestAwayLook(t *testing.T) {
	h := awayWindow(t)
	h.press("z")
	golden(t, h, "away-200x50")
	h.update(windowSize(100, 30))
	golden(t, h, "away-100x30")
}

// In a narrow window the notes and the counts go over to another row.
func TestAwayNotesArentCut(t *testing.T) {
	h := awayWindow(t)
	a := awayAnswer()
	a.Away.Missing = []string{"Sessions still coming back after InOut started, so what they're doing isn't here: 3. Open this again in a moment to see."}
	for i := range 4 {
		kind := []string{"card", "post", "decision", "commit"}[i]
		a.Away.Projects[0].Facts = append(a.Away.Projects[0].Facts, protocol.AwayItem{Kind: kind, Text: kind, At: awayOn(12), Source: kind})
	}
	h.server(a)
	h.update(tea.WindowSizeMsg{Width: 60, Height: 60})
	p := awayShown(h)
	out := strings.Join(strings.Fields(strings.ReplaceAll(h.plain(), "│", " ")), " ")
	for _, want := range []string{a.Away.Missing[0], away.Counts(a.Away.Projects[0].Facts)} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, h.plain())
		}
	}
	// A click on the second row of the counts is one on the counts.
	rows := p.rows()
	i := slices.IndexFunc(rows, func(r awayRow) bool { return r.cont && r.key != "" })
	if i < 0 {
		t.Fatalf("the counts take one row:\n%s", h.plain())
	}
	before := len(rows)
	r := h.m.slotRect(p)
	h.clicked(r.X+6, r.Y+1+catchupTop+i-p.top)
	if len(p.rows()) <= before {
		t.Error("a click on it opens nothing")
	}
	h.press("down")
	if rows := p.rows(); rows[p.at(rows)].cont {
		t.Error("the arrow stops on the second row")
	}
}

// Enter on a question from a forum opens the forum at it.
func TestAwayGoesToThePost(t *testing.T) {
	h := awayWindow(t)
	ans := awayAnswer()
	ans.Away.Projects[0].Questions[0] = protocol.AwayItem{Kind: "question", Text: "Which blue the glaze is", At: awayOn(10), Post: "p7", Source: "Post p7 in the forum"}
	h.server(ans)
	p := awayShown(h)
	p.sel = awayRowOf(t, p, "Which blue the glaze is")
	h.srv.take()
	h.press("enter")
	var order []string
	for _, m := range h.srv.take() {
		switch m.Type {
		case protocol.TypeForumAt, protocol.TypeForum:
			order = append(order, m.Type+" "+m.Project+" "+m.Text)
		}
	}
	if want := []string{"forum-at p p7", "forum p "}; !slices.Equal(order, want) {
		t.Errorf("sent %q, want %q", order, want)
	}
}
