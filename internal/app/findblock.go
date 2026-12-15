package app

// This file is search (/ in column 1 or 2): a block that takes the Projects
// block's place in column 1 while it's up, with what's typed on its first
// row and under it the projects, sessions, forum posts and lines of
// sessions' records that match. (search.go is copy mode's search, which is
// another thing.)

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/textbox"
)

// findGroup is one of the groups the results are listed in.
type findGroup int

const (
	findProjects findGroup = iota
	findSessions
	findForum
	findRecords
	findGroups // how many there are
)

// findHeadings are the groups' headings.
var findHeadings = [findGroups]string{"PROJECTS", "SESSIONS", "FORUM", "RECORDS"}

// findHit is one result: a project, a session (Tab), a forum post (Post,
// its id) or a line of a session's record (Tab). Its row reads Text, then
// what it belongs to (Of) after a dot: a project's name, or for a line of a
// record the session's key.
type findHit struct {
	Group              findGroup
	Project, Tab, Post string
	Text, Of           string
	score              int
}

// findBlock is search while it's up.
type findBlock struct {
	emptyBlock
	q     *textbox.Box
	asked string                 // the query the hits are for
	hits  []findHit              // group by group
	sel   int                    // the highlighted hit
	posts []protocol.ProjectPost // every forum post, newest first
	from  BlockID                // where focus was when / was pressed

	top int // the first line of the results shown
	// seen is the highlighted line when the results last scrolled to it,
	// and h how many lines showed then, as rowList has them.
	seen, h int
}

// searching is search while it's up, else nil.
func (m *Model) searching() *findBlock {
	b, _ := m.shell.col1.(*findBlock)
	return b
}

// openSearch puts search in column 1, with focus.
func (m *Model) openSearch() tea.Cmd {
	if m.searching() != nil || !m.focusable(BlockProjects) {
		return nil
	}
	b := &findBlock{q: textbox.New(textbox.Opts{SingleLine: true, Prompt: "/ "}), from: m.shell.focus}
	m.SetColumn1(b)
	m.Focus(BlockProjects)
	return nil
}

// closeSearch puts column 1 back, and focus where it was.
func (m *Model) closeSearch() tea.Cmd {
	b := m.searching()
	if b == nil {
		return nil
	}
	m.SetColumn1(nil)
	m.Focus(b.from)
	return nil
}

// ---- matching ----

// findHits is what q finds, by group: projects by name or ticket and
// sessions by name, key or role, matched as the palette does, best first;
// posts (newest first, as they come) and lines of sessions' records that
// have q in them in any case. Nothing for an empty q. Archived projects and
// what's in them are left out.
func (m *Model) findHits(q string, posts []protocol.ProjectPost) (out [findGroups][]findHit) {
	q = strings.TrimSpace(q)
	if q == "" {
		return out
	}
	low := strings.ToLower(q)
	has := func(text string) bool { return strings.Contains(strings.ToLower(text), low) }
	add := func(h findHit) { out[h.Group] = append(out[h.Group], h) }

	order := barorder.ProjectRows(m.projects)
	short := map[string]string{"": topLevelHeading}
	for _, id := range order {
		p := m.projects[slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == id })]
		short[id] = projectShort(p)
		if s := bestMatch(q, p.Name, p.Ticket); s >= 0 {
			add(findHit{Group: findProjects, Project: id, Text: projectTitle(p), score: s})
		}
	}
	// In column 1's order whichever project the window is in: the window
	// follows the highlight, and the rows mustn't move under it.
	for _, id := range append(order, "") {
		for _, r := range barorder.Rows(m.allTabs, m.projects, id) {
			t, ok := m.tabInfo(r.Tab)
			if !ok {
				continue
			}
			if s := bestMatch(q, t.Name, t.Title, t.Key, t.RoleLabel); s >= 0 {
				add(findHit{Group: findSessions, Project: id, Tab: t.ID, Text: keyAndTitle(t), Of: short[id], score: s})
			}
			of := t.Key
			if of == "" {
				of = cleanLine(t.Name)
			}
			for _, line := range recordLines(t.Record) {
				if has(line) {
					add(findHit{Group: findRecords, Project: id, Tab: t.ID, Text: line, Of: of})
				}
			}
		}
	}
	for _, p := range posts {
		of, live := short[p.Project]
		if !live || p.Project == "" {
			continue
		}
		key, _, _ := strings.Cut(p.Post.From, " ")
		if has(p.Post.Text) || has(key) {
			first, _, _ := strings.Cut(strings.TrimSpace(p.Post.Text), "\n")
			add(findHit{Group: findForum, Project: p.Project, Post: p.Post.ID, Text: claude.OneLineWhole(first), Of: of})
		}
	}
	for _, g := range []findGroup{findProjects, findSessions} {
		slices.SortStableFunc(out[g], func(a, b findHit) int { return b.score - a.score })
	}
	return out
}

