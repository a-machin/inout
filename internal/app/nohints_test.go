package app

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// hintKeys is a key as a hint outside the bar writes it: enter, esc, the
// answers of a question, or what closes a float.
var hintKeys = regexp.MustCompile(`⏎|\besc\b|\benter [a-z]|\by / n\b|\bpress [a-z]\b|\^\S+( \S+)? (close|hide)\b`)

// hintsAbove are the hints drawn in the window above the bottom bar: any the
// bar has, or any hintKeys. but is what's drawn there that isn't a hint.
func hintsAbove(h *harness, but ...string) []string {
	text := aboveBar(h)
	for _, s := range but {
		text = strings.ReplaceAll(text, s, "")
	}
	found := hintKeys.FindAllString(text, -1)
	for _, hint := range h.m.barHints() {
		key := regexp.QuoteMeta(strings.ReplaceAll(hint.Key, "/", " / "))
		key = "(" + regexp.QuoteMeta(hint.Key) + "|" + key + ")"
		if hint.Key == "⏎" {
			key = "(⏎|enter)"
		}
		found = append(found, regexp.MustCompile(`(^|[^\w^⇧⌥])`+key+` +`+regexp.QuoteMeta(hint.Label)+`\b`).FindAllString(text, -1)...)
	}
	return found
}

// aboveBar is what the window draws above the bottom bar. The Session block
// is left out while nothing is over it: sessionblock.go is 4S's, which takes
// out the line of keys at its foot.
func aboveBar(h *harness) string {
	rows := strings.Split(h.plain(), "\n")
	sh := h.m.shellLayout()
	if h.m.mode == modeTab && h.m.shell.float == nil && sh.Col2.W > 0 {
		r := h.m.columnRects(sh.Col2, column2)[1]
		for y := r.Y; y < r.Y+r.H; y++ {
			rows[y] = ansi.Cut(rows[y], 0, r.X) + ansi.Cut(rows[y], r.X+r.W, h.m.w)
		}
	}
	return strings.Join(rows[:sh.Bar.Y], "\n")
}

// The bottom bar's hints are only there: no block, pop-up or float draws one
// for what's selected in it.
//
// The forum and the board (internal/forumview, internal/boardview) are
// programs in a tab, which draw their own until they send them to the bar, so
// they aren't here.
func TestNoHintIsDrawnOutsideTheBar(t *testing.T) {
	type state struct {
		name  string
		open  func(*testing.T) *harness
		but   []string // what it draws that isn't a hint
		owner string   // whose file its hints are in while they're still there
	}
	focused := func(id BlockID, keys ...string) func(*testing.T) *harness {
		return func(t *testing.T) *harness {
			h := shellWindow(t)
			h.m.Focus(id)
			h.press(keys...)
			return h
		}
	}
	pressed := func(keys ...string) func(*testing.T) *harness { return focused(BlockTerminal, keys...) }
	picking := func(keys ...string) func(*testing.T) *harness {
		return func(t *testing.T) *harness {
			h := moveWindow(t, "5K1")
			cursorTo(t, h, "5J1")
			h.press("m")
			h.press(keys...)
			if !pickerUp(h) {
				t.Fatal("the move picker isn't up")
			}
			return h
		}
	}
	record := []string{"esc back to Claude (5J1)"} // what a session in the list is doing
	states := []state{
		{name: "the terminal", open: focused(BlockTerminal)},
		{name: "Everything", open: focused(BlockEverything)},
		{name: "Projects", open: focused(BlockProjects)},
		{name: "a project being named", open: focused(BlockProjects, "n")},
		{name: "a project being renamed", open: focused(BlockProjects, "r")},
		// Its y and n are the question's answers, as in a yes/no box.
		{name: "a project to archive", open: focused(BlockProjects, "a"), but: []string{"? y / n"}},
		{name: "no projects", open: func(t *testing.T) *harness {
			h := colWindow(t, []protocol.TabInfo{{ID: "a", Name: "a"}}, nil, "")
			h.m.Focus(BlockProjects)
			return h
		}},
		{name: "a project's list", open: focused(BlockList)},
		{name: "a session being renamed", open: focused(BlockList, "r")},
		{name: "the top level's list", open: func(t *testing.T) *harness {
			h := colWindow(t, []protocol.TabInfo{{ID: "a", Name: "a"}}, nil, "")
			h.m.Focus(BlockList)
			return h
		}},
		{name: "Everything's lists", open: func(t *testing.T) *harness {
			h := everythingWindow(t)
			h.m.Focus(BlockList)
			return h
		}},
		{name: "the Session block", open: focused(BlockSession), owner: "4S, sessionblock.go"},
		{name: "search", open: func(t *testing.T) *harness { return searchFrom(t, "t1", BlockList) }},
		{name: "the palette", open: pressed("ctrl+alt+p")},
		{name: "the palette, normal mode", open: pressed("ctrl+alt+p", "esc")},
		{name: "help", open: pressed("ctrl+shift+?")},
		{name: "help, searching", open: pressed("ctrl+shift+?", "/")},
		{name: "the move picker", open: picking(), but: record},
		{name: "the move picker, naming", open: picking("q", "q", "enter"), but: record},
		{name: "a popover", open: showPeek},
		{name: "a session's record", owner: "4S, recordfloat.go", open: func(t *testing.T) *harness {
			h := recordWindow(t, "5K1", sessionTabs())
			h.press("ctrl+shift+o")
			return h
		}},
		{name: "a plugin's space", owner: "4Q, spacefloat.go", open: func(t *testing.T) *harness {
			h := spaceWindow(t, "a1")
			h.press("ctrl+b", "D")
			return h
		}},
		{name: "the notes", owner: "4Q, spacefloat.go", open: func(t *testing.T) *harness {
			h := notesWindow(t, "am")
			openNotesFloat(t, h, "am")
			return h
		}},
		{name: "the main harness", owner: "4Q, harnessfloat.go", open: func(t *testing.T) *harness {
			h := mainWindow(t, "")
			h.press("ctrl+space")
			return h
		}},
		{name: "the floating space", owner: "4Q, floatspace.go", open: func(t *testing.T) *harness {
			h := scratchWindow(t, testSettings(t), 120, 32)
			h.press("ctrl+\\")
			return h
		}},
		{name: "the notifications", owner: "5U, notifications.go", open: func(t *testing.T) *harness {
			h := noteListHarness(t)
			h.press("ctrl+b", "N")
			return h
		}},
	}
	for _, s := range modeStates() {
		st := state{name: s.name, open: s.open}
		switch s.name {
		case "question":
			st.but = []string{"y reload   n / esc keep it"} // its answers
		}
		states = append(states, st)
	}
	for _, s := range states {
		t.Run(s.name, func(t *testing.T) {
			if s.owner != "" {
				t.Skip("its hints are still drawn: " + s.owner)
			}
			h := s.open(t)
			but := append([]string{shortKey("ctrl+shift+?") + " help"}, s.but...) // column 1's foot
			if h.m.helpUp() {
				h.m.helpLines().lines = []string{} // help itself is about the keys
			}
			if found := hintsAbove(h, but...); len(found) > 0 {
				t.Errorf("drawn above the bar: %q\nthe bar: %q\n%s", found, hintLine(h.m.barHints()), h.plain())
			}
		})
	}
}
