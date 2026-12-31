package app

import (
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// shellBarRow is the bottom bar as drawn, plain.
func shellBarRow(h *harness) string {
	rows := strings.Split(h.plain(), "\n")
	return rows[h.m.shellLayout().Bar.Y]
}

// shellBarText is the part of the bottom bar under the columns: the bar's own
// row, without the terminal's border beside it.
func shellBarText(h *harness) string {
	bar := h.m.shellLayout().Bar
	return ansi.Cut(shellBarRow(h), bar.X, bar.X+bar.W)
}

// shellWindow is a 200×50 window on beta two, in project Beta, so column
// 2 lists the project's sessions and the Session block has one open.
func shellWindow(t *testing.T) *harness {
	t.Helper()
	return listWindow(t, "b2")
}

func TestBarHintsFollowFocus(t *testing.T) {
	h := shellWindow(t)
	const back = " · esc back to session"
	const list = "j/k move · h/l block · ⏎ open · esc back"
	for _, c := range []struct {
		focus BlockID
		want  string
	}{
		{BlockTerminal, "^b more keys · ^⌥p palette · ^⇧? help"},
		{BlockEverything, "⏎ open · j/k move" + back},
		{BlockProjects, "⏎ open · n new project · j/k move" + back},
		{BlockList, "⏎ open · o record · space peek · x close · r rename · m to project · j/k move · esc back"},
		{BlockSession, "⏎ open · o record · d what it decides · x close · k back to list · esc back to session"},
	} {
		h.m.Focus(c.focus)
		if h.m.FocusedBlock() != c.focus {
			t.Fatalf("focus didn't go to %d", c.focus)
		}
		if got := shellBarText(h); !strings.HasPrefix(got, c.want) {
			t.Errorf("focus %d: the bar is %q, want it to start %q", c.focus, got, c.want)
		}
	}
	// A block's own hints are what the bar draws.
	h.m.shell.stand = map[BlockID]Block{BlockList: &hintBlock{hints: []Hint{{Key: "x", Label: "close"}, {Key: "o", Label: "record"}}}}
	h.m.Focus(BlockList)
	if got := shellBarText(h); !strings.HasPrefix(got, "x close · o record") {
		t.Errorf("the bar doesn't draw the focused block's hints: %q", got)
	}
}

// hintBlock is an empty block with hints of its own.
type hintBlock struct {
	emptyBlock
	hints []Hint
}

func (*hintBlock) Title(m *Model) (left, right string) { return "HINTS", "" }
func (*hintBlock) Rows(m *Model, w, avail int) int     { return 0 }
func (b *hintBlock) Hints(m *Model) []Hint             { return b.hints }

// withBadges gives the open tab (b2) strip decorations and the window
// topbar decorations from two plugins, the decisions plugin's among them.
func withBadges(h *harness) {
	h.t.Helper()
	tabs := slices.Clone(listTabs)
	for i := range tabs {
		if tabs[i].ID == "b2" {
			tabs[i].Decorations = []protocol.Decoration{
				{Plugin: "tally", Slot: "strip", Text: "4 turns", Style: "muted"},
				{Plugin: "tally", Slot: "tab.badge", Text: "#4", Style: "muted"},
				{Plugin: "decisions", Slot: "tab.badge", Text: "◆ 2", Style: "needs-you"},
			}
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pb",
		Topbar: []protocol.Decoration{
			{Plugin: "decisions", Slot: "topbar", Text: "◆3 ◇2", Style: "needs-you"},
			{Plugin: "weather", Slot: "topbar", Text: "rain 3pm", Style: "accent"},
		}})
}

func TestBarShowsPluginBadgesNotDecisionsTopbar(t *testing.T) {
	h := shellWindow(t)
	withBadges(h)
	got := shellBarText(h)
	if !strings.HasPrefix(got, "^b more keys · ^⌥p palette · ^⇧? help") {
		t.Errorf("the hints don't lead the bar: %q", got)
	}
	if !strings.Contains(got, "4 turns · rain 3pm  ● 1 needs you") {
		t.Errorf("the plugin badges aren't at the bar's right, before the counts: %q", got)
	}
	if strings.Contains(got, "◆3") {
		t.Errorf("the decisions plugin's topbar text is in the bar: %q", got)
	}
	if strings.Contains(got, "#4") {
		t.Errorf("a tab badge is in the bar: %q", got)
	}
	x, y := at(t, h, "rain 3pm")
	wantCell(t, screenOfView(h), "the weather badge", x, y, theme.Default().Accent, nil)

	// With no room for all of them, the hints keep theirs and the badges
	// go from the left: the rightmost stays.
	hints := "^b more keys · ^⌥p palette · ^⇧? help"
	// The notice and its two spaces, the hints, two spaces, then 10 columns
	// for the badges: rain 3pm fits, 4 turns · rain 3pm doesn't.
	count := "● 1 needs you ^⇧g go to it  ◆ 3"
	const before = "  ● 1 needs you"
	room := 200 - ansi.StringWidth(hints) - 2 - 2 - 2 - ansi.StringWidth(count)
	h.m.notice = strings.Repeat("n", room-10)
	got = shellBarText(h)
	if !strings.Contains(got, "^b more keys · ^⌥p palette · ^⇧? help") {
		t.Errorf("the hints lost their room to the badges: %q", got)
	}
	if !strings.Contains(got, "rain 3pm"+before) || strings.Contains(got, "4 turns") {
		t.Errorf("the badges weren't cut from the left: %q", got)
	}
	if w := ansi.StringWidth(got); w != 200 {
		t.Errorf("the bar is %d wide, want 200", w)
	}
	// Five columns: the last badge goes whole, and InOut's counts stay.
	h.m.notice = strings.Repeat("n", room-5)
	if got := shellBarText(h); strings.Contains(got, "3pm") || strings.Contains(got, "…") || !strings.Contains(got, count) {
		t.Errorf("a plugin's text was cut, or the counts went: %q", got)
	}
}

// The bar keeps the count of what waits on A at every width, with the
// columns showing as well as hidden.
func TestBarWaitingCountAtEveryWidth(t *testing.T) {
	h := shellWindow(t)
	if got := shellBarRow(h); !strings.Contains(got, "● 1 needs you") {
		t.Errorf("the bar has no waiting count with the columns showing: %q", got)
	}
	h.press("ctrl+b", "z")
	if got := shellBarRow(h); !strings.Contains(got, "● 1 needs you") {
		t.Errorf("zoomed, the bar lost the waiting count: %q", got)
	}
}

func TestPluginTopbarReadsDecisions(t *testing.T) {
	h := shellWindow(t)
	if got := h.m.PluginTopbar("decisions"); got != "" {
		t.Errorf("PluginTopbar with none is %q", got)
	}
	withBadges(h)
	if got := h.m.PluginTopbar("decisions"); got != "◆3 ◇2" {
		t.Errorf("PluginTopbar(decisions) is %q, want ◆3 ◇2", got)
	}
	if got := h.m.PluginTopbar("weather"); got != "rain 3pm" {
		t.Errorf("PluginTopbar(weather) is %q", got)
	}
	if got := h.m.PluginTopbar("tally"); got != "" {
		t.Errorf("PluginTopbar(tally) is %q: its only decorations are a tab's", got)
	}
}

func TestTabBadges(t *testing.T) {
	h := shellWindow(t)
	withBadges(h)
	got := h.m.TabBadges("b2")
	if len(got) != 2 || got[0].Text != "#4" || got[1].Text != "◆ 2" {
		t.Errorf("TabBadges(b2) is %+v, want #4 then ◆ 2", got)
	}
	for _, d := range got {
		if d.Slot != "tab.badge" {
			t.Errorf("TabBadges gave a %s decoration", d.Slot)
		}
	}
	// Another project's tab is read the same.
	if got := h.m.TabBadges("a1"); len(got) != 0 {
		t.Errorf("TabBadges(a1) is %+v, want none", got)
	}
	if got := h.m.TabBadges("nope"); got != nil {
		t.Errorf("TabBadges of no tab is %+v", got)
	}
}

func TestSetColumn1SwapsProjectsKeepsEverything(t *testing.T) {
	h := shellWindow(t)
	h.m.Focus(BlockEverything)
	swap := &hintBlock{hints: []Hint{{Key: "q", Label: "query"}}}
	h.m.SetColumn1(swap)
	view := h.plain()
	if !strings.Contains(view, "EVERYTHING") {
		t.Errorf("Everything went with column 1 swapped:\n%s", view)
	}
	if strings.Contains(view, "PROJECTS") || !strings.Contains(view, "HINTS") {
		t.Errorf("the swapped block didn't take Projects' place:\n%s", view)
	}
	if got := h.m.FocusedBlock(); got != BlockProjects {
		t.Errorf("focus on Everything didn't move to the swapped block: %d", got)
	}
	if got := shellBarText(h); !strings.HasPrefix(got, "q query") {
		t.Errorf("the bar doesn't show the swapped block's hints: %q", got)
	}
	if h.m.focusable(BlockEverything) {
		t.Error("Everything takes focus with column 1 swapped")
	}
	h.m.Focus(BlockTerminal)
	h.press("ctrl+shift+h") // to the list
	h.press("ctrl+shift+h") // to column 1
	h.press("ctrl+shift+k")
	if got := h.m.FocusedBlock(); got != BlockProjects {
		t.Errorf("up from the swapped block went to %d", got)
	}
	// It's drawn where Projects was, with the shell's blue border.
	r, ok := h.m.blockRect(BlockProjects)
	if !ok {
		t.Fatal("the swapped block isn't drawn")
	}
	wantCell(t, screenOfView(h), "the swapped block's corner", r.X, r.Y, focusBorder, nil)

	h.m.SetColumn1(nil)
	view = h.plain()
	if !strings.Contains(view, "PROJECTS") || strings.Contains(view, "HINTS") {
		t.Errorf("nil didn't put Projects back:\n%s", view)
	}
	if !h.m.focusable(BlockEverything) {
		t.Error("Everything can't take focus once column 1 is back")
	}
}

// The frame at 200×50 with focus on each block, and at 140×40, the
// narrowest window that shows both columns.
func TestShellFocusGoldens(t *testing.T) {
	for _, c := range []struct {
		name  string
		focus BlockID
	}{
		{"shell-focus-everything", BlockEverything},
		{"shell-focus-projects", BlockProjects},
		{"shell-focus-list", BlockList},
		{"shell-focus-session", BlockSession},
		{"shell-focus-terminal", BlockTerminal},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := shellWindow(t)
			h.m.Focus(c.focus)
			if h.m.FocusedBlock() != c.focus {
				t.Fatalf("focus didn't go to %d", c.focus)
			}
			golden(t, h, c.name)
			// The goldens are plain text, so the blue border is checked by
			// colour: on the focused block's top-left corner, on no other.
			buf := screenOfView(h)
			for _, id := range []BlockID{BlockEverything, BlockProjects, BlockList, BlockSession, BlockTerminal} {
				r := h.m.shellLayout().Term
				if id != BlockTerminal {
					r, _ = h.m.blockRect(id)
				}
				blue := sameColour(buf.CellAt(r.X, r.Y).Style.Fg, focusBorder)
				if blue != (id == c.focus) {
					t.Errorf("block %d's border blue: %v, with focus on %d", id, blue, c.focus)
				}
			}
			if got := strings.Contains(h.plain(), "keys go to the program"); got != (c.focus == BlockTerminal) {
				t.Errorf("the terminal says keys go to it: %v, with focus %d", got, c.focus)
			}
		})
	}
	t.Run("shell-140x40", func(t *testing.T) {
		h := shellWindow(t)
		h.update(tea.WindowSizeMsg{Width: 140, Height: 40})
		golden(t, h, "shell-140x40")
	})
}

