package pane

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// OverlayModel is the decisions tab's first view, Waiting (tab.go): every
// session's decisions, those of the session the user is on first, then Claude's
// calls since the user last looked, from the Overlay of the snapshot serve sends it.
// Its s holds the answers for a few seconds before they go, so u can put them back.
// Enter on a decision opens the floating panel (panel.go) in its place, whose
// keys answer, ask or mark it not needed; what the user was typing on one left
// unsent is kept (parked.go). p opens the decisions pane. The big picture
// (board.go) is this model drawn large.

const (
	// panelWidth is the most columns a decision's text takes, however wide
	// the tab. The lists draw at it, and at overlayHeight rows, until
	// InOut says its size.
	panelWidth    = 100
	overlayHeight = 30
	// noSession is what s and o say on a decision with no session,
	// onACall on one of Claude's calls, and nothingSelected with no row.
	noSession       = "That decision has no session to send to."
	onACall         = "That's Claude's call; enter opens it."
	nothingSelected = "Nothing selected."
	// panelStatusRows is the most rows the status wraps to over the panel.
	panelStatusRows = 3
)

// overlayTick redraws the countdown while a hold runs.
type overlayTick struct{}

// overlayStop is what a row of a list is about: a decision and its
// session's group, or one of Claude's calls.
type overlayStop struct {
	Dec   Decision
	Group OverlayGroup
	Call  bool
	Fold  string // on a folded group's row, which (OffEnded, OffArchived)
}

// OverlayModel is the Bubble Tea model of a list in the decisions tab.
type OverlayModel struct {
	cfg     Config
	snap    Snapshot
	have    bool
	width   int
	height  int
	ring    string
	status  string // what the list itself has to say, until the next key
	blurred bool
	ticking bool
	// still is that the countdown is seconds rather than a bar (readMotion).
	still bool
	// marked is set once esc has marked the sessions drawn as looked at, so
	// the focus-out that follows doesn't again.
	marked bool
	now    func() time.Time
	// panel is the decision open in the floating panel, nil on the list.
	// panelWas is its state when it opened, and drafts what was typed in
	// its boxes, by box. boxes holds each box the user has typed in, cursor and
	// images and all, by box.
	panel    *panelView
	panelWas string
	hideCard []string
	drafts   map[string]string
	boxes    map[string]field
	// unsaved is the boxes whose last change the disk refused, which a draft
	// read back must not replace.
	unsaved map[string]bool
	// parked is the decisions the user left with something typed and not sent, by
	// pendingKey.
	parked map[string]parkedPanel
	// data is the plugin's data folder, where pasted images go.
	data string
	// left is why the panel closed on its own while the tab was out of
	// view, for the focus-in that shows it to put back as the status.
	left string
	// board is set for the big picture, which draws at any width, and
	// byKind when its right-hand list is by kind rather than by project.
	board  bool
	byKind bool
	// offOpen is the folded groups the user has opened.
	offOpen map[string]bool
	// given is the open decision when the Dashboard opened it and no group has
	// it (dashopen.go), and givenAll what there is to tell what it led to.
	given    *DashDecision
	givenAll []DashDecision
	// finished is what the user did that closed the last open decision, "" for just
	// leaving it.
	finished finish
	// unseen holds back what's pressed on a decision the user hasn't had time to see
	// (the tab drops it), and own is the one the user last answered or marked not needed.
	unseen unseen
	own    ownDone
}

// NewOverlay is Waiting before its first snapshot.
func NewOverlay(cfg Config) OverlayModel {
	return OverlayModel{cfg: cfg, width: panelWidth, height: overlayHeight, now: time.Now, data: cfg.Data}
}

func (m OverlayModel) Init() tea.Cmd { return nil }

func rowStop(d Decision) string  { return "row:" + d.Folder + "/" + d.ID }
func callStop(d Decision) string { return "call:" + d.Folder + "/" + d.ID }

// overlayOut is a list's body drawn: its lines, the stops in order
// and what each is about.
type overlayOut struct {
	Lines []Line
	Stops []string
	At    map[string]overlayStop
}

// marker is what a row says on its right: the state while it is checked
// or answered, else its impact.
func marker(d Decision) (string, Style) {
	switch {
	case BeingChecked(d):
		return "being checked", Style{Dim: true}
	case d.State == "ready":
		return "answered", Style{Colour: "success"}
	}
	switch d.Impact {
	case "easy-to-undo":
		return "easy to undo", Style{Dim: true}
	case "changes-outcome":
		return "changes outcome", Style{}
	case "hard-to-undo":
		return "hard to undo", Style{Colour: "warning"}
	case "leaves-machine":
		return "leaves machine", Style{Colour: "error"}
	}
	return "", Style{}
}

