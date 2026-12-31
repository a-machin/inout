package server

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// A plugin's page makes calls as itself, and the few in pageCalls as the tab
// it's shown over too: the strip under a session opens its plugin's page over
// that session. It can't as any other tab, and can do nothing else as that one.
func TestAPluginsPageCallsAsTheTabItsOver(t *testing.T) {
	setup(t)
	panels := strings.Replace(perWindowContributions("fake"), `width = "48"`, "width = \"48\"\ndock = \"below\"", 1) + `
[[panels]]
id = "fake.side"
title = "Side"
command = ["sleep", "60"]
`
	srv, ts, ids, c := projectWindow(t)
	installFakeWith(t, "fake", []string{"tabs.read"}, []string{"startup"}, map[string]any{}, tabsManifest+panels)
	srv.loadPlugins()
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	on, other := ids["main"], ids["a2"]
	c.show(on, 80, 24, on)
	eventually(t, 5*time.Second, "the window to be on its tab", func() bool { return len(srv.windowsOn(on)) == 1 })

	dock := func(name string) string {
		c.send(protocol.Message{Type: protocol.TypePanel, Name: name, Open: true, Focus: true})
		return c.panelMessage(name, true).Tab
	}
	strip, side := dock("fake"), dock("fake.side")
	all, why := c.askTab("q1", "", "fake.all")
	here, whyHere := c.askTab("q2", "ab-616", "fake.here")
	over, err := srv.openSpace(on, "fake.notes")
	if all == "" || here == "" || err != nil {
		t.Fatal(why, whyHere, err)
	}
	for what, page := range map[string]string{"the strip": strip, "a panel": side, "a tab of the global float": all,
		"a tab of a project's float": here, "a tab's own space": over.Record.ID} {
		c.over(srv, page, on)
		callsFrom(t, ts.Get(page).Term.ProgramPID())
		may := func(op, as string) error { return srv.notItsTab(protocol.Message{Op: op, Caller: as}, nil) }
		for _, op := range []string{"goto", "esc-used", "esc-unused", "tab-hints", "space-open", "whoami", "build"} {
			if err := may(op, page); err != nil {
				t.Errorf("%s: %s as itself: %v", what, op, err)
			}
		}
		for _, op := range pageCalls {
			if err := may(op, on); err != nil {
				t.Errorf("%s: %s as the tab it's over: %v", what, op, err)
			}
			if may(op, other) == nil {
				t.Errorf("%s: %s as a tab it isn't over", what, op)
			}
		}
		for _, op := range []string{"forum-post", "send-tab", "close-tab", "hook", "settings", "goto", "tab-hints"} {
			if may(op, on) == nil {
				t.Errorf("%s: %s as the tab it's over", what, op)
			}
		}
	}

	// D in the strip, whole: the window on the session is asked to open it.
	c.over(srv, strip, on)
	callsFrom(t, ts.Get(strip).Term.ProgramPID())
	if _, fail := opCall(t, srv, "space-open", on, map[string]any{"plugin": "fake", "space": "fake.all"}); fail != "" {
		t.Error(fail)
	}
	c.next("the window asked to open the page", isOpenSpace(on, "fake.all"))

	// A session's own program can't be taken for a page.
	callsFrom(t, ts.Get(other).Term.ProgramPID())
	if srv.notItsTab(protocol.Message{Op: "whoami", Caller: on}, nil) == nil {
		t.Error("one session called as another")
	}
	// Out of sight, a page is over nothing.
	c.show(on, 80, 24, on)
	eventually(t, 5*time.Second, "the window to leave the page", func() bool { return window(srv).focusedNow() == on })
	callsFrom(t, ts.Get(all).Term.ProgramPID())
	if srv.notItsTab(protocol.Message{Op: "whoami", Caller: on}, nil) == nil {
		t.Error("a page out of sight called as the tab the window is on")
	}
}
