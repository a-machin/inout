package app

// This file is the notifications: today's from every session, as a permanent
// tab of the global float (floatscope.go). One entry is selected, and enter or
// a click on one goes to its session. notelist.go builds the rows and
// noteread.go says which are read.

import (
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/timetext"
)

// notesKept is how many entries the window keeps; the server keeps the same.
const notesKept = 500

// notesAsk is the id of the request for the history.
const notesAsk = "notifications"

// notesWho is the widest the who column gets.
const notesWho = 22

// minProject is the fewest columns of a project name worth showing on a row
// that is too narrow for all of it.
const minProject = 6

// pinnedProject is the columns of its project a NEEDS YOU row keeps while
// its question is cut, as its key alone can be the same in two projects.
const pinnedProject = 10

// notesLineMax is the widest an entry gets, so that its time isn't far from
// what it says in a wide window.
const notesLineMax = 110

// notesTab is the tab's name in the global float.
const notesTab = "notifications"

// notesPage is the notifications as a tab the window draws. What it shows is
// the Model's (notesState), as a window has one.
type notesPage struct{}

// notesState is the notifications tab in this window. sel is the selected
// entry, which stays selected as others arrive, and at its line, where the
// next one is selected should it go. moved is set once A has moved it, and
// scroll is the first line drawn. shown is when entries with no session were
// last shown at the moment the tab came up: they stay bold for this showing.
type notesState struct {
	sel    noteKey
	at     int
	moved  bool
	scroll int
	shown  int64
}

// noteKey tells one entry of the list from the others, however far down it is:
// a session's NEEDS YOU row by its session, and a project's forum posts by
// being read or not.
type noteKey struct {
	pinned, unread  bool
	kind, tab, what string
	forum           string
	at              int64
}

func keyOfNote(r noteRow) noteKey {
	switch {
	case r.Together != (cause{}) && r.Relative: // its session can have a row of its own too
		return noteKey{pinned: true, kind: r.Kind, what: r.Together.why, at: r.Together.lifts}
	case r.Relative:
		return noteKey{pinned: true, tab: r.Tab}
	case r.ForumProject != "":
		return noteKey{forum: r.ForumProject, unread: r.Unread}
	}
	return noteKey{kind: r.Kind, tab: r.Tab, what: r.What, at: r.At}
}

// notesShowing reports whether the notifications are in view.
func (m *Model) notesShowing() bool {
	f := m.openScope()
	return f != nil && f.scope == GlobalFloat && f.on == notesTab
}

// Shown asks the server for the history. The list starts from the top, with
// what another window has read.
func (notesPage) Shown(m *Model) {
	m.loadReads()
	m.notes = notesState{shown: m.reads.Shown}
	m.notesFirst()
	m.send(protocol.Message{Type: protocol.TypeNotifications, ID: notesAsk})
	m.notesMarkShown()
}

// notesFirst selects the first entry.
func (m *Model) notesFirst() {
	m.notes.sel, m.notes.at, m.notes.scroll = noteKey{}, 0, 0
	m.notesMove(m.notesLines(), 0)
}

// notesRowsNow are the list's rows: with entries that have no session read
// only as of when the list came up.
func (m *Model) notesRowsNow() []noteRow { return noteRows(m.notesInputNow()) }

// notesInputNow is what notesRowsNow builds them from.
func (m *Model) notesInputNow() noteInput {
	in := m.noteInput()
	if m.notesShowing() {
		in.Reads.Shown = m.notes.shown
	}
	return in
}

// notesLines are the rows the list draws: SINCE YOU LOOKED only when there
// is something under it. Empty when there is nothing at all.
func (m *Model) notesLines() []noteRow {
	rows := m.notesRowsNow()
	var out []noteRow
	for i, r := range rows {
		if r.Heading != "" && (i+1 == len(rows) || rows[i+1].Heading != "") {
			continue
		}
		out = append(out, r)
	}
	if noteEntries(out) == 0 {
		return nil
	}
	return out
}

