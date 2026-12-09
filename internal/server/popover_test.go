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

// A popover opened again over the same tab closes the first and starts a
// new tab; a plain space gives back the one it has.
func TestPopoverOpensFresh(t *testing.T) {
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
	second, err := ts.OpenSpace(id, "fake", data, pop, spaceEnv(data))
	if err != nil {
		t.Fatal(err)
	}
	if second.Record.ID == first.Record.ID {
		t.Fatal("opening the popover again gave the same tab")
	}
	eventually(t, 5*time.Second, "the first popover closed", func() bool { return ts.Get(first.Record.ID) == nil })
	if n := len(floatsOf(ts)); n != 1 {
		t.Fatalf("%d floats, want 1", n)
	}

	// A plain space keeps today's behaviour: the same tab again.
	a, err := ts.OpenSpace(id, "fake", data, notesSpace, spaceEnv(data))
	if err != nil {
		t.Fatal(err)
	}
	b, err := ts.OpenSpace(id, "fake", data, notesSpace, spaceEnv(data))
	if err != nil || b.Record.ID != a.Record.ID {
		t.Fatalf("a plain space opened again gave %v, %v; want the same tab", b, err)
	}
}

// Opening a popover three times in a row, without waiting for the closes,
// leaves one popover running.
func TestPopoverOpenedRepeatedlyLeavesOne(t *testing.T) {
	dir := setup(t)
	data := t.TempDir()
	ts := newTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	pop := notesSpace
	pop.ID, pop.Kind, pop.Width, pop.Height = "fake.pop", plugin.SpaceKindPopover, 40, 8
	var last *Tab
	for range 3 {
		var err error
		if last, err = ts.OpenSpace(owner.Record.ID, "fake", data, pop, spaceEnv(data)); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, 5*time.Second, "one popover left", func() bool { return len(floatsOf(ts)) == 1 })
	if f := floatsOf(ts); f[0].Record.ID != last.Record.ID {
		t.Fatalf("the popover left is %s, want the last opened %s", f[0].Record.ID, last.Record.ID)
	}
}
