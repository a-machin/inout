package app

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// hintKeys is a key as a hint outside the bar writes it: enter, esc, the
// answers of a question, or what closes a float.
var hintKeys = regexp.MustCompile(`(?i)⏎|\besc\b|\benter [a-z]|\by / n\b|\bpress [a-z]\b|\^\S+( \S+)? (close|hide)s?\b`)

// hintIn is what a hint of the bar's looks like anywhere else, whatever its
// case and with a verb's ending on its label: "x closes", "Enter opens".
func hintIn(hint Hint) *regexp.Regexp {
	key := regexp.QuoteMeta(hint.Key) + "|" + regexp.QuoteMeta(strings.ReplaceAll(hint.Key, "/", " / "))
	if hint.Key == "⏎" {
		key = "⏎|enter"
	}
	verb, rest, _ := strings.Cut(hint.Label, " ")
	label := regexp.QuoteMeta(verb) + "(e?s)?"
	if stem, ok := strings.CutSuffix(verb, "y"); ok {
		label = regexp.QuoteMeta(stem) + "(y|ies)"
	}
	if rest != "" {
		label += " " + regexp.QuoteMeta(rest)
	}
	return regexp.MustCompile(`(?i)(^|[^\w^⇧⌥])(` + key + `):? ` + label + `($|\W)`)
}

// oneLine is text with its lines joined and the borders and runs of spaces in
// it gone, so a hint that wraps is whole.
func oneLine(text string) string {
	var out []string
	for _, l := range strings.Split(ansi.Strip(text), "\n") {
		out = append(out, strings.Fields(strings.Trim(l, "│▎╭╮╰╯─ "))...)
	}
	return strings.Join(out, " ")
}

// drawnBox is a box the window draws: its name, its title and what's drawn.
type drawnBox struct{ name, title, text string }

// drawnBoxes are the blocks on screen, then the open float and the pop-up, each
// as it's drawn.
func drawnBoxes(h *harness) []drawnBox {
	m := h.m
	sh := m.shellLayout()
	var out []drawnBox
	blocks := func(r Rect, col column) {
		for i, at := range m.columnRects(r, col) {
			b := m.blockAt(col[i])
			if text := m.drawBlock(b, at, m.shell.focus == col[i]); text != "" {
				left, _ := b.Title(m)
				out = append(out, drawnBox{"a block", left, text})
			}
		}
	}
	for i, r := range []Rect{sh.Col1, sh.Col2} {
		if sh.Over == i+1 {
			r = overRect(sh)
		}
		if r.W > 0 {
			blocks(r, []column{column1, column2}[i])
		}
	}
	if text := m.drawBlock(m.shell.side, m.mainSplit().Side, m.shell.focus == BlockSide); text != "" {
		left, _ := m.shell.side.Title(m)
		out = append(out, drawnBox{"the side view", left, text})
	}
	if f := m.shell.float; f != nil {
		title := ""
		if p, ok := f.(*movePicker); ok {
			t, _ := m.tabInfo(p.tab)
			title = "Move " + tabLabel(t) + "…"
		}
		r := m.slotRect(f)
		out = append(out, drawnBox{f.Name(), title, f.View(m, r.W, r.H)})
	}
	var pop string
	switch m.mode {
	case modeConfirm:
		pop = m.confirmBox()
	case modeOffer:
		pop = m.offerBox()
	case modePluginPopup:
		pop = m.pluginPopupBox()
	case modeCopyMenu:
		pop = m.copyMenuBox()
	case modePins:
		pop, _, _ = m.pinsBox()
	case modeTabHistory:
		pop, _, _ = m.tabHistoryBox()
	case modeOpened:
		pop, _, _ = m.openedBox()
	case modeAgentPicker:
		pop, _, _ = m.agentPickerBox()
	case modeProjectPicker:
		pop, _, _ = m.pickerBox()
	case modePluginList:
		pop, _, _ = m.pluginListBox()
	case modePluginInput:
		pop, _, _ = m.pluginInputBox()
	}
	if pop != "" {
		out = append(out, drawnBox{"the pop-up", "", pop})
	}
	return out
}

