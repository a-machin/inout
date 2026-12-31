package app

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/stage"
)

// staged is a project with a main agent and five sessions, one at each of
// these stages, "" for none. Their numbers are 1 to 5.
func staged(stages ...string) ([]protocol.TabInfo, []protocol.ProjectInfo) {
	tabs := []protocol.TabInfo{{ID: "m", Key: "main", ProjectID: "p", Kind: "claude", State: "done"}}
	names := []string{"Login page", "Import recipes", "Fix the map", "Photo upload", "Offline mode"}
	for i, s := range stages {
		name := names[i%len(names)]
		if i >= len(names) {
			name += " " + strconv.Itoa(i)
		}
		tabs = append(tabs, protocol.TabInfo{ID: "t" + strconv.Itoa(i+1), Name: name, Title: name, Order: i, ProjectID: "p", Kind: "claude", State: "done", Stage: s})
	}
	return tabs, []protocol.ProjectInfo{{ID: "p", Name: "Recipe app", Main: "m"}, {ID: "q", Name: "Weather"}}
}

// baysWindow is a window on that project, grouped by stage, its clock moved by
// step. to has the server send other stages.
func baysWindow(t *testing.T, stages ...string) (h *harness, step func(time.Duration), to func(stages ...string)) {
	t.Helper()
	tabs, projects := staged(stages...)
	h = colWindow(t, tabs, projects, "p")
	step = h.clock()
	h.m.do(keys.GroupByStage)
	to = func(stages ...string) {
		tabs, projects := staged(stages...)
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p"})
	}
	to(stages...)
	return h, step, to
}

// laid is the list from SESSIONS down, a word for each row: a heading's text,
// or a session's number, tab and the stage its row says.
func laid(h *harness) string {
	var out []string
	for _, r := range colRows(h) {
		switch {
		case r.Kind == lrHeading && r.Group != "project":
			out = append(out, r.Left)
		case r.Kind == lrSession:
			s := strconv.Itoa(r.Num) + ":" + r.Tab
			if r.Stage != "" {
				s += "=" + r.Stage
			}
			out = append(out, s)
		}
	}
	return strings.Join(out, " | ")
}

func wantLaid(t *testing.T, h *harness, what, want string) {
	t.Helper()
	if got := laid(h); got != want {
		t.Errorf("%s:\n got %s\nwant %s", what, got, want)
	}
}

var fiveStages = []string{stage.Build, stage.Passed, stage.Build, stage.Test, stage.Plan}

const fiveLaid = "SESSIONS 5 | PLANNING 1 | 5:t5 | BUILDING 2 | 1:t1 | 3:t3 | TESTING 1 | 4:t4 | PASSED 1 | 2:t2"

func TestSessionsUnderTheirStages(t *testing.T) {
	h, _, to := baysWindow(t, fiveStages...)
	wantLaid(t, h, "five stages", fiveLaid)
	to(stage.In, "", stage.Batch, "someday", stage.In)
	wantLaid(t, h, "in, in a batch, none and one it doesn't know",
		"SESSIONS 5 | IN A BATCH 1 | 3:t3 | IN MAIN 2 | 1:t1 | 5:t5 | OTHER SESSIONS 2 | 2:t2 | 4:t4")
}

func TestByParentUntilTurnedOn(t *testing.T) {
	tabs, projects := staged(fiveStages...)
	h := colWindow(t, tabs, projects, "p")
	const parent = "SESSIONS 5 | 1:t1=build | 2:t2=passed | 3:t3=build | 4:t4=test | 5:t5=plan"
	wantLaid(t, h, "as InOut comes", parent)
	label := func() string {
		h.m.openPalette(false)
		defer h.m.CloseFloat()
		for _, it := range h.m.paletteResults() {
			if it.kind == palAction && it.action == keys.GroupByStage {
				return it.label
			}
		}
		return ""
	}
	if got := label(); got != "Group sessions by stage" {
		t.Errorf("the palette says %q with it off", got)
	}
	h.m.do(keys.GroupByStage)
	wantLaid(t, h, "turned on", fiveLaid)
	if got := label(); got != "Stop grouping sessions by stage" {
		t.Errorf("the palette says %q with it on", got)
	}
	for _, typed := range []string{"stop grouping", "group sess"} {
		h.m.openPalette(false)
		h.typed(typed)
		if res := h.m.paletteResults(); len(res) == 0 || res[0].action != keys.GroupByStage {
			t.Errorf("typing %q doesn't find it first: %v", typed, res)
		}
		h.m.CloseFloat()
	}
	if !loadAppState(h.m.appStatePath).ByStage {
		t.Error("it isn't remembered")
	}
	next := startWith(t, Options{Settings: testSettings(t), AppState: h.m.appStatePath}, 200, 50, nil)
	next.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p"})
	wantLaid(t, next, "the next window", fiveLaid)
	h.m.do(keys.GroupByStage)
	wantLaid(t, h, "turned off", parent)
	if loadAppState(h.m.appStatePath).ByStage {
		t.Error("turning it off isn't remembered")
	}
}

