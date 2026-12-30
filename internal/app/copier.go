package app

import (
	"errors"
	"log"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/clipboard"
)

// copier puts text on the clipboard off the window's own thread, as the
// computer's clipboard tool can take seconds. One copy is made at a
// time, always the last asked for, so of two in quick succession the later is
// what's left there.
type copier struct {
	mu   sync.Mutex
	want *copyAsk // the last asked for, until it's being made

	making sync.Mutex // held while one is

	last *copyAsk // the last asked for, which the window's thread alone uses
}

// copyAsk is one copy.
type copyAsk struct {
	text string
	put  func(string) error
	then func(error) // told how it went, on the window's thread
}

// copiedMsg is a copy that has been made, or couldn't be.
type copiedMsg struct {
	ask *copyAsk
	err error
}

// run makes the copy that's waiting, once any being made is done. It's nil
// when none is waiting, as another run has made it.
func (c *copier) run() tea.Msg {
	c.making.Lock()
	defer c.making.Unlock()
	c.mu.Lock()
	ask := c.want
	c.want = nil
	c.mu.Unlock()
	if ask == nil {
		return nil
	}
	return copiedMsg{ask, ask.put(ask.text)}
}

// finishWait is the longest a closed window waits for its copies: the shell it
// was opened from has no prompt until then. Swapped by a test.
var finishWait = 4 * time.Second

// finish waits for the copy being made and makes the one waiting, as the
// window closes.
func (c *copier) finish() {
	made := make(chan tea.Msg, 1)
	go func() { made <- c.run() }()
	select {
	case msg := <-made:
		if msg, ok := msg.(copiedMsg); ok && msg.err != nil {
			log.Printf("app: copying as the window closed: %v", msg.err)
		}
	case <-time.After(finishWait):
		log.Printf("app: copying as the window closed: it hadn't finished after %v", finishWait)
	}
}

// copyText has text put on the clipboard, and then told how that went, unless
// something else has been copied by then. The next Update returns the command
// that does it.
func (m *Model) copyText(text string, then func(error)) {
	ask := &copyAsk{text: text, put: m.clipboard, then: then}
	m.copier.last = ask
	m.copier.mu.Lock()
	m.copier.want = ask
	m.copier.mu.Unlock()
	m.copyCmd = tea.Batch(m.copyCmd, m.copier.run)
}

// copied is a copy that has been made. With no clipboard tool installed it
// goes through the terminal as OSC 52 instead.
func (m *Model) copied(msg copiedMsg) {
	if msg.ask != m.copier.last {
		return // the later one says how it went
	}
	if errors.Is(msg.err, clipboard.ErrNoTool) {
		m.copyCmd = tea.Batch(m.copyCmd, tea.SetClipboard(msg.ask.text))
		msg.err = nil
	}
	msg.ask.then(msg.err)
}

// afterCopies is read, once any copy asked for before it has been made.
func (m *Model) afterCopies(read tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		made := m.copier.run()
		msg := read()
		if made == nil {
			return msg
		}
		return tea.BatchMsg{func() tea.Msg { return made }, func() tea.Msg { return msg }}
	}
}
