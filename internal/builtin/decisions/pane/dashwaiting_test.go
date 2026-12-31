package pane

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The Dashboard puts what waits for the user first, and opens a decision in the
// answer view Waiting has.

// dashSizes are a small window's float, one too narrow for two sides, and a
// wide one.
var dashSizes = [][2]int{{80, 24}, {60, 20}, {200, 50}}

const bakery, garden = "/s/bakery-1111", "/s/garden-2222"

// shopDec is a made-up decision with two options, Claude's pick the second.
func shopDec(folder, group, id string, n int, state string, over ...func(*DashDecision)) DashDecision {
	d := dd(strings.Split(strings.TrimPrefix(folder, "/s/"), "-")[0], group, id, n, at(12, 9, 9, n))
	d.Folder, d.State, d.Section, d.Kind, d.Title = folder, state, "needs-you", "choice", "Title of "+id
	d.Impact, d.Session, d.Problem = "changes-outcome", "S-"+group, "Problem of "+id
	d.Options = []Option{{ID: 1, Label: "First of " + id}, {ID: 2, Label: "Second of " + id}}
	d.Recommendation = &Recommendation{Option: 2, Reason: "it is quicker"}
	if state == "sent" {
		d.Answer = &Answer{Option: flowInt(1), AnsweredAt: at(12, 9, 10, n).Format(time.RFC3339)}
	}
	for _, f := range over {
		f(&d)
	}
	return d
}

func withdrawnBy(who, why string) func(*DashDecision) {
	return func(d *DashDecision) { d.WithdrawnBy, d.WithdrawnReason = who, why }
}

func claudesOwn(d *DashDecision) {
	d.DecidedBy, d.Section, d.Answer = "claude", "claudes-call", &Answer{Option: flowInt(2)}
}

// shop is Oven hours, with three waiting under two withdrawn ones, and three
// other pieces of work: one newer with nothing waiting, one with one waiting.
func shop() []DashDecision {
	return []DashDecision{
		shopDec(bakery, "Oven hours", "d1", 1, "withdrawn", withdrawnBy("check", "repeats d3")),
		shopDec(bakery, "Oven hours", "d2", 2, "withdrawn", withdrawnBy("claude", "no longer needed")),
		shopDec(bakery, "Oven hours", "d3", 3, "sent"),
		shopDec(bakery, "Oven hours", "d4", 4, "sent", claudesOwn),
		shopDec(bakery, "Oven hours", "d5", 5, "open"),
		shopDec(bakery, "Oven hours", "d6", 6, "live"),
		shopDec(bakery, "Oven hours", "d7", 7, "open"),
		shopDec(bakery, "Flour order", "d8", 20, "sent"),
		shopDec(garden, "Seed list", "d1", 40, "sent"),
		shopDec(garden, "Watering", "d2", 30, "open"),
	}
}

// shopRig is the tab with ds in the files and what of it waits, or is
// answered and not sent, from serve.
type shopRig struct {
	*tabRig
	ds      []DashDecision
	changed bool
	tabs    map[string]Tab // the open tab of each session
	holds   []Hold
	mark    string
	from    string
	did     map[string]Done
}

func shopAt(t *testing.T, size [2]int, from string, ds []DashDecision) *shopRig {
	t.Helper()
	s := &shopRig{ds: ds, changed: true, from: from, mark: "first"}
	s.tabRig = &tabRig{t: t, in: newInOut(t), waiting: &acts{}, board: &acts{}}
	s.tabs = map[string]Tab{"S-Oven hours": {ID: "t1", Number: 1, Name: "Ovens"}, "S-Flour order": {ID: "t2", Number: 2, Name: "Flour"},
		"S-Seed list": {ID: "t3", Number: 3, Name: "Seeds"}, "S-Watering": {ID: "t4", Number: 4, Name: "Water"}}
	for i, d := range ds {
		if ds[i].Tab == "" {
			ds[i].Tab = s.tabs[d.Session].ID
		}
	}
	m := NewTab(Config{Socket: s.in.sock, Tab: "dec", Act: s.waiting.act}, s.board.act, func() ([]DashDecision, bool) {
		was := s.changed
		s.changed = false
		return slices.Clone(s.ds), was
	})
	m.waiting.now = func() time.Time { return overlayNow }
	m.board.now, m.dash.now = m.waiting.now, dashNow
	s.m = m
	s.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
	s.serve()
	s.send(tea.FocusMsg{})
	return s
}

// serve sends what serve would for the files as they are.
func (s *shopRig) serve() {
	s.t.Helper()
	ov := &Overlay{Here: s.from, Shown: s.mark, Holds: s.holds, Open: map[string]Tab{}}
	for id, tab := range s.tabs {
		ov.Open[id] = tab
	}
	at := map[string]int{}
	for _, d := range s.ds {
		held := slices.ContainsFunc(s.holds, func(h Hold) bool { return slices.Contains(h.Keys, d.Folder+"/"+d.ID) })
		if held || !waitsForUser(d.Decision) && d.State != "ready" {
			continue
		}
		i, ok := at[d.Session]
		if !ok {
			i = len(ov.Groups)
			at[d.Session] = i
			ov.Groups = append(ov.Groups, OverlayGroup{Session: d.Session, Tab: s.tabs[d.Session], Name: d.Group})
		}
		ov.Groups[i].Decisions = append(ov.Groups[i].Decisions, d.Decision)
	}
	s.snap(Snapshot{Overlay: ov, Did: s.did})
}