func TestOnlyAProjectsListIsGrouped(t *testing.T) {
	h, _, _ := baysWindow(t, fiveStages...)
	h.m.SelectEverything()
	h.m.Update(workingTickMsg{})
	if got := laid(h); strings.Contains(got, "BUILDING") {
		t.Errorf("Everything is grouped: %s", got)
	}
	tabs, projects := staged(fiveStages...)
	for i := range tabs {
		tabs[i].ProjectID = ""
	}
	h = colWindow(t, tabs[1:], projects, "")
	h.m.do(keys.GroupByStage)
	h.m.Update(workingTickMsg{})
	if got := laid(h); strings.Contains(got, "BUILDING") {
		t.Errorf("the top level is grouped: %s", got)
	}
}

// afterEdit is fiveStages with t2 edited since its tests passed, and heldLaid how
// the list says so while its row waits.
var (
	afterEdit = []string{stage.Build, stage.Build, stage.Build, stage.Test, stage.Plan}
	heldLaid  = strings.Replace(fiveLaid, "2:t2", "2:t2=build", 1)
)

const movedLaid = "SESSIONS 5 | PLANNING 1 | 5:t5 | BUILDING 3 | 1:t1 | 2:t2 | 3:t3 | TESTING 1 | 4:t4"

func TestRowsWaitWhileTheListIsUsed(t *testing.T) {
	for name, use := range map[string]func(h *harness) (over func()){
		"the list has the keys": func(h *harness) func() {
			h.m.Focus(BlockList)
			return func() { h.m.Focus(BlockTerminal) }
		},
		"the Session block has the keys": func(h *harness) func() {
			h.m.Focus(BlockSession)
			return func() { h.m.Focus(BlockTerminal) }
		},
		"the prefix is pressed": func(h *harness) func() {
			h.press("ctrl+b")
			return func() { h.press("esc") }
		},
		"a button is down on a row": func(h *harness) func() {
			x, y := h.inBlock(BlockList, "Login page")
			h.update(click(x, y))
			return func() { h.update(release(x, y)); h.m.Focus(BlockTerminal) }
		},
		"a float opened from the list is up": func(h *harness) func() {
			h.m.Focus(BlockList)
			h.m.openPalette(false)
			return func() { h.m.CloseFloat(); h.m.Focus(BlockTerminal) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, step, to := baysWindow(t, fiveStages...)
			over := use(h)
			step(time.Hour)
			to(afterEdit...)
			wantLaid(t, h, "in use", heldLaid)
			over()
			step(baysRest)
			h.update(workingTickMsg{})
			wantLaid(t, h, "after", movedLaid)
		})
	}
}

func TestRowsWaitAFewSecondsAfter(t *testing.T) {
	for name, use := range map[string]func(h *harness){
		"the wheel": func(h *harness) {
			x, y := h.inBlock(BlockList, "Login page")
			h.update(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
		},
		"the pointer": func(h *harness) {
			x, y := h.inBlock(BlockList, "Login page")
			h.update(tea.MouseMotionMsg{X: x, Y: y})
		},
		"next session": func(h *harness) { h.m.walk(1) },
		"enter on a row": func(h *harness) {
			h.m.Focus(BlockList)
			h.press("enter")
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, step, to := baysWindow(t, fiveStages...)
			use(h)
			step(baysRest - time.Millisecond)
			to(afterEdit...)
			wantLaid(t, h, "just after", heldLaid)
			step(time.Millisecond)
			h.update(spinTickMsg{})
			wantLaid(t, h, "later", movedLaid)
		})
	}
}

