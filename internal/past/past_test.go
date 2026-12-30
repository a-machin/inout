package past

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

var start = time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)

func at(d time.Duration) time.Time { return start.Add(d) }

func rows(text ...string) []string { return text }

func (t *Tab) mustGet(tt *testing.T, step int) Screen {
	tt.Helper()
	s, ok := t.Get(step)
	if !ok {
		tt.Fatalf("step %d isn't there", step)
	}
	return s
}

func TestGivesBackEachScreenAsItWas(t *testing.T) {
	tab := New(Usual).Tab()
	want := [][]string{
		rows("one", "", "three"),
		rows("one", "\x1b[31mred\x1b[m", "three"),
		rows("\x1b[31mred\x1b[m", "three", "four"), // moved up a row
		rows("one", "", "three"),                   // back to an earlier one
		rows("one", "wide"),                        // another size
		rows("", ""),
	}
	for i, w := range want {
		tab.keepNow(at(time.Duration(i)*time.Second), 10+i, w)
	}
	for i, w := range want {
		s := tab.mustGet(t, i+1)
		if !slices.Equal(s.Rows, w) || !s.At.Equal(at(time.Duration(i)*time.Second)) || s.Cols != 10+i || s.Step != i+1 || s.Oldest != 1 || s.Newest != len(want) {
			t.Errorf("step %d: %+v, want %q", i+1, s, w)
		}
	}
	for _, step := range []int{-1, 0, len(want) + 1} {
		if s, ok := tab.Get(step); ok {
			t.Errorf("step %d gave %+v", step, s)
		}
	}
}

func TestTheSameScreenAgainIsNoStep(t *testing.T) {
	tab := New(Usual).Tab()
	tab.keepNow(at(0), 10, rows("a", "b"))
	tab.keepNow(at(time.Second), 10, rows("a", "b"))
	if _, newest := tab.Held(); newest != 1 {
		t.Fatalf("%d steps", newest)
	}
}

func TestMovesByStepsAndByTime(t *testing.T) {
	tab := New(Usual).Tab()
	for i := range 100 {
		tab.keepNow(at(time.Duration(i)*2*time.Second), 10, rows(fmt.Sprint(i)))
	}
	for _, c := range []struct {
		from, by int
		ago      time.Duration
		want     int
	}{
		{50, -1, 0, 49},
		{50, 1, 0, 51},
		{50, -500, 0, 1},
		{50, 500, 0, 100},
		{50, 0, -10 * time.Second, 45},
		{50, 0, 10 * time.Second, 55},
		{50, 0, -11 * time.Second, 44}, // what showed then
		{50, 0, 11 * time.Second, 55},
		{50, 0, -time.Second, 49}, // always at least one
		{50, 0, time.Second, 51},
		{50, 0, -time.Hour, 1},
		{50, 0, time.Hour, 100},
		{1, -1, 0, 1},
		{100, 0, time.Second, 100},
		{0, 0, 0, 100}, // 0 is the newest
	} {
		if s, ok := tab.Move(c.from, c.by, c.ago); !ok || s.Step != c.want {
			t.Errorf("from %d by %d and %v: step %d, want %d", c.from, c.by, c.ago, s.Step, c.want)
		}
	}
	if _, ok := New(Usual).Tab().Move(0, 0, 0); ok {
		t.Error("an empty tab gave a screen")
	}
}

func (t *Tab) keepNow(at time.Time, cols int, rows []string) { t.Keep(at, at, cols, rows) }

func full(i, height, width int) []string {
	out := make([]string, height)
	for y := range out {
		out[y] = strings.Repeat(fmt.Sprintf("%06d ", i*height+y), width/7)
	}
	return out
}

func TestATabKeepsToItsCap(t *testing.T) {
	l := Limits{Tab: 1 << 20, All: 1 << 30, For: time.Hour}
	s := New(l)
	tab := s.Tab()
	for i := range 2000 {
		tab.keepNow(at(time.Duration(i)*time.Millisecond), 140, full(i, 50, 140))
		if got := s.Size(); got > l.Tab {
			t.Fatalf("%d bytes after %d screens", got, i+1)
		}
	}
	oldest, newest := tab.Held()
	if newest != 2000 || oldest < 1700 || oldest > 1950 {
		t.Errorf("holds %d to %d", oldest, newest)
	}
	if got := tab.mustGet(t, oldest).Rows; !slices.Equal(got, full(oldest-1, 50, 140)) {
		t.Errorf("the oldest held isn't as it was: %q", got[0])
	}
	if s, ok := tab.Move(1, 0, 0); !ok || s.Step != oldest {
		t.Errorf("one that has gone gives %d, want the oldest, %d", s.Step, oldest)
	}
}