// edgeText is what's on the box's edges but its title: at the right of the
// top one (and of the title row of the palette and help, which is under it)
// and on the bottom one.
func (b drawnBox) edgeText() []string {
	rows := strings.Split(ansi.Strip(b.text), "\n")
	var out []string
	add := func(s string) {
		if s = strings.Trim(s, "╭╮╰╯─│ "); s != "" {
			out = append(out, s)
		}
	}
	top := rows[0]
	if b.title != "" && strings.Contains(top, b.title) {
		_, top, _ = strings.Cut(top, b.title)
	} else if i := strings.LastIndex(strings.TrimRight(top, "╮"), "─"); i >= 0 {
		top = top[i:]
	}
	add(top)
	if b.name == "palette" || b.name == "help" {
		_, right, _ := strings.Cut(strings.Trim(rows[1], "│ "), "  ")
		add(right)
	}
	add(rows[len(rows)-1])
	return out
}

// onEdges is all there is on a box's edges beside its title: the key that goes
// to what needs A from anywhere, the palette's vim mode, and when a side view
// is from.
var onEdges = []string{"^⇧g what needs you", "normal", "from the agent, 14:02", "×"}

// outOfSight is how many of the settings page's rows are past its ends, which
// is on its bottom edge.
var outOfSight = regexp.MustCompile(`^(\d+ more above)?( · )?(\d+ more below)?$`)

// hintsAbove are the hints drawn in the window above the bottom bar: any of
// hints, any hintKeys, and anything on a box's edge but onEdges
// and outOfSight. but is what's drawn there that isn't a hint.
func hintsAbove(h *harness, hints []Hint, but ...string) []string {
	var found []string
	look := func(text string) {
		for _, s := range but {
			text = strings.ReplaceAll(text, s, " | ")
		}
		found = append(found, hintKeys.FindAllString(text, -1)...)
		for _, hint := range hints {
			found = append(found, hintIn(hint).FindAllString(text, -1)...)
		}
	}
	// The window's rows, for what's in no box, then each box whole.
	for _, row := range strings.Split(h.plain(), "\n")[:h.m.shellLayout().Bar.Y] {
		look(oneLine(row))
	}
	for _, b := range drawnBoxes(h) {
		look(oneLine(b.text))
		for _, s := range b.edgeText() {
			if !slices.Contains(onEdges, s) && !outOfSight.MatchString(s) {
				found = append(found, b.name+"'s edge: "+s)
			}
		}
	}
	return found
}

