package app

// This file is the Changes page: the edits a project's Claude sessions have
// made, grouped by session, each opening to its patch, then what its
// checkouts have changed that no session recorded. It reads transcripts and
// git's status, and writes nothing.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/activity"
	"github.com/AaronMachin/inout/internal/keys"
)

const (
	// splitFrom is the narrowest page that shows a patch in two columns.
	splitFrom = 90
	// maxUnrecorded is the most lines of git's status listed.
	maxUnrecorded = 200
)

// gitWait is how long git may take over the status of the page's checkouts.
// The page shows the edits meanwhile. A test gives it less.
var gitWait = 30 * time.Second

// changeEntry is one recorded edit.
type changeEntry struct {
	activity.Event
	session, tab, who, branch string
	short                     string // Path from the checkout it's in
}

// editKey says which edit an event is, the same from the timeline's shorter
// excerpts as from the page's.
func editKey(e activity.Event) string {
	return fmt.Sprint(e.At.UnixNano(), "|", e.Path, "|", e.After[:min(len(e.After), 64)])
}

// changesState is what a project's page keeps while the window lives.
type changesState struct {
	query, open, pick string
	split             bool
}

// changesFloat is the page in the float slot.
type changesFloat struct {
	project     string
	from        *catchupBehind // where esc goes back to, nil for what's under it
	cancel      context.CancelFunc
	busy        bool
	unavailable bool
	status      string
	entries     []changeEntry
	recorded    map[string]bool // the files entries are of
	git         gitAnswer
	filter      *Input
	top         int
	moved       bool // the highlight moved, so it has to be in view
}

type changesLoaded struct {
	f           *changesFloat
	ctx         context.Context
	entries     []changeEntry
	recorded    map[string]bool
	status      string
	unavailable bool
}

func (msg changesLoaded) apply() {
	if msg.ctx.Err() != nil {
		return
	}
	f := msg.f
	f.busy, f.unavailable, f.status, f.entries = false, msg.unavailable, msg.status, msg.entries
	f.recorded = msg.recorded
	f.moved = true
}

// gitFile is a file git says has changed: its code, its path, its path from
// its checkout, and the checkout's name.
type gitFile struct{ code, path, short, in string }

// gitAnswer is what git says of the page's checkouts.
type gitAnswer struct {
	asking bool
	files  []gitFile
	failed []string // the checkouts it didn't answer for
	home   bool     // one is the home folder, asked for tracked files alone
}

// changesGit is git's answer, which comes after the page has its edits, or
// before.
type changesGit struct {
	f      *changesFloat
	ctx    context.Context
	answer gitAnswer
}

func (msg changesGit) apply() {
	if msg.ctx.Err() == nil {
		msg.f.git = msg.answer
	}
}

// openChanges shows the Changes page of project, in place of any float or
// page: stacked on a float, the session it hides would still seem to show.
func (m *Model) openChanges(project string) tea.Cmd {
	f := &changesFloat{project: project}
	return tea.Batch(m.OpenFloat(f), f.load(m))
}

// goToChanges goes to project and shows its Changes page, so column 2 marks
// that project's row. A already there stays on the session they're on.
func (m *Model) goToChanges(project string) tea.Cmd {
	cmd := m.openChanges(project)
	if project != m.viewed() || m.shell.scope != ScopeProject {
		m.beneath(func() { cmd = tea.Batch(cmd, m.toProject(project)) })
	}
	return cmd
}

// catchupBehind is Catch me up as Changes was opened from it: the page, and the
// tab and scope under it.
type catchupBehind struct {
	page  *catchupPage
	tab   string
	scope Scope
}

// back puts the page back up, over the tab it was over.
func (c *catchupBehind) back(m *Model) {
	m.swapFloat(c.page)
	if c.tab == "" || c.tab == m.focused || !m.isTab(c.tab) {
		return
	}
	m.beneath(func() {
		m.shell.scope = c.scope
		m.goToTab(c.tab)
		m.refocus()
		m.selectionMoved()
	})
}

