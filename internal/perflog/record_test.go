package perflog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/machine"
)

// bench is a Log on a clock, a processor and a computer of the test's own.
type bench struct {
	t   *testing.T
	l   *Log
	dir string
	at  time.Time
	cpu time.Duration
	mac machine.Reading
	in  float64 // bytes a second coming in from swap
}

func newBench(t *testing.T, who string) *bench {
	b := &bench{t: t, dir: t.TempDir(), at: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
	b.mac = machine.Reading{Load: 3, Cores: 10, Free: 60, Pressure: machine.OK}
	b.l = New(Options{Dir: b.dir, Who: who, Now: func() time.Time { return b.at },
		Usage: func() (time.Duration, int64) { return b.cpu, 0 },
		Read:  func() (machine.Reading, error) { b.mac.At = b.at; return b.mac, nil }})
	b.l.tick()
	t.Cleanup(Use(b.l))
	return b
}

// pass lets d go by with the timer going off as it should.
func (b *bench) pass(d time.Duration) {
	for end := b.at.Add(d); !b.l.due.After(end); {
		if b.l.due.After(b.at) {
			b.at = b.l.due
		}
		b.mac.SwappedIn += uint64(b.in * b.at.Sub(b.l.last.At).Seconds())
		b.l.tick()
	}
}

// takes is something that took d, cpu of it on the processor.
func (b *bench) takes(w What, name string, d, cpu time.Duration) {
	m := Begin()
	b.at, b.cpu = b.at.Add(d), b.cpu+cpu
	End(w, name, m)
}

func (b *bench) entries() []Entry {
	b.t.Helper()
	list, err := Load(b.dir, time.Time{}, b.at.Add(time.Hour))
	if err != nil {
		b.t.Fatal(err)
	}
	return list
}

func (b *bench) kinds() string {
	var out []string
	for _, e := range b.entries() {
		out = append(out, e.Kind)
	}
	return strings.Join(out, " ")
}

func TestAQuietHourWritesNextToNothing(t *testing.T) {
	b := newBench(t, Window)
	for range 60 {
		b.takes(Key, "", 12*time.Millisecond, 4*time.Millisecond)
		b.pass(time.Minute)
	}
	b.pass(every)
	list := b.entries()
	if len(list) != 1 || list[0].Kind != KindHour || list[0].Swapping {
		t.Fatalf("%d lines: %s", len(list), b.kinds())
	}
	if k := list[0].Times["key"]; k.N != 60 || k.Max != 12 || k.Half() != 12 {
		t.Errorf("keys %+v, half under %v", k, k.Half())
	}
}

func TestASlowMomentSaysWhatElseWasGoingOn(t *testing.T) {
	b := newBench(t, Window)
	b.in, b.mac.Load, b.mac.Pressure, b.mac.SwapUsed = 40e6, 22, machine.Warning, 14e9
	b.takes(Draw, "", 180*time.Millisecond, 9*time.Millisecond)
	if list := b.entries(); len(list) != 0 {
		t.Fatalf("written while it was being handled: %+v", list)
	}
	b.pass(every)
	list := b.entries()
	if len(list) != 1 {
		t.Fatalf("lines: %s", b.kinds())
	}
	e := list[0]
	if e.Kind != KindSlow || e.From != Window || e.What != "draw" || e.Ms != 180 || e.CPU != 9 || e.PID != os.Getpid() {
		t.Errorf("%+v", e)
	}
	if m := e.Mac; m == nil || m.Load != 22 || m.Cores != 10 || m.Pressure != machine.Warning || m.SwapUsed != 14000 || m.In < 35 || m.In > 40 || m.Out != 0 {
		t.Errorf("the computer: %+v", e.Mac)
	}
}

func TestAMinuteWithASlowMomentHasItsFigures(t *testing.T) {
	b := newBench(t, Window)
	b.takes(Key, "", 10*time.Millisecond, 0)
	b.takes(Key, "", 150*time.Millisecond, 0)
	Sent("terminal", 4000)
	b.pass(time.Minute)
	if got := b.kinds(); got != "slow minute" {
		t.Fatal(got)
	}
	m := b.entries()[1]
	if k := m.Times["key"]; k.N != 2 || k.Max != 150 || m.Sent["terminal"].Bytes != 4000 || m.Secs < 58 {
		t.Errorf("%+v", m)
	}
	// The hour has every minute, those with a line of their own too.
	b.takes(Key, "", 10*time.Millisecond, 0)
	b.pass(time.Hour)
	if last := b.entries()[2]; last.Kind != KindHour || last.Times["key"].N != 3 || !last.Start.Equal(m.began()) && last.Start.After(m.At) {
		t.Errorf("%+v", last)
	}
}

// An hour's line answers for any time in the hour, and a bad evening's lines
// don't push it out.
func TestTheHoursLinesAreFoundAndKept(t *testing.T) {
	b := newBench(t, Window)
	from := b.at
	b.takes(Key, "", 10*time.Millisecond, 0)
	b.pass(time.Hour + every)
	for i, c := range []struct {
		from, to time.Duration
		want     int
	}{{10 * time.Minute, 20 * time.Minute, 1}, {50 * time.Minute, 3 * time.Hour, 1}, {2 * time.Hour, 3 * time.Hour, 0}} {
		if list, err := Load(b.dir, from.Add(c.from), from.Add(c.to)); err != nil || len(list) != c.want {
			t.Errorf("%d: %+v, %v", i, list, err)
		}
	}
	for i := range 3 {
		os.WriteFile(filepath.Join(b.dir, fileFor(b.at.Add(time.Duration(i)*time.Hour))), make([]byte, 5<<20), 0o600)
	}
	clean(b.dir, b.at)
	list, _ := files(b.dir)
	if len(list) != 2 || !list[0].day || list[1].day {
		t.Errorf("left: %+v", list)
	}
}

// Within the hour the size is looked at again after every so much.
func TestABadHourIsCutShortToo(t *testing.T) {
	b := newBench(t, Window)
	old := filepath.Join(b.dir, fileFor(b.at.Add(-3*time.Hour)))
	b.takes(Draw, "", time.Second, 0)
	b.l.tick()
	os.WriteFile(old, make([]byte, keepBytes), 0o600)
	b.l.wrote = cleanEvery + 1
	b.takes(Draw, "", time.Second, 0)
	b.l.tick()
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
}

// So a few days of the log can say whether keys are slower while it swaps.
func TestTheHourKeepsSwappingMinutesApart(t *testing.T) {
	b := newBench(t, Window)
	b.takes(Key, "", 10*time.Millisecond, 0)
	b.pass(time.Minute)
	b.in = 20e6
	b.takes(Key, "", 60*time.Millisecond, 0)
	b.takes(Key, "", 60*time.Millisecond, 0)
	b.pass(time.Minute)
	b.in = 0
	b.pass(time.Hour)
	list := b.entries()
	if len(list) != 2 || list[0].Swapping || !list[1].Swapping || list[0].Times["key"].N != 1 || list[1].Times["key"].N != 2 {
		t.Errorf("%+v", list)
	}
}

func TestAFloodOfSlowMomentsIsKeptShort(t *testing.T) {
	b := newBench(t, Window)
	for i := range 200 {
		d := 120 * time.Millisecond
		if i == 100 {
			d = time.Second
		}
		b.takes(Key, "", d, 0)
		b.takes(Draw, "", 60*time.Millisecond, 0)
	}
	b.l.tick()
	keys, draws, worst := 0, 0, 0.0
	for _, e := range b.entries() {
		if e.Kind == KindSlow && e.What == "key" {
			keys++
			worst = max(worst, e.Ms)
		}
		if e.Kind == KindSlow && e.What == "draw" {
			draws++
		}
	}
	if keys != 4 || draws != 3 || worst != 1000 {
		t.Errorf("%d keys (worst %v) and %d drawings", keys, worst, draws)
	}
}

// A minute of keys slow to be drawn leaves room for those slow for another
// reason.
func TestEachReasonHasItsOwnFew(t *testing.T) {
	b := newBench(t, Window)
	for range 5 {
		for _, parts := range []Entry{{Draw: 150}, {Answer: 150}} {
			m := Begin()
			b.at = b.at.Add(150 * time.Millisecond)
			Felt(Key, m, parts)
		}
	}
	b.l.tick()
	draws, answers := 0, 0
	for _, e := range b.entries() {
		if e.Draw > 0 {
			draws++
		}
		if e.Answer > 0 {
			answers++
		}
	}
	if draws != 3 || answers != 3 {
		t.Errorf("%d slow to draw and %d to be answered", draws, answers)
	}
}

func TestTheServerSaysWhenTheComputerIsInTrouble(t *testing.T) {
	for _, who := range []string{Server, Window} {
		b := newBench(t, who)
		b.in = 80e6
		b.pass(2 * time.Minute)
		want := ""
		if who == Server { // once is enough
			want = "minute minute"
		}
		if got := b.kinds(); got != want {
			t.Errorf("%s: %q, want %q", who, got, want)
		}
	}
}

func TestALateTimerIsASlowMoment(t *testing.T) {
	b := newBench(t, Window)
	b.pass(10 * time.Second)
	b.at = b.l.due.Add(600 * time.Millisecond)
	b.l.tick()
	if list := b.entries(); len(list) != 1 || list[0].What != "late" || list[0].Ms != 600 {
		t.Errorf("%+v", list)
	}
	b.pass(10 * time.Second) // and it's on time from there
	if list := b.entries(); len(list) != 1 {
		t.Errorf("%+v", list)
	}
}

func TestOldFilesGo(t *testing.T) {
	b := newBench(t, Window)
	write := func(ago time.Duration, size int) string {
		p := filepath.Join(b.dir, fileFor(b.at.Add(-ago)))
		if err := os.WriteFile(p, []byte(strings.Repeat("x", size)), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	old, big, kept := write(8*24*time.Hour, 10), write(3*24*time.Hour, 5<<20), write(2*24*time.Hour, 5<<20)
	other := filepath.Join(b.dir, "not-ours.txt")
	os.WriteFile(other, nil, 0o600)
	b.takes(Draw, "", time.Second, 0)
	b.pass(every)
	for path, want := range map[string]bool{old: false, big: false, kept: true, other: true} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s there: %v, want %v", filepath.Base(path), err == nil, want)
		}
	}
	if info, err := os.Stat(filepath.Join(b.dir, fileFor(b.at))); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the new one: %v %v", info, err)
	}
}

