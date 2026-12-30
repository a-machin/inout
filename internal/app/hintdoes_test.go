package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// keysIn is the keys a hint's words name, as they're pressed: "j/k" is j and k,
// "^d/u" ctrl+d and ctrl+u, "hjkl w" each of its letters.
func keysIn(words string) []string {
	arrows := []string{"up", "down", "left", "right"}
	named := map[string][]string{"⏎": {"enter"}, "⇥": {"tab"}, "⇧⇥": {"shift+tab"}, "↑": {"up"}, "↓": {"down"}, "←": {"left"}, "→": {"right"},
		"arrows": arrows, "shift+arrows": {"shift+up", "shift+down", "shift+left", "shift+right"}, "a-z": {"a"}, "A-Z": {"A"}, "{}": {"{", "}"}, "hjkl": {"h", "j", "k", "l"}}
	var out []string
	for _, word := range strings.Fields(words) {
		if word == "/" {
			out = append(out, word)
			continue
		}
		mods := ""
		for _, k := range strings.Split(word, "/") {
			if n, ok := named[k]; ok {
				out = append(out, n...)
				continue
			}
			long := strings.NewReplacer("^", "ctrl+", "⌥", "alt+", "⇧", "shift+", "⌘", "super+").Replace(k)
			if i := strings.LastIndex(long, "+"); i > 0 && i < len(long)-1 {
				mods = long[:i+1]
			} else if mods != "" && len(long) == 1 {
				long = mods + long
			}
			out = append(out, long)
		}
	}
	return out
}

// seen is all a key can change: what's drawn, what's sent, copied or open.
func seen(h *harness) string {
	var sent []string
	for _, m := range h.srv.take() {
		sent = append(sent, fmt.Sprintf("%s %s %s %s", m.Type, m.Tab, m.Name, m.Text))
	}
	return fmt.Sprintf("%s\n%d %T %v %q %q %d", h.m.View().Content, h.m.mode, h.m.shell.float, sent, h.m.notice, h.copied, h.m.shell.focus)
}

// hintScreens is every screen with hints of its own that isn't a mode.
func hintScreens() []hintState {
	does := func(a keys.Action) func(*testing.T) *harness {
		return func(t *testing.T) *harness {
			h := col1Window(t, overviewProjects, overviewTabs(6), "s0")
			h.m.do(a)
			if _, moded := h.m.modeHints(); !moded && h.m.shell.float == nil {
				t.Fatalf("%s opened nothing", a)
			}
			return h
		}
	}
	block := func(b BlockID) func(*testing.T) *harness {
		return func(t *testing.T) *harness {
			h := listWindow(t, "b2")
			h.m.Focus(b)
			return h
		}
	}
	out := []hintState{
		{name: "the projects", open: block(BlockProjects)},
		{name: "the sessions", open: block(BlockList)},
		{name: "All projects", open: block(BlockEverything)},
		{name: "the Session block", open: block(BlockSession)},
		{name: "while you were away", open: awayWindow},
		{name: "finish up", open: finishWindow},
		{name: "changes", open: changesWindow},
		{name: "the overview's lists", open: func(t *testing.T) *harness { return pickWindow(t, 160, 50, 4) }},
		{name: "ready to close", open: func(t *testing.T) *harness {
			h := finishedWindow(t, 160, 50, someFinished()...)
			h.press("x")
			return h
		}},
		{name: "who waits", open: func(t *testing.T) *harness {
			h := col1Window(t, overviewProjects, waitingTabs(), "n")
			h.m.do(keys.WhoWaits)
			return h
		}},
		{name: "copy, selecting", open: func(t *testing.T) *harness {
			h := copyHarness(t, testSettings(t), numbered(50), protocol.Cursor{Y: 8})
			h.copyKeys("v")
			return h
		}},
		{name: "copy, selecting with vim off", open: func(t *testing.T) *harness {
			set := testSettings(t)
			set.Vim = false
			h := copyHarness(t, set, numbered(50), protocol.Cursor{Y: 8})
			h.copyKeys("shift+left")
			return h
		}},
		{name: "arranging panes", open: arrangingThree},
		{name: "copy by letter", open: func(t *testing.T) *harness { return grabHarness(t, grabScreen...) }},
		{name: "nobody waits", open: does(keys.WhoWaits)},
		{name: "nothing changed", open: does(keys.Changes)},
		{name: "nothing happened", open: func(t *testing.T) *harness {
			h := col1Window(t, overviewProjects, overviewTabs(6), "s0")
			loadActivity(h, h.m.do(keys.Timeline))
			return h
		}},
		{name: "points", open: func(t *testing.T) *harness {
			h := sessionWindow(t, "f", pointsTabs(pointsMade()))
			h.m.openPoints("f")
			return h
		}},
		{name: "the side view", open: func(t *testing.T) *harness {
			h := sideHarness(t)
			h.m.Focus(BlockSide)
			return h
		}},
		{name: "the record", open: func(t *testing.T) *harness {
			h := recordWindow(t, "a", sessionTabs())
			h.m.do(keys.RecordFloat)
			return h
		}},
		{name: "the timeline", open: func(t *testing.T) *harness {
			h := activityWindow(t)
			loadActivity(h, h.m.do(keys.Timeline))
			return h
		}},
		{name: "shortcuts", open: func(t *testing.T) *harness { h, _ := keysPage(t, "{}", keys.NewTab); return h }},
	}
	for _, a := range []keys.Action{keys.Overview, keys.CatchUp, keys.Help, keys.Notifications, keys.Palette, keys.GlobalFloat, keys.Float,
		keys.Settings, keys.Themes, keys.ProjectSettings, keys.MoveTab} {
		out = append(out, hintState{name: string(a), open: does(a)})
	}
	return out
}

