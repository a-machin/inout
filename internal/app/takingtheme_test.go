package app

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

func loaded(t *testing.T, id string) theme.Theme {
	t.Helper()
	r, err := theme.Load("", id)
	if err != nil {
		t.Fatal(err)
	}
	return r.Theme
}

// ink is how c is written in what's drawn, as the colour of words.
func ink(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("38;2;%d;%d;%d", r>>8, g>>8, b>>8)
}

// themeHarness is settingsHarness with the settings taken from the file.
func themeHarness(t *testing.T, text string) (*harness, string) {
	t.Helper()
	h, path := settingsHarness(t, text)
	if err := h.m.reloadSettings(false); err != nil {
		t.Fatal(err)
	}
	return h, path
}

func writeTheme(t *testing.T, settingsFile, id, text string) {
	t.Helper()
	dir := filepath.Join(filepath.Dir(settingsFile), "themes")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Name a theme in settings.json, reload, and the window is that theme.
func TestReloadTakesTheThemeNamed(t *testing.T) {
	h, path := settingsHarness(t, `{}`)
	if h.m.theme != theme.Default() || h.m.View().BackgroundColor != nil {
		t.Fatal("with nothing set it isn't dark over the terminal's background")
	}
	writeSettings(t, path, `{"theme":"nord"}`)
	if err := h.m.reloadSettings(true); err != nil {
		t.Fatal(err)
	}
	nord := loaded(t, "nord")
	v := h.m.View()
	if h.m.theme != nord || v.BackgroundColor != nord.Background || v.ForegroundColor != nord.Text || h.m.notice != "" {
		t.Errorf("background %v, notice %q", v.BackgroundColor, h.m.notice)
	}
	if !strings.Contains(v.Content, ink(nord.Focus)) || strings.Contains(v.Content, ink(theme.Default().Focus)) {
		t.Error("what's drawn isn't in Nord's colours")
	}

	writeTheme(t, path, "mine", `{"extends":"nord","colours":{"accent":"#ffcc00"}}`)
	writeSettings(t, path, `{"theme":{"dark":"mine"}}`)
	if err := h.m.reloadSettings(true); err != nil {
		t.Fatal(err)
	}
	if theme.Keys(h.m.theme)["accent"] != "#ffcc00" {
		t.Errorf("a pair's dark side: %v", theme.Keys(h.m.theme))
	}
}

func TestAWrongThemeKeepsTheOneThatShows(t *testing.T) {
	h, path := themeHarness(t, `{"theme":"nord"}`)
	nord := loaded(t, "nord")
	writeTheme(t, path, "mine", "{\"extends\":\"nord\",\n\"colours\":{\"accent\":\"blue\"}}")
	for name, want := range map[string]string{
		"nrod": `settings.json line 1: there is no theme called "nrod". Showing Nord`,
		"mine": `Theme: mine.json line 2: "blue" isn't a colour: write it as "#rrggbb". Showing Nord`,
	} {
		writeSettings(t, path, `{"theme":"`+name+`","vim":false}`)
		if err := h.m.reloadSettings(true); err != nil {
			t.Fatal(err)
		}
		if h.m.theme != nord || h.m.notice != want || h.m.set.Vim {
			t.Errorf("%s: %q, vim %v", name, h.m.notice, h.m.set.Vim)
		}
	}
	// The settings page says so beside the setting.
	h.m.openSettings()
	for i, r := range h.m.settingsRows() {
		if r.key == "theme" {
			h.m.settingsPage.sel = i
		}
	}
	if box, _, _ := h.m.settingsBox(); !strings.Contains(ansi.Strip(box), "Showing Nord") {
		t.Errorf("the page doesn't say:\n%s", ansi.Strip(box))
	}
	h.m.closeSettings()
	writeSettings(t, path, `{"theme":"dark"}`)
	if err := h.m.reloadSettings(true); err != nil || h.m.notice != "" || h.m.theme != theme.Default() {
		t.Errorf("put right: %v %q", err, h.m.notice)
	}
}

// At the start there's nothing to keep: the shipped one of the name, or dark.
func TestAWrongThemeAtTheStart(t *testing.T) {
	for _, c := range []struct{ name, shows string }{{"nord", "nord"}, {"gone", "dark"}} {
		path := filepath.Join(t.TempDir(), "settings.json")
		writeTheme(t, path, "nord", `{`)
		set := testSettings(t)
		set.Theme = settings.NamedTheme(c.name)
		h := startWith(t, Options{Settings: set, SettingsFile: path}, 120, 30, threeTabs)
		if h.m.theme != loaded(t, c.shows) || !strings.Contains(h.m.notice, ". Showing ") {
			t.Errorf("%s: %q", c.name, h.m.notice)
		}
	}
}

func TestToggleLightAndDarkGoesBackToTheThemeYouHad(t *testing.T) {
	h, path := themeHarness(t, `{"theme":"nord"}`)
	for _, want := range []string{"light", "nord", "light", "nord"} {
		h.m.toggleTheme()
		h.m.startWork()
		if s, _ := settings.Load(path); s.Theme.Name != want || h.m.look.id != want {
			t.Fatalf("%+v, showing %s, want %s", s.Theme, h.m.look.id, want)
		}
	}
	writeSettings(t, path, `{"theme":{"light":"solarized-light","dark":"dracula"}}`)
	if err := h.m.reloadSettings(true); err != nil {
		t.Fatal(err)
	}
	// A pair stays one: the other side shows, and the server is told, which
	// has every window show it.
	h.srv.take()
	h.m.toggleTheme()
	if s, _ := settings.Load(path); h.m.look.id != "solarized-light" || !s.Theme.Pair() {
		t.Errorf("a pair toggled to %s, and the file has %+v", h.m.look.id, s.Theme)
	}
	if sent := h.srv.take(); len(sent) != 1 || sent[0].Type != protocol.TypeThemeSide || !sent[0].Light {
		t.Errorf("sent %+v", sent)
	}
	h.m.toggleTheme()
	if h.m.look.id != "dracula" {
		t.Errorf("and back to %s", h.m.look.id)
	}
}

// The last dark and light themes are known to the next window.
func TestToggleAfterARestart(t *testing.T) {
	dir := t.TempDir()
	path, state := filepath.Join(dir, "settings.json"), filepath.Join(dir, "app.json")
	window := func() *harness {
		set, err := settings.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return startWith(t, Options{Settings: set, SettingsFile: path, AppState: state}, 120, 30, threeTabs)
	}
	writeSettings(t, path, `{"theme":"solarized-light"}`)
	window().m.Left()
	writeSettings(t, path, `{"theme":"nord"}`)
	h := window()
	h.m.col1Fold(archivedRow) // which leaves the themes alone
	h.m.toggleTheme()
	if h.m.look.id != "solarized-light" {
		t.Errorf("from Nord to %s", h.m.look.id)
	}
	window().m.toggleTheme()
	if s, _ := settings.Load(path); s.Theme.Name != "nord" {
		t.Errorf("then to %+v", s.Theme)
	}
}

// The server says which side of a pair shows, and a window half way through
// typing keeps what's typed.
func TestAPairShowsTheSideTheServerSays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	writeSettings(t, path, `{"theme":{"light":"solarized-light","dark":"nord"}}`)
	set, _ := settings.Load(path)
	h := startWith(t, Options{Settings: set, SettingsFile: path, Light: true}, 120, 30, threeTabs)
	if h.m.look.id != "solarized-light" {
		t.Fatalf("starts on %s", h.m.look.id)
	}
	h.press("ctrl+alt+p")
	h.press("h", "a", "l", "f")
	typed := ansi.Strip(h.m.View().Content)
	if !strings.Contains(typed, "half") {
		t.Fatalf("nothing typed:\n%s", typed)
	}
	h.m.fromServer(protocol.Message{Type: protocol.TypeSettingsChanged})
	if now := h.m.View(); h.m.look.id != "nord" || ansi.Strip(now.Content) != typed || now.BackgroundColor != h.m.theme.Background {
		t.Errorf("shows %s:\n%s", h.m.look.id, ansi.Strip(now.Content))
	}
}

