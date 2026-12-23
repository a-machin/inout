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
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/theme"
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

// Turning tab icons back on gives an emoji to the tabs opened while they were
// off, each its own, and leaves the others and the floats as they were.
func TestTurningTabIconsOnGivesEmoji(t *testing.T) {
	dir := setup(t)
	file := filepath.Join(dir, "my-settings.json")
	write := func(icons string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(`{"shell": "/bin/sh", "scrollback": 1000, "tabIcons": "`+icons+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, icons := range []string{"emoji", "symbols"} {
		write("off")
		set, err := settings.Load(file)
		if err != nil {
			t.Fatal(err)
		}
		ts := NewTabs(set)
		t.Cleanup(ts.CloseAll)
		srv := newServer(ts, "", withSettingsFile(file))
		t.Cleanup(srv.close)
		a, b, had := mustNew(t, ts, "shell", dir, ""), mustNew(t, ts, "shell", dir, ""), mustNew(t, ts, "shell", dir, "")
		float := mustNew(t, ts, "shell", dir, "")
		ts.update(had, func(r *store.TabRecord) bool { r.Emoji = "🐙"; return true })
		ts.update(float, func(r *store.TabRecord) bool { r.FloatShell = true; return true })
		emojiOf := func(id string) string { return ts.Get(id).Record.Emoji }

		srv.settingsChanged(nil)
		if emojiOf(a) != "" {
			t.Fatalf("%s: one came with icons off", icons)
		}
		write(icons)
		srv.settingsChanged(nil)
		if x, y := emojiOf(a), emojiOf(b); x == "" || y == "" || x == y || x == "🐙" || y == "🐙" {
			t.Errorf("%s: given %q and %q", icons, x, y)
		}
		if emojiOf(had) != "🐙" || emojiOf(float) != "" {
			t.Errorf("%s: the one that had one has %q, the float's shell %q", icons, emojiOf(had), emojiOf(float))
		}
		first := emojiOf(a)
		write("off")
		srv.settingsChanged(nil)
		write(icons)
		srv.settingsChanged(nil)
		if emojiOf(a) != first {
			t.Errorf("%s: turned off and on, %q became %q", icons, first, emojiOf(a))
		}
	}
}

// The programs the server starts are told the theme the settings name, and
// keep it when the next one can't be read.
func TestProgramsAreToldTheTheme(t *testing.T) {
	dir := setup(t)
	was := theme.Current()
	t.Cleanup(func() { theme.Use(was) })
	file := filepath.Join(dir, "my-settings.json")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"theme":"nord"}`)
	set, err := settings.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	ts := NewTabs(set)
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "", withSettingsFile(file))
	t.Cleanup(srv.close)
	for _, c := range []struct{ text, background string }{
		{`{"theme":"nord"}`, "#2e3440"}, {`{"theme":"dracula"}`, "#282a36"}, {`{"theme":"gone"}`, "#282a36"}, {`{}`, "#101118"},
	} {
		write(c.text)
		srv.settingsChanged(nil)
		if !slices.Contains(theme.Env(theme.Current()), "INOUT_COLOUR_BACKGROUND="+c.background) {
			t.Errorf("%s: %v", c.text, theme.Env(theme.Current()))
		}
	}
}
