package pane

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Where the strip's details card goes. cardPlace is the whole rule: change it
// there and the drawing, the rows asked for and the clicks follow.

type cardPlace int

const (
	cardNone   cardPlace = iota // no card, and nothing to unfold
	cardFolded                  // one line that says m shows it
	cardAbove                   // over the tabs
	cardBeside                  // in a column right of the question
)

// cardChoice is what the user last chose with m, kept for each session.
type cardChoice int

const (
	cardAuto cardChoice = iota // as there's room for
	cardShown
	cardHidden
)

const (
	// besideFrom is the columns the strip needs for the card to go beside the
	// question.
	besideFrom = 160
	// questionMost is as wide as the question gets with the card beside it,
	// and besideMost as wide as the card's text does.
	questionMost, besideMost = 118, 100
	// allRows is a limit no card reaches.
	allRows = 999
	// chatLeast is the rows of chat a card shown on its own leaves.
	chatLeast = 6
)

// cardPlace is where the card goes now.
func (m Model) cardPlace() cardPlace {
	wide := m.width >= besideFrom
	switch {
	case m.screen != screenDecision:
		return cardNone
	case isShort(m.dv.dec) && !wide:
		return cardNone // its case is in the body
	case m.card == cardHidden:
		return cardFolded
	case wide:
		return cardBeside
	case m.card == cardShown || m.cardLeavesChat():
		return cardAbove
	}
	return cardFolded
}

// cardLeavesChat is whether the card fits over the question with chatLeast rows
// of chat left, going by the most rows InOut has given the strip.
func (m Model) cardLeavesChat() bool { return m.rowsToShow() <= m.rowsMost }

// rowsToShow is the fewest rows InOut has to be able to give for the card to
// show on its own. It goes by the question at its tallest, so moving through
// the options never folds the card or brings it back.
func (m Model) rowsToShow() int {
	at := toShowAt{m.width, m.dv.call}
	if n, ok := m.dv.toShow[at]; ok {
		return n
	}
	n := m.sumRowsToShow()
	if m.dv.toShow != nil {
		m.dv.toShow[at] = n
	}
	return n
}

// toShowAt is what rowsToShow goes by on one decision. It draws the question
// for every option and is asked many times a frame, so it's worked out once
// (decisionView.toShow).
type toShowAt struct {
	width int
	call  bool
}

func (m Model) sumRowsToShow() int {
	d := m.dv.dec
	v := openPanel(d)
	// As it is with tab's text, so tab doesn't move the card either.
	v.Call, v.Expanded, v.CaseOnCard = m.dv.call, true, true
	tallest := len(questionLines(d, v, m.width))
	for _, o := range d.Options {
		v.Picked = o.ID
		tallest = max(tallest, len(questionLines(d, v, m.width)))
	}
	need := 1 + tallest + len(cardBox(d, m.width, allRows, true, false))
	most := need
	for sessionBox(most)-1-need < chatLeast {
		most++
	}
	return most
}

// sessionBox is the fewest rows a session's box has when InOut can give the
// strip most of them: up to 70%, always leaving 4 of chat and the line between
// (dockCapacity in InOut).
func sessionBox(most int) int { return max(most+5, (most*100+69)/70) }

// caseOnCard is whether the card shows the whole problem and scenario: it's
// whole itself in the most rows InOut gives, or in the rows asked for while
// that isn't known.
func (m Model) caseOnCard() bool {
	d := m.dv.dec
	need := 1 + m.noticeRows()
	switch m.cardPlace() {
	case cardBeside:
		need += len(besideCard(d, m.cardWidth(), allRows, false, false))
	case cardAbove:
		if !m.dv.expanded {
			return false // its scenario can be cut
		}
		v := m.panelBesides()
		v.CaseOnCard = true
		need += len(questionLines(d, v, m.width)) + len(cardBox(d, m.width, allRows, true, false))
	default:
		return false
	}
	return !m.rowsCapped || need <= m.rowsMost
}

