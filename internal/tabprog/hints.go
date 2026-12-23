package tabprog

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/protocol"
)

// hintsWait is the longest a send waits for the server. hintsAgain is how
// long after one that failed the hints are sent again, twice as long after
// each one more that fails, up to hintsAgainMost: an older server refuses
// every time.
const (
	hintsWait      = 5 * time.Second
	hintsAgain     = time.Second
	hintsAgainMost = 30 * time.Second
)

// Hinted is a view that says which keys work in it now, for InOut's bottom
// bar: what does something first, then the moves, and the way out last.
type Hinted interface {
	tea.Model
	Hints() []protocol.TabHint
}

// Answer is a message saying how a call of the view's own to the server went.
type Answer interface{ Failed() bool }

// WithHints is view m, giving send its hints as it starts and whenever they
// change. A send that fails is tried again, as a server that is restarting
// doesn't get it. They also go again after an Answer that failed: a server
// that was killed just after it took them may not have saved them. One that's
// killed and back before the view calls it isn't noticed, and then shows the
// hints it had saved until they next change.
func WithHints(m Hinted, send func([]protocol.TabHint) error) tea.Model {
	return &hintedView{Hinted: m, send: send, after: func(d time.Duration, msg tea.Msg) tea.Cmd {
		return tea.Tick(d, func(time.Time) tea.Msg { return msg })
	}}
}

// SendHints gives the server hints as those of tab's program.
func SendHints(tab string) func([]protocol.TabHint) error {
	return func(hints []protocol.TabHint) error {
		ctx, cancel := context.WithTimeout(context.Background(), hintsWait)
		defer cancel()
		return client.Call(ctx, "tab-hints", tab, map[string]any{"hints": hints}, nil)
	}
}

type hintedView struct {
	Hinted
	send  func([]protocol.TabHint) error
	after func(time.Duration, tea.Msg) tea.Cmd // gives the message once that long has passed
	sent  []protocol.TabHint                   // what the server has, once known
	// known is whether the server has sent: not before the first send, nor
	// after one that failed.
	known bool
	busy  bool          // a send, or the wait after one that failed, is going
	lost  bool          // a call of the view's own failed while busy
	wait  time.Duration // the last wait after a send that failed, 0 once one has gone
}

// hintsSentMsg is how a send of hints went, and hintsAgainMsg the wait after
// one that failed being over.
type (
	hintsSentMsg struct {
		hints []protocol.TabHint
		err   error
	}
	hintsAgainMsg struct{}
)

func (v *hintedView) Init() tea.Cmd {
	v.busy = false // run again (Swap.Run), what was going went with the program before
	return tea.Batch(v.Hinted.Init(), v.changed())
}

func (v *hintedView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case hintsSentMsg:
		v.sent, v.known = msg.hints, msg.err == nil && !v.lost
		v.lost = false
		if msg.err != nil {
			v.wait = min(max(2*v.wait, hintsAgain), hintsAgainMost)
			return v, v.after(v.wait, hintsAgainMsg{})
		}
		v.busy, v.wait = false, 0
	case hintsAgainMsg:
		v.busy, v.lost = false, false // nothing went that could have been lost
	default:
		if a, ok := msg.(Answer); ok && a.Failed() {
			v.known, v.lost = false, v.busy
		}
		_, cmd = v.Hinted.Update(msg)
	}
	return v, tea.Batch(cmd, v.changed())
}

// changed sends the hints when the server hasn't got them as they are now.
// One send goes at a time, so they land in order.
func (v *hintedView) changed() tea.Cmd {
	now := v.Hints()
	if v.busy || v.known && slices.Equal(now, v.sent) {
		return nil
	}
	v.busy = true
	return func() tea.Msg { return hintsSentMsg{now, v.send(now)} }
}