// Nothing woke the window since the rows were free to move, and the next thing
// is a key or a click on one: it does what the screen said it would.
func TestNoRowMovesUnderAPress(t *testing.T) {
	h, step, to := baysWindow(t, fiveStages...)
	h.m.Focus(BlockList)
	to(afterEdit...)
	h.m.Focus(BlockTerminal)
	step(time.Hour)
	x, y := h.inBlock(BlockList, "Import recipes")
	h.update(click(x, y))
	wantLaid(t, h, "with the button down", heldLaid)
	h.update(release(x, y))
	if got := h.m.Selection().Tab; got != "t2" {
		t.Errorf("the click opened %s, want t2", got)
	}
	wantLaid(t, h, "after the click", heldLaid)
}

// The same with a key: the whole of what it does is over before a row moves.
func TestNoRowMovesInHandlingAKey(t *testing.T) {
	h, step, to := baysWindow(t, fiveStages...)
	h.m.Focus(BlockList)
	to(afterEdit...)
	h.m.Focus(BlockTerminal)
	step(time.Hour)
	for _, k := range []string{"ctrl+b", "esc", "ctrl+b", "1", "a"} {
		h.press(k)
		wantLaid(t, h, "after "+k, heldLaid)
	}
	h.update(workingTickMsg{})
	wantLaid(t, h, "with the next message", movedLaid)
}

// With nothing working and nothing waiting for the user, a row that waits to move
// still does soon after the list was last used, and then the ticking ends.
func TestARowMovesInAQuietWindow(t *testing.T) {
	h, step, to := baysWindow(t, fiveStages...)
	h.update(workingTickMsg{})
	if h.m.ticking {
		t.Fatal("it ticks with nothing to wait for")
	}
	h.m.Focus(BlockList)
	to(afterEdit...)
	h.press("j")
	h.m.Focus(BlockTerminal)
	for range 5 {
		if !h.m.ticking {
			break
		}
		step(time.Second)
		h.update(workingTickMsg{})
	}
	wantLaid(t, h, "five seconds on", movedLaid)
	if h.m.ticking {
		t.Error("it's still ticking")
	}
}

func TestARowWaitingToMoveSaysItsStage(t *testing.T) {
	h, _, to := baysWindow(t, fiveStages...)
	h.m.Focus(BlockList)
	to(stage.Build, "", stage.Build, stage.Passed, stage.Plan)
	wantLaid(t, h, "one with none now, one further on",
		"SESSIONS 5 | PLANNING 1 | 5:t5 | BUILDING 2 | 1:t1 | 3:t3 | TESTING 1 | 4:t4=passed | PASSED 1 | 2:t2=no stage")
	// With no room beside the name, the name is cut and not the word.
	r := rowWith(t, colRows(h), "Import recipes")
	for _, right := range []string{"", "◌2m", "≈1 ?2 ◌52m 38%"} {
		r.Right = right
		for w := 22; w < 40; w++ {
			if got := ansi.Strip(h.m.drawListRow(r, w, true, false, false)); !strings.Contains(got, "no sta") || ansi.StringWidth(got) != w {
				t.Errorf("%d wide with %q: %q", w, right, got)
			}
		}
	}
}

func TestNewAndClosedSessionsWhileUsingTheList(t *testing.T) {
	h, step, to := baysWindow(t, fiveStages[:4]...)
	h.m.Focus(BlockList)
	to(fiveStages...)
	wantLaid(t, h, "a new one is last", "SESSIONS 5 | BUILDING 2 | 1:t1 | 3:t3 | TESTING 1 | 4:t4 | PASSED 1 | 2:t2 | OTHER SESSIONS 1 | 5:t5=plan")
	tabs, projects := staged(fiveStages...)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(tabs[:4:4], tabs[5]), Projects: projects, Project: "p"})
	wantLaid(t, h, "t4 has closed", "SESSIONS 4 | BUILDING 2 | 1:t1 | 3:t3 | PASSED 1 | 2:t2 | OTHER SESSIONS 1 | 4:t5=plan")
	h.m.Focus(BlockTerminal)
	step(baysRest)
	h.update(workingTickMsg{})
	wantLaid(t, h, "after", "SESSIONS 4 | PLANNING 1 | 4:t5 | BUILDING 2 | 1:t1 | 3:t3 | PASSED 1 | 2:t2")
}