// rowsWithCard is the strip's rows with the whole card over the question.
func (m Model) rowsWithCard() int {
	return m.questionRows() + len(cardBox(m.dv.dec, m.width, allRows, m.dv.expanded, !m.blurred))
}

// questionRows is the strip's rows without the card.
func (m Model) questionRows() int {
	n := 1 + len(questionLines(m.dv.dec, m.stripPanel(), m.width))
	if m.notice() != "" {
		n++
	}
	return n
}

// decisionRows is the rows the strip asks for on a decision. While it hasn't
// heard whether the card would fit it asks for enough to find out.
func (m Model) decisionRows() int {
	switch m.cardPlace() {
	case cardBeside:
		question := len(m.stripOut().Lines)
		card := len(besideCard(m.dv.dec, m.cardWidth(), allRows, false, !m.blurred))
		n := 1 + max(question, card)
		if m.notice() != "" {
			n++
		}
		return n
	case cardAbove:
		return m.rowsWithCard()
	case cardFolded:
		if m.width < besideFrom && m.card == cardAuto && !m.rowsCapped {
			return m.rowsToShow()
		}
		return m.questionRows() + 1
	}
	return m.questionRows()
}

// gapsFrom is the columns from which the strip asks for rows to space the
// question out. A narrower window is likely a short one too, and the chat needs
// them more.
const gapsFrom = 120

// gapRows is the rows to ask for on top of decisionRows for that. Given fewer,
// the question is drawn without the space (spaced).
func (m Model) gapRows() int {
	if m.width < gapsFrom {
		return 0
	}
	spare := 0
	if m.cardPlace() == cardBeside {
		spare = m.decisionRows() - 1 - len(m.stripOut().Lines) // the card's rows under a shorter question
		if m.notice() != "" {
			spare--
		}
	}
	gap := max(0, len(questionGaps)-spare)
	if m.cardPlace() == cardAbove && m.card == cardAuto {
		// A card shown on its own still leaves its rows of chat.
		gap = min(gap, max(0, sessionBox(m.rowsMost)-1-m.decisionRows()-chatLeast))
	}
	return gap
}

// sizedTo takes the size InOut gave the strip, and what it says about the most
// rows it can have. One row is a strip the user isn't in, which says nothing.
func (m Model) sizedTo(msg tea.WindowSizeMsg) Model {
	if msg.Width != m.width {
		m.rowsMost, m.rowsCapped = 0, false
	}
	switch {
	case msg.Height <= 1:
		m.rowsCapped = false // the window may be taller next time
	case msg.Height < m.sentRows && msg.Height == m.sentBefore:
		// The answer to the ask before, with this one's still to come.
		m.rowsMost = max(m.rowsMost, msg.Height)
	case msg.Height < m.sentRows:
		m.rowsMost, m.rowsCapped = msg.Height, true
	case msg.Height > m.rowsMost:
		m.rowsMost, m.rowsCapped = msg.Height, false
	}
	m.width, m.height = msg.Width, msg.Height
	return m
}

// toggleCard is m.
func (m Model) toggleCard() Model {
	switch m.cardPlace() {
	case cardAbove, cardBeside:
		m.card = cardHidden
	case cardFolded:
		m.card = cardShown
	}
	return m
}

// questionWidth is the columns the question has.
func (m Model) questionWidth() int {
	if m.cfg.Strip && m.cardPlace() == cardBeside {
		return min(questionMost, m.width*3/5)
	}
	return m.width
}

// besideGap is the line between the question and the card.
const besideGap = "  │ "

func (m Model) cardWidth() int {
	return min(besideMost, m.width-m.questionWidth()-DisplayWidth(besideGap))
}

// stripCardLines is the card over the tabs as it fits now: it gives way to the
// question before the question gives way to it.
func (m Model) stripCardLines() []Line {
	if m.cardPlace() != cardAbove {
		return nil
	}
	body := m.questionRows() - 1 - m.noticeRows()
	room := m.height - 1 - m.noticeRows()
	return cardBox(m.dv.dec, m.width, room-min(body, max(room*2/3, 8)), m.dv.expanded, !m.blurred)
}

