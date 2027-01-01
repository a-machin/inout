package app

// This file is the Changes page: the edits a project's Claude sessions have
// made, grouped by session, each opening to its patch, then what its
// checkouts have changed that no session recorded. It reads transcripts and
// git's status, and writes nothing.

import (
	"context"
	"errors"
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
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/timetext"
)

const (
	// splitFrom is the narrowest page that shows a patch in two columns.
	splitFrom = 90
	// maxUnrecorded is the most lines of git's status listed.
	maxUnrecorded = 200
)

// gitWait is how long git may take over the status of a checkout.
// The page shows the edits meanwhile. A test gives it less.
var gitWait = 30 * time.Second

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
	about       string // the session it was opened for, "" for none
	first       string // the session listed first, "" for none
	sources     []*changeSource
	read        int  // how many of sources have been read
	reading     bool // the rest are still being
	others      bool // the project has sessions with another agent
	unavailable bool
	status      string
	listed      shownList
	recorded    map[string]bool // the files the edits are of, once all are read
	git         gitAnswer
	unrecorded  []string // git's files no edit is of, as they're listed
	filter      *Input
	top         int
	moved       bool // the highlight moved, so it has to be in view
	wheeled     bool // the user scrolled, so an edit that comes doesn't move the page to it
}

// shownList is the edits listed for a search, kept from one drawing to the
// next until the edits change.
type shownList struct {
	is    bool
	query string
	edits []shownEdit
}

// anyEdits is whether there's an edit to list, whatever the search.
func (f *changesFloat) anyEdits() bool {
	return slices.ContainsFunc(f.sources, func(s *changeSource) bool { return s.edits != nil && len(s.edits.entries) > 0 })
}

// busy is whether there's nothing to show yet.
func (f *changesFloat) busy() bool { return f.reading && !f.anyEdits() }

// gitFile is a file git says has changed: its code, its path, its path from
// its checkout, and the checkout.
type gitFile struct{ code, path, short, root string }

// gitAnswer is what git says of the page's checkouts.
type gitAnswer struct {
	asking bool
	files  []gitFile
	failed []string // the checkouts it didn't answer for
	home   bool     // files has the home folder's, its tracked files alone
}

// changesGit is git's answer for one checkout, before the page has its edits
// or after, and what asks about the next.
type changesGit struct {
	f      *changesFloat
	ctx    context.Context
	answer gitAnswer
	next   tea.Cmd
}

func (msg changesGit) apply() tea.Cmd {
	if msg.ctx.Err() != nil {
		return nil
	}
	g, a := &msg.f.git, msg.answer
	g.asking, g.home = msg.next != nil, g.home || a.home
	g.files, g.failed = append(g.files, a.files...), append(g.failed, a.failed...)
	msg.f.settle()
	return msg.next
}

// settle works out git's part of the list from the edits and git's files. Until
// every session is read it's empty: a file could be one a session changed.
func (f *changesFloat) settle() {
	f.unrecorded = nil
	if f.reading {
		return
	}
	var files []gitFile
	names := map[string]map[string]bool{} // the checkouts by folder name
	for _, g := range f.git.files {
		if f.recorded[g.path] {
			continue
		}
		if len(files) == maxUnrecorded {
			break
		}
		files = append(files, g)
		base := filepath.Base(g.root)
		if names[base] == nil {
			names[base] = map[string]bool{}
		}
		names[base][g.root] = true
	}
	for _, g := range files {
		line := fmt.Sprintf("%2s %s", g.code, cleanWhole(g.short))
		base := filepath.Base(g.root)
		switch {
		case len(names[base]) > 1:
			line += " · " + cleanWhole(filepath.Join(filepath.Base(filepath.Dir(g.root)), base))
		case len(names) > 1:
			line += " · " + cleanWhole(base)
		}
		f.unrecorded = append(f.unrecorded, line)
	}
}

// openChanges shows the Changes page of project, in place of any float or
// page: stacked on a float, the session it hides would still seem to show.
func (m *Model) openChanges(project string) tea.Cmd {
	f := &changesFloat{project: project}
	return tea.Batch(m.OpenFloat(f), f.load(m))
}

