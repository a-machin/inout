package tabprog

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/protocol"
)

// hintsWait is the longest a send waits for the server, and hintsAgain how
// long after one that failed the hints are sent again.
const hintsWait, hintsAgain = 5 * time.Second, time.Second

// Hinted is a view that says which keys work in it now, for InOut's bottom
// bar: what does something first, then the moves, and the way out last.
type Hinted interface {
	tea.Model
	Hints() []protocol.TabHint
}

// WithHints is view m, giving send its hints as it starts and whenever they
// change. A send that fails is tried again, as a server that is restarting
// doesn't get it.
func WithHints(m Hinted, send func([]protocol.TabHint) error) tea.Model {
	return &hintedView{Hinted: m, send: send}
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
	send func([]protocol.TabHint) error
	sent []protocol.TabHint // what the server has, once known
	// known is whether the server has sent: not before the first send, nor
	// after one that failed.
	known bool
	busy  bool // a send, or the wait after one that failed, is going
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

func (v *hintedView) Init() tea.Cmd { return tea.Batch(v.Hinted.Init(), v.changed()) }

func (v *hintedView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case hintsSentMsg:
		v.sent, v.known = msg.hints, msg.err == nil
		if msg.err != nil {
			return v, tea.Tick(hintsAgain, func(time.Time) tea.Msg { return hintsAgainMsg{} })
		}
		v.busy = false
	case hintsAgainMsg:
		v.busy = false
	default:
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
