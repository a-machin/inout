package app

// This file is what happened while the user was away: Catch me up as it is after a
// long break. The server works it out from what's on record (internal/away),
// and every line can say where it came from. It answers and closes nothing.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/away"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/timetext"
)

// awayRow is a line of the page. One with a key can be highlighted, and is
// told by it from one reading to the next.
type awayRow struct {
	key    string
	mark   string // what it starts with: ● for a question, ▸ or ▾ for a list
	text   string
	right  string
	indent int
	bold   bool
	folds  bool // space opens it and folds it
	cont   bool // it goes on from the row above, and is part of it
	// item and project are what enter goes to.
	item    *protocol.AwayItem
	project string
}

// awayPage is the page in the float slot.
type awayPage struct {
	what *protocol.Away // nil until the server has answered
	open map[string]bool
	wide int // how wide it was last drawn, 0 before that
	// alone is that it opened, or took in a newer time away, with nobody
	// known to be here. The first key or click is what says the user is back.
	alone bool
	dead  bool // the questions that no longer matter show, everywhere
	sel   string
	top   int
	// moved is that the highlight moved, so it has to be in view.
	moved bool
}

// awayDays is how long a was, in days.
func awayDays(a *protocol.Away) string {
	return plural(away.Days(time.Unix(a.From, 0), time.Unix(a.To, 0)), "day")
}

// beenAway is what the window calls a time away there's a page for, "" with
// none to show.
func (m *Model) beenAway() string {
	if m.awayOffer == nil {
		return ""
	}
	return "You've been away " + awayDays(m.awayOffer)
}

// openAway shows the page, and asks the server what goes in it.
func (m *Model) openAway() tea.Cmd {
	m.awayOffer = nil
	m.askAway()
	return m.OpenFloat(&awayPage{open: map[string]bool{}})
}

func (m *Model) askAway() { m.send(protocol.Message{Type: protocol.TypeAway}) }

// peekAway asks what happened in a's time without that counting as the user being
// back.
func (m *Model) peekAway(a *protocol.Away) {
	m.send(protocol.Message{Type: protocol.TypeAway, Away: &protocol.Away{From: a.From, To: a.To, None: a.None}})
}

// awayUp is the page, one under another float included, nil with none.
func (m *Model) awayUp() *awayPage {
	for _, f := range append(slices.Clone(m.shell.under), m.shell.float) {
		if p, ok := f.(*awayPage); ok {
			return p
		}
	}
	return nil
}

// awayAgain asks again for a page that's up, on a new connection: the last may
// never have answered, or what it said is from before. The server restarting
// doesn't mean anyone's here.
func (m *Model) awayAgain() {
	switch p := m.awayUp(); {
	case p == nil:
	case p.what != nil:
		m.peekAway(p.what)
	case !p.alone: // one that is gets the offer again, with the hello
		m.askAway()
	}
}

// awayTouched is a key or a click: the user is here, so a page that opened with
// nobody known to be has now been opened by them.
func (m *Model) awayTouched() {
	if p := m.awayUp(); p != nil && p.alone {
		p.alone = false
		m.askAway()
	}
}

// awayCame takes what the server says of a time away: what happened, for the
// page, or that there's one to show. The page opens by itself only in a window
// nothing has been typed or clicked in, so it never takes a key meant for
// something else. It opens over the main harness, or a shell waiting on the user,
// that such a window opened on by itself. Any other window says so on its Catch
// me up button.
//
// A window that's on one project says so on the button too, as this page names
// every project. Opened by the user, it shows them all.
func (m *Model) awayCame(a *protocol.Away) {
	page := m.awayUp()
	switch {
	case a != nil && a.Read:
		// An answer about an earlier time can come after a later one's.
		if page != nil && (page.what == nil || a.To >= page.what.To) {
			page.what = a
		}
		return
	case a == nil:
		m.awayOffer = nil
		return
	case page != nil:
		m.awayOffer, page.alone = nil, true
		m.peekAway(a)
		return
	}
	m.awayOffer = a
	if !m.touched && (m.shell.float == nil || m.shell.float == m.startedOn) && m.mode == modeTab && m.focusOn == nil {
		m.awayOffer = nil
		m.peekAway(a)
		m.OpenFloat(&awayPage{open: map[string]bool{}, alone: true})
		return
	}
	m.notice = m.beenAway() + ". " + keys.CatchUp.Label() + " says what happened"
}

