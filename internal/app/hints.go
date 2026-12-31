package app

// This file is the bottom bar's hints: the buttons it shows, which of them
// fit, how they're drawn and where, so a click lands on the hint drawn there,
// and what a click on one does. strip.go draws them from here, so the two
// can't drift apart.

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// hintSep goes between two hints in the bottom bar.
const hintSep = " · "

// barHints are the bottom bar's buttons: the mode's while it has its own,
// else the open float's, the focused block's, or the terminal's while it has
// focus. Those of the program A's keys go to come before the window's own,
// and without them when keyHints is off.
func (m *Model) barHints() []Hint { return m.momentHints(m.allBarHints()) }

func (m *Model) allBarHints() []Hint {
	hs := m.escTwice(m.ownBarHints())
	_, moded := m.modeHints()
	if !moded {
		if red := m.firstHints(); len(red) > 0 {
			if !m.set.KeyHints && !m.ownHints() && len(m.programHints()) == 0 {
				return red
			}
			// The rest give way to them, but for a float's way out.
			hs = slices.Clone(hs)
			for i := range hs {
				hs[i].Spare = i < len(hs)-1 || m.shell.float == nil
			}
			return append(red, hs...)
		}
	}
	if back, ok := m.listHint(); ok && !moded {
		return append([]Hint{back}, hs...)
	}
	// The way back from a go to its card, or from going to what needs A, comes
	// first.
	if p, _ := m.backToGoes(); p != nil && !moded && m.shell.float == nil && m.rowKey(keys.Return) != "" {
		return append([]Hint{{Key: m.rowKey(keys.Return), Label: "back to comparing", Action: keys.Return, Spare: true}}, hs...)
	}
	if moded || m.shell.float != nil || !m.saysWayBack() {
		return hs
	}
	t, ok := m.toastTab(m.reviewFrom)
	if !ok || m.rowKey(keys.Return) == "" {
		return hs
	}
	back := Hint{Key: m.rowKey(keys.Return), Label: "back to " + ansi.Truncate(cleanWhole(sessionName(m.projects, t)), 24, "…"), Action: keys.Return, Spare: true}
	return append([]Hint{back}, hs...)
}

// firstHints are those that come before all the others, with keyHints off too: the
// red line's, and how to answer what was asked here.
func (m *Model) firstHints() []Hint { return append(m.runawayHints(), m.asideHints()...) }

// escTwice is hs saying esc esc for the way out of a text field with vim's
// keys while A types in it: the first esc only ends the typing. A click on it
// still does both (pressHint).
func (m *Model) escTwice(hs []Hint) []Hint {
	field := m.openField()
	if field == nil || m.placeShowing() || !field.escStays() {
		return hs
	}
	if m.paletteUp() && m.palette.choosing != nil && field.Value() == "" {
		return hs // one goes back from a setting's choices, with nothing typed
	}
	hs = slices.Clone(hs)
	for i, h := range hs {
		if h.Press == "esc" && h.Tab == "" {
			hs[i].Key = "esc esc"
		}
	}
	return hs
}

func (m *Model) ownBarHints() []Hint {
	if hs, ok := m.modeHints(); ok {
		return hs
	}
	program := m.programHints()
	if f := m.openSpaceFloat(); f != nil {
		return append(program, m.spaceHints(f)...)
	}
	if len(program) > 0 {
		if !m.set.KeyHints {
			return program
		}
		if f := m.shell.float; f != nil {
			if s, ok := f.(*scopeFloat); ok && m.keysTab() == s.tab {
				if _, own := s.programTitle(m); own {
					return program
				}
			}
			return escLast(append(program, f.Hints(m)...))
		}
		return append(program, m.terminalHints()...)
	}
	if f := m.shell.float; f != nil {
		return f.Hints(m)
	}
	if b := m.blockAt(m.shell.focus); b != nil {
		return b.Hints(m)
	}
	hs := m.terminalHints()
	if k := m.rowKey(keys.PrevSession); m.topShown() && k != "" {
		hs = append(hs, Hint{Key: k, Label: "previous session", Action: keys.PrevSession, Anywhere: true})
	}
	return hs
}

