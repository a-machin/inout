package app

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// oddKeys is a key for each action that nothing has by default, and one more
// for the prefix.
func oddKeys(t *testing.T) (prefix string, own map[string]string) {
	t.Helper()
	var letters []string
	for _, r := range [][2]rune{{'а', 'я'}, {'α', 'ω'}, {'ա', 'ֆ'}, {'ა', 'ჰ'}} {
		for l := r[0]; l <= r[1]; l++ {
			letters = append(letters, "ctrl+alt+"+string(l))
		}
	}
	all := keys.All()
	if len(letters) <= len(all) {
		t.Fatalf("%d letters for %d actions", len(letters), len(all))
	}
	own = map[string]string{}
	for i, a := range all {
		own[string(a)] = letters[i+1]
	}
	return letters[0], own
}

// rekey gives every action in the open window an odd key, or with gone none.
// The palette keeps one: it's how to reach an action with no key.
func rekey(t *testing.T, h *harness, gone bool) {
	t.Helper()
	putBack(t)
	prefix, own := oddKeys(t)
	s := h.m.set
	s.Prefix, s.Keys = prefix, map[string]string{}
	for a, k := range own {
		if gone && a != string(keys.Palette) {
			k = "none"
		}
		s.Keys[a] = k + " prefix none"
	}
	h.m.applySettings(s)
	h.m.notice = ""
	for a, k := range own {
		if gone && a != string(keys.Palette) {
			k = ""
		}
		if got := h.m.keymap.DirectKey(keys.Action(a)); got != k {
			t.Fatalf("%s is on %q, want %q, so nothing is tested", a, got, k)
		}
	}
}

// defaultKeys finds a key an action has by default, written as the window
// writes it (^b f) or as the settings do (ctrl+b f).
func defaultKeys(t *testing.T) *regexp.Regexp {
	t.Helper()
	km := keys.Resolve(testSettings(t))
	names := []string{km.Prefix(), shortKey(km.Prefix())}
	for _, a := range keys.All() {
		for _, k := range km.DirectKeysOf(a) {
			if strings.Contains(k, "+") { // a key with no modifier could be any word
				names = append(names, k, shortKey(k))
			}
		}
	}
	for i, n := range names {
		names[i] = regexp.QuoteMeta(n)
	}
	return regexp.MustCompile(`(^|[^\w^⌥⇧⌘+])(` + strings.Join(names, "|") + `)($|[^\w+])`)
}

// keySentences are what the window says in words with a key in them.
func keySentences(h *harness) []string {
	if h.m.helpUp() {
		return h.m.helpLines().plain // all of it, not only what's on screen
	}
	out := []string{h.m.notice, h.m.noTabsText(), h.m.pinsEmpty()}
	for _, r := range colRows(h) {
		if r.Dim && (r.Kind == lrText || r.Kind == lrNote) {
			out = append(out, r.Left)
		}
	}
	return out
}

// gapInWords is where a sentence has lost a key and not been put right.
var gapInWords = regexp.MustCompile(`^ |  |\( *\)| [,.]|· *(·|$)`)

