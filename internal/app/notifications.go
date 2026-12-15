package app

// This file is the notification list: today's notifications from every
// tab as an overlay in the terminal's top right. It never takes keys or
// dims anything: a row is a click away from its session, prefix N shows and
// hides it, and it hides itself when the open session changes.
// notelist.go builds its rows and noteread.go says which are read.

import (
	"image/color"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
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

// notesBoxWidth is the widest the list gets, edge included.
const notesBoxWidth = 56

// notesOverlay is the notification list while it shows. scroll is the first
// line drawn, and shown is when entries with no session were last shown at
// the moment the list came up: they stay bold for this showing.
// under is set while the palette or help keeps it off screen.
type notesOverlay struct {
	scroll int
	shown  int64
	under  bool
}

func (*notesOverlay) Name() string { return "notifications" }

// notesShowing reports whether the notification list is on screen, which has
// the toast's corner. The palette and help are typed into, so the list isn't
// drawn while either is open: it comes back when they close, and nothing that
// arrives meanwhile counts as shown.
func (m *Model) notesShowing() bool {
	return m.notes != nil && !m.paletteUp() && !m.helpUp()
}

// notesBack counts what came while the palette or help was open as shown,
// once the list is back on screen. It runs at the end of every Update, so a
// list that goes as they close counts nothing.
func (m *Model) notesBack() {
	if m.notes == nil {
		return
	}
	was := m.notes.under
	m.notes.under = !m.notesShowing()
	if was && !m.notes.under {
		m.notesMarkShown()
	}
}

// toggleNotifications shows the list, asking the server for the history, or
// hides it. It starts from the top, with what another window has read.
func (m *Model) toggleNotifications() {
	if m.notes != nil {
		m.hideNotifications()
		return
	}
	m.loadReads()
	m.notes = &notesOverlay{shown: m.reads.Shown}
	m.ShowOverlay(m.notes)
	m.send(protocol.Message{Type: protocol.TypeNotifications, ID: notesAsk})
	m.notesMarkShown()
}

// hideNotifications takes the list down.
func (m *Model) hideNotifications() {
	m.notes = nil
	m.HideOverlay("notifications")
}

// notesRowsNow are the list's rows: with entries that have no session read
// only as of when the list came up.
func (m *Model) notesRowsNow() []noteRow {
	in := m.noteInput()
	if o := m.notes; o != nil {
		in.Reads.Shown = o.shown
	}
	return noteRows(in)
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
	if m.notes == nil || m.overlayRect(m.notes).W == 0 {
		return false // nothing is drawn, so nothing was seen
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
		m.notesAll = append([]protocol.Notification{n}, m.notesAll[:min(len(m.notesAll), notesKept-1)]...)
	}
	m.notesCame(msg.Notifications)
}

// goToNote goes to what row r is about and hides the list: its session
// (the terminal switches, focus goes to it), or for a forum row its
// project's forum. A session that has closed says so and the list stays; a
// row with no session does nothing.
func (m *Model) goToNote(r noteRow) tea.Cmd {
	switch {
	case r.ForumProject != "":
		// Not SelectProject: that opens one of the project's sessions first,
		// which would count as visited. The window's own project only
		// changes when the server answers, so ask for the row's forum, not
		// goToForum's.
		m.dropFloats()
		m.leaveCopy()
		m.mode, m.popupShown = modeTab, false
		m.shell.scope = ScopeProject
		m.openForum(r.ForumProject)
		m.Focus(BlockTerminal)
		m.hideNotifications()
		return nil
	case r.Tab == "":
		return nil
	case !m.isTab(r.Tab):
		m.notice = "That session has closed"
		return nil
	}
	cmd := m.goTo(r.Tab)
	// Going to the session already open changes nothing, so the list is
	// hidden here as well as when the selection moves.
	m.hideNotifications()
	return cmd
}

// notesTop is the first line to draw: scroll kept so the last line fills the
// room, of visible lines, when it can.
func notesTop(scroll, lines, visible int) int {
	return max(min(scroll, lines-visible), 0)
}

// Rect is the terminal's top right, as the toast's: no wider than
// notesBoxWidth, as tall as its lines and no taller than the terminal less
// 2 rows. Empty when the terminal has no room.
func (*notesOverlay) Rect(m *Model, _, term Rect) Rect {
	if !m.notesShowing() {
		return Rect{}
	}
	w := min(notesBoxWidth, term.W-4)
	h := min(max(len(m.notesLines()), 1)+2, term.H-2)
	if w < toastMinWidth || h < 3 {
		return Rect{}
	}
	return Rect{X: term.X + term.W - w - 1, Y: term.Y, W: w, H: h}
}

// Mouse: a press on a row goes to what it's about. The border and the
// headings do nothing.
func (o *notesOverlay) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Button != tea.MouseLeft {
		return nil
	}
	lines := m.notesLines()
	r := m.overlayRect(o)
	visible := r.H - 2
	i := e.Y - 1 + notesTop(o.scroll, len(lines), visible)
	if e.Y < 1 || e.Y > visible || i < 0 || i >= len(lines) || lines[i].Heading != "" {
		return nil
	}
	return m.goToNote(lines[i])
}

