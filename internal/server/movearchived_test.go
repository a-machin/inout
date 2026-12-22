package server

import (
	"strings"
	"testing"
	"time"
)

// A tab moved into an archived project would never be seen again, so the
// move is refused.
func TestMoveTabRefusesAnArchivedProject(t *testing.T) {
	srv, ts, ids, _, _ := harnessServer(t, "a")
	p, err := srv.work.Create("AB-616", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.work.Archive(p.ID); err != nil {
		t.Fatal(err)
	}
	_, fail := opCall(t, srv, "move-tab", ids["harness"], map[string]any{"id": ids["a"], "project": p.ID})
	if !strings.Contains(fail, "archived") {
		t.Errorf("move-tab into an archived project gave %q", fail)
	}
	if got := ts.Get(ids["a"]).Record.ProjectID; got != "" {
		t.Errorf("the tab is in %q", got)
	}
}