// noteEntries is how many of rows are entries, not headings.
func noteEntries(rows []noteRow) int {
	n := 0
	for _, r := range rows {
		if r.Heading == "" {
			n++
		}
	}
	return n
}

// notesMarkShown records that the list has shown the entries it holds with
// no session or a closed one, so they count as read next time. They keep their bold
// until the list hides.
func (m *Model) notesMarkShown() {
	if m.notesShownNow() {
		m.saveReads()
	}
}

// notesShownNow is notesMarkShown without the save: it reports whether there
// is something to save.
func (m *Model) notesShownNow() bool {
	if !m.notesShowing() {
		return false // it isn't in view, so nothing was seen
	}
	var newest int64
	for _, r := range m.notesRowsNow() {
		if r.Heading == "" && (r.Tab == "" || r.Closed) && r.ForumProject == "" {
			newest = max(newest, r.At)
		}
	}
	if newest <= m.reads.Shown {
		return false
	}
	m.reads.Shown = newest
	return true
}

// notesCame records what A has seen of the entries a message brought, list:
// those of the session being watched, and those the list shows. It saves
// once at most.
func (m *Model) notesCame(list []protocol.Notification) {
	watched, shown := m.notesWatched(list), m.notesShownNow()
	if watched || shown {
		m.saveReads()
	}
}

// notesHistory takes the server's reply, the whole history newest first.
func (m *Model) notesHistory(msg protocol.Message) {
	list := msg.Notifications
	if len(list) > notesKept {
		list = list[:notesKept]
	}
	// Entries heard after the server made the reply stay in front of it.
	var newer []protocol.Notification
	for _, n := range m.notesAll {
		if len(list) == 0 || n.At > list[0].At {
			newer = append(newer, n)
		}
	}
	m.notesAll = append(newer, list...)
	if m.notesShowing() && !m.notes.moved {
		m.notesFirst()
	}
	m.notesCame(list)
}

// notified takes one new entry from the server. One already held (the reply
// and the push can cross) isn't added twice.
func (m *Model) notified(msg protocol.Message) {
	for _, n := range msg.Notifications {
		if n.Kind == "" {
			continue
		}
		dup := false
		for _, have := range m.notesAll[:min(len(m.notesAll), 20)] {
			dup = dup || have == n
		}
		if dup {
			continue
		}
		if n.Kind == protocol.NotifySignedOut || n.Kind == protocol.NotifyLimit {
			m.togetherToast(causeOfNote(n))
		}
		m.notesAll = append([]protocol.Notification{n}, m.notesAll[:min(len(m.notesAll), notesKept-1)]...)
	}
	m.notesInView()
	m.notesCame(msg.Notifications)
}

// goToNote goes to what row r is about, which closes the list: its session
// (the terminal switches, focus goes to it), the main harness or a scratch
// shell as its float, or for a forum row its project's forum. A session that has closed says so and the list stays; a
// row with no session does nothing.
func (m *Model) goToNote(r noteRow) tea.Cmd {
	switch {
	case r.ForumProject != "":
		// Not SelectProject: that opens one of the project's sessions first,
		// which would count as visited. The window's own project only
		// changes when the server answers, so go to the row's forum, not
		// the window's.
		m.dropFloats()
		m.leaveCopy()
		m.mode, m.popupShown = modeTab, false
		m.GoToFixed(r.ForumProject, "forum")
		return nil
	case r.Tab == "":
		return nil
	}
	if _, open := m.toastTab(r.Tab); !open {
		m.notice = "That session has closed"
		return nil
	}
	if r.Tab == m.topHarnessID() && r.Tab == m.Selection().Tab {
		// In the main area already: the float would only cover it with itself.
		m.dropFloats()
		m.leaveCopy()
		m.mode, m.popupShown = modeTab, false
		m.Focus(BlockTerminal)
		return nil
	}
	return m.goToWaitingTab(r.Tab)
}

// notesTop is the first line to draw: scroll kept so the last line fills the
// room, of visible lines, when it can.
func notesTop(scroll, lines, visible int) int {
	return max(min(scroll, lines-visible), 0)
}

