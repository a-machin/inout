package deliver

import (
	"testing"
	"time"
)

type fakeStopper struct{ stopped bool }

func (s *fakeStopper) Stop() bool {
	was := !s.stopped
	s.stopped = true
	return was
}

type fakeClock struct {
	now   time.Time
	funcs []func()
}

func (c *fakeClock) Now() time.Time { return c.now }
func (c *fakeClock) AfterFunc(d time.Duration, f func()) Stopper {
	c.funcs = append(c.funcs, f)
	return &fakeStopper{}
}
func (c *fakeClock) fire(i int) { c.funcs[i]() }

func newTestHolds() (*Holds, *fakeClock, *int) {
	c := &fakeClock{now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	changed := 0
	return NewHolds(c, HoldFor, func() { changed++ }), c, &changed
}

func TestHoldSendsWhenTimeIsUp(t *testing.T) {
	h, c, changed := newTestHolds()
	sent := 0
	got := h.Hold("o", "t", "s", []string{"f/d1"}, []string{"d1"}, func(Hold) { sent++ })
	if got.ID != "h1" {
		t.Fatalf("id %q", got.ID)
	}
	r := h.Running()
	if len(r) != 1 || !r[0].Until.Equal(c.now.Add(5*time.Second)) || !h.Holding("f/d1") {
		t.Fatalf("running %+v", r)
	}
	c.fire(0)
	if sent != 1 || len(h.Running()) != 0 || h.Holding("f/d1") || *changed != 2 {
		t.Fatalf("sent %d running %d changed %d", sent, len(h.Running()), *changed)
	}
}

func TestUndoStopsTheSend(t *testing.T) {
	h, c, _ := newTestHolds()
	sent := 0
	got := h.Hold("o", "t", "s", []string{"f/d1"}, nil, func(Hold) { sent++ })
	u, ok := h.Undo(got.ID)
	if !ok || u.ID != got.ID {
		t.Fatalf("undo %+v %v", u, ok)
	}
	c.fire(0)
	if sent != 0 {
		t.Fatal("send ran after undo")
	}
}

func TestUndoAfterSendSaysNo(t *testing.T) {
	h, c, _ := newTestHolds()
	got := h.Hold("o", "t", "s", nil, nil, func(Hold) {})
	c.fire(0)
	if _, ok := h.Undo(got.ID); ok {
		t.Fatal("undo after send")
	}
}

func TestFiredIsTheLastSent(t *testing.T) {
	h, c, _ := newTestHolds()
	a := h.Hold("o", "t", "s", nil, nil, func(Hold) {})
	c.fire(0)
	if f, ok := h.Fired(); !ok || f.ID != a.ID {
		t.Fatalf("fired %+v %v", f, ok)
	}
	b := h.Hold("o", "t", "s", nil, nil, func(Hold) {})
	if _, ok := h.Fired(); ok {
		t.Fatal("fired survived a new hold")
	}
	h.Undo(b.ID)
	if _, ok := h.Fired(); ok {
		t.Fatal("undone hold shows as fired")
	}
}

func TestNewestFirst(t *testing.T) {
	h, _, _ := newTestHolds()
	h.Hold("o", "t", "s", nil, nil, func(Hold) {})
	b := h.Hold("o", "t", "s", nil, nil, func(Hold) {})
	r := h.Running()
	n, ok := h.Newest()
	if len(r) != 2 || r[0].ID != b.ID || !ok || n.ID != b.ID {
		t.Fatalf("running %+v newest %+v", r, n)
	}
}

func TestFreshHoldsHaveNothing(t *testing.T) {
	h, _, _ := newTestHolds()
	if len(h.Running()) != 0 || h.Holding("f/d1") {
		t.Fatal("fresh holds not empty")
	}
	if _, ok := h.Newest(); ok {
		t.Fatal("newest on empty")
	}
}

// A fired hold is forgotten 30 seconds after it fired, so a later u says
// there is nothing to undo.
func TestFiredIsForgottenAfterThirtySeconds(t *testing.T) {
	h, c, _ := newTestHolds()
	a := h.Hold("o", "t", "s", nil, nil, func(Hold) {})
	c.now = c.now.Add(HoldFor)
	c.fire(0)
	c.now = c.now.Add(FiredFor)
	if f, ok := h.Fired(); !ok || f.ID != a.ID {
		t.Fatalf("at 30s: fired %+v %v", f, ok)
	}
	c.now = c.now.Add(time.Millisecond)
	if _, ok := h.Fired(); ok {
		t.Fatal("still fired after 30s")
	}
}

// A send that didn't go forgets its hold as fired, so u doesn't say it went.
func TestForgetFired(t *testing.T) {
	h, c, _ := newTestHolds()
	var got Hold
	a := h.Hold("o", "t", "s", nil, nil, func(hd Hold) { got = hd; h.ForgetFired(hd.ID) })
	c.fire(0)
	if got.ID != a.ID {
		t.Fatalf("send was given %+v", got)
	}
	if _, ok := h.Fired(); ok {
		t.Fatal("a send that failed shows as fired")
	}
	// Forgetting another hold leaves the fired one.
	b := h.Hold("o", "t", "s", nil, nil, func(Hold) {})
	c.fire(1)
	h.ForgetFired(a.ID)
	if f, ok := h.Fired(); !ok || f.ID != b.ID {
		t.Fatalf("fired %+v %v", f, ok)
	}
}

// FiredAs puts where a fired hold actually went.
func TestFiredAs(t *testing.T) {
	h, c, _ := newTestHolds()
	a := h.Hold("o", "t1", "s", nil, []string{"d1", "d2"}, func(hd Hold) { h.FiredAs(hd.ID, "", []string{"d2"}) })
	c.fire(0)
	f, ok := h.Fired()
	if !ok || f.ID != a.ID || f.Tab != "" || len(f.IDs) != 1 || f.IDs[0] != "d2" {
		t.Fatalf("fired %+v %v", f, ok)
	}
}

func TestHoldKindIsKept(t *testing.T) {
	h, _, _ := newTestHolds()
	h.HoldKind(HoldWithdraw, "o", "t", "s", []string{"f/d1"}, []string{"d1"}, func(Hold) {})
	if got := h.Running()[0].Kind; got != "withdraw" {
		t.Errorf("kind %q", got)
	}
	h.Hold("o", "t", "s", []string{"f/d2"}, []string{"d2"}, func(Hold) {})
	if got := h.Running()[0].Kind; got != "" {
		t.Errorf("a plain hold has kind %q", got)
	}
}
