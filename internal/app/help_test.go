package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	inout "github.com/AaronMachin/inout"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

func TestHelpOpensAndCloses(t *testing.T) {
	for _, open := range [][]string{{"ctrl+shift+?"}, {"ctrl+shift+/"}, {"ctrl+b", "?"}, {"ctrl+alt+p", "h", "e", "l", "p", "enter"}} {
		h := start(t, testSettings(t), 120, 30, threeTabs)
		h.press(open...)
		if h.m.mode != modeHelp {
			t.Fatalf("%v didn't open help", open)
		}
		if p := h.plain(); !strings.Contains(p, " Help ") || !strings.Contains(p, "MOVING BETWEEN BLOCKS") || !strings.Contains(p, "Help  ") {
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
	if l := helpLine(t, h, "ctrl+n"); !strings.Contains(l, "new session (shell)") {
		t.Errorf("the page doesn't show new tab on ctrl+n: %q", l)
	}
	for _, want := range []string{"MOVING BETWEEN BLOCKS", "Copy mode and scrolling back", "Settings and state"} {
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

// helpLine is the help page's line whose keys start with lead.
func helpLine(t *testing.T, h *harness, lead string) string {
	t.Helper()
	plain := h.m.helpLines().plain
	for _, l := range plain {
		if strings.HasPrefix(strings.TrimSpace(l), lead+" ") {
			return l
		}
	}
	t.Fatalf("no line for %q in help:\n%s", lead, strings.Join(plain, "\n"))
	return ""
}

func TestHelpListsGoToNeedsYou(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"go-to-needs-you": "ctrl+shift+y"}
	h := start(t, s, 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	if l := helpLine(t, h, "ctrl+shift+y"); !strings.Contains(l, "what needs you") || strings.Contains(l, "ctrl+shift+g") {
		t.Errorf("what needs you doesn't show its new key: %q", l)
	}
	if l := helpLine(t, h, "ctrl+b g"); !strings.Contains(l, "Go to what needs me") {
		t.Errorf("what needs you doesn't show its prefix key: %q", l)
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
		if bottom := rows[y+ht-1]; !strings.Contains(bottom, "/ search · esc") {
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

// decisionsHelpKeymap is the default keymap with the decisions plugin's two
// keys: its overlay on a direct key and its big picture after the prefix.
func decisionsHelpKeymap(t *testing.T, s settings.Settings) (keys.Keymap, []protocol.PluginCommand) {
	t.Helper()
	cmds := []protocol.PluginCommand{
		{ID: "decisions.overlay", Title: "Decisions: overlay", Plugin: "decisions", PluginName: "Decisions"},
		{ID: "decisions.open", Title: "Decisions: open", Plugin: "decisions", PluginName: "Decisions"},
		{ID: "tally.reset", Title: "Tally: reset", Plugin: "tally", PluginName: "Tally"},
	}
	pk := []keys.PluginKey{
		{Key: "ctrl+shift+d", Command: "decisions.overlay", Label: "overlay"},
		{Key: "prefix D", Command: "decisions.open", Label: "open"},
		{Key: "prefix w", Command: "tally.reset", Label: "reset"},
	}
	return keys.Resolve(s).WithPlugins(pk,
		keys.PluginCommand{ID: "decisions.overlay", Label: "overlay", Plugin: "decisions"},
		keys.PluginCommand{ID: "decisions.open", Label: "open", Plugin: "decisions"},
		keys.PluginCommand{ID: "tally.reset", Label: "reset", Plugin: "tally"}), cmds
}

// helpGroups is the rows by heading, "" for any before the first.
func helpGroups(rows []helpRow) (order []string, by map[string][]helpRow) {
	by = map[string][]helpRow{}
	cur := ""
	for _, r := range rows {
		if r.Heading {
			cur = r.What
			order = append(order, cur)
			continue
		}
		by[cur] = append(by[cur], r)
	}
	return order, by
}

func TestHelpGroups(t *testing.T) {
	km, cmds := decisionsHelpKeymap(t, testSettings(t))
	order, by := helpGroups(helpKeyLines(km, cmds))
	want := []string{"MOVING BETWEEN BLOCKS", "HARNESSES", "IN COLUMNS 1 AND 2", "SESSIONS", "FLOATS", "EVERYTHING ELSE", "PLUGIN KEYS"}
	if !slices.Equal(order, want) {
		t.Fatalf("headings %v, want %v", order, want)
	}
	rows := map[string][]helpRow{
		"MOVING BETWEEN BLOCKS": {
			{Keys: "ctrl+shift+h j k l / arrows", What: "the block in that direction"},
			{Keys: "h j k l / arrows (in a list)", What: "the same, without ctrl+shift"},
			{Keys: "esc / q (in a list)", What: "back to the terminal"},
			{Keys: "ctrl+shift+b", What: "focus column 2"},
		},
		"HARNESSES": {
			{Keys: "ctrl+space", What: "main harness (again: back)"},
			{Keys: "ctrl+shift+s", What: "this project's harness"},
			{Keys: "ctrl+b space / ctrl+b S", What: "the same two"},
		},
		"IN COLUMNS 1 AND 2": {
			{Keys: "j k / arrows", What: "move (into the next block at the end)"},
			{Keys: "enter / click", What: "open"},
			{Keys: "enter / space / za", What: "fold a group"},
			{Keys: "1-9", What: "that project or session"},
			{Keys: "/", What: "search"},
			{Keys: "n", What: "new project"},
			{Keys: "m a x r", What: "move, archive, close, rename"},
			{Keys: "u", What: "restore (Archived)"},
			{Keys: "J K", What: "move a session"},
			{Keys: "o", What: "Claude's record"},
			{Keys: "tab / shift+tab", What: "links in the Session block"},
		},
		"SESSIONS": {
			{Keys: "ctrl+shift+n / p", What: "next / previous in this project"},
			{Keys: "ctrl+shift+g", What: "what needs you"},
			{Keys: "ctrl+t", What: "new session (shell)"},
			{Keys: "ctrl+b c", What: "new Claude session"},
			{Keys: "ctrl+shift+t", What: "reopen the last closed"},
			{Keys: "ctrl+alt+arrows", What: "move a session"},
		},
		"FLOATS": {
			{Keys: "ctrl+shift+d", What: "decisions overlay"},
			{Keys: "ctrl+b D", What: "decisions, big picture"},
			{Keys: `ctrl+\`, What: "floating space"},
			{Keys: "ctrl+shift+e / o", What: "notes / Claude's record"},
			{Keys: "ctrl+alt+p / ctrl+b :", What: "palette"},
			{Keys: "ctrl+shift+? / ctrl+b ?", What: "help"},
		},
		"PLUGIN KEYS": {{Keys: "ctrl+b w", What: "reset"}},
	}
	for heading, w := range rows {
		got := by[heading]
		if len(got) < len(w) || !slices.Equal(got[:len(w)], w) {
			t.Errorf("%s:\n got  %+v\n want %+v", heading, got, w)
		}
	}
	// What the headings above don't list is under EVERYTHING ELSE, which opens
	// with copy mode and the prefix.
	rest := by["EVERYTHING ELSE"]
	if len(rest) < 3 || rest[0] != (helpRow{Keys: "ctrl+x", What: "copy mode"}) || rest[1] != (helpRow{Keys: "ctrl+b", What: "prefix (ctrl+b twice sends it)"}) {
		t.Fatalf("EVERYTHING ELSE opens %+v", rest)
	}
	for _, k := range []string{"ctrl+b b", "ctrl+b t", "ctrl+b H", "ctrl+b ,"} {
		if !slices.ContainsFunc(rest, func(r helpRow) bool { return r.Keys == k }) {
			t.Errorf("EVERYTHING ELSE lacks %s: %+v", k, rest)
		}
	}
	// No plugin keys, no heading.
	order, _ = helpGroups(helpKeyLines(keys.Resolve(testSettings(t)), nil))
	if slices.Contains(order, "PLUGIN KEYS") {
		t.Error("PLUGIN KEYS with no plugin keys")
	}
}

func TestHelpCoversEveryAction(t *testing.T) {
	km, cmds := decisionsHelpKeymap(t, testSettings(t))
	rows := helpKeyLines(km, cmds)
	// shown reports whether a row shows k: written whole, or as its name
	// after modifiers an earlier key in the row has ("ctrl+shift+n / p").
	shown := func(k string) bool {
		i := strings.LastIndex(k, "+")
		for _, r := range rows {
			if strings.Contains(r.Keys, k) {
				return true
			}
			if i > 0 && strings.Contains(r.Keys, k[:i+1]) {
				words := strings.Fields(strings.ReplaceAll(r.Keys, " / ", " "))
				arrow := slices.Contains([]string{"up", "down", "left", "right"}, k[i+1:]) && slices.Contains(words, "arrows") || strings.HasSuffix(r.Keys, k[:i+1]+"arrows")
				if slices.Contains(words, k[i+1:]) || arrow {
					return true
				}
			}
		}
		return false
	}
	for _, a := range keys.All() {
		if a.TabNumber() > 0 {
			continue
		}
		for _, k := range []string{km.DirectKey(a), km.PrefixKeyFor(a)} {
			if k != "" && !shown(k) {
				t.Errorf("%s: help doesn't show %q", a, k)
			}
		}
	}
}

func TestHelpRemapped(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"palette": "ctrl+alt+o", "notes": ""}
	km, cmds := decisionsHelpKeymap(t, s)
	_, by := helpGroups(helpKeyLines(km, cmds))
	if !slices.Contains(by["FLOATS"], helpRow{Keys: "ctrl+alt+o / ctrl+b :", What: "palette"}) {
		t.Errorf("palette isn't on ctrl+alt+o: %+v", by["FLOATS"])
	}
	if !slices.Contains(by["FLOATS"], helpRow{Keys: "ctrl+shift+o", What: "Claude's record"}) {
		t.Errorf("unbinding notes didn't leave only the record: %+v", by["FLOATS"])
	}
	for _, r := range by["FLOATS"] {
		if strings.Contains(r.Keys, "ctrl+shift+e") || strings.Contains(r.Keys, "ctrl+alt+p") {
			t.Errorf("an old key shows: %+v", r)
		}
	}
	// A direct key remapped moves the row's key; an unbound one drops the row.
	s.Keys = map[string]string{"new-tab": "ctrl+n", "reopen-tab": "", "focus-list": ""}
	_, by = helpGroups(helpKeyLines(keys.Resolve(s), nil))
	if !slices.Contains(by["SESSIONS"], helpRow{Keys: "ctrl+n", What: "new session (shell)"}) {
		t.Errorf("new tab isn't on ctrl+n: %+v", by["SESSIONS"])
	}
	for _, r := range by["SESSIONS"] {
		if r.What == "reopen the last closed" {
			t.Errorf("reopen shows with no key: %+v", r)
		}
	}
	for _, r := range by["MOVING BETWEEN BLOCKS"] {
		if r.What == "focus column 2" {
			t.Errorf("focus column 2 shows with no direct key: %+v", r)
		}
	}
}

func TestHelpThenReadme(t *testing.T) {
	h := start(t, testSettings(t), 120, 60, threeTabs)
	h.press("ctrl+shift+?")
	plain := h.m.helpLines().plain
	at := slices.IndexFunc(plain, func(l string) bool { return strings.TrimSpace(l) == "…then the README" })
	if at < 0 {
		t.Fatalf("no …then the README line:\n%s", strings.Join(plain, "\n"))
	}
	var first string
	for _, l := range strings.Split(inout.Readme, "\n") {
		if name, ok := strings.CutPrefix(l, "## "); ok && !helpSkips[name] {
			first = name
			break
		}
	}
	next := slices.IndexFunc(plain[at+1:], func(l string) bool { return strings.TrimSpace(l) != "" })
	if next < 0 || strings.TrimSpace(plain[at+1+next]) != first {
		t.Errorf("after the README line comes %q, want %q", plain[at+1+next], first)
	}
	if bottom := strings.Split(h.plain(), "\n"); strings.Contains(strings.Join(bottom, "\n"), "d dock") {
		t.Error("the stale d dock footer is back")
	}
}
