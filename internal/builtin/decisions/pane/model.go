// Package pane is `decisions pane`: the panel a window docks to see
// decisions. It shows the decisions of the tab its window is on, or
// what waits in every session, from the snapshots `decisions serve` sends
// it, and sends serve each thing the user does. It never writes a decision itself.
package pane

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Config is what the pane needs from around it.
type Config struct {
	// Socket and Tab are INOUT_SOCKET and INOUT_TAB_ID, which goto uses.
	Socket, Tab string
	Theme       Theme
	// Act sends an action to serve.
	Act func(Action) error
	// Data is INOUT_PLUGIN_DATA, the plugin's data folder, where pasted
	// images are saved.
	Data string
	// Strip is the pane run as the strip under a session's terminal: it
	// asks InOut for as many rows as it has to show, and esc hands the keys
	// back to the session rather than unfocusing a float.
	Strip bool
	// Settings is INOUT_SETTINGS, InOut's settings file.
	Settings string
	// Place is the file the pane keeps the user's place in, "" for none.
	Place string
}

// Disconnected says serve can't be reached.
type Disconnected struct{}

// done is the end of a call to InOut (InOut set) or an action, with what went
// wrong.
type done struct {
	Err   error
	InOut bool
}

// Model is the pane's Bubble Tea model.
type Model struct {
	cfg Config
	// opened is the strip the user opened, which shows even with nothing waiting,
	// until the user leaves it. InOut doesn't count a float over it as leaving.
	opened    bool
	snap      Snapshot
	have      bool
	every     bool // showing every session rather than this tab
	list      listView
	everyRing string
	width     int
	height    int
	blurred   bool
	status    string // what the pane itself has to say, until the next key

	screen screen
	dv     decisionView // the decision screen
	// drafts is what has been typed into each box, by its key, until it is
	// sent.
	drafts map[string]string
	// boxes is each box the user has typed into, by the same key, so its cursor
	// and pasted images last while the user is away from it. data is the plugin's
	// data folder, where pasted images go.
	boxes map[string]field
	// unsaved is the boxes whose last change the disk refused, which a draft
	// read back must not replace.
	unsaved map[string]bool
	data    string
	heldSeq int // the last held 1's number
	// callsRing is the ring on Claude's calls, and overruling the call
	// being overruled with typed words.
	callsRing  string
	overruling *Decision
	// overruleWhy is an overrule held while the reason box asks why.
	overruleWhy *Action
	// pending is each answer picked here that serve hasn't sent back yet,
	// by folder/id, drawn answered meanwhile (see picked).
	pending map[string]Decision
	// pickNotice is serve's notice when the last pick was made: only a
	// Couldn't save other than it is about a pick.
	pickNotice string
	// sentBefore is the rows it asked for before that.
	sentBefore int
	// sentRows is the rows the strip last asked for, -1 before it has, and
	// sentTab the tab it asked for them for.
	sentRows int
	sentTab  string
	// stripAt is the tab the strip is on, or was when it went to a list.
	stripAt int
	// stripSel is what the strip shows: a decision's folder and id, as its
	// place in the row changes under it, or callsSel or listSel. backSel and
	// backTo are the decision to go back to from those two.
	stripSel, backSel string
	backTo            decisionView
	// undoTicking is while an undoTick is on its way, and still that the
	// countdown is seconds rather than a bar (readMotion).
	undoTicking bool
	// undoOwed is the answer u was pressed for before serve held it. gone says
	// what became of the one u was for when it went, at goneAt. heldTop is how far a held one
	// is scrolled.
	undoOwed, gone string
	undid          string // the hold u last took back
	goneAt         time.Time
	heldTop        int
	still          bool
	stripSessions  map[string]stripSession
	// others is that the strip has the project's other decisions too (withOthers).
	others bool
	// card is what the user chose for the details card with m. rowsMost is the most
	// rows InOut has given the strip at this width, and rowsCapped that it gave
	// fewer than were asked for (cardplace.go).
	card       cardChoice
	rowsMost   int
	rowsCapped bool
	// all is the list of every decision this session has asked.
	all sessionList
	// pointer is where the mouse is (look.go).
	pointer pointer
	// sentAt is when a click last pressed Send (stripClick).
	sentAt time.Time
	// hints is what InOut's bottom bar has been told of the strip's keys.
	hints hintSender

	// unseen holds back what's pressed on a decision the user hasn't had time to see,
	// and own is the one the user last answered, marked not needed or put aside.
	unseen unseen
	own    ownDone

	// jumped is when the user set off to the decision the strip is on, from another
	// tab: InOut has yet to give it the keys.
	jumped time.Time

	// arriving is a pane started in the place of one that went as InOut started
	// again, until it's where that one was: resuming, nil for nowhere known. placed
	// is the last place written down (place.go).
	arriving bool
	resuming *place
	placed   string
}