// The bottom bar alone, with the list focused and with the terminal.
func TestBarHintsGoldens(t *testing.T) {
	for _, c := range []struct {
		name  string
		focus BlockID
	}{{"bar-hints-list", BlockList}, {"bar-hints-terminal", BlockTerminal}} {
		t.Run(c.name, func(t *testing.T) {
			h := shellWindow(t)
			withBadges(h)
			h.m.Focus(c.focus)
			barGolden(t, h, c.name)
		})
	}
}

// barGolden compares the bottom bar's row, under the columns, with
// testdata/<name>.golden, or writes it with -update.
func barGolden(t *testing.T, h *harness, name string) {
	t.Helper()
	got := shellBarText(h) + "\n"
	path := "testdata/" + name + ".golden"
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to write it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from the golden bar:\n--- got\n%s--- want\n%s", name, got, want)
	}
}

// A left press on a plugin's topbar badge in the bottom bar runs its
// command, and focus stays where it was;
// a strip badge has no command and does nothing.
func TestClickTopbarBadgeRunsCommand(t *testing.T) {
	h := shellWindow(t)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withStrip(), Projects: listProjects, Project: "pb",
		Topbar: []protocol.Decoration{{Plugin: "weather", Slot: "topbar", Text: "rain 3pm", Style: "accent", Command: "weather.open"}}})
	h.m.pluginsInfo(&protocol.PluginsInfo{Commands: []protocol.PluginCommand{{ID: "weather.open", Title: "Weather: open", Plugin: "weather", PluginName: "Weather"}}})
	h.m.Focus(BlockEverything) // its few hints leave room for both badges
	h.srv.take()
	bar := h.m.shellLayout().Bar

	x, _ := at(t, h, "4 turns")
	h.clicked(x, bar.Y)
	if cmds := commands(h); len(cmds) != 0 {
		t.Errorf("a click on a strip badge sent %+v", cmds)
	}
	x, _ = at(t, h, "rain 3pm")
	for _, cx := range []int{x, x + len("rain 3pm") - 1} {
		h.clicked(cx, bar.Y)
		if cmds := commands(h); len(cmds) != 1 || cmds[0].Name != "weather.open" {
			t.Errorf("a click at %d on the topbar badge sent %+v", cx, cmds)
		}
	}
	// The separator between the two badges is no badge's.
	h.clicked(x-2, bar.Y)
	if cmds := commands(h); len(cmds) != 0 {
		t.Errorf("a click on the separator sent %+v", cmds)
	}
	if got := h.m.FocusedBlock(); got != BlockEverything {
		t.Errorf("a click on a badge moved focus to %d", got)
	}

	// A badge with no command does nothing.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withStrip(), Projects: listProjects, Project: "pb",
		Topbar: []protocol.Decoration{{Plugin: "weather", Slot: "topbar", Text: "rain 3pm", Style: "accent"}}})
	h.clicked(x, bar.Y)
	if cmds := commands(h); len(cmds) != 0 {
		t.Errorf("a badge with no command sent %+v", cmds)
	}
}

