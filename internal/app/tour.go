package app

// This file is the tour of a finished change: asking the session that made it
// for one, and the pop-up that goes from stop to stop beside the code. The
// server keeps the tours, and reads the files.

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/tour"
)

// What the bar says when there's no tour to open.
const (
	tourWriting = "Its tour is still being written"
	tourNotYet  = "It can write a tour once it has finished"
	tourNoOne   = "Only a Claude session has a tour"
)

// tourWait is a tour asked for from this window that hasn't come.
type tourWait struct {
	had  int64 // when the one it had was written, 0 for none
	seen bool  // the session has started on it
}

// tourCan is an ask whether a session can be asked for a tour, and where the user
// was as they pressed the key.
type tourCan struct {
	id, about string
	in        Float
}

// toggleTour opens the tour of tab's change, or closes it. With none it asks
// whether to have one written.
func (m *Model) toggleTour(tab string) tea.Cmd {
	if _, up := m.shell.float.(*tourFloat); up {
		return m.CloseFloat()
	}
	t, ok := m.tabInfo(tab)
	switch {
	case !ok || !hasClaude(t) || otherAgent(t):
		m.notice = tourNoOne
	case t.Tour != nil && t.Tour.Stops > 0: // with another being written, its title says so
		f := &tourFloat{tab: tab}
		f.load(m)
		return m.OpenFloat(f)
	case t.Tour != nil && t.Tour.Writing:
		m.notice = tourWriting
	default:
		m.offerTour(t)
	}
	return nil
}

// offerTour finds out whether t's session can be asked for a tour, and then asks
// the user (tourCanCome).
func (m *Model) offerTour(t protocol.TabInfo) {
	if t.State != "done" && t.State != "" || t.NeedsYou != "" {
		m.notice = tourNotYet
		return
	}
	m.typedAway() // the key that asked isn't the start of a word
	m.reqSeq++
	m.tourCan = &tourCan{id: "tour-can-" + strconv.Itoa(m.reqSeq), about: m.aboutTab(), in: m.shell.float}
	m.send(protocol.Message{Type: protocol.TypeTour, ID: m.tourCan.id, Tab: t.ID, Name: protocol.TourCan})
}

// tourCanCome is the server's answer to that: why the session can't be asked, or
// the question, with what a tour costs. Gone somewhere else meanwhile, the user
// isn't asked. Under a box, or as they type, the bar says how to be.
func (m *Model) tourCanCome(msg protocol.Message) {
	from := m.tourCan
	m.tourCan = nil
	t, ok := m.tabInfo(msg.Tab)
	switch {
	case msg.Text != "":
		m.notice = cleanWhole(msg.Text)
		return
	case !ok || m.aboutTab() != from.about || m.shell.float != from.in:
		return
	case m.mode != modeTab || m.typing() || m.midTyping():
		m.notice = "It can write a tour: ask again to have one"
		return
	}
	body := "It writes up to six stops: what changed, why, and what to check. " + tourCost(t, m.now())
	m.ask("Ask for a tour of this change?", body, "ask for it", "not now", func() tea.Cmd {
		if m.tourWaits == nil {
			m.tourWaits = map[string]tourWait{}
		}
		w := tourWait{}
		if t.Tour != nil {
			w.had = t.Tour.At
		}
		m.tourWaits[t.ID] = w
		m.send(protocol.Message{Type: protocol.TypeTour, Tab: t.ID, Name: protocol.TourAsk})
		return nil
	})
}

// tourCost is about what asking t for a tour uses, in tokens of new input. By
// Claude's prices what's read from the cache counts a twentieth, what's written
// to it twice and a reply five times. A tour is two calls, and about 1,000
// tokens of reply and 1,500 of what's new. The cache lasts an hour, or five
// minutes in some sessions, which the window can't tell.
func tourCost(t protocol.TabInfo, now time.Time) string {
	if t.ContextUsed == 0 {
		return "It takes a turn of its own."
	}
	warm := roughly(8000 + t.ContextUsed/10)
	cold := roughly(8000 + t.ContextUsed*2 + t.ContextUsed/20)
	const again = "to read its whole conversation again"
	quiet := now.Sub(time.Unix(t.Since, 0))
	switch {
	case t.Since == 0:
		return "That uses about " + warm + " tokens of your plan, or about " + cold + " if it has " + again + "."
	case quiet < 5*time.Minute:
		return "That uses about " + warm + " tokens of your plan."
	case quiet < time.Hour:
		return "That uses about " + warm + " tokens of your plan, or about " + cold + " if Claude Code kept it for only five minutes and has " + again + "."
	}
	return "That uses about " + cold + " tokens of your plan, as it has been quiet for over an hour and has " + again + "."
}