// files is the store changed, looked at, and serve's news of it.
func (s *shopRig) files(change func(d *DashDecision)) {
	s.t.Helper()
	s.ds = slices.Clone(s.ds)
	for i := range s.ds {
		change(&s.ds[i])
	}
	s.changed = true
	s.send(dashAgain{s.tab().scanSeq})
	s.serve()
}

func (s *shopRig) panel() string {
	if p := s.tab().waiting.panel; p != nil {
		return p.ID
	}
	return ""
}

func (s *shopRig) acted() []string {
	var out []string
	s.waiting.mu.Lock()
	defer s.waiting.mu.Unlock()
	for _, a := range s.waiting.got {
		if a.Do != "looked" {
			out = append(out, fmt.Sprint(a.Do, " ", a.ID, " ", a.Option))
		}
	}
	return out
}

// clockRuns has a second pass between keys, so none is the one before pressed twice.
func clockRuns(t *testing.T) {
	was := timeNow
	now := was()
	timeNow = func() time.Time { now = now.Add(time.Second); return now }
	t.Cleanup(func() { timeNow = was })
}

func itemKeys(items []FlowItem) string {
	var out []string
	for _, it := range items {
		if it.Fold > 0 {
			out = append(out, fmt.Sprintf("fold%d", it.Fold))
			continue
		}
		out = append(out, it.D.ID)
	}
	return strings.Join(out, " ")
}

func TestCardsWaitingFirstAndTheRestFolded(t *testing.T) {
	for _, size := range dashSizes {
		s := shopAt(t, size, "t1", shop())
		eq(t, "cards", itemKeys(s.tab().dash.items()), "d5 d6 d7 d3 d4 fold2")
		if v := view(s.m); !strings.Contains(v, "d5 Title of d5") || strings.Contains(v, "Withdrawn") {
			t.Errorf("%v:\n%s", size, v)
		}
		// The end of the cards has the fold, by keyboard and by mouse.
		s.press("down", "down", "down", "down", "down")
		const folded, open = "▸ 2 withdrawn or replaced", "▾ 2 withdrawn or replaced"
		s.find(folded)
		s.press("enter")
		eq(t, "unfolded", itemKeys(s.tab().dash.items()), "d5 d6 d7 d3 d4 fold2 d1 d2")
		s.click(s.find(open))
		eq(t, "folded again", itemKeys(s.tab().dash.items()), "d5 d6 d7 d3 d4 fold2")
		s.click(s.find(folded))
		s.find(open)
		if s.panel() != "" {
			t.Error("the fold opened a decision")
		}
		s.press("down")
		if on, _ := lit(s.tab().dash.lines()); !strings.Contains(on, "Title of d1") {
			t.Errorf("%v: the first folded card isn't next:\n%s", size, view(s.m))
		}
	}
}

func TestTheFoldFollowsTheFilterAndNeedsSomethingInIt(t *testing.T) {
	ds := shop()
	ds[0].State = "superseded"
	s := shopAt(t, [2]int{200, 50}, "t1", ds)
	s.find("▸ 2 withdrawn or replaced")
	s.press("s")
	s.find("▸ 1 withdrawn or replaced")
	none := shopAt(t, [2]int{200, 50}, "t4", shop())
	if v := view(none.m); strings.Contains(v, "withdrawn or replaced") {
		t.Errorf("a fold with nothing in it:\n%s", v)
	}
}

func TestACardUnderOneFromAnotherPartSaysSo(t *testing.T) {
	ds := shop()
	ds[4].DependsOn = []string{"d3"}
	ds[5].DependsOn = []string{"d5"}
	items := FlowItems(Works(ds[:7])[0], ds, AllFilters())
	if items[0].D.ID != "d5" || items[0].Depth != 0 || items[1].D.ID != "d6" || items[1].Depth != 1 {
		t.Fatalf("%+v", items)
	}
	ls, _ := FlowLines(items, 80)
	if s := flowText(ls); strings.Count(s, "│ after d3 ") != 1 || strings.Contains(s, "after d5") {
		t.Error(s)
	}
}

func TestWaitingIsTheBrightestThingOnACard(t *testing.T) {
	d := shop()[4]
	find := func(d DashDecision, text string) Style {
		ls, _ := FlowLines([]FlowItem{{D: d}}, 80)
		for _, l := range ls {
			for _, s := range l.Segs {
				if strings.HasPrefix(s.Text, text) {
					return s.Style
				}
			}
		}
		t.Fatalf("no %q in\n%s", text, flowText(ls))
		return Style{}
	}
	eq(t, "waiting", find(d, "Waiting for you"), Style{Colour: "suggestion", Bold: true})
	ls, _ := FlowLines([]FlowItem{{D: d}}, 80)
	if strings.Contains(flowText(ls), "Nothing recorded yet") {
		t.Errorf("a waiting card says nothing is recorded:\n%s", flowText(ls))
	}
	for _, w := range shop()[:2] {
		eq(t, "withdrawn", find(w, "Withdrawn by"), Style{Dim: true})
	}
}