// rows is the page's lines under its headline, with the notes and the counts
// over as many as they take.
func (p *awayPage) rows() []awayRow {
	all := p.whole()
	if p.wide == 0 {
		return all
	}
	var out []awayRow
	for _, r := range all {
		room := p.wide - r.indent - 3 - ansi.StringWidth(r.right)
		if r.mark != "" {
			room -= 2
		}
		if r.item != nil || r.bold || room < 10 {
			out = append(out, r)
			continue
		}
		for i, l := range strings.Split(ansi.Wrap(cleanWhole(r.text), room, ""), "\n") {
			if r.text = l; i == 1 {
				if r.mark != "" {
					r.indent += 2
				}
				r.mark, r.right, r.cont = "", "", true
			}
			out = append(out, r)
		}
	}
	return out
}

func (p *awayPage) whole() []awayRow {
	if p.what == nil {
		return []awayRow{{text: "Reading what happened…", indent: 1}}
	}
	var out []awayRow
	var quiet []protocol.AwayProject
	for _, pr := range p.what.Projects {
		if len(pr.Facts) == 0 && len(pr.Questions) == 0 && (pr.ID != "" || len(pr.Left) == 0) {
			if pr.ID != "" { // the top level isn't a project, and shows only with something in it
				quiet = append(quiet, pr)
			}
			continue
		}
		if len(out) > 0 {
			out = append(out, awayRow{})
		}
		out = append(out, p.projectRows(pr)...)
	}
	for _, r := range p.what.Repos {
		if len(out) > 0 {
			out = append(out, awayRow{})
		}
		out = append(out, awayRow{text: r.Name, bold: true, indent: 1},
			awayRow{text: "InOut can't tie these to one project", indent: 3})
		out = append(out, p.list("repo/"+r.Name, away.Counts(r.Facts), "", r.Facts)...)
	}
	var end []awayRow
	if len(quiet) > 0 {
		end = append(end, p.quietRows(quiet)...)
	}
	if n := p.what.Loose; n > 0 {
		from, them := "is from a session", "it"
		if n > 1 {
			from, them = "are from sessions", "them"
		}
		end = append(end, awayRow{text: plural(n, "open question") + " " + from + " InOut has no record of. The decisions pane has " + them + ".", indent: 1})
	}
	if n := p.what.Shelved; n > 0 {
		end = append(end, awayRow{text: plural(n, "open question") + " in projects that were archived already. The decisions pane has " + map[bool]string{true: "it", false: "them"}[n == 1] + ".", indent: 1})
	}
	for _, s := range p.what.Missing {
		end = append(end, awayRow{text: s, indent: 1})
	}
	if len(out) > 0 && len(end) > 0 {
		out = append(out, awayRow{})
	}
	return append(out, end...)
}

func (p *awayPage) projectRows(pr protocol.AwayProject) []awayRow {
	var live, dead []protocol.AwayItem
	for _, q := range pr.Questions {
		if q.Why == "" {
			live = append(live, q)
		} else {
			dead = append(dead, q)
		}
	}
	about := pr.About
	if about == "" {
		about = "Nobody has said what it's for"
	}
	right := ""
	if len(live) > 0 {
		right = plural(len(live), "question")
	}
	key := awayKey(pr)
	out := []awayRow{{key: key, text: pr.Name, right: right, bold: true, indent: 1, project: pr.ID}, {text: about, indent: 3}}
	if len(pr.Facts) == 0 {
		out = append(out, awayRow{text: "Nothing happened here while you were away", indent: 3})
	} else {
		out = append(out, p.list(key+"/facts", away.Counts(pr.Facts), pr.ID, pr.Facts)...)
	}
	if len(pr.Left) > 0 {
		out = append(out, p.list(key+"/left", "Left: "+away.Counts(pr.Left), pr.ID, pr.Left)...)
	}
	out = append(out, p.items(key+"/asks", pr.ID, 3, "●", live)...)
	if len(dead) > 0 {
		says := plural(len(dead), "question") + " that no longer matter"
		if len(dead) == 1 {
			says += "s"
		}
		out = append(out, p.list(key+"/dead", says, pr.ID, dead)...)
	}
	if pr.Finished {
		out = append(out, awayRow{text: "Nothing left that InOut can see", indent: 3})
	}
	return out
}