// tourTabs is the tab list changing: the bar says when a tour asked for here has
// come, or that it didn't.
func (m *Model) tourTabs() {
	for id, w := range m.tourWaits {
		t, ok := m.tabInfo(id)
		switch {
		case !ok:
			delete(m.tourWaits, id)
		case t.Tour != nil && t.Tour.At > w.had:
			delete(m.tourWaits, id)
			m.notice = cleanWhole(sessionName(m.projects, t)) + ": its tour is ready"
			if key := shortPrefixKey(m.keymap.KeyFor(keys.Tour)); key != "" {
				m.notice += ", " + key + " there opens it"
			}
		case t.Tour != nil && t.Tour.Writing:
			w.seen = true
			m.tourWaits[id] = w
		case w.seen && t.State != "working" && t.State != "needs_you": // else it was sent something as it wrote, and it may still come
			delete(m.tourWaits, id)
			m.notice = cleanWhole(sessionName(m.projects, t)) + " stopped without writing its tour"
		}
	}
	if f, ok := m.shell.float.(*tourFloat); ok {
		f.follow(m)
	}
}

// tourArrived is the server's answer: the stops, with the code as it is now.
func (m *Model) tourArrived(msg protocol.Message) {
	if m.tourCan != nil && m.tourCan.id == msg.ID {
		m.tourCanCome(msg)
		return
	}
	if f, ok := m.shell.float.(*tourFloat); ok && f.ask != "" && f.ask == msg.ID {
		f.ask, f.stops, f.loaded = "", msg.Tour, true
		f.at = max(min(f.at, len(f.stops)-1), 0)
	}
}

// tourReconnected asks again for what the old connection never answered.
func (m *Model) tourReconnected() {
	if m.tourCan != nil {
		m.tourCan, m.notice = nil, "The window lost touch with InOut: ask for the tour again"
	}
	if f, ok := m.shell.float.(*tourFloat); ok && f.ask != "" {
		f.load(m)
	}
}

// seeWord is something a session has to look at, and what a click on it does.
type seeWord struct {
	word string
	act  lineAct
}

// seeLine is what there is to look at, "See: tour · recording", nil for no words.
func seeLine(words []seeWord, muted, text lipgloss.Style) []styledLine {
	if len(words) == 0 {
		return nil
	}
	l := styledLine{{text: "See: ", style: muted}}
	for i, w := range words {
		if i > 0 {
			l = append(l, lineSeg{text: " · ", style: muted})
		}
		l = append(l, lineSeg{text: w.word, style: text, act: w.act})
	}
	return []styledLine{l}
}

// hasTour is whether t's row in the block has its tour: once it has finished.
func hasTour(t protocol.TabInfo) bool {
	return t.Tour != nil && t.Tour.Stops > 0 && t.State != "working" && t.State != "needs_you" && t.NeedsYou == ""
}

// tourFloat is a tour, a stop at a time.
type tourFloat struct {
	tab    string
	ask    string // the ID of the ask that hasn't been answered, "" for none
	of     int64  // when the tour it asked for was written
	loaded bool
	stops  []tour.View
	at     int
	code   bool // the code has the whole pop-up
	scroll int  // and is scrolled this far from its line, or the words from the top
	below  bool // there are words under what shows
}

func (f *tourFloat) load(m *Model) {
	t, _ := m.tabInfo(f.tab)
	if f.of = 0; t.Tour != nil {
		f.of = t.Tour.At
	}
	m.reqSeq++
	f.ask = "tour-" + strconv.Itoa(m.reqSeq)
	m.send(protocol.Message{Type: protocol.TypeTour, ID: f.ask, Tab: f.tab})
}