func leftNames(m DashModel) string {
	var out []string
	for _, r := range m.leftRows() {
		out = append(out, strings.TrimSpace(strings.TrimPrefix(r.text, "▸ ")))
	}
	return strings.Join(out, ", ")
}

func TestWorkWithSomethingWaitingComesFirst(t *testing.T) {
	ds := shop()
	s := shopAt(t, [2]int{200, 50}, "t1", ds)
	// Seed list is the newest, and the garden's newest is newer than the bakery's.
	eq(t, "left", leftNames(s.tab().dash), "garden, Watering, Seed list, bakery, Oven hours, Flour order")
	ds = append(ds, shopDec("/s/attic-3333", "Lamps", "d1", 50, "sent"))
	s = shopAt(t, [2]int{200, 50}, "t1", ds)
	eq(t, "a repo with nothing waiting is last", leftNames(s.tab().dash), "garden, Watering, Seed list, bakery, Oven hours, Flour order, attic, Lamps")
}

func TestTheWorkListCountsWhatIsWaiting(t *testing.T) {
	old := shopDec(garden, "Fence", "d9", 9, "open", func(d *DashDecision) { d.CreatedAt = at(11, 25, 9, 0).Format(time.RFC3339) })
	for _, w := range []int{80, 200} {
		s := shopAt(t, [2]int{w, 40}, "t1", append(shop(), old))
		for name, want := range map[string]string{"Oven hours": "◆ 3 · 7", "Flour order": "1", "Week of 23 Nov": "◆ 1 · 1"} {
			var row Line
			for _, l := range s.tab().dash.lines() {
				if strings.Contains(l.Segs[0].Text, name) {
					row = l
				}
			}
			left := ""
			for _, seg := range row.Segs {
				if seg.Text == "│ " {
					break
				}
				left += seg.Text
				switch {
				case strings.Contains(seg.Text, "◆") && (seg.Style.Colour != "suggestion" || !seg.Style.Bold || strings.Contains(seg.Text, "·")):
					t.Errorf("%s: waiting count %+v", name, seg)
				case strings.Contains(seg.Text, "·") && !seg.Style.Dim:
					t.Errorf("%s: total %+v", name, seg)
				}
			}
			if DisplayWidth(left) != dashLeftWidth || !strings.HasSuffix(left, " "+want+" ") {
				t.Errorf("%d columns, %s: %q", w, name, left)
			}
		}
	}
}

// What doesn't count, as its session has ended, isn't waiting here either.
func TestWhatDoesNotCountIsNotWaiting(t *testing.T) {
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	s.send(viewMsg{viewWaiting, Snapshot{Overlay: &Overlay{Here: "t1", Shown: "first", Off: map[string]string{"S-Oven hours": OffEnded}}}})
	eq(t, "left", leftNames(s.tab().dash), "garden, Watering, Seed list, bakery, Flour order, Oven hours")
	eq(t, "cards", itemKeys(FlowItems(Works(s.tab().dash.all[:7])[0], nil, AllFilters())), "d3 d4 d5 d6 d7 d1 d2")
}

func TestItOpensOnTheFirstWaiting(t *testing.T) {
	none := func(ds []DashDecision) []DashDecision {
		for i := range ds {
			if waitsForUser(ds[i].Decision) {
				ds[i].State = "sent"
				ds[i].Answer = &Answer{Option: flowInt(1)}
			}
		}
		return ds
	}
	old := shop()
	old[9].CreatedAt = at(11, 25, 9, 0).Format(time.RFC3339)
	for i := range old[:7] {
		old[i].State = "sent"
	}
	for _, size := range dashSizes {
		for _, c := range []struct {
			what, from string
			ds         []DashDecision
			work, on   string
		}{
			{"the work the user came from", "t1", shop(), "bakery-1111/Oven hours", "bakery-1111/d5"},
			{"from work with none waiting", "t2", shop(), "garden-2222/Watering", "garden-2222/d2"},
			{"from a tab that asked nothing", "t9", shop(), "garden-2222/Watering", "garden-2222/d2"},
			{"only an old week has one", "t1", old, "garden-2222/Watering", "garden-2222/d2"},
			{"nothing waiting", "t1", none(shop()), "bakery-1111/Oven hours", "bakery-1111/d7"},
		} {
			s := shopAt(t, size, c.from, c.ds)
			d := s.tab().dash
			if s.tab().view != viewDash || d.workKey != c.work || d.items()[d.selIndex(d.items())].D.Key() != c.on {
				t.Errorf("%v, %s: view %d, %q on %q", size, c.what, s.tab().view, d.workKey, d.selKey)
			}
			// With something waiting the keys are on it, so enter opens it.
			if waits := c.what != "nothing waiting"; d.focusLeft != (!waits && size[0] >= 80) {
				t.Errorf("%v, %s: keys on the left %v", size, c.what, d.focusLeft)
			} else if waits {
				s.press("enter")
				if s.panel() != c.on[strings.Index(c.on, "/")+1:] {
					t.Errorf("%v, %s: enter opened %q", size, c.what, s.panel())
				}
			}
		}
	}
}