// state is what the page keeps for its project.
func (f *changesFloat) state(m *Model) *changesState {
	if m.changes == nil {
		m.changes = map[string]*changesState{}
	}
	if m.changes[f.project] == nil {
		m.changes[f.project] = &changesState{}
	}
	return m.changes[f.project]
}

// load reads what the page shows, from what the window has now.
func (f *changesFloat) load(m *Model) tea.Cmd {
	edits, git := f.reads(m)
	return tea.Batch(edits, git)
}

// reads is the page's two reads, each shown as it comes: the transcripts of
// the project's open sessions, and git's status of their checkouts.
func (f *changesFloat) reads(m *Model) (edits, git tea.Cmd) {
	if f.cancel != nil {
		f.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel, f.busy = cancel, true
	var sources []changeEntry
	var dirs []string
	seen := map[string]bool{}
	for _, t := range m.allTabs {
		if t.ProjectID != f.project {
			continue
		}
		dir := t.Cwd
		if dir == "" {
			dir = t.Repo
		}
		if dir != "" && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
		if t.ClaudeSession != "" && !seen[t.ClaudeSession] {
			seen[t.ClaudeSession] = true
			sources = append(sources, changeEntry{session: t.ClaudeSession, tab: t.ID,
				who: cleanWhole(sessionName(m.projects, t)), branch: cleanWhole(t.Branch)})
		}
	}
	home := m.home
	f.git = gitAnswer{asking: len(dirs) > 0}
	git = func() tea.Msg {
		m.gits.Add(1)
		defer m.gits.Add(-1)
		return changesGit{f, ctx, askGit(ctx, checkouts(dirs), home)}
	}
	edits = func() tea.Msg {
		msg := changesLoaded{f: f, ctx: ctx, recorded: map[string]bool{}}
		partial, missing := false, 0
		for _, s := range sources {
			if ctx.Err() != nil {
				return nil
			}
			if home == "" {
				missing++
				continue
			}
			result, err := activity.ReadEdits(ctx, filepath.Join(home, ".claude", "projects"), s.session)
			if err != nil {
				missing++
				continue
			}
			partial = partial || result.Partial
			for _, e := range result.Events {
				entry := s
				entry.Event = e
				msg.entries = append(msg.entries, entry)
			}
		}
		slices.SortStableFunc(msg.entries, func(a, b changeEntry) int { return b.At.Compare(a.At) })
		roots := checkouts(dirs)
		// An entry's path is drawn from the checkout it's in.
		for i := range msg.entries {
			e := &msg.entries[i]
			e.short = e.Path
			msg.recorded[realPath(e.Path)] = true
			for _, root := range roots {
				if rel, ok := relTo(e.Path, root); ok {
					e.short = rel
					break
				} else if rel, ok := relTo(realPath(e.Path), root); ok {
					e.short = rel
					break
				}
			}
		}
		msg.status = "Claude sessions in open tabs"
		if partial {
			msg.status += " · partial history"
		}
		switch {
		case len(sources) == 0:
			msg.unavailable, msg.status = true, "No Claude session connected"
		case missing == len(sources):
			msg.unavailable, msg.status = true, "Local transcript unavailable · r to retry"
		case missing > 0:
			msg.status += fmt.Sprintf(" · %d unavailable", missing)
		}
		return msg
	}
	return edits, git
}

// Left is called once the window's program has ended. The git a Changes page
// has running would go on after it, so this stops it and waits a moment for it
// to go.
func (m *Model) Left() {
	for _, f := range append([]Float{m.shell.float}, m.shell.under...) {
		if c, ok := f.(*changesFloat); ok {
			c.Closed(m)
		}
	}
	for end := time.Now().Add(time.Second); m.gits.Load() > 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
}

// relTo is path from root, when it's inside it.
func relTo(path, root string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsAbs(path) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path, false
	}
	return rel, true
}