func TestNothingIsRecordedWithNoLog(t *testing.T) {
	defer Use(nil)()
	End(Key, "", Begin())
	Since(Lock, "", time.Now())
	Sent("tabs", 1)
	Felt(Key, Begin(), Entry{})
	var m Mutex
	m.Lock()
	m.Unlock()
}

func TestWhatIsQuickCostsNoMemory(t *testing.T) {
	newBench(t, Window)
	var mu Mutex
	msg := any(fmt.Stringer(time.Second))
	Sent("screen", 1)
	n := testing.AllocsPerRun(1000, func() {
		m := Begin()
		Updated(msg, m)
		End(Draw, "", Begin())
		Sent("screen", 100)
		mu.Lock()
		mu.Unlock()
	})
	if n != 0 {
		t.Errorf("%v allocations a message", n)
	}
}

func TestALockHeldForLongSaysWhoHeldIt(t *testing.T) {
	b := newBench(t, Server)
	var mu Mutex
	mu.Lock()
	b.at = b.at.Add(80 * time.Millisecond)
	mu.Unlock()
	// One that was only tried for isn't held since the last one was.
	b.at = b.at.Add(time.Second)
	if !mu.TryLock() {
		t.Fatal("it's free")
	}
	mu.Unlock()
	b.pass(every)
	list := b.entries()
	if len(list) != 1 || list[0].What != "lock" || list[0].Ms != 80 || !strings.Contains(list[0].Name, "TestALockHeldForLong") || strings.Contains(list[0].Name, "/") {
		t.Errorf("%+v", list)
	}
}

