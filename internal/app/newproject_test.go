package app

import (
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// W1: "New project" works from the palette as n does in column 1, and esc
// goes back to where the user was. It has no direct key of its own.
func TestPaletteOffersNewProject(t *testing.T) {
	h := colWindow(t, []protocol.TabInfo{{ID: "a", Name: "Build", Kind: "claude", ProjectID: "p"}},
		[]protocol.ProjectInfo{{ID: "p", Name: "Decisions revamp"}}, "p")
	from := h.m.FocusedBlock()
	h.press("ctrl+alt+p")
	h.m.palette.input.Insert("new project")
	res := h.m.paletteResults()
	for i, it := range res {
		if it.action != keys.NewProject {
			continue
		}
		if it.label != "New project" || it.right != "" {
			t.Fatalf("row %q with %q at its right", it.label, it.right)
		}
		h.m.palette.sel = i
		h.press("enter")
		if e := h.m.shell.projects.edit; e == nil || e.kind != editNew {
			t.Fatal("no row to name it in")
		}
		if h.m.FocusedBlock() != BlockProjects {
			t.Errorf("focus %v, want column 1", h.m.FocusedBlock())
		}
		h.press("esc")
		if h.m.shell.projects.edit != nil || h.m.FocusedBlock() != from {
			t.Errorf("after esc: focus %v, want %v", h.m.FocusedBlock(), from)
		}
		return
	}
	t.Fatalf("no New project among %d rows", len(res))
}

// Zoomed there is no column 1 to name it in, so the user is told.
func TestNewProjectZoomed(t *testing.T) {
	h := colWindow(t, []protocol.TabInfo{{ID: "a", Name: "Build", Kind: "claude", ProjectID: "p"}},
		[]protocol.ProjectInfo{{ID: "p", Name: "Decisions revamp"}}, "p")
	h.press("ctrl+b", "z")
	h.m.do(keys.NewProject)
	if h.m.shell.projects.edit != nil || h.m.notice != "The lists are hidden. ^b z shows them" {
		t.Errorf("notice %q, editing %v", h.m.notice, h.m.shell.projects.edit != nil)
	}
}
