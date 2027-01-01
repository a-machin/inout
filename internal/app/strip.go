package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// stripTextWidth is the most columns one plugin's strip text takes.
const stripTextWidth = 40

// strip is the bottom row: what the app is waiting for, or the notice, the
// hints and what's waiting on A (barParts).
func (m *Model) strip() string {
	left, counts := m.barContent()
	if counts.atRight {
		left += "  " + counts.text
	}
	return strings.TrimSpace(left)
}

// barContent is the bar's left side and its counts, which end that side
// except the prompt for a blocked session, kept at the far right.
func (m *Model) barContent() (left string, counts barCount) {
	if text, ok := m.barText(); ok {
		text = lipgloss.NewStyle().Foreground(m.theme.Text).Render(text)
		if red := m.runawayLine(); red != "" {
			text = red + "  " + text
		}
		return text, barCount{}
	}
	lead, hints, counts := m.barParts()
	left = lead + m.drawHints(hints)
	if counts.atRight {
		return left, counts
	}
	if left != "" && counts.text != "" {
		left += "  "
	}
	return left + counts.text, counts
}

// barText is what the bottom bar says in place of its hints, if anything:
// that the server is unreachable, or how far the tab that has the keys is
// scrolled back. A popover's hints stay, as they say how it closes.
func (m *Model) barText() (string, bool) {
	switch {
	case m.link == linkReconnecting:
		return m.reconnectNotice(), true
	case m.link == linkUnreachable:
		return "Can't reach InOut's server. Still trying. q closes this window.", true
	case m.dropWords() != "":
		return "", false // barLead has them
	case m.mode == modeTab && m.scrolledBack() && m.terminalKeys() && m.popover() == nil:
		if len(m.promptsOf(m.termID())) > 0 {
			return m.scrolledText() + m.focusCount() + " · [ ] your prompts · any other key goes back down", true
		}
		return m.scrolledText() + m.focusCount() + " · any key goes back down", true
	}
	return "", false
}

// terminalKeys reports whether A's keys go to a terminal: the open session's,
// or the one in a float.
func (m *Model) terminalKeys() bool {
	if m.shell.float != nil {
		return m.openTabFloat() != nil
	}
	return m.blockAt(m.shell.focus) == nil
}

// barScrolled is how far the tab on screen is scrolled back, for the bottom
// bar to say before the hints: while a block or a popover has the keys, "" for
// no other time. The side view has the room for its hints, as the title of the
// session beside it says so.
func (m *Model) barScrolled() string {
	if m.mode != modeTab || !m.scrolledBack() || m.inSide() || m.sideCovers() || m.popover() == nil && (m.shell.float != nil || m.terminalKeys()) {
		return ""
	}
	return lipgloss.NewStyle().Foreground(m.theme.Muted).Render(m.scrolledText())
}

// barToItself reports whether the bottom bar has no badges or counts now: it
// has a text in place of its hints, or a mode that takes the whole bar.
func (m *Model) barToItself() bool {
	switch m.mode {
	case modeCopy, modeRename, modeOffer, modePluginPopup, modeSplitSide, modeCard, modeArrange, modeGrab, modeCopyMenu:
		return true
	}
	_, ok := m.barText()
	return ok
}