// keyAndTitle is a session's key and what it's called ("2F1 Dashboard").
func keyAndTitle(t protocol.TabInfo) string {
	name := t.Title
	if name == "" {
		name = t.Name
	}
	name = cleanLine(name)
	if t.Key != "" && !strings.Contains(name, t.Key) {
		name = t.Key + " " + name
	}
	return name
}

// recordLines is each line of what a session has said about its work, the
// steps of its plan last, a line it says twice once.
func recordLines(r *protocol.SessionRecord) []string {
	if r == nil {
		return nil
	}
	texts := []string{r.Title, r.Summary, r.Now}
	for _, s := range r.Plan {
		texts = append(texts, s.Text)
	}
	var out []string
	for _, l := range strings.Split(strings.Join(texts, "\n"), "\n") {
		if l = claude.OneLineWhole(l); l != "" && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// search finds what's typed again.
func (b *findBlock) search(m *Model) {
	b.asked = strings.TrimSpace(b.q.Value())
	groups := m.findHits(b.asked, b.posts)
	b.hits = slices.Concat(groups[:]...)
	b.sel = max(min(b.sel, len(b.hits)-1), 0)
}

// typed searches again when the query has changed, with the highlight on
// the first hit.
func (b *findBlock) typed(m *Model) tea.Cmd {
	if strings.TrimSpace(b.q.Value()) == b.asked {
		return nil
	}
	b.sel, b.top = 0, 0
	b.search(m)
	return nil
}

// hit is the highlighted hit, if there is one.
func (b *findBlock) hit() (findHit, bool) {
	if b.sel >= len(b.hits) {
		return findHit{}, false
	}
	return b.hits[b.sel], true
}

// ---- keys ----

// Key takes every key: the query has the ones that type or edit, and
// search the ones that move and go.
func (b *findBlock) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "enter":
		return b.Do(m, keys.ListOpen, 1)
	case "esc":
		return b.Do(m, keys.ListBack, 1)
	case "tab":
		return b.Do(m, keys.NextLink, 1)
	case "shift+tab":
		return b.Do(m, keys.PrevLink, 1)
	case "down", "ctrl+j", "ctrl+n":
		return true, b.move(m, b.sel+1)
	case "up", "ctrl+k", "ctrl+p":
		return true, b.move(m, b.sel-1)
	}
	_, cmd := b.q.Update(k)
	return true, tea.Batch(cmd, b.typed(m))
}

// Do is the bottom bar's buttons, and the keys they stand for.
func (b *findBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) {
	switch a {
	case keys.ListBack:
		return true, m.closeSearch()
	case keys.NextLink:
		return true, b.nextGroup(m, 1)
	case keys.PrevLink:
		return true, b.nextGroup(m, -1)
	}
	return true, nil
}

// Paste puts text in the query.
func (b *findBlock) Paste(m *Model, text string) bool {
	b.q.Update(tea.PasteMsg{Content: text})
	b.typed(m)
	return true
}

// move puts the highlight on hit i, stopping at the ends.
func (b *findBlock) move(m *Model, i int) tea.Cmd {
	b.sel = max(min(i, len(b.hits)-1), 0)
	return nil
}

// nextGroup moves to the first hit of the next (or previous) group that has
// any, going round.
func (b *findBlock) nextGroup(m *Model, step findGroup) tea.Cmd {
	h, ok := b.hit()
	if !ok {
		return nil
	}
	for g := h.Group; ; {
		g = (g + step + findGroups) % findGroups
		if i := slices.IndexFunc(b.hits, func(h findHit) bool { return h.Group == g }); i >= 0 {
			return b.move(m, i)
		}
	}
}

