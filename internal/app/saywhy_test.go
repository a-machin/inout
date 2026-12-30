package app

import (
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// A key with nothing to do says so, else it looks broken.
func TestAKeyWithNothingToDoSaysWhy(t *testing.T) {
	quiet := protocol.TabInfo{ID: "s0", Name: "session 0", ProjectID: "p1", Kind: "shell", Running: true}
	for _, c := range []struct {
		do   keys.Action
		want string
	}{
		{keys.GoToNeedsYou, "Nothing needs you"},
		{keys.RecordFloat, "No record: only Claude sessions have one"},
	} {
		h := col1Window(t, overviewProjects, []protocol.TabInfo{quiet}, "s0")
		h.m.notice = ""
		h.m.do(c.do)
		if h.m.notice != c.want {
			t.Errorf("%s says %q, want %q", c.do, h.m.notice, c.want)
		}
	}

	quiet.Kind, quiet.State, quiet.NeedsYou = "claude", "needs_you", "Push to main?"
	h := col1Window(t, overviewProjects, []protocol.TabInfo{quiet}, "s0")
	if h.m.do(keys.GoToNeedsYou); h.m.notice != "Nothing else needs you" {
		t.Errorf("on the only one waiting it says %q", h.m.notice)
	}
}