// rowMarker is a list row's marker: marker's, except that a waiting
// decision Claude has answered the user's question on says replied.
func rowMarker(d Decision) (string, Style) {
	if !BeingChecked(d) && replied(d) {
		return "replied", Style{Colour: "claude"}
	}
	return marker(d)
}

// replied is whether Claude has answered the user's question on a waiting
// decision (open, or live after the ask): the newest entry on its thread
// is Claude's and the user asked before it.
func replied(d Decision) bool {
	if !isWaiting(d) {
		return false
	}
	asked := false
	last := ""
	for _, e := range d.Thread {
		switch {
		case e.Revision != nil:
		case e.Who == "person":
			asked, last = true, "person"
		case isReplier(e.Who):
			last = "claude"
		}
	}
	return asked && last == "claude"
}

// clarityNote is what goes after the title for a decision the clarity
// check let through without passing it.
func clarityNote(d Decision) string {
	switch d.Clarity {
	case "not-checked":
		return " · not checked"
	case "no-model":
		return " · not checked by a model"
	case "flagged":
		return " · flagged"
	}
	if d.ImpactNoModel {
		return " · not checked by a model"
	}
	return ""
}

// canCheck is whether the user can have a model check a decision that none did.
func canCheck(d Decision) bool { return d.Clarity == "no-model" && isWaiting(d) }

// HoldsUpWork is whether a decision is one the user has to answer (open or live,
// in Needs you) that Claude has said is blocking its work. Such a decision
// comes first and its row says "waits" after the title.
func HoldsUpWork(waiting, section, state string) bool {
	return waiting == "blocked" && section == "needs-you" && (state == "open" || state == "live")
}

func holdsUpWork(d Decision) bool { return HoldsUpWork(d.Waiting, d.Section, d.State) }

// waitsSeg is the "waits" after the title of a decision holding up work, in
// the colour the lists mark its impact in, and nil for any other.
func waitsSeg(d Decision, selected bool) []Seg {
	if !holdsUpWork(d) {
		return nil
	}
	_, st := marker(Decision{Impact: d.Impact})
	st.Selected = selected
	return []Seg{{Text: " waits", Style: st}}
}

// body draws the groups and Claude's calls, or the big picture's left
// column.
func (m OverlayModel) body() overlayOut {
	if m.board {
		return m.boardBody()
	}
	out := overlayOut{At: map[string]overlayStop{}}
	focused := !m.blurred
	var ov Overlay
	if m.snap.Overlay != nil {
		ov = *m.snap.Overlay
	}
	add := func(l Line, at overlayStop) {
		if l.Key != "" {
			out.Stops = append(out.Stops, l.Key)
			out.At[l.Key] = at
		}
		out.Lines = append(out.Lines, l)
	}
	if len(counted(ov.Groups)) == 0 {
		add(plain("Nothing waiting for you.", Style{Dim: true}), overlayStop{})
	}
	var columns rowColumns
	for _, g := range ov.Groups {
		if g.Off != "" && !m.offOpen[g.Off] {
			continue
		}
		for _, d := range g.Decisions {
			mark, _ := rowMarker(d)
			columns.add(d, m.draftMark(d, mark))
		}
	}
	for _, c := range ov.Calls {
		columns.add(c.Decision, "Claude's call")
	}
	closedHeading := false
	for _, g := range counted(waitingGroups(ov)) {
		if g.Closed && !closedHeading {
			add(plain("closed", Style{Dim: true}), overlayStop{})
			closedHeading = true
		}
		add(waitingHeading(g, ov.Here, m.width), overlayStop{})
		for _, d := range g.Decisions {
			mark, st := rowMarker(d)
			add(overlayRow(rowStop(d), m.ring, focused, d, m.draftMark(d, mark), st, m.width, columns), overlayStop{Dec: d, Group: g})
		}
	}
	if len(ov.Calls) > 0 {
		add(plain(CutToWidth("Claude's calls since you last looked", m.width), Style{Bold: true}), overlayStop{})
		for _, c := range ov.Calls {
			add(overlayRow(callStop(c.Decision), m.ring, focused, c.Decision, "Claude's call", Style{Colour: "claude"}, m.width, columns), overlayStop{Dec: c.Decision, Call: true})
		}
	}
	heading := func(g OverlayGroup) Line { return waitingHeading(g, ov.Here, m.width) }
	m.offRows(ov.Groups, m.width, add, heading, func(g OverlayGroup, d Decision) Line {
		mark, st := rowMarker(d)
		return overlayRow(rowStop(d), m.ring, focused, d, m.draftMark(d, mark), st, m.width, columns)
	})
	out.Lines = groupsApart(out.Lines, m.listRoom())
	return out
}

