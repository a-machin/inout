package app

// This file gets A to the tabs that need them: the toast, a two-line card at
// the top right of the terminal saying what just happened on another tab (or
// what a plugin says), and the action that goes to what needs A. A toast is
// an overlay: it never takes keys, dims anything or moves focus, and it
// fades out in three steps once its time is up.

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

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

// edgeGlyph is the line down a toast's left edge.
const edgeGlyph = "▎"

// toastFor is how long a toast shows.
const toastFor = 4 * time.Second

// toastWidth is the widest a toast gets, edge included, and toastMargin the
// columns of the tab area it leaves free. The pop-ups that size themselves
// like a toast use them too.
const (
	toastWidth  = 60
	toastMargin = 4
)

// The toast overlay is at most toastBoxWidth wide (less 4 columns than the
// terminal), at least toastMinWidth (in a narrower terminal there is none),
// and toastHeight rows: its border and two lines.
const (
	toastBoxWidth = 48
	toastMinWidth = 14
	toastHeight   = 4
)

// toastFadeStep is how long each step of the fade lasts. A toast fades in
// three steps after its time is up: phase 1 mutes its title, phase 2 dims
// all of it, phase 3 takes it down.
const toastFadeStep = 150 * time.Millisecond

// What a toast says happened.
const (
	toastNeedsYou = "needs_you"
	toastFlagged  = "flagged"
	toastDone     = "done"
	toastStopped  = "stopped"
	toastTogether = "together" // every session that a failed sign-in or a limit stopped
	toastPlugin   = "plugin"
	toastNote     = "note" // the line Claude flagged the tab the window is on with
)

// toast is what happened on tab (needs you, flagged with line, done, or a
// plugin's line from plugin), shown until until and then faded out. A
// plugin's toast may have no tab. seq says which toast it is, so the timers
// of an older one do nothing to a newer one; phase is 0 while it shows and
// 1 to 2 while it fades.
type toast struct {
	tab, kind, line, plugin string
	until                   time.Time
	seq, phase              int
	asked                   int64 // when tab's own session asked line at the end of its reply (unix milliseconds), 0 when it's no such question
	count                   int   // the sessions a toastTogether is about
	why                     cause // and what stopped them
}

// toastOverlay is the toast as an overlay over the terminal.
type toastOverlay struct{}

func (toastOverlay) Name() string { return "toast" }

// toastRect is where the toast goes in term (the terminal's inside): its
// top right, one column in from the border and on the first row. Empty when
// term is too small for it.
func toastRect(term Rect) Rect {
	w := min(toastBoxWidth, term.W-4)
	if w < toastMinWidth || term.H < toastHeight {
		return Rect{}
	}
	return Rect{X: term.X + term.W - w - 1, Y: term.Y, W: w, H: toastHeight}
}

// Rect is empty, so nothing is drawn and the mouse goes past, with no toast
// to show or the notifications in view, which have what it says.
// Over a page that starts under it, which has its title and search box there, it
// goes to the bottom, just above the bar. A float with a terminal in it keeps
// it at the top, as what's being typed is at the bottom, and so does the prefix
// menu.
func (toastOverlay) Rect(m *Model, _, term Rect) Rect {
	if m.shownToast() == nil || m.notesShowing() {
		return Rect{}
	}
	r := toastRect(term)
	if f := m.shell.float; f != nil && (m.openTabFloat() == nil || m.termID() == "") && !(m.mode == modePrefix && m.popupShown) {
		if over := clip(r, m.slotRect(f)); over.W > 0 && over.H > 0 {
			r.Y = max(m.shellLayout().Bar.Y-toastHeight, r.Y)
		}
	}
	return m.besideCard(r)
}

func (toastOverlay) View(m *Model, w, h int) string {
	if t := m.shownToast(); t != nil {
		return m.toastView(t, w)
	}
	return ""
}

// Mouse: a press goes to the toast's session and clears it.
func (toastOverlay) Mouse(m *Model, e BlockMouse) tea.Cmd {
	t := m.toast
	if e.Button != tea.MouseLeft || t == nil {
		return nil
	}
	m.clearToast()
	if t.tab == "" || t.kind == toastNote {
		return nil
	}
	return m.goToWaitingTab(t.tab)
}

// startToast makes t the toast, in place of any showing, at phase 0.
func (m *Model) startToast(t *toast) {
	m.toastSeq++
	t.seq = m.toastSeq
	m.toast = t
	m.ShowOverlay(toastOverlay{})
}

