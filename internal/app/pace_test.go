package app

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// pacedRun is a Paced window on a clock of its own, driven as Bubble Tea
// drives it: a View after every message, and the ticks as they come due.
type pacedRun struct {
	t     *testing.T
	p     *Paced
	at    time.Time
	cost  time.Duration // what one drawing takes
	drawn []time.Duration
	start time.Time
	ticks []paceTickMsg // the ticks Update handed back
	asked int           // how many it has asked for
	owed  int           // of those, the ones not in ticks yet
	shown string
}

type drawnWindow struct {
	*Model
	r *pacedRun
}

func (w drawnWindow) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := w.Model.Update(msg)
	return w, cmd
}

func (w drawnWindow) View() tea.View {
	w.r.drawn = append(w.r.drawn, w.r.at.Sub(w.r.start))
	w.r.at = w.r.at.Add(w.r.cost)
	return w.Model.View()
}

func pacedWindowRun(t *testing.T, cost time.Duration) *pacedRun {
	m := busyWindow(t, 0)
	m.set.Motion = "off"
	m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: append(m.allTabs, m.floats...), Projects: m.projects, Project: "p3"}}) // the open tab's
	r := &pacedRun{t: t, cost: cost, at: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)}
	close(waitingScreens(m).msgs) // so a command that listens comes back at once
	r.p = NewPaced(drawnWindow{m, r})
	r.p.now = func() time.Time { return r.at }
	r.p.tick = func(d time.Duration, f func(time.Time) tea.Msg) tea.Cmd {
		r.asked++
		r.owed++
		at := r.at.Add(d)
		return func() tea.Msg { return handedBack{f(at).(paceTickMsg)} }
	}
	r.view()
	r.wait(time.Second)
	r.start, r.drawn = r.at, nil
	return r
}

func (r *pacedRun) view() { r.shown = r.p.View().Content }

func (r *pacedRun) send(msg tea.Msg) {
	_, cmd := r.p.Update(msg)
	r.run(cmd)
	r.view()
}

// handedBack marks a pace tick among the window's own commands.
type handedBack struct{ tick paceTickMsg }

// run keeps the pace ticks in cmd, however long a busy computer takes to hand
// them over. The window's own timers are left to run.
func (r *pacedRun) run(cmd tea.Cmd) {
	r.t.Helper()
	ticks := make(chan paceTickMsg)
	var all sync.WaitGroup
	var start func(tea.Cmd)
	start = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		all.Go(func() {
			switch msg := cmd().(type) {
			case handedBack:
				ticks <- msg.tick
			case tea.BatchMsg:
				for _, c := range msg {
					start(c)
				}
			}
		})
	}
	start(cmd)
	done := make(chan struct{})
	go func() { all.Wait(); close(done) }()
	enough, never := time.After(20*time.Millisecond), time.After(time.Minute)
	for late := false; !late || r.owed > 0; {
		select {
		case tick := <-ticks:
			r.ticks = append(r.ticks, tick)
			r.owed--
			continue
		case <-enough:
			late = true
			continue
		case <-done:
		case <-never:
		}
		if r.owed > 0 {
			r.t.Fatalf("%d ticks asked for and never handed back", r.owed)
		}
		return
	}
}

// wait lets d pass, with the ticks due in it.
func (r *pacedRun) wait(d time.Duration) {
	end := r.at.Add(d)
	for {
		next := -1
		for i, tick := range r.ticks {
			if !tick.at.After(end) && (next < 0 || tick.at.Before(r.ticks[next].at)) {
				next = i
			}
		}
		if next < 0 {
			break
		}
		tick := r.ticks[next]
		if tick.at.After(r.at) {
			r.at = tick.at
		}
		r.ticks = append(r.ticks[:next], r.ticks[next+1:]...)
		r.send(tick)
	}
	if end.After(r.at) {
		r.at = end
	}
}

func (r *pacedRun) rows(tab, text string) {
	r.send(serverMsg{gen: r.p.window.model().gen, msg: rowOf(tab, 0, text)})
}

func (r *pacedRun) shows(text string) bool { return strings.Contains(r.shown, text) }

func (r *pacedRun) open() string { return r.p.window.model().focused }

// A session printing 200 lines a second is drawn 30 times a second at most,
// and drawing never takes more than about a quarter of the time.
func TestABurstOfScreensMakesABoundedNumberOfDrawings(t *testing.T) {
	for _, c := range []struct {
		cost time.Duration
		most int
	}{{time.Millisecond, 31}, {5 * time.Millisecond, 28}, {20 * time.Millisecond, 14}, {50 * time.Millisecond, 6}} {
		t.Run(fmt.Sprint(c.cost), func(t *testing.T) {
			r := pacedWindowRun(t, c.cost)
			end := r.at.Add(time.Second)
			i := 0
			for ; r.at.Before(end); i++ {
				r.rows(r.open(), "line "+strconv.Itoa(i)+".")
				r.wait(5 * time.Millisecond)
			}
			if n := len(r.drawn); n > c.most || n < c.most/2 {
				t.Errorf("%d screens in a second made %d drawings, want at most %d", i, n, c.most)
			}
			r.wait(restMax)
			if want := "line " + strconv.Itoa(i-1) + "."; !r.shows(want) {
				t.Errorf("the last screen, %q, was never drawn", want)
			}
		})
	}
}

