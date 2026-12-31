package pane

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The decisions tab: its three views, where it is when it comes into view,
// its hints and the mouse.

// inOut is a stand-in for InOut that keeps each call and refuses the ops in
// refuse.
type inOut struct {
	mu     sync.Mutex
	calls  []map[string]any
	refuse map[string]bool
	sock   string
	// repo is every tab's git root.
	repo string
}

func newInOut(t *testing.T) *inOut {
	t.Helper()
	dir, err := os.MkdirTemp("", "p")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	x := &inOut{refuse: map[string]bool{}, sock: filepath.Join(dir, "s")}
	ln, err := net.Listen("unix", x.sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadBytes('\n')
			var m map[string]any
			json.Unmarshal(line, &m)
			x.mu.Lock()
			x.calls = append(x.calls, m)
			op, _ := m["op"].(string)
			reply := `{"type":"reply","data":"ok"}`
			if op == "whoami" {
				reply = fmt.Sprintf(`{"type":"reply","data":{"id":"t","repo":%q}}`, x.repo)
			}
			if x.refuse[op] {
				reply = fmt.Sprintf(`{"type":"reply","error":"no %s here"}`, op)
			}
			x.mu.Unlock()
			c.Write([]byte(reply + "\n"))
			c.Close()
		}
	}()
	return x
}

func (x *inOut) setRefuse(op string, on bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.refuse[op] = on
}

// count is how many calls of op came.
func (x *inOut) count(op string) int {
	x.mu.Lock()
	defer x.mu.Unlock()
	n := 0
	for _, c := range x.calls {
		if c["op"] == op {
			n++
		}
	}
	return n
}

// lastHints is the hints InOut was sent last, as "key label".
func (x *inOut) lastHints() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, c := range slices.Backward(x.calls) {
		if c["op"] != "tab-hints" {
			continue
		}
		args, _ := c["args"].(map[string]any)
		hs, _ := args["hints"].([]any)
		var out []string
		for _, h := range hs {
			m, _ := h.(map[string]any)
			out = append(out, fmt.Sprint(m["key"], " ", m["label"]))
		}
		return strings.Join(out, " · ")
	}
	return ""
}

// tabRig is the tab at a size with a stand-in InOut and what each list
// sends.
type tabRig struct {
	t              *testing.T
	m              tea.Model
	in             *inOut
	waiting, board *acts
	scans          int
	quit           bool
}

func tabAt(t *testing.T, w, h int) *tabRig {
	t.Helper()
	r := &tabRig{t: t, in: newInOut(t), waiting: &acts{}, board: &acts{}}
	m := NewTab(Config{Socket: r.in.sock, Tab: "dec", Act: r.waiting.act}, r.board.act, func() ([]DashDecision, bool) {
		r.scans++
		return dashFixture(), r.scans == 1
	})
	m.waiting.now = func() time.Time { return overlayNow }
	m.board.now, m.dash.now = m.waiting.now, dashNow
	r.m = m
	r.send(tea.WindowSizeMsg{Width: w, Height: h})
	return r
}

// tabOn is the tab at a size, in view, with s from serve on both lists.
func tabOn(t *testing.T, w, h int, s Snapshot) *tabRig {
	t.Helper()
	r := tabAt(t, w, h)
	r.snap(s)
	r.send(tea.FocusMsg{})
	return r
}

// waitingOn is tabOn, gone on to Waiting by its name.
func waitingOn(t *testing.T, w, h int, s Snapshot) *tabRig {
	t.Helper()
	r := tabOn(t, w, h, s)
	m, cmd := r.tab().show(viewWaiting)
	r.m, r.quit = runCmds(m, cmd, r.quit)
	return r
}

func (r *tabRig) send(msgs ...tea.Msg) {
	r.t.Helper()
	for _, msg := range msgs {
		m, cmd := r.m.Update(msg)
		r.m, r.quit = runCmds(m, cmd, r.quit)
	}
}

func (r *tabRig) press(keys ...string) {
	r.t.Helper()
	for _, k := range keys {
		r.send(key(k))
	}
}

func (r *tabRig) typed(s string) {
	r.t.Helper()
	for _, c := range s {
		r.press(string(c))
	}
}

func (r *tabRig) snap(s Snapshot) {
	r.t.Helper()
	r.send(viewMsg{viewWaiting, s}, viewMsg{viewBoard, s})
}

