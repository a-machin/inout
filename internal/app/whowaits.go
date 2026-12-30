package app

// This file is what sessions are waiting for: a page of what sessions wait for
// (inout wait), each under what it waits for, so the one thing that holds the
// most up is at the top.

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// waitMark is the mark of a session that waits for something but not for A.
const waitMark = "◷"

// openWait is t's oldest wait that hasn't ended, and whether there is one.
func openWait(t protocol.TabInfo) (protocol.Wait, bool) {
	for _, w := range t.Waits {
		if !w.Ended {
			return w, true
		}
	}
	return protocol.Wait{}, false
}

// waitsNow reports whether t's turn is over and it waits for something, which
// its row then says in place of having finished.
func waitsNow(t protocol.TabInfo) bool {
	_, ok := openWait(t)
	return ok && t.NeedsYou == "" && t.Look == "" && (t.State == "done" || t.State == "")
}

// waitLines is what the Session block says of t's waits.
func waitLines(t protocol.TabInfo, now time.Time) []string {
	var out []string
	for _, w := range t.Waits {
		switch {
		case w.Held:
			out = append(out, "Over: "+cleanWhole(w.What)+" · held until you let them carry on")
		case !w.Ended:
			l := "Waiting for " + cleanWhole(w.What) + " · " + workingFor(now.Sub(time.Unix(w.Since, 0)))
			if !w.Time {
				l += ", until " + clockTime(w.Until, now)
			}
			out = append(out, l)
		}
	}
	return out
}

// whoRow is a line of the page: a session, a thing that isn't one (a branch, a
// time), or with neither a blank or a heading.
type whoRow struct {
	id    string // the session's tab
	wait  string // the wait it's here for, "" at the top of a tree
	tab   protocol.TabInfo
	thing string
	depth int
	frees int
	since int64
	path  string // the sessions above it, as one can be there twice
}

func (r whoRow) key() string { return r.path + "/" + r.id + "/" + r.wait }

// whoWaits is the page's rows. What holds others up starts a tree: those that
// need A first, then those that free the most.
func whoWaits(tabs []protocol.TabInfo) []whoRow {
	byID, byBranch := map[string]protocol.TabInfo{}, map[string]string{}
	for _, t := range tabs {
		byID[t.ID] = t
		if t.Branch != "" && t.FloatOf == "" && t.Kind != "shell" {
			key := t.ProjectID + "\x00" + t.Branch
			byBranch[key] = cmp.Or(byBranch[key], t.ID)
		}
	}
	type link struct {
		tab  string
		wait protocol.Wait
	}
	under := map[string][]link{} // by tab id, or "=" and the thing
	var tops []string
	waiting := map[string]bool{}
	for _, t := range tabs {
		for _, w := range t.Waits {
			if w.Ended {
				continue
			}
			on := w.On
			if on == "" && w.Branch != "" {
				on = byBranch[t.ProjectID+"\x00"+w.Branch]
			}
			if _, open := byID[on]; !open || on == t.ID {
				on = "=" + w.What
			}
			if len(under[on]) == 0 {
				tops = append(tops, on)
			}
			under[on] = append(under[on], link{t.ID, w})
			waiting[t.ID] = true
		}
	}
	// frees is every session under at, once each.
	var frees func(at string, seen map[string]bool)
	frees = func(at string, seen map[string]bool) {
		for _, l := range under[at] {
			if !seen[l.tab] {
				seen[l.tab] = true
				frees(l.tab, seen)
			}
		}
	}
	count := func(at string) int {
		seen := map[string]bool{at: true}
		frees(at, seen)
		return len(seen) - 1
	}
	starts := slices.DeleteFunc(slices.Clone(tops), func(at string) bool { return waiting[at] })
	slices.SortStableFunc(starts, func(a, b string) int {
		needs := func(at string) int {
			if t, ok := byID[at]; ok && t.NeedsAttention() {
				return 0
			}
			return 1
		}
		return cmp.Or(cmp.Compare(needs(a), needs(b)), cmp.Compare(count(b), count(a)))
	})
	var out []whoRow
	shown := map[string]bool{}
	var add func(at string, depth int, path []string)
	add = func(at string, depth int, path []string) {
		links := slices.Clone(under[at])
		slices.SortStableFunc(links, func(a, b link) int { return cmp.Compare(a.wait.Since, b.wait.Since) })
		for _, l := range links {
			if slices.Contains(path, l.tab) {
				continue // round in a circle, through a branch
			}
			shown[l.tab] = true
			thing := l.wait.What
			if at == "="+thing {
				thing = "" // it's the row above
			}
			out = append(out, whoRow{id: l.tab, wait: l.wait.ID, tab: byID[l.tab], depth: depth, since: l.wait.Since, thing: thing, frees: count(l.tab), path: strings.Join(path, "/")})
			add(l.tab, depth+1, append(slices.Clone(path), l.tab))
		}
	}
	tree := func(at string) {
		if len(out) > 0 {
			out = append(out, whoRow{})
		}
		r := whoRow{frees: count(at)}
		if t, ok := byID[at]; ok {
			r.id, r.tab = at, t
		} else {
			r.thing = strings.TrimPrefix(at, "=")
		}
		out = append(out, r)
		add(at, 1, []string{at})
	}
	for _, at := range starts {
		tree(at)
	}
	for _, at := range tops { // in a circle, so none of them starts it
		if waiting[at] && !shown[at] {
			tree(at)
		}
	}
	return out
}

