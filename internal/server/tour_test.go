package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

// tillIn puts a file in dir, and tourStops is a stop at its line 3.
func tillIn(t *testing.T, dir string) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(dir, "till.go"), []byte("package till\n\nfunc Total() int { return 0 }\n"), 0o600))
}

func tourStops(code string) []map[string]any {
	return []map[string]any{{"title": "Adds up", "why": "It didn't.", "file": "till.go", "line": 1, "code": code}}
}

func TestTourIsKeptWhenItsTrue(t *testing.T) {
	srv, ts, id, dir, _ := sessionNotesServer(t)
	tillIn(t, dir)
	if _, fail := opCall(t, srv, "tour-set", id, map[string]any{"cwd": dir, "stops": tourStops("func Sum() int")}); !strings.Contains(fail, "hasn't that line") || !strings.Contains(fail, "Nothing was kept") {
		t.Fatalf("a line that isn't there: %q", fail)
	}
	if tourOf(ts.Get(id).Record) != nil {
		t.Fatal("kept one it refused")
	}
	if got, fail := opCall(t, srv, "tour-set", id, map[string]any{"cwd": dir, "stops": tourStops("func Total() int { return 0 }")}); fail != "" || !strings.HasPrefix(got, "The user can open the tour now: 1 stop, checked in ") {
		t.Fatalf("%q, %q", got, fail)
	}
	secret := tourStops("func Total() int { return 0 }")
	secret[0]["why"] = "The password is hunter2horse"
	if _, fail := opCall(t, srv, "tour-set", id, map[string]any{"cwd": dir, "stops": secret}); !strings.Contains(fail, "stop 1's why") {
		t.Errorf("a secret in its words: %q", fail)
	}
	r := ts.Get(id).Record
	if got := tourOf(r); got == nil || got.Stops != 1 || got.Writing || r.Tour.Stops[0].Line != 3 {
		t.Fatalf("%+v, kept %+v", got, r.Tour)
	}
	if closedRecord(r).Tour == nil {
		t.Error("lost when the tab closes")
	}
	r.Tour.Session = "another"
	if tourOf(r) != nil {
		t.Error("another conversation has it")
	}
}

func TestTourIsAskedForOnLowToo(t *testing.T) {
	srv, ts, id, _ := sleeper(t)
	srv.spend.Set(spend.Low)
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Working })
	if err := srv.askTour(id); err == nil {
		t.Fatal("typed into one that's working")
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Done })
	must(t, srv.askTour(id))
	eventually(t, 5*time.Second, "it to be typed", func() bool { return strings.Contains(screenOf(ts, id), "The user would like a tour") })
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Working })
	if got := tourOf(ts.Get(id).Record); got == nil || !got.Writing {
		t.Errorf("not being written: %+v", got)
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.NeedsYou })
	if got := tourOf(ts.Get(id).Record); got == nil || !got.Writing {
		t.Errorf("asking to run the command counts as done: %+v", got)
	}
	changeClaude(ts, id, func(c *claude.Session) { c.State = claude.Done })
	if got := tourOf(ts.Get(id).Record); got != nil {
		t.Errorf("it finished with none, and says %+v", got)
	}
}

func TestTourOfAnOlderAskIsntBeingWritten(t *testing.T) {
	now := time.Now()
	r := store.TabRecord{Kind: "claude", Claude: &claude.Session{ID: "s1", State: claude.Working, PromptAt: now},
		Tour: &store.Tour{Session: "s1", Asked: now.Add(-time.Minute).Unix()}}
	if got := tourOf(r); got != nil {
		t.Errorf("the user has asked for something else since: %+v", got)
	}
}

func TestWindowReadsATour(t *testing.T) {
	srv, _, id, dir, _ := sessionNotesServer(t)
	tillIn(t, dir)
	opCall(t, srv, "tour-set", id, map[string]any{"cwd": dir, "stops": tourStops("func Total() int { return 0 }")})
	must(t, os.WriteFile(filepath.Join(dir, "till.go"), []byte("package till\n\n// Total.\n\nfunc Total() int { return 0 }\n"), 0o600))
	w := pipeClient(t, srv)
	w.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	w.next("welcome", isType(protocol.TypeWelcome))
	w.send(protocol.Message{Type: protocol.TypeTour, ID: "t1", Tab: id})
	got := w.next("the tour", isType(protocol.TypeTour))
	if got.ID != "t1" || len(got.Tour) != 1 || got.Tour[0].State != "moved" || got.Tour[0].Line != 5 || got.Tour[0].Was != 3 {
		t.Fatalf("%+v", got)
	}
}