// The bottom bar's hints are only there: no block, pop-up or float draws one
// for what's selected in it, and the bar draws them.
//
// The forum and the board are programs in a tab, which send theirs to the bar:
// TestHints in internal/forumview and internal/boardview checks them.
func TestNoHintIsDrawnOutsideTheBar(t *testing.T) {
	type state struct {
		name  string
		open  func(*testing.T) *harness
		bar   string   // what the bar has to say, "" for nothing
		but   []string // what's drawn above it that isn't a hint
		owner string   // whose file its hints are in while they're still there
	}
	with := func(h *harness, id BlockID, keys ...string) *harness {
		h.m.Focus(id)
		h.press(keys...)
		return h
	}
	focused := func(id BlockID, keys ...string) func(*testing.T) *harness {
		return func(t *testing.T) *harness { return with(shellWindow(t), id, keys...) }
	}
	narrow := func(w int, id BlockID, keys ...string) func(*testing.T) *harness {
		return func(t *testing.T) *harness { return with(narrowWindow(t, w), id, keys...) }
	}
	vimOff := func(open func(*testing.T) *harness) func(*testing.T) *harness {
		return func(t *testing.T) *harness {
			h := open(t)
			h.m.set.Vim = false
			return h
		}
	}
	scrolled := func(id BlockID) func(*testing.T) *harness {
		return func(t *testing.T) *harness {
			h := shellWindow(t)
			withHistory(h, "b2")
			h.m.Focus(id)
			h.update(wheelUp())
			if !h.m.scrolledBack() {
				t.Fatal("not scrolled back")
			}
			return h
		}
	}
	unhinted := func(open func(*testing.T) *harness) func(*testing.T) *harness {
		return func(t *testing.T) *harness {
			h := open(t)
			h.m.set.KeyHints = false
			return h
		}
	}
	picking := func(tab string, keys ...string) func(*testing.T) *harness {
		return func(t *testing.T) *harness {
			h := moveWindow(t, "5K1")
			cursorTo(t, h, tab)
			h.press("m")
			h.press(keys...)
			if !pickerUp(h) {
				t.Fatal("the move picker isn't up")
			}
			return h
		}
	}
	topLevel := func(id BlockID) func(*testing.T) *harness {
		return func(t *testing.T) *harness {
			return with(colWindow(t, []protocol.TabInfo{{ID: "a", Name: "a"}}, nil, ""), id)
		}
	}
	const (
		everything = "⏎ open · j/k move · esc back to session"
		projects   = "⏎ sessions · n new project · r rename · a archive · . settings · j/k move · esc back"
		noProjects = "⏎ sessions · n new project · j/k move · esc back to session"
		session    = "⏎ open · o record · space peek · x close · r rename · m to project · j/k move · esc back"
		terminal   = "^b more keys · ^⌥p palette · ^⇧? help"
		back       = "↑ 3 lines back  "
	)
	// A session in some of these lists is called "5J1 Esc back to Claude", cut
	// short where there's no room, and another says it's doing that.
	session5J1 := []string{"5J1 Esc", "● Esc", "esc back to C"}
	// "Rename tab ^b r" in the palette, with "Close tab" on the row under it.
	renameThenClose := []string{"^b r Close tab"}
	states := []state{
		{name: "the terminal", open: focused(BlockTerminal), bar: terminal},
		{name: "Everything", open: focused(BlockEverything), bar: everything},
		{name: "Projects", open: focused(BlockProjects), bar: projects},
		{name: "a project being named", open: focused(BlockProjects, "n"), bar: "⏎ create · esc cancel"},
		{name: "a project being renamed", open: focused(BlockProjects, "r"), bar: "⏎ rename · esc cancel"},
		// Its y and n are the question's answers, as in a yes/no box.
		{name: "a project to archive", open: focused(BlockProjects, "a"), bar: "y archive · n keep it", but: []string{"? y / n"}},
		{name: "no projects", open: topLevel(BlockProjects), bar: noProjects},
		{name: "a project's list", open: focused(BlockList), bar: session},
		{name: "a session being renamed", open: focused(BlockList, "r"), bar: "⏎ save · esc cancel"},
		{name: "the top level's list", open: topLevel(BlockList), bar: "⏎ open · space peek · x close · r rename · m to project · j/k move · esc back"},
		{name: "Everything's lists", open: func(t *testing.T) *harness { return with(everythingWindow(t), BlockList) }, bar: session, but: session5J1},
		{name: "the Session block", open: focused(BlockSession), bar: "⏎ open · o record · d what it decides · x close · k back to list · esc back to session"},
		{name: "search", open: func(t *testing.T) *harness { return searchFrom(t, "t1", BlockList) }, bar: "⏎ go to it · tab next group · ↑/↓ move · esc cancel", but: session5J1},
		{name: "the palette", open: focused(BlockTerminal, "ctrl+alt+p"), bar: "⏎ go · tab next group · ^j/k move · ⌥t open only · ⌥s closed only · esc esc close", but: renameThenClose},
		{name: "the palette, normal mode", open: focused(BlockTerminal, "ctrl+alt+p", "esc"), bar: "⏎ go · tab next group · j/k move · ⌥t open only · ⌥s closed only · esc close", but: renameThenClose},
		{name: "help", open: focused(BlockTerminal, "ctrl+shift+?"), bar: "/ search · j/k scroll · ^d/u half · esc close"},
		{name: "help, searching", open: focused(BlockTerminal, "ctrl+shift+?", "/"), bar: "⏎ find · esc esc cancel"},
		{name: "the move picker", open: picking("5J1"), bar: "⏎ move here · ↑/↓ move · esc cancel", but: session5J1},
		{name: "the move picker, a short title", open: picking("2F1"), bar: "⏎ move here · ↑/↓ move · esc cancel", but: session5J1},
		{name: "the move picker, naming", open: picking("5J1", "q", "q", "enter"), bar: "⏎ create · esc cancel", but: session5J1},
		{name: "a popover", open: showPeek, bar: terminal + " · esc close"},

		{name: "the strip, Projects", open: narrow(130, BlockProjects), bar: "⏎ sessions · ", but: session5J1},
		{name: "the strip, column 2", open: narrow(120, BlockList), bar: "⏎ open · o record · space peek · x close · ", but: session5J1},
		{name: "column 1 out over the rail", open: narrow(100, BlockProjects), bar: strings.Replace(projects, " · . settings", "", 1), but: session5J1},
		{name: "column 2 out over the rail", open: narrow(100, BlockList), bar: "⏎ open · o record · space peek · x close · ", but: session5J1},
		{name: "column 1 sliding out", open: func(t *testing.T) *harness {
			h := narrowWindow(t, 100)
			now := col1Now
			h.m.now = func() time.Time { return now }
			h.m.set.Motion = "on"
			h.press("ctrl+shift+b")
			now = now.Add(30 * time.Millisecond)
			if h.m.slide == nil {
				t.Fatal("no column is sliding out")
			}
			return h
		}, bar: "⏎ ", but: session5J1},

		{name: "Everything, vim off", open: vimOff(focused(BlockEverything)), bar: "⏎ open · ↑/↓ move · esc back to session"},
		{name: "Projects, vim off", open: vimOff(focused(BlockProjects)), bar: "⏎ sessions · n new project · r rename · a archive · . settings · ↑/↓ move · esc back"},
		{name: "a project's list, vim off", open: vimOff(focused(BlockList)), bar: "⏎ open · o record · space peek · x close · r rename · m to project · ↑/↓ move · esc back"},
		{name: "the Session block, vim off", open: vimOff(focused(BlockSession)), bar: "⏎ open · o record · d what it decides · x close · ↑ back to list · esc back to session"},
		{name: "pins, vim off", open: vimOff(pinsOpen), bar: "⏎ open · d delete · ↑/↓ move · esc close"},
		{name: "tab history, vim off", open: vimOff(historyHarness), bar: "⏎ reopen · ↑/↓ move · esc close"},
		{name: "settings, vim off", open: vimOff(settingsOn("Icons in notifications and history")), bar: "type to find · ↑/↓ move · ←/→ change · ⏎ go into it"},

		{name: "scrolled back, the terminal", open: scrolled(BlockTerminal), bar: "↑ 3 lines back · any key goes back down"},
		{name: "scrolled back, Everything", open: scrolled(BlockEverything), bar: back + everything},
		{name: "scrolled back, Projects", open: scrolled(BlockProjects), bar: back + "⏎ sessions · n new project · r rename · a archive · . settings · j/k move · esc back"},
		{name: "scrolled back, column 2", open: scrolled(BlockList), bar: back + "⏎ open · o record · space peek · x close · r rename · m to project · j/k move · esc back"},

		{name: "the side view", open: func(t *testing.T) *harness { return inSide(t, 200, sideWide) },
			bar: "j/k scroll · x close · z bigger · h left · l right · esc back"},
		{name: "the side view over the session", open: func(t *testing.T) *harness { return inSide(t, 130, "the plan") },
			bar: "j/k scroll · x close · esc back"},
		// The session's title has ^b v beside the view's name: it opens the
		// view from anywhere, as ^⇧g does what needs A.
		{name: "a hidden side view", open: func(t *testing.T) *harness {
			h := sideHarness(t)
			h.resize(130, 40)
			h.sideOpens("Plan", "the plan", 1)
			at(t, h, "◫ Plan ^b v")
			return h
		}, bar: terminal},
		{name: "scrolled back, the side view", open: func(t *testing.T) *harness {
			h, _ := scrolledSide(t, "the plan")
			return h
		}, bar: "j/k scroll · x close · z bigger · esc back"},

		{name: "keyHints off, the terminal", open: unhinted(focused(BlockTerminal))},
		{name: "keyHints off, Projects", open: unhinted(focused(BlockProjects))},
		{name: "keyHints off, column 2", open: unhinted(focused(BlockList))},
		{name: "keyHints off, pins", open: unhinted(pinsOpen), bar: "⏎ open · d delete · j/k move · esc close"},
		{name: "keyHints off, a popover", open: unhinted(showPeek), bar: "esc close"},

		{name: "a session's record", bar: "tab links · d decisions · y copy it all · j/k scroll · esc close", but: session5J1, open: func(t *testing.T) *harness {
			h := recordWindow(t, "5K1", sessionTabs())
			h.press("ctrl+shift+o")
			return h
		}},
		{name: "a plugin's space", bar: "^b D close · " + terminal, open: func(t *testing.T) *harness {
			h := spaceWindow(t, "a1")
			h.press("ctrl+b", "D")
			return h
		}},
		{name: "the main harness", bar: "^t new shell · ^⇧n next tab · ^⇧p previous tab · ^b more keys · ^⌥p palette · ^| close", open: func(t *testing.T) *harness {
			h := mainWindow(t, "")
			h.press("ctrl+space")
			return h
		}},
		{name: "the project float, on a shell", bar: "^t new shell · ^b x close shell · ^⇧n next tab · ^⇧p previous tab · ^x copy mode · ^b more keys · ^⌥p palette · ^⇧? help · ^\\ close", open: func(t *testing.T) *harness {
			h := listWindow(t, "a1")
			bring(h, ownShell("s1", "pa", "zsh", 20), pinOf("p1", "a1", "pin1", "panic: oops", 21))
			h.m.goToShell("s1")
			return h
		}},
		{name: "the project float, on Notes", bar: "^t new shell · ^⇧n next tab · ^⇧p previous tab · ^x copy mode · ^b more keys · ^⌥p palette · ^⇧? help · ^\\ close", open: onFixed("notes")},
		{name: "the project float, on Forum", bar: "n new post · esc back · ^t new shell · ^⇧n next tab · ^⇧p previous tab · ^x copy mode · ^b more keys · ^⌥p palette · ^⇧? help · ^\\ close", open: onFixed("forum")},
		{name: "the project float, on Board", bar: "n new post · esc back · ^t new shell · ^⇧n next tab · ^⇧p previous tab · ^x copy mode · ^b more keys · ^⌥p palette · ^⇧? help · ^\\ close", open: onFixed("board")},
		{name: "the notifications", bar: "⏎ go to it · j/k move · esc close · ^t new shell", open: func(t *testing.T) *harness {
			h := noteListHarness(t)
			h.press("ctrl+b", "N")
			return h
		}},
	}
	for _, s := range append(modeStates(), placeStates()...) {
		st := state{name: s.name, open: s.open, bar: s.want}
		switch s.name {
		case "question":
			st.but = []string{"y update it n / esc not now"} // its answers
		case "settings, a new prefix, waiting":
			st.but = []string{"or esc, which"} // what the key can't be
		case "offer":
			st.but = []string{"v View", "e Edit"} // its choices
		case "no pins":
			st.but = []string{"Select text in copy mode (ctrl+x) and press p."} // how to make one, elsewhere
		}
		states = append(states, st)
	}
	for _, s := range states {
		t.Run(s.name, func(t *testing.T) {
			if s.owner != "" {
				t.Skip("its hints are still drawn: " + s.owner)
			}
			h := s.open(t)
			if h.m.helpUp() {
				h.m.helpLines().lines = []string{} // help itself is about the keys
			}
			row := strings.Join(strings.Fields(shellBarText(h)), " ")
			if want := strings.Join(strings.Fields(s.bar), " "); !strings.Contains(row, want) {
				t.Errorf("the bar is %q, want %q in it", row, want)
			}
			if s.bar == "" && hintKeys.MatchString(row) {
				t.Errorf("the bar is %q, want no hints", row)
			}
			but := append([]string{"^⇧? help"}, s.but...) // column 1's foot
			if found := hintsAbove(h, h.m.barHints(), but...); len(found) > 0 {
				t.Errorf("drawn above the bar: %q\nthe bar: %q\n%s", found, row, h.plain())
			}
		})
	}
}

// onFixed opens the project's float on its tab called name. The forum's and
// the board's programs say which of their keys work, and the notes' doesn't.
func onFixed(name string) func(t *testing.T) *harness {
	return func(t *testing.T) *harness {
		h := listWindow(t, "b1")
		tab := fixedTabOf("x", name, "pb")
		if name != "notes" {
			tab.Hints = []protocol.TabHint{{Key: "n", Label: "new post", Press: "n"}, {Key: "esc", Label: "back", Press: "esc"}}
		}
		bring(h, tab)
		h.m.OpenScope(ProjectFloat, name)
		if hints := h.m.barHints(); hints[len(hints)-1] != (Hint{Key: `^\`, Label: "close", Action: keys.Float}) {
			t.Errorf("the last hint is %+v, want the key that closes the float", hints[len(hints)-1])
		}
		return h
	}
}
