// Package spend is the one place that decides whether InOut may spend tokens:
// the user's plan with Claude or another agent. What spends them asks a Gate
// first, and is on the list in list.go. It follows the tokenUse setting.
package spend

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Level is the tokenUse setting.
type Level string

const (
	Low  Level = "low"
	High Level = "high"
)

// Off is what the user is shown where something is missing on low.
const Off = "Off: token use is low"

// ErrLow is Start's error on low.
var ErrLow = errors.New("token use is low")

// Gate says whether something may spend tokens now. The server has one, and
// so does each program that spends tokens itself. Any goroutine may use it.
type Gate struct {
	mu       sync.Mutex
	level    Level
	running  map[*Permit]context.CancelCauseFunc // those Start let through
	watchers map[int]func(Level)
	next     int
	telling  sync.Mutex // held while the watchers are told, so in order

	// Log is the file each model call is counted in, "" for none. Set before
	// the Gate is used.
	Log string
	// Now is the time, time.Now when nil. Set before the Gate is used.
	Now func() time.Time
}

// New is a Gate at l. Anything but Low is High.
func New(l Level) *Gate {
	return &Gate{level: known(l), running: map[*Permit]context.CancelCauseFunc{}, watchers: map[int]func(Level){}}
}

func known(l Level) Level {
	if l == Low {
		return Low
	}
	return High
}

// Level is what it's set to.
func (g *Gate) Level() Level {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.level
}

// Set changes the level. Low ends what Start let through, and leaves what the
// user asked for alone. Those told by Changed have
// been when it returns, unless one of them called it.
func (g *Gate) Set(l Level) {
	g.telling.Lock()
	defer g.telling.Unlock()
	l = known(l)
	g.mu.Lock()
	if g.level == l {
		g.mu.Unlock()
		return
	}
	g.level = l
	var end []context.CancelCauseFunc
	if l == Low {
		for _, cancel := range g.running {
			end = append(end, cancel)
		}
	}
	tell := make([]func(Level), 0, len(g.watchers))
	for i := range g.next {
		if f := g.watchers[i]; f != nil {
			tell = append(tell, f)
		}
	}
	g.mu.Unlock()
	for _, cancel := range end {
		cancel(ErrLow)
	}
	for _, f := range tell {
		f(l)
	}
}

// Changed has f called after each change, one at a time and in order, until
// stop is called. The Gate's level can be read in f, but f must not call Set.
func (g *Gate) Changed(f func(Level)) (stop func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	i := g.next
	g.next++
	g.watchers[i] = f
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		delete(g.watchers, i)
	}
}

// Permit is leave to spend tokens on one thing. Only a Gate gives one.
type Permit struct {
	gate   *Gate
	use    Use
	asked  bool
	ctx    context.Context
	cancel context.CancelCauseFunc
}

// Start asks for leave for something InOut wants to do by itself, an agent's
// asking included. The error is ErrLow on low. Done must be called when it's
// over.
func (g *Gate) Start(ctx context.Context, u Use) (*Permit, error) { return g.permit(ctx, u, false) }

// Asked asks for leave for something the user has just asked for, which goes
// ahead on low too and isn't ended by a change to it. An agent asking isn't
// the user asking. Done must be called when it's over.
func (g *Gate) Asked(ctx context.Context, u Use) (*Permit, error) { return g.permit(ctx, u, true) }

func (g *Gate) permit(ctx context.Context, u Use, asked bool) (*Permit, error) {
	entry, ok := find(u)
	if !ok {
		return nil, fmt.Errorf("%q isn't on the list of what spends tokens: add it to internal/spend/list.go, saying what it does on low", u)
	}
	if entry.Low == Kept {
		return nil, fmt.Errorf("%q is kept on low, which is only for text and waking a session: nothing that calls a model can be", u)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.level == Low && !asked {
		return nil, ErrLow
	}
	p := &Permit{gate: g, use: u, asked: asked}
	p.ctx, p.cancel = context.WithCancelCause(ctx)
	if !asked {
		g.running[p] = p.cancel
	}
	return p, nil
}

// Context is what the work runs on. It ends with the one the Permit was asked
// for with, and, for Start's, when the setting becomes low: context.Cause is
// then ErrLow.
func (p *Permit) Context() context.Context { return p.ctx }

// Done says the work is over. Calling it twice does nothing.
func (p *Permit) Done() {
	p.gate.mu.Lock()
	delete(p.gate.running, p)
	p.gate.mu.Unlock()
	p.cancel(context.Canceled)
}

// Count adds what a model call used to the count. oneshot does it for its own.
func (p *Permit) Count(model string, t Tokens) error {
	now := time.Now
	if p.gate.Now != nil {
		now = p.gate.Now
	}
	return add(p.gate.Log, Call{Day: now().Format(dayLayout), Use: p.use, Asked: p.asked, Model: model, Tokens: t})
}

// Text is what to add to a session: full, or short on low. What's kept on low
// is always full.
func (g *Gate) Text(u Use, full, short string) string {
	if g.Level() == Low && Listed(u).Low != Kept {
		return short
	}
	return full
}

// MayWake is whether a session may be woken now, which starts a turn in it.
// When it's false, what it was for is held, never dropped.
// It calls nothing of its caller's, so it can be asked with a lock held.
func (g *Gate) MayWake(u Use, needsAnswer bool) bool {
	return needsAnswer || g.Level() == High || Listed(u).Low == Kept
}
