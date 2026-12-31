package pane

import (
	"os"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/creack/pty"
)

// sized keeps the sizes it was told. Its terminal is resized by resize as it
// starts: after Bubble Tea has read the size and before it listens for a change.
type sized struct {
	resize func()
	sizes  chan tea.WindowSizeMsg
}

func (s sized) Init() tea.Cmd  { s.resize(); return nil }
func (s sized) View() tea.View { return tea.NewView("") }
func (s sized) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		s.sizes <- size
	}
	return s, nil
}

// InOut starts a tab at 80 by 24 and sizes it once it's shown. Missed, the tab
// was drawn 80 wide on a narrower screen, with rows left over from other pages.
func TestAResizeAsItStartsIsntMissed(t *testing.T) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer ptmx.Close()
	size := func(cols, rows uint16) {
		if err := pty.Setsize(ptmx, &pty.Winsize{Cols: cols, Rows: rows}); err != nil {
			t.Error(err)
		}
	}
	size(80, 24)
	go func() { // what it draws has to be read
		b := make([]byte, 4096)
		for {
			if _, err := ptmx.Read(b); err != nil {
				return
			}
		}
	}()
	m := sized{sizes: make(chan tea.WindowSizeMsg, 100), resize: func() {
		size(68, 20)
		syscall.Kill(os.Getpid(), syscall.SIGWINCH) // the terminal isn't the test's own
		time.Sleep(50 * time.Millisecond)           // so that it has come before Bubble Tea listens
	}}
	p := programOn(tty, m, tea.WithInput(nil), tea.WithOutput(tty), tea.WithEnvironment([]string{"TERM=xterm-256color"}))
	done := make(chan error, 1)
	go func() { _, err := p.Run(); done <- err }()
	defer func() { p.Quit(); <-done }()
	var last tea.WindowSizeMsg
	for timeout := time.After(3 * time.Second); last.Width != 68 || last.Height != 20; {
		select {
		case last = <-m.sizes:
		case <-timeout:
			t.Fatalf("it takes the terminal to be %dx%d, want 68x20", last.Width, last.Height)
		}
	}
}