// sayToast is startToast for one a card may say already, which isn't drawn then.
// It reports whether it started: it mustn't take the place of another session's,
// and "finished" would come up late, as the card makes way for a menu.
func (m *Model) sayToast(t *toast) bool {
	if m.toastRepeats(t) {
		if m.toast != nil && m.toast.tab != t.tab {
			return false
		}
		if t.kind == toastDone {
			if m.toast != nil && m.toast.kind != toastPlugin {
				m.clearToast() // what it said of the session is over
			}
			return false
		}
	}
	m.startToast(t)
	return true
}

// clearToast takes the toast down.
func (m *Model) clearToast() {
	m.toast = nil
	m.HideOverlay("toast")
}

// toastOnSelect is told whenever the selection changes: a toast about the
// session that has just come on screen has done its job. A note is about
// the open session, and a plugin's toast shows whatever is open.
func (m *Model) toastOnSelect(prev, now Selection) {
	m.openedSeen(now.Tab)
	t := m.toast
	if t == nil || now.Tab == prev.Tab || t.tab != now.Tab || t.kind == toastNote || t.kind == toastPlugin {
		return
	}
	m.clearToast()
}

// toastSeen takes down the toast when it's about tab id of the floating
// space, which is about to show: no change of selection says so.
func (m *Model) toastSeen(id string) {
	m.openedSeen(id)
	if t := m.toast; t != nil && t.tab == id && t.kind != toastNote && t.kind != toastPlugin {
		m.clearToast()
	}
}

// overToast reports whether the toast is drawn over cell x, y.
func (m *Model) overToast(x, y int) bool { return m.overOverlay("toast", x, y) }

// overOverlay reports whether the overlay called name is drawn over cell x, y.
func (m *Model) overOverlay(name string, x, y int) bool {
	for _, o := range m.shell.overlays {
		if o.Name() == name {
			return within(m.overlayRect(o), x, y)
		}
	}
	return false
}

// toastTick is the message that takes a toast down after d.
func toastTick(seq int, d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return toastGoneMsg{seq: seq} })
}

// noteFor is how long a note (a toast for the tab the window is on) shows.
const noteFor = 6 * time.Second

// noteArrived shows the line Claude flagged the focused tab with (inout
// look) as a toast, replacing any showing, and takes it down after noteFor.
// With nothing open the focused tab isn't on screen, though the server
// counts the window as on it: the line is then a flag from another tab.
func (m *Model) noteArrived(msg protocol.Message) tea.Cmd {
	kind := toastNote
	if msg.Tab == m.focused && m.nothingOpen() {
		kind = toastFlagged
	}
	if !m.sayToast(&toast{tab: msg.Tab, kind: kind, line: cleanLine(msg.Text), until: m.now().Add(noteFor)}) {
		return nil
	}
	return toastTick(m.toast.seq, noteFor)
}

// toastGoneMsg comes toastFor after toast seq arrived, to start taking it
// down; toastFadeMsg comes each toastFadeStep after that.
type (
	toastGoneMsg struct{ seq int }
	toastFadeMsg struct{ seq int }
)

// toastChanges puts up a toast when a tab this window isn't on (or its
// float) has just come to need A, been flagged or finished, by comparing
// the tabs now with old. A newer toast replaces the one showing. A tab that
// is new to the window has no toast.
func (m *Model) toastChanges(old []protocol.TabInfo) {
	was := map[string]protocol.TabInfo{}
	for _, t := range old {
		was[t.ID] = t
	}
	for _, t := range append(slices.Clone(m.allTabs), m.floats...) {
		before, ok := was[t.ID]
		if !ok || !m.tabInFocus(&t) || t.Replayed && t.Look == before.Look && t.LookSeen == before.LookSeen {
			continue // new to the window, or said before the server started
		}
		var kind string
		switch {
		case t.Look != "" && !t.LookSeen && (t.Look != before.Look || before.LookSeen):
			kind = toastFlagged
		case t.State == "needs_you" && t.InChat:
			if t.AskedAt == before.AskedAt {
				continue // told already, before a permission prompt, say
			}
			kind = toastNeedsYou
		case t.State == "needs_you" && (before.State != "needs_you" || before.NeedsYou != t.NeedsYou):
			kind = toastNeedsYou
		case t.State == "done" && before.State != "done":
			kind = toastDone
		case t.State == "error" && before.State != "error":
			kind = toastStopped
		default:
			continue
		}
		if m.lookingAt(t) || kind == toastStopped && stopsAll(t) { // those have one between them
			continue
		}
		tab := standsFor(&t)
		line := cleanLine(t.Look)
		var asked int64
		if kind == toastNeedsYou {
			line = cleanLine(t.NeedsYou)
			if t.InChat && tab == t.ID { // not a plugin's space's, whose flag isn't on tab
				asked = t.AskedAt
			}
		}
		if kind == toastDone {
			line = cmp.Or(cleanLine(t.OtherAgent), "Claude") + " has finished"
		}
		if kind == toastStopped {
			line = cmp.Or(cleanLine(t.Stopped), "error")
		}
		if m.sayToast(&toast{tab: tab, kind: kind, line: line, asked: asked, until: m.now().Add(toastFor)}) {
			m.toastNew = true
		}
	}
	m.togetherMore()
}

