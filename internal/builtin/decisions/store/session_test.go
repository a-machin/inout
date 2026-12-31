package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const modRecord = `{
  "version": 1,
  "session": "old",
  "title": "Session record",
  "summary": "Moving the record over.",
  "now": {
    "text": "Writing tests",
    "waitsOn": ["d1"]
  },
  "plan": [
    {
      "text": "Store",
      "status": "active",
      "steps": [
        {
          "text": "Types",
          "status": "done",
          "note": "n"
        }
      ]
    }
  ],
  "links": [
    {
      "url": "https://github.com/o/r/pull/1",
      "label": "PR 1",
      "kind": "pr",
      "state": "open",
      "checkedAt": "2026-12-01T00:00:00.000Z",
      "addedBy": "claude"
    }
  ],
  "continuedFrom": "older",
  "updatedAt": "2026-12-01T00:00:00.000Z",
  "updatedBy": "claude",
  "future": 1
}`

func putRecord(t *testing.T, dir, session, body string) {
	t.Helper()
	if err := os.WriteFile(SessionFile(dir, session), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadSessionReadsAModRecord(t *testing.T) {
	dir := t.TempDir()
	putRecord(t, dir, "old", modRecord)
	r, err := ReadSession(dir, "old")
	if err != nil || r == nil {
		t.Fatalf("ReadSession = %v, %v", r, err)
	}
	if r.Version != 1 || r.Session != "old" || r.Title != "Session record" || r.Summary != "Moving the record over." {
		t.Fatalf("top level wrong: %+v", r)
	}
	if r.Now == nil || r.Now.Text != "Writing tests" || len(r.Now.WaitsOn) != 1 || r.Now.WaitsOn[0] != "d1" {
		t.Fatalf("now wrong: %+v", r.Now)
	}
	if len(r.Plan) != 1 || len(r.Plan[0].Steps) != 1 || r.Plan[0].Steps[0].Note != "n" || r.Plan[0].Steps[0].Status != "done" {
		t.Fatalf("plan wrong: %+v", r.Plan)
	}
	if len(r.Links) != 1 || r.Links[0].Kind != "pr" || r.Links[0].CheckedAt != "2026-12-01T00:00:00.000Z" || r.Links[0].AddedBy != "claude" {
		t.Fatalf("links wrong: %+v", r.Links)
	}
	if r.ContinuedFrom != "older" || r.UpdatedBy != "claude" || r.UpdatedAt == "" {
		t.Fatalf("tail wrong: %+v", r)
	}
	if string(r.Extra["future"]) != "1" {
		t.Fatalf("Extra = %v", r.Extra)
	}
}

func TestWriteSessionKeepsWhatItDoesNotKnow(t *testing.T) {
	dir := t.TempDir()
	putRecord(t, dir, "old", modRecord)
	r, err := ReadSession(dir, "old")
	if err != nil {
		t.Fatal(err)
	}
	r.Plan, r.Links = nil, nil
	if err := WriteSession(dir, r); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(SessionFile(dir, "old"))
	for _, want := range []string{`"future": 1`, `"plan": []`, `"links": []`, "\n  \"version\": 1"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %q in:\n%s", want, b)
		}
	}
	// a record read back from the mod and written unchanged keeps checkedAt
	putRecord(t, dir, "old", modRecord)
	r, _ = ReadSession(dir, "old")
	if err := WriteSession(dir, r); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(SessionFile(dir, "old"))
	if !strings.Contains(string(b), `"checkedAt": "2026-12-01T00:00:00.000Z"`) {
		t.Errorf("checkedAt lost:\n%s", b)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("temp file left behind: %v", entries)
	}
}

func TestReadSessionMissingIsNil(t *testing.T) {
	r, err := ReadSession(t.TempDir(), "none")
	if r != nil || err != nil {
		t.Fatalf("got %v, %v", r, err)
	}
}

func TestReadSessionBadJSONIsAnError(t *testing.T) {
	dir := t.TempDir()
	putRecord(t, dir, "x", "{nope")
	if r, err := ReadSession(dir, "x"); err == nil || r != nil {
		t.Fatalf("got %v, %v", r, err)
	}
}

func TestSessionFileCleansTheId(t *testing.T) {
	if got := SessionFile("/d", "a/b.c"); got != "/d/session-a-b-c.json" {
		t.Fatalf("got %q", got)
	}
}

func TestCarryOverCopiesTheRecord(t *testing.T) {
	dir := t.TempDir()
	putRecord(t, dir, "old", modRecord)
	if _, err := CarryOver(Open(dir), "old", "new", nil); err != nil {
		t.Fatal(err)
	}
	r, err := ReadSession(dir, "new")
	if err != nil || r == nil {
		t.Fatalf("no record for new: %v, %v", r, err)
	}
	if r.Session != "new" || r.ContinuedFrom != "old" || r.Summary != "Moving the record over." {
		t.Fatalf("got %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, "session-old.json")); err != nil {
		t.Fatalf("old record should stay: %v", err)
	}
}

func TestCarryOverKeepsANewerRecord(t *testing.T) {
	dir := t.TempDir()
	putRecord(t, dir, "old", modRecord)
	newer := strings.Replace(modRecord, `"session": "old"`, `"session": "new"`, 1)
	newer = strings.Replace(newer, "Moving the record over.", "Newer.", 1)
	putRecord(t, dir, "new", newer)
	if _, err := CarryOver(Open(dir), "old", "new", nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(SessionFile(dir, "new"))
	if string(b) != newer {
		t.Fatalf("new record changed:\n%s", b)
	}
}
