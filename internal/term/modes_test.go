package term

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
)

// recorder collects what a Term without a holder sends to its program.
type recorder struct {
	mu  sync.Mutex
	got []byte
}

func (r *recorder) send(p []byte) {
	r.mu.Lock()
	r.got = append(r.got, p...)
	r.mu.Unlock()
}

func (r *recorder) waitFor(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		r.mu.Lock()
		got := string(r.got)
		r.mu.Unlock()
		if strings.Contains(got, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("program got %q, want it to contain %q", got, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func detached(t *testing.T, cols, rows int, m store.Modes) (*Term, *recorder) {
	t.Helper()
	r := &recorder{}
	tm := newTerm(cols, rows, 100, m, r.send)
	t.Cleanup(tm.closeEmulator)
	return tm, r
}

func TestKittyStackSequences(t *testing.T) {
	tm, r := detached(t, 80, 24, store.Modes{})
	tm.output([]byte("\x1b[>1u\x1b[>9u"))
	if k := tm.Modes().Kitty; !slices.Equal(k, []int{1, 9}) {
		t.Fatalf("after two pushes Kitty = %v, want [1 9]", k)
	}
	tm.output([]byte("\x1b[=2;3u")) // remove Report events from the top
	tm.output([]byte("\x1b[=8;3u"))
	tm.output([]byte("\x1b[?u"))
	r.waitFor(t, "\x1b[?1u")
	tm.output([]byte("\x1b[<u"))
	if k := tm.Modes().Kitty; !slices.Equal(k, []int{1}) {
		t.Fatalf("after a pop Kitty = %v, want [1]", k)
	}
	tm.output([]byte("\x1b[<5u"))
	if k := tm.Modes().Kitty; len(k) != 0 {
		t.Fatalf("after popping past empty Kitty = %v, want none", k)
	}
}

func TestModeTracking(t *testing.T) {
	tm, _ := detached(t, 80, 24, store.Modes{})
	tm.output([]byte("\x1b[?1002;1006h\x1b[?1049h"))
	m := tm.Modes()
	if !m.AltScreen || !slices.Equal(m.Mouse, []int{1002, 1006}) {
		t.Fatalf("Modes() = %+v, want the alternate screen and mouse 1002, 1006", m)
	}
	tm.mu.Lock()
	alt := tm.emu.IsAltScreen()
	tm.mu.Unlock()
	if !alt {
		t.Fatal("x/vt did not switch to the alternate screen, so the handler swallowed it")
	}
	tm.output([]byte("\x1b[?1002l\x1b[?1049l"))
	m = tm.Modes()
	if m.AltScreen || !slices.Equal(m.Mouse, []int{1006}) {
		t.Fatalf("Modes() = %+v, want the main screen and mouse 1006 only", m)
	}
	if tm.WantsWheel() {
		t.Fatal("WantsWheel() with only the SGR encoding on")
	}
}

func TestRestoredModes(t *testing.T) {
	tm, _ := detached(t, 80, 24, store.Modes{Kitty: []int{1, 3}, AltScreen: true, Mouse: []int{1000, 1006}})
	m := tm.Modes()
	if !slices.Equal(m.Kitty, []int{1, 3}) || !m.AltScreen || !slices.Equal(m.Mouse, []int{1000, 1006}) {
		t.Fatalf("Modes() = %+v after restoring", m)
	}
	tm.mu.Lock()
	alt := tm.emu.IsAltScreen()
	tm.mu.Unlock()
	if !alt {
		t.Fatal("the emulator is not on the alternate screen after restoring it")
	}
}

// A replay that starts partway through a multi-byte character skips the
// rest of that character instead of drawing it as replacement cells.
func TestReplayStartingMidCharacter(t *testing.T) {
	emoji := "😀" // 4 bytes
	for cut := 1; cut < len(emoji); cut++ {
		tm, _ := detached(t, 40, 5, store.Modes{})
		tm.output([]byte(emoji[cut:] + "ab" + emoji + "c"))
		row := tm.PlainLines(0, 1)[0].Text
		if row != "ab"+emoji+"c" {
			t.Fatalf("cut at byte %d: row 0 = %q, want %q", cut, row, "ab"+emoji+"c")
		}
		tm.mu.Lock()
		c := tm.emu.CellAt(4, 0)
		tm.mu.Unlock()
		if c == nil || c.Content != "c" {
			t.Fatalf("cut at byte %d: cell 4 = %+v, want c after the two-cell emoji", cut, c)
		}
	}
}

// Claude Code turns on bracketed paste once, at start. After a server restart
// whose replay no longer holds that (the holder's ring has wrapped), the
// saved mode has to bring it back, or a paste arrives unbracketed and an
// empty paste (what Claude Code takes as "look on the clipboard for an
// image") arrives as nothing at all.
func TestBracketedPasteSurvivesRestart(t *testing.T) {
	tm, _ := detached(t, 80, 24, store.Modes{})
	tm.output([]byte("\x1b[?2004h"))
	saved := tm.Modes()
	if !saved.BracketedPaste {
		t.Fatalf("Modes() = %+v, want bracketed paste on", saved)
	}

	tm2, r := detached(t, 80, 24, saved)
	tm2.Paste("")
	tm2.Paste("a\nb")
	r.waitFor(t, "\x1b[200~\x1b[201~\x1b[200~a\nb\x1b[201~")

	tm2.output([]byte("\x1b[?2004l"))
	if tm2.Modes().BracketedPaste {
		t.Fatal("bracketed paste still on after the program turned it off")
	}
}

// Ctrl+V reaches a program that pushed no kitty flags (Claude Code pushes
// none) as the 0x16 byte, which is what Claude Code reads an image on.
func TestCtrlVIsTheControlByte(t *testing.T) {
	tm, r := detached(t, 80, 24, store.Modes{})
	tm.SendKey(uv.Key{Code: 'v', Mod: uv.ModCtrl})
	r.waitFor(t, "\x16")
}

// With every key reported as an escape code, alt+shift+<key> reaches the
// server with no text. A program that asked for no kitty flags still gets ESC
// then the shifted character, as it did before.
func TestAltShiftKeysKeepTheirCharacter(t *testing.T) {
	for _, c := range []struct {
		name string
		key  uv.Key
		want string
	}{
		{"alt+shift+1", uv.Key{Code: '1', ShiftedCode: '!', Mod: uv.ModAlt | uv.ModShift}, "\x1b!"},
		{"alt+shift+a", uv.Key{Code: 'a', ShiftedCode: 'A', Mod: uv.ModAlt | uv.ModShift}, "\x1bA"},
		{"alt+shift+a without the shifted key", uv.Key{Code: 'a', Mod: uv.ModAlt | uv.ModShift}, "\x1bA"},
		{"alt+shift+enter", uv.Key{Code: uv.KeyEnter, Mod: uv.ModAlt | uv.ModShift}, "\x1b"},
		{"alt+shift+up", uv.Key{Code: uv.KeyUp, Mod: uv.ModAlt | uv.ModShift}, "\x1b[1;4A"},
	} {
		t.Run(c.name, func(t *testing.T) {
			tm, r := detached(t, 80, 24, store.Modes{})
			tm.SendKey(c.key)
			r.waitFor(t, c.want)
		})
	}
}