// awayKey is what pr's rows go by. The top level has no id, and a key can't be
// empty; a project's id is a slug, so it's never this.
func awayKey(pr protocol.AwayProject) string {
	if pr.ID == "" {
		return "top level"
	}
	return pr.ID
}

// quietRows is the one row the projects where nothing happened share.
func (p *awayPage) quietRows(quiet []protocol.AwayProject) []awayRow {
	const key = "quiet"
	says := plural(len(quiet), "project") + " where nothing happened"
	out := []awayRow{{key: key, mark: foldMark(p.open[key]), text: says, indent: 1, folds: true}}
	if !p.open[key] {
		return out
	}
	for _, pr := range quiet {
		out = append(out, awayRow{key: pr.ID, text: pr.Name, right: away.Counts(pr.Left), indent: 5, project: pr.ID})
	}
	return out
}

func foldMark(open bool) string {
	if open {
		return "▾"
	}
	return "▸"
}

// list is a row that opens to items.
func (p *awayPage) list(key, says, project string, items []protocol.AwayItem) []awayRow {
	open := p.isOpen(key)
	out := []awayRow{{key: key, mark: foldMark(open), text: says, indent: 3, folds: true}}
	if open {
		out = append(out, p.items(key, project, 5, "·", items)...)
	}
	return out
}

func (p *awayPage) isOpen(key string) bool {
	return p.open[key] || p.dead && strings.HasSuffix(key, "/dead")
}

// items is a row for each of items, with where it came from under one that's
// open.
func (p *awayPage) items(key, project string, indent int, mark string, items []protocol.AwayItem) []awayRow {
	var out []awayRow
	seen := map[string]int{}
	for i := range items {
		it := &items[i]
		right := it.Why
		if right == "" && it.At > 0 {
			right = timetext.Day(time.Unix(it.At, 0))
		}
		// By what it is, not its place: the page can be read again with more
		// in it, and the highlight has to stay on the same thing.
		id := strings.Join([]string{it.Kind, it.Tab, it.Post, it.Card, it.Source}, "|")
		seen[id]++
		k := key + "/" + id + "#" + strconv.Itoa(seen[id])
		out = append(out, awayRow{key: k, mark: mark, text: it.Text, right: right, indent: indent, folds: true, item: it, project: project})
		if p.open[k] {
			for line := range strings.SplitSeq(it.Source, "\n") {
				out = append(out, awayRow{text: line, indent: indent + 4})
			}
		}
	}
	return out
}

// at is the highlighted row: the first that can be, until another is picked.
func (p *awayPage) at(rows []awayRow) int {
	i := slices.IndexFunc(rows, func(r awayRow) bool { return r.key != "" && r.key == p.sel })
	if i < 0 {
		i = slices.IndexFunc(rows, func(r awayRow) bool { return r.key != "" })
	}
	return i
}

func (p *awayPage) move(by int) {
	rows := p.rows()
	i := p.at(rows)
	if i < 0 {
		return
	}
	step := 1
	if by < 0 {
		step, by = -1, -by
	}
	for j := i + step; j >= 0 && j < len(rows) && by > 0; j += step {
		if rows[j].key != "" && !rows[j].cont {
			i, by = j, by-1
		}
	}
	p.sel, p.moved = rows[i].key, true
}

// toggle opens the row's list or where it came from, and folds it again.
func (p *awayPage) toggle(r awayRow) {
	if !r.folds {
		return
	}
	if p.dead && strings.HasSuffix(r.key, "/dead") {
		// Folding one that z opened: the others stay as they are.
		for _, pr := range p.what.Projects {
			p.open[awayKey(pr)+"/dead"] = true
		}
		p.dead = false
	}
	p.open[r.key] = !p.open[r.key]
	p.moved = true
}

// showOld shows every question that no longer matters, or folds them all.
func (p *awayPage) showOld() {
	p.dead, p.moved = !p.dead, true
	for k := range p.open {
		if strings.HasSuffix(k, "/dead") {
			delete(p.open, k)
		}
	}
}