// Hints are the bottom bar's buttons.
func (*findBlock) Hints(m *Model) []Hint {
	return []Hint{
		{Key: "⏎", Label: "go", Action: keys.ListOpen}, {Key: "tab", Label: "next group", Action: keys.NextLink},
		{Key: "esc", Label: "clear", Action: keys.ListBack},
	}
}

// ---- drawing ----

func (*findBlock) Title(m *Model) (left, right string) { return "SEARCH", "" }

// Rows is 0: search takes what Everything and the foot leave.
func (*findBlock) Rows(m *Model, w, avail int) int { return 0 }

// findLine is a line of the results: a hit, or text that isn't one to land
// on (a heading, "no matches", or how many more a group has).
type findLine struct {
	text string
	hit  int // the hit; for "+ n more" the first one not shown; -1 for neither
}

// lines is the results as drawn in h rows: each group's hits under its
// heading, nothing at all before there's a query. When they don't all fit,
// each group but the highlighted one is cut to its share of the rows, so
// every group is in sight however many posts match.
func (b *findBlock) lines(h int) []findLine {
	if b.asked == "" {
		return nil
	}
	var groups [findGroups][]findLine
	for i, hit := range b.hits {
		groups[hit.Group] = append(groups[hit.Group], findLine{hit: i})
	}
	all := int(findGroups)
	for _, g := range groups {
		all += max(len(g), 1)
	}
	share := max((h-int(findGroups))/int(findGroups), 2)
	on, _ := b.hit()
	var out []findLine
	for g, rows := range groups {
		out = append(out, findLine{text: findHeadings[g], hit: -1})
		switch {
		case len(rows) == 0:
			rows = []findLine{{text: "no matches", hit: -1}}
		case all > h && findGroup(g) != on.Group && len(rows) > share:
			more := len(rows) - (share - 1)
			rows = append(rows[:share-1:share-1], findLine{text: "+ " + strconv.Itoa(more) + " more", hit: rows[share-1].hit})
		}
		out = append(out, rows...)
	}
	return out
}

// View is the query, then the results scrolled to keep the highlighted one
// in sight when it has moved, its group's heading with the first of them.
func (b *findBlock) View(m *Model, w, h int, focused bool) string {
	if h <= 0 || w <= 1 {
		return ""
	}
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	out := []string{fit(" "+text.Render(b.q.View(w-1)), w)}
	h--
	lines := b.lines(h)
	at := slices.IndexFunc(lines, func(l findLine) bool { return l.text == "" && l.hit == b.sel })
	if at >= 0 && (at != b.seen || h != b.h) {
		first := at
		if lines[at-1].text != "" { // there's always its heading above the first
			first--
		}
		b.top = min(b.top, first)
		b.top = max(b.top, at-h+1)
	}
	b.seen, b.h = at, h
	b.top = max(min(b.top, len(lines)-h), 0)
	for _, l := range lines[b.top:min(b.top+h, len(lines))] {
		row := col1Line{name: seg{text: l.text, fg: m.theme.Muted}}
		if l.text == "" {
			row = b.row(m, b.hits[l.hit], w)
			row.selected = focused && l.hit == b.sel
		}
		out = append(out, row.draw(m, w))
	}
	return strings.Join(out, "\n")
}

// row is hit h's row, w cells wide. What it belongs to gives way first,
// down to a few letters, then the text, each ending … where it's cut; the
// state at the right always shows.
func (b *findBlock) row(m *Model, h findHit, w int) col1Line {
	const least = 8
	l := col1Line{name: seg{text: h.Text, fg: m.theme.Text}}
	mark, style := "", lipgloss.NewStyle()
	switch h.Group {
	case findProjects:
		if i := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return p.ID == h.Project }); i >= 0 {
			mark, style = m.projectMark(m.projects[i])
		}
	case findSessions:
		if t, ok := m.tabInfo(h.Tab); ok {
			mark, style = m.stateMark(t, m.now())
		}
	}
	room := w - 1 // the mark of an open row
	if mark != "" {
		l.right = []seg{{text: mark, fg: style.GetForeground()}}
		room -= segsWidth(l.right) + 1
	}
	if h.Of != "" {
		of := max(room-segsWidth([]seg{l.name})-3, least)
		l.tail = []seg{{text: " · " + ansi.Truncate(h.Of, of, "…"), fg: m.theme.Text}}
	}
	return l
}
