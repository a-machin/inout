package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	inout "github.com/AaronMachin/inout"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

func TestHelpOpensAndCloses(t *testing.T) {
	for _, open := range [][]string{{"ctrl+shift+?"}, {"ctrl+shift+/"}, {"ctrl+b", "?"}, {"ctrl+alt+p", "h", "e", "l", "p", "enter"}} {
		h := start(t, testSettings(t), 120, 30, threeTabs)
		h.press(open...)
		if h.m.mode != modeHelp {
			t.Fatalf("%v didn't open help", open)
		}
		if p := h.plain(); !strings.Contains(p, " Help ") || !strings.Contains(p, "TABS") || !strings.Contains(p, "Help  ") {
			t.Fatalf("%v: no help page:\n%s", open, p)
		}
		for _, close := range []string{"esc", "q", "?"} {
			h.press(close)
			if h.m.mode != modeTab || h.m.help != nil {
				t.Fatalf("%q didn't close help", close)
			}
			h.press(open...)
		}
	}
}

func TestHelpShowsRebindsAndTheReadme(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"new-tab": "ctrl+n"}
	h := start(t, s, 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	page := strings.Join(h.m.helpLines().plain, "\n")
	if l := helpLine(t, h, "New tab"); !strings.Contains(l, "ctrl+n") || !strings.Contains(l, "ctrl+b t") {
		t.Errorf("the page doesn't show new tab on ctrl+n and ctrl+b t: %q", l)
	}
	for _, want := range []string{"TABS", "Copy mode and scrolling back", "Settings and state"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	for _, skipped := range []string{"make install", "What's coming", "| ---"} {
		if strings.Contains(page, skipped) {
			t.Errorf("the page has %q", skipped)
		}
	}
}

func TestHelpScrollsAndSearches(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	p := h.m.helpLines()
	h.press("j", "j")
	if p.top != 2 {
		t.Fatalf("j j: top %d", p.top)
	}
	h.press("G")
	if p.top != h.m.helpLastTop() || p.top == 0 {
		t.Fatalf("G: top %d of %d", p.top, h.m.helpLastTop())
	}
	h.update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if p.top != h.m.helpLastTop()-3 {
		t.Fatalf("wheel up: top %d", p.top)
	}
	h.press("g", "g", "/", "s", "c", "r", "o", "l", "l", "enter")
	if p.hit < 0 || !strings.Contains(strings.ToLower(p.plain[p.hit]), "scroll") {
		t.Fatalf("search: hit %d", p.hit)
	}
	first := p.hit
	h.press("n")
	if p.hit == first {
		t.Fatal("n stayed on the same line")
	}
	h.press("N")
	if p.hit != first {
		t.Fatalf("N went to %d, not back to %d", p.hit, first)
	}
	if h.m.mode != modeHelp {
		t.Fatal("searching left help")
	}
}

func TestHelpWrapsToANarrowScreen(t *testing.T) {
	h := start(t, testSettings(t), 40, 20, threeTabs)
	h.press("ctrl+shift+?")
	for i, l := range h.view() {
		if w := lipgloss.Width(l); w > 40 {
			t.Fatalf("row %d is %d wide", i, w)
		}
	}
}

func TestStripGroupsAndShortKeys(t *testing.T) {
	// The strip's groups are the usual bottom bar's: zoomed, so it spans
	// the window. While the prefix waits it says so instead.
	h := start(t, testSettings(t), 200, 10, threeTabs)
	h.press("ctrl+b", "z")
	plain := h.plain()
	plain = plain[strings.LastIndex(plain, "\n")+1:]
	if !strings.Contains(plain, "^b prefix") {
		t.Fatalf("strip lacks the prefix hint: %q", plain)
	}
	h.press("ctrl+b")
	plain = h.plain()
	if plain = plain[strings.LastIndex(plain, "\n")+1:]; !strings.HasPrefix(plain, "prefix › waiting for a key") {
		t.Fatalf("strip doesn't say the prefix waits: %q", plain)
	}
	for k, want := range map[string]string{"ctrl+shift+n/p": "^⇧n/p", "ctrl+alt+p": "^⌥p", `ctrl+\`: `^\`, "f1": "f1", "super+k": "super+k"} {
		if got := shortKey(k); got != want {
			t.Errorf("shortKey(%q) = %q, want %q", k, got, want)
		}
	}
}

// helpLine is the help page's line for an action's label, with the line
// under it when the keys didn't fit beside the label.
func helpLine(t *testing.T, h *harness, label string) string {
	t.Helper()
	plain := h.m.helpLines().plain
	for i, l := range plain {
		if strings.HasPrefix(strings.TrimSpace(l), label+" ") || strings.TrimSpace(l) == label {
			if i+1 < len(plain) && strings.TrimSpace(l) == label {
				return l + "\n" + plain[i+1]
			}
			return l
		}
	}
	t.Fatalf("no line for %q in help:\n%s", label, strings.Join(plain, "\n"))
	return ""
}

func TestHelpListsKeysAsPopupGroups(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"next-tab": "ctrl+n"}
	h := start(t, s, 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	plain := h.m.helpLines().plain
	at := 0
	find := func(what string) {
		t.Helper()
		for ; at < len(plain); at++ {
			if strings.Contains(plain[at], what) {
				return
			}
		}
		t.Fatalf("%q isn't where Keymap.Popup() puts it:\n%s", what, strings.Join(plain, "\n"))
	}
	for _, g := range h.m.keymap.Popup() {
		find(strings.ToUpper(g.Title))
		for _, it := range g.Items {
			find(it.Label)
		}
	}
	if l := helpLine(t, h, "Next tab"); !strings.Contains(l, "ctrl+n") || strings.Contains(l, "ctrl+shift+n") || !strings.Contains(l, "ctrl+b n") {
		t.Errorf("next tab doesn't show its new key and its prefix key: %q", l)
	}
	if l := helpLine(t, h, "Go to what needs me"); !strings.Contains(l, "ctrl+shift+g") || !strings.Contains(l, "ctrl+b g") {
		t.Errorf("go to what needs me: %q", l)
	}
}

func TestHelpListsGoToNeedsYou(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"go-to-needs-you": "ctrl+shift+y"}
	h := start(t, s, 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	if l := helpLine(t, h, "Go to what needs me"); !strings.Contains(l, "ctrl+shift+y") || strings.Contains(l, "ctrl+shift+g") || !strings.Contains(l, "ctrl+b g") {
		t.Errorf("go to what needs me doesn't show its new key and its prefix key: %q", l)
	}
	// Joined with spaces, as the README's paragraphs are wrapped to the width.
	page := strings.Join(strings.Fields(strings.Join(h.m.helpLines().plain, " ")), " ")
	for _, want := range []string{"Claude in a tab", "ctrl+shift+g", "Commands for Claude", "inout install-claude", "goes to the toast's tab",
		"other than the one you're on", "editorMode"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	// The Install and Keys sections the page leaves out.
	readme := strings.Join(strings.Fields(inout.Readme), " ")
	for _, want := range []string{"only when its session id is known", "floating terminals included", "| `g` | Go to what needs me |"} {
		if !strings.Contains(readme, want) {
			t.Errorf("the README lacks %q", want)
		}
	}
	if strings.Contains(readme, "Go to what needs you") {
		t.Error(`the README calls the action "Go to what needs you", not its label "Go to what needs me"`)
	}
}

func TestHelpOpensFromPrefixAndPalette(t *testing.T) {
	for _, open := range [][]string{{"ctrl+b", "?"}, {"ctrl+alt+p", "h", "e", "l", "p", "enter"}} {
		h := start(t, testSettings(t), 120, 30, threeTabs)
		h.press(open...)
		if h.m.mode != modeHelp || h.m.dock == "help" {
			t.Fatalf("%v didn't open the help pop-up", open)
		}
		if _, dims := h.m.overDimmed(); !dims {
			t.Errorf("%v: the screen isn't dimmed behind the pop-up", open)
		}
		x, y, w, ht := h.m.paletteRect()
		rows := strings.Split(h.plain(), "\n")
		if top := rows[y]; !strings.Contains(top, " Help ") || ansi.StringWidth(ansi.Cut(top, x, x+w)) != w {
			t.Errorf("%v: no Help box at the palette's place: %q", open, top)
		}
		if bottom := rows[y+ht-1]; !strings.Contains(bottom, "d dock · / search · esc close") {
			t.Errorf("%v: footer %q", open, bottom)
		}
		if !strings.Contains(rows[0], "zsh") {
			t.Errorf("%v: the tab bar doesn't show under the pop-up: %q", open, rows[0])
		}
	}
}

func TestHelpDock(t *testing.T) {
	offScreen(t, "the docked panel")
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	h.srv.take()
	h.press("d")
	if h.m.dock != "help" || h.m.mode != modeTab {
		t.Fatalf("d didn't dock: docked %v, mode %v", h.m.dock == "help", h.m.mode)
	}
	if show := h.srv.last(t, protocol.TypeShow); show.Shown[0].Cols != 90-40 {
		t.Fatalf("the tab isn't narrowed by the panel: %+v", show)
	}
	if _, dims := h.m.overDimmed(); dims {
		t.Error("the screen is dimmed beside the docked panel")
	}
	rows := strings.Split(h.plain(), "\n")
	if top := ansi.Cut(rows[0], 80, 120); !strings.Contains(top, " Help ") {
		t.Fatalf("no panel down the right: %q", top)
	}
	if bottom := rows[28]; strings.Contains(bottom, "undock") || !strings.Contains(ansi.Cut(bottom, 80, 120), "╯") {
		t.Errorf("the panel isn't full height, or reads as focused: %q", bottom)
	}
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a" || k.Key == nil || k.Key.Text != "j" {
		t.Fatalf("j didn't go to the tab: %+v", k)
	}
	h.press("ctrl+shift+n")
	if h.m.focused != "b" || h.m.help == nil || !strings.Contains(ansi.Cut(h.view()[0], 80, 120), "Help") {
		t.Fatal("switching tabs lost the panel")
	}
	h.press("ctrl+b", "?")
	if h.m.mode != modeHelp || h.m.dock != "help" {
		t.Fatal("the help action didn't focus the docked panel")
	}
	if bottom := h.plain(); !strings.Contains(bottom, "d undock · / search · esc close") {
		t.Errorf("the focused panel's footer: %s", bottom)
	}
	top := h.m.help.top
	h.press("j")
	if h.m.help.top != top+1 {
		t.Error("j doesn't move the focused panel")
	}
	h.srv.take()
	h.press("d")
	if h.m.dock == "help" || h.m.mode != modeHelp {
		t.Fatal("d in the panel didn't undock it back to the pop-up")
	}
	if show := h.srv.last(t, protocol.TypeShow); show.Shown[0].Cols != 90 {
		t.Fatalf("the tab didn't get its width back: %+v", show)
	}
	h.press("esc")
	if h.m.help != nil || h.m.mode != modeTab {
		t.Fatal("esc didn't close the pop-up")
	}
	h.press("ctrl+shift+?", "d", "ctrl+shift+?")
	h.srv.take()
	h.press("esc")
	if h.m.help != nil || h.m.dock == "help" || h.m.mode != modeTab {
		t.Fatal("esc didn't close the docked panel")
	}
	if show := h.srv.last(t, protocol.TypeShow); show.Shown[0].Cols != 90 {
		t.Fatalf("closing the panel didn't widen the tab: %+v", show)
	}
}

func TestHelpDockRemembered(t *testing.T) {
	offScreen(t, "the docked panel")
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	o := Options{Settings: testSettings(t), AppState: paths.AppState()}
	h := startWith(t, o, 120, 30, threeTabs)
	h.press("ctrl+shift+?", "d")
	data, err := os.ReadFile(paths.AppState())
	if err != nil || !strings.Contains(string(data), "true") {
		t.Fatalf("docking didn't write app.json: %q %v", data, err)
	}
	again := startWith(t, o, 120, 30, threeTabs)
	if again.m.help == nil || again.m.dock != "help" || again.m.mode != modeTab {
		t.Fatal("a new window doesn't start with the panel docked and unfocused")
	}
	if show := again.srv.last(t, protocol.TypeShow); show.Shown[0].Cols != 50 {
		t.Fatalf("the new window's tab isn't narrowed: %+v", show)
	}
	again.press("ctrl+shift+?", "esc")
	data, _ = os.ReadFile(paths.AppState())
	if strings.Contains(string(data), "true") {
		t.Fatalf("closing the panel left app.json saying docked: %q", data)
	}
	if entries, _ := os.ReadDir(filepath.Dir(paths.AppState())); len(entries) != 1 {
		t.Errorf("the state dir holds %d files, want only app.json", len(entries))
	}
}

func TestHelpVimAndSearch(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	p := h.m.helpLines()
	h.press("G")
	if p.top == 0 || p.top != h.m.helpLastTop() {
		t.Fatalf("G: top %d of %d", p.top, h.m.helpLastTop())
	}
	h.press("g", "g")
	if p.top != 0 {
		t.Fatalf("gg: top %d", p.top)
	}
	h.press("/", "n", "e", "x", "t", "-", "t", "a", "b", "enter")
	first := p.hit
	if first < 0 || !strings.Contains(p.plain[first], "next-tab") {
		t.Fatalf("/next-tab: hit %d", first)
	}
	h.press("n")
	if p.hit == first && strings.Count(strings.Join(p.plain, "\n"), "next-tab") > 1 {
		t.Fatal("n stayed put")
	}
	if h.m.mode != modeHelp {
		t.Fatal("searching left help")
	}

	s := testSettings(t)
	s.Vim = false
	h = start(t, s, 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	h.press("j")
	if h.m.help.top != 0 {
		t.Fatal("j moved the panel with vim off")
	}
	h.press("down")
	if h.m.help.top != 1 {
		t.Fatal("down didn't move the panel with vim off")
	}
}

func TestHelpTooNarrow(t *testing.T) {
	offScreen(t, "the docked panel")
	h := start(t, testSettings(t), 70, 30, threeTabs)
	h.press("ctrl+shift+?", "d")
	if h.m.mode != modeHelp || h.m.helpPanelShown() {
		t.Fatal("d docked help in a 70-column window")
	}
	if strip := h.view()[29]; !strings.Contains(ansi.Strip(strip), "Too narrow to dock help") {
		t.Fatalf("strip %q", ansi.Strip(strip))
	}

	// A docked panel hides below 80 columns and comes back when there's room.
	h = start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+shift+?", "d", "ctrl+shift+?")
	h.update(tea.WindowSizeMsg{Width: 70, Height: 30})
	if h.m.helpPanelShown() || h.m.mode != modeTab || strings.Contains(h.plain(), " Help ") {
		t.Fatal("the panel shows, or keeps focus, in a 70-column window")
	}
	if show := h.srv.last(t, protocol.TypeShow); show.Shown[0].Cols != 70-4-2 {
		t.Fatalf("the tab doesn't get the panel's room: %+v", show)
	}
	h.update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if !h.m.helpPanelShown() || h.srv.last(t, protocol.TypeShow).Shown[0].Cols != 50 {
		t.Fatal("the panel didn't come back")
	}
}

func TestHelpDockedMovesTheToastLeft(t *testing.T) {
	offScreen(t, "the docked panel")
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+shift+?", "d")
	h.m.toast = &toast{tab: "b", kind: toastDone, until: time.Now().Add(time.Hour)}
	box, x, _ := h.m.toastBox(h.m.toast)
	if box == "" {
		t.Fatal("no toast")
	}
	if right := x + lipgloss.Width(box); right > 120-40 {
		t.Fatalf("the toast reaches column %d, over the panel at 80", right)
	}
	if !strings.Contains(ansi.Cut(h.view()[0], 80, 120), "Help") {
		t.Fatal("the toast covers the panel")
	}
}

func TestHelpDockDuringARailSlide(t *testing.T) {
	offScreen(t, "the docked panel")
	h, now := motionHarness(t, "on")
	*now = motionNow.Add(time.Second)
	h.srv.take()
	h.press("ctrl+b", "R", "ctrl+shift+?", "d")
	shows := 0
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeShow {
			shows++
			if m.Shown[0].Cols != 120-4-40-2 {
				t.Errorf("docking mid-slide sized the tab to %d", m.Shown[0].Cols)
			}
		}
	}
	if shows != 1 {
		t.Fatalf("%d resizes, want 1", shows)
	}
	*now = motionNow.Add(2 * time.Second)
	h.update(motionTickMsg{})
	h.srv.none(t, protocol.TypeShow)
}

func TestMotionEasesHelpIn(t *testing.T) {
	h, now := motionHarness(t, "on")
	h.press("ctrl+shift+?")
	early := content(h)
	*now = motionNow.Add(200 * time.Millisecond)
	if content(h) == early {
		t.Error("the help pop-up showed at its full size at once")
	}
	h.press("d")
	docked := content(h)
	*now = motionNow.Add(400 * time.Millisecond)
	if content(h) != docked {
		t.Error("docking animates")
	}
}

// In the focused docked panel every binding of the help action (its direct
// key, ? and the prefix then ?) hands keys back to the tab and keeps the
// panel; esc and q close it. In the pop-up they all close it.
func TestHelpActionInTheDockedPanel(t *testing.T) {
	offScreen(t, "the docked panel")
	for _, give := range [][]string{{"ctrl+shift+?"}, {"?"}, {"ctrl+b", "?"}} {
		h := start(t, testSettings(t), 120, 30, threeTabs)
		h.press("ctrl+shift+?", "d", "ctrl+shift+?")
		if h.m.mode != modeHelp || h.m.dock != "help" {
			t.Fatal("the docked panel isn't focused")
		}
		h.press(give...)
		if h.m.mode != modeTab || h.m.help == nil || h.m.dock != "help" {
			t.Fatalf("%v: mode %v, panel kept %v, docked %v; want keys back to the tab and the panel kept", give, h.m.mode, h.m.help != nil, h.m.dock == "help")
		}
		h.press("ctrl+shift+?", "d") // undock to the pop-up
		if h.m.mode != modeHelp || h.m.dock == "help" {
			t.Fatal("didn't undock")
		}
		h.press(give...)
		if h.m.help != nil || h.m.mode != modeTab {
			t.Fatalf("%v didn't close the pop-up", give)
		}
	}
	for _, close := range []string{"esc", "q"} {
		h := start(t, testSettings(t), 120, 30, threeTabs)
		h.press("ctrl+shift+?", "d", "ctrl+shift+?", close)
		if h.m.help != nil || h.m.dock == "help" || h.m.mode != modeTab {
			t.Fatalf("%q didn't close the docked panel", close)
		}
	}
}