// The keys the window names are the ones that are set. With every action on
// an odd key no default shows anywhere, and with no keys at all none does
// either, and no sentence or hint has a gap where one was.
//
// The palette and the settings are left out: they show the settings' own
// text, and have tests of their own.
func TestTheWindowNamesOnlyTheKeysSet(t *testing.T) {
	list := func(t *testing.T) *harness { return listWindow(t, "b2") }
	empty := func(t *testing.T) *harness { return colWindow(t, nil, nil, "") }
	noSessions := func(t *testing.T) *harness {
		return colWindow(t, nil, []protocol.ProjectInfo{{ID: "p", Name: "Timer"}}, "p")
	}
	plain := func(t *testing.T) *harness { return start(t, testSettings(t), 120, testWinH, threeTabs) }
	focus := func(b BlockID) func(*harness) { return func(h *harness) { h.m.Focus(b) } }
	does := func(actions ...keys.Action) func(*harness) {
		return func(h *harness) {
			for _, a := range actions {
				h.m.do(a)
			}
		}
	}
	type screen struct {
		name string
		open func(*testing.T) *harness
		then func(*harness) // once the keys have changed
		says bool           // whether it's here for its notice
	}
	screens := []screen{
		{name: "the terminal", open: list, then: focus(BlockTerminal)},
		{name: "All projects", open: list, then: focus(BlockEverything)},
		{name: "column 1", open: list, then: focus(BlockProjects)},
		{name: "column 2", open: list, then: focus(BlockList)},
		{name: "the Session block", open: list, then: focus(BlockSession)},
		{name: "everything's list", open: list, then: func(h *harness) { h.m.SelectEverything() }},
		{name: "the top bar", open: list, then: func(h *harness) { h.m.set.TopBar = true }},
		{name: "no projects", open: empty, then: focus(BlockProjects)},
		{name: "nothing at all, everything", open: empty, then: func(h *harness) { h.m.SelectEverything() }},
		{name: "no sessions", open: noSessions, then: focus(BlockList)},
		{name: "nothing open", open: func(t *testing.T) *harness { return start(t, testSettings(t), 120, 30, nil) }, then: func(*harness) {}},
		{name: "the prefix menu", open: list, then: func(h *harness) { h.update(keyPress(h.m.keymap.Prefix())) }},
		{name: "a rename", open: plain, then: does(keys.RenameTab)},
		{name: "no pins", open: plain, then: does(keys.Pins)},
		{name: "scrolled back", open: list, then: func(h *harness) {
			withHistory(h, "b2")
			h.m.Focus(BlockTerminal)
			h.update(wheelUp())
		}},
		{name: "a copy with the mouse", says: true, open: plain, then: func(h *harness) {
			h.fill(screenRows("abcdef", "ghijkl"), protocol.Cursor{})
			h.mouseCopy()
		}},
		{name: "a key that does nothing", says: true, open: plain, then: func(h *harness) {
			h.update(keyPress(h.m.keymap.Prefix()))
			h.update(keyPress("ß"))
		}},
		{name: "a new project with the columns hidden", says: true, open: list, then: does(keys.Zoom, keys.NewProject)},
		{name: "help", open: list, then: does(keys.Help)},
		{name: "hiding the columns", says: true, open: list, then: does(keys.Zoom)},
		{name: "arranging with no split", says: true, open: list, then: does(keys.ArrangePanes)},
	}
	for _, a := range []keys.Action{keys.Overview, keys.CatchUp, keys.Changes, keys.Timeline, keys.RecordFloat,
		keys.GlobalFloat, keys.Float, keys.Notifications, keys.TabHistory, keys.ProjectPicker, keys.MoveTab, keys.CopyMode} {
		screens = append(screens, screen{name: string(a), open: list, then: does(a)})
	}

	old := defaultKeys(t)
	for _, set := range []struct {
		name string
		gone bool
	}{{"odd keys", false}, {"no keys", true}} {
		for _, s := range screens {
			t.Run(set.name+"/"+s.name, func(t *testing.T) {
				h := s.open(t)
				rekey(t, h, set.gone)
				s.then(h)
				if s.says && h.m.notice == "" {
					t.Fatal("it says nothing, so nothing is tested")
				}
				sentences := keySentences(h)
				for _, text := range append(strings.Split(h.plain(), "\n"), sentences...) {
					if strings.Contains(text, `"ctrl+b"`) || strings.Contains(text, "Tally wants ") {
						continue // help's table of defaults, and a message it quotes
					}
					if k := old.FindStringSubmatch(text); k != nil {
						t.Errorf("%s is a default key, and isn't set: %q", k[2], strings.TrimSpace(text))
					}
				}
				for _, hint := range h.m.barHints() {
					if strings.TrimSpace(hint.Key) == "" {
						t.Errorf("the bar has no key for %q", hint.Label)
					}
				}
				if i := slices.IndexFunc(sentences, gapInWords.MatchString); set.gone && i >= 0 && !h.m.helpUp() { // help is laid out in columns
					t.Errorf("a gap where a key was: %q", sentences[i])
				}
			})
		}
	}
}

// Keys changed in the shortcuts editor show everywhere at once, the editor
// still open: in the columns, the bars, the menu, the palette and help.
func TestAKeyChangedInTheEditorShowsEverywhere(t *testing.T) {
	h, _ := keysPage(t, `{"vim": false, "topBar": true}`, keys.NewTab)
	h.update(tea.WindowSizeMsg{Width: 240, Height: 60})
	h.press("enter", "ctrl+n")
	toKeys(t, h, keys.ReopenTab)
	h.press("enter", "esc", "backspace") // takes its any-time key away
	h.press("esc")
	toKeys(t, h, keys.Overview)
	h.press("right", "9") // which goes to a session, so it asks
	choose(t, h, "Use it for")
	if !h.m.placeShowing() {
		t.Fatal("Settings isn't open")
	}
	if a, _ := h.m.keymap.AfterPrefix("9"); a != keys.Overview {
		t.Fatalf("9 after the prefix does %q, so nothing is tested: %s", a, room(h))
	}
	for _, g := range h.m.keymap.Menu() {
		for _, it := range g.Items {
			if it.Label == "overview" && it.Shown != "9" {
				t.Errorf("the menu has the overview on %q", it.Shown)
			}
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: listTabs, Projects: listProjects, Project: projectIn("b2")})
	h.m.SelectProject(projectIn("b2"))
	h.m.do(keys.Help)
	screens := map[string]string{"help": strings.Join(h.m.helpLines().plain, "\n"), "the empty window": h.m.noTabsText()}
	h.m.closeFloats()
	h.m.zoomed = false // the test's window starts with its columns hidden
	screens["the window"] = h.plain()
	h.press("ctrl+alt+p")
	typeText(h, "new shell")
	screens["the palette"] = h.plain()
	old := regexp.MustCompile(`\^t\b|ctrl\+t\b|\^⇧t\b|ctrl\+shift\+t\b|\^b w\b|ctrl\+b w\b`)
	for name, text := range screens {
		for _, l := range strings.Split(text, "\n") {
			if old.MatchString(l) {
				t.Errorf("%s still has an old key: %s", name, strings.TrimSpace(l))
			}
		}
	}
	for _, w := range [][2]string{
		{"help", "a new shell opened with ctrl+n, for example"}, {"help", "ctrl+b u reopens the"}, {"help", "ctrl+b 9 (or \"Session overview\""},
		{"the window", "^n " + newShellClick}, {"the window", "Overview ^b 9"}, {"the palette", "^n"},
	} {
		if !strings.Contains(strings.Join(strings.Fields(screens[w[0]]), " "), w[1]) {
			t.Errorf("%s hasn't %q", w[0], w[1])
		}
	}
}
