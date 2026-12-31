package pane

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The dashboard, the decisions tab's first view (tab.go): pieces of work on
// the left, the selected one's flow of decisions on the right. The tab opens a
// decision over it (dashopen.go).

// DashLoaded is the whole set of decisions: sent at the first load and
// after every change.
type DashLoaded struct{ Decisions []DashDecision }

const dashLeftWidth = 28

type DashModel struct {
	theme         Theme
	cfg           Config // for the vim setting
	now           func() time.Time
	width, height int
	sized, loaded bool
	all           []DashDecision
	off           map[string]string // Overlay.Off
	works         []Work
	filters       Filters
	focusLeft     bool
	cursor        string // id of the left row the cursor is on
	workKey       string
	selKey        string // the selected decision's Key(), "" for the first
	opened        map[string]bool
	flowTop       int
	leftTop       int // the first row of the work list drawn
	// flowFree and leftFree are set once a side has been scrolled or clicked,
	// and stay until a key moves its selection: until then the selection may
	// be out of view.
	flowFree, leftFree bool
	// unfolded is the work whose withdrawn and replaced decisions show.
	unfolded map[string]bool
	// going is what the user did with decisions the files still say are waiting.
	going map[string]going
	// open is the decision the user has asked for, until the tab opens it.
	open string
}

// going is what a card says once the user has answered it here, until the files say
// so too. held is that serve has had it in a hold.
type going struct {
	words string
	at    time.Time
	held  bool
}

func NewDash(theme Theme, now func() time.Time) DashModel {
	if now == nil {
		now = time.Now
	}
	return DashModel{theme: theme, now: now, width: 80, height: 24, filters: AllFilters(),
		focusLeft: true, opened: map[string]bool{}, unfolded: map[string]bool{}}
}

func (m DashModel) Init() tea.Cmd { return nil }

// leftRow is one row of the left side. Rows with an id can hold the cursor.
type leftRow struct {
	id, text, count string
	waiting         int // how many wait for the user, drawn before the count
	style           Style
	work            string // the Work.Key() a work row stands for
}

// counts is what the row says at its right: "◆ 2 · 7", or just the count.
func (r leftRow) counts(st Style) []Seg {
	if r.count == "" {
		return nil
	}
	dim := Style{Dim: true, Selected: st.Selected, Faded: st.Faded}
	if r.waiting == 0 {
		return []Seg{{Text: r.count + " ", Style: dim}}
	}
	return []Seg{{Text: fmt.Sprintf("◆ %d", r.waiting), Style: Style{Colour: "suggestion", Bold: true, Selected: st.Selected, Faded: st.Faded}},
		{Text: " · " + r.count + " ", Style: dim}}
}

const undatedID = "wk:undated"

// weeks is the works of this week, of each earlier one and with no date.
func (m DashModel) weeks() (this []Work, earlier []Week, undated []Work) {
	var dated []Work
	for _, w := range m.works {
		if w.Newest.IsZero() {
			undated = append(undated, w)
		} else {
			dated = append(dated, w)
		}
	}
	this, earlier = ByWeek(dated, m.now())
	return this, earlier, undated
}

// firstWaiting is the first work down the left side with something waiting,
// whether or not its week is open.
func (m DashModel) firstWaiting() (Work, bool) {
	this, earlier, undated := m.weeks()
	groups := [][]Work{this}
	for _, wk := range earlier {
		groups = append(groups, wk.Works)
	}
	for _, ws := range append(groups, undated) {
		// Work with something waiting is first in its repo, and its repo first.
		if by := ByRepo(ws); len(by) > 0 && by[0][0].Waiting() > 0 {
			return by[0][0], true
		}
	}
	return Work{}, false
}

