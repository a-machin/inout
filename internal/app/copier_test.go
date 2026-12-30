package app

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// slowClipboard is a clipboard whose copies each wait to be let through.
type slowClipboard struct {
	started chan string
	let     chan error

	mu  sync.Mutex
	has string
}

func (c *slowClipboard) put(text string) error {
	c.started <- text
	err := <-c.let
	if err == nil {
		c.mu.Lock()
		c.has = text
		c.mu.Unlock()
	}
	return err
}

func (c *slowClipboard) holds() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.has
}

func slowCopies(t *testing.T) (*harness, *slowClipboard) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	c := &slowClipboard{started: make(chan string, 10), let: make(chan error, 10)}
	h.m.clipboard = c.put
	return h, c
}

// ask copies text as a mouse drag does, and gives the command that makes it.
func ask(h *harness, text string) tea.Cmd {
	h.m.finishTake(&copyJob{use: takeDrag, owner: "a"}, text)
	cmd := h.m.copyCmd
	h.m.copyCmd = nil
	return cmd
}

// going runs cmd as Bubble Tea does, on a thread of its own.
func going(cmd tea.Cmd) chan tea.Msg {
	out := make(chan tea.Msg, 1)
	go func() { out <- cmd() }()
	return out
}

// The key that copies waits for nothing, and nothing says Copied until it's so.
func TestCopyingDoesntHoldUpTheWindow(t *testing.T) {
	h := copyHarness(t, testSettings(t), numbered(50), protocol.Cursor{Y: 8})
	c := &slowClipboard{started: make(chan string, 1), let: make(chan error, 1)}
	h.m.clipboard = c.put
	h.m.Update(key("y"))
	_, cmd := h.m.Update(key("y")) // would never come back if it waited
	if cmd == nil || len(c.started) != 0 {
		t.Fatal("the copy was made while the key was handled")
	}
	made := going(h.m.copier.run)
	<-c.started
	if strings.Contains(h.plain(), "Copied") {
		t.Fatal("it says Copied before it is")
	}
	c.let <- nil
	h.m.Update(<-made)
	if !strings.Contains(h.plain(), "Copied 1 line") {
		t.Fatalf("strip:\n%s", h.plain())
	}
}

// Of two copies the later is left on the clipboard, whichever of their
// commands runs first, and it's the one said and offered to pin.
func TestTheLaterCopyIsLeftOnTheClipboard(t *testing.T) {
	h, c := slowCopies(t)
	first := going(ask(h, "one"))
	<-c.started
	second := ask(h, "two\nlines")
	third := going(ask(h, "three\nlines\nlong")) // two is never made
	late := going(second)
	select {
	case text := <-c.started:
		t.Fatalf("%q was being copied while the first still was, so either could be left there", text)
	case <-time.After(50 * time.Millisecond): // long enough to start, if it's going to
	}
	c.let <- nil
	if got := <-c.started; got != "three\nlines\nlong" {
		t.Fatalf("then copied %q", got)
	}
	c.let <- nil
	msgs := []tea.Msg{<-third, <-late, <-first} // the oldest's word comes last
	for _, msg := range msgs {
		if msg != nil {
			h.m.Update(msg)
		}
	}
	if got := c.holds(); got != "three\nlines\nlong" {
		t.Errorf("the clipboard has %q", got)
	}
	if h.m.lastCopy == nil || h.m.lastCopy.text != "three\nlines\nlong" || !strings.HasPrefix(h.m.notice, "Copied 3 lines") {
		t.Errorf("to pin: %+v, said %q", h.m.lastCopy, h.m.notice)
	}
}

// A copy that fails says so, and isn't offered to pin, nor is the one before.
func TestALaterCopyThatFailsSaysSo(t *testing.T) {
	h, c := slowCopies(t)
	c.let <- nil
	h.m.Update(ask(h, "one")())
	c.let <- errors.New("no pbcopy")
	h.m.Update(ask(h, "two")())
	if h.m.notice != "Couldn't copy: no pbcopy" || h.m.lastCopy != nil {
		t.Errorf("said %q, to pin %+v", h.m.notice, h.m.lastCopy)
	}
}

// Leaving straight after a copy still makes it.
func TestLeavingFinishesTheCopy(t *testing.T) {
	h, c := slowCopies(t)
	ask(h, "one") // its command never got to run
	c.let <- nil
	h.m.Left()
	if got := c.holds(); got != "one" {
		t.Fatalf("the clipboard has %q", got)
	}
	made := going(ask(h, "two"))
	<-c.started // one's
	<-c.started // two is being made
	left := make(chan struct{})
	go func() { h.m.Left(); close(left) }()
	select {
	case <-left:
		t.Fatal("it left with the copy half made")
	case <-time.After(50 * time.Millisecond): // long enough to leave, if it's going to
	}
	c.let <- nil
	<-left
	if got := c.holds(); got != "two" {
		t.Fatalf("the clipboard has %q", got)
	}
	<-made
}