// goToChanges goes to project and shows its Changes page, so column 2 lists
// that project. A already there stays on the session they're on. session is the one it's
// opened for, listed first, "" for the one they're on.
func (m *Model) goToChanges(project, session string) tea.Cmd {
	f := &changesFloat{project: project, about: session}
	cmd := m.OpenFloat(f)
	if project != m.viewed() || m.shell.scope != ScopeProject {
		m.beneath(func() { cmd = tea.Batch(cmd, m.toProject(project)) })
	}
	if m.shell.float != Float(f) {
		return cmd
	}
	return tea.Batch(cmd, f.load(m)) // after the move, which says what session they're on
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
	f.cancel, f.unavailable, f.others = cancel, false, false
	f.wheeled = f.wheeled && f.reading // r part way through leaves them where they are
	var sources []*changeSource
	var dirs []string
	seen := map[string]bool{}
	for _, t := range m.allTabs {
		if t.ProjectID != f.project {
			continue
		}
		f.others = f.others || otherAgent(t)
		dir := t.Cwd
		if dir == "" {
			dir = t.Repo
		}
		if dir != "" && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
		if t.ClaudeSession != "" && !seen[t.ClaudeSession] {
			seen[t.ClaudeSession] = true
			sources = append(sources, &changeSource{session: t.ClaudeSession, tab: t.ID,
				who: cleanWhole(sessionName(m.projects, t)), branch: cleanWhole(t.Branch)})
		}
	}
	home := m.home
	f.git, f.unrecorded = gitAnswer{asking: len(dirs) > 0}, nil
	git = func() tea.Msg {
		return f.askGit(m, ctx, checkouts(dirs), realPath(home))
	}
	return f.readSessions(m, ctx, sources, dirs), git
}