// whoPage is the page in the float slot.
type whoPage struct {
	sel string // the row highlighted, by its key
	top int
}

// toggleWhoWaits opens the page, or closes it when it's up.
func (m *Model) toggleWhoWaits() tea.Cmd {
	if _, up := m.shell.float.(*whoPage); up {
		return m.CloseFloat()
	}
	return m.OpenFloat(&whoPage{})
}

// endWaits asks the server to end tab's waits, or only id. With none it says so.
func (m *Model) endWaits(tab, id string) tea.Cmd {
	t, _ := m.tabInfo(tab)
	if _, ok := openWait(t); !ok {
		m.notice = "That session isn't waiting for anything"
		return nil
	}
	m.notice = "Ended what " + cleanWhole(sessionName(m.projects, t)) + " was waiting for, and it's told"
	m.send(protocol.Message{Type: protocol.TypeEndWaits, Tab: tab, ID: id})
	return nil
}

func (p *whoPage) rows(m *Model) []whoRow { return whoWaits(m.allTabs) }

// at is the highlighted row among rows, the first session until another is
// picked, -1 with none.
func (p *whoPage) at(rows []whoRow) int {
	first := -1
	for i, r := range rows {
		if r.id == "" {
			continue
		}
		if r.key() == p.sel {
			return i
		}
		if first < 0 {
			first = i
		}
	}
	return first
}

func (p *whoPage) move(m *Model, by int) {
	rows := p.rows(m)
	at := p.at(rows)
	if at < 0 {
		return
	}
	step := 1
	if by < 0 {
		step, by = -1, -by
	}
	for i := at + step; i >= 0 && i < len(rows) && by > 0; i += step {
		if rows[i].id != "" {
			at = i
			by--
		}
	}
	p.sel = rows[at].key()
}

func (p *whoPage) Name() string                       { return "who-waits" }
func (p *whoPage) Dims() bool                         { return false }
func (p *whoPage) Rect(_ *Model, window, _ Rect) Rect { return pageRect(window) }
func (p *whoPage) Closed(*Model)                      {}
func (p *whoPage) Wheel(m *Model, delta int)          { p.move(m, delta) }
func (p *whoPage) room(m *Model) int                  { return max(m.slotRect(p).H-2-catchupTop, 1) }

func (p *whoPage) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if m.set.Vim {
		if arrow, ok := map[string]string{"j": "down", "k": "up"}[key]; ok {
			key = arrow
		}
	}
	rows := p.rows(m)
	at := p.at(rows)
	switch key {
	case "esc", "q":
		return true, m.CloseFloat()
	case "up":
		p.move(m, -1)
	case "down":
		p.move(m, 1)
	case "pgup":
		p.move(m, -10)
	case "pgdown":
		p.move(m, 10)
	case "enter":
		if at >= 0 {
			return true, m.openSession(rows[at].id)
		}
	case "x":
		if at >= 0 && rows[at].wait != "" {
			return true, m.endWaits(rows[at].id, rows[at].wait)
		}
	default:
		return false, nil
	}
	return true, nil
}

func (p *whoPage) Hints(m *Model) []Hint {
	rows := p.rows(m)
	at := p.at(rows)
	var ends []Hint
	if at >= 0 && rows[at].wait != "" { // the one waited for may not be waiting itself
		ends = []Hint{{Key: "x", Label: "end the wait", Press: "x"}}
	}
	return m.dropHints("open", at+1, ends...)
}