func TestLoadPassesOverWhatItCantRead(t *testing.T) {
	b := newBench(t, Window)
	b.takes(Draw, "", time.Second, 0)
	b.pass(every)
	path := filepath.Join(b.dir, fileFor(b.at))
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("{\"at\": half a li\n\n")
	f.Close()
	if list := b.entries(); len(list) != 1 {
		t.Errorf("%+v", list)
	}
	if list, err := Load(b.dir, b.at.Add(time.Minute), b.at.Add(time.Hour)); err != nil || len(list) != 0 {
		t.Errorf("later: %+v, %v", list, err)
	}
	if list, err := Load(filepath.Join(b.dir, "none"), time.Time{}, b.at); err != nil || len(list) != 0 {
		t.Errorf("no folder: %+v, %v", list, err)
	}
}

func BenchmarkQuick(b *testing.B) {
	defer Use(New(Options{Dir: b.TempDir(), Who: Window}))()
	b.ReportAllocs()
	for b.Loop() {
		End(Draw, "", Begin())
	}
}

func BenchmarkMutex(b *testing.B) {
	defer Use(New(Options{Dir: b.TempDir(), Who: Server}))()
	var mu Mutex
	for b.Loop() {
		mu.Lock()
		mu.Unlock()
	}
}

// size is how much is in the log's files.
func (b *bench) size() (n int64) {
	list, _ := files(b.dir)
	for _, f := range list {
		if info, err := os.Stat(f.path); err == nil {
			n += info.Size()
		}
	}
	return n
}

