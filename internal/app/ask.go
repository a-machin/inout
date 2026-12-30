package app

// This file is InOut's own questions that a command is waiting on, such as
// whether to install a plugin an agent asked for (protocol.TypeAsk). They show
// in the same box as the window's own y/n questions, over any tab, and only an
// answer takes one away.

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// askArrived takes a question to show, or one that has gone.
func (m *Model) askArrived(msg protocol.Message) {
	showing := m.mode == modeConfirm && m.confirm.asked == msg.ID
	at := slices.IndexFunc(m.asks, func(q protocol.Message) bool { return q.ID == msg.ID })
	switch {
	case msg.Open && !showing && at < 0:
		m.asks = append(m.asks, msg)
	case !msg.Open && showing:
		m.mode, m.confirm = modeTab, nil
	case !msg.Open && at >= 0:
		m.asks = slices.Delete(m.asks, at, at+1)
	}
}

// dropAsks forgets the questions: a new server sends its own.
func (m *Model) dropAsks() {
	m.asks, m.whereAsked = nil, nil
	if m.mode == modeConfirm && m.confirm.asked != "" {
		m.mode, m.confirm = modeTab, nil
	}
}

// syncAsk shows the next question when nothing else is up and A isn't in the
// middle of typing, after every update.
func (m *Model) syncAsk() {
	if m.mode != modeTab || m.typing() || m.midNote() || m.link != linkUp {
		return
	}
	if m.whereAsked != nil {
		m.syncWhere() // what he's typing goes nowhere, so there's nothing to wait for
		return
	}
	if len(m.asks) == 0 || m.midSentence() {
		return
	}
	q := m.asks[0]
	m.asks = m.asks[1:]
	labels := map[string]string{}
	for _, c := range q.Choices {
		labels[c.Key] = cleanLine(c.Label)
	}
	m.ask(cleanWhole(q.Name), cleanLines(q.Text), labels["y"], labels["n"], nil)
	m.confirm.asked, m.confirm.other, m.confirm.opened = q.ID, cleanLines(q.Whole), m.now()
}

// cleanLines is body, a question's, clean on each line. It's never cut, or
// askCut couldn't tell.
func cleanLines(body string) string {
	lines := strings.Split(body, "\n")
	for i, l := range lines {
		lines[i] = cleanWhole(l)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// pauseToAnswer is what a command's question says until it takes a key.
const pauseToAnswer = "pause typing to answer"

// askKey is a key while a command's question shows. Nobody pressed anything
// for it to open, so it's only an answer once Ash has left the keys alone for
// typingPause: the y of a word he's typing isn't a yes. What's typed until then
// is dropped, as it may have been meant for either.
func (m *Model) askKey(k string) tea.Cmd {
	if m.askPausing() {
		m.askTyped()
		return nil
	}
	if m.confirm.stuck != "" {
		return m.stuckBoxKey(k)
	}
	switch k {
	case "y":
		return m.answerAsk("y")
	case "n", "esc":
		return m.answerAsk("n")
	case "m":
		if m.confirm.main == nil {
			m.askTyped()
			return nil
		}
		return m.answerAsk("m")
	case "v":
		m.askOther()
	default:
		m.askTyped() // the start of a word
	}
	return nil
}

// askTyped has the command's question showing wait again, after a key or a paste.
func (m *Model) askTyped() { m.confirm.shown = m.now() }

// askPausing is whether a command's question shows and doesn't take keys yet.
func (m *Model) askPausing() bool {
	return m.mode == modeConfirm && m.confirm.asked != "" && m.now().Sub(m.confirm.shown) < typingPause
}

// pauseOverMsg is typingPause having passed since a command's question showed,
// or since a key in it.
type pauseOverMsg struct{}

// pauseTick wakes the window when that may be over, so the question stops
// saying so. It's nil with none waiting or with one on its way.
func (m *Model) pauseTick() tea.Cmd {
	if m.pauseTicking || !m.askPausing() {
		return nil
	}
	m.pauseTicking = true
	left := m.confirm.shown.Add(typingPause).Sub(m.now())
	return tea.Tick(left+time.Millisecond, func(time.Time) tea.Msg { return pauseOverMsg{} })
}

// askOther shows the whole of what a command's question is about, or its body
// again.
func (m *Model) askOther() {
	if c := m.confirm; c.other != "" {
		c.body, c.other, c.whole = c.other, c.body, !c.whole
	}
}

// answerAsk sends k, y or n, as the answer to the question showing. v only
// shows more of it.
func (m *Model) answerAsk(k string) tea.Cmd {
	if m.confirm.stuck != "" {
		return m.answerStuckBox(k)
	}
	if k == "v" {
		m.askOther()
		return nil
	}
	if (k == "y" || k == "m") && m.askCut() {
		return nil
	}
	if c := m.confirm; c.yes != nil { // it's about a tab, and no command waits on it
		m.mode, m.confirm = modeTab, nil
		switch k {
		case "y":
			c.yes()
		case "m":
			c.main()
		}
		return nil
	}
	m.send(protocol.Message{Type: protocol.TypeAsk, ID: m.confirm.asked, Choice: k})
	m.mode, m.confirm = modeTab, nil
	return nil
}

// askCut is whether the window is too small for all that a command's question
// says, so it can't be agreed to yet.
func (m *Model) askCut() bool {
	c := m.confirm
	if c.asked == "" || c.stuck != "" { // a stuck session's box agrees to nothing
		return false
	}
	_, tabH := m.tabArea()
	room := m.confirmRoom()
	lines := strings.Count(ansi.Wrap(c.body, min(popupBodyWidth, room), ""), "\n") + 1
	least := tabH - 5 // its edges, the gap and up to two rows of answers
	if all := c.answers(); answersWidth(all) > room {
		least -= len(all) - 2 // and one for each more
	}
	return ansi.StringWidth(c.title) > room || lines > least
}