func TestNumberKeysAndNextFollowTheList(t *testing.T) {
	h, _, _ := baysWindow(t, fiveStages...)
	for n := 1; n <= 5; n++ {
		h.m.do(keys.Action("go-to-tab-" + strconv.Itoa(n)))
		if got, want := h.m.Selection().Tab, "t"+strconv.Itoa(n); got != want {
			t.Errorf("number %d opened %s, want %s", n, got, want)
		}
	}
	var got []string
	for range 5 {
		got = append(got, h.m.Selection().Tab)
		h.m.walk(1)
	}
	if want := []string{"t5", "t1", "t3", "t4", "t2"}; !slices.Equal(got, want) {
		t.Errorf("next goes %v, want %v", got, want)
	}
	for tab, want := range map[string]string{"t5": "t1", "t3": "t4", "t2": "t4"} {
		if got := nextRow(h.m, tab); got != want {
			t.Errorf("closing %s goes to %s, want %s", tab, got, want)
		}
	}
}

func TestStageHeadingsFold(t *testing.T) {
	h, _, _ := baysWindow(t, fiveStages...)
	tabs, projects := staged(fiveStages...)
	tabs[3].State, tabs[3].NeedsYou = "needs_you", "which?"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p"})
	h.m.shell.list.fold(h.m, bayGroup+stage.Build)
	r := rowWith(t, colRows(h), "BUILDING")
	if r.Left != "BUILDING 2" || r.Symbol != "▸" || r.Right != "●1" {
		t.Errorf("folded, the heading is %q %q %q", r.Symbol, r.Left, r.Right)
	}
	if got := laid(h); strings.Contains(got, "t3") || !strings.Contains(got, "t4") {
		t.Errorf("folding BUILDING left %s", got)
	}
	h.m.shell.list.fold(h.m, "sessions")
	wantLaid(t, h, "SESSIONS folded", "SESSIONS 5")
}

func TestMovingUpAndDownIsOffWhileGrouped(t *testing.T) {
	h, _, _ := baysWindow(t, fiveStages...)
	h.m.SelectTab("t3")
	h.srv.take()
	h.m.do(keys.MoveTabEarlier)
	h.srv.none(t, protocol.TypeMove)
	if !strings.Contains(h.m.notice, "grouped by stage") {
		t.Errorf("the bottom bar says %q", h.m.notice)
	}
}

// Two that come while the list is in use keep the places they came in.
func TestNewSessionsDontChangePlaces(t *testing.T) {
	h, _, to := baysWindow(t, stage.Build)
	h.m.Focus(BlockList)
	to(stage.Build, "", "")
	to(stage.Build, "", stage.Plan)
	wantLaid(t, h, "the second has a stage first", "SESSIONS 3 | BUILDING 1 | 1:t1 | OTHER SESSIONS 2 | 2:t2 | 3:t3=plan")
	h.press("j")
	tabs, projects := staged(stage.Build, stage.Plan, stage.Plan)
	tabs[3].State = "working"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p"})
	wantLaid(t, h, "the second starts working", "SESSIONS 3 | BUILDING 1 | 2:t1 | OTHER SESSIONS 2 | 3:t2=plan | 1:t3=plan")
}

