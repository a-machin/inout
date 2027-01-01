package server

import (
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// What a program says it's showing goes to windows with its hints, and goes
// when it's sent without.
func TestTabHintsSayWhatIsShowing(t *testing.T) {
	srv, _, ids, _ := callServer(t, "board")
	about := func() *protocol.TabAbout {
		list := srv.tabsMessage(srv.tabs.forWindows()).Tabs
		return list[slices.IndexFunc(list, func(t protocol.TabInfo) bool { return t.ID == ids["board"] })].About
	}
	for _, want := range []*protocol.TabAbout{{Tab: "t4", Project: "p1"}, {Project: "p2"}, nil} {
		if _, errText := opCall(t, srv, "tab-hints", ids["board"], map[string]any{"about": want}); errText != "" {
			t.Fatal(errText)
		}
		if got := about(); (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("windows have %+v, want %+v", got, want)
		}
	}
}