func TestAScreenOverTheCapIsntKept(t *testing.T) {
	s := New(Limits{Tab: 10 << 10, All: 1 << 30, For: time.Hour})
	tab := s.Tab()
	tab.keepNow(at(0), 140, full(1, 500, 140))
	if got := s.Size(); got > 10<<10 {
		t.Errorf("holds %d bytes", got)
	}
	tab.keepNow(at(time.Second), 10, rows("small"))
	if got, ok := tab.Move(0, 0, 0); !ok || got.Rows[0] != "small" {
		t.Errorf("the next one: %+v", got)
	}
}

func TestTheOldestOfAllTabsGoesFirst(t *testing.T) {
	l := Limits{Tab: 1 << 20, All: 2 << 20, For: time.Hour}
	s := New(l)
	old, busy := s.Tab(), []*Tab{s.Tab(), s.Tab(), s.Tab()}
	old.keepNow(at(0), 10, rows("first"))
	for i := range 2000 {
		busy[i%3].keepNow(at(time.Duration(i+1)*time.Millisecond), 140, full(i, 50, 140))
		if got := s.Size(); got > l.All {
			t.Fatalf("%d bytes after %d screens", got, i)
		}
	}
	if _, ok := old.Move(0, 0, 0); ok {
		t.Error("the oldest is still there")
	}
	for i, b := range busy {
		if oldest, newest := b.Held(); newest-oldest < 20 {
			t.Errorf("busy tab %d holds %d to %d", i, oldest, newest)
		}
	}
}

func TestScreensGoWithTime(t *testing.T) {
	s := New(Limits{Tab: 4 << 20, All: 100 << 20, For: 10 * time.Minute})
	tab := s.Tab()
	for i := range 20 * 60 {
		now := at(time.Duration(i) * time.Second)
		tab.keepNow(now, 10, rows(fmt.Sprint(i)))
		oldest, _ := tab.Held()
		if got := now.Sub(tab.mustGet(t, oldest).At); got > 10*time.Minute || i > 660 && got < 9*time.Minute {
			t.Fatalf("after %ds the oldest is from %v ago", i, got)
		}
	}
	tab.Forget(at(40 * time.Minute)) // nothing written since
	if _, ok := tab.Move(0, 0, 0); ok || s.Size() != 0 {
		t.Errorf("still holds %d bytes", s.Size())
	}
	tab.keepNow(at(41*time.Minute), 10, rows("1199"))
	if got, ok := tab.Move(0, 0, 0); !ok || got.Rows[0] != "1199" {
		t.Errorf("the same screen, kept again after they went: %+v", got)
	}
}

// What counts is when a screen was last there, not when it was drawn.
func TestAScreenThatStoodForLongIsKeptFromWhenItWent(t *testing.T) {
	tab := New(Usual).Tab()
	tab.Keep(at(0), at(20*time.Second), 10, rows("a password"))
	tab.Keep(at(20*time.Second), at(15*time.Minute), 10, rows("the answer")) // there for a quarter of an hour
	tab.keepNow(at(15*time.Minute), 10, rows("next"))
	tab.Forget(at(15*time.Minute + 2*time.Second))
	if s, ok := tab.Move(0, -1, 0); !ok || s.Rows[0] != "the answer" {
		t.Errorf("one back is %+v", s)
	}
	if s, _ := tab.Move(0, -2, 0); s.Rows[0] == "a password" {
		t.Error("what went a quarter of an hour ago is still there")
	}
	tab.Forget(at(26 * time.Minute))
	if s, ok := tab.Move(0, 0, 0); ok {
		t.Errorf("still there: %+v", s)
	}
}

// However long a screen stays, and whatever is said of it meanwhile, those
// before it go ten minutes after they did, and the numbers stay as they were.
func TestThoseBeforeAScreenThatStaysGoOnTime(t *testing.T) {
	s := New(Usual)
	tab := s.Tab()
	tab.keepNow(at(0), 10, rows("a password"))
	tab.keepNow(at(5*time.Second), 10, rows("wiped"))
	stays := rows("stays")
	for now := 10 * time.Second; now < time.Hour; now += 2 * time.Second {
		tab.Keep(at(10*time.Second), at(now), 10, stays)
		tab.Forget(at(now))
		last, ok := tab.Move(0, 0, 0)
		if !ok || last.Rows[0] != "stays" || last.Step != 3 || !last.At.Equal(at(10*time.Second)) {
			t.Fatalf("after %v it shows %+v", now, last)
		}
		first, _ := tab.Move(1, 0, 0)
		if held := first.Rows[0] == "a password"; held != (now <= 575*time.Second) {
			t.Fatalf("after %v the password is held: %v", now, held)
		}
		size := 0
		for _, c := range tab.chunks {
			size += c.counted
		}
		if size != s.Size() {
			t.Fatalf("after %v it counts %d bytes and has %d", now, s.Size(), size)
		}
	}
	tab.keepNow(at(time.Hour), 10, rows("next"))
	if one, _ := tab.Move(0, -1, 0); one.Rows[0] != "stays" || one.Step != 3 {
		t.Errorf("one back: %+v", one)
	}
}