// Left is called once the window's program has ended. The git a Changes page
// has running would go on after it, so this stops it and waits a moment for it
// to go. What was still to be saved is saved, and what was still to
// be copied copied.
func (m *Model) Left() {
	m.saver.save()
	m.finishWork(os.Stderr)
	m.copier.finish()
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
// slow to answer. A folder that's gone or in a bare repo is in none.
func checkouts(dirs []string) (roots []string) {
	there := func(parts ...string) bool {
		_, err := os.Stat(filepath.Join(parts...))
		return err == nil
	}
	for _, dir := range dirs {
		at, err := filepath.EvalSymlinks(dir)
		if err != nil {
			continue
		}
		for ; !there(at, "HEAD") || !there(at, "objects"); at = filepath.Dir(at) {
			info, err := os.Stat(filepath.Join(at, ".git"))
			// A worktree's is a file. A folder with no HEAD isn't a repo to git.
			if err == nil && (!info.IsDir() || there(at, ".git", "HEAD")) {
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

// askGit is git's status of the first checkout of roots, the rest to follow,
// so there's one git at a time. In the home folder it's of tracked files
// alone: looking for others reads all of it, which takes a minute.
func (f *changesFloat) askGit(m *Model, ctx context.Context, roots []string, home string) tea.Msg {
	if len(roots) == 0 {
		return changesGit{f: f, ctx: ctx}
	}
	m.gits.Add(1)
	defer m.gits.Add(-1)
	root := roots[0]
	msg := changesGit{f: f, ctx: ctx}
	if len(roots) > 1 {
		msg.next = func() tea.Msg { return f.askGit(m, ctx, roots[1:], home) }
	}
	untracked := "--untracked-files=all"
	if root == home {
		untracked = "--untracked-files=no"
	}
	limited, cancel := context.WithTimeout(ctx, gitWait)
	defer cancel()
	defer perflog.Ran("git")()
	cmd := exec.CommandContext(limited, "git", "-C", root, "--no-optional-locks", "status", "--porcelain", "-z", untracked)
	// It never goes on to a repo above root, and says what's wrong in English.
	cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(root), "LC_ALL=C")
	cmd.WaitDelay = time.Second // a program git started may keep its output open
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && strings.Contains(string(exit.Stderr), "must be run in a work tree") {
			return msg // a bare repo, with its worktrees beside it
		}
		msg.answer.failed = []string{cleanWhole(filepath.Base(root))}
		return msg
	}
	msg.answer.home = root == home
	fields := strings.Split(string(out), "\x00")
	for i := 0; i < len(fields); i++ {
		if len(fields[i]) < 4 {
			continue
		}
		code, path := fields[i][:2], fields[i][3:]
		if strings.ContainsAny(code, "RC") {
			i++ // the name it had follows
		}
		msg.answer.files = append(msg.answer.files, gitFile{strings.TrimSpace(code), filepath.Join(root, path), path, root})
	}
	return msg
}

// gitNotes is what the page says of git beside the files.
func (f *changesFloat) gitNotes() (notes []string) {
	if f.git.asking {
		notes = append(notes, "Asking git…")
	} else if f.reading && len(f.git.files) > 0 {
		notes = append(notes, "Listed once every session's edits are read")
	}
	if len(f.git.failed) > 0 {
		notes = append(notes, "git didn't answer for "+strings.Join(f.git.failed, ", ")+" · r tries again")
	}
	if f.git.home {
		notes = append(notes, "New files in the home folder aren't listed")
	}
	return notes
}

// shown is the edits the filter leaves, a session's together: the session the
// user is on first, then the one with the newest edit.
func (f *changesFloat) shown(m *Model) []shownEdit {
	q := f.state(m).query
	if f.filter != nil {
		q = f.filter.Value()
	}
	q = strings.ToLower(strings.TrimSpace(q))
	if f.listed.is && f.listed.query == q {
		return f.listed.edits
	}
	var groups [][]shownEdit
	n := 0
	for _, s := range f.sources {
		if s.edits == nil {
			continue
		}
		var group []shownEdit
		for i := range s.edits.entries {
			e := &s.edits.entries[i]
			if q == "" || strings.Contains(strings.ToLower(e.short+" "+s.who+" "+s.branch), q) {
				group = append(group, shownEdit{e, s})
			}
		}
		if len(group) > 0 {
			groups, n = append(groups, group), n+len(group)
		}
	}
	slices.SortStableFunc(groups, func(a, b []shownEdit) int {
		switch f.first {
		case a[0].session:
			return -1
		case b[0].session:
			return 1
		}
		return b[0].At.Compare(a[0].At)
	})
	out := make([]shownEdit, 0, n)
	for _, g := range groups {
		out = append(out, g...)
	}
	f.listed = shownList{true, q, out}
	return out
}

// picked is the highlighted entry's place in shown: the first while the one
// that was is still to be read.
func (f *changesFloat) picked(m *Model, shown []shownEdit) int {
	s := f.state(m)
	at := slices.IndexFunc(shown, func(e shownEdit) bool { return e.key == s.pick })
	if at < 0 && len(shown) > 0 {
		at = 0
		if !f.reading {
			s.pick = shown[0].key
		}
	}
	return at
}

// changeLine is a line of the list: of entry, -1 for none, its first one
// head. An edit's own line, and its session's, are worked out by draw, only
// when they're in view: there can be thousands.
type changeLine struct {
	text  string
	draw  func() string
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
	today := fmt.Sprint(m.now().Date())
	session := ""
	for i, e := range shown {
		if e.session != session {
			session = e.session
			out = append(out, changeLine{entry: -1, draw: func() string {
				name := e.who
				if e.branch != "" {
					name += " · " + e.branch
				}
				stamp := ""
				if !e.At.IsZero() {
					stamp = timetext.Time(e.At.Local())
					if y, mo, d := e.At.Local().Date(); fmt.Sprint(y, mo, d) != today {
						stamp = timetext.DayTime(e.At.Local())
					}
				}
				name = ansi.Truncate(name, max(w-len(stamp)-3, 1), "…")
				return " " + bold.Render(name) + strings.Repeat(" ", max(w-ansi.StringWidth(name)-len(stamp)-2, 1)) + muted.Render(stamp)
			}})
		}
		open := s.open == e.key
		out = append(out, changeLine{entry: i, head: true, draw: func() string {
			mark := "▸"
			if open {
				mark = "▾"
			}
			plus := "+" + strconv.Itoa(e.plus)
			if e.Clipped {
				plus += "…"
			}
			counts := plus + " −" + strconv.Itoa(e.minus)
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
			return base.Render("  ") + text.Render(mark+" "+path+gap) + muted.Background(base.GetBackground()).Render(note+counts) + base.Render(" ")
		}})
		if open {
			if e.Written {
				out = append(out, changeLine{text: "  " + muted.Render("written whole, so there's no before to show"), entry: i})
			}
			for _, l := range patchOf(e.Before, e.After).lines(m, w, s.split && w+2 >= splitFrom) {
				out = append(out, changeLine{text: l, entry: i})
			}
		}
	}
	if len(shown) == 0 && !f.unavailable {
		empty := "No edits yet"
		if f.anyEdits() {
			empty = "No matches · / to change the search"
			if f.reading {
				empty = "No matches yet · still reading"
			}
		}
		plain("")
		plain("  " + muted.Render(empty))
	}
	if notes := f.gitNotes(); len(f.unrecorded)+len(notes) > 0 {
		plain("")
		plain(" " + muted.Bold(true).Render("ALSO CHANGED, BY A COMMAND OR ANOTHER EDITOR"))
		for _, l := range f.unrecorded {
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
		return []Hint{{Key: "⏎", Label: "find", Press: "enter"}, {Key: "esc", Label: "cancel", Press: "esc"}}
	}
	open, again, leave := "open", "read again", "close"
	shown := f.shown(m)
	if at := f.picked(m, shown); at >= 0 && f.state(m).open == shown[at].key {
		open = "fold"
	}
	if f.unavailable || len(f.git.failed) > 0 {
		again = "try again"
	}
	if f.from != nil {
		leave = "back"
	}
	any := len(shown) > 0
	var hints []Hint
	if any {
		hints = append(hints, Hint{Key: "⏎", Label: open, Press: "enter"})
	}
	if w, _ := f.size(m); w+2 >= splitFrom {
		label := "side by side"
		if f.state(m).split {
			label = "one column"
		}
		hints = append(hints, Hint{Key: "s", Label: label, Press: "s"})
	}
	hints = append(hints, Hint{Key: "/", Label: "search", Press: "/"})
	if any {
		hints = append(hints, Hint{Key: "t", Label: "timeline", Press: "t"}, Hint{Key: "o", Label: "go to session", Press: "o"})
	}
	return append(hints, Hint{Key: "r", Label: again, Press: "r"},
		Hint{Key: m.dropMoves(), Label: "move"}, Hint{Key: "esc", Label: leave, Press: "esc"})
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
		f.top, f.wheeled = f.top+n, true
		return
	case n < 0 && first < f.top:
		f.top, f.wheeled = max(f.top+n, first), true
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
	f.state(m).pick, f.moved = shown[to].key, true
}

// toggle opens or folds the highlighted edit's patch.
func (f *changesFloat) toggle(m *Model) {
	s := f.state(m)
	shown := f.shown(m)
	at := f.picked(m, shown)
	if at < 0 {
		return
	}
	s.pick = shown[at].key // it isn't kept yet while sessions are being read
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
			s.pick = shown[0].key
		}
		f.top = 0
	case keys.Bottom:
		if len(shown) > 0 {
			s.pick = shown[len(shown)-1].key
		}
		f.top = len(f.list(m, w)) // git's part is after the last edit
	default:
		return false, nil
	}
	return true, nil
}

func (f *changesFloat) Paste(m *Model, text string) bool {
	if f.filter != nil {
		f.filter.Insert(pastedSearch(text))
		f.top, f.moved = 0, true
	}
	return true
}

func (f *changesFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft || f.busy() {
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
	if e.Y < 2 || e.Y-2 >= page || i < 0 || i >= len(lines) || !lines[i].head {
		return nil
	}
	if f.filter != nil {
		f.state(m).query = f.filter.Value()
		f.filter = nil
	}
	f.state(m).pick = f.shown(m)[lines[i].entry].key
	f.toggle(m)
	return nil
}

func (f *changesFloat) Wheel(_ *Model, delta int) {
	f.top, f.moved, f.wheeled = max(f.top+delta, 0), false, true
}

func (f *changesFloat) View(m *Model, w, h int) string {
	if w < 3 || h < 4 {
		return boxed("", w, h)
	}
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	accent := lipgloss.NewStyle().Foreground(m.theme.Focus).Bold(true)
	inner, page := w-2, max(h-3, 1)
	s := f.state(m)
	title := "Changes · " + cleanWhole(m.projectName(f.project))
	if f.busy() {
		return m.frameBox(title, "", w, h, " "+muted.Render("Reading what the sessions did…"), true)
	}
	count := " " + plural(len(f.shown(m)), "edit") + " "
	status := f.status
	if f.reading {
		status = fmt.Sprintf("Read %d of %d sessions…", f.read, len(f.sources))
	}
	if len(f.git.failed) > 0 {
		status = "git didn't answer · " + status // its own line is below the edits
	}
	head := muted.Render(" / Search by file, session or branch  ·  " + status)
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
		if l.draw != nil {
			l.text = l.draw()
		}
		body = append(body, l.text)
	}
	return m.frameBox(title, "", w, h, strings.Join(body, "\n"), true)
}