// barLead is what the bottom bar says before its hints, and the gap to them:
// the notice, then what mode it's in, where that has a name or a text of its
// own. The line about the prefix shows with keyHints off too, as A has just
// pressed it.
func (m *Model) barLead() (text, gap string) {
	t := m.theme
	plain := lipgloss.NewStyle().Foreground(t.Text)
	muted := lipgloss.NewStyle().Foreground(t.Muted)
	mode := lipgloss.NewStyle().Foreground(t.Focus).Bold(true)
	if m.mode == modeRename {
		words := m.fieldWords()
		shown, tag, _ := m.barField(m.input, len(words))
		tag += cmp.Or(m.refusedHelp(), m.carryHelp(ansi.StringWidth(words+shown+tag)))
		return mode.Render(strings.TrimSpace(words)) + " " + plain.Render(shown) + muted.Render(tag), "  "
	}
	if m.mode == modeCopy && m.copy.search != nil {
		shown, tag, _ := m.barField(m.copy.search, 1)
		return plain.Render("/"+shown) + muted.Render(tag), "  "
	}
	var parts []string
	if red := m.runawayLine(); red != "" {
		parts = append(parts, red)
	}
	if to, ok := m.dropTarget(); ok {
		if t, has := m.tabInfo(m.shell.dragged.Tab); has {
			name := m.projectName(to.Project)
			if to.Kind == col1Top {
				name = "Top level"
			}
			parts = append(parts, plain.Render("Move "+cleanWhole(sessionName(m.projects, t))+" to "+cleanWhole(name)))
		}
	}
	if words := m.dropWords(); words != "" {
		parts = append(parts, plain.Render(words))
	} else if notice := m.barNotice(); notice != "" {
		parts = append(parts, plain.Render(notice))
	} else if words := m.edgeWords(); words != "" {
		parts = append(parts, plain.Render(words))
	}
	if back := m.backBar(); back != "" {
		parts = append(parts, muted.Render(back))
	}
	gap = "  "
	switch m.mode {
	case modePrefix:
		// The popup above lists the keys; the bar says what is happening.
		parts = append(parts, muted.Render("prefix › waiting for a key"))
		gap = muted.Render(hintSep)
	case modeCopy:
		badge := " COPY "
		if m.stepping() {
			badge = " REWIND "
		}
		s := lipgloss.NewStyle().Foreground(t.Background).Background(t.CopyBadge).Bold(true).Render(badge)
		if says := m.rewindSays(); says != "" {
			s += " " + plain.Render(says)
		}
		if back := m.copy.base - m.viewTop(); back > 0 {
			s += " " + muted.Render("↑ "+strconv.Itoa(back))
		}
		parts = append(parts, s)
	case modeSplitSide:
		parts = append(parts, m.splitSideAsks(mode, plain))
	case modeCard:
		parts = append(parts, mode.Render(m.cardSays()))
	case modeArrange:
		parts = append(parts, mode.Render(m.arrangeSays()))
	case modeGrab:
		parts = append(parts, mode.Render(m.grabSays()))
	case modeCopyMenu:
		parts = append(parts, mode.Render("Copy"))
	case modeOffer:
		parts = append(parts, mode.Render("Offer"))
	case modePluginPopup:
		parts = append(parts, mode.Render("Popup"))
	}
	return strings.Join(parts, "  "), gap
}

// barFieldMin is the fewest columns a field in the bottom bar has before its
// "normal" goes to make room.
const barFieldMin = 12

// barField is the part of field in's text the bottom bar has room for, after
// its first before columns and with the hints after it, the tag that says
// it's in vim's normal mode ("" for not, or no room) and where the cursor is
// in the text.
func (m *Model) barField(in *Input, before int) (shown, tag string, cursor int) {
	hints, _ := m.modeHints()
	hints = m.escTwice(hints)
	room := m.shellLayout().Bar.W - before - 2 - hintsWidth(hints)
	if t := "  normal"; m.set.Vim && in.Normal() && room-len(t) >= barFieldMin {
		tag = t
		room -= len(t)
	}
	shown, cursor = settingsInputView(in, max(room, 1))
	return shown, tag, cursor
}

// barCount is what the bar says is waiting. spans are its buttons, x within
// text; atRight puts it at the bar's far right.
type barCount struct {
	text    string
	spans   []barSpan
	atRight bool
}

// add puts a button reading s after what's there.
func (c *barCount) add(s string, span barSpan) {
	if s == "" {
		return
	}
	if c.text != "" {
		c.text += "  "
	}
	span.x, span.w = ansi.StringWidth(c.text), ansi.StringWidth(s)
	c.text += s
	c.spans = append(c.spans, span)
}

