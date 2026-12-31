package pane

import (
	"fmt"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The decisions tab is `decisions tab`: one program that stays in InOut's
// global float, which draws the frame and the title, shows its keys and
// closes when esc had nothing to close in it. It has three views, named on
// its first line: Dashboard (dashmodel.go), Waiting (overlay.go) and Big
// picture (board.go). g goes round them, G the other way, and a click on a name
// goes to it. A decision opened from the Dashboard has the answer view Waiting
// has, over the Dashboard (dashopen.go).
//
// It belongs to no session. Serve says which one the user came from. It opens on the
// Dashboard, on the work that session's tab last asked about, or in Waiting on
// the one decision the user came to see. Coming from another session than last time,
// both lists start on that session's first decision. What the user has half typed is one set for both lists.

// tabView is one of the tab's views.
type tabView int

const (
	viewDash tabView = iota
	viewWaiting
	viewBoard
	viewCount
)

// viewMsg is a message for one view: from its connection to serve, or what
// a command of its own returned.
type viewMsg struct {
	view tabView
	msg  tea.Msg
}

// dashEvery is how long after one look at the store's files the dashboard
// looks again, while it shows. A variable so a test needn't wait.
var dashEvery = 2 * time.Second

// dashScanned is a look at the store's files done, and dashAgain the wait
// after look seq being over.
type (
	dashScanned struct {
		decisions []DashDecision
		changed   bool
	}
	dashAgain struct{ seq int }
)

// Scan reads every decision in the store, and says whether they differ from
// the last time.
type Scan func() ([]DashDecision, bool)

// TabModel is the decisions tab's Bubble Tea model.
type TabModel struct {
	cfg           Config
	width, height int
	view          tabView
	// waiting and board are the two lists, the one not showing blurred. A
	// list's parked decisions are the other's too (forward).
	waiting, board OverlayModel
	dash           DashModel
	// dashStatus is what the tab has to say over the dashboard, until the
	// next key.
	dashStatus string
	// answering is that Waiting has a decision open for the Dashboard: card is
	// its key there, ring the row Waiting was on before, and movedAt when the
	// last one was opened or answered.
	answering  bool
	card, ring string
	movedAt    time.Time

	// here is the tab the user was on when last here, and mark the time in view
	// it was for, as serve marks each (Overlay.Shown). fresh is set from
	// coming into view until the user does anything: until then the tab goes to
	// the user's session when serve says which it is (place).
	here, mark string
	fresh      bool
	blurred    bool
	// opening is the mark the tab last went to the Dashboard for.
	opening string
	// from is where the Dashboard still has to start.
	from dashFrom
	// lookOwed is set while this time in view hasn't been marked as a look
	// at Claude's calls yet. A program that starts doesn't hear whether it
	// is in view, so its first look waits for the user to do something.
	lookOwed bool
	// cardsSeen is set once the cards have been brought up to date since the user came
	// to them.
	cardsSeen bool

	scan     Scan
	scanning bool
	scanSeq  int

	hints hintSender
	// pointer is where the mouse is (look.go).
	pointer pointer
}

// dashFrom is the tab the user came from, until the Dashboard is on its work: once the
// store has been looked at since and InOut has said which repo the tab is in,
// or the user does something.
type dashFrom struct {
	tab, repo       string
	scanned, repoed bool
}

// dashRepo is the repo InOut says a tab is in, "" for none.
type dashRepo struct{ tab, repo string }

// NewTab is the decisions tab waiting for its first snapshots. cfg.Act sends
// from Waiting and boardAct from the big picture, each on its own connection.
func NewTab(cfg Config, boardAct func(Action) error, scan Scan) TabModel {
	boardCfg := cfg
	boardCfg.Act = boardAct
	t := TabModel{cfg: cfg, width: panelWidth, height: overlayHeight, waiting: NewOverlay(cfg), board: NewBoard(boardCfg),
		dash: NewDash(cfg.Theme, time.Now), fresh: true, lookOwed: true, scan: scan}
	t.dash.cfg = cfg
	t.waiting.blurred, t.board.blurred = true, true
	return t.sized()
}

// RunTab is `decisions tab`.
func RunTab(getenv func(string) string, scan Scan) error {
	data := getenv("INOUT_PLUGIN_DATA")
	waiting, board := &conn{}, &conn{}
	cfg := Config{Socket: getenv("INOUT_SOCKET"), Tab: getenv("INOUT_TAB_ID"), Theme: ThemeFrom(getenv), Act: waiting.send, Data: data, Settings: getenv("INOUT_SETTINGS")}
	p := newProgram(NewTab(cfg, board.send, scan))
	for v, k := range map[tabView]*conn{viewWaiting: waiting, viewBoard: board} {
		mode := "tab"
		if v == viewBoard {
			mode = "tab-board"
		}
		go keepConnected(filepath.Join(data, Socket), func() Hello { return Hello{Mode: mode, Socket: cfg.Socket, Settings: cfg.Settings} }, k, func(msg tea.Msg) { p.Send(viewMsg{v, msg}) })
	}
	go followTheme(cfg, p.Send, waitAgain)
	_, err := p.Run()
	return err
}

func (t TabModel) Init() tea.Cmd { return nil }

func (t TabModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case Theme:
		t.cfg.Theme = msg // what the views draw is drawn in the tab's
		return t, nil
	case tea.MouseMotionMsg:
		t.pointer = pointer{msg.X, msg.Y, true}
		if list := t.list(); list == nil || !list.dragging() {
			return t, nil
		}
	case tea.KeyPressMsg:
		t.pointer.on = false
	}
	waiting, board := t.waiting.unseen, t.board.unseen
	t, cmd := t.update(msg)
	cmd = tea.Batch(cmd, t.waiting.unseen.endsAfter(waiting), t.board.unseen.endsAfter(board))
	t, opened := t.followCard()
	t = t.sized()
	t, send := t.sendHints()
	return t, tea.Batch(cmd, opened, send)
}