// New is a pane waiting for its first snapshot.
func New(cfg Config) Model {
	// InOut tells a strip when it has the keys, and it starts without them.
	return Model{cfg: cfg, blurred: cfg.Strip, sentRows: -1, width: 40, height: 20, drafts: map[string]string{}, boxes: map[string]field{}, data: cfg.Data}
}

func (m Model) Init() tea.Cmd { return nil }

// bodyRows is the rows under the header and any notice.
func (m Model) bodyRows() int {
	rows := m.height - 1
	if m.cfg.Strip && m.screen == screenDecision && m.height > 1 {
		rows -= len(m.stripCardLines()) + len(m.foldedCard())
	}
	if m.notice() != "" && (!m.cfg.Strip || m.height > 2) {
		rows--
	}
	return max(1, rows)
}

func (m Model) notice() string {
	if m.status != "" {
		return m.status
	}
	return m.snap.Notice
}

// out is the current view drawn. A pane whose keys InOut's bottom bar
// lists draws none of its own.
func (m Model) out() listOut {
	out := m.screenOut()
	if m.cfg.Socket != "" { // InOut's bar has the keys
		out.Foot = nil
	}
	if m.screen == screenCalls {
		out.Foot = append(m.overruleBox(), out.Foot...)
	}
	return out
}

