package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// These are faults found on 23 Dec by using the pieces of the redesign
// together: a page over a page, column 2 beside a page, and the lists with a
// session blocked on a decision.

// j and k in column 2 go past the Changes row. It opens on enter: opening it
// on the way past gave the page the keys, so the sessions under it couldn't be
// reached.
func TestListKeysGoPastChanges(t *testing.T) {
	h := activityWindow(t)
	h.m.Focus(BlockList)
	l := h.m.shell.list
	at := func() listRow { return l.rows(h.m)[l.cursor] }
	h.press("g", "g")
	past := false
	for range len(l.rows(h.m)) {
		if at().Kind == lrChanges {
			past = true
		}
		loadActivity(h, h.press("j"))
		if f := h.m.OpenFloatNow(); f != nil {
			t.Fatalf("j opened %s", f.Name())
		}
	}
	if !past || at().Kind != lrSession {
		t.Fatalf("passed Changes %v, ended on %+v", past, at())
	}
	for at().Kind != lrChanges {
		h.press("k")
	}
	loadActivity(h, h.press("enter"))
	if !h.m.onChanges() {
		t.Fatalf("enter on Changes: float %T", h.m.OpenFloatNow())
	}
}

// Overview and Catch me up go over Changes and close back to it, and so does
// what was opened over them.
func TestFullPagesCloseBackToChanges(t *testing.T) {
	for _, key := range []string{"w", "y"} {
		for _, leave := range [][]string{{"esc"}, {"ctrl+b", key}} {
			h := activityWindow(t)
			loadActivity(h, h.press("ctrl+b", "V"))
			page := h.m.OpenFloatNow()
			h.press("ctrl+b", key)
			if h.m.OpenFloatNow() == page {
				t.Fatalf("%s opened nothing", key)
			}
			h.press(leave...)
			if h.m.OpenFloatNow() != page {
				t.Errorf("%s then %v: float %T, not Changes", key, leave, h.m.OpenFloatNow())
			}
		}
	}
	h := activityWindow(t)
	loadActivity(h, h.press("ctrl+b", "V"))
	page := h.m.OpenFloatNow()
	h.press("ctrl+b", "w", "ctrl+b", "y")
	catchup(h)
	h.press("ctrl+b", "?", "esc")
	catchup(h)
	h.press("esc")
	if h.m.OpenFloatNow() != page {
		t.Fatalf("from Overview to Catch me up and out: float %T", h.m.OpenFloatNow())
	}
	h.press("ctrl+b", "w", "ctrl+b", "V")
	if !h.m.onChanges() || len(h.m.shell.under) != 0 {
		t.Fatalf("Changes' key from Overview: float %T over %d", h.m.OpenFloatNow(), len(h.m.shell.under))
	}
}

// c in Catch me up goes to the session's project, as the palette's "Open
// <project>'s changes" does, so column 2 marks the project's own row.
func TestCatchUpChangesGoesToTheProject(t *testing.T) {
	h := catchupWindow(t)
	h.press("j")
	loadActivity(h, h.press("c"))
	// The server answers the move, and the page stays up over it.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: catchupTabs(), Projects: overviewProjects, Project: "q"})
	if got := changesPageOf(h).project; got != "q" || h.m.viewed() != "q" {
		t.Fatalf("Changes of %q with column 2 on %q", got, h.m.viewed())
	}
}

// Going to another project's Changes from Catch me up and back doesn't open
// the session under it: its row is still there, nothing tells the server Ash
// saw it, and closing Catch me up is back where it was opened.
func TestCatchUpChangesAndBackSeesNoSession(t *testing.T) {
	tabs := catchupTabs()
	for i := range tabs {
		if tabs[i].ID == "g" {
			tabs[i].State = "done"
		}
	}
	h := col1Window(t, overviewProjects, tabs, "o")
	h.m.shell.lastTab = map[string]string{"q": "g"}
	h.press("ctrl+b", "y")
	has := func() bool {
		return slices.ContainsFunc(h.m.catchupRows(), func(r catchupRow) bool { return r.id == "g" })
	}
	if !has() {
		t.Fatal("no row for g")
	}
	h.press("j") // w2, in q
	h.srv.take()
	// answer has the server put the window in project, once it has checked that
	// no session was shown uncovered.
	answer := func(project string) {
		t.Helper()
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeShow && !m.Covered {
				t.Errorf("the server was told a session shows: %+v", m)
			}
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: overviewProjects, Project: project})
	}
	loadActivity(h, h.press("c"))
	answer("q")
	if h.m.viewed() != "q" || !h.m.changesUp() {
		t.Fatalf("c went to %q, Changes up %v", h.m.viewed(), h.m.changesUp())
	}
	h.press("esc")
	answer("p")
	if !has() {
		t.Error("g's row went, though it was never seen")
	}
	h.press("esc")
	if h.m.focused != "o" || h.m.viewed() != "p" || h.m.shell.float != nil {
		t.Errorf("ended on %s in %q with %T up", h.m.focused, h.m.viewed(), h.m.shell.float)
	}
}