// The most a minute can come to, with every sort of thing slow over and over,
// and what an hour with nothing slow does.
func TestHowMuchIsWritten(t *testing.T) {
	busy := newBench(t, Server)
	for range 20 {
		for w := range whats {
			busy.takes(w, "server.(*Server).something", sorts[w].slow, 0)
			busy.at = busy.at.Add(-sorts[w].slow) // so that it's all in one minute
		}
	}
	busy.pass(time.Minute + every)
	quiet := newBench(t, Server)
	for range 60 {
		for w := range whats {
			quiet.takes(w, "", time.Millisecond, 0)
		}
		quiet.pass(time.Minute)
	}
	quiet.pass(every)
	t.Logf("a bad minute: %d bytes, %d lines; a quiet hour: %d bytes, %d lines", busy.size(), len(busy.entries()), quiet.size(), len(quiet.entries()))
	if n := busy.size(); n < 10_000 || n > 30_000 {
		t.Errorf("a bad minute is %d bytes", n)
	}
	if n := quiet.size(); n == 0 || n > 3_000 {
		t.Errorf("a quiet hour is %d bytes", n)
	}
}

// The timer's own work, every two seconds, with the real computer read.
func BenchmarkTheTimer(b *testing.B) {
	l := New(Options{Dir: b.TempDir(), Who: Window})
	for b.Loop() {
		l.tick()
	}
}

// Swap is counted from when the computer started, so one reading missed must
// not have all of it look like the last two seconds'.
func TestAReadingThatFailsIsNotSwapping(t *testing.T) {
	for _, first := range []bool{true, false} {
		b := newBench(t, Window)
		b.mac.SwappedIn, b.mac.SwappedOut = 900e9, 900e9
		read, fail := b.l.o.Read, first
		o := b.l.o
		o.Read = func() (machine.Reading, error) {
			if fail {
				return machine.Reading{}, errors.New("no")
			}
			return read()
		}
		b.l = New(o) // the one newBench made has seen no swap at all
		t.Cleanup(Use(b.l))
		b.l.tick()
		fail = false
		b.pass(every)
		fail = true
		b.takes(Draw, "", 180*time.Millisecond, 0)
		b.pass(every)
		fail = false
		b.takes(Draw, "", 180*time.Millisecond, 0)
		b.pass(2 * time.Minute)
		none := 0
		for _, e := range b.entries() {
			if e.Mac == nil {
				none++
			} else if e.Swapping || e.Mac.In+e.Mac.Out > 0 {
				t.Errorf("first %v: a %s line says %+v", first, e.Kind, e.Mac)
			}
		}
		if none != 1 {
			t.Errorf("first %v: %d lines without the computer, want the one it couldn't be read for", first, none)
		}
	}
}

// Scrolls a program ignored don't use up the lines of a click that waited.
func TestWhatIsCountedApartHasLinesForEachSort(t *testing.T) {
	b := newBench(t, Window)
	felt := func(name string, d time.Duration) {
		m := Begin()
		b.at = b.at.Add(d)
		Felt(Nothing, m, Entry{Name: name, Answer: millis(d)})
	}
	for range 5 {
		felt("wheel", 6*time.Second)
	}
	felt("click", 8*time.Second)
	b.l.Flush()
	by := map[string]int{}
	for _, e := range b.entries() {
		if e.Kind == KindSlow {
			by[e.Name]++
		}
	}
	if by["wheel"] != 3 || by["click"] != 1 {
		t.Errorf("%v", by)
	}
}

// What waits for a terminal that is slow again and again is only put down to
// it with a line for each time, so more of those are written.
func TestATerminalSlowAgainAndAgainHasALineForEach(t *testing.T) {
	b := newBench(t, Window)
	for range 30 {
		b.takes(Write, "", 300*time.Millisecond, 0)
	}
	b.l.Flush()
	n := 0
	for _, e := range b.entries() {
		if e.What == "write" {
			n++
		}
	}
	if n != 12 {
		t.Errorf("%d lines", n)
	}
}

// A server frozen again and again in a minute has a line for each time too.
func TestAFrozenServerHasALineForEachTime(t *testing.T) {
	b := newBench(t, Server)
	for _, late := range []time.Duration{1500, 1500, 1500, 2500} {
		b.at = b.l.due.Add(late * time.Millisecond)
		b.l.tick()
	}
	b.pass(every)
	var got []float64
	for _, e := range b.entries() {
		if e.What == "late" {
			got = append(got, e.Ms)
		}
	}
	if len(got) != 4 || got[3] != 2500 {
		t.Errorf("%v", got)
	}
}