// foldedCard is the line under the tabs that says m shows the card, while
// there's a row for it.
func (m Model) foldedCard() []Line {
	if m.cardPlace() != cardFolded || m.height <= m.questionRows() {
		return nil
	}
	l := Line{Name: "details", Segs: []Seg{{Text: "▸ details", Style: Style{Dim: true}}}}
	if !m.blurred {
		l.Segs = append(l.Segs, Seg{Text: " "}, keyCap("m"))
	}
	return []Line{zone(l, "details", DisplayWidth(l.Text()))}
}

// withCardBeside is the question's rows with the card right of them.
func (m Model) withCardBeside(body []Line) []Line {
	if m.cardPlace() != cardBeside {
		return body
	}
	left := m.questionWidth()
	card := besideCard(m.dv.dec, m.cardWidth(), m.bodyRows(), !m.blurred && !m.dv.expanded, !m.blurred)
	out := make([]Line, max(len(body), len(card)))
	for i := range out {
		if i < len(body) {
			out[i] = body[i]
		}
		out[i] = padLine(out[i], left)
		out[i].Segs = append(out[i].Segs, Seg{Text: besideGap, Style: Style{Colour: "subtle"}})
		if i < len(card) {
			out[i].Segs = append(out[i].Segs, card[i].Segs...)
		}
	}
	return out
}

// besideCard is the card as a column width wide and at most limit rows: the
// kind and what waits, the problem, the scenario, then what it rests on. Cut
// short it says so, with tab when more is set.
func besideCard(d Decision, width, limit int, more, focused bool) []Line {
	if width < 20 || limit < 2 {
		return nil
	}
	dim := Style{Dim: true}
	head := []string{}
	if d.Impact != "" {
		head = append(head, strings.ReplaceAll(d.Impact, "-", " "))
	}
	switch {
	case d.Waiting == "blocked":
		head = append(head, "Claude is waiting")
	case d.Waiting == "carrying-on" && d.Recommendation != nil:
		head = append(head, fmt.Sprintf("Claude carries on with %d", d.Recommendation.Option))
	case d.Waiting == "carrying-on":
		head = append(head, "Claude is carrying on")
	}
	out := []Line{cutLine(Line{Segs: []Seg{
		{Text: " " + strings.ToUpper(d.Kind) + " ", Style: Style{Label: true, Colour: "claude", Bold: true}},
		{Text: "  " + strings.Join(head, " · "), Style: Style{Bold: true}}}}, width)}
	add := func(gap bool, text string, st Style) {
		if text = strings.Join(strings.Fields(text), " "); text == "" {
			return
		}
		if gap {
			out = append(out, Line{})
		}
		out = append(out, wrapped(text, 0, width, st, "")...)
	}
	add(false, d.Problem, dim)
	add(d.Problem != "", d.Scenario, Style{})
	var rests []string
	if d.Blocks != "" {
		rests = append(rests, "Holds up: "+d.Blocks)
	}
	if len(d.Sources) > 0 {
		var labels []string
		for _, s := range d.Sources {
			labels = append(labels, s.Label)
		}
		rests = append(rests, "Sources: "+strings.Join(labels, ", "))
	}
	place := d.Group
	if a := ago(d.CreatedAt, timeNow()); a != "" {
		place = joinPlace(place, "asked "+a)
	}
	if place != "" {
		rests = append(rests, place)
	}
	add(true, strings.Join(rests, " · "), dim)

	foot := []Line{{}} // blank without the keys, so nothing moves as they come
	if focused {
		foot[0] = keyLine([]Hint{letter("m", "hide details")}, width)
	}
	if room := limit - len(foot); len(out) > room {
		out = append(out[:max(0, room-1)], moreLine(more, width))
	}
	return append(out, foot...)
}