// lookingAt reports whether A is looking at t: under a float, in one or in
// another pane too.
func (m *Model) lookingAt(t protocol.TabInfo) bool {
	tab := standsFor(&t)
	return tab == m.Selection().Tab || m.inFloat(t.ID) || m.paneInView(tab)
}

// pluginToast shows a plugin's toast (the toast message), replacing any showing.
func (m *Model) pluginToast(msg protocol.Message) {
	text := cleanLine(msg.Text)
	if t, ok := m.toastTab(msg.Tab); text == "" || ok && !m.tabInFocus(&t) {
		return
	}
	if m.sayToast(&toast{tab: msg.Tab, kind: toastPlugin, line: text, plugin: cleanLine(msg.Name), until: m.now().Add(toastFor)}) {
		m.toastNew = true
	}
}

// toastGone is the timer of toast seq going off: once its time is up it
// starts to fade, or goes at once with motion off. A timer of a toast that
// has been replaced does nothing.
func (m *Model) toastGone(seq int) tea.Cmd {
	t := m.toast
	if t == nil || t.seq != seq || t.phase > 0 || m.now().Before(t.until) {
		return nil
	}
	if !m.motionOn() {
		m.clearToast()
		return nil
	}
	t.phase = 1
	return tea.Tick(toastFadeStep, func(time.Time) tea.Msg { return toastFadeMsg{seq: seq} })
}

// toastFade steps toast seq's fade on, and takes it down after the last.
func (m *Model) toastFade(seq int) tea.Cmd {
	t := m.toast
	if t == nil || t.seq != seq || t.phase == 0 {
		return nil
	}
	if t.phase++; t.phase >= 3 {
		m.clearToast()
		return nil
	}
	return tea.Tick(toastFadeStep, func(time.Time) tea.Msg { return toastFadeMsg{seq: seq} })
}

// shownToast is the toast to draw: one whose time isn't up or that is
// fading, about a tab that's still there and the window isn't on.
func (m *Model) shownToast() *toast {
	t := m.toast
	if t == nil || t.phase == 0 && !m.now().Before(t.until) {
		return nil
	}
	if m.toastRepeats(t) {
		return nil
	}
	open := m.Selection().Tab // not m.focused, which may not be on screen
	switch {
	case t.kind == toastNote:
		// A note is about its tab: it shows only while the window is on it,
		// or in it, for a scratch shell.
		if !m.inFloat(t.tab) && (t.tab != open || !m.isTab(t.tab)) {
			return nil
		}
	case t.kind == toastPlugin:
		// The plugin chose to tell A, whatever tab the window is on.
		if t.tab == "" {
			break
		}
		if _, known := m.toastTab(t.tab); !known {
			return nil
		}
	case t.tab != "":
		if _, known := m.toastTab(t.tab); !known || t.tab == open || m.inFloat(t.tab) || m.paneInView(t.tab) {
			return nil
		}
	}
	if _, term := m.floatAreas(); toastRect(term).W == 0 {
		return nil // no room for it
	}
	return t
}

// paneInView reports whether tab is in a pane without the keys that A can
// see: its title says it needs A, so no pop-up has to.
func (m *Model) paneInView(tab string) bool {
	return m.openTabFloat() == nil && !m.covered() &&
		slices.ContainsFunc(m.otherPanes(), func(p layout.Pane) bool { return p.Tab == tab })
}

