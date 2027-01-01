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

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// asideAsk is a question the user went to the session of before answering. It comes
// up again there: at the key the bottom bar names, or on coming back to it.
type asideAsk struct {
	q          protocol.Message
	been, left bool // whether they've been on its session since, and then gone from it
	wanted     bool // the key for it was pressed
	since      time.Time
}

// asideAlone is how long the other questions wait while a session is read for one.
// They have a time limit, so it's short.
const asideAlone = time.Minute

func isAsk(id string) func(protocol.Message) bool {
	return func(q protocol.Message) bool { return q.ID == id }
}

func (m *Model) asideAt(is func(asideAsk) bool) int { return slices.IndexFunc(m.askAside, is) }

// askArrived takes a question to show, one that was set aside, or one that has
// gone.
func (m *Model) askArrived(msg protocol.Message) {
	showing := m.mode == modeConfirm && m.confirm.asked == msg.ID
	at := slices.IndexFunc(m.asks, isAsk(msg.ID))
	aside := m.asideAt(func(a asideAsk) bool { return a.q.ID == msg.ID })
	if msg.Open && (msg.Choice != protocol.AskAside && (showing || at >= 0) || aside >= 0) {
		return
	}
	if showing {
		m.mode, m.confirm = modeTab, nil
	}
	if at >= 0 {
		m.asks = slices.Delete(m.asks, at, at+1)
	}
	if aside >= 0 {
		m.askAside = slices.Delete(m.askAside, aside, aside+1)
	}
	switch {
	case !msg.Open:
	case msg.Choice == protocol.AskAside:
		m.askAside = append(m.askAside, asideAsk{q: msg, since: m.now()})
	default:
		m.asks = append(m.asks, msg)
	}
}

// dropAsks forgets the questions: a new server sends its own.
func (m *Model) dropAsks() {
	m.asks, m.askAside, m.whereAsked = nil, nil, nil
	if m.mode == modeConfirm && m.confirm.asked != "" {
		m.mode, m.confirm = modeTab, nil
	}
}

// syncAsk shows the next question when nothing else is up and A isn't in the
// middle of typing, after every update.
func (m *Model) syncAsk() {
	m.followAsides()
	if c := m.confirm; m.mode == modeConfirm && c.from != nil {
		c.goes = m.askerOf(*c.from) // it can close meanwhile
		c.here = c.goes == m.here()
	}
	if m.mode != modeTab || m.typing() || m.midNote() || m.link != linkUp {
		return
	}
	if m.whereAsked != nil {
		m.syncWhere() // what they're typing goes nowhere, so there's nothing to wait for
		return
	}
	here := m.here()
	if i := m.asideAt(func(a asideAsk) bool { return a.q.Tab == here && (a.wanted || a.left && !m.midSentence()) }); i >= 0 {
		q := m.askAside[i].q
		m.askAside = slices.Delete(m.askAside, i, i+1)
		m.showAsk(q)
		return
	}
	reading := func(a asideAsk) bool { return a.q.Tab == here && m.now().Sub(a.since) < asideAlone }
	if len(m.asks) == 0 || m.midSentence() || m.asideAt(reading) >= 0 {
		return
	}
	q := m.asks[0]
	m.asks = m.asks[1:]
	m.showAsk(q)
}

// followAsides notes which of the sessions with a question set aside the user is
// on, and has gone from. A session that has closed can't be gone back to, so its
// question is asked wherever they are.
func (m *Model) followAsides() {
	here := m.here()
	for i := 0; i < len(m.askAside); i++ {
		a := &m.askAside[i]
		switch at := a.q.Tab == here; {
		case m.askerOf(a.q) == "" && len(m.allTabs) > 0:
			m.asks = append(m.asks, a.q)
			m.askAside = slices.Delete(m.askAside, i, i+1)
			i--
		case at:
			a.been = true
		case a.been:
			a.left = true
		}
	}
}

// askerOf is the tab g goes to from question q, "" when none asked it or it has
// closed.
func (m *Model) askerOf(q protocol.Message) string {
	if _, open := m.toastTab(q.Tab); !open {
		return ""
	}
	return q.Tab
}

// wantAside has the question set aside for tab id asked again, when there is one.
func (m *Model) wantAside(id string) bool {
	i := m.asideAt(func(a asideAsk) bool { return a.q.Tab == id })
	if i >= 0 {
		m.askAside[i].wanted = true
	}
	return i >= 0
}