func (t TabModel) update(msg tea.Msg) (TabModel, tea.Cmd) {
	if held, stop := t.holdsBack(msg); stop {
		return held, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width == t.width && msg.Height == t.height {
			return t, nil // told twice as it starts (newProgram)
		}
		t.width, t.height = msg.Width, msg.Height
		t = t.sized()
		t.waiting = t.waiting.itemsInView()
	case viewMsg:
		return t.fromView(msg)
	case tea.FocusMsg:
		return t.shown()
	case tea.BlurMsg:
		t, look := t.look()
		t.blurred = true
		t, cmd := t.forward(t.active(), msg)
		return t, tea.Batch(look, cmd)
	case tea.KeyPressMsg:
		t, look := t.touched()
		t, cmd := t.key(msg)
		return t, tea.Batch(look, cmd)
	case tea.PasteMsg:
		t, look := t.touched()
		t, cmd := t.forward(t.active(), msg)
		return t, tea.Batch(look, cmd)
	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft || t.again() {
			return t, nil
		}
		if k := pressAt(t.lines(), msg.X, msg.Y); k != "" && !t.typing() {
			t, look := t.touched()
			t, cmd := t.key(keyPress(k))
			return t, tea.Batch(look, cmd)
		}
		y := msg.Y
		if t.active() == viewDash && y > 0 {
			// The lines over it are the tab's: a click on them is on its title.
			y = max(1, y-len(t.dashHead()))
		}
		t, look := t.touched()
		if msg.Y >= t.headRows()+t.room() {
			// The tab's own hints, not what is over them.
			return t, look
		}
		t, cmd := t.click(msg.X, y)
		return t, tea.Batch(look, cmd)
	case tea.MouseMotionMsg:
		if msg.Button != tea.MouseLeft { // let go outside
			return t.changeList(OverlayModel.dropped), nil
		}
		y := msg.Y - t.headRows()
		return t.changeList(func(m OverlayModel) OverlayModel { return m.dragged(y) }), nil
	case tea.MouseReleaseMsg:
		return t.changeList(OverlayModel.dropped), nil
	case tea.MouseWheelMsg:
		by := 0
		switch msg.Button {
		case tea.MouseWheelUp:
			by = -1
		case tea.MouseWheelDown:
			by = 1
		default:
			return t, nil
		}
		t, look := t.touched()
		switch t.active() {
		case viewWaiting:
			t.waiting = t.waiting.wheel(by)
		case viewBoard:
			t.board = t.board.wheel(by)
		case viewDash:
			t.dash = t.dash.wheel(msg.X, by)
		}
		return t, look
	case unseenOver:
		_, t.dashStatus = t.waiting.unseen.over(t.dashStatus)
		t.waiting.unseen, t.waiting.status = t.waiting.unseen.over(t.waiting.status)
		t.board.unseen, t.board.status = t.board.unseen.over(t.board.status)
	case dashScanned:
		return t.scanned(msg)
	case dashRepo:
		if msg.tab == t.from.tab {
			t.from.repo, t.from.repoed = msg.repo, true
			t = t.startDash()
		}
	case dashAgain:
		if msg.seq == t.scanSeq {
			return t.scanNow()
		}
	case hintsSent:
		return t.hintsLanded(msg)
	case hintsAgain:
		if msg.seq == t.hints.seq {
			t.hints.waiting = false
		}
	}
	return t, nil
}