// Enter, or one click, opens what Waiting opens, and esc goes back to the card
// and the scroll the user left.
func TestACardOpensWaitingsAnswerViewAndEscGoesBack(t *testing.T) {
	for _, size := range dashSizes {
		open := map[string]func(*shopRig){
			"enter": func(s *shopRig) { s.press("enter") },
			"click": func(s *shopRig) { s.click(s.find("d6 Title")) },
		}
		for how, f := range open {
			for _, back := range []string{"esc", "b"} {
				s := shopAt(t, size, "t1", shop())
				s.press("down")
				s.wheel(50, 10, 1)
				if how == "click" && !strings.Contains(view(s.m), "d6 Title") {
					s.wheel(50, 10, -1)
				}
				was, drawn := s.tab().dash, view(s.m)
				f(s)
				if s.panel() != "d6" || s.tab().view != viewDash {
					t.Fatalf("%v %s: on %q in view %d:\n%s", size, how, s.panel(), s.tab().view, view(s.m))
				}
				w := waitingOn(t, size[0], size[1], s.tab().waiting.snap)
				w.press("down", "enter")
				for w.tab().waiting.panel.ID != "d6" {
					w.press("esc", "down", "enter")
				}
				eq(t, "drawn", view(s.m), view(w.m))
				eq(t, "hints", hintLabels(s.tab().Hints()), hintLabels(w.tab().Hints()))
				s.press("g")
				if s.tab().view != viewDash {
					t.Error("g left an open decision")
				}
				s.press(back)
				if d := s.tab().dash; s.panel() != "" || d.flowTop != was.flowTop || d.selKey != "bakery-1111/d6" || d.focusLeft || s.in.count("esc-unused") != 0 {
					t.Errorf("%v %s %s: back at %d on %q, was %d, left %v", size, how, back, d.flowTop, d.selKey, was.flowTop, d.focusLeft)
				}
				eq(t, "drawn on the way back", view(s.m), drawn)
				s.press("esc")
				if s.in.count("esc-unused") != 1 {
					t.Error("esc on the cards wasn't handed back")
				}
			}
		}
	}
}

func TestAfterAnAnswerTheNextWaitingIsOpen(t *testing.T) {
	clockRuns(t)
	for _, size := range dashSizes {
		for _, mouse := range []bool{false, true} {
			s := shopAt(t, size, "t1", shop())
			send := func() {
				if mouse {
					s.click(s.find("Send 2"))
					return
				}
				s.press("enter")
			}
			// From the middle, round to the first.
			s.press("down", "enter")
			var on []string
			for range 3 {
				on = append(on, s.panel())
				send()
			}
			eq(t, "opened in turn", on, []string{"d6", "d7", "d5"})
			eq(t, "sent", s.acted(), []string{"answer-send d6 2", "answer-send d7 2", "answer-send d5 2"})
			d := s.tab().dash
			if s.panel() != "" || s.tab().view != viewDash || d.workKey != "bakery-1111/Oven hours" || d.focusLeft {
				t.Errorf("%v: after the last, %q in view %d on %q", size, s.panel(), s.tab().view, d.workKey)
			}
			// Not waiting any more, before the files say so.
			if v := view(s.m); strings.Contains(v, "Waiting for you") || strings.Contains(v, "◆ 3") {
				t.Errorf("%v: still waiting:\n%s", size, v)
			}
			// The other work's is left alone.
			if s.tab().dash.workKey == "garden-2222/Watering" {
				t.Error("went on to other work")
			}
		}
	}
}

// An enter pressed twice doesn't send what comes next too.
func TestASecondEnterDoesNotAnswerTheNext(t *testing.T) {
	now := time.Now()
	was := timeNow
	timeNow = func() time.Time { return now }
	t.Cleanup(func() { timeNow = was })
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	s.press("enter", "enter")
	if s.panel() != "d5" || len(s.acted()) != 0 {
		t.Errorf("the enter that opened it sent it: %v", s.acted())
	}
	now = now.Add(time.Second)
	s.press("enter", "enter")
	eq(t, "sent", s.acted(), []string{"answer-send d5 2"})
	now = now.Add(time.Second)
	s.press("enter")
	eq(t, "sent", s.acted(), []string{"answer-send d5 2", "answer-send d6 2"})
	// Nor does a double click on Send.
	now = now.Add(time.Second)
	s = shopAt(t, [2]int{200, 50}, "t1", shop())
	s.press("enter")
	now = now.Add(time.Second)
	x, y := s.find("Send 2")
	s.click(x, y)
	s.click(x, y)
	eq(t, "sent", s.acted(), []string{"answer-send d5 2"})
	eq(t, "open", s.panel(), "d6")
}

func TestNotNeededGoesOnToTheNextToo(t *testing.T) {
	clockRuns(t)
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	s.press("enter", "x", "enter")
	eq(t, "did", s.acted(), []string{"withdraw d5 0"})
	eq(t, "open", s.panel(), "d6")
	// The same for an answer that has to say why.
	s.press("1", "enter")
	s.typed("slow")
	s.press("enter")
	eq(t, "open", s.panel(), "d7")
}