// realPath is path with its links followed, or as it is when it's gone.
func realPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// checkouts is the checkouts dirs are in, found without git, which can be
// slow to answer.
func checkouts(dirs []string) (roots []string) {
	for _, dir := range dirs {
		for at := realPath(dir); ; at = filepath.Dir(at) {
			if _, err := os.Stat(filepath.Join(at, ".git")); err == nil {
				if !slices.Contains(roots, at) {
					roots = append(roots, at)
				}
				break
			}
			if at == filepath.Dir(at) {
				break
			}
		}
	}
	return roots
}

// askGit is git's status of the checkouts at roots, one at a time. In the
// home folder it's of tracked files alone: looking for others reads all of it,
// which takes a minute.
func askGit(ctx context.Context, roots []string, home string) (a gitAnswer) {
	ctx, cancel := context.WithTimeout(ctx, gitWait)
	defer cancel()
	for _, root := range roots {
		untracked := "--untracked-files=all"
		if home != "" && root == realPath(home) {
			untracked, a.home = "--untracked-files=no", true
		}
		cmd := exec.CommandContext(ctx, "git", "-C", root, "--no-optional-locks", "status", "--porcelain", "-z", untracked)
		cmd.WaitDelay = time.Second // a program git started may keep its output open
		out, err := cmd.Output()
		if err != nil {
			a.failed = append(a.failed, cleanWhole(filepath.Base(root)))
			continue
		}
		fields := strings.Split(string(out), "\x00")
		for i := 0; i < len(fields); i++ {
			if len(fields[i]) < 4 {
				continue
			}
			code, path := fields[i][:2], fields[i][3:]
			if strings.ContainsAny(code, "RC") {
				i++ // the name it had follows
			}
			a.files = append(a.files, gitFile{strings.TrimSpace(code), filepath.Join(root, path), path, cleanWhole(filepath.Base(root))})
		}
	}
	return a
}

// unrecorded is git's part of the page: the changed files no edit is of, and
// what git hasn't said.
func (f *changesFloat) unrecorded() (files, notes []string) {
	several := slices.ContainsFunc(f.git.files, func(g gitFile) bool { return g.in != f.git.files[0].in })
	for _, g := range f.git.files {
		if f.recorded[g.path] || len(files) == maxUnrecorded {
			continue
		}
		line := fmt.Sprintf("%2s %s", g.code, cleanWhole(g.short))
		if several {
			line += " · " + g.in
		}
		files = append(files, line)
	}
	if f.git.asking {
		notes = append(notes, "Asking git…")
	}
	if len(f.git.failed) > 0 {
		notes = append(notes, "git didn't answer for "+strings.Join(f.git.failed, ", ")+" · r to retry")
	}
	if f.git.home {
		notes = append(notes, "New files in the home folder aren't listed")
	}
	return files, notes
}

// shown is the entries the filter leaves, a session's together, the session
// with the newest edit first.
func (f *changesFloat) shown(m *Model) []changeEntry {
	q := f.state(m).query
	if f.filter != nil {
		q = f.filter.Value()
	}
	q = strings.ToLower(strings.TrimSpace(q))
	var order []string
	bySession := map[string][]changeEntry{}
	for _, e := range f.entries {
		if !strings.Contains(strings.ToLower(e.short+" "+e.who+" "+e.branch), q) {
			continue
		}
		if bySession[e.session] == nil {
			order = append(order, e.session)
		}
		bySession[e.session] = append(bySession[e.session], e)
	}
	var out []changeEntry
	for _, s := range order {
		out = append(out, bySession[s]...)
	}
	return out
}

// picked is the highlighted entry's place in shown.
func (f *changesFloat) picked(m *Model, shown []changeEntry) int {
	s := f.state(m)
	at := slices.IndexFunc(shown, func(e changeEntry) bool { return editKey(e.Event) == s.pick })
	if at < 0 && len(shown) > 0 {
		at, s.pick = 0, editKey(shown[0].Event)
	}
	return at
}