// notesSelected is which of lines is selected, -1 with no entry to select: the
// one A was on, else the one now where that was.
func (m *Model) notesSelected(lines []noteRow) int {
	if i := slices.IndexFunc(lines, func(r noteRow) bool { return r.Heading == "" && keyOfNote(r) == m.notes.sel }); i >= 0 {
		return i
	}
	for i := min(m.notes.at, len(lines)-1); i >= 0 && i < len(lines); i++ {
		if lines[i].Heading == "" {
			return i
		}
	}
	return -1
}

// notesMove selects the entry by entries further down lines, or up, stopping
// at the last one there is.
func (m *Model) notesMove(lines []noteRow, by int) {
	at := m.notesSelected(lines)
	if at < 0 {
		return
	}
	step := 1
	if by < 0 {
		step, by = -1, -by
	}
	for i := at + step; by > 0 && i >= 0 && i < len(lines); i += step {
		if lines[i].Heading == "" {
			at, by = i, by-1
		}
	}
	m.notesSelect(lines, at)
}

// notesSelect selects line i of lines and has it in view, with the heading
// when it's the first entry.
func (m *Model) notesSelect(lines []noteRow, i int) {
	n := &m.notes
	n.sel, n.at = keyOfNote(lines[i]), i
	top := i
	if i == 1 {
		top = 0
	}
	if h := m.notesHeight(); top < n.scroll {
		n.scroll = top
	} else if i >= n.scroll+h {
		n.scroll = i - h + 1
	}
}

// notesHeight is how many lines of the list show.
func (m *Model) notesHeight() int {
	f := m.openScope()
	if f == nil {
		return 1
	}
	return max(f.Inner(m).H, 1)
}

// Key moves the selection and goes to it. Esc closes the float, and any other
// key does nothing.
func (notesPage) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	lines := m.notesLines()
	by := 0
	key := k.String()
	switch key {
	case "j", "k", "g", "G", "ctrl+d", "ctrl+u":
		if !m.set.Vim {
			return true, nil // vim's moves: the arrows and their like are left
		}
	}
	switch key {
	case "esc":
		return false, nil
	case "enter":
		if i := m.notesSelected(lines); i >= 0 {
			return true, m.goToNote(lines[i])
		}
		return true, nil
	case "j", "down":
		by = 1
	case "k", "up":
		by = -1
	case "pgdown", "ctrl+d":
		by = max(m.notesHeight()/2, 1)
	case "pgup", "ctrl+u":
		by = -max(m.notesHeight()/2, 1)
	case "end", "G":
		by = len(lines)
	case "home", "g":
		by = -len(lines)
	default:
		return true, nil
	}
	m.notes.moved = true
	m.notesMove(lines, by)
	return true, nil
}

// Mouse: a press on an entry goes to what it's about.
func (notesPage) Mouse(m *Model, e BlockMouse) tea.Cmd {
	lines := m.notesLines()
	h := m.notesHeight()
	i := e.Y + notesTop(m.notes.scroll, len(lines), h)
	if e.Kind != MousePress || e.Button != tea.MouseLeft && e.Button != tea.MouseRight || e.Y < 0 || e.Y >= h || i >= len(lines) || lines[i].Heading != "" {
		return nil
	}
	if e.Button == tea.MouseRight {
		return m.openNotifySettings()
	}
	m.notes.moved = true
	m.notesSelect(lines, i)
	return m.goToNote(lines[i])
}

// Wheel scrolls the list, and the selection comes along once it would go out
// of view.
func (notesPage) Wheel(m *Model, delta int) {
	m.notes.moved = true
	lines, h := m.notesLines(), m.notesHeight()
	top := notesTop(m.notes.scroll+delta, len(lines), h)
	m.notes.scroll = top
	at := m.notesSelected(lines)
	if at < 0 || at >= top && at < top+h {
		return
	}
	i, step := top, 1
	if at >= top+h {
		i, step = min(top+h, len(lines))-1, -1
	}
	for ; i >= top && i < min(top+h, len(lines)); i += step {
		if lines[i].Heading == "" {
			m.notes.sel, m.notes.at = keyOfNote(lines[i]), i
			return
		}
	}
}