// tooShort is the moves that go nowhere on a screen above, as its list here has
// one row or all of it shows. The same keys are tried on longer ones.
var tooShort = map[string][]string{
	"pins, on the last copy": {"move"}, "the timeline": {"move"}, "notifications": {"move"}, "the record": {"scroll"},
}

// Every key the bottom bar names does something, with vim's keys, without, and
// with each shortcut moved to another key:
// a click on a hint presses its key, and A reads the bar to learn them.
func TestEveryHintsKeyDoesSomething(t *testing.T) {
	for _, with := range []string{"vim", "arrows", "moved"} {
		for _, s := range append(modeStates(), hintScreens()...) {
			t.Run(s.name+"/"+with, func(t *testing.T) {
				open := func() *harness {
					h := s.open(t)
					if with == "moved" {
						rekey(t, h, false)
					} else if vim := with == "vim"; h.m.set.Vim != vim {
						if h.m.mode == modeCopy {
							t.Skip("it began with the other")
						}
						set := h.m.set
						set.Vim = vim
						h.m.applySettings(set)
					}
					h.m.notice = "" // the next key clears it
					h.srv.take()
					return h
				}
				hints := open().m.barHints()
				if len(hints) == 0 {
					t.Fatal("no hints, so nothing is tested")
				}
				for _, hint := range hints {
					if p := hint.Press; p != "" && p != escTwice && hint.Tab == "" && !slices.Contains(keysIn(hint.Key), p) {
						t.Errorf("%q (%s) presses %s", hint.Key, hint.Label, p)
					}
					var tried []string
					did := false
					try := func(name string, press func(h *harness)) {
						h := open()
						before := seen(h)
						press(h)
						tried, did = append(tried, name), did || seen(h) != before
					}
					if hint.Press != "" {
						try(hint.Press, func(h *harness) {
							h.m.pressHint(hint.Press)
							h.update(nil) // makes the copy it asked for
						})
					} else if first, then, two := strings.Cut(hint.Key, " "); two && first == shortKey(open().m.keymap.Prefix()) {
						try(hint.Key, func(h *harness) { h.press(h.m.keymap.Prefix(), keysIn(then)[0]) })
					} else {
						for _, k := range keysIn(hint.Key) {
							try(k, func(h *harness) { h.press(k) })
						}
					}
					if len(tried) > 0 && !did && !slices.Contains(tooShort[s.name], hint.Label) {
						t.Errorf("%q (%s) does nothing", hint.Key+" "+hint.Label, strings.Join(tried, ", "))
					}
				}
			})
		}
	}
}