// barCounts is what the bar says in room columns besides its hints: what an
// agent has just opened, that focus mode is on, then what's waiting.
func (m *Model) barCounts(room int) barCount {
	// How many need the user elsewhere has its room before a long name does.
	kept := 0
	if s := m.waitingOutside().words(); s != "" {
		kept = ansi.StringWidth(s) + 2
	}
	return m.withOpened(m.withFocus(m.waitingCounts(room-kept), room), room)
}

// ownKeysWork reports whether InOut's own keys do anything now: a list, a question
// box, the palette and help take every key.
func (m *Model) ownKeysWork() bool {
	_, own := m.modeHints()
	return !own && !m.paletteUp() && !m.helpUp()
}

// saysKeys is whether what's drawn over the window names its keys. After the prefix
// they stay, as they'd only flicker.
func (m *Model) saysKeys() bool { return m.mode == modePrefix || m.ownKeysWork() }

// waitingCounts is how many tabs and decisions are waiting, at any width, each
// with the key that goes to it while that key works.
func (m *Model) waitingCounts(room int) barCount {
	var out barCount
	if m.barToItself() {
		return out
	}
	keyStyle := lipgloss.NewStyle().Foreground(m.theme.Focus)
	_, own := m.modeHints()
	keysShown := m.set.KeyHints && m.ownKeysWork()
	here := m.here() // the session ^⇧g leaves out, so the two agree
	decisions, command := m.decisionsWaiting(keyStyle, keysShown)
	if been := m.beenAway(); been != "" && !m.topShown() {
		// With no top bar this is the only place that goes on saying it.
		if k := m.rowKey(keys.CatchUp); k != "" && keysShown {
			been += " " + k
		}
		if w := ansi.StringWidth(been); w+40 <= room {
			out.add(lipgloss.NewStyle().Foreground(m.theme.Muted).Render(been), barSpan{away: true})
			room -= w + 2
		}
	}
	if !own && !m.popupMode() && !m.notesShowing() && m.shownToast() == nil {
		left := room
		if decisions != "" {
			left -= ansi.StringWidth(decisions) + 2
		}
		if prompt := m.decisionPrompt(here, left, keysShown && !m.showKeyed()); prompt != "" {
			out.atRight = true
			out.add(prompt, barSpan{jump: true})
			out.add(decisions, barSpan{cmd: command})
			return out
		}
	}
	if count, n := m.waitingMark(here); n > 0 {
		if k := m.keymap.KeyFor(keys.GoToNeedsYou); k != "" && keysShown && !m.showKeyed() {
			count += " " + keyStyle.Render(shortKey(k)) + " " + lipgloss.NewStyle().Foreground(m.theme.Muted).Render(goVerb(n))
		}
		out.add(count, barSpan{jump: true})
	}
	out.add(decisions, barSpan{cmd: command})
	out.atRight = out.text != ""
	return out
}

// waitingMark is how many tabs wait for the user from here, as the bar says it, and
// the number.
func (m *Model) waitingMark(here string) (string, int) {
	waiting := m.waiting()
	if tab, ok := m.tabInfo(here); ok && decisionBlocked(tab) && len(tab.Attention) == 1 && tab.State != "needs_you" && tab.State != "error" {
		waiting-- // the only reason to jump here is already visible
	}
	n, mark := waiting, "● "
	if n > 0 {
		if slices.ContainsFunc(m.focusTabs(m.allTabs), func(t protocol.TabInfo) bool { return t.ID != here && t.NeedsAttention() && decisionBlocked(t) }) {
			mark, n = "◆ ", m.waitingElsewhere(here) // as decisionPrompt has it
		}
	}
	return lipgloss.NewStyle().Foreground(m.theme.NeedsYou).Render(mark + strconv.Itoa(n) + " " + needYou(n)), n
}

// goVerb is what the key that goes to what needs A says, with n that do.
func goVerb(n int) string {
	if n == 1 {
		return "go to it"
	}
	return "go to next"
}