// withStrip is listTabs with a tally strip decoration on beta two.
func withStrip() []protocol.TabInfo {
	tabs := slices.Clone(listTabs)
	for i := range tabs {
		if tabs[i].ID == "b2" {
			tabs[i].Decorations = []protocol.Decoration{{Plugin: "tally", Slot: "strip", Text: "4 turns", Style: "muted"}}
		}
	}
	return tabs
}

// Whatever a plugin sends for the bar is one line, with no escape codes, and
// no wider than a badge.
func TestBarPluginTextIsCutAndOneLine(t *testing.T) {
	h := shellWindow(t)
	for _, text := range []string{strings.Repeat("🎉", 5000), "ab\ncd\x1b[31mefghijkl", "a\x1b]0;x\x07b", strings.Repeat("x", 10<<10)} {
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: "pb",
			Topbar: []protocol.Decoration{{Plugin: "p", Slot: "topbar", Text: text, Style: "muted"}}})
		lines := strings.Split(h.plain(), "\n")
		if len(lines) != 50 || ansi.StringWidth(lines[49]) != 200 {
			t.Fatalf("%.20q: %d rows, the last %d columns", text, len(lines), ansi.StringWidth(lines[len(lines)-1]))
		}
		if b := h.m.barBadges(); len(b) != 1 || ansi.StringWidth(b[0].text) > barBadgeWidth {
			t.Fatalf("%.20q: badges %q", text, b)
		}
	}
}

