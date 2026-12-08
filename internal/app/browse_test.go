package app

import (
	"fmt"
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// TestTabBarBrowseKeepsTheScreensChrome looks round another project from
// the bar: the frame, strip, pins and plugin list rows stay the focused
// tab's, as the screen does.
func TestTabBarBrowseKeepsTheScreensChrome(t *testing.T) {
	for _, c := range []struct{ project, on, browse string }{
		{"", "loose", "sd-616"},
		{"sd-616", "main", ""},
	} {
		t.Run(c.on, func(t *testing.T) {
			tabs := slices.Clone(treeTabs)
			for i := range tabs {
				if tabs[i].ID == c.on {
					tabs[i].Decorations = []protocol.Decoration{{Plugin: "p", Slot: "strip", Text: "on " + c.on}}
					tabs[i].Pins = []protocol.PinInfo{{ID: "pin1", First: "pinned", Lines: 1}}
				}
			}
			h := treeWindow(t, Options{}, c.project, c.on, tabs)
			h.m.listRows = map[string][]protocol.ListRow{"l": {{ID: "a", Project: "/home/me/inout"}, {ID: "b"}}}
			type chrome struct {
				title, strip, colour string
				pins, rows           int
			}
			look := func() chrome {
				return chrome{h.m.frameTitle(60), h.m.stripText(), fmt.Sprint(h.m.frameColour()), len(h.m.pinRows()), len(h.m.visibleRows("l"))}
			}
			before := look()
			if before.title == "" || before.strip == "" || before.pins != 1 {
				t.Fatalf("before browsing: %+v", before)
			}
			h.press("ctrl+shift+b")
			h.m.browseTo(c.browse)
			if after := look(); after != before {
				t.Fatalf("browsing %q: %+v; want %+v", c.browse, after, before)
			}
		})
	}
}
