package server

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// otherSpace is a space of a second plugin, other.
const otherSpace = `
[[spaces]]
id = "other.thing"
title = "Thing"
icon = "*"
command = ["sleep", "60"]
`

func isOpenSpace(tab, space string) func(protocol.Message) bool {
	return func(m protocol.Message) bool {
		return m.Type == protocol.TypeOpenSpace && m.Tab == tab && m.Space == space
	}
}

// A tab's program asks for a plugin's space: the window showing the tab is
// asked to open it, and nothing is opened by the server.
func TestSpaceOpenFromTab(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, spacesManifest)
	installFakeWith(t, "other", nil, []string{"startup"}, map[string]any{}, otherSpace)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	waitPlugin(t, srv, "other", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	onX := windowOn(t, srv, x)

	// arg is accepted, though no space can take one yet.
	got, errText := opCall(t, srv, "space-open", x, map[string]any{"plugin": "fake", "space": "fake.notes", "arg": "d201"})
	if errText != "" || got != "ok" {
		t.Fatalf("space-open: %q %q", got, errText)
	}
	onX.next("the window asked to open the space", isOpenSpace(x, "fake.notes"))
	if n := len(floatsOf(ts)); n != 0 {
		t.Fatalf("%d floats: the server opened the space itself", n)
	}

	// From a float of x (the program of a space tab), the window is asked about x.
	if _, errText := opCall(t, srv, "space-open", x, map[string]any{"plugin": "fake", "space": "fake.notes"}); errText != "" {
		t.Fatal(errText)
	}
	onX.next("asked again without arg", isOpenSpace(x, "fake.notes"))

	for name, tc := range map[string]struct {
		caller string
		args   map[string]any
		want   string
	}{
		"unknown plugin":       {x, map[string]any{"plugin": "nobody", "space": "fake.notes"}, "nobody"},
		"unknown space":        {x, map[string]any{"plugin": "fake", "space": "fake.nothing"}, "fake.nothing"},
		"another plugin's":     {x, map[string]any{"plugin": "fake", "space": "other.thing"}, "other.thing"},
		"no window on the tab": {y, map[string]any{"plugin": "fake", "space": "fake.notes"}, "window"},
		"no such tab":          {"nosuchtab", map[string]any{"plugin": "fake", "space": "fake.notes"}, ""},
	} {
		_, errText := opCall(t, srv, "space-open", tc.caller, tc.args)
		if errText == "" || !strings.Contains(errText, tc.want) {
			t.Errorf("%s: error %q, want one naming %q", name, errText, tc.want)
		}
	}
	onX.none("a message for a refused ask", 300*time.Millisecond, func(m protocol.Message) bool {
		return m.Type == protocol.TypeOpenSpace && m.Space != "fake.notes"
	})
}