func TestSettingsPageStepsThroughEveryTheme(t *testing.T) {
	h, path := themeHarness(t, `{"theme":{"dark":"nord"}}`)
	writeTheme(t, path, "zz-mine", `{"extends":"nord","name":"Mine"}`)
	writeTheme(t, path, "zz-bad", `{`)
	h.m.openSettings()
	h.m.startWork()
	for i, r := range h.m.settingsRows() {
		if r.key == "theme" {
			h.m.settingsPage.sel = i
		}
	}
	if box, _, _ := h.m.settingsBox(); !strings.Contains(ansi.Strip(box), "nord (light in light)") {
		t.Errorf("a pair:\n%s", ansi.Strip(box))
	}
	var been []string
	for range len(theme.Files(filepath.Dir(path)).List()) {
		h.m.settingsSide(true, 1)
		been = append(been, h.m.look.id)
	}
	all := strings.Join(been, " ")
	if !strings.Contains(all, "dark ") || !strings.Contains(all, "nord ") || !strings.HasSuffix(all, "zz-mine zz-mine") || strings.Contains(all, "zz-bad") {
		t.Errorf("went through %s", all)
	}
}

// What's kept already drawn is drawn again in the new colours.
func TestNothingKeepsTheOldColours(t *testing.T) {
	h := sideHarness(t)
	h.sideOpens("Plan", "# Heading\n\nSome `code` here", 1)
	h.m.View()
	old := ink(h.m.theme.Text)
	nord := loaded(t, "nord")
	h.m.takeTheme(settings.NamedTheme("nord"))
	h.m.set.Theme = settings.NamedTheme("nord")
	got := h.m.View().Content
	if !strings.Contains(got, "Heading") || strings.Contains(got, old) || !strings.Contains(got, ink(nord.Text)) {
		t.Error("the side view, or something else, is in the old colours")
	}

	h2, _ := settingsHarness(t, `{}`)
	h2.press("ctrl+b", "?")
	if h2.m.help == nil {
		t.Fatal("no help")
	}
	h2.m.helpLines()
	h2.m.takeTheme(settings.NamedTheme("nord"))
	if lines := strings.Join(h2.m.helpLines().lines, "\n"); strings.Contains(lines, ink(theme.Default().Text)) || !strings.Contains(lines, ink(nord.Text)) {
		t.Error("help is in the old colours")
	}
}