// summaryMin is the fewest columns a cut summary is drawn in, beside the
// since text: with less room it goes.
const summaryMin = 4

// groupName is a group heading's line name, which says whose it is.
func groupName(session string) string { return "group:" + session }

// sessionHeading is a group's heading in width columns: head and its
// summary in bold and, at the right, the dim since text. Short of room,
// the summary is cut first. The since text is never cut mid-word: whole
// " · " parts go from its end, and it goes only when not even its first
// part fits beside head. Only then is head cut.
func sessionHeading(session, head, summary, since string, width int) Line {
	name := groupName(session)
	bold := Style{Bold: true}
	full := head
	if summary != "" {
		full += " · " + summary
	}
	since = sinceThatFits(since, width-DisplayWidth(head)-2)
	if since == "" {
		return Line{Name: name, Segs: []Seg{{Text: CutToWidth(full, width), Style: bold}}}
	}
	left := head
	if room := width - DisplayWidth(head) - 2 - DisplayWidth(since) - DisplayWidth(" · "); summary != "" && room >= summaryMin {
		left = head + " · " + CutToWidth(summary, room)
	}
	return Line{Name: name, Segs: []Seg{
		{Text: left, Style: bold},
		{Text: strings.Repeat(" ", width-DisplayWidth(left)-DisplayWidth(since))},
		{Text: since, Style: Style{Dim: true}},
	}}
}

// sinceThatFits is since in room columns, dropping whole " · " parts from
// its end ("since 2h: 1 new · 2 Claude's calls" to "since 2h: 1 new"), ""
// when not even "since 2h: <first part>" fits.
func sinceThatFits(since string, room int) string {
	if since == "" || DisplayWidth(since) <= room {
		return since
	}
	prefix, rest, ok := strings.Cut(since, ": ")
	if !ok {
		return ""
	}
	parts := strings.Split(rest, " · ")
	for k := len(parts) - 1; k >= 1; k-- {
		if t := prefix + ": " + strings.Join(parts[:k], " · "); DisplayWidth(t) <= room {
			return t
		}
	}
	return ""
}

// listRoom is the rows Waiting's list has under the top lines.
func (m OverlayModel) listRoom() int { return m.height - len(m.top()) }

// drawnSessions is the sessions the user can see: with the panel open, the panel's
// decision's; else those with a group heading or a row in the rows drawn
// (not scrolled off), so a group whose heading has scrolled off the top but
// whose rows show counts. Claude's calls and the no-session group count for
// none.
func (m OverlayModel) drawnSessions() []string {
	if !m.have {
		return nil
	}
	if _, g, ok := m.panelDecision(); ok {
		if g.Session == "" {
			return nil
		}
		return []string{g.Session}
	}
	var visible []Line
	var at map[string]overlayStop
	if m.board {
		b := m.boardBody()
		visible, at = window(b.Lines, m.ring, m.boardRoom()), b.At
	} else {
		b := m.body()
		visible, at = window(b.Lines, m.ring, m.listRoom()), b.At
	}
	var out []string
	add := func(s string) {
		if s != "" && !has(out, s) {
			out = append(out, s)
		}
	}
	for _, l := range visible {
		if s, ok := strings.CutPrefix(l.Name, groupName("")); ok {
			add(s)
		}
		if st, ok := at[l.Key]; ok && !st.Call {
			add(st.Group.Session)
		}
	}
	return out
}

// lookAt is the action that marks sessions looked at, nil for none.
func (m OverlayModel) lookAt(sessions []string) tea.Cmd {
	if len(sessions) == 0 {
		return nil
	}
	return m.act(Action{Do: "looked", Sessions: sessions})
}

// running is the holds whose time isn't up, newest first.
func (m OverlayModel) running() []Hold {
	if m.snap.Overlay == nil {
		return nil
	}
	var out []Hold
	for _, h := range m.snap.Overlay.Holds {
		if h.Until.After(m.now()) {
			out = append(out, h)
		}
	}
	return out
}