// Whatever comes last is drawn, soon, and then the window rests.
func TestTheLastStateIsAlwaysDrawn(t *testing.T) {
	r := pacedWindowRun(t, 5*time.Millisecond)
	r.rows(r.open(), "first")
	r.rows(r.open(), "second")
	if !r.shows("first") || r.shows("second") {
		t.Fatal("want the first drawn at once, after a quiet spell, and the second not yet")
	}
	r.wait(restEvery)
	if !r.shows("second") || len(r.drawn) != 2 {
		t.Fatalf("%d drawings, want the second screen's to be the second", len(r.drawn))
	}
	r.wait(time.Second)
	if len(r.drawn) != 2 {
		t.Errorf("%d drawings with nothing new, want 2", len(r.drawn))
	}
}

// What the user does in InOut itself is drawn at once, however lately the last
// drawing was.
func TestInputIsDrawnAtOnce(t *testing.T) {
	for _, msg := range []tea.Msg{
		tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}, tea.WindowSizeMsg{Width: 200, Height: 50},
		tea.MouseClickMsg{X: 5, Y: 6, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: 5, Y: 6, Button: tea.MouseLeft},
		tea.MouseWheelMsg{X: 5, Y: 6, Button: tea.MouseWheelUp},
	} {
		r := pacedWindowRun(t, 5*time.Millisecond)
		r.rows(r.open(), "first")
		r.rows(r.open(), "second")
		r.send(msg)
		if len(r.drawn) != 2 {
			t.Errorf("%T: %d drawings, want 2", msg, len(r.drawn))
		}
	}
}

// A letter for a program is one drawing, with the program's answer in it. A
// program that says nothing back holds it up for no more than a frame.
func TestALetterAndItsEchoAreOneDrawing(t *testing.T) {
	for _, key := range []tea.Msg{tea.KeyPressMsg{Code: 'a', Text: "a"}, tea.PasteMsg{Content: "a"}} {
		r := pacedWindowRun(t, 5*time.Millisecond)
		r.send(key)
		r.wait(3 * time.Millisecond)
		r.rows(r.open(), "echo")
		if !r.shows("echo") || len(r.drawn) != 1 {
			t.Errorf("%T: %d drawings, want the echo's alone", key, len(r.drawn))
		}
		r.wait(time.Second)
		if len(r.drawn) != 1 {
			t.Errorf("%T: %d drawings after the echo's, want none", key, len(r.drawn)-1)
		}
		r.send(key)
		r.wait(frame)
		if len(r.drawn) != 2 {
			t.Errorf("%T with no answer: %d drawings, want one within a frame", key, len(r.drawn)-1)
		}
	}
}

// The letter coming back is drawn as it comes, with other tabs printing all
// the while, and those don't get more drawings for it.
func TestAnEchoIsDrawnAtOnceWhileOthersPrint(t *testing.T) {
	r := pacedWindowRun(t, 5*time.Millisecond)
	other := "t1"
	if r.open() == other {
		t.Fatal("the open tab is the other one")
	}
	loud := func(d time.Duration) {
		for end := r.at.Add(d); r.at.Before(end); {
			r.rows(other, "noise "+r.at.String())
			r.wait(2 * time.Millisecond)
		}
	}
	loud(200 * time.Millisecond)
	for i := range 8 {
		letter := "echo" + strconv.Itoa(i) + "."
		r.send(tea.KeyPressMsg{Code: 'a', Text: "a"})
		r.rows(other, "noise")
		r.rows(r.open(), letter)
		if !r.shows(letter) {
			t.Fatalf("the echo of key %d wasn't drawn as it came", i)
		}
		loud(100 * time.Millisecond)
	}
	// 1 s: one for each echo, and no more than 28 others.
	if n := len(r.drawn); n > 8+28 {
		t.Errorf("%d drawings in a second of typing", n)
	}
}

// A program redrawing in several goes after a key waits a frame between them,
// not the rest of a printing session.
func TestMoreOfTheAnswerWaitsOnlyAFrame(t *testing.T) {
	r := pacedWindowRun(t, 5*time.Millisecond)
	r.send(tea.KeyPressMsg{Code: 'a', Text: "a"})
	r.rows(r.open(), "one")
	r.rows(r.open(), "two")
	if r.shows("two") {
		t.Fatal("the second part was drawn with no gap")
	}
	r.wait(frame - 5*time.Millisecond)
	if !r.shows("two") {
		t.Error("the second part waited for more than a frame")
	}
}

