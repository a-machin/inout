package pane

import (
	"encoding/json"
	"testing"
	"time"
)

func dd(repo, group, id string, n int, created time.Time) DashDecision {
	d := DashDecision{Repo: repo}
	d.Folder = "/s/" + repo
	d.ID, d.Group, d.Number = id, group, n
	if !created.IsZero() {
		d.CreatedAt = created.Format(time.RFC3339)
	}
	return d
}

func day(m time.Month, d int) time.Time {
	return time.Date(2026, m, d, 9, 0, 0, 0, time.Local)
}

func TestDashDecisionReadsStoreJSON(t *testing.T) {
	var d DashDecision
	raw := `{"id":"d3","group":"G","impact":"hard-to-undo","withdrawnBy":"check","withdrawnReason":"vague","state":"withdrawn","outcomes":[{"did":"x"}]}`
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatal(err)
	}
	if d.ID != "d3" || d.Group != "G" || d.Impact != "hard-to-undo" || d.WithdrawnBy != "check" || len(d.Outcomes) != 1 {
		t.Fatalf("got %+v", d)
	}
}

func TestDashDecisionReadsSupersedes(t *testing.T) {
	var d DashDecision
	if err := json.Unmarshal([]byte(`{"id":"d2","supersedes":"d1","supersededBy":"d3"}`), &d); err != nil {
		t.Fatal(err)
	}
	if d.Supersedes != "d1" || d.SupersededBy != "d3" {
		t.Fatalf("got %+v", d)
	}
}

func TestWorksKeepRepoAndGroupApart(t *testing.T) {
	ws := Works([]DashDecision{
		dd("a", "G", "d1", 1, day(12, 1)),
		dd("b", "G", "d1", 1, day(12, 1)),
	})
	if len(ws) != 2 {
		t.Fatalf("want 2 works, got %d", len(ws))
	}
	if ws[0].Key() != "a/G" || ws[1].Key() != "b/G" {
		t.Fatalf("keys %q %q", ws[0].Key(), ws[1].Key())
	}
	if ws[0].Decisions[0].Key() != "a/d1" || ws[1].Decisions[0].Key() != "b/d1" {
		t.Fatal("decision keys not kept apart")
	}
}

func TestWorksNewestFirst(t *testing.T) {
	ws := Works([]DashDecision{
		dd("r", "Old", "d1", 1, day(12, 9)),
		dd("r", "New", "d2", 2, day(12, 10)),
		dd("r", "New", "d1", 1, day(12, 2)),
	})
	if ws[0].Group != "New" || ws[1].Group != "Old" {
		t.Fatalf("order %s, %s", ws[0].Group, ws[1].Group)
	}
	if ws[0].Decisions[0].ID != "d1" || ws[0].Decisions[1].ID != "d2" {
		t.Fatal("decisions not oldest first")
	}
	if !ws[0].Newest.Equal(day(12, 10)) {
		t.Fatalf("newest %v", ws[0].Newest)
	}
}

func TestByWeekFoldsOlderWeeks(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.Local)
	mk := func(g string, t time.Time) Work { return Work{Repo: "r", Group: g, Newest: t} }
	this, earlier := ByWeek([]Work{
		mk("a", day(12, 8)), mk("b", day(12, 3)), mk("c", day(11, 26)),
	}, now)
	if len(this) != 1 || this[0].Group != "a" {
		t.Fatalf("this week %+v", this)
	}
	if len(earlier) != 2 {
		t.Fatalf("earlier %+v", earlier)
	}
	if !earlier[0].Monday.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, time.Local)) ||
		!earlier[1].Monday.Equal(time.Date(2026, 11, 23, 0, 0, 0, 0, time.Local)) {
		t.Fatalf("mondays %v %v", earlier[0].Monday, earlier[1].Monday)
	}
	if earlier[0].Works[0].Group != "b" || earlier[1].Works[0].Group != "c" {
		t.Fatal("works in wrong weeks")
	}
}

func TestCountsOf(t *testing.T) {
	base := day(12, 10)
	answered := func(id string, wait time.Duration) DashDecision {
		d := dd("r", "G", id, 1, base)
		d.Answer = &Answer{AnsweredAt: base.Add(wait).Format(time.RFC3339)}
		return d
	}
	call := dd("r", "G", "d3", 3, base)
	call.DecidedBy = "claude"
	over := answered("d4", 20*time.Minute)
	over.DecidedBy, over.Overruled = "claude", true
	open := dd("r", "G", "d5", 5, base)

	got := CountsOf(Work{Decisions: []DashDecision{
		answered("d1", 4*time.Minute), answered("d2", 10*time.Minute), call, over, open,
	}})
	want := Counts{Decisions: 5, Yours: 3, Calls: 2, Overruled: 1, Wait: 10 * time.Minute, HasWait: true}
	if got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
	if c := CountsOf(Work{Decisions: []DashDecision{open}}); c.HasWait {
		t.Fatal("no wait expected")
	}
}

func TestShortDuration(t *testing.T) {
	for in, want := range map[time.Duration]string{
		30 * time.Second: "30s", 7 * time.Minute: "7m", 125 * time.Minute: "2h", 50 * time.Hour: "2d",
	} {
		if got := ShortDuration(in); got != want {
			t.Errorf("%v: got %q want %q", in, got, want)
		}
	}
}

func TestCountsOfWaitSkipsNegativeAndTakesLowerMiddle(t *testing.T) {
	base := day(12, 10)
	answered := func(id string, wait time.Duration) DashDecision {
		d := dd("r", "G", id, 1, base)
		d.Answer = &Answer{AnsweredAt: base.Add(wait).Format(time.RFC3339)}
		return d
	}
	c := CountsOf(Work{Decisions: []DashDecision{
		answered("d1", 4*time.Minute), answered("d2", 10*time.Minute), answered("d3", 20*time.Minute), answered("d4", -time.Hour),
	}})
	if c.Wait != 10*time.Minute || !c.HasWait || c.Yours != 4 {
		t.Fatalf("got %+v", c)
	}
	c = CountsOf(Work{Decisions: []DashDecision{answered("d1", 4*time.Minute), answered("d2", 10*time.Minute)}})
	if c.Wait != 4*time.Minute {
		t.Fatalf("even count: got %+v", c)
	}
	c = CountsOf(Work{Decisions: []DashDecision{answered("d1", -time.Hour)}})
	if c.HasWait {
		t.Fatalf("got %+v", c)
	}
}

func TestWorksKeepTwoClonesWithTheSameRepoNameApart(t *testing.T) {
	a := dd("x", "G", "d1", 1, day(12, 1))
	a.Folder = "/s/x-11111111"
	b := dd("x", "G", "d1", 1, day(12, 2))
	b.Folder = "/s/x-22222222"
	ws := Works([]DashDecision{a, b})
	if len(ws) != 2 {
		t.Fatalf("want 2 works, got %d", len(ws))
	}
	if ws[0].Key() == ws[1].Key() || ws[0].Decisions[0].Key() == ws[1].Decisions[0].Key() {
		t.Fatalf("keys %q %q", ws[0].Key(), ws[1].Key())
	}
	if ws[0].Key() != "x-22222222/G" || ws[0].Decisions[0].Key() != "x-22222222/d1" || ws[0].Repo != "x" {
		t.Fatalf("key %q, decision key %q, repo %q", ws[0].Key(), ws[0].Decisions[0].Key(), ws[0].Repo)
	}
}