// inFloat reports whether the open float shows tab id.
func (m *Model) inFloat(id string) bool {
	f := m.openTabFloat()
	return f != nil && id != "" && f.Tab() == id
}

// goToNeedsYou goes to a tab with too many programs, as that can stop the
// others, else to the toast's tab while one is drawn, else to what an agent
// offers to show them (wantshow.go), else (with the list
// showing, which hides the toast) to the top unread row of its NEEDS YOU, else
// to the next tab waiting on A, longest first, going round from the one A is
// on: the one the open float shows, else the one the terminal shows. From a tab
// that isn't waiting it's the one waiting longest. With none waiting,
// that one included, it goes to what an agent has just opened, if anything.
// The first hop of a run of them keeps where A was, for going back.
func (m *Model) goToNeedsYou() tea.Cmd {
	return m.awayFromHere(m.nextNeedsYou)
}

// awayFromHere runs goes, keeping where A was for going back when it moved
// them and no run of hops that's still going has kept it already.
func (m *Model) awayFromHere(goes func() tea.Cmd) tea.Cmd {
	before := m.here()
	onGo, _ := m.backToGoes()
	ended := m.wayBackEnded()
	from := cmp.Or(before, m.Selection().Tab) // under a page, the session it was opened from
	cmd := goes()
	if after := m.here(); after != before {
		if (m.reviewFrom == "" || ended) && after != from {
			m.reviewFrom = from
		}
		m.reviewOn, m.reviewMoves, m.reviewAt = m.Selection().Tab, 0, m.now()
	}
	if p, _ := m.backToGoes(); p != nil && onGo == nil {
		m.goesBack = nil // back is to where this started, not to a card from before
	}
	return cmd
}

// The bottom bar says the way back for wayBackFor, or until the user has gone
// somewhere else wayBackMoves times. The key works on after that.
const (
	wayBackFor   = 2 * time.Minute
	wayBackMoves = 2
)

// saysWayBack reports whether the bottom bar says the way back from what needed
// the user.
func (m *Model) saysWayBack() bool {
	return m.reviewFrom != "" && m.reviewFrom != m.here() && !m.wayBackEnded()
}

func (m *Model) wayBackEnded() bool {
	return m.reviewMoves >= wayBackMoves || m.now().Sub(m.reviewAt) >= wayBackFor
}

// here is the tab A is on: the one the open float shows, else the terminal's,
// and none while a page hides that.
func (m *Model) here() string {
	here := m.Selection().Tab
	if isPage(m.bottomFloat()) {
		here = ""
	}
	if f := m.openScope(); f != nil {
		here = cmp.Or(f.tab, f.found(m), here) // it may be still starting
	}
	return here
}

// goBackFromReview returns to where going to what needs A started.
func (m *Model) goBackFromReview() tea.Cmd {
	id := m.reviewFrom
	m.reviewFrom = ""
	if _, ok := m.toastTab(id); !ok {
		m.notice = "Nowhere to go back to"
		return nil
	}
	m.closeFloats()
	m.viewAgain(id)
	return m.goToWaitingTab(id)
}

func (m *Model) nextNeedsYou() tea.Cmd {
	here := m.here()
	if r, ok := m.runaway(); ok && r.next(here) != "" {
		return m.goToWaitingTab(r.next(here))
	}
	if m.wantAside(here) {
		return nil
	}
	if t := m.toastToGo(here); t != nil {
		m.clearToast()
		return m.goToWaitingTab(t.tab)
	}
	if m.showUp() {
		return m.takeShow()
	}
	if m.notesShowing() {
		for _, r := range m.notesRowsNow() {
			if r.Heading == "SINCE YOU LOOKED" {
				break
			}
			if r.Heading == "" && r.Unread && r.Tab != "" && r.Tab != here {
				return m.goToNote(r)
			}
		}
	}
	if id := m.nextWaiting(here); id != "" {
		m.cardAt = ""
		return m.goToWaitingTab(id)
	}
	if m.openedKeyed() && len(m.openedNow()) > 0 {
		return m.goToOpened()
	}
	m.notice = "Nothing needs you"
	if len(m.waitingOrder()) > 0 {
		m.notice = "Nothing else needs you"
	}
	if m.focusOn != nil {
		m.notice += " in this project" // the bar has the others
	}
	return nil
}

// toastToGo is the toast showing when goToNeedsYou goes to its tab from here.
func (m *Model) toastToGo(here string) *toast {
	t := m.shownToast()
	if t == nil || m.notesShowing() || t.tab == "" || t.tab == here || t.kind == toastNote {
		return nil
	}
	return t
}

