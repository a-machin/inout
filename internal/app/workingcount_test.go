package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// countTabs is sessions of every sort: the main harness and a project's main
// agent at work, one at work that has also flagged itself, one at work, one
// finished that flagged itself, one finished, one asking, and one of a
// project that's archived at work.
func countTabs() []protocol.TabInfo {
	flag := []protocol.Attention{{Source: "agent", Mark: "✦", Text: "look at this"}}
	tab := func(id, project, state string) protocol.TabInfo {
		return protocol.TabInfo{ID: id, Name: "session " + id, Kind: "claude", Running: true, ProjectID: project, State: state, Since: colNow.Unix() - 60}
	}
	har, main := tab("har", "", "working"), tab("main", "p", "working")
	har.Role, main.Key = "harness", "main"
	both, saidDone := tab("both", "p", "working"), tab("said", "q", "done")
	both.Attention, both.Look = flag, "look at this"
	saidDone.Attention, saidDone.Look = flag, "look at this"
	asks := tab("asks", "q", "needs_you")
	asks.NeedsYou = "Push to main?"
	return []protocol.TabInfo{har, main, both, tab("busy", "p", "working"), saidDone, tab("done", "q", "done"), asks, tab("old", "gone", "working"),
		{ID: "forum", Kind: "forum", ProjectID: "p"}}
}

func countWindow(t *testing.T) *harness {
	t.Helper()
	projects := []protocol.ProjectInfo{{ID: "p", Name: "Plugins", Main: "main"}, {ID: "q", Name: "Release"}, {ID: "gone", Name: "Gone", Archived: true}}
	h := col1Window(t, projects, countTabs(), "busy")
	h.m.set.TopBar, h.m.zoomed = true, false
	h.update(windowSize(200, 60))
	return h
}

// Every number of sessions at work is the same one, main agents and those
// that also wait included, and the overview shows that many.
func TestOneNumberForWorking(t *testing.T) {
	h := countWindow(t)
	const want = 5
	if got, _, _, _ := h.m.everythingCounts(); got != want {
		t.Errorf("All projects says %d", got)
	}
	if row := ansi.Strip(h.m.topRow(200)); !strings.Contains(row, "◌ 5 sessions working") {
		t.Errorf("the top bar says %q", row)
	}
	h.clickTop("sessions working")
	cards := overview(h).cards(h.m)
	if len(cards) != want {
		t.Errorf("a click shows %v", cards)
	}
	if out := h.plain(); !strings.Contains(out, " Working 5 ") || !strings.Contains(out, "Main harness") {
		t.Errorf("the page:\n%s", out)
	}
}

// One that asks and is flagged besides is one session that needs the user.
func TestAFlaggedSessionThatAsksCountsOnce(t *testing.T) {
	flag := []protocol.Attention{{Source: "agent", Mark: "✦"}}
	var c col1Counts
	for _, state := range []string{"needs_you", "error", "working", "done"} {
		c.countTab(protocol.TabInfo{State: state, Attention: flag})
	}
	if want := (col1Counts{Working: 1, NeedsYou: 2, Flagged: 2, Done: 1}); c != want {
		t.Errorf("a row says %+v, want %+v", c, want)
	}
	h := countWindow(t)
	tabs := countTabs()
	for i := range tabs {
		if tabs[i].ID == "asks" {
			tabs[i].Attention, tabs[i].Look = flag, "look at this"
		}
	}
	h.tabs(h.m.projects, tabs, "busy")
	_, needs, flagged, _ := h.m.everythingCounts()
	if needs != 1 || flagged != 2 || needs+flagged != h.m.waiting() {
		t.Errorf("%d ask and %d are flagged, with %d on the bottom bar", needs, flagged, h.m.waiting())
	}
}

// A session at work that also waits is under both filters, as is one that
// finished and waits: each number is how many are so.
func TestOverviewFiltersEachSayHowManyAreSo(t *testing.T) {
	h := countWindow(t)
	if got, want := h.m.overviewCounts(), [...]int{8, 3, 5, 2}; got != want {
		t.Errorf("All, Waiting, Working, Done are %v, want %v", got, want)
	}
	if got := h.m.overviewCounts()[1]; got != h.m.waiting() {
		t.Errorf("%d waiting there and %d on the bottom bar", got, h.m.waiting())
	}
}