// A tick already on its way for later doesn't hold back what is due sooner.
func TestASoonerDrawingDoesntWaitForALaterTick(t *testing.T) {
	r := pacedWindowRun(t, 5*time.Millisecond)
	r.send(tea.KeyPressMsg{Code: 'a', Text: "a"})
	r.rows(r.open(), "one")
	r.rows("t1", "noise") // due in 33 ms
	r.rows(r.open(), "two")
	r.wait(frame - 5*time.Millisecond)
	if !r.shows("two") {
		t.Error("it waited for the other tab's tick")
	}
}

// The pointer's moves are dropped before a drawing through the wrapper too.
func TestFilterSeesThroughPaced(t *testing.T) {
	m := busyWindow(t, 0)
	p := NewPaced(m)
	p.View()
	p.Update(tea.MouseMotionMsg{X: 100, Y: 20})
	if got := Filter(p, tea.MouseMotionMsg{X: 101, Y: 20}); got != nil {
		t.Errorf("a move that changes nothing came through as %#v", got)
	}
}

// Keys coming faster than the ticks they ask for, with another tab printing:
// a tick a sooner one has replaced doesn't ask for another.
func TestTicksDontPileUp(t *testing.T) {
	r := pacedWindowRun(t, 10*time.Millisecond)
	r.asked = 0
	const keys = 60
	for range keys {
		r.send(tea.KeyPressMsg{Code: 'a', Text: "a"})
		r.rows("t1", "noise")
		r.wait(2 * time.Millisecond)
		r.rows(r.open(), "echo")
		r.rows("t1", "noise")
		r.wait(4 * time.Millisecond)
	}
	// One for what the other tab printed, and a sooner one for the echo.
	if r.asked > 2*keys {
		t.Errorf("%d keys started %d ticks", keys, r.asked)
	}
}

// The real window keeps the columns from one drawing to the next: a session
// printing draws, and works nothing in them out again.
func TestTheRealWindowKeepsTheColumns(t *testing.T) {
	r := pacedWindowRun(t, 5*time.Millisecond)
	r.rows(r.open(), "first")
	r.wait(time.Second)
	n := countWork(r.p.window.model())
	r.drawn = nil
	for i := range 5 {
		r.rows(r.open(), "line "+strconv.Itoa(i))
		r.wait(time.Second)
	}
	if len(r.drawn) != 5 || !r.shows("line 4") {
		t.Fatalf("%d drawings, so this shows nothing about them", len(r.drawn))
	}
	for _, what := range []string{askColumns, askListRows, askColumn1Rows, askColumnStack} {
		if n[what] != 0 {
			t.Errorf("worked %s out %d times in %d drawings", what, n[what], len(r.drawn))
		}
	}
}

// Something else coming between a key and its echo doesn't take its place.
func TestOtherNewsDoesntHoldUpTheEcho(t *testing.T) {
	r := pacedWindowRun(t, 5*time.Millisecond)
	r.send(tea.KeyPressMsg{Code: 'a', Text: "a"})
	r.wait(frame) // the key's own drawing
	r.send(serverMsg{gen: r.p.window.model().gen, msg: protocol.Message{Type: protocol.TypeInfo, Text: "news"}})
	r.rows(r.open(), "echo")
	if !r.shows("echo") {
		t.Error("the echo waited")
	}
}

// The first screen of a tab the user has just gone to is drawn as it comes, though
// what they typed last went to another, and so is a program's at a new size.
func TestTheFirstScreenAfterASwitchOrAResizeIsDrawnAtOnce(t *testing.T) {
	r := pacedWindowRun(t, 5*time.Millisecond)
	was := r.open()
	r.send(tea.KeyPressMsg{Code: 'a', Text: "a"})
	r.rows(was, "echo")
	r.send(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	r.send(tea.KeyPressMsg{Code: 'n', Text: "n"})
	if r.open() == was {
		t.Fatal("ctrl+b n stayed on the tab")
	}
	r.rows(r.open(), "arrived")
	if !r.shows("arrived") {
		t.Error("the new tab's first screen waited")
	}
	r.wait(time.Second)
	r.send(tea.WindowSizeMsg{Width: 200, Height: 50})
	r.rows(r.open(), "resized")
	if !r.shows("resized") {
		t.Error("the program's screen at the new size waited")
	}
}

// Dragging in a program goes on being answered a frame apart, however long
// the button is held.
func TestALongDragKeepsUp(t *testing.T) {
	r := pacedWindowRun(t, 5*time.Millisecond)
	r.send(tea.MouseClickMsg{X: 100, Y: 20, Button: tea.MouseLeft})
	r.wait(2 * inputFor)
	r.send(tea.MouseMotionMsg{X: 101, Y: 20, Button: tea.MouseLeft})
	r.rows(r.open(), "marked")
	r.wait(frame)
	if !r.shows("marked") {
		t.Error("the program's answer to the drag waited for more than a frame")
	}
}
