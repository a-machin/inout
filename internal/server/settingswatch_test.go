package server

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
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

// watched is a server on a file holding text, already looked at, and two
// windows, as told says whether the second is told.
func watched(t *testing.T, text string) (srv *Server, file string, one, two *testClient) {
	t.Helper()
	file = filepath.Join(setup(t), "my-settings.json")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	set, _ := settings.Load(file)
	ts := NewTabs(set)
	t.Cleanup(ts.CloseAll)
	srv = newServer(ts, "", withSettingsFile(file))
	t.Cleanup(srv.close)
	srv.startTheme(set.Theme)
	go srv.readEvents()
	one, two = pipeClient(t, srv), pipeClient(t, srv)
	one.hello()
	two.hello()
	srv.checkSettings()
	return srv, file, one, two
}

// A window opened while the file was bad has the defaults, so once it's good
// again the windows are told, though the server has had the same all along.
func TestWindowsAreToldAfterABadLook(t *testing.T) {
	const good = `{"shell": "/bin/sh"}`
	changed := isType(protocol.TypeSettingsChanged)
	put := func(file, text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("mended", func(t *testing.T) {
		srv, file, _, two := watched(t, good)
		put(file, `{"shell"`)
		srv.checkSettings()
		put(file, good)
		srv.checkSettings()
		two.next("mended", changed)
	})
	t.Run("moved away and back", func(t *testing.T) {
		srv, file, _, two := watched(t, good)
		if err := os.Rename(file, file+".x"); err != nil {
			t.Fatal(err)
		}
		srv.checkSettings()
		if err := os.Rename(file+".x", file); err != nil {
			t.Fatal(err)
		}
		srv.checkSettings()
		two.next("back as it was", changed)
		srv.checkSettings()
		two.none("told once", 100*time.Millisecond, changed)
	})
	t.Run("mended and reloaded from another window", func(t *testing.T) {
		srv, file, one, two := watched(t, good)
		put(file, `{"shell"`)
		srv.checkSettings()
		put(file, good)
		one.send(protocol.Message{Type: protocol.TypeSettingsChanged})
		two.next("mended", changed)
	})
}

// A file saved again while it was being read is left for the next look.
func TestAFileSavedWhileItIsRead(t *testing.T) {
	srv, file, _, _ := watched(t, `{}`)
	t.Cleanup(func() { settings.SetChoices("motion", nil) })
	settings.SetChoices("motion", func() []settings.Choice { // asked for while the file is read
		os.WriteFile(file, []byte(`{"shell": "/bin/bash", "motion": "on"}`), 0o644)
		return []settings.Choice{{Value: "on", Label: "on"}, {Value: "off", Label: "off"}}
	})
	if err := os.WriteFile(file, []byte(`{"shell": "/bin/dash", "motion": "off"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	srv.checkSettings()
	if got := srv.tabs.cfg().Shell; got == "/bin/dash" {
		t.Error("what was replaced as it was read was used")
	}
	settings.SetChoices("motion", nil)
	srv.checkSettings()
	if got := srv.tabs.cfg().Shell; got != "/bin/bash" {
		t.Errorf("shell %q at the next look", got)
	}
}

// What's by a mistake in the file may be a password, so the log and what the
// windows are told have none of it.
func TestTheServerLogsNothingFromABrokenFile(t *testing.T) {
	var logged bytes.Buffer
	was := log.Writer()
	t.Cleanup(func() { log.SetOutput(was) })
	for _, text := range []string{
		`{"plugins": {"tally": {"token": Qwerty-made-up-1}}}`,
		`{"plugins": {"tally": {"token": "Qwerty\made-up-1"}}}`,
		"{\"plugins\": {\"tally\": {\"token\": \"Qwerty-made-up-1\",\noops}}}",
		"{\"plugins\": {\"tally\": {oops,\n\"token\": \"Qwerty-made-up-1\"}}}",
		`{"plugins": {"tally": "Qwerty-made-up-1"}}`,
	} {
		srv, file, one, _ := watched(t, `{"shell": "/bin/sh"}`)
		logged.Reset()
		log.SetOutput(&logged)
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		srv.checkSettings()
		srv.checkSettings() // the second look is the one that says so
		log.SetOutput(was)
		if json.Valid([]byte(text)) == strings.Contains(logged.String(), "reading the settings again") {
			t.Errorf("logged %q for %s", logged.String(), text)
		}
		for _, part := range []string{"Qwerty", "made-up", "oops", "invalid character"} {
			if strings.Contains(logged.String(), part) {
				t.Errorf("%s is logged: %s", part, logged.String())
			}
		}
		one.none("a password", 50*time.Millisecond, func(m protocol.Message) bool {
			data, _ := json.Marshal(m)
			return strings.Contains(string(data), "Qwerty")
		})
	}
}