// fromView is a message for one view, and what the tab itself makes of it.
func (t TabModel) fromView(msg viewMsg) (TabModel, tea.Cmd) {
	if d, ok := msg.msg.(done); ok {
		if d.InOut && d.Err != nil {
			// InOut may have started again since, without the hints.
			t.hints = t.hints.forget()
		}
		if msg.view == viewDash {
			if d.Err != nil {
				t.dashStatus = d.Err.Error()
			}
			return t, nil
		}
		if d.Err != nil && msg.view == viewWaiting && t.view == viewDash {
			t.dash = t.dash.checkGoing(t.waiting.snap.Overlay, true)
			if !t.answering {
				t.dashStatus = d.Err.Error()
				return t, nil
			}
		}
	}
	// A list hears of the user's session before it has anything to put first.
	first := msg.view == viewBoard && t.board.ring == ""
	t, cmd := t.forward(msg.view, msg.msg)
	if _, ok := msg.msg.(Snapshot); !ok {
		return t, cmd
	}
	if first && t.here != "" {
		t.board = t.board.placeAt(t.here)
	}
	if msg.view != viewWaiting {
		return t, cmd
	}
	if ov := t.waiting.snap.Overlay; ov != nil {
		before := t.dash
		t.dash = t.dash.withOff(ov.Off).checkGoing(ov, false)
		t = t.cardChanged(before)
	}
	t, placed := t.place()
	return t, tea.Batch(cmd, placed)
}

// forward gives a view a message, and the command it returns comes back to
// that view. What is parked in one list is parked in both.
func (t TabModel) forward(v tabView, msg tea.Msg) (TabModel, tea.Cmd) {
	var m tea.Model
	var cmd tea.Cmd
	switch v {
	case viewWaiting:
		m, cmd = t.waiting.Update(msg)
		t.waiting = m.(OverlayModel)
	case viewBoard:
		m, cmd = t.board.Update(msg)
		t.board = m.(OverlayModel)
	case viewDash:
		m, cmd = t.dash.Update(msg)
		t.dash = m.(DashModel)
	}
	return t.shareParked(v), forView(v, cmd)
}

// shareParked gives the other list what is parked in v's.
func (t TabModel) shareParked(v tabView) TabModel {
	switch v {
	case viewWaiting:
		t.board.parked = t.waiting.parked
	case viewBoard:
		t.waiting.parked = t.board.parked
	}
	return t
}

// forView is cmd with what it returns addressed to view v, each command of
// a batch on its own.
func forView(v tabView, cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		switch msg := cmd().(type) {
		case nil:
			return nil
		case tea.BatchMsg:
			out := make(tea.BatchMsg, 0, len(msg))
			for _, c := range msg {
				if c != nil {
					out = append(out, forView(v, c))
				}
			}
			return out
		default:
			return viewMsg{v, msg}
		}
	}
}

