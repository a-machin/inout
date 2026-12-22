package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A press, a drag and the release reach the program of the tab they name,
// not the focused one.
func TestMouseReachesTheTabsProgram(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	tracks := []string{"sh", "-c", `printf '\033[?1002h\033[?1006hready'; exec cat -v`}
	other, id := newEcho(t, ts, dir, tracks), newEcho(t, ts, dir, tracks)
	waitAsked(t, ts, other)
	waitAsked(t, ts, id)
	c := pipeClient(t, srv)
	c.hello()
	c.show(other, 80, 24, other, id)
	for _, e := range []protocol.MouseEvent{
		{X: 2, Y: 1, Button: 1, Kind: protocol.MousePress},
		{X: 3, Y: 1, Button: 1, Kind: protocol.MouseMotion},
		{X: 3, Y: 1, Button: 1, Kind: protocol.MouseRelease},
	} {
		c.send(protocol.Message{Type: protocol.TypeMouse, Tab: id, Mouse: &e})
	}
	eventually(t, 5*time.Second, "the mouse reports", func() bool {
		return strings.Contains(screenOf(ts, id), "^[[<0;3;2M^[[<32;4;2M^[[<0;4;2m")
	})
	if s := screenOf(ts, other); strings.Contains(s, "^[[<") {
		t.Fatalf("the focused tab got mouse reports:\n%s", s)
	}
}

// Turning tracking on or off draws nothing, and the window hears of it. The
// program is on the alternate screen, where it wants the wheel either way, so
// nothing but WantsMouse changes.
func TestWantsMouseReachesTheWindowAlone(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents() // it passes on that the screen changed
	id := newEcho(t, ts, dir, []string{"sh", "-c", `printf '\033[?1049hready'
while [ ! -e on ]; do sleep 0.05; done; printf '\033[?1002h'
while [ ! -e off ]; do sleep 0.05; done; printf '\033[?1002l'
exec sleep 60`})
	waitAsked(t, ts, id)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.waitScreen(id, "ready", func(rows []string) bool { return strings.Contains(strings.Join(rows, "\n"), "ready") })
	for _, s := range []struct {
		file string
		on   bool
	}{{"on", true}, {"off", false}} {
		if err := os.WriteFile(filepath.Join(dir, s.file), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		m := c.next("a screen with tracking "+s.file, func(m protocol.Message) bool {
			return m.Type == protocol.TypeScreen && m.Tab == id && m.WantsMouse == s.on
		})
		if len(m.Lines) != 0 || m.Full {
			t.Fatalf("tracking %s came with rows %v", s.file, m.Lines)
		}
	}
}

// A press on a program's quit button ends its tab before the release comes:
// that is no mistake to tell A about. A press on no tab is.
func TestMouseForAGoneTab(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	c := pipeClient(t, srv)
	c.hello()
	c.send(protocol.Message{Type: protocol.TypeMouse, ID: "motion", Tab: "gone", Mouse: &protocol.MouseEvent{Kind: protocol.MouseMotion}})
	c.send(protocol.Message{Type: protocol.TypeMouse, ID: "release", Tab: "gone", Mouse: &protocol.MouseEvent{Kind: protocol.MouseRelease}})
	c.send(protocol.Message{Type: protocol.TypeMouse, ID: "press", Tab: "gone", Mouse: &protocol.MouseEvent{Kind: protocol.MousePress}})
	isError := func(m protocol.Message) bool { return m.Type == protocol.TypeError }
	if m := c.next("an error", isError); m.ID != "press" {
		t.Fatalf("the first error is for the %s: %s", m.ID, m.Text)
	}
	c.send(protocol.Message{Type: protocol.TypeMouse, ID: "empty", Tab: "gone"})
	if m := c.next("an error", isError); m.ID != "empty" || m.Text == "no such tab" {
		t.Fatalf("a mouse message without its event: %+v", m)
	}
}

// The pointer passing over a program says nothing about which window A uses.
func TestPointerMovesArentUse(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	id := newEcho(t, ts, dir, []string{"sh", "-c", `printf '\033[?1003h\033[?1006hready'; exec cat -v`})
	waitAsked(t, ts, id)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	c.next("a screen that wants the moves", func(m protocol.Message) bool {
		return m.Type == protocol.TypeScreen && m.Tab == id && m.WantsMotion
	})
	srv.mu.Lock()
	was := srv.lastInput
	srv.mu.Unlock()
	c.send(protocol.Message{Type: protocol.TypeMouse, Tab: id, Mouse: &protocol.MouseEvent{X: 2, Y: 1, Kind: protocol.MouseMotion}})
	eventually(t, 5*time.Second, "the move", func() bool { return strings.Contains(screenOf(ts, id), "^[[<35;3;2M") })
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.lastInput != was {
		t.Error("it counted as A using the window")
	}
}

// Moves over a program that has stopped reading leave room for A's keys.
func TestPointerMovesLeaveRoomForKeys(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	id := mustNew(t, ts, "shell", dir, "stuck")
	stuck := make(chan struct{})
	defer close(stuck)
	began := make(chan struct{})
	srv.input(id, "a key", func(*tabInput) { close(began); <-stuck })
	<-began
	for range inputQueue / 2 {
		if srv.inputBehind(id) {
			t.Fatal("behind too soon")
		}
		srv.input(id, "a move", func(*tabInput) {})
	}
	if !srv.inputBehind(id) || srv.inputBehind("b") {
		t.Error("a stuck tab isn't behind, or one with no input is")
	}
	if !srv.input(id, "a key", func(*tabInput) {}) {
		t.Error("no room for a key")
	}
}
