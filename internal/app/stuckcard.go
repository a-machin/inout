package app

// This file is the card at the top left of the window that says a session
// working by itself can't go on without the user (protocol.Stuck). It's an
// overlay, as the toast is, so it shows over every view and never gets a key.
// Unlike a toast it stays until it's dismissed or settled. The prefix then j
// gives it the keys, until esc.

import (
	"cmp"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

const (
	cardWidth    = 52 // the widest it gets, its edges included
	cardMinWidth = 30 // in a narrower window there's none
	cardReason   = 2  // lines for what the session is stuck on
	cardClose    = "×"

	// sameReply is how soon after a session flagged its tab a question at the end
	// of its reply is taken for the same one. Agents flag as their last step.
	sameReply = time.Minute

	noCard = "No session is stuck on you"
	// cardsOnPage is said for the card's key where the page has them (cardsOffPage).
	cardsOnPage = "This page lists the sessions stuck on you"

	whenStuck = "whenStuck" // the setting
)

// stuckCards is the tabs with a card to show, the one stuck longest first. One
// the user is looking at has none, and nor has another project's in focus mode.
func (m *Model) stuckCards() []*protocol.TabInfo {
	var out []*protocol.TabInfo
	for _, t := range tabRefs(m.allTabs, m.openSpaceTabs()) {
		if t.Stuck != nil && m.tellsWith(t) != settings.StuckNotification && m.tabInFocus(t) && !m.at(t) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, byStuck)
	return out
}

// at reports whether the user is looking at t with nothing over it but its own
// float. Under a page or one of the shared floats it isn't seen, and those
// have it only when it's the session in them.
func (m *Model) at(t *protocol.TabInfo) bool {
	if m.inFloat(t.ID) {
		return true
	}
	if f := m.openScope(); f != nil {
		return cmp.Or(f.tab, f.found(m)) == standsFor(t)
	}
	return !isPage(m.bottomFloat()) && m.lookingAt(*t)
}

// byStuck puts a before b when it has been stuck longer.
func byStuck(a, b *protocol.TabInfo) int {
	return cmp.Or(cmp.Compare(a.Stuck.At, b.Stuck.At), cmp.Compare(a.ID, b.ID))
}

// tellsWith is how the user wants to hear that t's session is stuck: the
// session's own way, else its project's, else the setting.
func (m *Model) tellsWith(t *protocol.TabInfo) string {
	if t.WhenStuck != "" {
		return t.WhenStuck
	}
	return m.projectTells(t.ProjectID)
}

// projectTells is tellsWith for project's sessions with none of their own.
func (m *Model) projectTells(project string) string {
	if p, ok := m.settingsOf(project); ok {
		if own, set := (settings.Project{Values: p.Settings}).OwnText(whenStuck); set {
			return own
		}
	}
	return m.set.WhenStuck
}

// shownCard is the card to draw and how many others wait behind it: the one the
// user stepped to, else the one the key goes to, else the oldest. It's nil with
// none, and while something of InOut's has the screen or says the same.
func (m *Model) shownCard() (t *protocol.TabInfo, others int) {
	switch {
	case m.link != linkUp, m.mode == modeConfirm, m.mode == modeOffer, m.mode == modePluginPopup,
		m.mode == modePrefix && m.popupShown, m.notesShowing():
		return nil, 0
	}
	cards := m.cardsOffPage()
	if len(cards) == 0 {
		return nil, 0
	}
	at := slices.IndexFunc(cards, func(t *protocol.TabInfo) bool { return t.ID == m.cardAt })
	if at < 0 {
		at = max(m.cardAfter(cards, m.here()), 0)
	}
	return cards[at], len(cards) - 1
}

// cardsOffPage is stuckCards less those the page on screen lists as needing the
// user. Catch me up and the overview start with them, right where the card goes.
func (m *Model) cardsOffPage() []*protocol.TabInfo {
	cards := m.stuckCards()
	if len(cards) == 0 || m.openScope() != nil { // its float is over the page
		return cards
	}
	// With another float over the page its rows can't be read.
	var lists func(id string) bool
	switch p := m.shell.float.(type) {
	case *catchupPage:
		waiting := m.waitingSessions()
		lists = func(id string) bool {
			return slices.ContainsFunc(waiting, func(s waitingSession) bool { return s.tab.ID == id })
		}
	case *overviewPage:
		ids := p.cards(m)
		lists = func(id string) bool { return slices.Contains(ids, id) }
	default:
		return cards
	}
	return slices.DeleteFunc(cards, func(t *protocol.TabInfo) bool { return t.NeedsAttention() && lists(t.ID) })
}

// cardAfter is the place in cards of the one the key for what needs the user
// goes to from tab here: the first, or from a session that is stuck itself the
// next after it, and -1 past the last, so what else waits is reached too.
func (m *Model) cardAfter(cards []*protocol.TabInfo, here string) int {
	t, ok := m.toastTab(here)
	if !ok || t.Stuck == nil {
		return 0
	}
	return slices.IndexFunc(cards, func(c *protocol.TabInfo) bool { return byStuck(&t, c) < 0 })
}

// cardGoes is the session the key for what needs the user goes to because of
// its card, "" when it goes by the rest of what waits.
func (m *Model) cardGoes() string {
	cards := m.stuckCards()
	if len(cards) == 0 {
		return ""
	}
	if i := slices.IndexFunc(cards, func(t *protocol.TabInfo) bool { return t.ID == m.cardAt }); i >= 0 {
		return cards[i].ID
	}
	if i := m.cardAfter(cards, m.here()); i >= 0 {
		return cards[i].ID
	}
	return ""
}

// goToCard goes to the session of the card showing.
func (m *Model) goToCard() tea.Cmd {
	t, _ := m.shownCard()
	if t == nil {
		return nil
	}
	m.cardAt = ""
	return m.awayFromHere(func() tea.Cmd { return m.goToWaitingTab(t.ID) })
}

// stepCard shows the card by places after the one showing, going round.
func (m *Model) stepCard(by int) {
	t, _ := m.shownCard()
	cards := m.cardsOffPage()
	if t == nil || len(cards) < 2 {
		return
	}
	at := slices.IndexFunc(cards, func(c *protocol.TabInfo) bool { return c.ID == t.ID })
	m.cardAt = cards[(at+by+len(cards))%len(cards)].ID
}

// dismissCard takes the card showing down in every window. Nothing is answered.
// After the last one the keys go back, as what's typed next is for the session.
func (m *Model) dismissCard() {
	t, others := m.shownCard()
	if t == nil {
		return
	}
	m.send(protocol.Message{Type: protocol.TypeStuckDismiss, Tab: t.ID, Name: t.Stuck.ID})
	if others == 0 && m.mode == modeCard {
		m.leaveCard()
	}
}

// useCard gives the card the keys.
func (m *Model) useCard() {
	if t, _ := m.shownCard(); t == nil {
		m.notice = noCard
		if len(m.stuckCards()) > len(m.cardsOffPage()) {
			m.notice = cardsOnPage
		}
		return
	}
	if m.overlayRect(cardOverlay{}).W == 0 {
		m.notice = "There's no room for the card here"
		return
	}
	m.mode = modeCard
}

// cardKey is a key while the card has them. As with arranging panes they all
// stop here until esc, even once the card has gone, so that a key meant for it
// never goes to a session.
func (m *Model) cardKey(k string) tea.Cmd {
	switch k {
	case "esc", "q":
		m.leaveCard()
	case "g", "enter":
		if t, _ := m.shownCard(); t != nil {
			return m.goToCard()
		}
		m.leaveCard()
	case "x":
		m.dismissCard()
	case "n", "right", "down":
		m.stepCard(1)
	case "p", "left", "up":
		m.stepCard(-1)
	}
	return nil
}

func (m *Model) leaveCard() {
	m.mode, m.cardAt = modeTab, ""
	m.nowTyping("") // what waited for this doesn't open under what's typed next
}

func (m *Model) cardHints() []Hint {
	esc := Hint{Key: "esc", Label: "done", Press: "esc"}
	t, others := m.shownCard()
	if t == nil {
		return []Hint{esc}
	}
	out := []Hint{{Key: "g", Label: "go to the session", Press: "g"}, {Key: "x", Label: "dismiss", Press: "x"}}
	if others > 0 {
		out = append(out, Hint{Key: "n p", Label: "next, previous"})
	}
	return append(out, esc)
}

// cardSays is the bottom bar's text while the card has the keys.
func (m *Model) cardSays() string {
	if t, _ := m.shownCard(); t == nil {
		return noCard
	}
	return "Stuck session"
}

// stuckReason is what s is stuck on, in a sentence.
func stuckReason(s *protocol.Stuck) string {
	switch {
	case s.Decision != "" && s.More > 0:
		return "Has " + strconv.Itoa(s.More+1) + " decisions it can't make. First: " + cleanWhole(s.Decision)
	case s.Decision != "":
		return "Has a decision it can't make: " + cleanWhole(s.Decision)
	case s.Waits != "":
		return "Is " + cleanWhole(s.Waits)
	}
	return "Can't go on without you: " + cleanWhole(s.Flag)
}

// stuckAlso is what s is stuck on besides, "" for nothing: dismissing the card
// dismisses that too, so it has to say it.
func stuckAlso(s *protocol.Stuck) string {
	if s.Flag == "" || s.Decision == "" && s.Waits == "" {
		return ""
	}
	return "Also: " + cleanWhole(s.Flag)
}

// cardOverlay is the card as an overlay.
type cardOverlay struct{}

func (cardOverlay) Name() string { return "card" }

// Rect is the window's top left, or its bottom left while the line being typed
// on, or a box to read, is under that. It's empty where there's room
// for neither.
func (cardOverlay) Rect(m *Model, window, term Rect) Rect {
	t, others := m.shownCard()
	w := min(cardWidth, window.W-4)
	if t == nil || w < cardMinWidth {
		return Rect{}
	}
	bottom := m.shellLayout().Bar.Y
	r := Rect{X: window.X, Y: window.Y, W: w, H: len(m.cardLines(t, others, w-4)) + 2}
	typing, typed := m.typingRow()
	var box Rect
	switch f := m.shell.float.(type) {
	case paletteFloat:
		box = FloatMedium(term) // all of it, as it grows while it opens
	case *looseFloat:
		box = m.slotRect(f)
	case *decidesFloat, *tourFloat: // which the user opened to read, over a card that will wait
		box = m.slotRect(f)
	}
	clear := func(r Rect) bool {
		over := clip(r, box)
		return r.Y >= window.Y && r.Y+r.H <= bottom && !(typed && typing >= r.Y && typing < r.Y+r.H) && (over.W == 0 || over.H == 0)
	}
	if clear(r) {
		return r
	}
	if r.Y = bottom - r.H; clear(r) {
		return r
	}
	if r.Y = window.Y; m.mode == modeCard && r.Y+r.H <= bottom {
		return r // its keys work on it, so it's there to be read
	}
	return Rect{}
}

// typingRow is the row of the line being typed on. A program that hides its
// cursor to draw one of its own still has it there, as a rule.
func (m *Model) typingRow() (int, bool) {
	if c := cmp.Or(m.cursorAt(), m.typedAt()); c != nil {
		return c.Y, true
	}
	s := m.screens[m.termID()]
	if s == nil || m.shell.float != nil && m.openTabFloat() == nil || m.nothingOpenTerm() {
		return 0, false
	}
	_, y := m.termOrigin()
	return y + s.top() + s.cursor.Y - m.viewTop(), true
}

// cardMore is what says there are others, and steps to the next.
func cardMore(others int) string {
	if others == 0 {
		return ""
	}
	return "+" + strconv.Itoa(others) + " more ›"
}

// cardLines is what the card about t says, in lines w wide.
func (m *Model) cardLines(t *protocol.TabInfo, others, w int) []string {
	th := m.theme
	bg := lipgloss.NewStyle().Background(th.Raised)
	seg := func(s string, fg color.Color, bold bool) string { return bg.Foreground(fg).Bold(bold).Render(s) }
	fill := func(left, right string) string {
		return left + bg.Render(strings.Repeat(" ", max(w-ansi.StringWidth(left)-ansi.StringWidth(right), 0))) + right
	}

	glyph := "✦"
	if t.Stuck.Flag == "" || t.Stuck.Decision != "" {
		glyph = "◆"
	}
	right := seg(cardClose, th.Muted, false)
	if more := cardMore(others); more != "" {
		right = seg(more, th.Look, false) + bg.Render("  ") + right
	}
	room := w - ansi.StringWidth(glyph) - 2 - ansi.StringWidth(right)
	project := ""
	if t.ProjectID != "" && harnessWord(m.projects, *t) == "" { // a harness's name has it
		project = " · " + cleanWhole(m.projectName(t.ProjectID))
	}
	name := cleanWhole(m.whoOf(*t))
	if over := ansi.StringWidth(name+project) - room; over > 0 {
		name = ansi.Truncate(name, max(ansi.StringWidth(name)-over, room/2, 0), "…")
		project = ansi.Truncate(project, max(room-ansi.StringWidth(name), 0), "…")
	}
	out := []string{fill(seg(glyph+" ", th.Look, false)+seg(name, th.Text, true)+seg(project, th.Muted, false), right)}

	a := accountOf(*t)
	about := cmp.Or(a.Summary, a.Now)
	if last := cleanWhole(t.LastPrompt); about == "" && last != "" {
		about = "\"" + last + "\"" // as the Session block has it
	}
	if about != "" {
		out = append(out, fill(seg(ansi.Truncate(about, w, "…"), th.Muted, false), ""))
	}
	reason := strings.Split(ansi.Wrap(stuckReason(t.Stuck), w, ""), "\n")
	if len(reason) > cardReason {
		reason = append(reason[:cardReason-1], ansi.Truncate(strings.Join(reason[cardReason-1:], " "), w, "…"))
	}
	if also := stuckAlso(t.Stuck); also != "" {
		reason = append(reason, ansi.Truncate(also, w, "…"))
	}
	for _, line := range reason {
		out = append(out, fill(seg(strings.TrimSpace(line), th.Text, false), ""))
	}
	if keys := m.cardKeys(t); keys != "" {
		out = append(out, fill(seg(ansi.Truncate(keys, w, "…"), th.Muted, false), ""))
	}
	return out
}

// cardKeys is the keys that work on the card about t from anywhere. The one
// that goes there is left out while it would go somewhere else.
func (m *Model) cardKeys(t *protocol.TabInfo) string {
	if m.mode == modeCard {
		return "" // the bottom bar has them
	}
	if !m.saysKeys() {
		return ""
	}
	var out []string
	here := m.here()
	goes := m.toastToGo(here) == nil && !m.showKeyed() && m.nextWaiting(here) == t.ID && m.asideAt(func(a asideAsk) bool { return a.q.Tab == here }) < 0
	if r, ok := m.runaway(); ok && r.next(here) != "" {
		goes = false
	}
	if k := m.rowKey(keys.GoToNeedsYou); k != "" && goes {
		out = append(out, k+" go to the session")
	}
	if k := m.rowKey(keys.StuckCard); k != "" {
		out = append(out, k+" x dismiss")
	}
	return strings.Join(out, " · ")
}

func (cardOverlay) View(m *Model, w, _ int) string {
	t, others := m.shownCard()
	if t == nil || w < 5 {
		return ""
	}
	th := m.theme
	bg := lipgloss.NewStyle().Background(th.Raised)
	line := th.Border
	if m.mode == modeCard {
		line = th.Accent
	}
	side := bg.Foreground(th.Look).Render(edgeGlyph)
	edge := func(end string) string {
		return side + bg.Foreground(line).Render(strings.Repeat("─", w-2)+end)
	}
	out := []string{edge("╮")}
	for _, l := range m.cardLines(t, others, w-4) {
		out = append(out, side+bg.Render(" ")+l+bg.Render(" ")+bg.Foreground(line).Render("│"))
	}
	return strings.Join(append(out, edge("╯")), "\n")
}

// cardPart is what a card has at x, y from its top left.
type cardPart int

const (
	cardBody cardPart = iota
	cardDismiss
	cardNext
)

// cardPartAt is the part there and where it is on the row, in r's columns.
func cardPartAt(r Rect, others, x, y int) (part cardPart, from, to int) {
	if y != 1 {
		return cardBody, 0, r.W
	}
	end := r.W - 2 // the edge and the space before it
	if x >= end-2 && x <= end {
		return cardDismiss, end - 1, end
	}
	if n := ansi.StringWidth(cardMore(others)); n > 0 && x >= end-3-n && x < end-2 {
		return cardNext, end - 3 - n, end - 3
	}
	return cardBody, 0, r.W
}

// Mouse: a press goes to the session, or does what the button there says. The
// keys stay with what has them unless it goes.
func (o cardOverlay) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Button != tea.MouseLeft {
		return nil
	}
	_, others := m.shownCard()
	switch part, _, _ := cardPartAt(m.overlayRect(o), others, e.X, e.Y); part {
	case cardDismiss:
		m.dismissCard()
	case cardNext:
		m.stepCard(1)
	default:
		return m.goToCard()
	}
	return nil
}