// nextWaiting is the tab goToNeedsYou goes to from here when nothing newer has the
// key: a card's, else the next that waits, "" for none.
func (m *Model) nextWaiting(here string) string {
	if id := m.cardGoes(); id != "" {
		return id
	}
	order := m.waitingOrder()
	// A blocked decision the bar names is where the key goes, from any tab.
	// With more than one, from one of them it's the next, so all are reached.
	var blocked []string
	for _, id := range order {
		if t, ok := m.tabInfo(id); ok && id != here && decisionBlocked(t) {
			blocked = append(blocked, id)
		}
	}
	if t, ok := m.tabInfo(here); len(blocked) == 1 || len(blocked) > 1 && !(ok && decisionBlocked(t)) {
		return blocked[0]
	}
	at := slices.Index(order, here) // -1 starts from the first
	for i := range order {
		if id := order[(at+1+i)%len(order)]; id != here {
			return id
		}
	}
	if cards := m.stuckCards(); len(cards) > 0 {
		return cards[0].ID // round again, with nothing else waiting
	}
	return ""
}

// standsFor is the tab A goes to for t: itself, or for a plugin's space the
// tab it belongs to. A shell or pin is gone to in its float, as its
// owner, if it has one, is only who it outlives.
func standsFor(t *protocol.TabInfo) string {
	if t.FloatOf != "" && t.Space != "" {
		return t.FloatOf
	}
	return t.ID
}

// toastTab is tab id when a toast can be about it: an ordinary one, or a
// float's shell or pin.
func (m *Model) toastTab(id string) (protocol.TabInfo, bool) {
	// Looked up for every waiting session on every draw, so neither list is
	// copied.
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.openSpaceTabs()} {
		if i := tabIndex(list, id); i >= 0 {
			return list[i], true
		}
	}
	return protocol.TabInfo{}, false
}

// goToWaitingTab goes to tab id: the main harness in the global float, and a
// shell or pin in its own float.
func (m *Model) goToWaitingTab(id string) tea.Cmd {
	m.leaveCopy()
	m.mode, m.popupShown = modeTab, false
	if id == m.here() {
		m.wantAside(id)
	}
	var cmd tea.Cmd
	switch {
	case id == m.topHarnessID():
		if cmd = m.OpenScope(GlobalFloat, "harness"); !m.mainHarnessUp() {
			return cmd
		}
	case tabIndex(m.FloatingSpaceTabs(), id) >= 0:
		if !m.goToShell(id) {
			return nil
		}
	default:
		if isPage(m.bottomFloat()) {
			m.closeFloats() // it would stay over the session A is going to
		}
		cmd = m.goToAttention(id)
	}
	return cmd
}

const blockedCommand = "decisions.blocked"

// A plugin mark and an agent flag can both be present on one session.
func decisionBlocked(t protocol.TabInfo) bool {
	return slices.ContainsFunc(t.Attention, func(a protocol.Attention) bool {
		return a.Source == decisionsPlugin
	})
}

func (m *Model) goToAttention(id string) tea.Cmd {
	if t, ok := m.tabInfo(id); ok && decisionBlocked(t) {
		return m.goToDecision(id)
	}
	return m.goTo(id)
}

// goToDecision opens the session first. The plugin knows which decision
// blocks it and asks the strip to take focus once it can show that question.
func (m *Model) goToDecision(id string) tea.Cmd {
	cmd := m.goTo(id)
	if c, ok := m.pluginCommand(blockedCommand); ok && c.Plugin == decisionsPlugin && !c.Stopped {
		m.sendCommand(c.ID, id)
	}
	return cmd
}

// goTo opens tab in the terminal and gives it focus, closing any float.
func (m *Model) goTo(tab string) tea.Cmd {
	cmd := m.SelectTab(tab)
	m.Focus(BlockTerminal)
	return cmd
}

// tabRefs is every tab of lists, one list after another, to read and not to
// change. Tabs are big, and the window goes through them several times at
// every drawing.
func tabRefs(lists ...[]protocol.TabInfo) []*protocol.TabInfo {
	n := 0
	for _, l := range lists {
		n += len(l)
	}
	out := make([]*protocol.TabInfo, 0, n)
	for _, l := range lists {
		for i := range l {
			out = append(out, &l[i])
		}
	}
	return out
}