// shown is the tab coming into view: one look at Claude's calls, the hints
// again, and the view the user left. Only serve's word on this time in view moves it
// (place), which can come before this or after. A focus-in with no focus-out
// before it is the same time in view.
func (t TabModel) shown() (TabModel, tea.Cmd) {
	t.lookOwed = t.lookOwed || t.blurred
	t.cardsSeen = t.cardsSeen && !t.blurred
	t.blurred, t.fresh, t.dashStatus = false, true, ""
	t.hints = t.hints.again()
	t, placed := t.place()
	t, cmd := t.forward(t.active(), tea.FocusMsg{})
	t, scan := t.scanNow()
	return t, tea.Batch(placed, cmd, scan)
}

// touched is the user pressing a key, clicking, pasting or turning the wheel: the
// tab stays where it is from then on, and the user has looked.
func (t TabModel) touched() (TabModel, tea.Cmd) {
	t.fresh, t.dashStatus, t.from = false, "", dashFrom{}
	return t.look()
}

// look marks this time in view as a look at Claude's calls, once, when a list
// with them on shows: as the user does something there, leaves it or goes to it.
// Coming into view isn't one, since serve may be about to move the user to another view. Both lists then go on showing the calls since the look
// before.
func (t TabModel) look() (TabModel, tea.Cmd) {
	if !t.lookOwed || !t.waiting.have || t.view == viewDash {
		return t, nil
	}
	t.lookOwed = false
	return t, forView(viewWaiting, t.waiting.act(Action{Do: "looked"}))
}

// place is where the tab is when the user comes to it: on the Dashboard, on the work
// the user's tab last asked about, or in Waiting on the decision the user came to see. From
// another session than last time the lists start on its first decision, and
// from the same one they are as the user left them. It does this once for each mark
// serve sends, so a session from an earlier time in view moves nothing. Nor
// does it move anything once the user has pressed a key, or out of view. While serve
// doesn't know the session, only the Dashboard shows.
func (t TabModel) place() (TabModel, tea.Cmd) {
	if t.blurred || !t.waiting.have || t.waiting.snap.Overlay == nil {
		return t, nil
	}
	o := t.waiting.snap.Overlay
	here, mark := o.Here, o.Shown
	if mark == "" || mark == t.mark {
		return t, nil
	}
	var opened tea.Cmd
	if mark != t.opening && o.Find == "" {
		t.opening = mark
		if t.fresh {
			t, opened = t.showUnseen(viewDash)
		}
	}
	if here == "" {
		return t, opened
	}
	same := here == t.here
	t.here, t.mark = here, mark
	if o.Find != "" {
		t, opened = t.showUnseen(viewWaiting)
		t.waiting = t.waiting.openFound(here, o.Find, o.FindFolder, o.FindWhere)
		return t.shareParked(viewWaiting), opened
	}
	if !t.fresh {
		return t, opened
	}
	t = t.closeCard() // first, as it puts Waiting back where it was
	if !same {
		t.waiting = t.waiting.placeAt(here)
		t = t.shareParked(viewWaiting)
		t.board = t.board.placeAt(here)
		t = t.shareParked(viewBoard)
	}
	t.from = dashFrom{tab: here}
	cfg := t.cfg
	cfg.Tab = here
	return t.startDash(), tea.Batch(opened, func() tea.Msg {
		var tab struct{ Repo string }
		askInOut(cfg, "whoami", nil, &tab) // no answer is no repo
		return dashRepo{here, tab.Repo}
	})
}

// showUnseen goes to view v without the user having looked at the one it leaves.
func (t TabModel) showUnseen(v tabView) (TabModel, tea.Cmd) {
	if v == t.view {
		return t.scanNow()
	}
	switch t.view {
	case viewWaiting:
		t.waiting.marked = true
	case viewBoard:
		t.board.marked = true
	}
	return t.show(v)
}

// startDash puts the Dashboard on the work of the tab the user came from, as far as is
// known yet.
func (t TabModel) startDash() TabModel {
	if t.from.tab == "" || !t.dash.loaded {
		return t
	}
	t = t.closeCard()
	t.dash = t.dash.startOn(t.from.tab, t.from.repo)
	if t.from.scanned && t.from.repoed {
		t.from = dashFrom{}
	}
	return t
}

