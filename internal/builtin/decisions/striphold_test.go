package decisions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
)

// dueClock is a clock whose timers go off as the test moves it past them.
type dueClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*dueTimer
}

type dueTimer struct {
	at   time.Time
	f    func()
	done bool
}

func (c *dueClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *dueClock) AfterFunc(d time.Duration, f func()) deliver.Stopper {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timers = append(c.timers, &dueTimer{at: c.now.Add(d), f: f})
	return holdStop{}
}

func (c *dueClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var due []func()
	for _, x := range c.timers {
		if !x.done && !x.at.After(c.now) {
			x.done = true
			due = append(due, x.f)
		}
	}
	c.mu.Unlock()
	for _, f := range due {
		f()
	}
}

// stripOn is the strip's own model on serve, with the keys: m is what it shows,
// and step gives it a message.
func stripOn(x *holdRigT) (m *tea.Model, p *testPane, step func(tea.Msg)) {
	p = x.r.connectAs(pane.Hello{Mode: "strip", Window: "w1"})
	model := tea.Model(pane.New(pane.Config{Strip: true, Act: func(a pane.Action) error { p.act(a); return nil }}))
	var do func(tea.Cmd)
	do = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		if b, ok := cmd().(tea.BatchMsg); ok {
			for _, c := range b {
				do(c)
			}
		}
	}
	step = func(msg tea.Msg) {
		var cmd tea.Cmd
		model, cmd = model.Update(msg)
		do(cmd)
	}
	step(tea.WindowSizeMsg{Width: 140, Height: 30})
	step(tea.FocusMsg{})
	return &model, p, step
}

// Two answers given 25 seconds apart, with the keys in the strip throughout and
// a third decision still waiting: each goes 5 seconds after its own.
func TestStripAnswersGoFiveSecondsAfterEach(t *testing.T) {
	x := holdRig(t)
	clock := &dueClock{now: time.Date(2026, 12, 24, 8, 16, 41, 0, time.UTC)}
	x.holds = deliver.NewHolds(clock, deliver.HoldFor, nil)
	x.h.deps.holds, x.h.build = x.holds, x.world
	for _, title := range []string{"Where it lives", "What it is called", "Who can see it"} {
		x.add(choice(title, "s1", nil))
	}
	x.h.Focus("w1", "t1")
	_, p, step := stripOn(x)
	step(p.until("the three", func(s pane.Snapshot) bool { return len(s.Decisions) == 3 }))
	answer := func(id string) {
		t.Helper()
		step(tea.KeyPressMsg{Code: tea.KeyEnter})
		step(p.until(id+" held", func(s pane.Snapshot) bool {
			return slices.ContainsFunc(s.StripHolds, func(h pane.Hold) bool { return slices.Contains(h.Decisions, id) })
		}))
	}

	answer("d1")
	clock.advance(4900 * time.Millisecond)
	eq(t, "sent before d1's time", len(x.snd.sent()), 0)
	clock.advance(100 * time.Millisecond)
	eq(t, "sent at d1's time", x.snd.sent(), []sentCall{{"t1", "s1", []string{"d1"}}})

	clock.advance(20 * time.Second)
	answer("d2")
	clock.advance(4900 * time.Millisecond)
	eq(t, "sent before d2's time", len(x.snd.sent()), 1)
	clock.advance(100 * time.Millisecond)
	eq(t, "sent at d2's time", x.snd.sent(), []sentCall{{"t1", "s1", []string{"d1"}}, {"t1", "s1", []string{"d2"}}})
	eq(t, "d3", x.read("d3").State, "open")
}

// From the float, u takes back the newest answer only. The one before it still
// goes at its own time.
func TestFloatUndoLeavesTheOlderAnswerToGo(t *testing.T) {
	x := holdRig(t)
	clock := &dueClock{now: time.Date(2026, 12, 24, 8, 16, 41, 0, time.UTC)}
	x.holds = deliver.NewHolds(clock, deliver.HoldFor, nil)
	x.h.deps.holds, x.h.build = x.holds, x.world
	x.add(choice("Where it lives", "s1", nil))
	x.add(choice("What it is called", "s1", nil))
	o := x.overlay()
	o.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d1", Option: 1})
	x.running(1)
	clock.advance(2 * time.Second)
	o.act(pane.Action{Do: "answer-send", Folder: x.st.Dir(), ID: "d2", Option: 1})
	x.running(2)
	o.act(pane.Action{Do: "undo"})
	x.running(1)
	clock.advance(3 * time.Second)
	eq(t, "sent at d1's time", x.snd.sent(), []sentCall{{"t1", "s1", []string{"d1"}}})
	clock.advance(time.Minute)
	eq(t, "sent in all", len(x.snd.sent()), 1)
}

