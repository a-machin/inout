package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// themed is a server on a settings.json, with files to change under it.
type themed struct {
	*Server
	t    *testing.T
	file string
	// light is what the computer says it is, and asked how often it was.
	light atomic.Bool
	asked atomic.Int64
}

func themedServer(t *testing.T, text string) *themed {
	t.Helper()
	return themedServerIn(t, setup(t), text)
}

func themedServerIn(t *testing.T, dir, text string) *themed {
	t.Helper()
	was := theme.Current()
	t.Cleanup(func() { theme.Use(was) })
	s := &themed{t: t, file: filepath.Join(dir, "my-settings.json")}
	s.write("my-settings.json", text)
	set, err := settings.Load(s.file)
	if err != nil {
		t.Fatal(err)
	}
	ts := NewTabs(set)
	ts.claudeHome = t.TempDir()
	t.Cleanup(ts.CloseAll)
	s.Server = newServer(ts, "test", withSettingsFile(s.file), func(srv *Server) {
		srv.computerFiles = []string{filepath.Join(filepath.Dir(s.file), "computer")}
		srv.computerLight = func() (bool, bool) { s.asked.Add(1); return s.light.Load(), true }
	})
	t.Cleanup(s.close)
	go s.readEvents()
	return s
}

// write writes a file beside the settings.
func (s *themed) write(name, text string) {
	s.t.Helper()
	path := filepath.Join(filepath.Dir(s.file), name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.t.Fatal(err)
	}
	// In one step, as InOut saves.
	if err := os.WriteFile(path+".new", []byte(text), 0o644); err != nil {
		s.t.Fatal(err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		s.t.Fatal(err)
	}
}

// look is the ticker's look at the computer.
func (s *themed) look() {
	if s.computerDue() {
		s.askComputer()
	}
}

// shows fails unless the server has the theme with id.
func (s *themed) shows(id string) {
	s.t.Helper()
	r, err := theme.Load(filepath.Dir(s.file), id)
	if err != nil {
		s.t.Fatal(err)
	}
	if theme.Current() != r.Theme {
		s.t.Errorf("it isn't showing %s", id)
	}
}

// follow is a program that follows the theme, and what it's told first.
func (s *themed) follow() (*testClient, protocol.Theme) {
	s.t.Helper()
	c := pipeClient(s.t, s.Server)
	c.send(protocol.Message{Type: protocol.TypeCall, Op: "theme-watch", Caller: "a tab not listed yet"})
	return c, told(c)
}

func told(c *testClient) protocol.Theme {
	c.t.Helper()
	var got protocol.Theme
	if err := json.Unmarshal(c.next("the theme", isType(protocol.TypeTheme)).Data, &got); err != nil {
		c.t.Fatal(err)
	}
	return got
}

const toldNothing = 150 * time.Millisecond

// One change is one message to each window and each program that follows it,
// and the same settings again are none.
func TestAThemeChangeIsToldOnce(t *testing.T) {
	s := themedServer(t, `{"theme": "dark"}`)
	one, two := pipeClient(t, s.Server), pipeClient(t, s.Server)
	one.hello()
	two.hello()
	program, first := s.follow()
	if first.Light || first.Colours["text"] != theme.Names(theme.Default())["text"] {
		t.Fatalf("at first %+v", first)
	}

	s.write("my-settings.json", `{"theme": "solarized-light"}`)
	one.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	now := told(program)
	if want := theme.Names(theme.Current()); !now.Light || now.Colours["text"] != want["text"] || now.Colours["text"] == first.Colours["text"] || len(now.Colours) != len(want) {
		t.Errorf("then %+v", now)
	}
	two.next("the change", isType(protocol.TypeSettingsChanged))
	program.none("a second message", toldNothing, isType(protocol.TypeTheme))
	two.none("a second message", toldNothing, isType(protocol.TypeSettingsChanged))
	one.none("its own change", toldNothing, isType(protocol.TypeSettingsChanged))

	// Nothing changed, then something that isn't the theme.
	one.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	s.checkSettings()
	s.checkThemes()
	s.look()
	two.none("nothing", toldNothing, isType(protocol.TypeSettingsChanged))
	s.write("my-settings.json", `{"theme": "solarized-light", "vim": false}`)
	s.checkSettings()
	two.next("the other setting", isType(protocol.TypeSettingsChanged))
	program.none("nothing of the theme", toldNothing, isType(protocol.TypeTheme))
	if s.asked.Load() != 0 {
		t.Error("the computer was asked, with no pair")
	}
}

// The connection of a program that follows the theme goes when it does.
func TestAProgramThatEndsIsForgotten(t *testing.T) {
	s := themedServer(t, `{}`)
	c, _ := s.follow()
	if len(s.clientsNow()) != 1 {
		t.Fatal("it isn't there")
	}
	c.conn.Close()
	eventually(t, 5*time.Second, "its connection to go", func() bool { return len(s.clientsNow()) == 0 })
}

// Two windows that save at the same moment leave the server on what the file
// ends up saying, whichever it hears first.
func TestTwoWindowsSavingAtOnce(t *testing.T) {
	s := themedServer(t, `{"theme": "dark"}`)
	one, two := pipeClient(t, s.Server), pipeClient(t, s.Server)
	one.hello()
	two.hello()
	for range 20 {
		s.write("my-settings.json", `{"theme": "nord"}`)
		one.send(protocol.Message{Type: protocol.TypeSettingsChanged})
		s.write("my-settings.json", `{"theme": "dracula"}`)
		two.send(protocol.Message{Type: protocol.TypeSettingsChanged})
		one.next("the second save", isType(protocol.TypeSettingsChanged))
	}
	one.send(protocol.Message{Type: protocol.TypeClosedTabs, ID: "one"})
	one.next("a reply", isType(protocol.TypeClosedTabs))
	two.send(protocol.Message{Type: protocol.TypeClosedTabs, ID: "two"})
	two.next("a reply", isType(protocol.TypeClosedTabs))
	s.shows("dracula")
}

// An edit by hand to the theme in use, or to one it extends, applies. One that's
// half written is left alone, and one that stays broken is told once.
func TestAThemeFileEditedByHand(t *testing.T) {
	s := themedServer(t, `{"theme": "mine"}`)
	w := pipeClient(t, s.Server)
	w.hello()
	quiet := func(why string) {
		t.Helper()
		s.checkThemes()
		w.none(why, toldNothing, isType(protocol.TypeSettingsChanged))
	}
	changed := func(why string) {
		t.Helper()
		s.checkThemes()
		w.next(why, isType(protocol.TypeSettingsChanged))
	}
	s.shows("dark") // there's no file yet

	s.write("themes/base.json", `{"extends": "nord", "colours": {"accent": "#ff8800"}}`)
	s.write("themes/mine.json", `{"extends": "base"}`)
	changed("the file it was waiting for")
	s.shows("mine")
	quiet("no change")

	s.write("themes/base.json", `{"extends": "nord", "colours": {"accent": "#00ff88"}}`)
	changed("the one it extends")
	s.shows("mine")
	program, _ := s.follow()

	s.write("themes/mine.json", `{"extends": "base", "colo`)
	quiet("half a file")
	changed("a file that stays broken") // so each window says what's wrong
	quiet("the same broken file")
	program.none("the colours are as they were", toldNothing, isType(protocol.TypeTheme))
	s.write("themes/mine.json", `{"extends": "base"}`)
	changed("the file put right, though its colours are what shows")
	s.write("themes/other.json", `{"extends": "nord"}`)
	quiet("a theme that isn't in use")
	s.write("themes/mine.json", `{"extends": "base", "overrides": {"bordr": "#ff0000"}}`)
	changed("a slip that changes no colour, for the windows to say")
	s.write("themes/mine.json", `{"extends": "base"}`)
	changed("the slip put right")
}

func TestAPairFollowsTheComputer(t *testing.T) {
	s := themedServer(t, `{"theme": {"light": "solarized-light", "dark": "nord"}}`)
	s.shows("nord")
	w := pipeClient(t, s.Server)
	w.hello()
	program, _ := s.follow()
	asked := s.asked.Load()
	for range computerEvery - 1 {
		s.look()
	}
	if s.asked.Load() != asked {
		t.Error("the computer was asked again with nothing changed")
	}
	s.look()
	if s.asked.Load() != asked+1 {
		t.Error("it's never asked while its files are the same")
	}
	w.none("nothing changed", toldNothing, isType(protocol.TypeSettingsChanged))

	s.light.Store(true)
	s.write("computer", "light")
	s.look()
	if m := w.next("the turn", isType(protocol.TypeSettingsChanged)); !m.Light {
		t.Error("the window isn't told it's light")
	}
	if !told(program).Light {
		t.Error("the program isn't told it's light")
	}
	s.shows("solarized-light")

	// Turned over from a window, it stays until the computer changes.
	w2 := pipeClient(t, s.Server)
	w2.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	if !w2.next("the welcome", isType(protocol.TypeWelcome)).Light {
		t.Error("a new window isn't told which side shows")
	}
	w2.send(protocol.Message{Type: protocol.TypeThemeSide, Light: false})
	if w2.next("what came of it", isType(protocol.TypeThemeSide)).Light {
		t.Error("the window that turned it over is told it's light")
	}
	if w.next("the other window's turn", isType(protocol.TypeSettingsChanged)).Light {
		t.Error("the window isn't told it's dark")
	}
	s.shows("nord")
	s.write("computer", "written again, still light")
	s.look()
	w.none("the computer is as it was", toldNothing, isType(protocol.TypeSettingsChanged))
	s.light.Store(false)
	s.write("computer", "dark")
	s.look()
	s.shows("nord")
	s.light.Store(true)
	s.write("computer", "light again")
	s.look()
	w.next("the computer's turn", isType(protocol.TypeSettingsChanged))
	s.shows("solarized-light")
}

// A window that picks a pair is told the side, as only the server knows it.
func TestPickingAPairWhileTheComputerIsLight(t *testing.T) {
	s := themedServer(t, `{"theme": "nord"}`)
	s.light.Store(true)
	w := pipeClient(t, s.Server)
	w.hello()
	s.write("my-settings.json", `{"theme": {"light": "solarized-light", "dark": "nord"}}`)
	w.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	w.next("the side it starts on", isType(protocol.TypeSettingsChanged))
	if !w.next("the computer's", isType(protocol.TypeSettingsChanged)).Light {
		t.Error("it's told dark")
	}
	s.shows("solarized-light")
}

// A plugin that asked hears of a new theme, one that didn't doesn't, and one
// started later starts with it.
func TestPluginsFollowTheTheme(t *testing.T) {
	asks := map[string]any{"subscribe": []string{"theme/changed"}}
	dir := setup(t)
	msgs := installFake(t, "fake", nil, []string{"startup"}, asks)
	calm := installFake(t, "calm", nil, []string{"startup"}, map[string]any{})
	late := installFake(t, "late", []string{"tabs.read"}, []string{"event:tab/opened"}, asks)
	s := themedServerIn(t, dir, `{"theme": "dark", "shell": "/bin/sh"}`)
	s.loadPlugins()
	waitPlugin(t, s.Server, "fake", plugin.StateRunning)
	waitPlugin(t, s.Server, "calm", plugin.StateRunning)
	s.write("my-settings.json", `{"theme": "light", "shell": "/bin/sh"}`)
	s.checkSettings()
	eventually(t, 10*time.Second, "theme/changed", func() bool { return len(heard(msgs, "theme/changed")) == 1 })
	want := theme.Names(theme.Light())
	got := heard(msgs, "theme/changed")[0]
	if got["light"] != true || got["theme"].(map[string]any)["text"] != want["text"] {
		t.Errorf("told %v", got)
	}
	if len(heard(calm, "theme/changed")) != 0 {
		t.Error("a plugin that didn't ask was told")
	}
	if _, err := s.tabs.New("shell", dir, "", nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "late to start", func() bool { return len(heard(late, "initialize")) == 1 })
	if c := heard(late, "initialize")[0]["theme"].(map[string]any); c["text"] != want["text"] {
		t.Errorf("started later with %v", c)
	}
}

// A program that asked its terminal to say when it turns light is told so.
func TestAProgramIsToldTheThemeTurned(t *testing.T) {
	s := themedServer(t, `{"theme": "nord"}`)
	out := filepath.Join(filepath.Dir(s.file), "heard")
	tab, err := s.tabs.New("command", filepath.Dir(s.file), "", []string{"sh", "-c",
		`stty raw -echo; printf '\033[?2031h'; printf ready; dd bs=1 count=9 of=` + out + ` 2>/dev/null; sleep 60`})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the program to ask", func() bool { return s.tabs.Get(tab.Record.ID).Term.Modes().ThemeNews })
	s.write("my-settings.json", `{"theme": "dracula"}`)
	s.checkSettings() // dark as before, so nothing is said
	s.write("my-settings.json", `{"theme": "light"}`)
	s.checkSettings()
	eventually(t, 10*time.Second, "the report", func() bool {
		b, _ := os.ReadFile(out)
		return string(b) == "\x1b[?997;2n"
	})
}

func TestEveryColourAPanelStartsWithIsTold(t *testing.T) {
	var env, live []string
	for _, kv := range theme.Env(theme.Light()) {
		name, v, _ := strings.Cut(kv, "=")
		env = append(env, strings.ToLower(strings.TrimPrefix(name, "INOUT_COLOUR_"))+v)
	}
	for name, v := range theme.Names(theme.Light()) {
		live = append(live, name+v)
	}
	slices.Sort(env)
	slices.Sort(live)
	if !slices.Equal(env, live) {
		t.Errorf("%v\n%v", env, live)
	}
}

// Turned over by hand, a pair stays so over a restart of the server, unless
// the computer has changed since.
func TestTheSideShownIsKept(t *testing.T) {
	dir, pair := setup(t), `{"theme": {"light": "solarized-light", "dark": "nord"}}`
	s := themedServerIn(t, dir, pair)
	w := pipeClient(t, s.Server)
	w.hello()
	w.send(protocol.Message{Type: protocol.TypeThemeSide, Light: true})
	w.next("the turn", isType(protocol.TypeThemeSide))
	s.shows("solarized-light")
	s.startTheme(s.tabs.cfg().Theme)
	s.shows("solarized-light")

	s.themed.computer = true // as if it had been light when that was kept
	s.saveSide()
	s.themed.asked = false
	s.startTheme(s.tabs.cfg().Theme)
	s.shows("nord")
}

// A computer that's slow to answer holds nobody up.
func TestASlowComputerHoldsNobodyUp(t *testing.T) {
	s := themedServer(t, `{"theme": "nord"}`)
	answer := make(chan struct{})
	s.computerLight = func() (bool, bool) { <-answer; return true, true }
	w := pipeClient(t, s.Server)
	w.hello()
	s.write("my-settings.json", `{"theme": {"light": "light", "dark": "nord"}}`)
	w.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	w.send(protocol.Message{Type: protocol.TypeClosedTabs, ID: "one"})
	w.next("a reply", isType(protocol.TypeClosedTabs))
	pipeClient(t, s.Server).hello()
	close(answer)
	if !w.next("the side", isType(protocol.TypeSettingsChanged)).Light {
		t.Error("it's told dark")
	}
}

// A toggle is over once the computer has changed, also when no server was
// running to see it.
func TestAnOldToggleDoesntComeBack(t *testing.T) {
	dir := setup(t)
	s := themedServerIn(t, dir, `{"theme": {"light": "solarized-light", "dark": "nord"}}`)
	start := func(light bool, want string) {
		t.Helper()
		s.light.Store(light)
		s.themed.asked = false
		s.startTheme(s.tabs.cfg().Theme)
		s.shows(want)
	}
	s.themed.light = true // toggled on a dark computer
	s.saveSide()
	start(false, "solarized-light")
	start(true, "solarized-light")
	start(false, "nord")
}

// A computer that answers late, or can't, doesn't undo a toggle.
func TestAToggleOutlastsALateAnswer(t *testing.T) {
	dir := setup(t)
	s := themedServerIn(t, dir, `{"theme": {"light": "solarized-light", "dark": "nord"}}`)
	s.themed.light = true
	s.saveSide()
	s.themed.asked = false
	s.computerLight = func() (bool, bool) { return false, false }
	began := time.Now()
	s.startTheme(s.tabs.cfg().Theme)
	s.shows("solarized-light")
	if time.Since(began) > sideWait/2 {
		t.Error("it waited for an answer it had")
	}
	s.computerLight = func() (bool, bool) { return false, true }
	s.askComputer()
	s.shows("solarized-light")
	s.computerLight = func() (bool, bool) { return true, true }
	s.askComputer()
	s.computerLight = func() (bool, bool) { return false, true }
	s.askComputer()
	s.shows("nord")
}

// A pair made from a light theme starts on its light side.
func TestAPairFromALightThemeStartsLight(t *testing.T) {
	s := themedServer(t, `{"theme": "light"}`)
	s.computerLight = func() (bool, bool) { return false, false }
	w, other := pipeClient(t, s.Server), pipeClient(t, s.Server)
	w.hello()
	other.hello()
	s.write("my-settings.json", `{"theme": {"light": "solarized-light", "dark": "nord"}}`)
	w.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	if !other.next("the pair", isType(protocol.TypeSettingsChanged)).Light {
		t.Error("it's told dark")
	}
	s.shows("solarized-light")
}

// A slip in a theme's file is told to the other windows when one of them
// reloads before the server has looked.
func TestAReloadTellsTheOthersOfASlip(t *testing.T) {
	s := themedServer(t, `{"theme": "mine"}`)
	s.write("themes/mine.json", `{"extends": "nord"}`)
	s.checkThemes()
	w, other := pipeClient(t, s.Server), pipeClient(t, s.Server)
	w.hello()
	other.hello()
	s.write("themes/mine.json", `{"extends": "nord", "overrides": {"bordr": "#ff0000"}}`)
	w.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	other.next("the slip", isType(protocol.TypeSettingsChanged))
}

// Where the computer can't say, a new pair's side lasts a restart, and a
// toggle of the pair before it doesn't come back.
func TestANewPairsSideIsKept(t *testing.T) {
	pair := `{"theme": {"light": "solarized-light", "dark": "nord"}}`
	s := themedServer(t, `{"theme": "light"}`)
	s.computerLight = func() (bool, bool) { return false, false }
	w := pipeClient(t, s.Server)
	w.hello()
	save := func(text, shows string) {
		t.Helper()
		s.write("my-settings.json", text)
		w.send(protocol.Message{Type: protocol.TypeSettingsChanged})
		w.send(protocol.Message{Type: protocol.TypeClosedTabs, ID: shows})
		w.next("a reply", isType(protocol.TypeClosedTabs))
		s.shows(shows)
	}
	restarted := func(shows string) {
		t.Helper()
		s.settingsMu.Lock()
		s.themed = themeState{}
		s.startTheme(s.tabs.cfg().Theme)
		s.settingsMu.Unlock()
		s.shows(shows)
	}
	save(pair, "solarized-light")
	restarted("solarized-light")
	save(`{"theme": "nord"}`, "nord")
	save(pair, "nord")
	restarted("nord")

	// Its first answer after that is what it goes by, asked for at once.
	s.computerLight = func() (bool, bool) { return true, true }
	s.look()
	s.shows("solarized-light")
}

// A toggle made before the computer has ever answered outlasts its first
// answer, over a restart too.
func TestAToggleBeforeAnyAnswer(t *testing.T) {
	s := themedServer(t, `{"theme": "light"}`)
	var knows atomic.Bool
	s.computerLight = func() (bool, bool) { return true, knows.Load() }
	w := pipeClient(t, s.Server)
	w.hello()
	s.write("my-settings.json", `{"theme": {"light": "solarized-light", "dark": "nord"}}`)
	w.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	w.next("the pair", isType(protocol.TypeSettingsChanged))
	w.send(protocol.Message{Type: protocol.TypeThemeSide})
	w.next("the turn", isType(protocol.TypeThemeSide))
	s.shows("nord")

	knows.Store(true)
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	s.themed = themeState{}
	s.startTheme(s.tabs.cfg().Theme)
	s.shows("nord")
}

// A window that makes a pair is told the side it starts on, as it may have
// been in a theme the server hadn't heard of.
func TestTheWindowThatMakesAPairIsToldItsSide(t *testing.T) {
	s := themedServer(t, `{"theme": "nord"}`)
	w := pipeClient(t, s.Server)
	w.hello()
	s.write("my-settings.json", `{"theme": {"light": "solarized-light", "dark": "nord"}}`)
	w.send(protocol.Message{Type: protocol.TypeSettingsChanged})
	if w.next("the side", isType(protocol.TypeSettingsChanged)).Light {
		t.Error("it's told light")
	}
}
