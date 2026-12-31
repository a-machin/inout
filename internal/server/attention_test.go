package server

import (
	"slices"
	"strings"
	"testing"
	"time"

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
				for i, got := range tab.Attention {
					if got.Source != "agent" && time.Since(time.Unix(got.At, 0)) > time.Minute {
						t.Fatalf("%s called for A at %d", got.Source, got.At)
					}
					tab.Attention[i].At = 0 // checked above
				}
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
	ts.flagLook(x, "stuck", false)
	want(protocol.Attention{Source: "agent", Text: "stuck", Mark: "✦"}, protocol.Attention{Source: "fake", Text: "blocked on d12", Mark: "◆"})
	// Another plugin clearing what it never set changes nothing.
	attend("other", "")
	want(protocol.Attention{Source: "agent", Text: "stuck", Mark: "✦"}, protocol.Attention{Source: "fake", Text: "blocked on d12", Mark: "◆"})
	// The plugin clearing its own leaves the agent's.
	attend("fake", "")
	want(protocol.Attention{Source: "agent", Text: "stuck", Mark: "✦"})
}

// A restarted server has its plugins call for A again: the wait keeps the time
// it began. A call that had ended starts a new one, and so does one made long
// after the start.
func TestPluginCallKeepsItsTimeOverARestart(t *testing.T) {
	setup(t)
	srv := newServer(newTabs(t), "test")
	t.Cleanup(srv.close)
	set := func(s *Server, tab, text string) int64 {
		s.plugMu.Lock()
		defer s.plugMu.Unlock()
		s.setAttention(tab, "fake", text, "◆")
		return s.attention[tab]["fake"].at.Unix()
	}
	set(srv, "a", "blocked on a decision")
	set(srv, "b", "blocked on a decision")
	set(srv, "c", "blocked on a decision")
	hourAgo := time.Now().Add(-time.Hour).Unix()
	srv.plugMu.Lock()
	for _, tab := range []string{"a", "b", "c"} {
		srv.callTimes.at[callKey(tab, "fake")] = hourAgo
	}
	srv.plugMu.Unlock()
	set(srv, "b", "")

	again := newServer(newTabs(t), "test")
	t.Cleanup(again.close)
	if got := set(again, "a", "blocked on 2 decisions"); got != hourAgo {
		t.Errorf("after the restart it began at %d, want %d", got, hourAgo)
	}
	if got := set(again, "b", "blocked on a decision"); got == hourAgo {
		t.Error("a call that had ended kept its old time")
	}
	again.callTimes.until[""] = time.Now()
	if got := set(again, "c", "blocked on a decision"); got == hourAgo {
		t.Error("a call made long after the start kept an old time")
	}
}

// A plugin that goes and comes back keeps its calls' times, for a minute and
// only its own. What it doesn't call for again by then is forgotten.
func TestPluginCallKeepsItsTimeOverThePluginRestarting(t *testing.T) {
	setup(t)
	srv := newServer(newTabs(t), "test")
	t.Cleanup(srv.close)
	hourAgo := time.Now().Add(-time.Hour).Unix()
	set := func(tab, plugin string) int64 {
		srv.plugMu.Lock()
		defer srv.plugMu.Unlock()
		srv.setAttention(tab, plugin, "blocked", "◆")
		return srv.attention[tab][plugin].at.Unix()
	}
	for _, tab := range []string{"a", "b"} {
		set(tab, "fake")
	}
	srv.plugMu.Lock()
	srv.callTimes.until[""] = time.Now()
	for _, key := range []string{callKey("a", "fake"), callKey("b", "fake"), callKey("a", "other")} {
		srv.callTimes.at[key] = hourAgo
	}
	srv.plugMu.Unlock()

	srv.pluginGone("fake")
	if got := set("a", "fake"); got != hourAgo {
		t.Errorf("back, it began at %d, want %d", got, hourAgo)
	}
	if got := set("a", "other"); got == hourAgo {
		t.Error("another plugin's old call kept its time")
	}
	srv.plugMu.Lock()
	srv.callTimes.until["fake"] = time.Now()
	srv.plugMu.Unlock()
	srv.dropOldCalls()
	srv.plugMu.Lock()
	defer srv.plugMu.Unlock()
	if _, ok := srv.callTimes.at[callKey("b", "fake")]; ok {
		t.Error("a call not made again is still remembered")
	}
	if srv.callTimes.at[callKey("a", "fake")] != hourAgo {
		t.Error("a call that's still on was forgotten")
	}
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
	if _, err := callAs(t, srv, "fake", "dock/size", map[string]any{"panel": "fake", "window": "client-1", "rows": 7, "focus": true, "keep": true, "tab": tab.Record.ID}); err != nil {
		t.Fatal(err)
	}
	a.next("a dock message with 7 rows", func(m protocol.Message) bool {
		return m.Type == protocol.TypeDock && m.Name == "fake" && m.Rows == 7 && m.Focus && m.Keep && m.Focused == tab.Record.ID && !m.Leave
	})
	if _, err := callAs(t, srv, "fake", "dock/card", map[string]any{"panel": "fake", "window": "client-1", "text": "Kind: choice\nProblem: p", "tab": tab.Record.ID}); err != nil {
		t.Fatal(err)
	}
	a.next("the card", func(m protocol.Message) bool {
		return m.Type == protocol.TypeDock && m.Card && m.Text == "Kind: choice\nProblem: p" && m.Focused == tab.Record.ID
	})
	if _, err := callAs(t, srv, "fake", "dock/leave", map[string]any{"panel": "fake", "window": "client-1", "why": "d1 was\nwith\u200bdrawn"}); err != nil {
		t.Fatal(err)
	}
	a.next("the keys handed back", func(m protocol.Message) bool {
		return m.Type == protocol.TypeDock && m.Leave && m.Text == "d1 was withdrawn (1 hidden character taken out)"
	})
	if _, err := callAs(t, srv, "fake", "dock/size", map[string]any{"panel": "fake", "window": "nobody", "rows": 1}); err == nil {
		t.Error("a window that doesn't exist was told")
	}
}
