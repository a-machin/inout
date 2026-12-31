package decisions

import (
	"path/filepath"
	"testing"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

func TestOverlayProjectSummary(t *testing.T) {
	// Two projects share the same repo and display name. One has its
	// harness in another repo and two tabs on the same session.
	w := overlayTestWorld(map[string]tabRecord{
		"a": {ID: "a", ProjectID: "p1", ProjectName: "Build", Session: "A"},
		"b": {ID: "b", ProjectID: "p1", ProjectName: "Build", Session: "A"},
		"h": {ID: "h", ProjectID: "p1", Key: "main", Session: "H"},
		"x": {ID: "x", ProjectID: "p2", ProjectName: "Build", Session: "X"},
	}, overlayDec("d1", "A", ""), overlayDec("d2", "X", ""), overlayDec("d3", "A", "", func(d *store.Decision) { d.Checking = true }))
	w.root = t.TempDir()
	h := &store.SessionRecord{Session: "H", Summary: "Make shipping reliable", Now: &store.SessionNow{Text: "Run smoke tests"}}
	dir := filepath.Join(w.root, "other")
	if err := store.WriteSession(dir, h); err != nil {
		t.Fatal(err)
	}
	memo := newOverlayMemo()
	o := overlayForRound(w, "a", nil, memo)
	p := o.Groups[0].Project
	if p == nil || p.Name != "Build" || p.Harness != "Run smoke tests" || p.Sessions != 2 || p.Waiting != 1 {
		t.Fatalf("project p1: %+v", p)
	}
	if p := o.Groups[1].Project; p == nil || p.Harness != "" || p.Sessions != 1 || p.Waiting != 1 {
		t.Fatalf("project p2: %+v", p)
	}
	h.Now = nil
	if err := store.WriteSession(dir, h); err != nil {
		t.Fatal(err)
	}
	if got := boardFor(w, nil, memo, nil).Groups[0].Project.Harness; got != "Run smoke tests" {
		t.Fatalf("big picture changed within one round: %q", got)
	}
	if got := overlayFor(w, "a", nil).Groups[0].Project.Harness; got != "Make shipping reliable" {
		t.Fatalf("next round: %q", got)
	}
}