// The hold's countdown, and u, are there on the Dashboard as on Waiting, and
// what u brings back waits again.
func TestUOnTheDashboardTakesItBack(t *testing.T) {
	clockRuns(t)
	for _, size := range dashSizes {
		s := shopAt(t, size, "t4", shop())
		s.press("enter", "x", "enter")
		if s.panel() != "" {
			t.Fatalf("still on %q", s.panel())
		}
		s.holds = []Hold{{ID: "h1", Kind: "withdraw", Decisions: []string{"d2"}, Keys: []string{garden + "/d2"}, Until: overlayNow.Add(4 * time.Second)}}
		s.serve()
		if !strings.Contains(view(s.m), "Not needed: d2") || strings.Contains(view(s.m), "Waiting for you") || !strings.HasPrefix(hintLabels(s.tab().Hints()), "u undo") {
			t.Errorf("%v: %s\n%s", size, hintLabels(s.tab().Hints()), view(s.m))
		}
		if n := len(s.tab().Hints()); n > maxHints {
			t.Errorf("%d hints", n)
		}
		// The rows under the countdown are where they are drawn.
		s.click(s.find("d2 Title of d2"))
		eq(t, "a click under the countdown", s.panel(), "d2")
		s.press("esc")
		s.click(s.find("u undo"))
		eq(t, "last", lastAct(t, s.waiting).Do, "undo")
		s.press("u")
		eq(t, "acts", s.acted(), []string{"withdraw d2 0", "undo  0", "undo  0"})
		s.holds = nil
		s.serve()
		if !strings.Contains(view(s.m), "Waiting for you") {
			t.Errorf("%v: taken back, it doesn't wait:\n%s", size, view(s.m))
		}
	}
}

// An answer serve didn't take leaves the card waiting, and says why.
func TestAFailedAnswerIsStillWaiting(t *testing.T) {
	clockRuns(t)
	s := shopAt(t, [2]int{200, 50}, "t4", shop())
	s.waiting.err = fmt.Errorf("serve went away")
	s.press("enter", "enter")
	if v := view(s.m); s.panel() != "" || !strings.Contains(v, "serve went away") || !strings.Contains(v, "Waiting for you") {
		t.Errorf("on %q:\n%s", s.panel(), v)
	}
}

// A decision answered elsewhere while it is open goes back to its card.
func TestOneAnsweredElsewhereGoesBackToTheCards(t *testing.T) {
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	s.press("enter")
	s.files(func(d *DashDecision) {
		if d.ID == "d5" {
			d.State, d.Answer = "sent", &Answer{Option: flowInt(1)}
		}
	})
	if v := view(s.m); s.panel() != "" || !strings.Contains(v, "d5 isn't waiting any more.") {
		t.Errorf("on %q:\n%s", s.panel(), v)
	}
}

func TestADraftFromTheDashboardIsWaitingsToo(t *testing.T) {
	clockRuns(t)
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	s.press("enter", "t")
	s.typed("why now")
	s.press("esc", "esc", "enter", "t")
	if p := s.tab().waiting.panel; p == nil || p.Draft != "why now" {
		t.Fatalf("panel %+v", p)
	}
	s.press("esc", "esc", "g")
	if r := rowOf(t, s.m, "d5"); !strings.Contains(r, "draft") {
		t.Errorf("row %q", r)
	}
}

// A settled decision is there to read: what was decided and what came of it.
func TestASettledDecisionOpensReadOnly(t *testing.T) {
	clockRuns(t)
	ds := shop()
	ds[2].Answer.Condition = "it is sunny"
	ds[2].Outcomes = []Outcome{{Did: "Set the timer", Commits: []string{"abc1234"}}}
	for _, size := range dashSizes {
		s := shopAt(t, size, "t1", slices.Clone(ds))
		s.press("down", "down", "down", "enter")
		eq(t, "open", s.panel(), "d3")
		seen := view(s.m)
		for range 30 {
			s.press("down")
			seen += view(s.m)
		}
		for _, want := range []string{"You: First of d3 · if it is sunny", "Second of d3", "✓ your answer", "Set the timer", "Talk it through"} {
			if !strings.Contains(seen, want) {
				t.Errorf("%v: no %q in\n%s", size, want, seen)
			}
		}
		for _, not := range []string{"Send ", "enter sends", "not needed", "press 2"} {
			if strings.Contains(seen, not) {
				t.Errorf("%v: %q on one that is settled", size, not)
			}
		}
		s.press("1", "enter", "c", "x", "2", "enter")
		if s.panel() != "d3" || len(s.acted()) != 0 || s.tab().waiting.panel.Box != "" {
			t.Errorf("%v: %v, panel %+v", size, s.acted(), s.tab().waiting.panel)
		}
		for _, h := range s.tab().Hints() {
			if h.Press == "enter" || strings.Contains(h.Label, "pick") {
				t.Errorf("hint %+v", h)
			}
		}
		// Claude can still be asked, and its reply shows when it comes.
		s.press("t")
		s.typed("and then?")
		s.press("enter")
		eq(t, "asked", s.acted(), []string{"ask d3 0"})
		s.files(func(d *DashDecision) {
			if d.ID == "d3" {
				d.Thread = []ThreadEntry{{Who: "person", Text: "and then?"}, {Who: "claude", Text: "It rang."}}
			}
		})
		s.press("end")
		eq(t, "still open", s.panel(), "d3")
		all := ""
		for range 60 {
			all += view(s.m)
			s.press("up")
		}
		if !strings.Contains(all, "Claude: It rang.") {
			t.Errorf("%v: no reply in\n%s", size, all)
		}
		s.press("esc")
		if d := s.tab().dash; s.panel() != "" || d.selKey != "bakery-1111/d3" {
			t.Errorf("%v: back on %q", size, d.selKey)
		}
	}
}

