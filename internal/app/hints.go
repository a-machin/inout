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
)

// hintSep goes between two hints in the bottom bar.
const hintSep = " · "

// barHints are the bottom bar's buttons: the mode's while it has its own,
// else the open float's, the focused block's, or the terminal's while it has
// focus.
func (m *Model) barHints() []Hint {
	if hs, ok := m.modeHints(); ok {
		return hs
	}
	if f := m.popover(); f != nil {
		return m.popoverHints(f)
	}
	if f := m.shell.float; f != nil {
		return f.Hints(m)
	}
	if b := m.blockAt(m.shell.focus); b != nil {
		return b.Hints(m)
	}
	return m.terminalHints()
}

// popover is the open float when it's a plugin's popover, else nil.
func (m *Model) popover() *spaceFloat {
	if f := m.openSpaceFloat(); f != nil && f.kind == spacePopover {
		return f
	}
	return nil
}

// popoverHints are popover f's hints: the key that closes it, and with
// keyHints on the window's. That's its own key, which f.Hints has first, or
// esc at the end when it has none. Its box has no border text to say so.
func (m *Model) popoverHints(f *spaceFloat) []Hint {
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
		return m.confirm.hints(), true
	case modeRename:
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
	case modeProjectPicker:
		return m.dropHints("switch", len(m.picker.rows)), true
	case modePluginList:
		return m.pluginListHints(), true
	case modePluginInput:
		return fieldHints("ok"), true
	case modeSettings:
		return m.settingsHints(), true
	}
	return nil, false
}

// fieldHints are the hints while A types in a field: the keys that aren't
// typing, enter doing what do says.
func fieldHints(do string) []Hint {
	return []Hint{{Key: "⏎", Label: do, Press: "enter"}, {Key: "esc", Label: "cancel", Press: "esc"}}
}

// hintsShown reports whether the bottom bar shows its hints now: it has no
// text in their place (barText), and keyHints is on or they're ownHints.
func (m *Model) hintsShown() bool {
	_, instead := m.barText()
	return !instead && (m.set.KeyHints || m.ownHints())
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
// for the last, the way out, which always stays.
func fitHints(hs []Hint, room int) []Hint {
	for len(hs) > 1 && hintsWidth(hs) > room {
		n := len(hs)
		hs = append(hs[:n-2:n-2], hs[n-1])
	}
	return hs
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

// barParts is the bottom bar's text as it fits: what comes before the hints
// (with the gap after it), the hints, and the waiting counts after them.
// Short of room the hints give way to the rest, but for the first (the main
// key) and the last (the way out): the counts go for those, then what comes
// before is cut. How far the tab is scrolled back is only there when it fits
// beside them all. The terminal's hints are keys that work anywhere, none of
// them a way out, so a notice is only cut for the last of those.
func (m *Model) barParts() (lead string, hints []Hint, counts string) {
	lead, gap := m.barLead()
	back := m.barScrolled()
	counts = m.barCounts()
	if m.hintsShown() {
		hints = m.barHints()
	}
	w := m.shellLayout().Bar.W
	room := w // what's left for lead
	if n := len(hints); n > 0 {
		keep := hints[n-1:]
		if n > 1 && (m.mode != modeTab || !m.terminalKeys() || m.popover() != nil) {
			keep = []Hint{hints[0], hints[n-1]}
		}
		room = max(w-hintsWidth(keep)-ansi.StringWidth(gap), 0)
	}
	if n := ansi.StringWidth(counts) + 2; counts != "" && ansi.StringWidth(lead) <= room-n {
		w, room = w-n, room-n
	} else {
		counts = ""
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

// hintsText is the hints as the bottom bar draws them: each key in the
// accent colour then its label, muted, with hintSep between.
func (m *Model) hintsText() string {
	_, hints, _ := m.barParts()
	return m.drawHints(hints)
}

func (m *Model) drawHints(hints []Hint) string {
	keyStyle := lipgloss.NewStyle().Foreground(m.theme.Accent)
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
		if lead, hints, _ := m.barParts(); lead != before || !slices.Equal(hints, was) {
			m.barChanged = m.now()
		}
		return cmd
	}
	if cmd, ok := m.badgeCommandAt(x); ok && !m.popupMode() {
		m.runPlugin(cmd)
	}
	return nil
}

// badgeCommandAt is the plugin command of the badge drawn at window
// column x of the bottom bar, from the positions barRow drew them at;
// false when x is on no badge or the badge has no command (a strip
// decoration's).
func (m *Model) badgeCommandAt(x int) (string, bool) {
	bar := m.shellLayout().Bar
	_, spans := m.barRow()
	for _, sp := range spans {
		if at := bar.X + sp.x; x >= at && x < at+sp.w {
			return sp.cmd, sp.cmd != ""
		}
	}
	return "", false
}

// runHint does what hint h's key does. One with Press is pressed, so the mode
// or the open float handles it as if A typed it. One with an Action runs
// through the focused block's Do first, then the shell's and the window's
// actions; with a float open it's the window's, as the block under it isn't
// asked. A hint with neither (j/k move: two keys) does nothing. The click
// itself never moves focus; the action may (esc back goes to the terminal).
func (m *Model) runHint(h Hint) tea.Cmd {
	if h.Press != "" {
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

// pressHint presses the key called name. With vim on, the first esc in a
// field only ends its insert mode: a click on "esc cancel" presses it again,
// so it does what it says.
func (m *Model) pressHint(name string) tea.Cmd {
	field := m.openField()
	cmd := m.key(keyPress(name))
	if name == "esc" && field != nil && m.openField() == field {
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
	case m.mode == modeSettings:
		return m.settingsPage.input
	case m.mode != modeTab:
		return nil
	case m.paletteUp():
		return m.palette.input
	case m.helpUp():
		return m.help.search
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