// A server that has just started lists the window at the top level first, and
// has no stages for a few seconds.
func TestRowsStayWhenTheServerRestarts(t *testing.T) {
	for _, focus := range []BlockID{BlockList, BlockTerminal} {
		h, step, to := baysWindow(t, fiveStages...)
		h.m.SelectTab("t1")
		to(fiveStages...)
		h.m.Focus(focus)
		step(time.Hour)
		h.update(serverGoneMsg{gen: h.m.gen})
		h.srv = newFake()
		h.update(reconnectedMsg{srv: h.srv})
		tabs, projects := staged("", "", "", "", "")
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects})
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p"})
		const waiting = "SESSIONS 5 | PLANNING 1 | 5:t5=no stage | BUILDING 2 | 1:t1=no stage | 3:t3=no stage | TESTING 1 | 4:t4=no stage | PASSED 1 | 2:t2=no stage"
		wantLaid(t, h, "just started", waiting)
		to(stage.Build, stage.Build, stage.Build, "", stage.Plan)
		if got := laid(h); !strings.Contains(got, "PASSED 1 | 2:t2=build") {
			t.Errorf("one still to come: %s", got)
		}
		if focus == BlockList {
			continue
		}
		step(baysAgain)
		h.update(workingTickMsg{})
		wantLaid(t, h, "one never comes back", "SESSIONS 5 | PLANNING 1 | 5:t5 | BUILDING 3 | 1:t1 | 2:t2 | 3:t3 | OTHER SESSIONS 1 | 4:t4")
	}
}

// The pointer's moves along a row never reach Update, and count all the same.
func TestThePointerMovingAlongARowHoldsIt(t *testing.T) {
	h, step, to := baysWindow(t, fiveStages...)
	x, y := h.inBlock(BlockList, "Import recipes")
	for i := range 4 {
		step(2 * time.Second)
		if msg := Filter(h.m, tea.MouseMotionMsg{X: x + i, Y: y}); msg != nil {
			h.update(msg)
		} else if i == 0 {
			t.Fatal("the first move should reach the window")
		}
	}
	step(2 * time.Second)
	to(afterEdit...)
	wantLaid(t, h, "two seconds after the last move", heldLaid)
	step(time.Second)
	h.update(workingTickMsg{})
	wantLaid(t, h, "three", movedLaid)
}

func TestTheOpenSessionUnderAFoldedStage(t *testing.T) {
	h, _, _ := baysWindow(t, fiveStages...)
	h.m.SelectTab("t4")
	h.m.shell.list.fold(h.m, bayGroup+stage.Test)
	h.m.Focus(BlockList)
	if r, _ := h.m.shell.list.row(colRows(h)); r.Group != bayGroup+stage.Test {
		t.Errorf("the cursor is on %q, want the heading the open session is folded under", r.Left)
	}
	h.m.walk(1)
	if got := h.m.Selection().Tab; got != "t2" {
		t.Errorf("next goes to %s, want t2, the one after the heading", got)
	}
}

func TestAWaitingRowSaysSoFoldedAndRenamed(t *testing.T) {
	h, _, to := baysWindow(t, fiveStages...)
	h.m.SelectTab("t2")
	h.m.Focus(BlockList)
	to(afterEdit...)
	h.press("r")
	if x, y := h.inBlock(BlockList, "Import recipes"); !strings.Contains(ansi.Strip(h.view()[y])[x:], " build") {
		t.Errorf("being renamed it's %q", ansi.Strip(h.view()[y]))
	}
	h.press("esc")
	h.m.shell.list.fold(h.m, bayGroup+stage.Passed)
	if r := rowWith(t, colRows(h), "PASSED"); r.Right != "1 moving" {
		t.Errorf("folded, the heading's right is %q", r.Right)
	}
}

// Focus mode and the main agent's row are as they are without the headings.
func TestGroupedWithFocusModeAndTheMainAgent(t *testing.T) {
	h, _, _ := baysWindow(t, fiveStages...)
	above := func() (out []listRow) {
		rows := colRows(h)
		return rows[:slices.IndexFunc(rows, func(r listRow) bool { return r.Group == "sessions" })]
	}
	with := above()
	if i := slices.IndexFunc(with, func(r listRow) bool { return r.Kind == lrHarness && r.Tab == "m" }); i < 0 {
		t.Error("the main agent has no row of its own")
	}
	h.m.do(keys.GroupByStage)
	if without := above(); !slices.Equal(with, without) {
		t.Errorf("the rows over SESSIONS changed:\n%v\n%v", colLefts(with), colLefts(without))
	}
	h.m.do(keys.GroupByStage)
	tabs, projects := staged(fiveStages...)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p", FocusMode: &protocol.Focus{Project: "p"}})
	wantLaid(t, h, "in focus mode", fiveLaid)
}