// notesInView has the selected entry in view after others came above it.
func (m *Model) notesInView() {
	if !m.notesShowing() {
		return
	}
	lines := m.notesLines()
	if i := m.notesSelected(lines); i >= 0 {
		m.notesSelect(lines, i)
	}
}

func (notesPage) Hints(m *Model) []Hint {
	esc := Hint{Key: "esc", Label: "close", Press: "esc"}
	if noteEntries(m.notesLines()) == 0 {
		return []Hint{esc}
	}
	return []Hint{{Key: "⏎", Label: "go to it", Press: "enter"}, {Key: m.dropMoves(), Label: "move"}, esc}
}

// noteParts are the words of row r: its glyph, who and what it says (the
// kind's wording, cleaned), and its project.
func noteParts(r noteRow) (glyph, text, project string) {
	who, what := cleanLine(r.Who), noteWhat(r)
	text = strings.TrimSpace(who + " " + what)
	return r.Glyph, text, cleanLine(r.Project)
}

// noteRowText is row r as plain text, without its time.
func noteRowText(r noteRow) string {
	glyph, text, project := noteParts(r)
	out := strings.TrimSpace(glyph + " " + text)
	if project != "" {
		out += " · " + project
	}
	return out
}

// serverWaiting is what the server says when it has nothing better to.
const serverWaiting = "Claude is waiting"

// noteWhat is what row r says after who: the kind's wording, not saying
// again what the server's text already says.
func noteWhat(r noteRow) string {
	text := cleanLine(r.What)
	switch r.Kind {
	case protocol.NotifyNeedsYou:
		if text == "" || text == serverWaiting {
			return "needs you"
		}
	case protocol.NotifyLook:
		if text == "" {
			return "flagged you"
		}
		if !strings.HasPrefix(text, "flagged you") {
			return "flagged you: " + text
		}
	case protocol.NotifyDone:
		// Its text is what Claude was last asked, which would push the
		// project off the row.
		return "finished"
	case protocol.NotifyStarted:
		return "started"
	case protocol.NotifyForum:
		if r.Count == 1 {
			return "1 forum post"
		}
		return strconv.Itoa(r.Count) + " forum posts"
	case protocol.NotifyStopped:
		if text == "" {
			return "stopped"
		}
		return "stopped: " + text
	case protocol.NotifyOffer:
		return strings.TrimSpace("offered " + text)
	}
	return text
}

// when is row r's time as it shows: how long a waiting row has waited, and
// the clock on the others.
func (r noteRow) when(now time.Time) string {
	switch {
	case !r.Relative:
		return noteClock(r.At, now)
	case r.At == 0: // an older server doesn't say when a plugin called for A
		return ""
	}
	return noteAgo(r.At, now)
}

// noteAgo is how long before now at was, as the waiting rows say it.
func noteAgo(at int64, now time.Time) string {
	d := now.Sub(time.UnixMilli(at))
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	}
	return strconv.Itoa(int(d/(24*time.Hour))) + "d"
}

// noteClock is the time of at as the list says it: the clock.
func noteClock(at int64, now time.Time) string {
	return timetext.Time(time.UnixMilli(at).In(now.Location()))
}

// noteGlyphColour is the colour of row r's glyph: purple for the three
// that mean you, the finished green for ✓, and the text colour for the rest
// while unread, muted once read.
func (m *Model) noteGlyphColour(r noteRow) color.Color {
	th := m.theme
	switch {
	case r.Glyph == "●" || r.Glyph == "✦" || r.Glyph == "◆":
		return th.NeedsYou
	case r.Glyph == "✗":
		return th.Red
	case r.Glyph == "✓" && r.Unread:
		return th.Done
	case r.Unread:
		return th.Text
	}
	return th.Muted
}