// goTo goes to what the row is of: the session, the forum for a post, the
// board for a card, the project for its name. With nowhere to go it says where
// the row came from.
func (p *awayPage) goTo(m *Model, r awayRow) tea.Cmd {
	gone := m.isArchived(r.project)
	switch {
	case r.item != nil && r.item.Tab != "" && m.isTab(r.item.Tab):
		return m.openSession(r.item.Tab)
	case r.item != nil && r.item.Post != "" && !gone:
		return m.goToPost(r.project, r.item.Post)
	case r.item != nil && r.item.Card != "" && !gone:
		return m.GoToFixed(r.project, "board")
	case r.folds:
		p.toggle(r)
	case gone:
		m.notice = "That project is archived"
	default:
		m.closeFloats()
		cmd := m.toProject(r.project)
		m.keysInto(r.project)
		return cmd
	}
	return nil
}

// finished is the project of row r when nothing is left in it.
func (p *awayPage) finished(m *Model, r awayRow) (protocol.AwayProject, bool) {
	if p.what == nil || r.key == "" {
		return protocol.AwayProject{}, false
	}
	i := slices.IndexFunc(p.what.Projects, func(pr protocol.AwayProject) bool {
		return pr.Finished && (r.key == awayKey(pr) || strings.HasPrefix(r.key, awayKey(pr)+"/"))
	})
	if i < 0 || m.isArchived(p.what.Projects[i].ID) {
		return protocol.AwayProject{}, false
	}
	return p.what.Projects[i], true
}

func (p *awayPage) archive(m *Model, r awayRow) {
	pr, ok := p.finished(m, r)
	if !ok {
		return
	}
	using := usedElsewhere(m.projectInfo(pr.ID))
	if using != "" {
		using = "It " + using + ". "
	}
	m.ask("Archive "+cleanWhole(pr.Name)+"?", using+"Its sessions and shells close. Its forum, board and notes are kept, and it can be restored.", "archive", "keep it", func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeArchiveProject, Project: pr.ID})
		return nil
	})
}

func (p *awayPage) Name() string                       { return "away" }
func (p *awayPage) Dims() bool                         { return false }
func (p *awayPage) Rect(_ *Model, window, _ Rect) Rect { return pageRect(window) }
func (p *awayPage) Closed(*Model)                      {}
func (p *awayPage) Wheel(_ *Model, delta int)          { p.move(delta) }

func (p *awayPage) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if m.set.Vim {
		if arrow, ok := map[string]string{"j": "down", "k": "up"}[key]; ok {
			key = arrow
		}
	}
	rows := p.rows()
	var r awayRow
	if i := p.at(rows); i >= 0 {
		r = rows[i]
		p.sel = r.key
	}
	switch key {
	case "esc", "q":
		return true, m.CloseFloat()
	case "up":
		p.move(-1)
	case "down":
		p.move(1)
	case "pgup":
		p.move(-10)
	case "pgdown":
		p.move(10)
	case "enter":
		if r.key != "" {
			return true, p.goTo(m, r)
		}
	case "space":
		p.toggle(r)
	case "z":
		p.showOld()
	case "a":
		p.archive(m, r)
	case "w":
		return true, m.OpenFloat(&catchupPage{})
	default:
		return false, nil
	}
	return true, nil
}

func (p *awayPage) Hints(m *Model) []Hint {
	rows := p.rows()
	i := p.at(rows)
	var out []Hint
	if i >= 0 {
		out = append(out, Hint{Key: "⏎", Label: "go there", Press: "enter"})
		if rows[i].folds {
			label := "where it's from"
			if p.isOpen(rows[i].key) {
				label = "fold"
			} else if rows[i].item == nil {
				label = "unfold" // a count, with its list under it
			}
			out = append(out, Hint{Key: "space", Label: label, Press: "space"})
		}
	}
	if p.what != nil && slices.ContainsFunc(p.what.Projects, func(pr protocol.AwayProject) bool {
		return slices.ContainsFunc(pr.Questions, func(q protocol.AwayItem) bool { return q.Why != "" })
	}) {
		label := "show old questions"
		if p.dead {
			label = "fold old questions"
		}
		out = append(out, Hint{Key: "z", Label: label, Press: "z"})
	}
	if i >= 0 {
		if _, ok := p.finished(m, rows[i]); ok {
			out = append(out, Hint{Key: "a", Label: "archive", Press: "a"})
		}
	}
	return append(out, Hint{Key: "w", Label: "sessions now", Press: "w"}, Hint{Key: m.dropMoves(), Label: "move"}, Hint{Key: "esc", Label: "close", Press: "esc"})
}