// decisionPrompt names one blocked session, or counts them. The key and the click both follow the usual queue.
func (m *Model) decisionPrompt(here string, room int, keysShown bool) string {
	blocked, name := 0, ""
	for _, t := range m.focusTabs(m.allTabs) {
		if t.ID == here || !t.NeedsAttention() {
			continue
		}
		if decisionBlocked(t) {
			blocked++
			name = tabLabel(t)
		}
	}
	if blocked == 0 {
		return ""
	}
	n := m.waitingElsewhere(here) // the key goes on to the rest
	text := "◆ " + strconv.Itoa(n) + " " + needYou(n)
	keyTo := func(n int) string {
		k := m.keymap.KeyFor(keys.GoToNeedsYou)
		if k == "" || !keysShown {
			return ""
		}
		muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
		return muted.Render(" · ") + lipgloss.NewStyle().Foreground(m.theme.Focus).Render(shortKey(k)) + muted.Render(" "+goVerb(n))
	}
	key := keyTo(n)
	if nameRoom := room - ansi.StringWidth("◆  needs you"+keyTo(1)); blocked == 1 && nameRoom >= 5 && name != "" {
		text, key = "◆ "+ansi.Truncate(name, min(nameRoom, 42), "…")+" needs you", keyTo(1)
	}
	if ansi.StringWidth(text+key) > room {
		key = ""
	}
	return lipgloss.NewStyle().Foreground(m.theme.NeedsYou).Render(text) + key
}

// stripBadges are the focused tab's plugin strip decorations, each cut to
// stripTextWidth columns with "…" and drawn in its plugin's colour.
func (m *Model) stripBadges() []string {
	tab, i := m.focusedTab()
	if i < 0 {
		return nil
	}
	var parts []string
	for _, d := range tab.Decorations {
		if d.Slot != "strip" {
			continue
		}
		text := ansi.Truncate(cleanLine(d.Text), stripTextWidth, "…")
		if text == "" {
			continue
		}
		parts = append(parts, lipgloss.NewStyle().Foreground(m.decorationColour(d.Style)).Render(text))
	}
	return parts
}

// waitingElsewhere is waiting without tab here.
func (m *Model) waitingElsewhere(here string) int {
	order := m.waitingOrder()
	if slices.Contains(order, here) {
		return len(order) - 1
	}
	return len(order)
}

// waiting is how many tabs are waiting on A: their Claude needs them, or
// lit the tab up, the floats' shells among them.
func (m *Model) waiting() int { return len(m.waitingOrder()) }

// shortKey writes a key the short way the strip uses: ^ for ctrl, ⌥ for
// alt, ⇧ for shift and ⌘ for super, in the Mac's order, so ctrl+shift+n/p is ^⇧n/p.
func shortKey(k string) string {
	parts := strings.Split(k, "+")
	if len(parts) < 2 || parts[len(parts)-1] == "" {
		return k
	}
	has := map[string]bool{}
	for _, p := range parts[:len(parts)-1] {
		has[p] = true
	}
	out := ""
	for _, mod := range []struct{ name, sign string }{{"ctrl", "^"}, {"alt", "⌥"}, {"shift", "⇧"}, {"super", "⌘"}} {
		if has[mod.name] {
			out += mod.sign
			delete(has, mod.name)
		}
	}
	if len(has) > 0 {
		return k // a modifier with no sign: leave it whole
	}
	return out + parts[len(parts)-1]
}

// keySigns says what shortKey's signs are, as the keyboard has them.
func keySigns(goos string) string {
	alt, super := "alt", "super"
	if goos == "darwin" {
		alt, super = "option", "cmd"
	}
	return "^ is ctrl, ⇧ shift, ⌥ " + alt + ", ⌘ " + super + ". ^b is ctrl+b."
}

// appLabel is the app's name: at the right of column 1's foot, and at
// the right end of the bottom bar while the columns are hidden.
const appLabel = "InOut Term"

// stripRow is the bottom bar as drawn (barRow).
func (m *Model) stripRow() string {
	row, _ := m.barRow()
	return row
}

// barSpan locates a clickable badge or the attention prompt in the bar.
type barSpan struct {
	x, w int
	cmd  string
	jump bool
	away bool // opens what happened while the user was away
	// opened goes to what an agent has just opened.
	opened bool
	// leave ends focus mode.
	leave bool
	// moment has it not say again today that it's a good moment to get up.
	moment bool
}

