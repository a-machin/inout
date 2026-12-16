package app

import (
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// The prefix then f from any tab of a project, however deep, asks the
// server for that project's forum; at the top level it says there is none
// and asks for nothing.
func TestPrefixFFromAnywhereInProject(t *testing.T) {
	for _, on := range []string{"main", "1b1", "sh"} {
		h := treeWindow(t, Options{}, "sd-616", on, treeTabs)
		h.srv.take()
		h.press("ctrl+b", "f")
		if got := h.srv.last(t, protocol.TypeForum); got.Project != "sd-616" {
			t.Fatalf("from %s the prefix then f sent %+v", on, got)
		}
	}

	h := treeWindow(t, Options{}, "", "loose", treeTabs)
	h.srv.take()
	h.press("ctrl+b", "f")
	h.srv.none(t, protocol.TypeForum)
	if h.m.notice != "The top level has no forum" {
		t.Fatalf("at the top level the notice is %q", h.m.notice)
	}
}

// The prefix then B goes to the project's board; the top level has none.
func TestBoardKey(t *testing.T) {
	h := treeWindow(t, Options{}, "sd-616", "main", treeTabs)
	h.srv.take()
	h.press("ctrl+b", "B")
	if got := h.srv.last(t, protocol.TypeBoard); got.Project != "sd-616" {
		t.Fatalf("the prefix then B sent %+v", got)
	}

	h = treeWindow(t, Options{}, "", "loose", treeTabs)
	h.srv.take()
	h.press("ctrl+b", "B")
	h.srv.none(t, protocol.TypeBoard)
	if h.m.notice != "The top level has no board" {
		t.Fatalf("at the top level the notice is %q", h.m.notice)
	}
}