// A float's shell that waits has a card like any other, as the bottom bar and
// column 1 count it.
func TestOverviewHasTheWaitingShells(t *testing.T) {
	h := countWindow(t)
	h.tabs(h.m.projects, append(countTabs(), protocol.TabInfo{ID: "f", Name: "a shell", Kind: "claude", FloatShell: true, State: "needs_you", NeedsYou: "Go on?"}), "busy")
	if got := h.m.overviewCounts()[1]; got != 4 || got != h.m.waiting() {
		t.Fatalf("%d waiting, the bottom bar says %d", got, h.m.waiting())
	}
	h.press("ctrl+b", "w", "f")
	if out := h.plain(); !strings.Contains(out, "Go on?") {
		t.Errorf("no card for it:\n%s", out)
	}
}

func TestOneSessionWorking(t *testing.T) {
	h := topWindow(t, 160, 44)
	if row := ansi.Strip(h.m.topRow(160)); !strings.Contains(row, "◌ 1 session working") {
		t.Errorf("%q", row)
	}
	if row := ansi.Strip(h.m.topRow(86)); strings.Contains(row, "session working") {
		t.Errorf("short of room it still says it all: %q", row)
	}
}

// Everything's lists have each session once, so those at work that wait are
// under NEEDS YOU: the count over them is still All projects'.
func TestEverythingListsHaveEverySessionAtWork(t *testing.T) {
	h := countWindow(t)
	h.m.shell.scope = ScopeEverything
	rows := h.m.shell.list.rowsAt(h.m, 40)
	i := slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == lrCounts })
	if i < 0 || !strings.HasPrefix(rows[i].Left, "◌5 ●1 ✦2") {
		t.Fatalf("counts %+v", rows)
	}
	var atWork []string
	for _, r := range rows {
		if r.Group == "working" && r.Tab != "" {
			atWork = append(atWork, r.Tab)
		}
	}
	slices.Sort(atWork)
	if !slices.Equal(atWork, []string{"busy", "har", "main", "old"}) {
		t.Errorf("under WORKING: %v", atWork)
	}
}

func TestCatchUpSaysHowManyWork(t *testing.T) {
	h := countWindow(t)
	h.press("ctrl+b", "y")
	if out := h.plain(); !strings.Contains(out, "IN PROGRESS · "+strconv.Itoa(5)+", 1 of them above") {
		t.Errorf("the page:\n%s", out)
	}
}

// A float's shell that works and has flagged itself waits, but isn't one of
// the sessions the counts of those at work count, so it isn't under Working.
func TestAWorkingShellThatWaitsIsOnlyWaiting(t *testing.T) {
	h := countWindow(t)
	shell := protocol.TabInfo{ID: "f", Name: "a shell", Kind: "claude", FloatShell: true, State: "working", Look: "see this", Attention: []protocol.Attention{{Source: "agent", Mark: "✦"}}}
	h.tabs(h.m.projects, append(countTabs(), shell), "busy")
	got := h.m.overviewCounts()
	if got[overviewWorking] != h.m.sessionsWorking() || got[1] != 4 {
		t.Errorf("the filters have %v and the bar %d", got, h.m.sessionsWorking())
	}
	h.clickTop("sessions working")
	if n := len(overview(h).cards(h.m)); n != h.m.sessionsWorking() {
		t.Errorf("%d cards", n)
	}
	// Its card stays under Waiting once it stops waiting, until the filter changes.
	overview(h).filter(h.m, 1)
	before := slices.Clone(overview(h).cards(h.m))
	shell.Look, shell.Attention = "", nil
	h.tabs(h.m.projects, append(countTabs(), shell), "busy")
	if after := overview(h).cards(h.m); !slices.Equal(before, after) || !slices.Contains(after, "f") {
		t.Errorf("cards moved: %v then %v", before, after)
	}
}