// waitingIDs is waitingOrder over tabs, the ones A can be sent to, and
// floats, each waiting as the tab it stands for.
func waitingIDs(tabs, floats []*protocol.TabInfo) []string {
	type waiting struct {
		id    string
		since int64
		at    int
	}
	var all []waiting
	for i := range len(tabs) + len(floats) {
		var t *protocol.TabInfo
		if i < len(tabs) {
			t = tabs[i]
		} else {
			t = floats[i-len(tabs)]
		}
		if !t.NeedsAttention() {
			continue
		}
		id := standsFor(t)
		at := slices.IndexFunc(tabs, func(t *protocol.TabInfo) bool { return t.ID == id })
		if at < 0 {
			continue // it has gone, or is being closed
		}
		all = append(all, waiting{id, waitingSince(*t), at})
	}
	slices.SortStableFunc(all, func(a, b waiting) int {
		if a.since != b.since {
			if a.since == 0 || b.since == 0 { // from before a restart, so nobody knows
				return int(b.since - a.since)
			}
			return int(a.since - b.since)
		}
		return a.at - b.at
	})
	var out []string
	for _, w := range all {
		if !slices.Contains(out, w.id) {
			out = append(out, w.id)
		}
	}
	return out
}

// waitingSince is when tab t started waiting on A: when its Claude asked,
// when it lit the tab up or when a plugin called for A, whichever came first.
// 0 is a time nobody gave.
func waitingSince(t protocol.TabInfo) int64 {
	var first int64
	sooner := func(at int64) {
		if at > 0 && (first == 0 || at < first) {
			first = at
		}
	}
	if t.State == "needs_you" || t.State == "error" {
		sooner(t.Since)
	}
	if t.Look != "" {
		sooner(t.LookAt)
	}
	for _, a := range t.Attention {
		sooner(a.At)
	}
	return first
}

// waitingFor is what tab t waits on A for, in one line: what its Claude asks,
// why it stopped, what it flagged, or what a plugin says ("blocked on a
// decision"). "" when it waits for nothing. One that's stuck has all that its
// card would say, as the pages that list it have no card.
func waitingFor(t protocol.TabInfo) string {
	_, called := pluginCall(t)
	stopped := ""
	if t.State == "error" {
		stopped = stoppedText(t)
	}
	if s := t.Stuck; s != nil {
		asks := cleanWhole(t.NeedsYou)
		if t.InChat && asksItsFlag(s, t.AskedAt) {
			asks = ""
		}
		blocked := cmp.Or(cleanWhole(s.Decision), cleanWhole(s.Waits))
		if s.More > 0 {
			blocked += ", and " + plural(s.More, "more decision")
		}
		other := "" // what a plugin wants that isn't what the session is stuck on
		if i := slices.IndexFunc(t.Attention, func(a protocol.Attention) bool {
			return a.Source != "agent" && a.Source != decisionsPlugin && a.Text != "" && a.Text != s.Waits
		}); i >= 0 {
			other = cleanWhole(t.Attention[i].Text)
		}
		says := []string{cmp.Or(asks, stopped), other, blocked, cmp.Or(cleanWhole(s.Flag), cleanWhole(t.Look))}
		if all := strings.Join(slices.DeleteFunc(says, func(s string) bool { return s == "" }), " · "); all != "" {
			return all
		}
	}
	return cmp.Or(cleanWhole(t.NeedsYou), stopped, cleanWhole(t.Look), cleanWhole(called))
}

// underState is waitingFor under t's state line, w cells wide: that has why t
// stopped already, when there is room for it.
func underState(t protocol.TabInfo, w int) string {
	has := "✗ " + stoppedText(t)
	if t.Look != "" {
		has = "✦ " + has
	}
	if t.State == "error" && ansi.StringWidth(has) < w { // how long ago comes after it, or "…"
		t.State = ""
	}
	return waitingFor(t)
}

// pluginCall is the first plugin's call for A on t: its mark and its line.
func pluginCall(t protocol.TabInfo) (mark, text string) {
	for _, a := range t.Attention {
		if a.Source != "agent" && a.Text != "" {
			return a.Mark, a.Text
		}
	}
	return "", ""
}

