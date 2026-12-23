package tabprog

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/protocol"
)

// Theme is InOut's colours, which a program that follows the theme is given
// as a message: once as it starts, as they may have changed since the server
// started it, and each time they change.
type Theme protocol.Theme

// Getenv gives a colour by the name of the variable a program is started with
// (INOUT_COLOUR_<NAME>), so a view reads a change as it read its environment.
func (t Theme) Getenv(name string) string {
	c, ok := strings.CutPrefix(name, "INOUT_COLOUR_")
	if !ok {
		return ""
	}
	return t.Colours[strings.ToLower(c)]
}

// FollowTheme has p, tab's program, told the theme until stop is called.
func FollowTheme(tab string, p *tea.Program) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	go follow(ctx, func(each func(protocol.Message) error) error {
		return client.Watch(ctx, tab, "theme-watch", nil, each)
	}, func(t Theme) { p.Send(t) }, hintsAgain)
	return cancel
}

// follow gives take each theme watch hears of. The connection ends when the
// server restarts, so it's made again after wait, and after twice as long each
// time nothing was heard, up to hintsAgainMost: an older server refuses
// every time.
func follow(ctx context.Context, watch func(func(protocol.Message) error) error, take func(Theme), wait time.Duration) {
	for next := wait; ; next = min(2*next, hintsAgainMost) {
		_ = watch(func(m protocol.Message) error { // however it ended, it's made again
			var t Theme
			if m.Type == protocol.TypeTheme && json.Unmarshal(m.Data, &t) == nil {
				next = wait
				take(t)
			}
			return nil
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(next):
		}
	}
}