// A decision's mark is a button, where it's drawn, on a row waiting to move too.
func TestDecisionMarkOnARowWaitingToMove(t *testing.T) {
	h, _, _ := baysWindow(t, fiveStages...)
	h.m.Focus(BlockList)
	tabs, projects := staged(afterEdit...)
	tabs[2].Attention = []protocol.Attention{{Source: decisionsPlugin, Text: "Which one?", Mark: "◆"}}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: projects, Project: "p"})
	x, y := h.inBlock(BlockList, "Import recipes")
	rect, _, _ := h.m.blockPlace(BlockList)
	row := ansi.Strip(h.view()[y])
	at := columnOf(ansi.Cut(row, x, rect.X+rect.W), "◆")
	if at < 0 || !strings.Contains(row, "build") {
		t.Fatalf("the row is %q", row)
	}
	rows := colRows(h)
	r := rowWith(t, rows, "Import recipes")
	in, _ := h.m.blockRect(BlockList)
	for _, off := range []int{-1, 0, 1} {
		if got, want := h.m.shell.list.decisionAt(h.m, r, len(rows), x+at+off-in.X-1), off == 0; got != want {
			t.Errorf("%d from the mark, on it is %v", off, got)
		}
	}
}

// TestNeverUnderALaterBayUnsaid runs made-up mornings: stages going on and
// back, keys, clicks, the pointer and pauses. A session under a later heading
// than its stage always says its stage as drawn, and no row changes place
// while the list is in use.
func TestNeverUnderALaterBayUnsaid(t *testing.T) {
	const runs, stepsEach = 40, 60
	rank := func(of string) int { return slices.Index(bayOrder, of) }
	late, checked, still := 0, 0, 0
	for seed := range uint64(runs) {
		rnd := rand.New(rand.NewPCG(seed, 5))
		now := make([]string, 8)
		for i := range now {
			now[i] = bayOrder[rnd.IntN(len(bayOrder))]
		}
		h, step, to := baysWindow(t, now...)
		tabsIn := func() (out []string) {
			for _, r := range colRows(h) {
				if r.Kind == lrSession {
					out = append(out, r.Tab)
				}
			}
			return out
		}
		var last time.Time
		for i := range stepsEach {
			before, input := tabsIn(), true
			if len(now) < 12 && rnd.IntN(8) == 0 {
				// They're last, in the order they came, and push nothing.
				now = append(now, "")
				input = false
				use := h.m.baysHeld()
				to(now...)
				if after := tabsIn(); use && !slices.Equal(after, append(before, "t"+strconv.Itoa(len(now)))) {
					t.Fatalf("run %d, step %d: a new session moved rows: %v then %v", seed, i, before, after)
				}
				continue
			}
			focused := h.m.shell.focus == BlockList
			switch what := rnd.IntN(10); what {
			case 0, 1, 2, 3:
				now[rnd.IntN(len(now))] = bayOrder[rnd.IntN(len(bayOrder))]
				to(now...)
				input = false
			case 4:
				step(time.Duration(rnd.IntN(5000)) * time.Millisecond)
				h.update(workingTickMsg{})
				input = false
			case 5:
				h.m.Focus([]BlockID{BlockList, BlockTerminal}[rnd.IntN(2)])
				h.update(workingTickMsg{})
				input, focused = false, focused && h.m.shell.focus == BlockList
			case 6:
				if focused {
					h.press("j")
					last = h.m.now()
				}
			case 7:
				rect, _ := h.m.blockRect(BlockList)
				h.update(tea.MouseMotionMsg{X: rect.X + 3, Y: rect.Y + 3})
				last = h.m.now()
			case 8:
				h.m.walk(1)
				last = h.m.now()
				h.update(workingTickMsg{})
			case 9:
				h.press("ctrl+b", "esc")
			}
			if focused || input || h.m.now().Sub(last) < baysRest {
				still++
				if after := tabsIn(); !slices.Equal(before, after) {
					t.Fatalf("run %d, step %d: rows moved while the list was used: %v then %v", seed, i, before, after)
				}
			}
			under := "?"
			for _, r := range colRows(h) {
				if r.isBay() {
					under = strings.TrimPrefix(r.Group, bayGroup)
				}
				if r.Kind != lrSession {
					continue
				}
				n, _ := strconv.Atoi(r.Tab[1:])
				real := now[n-1]
				checked++
				if real == under {
					continue
				}
				if rank(under) > rank(real) {
					late++
				}
				word := real
				if word == "" {
					word = noStage
				}
				if got := ansi.Strip(h.m.drawListRow(r, 34, true, false, false)); !strings.Contains(got, " "+word) {
					t.Fatalf("run %d, step %d: under %q its row doesn't say %q: %q", seed, i, under, word, got)
				}
			}
		}
	}
	if late == 0 || still == 0 {
		t.Fatalf("nothing was tried: %d late, %d still", late, still)
	}
	t.Logf("%d rows checked, %d of them under a later heading and saying so, none unsaid; %d steps with the list in use, no row moved", checked, late, still)
}