// follow reads the tour again when the session has written another.
func (f *tourFloat) follow(m *Model) {
	t, ok := m.tabInfo(f.tab)
	at := int64(0) // after /clear, say
	if t.Tour != nil {
		at = t.Tour.At
	}
	if ok && at != f.of {
		f.stops, f.loaded = nil, false
		f.at, f.code, f.scroll = 0, false, 0
		f.load(m)
	}
}

func (*tourFloat) Name() string                     { return "tour" }
func (*tourFloat) Rect(_ *Model, _, term Rect) Rect { return FloatMedium(term) }
func (*tourFloat) Dims() bool                       { return true }
func (*tourFloat) Closed(*Model)                    {}

func (f *tourFloat) Hints(m *Model) []Hint {
	if f.code {
		return []Hint{{Key: m.dropMoves(), Label: "scroll"}, {Key: "esc", Label: "back to the stop", Press: "esc"}}
	}
	out := []Hint{{Key: "n", Label: "next", Press: "n"}, {Key: "p", Label: "back", Press: "p"}}
	if len(f.stops) > 0 && len(f.stops[f.at].Lines) > 0 {
		out = append(out, Hint{Key: "⏎", Label: "see the code", Press: "enter"})
	}
	return append(out, Hint{Key: "r", Label: "reply", Press: "r"}, Hint{Key: "w", Label: "write it again", Press: "w"}, Hint{Key: "esc", Label: "close", Press: "esc"})
}

// move goes by stops on, no further than the ends.
func (f *tourFloat) move(by int) {
	f.at, f.scroll, f.code = max(min(f.at+by, len(f.stops)-1), 0), 0, false
}

func (f *tourFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	name := k.String()
	if by, ok := map[string]int{"down": 1, "j": 1, "up": -1, "k": -1, "pgdown": 10, "ctrl+d": 10, "pgup": -10, "ctrl+u": -10}[name]; ok {
		f.scroll += by
		return true, nil
	}
	if f.code && name == "space" {
		f.scroll += 10
		return true, nil
	}
	switch name {
	case "esc", "q":
		if f.code {
			f.code, f.scroll = false, 0
			return true, nil
		}
		return true, m.CloseFloat()
	case "n", "right", "space":
		f.move(1)
	case "p", "left":
		f.move(-1)
	case "enter":
		if len(f.stops) > 0 && len(f.stops[f.at].Lines) > 0 {
			f.code, f.scroll = !f.code, 0
		}
	case "r":
		return true, f.reply(m)
	case "w":
		cmd := m.CloseFloat()
		if t, ok := m.tabInfo(f.tab); ok {
			m.offerTour(t)
		}
		return true, cmd
	default:
		return false, nil
	}
	return true, nil
}

// reply goes to the session with which stop it's about in its prompt, unsent.
func (f *tourFloat) reply(m *Model) tea.Cmd {
	if len(f.stops) == 0 {
		return nil
	}
	t, ok := m.tabInfo(f.tab)
	if !ok {
		m.notice = "That session has closed"
		return nil
	}
	if t.State == "needs_you" || t.NeedsYou != "" {
		m.notice = "It's asking you something: answer that first"
		return nil
	}
	s := f.stops[f.at]
	about := fmt.Sprintf("About stop %d (%s:%d): ", f.at+1, cleanWhole(s.File), s.Line)
	cmd := m.CloseFloat()
	if m.Selection().Tab != f.tab {
		cmd = tea.Batch(cmd, m.openSession(f.tab))
	}
	m.typeGrabbed(about)
	return cmd
}

func (f *tourFloat) Wheel(_ *Model, delta int) {
	f.scroll += delta
}

func (f *tourFloat) Mouse(*Model, BlockMouse) tea.Cmd { return nil }

func (f *tourFloat) View(m *Model, w, h int) string {
	inner, room := max(w-4, 1), max(h-2, 0)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	name, right := "Tour", ""
	if t, ok := m.tabInfo(f.tab); ok {
		if t.Tour != nil && t.Tour.Writing { // first, as a long name is cut
			name += " · another is being written"
		}
		name += " · " + cleanWhole(sessionName(m.projects, t))
		if t.Tour != nil && t.Tour.At > 0 {
			name += " · " + clockTime(t.Tour.At, m.now())
		}
	}
	var body []string
	switch {
	case !f.loaded:
		body = []string{muted.Render("Reading the code…")}
	case len(f.stops) == 0:
		body = []string{muted.Render("Its tour has gone. w asks for another.")}
	default:
		body = f.stop(m, inner, room)
		right = strconv.Itoa(f.at+1) + " of " + strconv.Itoa(len(f.stops))
		if f.below {
			right = "↓ more · " + right
		}
	}
	for i := range body {
		body[i] = " " + body[i]
	}
	return m.frameBox(name, right, w, h, strings.Join(body, "\n"), true)
}

