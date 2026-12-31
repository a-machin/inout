package decisions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/calls"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

var sinceNow = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

func sd(id string, made time.Time, over ...func(*store.Decision)) *store.Decision {
	d := &store.Decision{ID: id, Session: "s1", Section: "needs-you", State: "open", Kind: "choice", CreatedAt: made.Format(time.RFC3339Nano)}
	for _, f := range over {
		f(d)
	}
	return d
}

func TestSinceLineCounts(t *testing.T) {
	at := sinceNow.Add(-2 * time.Hour)
	after, before := at.Add(time.Hour), at.Add(-time.Hour)
	ds := []*store.Decision{
		sd("d1", after),
		sd("d2", after, func(d *store.Decision) { d.Section, d.DecidedBy, d.State = "claudes-call", "claude", "sent" }),
		sd("d3", after, func(d *store.Decision) { d.Section, d.DecidedBy, d.State = "claudes-call", "claude", "sent" }),
		sd("d4", before, func(d *store.Decision) { d.SupersededBy, d.State = "d1", "superseded" }),
		sd("d5", after, func(d *store.Decision) { d.WithdrawnBy, d.State = "check", "withdrawn" }),
		sd("d6", before, func(d *store.Decision) {
			d.State = "sent"
			d.Outcomes = []store.Outcome{{At: before.Format(time.RFC3339Nano), Did: "old"}, {At: after.Format(time.RFC3339Nano), Did: "did it"}}
		}),
		sd("d7", before),
	}
	got := SinceLine(ds, ds, at, sinceNow)
	want := "since 2h: 1 new · 2 Claude's calls · 1 replaced · 1 outcome"
	if got != want {
		t.Errorf("SinceLine = %q, want %q", got, want)
	}
}

func TestSinceLineEmptyWhenNothingMovedOrNeverLooked(t *testing.T) {
	at := sinceNow.Add(-time.Hour)
	ds := []*store.Decision{sd("d1", at.Add(-time.Minute)), sd("d2", at.Add(time.Minute), func(d *store.Decision) { d.WithdrawnBy = "check" })}
	if got := SinceLine(ds, ds, at, sinceNow); got != "" {
		t.Errorf("nothing moved: %q", got)
	}
	if got := SinceLine([]*store.Decision{sd("d3", sinceNow.Add(-time.Minute))}, nil, time.Time{}, sinceNow); got != "" {
		t.Errorf("never looked: %q", got)
	}
}

// New counts only what is in Needs you: one added straight into Already
// decided is not new.
func TestSinceLineNewIsNeedsYouOnly(t *testing.T) {
	at := sinceNow.Add(-time.Hour)
	ds := []*store.Decision{sd("d1", at.Add(time.Minute), func(d *store.Decision) { d.Section, d.State = "already-decided", "sent" })}
	if got := SinceLine(ds, ds, at, sinceNow); got != "" {
		t.Errorf("already decided counted: %q", got)
	}
}

func TestLookedMarksAndReads(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	l := NewLooked(dir)
	if !l.At("s1").IsZero() {
		t.Fatal("an unknown session has a time")
	}
	t1 := sinceNow.Add(-time.Hour)
	if err := l.Mark([]string{"s1", "s2"}, t1); err != nil {
		t.Fatal(err)
	}
	t2 := sinceNow
	if err := l.Mark([]string{"s2"}, t2); err != nil {
		t.Fatal(err)
	}
	if got := NewLooked(dir).At("s1"); !got.Equal(t1) {
		t.Errorf("s1 at %v, want %v", got, t1)
	}
	if got := l.At("s2"); !got.Equal(t2) {
		t.Errorf("s2 at %v, want %v", got, t2)
	}
	if !l.At("s3").IsZero() {
		t.Error("s3 was never looked at")
	}
	b, err := os.ReadFile(filepath.Join(dir, "looked.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil || len(m) != 2 {
		t.Errorf("looked.json %s: %v", b, err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*.tmp"))
	if len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestOverlayGroupSaysWhatMovedSinceLooked(t *testing.T) {
	w := overlayTestWorld(map[string]tabRecord{
		"t1": {ID: "t1", Number: 1, Name: "api", Session: "A"},
		"t2": {ID: "t2", Number: 2, Name: "web", Session: "B"},
	},
		overlayDec("d1", "A", "2026-12-15T11:00:00.000Z"),
		// Answered, so not in the overlay, but its outcome still counts.
		overlayDec("d2", "A", "2026-12-15T09:00:00.000Z", func(d *store.Decision) {
			d.State = "sent"
			d.Outcomes = []store.Outcome{{At: "2026-12-15T11:30:00.000Z", Did: "did it"}}
		}),
		overlayDec("d3", "B", "2026-12-15T11:00:00.000Z"))
	w.lookedAt = map[string]time.Time{"A": time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)}
	w.now = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	for _, o := range []*pane.Overlay{overlayFor(w, "t1", nil), boardFor(w, nil, newOverlayMemo(), nil)} {
		since := map[string]string{}
		for _, g := range o.Groups {
			since[g.Session] = g.Since
		}
		if since["A"] != "since 2h: 1 new · 1 outcome" || since["B"] != "" {
			t.Errorf("since %q", since)
		}
	}
}

func TestLookedActionMarksTheSessions(t *testing.T) {
	dir := shortDir(t)
	looked := NewLooked(dir)
	seen := calls.NewSeen(dir)
	_, r := standaloneWith(t, overlayTwoTabWorld, paneDeps{looked: looked, seen: seen})
	o := r.connectAs(pane.Hello{Mode: "tab"})
	o.until("the overlay's first", func(s pane.Snapshot) bool { return s.Overlay != nil })
	o.act(pane.Action{Do: "looked", Sessions: []string{"s1"}})
	waitFor(t, "s1 marked", func() bool { return !looked.At("s1").IsZero() })
	if !looked.At("s2").IsZero() {
		t.Error("s2 marked, but it wasn't drawn")
	}
	if !seen.LastLooked().IsZero() {
		t.Error("a look at sessions marked a look at Claude's calls")
	}
}

// New is what still waits on the user: one already answered, parked or withdrawn
// isn't.
func TestSinceLineNewIsStillWaitingOnly(t *testing.T) {
	at := sinceNow.Add(-time.Hour)
	for _, state := range []string{"ready", "sent", "parked", "withdrawn"} {
		ds := []*store.Decision{sd("d1", at.Add(time.Minute), func(d *store.Decision) { d.State = state })}
		if got := SinceLine(ds, ds, at, sinceNow); got != "" {
			t.Errorf("%s counted: %q", state, got)
		}
	}
}
