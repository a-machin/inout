package app

import (
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// With a float up the keys that act on the open session never act on the
// one behind it: close puts the float away, asking about nothing, and the
// rest do nothing, or work in the float.
func TestTabKeysLeaveTheSessionBehindAFloatAlone(t *testing.T) {
	for name, open := range map[string]func(h *harness){
		"the main harness": func(h *harness) {
			h.press("ctrl+space")
			answerHarness(h, h.srv.last(h.t, protocol.TypeHarness), "h")
		},
		"a project's harness": func(h *harness) {
			h.m.OpenHarness("pa")
			answerHarness(h, h.srv.last(h.t, protocol.TypeHarness), "am")
		},
		"a harness still starting": func(h *harness) { h.press("ctrl+space") },
		"the floating space": func(h *harness) {
			bring(h, protocol.TabInfo{ID: "sh", Name: "zsh", Kind: "shell", FloatOf: "h", Running: true})
			h.press("ctrl+\\")
		},
		"the decisions overlay": func(h *harness) { openOverlay(h.t, h) },
		"the record": func(h *harness) {
			h.m.allTabs[tabIndex(h.m.allTabs, "a1")].Record = &protocol.SessionRecord{}
			h.m.OpenFloat(&recordFloat{})
		},
	} {
		for _, running := range []bool{true, false} {
			for _, k := range []string{"x", "r", "L", "m", "<", ">", "["} {
				t.Run(name+" "+k, func(t *testing.T) {
					h := spaceWindow(t, "a1")
					tabs := finished()
					for i := range tabs {
						tabs[i].Running = running
					}
					h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pa"})
					open(h)
					f := h.m.shell.float
					if f == nil {
						t.Fatal("no float is up")
					}
					own := name == "the floating space" || name == "the decisions overlay"
					if own && k == "x" {
						t.Skip("it closes its own tab, which has tests of its own")
					}
					h.srv.take()
					h.press("ctrl+b", k)
					for _, typ := range []string{protocol.TypeClose, protocol.TypeReload, protocol.TypeMove, protocol.TypeRename} {
						h.srv.none(t, typ)
					}
					if h.m.mode == modeConfirm || h.m.mode == modeRename {
						t.Fatalf("asked about the session behind (mode %v)", h.m.mode)
					}
					if now := h.m.shell.float; k == "x" && now != nil || k != "x" && now != f {
						t.Errorf("the float is now %v", now)
					}
					if h.m.mode == modeCopy && h.m.scroll.tab == "a1" {
						t.Error("copy mode is on the session behind")
					}
				})
			}
		}
	}
}
