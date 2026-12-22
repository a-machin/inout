package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// The notifications list names a float shell that needs A, and not
// its owner, whichever of the ways a shell can be held, asking or flagged.
func TestNotificationsNameTheFloatShell(t *testing.T) {
	owned := func(id, owner, pin string) protocol.TabInfo {
		return protocol.TabInfo{ID: id, Name: "try a fix", Kind: "shell", FloatOf: owner, Pin: pin, Order: 30}
	}
	for name, sh := range map[string]protocol.TabInfo{
		"the global float's own":       ownShell("s", "", "try a fix", 30),
		"a project float's own":        ownShell("s", "pa", "try a fix", 30),
		"owned by the main harness":    owned("s", "h", ""),
		"owned by a project's harness": owned("s", "am", ""),
		"a pin of a project's harness": owned("s", "am", "p1"),
	} {
		for _, flagged := range []bool{false, true} {
			h := listWindow(t, "a1")
			at := h.m.now()
			kind := protocol.NotifyNeedsYou
			asking := needsYou(sh, at.Unix()-60)
			if flagged {
				asking, kind = sh, protocol.NotifyLook
				asking.Look, asking.LookAt = "which branch?", at.Unix()-60
				asking.Attention = []protocol.Attention{{Source: "agent", Text: "which branch?"}}
			}
			bringQuiet(h, asking)
			h.server(protocol.Message{Type: protocol.TypeNotifications, Notifications: []protocol.Notification{
				{At: at.UnixMilli() - 60_000, Tab: "s", Name: "try a fix", Kind: kind, Text: "which branch?"}}})
			h.m.toast = nil
			h.press("ctrl+b", "N")
			lines := strings.Join(noteListLines(t, h), "\n")
			if !strings.Contains(lines, "try a fix") || strings.Contains(lines, "harness") {
				t.Errorf("%s (flagged %v): the list says\n%s", name, flagged, lines)
			}
			var tabs []string
			for _, r := range h.m.notesRowsNow() {
				if r.Relative {
					tabs = append(tabs, r.Tab)
				}
			}
			if len(tabs) != 1 || tabs[0] != "s" {
				t.Errorf("%s (flagged %v): NEEDS YOU goes to %v, want the shell", name, flagged, tabs)
			}
		}
	}
}