// A session reached under a page counts as seen once the page closes.
func TestSessionUnderAPageIsSeenAsItCloses(t *testing.T) {
	tabs := catchupTabs()
	h := col1Window(t, overviewProjects, tabs, "o")
	h.m.shell.lastTab = map[string]string{"q": "g"}
	h.m.goToChanges("q")
	if h.update(nil); h.m.reads.Visited["g"] != 0 {
		t.Fatal("seen under the page")
	}
	h.press("esc")
	if h.m.focused != "g" || h.m.reads.Visited["g"] == 0 {
		t.Fatalf("on %s, seen at %d", h.m.focused, h.m.reads.Visited["g"])
	}
}

// blockedTabs is two sessions blocked on a decision and one asking.
func blockedTabs() []protocol.TabInfo {
	now := col1Now.Unix()
	blocked := func(at int64) []protocol.Attention {
		return []protocol.Attention{{Source: decisionsPlugin, Mark: "◆", Text: "blocked on a decision", At: at}}
	}
	rec := &protocol.SessionRecord{Now: "wiring vim keys", UpdatedAt: now}
	return []protocol.TabInfo{
		{ID: "o", Name: "open one", Kind: "claude", Running: true, ProjectID: "p"},
		{ID: "new", Name: "newer", Kind: "claude", Running: true, ProjectID: "p", Order: 1, State: "working", Since: now - 900, Attention: blocked(now - 60), Record: rec},
		{ID: "old", Name: "older", Kind: "claude", Running: true, ProjectID: "p", Order: 2, State: "working", Since: now - 900, Attention: blocked(now - 600), Record: rec},
		{ID: "ask", Name: "asker", Kind: "claude", Running: true, ProjectID: "p", Order: 3, State: "needs_you", NeedsYou: "Push to main?", Since: now - 300},
	}
}

// A session blocked on a decision says so wherever what waits is listed, with
// how long it has waited, the longest first.
func TestBlockedOnADecisionSaysSo(t *testing.T) {
	h := col1Window(t, overviewProjects, blockedTabs(), "o")
	h.press("ctrl+b", "y")
	inTurn(t, h.plain(), "WAITING FOR YOU · 3", "older", "blocked on a decision", "10m", "newer", "blocked on a decision", "1m", "asker", "Push to main?", "5m")
	if strings.Contains(h.plain(), "wiring vim keys") {
		t.Errorf("a waiting row says what it's doing, not what it waits for:\n%s", h.plain())
	}
	h.press("esc", "ctrl+b", "w")
	if !strings.Contains(h.plain(), "blocked on a decision") {
		t.Errorf("Overview's card doesn't say it's blocked:\n%s", h.plain())
	}
	rows := noteRows(noteInput{Tabs: blockedTabs(), Projects: overviewProjects, Now: col1Now})
	var got []string
	for _, r := range rows {
		if r.Tab != "" {
			got = append(got, r.Tab+" "+noteRowText(r))
			if r.At == 0 {
				t.Errorf("%s has no time", r.Tab)
			}
		}
	}
	if want := "◆ older blocked on a decision"; len(got) != 3 || !strings.HasPrefix(got[0], "old "+want) {
		t.Errorf("notifications %q", got)
	}
}

// Everything's list gives how long each has waited, as column 1 does beside
// it, not how long its Claude has been working.
func TestEverythingSaysHowLongEachHasWaited(t *testing.T) {
	h := col1Window(t, overviewProjects, blockedTabs(), "o")
	h.m.SelectEverything()
	for _, r := range h.m.shell.list.rows(h.m) {
		if want := map[string]string{"new": "1m", "old": "10m", "ask": "5m"}[r.Tab]; want != "" && r.Right != want {
			t.Errorf("%s says %q, want %s", r.Tab, r.Right, want)
		}
	}
}