// headline is the page's first line.
func (p *awayPage) headline() string {
	a := p.what
	if a == nil {
		return "While you were away"
	}
	if a.None {
		return "The last " + awayDays(a) + ". No break of three days or more has ended lately."
	}
	waits := 0
	for _, pr := range a.Projects {
		for _, q := range pr.Questions {
			if q.Why == "" {
				waits++
			}
		}
	}
	says := "You've been away " + awayDays(a) + ", " + timetext.Day(time.Unix(a.From, 0)) + " to " + timetext.Day(time.Unix(a.To, 0)) + ". "
	switch waits {
	case 0:
		return says + "No questions are waiting in your projects."
	case 1:
		return says + "1 question is waiting."
	}
	return says + strconv.Itoa(waits) + " questions are waiting."
}

// room is how many rows the page shows.
func (p *awayPage) room(m *Model) int { return max(m.slotRect(p).H-2-catchupTop, 1) }

// scroll is the first row drawn, with the highlight in view when it has moved.
func (p *awayPage) scroll(rows []awayRow, room int) int {
	if at := p.at(rows); p.moved && at >= 0 {
		// With it, the rest of what it says, and the notes after the last one.
		end := at
		for end+1 < len(rows) && rows[end+1].cont {
			end++
		}
		if !slices.ContainsFunc(rows[end+1:], func(r awayRow) bool { return r.key != "" }) {
			end = len(rows) - 1
		}
		p.top = min(max(p.top, end-room+1), at)
		p.moved = false
	}
	p.top = max(min(p.top, len(rows)-room), 0)
	return p.top
}

func (p *awayPage) View(m *Model, w, h int) string {
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	inner := max(w-2, 1)
	if p.wide != inner {
		p.wide, p.moved = inner, p.moved || p.wide != 0 // its rows aren't where they were
	}
	rows, room := p.rows(), p.room(m)
	at, top := p.at(rows), p.scroll(rows, room)
	body := []string{" " + text.Bold(true).Render(ansi.Truncate(p.headline(), inner-1, "…")), ""}
	for i, r := range rows[top:min(top+room, len(rows))] {
		base := lipgloss.NewStyle()
		if top+i == at || at >= 0 && r.cont && r.key != "" && r.key == rows[at].key {
			base = base.Background(m.theme.Selected)
		}
		muted := base.Foreground(m.theme.Muted)
		style := muted
		if r.key != "" || r.bold {
			style = base.Foreground(m.theme.Text).Bold(r.bold)
		}
		line := base.Render(strings.Repeat(" ", r.indent))
		switch r.mark {
		case "":
		case "●":
			line += base.Foreground(m.theme.NeedsYou).Render(r.mark) + base.Render(" ")
		default:
			line += muted.Render(r.mark) + base.Render(" ")
		}
		right := ansi.Truncate(cleanWhole(r.right), max(inner/2, 1), "…")
		room := inner - ansi.StringWidth(right) - 1
		says := ansi.Truncate(cleanWhole(r.text), max(room-ansi.StringWidth(line)-2, 1), "…")
		body = append(body, fitStyled(line+style.Render(says), room, base)+muted.Render(right)+base.Render(" "))
	}
	return m.frameBox("Global › Catch me up › While you were away", pageCloseAt(w), w, h, strings.Join(body, "\n"), true)
}

// rowAt is the row at row y of the page that can be highlighted, -1 for none.
func (p *awayPage) rowAt(m *Model, y int) int {
	rows := p.rows()
	i := p.top + y - 1 - catchupTop
	if y-1 < catchupTop || y >= m.slotRect(p).H-1 || i < 0 || i >= len(rows) || rows[i].key == "" {
		return -1
	}
	return i
}

// Mouse opens what's clicked as space does, but for a project's name, which it
// goes to: a click on a fact shows where it came from, and leaves the page up.
func (p *awayPage) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	if m.onPageClose(p, e.X, e.Y) {
		return m.CloseFloat()
	}
	i := p.rowAt(m, e.Y)
	if i < 0 {
		return nil
	}
	r := p.rows()[i]
	p.sel = r.key
	if r.folds {
		p.toggle(r)
		return nil
	}
	return p.goTo(m, r)
}

func (p *awayPage) HoverAt(m *Model, x, y int) hoverSpot {
	if y == 0 {
		return m.pageCloseHover(p, x, y)
	}
	if p.rowAt(m, y) < 0 {
		return hoverSpot{}
	}
	return rowSpot(1, y, m.slotRect(p).W-2)
}
