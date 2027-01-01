package app

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	inout "github.com/AaronMachin/inout"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/wheelstep"
)

func TestHelpOpensAndCloses(t *testing.T) {
	for _, open := range [][]string{{"ctrl+shift+?"}, {"ctrl+shift+/"}, {"ctrl+b", "?"}, {"ctrl+alt+p", "h", "e", "l", "p", "enter"}} {
		h := start(t, testSettings(t), 120, 30, threeTabs)
		h.press(open...)
		if !h.m.helpUp() {
			t.Fatalf("%v didn't open help", open)
		}
		if p := h.plain(); !strings.Contains(p, "HELP · every key") || !strings.Contains(p, "MOVING BETWEEN AREAS") || !strings.Contains(p, "j/k scroll") {
			t.Fatalf("%v: no help page:\n%s", open, p)
		}
		for _, close := range []string{"esc", "q", "?"} {
			h.press(close)
			if h.m.OpenFloatNow() != nil || h.m.help != nil {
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
	if l := helpLine(t, h, "ctrl+n"); !strings.Contains(l, "new shell") {
		t.Errorf("the page doesn't show new tab on ctrl+n: %q", l)
	}
	for _, want := range []string{"MOVING BETWEEN AREAS", "Copy mode and scrolling back", "Settings and state"} {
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
	x, y, _, _ := h.m.paletteRect()
	h.update(tea.MouseWheelMsg{X: x + 5, Y: y + 5, Button: tea.MouseWheelUp})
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
	if !h.m.helpUp() {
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
	if !strings.Contains(plain, "^b more keys") {
		t.Fatalf("strip lacks the prefix hint: %q", plain)
	}
	h.press("ctrl+b")
	plain = h.plain()
	if plain = plain[strings.LastIndex(plain, "\n")+1:]; !strings.HasPrefix(plain, "prefix › waiting for a key") {
		t.Fatalf("strip doesn't say the prefix waits: %q", plain)
	}
	for k, want := range map[string]string{"ctrl+shift+n/p": "^⇧n/p", "ctrl+alt+p": "^⌥p", `ctrl+\`: `^\`, "f1": "f1", "super+k": "⌘k", "ctrl+shift+super+n": "^⇧⌘n", "hyper+k": "hyper+k"} {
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
	if l := helpLine(t, h, "g"); !strings.Contains(l, "needs you") {
		t.Errorf("what needs you doesn't show its prefix key: %q", l)
	}
	// Joined with spaces, as the guide's paragraphs are wrapped to the width.
	page := strings.Join(strings.Fields(strings.Join(h.m.helpLines().plain, " ")), " ")
	for _, want := range []string{"Claude in a tab", "ctrl+shift+g", "Commands for Claude", "inout setup", "goes to the toast's session",
		"other than the one you're on", "editorMode"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	// The Install and Keys sections the page leaves out.
	readme := strings.Join(strings.Fields(inout.Guide), " ")
	for _, want := range []string{"only when its session id is known", "the floats' shells included", "| `g` | Go to what needs you |"} {
		if !strings.Contains(readme, want) {
			t.Errorf("the guide lacks %q", want)
		}
	}
}

func TestHelpOpensFromPrefixAndPalette(t *testing.T) {
	for _, open := range [][]string{{"ctrl+b", "?"}, {"ctrl+alt+p", "h", "e", "l", "p", "enter"}} {
		h := start(t, testSettings(t), 120, 30, threeTabs)
		h.press(open...)
		if !h.m.helpUp() {
			t.Fatalf("%v didn't open the help pop-up", open)
		}
		if !h.m.OpenFloatNow().Dims() {
			t.Errorf("%v: the screen isn't dimmed behind the pop-up", open)
		}
		x, y, w, ht := h.m.paletteRect()
		rows := strings.Split(h.plain(), "\n")
		if top := rows[y+1]; !strings.Contains(top, "HELP · every key") || ansi.StringWidth(ansi.Cut(top, x, x+w)) != w {
			t.Errorf("%v: no help box at the palette's place: %q", open, top)
		}
		if bottom := ansi.Cut(rows[y+ht-1], x, x+w); !strings.HasPrefix(bottom, "╰") || !strings.HasSuffix(bottom, "╯") {
			t.Errorf("%v: bottom edge %q", open, bottom)
		}
		if !strings.Contains(rows[0], "zsh") {
			t.Errorf("%v: the columns don't show under the pop-up: %q", open, rows[0])
		}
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
	h.press("/", "p", "r", "e", "v", "-", "t", "a", "b", "enter")
	first := p.hit
	if first < 0 || !strings.Contains(p.from(first), "prev-tab") {
		t.Fatalf("/prev-tab: hit %d", first)
	}
	h.press("n")
	if p.hit == first && strings.Count(strings.Join(p.plain, "\n"), "prev-tab") > 1 {
		t.Fatal("n stayed put")
	}
	if !h.m.helpUp() {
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

// A name that wrapping broke at its hyphen is found all the same, on the line it
// starts on.
func TestHelpFindsANameBrokenOverTwoLines(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	p := h.m.helpLines()
	p.plain = []string{"keys", "next-tab, prev-  ", " tab, next-place", "tab"}
	p.query, p.top, p.hit = "prev-tab", 0, -1
	h.m.helpFind(true)
	if p.hit != 1 {
		t.Errorf("prev-tab: hit %d, want 1", p.hit)
	}
	p.query, p.hit = "tab, next-place", -1
	h.m.helpFind(true)
	if p.hit != 2 {
		t.Errorf("what follows it: hit %d, want 2", p.hit)
	}
}

func TestMotionEasesHelpIn(t *testing.T) {
	h, now := motionHarness(t, "on")
	h.press("ctrl+shift+?")
	early := content(h)
	*now = motionNow.Add(200 * time.Millisecond)
	if content(h) == early {
		t.Error("the help pop-up showed at its full size at once")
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
		{Key: "prefix 0", Command: "tally.reset", Label: "reset"},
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
	order, by := helpGroups(helpKeyLines(km, cmds, true))
	want := []string{"MOVING BETWEEN AREAS", "HARNESSES (THE CLAUDES THAT LOOK AFTER PROJECTS)", "IN THE PROJECTS AND SESSIONS LISTS", "SESSIONS", "IN A SPLIT", "SIDE VIEW", "FLOATS (WHAT OPENS OVER THE REST)", "COPY MODE AND SCROLLING BACK", "EVERYTHING ELSE", "PLUGIN KEYS",
		"AFTER ctrl+b · GLOBAL", "AFTER ctrl+b · PROJECT", "AFTER ctrl+b · SESSION", "AFTER ctrl+b · VIEW", "AFTER ctrl+b · SPLIT", "AFTER ctrl+b · PLUGINS"}
	if !slices.Equal(order, want) {
		t.Fatalf("headings %v, want %v", order, want)
	}
	rows := map[string][]helpRow{
		"IN A SPLIT": {
			{Keys: "ctrl+alt+h j k l", What: "move the pane's edge (hold it)"},
			{Keys: "drag an edge", What: "the same with the mouse"},
			{Keys: "ctrl+alt+f", What: "show only this pane, or all"},
		},
		"MOVING BETWEEN AREAS": {
			{Keys: "ctrl+shift+h j k l / arrows", What: "the area in that direction"},
			{Keys: "h j k l / arrows (in a list)", What: "the same, from inside a list"},
			{Keys: "esc / q (in a list)", What: "back to the session"},
			{Keys: "ctrl+shift+b", What: "the sessions list, or the projects when they're hidden"},
		},
		"HARNESSES (THE CLAUDES THAT LOOK AFTER PROJECTS)": {
			{Keys: "ctrl+shift+space", What: "main harness (again: back)"},
			{Keys: "ctrl+shift+s", What: "this project's harness (again: back)"},
			{Keys: "ctrl+shift+e", What: "its notes (again: back)"},
			{Keys: "ctrl+b f", What: "its forum (again: back)"},
			{Keys: "ctrl+b B", What: "its board (again: back)"},
		},
		"IN THE PROJECTS AND SESSIONS LISTS": {
			{Keys: "j k / arrows", What: "move (into the next area at the end)"},
			{Keys: "enter / click", What: "open"},
			{Keys: "space / za", What: "fold a repo or group, or peek at a session"},
			{Keys: "1-9", What: "go to the row with that number"},
			{Keys: "pick a project", What: "your keys go to what it opens"},
			{Keys: "/", What: "search"},
			{Keys: "n", What: "new project (projects list)"},
			{Keys: ".", What: "the project's settings"},
			{Keys: "r", What: "rename"},
			{Keys: "x", What: "close the session (from projects, the open one)"},
			{Keys: "m", What: "move it to another project (the same)"},
			{Keys: "J K", What: "move it down or up the list"},
			{Keys: "a", What: "archive the project"},
			{Keys: "u", What: "restore a project, in Archived"},
			{Keys: "o", What: "Claude's record (sessions list)"},
			{Keys: "tab / shift+tab", What: "links, once Claude's record is open"},
		},
		"SESSIONS": {
			{Keys: "ctrl+shift+n / p", What: "next / previous in the sessions list"},
			{Keys: "cmd+ctrl+shift+n / p", What: "next / previous in the projects list"},
			{Keys: "ctrl+shift+g", What: "go to what needs you"},
			{Keys: "ctrl+t", What: "new shell in this project"},
			{Keys: "ctrl+shift+t", What: "reopen the last closed tab"},
			{Keys: "ctrl+alt+arrows", What: "move a session"},
		},
		"SIDE VIEW": {
			{Keys: "ctrl+b v", What: "go to it, and back to the session"},
			{Keys: "j k / arrows", What: "scroll"},
			{Keys: "h l / arrows", What: "sideways, when it's cut off"},
			{Keys: "z", What: "bigger, and back"},
			{Keys: "x", What: "close (asks first)"},
			{Keys: "esc / q", What: "back to the session"},
		},
		"FLOATS (WHAT OPENS OVER THE REST)": {
			{Keys: "ctrl+shift+d", What: "this session's decisions"},
			{Keys: "ctrl+b D", What: "all decisions"},
			{Keys: `ctrl+\`, What: "project float: its harness, notes, forum and shells"},
			{Keys: "ctrl+|", What: "global float: main harness, notifications, Settings and shells"},
			{Keys: "ctrl+shift+o", What: "Claude's record"},
			{Keys: "ctrl+alt+p / cmd+k", What: "palette, which has every action"},
			{Keys: "ctrl+shift+?", What: "help"},
		},
		"PLUGIN KEYS": {{Keys: "ctrl+b 0", What: "reset"}},
		"AFTER ctrl+b · PROJECT": {
			{Keys: "S", What: keys.Harness.Label()},
			{Keys: "e", What: keys.Notes.Label()},
			{Keys: "f", What: keys.Forum.Label()},
			{Keys: "B", What: keys.Board.Label()},
			{Keys: "V", What: keys.Changes.Label()},
			{Keys: ".", What: keys.ProjectSettings.Label()},
			{Keys: `\`, What: keys.Float.Label()},
		},
		"AFTER ctrl+b · VIEW": {
			{Keys: "b", What: keys.FocusList.Label()},
			{Keys: "arrows", What: "go to an area"},
			{Keys: "[", What: keys.CopyMode.Label()},
			{Keys: "h", What: keys.Grab.Label()},
			{Keys: "q", What: keys.CopyMenu.Label()},
			{Keys: "z", What: keys.Zoom.Label()},
			{Keys: "v", What: keys.SideView.Label()},
			{Keys: "]", What: keys.Rewind.Label()},
		},
		"AFTER ctrl+b · PLUGINS": {{Keys: "D", What: "open"}, {Keys: "0", What: "reset"}},
	}
	for heading, w := range rows {
		got := by[heading]
		if len(got) < len(w) || !slices.Equal(got[:len(w)], w) {
			t.Errorf("%s:\n got  %+v\n want %+v", heading, got, w)
		}
	}
	// What the headings above don't list is under EVERYTHING ELSE, which opens
	// with the prefix.
	rest := by["EVERYTHING ELSE"]
	if len(rest) < 2 || rest[0] != (helpRow{Keys: "ctrl+b", What: "then one of the keys below (twice sends ctrl+b itself)"}) {
		t.Fatalf("EVERYTHING ELSE opens %+v", rest)
	}
	// So are the spare ways to press a key the headings have.
	for _, w := range []helpRow{{Keys: `ctrl+shift+\ / |`, What: "Global float"}, {Keys: "ctrl+? / ctrl+shift+/", What: "Help"},
		{Keys: "ctrl+shift+, / ctrl+<", What: "Settings"}} {
		if !slices.Contains(rest, w) {
			t.Errorf("EVERYTHING ELSE lacks %+v: %+v", w, rest)
		}
	}
	// No plugin keys, no heading.
	order, _ = helpGroups(helpKeyLines(keys.Resolve(testSettings(t)), nil, true))
	if slices.Contains(order, "PLUGIN KEYS") || slices.Contains(order, "AFTER ctrl+b · PLUGINS") {
		t.Errorf("a heading for plugins' keys with no plugin keys: %v", order)
	}
}

func TestHelpRemapped(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"palette": "ctrl+alt+o", "notes": ""}
	km, cmds := decisionsHelpKeymap(t, s)
	_, by := helpGroups(helpKeyLines(km, cmds, true))
	if !slices.Contains(by["FLOATS (WHAT OPENS OVER THE REST)"], helpRow{Keys: "ctrl+alt+o", What: "palette, which has every action"}) {
		t.Errorf("palette isn't on ctrl+alt+o: %+v", by["FLOATS (WHAT OPENS OVER THE REST)"])
	}
	if !slices.Contains(by["FLOATS (WHAT OPENS OVER THE REST)"], helpRow{Keys: "ctrl+shift+o", What: "Claude's record"}) {
		t.Errorf("unbinding notes didn't leave only the record: %+v", by["FLOATS (WHAT OPENS OVER THE REST)"])
	}
	for _, r := range by["FLOATS (WHAT OPENS OVER THE REST)"] {
		if strings.Contains(r.Keys, "ctrl+shift+e") || strings.Contains(r.Keys, "ctrl+alt+p") {
			t.Errorf("an old key shows: %+v", r)
		}
	}
	// A direct key remapped moves the row's key; an unbound one drops the row.
	s.Keys = map[string]string{"new-tab": "ctrl+n", "reopen-tab": "", "focus-list": ""}
	_, by = helpGroups(helpKeyLines(keys.Resolve(s), nil, true))
	if !slices.Contains(by["SESSIONS"], helpRow{Keys: "ctrl+n", What: "new shell in this project"}) {
		t.Errorf("new tab isn't on ctrl+n: %+v", by["SESSIONS"])
	}
	for _, r := range by["SESSIONS"] {
		if r.What == "reopen the last closed tab" {
			t.Errorf("reopen shows with no key: %+v", r)
		}
	}
	for _, r := range by["MOVING BETWEEN AREAS"] {
		if strings.HasPrefix(r.What, "the sessions list") {
			t.Errorf("the sessions list shows with no direct key: %+v", r)
		}
	}
}

func TestHelpThenReadme(t *testing.T) {
	h := start(t, testSettings(t), 120, 60, threeTabs)
	h.press("ctrl+shift+?")
	plain := h.m.helpLines().plain
	at := slices.IndexFunc(plain, func(l string) bool { return strings.TrimSpace(l) == "…then the guide" })
	if at < 0 {
		t.Fatalf("no …then the guide line:\n%s", strings.Join(plain, "\n"))
	}
	var first string
	for _, l := range strings.Split(inout.Guide, "\n") {
		if name, ok := strings.CutPrefix(l, "## "); ok && !helpSkips[name] {
			first = name
			break
		}
	}
	next := slices.IndexFunc(plain[at+1:], func(l string) bool { return strings.TrimSpace(l) != "" })
	if next < 0 || strings.TrimSpace(plain[at+1+next]) != first {
		t.Errorf("after the guide line comes %q, want %q", plain[at+1+next], first)
	}
	if bottom := strings.Split(h.plain(), "\n"); strings.Contains(strings.Join(bottom, "\n"), "d dock") {
		t.Error("the stale d dock footer is back")
	}
}

// helpKeysShown is every whole direct key help's rows show: a row writes the
// modifiers its keys share once ("ctrl+shift+n / p", "ctrl+alt+arrows").
func helpKeysShown(rows []helpRow) map[string]bool {
	out := map[string]bool{}
	for _, r := range rows {
		mods := ""
		for _, word := range strings.Fields(strings.ReplaceAll(strings.TrimSuffix(r.Keys, " (in a list)"), " / ", " ")) {
			name := word
			if m, n, ok := cutLastPlus(word); ok {
				mods, name = m, n
			}
			names := []string{name}
			if name == "arrows" {
				names = []string{"up", "down", "left", "right"}
			}
			for _, n := range names {
				out[keys.CanonKey(mods+n)] = true
			}
		}
	}
	return out
}

// Every key of the prefix menu is in help under its group, in the menu's
// order, with a row for each thing they do, and every direct key is in help too, plugins' included.
func TestHelpListsEveryMenuKey(t *testing.T) {
	remapped := map[string]string{"palette": "ctrl+alt+o", "help": "f1", "new-tab": "ctrl+n", "next-tab": "alt+.",
		"focus-left": "alt+h", "notes": "", "go-to-needs-you": "ctrl+shift+y", "move-tab-later": "ctrl+shift+m",
		"go-to-tab-3": "ctrl+shift+3", "tally.reset": "ctrl+shift+r"}
	for name, own := range map[string]map[string]string{"default keys": nil, "remapped": remapped} {
		s := testSettings(t)
		s.Keys = own
		if own != nil {
			s.Prefix = "ctrl+a"
		}
		km, cmds := decisionsHelpKeymap(t, s)
		for action, k := range own {
			if got := km.DirectKeysOf(keys.Action(action)); k != "" && !slices.Equal(got, []string{k}) {
				t.Fatalf("%s is on %q, want %q: the remap isn't tested", action, got, k)
			}
		}
		rows := helpKeyLines(km, cmds, true)
		_, by := helpGroups(rows)
		for _, g := range km.Menu() {
			var want []helpRow
			for _, it := range g.Items {
				for _, one := range km.Each(it) {
					want = append(want, helpRow{Keys: one.Shown, What: one.Label})
				}
			}
			heading := "AFTER " + km.Prefix() + " · " + strings.ToUpper(string(g.Title))
			if !slices.Equal(by[heading], want) {
				t.Errorf("%s: %s:\n got  %+v\n want %+v", name, heading, by[heading], want)
			}
		}
		var direct []helpRow
		for heading, rs := range by {
			if !strings.HasPrefix(heading, "AFTER ") {
				direct = append(direct, rs...)
			}
		}
		shown := helpKeysShown(direct)
		for _, k := range km.DirectKeys() {
			if !shown[k] {
				t.Errorf("%s: help doesn't show the direct key %q", name, k)
			}
		}
	}
}

// With vim off a list has only the arrows to move with and no za; its
// other keys (q, J and K among them) aren't vim's, so they stay.
func TestHelpVimOff(t *testing.T) {
	s := testSettings(t)
	s.Vim = false
	h := start(t, s, 200, 60, threeTabs)
	h.press("ctrl+shift+?")
	page := strings.Join(h.m.helpLines().plain, "\n")
	keyList, _, _ := strings.Cut(page, "…then the guide")
	if strings.Contains(keyList, "za") || strings.Contains(keyList, "j k / arrows") {
		t.Errorf("help lists vim's keys with vim off:\n%s", keyList)
	}
	_, by := helpGroups(helpKeyLines(keys.Resolve(s), nil, false))
	for heading, want := range map[string][]helpRow{
		"MOVING BETWEEN AREAS": {
			{Keys: "ctrl+shift+h j k l / arrows", What: "the area in that direction"},
			{Keys: "arrows (in a list)", What: "the same, from inside a list"},
			{Keys: "esc / q (in a list)", What: "back to the session"},
		},
		"IN THE PROJECTS AND SESSIONS LISTS": {
			{Keys: "arrows", What: "move (into the next area at the end)"},
			{Keys: "space", What: "fold a repo or group, or peek at a session"},
			{Keys: "J K", What: "move it down or up the list"},
		},
		"SIDE VIEW": {
			{Keys: "up down", What: "scroll"},
			{Keys: "left right", What: "sideways, when it's cut off"},
		},
	} {
		for _, w := range want {
			if !slices.Contains(by[heading], w) {
				t.Errorf("%s lacks %+v: %+v", heading, w, by[heading])
			}
		}
	}
}

func TestHelpIsFloat(t *testing.T) {
	for _, open := range [][]string{{"ctrl+shift+?"}, {"ctrl+b", "?"}} {
		for _, close := range [][]string{{"esc"}, {"q"}, {"?"}, {"ctrl+shift+?"}, {"ctrl+b", "?"}} {
			h := shellHarness(t)
			h.m.Focus(BlockList)
			h.press(open...)
			if f := h.m.OpenFloatNow(); f == nil || f.Name() != "help" {
				t.Fatalf("%v: float %v, want help", open, f)
			}
			h.press(close...)
			if h.m.OpenFloatNow() != nil || h.m.help != nil {
				t.Fatalf("%v didn't close help", close)
			}
			wantFocus(t, h, BlockList, "closing help")
		}
	}
}

// Nothing docks: d is a key help doesn't know.
func TestHelpDDoesNothing(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+?")
	before := h.plain()
	h.press("d")
	if h.plain() != before {
		t.Fatal("d changed help")
	}
}

func TestHelpWheelScrolls(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+?")
	x, y, _, _ := h.m.paletteRect()
	h.update(tea.MouseWheelMsg{X: x + 5, Y: y + 5, Button: tea.MouseWheelDown})
	if h.m.help.top != wheelstep.Lines() {
		t.Fatalf("the wheel left help at %d, want %d", h.m.help.top, wheelstep.Lines())
	}
	h.update(tea.MouseWheelMsg{X: x + 5, Y: y + 5, Button: tea.MouseWheelUp})
	if h.m.help.top != 0 {
		t.Fatalf("the wheel up left help at %d", h.m.help.top)
	}
	h.update(tea.MouseWheelMsg{X: 1, Y: 1, Button: tea.MouseWheelDown})
	if h.m.help.top != 0 {
		t.Fatal("the wheel outside help scrolled it")
	}
}

// / types a search in help's title row, with the cursor in it; enter goes
// to the line and esc gives the search up, leaving help open.
func TestHelpSlashSearch(t *testing.T) {
	h := start(t, noVim(t), 200, 50, lookTabs)
	h.press("ctrl+shift+?")
	if h.m.View().Cursor != nil {
		t.Fatal("a cursor shows with nothing to type in")
	}
	h.press("/")
	typeText(h, "scrollback")
	x, y, _, _ := h.m.paletteRect()
	if row := strings.Split(h.plain(), "\n")[y+1]; !strings.Contains(row, "/ scrollback") {
		t.Fatalf("the search isn't in the title row: %q", row)
	}
	if c := h.m.View().Cursor; c == nil || c.X != x+2+len("/ scrollback") || c.Y != y+1 {
		t.Fatalf("cursor %+v, want it after the query at %d,%d", c, x+2+len("/ scrollback"), y+1)
	}
	h.press("enter")
	p := h.m.help
	if p.hit < 0 || !strings.Contains(strings.ToLower(p.plain[p.hit]), "scrollback") || p.top == 0 || p.hit < p.top {
		t.Fatalf("hit %d, top %d", p.hit, p.top)
	}
	h.press("/", "x", "esc")
	if !h.m.helpUp() || h.m.help.search != nil {
		t.Fatal("esc didn't give up the search alone")
	}
	h.press("/")
	h.update(tea.PasteMsg{Content: "harness"})
	if got := h.m.help.search.Value(); got != "harness" {
		t.Fatalf("a paste in the search: %q", got)
	}
	// ? is typing here; help's own key still closes it.
	h.press("?")
	if got := h.m.help.search; got == nil || got.Value() != "harness?" {
		t.Fatal("? in the search isn't typed")
	}
	h.press("ctrl+shift+?")
	if h.m.helpUp() {
		t.Fatal("help's own key didn't close it")
	}
}

// Every cell inside help is on the raised background, gaps included.
func TestHelpBackground(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+?")
	x, y, w, ht := h.m.paletteRect()
	for range 3 {
		buf := screenOfView(h)
		for cy := y; cy < y+ht; cy++ {
			for cx := x; cx < x+w; cx++ {
				if c := buf.CellAt(cx, cy); c != nil && c.Width > 0 && !sameColour(c.Style.Bg, h.m.theme.Raised) {
					t.Fatalf("cell %d,%d (%q) is on %v", cx-x, cy-y, c.Content, c.Style.Bg)
				}
			}
		}
		h.press("ctrl+d", "ctrl+d")
	}
}

// The guide under the key list is read with vim off too, so a paragraph
// that names j or k says they're vim's.
func TestHelpReadmeNamesVimKeysOnlyAsVims(t *testing.T) {
	plain := lipgloss.NewStyle()
	for _, l := range readmeLines(inout.Guide, plain, plain, plain) {
		l = ansi.Strip(l)
		typed := strings.Contains(l, "goes into the query") // j and k there are letters typed
		if regexp.MustCompile(`\bj and k\b|\bj/k\b|\bor j\b|\bj, k\b`).MatchString(l) && !typed && !strings.Contains(strings.ToLower(l), "vim") {
			t.Errorf("names vim's keys: %s", l)
		}
	}
}

// With the plugin that has a strip, help names what each key opens now.
func TestHelpNamesTheStripsKeys(t *testing.T) {
	km, cmds := decisionsHelpKeymap(t, testSettings(t))
	cmds = append(cmds, protocol.PluginCommand{ID: "decisions.session", Title: "Decisions: this session", Plugin: "decisions", PluginName: "Decisions"})
	var got []string
	for _, r := range helpKeyLines(km, cmds, true) {
		got = append(got, r.What)
	}
	all := strings.Join(got, "|")
	if !strings.Contains(all, "this session's decisions") || !strings.Contains(all, "all decisions") || strings.Contains(all, "big picture") {
		t.Fatalf("help rows %s", all)
	}
}

// Every key that does something in a list is in help and in the guide, after
// the key table itself and not a copy of it.
func TestHelpHasEveryListKey(t *testing.T) {
	km := keys.Resolve(testSettings(t))
	var direct []helpRow
	in := false // the groups a list's keys are in: others have some of the same keys
	for _, r := range helpKeyLines(km, nil, true) {
		if r.Keys == "" && r.What == strings.ToUpper(r.What) && r.What != "" {
			in = r.What == "MOVING BETWEEN AREAS" || r.What == "IN THE PROJECTS AND SESSIONS LISTS" || r.What == "EVERYTHING ELSE"
		}
		if in {
			direct = append(direct, r)
		}
	}
	shown := helpKeysShown(direct)
	for _, a := range keys.ListActions() {
		for _, k := range km.ListKeys(a) {
			if !shown[keys.CanonKey(k)] {
				t.Errorf("help has no row for %q in a list (%s)", k, a)
			}
		}
	}
}

// The guide under the key list names the keys that are set, however it
// writes them, and leaves a key that's still the default as it is.
func TestHelpsReadmeNamesTheKeysSet(t *testing.T) {
	was := keys.Resolve(testSettings(t))
	s := testSettings(t)
	s.Prefix = "ctrl+a"
	s.Keys = map[string]string{"new-tab": "ctrl+n", "forum": "prefix F", "reopen-tab": "none", "float": "ctrl+g",
		"catch-up": "none prefix none", "focus-down": "ctrl+shift+u", "record-float": "none", "notes": "none prefix e"}
	now := keys.Resolve(s)
	for md, want := range map[string]string{
		"New shell (`ctrl+t`, or a click)":                        "New shell (`ctrl+n`, or a click)",
		"The prefix then `f` opens it":                            "`ctrl+a F` opens it",
		"press `ctrl+b` then `Z`, or `ctrl+b` `!`":                "press `ctrl+a Z`, or `ctrl+a !`",
		"Press `ctrl+b`, let go":                                  "Press `ctrl+a`, let go",
		"`ctrl+shift+t` reopens it":                               "`ctrl+a u` reopens it",
		"The prefix then `y` (or \"Catch me up\" in the palette)": "\"Catch me up\" in the palette",
		"`ctrl+shift+h` / `j` / `k` / `l` go":                     "`ctrl+shift+h` / `ctrl+shift+u` / `ctrl+shift+k` / `ctrl+shift+l` go",
		"`ctrl+shift+e` (or the prefix then `e`) goes":            "`ctrl+a e` goes",
		"| `ctrl+\\` | the float |":                               "| `ctrl+g` | the float |",
		"`ctrl+n` moves down, `esc` closes, `f` filters":          "`ctrl+n` moves down, `esc` closes, `f` filters",
		"| `prefix` | First key | `\"ctrl+b\"` |":                 "| `prefix` | First key | `\"ctrl+b\"` |",
		"```\nctrl+b\n```":                                        "```\nctrl+b\n```",
	} {
		if got := readmeWithKeys(md, was, now, keys.Action.Label); got != want {
			t.Errorf("%s\n got %s\nwant %s", md, got, want)
		}
	}
	for own, wants := range map[string][]string{
		"notes=none":                  {"`ctrl+b e` goes to the project's notes"},
		"settings=none":               {"`ctrl+b ,` (or \"Settings\" in the palette) opens Settings"},
		"notifications=prefix none":   {"press \"Notifications\" in the palette, or click the"},
		"arrange-panes=prefix none":   {"press \"Arrange panes\" in the palette in a split"},
		"palette=cmd+j":               {"The palette (`cmd+j`, or the prefix then `/`)", "The palette (`cmd+j`, or `ctrl+b /`)"},
		"new-tab=ctrl+`":              {"New shell (`ctrl+" + backtick + "`, or"},
		"move-tab-later=ctrl+alt+end": {"(`J` and `K`, or `ctrl+alt+end` and `ctrl+alt+up`)"},
	} {
		name, k, _ := strings.Cut(own, "=")
		s := testSettings(t)
		s.Keys = map[string]string{name: k}
		got := readmeWithKeys(inout.Guide, was, keys.Resolve(s), keys.Action.Label)
		if !slices.ContainsFunc(wants, func(want string) bool { return strings.Contains(got, want) }) {
			t.Errorf("%s: help has none of %q", own, wants)
		}
	}
	if got := readmeWithKeys(inout.Guide, was, was, keys.Action.Label); got != inout.Guide {
		t.Error("with nothing changed the guide isn't as it's written")
	}
}

// The built-in plugins' keys are swapped as InOut's own are.
func TestHelpsReadmeNamesAPluginsKey(t *testing.T) {
	for own, want := range map[string]string{"prefix #": `ctrl+b # (or "Weekly suggestions" in the palette) opens the global float`, "prefix none": `"Weekly suggestions" in the palette opens the global float`} {
		h := start(t, testSettings(t), 200, 50, threeTabs)
		h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: builtinsOn(t)})
		s := h.m.set
		s.Keys = map[string]string{"improvements.show": own}
		h.m.applySettings(s)
		h.m.do(keys.Help)
		if page := strings.Join(h.m.helpLines().plain, " "); !strings.Contains(page, want) {
			t.Errorf("%s: help has no %q", own, want)
		}
	}
}

// Help draws the guide's markdown, so none of its marks show.
func TestHelpDrawsTheReadmesMarks(t *testing.T) {
	plain := lipgloss.NewStyle()
	draw := func(md string) string {
		return strings.TrimSpace(ansi.Strip(strings.Join(readmeLines(md, plain, plain, plain), "\n")))
	}
	got := draw("# T\n## S\n### Sub\n**Bold `k`** and [a link](#there).\n1. one\n2. two\n- a\n  b\n\n```\nx   **y**\n\n  z\n```\n| `a\\|b` | **c** |\n")
	if want := "S\n\nSub\n\nBold k and a link.\n1. one\n2. two\n• a b\n\nx   **y**\n\n  z\na|b  c"; got != want {
		t.Errorf("drew\n%s\nwant\n%s", got, want)
	}
	fenced := false
	for _, l := range strings.Split(inout.Guide, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fenced = !fenced
		}
	}
	if fenced {
		t.Error("the guide has a fenced block that isn't closed")
	}
	for _, l := range strings.Split(draw(inout.Guide), "\n") {
		if strings.HasPrefix(l, "#") || strings.Contains(l, "](") || strings.Contains(l, "**") {
			t.Errorf("a mark shows: %s", l)
		}
	}
}