// cardClick is a click while the card has the keys. One off the card gives
// them back, and does no more.
func (m *Model) cardClick(x, y int) tea.Cmd {
	o := cardOverlay{}
	r := m.overlayRect(o)
	if !within(r, x, y) {
		m.leaveCard()
		return nil
	}
	return o.Mouse(m, BlockMouse{X: x - r.X, Y: y - r.Y, Button: tea.MouseLeft})
}

func (o cardOverlay) HoverAt(m *Model, x, y int) hoverSpot {
	r := m.overlayRect(o)
	_, others := m.shownCard()
	part, from, to := cardPartAt(r, others, x, y)
	if part == cardBody {
		return hoverSpot{Rect: Rect{W: r.W, H: r.H}, frame: true}
	}
	return rowSpot(from, y, to-from)
}

// besideCard is where a toast at r goes with the card up: clear of it, under it
// if there's room and over it if not.
func (m *Model) besideCard(r Rect) Rect {
	card := m.overlayRect(cardOverlay{})
	if over := clip(r, card); over.W == 0 || over.H == 0 {
		return r
	}
	if r.Y = card.Y + card.H; r.Y+r.H > m.shellLayout().Bar.Y {
		r.Y = card.Y - r.H
	} else if row, ok := m.typingRow(); ok && row >= r.Y && row < r.Y+r.H && row+1+r.H <= m.shellLayout().Bar.Y {
		r.Y = row + 1 // off the line being typed on
	}
	return r
}