func TestAppNameShowsAtTheStripsRightEndOnlyWhenItFits(t *testing.T) {
	for _, tc := range []struct {
		w    int
		want bool
	}{{120, true}, {94, true}, {80, false}, {56, false}, {40, false}} {
		h := start(t, testSettings(t), tc.w, 30, lookTabs)
		h.press("ctrl+alt+p")
		if !h.m.paletteUp() {
			t.Fatalf("mode %v, want the palette", h.m.mode)
		}
		lines := strings.Split(h.plain(), "\n")
		last := lines[len(lines)-1]
		if got := strings.Contains(last, "InOut Term"); got != tc.want {
			t.Errorf("width %d: app name shown %v, want %v: %q", tc.w, got, tc.want, last)
		}
		if tc.want && !strings.HasSuffix(last, "InOut Term") {
			t.Errorf("width %d: the app name isn't at the right end: %q", tc.w, last)
		}
		if !strings.HasPrefix(last, "⏎ go · tab next group") || strings.Contains(last, "…") && !tc.want && tc.w >= 50 {
			t.Errorf("width %d: the strip's own keys were cut: %q", tc.w, last)
		}
	}
}

func TestAppNameIsLeftOutWhenTheKeysFillTheStrip(t *testing.T) {
	h := lookHarness(t)
	h.m.notice = strings.Repeat("a notice that fills the bar ", 4)
	lines := strings.Split(h.plain(), "\n")
	if strings.Contains(lines[len(lines)-1], "InOut Term") {
		t.Errorf("the app name was squeezed in beside a full strip: %q", lines[len(lines)-1])
	}
}

// A tab a plugin has set attention on waits on A like one that asked: the bar
// counts it and ctrl+shift+g goes to it.
func TestPluginAttentionCountsAsWaiting(t *testing.T) {
	h := shellWindow(t)
	before := h.m.waiting()
	tabs := slices.Clone(h.m.allTabs)
	for i := range tabs {
		if tabs[i].State != "needs_you" && tabs[i].Look == "" && len(tabs[i].Attention) == 0 {
			tabs[i].Attention = []protocol.Attention{{Source: "decisions", Text: "blocked on d12"}}
			h.m.allTabs = tabs
			if got := h.m.waiting(); got != before+1 {
				t.Fatalf("waiting is %d, want %d", got, before+1)
			}
			if !slices.Contains(h.m.waitingOrder(), tabs[i].ID) {
				t.Fatalf("ctrl+shift+g's order %v lacks %s", h.m.waitingOrder(), tabs[i].ID)
			}
			return
		}
	}
	t.Fatal("no tab to set attention on")
}
