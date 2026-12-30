package term

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AaronMachin/inout/internal/past"
	"github.com/AaronMachin/inout/internal/store"
)

// ownPast gives the test a store of its own.
func ownPast(tb testing.TB) *past.Store {
	was := pastScreens
	pastScreens = past.New(past.Usual)
	tb.Cleanup(func() { pastScreens = was })
	return pastScreens
}

func top(s past.Screen) string {
	if len(s.Rows) == 0 {
		return ""
	}
	return strings.TrimRight(s.Rows[0], " ")
}

// What was drawn over is still there to go back to: a red line Claude's next
// drawing wiped.
func TestPastHasWhatWasDrawnOver(t *testing.T) {
	ownPast(t)
	synctest.Test(t, func(t *testing.T) {
		tm := quietTerm(20, 3)
		defer tm.closeEmulator()
		tm.output([]byte("\x1b[31moven too hot\x1b[m"))
		red := time.Now()
		time.Sleep(time.Second)
		tm.output([]byte("\x1b[2J\x1b[Hbaking"))
		time.Sleep(time.Second)
		tm.output([]byte("\x1b[2J\x1b[Hdone"))

		now, ok := tm.Past(0, 0, 0)
		if !ok || top(now) != "done" || now.Step != 3 {
			t.Fatalf("now: %+v", now)
		}
		if s, _ := tm.Past(now.Step, -1, 0); top(s) != "baking" {
			t.Errorf("one back: %+v", s)
		}
		s, _ := tm.Past(now.Step, -2, 0)
		if !strings.Contains(top(s), "31m") || !strings.Contains(top(s), "oven too hot") || !s.At.Equal(red.Truncate(time.Millisecond)) || len(s.Rows) != 3 || s.Cols != 20 {
			t.Errorf("two back: %+v, drawn %v", s, red)
		}
		if again, _ := tm.Past(0, 0, 0); again.Step != now.Step {
			t.Errorf("asking again made step %d", again.Step)
		}
	})
}

// A drawing that comes in several writes is one step, and one that never stops
// for long is kept four times a second.
func TestPastLeavesOutHalfDrawnScreens(t *testing.T) {
	ownPast(t)
	synctest.Test(t, func(t *testing.T) {
		tm := quietTerm(20, 3)
		defer tm.closeEmulator()
		for i := range 10 {
			tm.output([]byte("\x1b[2J\x1b[H"))
			time.Sleep(time.Millisecond)
			fmt.Fprintf(writes{tm}, "screen %d", i)
			time.Sleep(time.Second)
		}
		for i := 9; i >= 0; i-- {
			if s, _ := tm.Past(0, i-9, 0); !strings.HasPrefix(top(s), fmt.Sprintf("screen %d", i)) {
				t.Errorf("%d back: %q", 9-i, top(s))
			}
		}
		before, _ := tm.Past(0, 0, 0)
		time.Sleep(time.Second)
		tm.output([]byte("\x1b[2J\x1b[H")) // half done, just after someone asked
		time.Sleep(time.Millisecond)
		tm.output([]byte("after asking"))
		if s, _ := tm.Past(0, -1, 0); !strings.HasPrefix(top(s), "screen 9") {
			t.Errorf("before that: %q", top(s))
		}
		for i := range 1000 { // ten seconds
			fmt.Fprintf(writes{tm}, "\r\nline %d", i)
			time.Sleep(10 * time.Millisecond)
		}
		if after, _ := tm.Past(0, 0, 0); after.Step-before.Step < 35 || after.Step-before.Step > 45 {
			t.Errorf("%d steps in ten seconds of printing", after.Step-before.Step)
		}
	})
}

type writes struct{ tm *Term }

func (w writes) Write(p []byte) (int, error) { w.tm.output(p); return len(p), nil }

// The screen a window reads is the same with it kept in between.
func TestTheScreenIsReadAfreshOnceItChanges(t *testing.T) {
	tm := quietTerm(20, 3)
	defer tm.closeEmulator()
	tm.output([]byte("one"))
	first := tm.View().Lines
	first[0] = "changed by whoever read it"
	if got := strings.TrimSpace(tm.View().Lines[0]); got != "one" {
		t.Errorf("read again: %q", got)
	}
	tm.output([]byte(" two"))
	if got := strings.TrimSpace(tm.View().Lines[0]); got != "one two" {
		t.Errorf("after more: %q", got)
	}
	tm.Resize(4, 2)
	if got := tm.View().Lines; len(got) != 2 {
		t.Errorf("after a resize: %q", got)
	}
}