// escLast is hs with a program's esc to close last, which is the one a bar
// short of room keeps.
func escLast(hs []Hint) []Hint {
	i := slices.IndexFunc(hs, func(h Hint) bool { return h.Tab != "" && h.Key == "esc" && h.Label == "close" })
	if i < 0 {
		return hs
	}
	esc := hs[i]
	return append(slices.Delete(hs, i, i+1), esc)
}

// programHints are the hints the program A's keys go to has sent, in a float
// or the terminal: none for a program that sends none, or when the keys go
// to no program. They're anyone's text, so they're made plain, and a click
// presses only what the keymap can name.
func (m *Model) programHints() []Hint {
	id := m.keysTab()
	if id == "" {
		return nil
	}
	var out []Hint
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.floats, m.panelTabs} {
		i := tabIndex(list, id)
		if i < 0 {
			continue
		}
		for _, h := range list[i].Hints {
			if key, _ := noneHidden(h.Key); strings.TrimSpace(key) == "" {
				continue // or it would be only the note of what was hidden
			}
			if label, _ := noneHidden(h.Label); strings.TrimSpace(label) == "" {
				continue
			}
			hint := Hint{Key: cleanLine(h.Key), Label: cleanLine(h.Label), Tab: id}
			if hint.Key == "" || hint.Label == "" {
				continue
			}
			if keys.ValidName(h.Press) {
				hint.Press = keys.CanonKey(h.Press)
			}
			out = append(out, hint)
		}
	}
	return out
}

// keysTab is the tab whose program A's keys go to now, "" for none: a mode, a
// block or a float of InOut's own has them, nothing is open, or they're kept
// for a tab that's coming.
func (m *Model) keysTab() string {
	if m.mode != modeTab || !m.terminalKeys() || m.keysNowhere() || m.shell.float == nil && m.forTab() {
		return ""
	}
	if m.dockKeys() {
		return m.dock.tab // the strip's program has them, and says which work
	}
	return m.termID()
}

// popover is the open float when it's a plugin's popover, else nil.
func (m *Model) popover() *spaceFloat {
	if f := m.openSpaceFloat(); f != nil && f.kind == spacePopover {
		return f
	}
	return nil
}

// spaceHints are plugin's float f's hints: the key that closes it, and with
// keyHints on the window's. That's its own key, which f.Hints has first, or
// esc at the end when it has none. Nothing on its border says so.
func (m *Model) spaceHints(f *spaceFloat) []Hint {
	hs := f.Hints(m)
	if f.closeKey == "" {
		hs = append(hs, Hint{Key: "esc", Label: "close", Press: "esc"})
		if !m.set.KeyHints {
			return hs[len(hs)-1:]
		}
	}
	if !m.set.KeyHints {
		return hs[:1]
	}
	return hs
}

// modeHints are the hints of the mode the window is in, and whether it has
// any: what had focus before a pop-up opened has no keys while it's up.
func (m *Model) modeHints() ([]Hint, bool) {
	switch m.mode {
	case modePrefix:
		return []Hint{{Key: "esc", Label: "cancel", Press: "esc"}}, true
	case modeConfirm:
		return m.confirmHints(), true
	case modeRename:
		if m.carrying != nil {
			hints := fieldHints("set")
			if m.shellLayout().Bar.W < carryNarrow && len(m.carryCosts()) > 0 {
				hints = hints[len(hints)-1:]
			}
			return hints, true
		}
		return fieldHints("save"), true
	case modeCopy:
		return m.copyHints(), true
	case modeOffer:
		return offerHints(), true
	case modePluginPopup:
		return m.pluginPop.hints(), true
	case modePins:
		return m.pinsHints(), true
	case modeTabHistory:
		return m.dropHints("reopen", len(m.closed)), true
	case modeOpened:
		return m.dropHints("go there", len(m.opened.rows)), true
	case modeSplitSide:
		return m.splitSideHints(), true
	case modeCard:
		return m.cardHints(), true
	case modeArrange:
		return m.arrangeHints(), true
	case modeGrab:
		return m.grabHints(), true
	case modeCopyMenu:
		return copyMenuHints(), true
	case modeAgentPicker:
		return m.dropHints("start", len(m.agents.rows)), true
	case modeProjectPicker:
		return m.dropHints("switch", len(m.picker.rows)), true
	case modePluginList:
		return m.pluginListHints(), true
	case modePluginInput:
		return fieldHints("ok"), true
	}
	return nil, false
}