// holdLine is the newest running hold's countdown.
func (m OverlayModel) holdLine(h Hold) string {
	what := plural(len(h.Decisions), "answer", "answers")
	if len(h.Decisions) == 1 {
		what = h.Decisions[0]
	}
	where := ""
	switch {
	case h.Tab.ID == "":
		where = " · reopening"
	case h.Tab.Number > 0:
		where = " to " + TabLabel(h.Tab.Number, h.Tab.ProjectName)
	}
	bar := UndoLeft(h.Until.Sub(m.now()), m.still)
	if h.Kind == "withdraw" {
		return fmt.Sprintf("Not needed: %s · u undo %s", what, bar)
	}
	return fmt.Sprintf("Sent %s%s · u undo %s", what, where, bar)
}

// top is the lines above the groups: a running hold's countdown, else
// serve's notice, and what the list itself has to say. With the panel
// open that wraps, up to panelStatusRows rows.
func (m OverlayModel) top() []Line {
	var out []Line
	if holds := m.running(); len(holds) > 0 {
		out = append(out, Line{Segs: []Seg{{Text: CutToWidth(m.holdLine(holds[0]), m.width), Style: Style{Colour: "success"}, Press: "u"}}})
	} else if m.snap.Notice != "" && m.status == "" {
		out = append(out, plain(CutToWidth(m.snap.Notice, m.width), Style{Colour: "warning"}))
	}
	if m.status != "" && m.panel != nil {
		rows, _ := capLines(m.status, m.panelCols(), panelStatusRows)
		for _, r := range rows {
			out = append(out, plain(r, Style{Colour: "warning"}))
		}
	} else if m.status != "" {
		out = append(out, plain(CutToWidth(m.status, m.width), Style{Colour: "warning"}))
	}
	return out
}

func (m OverlayModel) settle() OverlayModel { return m.settleAt(0) }

// settleAt puts the ring on a stop that is there: where it was, else the
// stop now at index at (the row in the place of one that went), clamped to
// the list.
func (m OverlayModel) settleAt(at int) OverlayModel {
	stops := m.body().Stops
	if !has(stops, m.ring) {
		m.ring = ""
		if len(stops) > 0 {
			m.ring = stops[min(max(at, 0), len(stops)-1)]
		}
	}
	return m
}

// ringAt is the index of the ring among the stops, 0 when it isn't on one.
func (m OverlayModel) ringAt() int {
	for i, s := range m.body().Stops {
		if s == m.ring {
			return i
		}
	}
	return 0
}

func (m OverlayModel) move(by int) OverlayModel {
	stops := m.body().Stops
	if len(stops) == 0 {
		return m
	}
	at := 0
	for i, s := range stops {
		if s == m.ring {
			at = i
		}
	}
	m.ring = stops[min(max(at+by, 0), len(stops)-1)]
	return m
}

func (m OverlayModel) act(a Action) tea.Cmd {
	act := m.cfg.Act
	return func() tea.Msg {
		if act == nil {
			return done{Err: fmt.Errorf("decisions serve isn't running")}
		}
		return done{Err: act(a)}
	}
}

// leave hands esc back to InOut, which closes the float, and marks the
// sessions drawn as looked at. Everything stays as it is for the next time.
func (m OverlayModel) leave() (OverlayModel, tea.Cmd) {
	look := m.lookAt(m.drawnSessions())
	m.marked = true
	return m, tea.Batch(look, escUnused(m.cfg))
}

func tick() tea.Cmd {
	return later(undoStep, func(time.Time) tea.Msg { return overlayTick{} })
}

// keepTicking starts the countdown's tick while a hold runs.
func (m OverlayModel) keepTicking() (OverlayModel, tea.Cmd) {
	if len(m.running()) == 0 {
		m.ticking = false
		return m, nil
	}
	if m.ticking {
		return m, nil
	}
	m.ticking = true
	return m, tick()
}