// notesWheel scrolls the list when the wheel is over it. It reports whether
// it was: the wheel then goes nowhere else, with a float open or not.
func (m *Model) notesWheel(msg tea.MouseWheelMsg) bool {
	o := m.notes
	if o == nil {
		return false
	}
	r := m.overlayRect(o)
	if !within(r, msg.X, msg.Y) {
		return false
	}
	switch msg.Button {
	case tea.MouseWheelUp:
		o.scroll--
	case tea.MouseWheelDown:
		o.scroll++
	}
	o.scroll = notesTop(o.scroll, len(m.notesLines()), r.H-2)
	return true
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
	return time.UnixMilli(at).In(now.Location()).Format("15:04")
}

// noteGlyphColour is the colour of row r's glyph: purple for the three
// that mean you, the finished green for ✓, and the text colour for the rest
// while unread, muted once read.
func (m *Model) noteGlyphColour(r noteRow) color.Color {
	th := m.theme
	switch {
	case r.Glyph == "●" || r.Glyph == "✦" || r.Glyph == "◆":
		return th.NeedsYou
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
// the text is cut, except on a NEEDS YOU row, which keeps some of it.
func (m *Model) noteLine(r noteRow, inner int) string {
	th := m.theme
	bg := lipgloss.NewStyle().Background(th.Raised)
	seg := func(s string, fg color.Color, bold bool) string { return bg.Foreground(fg).Bold(bold).Render(s) }
	if r.Heading != "" {
		return fitStyled(seg(r.Heading, th.Muted, true), inner, bg)
	}
	when := noteClock(r.At, m.now())
	if r.Relative {
		when = noteAgo(r.At, m.now())
	}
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

// notesEdge draws a top or bottom edge w columns wide: the corner, label
// (the bold title, or the muted footer), the fill, then right when it fits,
// and the corner.
func (m *Model) notesEdge(w int, corners [2]string, fill, label string, title bool, right string) string {
	th := m.theme
	edge := lipgloss.NewStyle().Background(th.Raised).Foreground(th.Border)
	text := lipgloss.NewStyle().Background(th.Raised).Foreground(th.Muted)
	if title {
		text = text.Foreground(th.Text).Bold(true)
	}
	room := w - 2
	if right != "" && ansi.StringWidth(label)+ansi.StringWidth(right) > room {
		right = ""
	}
	label = ansi.Truncate(label, room-ansi.StringWidth(right), "")
	gap := room - ansi.StringWidth(label) - ansi.StringWidth(right)
	out := edge.Render(corners[0]) + text.Render(label) + edge.Render(strings.Repeat(fill, gap))
	if right != "" {
		out += lipgloss.NewStyle().Background(th.Raised).Foreground(th.Muted).Render(right)
	}
	return out + edge.Render(corners[1])
}

// View draws the list w by h: the title with how many are unread and where
// a click goes, its rows from the scroll, and the keys at the bottom.
func (o *notesOverlay) View(m *Model, w, h int) string {
	th := m.theme
	e := th.Edge
	bg := lipgloss.NewStyle().Background(th.Raised)
	edge := bg.Foreground(th.Border)
	rows := m.notesRowsNow()
	lines := m.notesLines()
	inner := w - 4
	visible := h - 2
	if inner < 1 || visible < 1 {
		return ""
	}
	title := " NOTIFICATIONS "
	if n := noteUnread(rows); n > 0 {
		title = " NOTIFICATIONS · " + strconv.Itoa(n) + " new "
	}
	out := []string{m.notesEdge(w, [2]string{e.TopLeft, e.TopRight}, e.Top, title, true, " click to go ")}
	body := []string{fitStyled(bg.Foreground(th.Muted).Render("Nothing today"), inner, bg)}
	if len(lines) > 0 {
		body = nil
		top := notesTop(o.scroll, len(lines), visible)
		for _, r := range lines[top:min(top+visible, len(lines))] {
			body = append(body, m.noteLine(r, inner))
		}
	}
	for _, row := range body {
		out = append(out, edge.Render(e.Left)+bg.Render(" ")+row+bg.Render(" ")+edge.Render(e.Right))
	}
	out = append(out, m.notesEdge(w, [2]string{e.BottomLeft, e.BottomRight}, e.Bottom, " ^⇧g go to top · ^b N hide ", false, ""))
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
		return t.Format("15:04")
	case !t.Before(today.AddDate(0, 0, -1)):
		return "yesterday"
	}
	return t.Format("02 Jan")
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