// changeLine is a line of the list: of entry, -1 for none, its first one
// head.
type changeLine struct {
	text  string
	entry int
	head  bool
}

// list is every line of the page under its first, w cells wide.
func (f *changesFloat) list(m *Model, w int) []changeLine {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	bold := lipgloss.NewStyle().Foreground(m.theme.Text).Bold(true)
	s := f.state(m)
	shown := f.shown(m)
	at := f.picked(m, shown)
	var out []changeLine
	plain := func(text string) { out = append(out, changeLine{text: text, entry: -1}) }
	session := ""
	for i, e := range shown {
		if e.session != session {
			session = e.session
			name := e.who
			if e.branch != "" {
				name += " · " + e.branch
			}
			stamp := ""
			if !e.At.IsZero() {
				stamp = e.At.Local().Format("15:04")
				if y, mo, d := e.At.Local().Date(); fmt.Sprint(y, mo, d) != fmt.Sprint(m.now().Date()) {
					stamp = e.At.Local().Format("2 Jan 15:04")
				}
			}
			name = ansi.Truncate(name, max(w-len(stamp)-3, 1), "…")
			plain(" " + bold.Render(name) + strings.Repeat(" ", max(w-ansi.StringWidth(name)-len(stamp)-2, 1)) + muted.Render(stamp))
		}
		p := patchOf(e.Before, e.After)
		open := s.open == editKey(e.Event)
		mark := "▸"
		if open {
			mark = "▾"
		}
		plus := "+" + strconv.Itoa(len(p.added))
		if e.Clipped {
			plus += "…"
		}
		counts := plus + " −" + strconv.Itoa(len(p.removed))
		note := ""
		if e.Written {
			counts, note = plus, "written"
		}
		if e.Sub {
			note = strings.TrimPrefix(note+" · subagent", " · ")
		}
		if note != "" {
			note += "   "
		}
		path := ansi.Truncate(e.short, max(w-ansi.StringWidth(note+counts)-7, 8), "…")
		gap := strings.Repeat(" ", max(w-5-ansi.StringWidth(path)-ansi.StringWidth(note+counts), 1))
		base, text := lipgloss.NewStyle(), lipgloss.NewStyle().Foreground(m.theme.Text)
		if i == at {
			base, text = base.Background(m.theme.Selected), text.Background(m.theme.Selected).Bold(true)
		}
		out = append(out, changeLine{entry: i, head: true,
			text: base.Render("  ") + text.Render(mark+" "+path+gap) + muted.Background(base.GetBackground()).Render(note+counts) + base.Render(" ")})
		if open {
			if e.Written {
				out = append(out, changeLine{text: "  " + muted.Render("written · previous content unknown"), entry: i})
			}
			for _, l := range p.lines(m, w, s.split && w+2 >= splitFrom) {
				out = append(out, changeLine{text: l, entry: i})
			}
		}
	}
	if len(shown) == 0 && !f.unavailable {
		empty := "No successful edits recorded"
		if len(f.entries) > 0 {
			empty = "No matches · / to change the filter"
		}
		plain("")
		plain("  " + muted.Render(empty))
	}
	if files, notes := f.unrecorded(); len(files)+len(notes) > 0 {
		plain("")
		plain(" " + muted.Bold(true).Render("CHANGED IN THE CHECKOUT, NOT RECORDED"))
		for _, l := range files {
			plain("  " + lipgloss.NewStyle().Foreground(m.theme.Text).Render(l))
		}
		for _, l := range notes {
			plain("  " + muted.Render(l))
		}
	}
	return out
}

// size is the width inside the page's border and the lines its list has.
func (f *changesFloat) size(m *Model) (w, page int) {
	r := m.slotRect(f)
	return max(r.W-2, 1), max(r.H-3, 1)
}

func (f *changesFloat) Name() string { return string(keys.Changes) }
func (f *changesFloat) Dims() bool   { return false }