// barRow is the bottom bar as drawn, the shell's Bar wide, and where each
// plugin badge in it is, so a click finds the badge drawn there: strip's
// text at the left and, unless the bar is the mode's to itself, the plugin
// badges at the right in whatever room is left, two spaces clear of the text
// (badgesFitting cuts them from the left). While the columns are hidden
// (the bar spans the window) the app's name goes at the right end, after
// the badges, which give way before it does. Both go before any hint does.
func (m *Model) barRow() (string, []barSpan) {
	sh := m.shellLayout()
	s, counts := m.barContent()
	named := sh.Columns() || sh.Top.H > 0 // the app's name is elsewhere
	w := sh.Bar.W
	used := ansi.StringWidth(s)
	cut := m.hintsCut()
	room, label := w-used-2, ""
	var spans []barSpan
	at := func(x int) {
		for _, sp := range counts.spans {
			sp.x += x
			spans = append(spans, sp)
		}
	}
	if counts.atRight {
		pw := ansi.StringWidth(counts.text)
		at(w - pw)
		label, room = counts.text, room-pw-2
		if aw := ansi.StringWidth(appLabel) + 2; !named && aw <= room && !cut {
			label = lipgloss.NewStyle().Foreground(m.theme.Muted).Render(appLabel) + "  " + label
			room -= aw
		}
	} else if !named && ansi.StringWidth(appLabel) <= room && !cut {
		label = lipgloss.NewStyle().Foreground(m.theme.Muted).Render(appLabel)
		room -= ansi.StringWidth(appLabel) + 2
	}
	if !counts.atRight {
		at(used - ansi.StringWidth(counts.text))
	}
	right, badges := "", []barBadge(nil)
	if room > 0 && !m.barToItself() && !cut {
		right, badges = m.badgesFitting(room)
	}
	if right != "" && label != "" {
		right += "  "
	}
	right += label
	if line := m.momentLine(w - used - ansi.StringWidth(right) - 4); line != "" && !cut {
		// In what's left over, once the keys have made room (momentHints).
		x := w - ansi.StringWidth(right) - ansi.StringWidth(line)
		if right != "" {
			x -= 2
		}
		spans = append(spans, barSpan{x: x, w: ansi.StringWidth(line), moment: true})
		s += strings.Repeat(" ", x-used) + line
		used = x + ansi.StringWidth(line)
	}
	if right == "" {
		return fit(s, w), spans
	}
	x := w - ansi.StringWidth(right)
	for _, b := range badges {
		bw := ansi.StringWidth(b.text)
		spans = append(spans, barSpan{x: x, w: bw, cmd: b.cmd})
		x += bw + ansi.StringWidth(hintSep)
	}
	return fit(s+strings.Repeat(" ", max(w-used-ansi.StringWidth(right), 0))+right, w), spans
}

// terminalHints are the bottom bar's buttons while the terminal has focus:
// the prefix, the palette, Settings and help, each shown as its key is bound. The bar is
// short of room, so the palette has the first of its keys and never cmd+k.
func (m *Model) terminalHints() []Hint {
	prefix := Hint{Key: shortKey(m.keymap.Prefix()), Label: "more keys", Press: m.keymap.Prefix(), Anywhere: true}
	if m.topShown() {
		return []Hint{prefix} // the top bar has the rest
	}
	hs := []Hint{prefix, {Key: shortKey(paletteKeys(m.keymap)[0]), Label: "palette", Action: keys.Palette, Anywhere: true}}
	if k := m.rowKey(keys.Settings); k != "" && m.set.TopBar && m.h < layout.TopFrom { // too short for its button
		hs = append(hs, Hint{Key: k, Label: "settings", Action: keys.Settings, Anywhere: true, Spare: true})
	}
	if k := m.keymap.KeyFor(keys.Help); k != "" {
		hs = append(hs, Hint{Key: shortKey(k), Label: "help", Action: keys.Help, Anywhere: true})
	}
	return hs
}
