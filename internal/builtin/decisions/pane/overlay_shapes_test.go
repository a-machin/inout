package pane

import "testing"

func TestHoldingIsNotReady(t *testing.T) {
	got := readyOf([]Decision{
		{ID: "a", State: "ready"},
		{ID: "b", State: "ready", Holding: true},
	})
	if len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("readyOf = %+v, want only a", got)
	}
}

func TestBeingChecked(t *testing.T) {
	if !BeingChecked(Decision{State: "clarity-check"}) {
		t.Error("clarity-check should count as being checked")
	}
	if !BeingChecked(Decision{State: "open", Checking: true}) {
		t.Error("Checking should count as being checked")
	}
	if BeingChecked(Decision{State: "open"}) {
		t.Error("open should not count as being checked")
	}
	if !BeingChecked(Decision{State: "live", Checking: true}) {
		t.Error("live with Checking should count as being checked")
	}
	// A stale Checking on an answered or settled one doesn't.
	for _, st := range []string{"ready", "sent", "parked"} {
		if BeingChecked(Decision{State: st, Checking: true}) {
			t.Errorf("%s with Checking should not count as being checked", st)
		}
	}
}