// show goes to view v. A decision open in the one left is parked, so nothing
// typed is lost and it's never open in both lists.
func (t TabModel) show(v tabView) (TabModel, tea.Cmd) {
	if v == t.view {
		return t, nil
	}
	t = t.closeCard()
	t, left := t.forward(t.view, tea.BlurMsg{})
	switch t.view {
	case viewWaiting:
		t.waiting = t.waiting.park()
	case viewBoard:
		t.board = t.board.park()
	}
	t = t.shareParked(t.view)
	t.view, t.cardsSeen = v, false
	t, came := t.forward(v, tea.FocusMsg{})
	t, scan := t.scanNow()
	t, look := t.look()
	return t, tea.Batch(left, came, scan, look)
}

// list is the list that shows, nil on the dashboard's cards.
func (t TabModel) list() *OverlayModel {
	switch t.active() {
	case viewWaiting:
		return &t.waiting
	case viewBoard:
		return &t.board
	}
	return nil
}

// changeList is t with the list that shows changed by do.
func (t TabModel) changeList(do func(OverlayModel) OverlayModel) TabModel {
	switch t.active() {
	case viewWaiting:
		t.waiting = do(t.waiting)
	case viewBoard:
		t.board = do(t.board)
	}
	return t
}

// typing is while an open decision has a box open, when a click is for what is
// under the box, not a key typed in it (clickPanel).
func (t TabModel) typing() bool {
	list := t.list()
	return list != nil && list.panel != nil && list.panel.Box != ""
}

// canSwitch is whether g and G change the view: they are typed in a box, and
// nothing in an open decision.
func (t TabModel) canSwitch() bool {
	if list := t.list(); list != nil {
		return list.panel == nil
	}
	return true
}

func (t TabModel) key(msg tea.KeyPressMsg) (TabModel, tea.Cmd) {
	list := t.list()
	if msg.String() == "enter" && t.again() {
		return t, nil
	}
	switch msg.String() {
	case "u":
		if list == nil && len(t.waiting.running()) > 0 {
			t.waiting.own = ownDone{}
			return t, forView(viewWaiting, t.waiting.act(Action{Do: "undo"}))
		}
	case "tab":
		if t.view == viewWaiting && t.waiting.panel == nil {
			return t.show(viewBoard)
		}
	case "g":
		if t.canSwitch() {
			return t.show((t.view + 1) % viewCount)
		}
	case "G":
		if t.canSwitch() {
			return t.show((t.view + viewCount - 1) % viewCount)
		}
	case "esc":
		if list == nil {
			return t, forView(viewDash, escUnused(t.cfg))
		}
		if t.answering && !t.waiting.have {
			return t.closeCard(), nil
		}
	}
	return t.forward(t.active(), msg)
}

func (t TabModel) click(x, y int) (TabModel, tea.Cmd) {
	head := t.headRows()
	if y < head {
		for _, n := range t.names() {
			if x >= n.from && x < n.to {
				return t.show(n.view)
			}
		}
		return t, nil
	}
	var cmd tea.Cmd
	switch t.active() {
	case viewWaiting:
		t.waiting, cmd = t.waiting.click(x, y-head)
	case viewBoard:
		t.board, cmd = t.board.click(x, y-head)
	case viewDash:
		t.dash = t.dash.click(x, y-1)
	}
	return t.shareParked(t.active()), forView(t.active(), cmd)
}

// scanNow looks at the store's files for the dashboard, when it shows and
// isn't looking already.
func (t TabModel) scanNow() (TabModel, tea.Cmd) {
	if t.view != viewDash || t.blurred || t.scanning || t.scan == nil {
		return t, nil
	}
	t.scanning = true
	scan := t.scan
	return t, func() tea.Msg {
		ds, changed := scan()
		return dashScanned{ds, changed}
	}
}

// scanned takes what a look at the files found, and looks again in a while
// if the dashboard still shows.
func (t TabModel) scanned(msg dashScanned) (TabModel, tea.Cmd) {
	t.scanning = false
	before := t.dash
	if msg.changed {
		t, _ = t.forward(viewDash, DashLoaded{Decisions: msg.decisions})
	}
	t.dash = t.dash.checkGoing(t.waiting.snap.Overlay, false)
	t.waiting = t.waiting.regiven(t.dash.all)
	t = t.cardChanged(before)
	t.from.scanned = true
	t = t.startDash()
	if t.view != viewDash || t.blurred {
		return t, nil
	}
	t.cardsSeen = true
	t.scanSeq++
	again := dashAgain{t.scanSeq}
	return t, later(dashEvery, func(time.Time) tea.Msg { return again })
}