func (m OverlayModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BlurMsg:
		// Out of view: the sessions drawn are looked at, unless esc has
		// marked them already or a focus-out came before this one.
		var look tea.Cmd
		if !m.blurred && !m.marked {
			look = m.lookAt(m.drawnSessions())
		}
		m.blurred = true
		return m, look
	case tea.FocusMsg:
		// In view, as the user left it.
		m.blurred, m.marked = false, false
		m = m.loadPanelDrafts()
		m.status = ""
		if m.panel == nil && m.left != "" {
			m.status, m.left = m.left, ""
		}
		return m.settle(), nil
	case Disconnected:
		m.have = false
	case Snapshot:
		before, at := m, m.ringAt()
		atEnd := m.panelAtEnd()
		done := m.readOnly()
		nameClashes(&msg)
		m.snap, m.have = msg, true
		m = m.listedAgain(done).panelGone().parkedGone().panelFollow(atEnd)
		was := m.ticking
		m, cmd := m.settleAt(at).changedUnder(before).keepTicking()
		if m.ticking && !was {
			cmd = tea.Batch(cmd, readMotion(m.cfg))
		}
		return m, cmd
	case motionRead:
		m.still = msg.still
	case overlayTick:
		m.ticking = false
		return m.keepTicking()
	case done:
		// A key clears the status before it acts, so one that went well has
		// nothing to clear.
		if msg.Err != nil {
			m.own = ownDone{} // it may not have been taken
			m.status = msg.Err.Error()
		}
	case tea.PasteMsg:
		if m.panel != nil && m.panel.Box != "" && m.have {
			return m.panelPasted(m.sizedField(*m.panel).paste(msg.Content, m.data, timeNow())), nil
		}
	case clipboardRead:
		return m.clipboardLanded(msg), nil
	case tea.KeyPressMsg:
		if !m.have && m.given == nil {
			// Nothing is drawn to press a key on but esc.
			if msg.String() == "esc" {
				return m.leave()
			}
			return m, nil
		}
		m.marked = false
		if msg.String() == "esc" && m.panel == nil {
			return m.leave()
		}
		m.status = ""
		if m.panel != nil {
			return m.panelKey(msg)
		}
		return m.key(msg.String())
	}
	return m, nil
}

// openFound opens decision id: the one of the session on tab here when it
// has it, else the first listed.
func (m OverlayModel) openFound(here, id, folder, where string) OverlayModel {
	var found *Decision
	for _, g := range m.snap.Overlay.Groups {
		for i, d := range g.Decisions {
			if d.ID == id && (folder == "" || d.Folder == folder) && (found == nil || g.Tab.ID == here) {
				found = &g.Decisions[i]
			}
		}
	}
	if found == nil {
		m.status = id + " not found"
		if where != "" {
			m.status += " in " + where
		}
		return m
	}
	for _, g := range m.snap.Overlay.Groups {
		for _, d := range g.Decisions {
			if g.Off != "" && !m.offOpen[g.Off] && rowStop(d) == rowStop(*found) {
				m = m.toggleOff(g.Off) // so its row is there to go back to
			}
		}
	}
	m.ring = rowStop(*found)
	return m.openDecision(*found)
}

// placeAt puts the list on the first decision of the session on tab here, or
// on the first row when it has none. A decision that was open is parked.
func (m OverlayModel) placeAt(here string) OverlayModel {
	m = m.park()
	m.ring = ""
	if m.snap.Overlay != nil {
		for _, g := range m.snap.Overlay.Groups {
			if g.Tab.ID == here && len(g.Decisions) > 0 {
				m.ring = rowStop(g.Decisions[0])
				break
			}
		}
	}
	return m.settle()
}

