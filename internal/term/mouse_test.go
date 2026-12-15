package term

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
)

// wantSent checks the program got exactly want since the last check: a "z"
// typed after it marks the end.
func (r *recorder) wantSent(t *testing.T, tm *Term, what, want string) {
	t.Helper()
	tm.SendKey(uv.Key{Code: 'z', Text: "z"})
	deadline := time.Now().Add(2 * time.Second)
	for {
		r.mu.Lock()
		got := string(r.got)
		if strings.HasSuffix(got, "z") {
			r.got = nil
			r.mu.Unlock()
			if got != want+"z" {
				t.Fatalf("%s: program got %q, want %q", what, strings.TrimSuffix(got, "z"), want)
			}
			return
		}
		r.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatalf("%s: the marker key never came: %q", what, got)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func mouseEvent(kind string, x, y int, b uv.MouseButton, mod uv.KeyMod) protocol.MouseEvent {
	return protocol.MouseEvent{X: x, Y: y, Button: int(b), Kind: kind, Mod: int(mod)}
}

// gesture is a left press at 2,1, a drag to 3,1, a move with nothing held
// and the release.
func gesture(tm *Term) {
	tm.Mouse(mouseEvent(protocol.MousePress, 2, 1, uv.MouseLeft, 0))
	tm.Mouse(mouseEvent(protocol.MouseMotion, 3, 1, uv.MouseLeft, 0))
	tm.Mouse(mouseEvent(protocol.MouseMotion, 4, 1, uv.MouseNone, 0))
	tm.Mouse(mouseEvent(protocol.MouseRelease, 3, 1, uv.MouseLeft, 0))
}

// Each tracking mode gets what it asked for: 1000 the press and release,
// 1002 motion too while a button is held, 1003 all motion.
func TestMouseFollowsTheTrackingMode(t *testing.T) {
	const down, held, moved, up = "\x1b[<0;3;2M", "\x1b[<32;4;2M", "\x1b[<35;5;2M", "\x1b[<0;4;2m"
	for _, c := range []struct{ modes, want string }{
		{"", ""},
		{"1006", ""},
		{"1000;1006", down + up},
		{"1002;1006", down + held + up},
		{"1003;1006", down + held + moved + up},
		{"1000;1002;1006", down + held + up},
	} {
		tm, r := detached(t, 80, 24, store.Modes{})
		if c.modes != "" {
			tm.output([]byte("\x1b[?" + c.modes + "h"))
		}
		gesture(tm)
		r.wantSent(t, tm, "modes "+c.modes, c.want)
	}
}

func TestMouseButtonsAndModifiers(t *testing.T) {
	tm, r := detached(t, 80, 24, store.Modes{})
	tm.output([]byte("\x1b[?1000;1006h"))
	tm.Mouse(mouseEvent(protocol.MousePress, 0, 0, uv.MouseRight, uv.ModCtrl))
	tm.Mouse(mouseEvent(protocol.MouseRelease, 0, 0, uv.MouseRight, uv.ModCtrl))
	r.wantSent(t, tm, "a ctrl+right click", "\x1b[<18;1;1M\x1b[<18;1;1m")
	tm.Mouse(mouseEvent("wiggle", 0, 0, uv.MouseLeft, 0))
	r.wantSent(t, tm, "an unknown kind", "")
}

// Without the SGR encoding a report is three bytes: a release names no
// button, a cell is one byte however far right it is, and a cell past what a
// byte holds isn't sent, but for a release, which goes at the furthest cell.
func TestMouseOldEncoding(t *testing.T) {
	tm, r := detached(t, 300, 24, store.Modes{})
	tm.output([]byte("\x1b[?1002h"))
	gesture(tm)
	r.wantSent(t, tm, "a drag", "\x1b[M #\"\x1b[M@$\"\x1b[M#$\"")
	tm.Mouse(mouseEvent(protocol.MousePress, 150, 1, uv.MouseLeft, 0))
	r.wantSent(t, tm, "a press at column 150", "\x1b[M \xb7\"")
	tm.Mouse(mouseEvent(protocol.MousePress, 223, 1, uv.MouseLeft, 0))
	tm.Mouse(mouseEvent(protocol.MouseMotion, 224, 1, uv.MouseLeft, 0))
	r.wantSent(t, tm, "past the last column it can say", "")
	tm.Mouse(mouseEvent(protocol.MouseRelease, 224, 1, uv.MouseLeft, 0))
	r.wantSent(t, tm, "a release there", "\x1b[M#\xff\"")
}

func TestWantsMouseFollowsTheMode(t *testing.T) {
	tm, r := detached(t, 80, 24, store.Modes{})
	want := func(what string, on bool) {
		t.Helper()
		if tm.WantsMouse() != on || tm.View().WantsMouse != on {
			t.Fatalf("%s: WantsMouse() = %v, in View %v, want %v", what, tm.WantsMouse(), tm.View().WantsMouse, on)
		}
	}
	want("at first", false)
	for _, mode := range []int{1000, 1002, 1003} {
		tm.output(fmt.Appendf(nil, "\x1b[?%dh", mode))
		want(fmt.Sprintf("%d set", mode), true)
		tm.output(fmt.Appendf(nil, "\x1b[?%dl", mode))
		want(fmt.Sprintf("%d reset", mode), false)
	}
	tm.output([]byte("\x1b[?1049;1006h"))
	want("the alternate screen and the encoding alone", false)
	// What `reset` sends after a program died with tracking on: the
	// emulator stops reporting, so the window must stop sending.
	tm.output([]byte("\x1b[?1002;1006h\x1bc"))
	want("a full reset", false)
	tm.output([]byte("\x1b[?1000h"))
	want("set again", true)
	gesture(tm)
	r.wantSent(t, tm, "the encoding went with the reset", "\x1b[M #\"\x1b[M#$\"")
}

// A server that reloads builds the Term again from the saved modes.
func TestMouseAfterRestore(t *testing.T) {
	tm, _ := detached(t, 80, 24, store.Modes{})
	tm.output([]byte("\x1b[?1002;1006h"))
	again, r := detached(t, 80, 24, tm.Modes())
	again.output([]byte("the replay"))
	if !again.WantsMouse() {
		t.Fatal("WantsMouse() = false after restoring mode 1002")
	}
	gesture(again)
	r.wantSent(t, again, "a drag", "\x1b[<0;3;2M\x1b[<32;4;2M\x1b[<0;4;2m")
}
