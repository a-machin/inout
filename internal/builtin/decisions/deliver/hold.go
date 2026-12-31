package deliver

import (
	"fmt"
	"slices"
	"sync"
	"time"
)

// Stopper is a timer that can be cancelled. Stop says whether it stopped it
// before it fired.
type Stopper interface{ Stop() bool }

// Clock is time as a hold uses it, so a test needn't wait.
type Clock interface {
	Now() time.Time
	AfterFunc(d time.Duration, f func()) Stopper
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) AfterFunc(d time.Duration, f func()) Stopper {
	return time.AfterFunc(d, f)
}

// RealClock is the clock the server runs on.
func RealClock() Clock { return realClock{} }

// HoldFor is how long a send waits before it goes, so u can undo it.
const HoldFor = 5 * time.Second

// FiredFor is how long u still says a hold has gone after it fired.
const FiredFor = 30 * time.Second

// HoldWithdraw is the Kind of a hold that marks decisions not needed once its
// time is up. A hold of any other kind ("") is a send of answers.
const HoldWithdraw = "withdraw"

// Hold is a send waiting out its undo window.
type Hold struct {
	ID      string // "h1", "h2", ...
	Owner   string // the tab the user pressed s over
	Tab     string // where the answers go ("" for a closed session)
	Session string
	Was     string   // the session it was under before /clear moved it, "" for none
	Keys    []string // the claim keys, "<folder>/<id>", as paneact's claim uses
	IDs     []string // "d112", for what's drawn
	Until   time.Time
	Kind    string // what the hold does when it fires: "" sends answers, HoldWithdraw marks not needed
}

type running struct {
	hold Hold
	stop Stopper
}

// Holds is the set of sends waiting out their window. It is safe to use from
// the timer goroutines and the server's at once.
type Holds struct {
	clock   Clock
	wait    time.Duration
	changed func()
	settle  func(Hold) // see Settle

	mu      sync.Mutex
	next    int
	list    []running // oldest first
	fired   *Hold
	firedAt time.Time
	closed  bool
}

// NewHolds makes an empty set. changed is called, outside the lock, after a
// hold starts, is undone or fires.
func NewHolds(c Clock, wait time.Duration, changed func()) *Holds {
	return &Holds{clock: c, wait: wait, changed: changed}
}

func (h *Holds) notify() {
	if h.changed != nil {
		h.changed()
	}
}

// Hold starts a hold. send runs on the timer's goroutine once the time is up,
// after the hold has left Running, and is given the hold. A send that
// didn't go calls ForgetFired, so u doesn't say it went.
func (h *Holds) Hold(owner, tab, session string, keys, ids []string, send func(Hold)) Hold {
	return h.HoldKind("", owner, tab, session, keys, ids, send)
}

// HoldKind is Hold for a hold of the given kind, kept on the hold so what is
// drawn and what fires can tell it from a send.
func (h *Holds) HoldKind(kind, owner, tab, session string, keys, ids []string, send func(Hold)) Hold {
	h.mu.Lock()
	h.next++
	hd := Hold{
		ID:      fmt.Sprintf("h%d", h.next),
		Owner:   owner,
		Tab:     tab,
		Session: session,
		Keys:    slices.Clone(keys),
		IDs:     slices.Clone(ids),
		Kind:    kind,
		Until:   h.clock.Now().Add(h.wait),
	}
	h.fired = nil
	// The lock is held across AfterFunc so a timer that fires at once waits
	// for the hold to be recorded.
	stop := h.clock.AfterFunc(h.wait, func() { h.fire(hd.ID, send) })
	h.list = append(h.list, running{hold: hd, stop: stop})
	h.mu.Unlock()
	h.notify()
	return hd
}

// Settle has f run once a hold's time is up, off the lock. The hold is still
// Running, and can be undone, until f returns.
func (h *Holds) Settle(f func(Hold)) {
	h.mu.Lock()
	h.settle = f
	h.mu.Unlock()
}

// Close stops every hold from firing, as serve stops: what is held is on disk, and
// the next serve puts it back.
func (h *Holds) Close() {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
}

func (h *Holds) fire(id string, send func(Hold)) {
	h.mu.Lock()
	if i := h.index(id); i >= 0 && h.settle != nil {
		settle, hd := h.settle, h.list[i].hold
		h.mu.Unlock()
		settle(hd)
		h.mu.Lock()
	}
	i := h.index(id)
	if i < 0 || h.closed {
		h.mu.Unlock()
		return // undone first, or stopping
	}
	hd := h.list[i].hold
	h.list = slices.Delete(h.list, i, i+1)
	h.fired, h.firedAt = &hd, h.clock.Now()
	h.mu.Unlock()
	send(hd)
	h.notify()
}

func (h *Holds) index(id string) int {
	return slices.IndexFunc(h.list, func(r running) bool { return r.hold.ID == id })
}

// Undo cancels a hold. False means it has fired already, or never existed.
func (h *Holds) Undo(id string) (Hold, bool) {
	h.mu.Lock()
	i := h.index(id)
	if i < 0 {
		h.mu.Unlock()
		return Hold{}, false
	}
	r := h.list[i]
	h.list = slices.Delete(h.list, i, i+1)
	h.mu.Unlock()
	r.stop.Stop()
	h.notify()
	return r.hold, true
}

// Running is every hold still waiting, newest first.
func (h *Holds) Running() []Hold {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Hold, 0, len(h.list))
	for i := len(h.list) - 1; i >= 0; i-- {
		out = append(out, h.list[i].hold)
	}
	return out
}

// Move puts hold id under session, where its decisions went with /clear.
func (h *Holds) Move(id, session string) {
	h.mu.Lock()
	i := h.index(id)
	moved := i >= 0 && h.list[i].hold.Session != session
	if moved {
		h.list[i].hold.Was, h.list[i].hold.Session = h.list[i].hold.Session, session
	}
	h.mu.Unlock()
	if moved {
		h.notify()
	}
}

// Newest is the most recently started hold still waiting.
func (h *Holds) Newest() (Hold, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.list) == 0 {
		return Hold{}, false
	}
	return h.list[len(h.list)-1].hold, true
}

// Holding says whether key is in a running hold.
func (h *Holds) Holding(key string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.list {
		if slices.Contains(r.hold.Keys, key) {
			return true
		}
	}
	return false
}

// Fired is the most recently sent hold, until the next Hold starts or
// FiredFor has passed since it fired.
func (h *Holds) Fired() (Hold, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fired == nil || h.clock.Now().Sub(h.firedAt) > FiredFor {
		return Hold{}, false
	}
	return *h.fired, true
}

// FiredAs says where hold id's send actually went, once its time was up:
// tab ("" for a new tab) and the decisions still ready to go then.
func (h *Holds) FiredAs(id, tab string, ids []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fired != nil && h.fired.ID == id {
		f := *h.fired
		f.Tab, f.IDs = tab, slices.Clone(ids)
		h.fired = &f
	}
}

// ForgetFired forgets hold id as fired: its send or reopen failed, so u
// says there is nothing to undo rather than that it went.
func (h *Holds) ForgetFired(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fired != nil && h.fired.ID == id {
		h.fired = nil
	}
}