// fieldHints are the hints while A types in a field: the keys that aren't
// typing, enter doing what do says.
func fieldHints(do string) []Hint {
	return []Hint{{Key: "⏎", Label: do, Press: "enter"}, {Key: "esc", Label: "cancel", Press: "esc"}}
}

// hintsShown reports whether the bottom bar shows its hints now: it has no
// text in their place (barText), and keyHints is on, they're ownHints or a
// program's, which says them nowhere else.
func (m *Model) hintsShown() bool {
	_, instead := m.barText()
	return !instead && (m.set.KeyHints || m.ownHints() || len(m.programHints()) > 0 || len(m.firstHints()) > 0)
}

// ownHints reports whether the hints are those of something A has opened to
// pick or answer one thing (a pop-up, a small float or popover, a field in a
// row). They
// show with keyHints off too, as nothing else says its keys.
func (m *Model) ownHints() bool {
	if _, ok := m.modeHints(); ok {
		return true
	}
	return m.popover() != nil || m.openTabFloat() == nil && (m.shell.float != nil || m.typing())
}

// fitHints is hs as they fit in room columns: they go from the right, but
// for the last, the way out, which always stays. With a program's among them
// the ones that work anywhere go before any of the rest, and then those
// marked Spare.
func fitHints(hs []Hint, room int) []Hint {
	if fromProgram(hs) {
		hs = dropHints(hs, room, func(h Hint) bool { return h.Anywhere })
	}
	hs = dropHints(hs, room, func(h Hint) bool { return h.Spare })
	for len(hs) > 1 && hintsWidth(hs) > room {
		n := len(hs)
		hs = append(hs[:n-2:n-2], hs[n-1])
	}
	return hs
}

// dropHints is hs less those goes says may go, from the right, until the rest
// fit in room columns.
func dropHints(hs []Hint, room int, goes func(Hint) bool) []Hint {
	hs = slices.Clone(hs)
	for i := len(hs) - 1; i >= 0 && hintsWidth(hs) > room; i-- {
		if goes(hs[i]) {
			hs = slices.Delete(hs, i, i+1)
		}
	}
	return hs
}

// fromProgram reports whether any of hs is a program's.
func fromProgram(hs []Hint) bool {
	return slices.ContainsFunc(hs, func(h Hint) bool { return h.Tab != "" })
}

// hintsWidth is how many columns hs take in the bottom bar.
func hintsWidth(hs []Hint) int {
	w := max(len(hs)-1, 0) * ansi.StringWidth(hintSep)
	for _, h := range hs {
		w += h.width()
	}
	return w
}

func (h Hint) width() int { return ansi.StringWidth(h.Key + " " + h.Label) }

// noticeBesideNeeds is a notice and how many sessions need the user, as they fit
// with no hints, when the notice would have pushed that out: it's the only sign of
// them where no card shows. Its own key goes first, then the end of the notice.
// Elsewhere than in a terminal, and beside a program's own keys, the hints have a
// way out, which stays.
func (m *Model) noticeBesideNeeds(lead string, counts barCount, room int) (string, barCount) {
	fits := func(c barCount, room int) bool {
		return c.text != "" && ansi.StringWidth(lead)+ansi.StringWidth(c.text)+2 <= room
	}
	if m.mode != modeTab || m.shell.float != nil || !m.terminalKeys() || len(m.firstHints()) > 0 || len(m.programHints()) > 0 || m.barToItself() || m.barNotice() == "" || m.waiting() == 0 || fits(counts, room) {
		return "", barCount{}
	}
	mark, n := m.waitingMark(m.here())
	if n <= 0 {
		return "", barCount{}
	}
	w := m.shellLayout().Bar.W
	if c := m.barCounts(w - ansi.StringWidth(lead) - 2); fits(c, w) {
		return lead, c
	}
	c := barCount{atRight: true}
	c.add(mark, barSpan{jump: true})
	return ansi.Truncate(lead, max(w-ansi.StringWidth(c.text)-2, 0), "…"), c
}

