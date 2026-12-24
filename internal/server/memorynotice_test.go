package server

import (
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/machine"
)

func TestTheMemoryNoticeIsRare(t *testing.T) {
	var w shortage
	at := time.Now()
	said := 0
	run := func(d time.Duration, pressure string, swap float64) {
		for end := at.Add(d); at.Before(end); {
			at = at.Add(memoryEvery)
			r := w.last
			r.At, r.Pressure = at, pressure
			r.SwappedIn += uint64(swap * memoryEvery.Seconds())
			if w.look(r) {
				said++
			}
		}
	}
	run(time.Hour, machine.Warning, 5e6) // as Ash's Mac is most evenings
	run(20*time.Second, machine.Critical, 0)
	run(time.Minute, machine.OK, 0)
	run(50*time.Second, machine.Warning, 80e6)
	run(time.Minute, machine.OK, 0)
	if said != 0 {
		t.Fatalf("said %d times over nothing much", said)
	}
	run(3*time.Hour, machine.Critical, 0)
	if said != 1 {
		t.Errorf("said %d times in three hours of it, want once", said)
	}
	run(2*time.Hour, machine.Warning, 80e6)
	if said != 2 {
		t.Errorf("said %d times in five hours of it, want twice", said)
	}
}

func TestTheMemoryNoticeSaysWhatWouldFreeTheMost(t *testing.T) {
	for _, c := range []struct {
		f            freeable
		brief, whole string
	}{
		{freeable{9, 4.2e9, "Browser", 3e9}, "Memory short. 9 idle tabs: 4.2 GB", "Memory is very short. 9 sessions idle for two hours or more take 4.2 GB. Closing them would free the most: the Overview says which are finished, and x there lists them."},
		{freeable{1, 4.2e9, "Browser", 3e9}, "Memory short. 1 idle tab: 4.2 GB", "Memory is very short. A session idle for two hours or more takes 4.2 GB. Closing it would free the most: the Overview says which are finished, and x there lists them."},
		{freeable{2, 1e9, "Browser", 6e9}, "Memory short. Browser: 6.0 GB", "Memory is very short. Browser takes 6.0 GB, the most of anything outside InOut."},
		{freeable{0, 0, "a virtual machine", 17.3e9}, "Memory short. A virtual machine: 17.3 GB", "Memory is very short. A virtual machine takes 17.3 GB, the most of anything outside InOut."},
		{freeable{0, 0, "A Program With Quite A Long Name", 117.3e9}, "Memory short. A Program With Quit…: 117.3 GB", "Memory is very short. A Program With Quite A Long Name takes 117.3 GB, the most of anything outside InOut."},
		{freeable{}, "Memory is very short", "Memory is very short, which can make everything slow."},
	} {
		if brief, whole := memoryText(c.f); brief != c.brief || whole != c.whole || ansi.StringWidth(brief) > 44 {
			t.Errorf("%q\n%q", brief, whole)
		}
	}
}

// What isn't in a tab goes by the program the system started, with all it
// started itself.
func TestWouldFreeAddsUpOtherPrograms(t *testing.T) {
	setup(t)
	s := newServer(NewTabs(testSettings), "test")
	list := []machine.Process{{PID: 1, Name: "launchd"}, {PID: 9999990, Parent: 1, Name: "Browser"}, {PID: 9999991, Parent: 9999990, Name: "Helper"}, {PID: 9999980, Parent: 1, Name: "Mail"}}
	f := s.wouldFree(list, func(pid int) (uint64, bool) { return uint64(pid-9999970) * 1e8, true })
	if f.other != "Browser" || f.otherSize != 41e8 || f.idle != 0 {
		t.Errorf("%+v", f)
	}
}