func (m OverlayModel) key(k string) (tea.Model, tea.Cmd) {
	at, on := m.body().At[m.ring]
	if on && at.Fold != "" {
		if k == "enter" {
			return m.toggleOff(at.Fold), nil
		}
		on = false // the other keys are about a decision
	}
	// A number on Waiting opens the answer with that option selected.
	// Enter is still required to send, including on a risky decision.
	if !m.board && on && !at.Call && at.Dec.Kind != "question" && at.Dec.State != "clarity-check" && len(k) == 1 && k >= "1" && k <= "9" {
		n := int(k[0] - '0')
		if hasOption(at.Dec, n) {
			m = m.openDecision(at.Dec)
			v := *m.panel
			v.Box, v.Draft = "", ""
			v = m.pick(v, n)
			if !isShort(at.Dec) && n == somethingElseNumber(at.Dec) {
				v = m.openBox(v, "answer")
			}
			m.panel = &v
			if at.Group.Session != "" {
				return m, m.lookAt([]string{at.Group.Session})
			}
			return m, nil
		}
	}
	switch k {
	case m.cfg.vi("j"), "down":
		m = m.move(1)
	case m.cfg.vi("k"), "up":
		m = m.move(-1)
	case "x":
		if on && at.Group.Off != "" {
			m.own = ownNow(at.Dec.Folder, at.Dec.ID)
			return m, m.act(Action{Do: "withdraw", Folder: at.Dec.Folder, ID: at.Dec.ID, Reason: "out of date: " + offReason(at.Group.Off)})
		}
	case "u":
		m.own = ownDone{}
		return m, m.act(Action{Do: "undo"})
	case "p":
		return m, m.act(Action{Do: "every"})
	case "tab":
		m.byKind = m.board && !m.byKind
	case "enter":
		if !on {
			m.status = nothingSelected
			break
		}
		if at.Dec.State == "clarity-check" {
			m.status = at.Dec.ID + " is being checked. It'll be ready in a few seconds."
			break
		}
		if at.Call {
			return m, m.act(Action{Do: "open", Folder: at.Dec.Folder, ID: at.Dec.ID})
		}
		m = m.openDecision(at.Dec)
		// Opening a decision is a look at its session.
		if at.Group.Session != "" {
			return m, m.lookAt([]string{at.Group.Session})
		}
	case "s":
		if !on {
			m.status = nothingSelected
			break
		}
		if at.Call {
			m.status = onACall
			break
		}
		if at.Group.Session == "" {
			m.status = noSession
			break
		}
		if at.Dec.State == "ready" {
			m.own = ownNow(at.Dec.Folder, at.Dec.ID)
		}
		if at.Group.Closed {
			return m, m.act(Action{Do: "send", Session: at.Group.Session})
		}
		return m, m.act(Action{Do: "send", Tab: at.Group.Tab.ID, Session: at.Group.Session})
	case "o":
		if !on {
			m.status = nothingSelected
			break
		}
		if at.Call {
			m.status = onACall
			break
		}
		return m.openSession(at.Dec, at.Group)
	}
	return m, nil
}

// openSession goes to the session before asking its strip to select the
// decision. A failed jump mustn't leave a selection for a later visit.
func (m OverlayModel) openSession(d Decision, g OverlayGroup) (tea.Model, tea.Cmd) {
	if g.Session == "" {
		m.status = noSession
		return m, nil
	}
	if g.Closed {
		m.status = "That session's tab is closed. s reopens it and sends."
		return m, nil
	}
	var selectDecision tea.Cmd
	if waitsForUser(d) || d.State == "ready" {
		selectDecision = m.act(Action{Do: "open-strip", Tab: g.Tab.ID, Folder: d.Folder, ID: d.ID})
	}
	return m, gotoTab(m.cfg, g.Tab.ID, selectDecision)
}

func (m OverlayModel) View() tea.View { return drawn(m.cfg.Theme, m.lines()) }

// lines is the view drawn, at most its height.
func (m OverlayModel) lines() []Line {
	var lines []Line
	if !m.have && m.given == nil {
		lines = []Line{plain("Waiting for decisions serve", Style{Dim: true})}
	} else if d, g, ok := m.panelDecision(); ok {
		top := m.top()
		a := m.answerLayout(d, g, *m.panel, m.height-len(top))
		lines = append(top, a.head...)
		for range a.gap {
			lines = append(lines, plain("", Style{}))
		}
		lines = append(lines, a.card...)
		lines = append(lines, a.tabLine)
		lines = append(lines, panelFrame(a.body, *m.panel, m.panelCols(), a.room)...)
		lines = append(lines, a.keyLines...)
		if m.panel.Box != "" {
			alive := []string{"t", "c"} // those two close it first (clickPanel)
			if isEdit(d) && m.panel.Box == "answer" {
				alive = []string{"enter"}
			}
			lines = inert(lines, alive...)
		}
	} else if m.board {
		lines = m.boardLines()
	} else {
		lines = append(m.top(), window(m.body().Lines, m.ring, m.listRoom())...)
	}
	return lines
}

// drawn is lines as a program's screen, which hears of the mouse and of
// coming into and going out of view.
func drawn(t Theme, lines []Line) tea.View {
	rows := make([]string, len(lines))
	for i, l := range lines {
		rows[i] = t.Render(l)
	}
	v := tea.NewView(strings.Join(rows, "\n"))
	v.AltScreen = true
	v.ReportFocus = true
	v.MouseMode = tea.MouseModeAllMotion
	return v
}