// Rect is the panel sessions are in, frame and all, with the columns and the
// bottom bar left showing. A column that has slid out stays over the panel, so
// the page starts where it ends.
func (f *changesFloat) Rect(m *Model, _, _ Rect) Rect {
	sh := m.shellLayout()
	p, col := sh.Term, overRect(sh)
	x := max(p.X, col.X+col.W)
	return Rect{X: x, Y: p.Y, W: p.X + p.W - x, H: p.H}
}

func (f *changesFloat) Closed(*Model) {
	if f.cancel != nil {
		f.cancel()
	}
}

func (f *changesFloat) Hints(m *Model) []Hint {
	if f.filter != nil {
		return []Hint{{Key: "⏎", Label: "apply", Press: "enter"}, {Key: "esc", Label: "cancel", Press: "esc"}}
	}
	hints := []Hint{{Key: "⏎", Label: "expand", Press: "enter"}}
	if w, _ := f.size(m); w+2 >= splitFrom {
		label := "split"
		if f.state(m).split {
			label = "unified"
		}
		hints = append(hints, Hint{Key: "s", Label: label, Press: "s"})
	}
	return append(hints, Hint{Key: "/", Label: "filter", Press: "/"}, Hint{Key: "t", Label: "timeline", Press: "t"},
		Hint{Key: "o", Label: "session", Press: "o"}, Hint{Key: "r", Label: "refresh", Press: "r"}, Hint{Key: "esc", Label: "close", Press: "esc"})
}

// step moves the highlight n entries, or, with one too tall to see, scrolls
// through its patch first.
func (f *changesFloat) step(m *Model, n int) {
	w, page := f.size(m)
	lines := f.list(m, w)
	shown := f.shown(m)
	at := f.picked(m, shown)
	if at < 0 {
		f.top += n
		return
	}
	first := slices.IndexFunc(lines, func(l changeLine) bool { return l.entry == at })
	last := first
	for last+1 < len(lines) && lines[last+1].entry == at {
		last++
	}
	switch {
	case n > 0 && last >= f.top+page && last-first >= page/2:
		f.top += n
		return
	case n < 0 && first < f.top:
		f.top = max(f.top+n, first)
		return
	}
	to := max(min(at+n, len(shown)-1), 0)
	if to == at && n > 0 {
		f.top += n // on past the last edit to what follows
		return
	}
	if to == at && n < 0 {
		f.top = max(f.top+n, 0)
		return
	}
	f.state(m).pick, f.moved = editKey(shown[to].Event), true
}

// toggle opens or folds the highlighted edit's patch.
func (f *changesFloat) toggle(m *Model) {
	s := f.state(m)
	if f.picked(m, f.shown(m)) < 0 {
		return
	}
	if s.open == s.pick {
		s.open = ""
	} else {
		s.open = s.pick
	}
	f.moved = true
}

func (f *changesFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	s := f.state(m)
	// Next and previous leave the page whatever is being done on it.
	if a, ok := m.keymap.Direct(key); ok && (a == keys.NextTab || a == keys.PrevTab) {
		return false, nil
	}
	if f.filter != nil {
		switch f.filter.Feed(key, k.Text) {
		case Accepted:
			s.query = f.filter.Value()
			f.filter = nil
		case Cancelled:
			f.filter = nil
		}
		f.top, f.moved = 0, true
		return true, nil
	}
	shown := f.shown(m)
	at := f.picked(m, shown)
	switch key {
	case "esc", "q":
		if f.from != nil {
			f.from.back(m)
			return true, nil
		}
		return true, m.CloseFloat()
	case "enter":
		f.toggle(m)
		return true, nil
	case "/":
		f.filter = NewInput(s.query, false)
		return true, nil
	case "r":
		return true, f.load(m)
	case "s":
		if w, _ := f.size(m); w+2 >= splitFrom {
			s.split = !s.split
		}
		return true, nil
	case "t":
		if at >= 0 {
			return true, m.openTimeline(shown[at].tab)
		}
		return true, nil
	case "o":
		if at >= 0 {
			return true, m.openSession(shown[at].tab)
		}
		return true, nil
	}
	move, n, ok := m.nav.Feed(key)
	if !ok {
		return m.nav.Pending(), nil
	}
	w, page := f.size(m)
	switch move {
	case keys.Down:
		f.step(m, n)
	case keys.Up:
		f.step(m, -n)
	case keys.HalfPageDown:
		f.Wheel(m, n*max(page/2, 1))
	case keys.HalfPageUp:
		f.Wheel(m, -n*max(page/2, 1))
	case keys.Top:
		if len(shown) > 0 {
			s.pick = editKey(shown[0].Event)
		}
		f.top = 0
	case keys.Bottom:
		if len(shown) > 0 {
			s.pick = editKey(shown[len(shown)-1].Event)
		}
		f.top = len(f.list(m, w)) // git's part is after the last edit
	default:
		return false, nil
	}
	return true, nil
}

