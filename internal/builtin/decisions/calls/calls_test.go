package calls

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func intp(n int) *int { return &n }

// taken is a decision Claude took itself, as the add tool stores one.
func taken(number int, createdAt string) *store.Decision {
	return &store.Decision{
		Version: 1, ID: "d" + string(rune('0'+number)), Number: number, Kind: "choice", Title: "Which thing",
		Section: "claudes-call", State: "sent", DecidedBy: "claude", Step: intp(2), Impact: "easy-to-undo",
		Options:        []store.Option{{ID: 1, Label: "Keep it"}, {ID: 2, Label: "Drop it"}},
		Recommendation: &store.Recommendation{Option: 1, Reason: "less to change"},
		Answer:         &store.Answer{Option: intp(1), AnsweredAt: createdAt},
		SentAt:         createdAt, CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

func TestSince(t *testing.T) {
	a := taken(1, "2026-12-04T01:00:00.000Z")
	b := taken(2, "2026-12-04T03:00:00.000Z")
	b.Project = "garden"
	c := taken(3, "2026-12-04T05:00:00.000Z")
	c.DecidedBy = ""
	d := taken(4, "2026-12-04T02:00:00.000Z")
	d.Project = "garden"
	e := taken(5, "2026-12-04T06:00:00.000Z")
	e.CreatedAt = "not a time"
	every := []store.Located{{Repo: "r1", Decision: a}, {Repo: "r2", Decision: b}, {Repo: "r1", Decision: c}, {Repo: "r2", Decision: d}, {Repo: "r1", Decision: e}}
	ids := func(ls []store.Located) string {
		var out []string
		for _, l := range ls {
			out = append(out, l.Decision.ID)
		}
		return strings.Join(out, " ")
	}
	since := time.Date(2026, 12, 4, 1, 0, 0, 0, time.UTC)
	if got := ids(Since(every, since, "")); got != "d2 d4" {
		t.Errorf("after the time, newest first: %q", got)
	}
	if got := ids(Since(every, since.Add(-time.Hour), "")); got != "d2 d4 d1" {
		t.Errorf("earlier time: %q", got)
	}
	if got := ids(Since(every, since.Add(-time.Hour), "garden")); got != "d2 d4" {
		t.Errorf("one project: %q", got)
	}
	f := taken(6, "2026-12-04T04:00:00.000Z")
	f.DecidedBy, f.Overruled = "", true
	if got := ids(Since(append(every, store.Located{Repo: "r1", Decision: f}), since, "")); got != "d6 d2 d4" {
		t.Errorf("overruled stays: %q", got)
	}
	if got := ids(Since(every, since, "nowhere")); got != "" {
		t.Errorf("no match: %q", got)
	}
}

// One a check moved to the person is Claude's call from when an outcome closed
// it, so it is still new to the person though it was added before they looked.
func TestSinceGoesByWhenItWasTaken(t *testing.T) {
	d := taken(1, "2026-12-04T01:00:00.000Z")
	d.TakenAt = "2026-12-04T09:00:00.000Z"
	every := []store.Located{{Repo: "r1", Decision: d}, {Repo: "r1", Decision: taken(2, "2026-12-04T05:00:00.000Z")}}
	got := Since(every, time.Date(2026, 12, 4, 4, 0, 0, 0, time.UTC), "")
	if len(got) != 2 || got[0].Decision.ID != "d1" {
		t.Errorf("%+v", got)
	}
	over, err := Overrule(newStore(t, d), "d1", 2, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := Since([]store.Located{{Repo: "r1", Decision: over}}, time.Date(2026, 12, 4, 4, 0, 0, 0, time.UTC), ""); len(got) != 1 {
		t.Errorf("gone once overruled")
	}
}

// A call with no option taken is quoted in its own words.
func TestOverruleACallWithNoOption(t *testing.T) {
	d := taken(1, "2026-12-04T01:00:00.000Z")
	d.Answer = &store.Answer{Text: "Kept the text file"}
	st := newStore(t, d)
	got, err := Overrule(st, "d1", 2, "", "")
	if err != nil || got.Thread[len(got.Thread)-1].Text != "Overruled Claude's call (was Kept the text file)." {
		t.Errorf("%+v, %v", got, err)
	}
}

func newStore(t *testing.T, d *store.Decision) *store.Store {
	t.Helper()
	st := store.Open(filepath.Join(t.TempDir(), "r"))
	if err := st.Write(d); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestAgree(t *testing.T) {
	st := newStore(t, taken(1, "2026-12-04T01:00:00.000Z"))
	if err := Agree(st, "d1"); err != nil {
		t.Fatal(err)
	}
	d, _ := st.Read("d1")
	if d.AgreedAt == "" || d.DecidedBy != "claude" || d.State != "sent" {
		t.Errorf("agreed: %+v", d)
	}
	if d.UpdatedAt == "2026-12-04T01:00:00.000Z" {
		t.Errorf("updatedAt not stamped")
	}
	mine := taken(2, "2026-12-04T01:00:00.000Z")
	mine.DecidedBy = ""
	st2 := newStore(t, mine)
	if err := Agree(st2, "d2"); err == nil {
		t.Errorf("agreed with a decision Claude didn't take")
	}
	if err := Agree(st, "d9"); err == nil {
		t.Errorf("agreed with a missing decision")
	}
}

func TestOverrule(t *testing.T) {
	held := taken(1, "2026-12-04T01:00:00.000Z")
	held.HeldFor = &store.HeldFor{Tab: "t1", Session: "s1", At: "2026-12-04T01:00:00.000Z", As: "answer"}
	held.ToldAt, held.ToldTo = "2026-12-04T01:00:00.000Z", "s1"
	st := newStore(t, held)
	d, err := Overrule(st, "d1", 2, "", "")
	if err != nil {
		t.Fatal(err)
	}
	read, _ := st.Read("d1")
	for _, x := range []*store.Decision{d, read} {
		if !x.Overruled || x.DecidedBy != "" || x.State != "ready" || x.Section != "needs-you" || x.SentAt != "" || x.HeldFor != nil || x.ToldAt != "" || x.ToldTo != "" {
			t.Errorf("overruled: %+v", x)
		}
		if x.Answer == nil || x.Answer.Option == nil || *x.Answer.Option != 2 || x.Answer.AnsweredAt == "" {
			t.Errorf("answer: %+v", x.Answer)
		}
		last := x.Thread[len(x.Thread)-1]
		if last.Who != "person" || last.Text != "Overruled Claude's call (was option 1, Keep it)." || last.At == "" {
			t.Errorf("thread: %+v", last)
		}
	}
	if _, err := Overrule(st, "d1", 1, "", ""); err == nil {
		t.Errorf("overruled twice")
	}

	st2 := newStore(t, taken(1, "2026-12-04T01:00:00.000Z"))
	if _, err := Overrule(st2, "d1", 7, "", ""); err == nil {
		t.Errorf("an option that doesn't exist")
	}
	if _, err := Overrule(st2, "d1", 0, "", ""); err == nil {
		t.Errorf("no option and no text")
	}
	typed, err := Overrule(st2, "d1", 0, "Do neither", "")
	if err != nil || typed.Answer.Option != nil || typed.Answer.Text != "Do neither" {
		t.Errorf("typed answer: %+v %v", typed, err)
	}
	mine := taken(3, "2026-12-04T01:00:00.000Z")
	mine.DecidedBy = ""
	st3 := newStore(t, mine)
	if _, err := Overrule(st3, "d3", 2, "", ""); err == nil {
		t.Errorf("overruled a decision Claude didn't take")
	}
}

func TestSeen(t *testing.T) {
	dir := t.TempDir()
	s := NewSeen(dir)
	if !s.LastLooked().IsZero() {
		t.Errorf("missing file should be the zero time")
	}
	at := time.Date(2026, 12, 4, 3, 4, 5, 0, time.UTC)
	if err := s.Looked(at); err != nil {
		t.Fatal(err)
	}
	if got := NewSeen(dir).LastLooked(); !got.Equal(at) {
		t.Errorf("read back %v", got)
	}
}

func TestLookReturnsTheLookBeforeInOneStep(t *testing.T) {
	s := NewSeen(t.TempDir())
	first := time.Date(2026, 12, 4, 9, 40, 0, 0, time.UTC)
	was, err := s.Look(first)
	if err != nil || !was.IsZero() {
		t.Fatalf("first look: %v %v", was, err)
	}
	was, err = s.Look(first.Add(time.Hour))
	if err != nil || !was.Equal(first) {
		t.Errorf("second look: %v %v", was, err)
	}
	if !s.LastLooked().Equal(first.Add(time.Hour)) {
		t.Errorf("last looked %v", s.LastLooked())
	}
}

func TestOverruleKeepsTheReason(t *testing.T) {
	st := newStore(t, taken(1, "2026-12-04T01:00:00.000Z"))
	d, err := Overrule(st, "d1", 2, "", " too slow ")
	if err != nil {
		t.Fatal(err)
	}
	read, _ := st.Read("d1")
	for _, x := range []*store.Decision{d, read} {
		if x.Answer == nil || x.Answer.OverruleReason != "too slow" {
			t.Errorf("answer: %+v", x.Answer)
		}
	}
}