func (r *tabRig) click(x, y int) {
	r.t.Helper()
	r.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

func (r *tabRig) wheel(x, y, by int) {
	r.t.Helper()
	b := tea.MouseWheelDown
	if by < 0 {
		b = tea.MouseWheelUp
	}
	r.send(tea.MouseWheelMsg{X: x, Y: y, Button: b})
}

func (r *tabRig) tab() TabModel { return r.m.(TabModel) }

// find is where text is first drawn.
func (r *tabRig) find(text string) (x, y int) {
	r.t.Helper()
	for y, l := range lines(r.m) {
		if i := strings.Index(l, text); i >= 0 {
			return DisplayWidth(l[:i]), y
		}
	}
	r.t.Fatalf("no %q in\n%s", text, view(r.m))
	return 0, 0
}

// looks is how many times the tab marked a look at Claude's calls.
func (r *tabRig) looks() int {
	n := 0
	for _, a := range []*acts{r.waiting, r.board} {
		a.mu.Lock()
		for _, x := range a.got {
			if x.Do == "looked" {
				n++
			}
		}
		a.mu.Unlock()
	}
	return n
}

// here is s with the user on tab id, with no new showing.
func here(s Snapshot, id string) Snapshot {
	ov := *s.Overlay
	ov.Here = id
	s.Overlay = &ov
	return s
}

var showings int

// came is s as serve sends it once the user has come to the tab from session tab
// id: with a mark no other showing had.
func came(s Snapshot, id string) Snapshot {
	showings++
	s = here(s, id)
	s.Overlay.Shown = fmt.Sprint("showing ", showings)
	return s
}

// since is s in a later snapshot of the same showing as like.
func since(s, like Snapshot) Snapshot {
	s = here(s, like.Overlay.Here)
	s.Overlay.Shown = like.Overlay.Shown
	return s
}

// sizes is the float at its biggest and in a small window.
var sizes = [][2]int{{137, 40}, {84, 23}}

// The first line and g.

func TestGGoesRoundTheViews(t *testing.T) {
	r := waitingOn(t, 137, 40, twoSnap())
	for _, want := range []struct {
		view tabView
		has  string
	}{{viewBoard, "BY PROJECT"}, {viewDash, "The"}, {viewWaiting, "Overlay · tab 3"}} {
		r.press("g")
		if r.tab().view != want.view {
			t.Fatalf("on view %d, want %d", r.tab().view, want.view)
		}
		if want.view != viewDash && !strings.Contains(view(r.m), want.has) {
			t.Errorf("no %q in\n%s", want.has, view(r.m))
		}
		if l := lines(r.m)[0]; l != "Dashboard   Waiting 2   Big picture    g  next view   G  previous" {
			t.Errorf("first line %q", l)
		}
		for i, seg := range []int{0, 2, 4} { // in the order of the views
			if st := r.tab().lines()[0].Segs[seg].Style; st.Bold != (tabView(i) == want.view) {
				t.Errorf("on view %d, name %d is %+v", want.view, i, st)
			}
		}
	}
}

func TestGIsNothingInAnOpenDecisionAndALetterInABox(t *testing.T) {
	r := waitingOn(t, 137, 40, twoSnap())
	r.press("enter", "g")
	if r.tab().view != viewWaiting || r.tab().waiting.panel == nil {
		t.Fatalf("g moved:\n%s", view(r.m))
	}
	r.press("a", "g")
	if p := r.tab().waiting.panel; p == nil || p.Draft != "g" {
		t.Errorf("panel %+v", p)
	}
}

func TestNothingQuits(t *testing.T) {
	r := waitingOn(t, 137, 40, twoSnap())
	for range viewCount {
		r.press("q", "esc")
		r.send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		r.press("g")
	}
	if r.quit {
		t.Error("the program quit")
	}
}

// Both lists.

func TestAMessageGoesToItsOwnView(t *testing.T) {
	r := tabAt(t, 137, 40)
	r.send(viewMsg{viewBoard, twoSnap()})
	if r.tab().waiting.have || !r.tab().board.have {
		t.Errorf("waiting has it %v, board %v", r.tab().waiting.have, r.tab().board.have)
	}
	r.send(viewMsg{viewWaiting, twoSnap()})
	r.press("g", "g", "s")
	eq(t, "the big picture's connection sent", r.board.got, []Action{{Do: "send", Tab: "t3", Session: "A"}})
	for _, x := range r.waiting.got {
		if x.Do != "looked" {
			t.Errorf("waiting sent %+v", x)
		}
	}
}

func TestOnlyTheViewShowingIsInView(t *testing.T) {
	r := waitingOn(t, 137, 40, twoSnap())
	check := func(when string, waiting, board bool) {
		t.Helper()
		if w, b := r.tab().waiting.blurred, r.tab().board.blurred; w == waiting || b == board {
			t.Errorf("%s: waiting blurred %v, board blurred %v", when, w, b)
		}
	}
	check("at first", true, false)
	r.press("g")
	check("big picture", false, true)
	r.press("g")
	check("dashboard", false, false)
	r.press("g")
	check("round again", true, false)
	r.send(tea.BlurMsg{})
	check("out of view", false, false)
	r.send(tea.FocusMsg{})
	check("back", true, false)
}

func TestADraftIsInBothLists(t *testing.T) {
	for _, start := range []tabView{viewWaiting, viewBoard} {
		r := waitingOn(t, 137, 40, twoSnap())
		r.send(tea.KeyPressMsg{Code: tea.KeyDown})
		r.press("up")
		other := viewBoard
		if start == viewBoard {
			r.press("g")
			other = viewWaiting
		}
		r.press("enter", "1", "c")
		r.typed("on Fridays")
		// Leaving the box and the decision for the other loses nothing.
		r.press("esc", "esc")
		x, y := r.find([]string{"Waiting 2", "Big picture"}[other-1])
		r.click(x, y)
		if r.tab().view != other || r.tab().list().panel != nil {
			t.Fatalf("from %d: on view %d:\n%s", start, r.tab().view, view(r.m))
		}
		if l := rowOf(t, r.m, "d1"); !strings.Contains(l, "draft") {
			t.Errorf("from %d: row %q", start, l)
		}
		r.press("enter", "1", "c")
		if p := r.tab().list().panel; p == nil || p.ID != "d1" || p.Picked != 1 || p.Box != "condition" || p.Draft != "on Fridays" {
			t.Fatalf("from %d: opened as %+v", start, p)
		}
		// Finished there, it's a draft in neither.
		r.press("enter", "enter")
		r.click(r.find([]string{"Waiting 2", "Big picture"}[start-1]))
		if l := rowOf(t, r.m, "d1"); strings.Contains(l, "draft") {
			t.Errorf("from %d: row %q after sending", start, l)
		}
	}
}

// Looks at Claude's calls.

func TestOneLookForEachTimeInView(t *testing.T) {
	r := tabAt(t, 137, 40)
	r.snap(overlayFixture())
	if n := r.looks(); n != 0 {
		t.Fatalf("%d looks before anyone came", n)
	}
	r.send(tea.FocusMsg{})
	if n := r.looks(); n != 0 {
		t.Fatalf("%d looks from the Dashboard, which has no calls on it", n)
	}
	r.press("g", "g", "g", "g", "j")
	r.snap(overlayFixture())
	if n := r.looks(); n != 1 {
		t.Errorf("%d looks in one time in view", n)
	}
	r.send(tea.BlurMsg{})
	if n := r.looks(); n != 1 {
		t.Errorf("%d looks after leaving", n)
	}
	// The next time it opens on the Dashboard, over the list the user left: no look
	// until the user goes to a list.
	for _, late := range []bool{false, true} {
		was := r.looks()
		s := came(overlayFixture(), "t3")
		if late {
			r.send(tea.FocusMsg{}, tea.FocusMsg{})
			r.snap(s)
		} else {
			r.snap(s)
			r.send(tea.FocusMsg{}, tea.FocusMsg{})
		}
		r.send(tea.BlurMsg{})
		if n := r.looks(); r.tab().view != viewDash || n != was {
			t.Errorf("late %v: view %d, %d looks after %d", late, r.tab().view, n, was)
		}
		r.send(tea.FocusMsg{})
		r.press("g", "j")
		r.send(tea.BlurMsg{})
		if n := r.looks(); n != was+1 {
			t.Errorf("late %v: %d looks after going to a list, want %d", late, n, was+1)
		}
	}
}

// A program that started in view isn't told so.
func TestAKeyIsALookWhenNoFocusCame(t *testing.T) {
	r := tabAt(t, 137, 40)
	r.press("g", "j")
	if n := r.looks(); n != 0 {
		t.Fatalf("%d looks with nothing listed", n)
	}
	r.snap(overlayFixture())
	r.press("j", "k")
	if n := r.looks(); n != 1 {
		t.Errorf("%d looks", n)
	}
}

// Coming into view.

// It opens on the Dashboard every time, with the lists as they were.
func TestFromTheSameSessionTheListsAreAsTheyWere(t *testing.T) {
	r := waitingOn(t, 137, 40, came(twoSnap(), "t3"))
	r.press("g", "j", "enter", "3", "a")
	r.typed("half")
	// Serve's news comes before the focus-in, or after it.
	for _, before := range []bool{true, false} {
		r.send(tea.BlurMsg{})
		again := came(twoSnap(), "t3")
		if before {
			r.snap(again)
		}
		r.send(tea.FocusMsg{})
		if !before {
			r.snap(again)
		}
		if r.tab().view != viewDash {
			t.Errorf("view %d, want the Dashboard", r.tab().view)
		}
		r.press("G", "enter")
		if p := r.tab().board.panel; r.tab().view != viewBoard || p == nil || p.ID != "d2" || p.Picked != 3 || p.Box != "ask" || p.Draft != "half" {
			t.Errorf("view %d, panel %+v", r.tab().view, p)
		}
	}
	r.press("esc", "b")
	r.send(tea.BlurMsg{}, tea.FocusMsg{})
	r.snap(came(twoSnap(), "t3"))
	if got := r.tab().board.ring; got != "row:/f/d2/d2" {
		t.Errorf("ring %q, want the row the user was on", got)
	}
}

func TestFromAnotherSessionTheListsAreOnItsFirst(t *testing.T) {
	for _, from := range []tabView{viewWaiting, viewBoard, viewDash} {
		for _, before := range []bool{true, false} {
			r := waitingOn(t, 137, 40, came(twoSnap(), "t3"))
			for range (from + viewCount - viewWaiting) % viewCount {
				r.press("g")
			}
			if from != viewDash {
				r.press("enter", "a")
				r.typed("half")
			}
			r.send(tea.BlurMsg{})
			next := came(twoSnap(), "t5")
			if before {
				r.snap(next)
			}
			r.send(tea.FocusMsg{})
			if !before {
				if r.tab().view != from || from == viewWaiting && r.tab().waiting.panel == nil {
					t.Errorf("from %d: moved on the focus-in alone", from)
				}
				r.snap(next)
			}
			if r.tab().view != viewDash || !r.tab().waiting.blurred || !r.tab().board.blurred {
				t.Fatalf("from %d, before %v: view %d, want the Dashboard", from, before, r.tab().view)
			}
			r.press("g")
			if o := r.tab().waiting; r.tab().view != viewWaiting || o.panel != nil || o.ring != "row:/f/d2/d2" || o.blurred || !r.tab().board.blurred {
				t.Fatalf("from %d, before %v: view %d, panel %+v, ring %q, blurred %v", from, before, r.tab().view, o.panel, o.ring, o.blurred)
			}
			if from == viewDash {
				continue
			}
			if l := rowOf(t, r.m, "d1"); !strings.Contains(l, "draft") {
				t.Errorf("from %d: row %q", from, l)
			}
			// The box is open as it was, to carry on typing in.
			r.press("j", "enter")
			r.typed(" typed")
			if p := r.tab().waiting.panel; p == nil || p.Box != "ask" || p.Draft != "half typed" {
				t.Errorf("from %d: panel %+v", from, p)
			}
		}
	}
}

// From t3, away to t5 and straight back: what serve last said of where the user is
// can be old at the focus-in, and mustn't close the open decision.
func TestAnOldSessionAtTheFocusInMovesNothing(t *testing.T) {
	first := came(twoSnap(), "t3")
	r := waitingOn(t, 137, 40, first)
	r.press("down", "enter", "a")
	r.typed("half")
	r.send(tea.BlurMsg{})
	old := since(twoSnap(), first)
	old.Overlay.Here = "t5"
	r.snap(old)
	r.send(tea.FocusMsg{})
	r.snap(came(twoSnap(), "t3"))
	r.press("g", "enter")
	if p := r.tab().waiting.panel; p == nil || p.Draft != "half" {
		t.Errorf("panel %+v", p)
	}
}

// Each showing places it once: the list moving on later doesn't.
func TestAShowingPlacesItOnce(t *testing.T) {
	first := came(twoSnap(), "t3")
	r := waitingOn(t, 137, 40, first)
	later := since(twoSnap(), first)
	later.Overlay.Here = "t5"
	r.snap(later)
	if got := r.tab().waiting.ring; got != "row:/f/d1/d1" {
		t.Errorf("ring %q", got)
	}
}

// Serve can hear of a session's tab after the showing: it's placed then.
func TestASessionServeLearnsOfLaterPlacesIt(t *testing.T) {
	first := came(twoSnap(), "")
	r := waitingOn(t, 137, 40, first)
	known := since(twoSnap(), first)
	known.Overlay.Here = "t5"
	r.snap(known)
	if got := r.tab().waiting.ring; got != "row:/f/d2/d2" {
		t.Errorf("ring %q", got)
	}
}

func TestASessionWithNothingWaitingStartsOnTheFirstRow(t *testing.T) {
	r := waitingOn(t, 137, 40, came(twoSnap(), "t5"))
	if got := r.tab().waiting.ring; got != "row:/f/d2/d2" {
		t.Fatalf("ring starts on %q", got)
	}
	r.send(tea.BlurMsg{}, tea.FocusMsg{})
	r.snap(came(twoSnap(), "t9"))
	if got := r.tab().waiting.ring; got != "row:/f/d1/d1" {
		t.Errorf("ring %q, want the first row", got)
	}
}

func TestASessionHeardOfLateMovesItUntilAKey(t *testing.T) {
	start := func() *tabRig {
		r := waitingOn(t, 137, 40, came(twoSnap(), "t3"))
		r.press("g")
		r.send(tea.BlurMsg{}, tea.FocusMsg{})
		return r
	}
	r := start()
	r.snap(came(twoSnap(), "t5"))
	if r.tab().view != viewDash || r.tab().waiting.ring != "row:/f/d2/d2" {
		t.Errorf("view %d, ring %q, want tab 5's", r.tab().view, r.tab().waiting.ring)
	}
	for name, act := range map[string]tea.Msg{"paste": tea.PasteMsg{Content: "x"}, "key": key("up"), "click": tea.MouseClickMsg{X: 130, Y: 39, Button: tea.MouseLeft}, "wheel": tea.MouseWheelMsg{Button: tea.MouseWheelUp}} {
		r := start()
		r.send(act)
		r.snap(came(twoSnap(), "t5"))
		if r.tab().view != viewBoard {
			t.Errorf("moved after a %s", name)
		}
		// The next time in view opens on the Dashboard again.
		r.send(tea.BlurMsg{}, tea.FocusMsg{})
		r.snap(came(twoSnap(), "t5"))
		if r.tab().view != viewDash {
			t.Errorf("on view %d after a %s and back", r.tab().view, name)
		}
	}
}

func TestAnUnknownSessionMovesNothing(t *testing.T) {
	r := waitingOn(t, 137, 40, came(twoSnap(), "t3"))
	r.press("j")
	r.send(tea.BlurMsg{}, tea.FocusMsg{})
	r.snap(came(twoSnap(), ""))
	if got := r.tab().waiting.ring; got != "row:/f/d2/d2" {
		t.Errorf("ring %q", got)
	}
}

// Both lists start on the session the user is on.
func TestTheFirstSnapshotPlacesBothLists(t *testing.T) {
	r := tabAt(t, 137, 40)
	r.snap(came(twoSnap(), "t5"))
	if w, b := r.tab().waiting.ring, r.tab().board.ring; w != "row:/f/d2/d2" || b != w {
		t.Errorf("waiting on %q, big picture on %q", w, b)
	}
}

// What the user does before serve has said anything counts too.
func TestAKeyBeforeTheSnapshotStopsItMoving(t *testing.T) {
	r := tabAt(t, 137, 40)
	r.send(tea.FocusMsg{})
	r.press("g", "down")
	r.snap(came(twoSnap(), "t5"))
	if r.tab().view != viewWaiting {
		t.Errorf("moved from Waiting to view %d", r.tab().view)
	}

	// Waiting's connection comes back later than the big picture's, with the user
	// typing there.
	r = waitingOn(t, 137, 40, came(twoSnap(), "t3"))
	r.press("g")
	r.send(tea.BlurMsg{}, viewMsg{viewWaiting, Disconnected{}}, viewMsg{viewBoard, Disconnected{}}, tea.FocusMsg{})
	next := came(twoSnap(), "t5")
	r.send(viewMsg{viewBoard, next})
	r.press("enter", "a")
	r.typed("half")
	r.send(viewMsg{viewWaiting, next})
	if p := r.tab().board.panel; r.tab().view != viewBoard || p == nil || p.Draft != "half" {
		t.Errorf("view %d, panel %+v", r.tab().view, p)
	}
}

// Esc.

func TestEscIsHandedBackFromEveryView(t *testing.T) {
	r := waitingOn(t, 137, 40, twoSnap())
	for i := range int(viewCount) {
		r.press("esc")
		if n := r.in.count("esc-unused"); n != i+1 {
			t.Errorf("view %d: %d esc-unused, want %d", i, n, i+1)
		}
		r.press("g")
	}
	r.press("g", "g", "tab", "enter", "esc")
	if r.in.count("esc-unused") != int(viewCount) || r.tab().answering {
		t.Errorf("esc in an open decision: %d calls, open %v", r.in.count("esc-unused"), r.tab().answering)
	}
}

func TestAFailedEscIsSaidAndSendsTheHintsAgain(t *testing.T) {
	for v := range viewCount {
		r := waitingOn(t, 137, 40, twoSnap())
		for range v {
			r.press("g")
		}
		sent := r.in.count("tab-hints")
		r.in.setRefuse("esc-unused", true)
		r.press("esc")
		if !strings.Contains(view(r.m), "no esc-unused here") {
			t.Errorf("view %d says nothing:\n%s", v, view(r.m))
		}
		if n := r.in.count("tab-hints"); n != sent+1 {
			t.Errorf("view %d: hints sent %d times after a failed call, want once", v, n-sent)
		}
		if n := len(lines(r.m)); n > 40 {
			t.Errorf("view %d: %d lines", v, n)
		}
		r.press("down")
		if strings.Contains(view(r.m), "no esc-unused here") {
			t.Errorf("view %d still says it after a key", v)
		}
	}
}

// Hints.

func TestHintsGoToInOutWhenTheyChange(t *testing.T) {
	r := waitingOn(t, 137, 40, twoSnap())
	eq(t, "waiting", r.in.lastHints(), "⏎ open here · p pane · o answer in its session · 1-3 pick · g next view · esc close")
	n := r.in.count("tab-hints")
	r.press("j")
	if got := r.in.count("tab-hints"); got != n {
		t.Errorf("sent again unchanged")
	}
	r.press("enter", "a")
	eq(t, "box", r.in.lastHints(), "⏎ close the box · shift+⏎ new line · ctrl+v paste · esc stop typing")
	r.press("esc", "b", "g", "g")
	eq(t, "dashboard", r.in.lastHints(), "j/k ↑/↓ move · tab/→/l decisions · a answers · c Claude's calls · s superseded · g next view · esc close")
	r.press("tab", "enter")
	eq(t, "settled", r.in.lastHints(), "j/k scroll · t talk · m hide details · o go to the session · esc back to the list")
	n = r.in.count("tab-hints")
	r.send(tea.BlurMsg{}, tea.FocusMsg{})
	if got := r.in.count("tab-hints"); got != n+1 {
		t.Errorf("coming into view sent them %d times, want once", got-n)
	}
}

func TestDashHintsFitInOut(t *testing.T) {
	m := dashAt(t, 100, 30, dashFixture())
	for _, keys := range [][]string{nil, {"down", "down"}, {"enter"}, {"tab"}, {"enter"}} {
		m = press(t, m, keys...)
		hs := m.(DashModel).Hints()
		if len(hs) > maxHints || hs[len(hs)-1].Press != "esc" {
			t.Errorf("hints %v", hs)
		}
		for _, h := range hs {
			if len([]rune(h.Key)) > 20 || len([]rune(h.Label)) > 20 {
				t.Errorf("hint %+v", h)
			}
		}
	}
}

func TestRefusedHintsAreDrawnUntilTaken(t *testing.T) {
	first, longest := hintsFirstWait, hintsLongestWait
	hintsFirstWait, hintsLongestWait = time.Hour, 4*time.Hour
	t.Cleanup(func() { hintsFirstWait, hintsLongestWait = first, longest })
	for _, size := range sizes {
		r := tabAt(t, size[0], size[1])
		r.in.setRefuse("tab-hints", true)
		r.snap(twoSnap())
		r.send(tea.FocusMsg{})
		r.press("g")
		ls := lines(r.m)
		if len(ls) != size[1] || !strings.HasPrefix(ls[len(ls)-1], "⏎ open") || !strings.HasSuffix(ls[len(ls)-1], "esc close") {
			t.Fatalf("%v: %d lines, last %q", size, len(ls), ls[len(ls)-1])
		}
		// They follow the view without asking again before the wait is over.
		n := r.in.count("tab-hints")
		r.press("enter", "a")
		if l := lines(r.m); !strings.HasSuffix(l[len(l)-1], "esc stop typing") || r.in.count("tab-hints") != n {
			t.Errorf("%v: last %q, asked %d more times", size, l[len(l)-1], r.in.count("tab-hints")-n)
		}
		// A wait that isn't the newest does nothing; the newest asks again.
		r.send(hintsAgain{r.tab().hints.seq - 1})
		if r.in.count("tab-hints") != n {
			t.Errorf("%v: an old wait asked", size)
		}
		wait := r.tab().hints.wait
		r.send(hintsAgain{r.tab().hints.seq})
		if r.in.count("tab-hints") != n+1 || r.tab().hints.wait != 2*wait {
			t.Errorf("%v: asked %d times, wait %v then %v", size, r.in.count("tab-hints")-n, wait, r.tab().hints.wait)
		}
		r.send(hintsAgain{r.tab().hints.seq})
		r.send(hintsAgain{r.tab().hints.seq})
		if w := r.tab().hints.wait; w != hintsLongestWait {
			t.Errorf("%v: wait %v, want the longest", size, w)
		}
		r.in.setRefuse("tab-hints", false)
		r.send(hintsAgain{r.tab().hints.seq})
		if strings.Contains(view(r.m), "esc stop typing") || r.tab().hints.wait != 0 {
			t.Errorf("%v: still drawn once taken:\n%s", size, view(r.m))
		}
	}
}

// The dashboard's looks at the files.

func TestTheDashboardScansOnlyWhileItShows(t *testing.T) {
	was := dashEvery
	dashEvery = time.Hour
	t.Cleanup(func() { dashEvery = was })
	r := tabAt(t, 137, 40)
	r.snap(twoSnap())
	if r.scans != 0 {
		t.Fatalf("%d scans before it showed", r.scans)
	}
	r.send(tea.FocusMsg{})
	if r.scans != 1 || !strings.Contains(view(r.m), "alpha") {
		t.Fatalf("%d scans:\n%s", r.scans, view(r.m))
	}
	seq := r.tab().scanSeq
	r.send(dashAgain{seq})
	if r.scans != 2 || !strings.Contains(view(r.m), "alpha") {
		t.Errorf("%d scans after the wait", r.scans)
	}
	r.send(dashAgain{seq})
	if r.scans != 2 {
		t.Error("an old wait scanned")
	}
	r.send(tea.BlurMsg{}, dashAgain{r.tab().scanSeq})
	if r.scans != 2 {
		t.Error("scanned out of view")
	}
	r.send(tea.FocusMsg{})
	if r.scans != 3 {
		t.Errorf("%d scans, want one on coming back", r.scans)
	}
	r.press("g")
	r.send(dashAgain{r.tab().scanSeq})
	if r.scans != 3 {
		t.Error("scanned behind another view")
	}
}

// The mouse.

func TestClicks(t *testing.T) {
	for _, size := range sizes {
		r := waitingOn(t, size[0], size[1], twoSnap())
		at := func(what string) string { return fmt.Sprintf("%v: %s", size, what) }
		r.click(r.find("Keep the old route?"))
		if p := r.tab().waiting.panel; p == nil || p.ID != "d2" {
			t.Fatalf("%s: %+v\n%s", at("row"), p, view(r.m))
		}
		r.click(r.find("3 Push to a fork"))
		if p := r.tab().waiting.panel; p == nil || p.Picked != 3 {
			t.Errorf("%s: %+v", at("option"), p)
		}
		if len(r.in.lastHints()) == 0 || r.looks() != 1 {
			t.Errorf("%s: %d looks", at("option"), r.looks())
		}
		// Off the options, and the right button, do nothing.
		x, y := r.find("Keep the old route?")
		r.click(x, y)
		ox, oy := r.find("1 Push now")
		r.send(tea.MouseClickMsg{X: ox, Y: oy, Button: tea.MouseRight})
		if p := r.tab().waiting.panel; p == nil || p.Picked != 3 {
			t.Errorf("%s: %+v", at("elsewhere"), p)
		}
		// The names are back with the list.
		r.press("esc")
		r.click(r.find("Big picture"))
		if r.tab().view != viewBoard {
			t.Fatalf("%s: view %d", at("name"), r.tab().view)
		}
		r.click(r.find(" d1 "))
		if p := r.tab().board.panel; p == nil || p.ID != "d1" {
			t.Errorf("%s: %+v\n%s", at("big picture row"), p, view(r.m))
		}
		r.press("esc")
		r.click(r.find("Dashboard"))
		if r.tab().view != viewDash || r.tab().board.panel != nil {
			t.Fatalf("%s: view %d", at("Dashboard"), r.tab().view)
		}
		r.click(r.find("Popover"))
		if d := r.tab().dash; !d.focusLeft || !strings.Contains(d.workKey, "Popover") {
			t.Errorf("%s: on %q", at("work"), d.workKey)
		}
		r.click(r.find("Week of 30 Nov"))
		r.click(r.find("Records"))
		if d := r.tab().dash; !strings.Contains(d.workKey, "Records") {
			t.Errorf("%s: on %q\n%s", at("week's work"), d.workKey, view(r.m))
		}
		r.click(r.find("Week of 30 Nov"))
		if strings.Contains(view(r.m), "▸ Records") {
			t.Errorf("%s:\n%s", at("the week stayed open"), view(r.m))
		}
		r.click(r.find("  Dashboard   "))
		r.click(r.find("Where the loader lives"))
		if d := r.tab().dash; d.focusLeft || !r.tab().answering || !strings.HasSuffix(d.selKey, "d2") || !strings.Contains(view(r.m), "Problem of d2") {
			t.Errorf("%s: left %v open %v on %q\n%s", at("decision"), d.focusLeft, r.tab().answering, d.selKey, view(r.m))
		}
	}
}

// The panel's last row says how many more there are, over an option.
func TestAClickOnTheMoreRowPicksNothing(t *testing.T) {
	snap := twoSnap()
	tall(&snap.Overlay.Groups[0].Decisions[0])
	r := waitingOn(t, 84, 9, snap)
	r.press("enter")
	x, y := r.find("more line")
	if y != 7 { // over the keys
		t.Fatalf("more on row %d:\n%s", y, view(r.m))
	}
	r.click(x, y)
	if p := r.tab().waiting.panel; p == nil || p.Picked != 0 {
		t.Errorf("panel %+v", p)
	}
}

// A click on a list that has scrolled opens the row drawn there.
func TestAClickOnAScrolledList(t *testing.T) {
	for _, v := range []tabView{viewWaiting, viewBoard} {
		r := waitingOn(t, 84, 23, manySnap())
		for range v - viewWaiting {
			r.press("g")
		}
		for range 35 {
			r.press("down")
		}
		x, y := r.find("Decision 30 ")
		r.click(x, y)
		if p := r.tab().list().panel; p == nil || p.ID != "d30" {
			t.Errorf("view %d: %+v", v, p)
		}
	}
}

// manySnap is forty decisions in one session, each with a long problem.
func manySnap() Snapshot {
	var ds []Decision
	for i := 1; i <= 40; i++ {
		d := od(fmt.Sprintf("d%d", i), fmt.Sprintf("Decision %d of them", i), impact("hard-to-undo"))
		d.Scenario = strings.Repeat("Something long enough to wrap over a good few rows. ", 120)
		d.Options = []Option{{ID: 1, Label: "Push now"}, {ID: 2, Label: "Wait"}}
		ds = append(ds, d)
	}
	return Snapshot{Overlay: &Overlay{Groups: []OverlayGroup{{Tab: Tab{ID: "t3", Number: 3, Name: "Many"}, Session: "A", Name: "Many", Decisions: ds}}}}
}

func TestTheWheel(t *testing.T) {
	for _, size := range sizes {
		r := waitingOn(t, size[0], size[1], manySnap())
		r.wheel(5, 5, 1)
		r.wheel(5, 5, 1)
		r.wheel(5, 5, -1)
		if got := r.tab().waiting.ring; got != "row:/f/d2/d2" {
			t.Errorf("%v: ring %q, want one row a step", size, got)
		}
		r.press("enter", "tab")
		r.wheel(5, 5, 1)
		if p := r.tab().waiting.panel; p.Scroll != 3 {
			t.Errorf("%v: scrolled %d, want 3", size, p.Scroll)
		}
		r.wheel(5, 5, -1)
		r.wheel(5, 5, -1)
		if p := r.tab().waiting.panel; p.Scroll != 0 {
			t.Errorf("%v: scrolled to %d", size, p.Scroll)
		}
		r.press("b", "g", "g")
	}
}

func TestTheWheelScrollsASettledDecision(t *testing.T) {
	r := waitingOn(t, 84, 12, twoSnap())
	r.press("g", "g", "tab", "enter")
	r.wheel(60, 5, 1)
	if p := r.tab().waiting.panel; p == nil || p.Scroll != wheelRows {
		t.Fatalf("panel %+v, want %d rows a step", p, wheelRows)
	}
	for range 100 {
		r.send(tea.MouseWheelMsg{X: 60, Y: 5, Button: tea.MouseWheelDown})
	}
	m := r.tab().waiting
	if body, h := m.panelBody(*m.panel); m.panel.Scroll != lastScroll(body, h) {
		t.Errorf("at %d, want %d, the end", m.panel.Scroll, lastScroll(body, h))
	}
}

// Everything drawn fits.

func TestTheTabFitsItsSize(t *testing.T) {
	for _, size := range append(slices.Clone(sizes), [2]int{60, 12}, [2]int{20, 3}, [2]int{1, 1}) {
		for _, refused := range []bool{false, true} {
			r := tabAt(t, size[0], size[1])
			r.in.setRefuse("tab-hints", refused)
			r.snap(manySnap())
			r.send(tea.FocusMsg{})
			check := func(what string) {
				t.Helper()
				ls := lines(r.m)
				if len(ls) > size[1] {
					t.Errorf("%v refused %v, %s: %d lines", size, refused, what, len(ls))
				}
				for _, l := range ls {
					if DisplayWidth(l) > size[0] {
						t.Errorf("%v refused %v, %s: %d wide: %q", size, refused, what, DisplayWidth(l), l)
					}
				}
			}
			for v := range viewCount {
				check(fmt.Sprintf("view %d", v))
				if v == viewDash {
					r.press("tab")
				}
				r.press("enter")
				check(fmt.Sprintf("view %d open", v))
				if v != viewDash {
					r.press("a", "w")
					check(fmt.Sprintf("view %d box", v))
					r.press("esc")
				}
				r.press("b", "g")
			}
		}
	}
}

func TestTheTabHearsTheMouseAndFocus(t *testing.T) {
	r := tabAt(t, 84, 23)
	v := r.m.View()
	if v.MouseMode != tea.MouseModeAllMotion || !v.ReportFocus || !v.AltScreen {
		t.Errorf("view asks for mouse %v, focus %v, alt screen %v", v.MouseMode, v.ReportFocus, v.AltScreen)
	}
}

// The error line over the dashboard takes a row, and the rest moves down.
func TestTheErrorOverTheDashboardTakesARow(t *testing.T) {
	r := waitingOn(t, 137, 23, twoSnap())
	r.press("g", "g")
	r.in.setRefuse("esc-unused", true)
	r.press("esc")
	if v := view(r.m); !strings.Contains(v, "no esc-unused here") || !strings.Contains(v, "superseded") {
		t.Fatalf("the last row went:\n%s", v)
	}
	r.click(r.find("Popover"))
	if d := r.tab().dash; !strings.Contains(d.workKey, "Popover") {
		t.Errorf("a click was on %q", d.workKey)
	}
	r.press("esc")
	r.click(r.find("no esc"))
	if r.tab().view != viewDash {
		t.Error("a click on the error went to another view")
	}
}

func TestAClickByTheListOfTheBigPictureDoesNothing(t *testing.T) {
	r := waitingOn(t, 137, 40, twoSnap())
	r.press("g")
	_, y := r.find(" d2 ")
	r.click(130, y)
	if b := r.tab().board; b.panel != nil || b.ring != "row:/f/d1/d1" {
		t.Errorf("ring %q, panel %+v", b.ring, b.panel)
	}
}

// On a short screen the work list scrolls, and a click is on the row drawn.
func TestAClickOnAScrolledWorkList(t *testing.T) {
	r := waitingOn(t, 137, 12, twoSnap())
	r.press("g", "g")
	for range 10 {
		r.press("down")
	}
	if strings.Contains(view(r.m), "  Popover   ") {
		t.Fatalf("nothing scrolled:\n%s", view(r.m))
	}
	r.click(r.find("Week of 30 Nov"))
	if d := r.tab().dash; d.cursor != "wk:2026-11-30" {
		t.Errorf("on %q", d.cursor)
	}
}

// The tab's own hint row isn't part of what is over it.
func TestAClickOnTheHintRowDoesNothing(t *testing.T) {
	for h := 12; h < 40; h += 3 {
		r := tabAt(t, 84, h)
		r.in.setRefuse("tab-hints", true)
		r.snap(panelSnap(tall))
		r.send(tea.FocusMsg{})
		r.press("g", "enter")
		r.click(2, h-1)
		if p := r.tab().waiting.panel; p == nil || p.Picked != 0 {
			t.Errorf("height %d: %+v", h, p)
		}
		r.press("b", "g", "g")
		was := r.tab().dash
		r.click(2, h-1)
		if d := r.tab().dash; d.cursor != was.cursor || d.focusLeft != was.focusLeft {
			t.Errorf("height %d: the dashboard moved to %q", h, d.cursor)
		}
	}
}

// A decision being held isn't listed, and u lists it again.
func TestADraftLastsThroughAHold(t *testing.T) {
	r := waitingOn(t, 137, 40, twoSnap())
	r.press("enter", "1", "a")
	r.typed("half")
	r.press("esc", "x", "enter")
	eq(t, "sent", lastAct(t, r.waiting).Do, "withdraw")
	held := twoSnap()
	held.Overlay.Groups = held.Overlay.Groups[1:]
	held.Overlay.Holds = []Hold{{ID: "h1", Session: "A", Decisions: []string{"d1"}, Keys: []string{"/f/d1/d1"}, Until: overlayNow.Add(5 * time.Second)}}
	r.snap(held)
	r.snap(twoSnap())
	if l := rowOf(t, r.m, "d1"); !strings.Contains(l, "draft") {
		t.Fatalf("row %q once put back", l)
	}
	r.press("k", "enter", "a")
	if p := r.tab().waiting.panel; p.Picked != 1 || p.Draft != "half" {
		t.Errorf("came back as %+v", p)
	}
	r.press("esc", "x", "enter")
	r.snap(held)
	// The hold is over and the decision has gone: so has the draft. Another
	// decision's hold doesn't keep it.
	gone := twoSnap()
	gone.Overlay.Groups = gone.Overlay.Groups[1:]
	gone.Overlay.Holds = []Hold{{ID: "h2", Decisions: []string{"d1"}, Keys: []string{"/g/d1"}, Until: overlayNow.Add(5 * time.Second)}}
	r.snap(gone)
	r.snap(twoSnap())
	if l := rowOf(t, r.m, "d1"); strings.Contains(l, "draft") {
		t.Errorf("row %q after it went", l)
	}
}

// What wasn't part of the answer sent is still there after u.
func TestAQuestionHalfTypedLastsThroughASend(t *testing.T) {
	r := waitingOn(t, 137, 40, twoSnap())
	r.press("enter", "2", "a")
	r.typed("half")
	r.press("esc", "c")
	r.typed("on Fridays")
	r.press("enter")
	eq(t, "sent", lastAct(t, r.waiting).Do, "answer-send")
	back := twoSnap()
	two := 2
	back.Overlay.Groups[0].Decisions[0].State = "ready"
	back.Overlay.Groups[0].Decisions[0].Answer = &Answer{Option: &two, Condition: "on Fridays"}
	r.snap(back)
	if l := rowOf(t, r.m, "d1"); !strings.Contains(l, "draft") {
		t.Errorf("row %q", l)
	}
	// The condition went with it, and shows as the answer's.
	r.press("enter")
	if v := view(r.m); !strings.Contains(v, onFridays) {
		t.Errorf("opened again:\n%s", v)
	}
}

// A file that can't be read for a moment leaves its decision out.
func TestADraftLastsWhileAFileCannotBeRead(t *testing.T) {
	for _, open := range []bool{false, true} {
		r := waitingOn(t, 137, 40, twoSnap())
		r.press("enter", "a")
		r.typed("half")
		if !open {
			r.press("esc", "b")
		}
		bad := twoSnap()
		bad.Unreadable = 1
		bad.Overlay.Groups = bad.Overlay.Groups[1:]
		r.snap(bad)
		r.snap(twoSnap())
		if l := rowOf(t, r.m, "d1"); !strings.Contains(l, "draft") {
			t.Errorf("open %v: row %q", open, l)
		}
	}
}

// The number is the top bar's, which serve sends: the list also has answers
// not sent yet and old decisions from closed sessions.
func TestWaitingIsTheNumberServeSends(t *testing.T) {
	s := twoSnap()
	s.Overlay.Waiting = 7
	r := waitingOn(t, 137, 40, s)
	if l := lines(r.m)[0]; !strings.HasPrefix(l, "Dashboard   Waiting 7   Big") {
		t.Errorf("first line %q", l)
	}
	s.Overlay.Waiting = 0
	r.snap(s)
	if l := lines(r.m)[0]; !strings.HasPrefix(l, "Dashboard   Waiting   Big") {
		t.Errorf("first line %q with none", l)
	}
}

// Hints on their way when InOut is found to need them again don't count as
// that send: they may have gone to the InOut that stopped.
func TestHintsOnTheirWayDontStopTheNextSend(t *testing.T) {
	for name, msg := range map[string]tea.Msg{
		"a call that failed": viewMsg{viewWaiting, done{Err: errors.New("InOut didn't answer"), InOut: true}},
		"coming into view":   tea.FocusMsg{},
	} {
		r := waitingOn(t, 137, 40, twoSnap())
		m := r.tab()
		sending := m.hints.again()
		sending.busy = true
		m.hints = sending
		next, _ := m.Update(msg)
		m = next.(TabModel)
		sent := r.in.count("tab-hints")
		r.m = m
		r.send(hintsSent{hints: m.hints.sent})
		if n := r.in.count("tab-hints") - sent; n != 1 {
			t.Errorf("%s: sent %d more times, want once", name, n)
		}
		if h := r.tab().hints; h.busy || !h.known {
			t.Errorf("%s: busy %v, known %v at the end", name, h.busy, h.known)
		}
	}
}