// noteLine draws row r inner columns wide: the glyph, then who and what,
// then the project dim after " · ", the time at the right. Text is cut with
// "…" first, so the time stays; a project with too little room goes before
// the text is cut, except on a NEEDS YOU row, which keeps some of it. The
// selected one has the selected background.
func (m *Model) noteLine(r noteRow, inner int, selected bool) string {
	th := m.theme
	bg := lipgloss.NewStyle()
	if selected {
		bg = bg.Background(th.Selected)
	}
	seg := func(s string, fg color.Color, bold bool) string { return bg.Foreground(fg).Bold(bold).Render(s) }
	if r.Heading != "" {
		return fitStyled(seg(r.Heading, th.Muted, true), inner, bg)
	}
	when := r.when(m.now())
	glyph, text, project := noteParts(r)
	avail := inner - ansi.StringWidth(glyph+" ") - ansi.StringWidth(when) - 1
	suffix := ""
	if project != "" {
		// Cut only what doesn't fit. A forum row's project is the only thing
		// naming the forum, so it stays; on others it is cut first, and goes
		// when under minProject columns of it would be left.
		// A pinned row (the ones with a relative time) cuts its question
		// to keep pinnedProject columns, unless that leaves no room for who
		// is asking.
		room := avail - ansi.StringWidth(text) - ansi.StringWidth(" · ")
		keep := min(pinnedProject, ansi.StringWidth(project))
		if r.Relative && avail-ansi.StringWidth(" · ")-keep >= minProject {
			room = max(room, keep)
		}
		switch {
		case room >= ansi.StringWidth(project):
			suffix = " · " + project
		case r.Kind == protocol.NotifyForum && room >= 1:
			suffix = " · " + ansi.Truncate(project, room, "…")
		case r.Kind != protocol.NotifyForum && room >= minProject:
			suffix = " · " + ansi.Truncate(project, room, "…")
		}
	}
	text = ansi.Truncate(text, max(avail-ansi.StringWidth(suffix), 0), "…")
	fg := th.Muted
	if r.Unread {
		fg = th.Text
	}
	left := seg(glyph+" ", m.noteGlyphColour(r), r.Unread) + seg(text, fg, r.Unread) + seg(suffix, th.Muted, false)
	gap := max(inner-ansi.StringWidth(left)-ansi.StringWidth(when), 1)
	return fitStyled(left+bg.Render(strings.Repeat(" ", gap))+seg(when, th.Muted, false), inner, bg)
}

// View draws the list w by h, a cell in from each side.
func (notesPage) View(m *Model, w, h int) string {
	lines := m.notesLines()
	inner := w - 2
	if inner < 1 || h < 1 {
		return ""
	}
	if len(lines) == 0 {
		return " " + lipgloss.NewStyle().Foreground(m.theme.Muted).Render("Nothing today")
	}
	on := m.notesSelected(lines)
	top := notesTop(m.notes.scroll, len(lines), h)
	var out []string
	for i, r := range lines[top:min(top+h, len(lines))] {
		line, rest := m.noteLine(r, min(inner, notesLineMax), top+i == on), lipgloss.NewStyle()
		if top+i == on {
			rest = rest.Background(m.theme.Selected)
		}
		out = append(out, " "+fitStyled(line, inner, rest))
	}
	return strings.Join(out, "\n")
}

// noteWhen is when entry at happened, as the list says it: the time today,
// "yesterday", else the day and month.
func (m *Model) noteWhen(at int64) string {
	now := m.now()
	t := time.UnixMilli(at).In(now.Location())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case !t.Before(today):
		return timetext.Time(t)
	case !t.Before(today.AddDate(0, 0, -1)):
		return "yesterday"
	}
	return timetext.Day(t)
}

// noteWho is who entry n is from: the tab's emoji and name as they were, or
// the plugin's name when it isn't about a tab.
func (m *Model) noteWho(n protocol.Notification) string {
	who := cleanLine(n.Name)
	if who == "" {
		who = cleanLine(n.Plugin)
	}
	if n.Emoji != "" && m.set.TabIcons != "off" {
		if m.set.TabIcons == "symbols" {
			shape, _ := symbolFor(m.symbolSlots(), n.Tab, n.Emoji)
			who = shape + " " + who
		} else {
			who = n.Emoji + " " + who
		}
	}
	return who
}
