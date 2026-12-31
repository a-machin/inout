package decisions

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// Two projects each with a tab 3, as InOut numbers tabs within their own
// project's list. order is the tab's place in the whole bar.
var (
	revamp3 = tabRecord{ID: "ta", Number: 3, Order: 7, Name: "Revamp", Session: "s1", ProjectName: "decisions-revamp"}
	shop3   = tabRecord{ID: "tb", Number: 3, Order: 2, Name: "Shops", Session: "s1", ProjectName: "shop-frontend"}
)

func TestATabRecordDecodesOrderAndProjectName(t *testing.T) {
	var got tabRecord
	if err := json.Unmarshal([]byte(`{"id":"ta","number":3,"order":7,"projectName":"decisions-revamp","project":"/src/inout"}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.Order != 7 || got.ProjectName != "decisions-revamp" || got.Project != "/src/inout" {
		t.Errorf("decoded %+v", got)
	}
}

func TestTabLabelNamesTheProject(t *testing.T) {
	eq(t, "in a project", tabLabel(revamp3), "tab 3 in decisions-revamp")
	eq(t, "top level", tabLabel(tabRecord{ID: "t3", Number: 3}), "tab 3")
	eq(t, "no number", tabLabel(tabRecord{ID: "t3", ProjectName: "decisions-revamp"}), "")
	eq(t, "where", where(revamp3), "tab 3 in decisions-revamp")
	eq(t, "tabName", tabName(shop3), "tab 3 in shop-frontend")
	eq(t, "tabName, no number", tabName(tabRecord{ID: "t3"}), "its tab")
}

func TestNoticesNameTheTabsProject(t *testing.T) {
	eq(t, "idle", sendNotice(1, revamp3, true, false, nil), "Sent 1 answer. It goes with your next message in tab 3 in decisions-revamp.")
	eq(t, "watching", sendNotice(2, shop3, false, true, nil), "Sent 2 answers to tab 3 in shop-frontend.")
	now := time.Now()
	h := deliver.Hold{Tab: "ta", IDs: []string{"d112"}, Until: now.Add(3200 * time.Millisecond)}
	// Short of room it names no tab, as "tab 3" would be the top level's.
	eq(t, "hold strip", HoldStrip(h, tabLabel(revamp3), now, false), "Sent d112 · u undo ▰▰▰▰▰▰▰▱▱▱")
}

func TestLowerTabFollowsBarOrder(t *testing.T) {
	if !lowerTab(shop3, revamp3) || lowerTab(revamp3, shop3) {
		t.Error("the tab earlier in the bar (order 2) should come first")
	}
	// An older InOut sends no order: the number is the bar position.
	old5, old2 := tabRecord{ID: "a", Number: 5}, tabRecord{ID: "b", Number: 2}
	if !lowerTab(old2, old5) || lowerTab(old5, old2) {
		t.Error("with no order, the lower number should come first")
	}
	// Outside the bar comes last.
	if !lowerTab(shop3, tabRecord{ID: "a"}) {
		t.Error("a tab outside the bar should come last")
	}
	got := bySession(map[string]tabRecord{"ta": revamp3, "tb": shop3})
	eq(t, "bySession", got["s1"].ID, "tb")
}

func TestSessionInTwoTabsWithTheSameNumberBelongsToTheEarlierInTheBar(t *testing.T) {
	for i := 0; i < 20; i++ {
		r := newRig(t, revamp3, shop3)
		r.a.Start()
		r.add(t, "pantry", store.Decision{Kind: "question", Title: "a", Session: "s1"})
		r.a.Refresh()
		badge := r.host.with("tab/decorate", "tab.badge")
		if len(badge) != 1 || badge[0]["tab"] != "tb" {
			t.Fatalf("badge %v, want only tb (order 2)", badge)
		}
	}
}

func TestEverySortsProjectsAndTabsByBarOrder(t *testing.T) {
	dec := func(id string, number int, session string) *store.Decision {
		return &store.Decision{ID: id, Number: number, Session: session, Kind: "choice", Section: "needs-you", State: "open", Title: id, Group: "Plan", CreatedAt: at(60)}
	}
	w := world{
		tabs: map[string]tabRecord{
			// One git root, two InOut projects: both under "inout", each a tab 3.
			"ta": {ID: "ta", Number: 3, Order: 9, Name: "late", Session: "sa", Project: "inout", ProjectName: "decisions-revamp"},
			"tb": {ID: "tb", Number: 3, Order: 4, Name: "early", Session: "sb", Project: "inout", ProjectName: "shop-frontend"},
			// A project whose only tab has a higher number but is earlier in the bar.
			"tc": {ID: "tc", Number: 5, Order: 1, Name: "first", Session: "sc", Project: "invoice-tools"},
		},
		every: []store.Located{
			{Repo: "inout-0123abcd", Decision: dec("d1", 1, "sa")},
			{Repo: "inout-0123abcd", Decision: dec("d2", 2, "sb")},
			{Repo: "invoice-tools-89abcdef", Decision: dec("d3", 3, "sc")},
		},
		step:  func(string, string) int { return 2 },
		title: func(string, string) string { return "" },
	}
	var shape []string
	for _, p := range everyFor(w) {
		for _, tb := range p.Tabs {
			shape = append(shape, p.Name+"/"+tb.ID+"/"+tb.ProjectName)
		}
	}
	eq(t, "order", shape, []string{"invoice-tools/tc/", "inout/tb/shop-frontend", "inout/ta/decisions-revamp"})
}

func TestOverlayTabsCarryTheProjectName(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{"ta": revamp3},
		store.Located{Repo: "inout", Decision: &store.Decision{ID: "d1", Number: 1, Session: "s1", Kind: "question", Section: "needs-you", State: "open", Title: "a", CreatedAt: at(5)}})
	o := overlayFor(w, "", []deliver.Hold{{ID: "h1", Tab: "ta", Session: "s1", IDs: []string{"d2"}, Until: time.Now().Add(time.Second)}})
	if len(o.Groups) != 1 || o.Groups[0].Tab.ProjectName != "decisions-revamp" {
		t.Errorf("groups %+v", o.Groups)
	}
	if len(o.Holds) != 1 || o.Holds[0].Tab.ProjectName != "decisions-revamp" {
		t.Errorf("holds %+v", o.Holds)
	}
	s := snapshotFor(w, "ta", nil)
	eq(t, "snapshot tab", s.Tab.ProjectName, "decisions-revamp")
	call := store.Located{Repo: "inout", Decision: &store.Decision{ID: "d3", Number: 3, Session: "s1", Kind: "question", Section: "claudes-call", State: "ready", DecidedBy: "claude", Title: "c", CreatedAt: at(1)}}
	got := callsFor(world{root: "/r", tabs: map[string]tabRecord{"ta": revamp3}, every: []store.Located{call}}, time.Now().Add(-time.Hour))
	if len(got) != 1 || got[0].TabNumber != 3 || got[0].TabProject != "decisions-revamp" {
		t.Errorf("calls %+v", got)
	}
}