func (m Model) screenOut() listOut {
	switch m.screen {
	case screenDecision:
		return m.decisionOut()
	case screenCalls:
		return m.callsOut()
	case screenHeld:
		return m.heldOut()
	case screenSession:
		return m.sessionListOut()
	}
	if m.every {
		return everyLines(m.snap.Every, m.everyRing, m.width, !m.blurred)
	}
	return listLines(m.snap.Decisions, m.list, m.width, m.bodyRows(), !m.blurred, m.snap.Unreadable, timeNow())
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// settle puts each ring on a stop that is there.
func (m Model) settle() Model {
	if !m.have {
		return m
	}
	if out := everyLines(m.snap.Every, m.everyRing, m.width, true); !has(out.Stops, m.everyRing) {
		m.everyRing = out.First
	}
	if out := listLines(m.snap.Decisions, m.list, m.width, m.bodyRows(), true, 0, timeNow()); !has(out.Stops, m.list.Ring) {
		m.list.Ring = out.First
	}
	if out := m.callsOut(); !has(out.Stops, m.callsRing) {
		m.callsRing = out.First
	}
	return m
}

func (m Model) ring() string {
	switch m.screen {
	case screenDecision:
		if m.dv.box != nil {
			return decisionBoxKey(m.dv.dec, *m.dv.box)
		}
		return m.dv.ring
	case screenCalls:
		if m.overruling != nil {
			return overruleKey(*m.overruling)
		}
		return m.callsRing
	case screenSession:
		return m.listRing()
	}
	if m.every {
		return m.everyRing
	}
	return m.list.Ring
}

func (m Model) setRing(k string) Model {
	if m.every {
		m.everyRing = k
	} else {
		m.list.Ring = k
	}
	return m
}

func (m Model) move(by int) Model {
	stops := m.out().Stops
	if len(stops) == 0 {
		return m
	}
	at := 0
	for i, s := range stops {
		if s == m.ring() {
			at = i
		}
	}
	return m.setRing(stops[min(max(at+by, 0), len(stops)-1)])
}

func (m Model) act(a Action) tea.Cmd {
	act := m.cfg.Act
	return func() tea.Msg {
		if act == nil {
			return done{Err: errors.New("decisions serve isn't running")}
		}
		return done{Err: act(a)}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case Theme:
		m.cfg.Theme = msg
		return m, nil
	case tea.MouseMotionMsg:
		m.pointer = pointer{msg.X, msg.Y, true}
		if !m.dv.drag {
			return m, nil
		}
	case tea.KeyPressMsg:
		m.pointer.on = false
	}
	var next tea.Model
	var cmd tea.Cmd
	waited := m.unseen // a press makes it longer below
	if u, stop := m.unseen.stops(msg); stop {
		m.unseen, m.status = u, u.text
		next = m
	} else {
		next, cmd = m.update(msg)
	}
	if !m.cfg.Strip {
		if nm, ok := next.(Model); ok {
			nm = nm.changedUnder(m, msg).resumed(msg).keepPlace(msg)
			nm, send := nm.sendStripHints()
			return nm, batch(batch(cmd, nm.unseen.endsAfter(waited)), send)
		}
		return next, cmd
	}
	nm, ok := next.(Model)
	if !ok {
		return next, cmd
	}
	if _, snapshot := msg.(Snapshot); snapshot {
		var undo tea.Cmd
		nm, undo = nm.sawGo(m).undoOwing()
		cmd = batch(cmd, undo)
	}
	nm = nm.movedOn(m).settleStrip(msg).stripShow().keepRow(m, msg)
	held := nm.unseen
	nm = nm.changedUnder(m, msg).followed()
	why := ""
	if nm.unseen.until.After(held.until) && !nm.blurred {
		why = nm.unseen.why
	}
	if m.answeredLast(nm, msg) {
		left := nm.whyLeft(m)
		cmd = batch(cmd, nm.act(Action{Do: "dock-leave", Reason: left}))
		if _, typing := m.activeField(); typing && left != "" {
			nm.unseen = unseenTyping(left) // for what comes before InOut has the keys
		}
	}
	// Only the snapshot that requested this decision may take the keys.
	// The row count can be unchanged when jumping within the same session.
	s, snapshot := msg.(Snapshot)
	focus := snapshot && (nm.screen == screenDecision && s.View == "decision:"+tabKey(nm.dv.dec) || nm.screen == screenHeld && s.View == "decision:"+nm.stripSel)
	switch {
	case snapshot && s.View == "open":
		nm.opened, focus = true, true
	case snapshot && s.Tab.ID != nm.sentTab:
		nm.opened = false
	}
	if _, left := msg.(tea.BlurMsg); left {
		nm.opened = false
	}
	if !nm.have {
		// There is nothing to ask for, or anyone to ask, until serve
		// answers. It is asked again then: InOut may have started again too.
		nm.sentRows = -1
	} else if want := nm.stripRows(); want != nm.sentRows || nm.snap.Tab.ID != nm.sentTab || focus || why != "" {
		nm.sentBefore = nm.sentRows
		nm.sentRows, nm.sentTab = want, nm.snap.Tab.ID
		ask := nm.act(Action{Do: "dock-size", Rows: want, Focus: focus, Keep: true, Tab: nm.snap.Tab.ID, Reason: why})
		cmd = batch(cmd, func() tea.Msg {
			// Done, it says nothing, or the row a notice needs would clear it.
			if d := ask().(done); d.Err != nil {
				return d
			}
			return nil
		})
	}
	if !nm.undoTicking && slices.ContainsFunc(nm.snap.StripHolds, func(h Hold) bool { return h.Until.After(timeNow()) }) {
		nm.undoTicking = true
		if _, again := msg.(undoTick); !again {
			cmd = batch(cmd, readMotion(nm.cfg))
		}
		cmd = batch(cmd, later(undoStep, func(time.Time) tea.Msg { return undoTick{} }))
	}
	nm, send := nm.sendStripHints()
	return nm, batch(batch(cmd, nm.unseen.endsAfter(waited)), send)
}

// showsRef is whether the strip has gone to the waiting decision view names.
func (m Model) showsRef(view string) bool {
	return slices.ContainsFunc(stripTabs(m.snap.Decisions), func(d Decision) bool {
		return view == "decision:"+d.Folder+"/"+d.ID && m.stripSel == tabKey(d)
	})
}

// answeredLast is whether next, after msg, has nothing left where m had: the user's
// next words are for Claude. Not from a list. In the middle of typing too:
// whyLeft has InOut hold the rest of it.
func (m Model) answeredLast(next Model, msg tea.Msg) bool {
	s, snapshot := msg.(Snapshot)
	if !snapshot || s.View != "" || m.blurred || !m.have || s.Session != m.snap.Session || next.onStripList() {
		return false
	}
	had, _ := m.stripHeader()
	has, _ := next.stripHeader()
	return len(had.Segs) > 0 && len(has.Segs) == 0
}

// settleStrip is the strip after msg, back on what stepping in opens while the
// keys are elsewhere.
func (m Model) settleStrip(msg tea.Msg) Model {
	switch msg := msg.(type) {
	case tea.FocusMsg:
		m.jumped = time.Time{}
	case tea.BlurMsg:
		m.jumped = time.Time{}
		return m.toRest()
	case Snapshot:
		if m.blurred {
			switch {
			case strings.HasPrefix(msg.View, "decision:") && m.showsRef(msg.View):
				m.jumped = timeNow()
			case msg.View != "" || msg.Tab.ID != m.sentTab:
				m.jumped = time.Time{}
			}
			return m.toRest()
		}
	}
	return m
}

// undoTick draws the strip's countdowns again.
type undoTick struct{}

// batch runs both commands, either of which may be nil.
func batch(a, b tea.Cmd) tea.Cmd {
	if a == nil {
		return b
	}
	return tea.Batch(a, b)
}

// stripRows is how many rows the strip has to show with the keys: none where it
// has no line, one with nothing to answer or list, else its header, notice and
// what the screen draws.
func (m Model) stripRows() int {
	// As with the keys: the notes that name keys can take a row more, and
	// stepping in or out would size it twice.
	m.blurred = false
	if !m.hasLine() {
		return 0
	}
	if row, _ := m.stripHeader(); len(row.Segs) == 0 || m.screen == screenList {
		return 1
	}
	if m.screen == screenDecision {
		return m.decisionRows() + m.gapRows()
	}
	out := m.out()
	n := 1 + len(out.Lines) + len(out.Foot)
	if m.notice() != "" {
		n++
	}
	return n
}

// giveBack gives the user's keys back: to the session from a strip, else it unfocuses
// the pane's float.
func (m Model) giveBack() tea.Cmd {
	if m.cfg.Strip {
		return m.act(Action{Do: "dock-leave"})
	}
	return m.act(Action{Do: "unfocus"})
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.sizedTo(msg), nil
	case tea.FocusMsg:
		m.blurred = false
		if m.have {
			m = m.withOthers(true)
		}
		if m.screen == screenDecision {
			m = m.loadDecisionDrafts(m.dv.dec)
		}
	case tea.BlurMsg:
		m.blurred = true
		if m.status == m.unseen.text {
			m.status = "" // not news by the next time the user steps in
		}
		m = m.leaveList()
		if m.have {
			m = m.withOthers(true)
		}
	case undoTick:
		m.undoTicking = false
	case unseenOver:
		m.unseen, m.status = m.unseen.over(m.status)
	case motionRead:
		m.still = msg.still
	case hintsSent:
		return m.stripHintsLanded(msg)
	case hintsAgain:
		if msg.seq == m.hints.seq {
			m.hints.waiting = false
		}
	case Disconnected:
		m.have = false
	case Snapshot:
		half := m.halfWritten() // before the drafts are read again
		if m.cfg.Strip {
			if msg.Session != m.snap.Session || msg.Tab.ID != m.snap.Tab.ID {
				m = m.leaveList()
			}
			if msg.Session != m.snap.Session {
				if m.stripSessions == nil {
					m.stripSessions = map[string]stripSession{}
				}
				m.stripSessions[m.snap.Session] = stripSession{at: m.stripAt, sel: m.stripSel, card: m.card}
				next := m.stripSessions[msg.Session]
				m.stripAt, m.stripSel, m.card = next.at, next.sel, next.card
				m.overruling, m.overruleWhy = nil, nil
				m.screen = screenList
			}
			var local []Call
			for _, c := range msg.Calls {
				if msg.Session != "" && c.Session == msg.Session {
					local = append(local, c)
				}
			}
			msg.Calls = local
		}
		moved := msg.Session != m.snap.Session || msg.Tab.ID != m.snap.Tab.ID || !m.have || msg.View != ""
		m.snap, m.have = msg, true
		m = m.withOthers(moved)
		nameClashes(&m.snap)
		m = m.reapply()
		m = m.loadDrafts()
		if msg.View == "every" {
			return m.showEvery()
		}
		if ref, ok := strings.CutPrefix(msg.View, "decision:"); ok {
			return m.showDecision(ref)
		}
		if m.screen == screenDecision {
			was := m.dv.dec
			if d, ok := m.findNow(was.Folder, was.ID); ok {
				m.dv.dec, m.dv.toShow = d, map[toShowAt]int{}
				m = m.wentElsewhere(was, half)
			}
		}
		return m.settle(), nil
	case heldOne:
		return m.heldDone(msg)
	case done:
		if !m.unseen.waits() {
			m.status = ""
		}
		if msg.Err != nil {
			m.own = ownDone{} // it may not have been taken
			m.status = msg.Err.Error()
		}
	case tea.PasteMsg:
		if key, ok := m.activeField(); ok && m.have {
			m = m.keepField(key, m.sizedField(key).paste(msg.Content, m.data, timeNow()))
		}
	case clipboardRead:
		if msg.Err != nil {
			m.status = msg.Err.Error()
		}
		if key, ok := m.activeField(); ok && m.have && key == msg.Box {
			switch {
			case msg.Image != "":
				m = m.keepField(key, m.sizedField(key).addImage(msg.Image))
			case msg.Text != "":
				m = m.keepField(key, m.sizedField(key).paste(msg.Text, m.data, timeNow()))
			}
		}
	case tea.MouseWheelMsg:
		if m.cfg.Strip && m.have {
			switch msg.Button {
			case tea.MouseWheelUp:
				return m.stripWheel(-1), nil
			case tea.MouseWheelDown:
				return m.stripWheel(1), nil
			}
		}
	case tea.MouseMotionMsg:
		if m.screen == screenDecision && isOrder(m.dv.dec) && msg.Button == tea.MouseLeft {
			return m.dragged(msg.Y), nil
		}
		m.dv.drag = false // let go outside
	case tea.MouseReleaseMsg:
		m.dv.drag = false
	case tea.MouseClickMsg:
		m.dv.dragY = msg.Y
		if m.cfg.Strip && m.have && msg.Button == tea.MouseLeft {
			return m.stripClick(msg.X, msg.Y)
		}
	case tea.KeyPressMsg:
		m.blurred = m.blurred && !m.cfg.Strip // keys come only to one that has them
		if msg.String() == "esc" {
			// In the reason box esc goes back with nothing answered;
			// anywhere else it gives the keys back to the tab.
			if r, ok := m.closeReason(); ok {
				return r, m.escUsed()
			}
			// A text box goes first, and the next esc leaves.
			if key, typing := m.activeField(); typing {
				if m.editing() && m.openField(key).emptied() {
					m = m.dropField(key)
				}
				m.dv.box, m.overruling = nil, nil
				m.dv.ring = optKey(m.dv.highlight)
				return m, m.escUsed()
			}
			if back, ok := m.listBack(); ok {
				return back, nil
			}
			m.opened = false // the line with nothing waiting goes
			m = m.leaveList()
			return m, m.giveBack()
		}
		if field, ok := m.activeField(); ok && m.have {
			return m.fieldKey(field, msg)
		}
		return m.key(msg.String())
	}
	return m, nil
}