func (m DashModel) leftRows() []leftRow {
	var rows []leftRow
	// byRepo adds works under repo headings.
	byRepo := func(ws []Work, indent string) {
		for _, in := range ByRepo(ws) {
			rows = append(rows, leftRow{text: indent + in[0].Repo, style: Style{Bold: true}})
			for _, w := range in {
				mark := "  "
				if w.Key() == m.workKey {
					mark = "▸ "
				}
				rows = append(rows, leftRow{id: "w:" + w.Key(), work: w.Key(), text: indent + mark + w.Group, waiting: w.Waiting(),
					count: strings.TrimSpace(offTag(w.Off()) + " " + fmt.Sprint(len(w.Decisions)))})
			}
		}
	}
	this, earlier, undated := m.weeks()
	byRepo(this, "")
	if len(earlier) == 0 && len(undated) == 0 {
		return rows
	}
	rows = append(rows, leftRow{text: "Earlier", style: Style{Bold: true}})
	week := func(id, label string, ws []Work) {
		n, waiting := 0, 0
		for _, w := range ws {
			n += len(w.Decisions)
			waiting += w.Waiting()
		}
		mark := "▸ "
		if m.opened[id] {
			mark = "▾ "
		}
		rows = append(rows, leftRow{id: id, text: mark + label, count: fmt.Sprint(n), waiting: waiting})
		if m.opened[id] {
			byRepo(ws, "  ")
		}
	}
	for _, wk := range earlier {
		week("wk:"+wk.Monday.Format("2006-01-02"), "Week of "+wk.Monday.Format("2 Jan"), wk.Works)
	}
	if len(undated) > 0 {
		week(undatedID, "Undated", undated)
	}
	return rows
}

func (m DashModel) selectable() []leftRow {
	var out []leftRow
	for _, r := range m.leftRows() {
		if r.id != "" {
			out = append(out, r)
		}
	}
	return out
}

func (m DashModel) work() (Work, bool) {
	for _, w := range m.works {
		if w.Key() == m.workKey {
			return w, true
		}
	}
	return Work{}, false
}

func (m DashModel) items() []FlowItem {
	w, ok := m.work()
	if !ok {
		return nil
	}
	return foldRest(FlowItems(w, m.all, m.filters), m.unfolded[m.workKey])
}

// selIndex is where the selected decision sits among items, the first if it
// isn't there (filtered out, or never chosen).
func (m DashModel) selIndex(items []FlowItem) int {
	for i, it := range items {
		if it.Key() == m.selKey {
			return i
		}
	}
	return 0
}

type dashLayout struct {
	w, h, lw, rw, body int
	narrow             bool
}

func (m DashModel) layout() dashLayout {
	l := dashLayout{w: max(1, m.width), h: max(1, m.height)}
	l.narrow = l.w < 80
	l.lw, l.rw = dashLeftWidth, max(1, l.w-dashLeftWidth-2)
	if l.narrow {
		l.lw, l.rw = l.w, l.w
	}
	l.body = max(0, l.h-2)
	return l
}

// head is the rows above the flow: the counts, wrapped to two rows, then a
// blank row.
func (m DashModel) head(rw int) []Line {
	w, ok := m.work()
	if !ok {
		return nil
	}
	c := CountsOf(w)
	s := fmt.Sprintf("%d decisions", c.Decisions)
	if c.Decisions == 1 {
		s = "1 decision"
	}
	if c.Yours > 0 {
		s += fmt.Sprintf(" · %d yours", c.Yours)
	}
	if c.Calls > 0 {
		s += fmt.Sprintf(" · %d Claude's calls", c.Calls)
		if c.Calls == 1 {
			s = strings.TrimSuffix(s, "s")
		}
	}
	if c.Overruled > 0 {
		s += fmt.Sprintf(" · %d overruled", c.Overruled)
	}
	if c.HasWait {
		s += " · typical wait " + ShortDuration(c.Wait)
	}
	if tag := offTag(w.Off()); tag != "" {
		s += " · " + tag
	}
	var out []Line
	for i, t := range wrapLines(s, rw) {
		if i == 2 {
			out[1] = plain(CutToWidth(out[1].Text()+" "+t, rw), Style{Dim: true})
			break
		}
		out = append(out, plain(CutToWidth(t, rw), Style{Dim: true}))
	}
	return append(out, Line{})
}

func (m DashModel) flowRows(l dashLayout) int {
	return max(0, l.body-len(m.head(l.rw)))
}