// viewName is a view's name on the first line, and the columns it takes.
type viewName struct {
	view     tabView
	text     string
	from, to int
}

// names is the first line's names. Waiting has the top bar's number.
func (t TabModel) names() []viewName {
	waiting := "Waiting"
	if ov := t.waiting.snap.Overlay; ov != nil && ov.Waiting > 0 {
		waiting = fmt.Sprintf("Waiting %d", ov.Waiting)
	}
	out := []viewName{{view: viewDash, text: "Dashboard"}, {view: viewWaiting, text: waiting}, {view: viewBoard, text: "Big picture"}}
	at := 0
	for i := range out {
		out[i].from, out[i].to = at, at+DisplayWidth(out[i].text)
		at = out[i].to + 3
	}
	return out
}

// headRows is the rows the views' names take: none over an open decision,
// whose title InOut draws.
func (t TabModel) headRows() int {
	if list := t.list(); list != nil && list.crumb() != "" {
		return 0
	}
	return 1
}

// room is the rows the view showing has: all but the names, and the last row
// when the tab draws its own hints.
func (t TabModel) room() int {
	h := t.height - t.headRows()
	if t.hints.refused {
		h--
	}
	return max(1, h)
}

// sized gives each view the size it draws at.
func (t TabModel) sized() TabModel {
	w, h := max(1, t.width), t.room()
	t.waiting.width, t.waiting.height = w, h
	t.board.width, t.board.height = w, h
	// The Dashboard keeps its height under an open decision, whose title takes
	// the names' row, so it's scrolled as it was on the way back.
	h = max(1, h-(1-t.headRows())-len(t.dashHead()))
	if !t.dash.sized || t.dash.width != w || t.dash.height != h {
		m, _ := t.dash.Update(tea.WindowSizeMsg{Width: w, Height: h})
		t.dash = m.(DashModel)
	}
	return t
}

func (t TabModel) View() tea.View { return drawn(t.cfg.Theme, t.pointer.lit(t.lines())) }

// viewKeys is what the end of the names' row says about getting round them, as
// much as fits in room columns.
func viewKeys(room int) []Seg {
	for _, hs := range [][]Hint{{letter("g", "next view"), letter("G", "previous")}, {letter("g", "views")}} {
		l := keyLine(hs, max(0, room-3))
		if len(l.Segs) > 0 && l.Segs[0].Style.Fill != "" {
			return append([]Seg{{Text: "   "}}, l.Segs...)
		}
	}
	if room >= DisplayWidth("   g views") {
		return []Seg{{Text: "   g views", Style: Style{Dim: true}, Press: "g"}}
	}
	return nil
}

func (t TabModel) lines() []Line {
	first := Line{}
	for i, n := range t.names() {
		if i > 0 {
			first.Segs = append(first.Segs, Seg{Text: "   "})
		}
		first.Segs = append(first.Segs, Seg{Text: n.text, Zone: "view:" + n.text, Style: Style{Bold: n.view == t.view, Dim: n.view != t.view}})
	}
	if t.canSwitch() {
		first.Segs = append(first.Segs, viewKeys(t.width-DisplayWidth(first.Text()))...)
	}
	out := []Line{first}[:t.headRows()]
	switch t.active() {
	case viewWaiting:
		out = append(out, t.waiting.lines()...)
	case viewBoard:
		out = append(out, t.board.lines()...)
	case viewDash:
		out = append(append(out, t.dashHead()...), t.dash.lines()...)
	}
	rows := t.headRows() + t.room()
	out = out[:min(len(out), rows)]
	if t.hints.refused {
		for len(out) < rows {
			out = append(out, Line{})
		}
		out = append(out, hintLine(t.Hints(), t.width))
	}
	out = out[:min(len(out), max(1, t.height))]
	for i := range out {
		out[i] = cutLine(out[i], max(1, t.width))
	}
	return out
}