// From Everything too, Changes of the window's own project goes to it.
func TestChangesFromEverythingGoesToTheProject(t *testing.T) {
	h := col1Window(t, overviewProjects, blockedTabs(), "o")
	h.m.SelectEverything()
	h.m.goToChanges("p")
	if h.m.shell.scope != ScopeProject || h.m.viewed() != "p" {
		t.Fatalf("scope %v on %q", h.m.shell.scope, h.m.viewed())
	}
}

// The bar's count leaves out the session on screen, with a float open too.
func TestBarCountOnAWaitingSession(t *testing.T) {
	h := col1Window(t, overviewProjects, blockedTabs(), "ask")
	for _, keys := range [][]string{nil, {"ctrl+b", "N"}} {
		h.press(keys...)
		if row := shellBarText(h); !strings.Contains(row, "◆ 2 waiting") {
			t.Errorf("after %q: %q", keys, row)
		}
	}
}

// The number of the session on screen steps out of its strip.
func TestOwnNumberLeavesTheStrip(t *testing.T) {
	h := dockWindow(t)
	h.press("ctrl+shift+j", "ctrl+b", "2") // a1 is second
	if h.m.focused != "a1" || h.m.dock.in {
		t.Fatalf("on %s, in the strip %v", h.m.focused, h.m.dock.in)
	}
}

// With no summary, Catch me up shows what was last asked, as the Session
// block does.
func TestCatchUpShowsTheLastPrompt(t *testing.T) {
	h := col1Window(t, overviewProjects, blockedTabs(), "o")
	if got := h.m.catchupLine(protocol.TabInfo{State: "done", LastPrompt: "tidy the docs"}); got != "\"tidy the docs\"" {
		t.Errorf("line %q", got)
	}
	if got := h.m.catchupLine(protocol.TabInfo{State: "done"}); got != "No summary yet" {
		t.Errorf("line %q", got)
	}
}

// Changes opened from Catch me up closes back to it, on the same row, and
// closing that leaves nothing up.
func TestChangesClosesBackToCatchUp(t *testing.T) {
	h := col1Window(t, overviewProjects, blockedTabs(), "o")
	h.press("ctrl+b", "y", "j")
	page := h.m.shell.float
	loadActivity(h, h.press("c"))
	if !h.m.changesUp() {
		t.Fatal("c didn't open Changes")
	}
	h.press("esc")
	if h.m.shell.float != page || len(h.m.shell.under) != 0 {
		t.Fatalf("esc went to %T over %d", h.m.shell.float, len(h.m.shell.under))
	}
	h.press("esc")
	if h.m.shell.float != nil {
		t.Fatalf("%T is still up", h.m.shell.float)
	}
}

// A flag goes out as its session opens; the Session block keeps what it said
// until something is typed there.
func TestSessionBlockKeepsTheFlagUntilTyping(t *testing.T) {
	flagged := []protocol.TabInfo{{ID: "a", Name: "one", Kind: "claude", Running: true, ProjectID: "p", State: "done", Look: "can't find the tag"}}
	h := col1Window(t, overviewProjects, flagged, "a")
	seen := slices.Clone(flagged)
	seen[0].Look = ""
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: seen, Projects: overviewProjects, Project: "p", Focused: "a"})
	flag := func() string { return h.m.factsOf(h.m.allTabs[0]).Tab.Look }
	if flag() != "can't find the tag" {
		t.Fatalf("the block says %q", flag())
	}
	h.press("x")
	if flag() != "" {
		t.Fatalf("still %q after typing", flag())
	}

	// So does Claude working again: it was answered some other way.
	h = col1Window(t, overviewProjects, flagged, "a")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: seen, Projects: overviewProjects, Project: "p", Focused: "a"})
	again := slices.Clone(seen)
	again[0].State, again[0].Since = "working", col1Now.Unix()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: again, Projects: overviewProjects, Project: "p", Focused: "a"})
	if flag() != "" {
		t.Fatalf("still %q while it works on", flag())
	}
}

