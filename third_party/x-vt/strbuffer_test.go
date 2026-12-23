package vt

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// stringKinds is each kind of string sequence, by how it starts, with a handler
// that gives what the emulator read of it.
func stringKinds(e *Emulator, got func([]byte)) map[string]string {
	e.RegisterOscHandler(7777, func(data []byte) bool { got(data); return true })
	e.RegisterDcsHandler('q', func(_ ansi.Params, data []byte) bool { got(data); return true })
	e.RegisterApcHandler(func(data []byte) bool { got(data); return true })
	e.RegisterPmHandler(func(data []byte) bool { got(data); return true })
	e.RegisterSosHandler(func(data []byte) bool { got(data); return true })
	return map[string]string{"OSC": "\x1b]7777;", "DCS": "\x1bPq", "APC": "\x1b_", "PM": "\x1b^", "SOS": "\x1bX"}
}

// InOut patch, see PATCHES.md. A string sequence is read whole up to 4 MB,
// and one longer is handled with its first 4 MB.
func TestStringSequencesUpToTheLimit(t *testing.T) {
	const limit = 4 << 20
	for _, kind := range []string{"OSC", "DCS", "APC", "PM", "SOS"} {
		for _, size := range []int{0, 1, 255, 256, 257, 70_000, limit - 1, limit, limit + 1, limit + 100_000} {
			t.Run(fmt.Sprint(kind, " ", size), func(t *testing.T) {
				e := NewEmulator(20, 2)
				var got []byte
				calls := 0
				start := stringKinds(e, func(b []byte) { calls++; got = bytes.Clone(b) })[kind]
				// The OSC's number is part of what it holds.
				want := []byte{}
				if kind == "OSC" {
					want = []byte("7777;")
				}
				body := make([]byte, max(size-len(want), 0))
				for i := range body {
					body[i] = 'a' + byte(i%26)
				}
				want = append(want, body...)
				if len(want) > limit {
					want = want[:limit]
				}
				in := append([]byte(start), body...)
				in = append(in, "\x1b\\after"...)
				for len(in) > 0 { // as the holder sends it
					n := min(len(in), 32<<10)
					_, _ = e.Write(in[:n])
					in = in[n:]
				}
				if calls != 1 || !bytes.Equal(got, want) {
					t.Errorf("handled %d times with %d bytes, want once with %d", calls, len(got), len(want))
				}
				if s := e.CellAt(0, 0); s == nil || s.Content != "a" || e.CellAt(4, 0).Content != "r" {
					t.Error("what came after it isn't on the screen")
				}
			})
		}
	}
}

// A tab whose program never sends a long sequence holds no room for one, and
// one that did lets it go.
func TestStringBufferIsSmallUnlessInUse(t *testing.T) {
	e := NewEmulator(20, 2)
	if e.strRoom > keptStrRoom {
		t.Fatalf("a new emulator has room for %d bytes", e.strRoom)
	}
	var got []int
	start := stringKinds(e, func(b []byte) { got = append(got, len(b)) })["DCS"]
	_, _ = e.Write([]byte(start))
	_, _ = e.Write(bytes.Repeat([]byte("x"), 1<<20))
	if e.strRoom < 1<<20 {
		t.Fatalf("room for %d bytes with 1 MB in it", e.strRoom)
	}
	_, _ = e.Write([]byte("\x1b\\"))
	if e.strRoom > keptStrRoom {
		t.Errorf("still has room for %d bytes once the sequence ended", e.strRoom)
	}
	// What comes next is read as ever, with parameters and without.
	_, _ = e.Write([]byte("\x1b[2;3Hx\x1b[m\x1b[Hy" + start + "zz\x1b\\"))
	if e.CellAt(2, 1).Content != "x" || e.CellAt(0, 0).Content != "y" || fmt.Sprint(got) != fmt.Sprint([]int{1 << 20, 2}) {
		t.Errorf("after letting go: %q, handled %v", e.String(), got)
	}
}