// In real time: three wait, one is answered, and nothing else is pressed. Its
// countdown goes 5 to 1 on screen, it's sent after five seconds, and the other
// two still wait.
func TestStripCountsDownAndSendsWithTheKeysInIt(t *testing.T) {
	x := holdRig(t)
	x.holds = deliver.NewHolds(deliver.RealClock(), deliver.HoldFor, x.h.Request)
	x.h.deps.holds, x.h.build = x.holds, x.world
	for _, title := range []string{"Where it lives", "What it is called", "Who can see it"} {
		x.add(choice(title, "s1", nil))
	}
	x.h.Focus("w1", "t1")
	p := x.r.connectAs(pane.Hello{Mode: "strip", Window: "w1"})
	m := tea.Model(pane.New(pane.Config{Strip: true, Act: func(a pane.Action) error { p.act(a); return nil }}))
	// What tea.Program does: each command on its own, its message put back.
	msgs, stop := make(chan tea.Msg), make(chan struct{})
	defer close(stop)
	var do func(tea.Cmd)
	do = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		go func() {
			msg := cmd()
			if b, ok := msg.(tea.BatchMsg); ok {
				for _, c := range b {
					do(c)
				}
				return
			}
			select {
			case msgs <- msg:
			case <-stop:
			}
		}()
	}
	step := func(msg tea.Msg) {
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		do(cmd)
	}
	step(tea.WindowSizeMsg{Width: 140, Height: 30})
	step(p.until("the three", func(s pane.Snapshot) bool { return len(s.Decisions) == 3 }))
	step(tea.FocusMsg{})
	step(tea.KeyPressMsg{Code: tea.KeyEnter})
	answered := time.Now()
	var seen []string
	for end := time.After(20 * time.Second); len(x.snd.sent()) == 0; {
		select {
		case msg := <-msgs:
			step(msg)
		case s := <-p.snaps:
			step(s)
		case <-end:
			t.Fatalf("not sent after 20s; saw %v", seen)
		}
		for n := 5; n > 0; n-- {
			if s := fmt.Sprintf("↺ d1 %ds", n); strings.Contains(ansi.Strip(m.View().Content), s) && !slices.Contains(seen, s) {
				seen = append(seen, s)
			}
		}
	}
	if took := time.Since(answered); took < 4900*time.Millisecond {
		t.Errorf("sent after %s", took)
	}
	eq(t, "seen", seen, []string{"↺ d1 5s", "↺ d1 4s", "↺ d1 3s", "↺ d1 2s", "↺ d1 1s"})
	eq(t, "sent", x.snd.sent(), []sentCall{{"t1", "s1", []string{"d1"}}})
	eq(t, "d2", x.read("d2").State, "open")
	eq(t, "d3", x.read("d3").State, "open")
}

// An answer taken back waits for the user again everywhere: the store, the count, the
// strip's tab and the Dashboard's list. The pick, the words and the reason are
// still there, and it goes only when it's answered again.
func TestAnAnswerTakenBackWaitsAgain(t *testing.T) {
	x := holdRig(t)
	clock := &dueClock{now: time.Date(2026, 12, 24, 8, 16, 41, 0, time.UTC)}
	x.holds = deliver.NewHolds(clock, deliver.HoldFor, nil)
	x.h.deps.holds, x.h.build = x.holds, x.world
	x.add(choice("Where it lives", "s1", nil))
	x.add(choice("What it is called", "s1", nil))
	x.h.Focus("w1", "t1")
	m, p, step := stripOn(x)
	step(p.until("both", func(s pane.Snapshot) bool { return len(s.Decisions) == 2 }))
	eq(t, "waiting", waitingForUser(x.world()), 2)

	p.act(pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: "d1", Text: "a third place", Reason: "neither fits"})
	step(p.until("held", func(s pane.Snapshot) bool { return len(s.StripHolds) == 1 }))
	eq(t, "waiting while it's on its way", waitingForUser(x.world()), 1)
	step(tea.KeyPressMsg{Code: 'u', Text: "u"})
	step(p.until("back", func(s pane.Snapshot) bool { return len(s.StripHolds) == 0 && s.Decisions[0].State == "open" }))

	d := x.read("d1")
	if d.State != "open" || d.Answer != nil || d.TakenBack == nil || d.TakenBack.Text != "a third place" {
		t.Errorf("stored %+v", d)
	}
	eq(t, "waiting again", waitingForUser(x.world()), 2)
	eq(t, "claims", x.claims(), 0)
	shown := ansi.Strip((*m).View().Content)
	if !strings.Contains(shown, "d1 Where it lives · draft") || strings.Contains(shown, "saved") {
		t.Errorf("the strip:\n%s", shown)
	}
	o := x.overlay()
	o.until("the float has it waiting, with a draft", func(s pane.Snapshot) bool {
		if s.Overlay == nil || s.Overlay.Waiting != 2 {
			return false
		}
		for _, g := range s.Overlay.Groups {
			for _, d := range g.Decisions {
				if d.ID == "d1" {
					return d.State == "open" && d.Drafted
				}
			}
		}
		return false
	})
	clock.advance(time.Minute)
	p.act(pane.Action{Do: "send", Tab: "t1", Session: "s1"})
	p.until("nothing to send", func(s pane.Snapshot) bool { return strings.HasPrefix(s.Notice, "Nothing to send") })
	eq(t, "sent", len(x.snd.sent()), 0)

	// Enter opens the box on the words, and enter sends them.
	step(tea.KeyPressMsg{Code: tea.KeyEnter})
	if shown := ansi.Strip((*m).View().Content); !strings.Contains(shown, "a third place") {
		t.Errorf("the words have gone:\n%s", shown)
	}
	step(tea.KeyPressMsg{Code: tea.KeyEnter})
	x.running(1)
	d = x.read("d1")
	if d.State != "ready" || d.Answer == nil || d.Answer.Text != "a third place" || d.TakenBack != nil {
		t.Errorf("answered again: %+v", d)
	}
	clock.advance(deliver.HoldFor)
	eq(t, "sent again", x.snd.sent(), []sentCall{{"t1", "s1", []string{"d1"}}})
}

