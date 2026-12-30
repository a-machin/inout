package spend

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func start(t *testing.T, g *Gate, u Use) *Permit {
	t.Helper()
	p, err := g.Start(context.Background(), u)
	if err != nil {
		t.Fatalf("Start(%s): %v", u, err)
	}
	return p
}

func TestLowStopsWhatInOutStartsAndNotWhatWasAskedFor(t *testing.T) {
	g := New(High)
	own := start(t, g, Records)
	asked, err := g.Asked(context.Background(), Records)
	if err != nil {
		t.Fatal(err)
	}
	over := start(t, g, Records)
	over.Done()
	g.Set(Low)
	if context.Cause(own.Context()) != ErrLow {
		t.Errorf("InOut's own call wasn't ended: %v", context.Cause(own.Context()))
	}
	if errors.Is(context.Cause(over.Context()), ErrLow) {
		t.Error("one that was over was ended again")
	}
	if asked.Context().Err() != nil {
		t.Error("low ended what the user asked for")
	}
	if _, err := g.Start(context.Background(), Records); !errors.Is(err, ErrLow) {
		t.Errorf("Start on low: %v", err)
	}
	if _, err := g.Asked(context.Background(), Records); err != nil {
		t.Errorf("Asked on low: %v", err)
	}
	own.Done()
	asked.Done()
	if len(g.running) != 0 {
		t.Errorf("%d permits left behind", len(g.running))
	}
	g.Set(High)
	start(t, g, Records).Done()
}

func TestAPermitEndsWithItsOwnContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p, err := New(High).Asked(ctx, Records)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Done()
	cancel()
	if p.Context().Err() == nil {
		t.Error("it carried on")
	}
}

func TestSomethingNotOnTheListIsRefusedAndToldWhereToGo(t *testing.T) {
	_, err := New(High).Start(context.Background(), "made-up")
	if err == nil || !strings.Contains(err.Error(), "internal/spend/list.go") {
		t.Errorf("got %v", err)
	}
}

// Or kept would be the easy way round the check.
func TestNothingKeptOnLowCanCallAModel(t *testing.T) {
	for _, l := range []Level{Low, High} {
		g := New(l)
		if _, err := g.Start(context.Background(), Stopped); err == nil {
			t.Errorf("Start gave leave on %s", l)
		}
		if _, err := g.Asked(context.Background(), Stopped); err == nil {
			t.Errorf("Asked gave leave on %s", l)
		}
	}
}

func TestTextAndWakes(t *testing.T) {
	for _, c := range []struct {
		level     Level
		use       Use
		text      string
		wake, ask bool
	}{
		{High, ForumWake, "full", true, true},
		{Low, ForumWake, "short", false, true},
		{Low, Stopped, "full", true, true},
	} {
		g := New(c.level)
		if got := g.Text(c.use, "full", "short"); got != c.text {
			t.Errorf("%s on %s: text %q, want %q", c.use, c.level, got, c.text)
		}
		if g.MayWake(c.use, false) != c.wake || g.MayWake(c.use, true) != c.ask {
			t.Errorf("%s on %s: wakes wrong", c.use, c.level)
		}
	}
}

func TestThoseWatchingAreToldOnceAChange(t *testing.T) {
	g := New(High)
	var got []Level
	stop := g.Changed(func(l Level) {
		if g.Level() != l {
			t.Errorf("told %s at %s", l, g.Level())
		}
		got = append(got, l)
	})
	g.Set(High)
	g.Set(Low)
	g.Set(Low)
	g.Set("something else")
	stop()
	g.Set(Low)
	if len(got) != 2 || got[0] != Low || got[1] != High {
		t.Errorf("told %v", got)
	}
}

func TestEveryEntrySaysWhatItIsAndWhatLowDoes(t *testing.T) {
	seen := map[Use]bool{}
	for _, e := range List() {
		if e.What == "" || e.Why == "" || seen[e.Use] {
			t.Errorf("%s needs what it is and what low does to it, once", e.Use)
		}
		switch e.Low {
		case Stops, Shorter, Held, Kept:
		default:
			t.Errorf("%s: low does %q", e.Use, e.Low)
		}
		seen[e.Use] = true
	}
}

func TestCallsAreCountedInNumbersAndTheMeanIsOfFullDays(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state", "token-use.jsonl")
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.Local)
	g := New(High)
	g.Log = file
	call := func(daysAgo, tokens int, asked bool) {
		g.Now = func() time.Time { return now.AddDate(0, 0, -daysAgo) }
		p, err := g.permit(context.Background(), Records, asked)
		if err != nil {
			t.Fatal(err)
		}
		defer p.Done()
		if err := p.Count("made-up-model", Tokens{In: tokens, CacheRead: 10 * tokens}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := PerDay(file, now); got != (Mean{}) || err != nil {
		t.Errorf("with no file: %+v, %v", got, err)
	}
	call(3, 900, false) // the first day, which may not be a whole one
	if got, _ := PerDay(file, now); got.Days != 0 {
		t.Error("the first day counted as a full one")
	}
	call(2, 100, false)
	call(2, 100, false)
	call(2, 5000, true)
	call(1, 400, false)
	call(0, 7000, false)
	call(1, 0, false) // claude said nothing of what it used
	if got, err := PerDay(file, now); got != (Mean{Calls: 2, Tokens: 300, Days: 2}) || err != nil {
		t.Errorf("%+v, %v; want 2 calls and 300 tokens over 2 days", got, err)
	}
	if err := Trim(file, now.AddDate(0, 0, daysKept-1)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || strings.Count(string(data), "\n") != 2 {
		t.Errorf("after trimming: %q, %v; want the last two days' two lines", data, err)
	}
}
