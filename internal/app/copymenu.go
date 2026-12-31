package app

// This file is the copy menu: prefix q, then a letter copies one thing about
// the session in front that needn't be on screen, where prefix h (grab.go) is
// for what is. The branch and folder are in the window already. The last
// answer and the last link are the server's to read, asked for as it opens.

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

const copyMenuTitle = " Copy "

// copyMenuWidth is the most of each thing that's shown.
const copyMenuWidth = 48

// copyMenu is the menu while it's up.
type copyMenu struct {
	tab  string // the terminal it's for
	ask  string // the ask to the server, "" once it's answered
	sel  int
	want string // the letter pressed before what it copies came

	answer, link string
	shows        string // the answer's start, as the menu shows it
	prefixed     bool   // the prefix was pressed, so the next key may be its own
}

// copyRow is one thing to copy. none says there isn't one, and coming that the
// server hasn't said yet.
type copyRow struct {
	key, label, what, text, none string
	shows                        string // of text, when it isn't shown as it is
	coming                       bool
}

// openCopyMenu is the copy menu's key.
func (m *Model) openCopyMenu() {
	if m.screens[m.termID()] == nil || m.link != linkUp || m.nothingOpenTerm() {
		m.notice = "There's nothing to copy here"
		return
	}
	m.reqSeq++
	c := &copyMenu{tab: m.termID(), ask: "copy-" + strconv.Itoa(m.reqSeq)}
	m.copyMenu, m.mode, m.popupShown = c, modeCopyMenu, false
	m.send(protocol.Message{Type: protocol.TypeToCopy, ID: c.ask, Tab: c.tab})
}

// closeCopyMenu takes the menu down.
func (m *Model) closeCopyMenu() {
	m.copyMenu = nil
	if m.mode == modeCopyMenu {
		m.mode = modeTab
	}
}

// copyRows are the menu's rows.
func (m *Model) copyRows() []copyRow {
	c := m.copyMenu
	t, ok := m.tabInfo(c.tab)
	if !ok {
		t, _ = m.toastTab(c.tab) // a float's
	}
	answer := copyRow{key: "a", label: "Last answer", what: "the last answer", text: c.answer, shows: c.shows, none: "There's no answer here to copy", coming: c.ask != ""}
	if otherAgent(t) {
		answer.none, answer.coming = unread(t), false
	}
	return []copyRow{
		answer,
		{key: "b", label: "Branch", text: t.Branch, none: "There's no branch here to copy"},
		{key: "f", label: "Folder", text: t.Cwd, none: "There's no folder here to copy"},
		{key: "l", label: "Last link", text: c.link, none: "There's no link here to copy", coming: c.ask != ""},
	}
}

// copyMenuKey is a key while the menu is up.
func (m *Model) copyMenuKey(k string) tea.Cmd {
	c := m.copyMenu
	if c.prefixed {
		c.prefixed = false
		if a, ok := m.keymap.AfterPrefix(k); ok && a == keys.CopyMenu {
			m.closeCopyMenu()
		}
		return nil // it's a key of the window's, not a letter of the menu
	}
	rows := m.copyRows()
	for _, r := range rows {
		if r.key == k {
			m.copyFromMenu(r)
			return nil
		}
	}
	if !m.set.Vim && (k == "j" || k == "k") {
		return nil // vim's moves
	}
	switch k {
	case "up", "k":
		c.sel = max(c.sel-1, 0)
	case "down", "j":
		c.sel = min(c.sel+1, len(rows)-1)
	case "esc", "q":
		m.closeCopyMenu()
	case "enter":
		m.copyFromMenu(rows[c.sel])
	case m.keymap.Prefix():
		c.prefixed = true
	}
	return nil
}