// stop is the stop it's at, w cells wide and h rows. The code has the rows the
// words leave.
func (f *tourFloat) stop(m *Model, w, h int) []string {
	v := f.stops[f.at]
	muted, text := lipgloss.NewStyle().Foreground(m.theme.Muted), lipgloss.NewStyle().Foreground(m.theme.Text)
	warn := lipgloss.NewStyle().Foreground(m.theme.Running)
	add := func(to *[]string, s string, most int, st lipgloss.Style) {
		for _, l := range wrapTo(cleanWhole(s), w, most) {
			*to = append(*to, st.Render(l))
		}
	}
	where := cleanWhole(v.File) + ":" + strconv.Itoa(v.Line)
	if v.State == tour.Moved {
		where += " · moved from " + strconv.Itoa(v.Was)
	}
	f.below = false
	if f.code {
		out := []string{muted.Render(cut(where, w)), ""}
		return append(out, f.lines(m, v, w, h-len(out))...)
	}
	var head, tail []string
	add(&head, v.Title, unbounded, text.Bold(true))
	add(&head, v.Why, unbounded, text)
	head = append(head, "", muted.Render(cut(where, w)))
	if v.Check != "" {
		tail = append(tail, "")
		add(&tail, "Check: "+cleanWhole(v.Check), unbounded, text)
	}
	if f.at == 0 {
		tail = append(tail, "")
		add(&tail, "InOut checks where each stop points, not what it says.", 2, muted)
	}
	var mid []string
	switch v.State {
	case tour.Gone:
		add(&mid, cmp.Or(cleanWhole(v.File), "The file")+" has gone, or can't be read, since the tour was written.", 2, warn)
	case tour.Unsure:
		add(&mid, "The code round this line has changed, so InOut can't tell if the same words in the file now are this line or another. It was:", 3, warn)
		add(&mid, v.Code, 3, muted)
	case tour.Changed:
		add(&mid, "This line has changed since the tour was written. It was:", 2, warn)
		add(&mid, v.Code, 3, muted)
	default:
		mid = f.lines(m, v, w, max(h-len(head)-len(tail), tourLeast))
	}
	out := append(append(head, mid...), tail...)
	f.scroll = max(min(f.scroll, len(out)-h), 0) // when the words leave too little
	f.below = f.scroll+h < len(out)
	return out[f.scroll:min(f.scroll+h, len(out))]
}

// tourLeast is the fewest rows of code beside the words, which scroll when it
// all takes more than there is.
const tourLeast = 3

// lines is v's code in at most n rows, its own line marked and a third of the
// way down.
func (f *tourFloat) lines(m *Model, v tour.View, w, n int) []string {
	if len(v.Lines) == 0 || n < 1 {
		return nil
	}
	muted, text := lipgloss.NewStyle().Foreground(m.theme.Muted), lipgloss.NewStyle().Foreground(m.theme.Text)
	here := v.Line - v.From
	last := max(len(v.Lines)-n, 0)
	at := max(min(here-n/3, last), 0)
	if f.code {
		f.scroll = max(min(f.scroll, last-at), -at)
		at += f.scroll
	}
	wide := len(strconv.Itoa(v.From + len(v.Lines) - 1))
	var out []string
	for i := at; i < min(at+n, len(v.Lines)); i++ {
		mark, style := "  ", muted
		if i == here {
			mark, style = "› ", text.Bold(true)
		}
		number := fmt.Sprintf("%*d  ", wide, v.From+i)
		out = append(out, lipgloss.NewStyle().Foreground(m.theme.Focus).Render(mark)+muted.Render(number)+style.Render(cut(v.Lines[i], max(w-2-len(number), 1))))
	}
	return out
}