// asksItsFlag is whether a question at the end of a reply, asked at unix
// milliseconds asked, is taken for what the session flagged in that reply.
func asksItsFlag(s *protocol.Stuck, asked int64) bool {
	after := time.UnixMilli(asked).Sub(time.Unix(s.At, 0))
	return s.Flag != "" && after > -time.Second && after < sameReply
}

// toastRepeats is whether t says no more than a card does: the session flagged
// its tab, its reply asks what it flagged, the Decisions plugin has something
// there, or it has finished as it got stuck and its own card or box is up. A
// session with no card as the page lists it is still said in the corner: its row
// can be on the next page, or further down.
func (m *Model) toastRepeats(t *toast) bool {
	return slices.ContainsFunc(m.cardsOffPage(), func(c *protocol.TabInfo) bool {
		if c.ID != t.tab {
			return false
		}
		switch t.kind {
		case toastFlagged:
			return true
		case toastDone:
			up, _ := m.shownCard()
			box := m.mode == modeConfirm && m.confirm.stuckTab == c.ID
			after := time.Duration(c.Since-c.Stuck.At) * time.Second
			return (box || up != nil && up.ID == c.ID) && after.Abs() < sameReply
		case toastPlugin:
			return c.Stuck.Decision+c.Stuck.Waits != "" && t.plugin == "Decisions"
		case toastNeedsYou: // it flagged its tab, then ended its reply with the question
			return asksItsFlag(c.Stuck, t.asked)
		}
		return false
	})
}