func TestAWithdrawnDecisionOpensReadOnly(t *testing.T) {
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	s.click(s.find("▸ 2 withdrawn"))
	s.click(s.find("d1 Title of d1"))
	if v := view(s.m); s.panel() != "d1" || !strings.Contains(v, "Withdrawn by the check: repeats d3") || strings.Contains(v, "Send ") {
		t.Errorf("on %q:\n%s", s.panel(), v)
	}
	s.press("esc")
	if v := view(s.m); !strings.Contains(v, "▾ 2 withdrawn") {
		t.Errorf("folded again:\n%s", v)
	}
}

// One of Claude's calls can still be agreed with or overruled.
func TestClaudesCallFromTheDashboard(t *testing.T) {
	clockRuns(t)
	open := func(size [2]int) *shopRig {
		s := shopAt(t, size, "t1", shop())
		s.press("down", "down", "down", "down", "enter")
		eq(t, "open", s.panel(), "d4")
		return s
	}
	for _, size := range dashSizes {
		s := open(size)
		if v := view(s.m); !strings.Contains(v, "Claude took option 2 as its call") && size[0] > 100 {
			t.Errorf("%v:\n%s", size, v)
		}
		s.press("enter")
		if len(s.acted()) != 0 || s.panel() != "d4" {
			t.Errorf("enter on Claude's option: %v", s.acted())
		}
		s.press("a")
		eq(t, "agreed", s.acted(), []string{"agree d4 0"})
		if d := s.tab().dash; s.panel() != "" || d.selKey != "bakery-1111/d4" {
			t.Errorf("after agreeing on %q, card %q", s.panel(), d.selKey)
		}
		s = open(size)
		s.press("1", "enter")
		if p := s.tab().waiting.panel; p == nil || p.Box != "reason" {
			t.Fatalf("panel %+v", p)
		}
		s.typed("too hot")
		s.press("enter")
		a := lastAct(t, s.waiting)
		if a.Do != "overrule" || a.ID != "d4" || a.Folder != bakery || a.Option != 1 || a.Reason != "too hot" || s.panel() != "" {
			t.Errorf("%+v, on %q", a, s.panel())
		}
		s = open(size)
		s.press("3")
		s.typed("Neither")
		s.press("enter", "enter")
		if a := lastAct(t, s.waiting); a.Do != "overrule" || a.Text != "Neither" || a.Option != 0 {
			t.Errorf("own words: %+v", a)
		}
	}
}

// Parked ones can be answered, as in the docked pane. One Claude has been
// handed can't be changed.
func TestWhatCanStillBeAnswered(t *testing.T) {
	clockRuns(t)
	ds := shop()
	ds[2].State, ds[2].Answer = "parked", nil
	s := shopAt(t, [2]int{200, 50}, "t1", ds)
	s.press("down", "down", "down", "enter", "enter")
	eq(t, "parked", s.acted(), []string{"answer-send d3 2"})
	eq(t, "back on the cards", s.panel(), "")

	ds = shop()
	ds[2].State = "ready"
	s = shopAt(t, [2]int{200, 50}, "t1", ds)
	s.press("down", "down", "down", "enter", "2", "enter")
	eq(t, "answered and not sent", s.acted(), []string{"answer-send d3 2"})
	eq(t, "back on the cards", s.panel(), "")

	ds = shop()
	ds[2].State, ds[2].ToldAt = "ready", at(12, 9, 11, 0).Format(time.RFC3339)
	s = shopAt(t, [2]int{200, 50}, "t1", ds)
	s.snap(func() Snapshot { // serve leaves out what Claude was handed
		sn := s.tab().waiting.snap
		ov := *sn.Overlay
		ov.Groups = slices.Clone(ov.Groups)
		for i, g := range ov.Groups {
			ov.Groups[i].Decisions = slices.DeleteFunc(slices.Clone(g.Decisions), func(d Decision) bool { return d.State == "ready" })
		}
		sn.Overlay = &ov
		return sn
	}())
	s.press("down", "down", "down", "enter", "2", "enter")
	if len(s.acted()) != 0 || s.panel() != "d3" {
		t.Errorf("handed to Claude: %v, on %q", s.acted(), s.panel())
	}
}

func TestOneBeingCheckedSaysSo(t *testing.T) {
	ds := shop()
	ds[4].State = "clarity-check"
	s := shopAt(t, [2]int{200, 50}, "t1", ds)
	s.click(s.find("d5 Title of d5"))
	if v := view(s.m); s.panel() != "" || !strings.Contains(v, "d5 is being checked") {
		t.Errorf("on %q:\n%s", s.panel(), v)
	}
}

// Come back to from a session, the Dashboard starts again, and what was half
// typed is kept.
func TestComingBackStartsOnTheCards(t *testing.T) {
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	s.press("enter", "t")
	s.typed("hm")
	s.send(tea.BlurMsg{})
	s.from, s.mark = "t4", "second"
	s.serve()
	s.send(tea.FocusMsg{})
	if d := s.tab().dash; s.panel() != "" || d.workKey != "garden-2222/Watering" {
		t.Errorf("on %q of %q", s.panel(), d.workKey)
	}
	if len(s.tab().waiting.parked) != 1 {
		t.Error("what was typed is gone")
	}
}