func (p *whoPage) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	if m.onPageClose(p, e.X, e.Y) {
		return m.CloseFloat()
	}
	rows := p.rows(m)
	i := p.top + e.Y - 1 - catchupTop
	if e.Y-1 >= catchupTop && e.Y < m.slotRect(p).H-1 && i >= 0 && i < len(rows) && rows[i].id != "" {
		return m.openSession(rows[i].id)
	}
	return nil
}

func (p *whoPage) View(m *Model, w, h int) string {
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	rows := p.rows(m)
	at, room, inner := p.at(rows), p.room(m), max(w-2, 1)
	if at >= 0 {
		p.top = max(min(p.top, at), at-room+1)
	}
	p.top = max(min(p.top, len(rows)-room), 0)
	headline := "No session is waiting for anything."
	if len(rows) > 0 {
		r := rows[0]
		what := cleanWhole(r.thing)
		if r.id != "" {
			what = cleanWhole(sessionName(m.projects, r.tab))
		}
		headline = what + " holds up " + plural(r.frees, "session") + "."
		if r.id == "" {
			waiting := map[string]bool{}
			for _, r := range rows {
				if r.wait != "" {
					waiting[r.id] = true
				}
			}
			headline = plural(len(waiting), "session") + " waiting."
		}
	}
	body := []string{" " + text.Bold(true).Render(ansi.Truncate(headline, inner-1, "…")), ""}
	for i, r := range rows[p.top:min(p.top+room, len(rows))] {
		if r.id == "" && r.thing == "" {
			body = append(body, "")
			continue
		}
		base := lipgloss.NewStyle()
		switch {
		case p.top+i == at:
			base = base.Background(m.theme.Selected)
		case r.id != "" && r.wait == "" && r.tab.NeedsAttention():
			base = base.Background(m.theme.Waits)
		}
		body = append(body, p.row(m, r, inner, base))
	}
	return m.frameBox("Global › What sessions are waiting for", pageCloseAt(w), w, h, strings.Join(body, "\n"), true)
}

// row is r drawn w cells wide on base.
func (p *whoPage) row(m *Model, r whoRow, w int, base lipgloss.Style) string {
	muted, text := base.Foreground(m.theme.Muted), base.Foreground(m.theme.Text)
	right := ""
	if r.frees > 0 {
		right = "frees " + strconv.Itoa(r.frees)
	}
	left, says := base.Render("  "), ""
	if r.depth > 0 {
		left += muted.Render(strings.Repeat("  ", r.depth-1) + "└ ")
	}
	switch {
	case r.id == "":
		left += text.Bold(true).Render(cleanWhole(r.thing))
	case r.wait == "":
		mark, _ := stateRight(r.tab, m.now())
		colour := m.theme.Working
		if says = waitingFor(r.tab); r.tab.NeedsAttention() {
			colour = m.theme.NeedsYou
		}
		left += base.Foreground(colour).Render(mark+" ") + text.Bold(true).Render(cleanWhole(sessionName(m.projects, r.tab)))
	default:
		left += muted.Render(waitMark+" ") + text.Render(cleanWhole(sessionName(m.projects, r.tab)))
		says = cleanWhole(r.thing)
		right = strings.TrimSpace(right + "  " + workingFor(m.now().Sub(time.Unix(r.since, 0))))
	}
	room := max(w-ansi.StringWidth(right)-2, 1)
	if says != "" {
		left += muted.Render("   " + says)
	}
	return fitStyled(ansi.Truncate(left, room, "…"), room, base) + base.Render(" ") + muted.Render(right) + base.Render(" ")
}

// waitedFor is how many sessions wait for t, or for its branch.
func (m *Model) waitedFor(t protocol.TabInfo) int {
	n := 0
	for _, o := range m.allTabs {
		if o.ID != t.ID && slices.ContainsFunc(o.Waits, func(w protocol.Wait) bool {
			return !w.Ended && (w.On == t.ID || w.On == "" && w.Branch != "" && w.Branch == t.Branch && o.ProjectID == t.ProjectID)
		}) {
			n++
		}
	}
	return n
}

// closeWaits is what closing t does to waits, its own and those for it.
func closeWaits(t protocol.TabInfo, waitedFor int) []string {
	var says []string
	if w, ok := openWait(t); ok {
		says = append(says, "It's waiting for "+cleanWhole(w.What)+".")
	}
	if waitedFor == 1 {
		says = append(says, "1 session is waiting for it.")
	} else if waitedFor > 1 {
		says = append(says, plural(waitedFor, "session")+" are waiting for it.")
	}
	return says
}
