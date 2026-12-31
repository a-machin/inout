package pane

import (
	"strings"
	"testing"
)

// InOut drops what the strip says about any session but the one on screen,
// so every frame and every size says whose it is.

func TestStripSaysWhoseItIs(t *testing.T) {
	s := twoTabs()
	s.Tab = Tab{ID: "t1"}
	m, a := stripModel(t, s)
	if size, _ := lastOf(a, "dock-size"); size.Tab != "t1" {
		t.Fatalf("size for %q, want t1", size.Tab)
	}
	if !strings.Contains(m.View().Content, "inout://strip/t1\a") {
		t.Errorf("the frame doesn't say whose it is:\n%q", m.View().Content)
	}
	// Another tab wanting the same rows is told them again.
	s.Tab = Tab{ID: "t2"}
	a.got = nil
	m = stripStep(m, s)
	if size, ok := lastOf(a, "dock-size"); !ok || size.Tab != "t2" || size.Rows == 0 {
		t.Fatalf("size %+v, sent %v", size, ok)
	}
	if !strings.Contains(m.View().Content, "inout://strip/t2\a") {
		t.Errorf("still the last tab's frame:\n%q", m.View().Content)
	}
}
