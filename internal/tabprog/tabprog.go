// Package tabprog makes the Bubble Tea programs that InOut runs in tabs.
package tabprog

import (
	"os"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/creack/pty"
)

// New is tea.NewProgram for a program in a tab. A tab starts at 80 by 24 and
// is given its size as soon as a window shows it. Bubble Tea reads the size as
// it starts and only listens for a change a moment later, so it misses one
// made in between, and draws at 80 by 24 until the next. This listens from
// before it starts, and tells it the size itself.
func New(m tea.Model) *tea.Program { return newOn(os.Stdout, m) }

func newOn(tty *os.File, m tea.Model, opts ...tea.ProgramOption) *tea.Program {
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	// The size read at the start is sent on its own, so it can come after a
	// newer one: once it has come the size is told again.
	first, going := true, false
	var p *tea.Program
	p = tea.NewProgram(m, append(opts, tea.WithFilter(func(m tea.Model, msg tea.Msg) tea.Msg {
		if !going { // asked before it runs, Wait can wait for ever
			going = true
			go func() { // a program can be run again in the same process (Swap.Run)
				p.Wait()
				signal.Stop(resized)
				close(resized)
			}()
		}
		if _, ok := msg.(tea.WindowSizeMsg); ok && first {
			first = false
			select {
			case resized <- syscall.SIGWINCH:
			default: // one is waiting already
			}
		}
		return swapFilter(m, msg)
	}))...)
	go func() {
		for range resized {
			if size, err := pty.GetsizeFull(tty); err == nil {
				p.Send(tea.WindowSizeMsg{Width: int(size.Cols), Height: int(size.Rows)})
			}
		}
	}()
	return p
}