// barParts is the bottom bar's text as it fits: what comes before the hints
// (with the gap after it), the hints, and the waiting counts after them.
// Short of room the hints give way to the rest, but for the first (the main
// key) and the last (the way out): the counts go for those, then what comes
// before is cut. How far the tab is scrolled back is only there when it fits
// beside them all. The terminal's hints are keys that work anywhere, none of
// them a way out, so a notice is only cut for the last of those, and for none
// of them beside a program's.
func (m *Model) barParts() (lead string, hints []Hint, counts barCount) {
	lead, gap := m.barLead()
	back := m.barScrolled()
	if m.hintsShown() {
		hints = m.barHints()
	}
	w := m.shellLayout().Bar.W
	room := w // what's left for lead
	// The way back gives way before anything does (Spare).
	if firm := slices.DeleteFunc(slices.Clone(hints), func(h Hint) bool { return h.Spare }); len(firm) > 0 {
		n := len(firm)
		keep := firm[n-1:]
		if fromProgram(firm) {
			own := slices.DeleteFunc(slices.Clone(firm), func(h Hint) bool { return h.Anywhere })
			keep = own[:1]
			if len(own) > 1 {
				keep = []Hint{own[0], own[len(own)-1]}
			}
		} else if n > 1 && (m.mode != modeTab || !m.terminalKeys() || m.popover() != nil) {
			keep = []Hint{firm[0], firm[n-1]}
		}
		if _, moded := m.modeHints(); !moded && len(m.firstHints()) > 0 {
			keep = firm
		}
		room = max(w-hintsWidth(keep)-ansi.StringWidth(gap), 0)
		// The counts stay before all but the way out, where that is what
		// makes room for them.
		fits := func(room int) bool {
			c := m.barCounts(room - ansi.StringWidth(lead) - 2)
			if c.text == "" {
				return m.waitingOutside().n == 0 // or focus mode's count found no room
			}
			return ansi.StringWidth(lead) <= room-ansi.StringWidth(c.text)-2
		}
		if out := max(w-keep[len(keep)-1].width()-ansi.StringWidth(gap), 0); !fits(room) && fits(out) {
			room = out
		}
	}
	counts = m.barCounts(room - ansi.StringWidth(lead) - 2)
	if cut, c := m.noticeBesideNeeds(lead, counts, room); c.text != "" {
		return cut, nil, c
	}
	if n := ansi.StringWidth(counts.text) + 2; counts.text != "" && ansi.StringWidth(lead) <= room-n {
		w, room = w-n, room-n
	} else {
		counts = barCount{}
	}
	if back != "" {
		if with := strings.TrimPrefix(lead+"  "+back, "  "); ansi.StringWidth(with) <= room {
			lead = with
		}
	}
	if len(hints) == 0 {
		return lead, nil, counts
	}
	if lead != "" {
		lead = ansi.Truncate(lead, room, "…") + gap
	}
	return lead, fitHints(hints, w-ansi.StringWidth(lead)), counts
}

// hintsCut reports whether the bottom bar had no room for all its hints.
func (m *Model) hintsCut() bool {
	if !m.hintsShown() {
		return false
	}
	_, shown, _ := m.barParts()
	return len(shown) < len(m.barHints())
}

// drawHints is hints as the bottom bar draws them: each key in the accent
// colour on a cap then its label, muted, with hintSep between.
func (m *Model) drawHints(hints []Hint) string {
	keyStyle := lipgloss.NewStyle().Foreground(m.theme.Focus).Background(m.theme.KeyCap)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	var buttons []string
	for _, h := range hints {
		buttons = append(buttons, keyStyle.Render(h.Key)+" "+muted.Render(h.Label))
	}
	return strings.Join(buttons, muted.Render(hintSep))
}