// showEvery goes to the every-session view, leaving a decision or Claude's
// calls as their own keys would.
func (m Model) showEvery() (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch m.screen {
	case screenDecision:
		m = m.leave()
	case screenCalls:
		m.screen = screenList
		m.overruling, m.overruleWhy = nil, nil
		cmd = m.act(Action{Do: "leftCalls"})
	}
	m.every = true
	return m.settle(), cmd
}

// showDecision opens "<folder>/<id>" on the decision screen, as enter on
// its row would (the user pressed enter or p on it in the decisions
// tab), leaving Claude's
// calls or another decision first.
func (m Model) showDecision(ref string) (tea.Model, tea.Cmd) {
	cut := strings.LastIndex(ref, "/")
	if cut < 0 {
		return m.settle(), nil
	}
	folder, id := ref[:cut], ref[cut+1:]
	if m.cfg.Strip {
		// The strip orders its own waiting decisions with blocked ones
		// first. A decision elsewhere in Every mustn't open here.
		for i, d := range stripTabs(m.snap.Decisions) {
			if d.Folder == folder && d.ID == id {
				return m.selectTab(i), nil
			}
		}
		m.status = id + " isn't waiting here any more."
		return m, nil
	}
	d, ok := m.findDecision(folder, id)
	if !ok && m.snap.Open != nil && m.snap.Open.Folder == folder && m.snap.Open.ID == id {
		d, ok = *m.snap.Open, true
	}
	if !ok {
		m.status = id + " isn't here any more."
		return m.settle(), nil
	}
	var cmd tea.Cmd
	switch m.screen {
	case screenDecision:
		m = m.leave()
	case screenCalls:
		m.screen = screenList
		m.overruling, m.overruleWhy = nil, nil
		cmd = m.act(Action{Do: "leftCalls"})
	}
	return m.openDecision(d), cmd
}