// onWork is m on work w, with the week it is in open.
func (m DashModel) onWork(w Work) DashModel {
	id := undatedID
	if !w.Newest.IsZero() {
		id = "wk:" + mondayOf(w.Newest).Format("2006-01-02")
	}
	opened := map[string]bool{}
	for k, v := range m.opened {
		opened[k] = v
	}
	opened[id] = true
	m.opened, m.workKey, m.cursor = opened, w.Key(), "w:"+w.Key()
	return m
}

// startOn is m on the first decision waiting in the piece of work the user comes from,
// with the keys on it. That work is the one with the newest decision asked from
// tab, else the newest in repo, a git root. With nothing waiting there it's the
// first work that has something, and with nothing waiting anywhere it's the work
// the user comes from, on its newest decision from tab, or stays as it was.
func (m DashModel) startOn(tab, repo string) DashModel {
	var from *Work
	sel := ""
	var newest time.Time
	for i, w := range m.works {
		for _, d := range w.Decisions {
			if t := dashTime(d.CreatedAt); tab != "" && d.Tab == tab && (from == nil || !t.Before(newest)) {
				from, sel, newest = &m.works[i], d.Key(), t
			}
		}
	}
	for i, w := range m.works {
		if from == nil && repo != "" && isStoreOf(w.Folder, repo) {
			from = &m.works[i]
		}
	}
	if from == nil || from.Waiting() == 0 {
		if w, ok := m.firstWaiting(); ok {
			from = &w
		}
	}
	if from == nil {
		return m
	}
	m = m.onWork(*from)
	m.focusLeft = !m.layout().narrow
	if from.Waiting() > 0 {
		sel, m.focusLeft = "", false // waiting is first
	}
	m.selKey, m.flowTop = sel, 0
	m.flowFree, m.leftFree = false, false
	return m.settle().fit()
}

// isStoreOf is whether folder is the store folder of the repo at root: its
// name ends in a hash of the repo's git folder (store.RepoKey).
func isStoreOf(folder, root string) bool {
	sum := sha256.Sum256([]byte(strings.TrimRight(root, "/") + "/.git"))
	return strings.HasSuffix(folder, "-"+hex.EncodeToString(sum[:4]))
}

// settle keeps the work, the cursor and the selected decision pointing at
// something that exists.
func (m DashModel) settle() DashModel {
	if !m.loaded {
		return m
	}
	if _, ok := m.work(); !ok {
		m = m.onto("")
		if w, ok := m.firstWaiting(); ok {
			m = m.onWork(w)
		}
		for _, r := range m.selectable() {
			if r.work != "" && m.workKey == "" {
				m.workKey, m.cursor = r.work, r.id
				break
			}
		}
		if m.workKey == "" && len(m.works) > 0 {
			// Nothing visible (nothing from this week): open the week the
			// newest work is in and put the cursor on it.
			m = m.onWork(m.works[0])
		}
	}
	found := false
	rows := m.selectable()
	for _, r := range rows {
		found = found || r.id == m.cursor
	}
	switch {
	case found:
	case m.workKey != "":
		m.cursor = "w:" + m.workKey
	case len(rows) > 0:
		m.cursor = rows[0].id
	}
	return m
}

// onto is m with the decisions of work key on the right, from the first.
func (m DashModel) onto(key string) DashModel {
	m.workKey, m.selKey, m.flowTop, m.flowFree = key, "", 0, false
	return m
}

// leftRoom is the rows the work list has over the filters.
func (l dashLayout) leftRoom() int {
	if l.body >= leftFootFrom {
		return l.body - leftFoot
	}
	return l.body
}

// fit keeps what is selected on each side in view, with the headings over the
// row, but on a side scrolled away from it only keeps to what is there.
func (m DashModel) fit() DashModel {
	l := m.layout()
	rows, room := m.leftRows(), l.leftRoom()
	if !m.leftFree {
		at := 0
		for i, r := range rows {
			if r.id == m.cursor {
				at = i
			}
		}
		m.leftTop = max(m.leftTop, at-room+1)
		for spare := room - 1; spare > 0 && at > 0 && rows[at-1].id == ""; spare-- {
			at--
		}
		m.leftTop = min(m.leftTop, at)
	}
	m.leftTop = max(0, min(m.leftTop, len(rows)-room))
	return m.fitFlow(l)
}

