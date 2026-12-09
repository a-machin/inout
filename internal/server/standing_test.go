package server

import (
	"testing"

	"github.com/AaronMachin/inout/internal/store"
)

func TestMainIDListedTab(t *testing.T) {
	_, ts, _ := harnessTabServer(t)
	tab, err := ts.Open("", Opening{Kind: "claude", Key: "main", Project: "p", Root: true})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	if got := ts.mainID("p"); got != id {
		t.Fatalf("mainID(p) = %q, want %q", got, id)
	}
	if got := ts.mainID("q"); got != "" {
		t.Fatalf("mainID(q) = %q, want empty", got)
	}
}

func TestEnsureMainCountsAPendingMain(t *testing.T) {
	for name, pick := range map[string]func(*Tabs) map[string]store.TabRecord{
		"pending":   func(ts *Tabs) map[string]store.TabRecord { return ts.pending },
		"heldAside": func(ts *Tabs) map[string]store.TabRecord { return ts.heldAside },
	} {
		t.Run(name, func(t *testing.T) {
			_, ts, _ := harnessTabServer(t)
			ts.mu.Lock()
			m := pick(ts)
			if m == nil {
				ts.mu.Unlock()
				t.Fatal("map is nil")
			}
			m["x"] = store.TabRecord{ID: "x", ProjectID: "p", Key: "main", Kind: "claude"}
			ts.mu.Unlock()
			if got := ts.mainID("p"); got != "x" {
				t.Fatalf("mainID(p) = %q, want x", got)
			}
			if got := ts.mainID("q"); got != "" {
				t.Fatalf("mainID(q) = %q, want empty", got)
			}
		})
	}
}