// Drawing in a theme that was worked out makes no more than in dark: nothing
// about the theme is done while drawing.
func TestThemesCostNothingToDraw(t *testing.T) {
	count := func(id string) float64 {
		m := busyWindow(t, 50)
		m.takeTheme(settings.NamedTheme(id))
		m.View()
		return testing.AllocsPerRun(20, func() { m.View() })
	}
	dark, light, nord := count("dark"), count("light"), count("nord")
	t.Logf("a drawing makes %v allocations in dark, %v in light, %v in nord", dark, light, nord)
	// Nord's colours and light's painted background are other strings, so the
	// counts differ a little.
	if nord > max(dark, light)*1.02 {
		t.Errorf("Nord makes %v, dark %v, light %v", nord, dark, light)
	}
}

// Every word InOut draws reads on what's behind it, in every theme, going by
// the cells drawn and not by a list of what's drawn where.
func TestWordsReadAsDrawn(t *testing.T) {
	pages := map[string]func(h *harness){
		"window":   func(*harness) {},
		"settings": func(h *harness) { h.m.openSettings() },
		"help":     func(h *harness) { h.press("ctrl+b", "?") },
		"overview": func(h *harness) { h.press("ctrl+b", "w") },
		"catch up": func(h *harness) { h.press("ctrl+b", "y") },
	}
	for _, e := range theme.Files("").List() {
		for page, open := range pages {
			h := sessionWindow(t, "a", sessionTabs())
			h.m.set.Theme = settings.NamedTheme(e.ID)
			h.m.takeTheme(h.m.set.Theme)
			open(h)
			h.m.View()
			checked, bad := 0, map[string]bool{}
			ox, oy := h.m.sessionOrigin()
			w, ht := h.m.sessionArea()
			for y := range h.m.h {
				for x := range h.m.w {
					c := h.m.canvas.CellAt(x, y)
					if c == nil || c.Style.Fg == nil || c.Content == "" || !unicode.IsLetter([]rune(c.Content)[0]) && !unicode.IsDigit([]rune(c.Content)[0]) {
						continue
					}
					if page == "window" && x >= ox && x < ox+w && y >= oy && y < oy+ht {
						continue // the program's
					}
					on := c.Style.Bg
					if page == "help" && (on == nil || !colourIs(on, h.m.theme.Raised)) {
						continue // dimmed on purpose, under the page
					}
					if on == nil {
						on = h.m.theme.Background
					}
					checked++
					if by := theme.Contrast(c.Style.Fg, on); by < theme.ReadableRatio {
						bad[fmt.Sprintf("%v on %v is %.2f", c.Style.Fg, on, by)] = true
					}
				}
			}
			if checked < 100 {
				t.Fatalf("%s %s: only %d cells", e.ID, page, checked)
			}
			for b := range bad {
				t.Errorf("%s, %s: %s", e.ID, page, b)
			}
		}
	}
}