func (m DashModel) fitFlow(l dashLayout) DashModel {
	items := m.items()
	if len(items) == 0 {
		m.flowTop = 0
		return m
	}
	lines, boxes := FlowLines(items, l.rw)
	rows := max(1, m.flowRows(l))
	if m.flowFree {
		m.flowTop = max(0, min(m.flowTop, len(lines)-rows))
		return m
	}
	b := boxes[m.selIndex(items)]
	if b.Top < m.flowTop {
		m.flowTop = b.Top
	}
	if b.Top+b.Height > m.flowTop+rows {
		m.flowTop = b.Top + b.Height - rows
	}
	m.flowTop = max(0, min(m.flowTop, b.Top, len(lines)-rows))
	return m
}

// tagged takes in ds, each with why it doesn't count and what the user just did with
// it.
func (m DashModel) tagged(ds []DashDecision) DashModel {
	m.all = append([]DashDecision(nil), ds...)
	for i := range m.all {
		d := &m.all[i]
		d.Off, d.Going = "", ""
		if waitsForUser(d.Decision) {
			d.Off, d.Going = m.off[d.Session], m.going[d.Key()].words
		}
	}
	m.works = Works(m.all)
	return m
}

// withOff takes in which sessions' waiting decisions don't count.
func (m DashModel) withOff(off map[string]string) DashModel {
	if maps.Equal(off, m.off) {
		return m
	}
	m.off = off
	if !m.loaded {
		return m
	}
	return m.tagged(m.all).settle().fit()
}

func (m DashModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if !m.sized {
			m.focusLeft = msg.Width >= 80
			m.sized = true
		}
		m.width, m.height = msg.Width, msg.Height
	case DashLoaded:
		m.loaded = true
		m = m.tagged(msg.Decisions)
	case tea.KeyPressMsg:
		m = m.key(msg.String())
	}
	m = m.settle().fit()
	return m, nil
}

// arrow is the arrow a vim letter stands for, and any other key as it is.
func (m DashModel) arrow(k string) string {
	if a := map[string]string{"h": "left", "j": "down", "k": "up", "l": "right"}[k]; a != "" && m.cfg.vim() {
		return a
	}
	return k
}

func dir(k string) int {
	if k == "up" {
		return -1
	}
	return 1
}

// key handles one key. Esc is the tab's.
func (m DashModel) key(k string) DashModel {
	if !m.loaded {
		return m
	}
	was := m
	m = m.pressed(k)
	// A side that gets the keys shows its selection, wherever it had been
	// scrolled to.
	if m.focusLeft && !was.focusLeft {
		m.leftFree = false
	}
	if !m.focusLeft && was.focusLeft {
		m.flowFree = false
	}
	return m
}

func (m DashModel) pressed(k string) DashModel {
	l := m.layout()
	k = m.arrow(k)
	switch k {
	case "a", "c", "s":
		// The selection may be one it hides.
		m.flowFree = false
	}
	switch k {
	case "tab":
		m.focusLeft = !m.focusLeft
	case "left", "right":
		m.focusLeft = k == "left"
	case "a":
		m.filters.Answers = !m.filters.Answers
	case "c":
		m.filters.Calls = !m.filters.Calls
	case "s":
		m.filters.Superseded = !m.filters.Superseded
	case "up", "down":
		if m.focusLeft {
			m = m.moveCursor(dir(k))
		} else if items := m.items(); len(items) > 0 {
			if to := m.selIndex(items) + dir(k); to >= 0 && to < len(items) {
				m.selKey, m.flowFree = items[to].Key(), false
			}
		}
	case "pgup", "pgdown":
		by := 1
		if k == "pgup" {
			by = -1
		}
		if m.focusLeft {
			m = m.moveCursor(by * max(1, l.leftRoom()-1))
		} else {
			m = m.pageFlow(by, l)
		}
	case "enter":
		if m.focusLeft {
			if strings.HasPrefix(m.cursor, "wk:") {
				m.opened[m.cursor] = !m.opened[m.cursor]
			} else {
				m.focusLeft = false
			}
		} else if items := m.items(); len(items) > 0 {
			m = m.choose(items[m.selIndex(items)])
		}
	}
	return m
}

