package server

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// settings-changed from one window reloads the server's settings from the
// file, so a tab opened after it uses them, and the other windows hear of
// it. The window that asked already knows.
func TestSettingsChangedReloads(t *testing.T) {
	dir := setup(t)
	file := filepath.Join(dir, "my-settings.json")
	if err := os.WriteFile(file, []byte(`{"shell": "/bin/sh", "scrollback": 1000}`), 0o644); err != nil {
		t.Fatal(err)
	}
	set, err := settings.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	ts := NewTabs(set)
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "", withSettingsFile(file))
	t.Cleanup(srv.close)
	go srv.readEvents()
	one, two := pipeClient(t, srv), pipeClient(t, srv)
	one.hello()
	two.hello()

	if err := os.WriteFile(file, []byte(`{"shell": "/bin/bash", "scrollback": 1000}`), 0o644); err != nil {
		t.Fatal(err)
	}
	one.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	two.next("settings-changed", isType(protocol.TypeSettingsChanged))

	// The window that asked gets an answer to a later question, and no
	// settings-changed before it.
	one.send(protocol.Message{Type: protocol.TypeClosedTabs, ID: "after"})
	one.next("the reply after", func(m protocol.Message) bool {
		if m.Type == protocol.TypeSettingsChanged {
			t.Fatal("the window that asked was told settings-changed")
		}
		return m.Type == protocol.TypeClosedTabs && m.ID == "after"
	})

	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/bin/bash", "-l"}; !slices.Equal(tab.Record.Argv, want) {
		t.Fatalf("argv %q, want %q", tab.Record.Argv, want)
	}
}

// A settings file that won't read keeps the settings the server has, and
// the other windows aren't told anything changed.
func TestSettingsChangedBrokenFileKeepsSettings(t *testing.T) {
	dir := setup(t)
	file := filepath.Join(dir, "my-settings.json")
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000})
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "", withSettingsFile(file))
	t.Cleanup(srv.close)
	go srv.readEvents()
	one, two := pipeClient(t, srv), pipeClient(t, srv)
	one.hello()
	two.hello()

	if err := os.WriteFile(file, []byte(`{"shell": "/bin/bash",`), 0o644); err != nil {
		t.Fatal(err)
	}
	one.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	// one's next question is answered only after its settings-changed was
	// dealt with, so two's reply to its own question can't overtake it.
	one.send(protocol.Message{Type: protocol.TypeClosedTabs, ID: "after"})
	one.next("the reply after", isType(protocol.TypeClosedTabs))
	two.send(protocol.Message{Type: protocol.TypeClosedTabs, ID: "after"})
	two.next("the reply after", func(m protocol.Message) bool {
		if m.Type == protocol.TypeSettingsChanged {
			t.Fatal("a broken file was passed on as settings-changed")
		}
		return m.Type == protocol.TypeClosedTabs && m.ID == "after"
	})
	if got := ts.cfg().Shell; got != "/bin/sh" {
		t.Fatalf("shell %q after a broken file, want /bin/sh", got)
	}
}

// Settings swapped while tabs are being opened don't race.
func TestSettingsSwapRace(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := ts.New("shell", dir, "", nil); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	shells := []string{"/bin/sh", "/bin/bash"}
	for i := range 100 {
		ts.setSettings(settings.Settings{Shell: shells[i%2], Scrollback: 1000, TabIcons: "symbols"})
		time.Sleep(time.Millisecond)
	}
	close(stop)
	wg.Wait()
}