func TestEscWorksWithServeGone(t *testing.T) {
	clockRuns(t)
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	s.press("enter")
	s.send(viewMsg{viewWaiting, Disconnected{}})
	s.press("esc")
	if s.in.count("esc-unused") != 0 || !strings.Contains(view(s.m), "d5 Title of d5") {
		t.Errorf("%d esc-unused:\n%s", s.in.count("esc-unused"), view(s.m))
	}
	s.press("enter")
	if v := view(s.m); !strings.Contains(v, "d5 Title of d5") || !strings.Contains(v, "serve isn't running") {
		t.Errorf("enter with no serve:\n%s", v)
	}
}

// An answer taken back with u is kept and not sent, so its card doesn't look
// finished.
func TestAnAnswerClaudeHasNotGotSaysSo(t *testing.T) {
	d := shop()[2]
	const words = "Claude doesn't have it yet"
	text := func(d DashDecision) string {
		ls, _ := FlowLines([]FlowItem{{D: d}}, 80)
		return flowText(ls)
	}
	d.State = "ready"
	if s := text(d); !strings.Contains(s, words) {
		t.Errorf("not sent:\n%s", s)
	}
	d.ToldAt = at(12, 9, 11, 0).Format(time.RFC3339)
	if s := text(d); strings.Contains(s, words) {
		t.Errorf("handed to Claude:\n%s", s)
	}
}

// Cases that are easy to miss.

// atClock stops the clock, and gives back what moves it on.
func atClock(t *testing.T) func(time.Duration) {
	was, now := timeNow, time.Now()
	timeNow = func() time.Time { return now }
	t.Cleanup(func() { timeNow = was })
	return func(d time.Duration) { now = now.Add(d) }
}

// hold is serve holding what the user did with the bakery's id, or nothing for "".
func (s *shopRig) hold(kind, id string) {
	s.t.Helper()
	s.holds = nil
	if id != "" {
		s.holds = []Hold{{ID: "h", Kind: kind, Decisions: []string{id}, Keys: []string{bakery + "/" + id}, Until: overlayNow.Add(5 * time.Second)}}
	}
	s.serve()
}

func TestASecondPressOnTheLastAnswerDoesNothing(t *testing.T) {
	for _, size := range dashSizes {
		on := atClock(t)
		s := shopAt(t, size, "t4", shop())
		s.press("enter")
		on(time.Second)
		s.press("enter", "enter")
		if s.panel() != "" {
			t.Errorf("%v: enter twice opened %q again", size, s.panel())
		}
		s = shopAt(t, size, "t4", shop())
		s.press("enter")
		on(time.Second)
		x, y := 5, 19
		if size[1] >= 24 {
			x, y = s.find("Send 2")
		} else {
			s.press("enter")
		}
		s.click(x, y)
		was := s.tab().dash
		s.click(x, y)
		if d := s.tab().dash; s.panel() != "" || d.filters != was.filters || d.cursor != was.cursor {
			t.Errorf("%v: the second click did something: %q, %+v", size, s.panel(), d.filters)
		}
	}
}

func TestADoubleClickOnACardOnlyOpensIt(t *testing.T) {
	on := atClock(t)
	s := shopAt(t, [2]int{80, 24}, "t1", shop())
	x, y := s.find("d6 Title")
	s.click(x, y)
	was := view(s.m)
	for y := range 23 {
		s.click(x, y)
	}
	eq(t, "view", view(s.m), was)
	on(time.Second)
	s.click(s.find("Send 2"))
	eq(t, "sent", s.acted(), []string{"answer-send d6 2"})
}

func TestTakenBackWhileItIsOpen(t *testing.T) {
	const marked = "Being marked not needed"
	for _, typed := range []bool{false, true} {
		clockRuns(t)
		s := shopAt(t, [2]int{200, 50}, "t1", shop())
		s.press("enter", "x", "enter")
		s.hold("withdraw", "d5")
		s.press("esc")
		s.click(s.find("d5 Title"))
		if v := view(s.m); !strings.Contains(v, marked) || strings.Contains(v, "Send 2") {
			t.Fatalf("held:\n%s", v)
		}
		if typed {
			s.press("t")
			s.typed("wait")
			s.press("esc", "esc")
			s.hold("", "")
			s.click(s.find("d5 Title"))
		} else {
			s.hold("", "")
		}
		if v := view(s.m); s.panel() != "d5" || strings.Contains(v, marked) || !strings.Contains(v, "Send 2") {
			t.Errorf("typed %v: taken back:\n%s", typed, v)
		}
		s.press("enter")
		eq(t, "last", lastAct(t, s.waiting).Do, "answer-send")
	}
}

func TestAnAnswerTakenBackWhileItIsOpenStaysOpen(t *testing.T) {
	clockRuns(t)
	s := shopAt(t, [2]int{200, 50}, "t4", shop())
	s.press("enter", "enter")
	s.holds = []Hold{{ID: "h", Decisions: []string{"d2"}, Keys: []string{garden + "/d2"}, Until: overlayNow.Add(5 * time.Second)}}
	s.serve()
	s.press("enter")
	eq(t, "open", s.panel(), "d2")
	s.holds = nil
	s.ds = slices.Clone(s.ds)
	for i := range s.ds {
		if s.ds[i].Folder == garden && s.ds[i].ID == "d2" {
			s.ds[i].State, s.ds[i].Answer = "ready", &Answer{Option: flowInt(2)}
		}
	}
	s.serve()
	if v := view(s.m); s.panel() != "d2" || strings.Contains(v, "another window") {
		t.Errorf("on %q:\n%s", s.panel(), v)
	}
}

