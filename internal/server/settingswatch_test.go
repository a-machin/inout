package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// An edit by hand applies once the file is saved. One caught half written is
// left until it has been the same twice, and a file that says the same tells
// nobody.
func TestAHandEditApplies(t *testing.T) {
	file := filepath.Join(setup(t), "my-settings.json")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"shell": "/bin/sh", "scrollback": 1000}`)
	set, err := settings.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	ts := NewTabs(set)
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "", withSettingsFile(file))
	t.Cleanup(srv.close)
	go srv.readEvents()
	w := pipeClient(t, srv)
	w.hello()
	quiet := func(why string) {
		t.Helper()
		w.none(why, 100*time.Millisecond, isType(protocol.TypeSettingsChanged))
	}
	told := func(why string) {
		t.Helper()
		w.next(why, isType(protocol.TypeSettingsChanged))
	}

	srv.checkSettings()
	quiet("the file it started with")

	write(`{"shell": "/bin/bash", "scrollback": 1000, "notify": 3}`)
	srv.checkSettings()
	told("an edit by hand")
	if c := ts.cfg(); c.Shell != "/bin/bash" || len(c.Problems) != 1 {
		t.Fatalf("got %+v", c)
	}
	srv.checkSettings()
	quiet("the same file again")
	write(`{ "shell":"/bin/bash", "scrollback": 1000, "notify": 3 }`)
	srv.checkSettings()
	quiet("the same settings, spaced another way")

	// Gone for a moment, as some editors save, isn't back to the defaults.
	os.Remove(file)
	srv.checkSettings()
	write(`{"shell": "/bin/dash", "scrollback": 1000}`)
	srv.checkSettings()
	told("the file back")
	if c := ts.cfg(); c.Shell != "/bin/dash" || c.Scrollback != 1000 {
		t.Fatalf("got %+v", c)
	}

	// Half written, then whole.
	write(`{"shell": "/bin/zsh", "scrollb`)
	srv.checkSettings()
	quiet("a file half written")
	write(`{"shell": "/bin/zsh", "scrollback": 1000}`)
	srv.checkSettings()
	told("the rest of it")
	if got := ts.cfg().Shell; got != "/bin/zsh" {
		t.Fatalf("shell %q", got)
	}

	// Broken, and left so: everything stays, and the windows are told once.
	write(`{"shell": "/bin/sh", "scrollback" 1000}`)
	srv.checkSettings()
	quiet("a broken file, at first")
	srv.checkSettings()
	told("a file that stays broken")
	srv.checkSettings()
	quiet("a broken file, again")
	if got := ts.cfg().Shell; got != "/bin/zsh" {
		t.Fatalf("shell %q after a broken file", got)
	}

}

// The server looks at the file by itself.
func TestTheServerWatchesTheFile(t *testing.T) {
	file := filepath.Join(setup(t), "my-settings.json")
	set, _ := settings.Load(file)
	ts := NewTabs(set)
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "", withSettingsFile(file))
	t.Cleanup(srv.close)
	go srv.readEvents()
	w := pipeClient(t, srv)
	w.hello()
	if err := os.WriteFile(file, []byte(`{"shell": "/bin/bash"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	go srv.watchForums()
	w.next("the edit", isType(protocol.TypeSettingsChanged))
	if got := ts.cfg().Shell; got != "/bin/bash" {
		t.Errorf("shell %q", got)
	}
}

// The weekly run goes by the settings the server has: a slip in the day keeps
// the day, and one that isn't JSON leaves the run off.
func TestTheWeeklyRunKeepsItsDay(t *testing.T) {
	file := filepath.Join(setup(t), "my-settings.json")
	write := func(text string) {
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"improvements": {"day": "friday"}}`)
	set, _ := settings.Load(file)
	ts := NewTabs(set)
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "", withSettingsFile(file))
	t.Cleanup(srv.close)
	write(`{"improvements": {"day": "fridya", "enabled": 3}}`)
	if s, _ := srv.savedSettings(); s.Improvements.Day != "friday" || !s.Improvements.Enabled {
		t.Errorf("a slip gave %+v", s.Improvements)
	}
	write(`{"improvements"`)
	if s, _ := srv.savedSettings(); s.Improvements.Enabled {
		t.Error("on, for a file that can't be read")
	}
}

// A changed colour in the theme already in use reaches the other windows,
// though settings.json is as it was. The same again tells nobody.
func TestAChangedColourReachesTheOtherWindows(t *testing.T) {
	was := theme.Current()
	t.Cleanup(func() { theme.Use(was) })
	dir := setup(t)
	file, mine := filepath.Join(dir, "my-settings.json"), filepath.Join(dir, "themes", "mine.json")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(file, `{"theme": "mine"}`)
	write(mine, `{"extends": "nord", "colours": {"accent": "#ff8800"}}`)
	set, _ := settings.Load(file)
	ts := NewTabs(set)
	t.Cleanup(ts.CloseAll)
	srv := newServer(ts, "", withSettingsFile(file))
	t.Cleanup(srv.close)
	srv.startTheme(set.Theme) // as Run does
	go srv.readEvents()
	one, two := pipeClient(t, srv), pipeClient(t, srv)
	one.hello()
	two.hello()
	one.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	two.none("nothing changed", 200*time.Millisecond, isType(protocol.TypeSettingsChanged))
	write(mine, `{"extends": "nord", "colours": {"accent": "#00ff88"}}`)
	one.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	two.next("the new colour", isType(protocol.TypeSettingsChanged))
}
