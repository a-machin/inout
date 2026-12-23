package server

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// Typing that is dropped is said in every window, whether it was the tab's
// program that had no room for it or the server's own queue. Moves of the
// pointer aren't typing.
func TestTypedLostIsSaidInTheWindow(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	go srv.readEvents()
	tab, err := ts.New("command", dir, "", []string{"sh", "-c", "stty raw -echo; echo ready; exec sleep 600"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	ts.update(id, func(r *store.TabRecord) bool { r.Name = "fixer"; return true })
	eventually(t, 10*time.Second, "the program", func() bool { return strings.Contains(screenOf(ts, id), "ready") })
	c, other := pipeClient(t, srv), pipeClient(t, srv)
	c.hello()
	other.hello()
	c.show(id, 80, 24, id)
	said := func(m protocol.Message) bool {
		return m.Type == protocol.TypeInfo && m.Tab == id && strings.Contains(m.Text, "fixer has stopped reading")
	}

	stuck, began := make(chan struct{}), make(chan struct{})
	srv.input(id, "a key", func(*tabInput) { close(began); <-stuck })
	<-began
	for srv.input(id, "a key", func(*tabInput) {}) {
	}
	c.send(protocol.Message{Type: protocol.TypeWheel, Tab: id})
	c.none("a wheel notch lost", 300*time.Millisecond, said)
	k := protocol.Key{Text: "x", Code: 'x'}
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &k})
	c.next("the server's", said)
	other.next("the server's, in another window", said)
	close(stuck)

	for range 5 { // more than a holder keeps for a program that isn't reading
		ts.Get(id).Term.Paste(strings.Repeat("x", 4<<20))
	}
	c.next("the program's", said)
	other.next("the program's, in another window", said)
}