// choose is enter or a click on an item: a decision is for the tab to open, and
// the fold opens or closes. The view stays as it is scrolled.
func (m DashModel) choose(it FlowItem) DashModel {
	m.selKey = it.Key()
	if it.Fold == 0 {
		m.open = m.selKey
		return m
	}
	unfolded := maps.Clone(m.unfolded)
	unfolded[m.workKey] = !unfolded[m.workKey]
	m.unfolded = unfolded
	return m
}

func (m DashModel) moveCursor(by int) DashModel {
	rows := m.selectable()
	at := 0
	for i, r := range rows {
		if r.id == m.cursor {
			at = i
		}
	}
	if len(rows) == 0 {
		return m
	}
	at = max(0, min(at+by, len(rows)-1))
	m.cursor, m.leftFree = rows[at].id, false
	if w := rows[at].work; w != "" && w != m.workKey {
		m = m.onto(w)
	}
	return m
}

// pageFlow scrolls the decisions a page, so one taller than the view can be
// read. When that takes the selected one out of view, the first in view is
// selected going down, and the last going up.
func (m DashModel) pageFlow(by int, l dashLayout) DashModel {
	items := m.items()
	if len(items) == 0 {
		return m
	}
	lines, boxes := FlowLines(items, l.rw)
	rows := max(1, m.flowRows(l))
	m.flowFree = true
	m.flowTop = max(0, min(m.flowTop+by*max(1, rows-1), len(lines)-rows))
	inView := func(b FlowBox) bool { return b.Top < m.flowTop+rows && b.Top+b.Height > m.flowTop }
	if inView(boxes[m.selIndex(items)]) {
		return m
	}
	for i, b := range boxes {
		if inView(b) {
			m.selKey = items[i].Key()
			if by > 0 {
				break
			}
		}
	}
	return m
}

// cutLine cuts a line to w columns, with … where it was cut.
func cutLine(l Line, w int) Line {
	var segs []Seg
	for _, s := range l.Segs {
		if sw := DisplayWidth(s.Text); sw <= w {
			segs = append(segs, s)
			w -= sw
			continue
		}
		if w > 0 {
			s.Text = CutToWidth(s.Text, w)
			segs = append(segs, s)
		}
		break
	}
	l.Segs = segs
	return l
}

func padLine(l Line, w int) Line {
	l = cutLine(l, w)
	n := 0
	for _, s := range l.Segs {
		n += DisplayWidth(s.Text)
	}
	l.Segs = append(l.Segs, Seg{Text: strings.Repeat(" ", w-n)})
	return l
}

// leftFoot is the rows the filters take at the end of the left side, from
// leftFootFrom rows up.
const leftFoot, leftFootFrom = 4, 6

func (m DashModel) leftLines(l dashLayout) []Line {
	rows := m.leftRows()
	var foot []Line
	if l.body >= leftFootFrom {
		filter := func(before, key, label string, on bool) Line {
			c, words := keyCap(key), Seg{Text: " " + label, Style: Style{Dim: true}}
			if on {
				words.Text += " ✓"
			}
			c.Press, words.Press = key, key
			return Line{Segs: []Seg{{Text: before, Style: Style{Dim: true}}, c, words}}
		}
		foot = []Line{{}, filter(" Show: ", "a", "answers", m.filters.Answers),
			filter("       ", "c", "Claude's calls", m.filters.Calls),
			filter("       ", "s", "superseded", m.filters.Superseded)}
	}
	room := l.leftRoom()
	var out []Line
	if len(rows) == 0 {
		out = append(out, plain(" Nothing recorded yet", Style{Dim: true}))
	}
	for i := m.leftTop; i < len(rows) && len(out) < room; i++ {
		r := rows[i]
		st := r.style
		if r.id != "" && r.id == m.cursor {
			st.Selected, st.Faded = m.focusLeft, !m.focusLeft
		}
		counts := r.counts(st)
		cw := DisplayWidth(Line{Segs: counts}.Text())
		name := CutToWidth(" "+r.text, max(1, l.lw-cw-1))
		segs := []Seg{{Text: name, Style: st}}
		if r.count != "" {
			gap := max(1, l.lw-DisplayWidth(name)-cw)
			segs = append(segs, Seg{Text: strings.Repeat(" ", gap), Style: Style{Selected: st.Selected, Faded: st.Faded}})
			segs = append(segs, counts...)
		}
		if r.id != "" {
			segs = padLine(Line{Segs: segs}, l.lw).Segs
			lightTogether(segs, "work:"+r.id)
		}
		out = append(out, Line{Segs: segs})
	}
	for len(out) < room {
		out = append(out, Line{})
	}
	return append(out, foot...)
}

