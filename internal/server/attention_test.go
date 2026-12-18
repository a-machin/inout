package server

import (
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// A tab needs attention while any source has one set: the agent's look flag
// and each plugin are sources, and each clears only its own.
func TestAttentionSourcesClearOnlyTheirOwn(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"ui.notify"}, []string{"startup"}, map[string]any{}, "")
	installFakeWith(t, "other", []string{"ui.notify"}, []string{"startup"}, map[string]any{}, "")
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	waitPlugin(t, srv, "other", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	attend := func(id, text string) {
		t.Helper()
		if _, err := callAs(t, srv, id, "tab/attention", map[string]any{"tab": x, "text": text, "mark": "◆"}); err != nil {
			t.Fatal(err)
		}
	}
	want := func(a ...protocol.Attention) {
		t.Helper()
		for _, tab := range srv.tabsMessage(ts.List()).Tabs {
			if tab.ID == x {
				if !slices.Equal(tab.Attention, a) {
					t.Fatalf("attention %+v, want %+v", tab.Attention, a)
				}
				return
			}
		}
		t.Fatal("no such tab")
	}
	attend("fake", "blocked on d12")
	want(protocol.Attention{Source: "fake", Text: "blocked on d12", Mark: "◆"})
	ts.flagLook(x, "stuck")
	want(protocol.Attention{Source: "agent", Text: "stuck", Mark: "✦"}, protocol.Attention{Source: "fake", Text: "blocked on d12", Mark: "◆"})
	// Another plugin clearing what it never set changes nothing.
	attend("other", "")
	want(protocol.Attention{Source: "agent", Text: "stuck", Mark: "✦"}, protocol.Attention{Source: "fake", Text: "blocked on d12", Mark: "◆"})
	// The plugin clearing its own leaves the agent's.
	attend("fake", "")
	want(protocol.Attention{Source: "agent", Text: "stuck", Mark: "✦"})
}