// Reading the clipboard just after a copy reads that copy, which still says
// how it went.
func TestReadingTheClipboardWaitsForACopy(t *testing.T) {
	h, c := slowCopies(t)
	ask(h, "one")
	c.let <- nil
	read := h.m.afterCopies(func() tea.Msg { return c.holds() })
	batch, ok := read().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("got %T", batch)
	}
	h.m.Update(batch[0]())
	if got := batch[1](); got != "one" || !strings.HasPrefix(h.m.notice, "Copied 1 line") {
		t.Fatalf("read %q, said %q", got, h.m.notice)
	}
	if got := read(); got != "one" {
		t.Fatalf("with no copy waiting it gave %v", got)
	}
}

// While what's typed is held back the notice goes on saying so, whatever comes
// of a copy, and a copy that failed is still said.
func TestALateCopyKeepsTheNoticeOfHeldTyping(t *testing.T) {
	h, c := slowCopies(t)
	made := ask(h, "one")
	h.m.notice = "Gone. " + typeAgain
	c.let <- nil
	h.m.Update(made())
	if h.m.notice != "Gone. "+typeAgain || h.m.lastCopy == nil {
		t.Errorf("said %q, to pin %+v", h.m.notice, h.m.lastCopy)
	}
	made = ask(h, "two\nlines") // out of a past screen, which it ended
	h.m.notice = backToNow + ". " + typeAgain
	c.let <- nil
	h.m.Update(made())
	if h.m.notice != "Copied 2 lines. "+typeAgain {
		t.Errorf("said %q", h.m.notice)
	}
	made = ask(h, "two")
	c.let <- errors.New("no pbcopy")
	h.m.Update(made())
	if h.m.notice != "Couldn't copy: no pbcopy. "+typeAgain {
		t.Errorf("said %q", h.m.notice)
	}
}

// A theme's copy that ends late says nothing over what the pop-up has said
// since, and one that fails after the pop-up has gone says so in the strip.
func TestALateThemeCopy(t *testing.T) {
	h, _ := themesHarness(t, `{}`, map[string]string{"sea": `{"name":"Sea","extends":"nord"}`})
	c := &slowClipboard{started: make(chan string, 10), let: make(chan error, 10)}
	h.m.clipboard = c.put
	h.toTheme("sea")
	h.m.Update(key("y"))
	h.m.Update(key("r")) // its name box
	c.let <- nil
	h.m.Update(h.m.copier.run())
	if h.m.themes.name == nil || h.m.themes.said != "" {
		t.Errorf("over the name box it said %q", h.m.themes.said)
	}
	h.m.themes.name = nil
	h.m.Update(key("y"))
	p := h.m.themes
	h.m.themes, h.m.mode = nil, modeTab
	c.let <- errors.New("no pbcopy")
	h.m.Update(h.m.copier.run())
	if h.m.notice != "Couldn't copy the theme: no pbcopy" {
		t.Errorf("with the pop-up gone it said %q in the strip and %q in the pop-up", h.m.notice, p.said)
	}
}

// p in the themes pop-up reads what y has just copied.
func TestPastingAThemeWaitsForTheCopy(t *testing.T) {
	h, _ := themesHarness(t, `{}`, map[string]string{"sea": `{"name":"Sea","extends":"nord"}`})
	c := &slowClipboard{started: make(chan string, 10), let: make(chan error, 10)}
	h.m.clipboard = c.put
	h.m.readClipboard = func() (string, error) { return c.holds(), nil }
	h.toTheme("sea")
	h.m.Update(key("y"))
	c.let <- nil
	read := h.m.themeReadClipboard()
	batch, ok := read().(tea.BatchMsg)
	if !ok {
		t.Fatal("it read the clipboard without making the copy")
	}
	if msg, ok := batch[1]().(themePastedMsg); !ok || !strings.Contains(msg.text, `"Sea"`) {
		t.Fatalf("read %+v", msg)
	}
}

// A clipboard tool that never ends doesn't keep the shell from coming back
// once the window has closed.
func TestAStuckCopyDoesNotHoldUpLeaving(t *testing.T) {
	was := finishWait
	finishWait = 50 * time.Millisecond
	t.Cleanup(func() { finishWait = was })
	stuck := make(chan struct{})
	t.Cleanup(func() { close(stuck) })
	c := &copier{want: &copyAsk{text: "x", put: func(string) error { <-stuck; return nil }}}
	left := make(chan struct{})
	go func() { c.finish(); close(left) }()
	select {
	case <-left:
	case <-time.After(5 * time.Second):
		t.Fatal("it's still waiting")
	}
}