func (m Model) key(k string) (tea.Model, tea.Cmd) {
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	if k == "esc" {
		return m, m.giveBack()
	}
	if !m.have {
		return m, nil
	}
	m.status = ""
	if m.cfg.Strip && k == "u" {
		return m.undoKey()
	}
	m.goneAt = time.Time{}
	if m.cfg.Strip && k == "D" {
		if _, typing := m.activeField(); !typing {
			return m, m.openAll()
		}
	}
	if sel := map[string]string{"C": callsSel, "S": listSel}[k]; m.cfg.Strip && sel != "" {
		if _, typing := m.activeField(); !typing {
			return m.toggleList(sel), nil
		}
	}
	if next, ok := m.stripMove(k); ok {
		return next, nil
	}
	if m.cfg.Strip && m.screen == screenList {
		return m, nil
	}
	if m.screen == screenHeld {
		switch k {
		case "s":
			return m.sendReady()
		case m.cfg.vi("j"), "down":
			return m.scrollHeld(1), nil
		case m.cfg.vi("k"), "up":
			return m.scrollHeld(-1), nil
		}
		return m, nil // only to read, until it's taken back
	}
	if m.cfg.Strip && k == "m" && m.screen == screenDecision {
		if _, typing := m.activeField(); !typing {
			return m.toggleCard(), nil
		}
	}
	switch m.screen {
	case screenDecision:
		if m.dv.call {
			return m.openCallKey(k)
		}
		return m.decisionKey(k)
	case screenCalls:
		return m.callsKey(k)
	case screenSession:
		return m.listKeyPress(k), nil
	}
	switch k {
	case "C":
		return m.openCalls()
	case "tab":
		m.every = !m.every
	case m.cfg.vi("j"), "down":
		m = m.move(1)
	case m.cfg.vi("k"), "up":
		m = m.move(-1)
	case "h":
		return m, m.act(Action{Do: "hide"})
	}
	if m.every {
		return m.everyKey(k)
	}
	return m.listKey(k)
}

