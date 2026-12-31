package pane

import (
	"os"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/creack/pty"
)

// newProgram is tea.NewProgram for a program InOut runs. InOut starts it at 80
// by 24 and gives it its size as soon as a window shows it. Bubble Tea reads
// the size as it starts and only listens for a change a moment later, so it
// misses one made in between, and draws at 80 by 24 until the next. This
// listens from before it starts, and tells it the size itself. InOut's own
// programs do the same (its internal/tabprog).
func newProgram(m tea.Model) *tea.Program { return programOn(os.Stdout, m) }

func programOn(tty *os.File, m tea.Model, opts ...tea.ProgramOption) *tea.Program {
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	// The size read at the start is sent on its own, so it can come after a
	// newer one: once it has come the size is told again.
	first := true
	p := tea.NewProgram(m, append(opts, tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
		if _, ok := msg.(tea.WindowSizeMsg); ok && first {
			first = false
			select {
			case resized <- syscall.SIGWINCH:
			default: // one is waiting already
			}
		}
		return msg
	}))...)
	go func() { // for as long as the process, which runs only this
		for range resized {
			if size, err := pty.GetsizeFull(tty); err == nil {
				p.Send(tea.WindowSizeMsg{Width: int(size.Cols), Height: int(size.Rows)})
			}
		}
	}()
	return p
}