func TestPastGoesWithTheProgram(t *testing.T) {
	s := ownPast(t)
	tm := quietTerm(20, 3)
	tm.output([]byte("a password"))
	if _, ok := tm.Past(0, 0, 0); !ok || s.Size() == 0 {
		t.Fatal("nothing was kept")
	}
	tm.closeEmulator()
	if _, ok := tm.Past(0, 0, 0); ok || s.Size() != 0 {
		t.Errorf("%d bytes are left", s.Size())
	}
}

func TestPastGoesInTimeWithNothingWritten(t *testing.T) {
	s := ownPast(t)
	synctest.Test(t, func(t *testing.T) {
		tm := quietTerm(20, 3)
		defer tm.closeEmulator()
		tm.output([]byte("early"))
		time.Sleep(time.Second)
		tm.output([]byte("\x1b[2J\x1b[Hlater"))
		tm.Past(0, 0, 0)
		time.Sleep(11 * time.Minute)
		tm.ForgetPast()
		if s.Size() != 0 {
			t.Errorf("%d bytes are left", s.Size())
		}
		if got, ok := tm.Past(0, -1, 0); !ok || top(got) != "later" {
			t.Errorf("what it shows now: %+v", got)
		}
	})
}

// One that showed for half an hour is there to go back to once it's drawn over,
// whether someone asked for it meanwhile or not.
func TestPastHasAScreenThatStoodForLong(t *testing.T) {
	for _, asked := range []bool{false, true} {
		ownPast(t)
		synctest.Test(t, func(t *testing.T) {
			tm := quietTerm(20, 3)
			defer tm.closeEmulator()
			tm.output([]byte("the answer"))
			if asked {
				tm.Past(0, 0, 0)
			}
			for range 900 {
				time.Sleep(2 * time.Second)
				tm.ForgetPast()
			}
			tm.output([]byte("\x1b[Hnext, please"))
			time.Sleep(2 * time.Second)
			tm.ForgetPast()
			if s, _ := tm.Past(0, -1, 0); !strings.HasPrefix(top(s), "the answer") {
				t.Errorf("asked %v: one back is %q", asked, top(s))
			}
		})
	}
}

// What the store says it holds is what it takes.
func TestTheStoreCountsWhatItTakes(t *testing.T) {
	took, said, _ := busyTabs(t, 5, 2)
	if took > said+said/10 {
		t.Errorf("it says %d bytes and takes %d", said, took)
	}
}

// Clearing the screen at a shell's prompt clears what it showed before too, as
// there may have been a password on it. Nothing else that wipes the screen does:
// Claude does that to draw itself again.
func TestClearLetsGoOfPastScreens(t *testing.T) {
	const wipe = "\x1b[H\x1b[2J\x1b[3J"
	mark := func(words string) (start, end string) {
		return "\x1b]133;C;inout=5;" + words + "\a", "\x1b]133;D;0;inout=5;1\a"
	}
	for name, c := range map[string]struct {
		words string
		goes  bool
	}{
		"clear": {"clear", true}, "reset": {"reset", true}, "with a flag": {"clear -x", true},
		"command clear": {"command clear", true}, "its path": {"/usr/bin/clear", true}, "a semicolon": {"clear;", true}, "what clear is": {"command -v clear", false},
		"a script of the same name": {"./reset", false}, "one in a folder": {"scripts/reset --hard", false}, "more than the mark has room for": {"command clear -x ;", false},
		"clear before something else": {"clear && claude", false}, "claude": {"claude", false}, "a name like it": {"clear-cache", false},
	} {
		t.Run(name, func(t *testing.T) {
			ownPast(t)
			synctest.Test(t, func(t *testing.T) {
				tm := quietTerm(20, 3)
				defer tm.closeEmulator()
				tm.output([]byte("a password"))
				time.Sleep(time.Second)
				start, end := mark(c.words)
				tm.output([]byte(start))
				tm.output([]byte(wipe))
				time.Sleep(time.Second)
				tm.output([]byte(end + "~ %"))
				time.Sleep(time.Second)
				tm.output([]byte(" ls"))
				last, ok := tm.Past(0, 0, 0)
				if !ok || !strings.Contains(top(last), "ls") {
					t.Fatalf("now: %+v", last)
				}
				found := false
				for n := last.Oldest; n <= last.Newest; n++ {
					s, _ := tm.Past(n, 0, 0)
					found = found || strings.Contains(strings.Join(s.Rows, ""), "a password")
				}
				if found == c.goes {
					t.Errorf("the password is still there: %v", found)
				}
			})
		})
	}
}

