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
		tab.Keep(at(time.Duration(i)*time.Second), 10+i, w)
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
	tab.Keep(at(0), 10, rows("a", "b"))
	tab.Keep(at(time.Second), 10, rows("a", "b"))
	if _, newest := tab.Held(); newest != 1 {
		t.Fatalf("%d steps", newest)
	}
}

func TestMovesByStepsAndByTime(t *testing.T) {
	tab := New(Usual).Tab()
	for i := range 100 {
		tab.Keep(at(time.Duration(i)*2*time.Second), 10, rows(fmt.Sprint(i)))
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
		tab.Keep(at(time.Duration(i)*time.Millisecond), 140, full(i, 50, 140))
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
	tab.Keep(at(0), 140, full(1, 500, 140))
	if got := s.Size(); got > 10<<10 {
		t.Errorf("holds %d bytes", got)
	}
	tab.Keep(at(time.Second), 10, rows("small"))
	if got, ok := tab.Move(0, 0, 0); !ok || got.Rows[0] != "small" {
		t.Errorf("the next one: %+v", got)
	}
}

func TestTheOldestOfAllTabsGoesFirst(t *testing.T) {
	l := Limits{Tab: 1 << 20, All: 2 << 20, For: time.Hour}
	s := New(l)
	old, busy := s.Tab(), []*Tab{s.Tab(), s.Tab(), s.Tab()}
	old.Keep(at(0), 10, rows("first"))
	for i := range 2000 {
		busy[i%3].Keep(at(time.Duration(i+1)*time.Millisecond), 140, full(i, 50, 140))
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
		tab.Keep(now, 10, rows(fmt.Sprint(i)))
		oldest, _ := tab.Held()
		if got := now.Sub(tab.mustGet(t, oldest).At); got > 10*time.Minute || i > 660 && got < 9*time.Minute {
			t.Fatalf("after %ds the oldest is from %v ago", i, got)
		}
	}
	tab.Forget(at(40 * time.Minute)) // nothing written since
	if _, ok := tab.Move(0, 0, 0); ok || s.Size() != 0 {
		t.Errorf("still holds %d bytes", s.Size())
	}
	tab.Keep(at(41*time.Minute), 10, rows("1199"))
	if got, ok := tab.Move(0, 0, 0); !ok || got.Rows[0] != "1199" {
		t.Errorf("the same screen, kept again after they went: %+v", got)
	}
}

func TestNothingIsLeftOnceClosed(t *testing.T) {
	s := New(Usual)
	tab := s.Tab()
	tab.Keep(at(0), 10, rows("a secret"))
	tab.Close()
	tab.Keep(at(time.Second), 10, rows("another"))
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
		tab.Keep(at(time.Duration(i)*time.Millisecond), 10, screen(i))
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
		tab.Keep(at(time.Duration(i)*50*time.Millisecond), 140, screens[i%100])
	}
}
