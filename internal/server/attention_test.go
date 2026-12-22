package server

import (
	"slices"
	"strings"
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

// A plugin's strip asks one window for rows and hands its keys back with
// dock/size and dock/leave.
func TestDockMethodsReachTheWindow(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, strings.Replace(perWindowContributions("fake"), `width = "48"`, `width = "48"`+"\ndock = \"below\"", 1))
	srv, ts := pluginServer(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	a := windowOn(t, srv, tab.Record.ID)
	if _, err := callAs(t, srv, "fake", "dock/size", map[string]any{"panel": "fake", "window": "client-1", "rows": 7, "focus": true, "tab": tab.Record.ID}); err != nil {
		t.Fatal(err)
	}
	a.next("a dock message with 7 rows", func(m protocol.Message) bool {
		return m.Type == protocol.TypeDock && m.Name == "fake" && m.Rows == 7 && m.Focus && m.Focused == tab.Record.ID && !m.Leave
	})
	if _, err := callAs(t, srv, "fake", "dock/card", map[string]any{"panel": "fake", "window": "client-1", "text": "Kind: choice\nProblem: p", "tab": tab.Record.ID}); err != nil {
		t.Fatal(err)
	}
	a.next("the card", func(m protocol.Message) bool {
		return m.Type == protocol.TypeDock && m.Card && m.Text == "Kind: choice\nProblem: p" && m.Focused == tab.Record.ID
	})
	if _, err := callAs(t, srv, "fake", "dock/leave", map[string]any{"panel": "fake", "window": "client-1"}); err != nil {
		t.Fatal(err)
	}
	a.next("the keys handed back", func(m protocol.Message) bool { return m.Type == protocol.TypeDock && m.Leave })
	if _, err := callAs(t, srv, "fake", "dock/size", map[string]any{"panel": "fake", "window": "nobody", "rows": 1}); err == nil {
		t.Error("a window that doesn't exist was told")
	}
}