// BenchmarkFiftyTabs is the memory 50 tabs take that all redraw for ten
// minutes. It takes a minute or two: run it with -benchtime 1x.
func BenchmarkFiftyTabs(b *testing.B) {
	for range b.N {
		took, said, back := busyTabs(b, 50, 10)
		b.ReportMetric(float64(took)/(1<<20), "MB")
		b.ReportMetric(float64(said)/(1<<20), "MB-counted")
		b.ReportMetric(back.Minutes(), "minutes-back")
	}
}

// busyTabs has tabs redraw for minutes on a clock of its own, and gives the
// memory that took, what the store says and how far back a tab then goes.
func busyTabs(tb testing.TB, tabs, minutes int) (took, said int, back time.Duration) {
	r := &redraws{cols: 160, rows: 50}
	var frames [][]byte
	for range minutes {
		frames = append(frames, r.minute()...)
	}
	return keepAll(tb, tabs, time.Second/redrawsASecond, frames)
}

// keepAll has tabs print frames, one every so often, as busyTabs does.
func keepAll(tb testing.TB, tabs int, every time.Duration, frames [][]byte) (took, said int, back time.Duration) {
	s := ownPast(tb)
	heap := func() int {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int(m.HeapAlloc)
	}
	now := time.Now()
	var terms []*Term
	for range tabs {
		tm := newTerm(160, 50, 10, store.Modes{}, func([]byte) {})
		defer tm.closeEmulator()
		for _, f := range frames[:min(100, len(frames))] {
			tm.output(f)
		}
		tm.unkept = false
		terms = append(terms, tm)
	}
	was, had := heap(), s.Size()
	for _, f := range frames {
		now = now.Add(every)
		for _, tm := range terms {
			tm.mu.Lock()
			tm.emu.Write(f)
			tm.drew(now)
			tm.keep(now)
			tm.lines = nil
			tm.mu.Unlock()
		}
	}
	took, said = heap()-was, s.Size()-had
	last, ok := terms[0].past.Move(0, 0, 0)
	if !ok || !slices.Equal(last.Rows, terms[0].View().Lines) {
		tb.Error("the newest isn't what the screen shows")
	}
	first, _ := terms[0].past.Move(last.Oldest, 0, 0)
	if size := s.Size(); size > past.Usual.All {
		tb.Errorf("%d bytes, over the cap", size)
	}
	return took, said, last.At.Sub(first.At)
}

// BenchmarkHowFarBack is how far back one tab goes: a session at work, a quiet
// one with a new line a minute, and a program that changes every row twelve
// times a second. Run it with -benchtime 1x.
func BenchmarkHowFarBack(b *testing.B) {
	r := &redraws{cols: 160, rows: 50}
	var working, quiet, all [][]byte
	for range 15 {
		working = append(working, r.minute()...)
		quiet = append(quiet, []byte("\r\n"+r.row(len(quiet))))
	}
	for i := range 5 * 60 * redrawsASecond {
		screen := "\x1b[H"
		for y := range 49 {
			screen += r.row(i*49+y) + "\x1b[K\r\n"
		}
		all = append(all, []byte(screen))
	}
	for _, c := range []struct {
		name   string
		every  time.Duration
		frames [][]byte
	}{{"working", time.Second / redrawsASecond, working}, {"quiet", time.Minute, quiet}, {"every row", time.Second / redrawsASecond, all}} {
		b.Run(c.name, func(b *testing.B) {
			for range b.N {
				_, said, back := keepAll(b, 1, c.every, c.frames)
				b.ReportMetric(float64(said)/(1<<20), "MB")
				b.ReportMetric(back.Minutes(), "minutes-back")
			}
		})
	}
}

// BenchmarkOutputKept is BenchmarkOutput with every screen kept, which is what
// a redraw that stood costs.
func BenchmarkOutputKept(b *testing.B) {
	for _, shown := range []bool{false, true} {
		b.Run(fmt.Sprintf("shown=%v", shown), func(b *testing.B) {
			ownPast(b)
			t := quietTerm(160, 50)
			defer t.closeEmulator()
			frames := (&redraws{cols: 160, rows: 50}).minute()
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				t.output(frames[i%len(frames)])
				if shown {
					t.View()
				}
				t.keptOr = time.Time{}
			}
		})
	}
}

// BenchmarkPast is a step back, from the end and from the middle.
func BenchmarkPast(b *testing.B) {
	ownPast(b)
	t := quietTerm(160, 50)
	defer t.closeEmulator()
	for range 10 {
		for _, f := range (&redraws{cols: 160, rows: 50}).minute() {
			t.output(f)
			t.keptOr = time.Time{}
		}
	}
	now, _ := t.Past(0, 0, 0)
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		t.Past(now.Newest-i%(now.Newest-now.Oldest), -1, 0)
	}
}