// The words of an answer taken back go once it's answered another way, and what
// serve says of an undo outlasts the strip changing its own size.
func TestTakenBackWordsAndNotice(t *testing.T) {
	x := holdRig(t)
	x.h.build = x.world
	x.add(choice("Where it lives", "s1", nil))
	x.h.Focus("w1", "t1")
	_, p, _ := stripOn(x)
	answer := pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: "d1", Option: 2, Reason: "too slow"}
	p.act(answer)
	x.running(1)
	hd := x.holds.Running()[0]
	x.h.apply("w1", pane.Action{Do: "strip-undo", ID: hd.ID, Session: "s1"})
	x.h.apply("w1", pane.Action{Do: "dock-size", Rows: 9})
	eq(t, "notice", x.notice("w1"), "Put back d1. It hasn't been sent.")
	draft := filepath.Join(x.st.Dir(), "d1.draft.json")
	if b, _ := os.ReadFile(draft); !strings.Contains(string(b), "too slow") {
		t.Errorf("draft %q", b)
	}
	x.h.apply("w1", pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: "d1", Option: 1})
	if b, err := os.ReadFile(draft); err == nil {
		t.Errorf("left %q", b)
	}
}

// Between a /clear and the new session being known, whichever of InOut's words
// on it have come, the strip still shows the answer counting down and u takes it
// back.
func TestTheStripTakesUWhileTheTabIsBetweenSessions(t *testing.T) {
	start := func(x *holdRigT) {
		x.h.locked(func() { x.h.carryEverywhere("s1", "s9", "t1") })
		x.h.SessionStarted("t1", "s9")
	}
	for name, steps := range map[string][]func(*holdRigT){
		"on none":             {func(x *holdRigT) { x.tab1On("") }},
		"started, still none": {func(x *holdRigT) { x.tab1On("") }, start},
		"on it, not started":  {func(x *holdRigT) { x.tab1On("") }, func(x *holdRigT) { x.tab1On("s9") }},
		"on it and started":   {func(x *holdRigT) { x.tab1On("") }, start, func(x *holdRigT) { x.tab1On("s9") }},
	} {
		t.Run(name, func(t *testing.T) {
			x := holdRig(t)
			x.h.build = func() world {
				w := x.world()
				w.tabs = x.h.deps.tabs()
				return w
			}
			x.add(choice("Where it lives", "s1", nil))
			x.h.Focus("w1", "t1")
			_, p, step := stripOn(x)
			step(p.until("it", func(s pane.Snapshot) bool { return len(s.Decisions) == 1 }))
			p.act(pane.Action{Do: "strip-answer", Folder: x.st.Dir(), ID: "d1", Option: 2})
			step(p.until("held", func(s pane.Snapshot) bool { return len(s.StripHolds) == 1 }))
			for _, do := range steps {
				do(x)
			}
			x.add(choice("Of another tab", "s2", nil)) // so there's a snapshot to wait for
			x.h.Request()
			step(p.until("the round after", func(s pane.Snapshot) bool { return waitsIn(s, "Of another tab") }))
			step(tea.KeyPressMsg{Code: 'u', Text: "u"})
			waitFor(t, "it to be taken back", func() bool { return x.read("d1").State == "open" })
			eq(t, "sent", len(x.snd.sent()), 0)
		})
	}
}

// waitsIn is whether the every-session list has a decision titled title.
func waitsIn(s pane.Snapshot, title string) bool {
	b, _ := json.Marshal(s.Every)
	return strings.Contains(string(b), title)
}