// copyFromMenu copies r's, once it has come.
func (m *Model) copyFromMenu(r copyRow) {
	switch {
	case r.coming:
		m.copyMenu.want = r.key
		return
	case r.text == "":
		m.notice = r.none
		return
	}
	m.closeCopyMenu()
	says := "Copied " + ansi.Truncate(cleanWhole(r.text), 60, "…")
	if r.what != "" {
		says = "Copied " + r.what
		if n := strings.Count(r.text, "\n") + 1; n > 1 {
			says += ", " + strconv.Itoa(n) + " lines"
		}
	}
	m.copySaying(r.text, "", says)
}

// toCopyArrived is the server's answer to the menu's ask. One for a menu that
// has gone is ignored.
func (m *Model) toCopyArrived(msg protocol.Message) {
	c := m.copyMenu
	if c == nil || c.ask == "" || msg.ID != c.ask {
		return
	}
	c.ask, c.answer, c.link = "", msg.Text, msg.Link
	c.shows = ansi.Truncate(cleanWhole(msg.Text), copyMenuWidth+1, "") // it can be long, and it's drawn often
	want := c.want
	c.want = ""
	for _, r := range m.copyRows() {
		if r.key == want {
			m.copyFromMenu(r)
		}
	}
}

// syncCopyMenu takes the menu down, after every update, once another terminal
// is in front or the server has gone. When that wasn't the user's doing, the
// letter they press next would go to whatever has the keys now, so their typing
// stops.
func (m *Model) syncCopyMenu(msg tea.Msg) {
	c := m.copyMenu
	if c == nil || m.mode == modeCopyMenu && c.tab == m.termID() && m.link == linkUp {
		return
	}
	m.closeCopyMenu()
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg:
	default:
		if m.stoppedAt.IsZero() {
			m.stopTyping("The copy menu closed")
		}
	}
}

// copyMenuBox draws the menu, as wide before the server answers as after.
func (m *Model) copyMenuBox() string {
	t := m.theme
	base, hi := lipgloss.NewStyle().Background(t.Raised), lipgloss.NewStyle().Background(t.Selected)
	tabW, _ := m.tabArea()
	const before = 16 // the key, its label and the gaps
	room := max(min(copyMenuWidth, tabW-4-before), 1)
	var rows []string
	for i, r := range m.copyRows() {
		on, said := base, base.Foreground(t.Muted)
		if i == m.copyMenu.sel {
			on, said = hi, hi.Foreground(t.Text)
		}
		text := r.shows
		if text == "" {
			text = cleanWhole(r.text)
		}
		switch {
		case r.coming:
			text = "…"
		case r.text == "":
			text = "nothing to copy"
		case r.key == "f":
			text = folder(text, m.home, room)
		}
		rows = append(rows, on.Foreground(t.Focus).Bold(true).Render(r.key)+on.Render("  ")+on.Foreground(t.Text).Render(fit(r.label, 13))+
			fitStyled(said.Render(ansi.Truncate(text, room, "…")), room, on))
	}
	return m.raisedBox(copyMenuTitle, "", rows)
}

// copyMenuRowAt is the row a click at x, y picks, or -1.
func (m *Model) copyMenuRowAt(x, y int) int {
	box := m.copyMenuBox()
	bx, by := m.centred(box)
	if j := y - by - 1; j >= 0 && j < len(m.copyRows()) && x > bx && x < bx+lipgloss.Width(box)-1 {
		return j
	}
	return -1
}

// copyMenuClick is a click while the menu is up: one outside it closes it.
func (m *Model) copyMenuClick(x, y int) {
	if j := m.copyMenuRowAt(x, y); j >= 0 {
		m.copyMenu.sel = j
		m.copyFromMenu(m.copyRows()[j])
		return
	}
	box := m.copyMenuBox()
	bx, by := m.centred(box)
	if !within(Rect{X: bx, Y: by, W: lipgloss.Width(box), H: lipgloss.Height(box)}, x, y) {
		m.closeCopyMenu()
	}
}

func copyMenuHints() []Hint {
	// Each thing's letter is on its row.
	return []Hint{{Key: "⏎", Label: "copy", Press: "enter"}, {Key: "↑/↓", Label: "move"}, {Key: "esc", Label: "close", Press: "esc"}}
}
