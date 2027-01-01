package decisions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
)

const shopTabs = `[{"id":"t1","number":1,"name":"api","kind":"claude","session":"s1","project":"/src/shop","projectId":"p1","projectName":"Shop","state":"done"},{"id":"t2","number":2,"name":"web","kind":"claude","session":"s2","project":"/src/shop","projectId":"p1","projectName":"Shop","state":"working"},{"id":"top","number":3,"name":"odd jobs","kind":"claude","session":"s3","project":"/src/shop","state":"done"}]`

// calledWith are the calls serve made to InOut's method, waiting for n.
func calledWith(t *testing.T, r *paneRig, method string, n int) []map[string]any {
	t.Helper()
	var got []map[string]any
	for range 500 {
		got = nil
		for _, m := range requests(t, r.out) {
			if m.Method == method {
				var p map[string]any
				json.Unmarshal(m.Params, &p)
				got = append(got, p)
			}
		}
		if len(got) >= n {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%d calls of %s, want %d: %v", len(got), method, n, got)
	return nil
}

func steps(projects, tabs map[string]any) map[string]any {
	return map[string]any{"projects": projects, "tabs": tabs, "default": 2.0, "kept": map[string]any{}}
}

// InOut has every step after it starts, and after each change it asks for.
func TestInOutHasEveryStep(t *testing.T) {
	r := startServe(t, shopTabs)
	none := map[string]any{}
	eq(t, "at the start", calledWith(t, r, "decides/steps", 1)[0], steps(none, none))
	for i, c := range []struct {
		set, want map[string]any
	}{
		{map[string]any{"project": "p1", "step": 3}, steps(map[string]any{"p1": 3.0}, none)},
		{map[string]any{"tab": "top", "step": 4}, steps(map[string]any{"p1": 3.0}, map[string]any{"top": 4.0})},
		{map[string]any{"tab": "top", "step": 9}, steps(map[string]any{"p1": 3.0}, map[string]any{"top": 4.0})},
		{map[string]any{"project": "p1", "step": 0}, steps(none, map[string]any{"top": 4.0})},
	} {
		r.notify("decides/set", c.set)
		eq(t, "after a change", calledWith(t, r, "decides/steps", i+2)[i+1], c.want)
	}
	if got := threshold.NewSteps(r.dir).For("top", ""); got != 4 {
		t.Errorf("stored step %d, want 4", got)
	}
	r.notify("tab/closed", map[string]any{"id": "top"})
	eq(t, "after the tab closed", calledWith(t, r, "decides/steps", 6)[5], steps(none, none))
}

func TestAnInOutThatDoesntKnowOfStepsIsAskedOnce(t *testing.T) {
	host := &refusingHost{}
	k := newStepKeeper(threshold.NewSteps(t.TempDir()), host, func() map[string]tabRecord { return nil }, func() {})
	k.Start()
	k.push()
	eq(t, "calls", host.calls, 1)
}

type refusingHost struct{ calls int }

func (h *refusingHost) Call(string, any, any) error {
	h.calls++
	return &rpcError{Code: codeNoMethod, Message: "no method"}
}

// A session is told of a change with its next prompt: at once when it is at
// rest, else once its turn has ended, as InOut hands text over at a stop too.
func TestARunningSessionIsToldItsStepChanged(t *testing.T) {
	restQuickly(t)
	r := startServe(t, shopTabs)
	calledWith(t, r, "decides/steps", 1)
	r.notify("decides/set", map[string]any{"project": "p1", "step": 3})
	const three = "Decisions: this session is now on step 3, All but what's hard to undo. You can take your own calls on anything else."
	got := calledWith(t, r, "claude/deliver", 1)
	first := got[0]["id"].(string)
	eq(t, "told", got[0], map[string]any{"tab": "t1", "session": "s1", "id": first, "text": three})
	time.Sleep(50 * time.Millisecond)
	if n := len(calledWith(t, r, "claude/deliver", 1)); n != 1 {
		t.Fatalf("%d told, want only the one at rest", n)
	}
	// Work left in the background keeps InOut's state at working.
	r.notify("claude/stop", map[string]any{"tab": "t2", "session": "s2"})
	got = calledWith(t, r, "claude/deliver", 2)
	eq(t, "then the other", got[1]["tab"], any("t2"))

	// Told once it has been handed over, it isn't told again.
	r.notify("claude/delivered", map[string]any{"tab": "t2", "session": "s2", "ids": []any{got[1]["id"]}})
	r.notify("claude/state", map[string]any{"tab": "t2", "session": "s2", "state": "working"})
	r.notify("claude/state", map[string]any{"tab": "t2", "session": "s2", "state": "done"})
	// One put back before the session read of it has nothing to be told.
	r.notify("decides/set", map[string]any{"project": "p1", "step": 0})
	eq(t, "taken back", calledWith(t, r, "claude/takeBack", 1)[0], map[string]any{"tab": "t1", "id": first})
	got = calledWith(t, r, "claude/deliver", 3)
	if len(got) != 3 || got[2]["tab"] != "t2" || !strings.Contains(got[2]["text"].(string), "step 2") {
		t.Errorf("told %v, want t2 told of step 2 last", got[2:])
	}
}

func restQuickly(t *testing.T) {
	was := restSoon
	restSoon = time.Millisecond
	t.Cleanup(func() { restSoon = was })
}

func TestWhatASessionIsTold(t *testing.T) {
	for step, want := range map[threshold.Step]string{
		1: "Decisions: this session is now on step 1, Nothing. Ask about every decision.",
		2: "Decisions: this session is now on step 2, The easy ones. You can take your own calls on what's easy to undo.",
		4: "Decisions: this session is now on step 4, Everything it can. You can take your own calls on everything that stays on this Mac.",
	} {
		eq(t, "told", tellText(step), want)
	}
}

// A new conversation starts on its step, so it is told of no change.
func TestAClearedSessionIsntTold(t *testing.T) {
	restQuickly(t)
	r := startServe(t, shopTabs)
	calledWith(t, r, "decides/steps", 1)
	r.notify("decides/set", map[string]any{"tab": "t2", "step": 4})
	calledWith(t, r, "decides/steps", 2)
	r.notify("claude/sessionStart", map[string]any{"tab": "t2", "session": "s9", "source": "clear"})
	for range 500 {
		if _, waits := threshold.NewSteps(r.dir).Told("t2"); !waits {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.notify("claude/state", map[string]any{"tab": "t2", "session": "s9", "state": "done"})
	time.Sleep(50 * time.Millisecond)
	for _, m := range requests(t, r.out) {
		if m.Method == "claude/deliver" {
			t.Errorf("told: %s", m.Params)
		}
	}
	if got := threshold.NewSteps(r.dir).For("t2", "p1"); got != 4 {
		t.Errorf("after /clear it is on step %d, want 4", got)
	}
}

// Only a pane InOut opened can move a step, or say yes to a session asking for
// a higher one.
func TestOnlyAPaneInOutOpenedChangesAStep(t *testing.T) {
	was := fromInOut
	fromInOut = realFromInOut // this test isn't InOut
	t.Cleanup(func() { fromInOut = was })
	r := startServe(t, shopTabs)
	r.add("shop-0123abcd", askFor(4))
	p := r.connectAs(pane.Hello{Mode: "tab"})
	p.act(pane.Action{Do: "step", Project: "p1", Tab: "t1"})
	p.until("the refusal", func(s pane.Snapshot) bool { return strings.Contains(s.Notice, "only a pane InOut opened") })
	p.act(pane.Action{Do: "choose", Folder: filepath.Join(r.home, ".claude", "decisions", "shop-0123abcd"), ID: "d1", Option: 1})
	waitReady(t, r)
	r.connect("w1").act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	waitSent(t, r, 1)
	handedOver(t, r)
	p.until("what the user is told", func(s pane.Snapshot) bool { return strings.Contains(s.Notice, "its step didn't change") })
	if got := threshold.NewSteps(r.dir).For("t1", "p1"); got != threshold.DefaultStep {
		t.Errorf("the session raised itself to step %d", got)
	}
}

// handedOver is InOut giving t1 the newest answer it has for it.
func handedOver(t *testing.T, r *paneRig) {
	t.Helper()
	all := delivered(t, r)
	var p struct{ ID string }
	json.Unmarshal(all[len(all)-1].Params, &p)
	r.notify("claude/delivered", map[string]any{"tab": "t1", "session": "s1", "ids": []string{p.ID}})
}

func untilTrue(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func waitSent(t *testing.T, r *paneRig, n int) {
	t.Helper()
	untilTrue(t, "the send", func() bool { return len(delivered(t, r)) >= n })
}

func waitReady(t *testing.T, r *paneRig) {
	t.Helper()
	untilTrue(t, "the answer", func() bool { return shopState(r, "d1") == "ready" })
}

func waitStep(r *paneRig, tab, project string, want threshold.Step) {
	for range 200 {
		if threshold.NewSteps(r.dir).For(tab, project) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func askFor(step int) store.Decision {
	return store.Decision{Kind: "go-ahead", Title: "Let this session decide more", Session: "s1", Tab: "t1", Project: "/src/shop", ProjectID: "p1", Impact: "easy-to-undo", AskStep: step,
		Options: []store.Option{{ID: 1, Label: tools.AskStepYes(threshold.Step(step))}, {ID: 2, Label: "No"}}, Recommendation: &store.Recommendation{Option: 1, Reason: "r"}}
}

func shopState(r *paneRig, id string) string {
	d, err := store.Open(filepath.Join(r.home, ".claude", "decisions", "shop-0123abcd")).Read(id)
	if err != nil {
		return ""
	}
	return d.State
}

func delivered(t *testing.T, r *paneRig) (got []message) {
	for _, m := range requests(t, r.out) {
		if m.Method == "claude/deliver" && !strings.Contains(string(m.Params), `"step-`) {
			got = append(got, m)
		}
	}
	return got
}

// The user's yes in a pane raises that session's step alone, once it has gone. A no, or
// a yes with a condition, doesn't.
func TestAYesInThePaneRaisesTheSessionsStep(t *testing.T) {
	for name, c := range map[string]struct {
		act  pane.Action
		want threshold.Step
	}{
		"yes":                {pane.Action{Do: "choose", Option: 1}, 4},
		"no":                 {pane.Action{Do: "choose", Option: 2}, 2},
		"yes, conditionally": {pane.Action{Do: "condition", Option: 1, Text: "only today"}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			r := startServe(t, shopTabs)
			r.add("shop-0123abcd", askFor(4))
			p := r.connect("w1")
			r.notify("panel/opened", map[string]any{"panel": "decisions", "tab": "t1", "window": "w1"})
			p.until("the decision", func(s pane.Snapshot) bool { return len(s.Decisions) == 1 })
			c.act.Folder, c.act.ID = filepath.Join(r.home, ".claude", "decisions", "shop-0123abcd"), "d1"
			p.act(c.act)
			waitReady(t, r)
			if got := threshold.NewSteps(r.dir).For("t1", "p1"); got != 2 {
				t.Errorf("on step %d before it was sent", got)
			}
			p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
			p.until("what was sent", func(s pane.Snapshot) bool { return strings.Contains(s.Notice, "nswer") })
			waitSent(t, r, 1)
			if got := threshold.NewSteps(r.dir).For("t1", "p1"); got != 2 {
				t.Errorf("on step %d before the session had the answer", got)
			}
			handedOver(t, r)
			waitStep(r, "t1", "p1", c.want)
			if c.want == 4 {
				p.until("what it decides now", func(s pane.Snapshot) bool { return s.Notice == "The session now decides everything it can." })
			}
			time.Sleep(50 * time.Millisecond)
			s := threshold.NewSteps(r.dir)
			if s.For("t1", "p1") != c.want || s.For("t2", "p1") != 2 {
				t.Errorf("t1 is on %d, want %d, and t2 on %d, want 2", s.For("t1", "p1"), c.want, s.For("t2", "p1"))
			}
			if _, waits := s.Told("t1"); waits {
				t.Error("the session has the yes and is told again")
			}
		})
	}
}

func TestTheStepsAreMovedToTheirProjectsAsServeStarts(t *testing.T) {
	home, dir := t.TempDir(), shortDir(t)
	if err := os.WriteFile(filepath.Join(dir, "steps.json"), []byte(`{"/src/shop":3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := startServeIn(t, home, dir, shopTabs, nil)
	eq(t, "steps", calledWith(t, r, "decides/steps", 1)[0], steps(map[string]any{"p1": 3.0}, map[string]any{"top": 3.0}))
	for _, m := range requests(t, r.out) {
		if m.Method == "claude/deliver" {
			t.Errorf("a session was told of a step it was on already: %s", m.Params)
		}
	}
}

// keeperRig is a stepKeeper over tabs, with a host that takes everything.
func keeperRig(t *testing.T, tabs ...tabRecord) (*stepKeeper, *fakeHost, map[string]tabRecord) {
	t.Helper()
	restQuickly(t)
	m := map[string]tabRecord{}
	for _, tab := range tabs {
		m[tab.ID] = tab
	}
	host := &fakeHost{}
	return newStepKeeper(threshold.NewSteps(t.TempDir()), host, func() map[string]tabRecord { return m }, func() {}), host, m
}

func told(host *fakeHost, n int) []map[string]any {
	for range 100 {
		if len(host.with("claude/deliver", "")) >= n {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	return host.with("claude/deliver", "")
}

var resting = tabRecord{ID: "t1", Kind: "claude", Session: "s1", ProjectID: "p1", State: "done"}

// The same change twice is told twice, under ids of their own: InOut drops the
// same words under one it has handed over.
func TestTheSameStepAgainIsToldAgain(t *testing.T) {
	k, host, _ := keeperRig(t, resting)
	k.Start()
	k.Set("", "t1", 3)
	one := told(host, 1)
	k.Delivered("t1", []string{one[0]["id"].(string)})
	if step, err := k.Granted("t1", 4); step != 4 || err != nil {
		t.Fatal(step, err)
	}
	k.Set("", "t1", 3)
	two := told(host, 2)
	if len(two) != 2 || two[0]["text"] != two[1]["text"] || two[0]["id"] == two[1]["id"] {
		t.Errorf("told %v, want the same line under two ids", two)
	}
}

// What t in a pane says it did, which the user reads: what is decided, by name.
func TestChangingAStepInThePaneSaysWhatItDecides(t *testing.T) {
	k, _, _ := keeperRig(t, resting)
	k.Start()
	for _, want := range []string{
		"This project now decides all but what's hard to undo. Claude takes its own calls on anything else.",
		"This project now decides everything it can. Claude takes its own calls on everything that stays on this Mac.",
		"This project now decides nothing. Claude takes none of its own calls. This session keeps its own: it decides everything it can.",
	} {
		if strings.Contains(want, "keeps its own") {
			k.Set("", "t1", 4)
		}
		said, err := k.Next("p1", "t1")
		if err != nil || said != want {
			t.Errorf("said %q %v, want %q", said, err, want)
		}
	}
	if said, err := k.Next("", "t1"); err != nil || said != "This session now decides nothing. Claude takes none of its own calls." {
		t.Errorf("said %q %v", said, err)
	}
}

// A yes never lowers a session put on a higher step since it asked.
func TestALateYesDoesntLower(t *testing.T) {
	k, _, _ := keeperRig(t, resting)
	k.Start()
	k.Set("p1", "", 4)
	if step, err := k.Granted("t1", 3); step != 4 || err != nil || k.steps.Own("t1") {
		t.Errorf("on %d %v, want it left on its project's 4", step, err)
	}
}

// A session InOut brings back after the plugin has started is told then, not after
// its next turn.
func TestASessionThatComesBackLaterIsTold(t *testing.T) {
	k, host, tabs := keeperRig(t)
	k.steps.SetTab("t1", 3)
	k.steps.SetTold("t1", threshold.Told{Knows: 2, ID: tellID("t1", 3)})
	k.Start()
	tabs["t1"] = resting
	k.Seen(resting)
	if got := told(host, 1); len(got) != 1 || !strings.Contains(got[0]["text"].(string), "step 3") {
		t.Errorf("told %v, want step 3", got)
	}
}

func TestALineInOutGaveBackIsLeftAgain(t *testing.T) {
	k, host, _ := keeperRig(t, resting)
	k.Start()
	k.Set("", "t1", 3)
	k.Undelivered("t1", []string{told(host, 1)[0]["id"].(string)})
	if got := told(host, 2); len(got) != 2 {
		t.Errorf("told %v, want it left again", got)
	}
}

// An event of a tab's Claude can come before the tab does, when its project isn't
// known. That is no change of step.
func TestATabKnownOnlyByItsClaudeHasNotChanged(t *testing.T) {
	k, host, tabs := keeperRig(t)
	k.steps.SetProject("p1", 4)
	tabs["t1"] = tabRecord{ID: "t1", Session: "s1", State: "done"}
	k.Set("p2", "", 3)
	tabs["t1"] = resting
	k.Seen(resting)
	time.Sleep(50 * time.Millisecond)
	if got := host.with("claude/deliver", ""); len(got) != 0 {
		t.Errorf("told %v of a step it was always on", got)
	}
}

func TestAProjectInTwoRepositoriesGetsTheLowerOldStep(t *testing.T) {
	for range 20 {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "steps.json"), []byte(`{"/a":4,"/b":1}`), 0o600)
		tabs := map[string]tabRecord{"t1": {ID: "t1", Kind: "claude", Project: "/a", ProjectID: "p1"}, "t2": {ID: "t2", Kind: "claude", Project: "/b", ProjectID: "p1"}}
		k := newStepKeeper(threshold.NewSteps(dir), &fakeHost{}, func() map[string]tabRecord { return tabs }, func() {})
		k.Start()
		if got := k.steps.For("", "p1"); got != 1 {
			t.Fatalf("on step %d, want the lower", got)
		}
	}
}

// A yes InOut hands back hasn't raised anything, and sent again it still counts.
// Changed to a no, it doesn't.
func TestAYesHandedBackDoesntCountUntilItArrives(t *testing.T) {
	for option, want := range map[int]threshold.Step{1: 4, 2: 2} {
		r := startServe(t, shopTabs)
		r.add("shop-0123abcd", askFor(4))
		p := r.connect("w1")
		r.notify("panel/opened", map[string]any{"panel": "decisions", "tab": "t1", "window": "w1"})
		p.until("the decision", func(s pane.Snapshot) bool { return len(s.Decisions) == 1 })
		folder := filepath.Join(r.home, ".claude", "decisions", "shop-0123abcd")
		p.act(pane.Action{Do: "choose", Option: 1, Folder: folder, ID: "d1"})
		waitReady(t, r)
		p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
		p.until("the send", func(s pane.Snapshot) bool { return strings.Contains(s.Notice, "nswer") })
		waitSent(t, r, 1)
		var sent struct{ ID string }
		json.Unmarshal(delivered(t, r)[0].Params, &sent)
		r.notify("claude/undelivered", map[string]any{"tab": "t1", "ids": []string{sent.ID}, "reason": "dropped"})
		p.until("it back", func(s pane.Snapshot) bool { return s.Decisions[0].HeldFor == nil && s.Decisions[0].State == "ready" })
		if option == 2 {
			p.act(pane.Action{Do: "choose", Option: 2, Folder: folder, ID: "d1"})
			p.until("the no", func(s pane.Snapshot) bool {
				a := s.Decisions[0].Answer
				return a != nil && a.Option != nil && *a.Option == 2
			})
		}
		p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
		waitSent(t, r, 2)
		if got := threshold.NewSteps(r.dir).For("t1", "p1"); got != 2 {
			t.Errorf("on step %d with nothing handed over", got)
		}
		handedOver(t, r)
		waitStep(r, "t1", "p1", want)
		if got := threshold.NewSteps(r.dir).For("t1", "p1"); got != want {
			t.Errorf("option %d left it on step %d, want %d", option, got, want)
		}
	}
}

// A Stop that a hook turns down keeps Claude going with no new prompt. InOut says
// it is working again, so nothing is left for it until it next stops.
func TestAStopTurnedDownIsntTheEndOfATurn(t *testing.T) {
	restQuickly(t)
	r := startServe(t, shopTabs)
	calledWith(t, r, "decides/steps", 1)
	r.notify("claude/stop", map[string]any{"tab": "t2", "session": "s2"})
	r.notify("claude/state", map[string]any{"tab": "t2", "session": "s2", "state": "done"})
	r.notify("claude/state", map[string]any{"tab": "t2", "session": "s2", "state": "working"})
	time.Sleep(50 * time.Millisecond)
	r.notify("decides/set", map[string]any{"tab": "t2", "step": 4})
	calledWith(t, r, "decides/steps", 2)
	time.Sleep(50 * time.Millisecond)
	for _, m := range requests(t, r.out) {
		if m.Method == "claude/deliver" {
			t.Fatalf("told in the middle of a turn: %s", m.Params)
		}
	}
	r.notify("claude/stop", map[string]any{"tab": "t2", "session": "s2"})
	calledWith(t, r, "claude/deliver", 1)
}

// A resumed session waits for a prompt, though InOut has no state for it yet.
func TestAResumedSessionIsToldBeforeItsNextTurn(t *testing.T) {
	restQuickly(t)
	r := startServe(t, strings.ReplaceAll(shopTabs, `"state":"working"`, `"state":""`))
	calledWith(t, r, "decides/steps", 1)
	r.notify("decides/set", map[string]any{"tab": "t2", "step": 4})
	calledWith(t, r, "decides/steps", 2)
	r.notify("claude/sessionStart", map[string]any{"tab": "t2", "session": "s2", "source": "resume"})
	calledWith(t, r, "claude/deliver", 1)
}

// InOut says in the tab's record that an agent moved it, so it is never on the
// project's higher step, and InOut is sent why it has one of its own.
func TestInOutIsToldWhyAMovedSessionHasItsOwnStep(t *testing.T) {
	r := startServe(t, shopTabs)
	calledWith(t, r, "decides/steps", 1)
	r.notify("decides/set", map[string]any{"project": "p2", "step": 4})
	calledWith(t, r, "decides/steps", 2)
	r.notify("tab/changed", map[string]any{"tab": map[string]any{"id": "t1", "number": 1, "name": "api", "kind": "claude", "session": "s1", "state": "done", "projectId": "p2",
		"placed": map[string]any{"how": "moved", "by": "main", "was": "p1", "at": 5}}})
	eq(t, "after the move", calledWith(t, r, "decides/steps", 3)[2], map[string]any{
		"projects": map[string]any{"p2": 4.0}, "tabs": map[string]any{"t1": 2.0}, "default": 2.0, "kept": map[string]any{"t1": "moved"}})
	time.Sleep(50 * time.Millisecond)
	for _, m := range requests(t, r.out) {
		if m.Method == "claude/deliver" {
			t.Errorf("told of a change it didn't have: %s", m.Params)
		}
	}
}

// An event of its Claude's can come before the tab itself when the plugin starts.
// That says nothing of who put it where it is.
func TestAKeptStepOutlivesAClaudeSeenBeforeItsTab(t *testing.T) {
	k, _, tabs := keeperRig(t)
	k.steps.SetProject("b", 4)
	k.steps.SetProject("c", 4)
	k.steps.Place("t1", "b", threshold.Placed{How: "moved", Was: "a", At: 1}, "")
	moved := threshold.Placed{How: "moved", Was: "b", At: 2}
	k.steps.Place("t1", "c", moved, "")
	tabs["t1"] = tabRecord{ID: "t1", Session: "s1", State: "done"}
	k.Start()
	tabs["t1"] = tabRecord{ID: "t1", Kind: "claude", ProjectID: "c", Placed: moved}
	k.Seen(tabs["t1"])
	if got := k.steps.For("t1", "c"); got != 2 {
		t.Errorf("on step %d, want the 2 it kept", got)
	}
}

// A starter InOut brings back later still limits what it started.
func TestAStarterThatComesBackLaterCounts(t *testing.T) {
	k, _, tabs := keeperRig(t)
	k.steps.SetProject("low", 1)
	tabs["new"] = tabRecord{ID: "new", Kind: "claude", ProjectID: "fresh", Placed: threshold.Placed{How: "started", By: "old", At: 1}}
	k.Start()
	tabs["old"] = tabRecord{ID: "old", Kind: "claude", ProjectID: "low"}
	k.Seen(tabs["old"])
	if got := k.steps.For("new", "fresh"); got != 1 {
		t.Errorf("on step %d, want its starter's 1", got)
	}
}

// A starter the person has moved up since, both with the plugin off.
func TestAStarterMovedUpSinceCountsAsItWas(t *testing.T) {
	k, _, tabs := keeperRig(t)
	k.steps.SetProject("low", 1)
	k.steps.Place("t1", "low", threshold.Placed{}, "")
	tabs["t1"] = tabRecord{ID: "t1", Kind: "claude", ProjectID: "fresh"}
	tabs["new"] = tabRecord{ID: "new", Kind: "claude", ProjectID: "fresh", Placed: threshold.Placed{How: "started", By: "t1", At: 1}}
	k.Start()
	if got := k.steps.For("new", "fresh"); got != 1 {
		t.Errorf("on step %d, want the 1 its starter was on", got)
	}
	// Once started, it goes by the step it is on.
	tabs["next"] = tabRecord{ID: "next", Kind: "claude", ProjectID: "fresh", Placed: threshold.Placed{How: "started", By: "t1", At: 2}}
	k.Seen(tabs["next"])
	if got := k.steps.For("next", "fresh"); got != 2 {
		t.Errorf("on step %d, want 2", got)
	}
}

// A starts B, B starts C, and A is seen last.
func TestAChainIsWorkedOutWhenItsFirstIsSeen(t *testing.T) {
	for held, want := range map[threshold.Step]threshold.Step{1: 1, 0: 4} {
		k, _, tabs := keeperRig(t)
		k.steps.SetProject("set", 4)
		k.steps.SetProject("low", 2)
		tabs["b"] = tabRecord{ID: "b", Kind: "claude", ProjectID: "low", Placed: threshold.Placed{How: "started", By: "a", At: 1}}
		tabs["c"] = tabRecord{ID: "c", Kind: "claude", ProjectID: "set", Placed: threshold.Placed{How: "started", By: "b", At: 2}}
		k.Start()
		if got := k.steps.For("c", "set"); got != 2 {
			t.Errorf("before that, on step %d, want 2", got)
		}
		if held != 0 {
			k.steps.SetTab("a", held)
		}
		tabs["a"] = tabRecord{ID: "a", Kind: "claude", ProjectID: "set"}
		k.Seen(tabs["a"])
		if got := k.steps.For("c", "set"); got != want {
			t.Errorf("the first's own %d: the last is on step %d, want %d", held, got, want)
		}
	}
}

// The starter's own move can be later than what it started.
func TestAStarterMovedAfterItStartedOneIsKnownAtStart(t *testing.T) {
	k, _, tabs := keeperRig(t)
	k.steps.SetProject("set", 4)
	tabs["new"] = tabRecord{ID: "new", Kind: "claude", ProjectID: "set", Placed: threshold.Placed{How: "started", By: "s", At: 1}}
	tabs["s"] = tabRecord{ID: "s", Kind: "claude", ProjectID: "set", Placed: threshold.Placed{How: "moved", By: "x", Was: "set", At: 2}}
	k.Start()
	if got := k.steps.For("new", "set"); got != 4 {
		t.Errorf("on step %d, want the project's 4", got)
	}
}

// InOut tells the person of a step that goes up, so a session whose starter isn't
// known only as the plugin hasn't taken in the tabs yet isn't sent as held.
func TestNothingIsSentBeforeTheTabsAreTakenIn(t *testing.T) {
	k, host, tabs := keeperRig(t)
	k.steps.SetProject("set", 4)
	c := tabRecord{ID: "c", Kind: "claude", ProjectID: "set", Placed: threshold.Placed{How: "started", By: "s", At: 1}}
	tabs["c"] = c
	k.Seen(c)
	time.Sleep(50 * time.Millisecond)
	tabs["s"] = tabRecord{ID: "s", Kind: "claude", ProjectID: "set"}
	k.Start()
	sent := host.with("decides/steps", "")
	if len(sent) != 1 || len(sent[0]["tabs"].(map[string]any)) != 0 {
		t.Errorf("InOut was sent %v, want once, with none held", sent)
	}
}

// With an InOut that always says who, one it says nothing of is held.
func TestAnInOutThatSaysWhoHasTheUnknownHeld(t *testing.T) {
	was := initParams
	t.Cleanup(func() { initParams = was })
	for init, want := range map[string]map[string]any{
		`{}`:              {"tabs": map[string]any{}, "kept": map[string]any{}},
		`{"placed":true}`: {"tabs": map[string]any{"t9": 2.0}, "kept": map[string]any{"t9": "unknown"}},
	} {
		initParams = init
		r := startServe(t, shopTabs)
		calledWith(t, r, "decides/steps", 1)
		r.notify("decides/set", map[string]any{"project": "p9", "step": 4})
		calledWith(t, r, "decides/steps", 2)
		tab := map[string]any{"id": "t9", "number": 9, "name": "new", "kind": "claude", "session": "s9", "state": "done", "projectId": "p9"}
		r.notify("tab/changed", map[string]any{"tab": tab})
		// The person's step for a project is sent whether or not the tab is held.
		r.notify("decides/set", map[string]any{"project": "p8", "step": 1})
		var last map[string]any
		waitFor(t, "p8's step", func() bool {
			sent := calledWith(t, r, "decides/steps", 3)
			last = sent[len(sent)-1]
			return last["projects"].(map[string]any)["p8"] == 1.0
		})
		eq(t, init+" tabs", last["tabs"], want["tabs"])
		eq(t, init+" kept", last["kept"], want["kept"])
	}
}

// A closed starter is still named. A session holds what it started to its own step,
// and a plain shell was never one, so what it started is held as well as to its own.
func TestAClosedStarterHoldsWhatItStarted(t *testing.T) {
	for _, c := range []struct {
		kind string
		own  threshold.Step
		want threshold.Step
	}{{"claude", 1, 1}, {"claude", 0, 4}, {"shell", 0, 2}, {"command", 0, 2}, {"shell", 1, 1}, {"shell", 4, 2}} {
		k, _, tabs := keeperRig(t)
		k.steps.SaysWho(true)
		k.steps.SetProject("set", 4)
		tabs["s"] = tabRecord{ID: "s", Kind: c.kind, ProjectID: "set", Placed: threshold.Placed{How: "user", At: 2}}
		k.Start()
		if c.own != 0 {
			k.steps.SetTab("s", c.own)
		}
		delete(tabs, "s")
		k.Closed("s")
		tabs["n"] = tabRecord{ID: "n", Kind: "claude", ProjectID: "set", Placed: threshold.Placed{How: "started", By: "s", At: 3}}
		k.Seen(tabs["n"])
		if got := k.steps.For("n", "set"); got != c.want {
			t.Errorf("%+v: on step %d", c, got)
		}
	}
}

// Claude typed in a shell is a session from then, and stays known once it ends.
func TestAShellCountsOnceItIsASession(t *testing.T) {
	k, _, tabs := keeperRig(t)
	k.steps.SaysWho(true)
	k.steps.SetProject("low", 1)
	k.steps.SetProject("set", 4)
	tab := tabRecord{ID: "s", Kind: "shell", ProjectID: "low", Placed: threshold.Placed{How: "user", At: 2}}
	k.Start()
	for _, kind := range []string{"shell", "claude", "shell"} {
		tab.Kind = kind
		tabs["s"] = tab
		k.Seen(tab)
	}
	tab.ProjectID, tab.Placed = "set", threshold.Placed{How: "moved", By: "x", Was: "low", At: 3}
	tabs["s"] = tab
	k.Seen(tab)
	tab.Kind = "claude"
	k.Seen(tab)
	if got := k.steps.For("s", "set"); got != 1 {
		t.Errorf("on step %d, want the 1 it was on", got)
	}
}

// Codex in a shell or a command tab asks as that tab, which is held like a session.
func TestAShellAnAgentPutThereIsHeld(t *testing.T) {
	for _, kind := range []string{"shell", "command"} {
		for _, says := range []bool{true, false} {
			k, _, tabs := keeperRig(t)
			k.steps.SaysWho(says)
			k.steps.SetProject("low", 1)
			k.steps.SetProject("set", 4)
			put := func(id, kind, project string, p threshold.Placed) {
				tabs[id] = tabRecord{ID: id, Kind: kind, ProjectID: project, Placed: p}
				k.Seen(tabs[id])
			}
			mine := threshold.Placed{}
			if says {
				mine = threshold.Placed{How: "user", At: 2}
			}
			k.Start()
			put("a", "claude", "set", mine)
			k.steps.SetTab("a", 1)
			put("started", kind, "set", threshold.Placed{How: "started", By: "a", At: 3})
			put("moved", kind, "low", mine)
			put("moved", kind, "set", threshold.Placed{How: "moved", By: "a", Was: "low", At: 4})
			put("theirs", kind, "set", mine)
			for id, want := range map[string]threshold.Step{"started": 1, "moved": 1, "theirs": 4} {
				if got := k.steps.For(id, "set"); got != want {
					t.Errorf("%s %s, says %v: on step %d, want %d", kind, id, says, got, want)
				}
			}
		}
	}
}

// An InOut that doesn't say who has what a shell starts as it was: by the project it
// is in, and the shell's step where that has none.
func TestAnOlderInOutHasWhatAShellStartsAsBefore(t *testing.T) {
	k, _, tabs := keeperRig(t)
	k.steps.SetProject("low", 1)
	k.steps.SetProject("set", 4)
	k.Start()
	tabs["s"] = tabRecord{ID: "s", Kind: "shell", ProjectID: "low"}
	k.Seen(tabs["s"])
	for project, want := range map[string]threshold.Step{"none": 1, "set": 4} {
		tab := tabRecord{ID: "in-" + project, Kind: "claude", ProjectID: project, Placed: threshold.Placed{How: "started", By: "s", At: 3}}
		tabs[tab.ID] = tab
		k.Seen(tab)
		if got := k.steps.For(tab.ID, project); got != want {
			t.Errorf("in %q: on step %d, want %d", project, got, want)
		}
	}
}

// A shell's first Claude is a new session, so with nobody known to have typed it, it
// is held as one. So is a later one there, once InOut can't say who it was.
func TestAShellsFirstClaudeWithNobodyKnownIsHeld(t *testing.T) {
	user := threshold.Placed{How: "user", At: 2}
	for _, c := range []struct {
		before string
		placed threshold.Placed
		want   threshold.Step
	}{{"shell", threshold.Placed{}, 2}, {"shell", user, 4}, {"claude", threshold.Placed{}, 2}, {"claude", user, 4}} {
		k, _, tabs := keeperRig(t)
		k.steps.SaysWho(true)
		k.steps.SetProject("set", 4)
		k.Start()
		see := func(kind string, p threshold.Placed) {
			tabs["s"] = tabRecord{ID: "s", Kind: kind, ProjectID: "set", Placed: p}
			k.Seen(tabs["s"])
		}
		see(c.before, user)
		see("shell", user)
		see("claude", c.placed)
		if got := k.steps.For("s", "set"); got != c.want {
			t.Errorf("%+v: on step %d", c, got)
		}
		see("claude", threshold.Placed{How: "user", At: 9})
		if got := k.steps.For("s", "set"); got != 4 {
			t.Errorf("%+v: on step %d once it's the person's, want 4", c, got)
		}
	}
}