// None is there ten minutes after it went, however the ones after it fell.
func TestNoneOutlastsTenMinutes(t *testing.T) {
	for _, next := range []time.Duration{2, 15, 29, 31, 45, 58, 61, 90, 300, 900} {
		for _, then := range []time.Duration{1, 28, 29, 35, 700} {
			tab := New(Usual).Tab()
			tab.Keep(at(0), at(time.Second), 10, rows("a password"))
			shown := func(now time.Duration) string {
				switch {
				case now < next*time.Second:
					return "b"
				case now < (next+then)*time.Second:
					return "c"
				}
				return "d"
			}
			drawn, last := time.Second, "b"
			for now := time.Second; now <= 601*time.Second; now += time.Second {
				if s := shown(now); s != last {
					drawn, last = now, s
				}
				tab.Keep(at(drawn), at(now), 10, rows(last))
				if now%(2*time.Second) == 0 {
					tab.Forget(at(now))
				}
			}
			if s, ok := tab.Move(1, 0, 0); ok && s.Rows[0] == "a password" {
				t.Errorf("still there with changes after %d and %d s more", next, then)
			}
		}
	}
}

func TestAClockPutBackLetsGo(t *testing.T) {
	s := New(Usual)
	tab := s.Tab()
	tab.keepNow(at(time.Hour), 10, rows("a"))
	tab.Forget(at(0))
	if s.Size() != 0 {
		t.Error("it's kept until the clock catches up")
	}
}

// However little it's put back, and whatever drew last, or a screen would stay
// for that much longer.
func TestAClockPutBackALittleLetsGo(t *testing.T) {
	for _, quiet := range []bool{true, false} {
		s := New(Usual)
		tab, other := s.Tab(), s.Tab()
		tab.keepNow(at(0), 10, rows("a password"))
		tab.Forget(at(9 * time.Minute))
		if tab.Forget(at(9*time.Minute - time.Second)); s.Size() == 0 {
			t.Fatal("a second back let it go")
		}
		if quiet {
			tab.Forget(at(time.Minute))
		} else {
			other.keepNow(at(time.Minute), 10, rows("b"))
		}
		if _, ok := tab.Move(0, 0, 0); ok {
			t.Errorf("quiet %v: it's still there", quiet)
		}
	}
}

// A screen that's a lot by itself, as one with a colour for each cell is.
func TestScreensOfColours(t *testing.T) {
	s := New(Usual)
	tab := s.Tab()
	dense := func(i int) []string {
		out := make([]string, 50)
		for y := range out {
			out[y] = strings.Repeat(fmt.Sprintf("\x1b[38;2;%d;120;200m█", 100+y), 160)
		}
		out[49] = fmt.Sprint("step ", i)
		return out
	}
	for i := range 1000 {
		now := at(time.Duration(i/2) * 80 * time.Millisecond)
		tab.keepNow(now, 160, dense(i/2)) // each twice
	}
	if oldest, newest := tab.Held(); newest != 500 || oldest != 1 {
		t.Errorf("40 s of 500 screens are held as %d to %d in %d bytes", oldest, newest, s.Size())
	}
}

func TestNothingIsLeftOnceClosed(t *testing.T) {
	s := New(Usual)
	tab := s.Tab()
	tab.keepNow(at(0), 10, rows("a secret"))
	tab.Close()
	tab.keepNow(at(time.Second), 10, rows("another"))
	if _, ok := tab.Move(0, 0, 0); ok || s.Size() != 0 || len(s.tabs) != 0 {
		t.Errorf("holds %d bytes in %d tabs", s.Size(), len(s.tabs))
	}
	tab.Close()
}

// Many rows that differ use up the numbers a chunk has for them.
func TestMoreRowsThanAChunkCanNumber(t *testing.T) {
	tab := New(Limits{Tab: 1 << 30, All: 1 << 30, For: time.Hour}).Tab()
	n := 0
	screen := func(i int) []string {
		out := make([]string, 1000)
		for y := range out {
			out[y] = fmt.Sprint(i*1000 + y)
		}
		return out
	}
	for i := range 100 {
		tab.keepNow(at(time.Duration(i)*time.Millisecond), 10, screen(i))
		n++
	}
	for i := range n {
		if got := tab.mustGet(t, i+1).Rows; !slices.Equal(got, screen(i)) {
			t.Fatalf("screen %d starts %q", i, got[0])
		}
	}
}

func BenchmarkKeep(b *testing.B) {
	tab := New(Usual).Tab()
	screens := make([][]string, 100)
	for i := range screens {
		screens[i] = full(i, 50, 140)
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		tab.keepNow(at(time.Duration(i)*50*time.Millisecond), 140, screens[i%100])
	}
}
