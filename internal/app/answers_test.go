package app

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// countWork counts how often m works each of its costly answers out.
func countWork(m *Model) map[string]int {
	n := map[string]int{}
	m.onWork = func(what string) { n[what]++ }
	return n
}

// The bars and columns all ask who is waiting and how many notifications are
// unread. A window with 80 sessions is drawn many times a second.
func TestADrawingWorksEachAnswerOutOnce(t *testing.T) {
	m := fullWindow(t)
	n := countWork(m)
	m.View()
	for _, what := range []string{askWaitingOrder, askWaitingSessions, askNotesUnread, askSessionsWorking} {
		if n[what] != 1 {
			t.Errorf("one drawing worked %s out %d times, want once", what, n[what])
		}
	}
	m.View()
	if n[askWaitingOrder] != 2 {
		t.Errorf("a second drawing left it at %d times, want 2: nothing is kept between drawings", n[askWaitingOrder])
	}
}

// The pointer is looked up under every move, most of which draw nothing.
func TestAPointerMoveWorksEachAnswerOutOnce(t *testing.T) {
	m := fullWindow(t)
	m.View()
	m.Update(tea.MouseMotionMsg{X: 5, Y: 6})
	n := countWork(m)
	Filter(m, tea.MouseMotionMsg{X: 6, Y: 6})
	for _, what := range []string{askWaitingOrder, askWaitingSessions, askNotesUnread} {
		if n[what] > 1 {
			t.Errorf("one move worked %s out %d times, want at most once", what, n[what])
		}
	}
	if n[askWaitingSessions] == 0 {
		t.Error("the move was over column 1 and never asked who is waiting")
	}
}

// What changes between two drawings always shows in the second.
func TestTheNextDrawingSeesWhatChanged(t *testing.T) {
	m := fullWindow(t)
	m.View()
	before := len(m.waitingOrder())
	tabs := slices.Clone(m.allTabs)
	for i := range tabs {
		tabs[i].State, tabs[i].Attention = "done", nil
	}
	m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: m.projects}})
	n := countWork(m)
	m.View()
	if after := len(m.waitingOrder()); before == 0 || after != 0 || n[askWaitingOrder] != 2 {
		t.Errorf("%d waiting, then %d, worked out %d times", before, after, n[askWaitingOrder])
	}
}

// waitingOrder's rule, said the long way round: oldest first, those blocked
// on a decision before the rest.
func TestWaitingOrderPutsDecisionsFirstOldestFirst(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 300 {
		m := New(newFake(), Options{Home: "/home/me"})
		m.allTabs, m.floats = nil, nil
		for i := range r.IntN(12) {
			m.allTabs = append(m.allTabs, randomTab(r, "t"+strconv.Itoa(i)))
		}
		for i := range r.IntN(8) {
			f := randomTab(r, "f"+strconv.Itoa(i))
			f.Order = r.IntN(4)
			switch r.IntN(3) {
			case 0:
				f.FloatShell = true
			case 1:
				f.FloatOf = "t" + strconv.Itoa(r.IntN(13)) // the last is a tab that has gone
			default:
				f.FloatOf, f.Space = "t"+strconv.Itoa(r.IntN(13)), "plug/list"
			}
			m.floats = append(m.floats, f)
		}
		ids := waitingIDs(tabRefs(m.allTabs, m.openSpaceTabs()), tabRefs(m.floats))
		var want []string
		for _, first := range []bool{true, false} {
			for _, id := range ids {
				tab, listed := m.tabInfo(id)
				if (listed && decisionBlocked(tab)) == first {
					want = append(want, id)
				}
			}
		}
		if got := m.waitingOrder(); !slices.Equal(got, want) {
			t.Fatalf("waiting order %v, want %v", got, want)
		}
	}
}

func randomTab(r *rand.Rand, id string) protocol.TabInfo {
	t := protocol.TabInfo{ID: id, State: "done"}
	if r.IntN(3) == 0 {
		t.State, t.Since = "needs_you", int64(r.IntN(4))
	}
	if r.IntN(3) == 0 {
		t.Attention = []protocol.Attention{{Source: []string{"agent", decisionsPlugin}[r.IntN(2)], At: int64(r.IntN(4))}}
	}
	return t
}
