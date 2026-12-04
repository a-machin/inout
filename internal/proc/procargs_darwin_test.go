package proc

import (
	"runtime"
	"slices"
	"testing"
)

func TestParseProcargs(t *testing.T) {
	good := append([]byte{2, 0, 0, 0}, "/bin/sleep\x00\x00\x00sleep\x0030\x00HOME=/x\x00"...)
	if got := parseProcargs(good); !slices.Equal(got, []string{"sleep", "30"}) {
		t.Fatalf("parseProcargs = %q, want sleep 30", got)
	}
	// An argc far past what the answer holds is refused without making
	// room for it first.
	huge := append([]byte{0xff, 0xff, 0xff, 0x7f}, "/bin/sleep\x00sleep\x00"...)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got := parseProcargs(huge)
	runtime.ReadMemStats(&after)
	if got != nil {
		t.Fatalf("parseProcargs with a huge argc = %q, want nil", got)
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > 1<<20 {
		t.Fatalf("parseProcargs with a huge argc allocated %d bytes", n)
	}
	if got := parseProcargs([]byte{1, 0}); got != nil {
		t.Fatalf("parseProcargs of 2 bytes = %q, want nil", got)
	}
}
