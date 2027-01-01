package app

// This file is a plugin's popup: a centred box over the dimmed screen, with a
// title, a body and a row per choice, shown while the window is on the popup's
// tab. The box itself (choiceBox) takes any title, body and choices, so
// InOut's own y/n questions can use it too.

import (
	"image/color"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// popupBodyWidth is the widest a popup's body is wrapped to.
const popupBodyWidth = 56

// pluginPopup is a plugin's popup as it shows.
type pluginPopup struct {
	tab, id, title, body string
	plugin               string // whose it is
	choices              []protocol.Choice
	sel                  int       // the highlighted row
	shown                time.Time // when it showed, for the dead time on its keys
	typed                time.Time // when something was typed at it that wasn't for it, for the same on its answers
	// typing marks InOut asking whether a plugin may type the body into
	// the tab: the body is shown whole, and y does nothing while it can't be.
	typing bool
}

// typingTooBig is the yes row of a typing popup whose body doesn't fit.
const typingTooBig = "Make the window bigger to see all of it"

// typingFooter is on a typing popup's bottom edge, which, with its colour,
// a plugin's own popup can't have.
const typingFooter = " InOut asks first "

// message is the popup message that shows p again.
func (p *pluginPopup) message() protocol.Message {
	return protocol.Message{Type: protocol.TypePopup, Tab: p.tab, ID: p.id, Name: p.title, Text: p.body, Choices: p.choices, Open: true, Typing: p.typing, Plugin: p.plugin}
}

// popupArrived takes a plugin's popup message: open adds it to those waiting
// (the same id once only) and closed takes it away, whether showing or waiting.
func (m *Model) popupArrived(msg protocol.Message) {
	if !msg.Open {
		m.dropPopup(msg.ID)
		if m.pluginPop != nil && m.pluginPop.id == msg.ID {
			m.closePluginPopup()
		}
		return
	}
	if m.pluginPop != nil && m.pluginPop.id == msg.ID {
		return
	}
	for _, p := range m.pluginPops {
		if p.ID == msg.ID {
			return
		}
	}
	m.pluginPops = append(m.pluginPops, msg)
}

// dropPopup takes popup id out of those waiting.
func (m *Model) dropPopup(id string) {
	m.pluginPops = slices.DeleteFunc(m.pluginPops, func(p protocol.Message) bool { return p.ID == id })
}

// syncPluginPopup shows the next popup for the focused tab when nothing else
// is up, after every update. A popup showing goes back to waiting when the
// window is moved off its tab, and shows again when it comes back.
func (m *Model) syncPluginPopup() {
	if m.mode == modePluginPopup && m.pluginPop.tab != m.focused {
		m.pluginPops = append([]protocol.Message{m.pluginPop.message()}, m.pluginPops...)
		m.closePluginPopup()
	}
	if m.mode != modeTab || m.link != linkUp {
		return
	}
	i := slices.IndexFunc(m.pluginPops, func(p protocol.Message) bool { return p.Tab == m.focused && !m.boxWaits(p.Plugin) })
	if i < 0 {
		return
	}
	p := m.pluginPops[i]
	m.pluginPops = slices.Delete(m.pluginPops, i, i+1)
	m.mode = modePluginPopup
	body := cleanBody(p.Text)
	if p.Typing {
		// Every character counts: nothing is cut or trimmed.
		body = ansi.Strip(p.Text)
	}
	m.pluginPop = &pluginPopup{tab: p.Tab, id: p.ID, plugin: p.Plugin, title: cleanLine(p.Name), body: body,
		choices: p.Choices, shown: m.now(), typing: p.Typing}
	m.startEaseIn()
}

// closePluginPopup takes the popup down.
func (m *Model) closePluginPopup() {
	m.pluginPop = nil
	m.mode = modeTab
}

// cleanBody is a popup's body with no escape codes or control characters,
// its line breaks kept.
func cleanBody(s string) string {
	lines := strings.Split(strings.ReplaceAll(ansi.Strip(s), "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = cleanLine(l)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// pluginPopupKey is a key while a plugin's popup shows: dead for offerArm,
// then a choice's key or Enter on the highlighted row answers, and Esc
// answers "". The prefix always gets past it, dead time or not: the popup
// goes back to waiting and the next key moves on as after the prefix, so a
// plugin that shows its popup again after every Esc can't keep A on its tab.
// The popup shows again once the window is back in its tab mode on that tab.
func (m *Model) pluginPopupKey(k string) tea.Cmd {
	p := m.pluginPop
	if k == m.keymap.Prefix() {
		m.pluginPops = append([]protocol.Message{p.message()}, m.pluginPops...)
		m.closePluginPopup()
		return m.startPrefix()
	}
	moves := k == "up" || k == "down" || m.set.Vim && (k == "j" || k == "k")
	if at := m.now(); at.Sub(p.shown) < offerArm || at.Sub(p.typed) < offerArm && !moves && k != "esc" {
		if oneLetter(k) && !m.clicking {
			m.notForBox()
		}
		return nil
	}
	// A choice's own key comes first, so a choice keyed j or k answers.
	if i := slices.IndexFunc(p.choices, func(c protocol.Choice) bool { return c.Key == k }); i >= 0 && k != "esc" && k != "enter" {
		if m.typingHidden(p.choices[i].Key) {
			return nil
		}
		answer := func() tea.Cmd { m.answerPopup(p.choices[i].Key); return nil }
		if !oneLetter(k) {
			return answer()
		}
		return m.answerWith(k, answer)
	}
	if oneLetter(k) && !moves {
		m.notForBox() // the start of a word
		return nil
	}
	switch k {
	case "esc":
		m.answerPopup("")
	case "enter":
		if p.sel < len(p.choices) && !m.typingHidden(p.choices[p.sel].Key) {
			m.answerPopup(p.choices[p.sel].Key)
		}
	case "up", "k":
		p.sel = max(p.sel-1, 0)
	case "down", "j":
		p.sel = min(p.sel+1, max(len(p.choices)-1, 0))
	}
	return nil
}

// hints are the bottom bar's buttons while p shows. Each choice's own key is
// on its row.
func (p *pluginPopup) hints() []Hint {
	out := []Hint{{Key: "esc", Label: "close", Press: "esc"}}
	if len(p.choices) > 0 {
		out = append([]Hint{{Key: "⏎", Label: "pick", Press: "enter"}, {Key: "↑/↓", Label: "move"}}, out...)
	}
	return out
}

// answerPopup sends the answer and takes the popup down.
func (m *Model) answerPopup(choice string) {
	p := m.pluginPop
	m.send(protocol.Message{Type: protocol.TypePopupAnswer, Tab: p.tab, ID: p.id, Choice: choice})
	m.closePluginPopup()
}

// pluginPopupBox draws the showing popup. A typing popup whose body is cut
// says so on its yes row.
func (m *Model) pluginPopupBox() string {
	p := m.pluginPop
	choices := p.choices
	if p.typing && !m.typingFits() {
		choices = slices.Clone(choices)
		for i, c := range choices {
			if c.Key == "y" {
				choices[i].Label = typingTooBig
			}
		}
	}
	if p.typing {
		return m.choiceBoxIn(m.theme.NeedsYou, typingFooter, p.title, p.body, choices, p.sel)
	}
	return m.choiceBox(p.title, p.body, choices, p.sel)
}

// typingFits says whether the showing typing popup's body fits whole, as
// choiceBox wraps it, and its yes row isn't cut (it says whether Enter
// follows).
func (m *Model) typingFits() bool {
	p := m.pluginPop
	tabW, tabH := m.tabArea()
	limit := max(tabW-4, 1)
	for _, c := range p.choices {
		if c.Key == "y" && ansi.StringWidth(cleanLine(c.Key))+2+ansi.StringWidth(cleanLine(c.Label)) > limit {
			return false
		}
	}
	wrap := min(popupBodyWidth, limit)
	return strings.Count(ansi.Wrap(p.body, wrap, ""), "\n")+1 <= tabH-3-len(p.choices)
}

// typingHidden says whether choice is the yes of a typing popup that can't
// show all of what it would type, which does nothing.
func (m *Model) typingHidden(choice string) bool {
	return m.pluginPop.typing && choice == "y" && !m.typingFits()
}

// choiceBox is a box with title on its top edge, body wrapped below it and
// a row per choice (`y  Yes`), the one at sel highlighted, no wider than the
// tab area. It knows nothing of plugins.
func (m *Model) choiceBox(title, body string, choices []protocol.Choice, sel int) string {
	return m.choiceBoxIn(m.theme.Focus, "", title, body, choices, sel)
}

// choiceBoxIn is choiceBox with its edge in colour and footer on its
// bottom edge.
func (m *Model) choiceBoxIn(colour color.Color, footer, title, body string, choices []protocol.Choice, sel int) string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	text, keyStyle := base.Foreground(t.Text), base.Foreground(t.Focus).Bold(true)
	tabW, _ := m.tabArea()
	limit := max(tabW-4, 1)
	wrap := min(popupBodyWidth, limit)
	_, tabH := m.tabArea()
	rows := bodyRows(body, text, wrap, tabH-3-len(choices))
	first := len(rows)
	labels := make([]string, len(choices))
	for i, c := range choices {
		key := cleanLine(c.Key)
		labels[i] = ansi.Truncate(cleanLine(c.Label), max(limit-ansi.StringWidth(key)-2, 1), "…")
		look, words := keyStyle, text
		if m.answerFaded(c.Key) {
			look = base.Foreground(t.Muted)
			words = look
		}
		rows = append(rows, look.Render(key)+base.Render("  ")+words.Render(labels[i]))
	}
	inner := ansi.StringWidth(" " + title + " ")
	for _, r := range rows {
		inner = max(inner, ansi.StringWidth(r))
	}
	inner = min(inner, limit)
	hi := lipgloss.NewStyle().Background(t.Selected)
	for i, c := range choices {
		if i != sel || m.answerFaded(c.Key) {
			continue
		}
		row := hi.Foreground(t.Focus).Bold(true).Render(cleanLine(c.Key)) + hi.Render("  ") + hi.Foreground(t.Text).Render(labels[i])
		rows[first+i] = fitStyled(row, inner, hi)
	}
	return m.raisedBoxIn(colour, " "+title+" ", footer, rows)
}

// bodyRows is body wrapped to wrap columns in style text, then a blank row,
// in no more than room rows; its last row ends "…" when cut. Nothing for an
// empty body or no room.
func bodyRows(body string, text lipgloss.Style, wrap, room int) []string {
	if body == "" || room <= 0 {
		return nil
	}
	lines := strings.Split(ansi.Wrap(body, wrap, ""), "\n")
	if len(lines) > room {
		lines = lines[:room]
		lines[room-1] = ansi.Truncate(lines[room-1], wrap-1, "") + "…"
	}
	var rows []string
	for _, l := range lines {
		rows = append(rows, text.Render(l))
	}
	return append(rows, "")
}

// confirmAnswer is one answer of a y/n question as its box shows it: shown,
// then label. press is the key a click on it stands for.
type confirmAnswer struct{ press, shown, label string }

func (a confirmAnswer) width() int { return ansi.StringWidth(a.shown + " " + a.label) }

// answerGap goes between two answers on a row.
const answerGap = "   "

// confirmAnswers is the rows of answers under the showing question, the last
// ones in its box: all on one, or one each when that's over limit cells.
func (m *Model) confirmAnswers(limit int) [][]confirmAnswer {
	all := m.confirm.answers()
	if m.askCut() {
		all[0].label = typingTooBig
	}
	if answersWidth(all) <= limit {
		return [][]confirmAnswer{all}
	}
	var out [][]confirmAnswer
	for _, a := range all {
		out = append(out, []confirmAnswer{a})
	}
	return out
}

// answersWidth is how wide all is on one row.
func answersWidth(all []confirmAnswer) int {
	w := (len(all) - 1) * len(answerGap)
	for _, a := range all {
		w += a.width()
	}
	return w
}

// goThere is what g does in a question about a session.
const goThere = "go to the session"

// goLabel is what g does in c.
func (c *confirmation) goLabel() string {
	if c.here {
		return "read the session first"
	}
	return goThere
}

// answers is all c's answers, y first when it has one.
func (c *confirmation) answers() []confirmAnswer {
	if c.stuck != "" {
		return []confirmAnswer{{"g", "g", c.yesLabel}, {"x", "x / esc", c.noLabel}}
	}
	var all []confirmAnswer
	if c.yesLabel != "" {
		all = append(all, confirmAnswer{"y", "y", c.yesLabel})
	}
	if c.mainLabel != "" {
		all = append(all, confirmAnswer{"m", "m", c.mainLabel})
	}
	all = append(all, confirmAnswer{"n", "n / esc", c.noLabel})
	if c.goes != "" {
		all = append(all, confirmAnswer{"g", "g", c.goLabel()})
	}
	if c.other != "" {
		all = append(all, c.otherAnswer())
	}
	return all
}

// otherAnswer shows all that a command's question is about, or less of it again.
func (c *confirmation) otherAnswer() confirmAnswer {
	label := "see all of it"
	switch {
	case c.whole && c.otherLabel != "":
		label = "back"
	case c.whole:
		label = "see less"
	case c.otherLabel != "":
		label = c.otherLabel
	}
	return confirmAnswer{"v", "v", label}
}

// confirmRoom is how wide a row in the question's box can be.
func (m *Model) confirmRoom() int {
	tabW, _ := m.tabArea()
	return max(tabW-4, 1)
}

// confirmAnswerAt is the key of the answer drawn at window cell x, y, in box
// at bx, by, "" for none.
func (m *Model) confirmAnswerAt(box string, bx, by, x, y int) string {
	rows := m.confirmAnswers(m.confirmRoom())
	i := y - (by + lipgloss.Height(box) - 1 - len(rows)) // the last rows over the bottom edge
	if i < 0 || i >= len(rows) {
		return ""
	}
	at, end := bx+2, bx+lipgloss.Width(box)-2 // inside the edge and the space by it
	for _, a := range rows[i] {
		if x >= at && x < min(at+a.width(), end) {
			return a.press
		}
		at += a.width() + len(answerGap)
	}
	return ""
}

// confirmHints are the bottom bar's buttons while the question shows: its
// answers, y and m only once all of it can be read, g when there's a session to go
// to, and v when there's more to it.
func (m *Model) confirmHints() []Hint {
	c := m.confirm
	if c.stuck != "" {
		return []Hint{{Key: "g", Label: c.yesLabel, Press: "g"}, {Key: "x/esc", Label: c.noLabel, Press: "x"}}
	}
	out := []Hint{{Key: "n/esc", Label: c.noLabel, Press: "n"}}
	if c.mainLabel != "" && !m.askCut() {
		out = slices.Insert(out, 0, Hint{Key: "m", Label: c.mainLabel, Press: "m"})
	}
	if c.goes != "" {
		out = append(out, Hint{Key: "g", Label: c.goLabel(), Press: "g"})
	}
	if !m.askCut() && c.yesLabel != "" {
		out = slices.Insert(out, 0, Hint{Key: "y", Label: c.yesLabel, Press: "y"})
	}
	if c.other != "" {
		out = append(out, Hint{Key: "v", Label: c.otherAnswer().label, Press: "v"})
	}
	return out
}

// confirmBox draws the showing y/n question: the same box as a plugin's
// popup, with its answers (`y close   n / esc keep it`) under the body.
func (m *Model) confirmBox() string {
	c, t := m.confirm, m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	text, muted, keyStyle := base.Foreground(t.Text), base.Foreground(t.Muted), base.Foreground(t.Focus).Bold(true)
	_, tabH := m.tabArea()
	room := m.confirmRoom()
	answers := m.confirmAnswers(room)
	rows := bodyRows(m.confirmBody(), text, min(popupBodyWidth, room), tabH-3-len(answers))
	if c.asked != "" && len(rows) == 0 {
		rows = []string{""}
	}
	gap := len(rows) - 1
	keyLook, words := keyStyle.Background(t.KeyCap), text.Background(t.Button)
	if m.askPausing() { // no key gives one yet
		keyLook, words = muted.Background(t.KeyCap), muted.Background(t.Button)
	}
	for _, row := range answers {
		var parts []string
		for _, a := range row {
			key, label := keyLook, words
			if m.answerFaded(a.press) {
				key, label = muted.Background(t.KeyCap), muted.Background(t.Button)
			}
			parts = append(parts, key.Render(a.shown)+label.Render(" "+a.label))
		}
		rows = append(rows, strings.Join(parts, muted.Render(answerGap)))
	}
	if m.askPausing() {
		// In the gap over the answers and no wider than the rest, so nothing
		// moves when it goes.
		wide := 0
		for _, row := range rows {
			wide = max(wide, ansi.StringWidth(row))
		}
		rows[gap] = muted.Render(ansi.Truncate(pauseToAnswer, wide, "…"))
	}
	return m.raisedBox(" "+cutQuestion(c.title, room)+" ", "", rows)
}

// cutQuestion is q in w cells, with "…" before the question mark, and the
// quote before that, when it's cut.
func cutQuestion(q string, w int) string {
	return ansi.Truncate(q, w, "…"+q[len(strings.TrimRight(q, `"?`)):])
}

// popupChoiceAt is the choice a click on row y of the window picks, or -1.
func (m *Model) popupChoiceAt(x, y int) int {
	p := m.pluginPop
	box := m.pluginPopupBox()
	bx, by := m.centred(box)
	first := by + 1 + (strings.Count(box, "\n") - 1 - len(p.choices))
	if j := y - first; j >= 0 && j < len(p.choices) && x > bx && x < bx+lipgloss.Width(box)-1 {
		return j
	}
	return -1
}