// hintAt is the hint drawn at window column x of the bottom bar, its key
// or its label (the separators between are no hint's); false when the bar
// shows no hints or x is on none.
func (m *Model) hintAt(x int) (Hint, bool) {
	bar := m.shellLayout().Bar
	if x < bar.X || x >= bar.X+bar.W {
		return Hint{}, false
	}
	lead, hints, _ := m.barParts()
	at := bar.X + ansi.StringWidth(lead)
	if before, _, ok := strings.Cut(lead, undoTail); ok && m.placeShowing() {
		undo := Hint{Key: "^z", Label: "undo", Press: "ctrl+z"}
		if from := bar.X + ansi.StringWidth(before+hintSep); x >= from && x < from+undo.width() {
			return undo, true
		}
	}
	for _, h := range hints {
		if x >= at && x < at+h.width() {
			return h, true
		}
		at += h.width() + ansi.StringWidth(hintSep)
	}
	return Hint{}, false
}

// doubleClick is the longest between a double-click's two presses.
const doubleClick = 500 * time.Millisecond

// barPress is a left press at window column x of the bottom bar: a hint runs,
// and a plugin badge runs its command unless a pop-up has the clicks. When a
// hint's click changes the hints drawn or what's before them, another hint may
// now be where it was, so presses are ignored for a moment: the second of a
// double-click isn't for that one.
func (m *Model) barPress(x int) tea.Cmd {
	if m.now().Sub(m.barChanged) < doubleClick {
		return nil
	}
	if h, ok := m.hintAt(x); ok {
		before, was, _ := m.barParts()
		cmd := m.runHint(h)
		m.pressed.keyed = false // its key is this click's own
		if lead, hints, _ := m.barParts(); lead != before || !slices.Equal(hints, was) {
			m.barChanged = m.now()
		}
		return cmd
	}
	if m.popupMode() {
		return nil
	}
	bar := m.shellLayout().Bar
	_, spans := m.barRow()
	for _, sp := range spans {
		if at := bar.X + sp.x; x >= at && x < at+sp.w {
			if sp.jump {
				m.barChanged = m.now()
				return m.goToNeedsYou()
			}
			if sp.leave {
				m.barChanged = m.now()
				m.leaveFocus()
				return nil
			}
			if sp.moment {
				m.barChanged = m.now()
				m.stopMoments()
				return nil
			}
			if sp.away {
				m.barChanged = m.now()
				return m.openAway()
			}
			if sp.opened {
				m.barChanged = m.now()
				return m.awayFromHere(m.goToOpened)
			}
			if sp.cmd != "" {
				m.runPlugin(sp.cmd)
			}
			break
		}
	}
	return nil
}

// runHint does what hint h's key does. One with Press is pressed, so the mode
// or the open float handles it as if A typed it. One with an Action runs
// through the focused block's Do first, then the shell's and the window's
// actions; with a float open it's the window's, as the block under it isn't
// asked. A hint with neither (j/k move: two keys) does nothing. A program's is
// pressed in its tab. The click
// itself never moves focus; the action may (esc back goes to the terminal).
func (m *Model) runHint(h Hint) tea.Cmd {
	if h.Tab != "" {
		return m.pressInTab(h)
	}
	if h.Press != "" {
		if m.mode == modeConfirm && m.confirm.asked != "" {
			return m.answerAsk(h.Press) // as on its box
		}
		return m.pressHint(h.Press)
	}
	if h.Action == "" {
		return nil
	}
	if m.shell.float != nil {
		return m.do(h.Action)
	}
	if b := m.blockAt(m.shell.focus); b != nil {
		return m.listAction(b, h.Action, 1)
	}
	return m.do(h.Action)
}