// listKey is a key in this tab's list.
func (m Model) listKey(k string) (tea.Model, tea.Cmd) {
	out := m.out()
	switch k {
	case "space", " ", "enter":
		ring := m.list.Ring
		if k != "enter" && strings.HasPrefix(ring, "row:") {
			break
		}
		switch {
		case strings.HasPrefix(ring, "group:"):
			m.list = toggleGroup(m.list, strings.TrimPrefix(ring, "group:"))
		case strings.HasPrefix(ring, "section:"):
			rest := strings.TrimPrefix(ring, "section:")
			cut := strings.LastIndex(rest, ":")
			group, section := rest[:cut], rest[cut+1:]
			if m.list.SectionTab != group {
				m.list.OpenSection = ""
			}
			m.list = toggleSection(m.list, section)
			m.list.SectionTab = group
		case strings.HasPrefix(ring, "row:"):
			for _, d := range m.snap.Decisions {
				if "row:"+d.ID == ring {
					return m.openDecision(d), nil
				}
			}
		}
	case "n", "o":
		if out.Pager != nil {
			by := 1
			if k == "o" {
				by = -1
			}
			m.list = movePage(m.list, by, out.Pager.Total, out.Pager.Size)
		}
	case "s":
		return m.sendReady()
	case "p":
		for _, d := range m.snap.Decisions {
			if "row:"+d.ID == m.list.Ring {
				m.own = ownNow(d.Folder, d.ID)
				return m, parkAct(m, d)
			}
		}
	}
	return m.settle(), nil
}

// everyKey is a key in the every-session view.
func (m Model) everyKey(k string) (tea.Model, tea.Cmd) {
	at := m.out().Targets[m.everyRing]
	switch k {
	case "t":
		switch {
		case at.Project == "":
		case at.Step == 0:
			m.status = fmt.Sprintf("%s is a repository, not an InOut project, so it has no step.", at.Project)
		default:
			return m, m.act(Action{Do: "step", Project: at.ProjectID, Tab: at.Tab})
		}
	case "s":
		// An open tab's answers go to it; a closed session's, serve opens
		// a tab to resume.
		if at.Session != "" {
			if d, on := m.under(); on && d.State == "ready" {
				m.own = ownNow(d.Folder, d.ID)
			}
			return m, m.act(Action{Do: "send", Session: at.Session})
		}
		m.status = "That has no Claude session to send to."
	case "g":
		if at.Tab == "" {
			if at.Closed {
				m.status = "That session has no tab open."
			}
			return m, nil
		}
		return m, gotoTab(m.cfg, at.Tab, nil)
	case "p":
		for _, p := range m.snap.Every {
			for _, t := range p.Tabs {
				for _, d := range t.Decisions {
					if everyKey(d) == m.everyRing {
						m.own = ownNow(d.Folder, d.ID)
						return m, parkAct(m, d)
					}
				}
			}
		}
	case "enter":
		switch {
		case strings.HasPrefix(m.everyRing, "row:"):
			for _, p := range m.snap.Every {
				for _, t := range p.Tabs {
					for _, d := range t.Decisions {
						if everyKey(d) == m.everyRing {
							return m.openDecision(d), nil
						}
					}
				}
			}
		case at.Tab != "":
			return m, gotoTab(m.cfg, at.Tab, nil)
		}
	}
	return m.settle(), nil
}

