package main

import (
	"os"
	"os/signal"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
)

// This file is internal/tabprog in InOut, which a plugin can't import.

// newProgram is tea.NewProgram for a program in a tab. A tab starts at 80 by 24 and
// is given its size as soon as a window shows it. Bubble Tea reads the size as
// it starts and only listens for a change a moment later, so it misses one
// made in between, and draws at 80 by 24 until the next. This listens from
// before it starts, and tells it the size itself.
func newProgram(m tea.Model) *tea.Program {
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	// The size read at the start is sent on its own, so it can come after a
	// newer one: once it has come the size is told again.
	first := true
	p := tea.NewProgram(m, tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
		if _, ok := msg.(tea.WindowSizeMsg); ok && first {
			first = false
			select {
			case resized <- syscall.SIGWINCH:
			default: // one is waiting already
			}
		}
		return msg
	}))
	go func() {
		for range resized {
			if w, h, err := term.GetSize(os.Stdout.Fd()); err == nil {
				p.Send(tea.WindowSizeMsg{Width: w, Height: h})
			}
		}
	}()
	return p
}
