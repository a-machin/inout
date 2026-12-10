package server

import (
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// A popover a plugin declares reaches the windows with its kind and size.
func TestPluginsInfoCarriesPopover(t *testing.T) {
	setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, `
[[spaces]]
id = "fake.pop"
title = "Quick"
kind = "popover"
width = 40
height = 8
command = ["sh", "-c", "sleep 1"]
`)
	srv, _ := pluginServer(t)
	c := pipeClient(t, srv)
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	got := c.next("the plugins", isPlugins).Plugins
	if len(got.Spaces) != 1 {
		t.Fatalf("spaces %+v", got.Spaces)
	}
	if sp := got.Spaces[0]; sp.ID != "fake.pop" || sp.Kind != "popover" || sp.Width != 40 || sp.Height != 8 {
		t.Fatalf("space %+v, want a popover of 40 by 8", sp)
	}
}

// A popover opened again over the same tab gives back the tab it has, as a
// plain space does: closing a popover only hides it, so its program keeps
// running for the next open.
func TestPopoverOpenedAgainGivesSameTab(t *testing.T) {
	dir := setup(t)
	data := t.TempDir()
	ts := newTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	id := owner.Record.ID

	pop := notesSpace
	pop.ID, pop.Kind, pop.Width, pop.Height = "fake.pop", plugin.SpaceKindPopover, 40, 8
	first, err := ts.OpenSpace(id, "fake", data, pop, spaceEnv(data))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		again, err := ts.OpenSpace(id, "fake", data, pop, spaceEnv(data))
		if err != nil {
			t.Fatal(err)
		}
		if again.Record.ID != first.Record.ID {
			t.Fatalf("opening the popover again gave tab %s, want %s", again.Record.ID, first.Record.ID)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if ts.Get(first.Record.ID) == nil {
		t.Fatal("the popover's tab was closed by opening it again")
	}
	if n := len(floatsOf(ts)); n != 1 {
		t.Fatalf("%d floats, want 1", n)
	}
}