// asideHints is how to answer the question set aside for the session on screen.
func (m *Model) asideHints() []Hint {
	here, k := m.here(), m.rowKey(keys.GoToNeedsYou)
	i := m.asideAt(func(a asideAsk) bool { return a.q.Tab == here })
	if i < 0 || k == "" {
		return nil
	}
	if r, ok := m.runaway(); ok && r.next(here) != "" {
		return nil // the same key goes there first
	}
	return []Hint{{Key: k, Label: "answer: " + ansi.Truncate(cleanWhole(m.askAside[i].q.Name), 40, "…"), Action: keys.GoToNeedsYou}}
}

func (m *Model) showAsk(q protocol.Message) {
	labels := map[string]string{}
	for _, c := range q.Choices {
		labels[c.Key] = cleanLine(c.Label)
	}
	m.ask(cleanWhole(q.Name), cleanLines(q.Text), labels["y"], labels["n"], nil)
	c := m.confirm
	c.otherLabel = labels["v"]
	c.asked, c.other, c.opened = q.ID, cleanLines(q.Whole), m.now()
	c.from, c.goes = &q, m.askerOf(q)
	c.here = c.goes == m.here()
}

// askerGone is what a question says when the session that asked has closed.
const askerGone = "The session that asked has closed."

// confirmBody is what the question showing says under its title.
func (m *Model) confirmBody() string {
	c := m.confirm
	if c.from != nil && c.from.Tab != "" && c.goes == "" {
		return c.body + "\n\n" + askerGone
	}
	return c.body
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
// for it to open, so it's only an answer once the user has left the keys alone for
// typingPause: the y of a word they're typing isn't a yes, nor is one that starts a word
// (answerWith). What's typed until then is dropped, as it may have been meant for either.
func (m *Model) askKey(k string) tea.Cmd {
	if m.askPausing() {
		m.askTyped()
		return nil
	}
	if m.confirm.stuck != "" {
		return m.stuckBoxKey(k)
	}
	switch c := m.confirm; {
	case k == "y", k == "n", k == "m" && c.main != nil, k == "g" && c.goes != "":
		if (k == "y" || k == "m") && m.askCut() {
			return nil
		}
		return m.answerWith(k, func() tea.Cmd { return m.answerAsk(k) })
	case k == "esc":
		return m.answerAsk("n")
	case k == "v":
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
// shows more of it, and g sets it aside and goes to the session that asked.
func (m *Model) answerAsk(k string) tea.Cmd {
	if m.confirm.stuck != "" {
		return m.answerStuckBox(k)
	}
	c := m.confirm
	switch {
	case k == "v":
		m.askOther()
		return nil
	case (k == "y" || k == "m") && m.askCut():
		return nil
	case k == "g" && c.goes == "":
		return nil
	}
	m.mode, m.confirm = modeTab, nil
	if c.yes != nil { // it's about a tab, and no command waits on it
		switch k {
		case "y":
			return c.yes()
		case "m":
			return c.main()
		}
		return nil
	}
	if k == "g" {
		cmd := m.goToWaitingTab(c.goes)
		if tabIndex(m.FloatingSpaceTabs(), c.goes) >= 0 && m.here() != c.goes && m.shellAfter == nil {
			m.showAsk(*c.from) // there's no room for its float, which the notice says
			return cmd
		}
		m.send(protocol.Message{Type: protocol.TypeAsk, ID: c.asked, Choice: protocol.AskAside})
		for i := range m.askAside { // it's read first
			if m.askAside[i].q.Tab == c.goes {
				m.askAside[i].wanted, m.askAside[i].left = false, false
			}
		}
		m.askAside = append(m.askAside, asideAsk{q: *c.from, since: m.now()})
		return cmd
	}
	m.send(protocol.Message{Type: protocol.TypeAsk, ID: c.asked, Choice: k})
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
	lines := strings.Count(ansi.Wrap(m.confirmBody(), min(popupBodyWidth, room), ""), "\n") + 1
	least := tabH - 5 // its edges, the gap and up to two rows of answers
	if all := c.answers(); answersWidth(all) > room {
		least -= len(all) - 2 // and one for each more
	}
	return ansi.StringWidth(c.title) > room || lines > least
}
