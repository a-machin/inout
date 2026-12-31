package decisions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func dashPut(t *testing.T, home, folder, name, body string) string {
	t.Helper()
	dir := filepath.Join(home, ".claude", "decisions", folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func dashFixture(t *testing.T) (string, string) {
	home := t.TempDir()
	dashPut(t, home, "inout-1a2b3c4d", "d1.json", `{"id":"d1","number":1,"title":"One"}`)
	dashPut(t, home, "inout-1a2b3c4d", "d2.json", `{"id":"d2","number":2,"title":"Two"}`)
	p := dashPut(t, home, "plugin-5e6f7a8b", "d1.json", `{"id":"d1","number":1,"title":"Three"}`)
	dashPut(t, home, "plugin-5e6f7a8b", "session-x.json", `{"id":"d7","number":7}`)
	dashPut(t, home, "plugin-5e6f7a8b", ".tmp-d9.json", `{"id":"d9","number":9}`)
	dashPut(t, home, "replay-x", "d1.json", `{"id":"d1","number":1}`)
	dashPut(t, home, "tmp-y", "d1.json", `{"id":"d1","number":1}`)
	return home, p
}

func TestDashLoaderFirstScan(t *testing.T) {
	home, _ := dashFixture(t)
	l := newDashLoader(home)
	ds, changed := l.scan()
	if !changed || len(ds) != 3 {
		t.Fatalf("changed=%v n=%d", changed, len(ds))
	}
	if ds[0].Repo != "inout" || ds[1].Repo != "inout" || ds[2].Repo != "plugin" {
		t.Fatalf("repos: %q %q %q", ds[0].Repo, ds[1].Repo, ds[2].Repo)
	}
	if ds[0].Number != 1 || ds[1].Number != 2 {
		t.Fatal("not sorted by number")
	}
	if ds[0].Folder != filepath.Join(home, ".claude", "decisions", "inout-1a2b3c4d") {
		t.Fatalf("folder %q", ds[0].Folder)
	}
}

func TestDashLoaderPicksUpChanges(t *testing.T) {
	home, p := dashFixture(t)
	l := newDashLoader(home)
	l.scan()
	if _, changed := l.scan(); changed {
		t.Fatal("untouched scan reported a change")
	}
	if err := os.WriteFile(p, []byte(`{"id":"d1","number":1,"title":"Three again"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	os.Chtimes(p, later, later)
	ds, changed := l.scan()
	if !changed || len(ds) != 3 {
		t.Fatalf("changed=%v n=%d", changed, len(ds))
	}
	if ds[2].Title != "Three again" {
		t.Fatalf("got %q", ds[2].Title)
	}
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), "again") {
		t.Fatal("fixture not rewritten")
	}
}

func TestDashLoaderDropsRemoved(t *testing.T) {
	home, p := dashFixture(t)
	l := newDashLoader(home)
	l.scan()
	os.Remove(p)
	ds, changed := l.scan()
	if !changed || len(ds) != 2 {
		t.Fatalf("changed=%v n=%d", changed, len(ds))
	}
}

func TestDashLoaderSkipsHalfWritten(t *testing.T) {
	home, _ := dashFixture(t)
	l := newDashLoader(home)
	l.scan()
	p := dashPut(t, home, "inout-1a2b3c4d", "d4.json", `{"id":"d4",`)
	ds, _ := l.scan()
	if len(ds) != 3 {
		t.Fatalf("half-written file kept or others lost: %d", len(ds))
	}
	if err := os.WriteFile(p, []byte(`{"id":"d4","number":4,"title":"Four"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ds, changed := l.scan()
	if !changed || len(ds) != 4 {
		t.Fatalf("changed=%v n=%d", changed, len(ds))
	}
}

func TestDashLoaderKeepsEveryFieldTheDashboardReads(t *testing.T) {
	home := t.TempDir()
	dashPut(t, home, "inout-1a2b3c4d", "d1.json", `{"id":"d1","number":1,"title":"One","supersedes":"d0","supersededBy":"d2",
	"withdrawnBy":"check","withdrawnReason":"title: vague","outcomes":[{"at":"2026-01-02T17:00:00Z","did":"Did it"}],
	"context":{"title":"Work","summary":"Sum","now":"Now"},"waiting":"blocked",
	"thread":[{"who":"person","text":"hm","at":"2026-01-02T15:30:00Z"}],"toldAt":"2026-01-02T16:01:00Z","sentAt":"2026-01-02T16:02:00Z",
	"impact":"hard-to-undo","clarity":"flagged","clarityReason":"vague title"}`)
	ds, _ := newDashLoader(home).scan()
	if len(ds) != 1 {
		t.Fatalf("n=%d", len(ds))
	}
	d := ds[0]
	checks := map[string]bool{
		"supersedes": d.Supersedes == "d0", "supersededBy": d.SupersededBy == "d2",
		"withdrawnBy": d.WithdrawnBy == "check", "withdrawnReason": d.WithdrawnReason == "title: vague",
		"outcomes": len(d.Outcomes) == 1 && d.Outcomes[0].Did == "Did it",
		"context":  d.Context != nil && d.Context.Summary == "Sum", "waiting": d.Waiting == "blocked",
		"thread": len(d.Thread) == 1 && d.Thread[0].Text == "hm", "toldAt": d.ToldAt != "", "sentAt": d.SentAt != "",
		"impact": d.Impact == "hard-to-undo", "clarity": d.Clarity == "flagged", "clarityReason": d.ClarityReason == "vague title",
	}
	for k, ok := range checks {
		if !ok {
			t.Errorf("%s lost: %+v", k, d)
		}
	}
}