// A remembered theme that's gone isn't gone to.
func TestToggleWhenTheLastLightThemeHasGone(t *testing.T) {
	h, path := themeHarness(t, `{"theme":"nord"}`)
	writeTheme(t, path, "mine", `{"extends":"light"}`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged}) // the server has seen it
	h.m.takeTheme(settings.NamedTheme("mine"))
	if h.m.look.id != "mine" {
		t.Fatal("it isn't there to go back to")
	}
	h.m.takeTheme(settings.NamedTheme("nord"))
	os.Remove(filepath.Join(filepath.Dir(path), "themes", "mine.json"))
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged}) // the server has seen it go
	h.m.toggleTheme()
	h.m.startWork()
	if s, _ := settings.Load(path); s.Theme.Name != "light" || h.m.look.id != "light" {
		t.Errorf("%+v, showing %s", s.Theme, h.m.look.id)
	}
}

// Pressed faster than the server answers, each press turns it over once.
func TestQuickToggles(t *testing.T) {
	h, _ := themeHarness(t, `{"theme":{"light":"solarized-light","dark":"nord"}}`)
	h.srv.take()
	h.m.toggleTheme()
	h.m.toggleTheme()
	sent := h.srv.take()
	h.m.fromServer(sent[0]) // as the server answers
	h.m.fromServer(protocol.Message{Type: protocol.TypeSettingsChanged, Light: true})
	if h.m.look.id != "nord" {
		t.Errorf("an old answer put it on %s", h.m.look.id)
	}
	h.m.fromServer(sent[1])
	h.m.fromServer(protocol.Message{Type: protocol.TypeSettingsChanged, Light: true})
	if h.m.look.id != "solarized-light" {
		t.Errorf("then told light, it shows %s", h.m.look.id)
	}
}

// The side shows also while settings.json can't be read.
func TestTheSideTurnsWithSettingsBroken(t *testing.T) {
	h, path := themeHarness(t, `{"theme":{"light":"solarized-light","dark":"nord"}}`)
	writeSettings(t, path, `{"theme":`)
	h.m.fromServer(protocol.Message{Type: protocol.TypeSettingsChanged, Light: true})
	if h.m.look.id != "solarized-light" {
		t.Errorf("shows %s", h.m.look.id)
	}
}

// Reconnecting reads the settings again, an open settings page's too.
func TestReconnectingReadsTheSettings(t *testing.T) {
	h, path := themeHarness(t, `{"theme":"nord"}`)
	h.m.openSettings()
	writeSettings(t, path, `{"theme":"dracula"}`)
	h.update(reconnectedMsg{srv: h.srv})
	if h.m.look.id != "dracula" || h.m.settingsPage == nil || h.m.settingsPage.set.Theme.Name != "dracula" {
		t.Errorf("shows %s", h.m.look.id)
	}
}

// A last theme with a slip in its file is said, and not forgotten.
func TestToggleWhenTheLastLightThemeIsBroken(t *testing.T) {
	h, path := themeHarness(t, `{"theme":"nord"}`)
	writeTheme(t, path, "mine", `{"extends":"light"}`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged}) // the server has seen it
	h.m.takeTheme(settings.NamedTheme("mine"))
	if h.m.look.id != "mine" {
		t.Fatal("it isn't there to go back to")
	}
	h.m.takeTheme(settings.NamedTheme("nord"))
	writeTheme(t, path, "mine", `{`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	h.m.toggleTheme()
	h.m.startWork()
	if s, _ := settings.Load(path); s.Theme.Name != "nord" || h.m.look.id != "nord" || !strings.Contains(h.m.notice, "mine.json") {
		t.Errorf("%+v, showing %s, saying %q", s.Theme, h.m.look.id, h.m.notice)
	}
	writeTheme(t, path, "mine", `{"extends":"light"}`)
	h.server(protocol.Message{Type: protocol.TypeSettingsChanged})
	h.m.toggleTheme()
	if h.m.look.id != "mine" {
		t.Errorf("put right, it goes to %s", h.m.look.id)
	}
}

// A toggle pressed while the server is away is made once it's back.
func TestAToggleWhileReconnecting(t *testing.T) {
	h, _ := themeHarness(t, `{"theme":{"light":"solarized-light","dark":"nord"}}`)
	h.m.link = linkReconnecting
	h.m.toggleTheme()
	h.srv.take()
	h.update(reconnectedMsg{srv: darkServer{h.srv}})
	asked := 0
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeThemeSide && m.Light {
			asked++
		}
	}
	if h.m.look.id != "solarized-light" || asked != 1 {
		t.Errorf("shows %s, and asked %d times", h.m.look.id, asked)
	}
}

// darkServer is a server showing the dark side of a pair.
type darkServer struct{ Server }

func (darkServer) Light() bool { return false }