// header is the pane's first line.
func (m Model) header() string {
	switch m.screen {
	case screenDecision:
		return "Decisions · " + m.dv.dec.ID
	case screenCalls:
		n := "none"
		if len(m.snap.Calls) > 0 {
			n = fmt.Sprint(len(m.snap.Calls))
		}
		if m.snap.CallsSince == "" {
			return "Claude's calls · " + n
		}
		return "Claude's calls · " + n + " since you looked at " + when(m.snap.CallsSince, timeNow())
	}
	calls := ""
	if n := len(m.snap.Calls); n > 0 {
		calls = " · C " + plural(n, "call", "calls")
	}
	if m.every {
		older := m.snap.EveryOlder
		h := fmt.Sprintf("Decisions · every session · %d waiting", max(everyWaiting(m.snap.Every)-older, 0))
		if older > 0 {
			h += fmt.Sprintf(" · %d older", older)
		}
		return h + calls
	}
	h := fmt.Sprintf("Decisions · this tab · %d waiting", countsOf(m.snap.Decisions).Open)
	h += calls
	if m.snap.Decides != "" { // last, as it's what a narrow pane can do without
		h += " · " + m.snap.Decides
	}
	return h
}

func (m Model) View() tea.View {
	drawn := m.pointer.lit(m.screenLines())
	lines := make([]string, len(drawn))
	for i, l := range drawn {
		lines[i] = m.cfg.Theme.Render(l)
	}
	if m.cfg.Strip && m.have && m.snap.Tab.ID != "" && len(lines) > 0 {
		// Whose frame this is: InOut leaves the strip blank while it shows
		// another session's.
		lines[0] = ansi.SetHyperlink("inout://strip/"+m.snap.Tab.ID) + cmp.Or(lines[0], " ") + ansi.ResetHyperlink()
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.ReportFocus = true
	if m.cfg.Strip {
		v.MouseMode = tea.MouseModeAllMotion
	}
	return v
}

// screenLines is the pane as drawn, before anything lights up.
func (m Model) screenLines() []Line {
	var lines []Line
	switch {
	case !m.have:
		text := "Waiting for decisions serve"
		if m.cfg.Strip {
			text = "Waiting for Decisions…"
		}
		lines = append(lines, plain(CutToWidth(text, m.width), Style{Dim: true}))
	case m.screen == screenList && !m.every && m.snap.Tab.ID == "":
		lines = append(lines, plain(m.header(), Style{Bold: true}),
			plain("Waiting for InOut to say which tab this window is on", Style{Dim: true}))
	case m.cfg.Strip && m.blurred:
		lines = append(lines, m.restLine())
	default:
		head := plain(CutToWidth(m.header(), m.width), Style{Bold: true})
		if m.cfg.Strip {
			row, _ := m.stripHeader()
			if len(row.Segs) == 0 {
				head = m.nothingLine()
			}
			if len(row.Segs) > 0 {
				head = row
				if m.height > 1 {
					lines = append(lines, m.stripCardLines()...)
				}
			}
		}
		lines = append(lines, head)
		if m.cfg.Strip && (m.height <= 1 || m.screen == screenList) {
			break
		}
		if m.cfg.Strip {
			lines = append(lines, m.foldedCard()...)
		}
		if n := m.notice(); n != "" && (!m.cfg.Strip || m.height > 2) {
			lines = append(lines, plain(CutToWidth(n, m.width), Style{Colour: "warning"}))
		}
		out := m.out()
		body := m.visibleBody(out)
		if m.cfg.Strip {
			body = m.withCardBeside(body)
		}
		for _, l := range append(body, out.Foot...) {
			if m.cfg.Strip {
				if len(lines) >= m.height {
					break
				}
				l = cutLine(l, m.width)
			}
			lines = append(lines, l)
		}
	}
	if _, typing := m.activeField(); typing && m.cfg.Strip {
		alive := []string{"u"}
		if m.editing() {
			alive = append(alive, "enter")
		}
		lines = inert(lines, alive...)
		for i := range lines {
			lines[i].Zone = "" // a click picks no option either
		}
	}
	return lines
}

// window is the lines that fit in room rows, keeping the ring's line in
// view.
func window(lines []Line, ring string, room int) []Line {
	room = max(1, room)
	if len(lines) <= room {
		return lines
	}
	at := 0
	for i, l := range lines {
		if l.Key == ring && ring != "" {
			at = i
		}
	}
	start := min(max(0, at-room+2), len(lines)-room)
	return lines[start : start+room]
}

// itemWindow is window with a row saying how many lines are above or below when
// an order's items are among them.
func itemWindow(lines []Line, ring string, room int) []Line {
	out := window(lines, ring, room)
	if len(out) == len(lines) || len(out) < 3 {
		return out
	}
	at := slices.IndexFunc(lines, func(l Line) bool { return l.Key == ring && ring != "" })
	start := min(max(0, at-room+2), len(lines)-room)
	end := start + len(out)
	out = slices.Clone(out)
	if saysAbove(lines, start, room) {
		out[0] = plain("↑ "+plural(start+1, "more line", "more lines"), Style{Dim: true})
	}
	if end < len(lines) && hasItem(lines[end-1:]) {
		out[len(out)-1] = plain("↓ "+plural(len(lines)-end+1, "more line", "more lines"), Style{Dim: true})
	}
	return out
}

// pendingFor is how long a pick is drawn answered while serve's snapshots
// still show it open.
const pendingFor = 10 * time.Second

// pendingKey names a decision by its store folder and id.
func pendingKey(folder, id string) string { return folder + "/" + id }

// picked draws a decision answered straight away, before serve has saved
// it, and keeps it so until a snapshot has caught up (reapply). It
// changes copies, never the snapshot serve sent.
func (m Model) picked(d Decision, a Answer) Model {
	a.AnsweredAt = timeNow().UTC().Format(time.RFC3339Nano)
	d.State, d.Answer, d.Holding = "ready", &a, m.cfg.Strip // the strip's goes by itself
	if m.pending == nil {
		m.pending = map[string]Decision{}
	} else {
		m.pending = maps.Clone(m.pending)
	}
	m.pending[pendingKey(d.Folder, d.ID)] = d
	m.own = ownNow(d.Folder, d.ID)
	m.pickNotice = m.snap.Notice
	m.snap = withPending(m.snap, map[string]Decision{pendingKey(d.Folder, d.ID): d})
	return m
}

// reapply puts the picks serve hasn't caught up with over a new snapshot.
// A pick is dropped once the snapshot's own copy is no longer open or
// live, after pendingFor, or when serve says it couldn't save (a notice
// new since the pick, not one already showing when it was made).
func (m Model) reapply() Model {
	if len(m.pending) == 0 {
		return m
	}
	if strings.HasPrefix(m.snap.Notice, "Couldn't save") && m.snap.Notice != m.pickNotice {
		m.pending, m.own = nil, ownDone{}
		return m
	}
	keep := map[string]Decision{}
	now := timeNow()
	for k, p := range m.pending {
		cur, ok := m.findDecision(p.Folder, p.ID)
		// One sent again after u is saved already, and not yet on its way.
		again := p.Holding && !cur.Holding && ReadyToSend(cur.State, cur.HeldFor != nil, cur.ToldAt != "")
		if !ok || cur.State != "open" && cur.State != "live" && !again {
			continue
		}
		if at, err := time.Parse(time.RFC3339Nano, p.Answer.AnsweredAt); err != nil || now.Sub(at) > pendingFor {
			continue
		}
		keep[k] = p
	}
	m.pending = keep
	m.snap = withPending(m.snap, keep)
	return m
}

// withPending is a snapshot with each pending decision's state and answer
// in every place findDecision looks, copying each list it changes.
func withPending(s Snapshot, pending map[string]Decision) Snapshot {
	if len(pending) == 0 {
		return s
	}
	over := func(ds []Decision) []Decision {
		var out []Decision
		for i, x := range ds {
			p, ok := pending[pendingKey(x.Folder, x.ID)]
			if !ok {
				continue
			}
			if out == nil {
				out = slices.Clone(ds)
			}
			out[i].State, out[i].Answer, out[i].Holding = p.State, p.Answer, p.Holding
		}
		if out == nil {
			return ds
		}
		return out
	}
	s.Decisions = over(s.Decisions)
	every := slices.Clone(s.Every)
	for i := range every {
		every[i].Tabs = slices.Clone(every[i].Tabs)
		for j := range every[i].Tabs {
			every[i].Tabs[j].Decisions = over(every[i].Tabs[j].Decisions)
		}
	}
	s.Every = every
	calls := slices.Clone(s.Calls)
	for i, c := range calls {
		if p, ok := pending[pendingKey(c.Folder, c.ID)]; ok {
			calls[i].State, calls[i].Answer = p.State, p.Answer
		}
	}
	s.Calls = calls
	return s
}