func (m DashModel) rightLines(l dashLayout) []Line {
	out := m.head(l.rw)
	items := m.items()
	if len(items) == 0 {
		if _, ok := m.work(); ok {
			out = append(out, plain("Nothing to show with these filters", Style{Dim: true}))
		}
		return out
	}
	lines, boxes := FlowLines(items, l.rw)
	for i, b := range boxes {
		for y := b.Top; y < b.Top+b.Height; y++ {
			lightTogether(lines[y].Segs, "decision:"+items[i].Key())
		}
	}
	sel := boxes[m.selIndex(items)]
	for i := sel.Top; i < sel.Top+sel.Height; i++ {
		segs := lines[i].Segs
		for j := range segs {
			segs[j].Style.Selected, segs[j].Style.Faded = !m.focusLeft, m.focusLeft
		}
		if items[m.selIndex(items)].Fold > 0 {
			break // it has no border
		}
		// The box's border: after the indent, and at the end. It's the text's
		// colour while the keys are on the left, brighter than its neighbours'.
		border := "suggestion"
		if m.focusLeft {
			border = ""
		}
		for _, j := range []int{1, len(segs) - 1} {
			segs[j].Style.Colour, segs[j].Style.Dim = border, false
		}
	}
	rows := m.flowRows(l)
	top := max(0, min(m.flowTop, len(lines)-rows))
	for _, ln := range lines[top:min(len(lines), top+rows)] {
		out = append(out, cutLine(ln, l.rw))
	}
	return out
}

func (m DashModel) View() tea.View { return drawn(m.theme, m.lines()) }

// lines is the dashboard drawn, as high as it is.
func (m DashModel) lines() []Line {
	l := m.layout()
	var rows []Line
	if !m.loaded {
		rows = []Line{plain(" Loading decisions…", Style{Dim: true})}
	} else {
		title := ""
		if w, ok := m.work(); ok {
			title = w.Repo + " › " + w.Group
		}
		// The heading of the side with the keys is in colour.
		heading := func(on bool) Style {
			if on {
				return Style{Bold: true, Colour: "suggestion"}
			}
			return Style{Bold: true, Dim: true}
		}
		rule := func(n int) string { return strings.Repeat("─", max(0, n)) }
		if l.narrow {
			rows = append(rows, plain(" "+CutToWidth("Work · "+title, max(1, l.w-1)), heading(true)), plain(rule(l.w), Style{Dim: true}))
		} else {
			rows = append(rows, Line{Segs: []Seg{{Text: PadToWidth(" Work", dashLeftWidth), Style: heading(m.focusLeft)}, {Text: " " + CutToWidth(title, max(1, l.rw)), Style: heading(!m.focusLeft)}}},
				plain(rule(dashLeftWidth)+"┬"+rule(l.w-dashLeftWidth-1), Style{Dim: true}))
		}
		var body []Line
		switch {
		case l.narrow && m.focusLeft:
			body = m.leftLines(l)
		case l.narrow:
			body = m.rightLines(l)
		default:
			left, right := m.leftLines(l), m.rightLines(l)
			for i := 0; i < l.body; i++ {
				ln := Line{}
				if i < len(left) {
					ln = left[i]
				}
				ln = padLine(ln, dashLeftWidth)
				ln.Segs = append(ln.Segs, Seg{Text: "│ ", Style: Style{Dim: true}})
				if i < len(right) {
					ln.Segs = append(ln.Segs, cutLine(right[i], l.rw).Segs...)
				}
				body = append(body, ln)
			}
		}
		if len(body) > l.body {
			body = body[:l.body]
		}
		rows = append(rows, body...)
	}
	rows = rows[:min(len(rows), l.h)]
	for i := range rows {
		rows[i] = cutLine(rows[i], l.w)
	}
	return rows
}
