package client

import (
	"net"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/version"
)

// The window says it takes tab changes, and is given whole lists all the same.
func TestTabChangesReachTheWindowAsWholeLists(t *testing.T) {
	setup(t)
	ln, err := net.Listen("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	takes := make(chan bool, 1)
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		m, _ := protocol.NewDecoder(nc).Next()
		takes <- m.TakesTabChanges
		enc := protocol.NewEncoder(nc)
		enc.Send(protocol.Message{Type: protocol.TypeWelcome, Version: protocol.Version, Build: version.Version})
		enc.Send(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{{ID: "a"}, {ID: "b"}}})
		enc.Send(protocol.Message{Type: protocol.TypeTabs, Changes: true, Tabs: []protocol.TabInfo{{ID: "b", Name: "new"}}})
	}()
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !<-takes {
		t.Error("the hello doesn't say it takes tab changes")
	}
	<-c.Messages()
	if m := <-c.Messages(); len(m.Tabs) != 2 || m.Tabs[0].ID != "a" || m.Tabs[1].Name != "new" {
		t.Errorf("the window was given %+v", m.Tabs)
	}
}