// toastLook is what a toast of kind t says: the glyph and its colour, the
// word after the title, and the message.
func (m *Model) toastLook(t *toast) (glyph string, colour color.Color, word, message string) {
	th := m.theme
	switch t.kind {
	case toastFlagged, toastNote:
		glyph, colour, word = "✦", th.Look, "flagged"
	case toastNeedsYou:
		glyph, colour, word = "●", th.Look, "needs you"
	case toastStopped:
		return "✗", th.Red, "stopped", t.line
	case toastTogether:
		word, message = strconv.Itoa(t.count)+" stopped", "They should carry on when it lifts"
		if t.why.why == claude.SignedOut {
			word, message = word+" so far", "/login in one, then Carry on in the palette"
		}
		return "✗", th.Red, word, message
	case toastPlugin:
		// The glyph is the list's: purple ◆ for the decisions plugin, a
		// neutral · for the rest, whose bar is the accent.
		glyph = noteGlyph(protocol.Notification{Kind: protocol.NotifyPlugin, Plugin: t.plugin})
		if glyph == "◆" {
			return glyph, th.Look, t.plugin, t.line
		}
		return glyph, th.Accent, t.plugin, t.line
	default:
		return "✓", th.Done, "finished", cmp.Or(t.line, "Claude has finished")
	}
	message = t.line
	if message == "" {
		message = "It can't go on without you"
	}
	return glyph, colour, word, message
}

// toastHint is what sits at the right of a toast's second line: the key
// that goes to it from anywhere, "" for no key.
func toastHint(key string) string {
	if key == "" {
		return ""
	}
	return key + " go"
}

// toastView draws t w columns wide: a bar down the left in its kind's
// colour, a thin border on the other sides, on the raised background. Line
// 1 is the glyph, the session's key and title, then the kind (or the
// plugin's name); line 2 is the message with the hint at the right. While
// it fades the title and then all of it go to muted and dim grey.
func (m *Model) toastView(t *toast, w int) string {
	th := m.theme
	glyph, colour, word, message := m.toastLook(t)
	bg := lipgloss.NewStyle().Background(th.Raised)
	title, goes := "", t.tab != "" && t.kind != toastNote
	if tab, known := m.toastTab(t.tab); known {
		title = m.whoOf(tab)
	}
	if t.kind == toastTogether { // its message needs the hint's room
		title, goes = t.why.title(), false
	}
	text, dim, kindFg, msgFg := th.Text, th.Border, colour, th.Muted
	switch {
	case t.phase >= 2:
		text, kindFg = dim, dim
		msgFg = dim
	case t.phase == 1:
		text = th.Muted
	}
	inner := w - 4 // the bar and a space, a space and the border
	if inner < 1 {
		return ""
	}
	seg := func(s string, fg color.Color, bold bool) string {
		return bg.Foreground(fg).Bold(bold).Render(s)
	}
	pad := func(left, right string) string {
		gap := max(inner-ansi.StringWidth(left)-ansi.StringWidth(right), 0)
		return left + bg.Render(strings.Repeat(" ", gap)) + right
	}
	side := seg(edgeGlyph, colour, false)
	if t.phase >= 2 {
		side = seg(edgeGlyph, dim, false)
	}
	edge := seg("│", th.Border, false)
	row := func(content string) string { return side + bg.Render(" ") + content + bg.Render(" ") + edge }

	glyphFg := kindFg
	if glyph == "·" && t.phase == 0 {
		glyphFg = th.Muted
	}
	head := seg(glyph+" ", glyphFg, false)
	suffix := ""
	if word != "" {
		suffix = "· " + word
		if title != "" {
			suffix = " " + suffix
		}
	}
	room := inner - ansi.StringWidth(glyph+" ") - ansi.StringWidth(suffix)
	title = ansi.Truncate(title, max(room, 0), "…")
	line1 := head
	if title != "" {
		line1 += seg(title, text, true)
	}
	if word != "" {
		line1 += seg(suffix, kindFg, false)
	}
	hint := ""
	if goes && m.saysKeys() {
		hint = toastHint(m.rowKey(keys.GoToNeedsYou))
	}
	msgRoom := inner
	if hint != "" {
		msgRoom -= ansi.StringWidth(hint) + 1
	}
	line2 := pad(seg(ansi.Truncate(cleanLine(message), max(msgRoom, 0), "…"), msgFg, false), seg(hint, msgFg, false))

	border := func(corner string) string {
		return side + seg(strings.Repeat("─", w-2)+corner, th.Border, false)
	}
	return strings.Join([]string{border("╮"), row(pad(line1, "")), row(line2), border("╯")}, "\n")
}
