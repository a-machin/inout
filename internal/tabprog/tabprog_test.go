package tabprog

import (
	"os"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/creack/pty"
)

// sized keeps the last size it was told. Its terminal is resized, to 120 by
// 40, by resize as the program starts: after Bubble Tea has read the size and
// before it listens for a change.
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

func TestResizedAsItStarts(t *testing.T) {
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
		size(120, 40)
		syscall.Kill(os.Getpid(), syscall.SIGWINCH) // the terminal isn't the test's own
		time.Sleep(50 * time.Millisecond)           // so that it has come before Bubble Tea listens
	}}
	p := newOn(tty, m, tea.WithInput(nil), tea.WithOutput(tty), tea.WithEnvironment([]string{"TERM=xterm-256color"}))
	done := make(chan error, 1)
	go func() { _, err := p.Run(); done <- err }()
	defer func() { p.Quit(); <-done }()
	var last tea.WindowSizeMsg
	for timeout := time.After(3 * time.Second); last.Width != 120 || last.Height != 40; {
		select {
		case last = <-m.sizes:
		case <-timeout:
			t.Fatalf("it takes the terminal to be %dx%d, want 120x40", last.Width, last.Height)
		}
	}
}