// The Session block is one height whatever the session, so the rows of the
// list above it stay put; it grows for what it cuts while it has the keys.
func TestSessionBlockIsOneHeight(t *testing.T) {
	long := &protocol.SessionRecord{Summary: strings.Repeat("a long summary of the work ", 12), Now: strings.Repeat("doing one thing then the next ", 8), PlanDone: 1, PlanTotal: 8}
	for _, s := range []string{"done", "active", "todo", "todo", "todo", "todo", "todo", "todo"} {
		long.Plan = append(long.Plan, protocol.PlanStep{Text: "a step", Status: s})
	}
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "one", Kind: "claude", Running: true, ProjectID: "p", Order: 1},
		{ID: "b", Name: "two", Kind: "claude", Running: true, ProjectID: "p", Order: 2, State: "working", Record: long, AgentNotes: []string{"a note", "another", "a third", "a fourth", "a fifth"}},
	}
	rows := func(open string, on BlockID) int {
		h := col1Window(t, overviewProjects, tabs, open)
		h.m.shell.focus = on
		return h.m.blockAt(BlockSession).Rows(h.m, 35, 48)
	}
	short, tall := rows("a", BlockTerminal), rows("b", BlockTerminal)
	if short != tall {
		t.Errorf("%d rows, then %d", short, tall)
	}
	if grown := rows("b", BlockSession); grown <= tall {
		t.Errorf("%d rows with the keys, %d without", grown, tall)
	}
}

// An older server doesn't say when a plugin called for A: the row gives no
// time rather than one from 1970.
func TestBlockedWithNoTimeShowsNone(t *testing.T) {
	r := noteRow{Kind: protocol.NotifyNeedsYou, Glyph: "◆", Who: "older", What: "blocked on a decision", Relative: true}
	if got := r.when(col1Now); got != "" {
		t.Fatalf("time %q", got)
	}
}

// The bar counts every session waiting, as Everything and Catch me up do,
// when some are blocked on a decision and some ask.
func TestBarCountsEveryKindOfWaiting(t *testing.T) {
	h := col1Window(t, overviewProjects, blockedTabs(), "o")
	if row := shellBarText(h); !strings.Contains(row, "◆ 3 waiting") {
		t.Fatalf("bar %q", row)
	}
}

// A count in a float's list stays whole: a long name is cut, not its number.
func TestFloatCountIsNeverCut(t *testing.T) {
	h := col1Window(t, overviewProjects, blockedTabs(), "o")
	r := floatRow{Key: notesTab, N: 2, Mark: "🔔", Title: "Notifications", Count: 110, Hint: "^b N"}
	if got := ansi.Strip(h.m.drawFloatRow(r, false, floatColW)); !strings.Contains(got, "… 110 ") || !strings.Contains(got, "^b N") {
		t.Errorf("row %q", got)
	}
	r.Count = 4
	if got := ansi.Strip(h.m.drawFloatRow(r, false, floatColW)); !strings.Contains(got, "Notifications 4 ") {
		t.Errorf("row %q", got)
	}
}

// The bar's count has the same mark whether or not a float is open.
func TestBarCountKeepsItsMarkUnderAFloat(t *testing.T) {
	h := col1Window(t, overviewProjects, blockedTabs(), "o")
	h.press("ctrl+b", "N")
	if row := shellBarText(h); !strings.Contains(row, "◆ 3 waiting") {
		t.Fatalf("bar %q", row)
	}
}

// Going to a session by its number, or to the last project, from a list takes
// the keys along, as the previous session's key does: a prompt typed next goes
// to the session, not to the list as commands.
func TestGoingToASessionTakesTheKeys(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.Focus(BlockList)
	h.press("ctrl+b", "2")
	if got := h.m.FocusedBlock(); got != BlockTerminal {
		t.Errorf("after the prefix then 2 the keys are in %v", got)
	}

	h = stepWindow(t, "a1")
	goPick(h, "pb")
	h.m.Focus(BlockList)
	back(h)
	wantPlace(t, h, "the last project from the list", ScopeProject, "pa", "a1", BlockTerminal)
}

// In the strip under a session InOut's own direct keys still work: only the
// block below and copy mode are the strip's.
func TestDirectKeysWorkInTheStrip(t *testing.T) {
	for key, want := range map[string]func(m *Model) bool{
		"ctrl+shift+h": func(m *Model) bool { return m.FocusedBlock() == BlockList && !m.dock.in },
		"ctrl+shift+p": func(m *Model) bool { return m.focused == "a2" && !m.dock.in },
		"ctrl+|":       func(m *Model) bool { return m.shell.float != nil },
	} {
		h := dockWindow(t)
		h.press("ctrl+shift+j")
		if !h.m.dock.in {
			t.Fatal("not in the strip")
		}
		h.srv.take()
		h.press(key)
		h.srv.none(t, protocol.TypeKey)
		h.answerAll()
		if !want(h.m) {
			t.Errorf("%s did nothing", key)
		}
	}
}