// BenchmarkBays is column 2 with 40 sessions in its project, by parent and by
// stage: drawing the list, a key pressed in it with the drawing after, and
// the look after each message at whether rows can move.
func BenchmarkBays(b *testing.B) {
	for _, by := range []string{"parent", "stage"} {
		window := func(b *testing.B) *Model {
			m := busyWindow(b, 0)
			tabs := scaledTabs(m.now(), 40)
			for i := range tabs {
				tabs[i].ProjectID, tabs[i].Stage = "p3", bayOrder[i%len(bayOrder)]
			}
			m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: m.projects, Project: "p3"}})
			m.shell.list.bays.on = by == "stage"
			m.Update(workingTickMsg{})
			if m.grouped() != (by == "stage") || len(m.shell.list.rows(m)) < 40 {
				b.Fatal("not the list to time")
			}
			return m
		}
		b.Run("draw/"+by, func(b *testing.B) {
			m := window(b)
			r, _ := m.blockRect(BlockList)
			for b.Loop() {
				done := m.keepAnswers()
				m.shell.list.View(m, r.W-2, r.H-2, false)
				done()
			}
		})
		b.Run("key/"+by, func(b *testing.B) {
			m := window(b)
			m.kept.on = true
			m.Focus(BlockList)
			for i := 0; b.Loop(); i++ {
				m.Update(key([]string{"j", "k"}[i%2]))
				m.View()
			}
		})
		b.Run("pointer/"+by, func(b *testing.B) {
			m := window(b)
			m.kept.on = true
			r, _ := m.blockRect(BlockList)
			for i := 0; b.Loop(); i++ {
				move := tea.MouseMotionMsg{X: r.X + 3, Y: r.Y + 12 + i%2}
				if Filter(m, move) != nil {
					m.Update(move)
				}
				m.View()
			}
		})
		b.Run("settle/"+by, func(b *testing.B) {
			m := window(b)
			for b.Loop() {
				m.settleBays(workingTickMsg{})
			}
		})
	}
}

// The list as it's drawn, for the idea's own drawing.
func TestBaysAsDrawn(t *testing.T) {
	h, _, _ := baysWindow(t, fiveStages...)
	r, _ := h.m.blockRect(BlockList)
	var got []string
	for _, line := range strings.Split(h.m.shell.list.View(h.m, r.W-2, r.H-2, false), "\n") {
		got = append(got, strings.TrimRight(ansi.Strip(line), " "))
	}
	i := slices.IndexFunc(got, func(s string) bool { return strings.Contains(s, "SESSIONS 5") })
	want := []string{" PLANNING 1", " 5 Offline mode", " BUILDING 2", " 1 Login page", " 3 Fix the map", " TESTING 1", " 4 Photo upload", " PASSED 1", " 2 Import recipes"}
	if i < 0 {
		t.Fatalf("no SESSIONS in %q", got)
	}
	for n, w := range want {
		if i+1+n >= len(got) || !strings.HasPrefix(got[i+1+n], w) {
			t.Fatalf("drawn:\n%s\nwant after SESSIONS:\n%s", strings.Join(got[i:], "\n"), strings.Join(want, "\n"))
		}
	}
}