func (f *changesFloat) Paste(m *Model, text string) bool {
	if f.filter != nil {
		f.filter.Insert(cleanWhole(text))
		f.top, f.moved = 0, true
	}
	return true
}

func (f *changesFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft || f.busy {
		return nil
	}
	if e.Y == 1 {
		if f.filter == nil {
			f.filter = NewInput(f.state(m).query, false)
		}
		return nil
	}
	w, page := f.size(m)
	lines := f.list(m, w)
	i := f.top + e.Y - 2
	if e.Y < 2 || e.Y-2 >= page || i >= len(lines) || !lines[i].head {
		return nil
	}
	if f.filter != nil {
		f.state(m).query = f.filter.Value()
		f.filter = nil
	}
	f.state(m).pick = editKey(f.shown(m)[lines[i].entry].Event)
	f.toggle(m)
	return nil
}

func (f *changesFloat) Wheel(_ *Model, delta int) { f.top, f.moved = max(f.top+delta, 0), false }

func (f *changesFloat) View(m *Model, w, h int) string {
	if w < 3 || h < 4 {
		return boxed("", w, h)
	}
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	accent := lipgloss.NewStyle().Foreground(m.theme.Accent).Bold(true)
	inner, page := w-2, max(h-3, 1)
	s := f.state(m)
	title := "Changes · " + cleanWhole(m.projectName(f.project))
	if f.busy {
		return m.frameBox(title, "", w, h, " "+muted.Render("Reading local transcripts…"), true)
	}
	count := " " + plural(len(f.shown(m)), "edit") + " "
	status := f.status
	if len(f.git.failed) > 0 {
		status = "git didn't answer · " + status // its own line is below the edits
	}
	head := muted.Render(" / Filter by file, session or branch  ·  " + status)
	if s.query != "" {
		head = accent.Render(" / "+cleanWhole(s.query)) + muted.Render("  ·  "+status)
	}
	if f.filter != nil {
		r, p := []rune(f.filter.Value()), f.filter.Cursor()
		head = accent.Render(" / " + string(r[:p]) + "▏" + string(r[p:]))
	}
	body := []string{fitStyled(head, max(inner-ansi.StringWidth(count), 0), lipgloss.NewStyle()) + muted.Render(count)}
	lines := f.list(m, inner)
	if f.moved {
		at := f.picked(m, f.shown(m))
		if first := slices.IndexFunc(lines, func(l changeLine) bool { return l.head && l.entry == at }); first >= 0 {
			// The session's heading comes with its first edit, and as much of
			// an open patch as fits.
			last := first
			for last+1 < len(lines) && lines[last+1].entry == at {
				last++
			}
			up := first
			if up > 0 && lines[up-1].entry < 0 {
				up--
			}
			f.top = min(max(f.top, last-page+1), up)
		}
		f.moved = false
	}
	f.top = max(min(f.top, len(lines)-page), 0)
	for _, l := range lines[f.top:min(f.top+page, len(lines))] {
		body = append(body, l.text)
	}
	return m.frameBox(title, "", w, h, strings.Join(body, "\n"), true)
}