// pressInTab presses h's key in the program that sent h, while its tab still
// has the keys. It's never one of the window's own keys there, whatever the
// program says it is. The float it's in hears of it first, as some keys mean
// something to it too (esc closes a popover whose program doesn't). What the
// key does may come late or leave the hints as they were, so presses wait a
// moment from now: the second one of a double-click isn't another key.
func (m *Model) pressInTab(h Hint) tea.Cmd {
	if h.Press == "" || m.keysTab() != h.Tab {
		return nil
	}
	m.notice, m.hintPressed, m.barChanged = "", m.now(), m.now()
	m.toLive()
	k := keyPress(h.Press)
	if f := m.shell.float; f != nil {
		if took, cmd := f.Key(m, k); took {
			return cmd
		}
	}
	m.sendKeyTo(h.Tab, k)
	return nil
}

// programHintsChanged follows a list of tabs from the server, was being the
// program's hints before it. New ones that come just after a click on an old
// one are under the mouse, as in barPress, so presses wait a moment again.
func (m *Model) programHintsChanged(was []Hint) {
	if m.now().Sub(m.hintPressed) < doubleClick && !slices.Equal(m.programHints(), was) {
		m.barChanged = m.now()
	}
}

// pressHint presses the key called name. With vim on, the first esc in a
// field only ends its insert mode: a click on "esc esc cancel" presses it
// again, so it does what it says. Copy mode's yy and pp are two presses too.
func (m *Model) pressHint(name string) tea.Cmd {
	m.clicking = true
	defer func() { m.clicking = false }()
	if m.mode == modeCopy && (name == "yy" || name == "pp") {
		cmd := m.key(keyPress(name[:1]))
		if m.mode == modeCopy { // else the second would go to the program
			cmd = tea.Batch(cmd, m.key(keyPress(name[1:])))
		}
		return cmd
	}
	if name == escTwice { // Settings' own, which knows when it takes two
		return tea.Batch(m.key(keyPress("esc")), m.key(keyPress("esc")))
	}
	field := m.openField()
	stops := m.escStops(field) || field != nil && field.escStays() // else what's still there has said why
	cmd := m.key(keyPress(name))
	if name == "esc" && stops && m.openField() == field {
		cmd = tea.Batch(cmd, m.key(keyPress(name)))
	}
	return cmd
}

// openField is the text field A's keys go to in a mode, the palette or help,
// nil for none.
func (m *Model) openField() *Input {
	switch {
	case m.mode == modeRename:
		return m.input
	case m.mode == modeCopy:
		return m.copy.search
	case m.mode == modePluginInput:
		return m.plugInput.input
	case m.mode != modeTab:
		return nil
	case m.paletteUp():
		return m.palette.input
	case m.helpUp():
		return m.help.search
	case m.placeShowing():
		if in := m.themesField(); in != nil {
			return in
		}
		return m.settingsPage.field()
	}
	return nil
}

// pressCodes are the keys a name stands for that aren't a character.
var pressCodes = map[string]rune{
	"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "space": tea.KeySpace,
	"backspace": tea.KeyBackspace, "delete": tea.KeyDelete, "insert": tea.KeyInsert,
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
}

// keyPress is the press of the key called name, as the keymap names keys
// ("enter", "d", "shift+tab", "ctrl+b").
func keyPress(name string) tea.KeyPressMsg {
	var k tea.Key
	for _, mod := range []struct {
		name string
		mod  tea.KeyMod
	}{{"ctrl+", tea.ModCtrl}, {"alt+", tea.ModAlt}, {"shift+", tea.ModShift}, {"meta+", tea.ModMeta}, {"hyper+", tea.ModHyper}, {"super+", tea.ModSuper}} {
		if rest, ok := strings.CutPrefix(name, mod.name); ok {
			k.Mod |= mod.mod
			name = rest
		}
	}
	var f int
	if code, ok := pressCodes[name]; ok {
		k.Code = code
	} else if n, _ := fmt.Sscanf(name, "f%d", &f); n == 1 && f >= 1 && f <= 20 {
		k.Code = tea.KeyF1 + rune(f-1)
	} else {
		k.Code, _ = utf8.DecodeRuneInString(name)
		if k.Mod == 0 {
			k.Text = name
		}
	}
	return tea.KeyPressMsg(k)
}