// What is on its way from Waiting or the strip isn't waiting here either.
func TestWhatIsHeldFromElsewhereIsNotWaiting(t *testing.T) {
	clockRuns(t)
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	s.hold("withdraw", "d6")
	s.find("◆ 2 · 7")
	eq(t, "waiting", strings.Count(view(s.m), "Waiting for you"), 2)
	s.press("enter", "enter")
	eq(t, "next", s.panel(), "d7")
	s.press("esc")
	s.hold("", "")
	if d, _ := s.tab().dash.decision("bakery-1111/d6"); !d.Waits() {
		t.Errorf("taken back, d6 is %q", d.Going)
	}
}

func TestComingBackPutsWaitingOnTheNewSession(t *testing.T) {
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	s.press("enter")
	s.send(tea.BlurMsg{})
	s.from, s.mark = "t4", "second"
	s.serve()
	s.send(tea.FocusMsg{})
	s.press("g")
	if r := s.tab().waiting.ring; !strings.Contains(r, garden+"/d2") {
		t.Errorf("Waiting is on %q", r)
	}
}

func TestASettledDecisionCanBeReadWithServeGone(t *testing.T) {
	clockRuns(t)
	ds := shop()
	ds[2].Outcomes = []Outcome{{Did: "Set the timer"}}
	for _, size := range dashSizes {
		s := shopAt(t, size, "t1", slices.Clone(ds))
		s.send(viewMsg{viewWaiting, Disconnected{}})
		s.press("down", "down", "down", "enter")
		seen := ""
		for range 30 {
			seen += view(s.m)
			s.press("down")
		}
		if s.panel() != "d3" || !strings.Contains(seen, "You: First of d3") || !strings.Contains(seen, "Set the timer") {
			t.Errorf("%v: on %q:\n%s", size, s.panel(), seen)
		}
		s.press("t", "enter", "a", "x")
		if len(s.acted()) != 0 || s.tab().waiting.panel.Box != "" {
			t.Errorf("%v: did %v", size, s.acted())
		}
		s.press("esc")
		if s.panel() != "" {
			t.Error("esc left it open")
		}
	}
}

func TestAnOldMessageIsNotOverTheNextDecision(t *testing.T) {
	s := shopAt(t, [2]int{200, 50}, "t1", shop())
	m := s.tab()
	m.waiting.status = "d6 is being checked."
	s.m = m
	s.press("enter")
	if v := view(s.m); s.panel() != "d5" || strings.Contains(v, "being checked") {
		t.Errorf("on %q:\n%s", s.panel(), v)
	}
}

func TestWordsAreKeptWhenItSettlesMeanwhile(t *testing.T) {
	clockRuns(t)
	ds := shop()
	ds[2].State, ds[2].Answer = "parked", nil
	s := shopAt(t, [2]int{200, 50}, "t1", ds)
	s.press("down", "down", "down", "enter", "3")
	s.typed("Ask Pat")
	s.files(func(d *DashDecision) {
		if d.ID == "d3" {
			d.State, d.Answer = "sent", &Answer{Option: flowInt(1)}
		}
	})
	s.press("enter", "enter")
	if v := view(s.m); len(s.acted()) != 0 || s.panel() != "d3" || !strings.Contains(v, "Ask Pat") || !strings.Contains(v, "d3 has been settled") {
		t.Errorf("%v on %q:\n%s", s.acted(), s.panel(), v)
	}
}

func TestAReplacedDecisionSaysSoWhenOpen(t *testing.T) {
	ds := shop()
	ds[2].State, ds[4].Supersedes = "superseded", "d3"
	s := shopAt(t, [2]int{200, 50}, "t1", ds)
	s.click(s.find("withdrawn or replaced"))
	s.click(s.find("d3 Title"))
	if v := view(s.m); s.panel() != "d3" || !strings.Contains(v, "Superseded by d5") {
		t.Errorf("on %q:\n%s", s.panel(), v)
	}
}

func TestACardUnderAnotherThanItsOwnSaysWhich(t *testing.T) {
	ds := shop()[:7]
	ds[2].DependsOn = []string{"d5"} // settled, after one that waits
	ds[2].Number, ds[4].Number = 5, 3
	ds[2].CreatedAt, ds[4].CreatedAt = ds[4].CreatedAt, ds[2].CreatedAt
	ds[5].DependsOn = []string{"d3"}
	ls, _ := FlowLines(FlowItems(Works(ds)[0], ds, AllFilters()), 80)
	if s := flowText(ls); !strings.Contains(s, "after d3") {
		t.Error(s)
	}
}

func TestWithNoTabItStartsOnWhatWaitsInAnOldWeek(t *testing.T) {
	ds := shop()
	for i := range ds[:9] {
		ds[i].State = "sent"
	}
	ds[9].CreatedAt = at(11, 25, 9, 0).Format(time.RFC3339)
	m := dashAt(t, 120, 30, ds).(DashModel)
	eq(t, "work", m.workKey, "garden-2222/Watering")
}
