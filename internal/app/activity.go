package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/activity"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/timetext"
)

type activityRow struct {
	activity.Event
	who, search string
}

type activityFloat struct {
	action            keys.Action
	target, title     string
	tab               string // the timeline's session
	cancel            context.CancelFunc
	busy, unavailable bool
	status            string
	rows, matches     []activityRow
	pick, top, scroll int
	detail            bool
	query             string
	filter            *Input
}

// openActivity is the timeline's and the changes' keys: of the open session
// and of its project.
func (m *Model) openActivity(a keys.Action) tea.Cmd {
	if a == keys.Changes {
		if m.onChanges() {
			return m.CloseFloat()
		}
		return m.openChanges(m.viewed())
	}
	if prev, ok := m.shell.float.(*activityFloat); ok && prev.action == a {
		return m.CloseFloat()
	}
	id := m.aboutTab()
	if m.openTabFloat() != nil {
		id = m.termID()
	}
	return m.openTimeline(id)
}

// openTimeline shows what has happened in session tab id.
func (m *Model) openTimeline(id string) tea.Cmd {
	t, _ := m.tabInfo(id)
	if otherAgent(t) {
		m.notice = "No timeline: " + unread(t)
		return nil
	}
	f := &activityFloat{action: keys.Timeline, tab: id, target: t.ClaudeSession, title: "Timeline · " + cleanWhole(sessionName(m.projects, t))}
	return tea.Batch(m.OpenFloatOver(f), f.load(m))
}

// nothingDone is what a session's timeline says before it has done anything.
const nothingDone = "Nothing yet. What this session reads, runs and changes will show here as it works."

type activityLoaded struct {
	f           *activityFloat
	ctx         context.Context
	rows        []activityRow
	status      string
	unavailable bool
}

func (msg activityLoaded) apply() {
	if msg.ctx.Err() != nil {
		return
	}
	f := msg.f
	f.busy = false
	f.unavailable = msg.unavailable
	f.rows, f.status = msg.rows, msg.status
	f.refilter()
}

// Snapshot the sources on the UI thread. Refresh stays on the original
// session or picks up the project's current set of open sessions.
func (f *activityFloat) load(m *Model) tea.Cmd {
	if f.cancel != nil {
		f.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	f.busy = true
	f.detail = false
	t, _ := m.tabInfo(f.tab)
	if f.target == "" {
		f.target = t.ClaudeSession // it has one once it's first asked something
	}
	type source struct{ id, name string }
	var sources []source
	if f.target != "" {
		sources = append(sources, source{id: f.target})
	}
	home := m.home
	prompted, isClaude := t.PromptAt > 0, hasClaude(t)
	return func() tea.Msg {
		msg := activityLoaded{f: f, ctx: ctx}
		if len(sources) == 0 && isClaude && !prompted {
			msg.status = "Recent activity"
			return msg
		}
		if len(sources) == 0 {
			msg.unavailable = true
			msg.status = "There's no Claude session here"
			return msg
		}
		partial := false
		missing := 0
		none := false // Claude Code has no conversation for it
		for _, s := range sources {
			if ctx.Err() != nil {
				return nil
			}
			if home == "" {
				missing++
				continue
			}
			result, err := activity.Read(ctx, readers.Claude(home), s.id)
			if err != nil {
				none = none || errors.Is(err, fs.ErrNotExist)
				missing++
				continue
			}
			partial = partial || result.Partial
			for _, e := range result.Events {
				e.Label = cleanWhole(e.Label)
				e.Path = cleanWhole(e.Path)
				search := strings.ToLower(strings.Join([]string{s.name, e.Label, e.Path, cleanWhole(e.Detail)}, " "))
				msg.rows = append(msg.rows, activityRow{e, s.name, search})
			}
		}
		msg.status = "Recent activity"
		if partial {
			msg.status += " · some is missing"
		}
		if none && !prompted {
			return msg // it has yet to do anything
		}
		if missing == len(sources) {
			msg.unavailable = true
			msg.status = "Can't read this session's history"
			if none {
				msg.status = "Claude Code has no conversation for this session"
			}
		} else if missing > 0 {
			msg.status += fmt.Sprintf(" · %d couldn't be read", missing)
		}
		return msg
	}
}

func (f *activityFloat) refilter() {
	q := f.query
	if f.filter != nil {
		q = f.filter.Value()
	}
	q = strings.ToLower(strings.TrimSpace(q))
	f.matches = nil
	for _, r := range f.rows {
		if strings.Contains(r.search, q) {
			f.matches = append(f.matches, r)
		}
	}
	f.pick, f.top, f.scroll = 0, 0, 0
}
func (f *activityFloat) Name() string { return string(f.action) }

// The timeline is a float over the session it's about.
func (f *activityFloat) Rect(_ *Model, _, term Rect) Rect { return FloatMedium(term) }
func (f *activityFloat) Dims() bool                       { return true }

// changesUp is whether the Changes page is in the session panel, on top or
// under a float.
func (m *Model) changesUp() bool {
	return isChanges(m.bottomFloat())
}

// onChanges is whether the Changes page is what's showing, with no float
// over it.
func (m *Model) onChanges() bool {
	return isChanges(m.shell.float)
}
func (f *activityFloat) Closed(*Model) {
	if f.cancel != nil {
		f.cancel()
	}
}

func (f *activityFloat) Hints(m *Model) []Hint {
	if f.filter != nil {
		return []Hint{{Key: "⏎", Label: "find", Press: "enter"}, {Key: "esc", Label: "cancel", Press: "esc"}}
	}
	if f.detail {
		hints := []Hint{{Key: "↑", Label: "up", Press: "up"}, {Key: "↓", Label: "down", Press: "down"}, {Key: "←", Label: "earlier", Press: "left"}, {Key: "→", Label: "later", Press: "right"}}
		if len(f.matches) > 0 && f.matches[f.pick].Edited {
			hints = append(hints, Hint{Key: "c", Label: "in Changes", Press: "c"})
		}
		return append(hints, Hint{Key: "esc", Label: "back", Press: "esc"})
	}
	again := "read again"
	if f.unavailable {
		again = "try again"
	}
	hints := []Hint{{Key: "/", Label: "search", Press: "/"}, {Key: "r", Label: again, Press: "r"}}
	if len(f.matches) > 0 && !f.busy {
		hints = append([]Hint{{Key: "⏎", Label: "details", Press: "enter"}}, append(hints, Hint{Key: m.dropMoves(), Label: "move"})...)
	}
	return append(hints, Hint{Key: "esc", Label: "close", Press: "esc"})
}

func (f *activityFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if f.filter != nil {
		switch f.filter.Feed(key, k.Text) {
		case Accepted:
			f.query = f.filter.Value()
			f.filter = nil
		case Cancelled:
			f.filter = nil
		}
		f.refilter()
		return true, nil
	}
	if f.detail || f.tracked(m.slotRect(f).H) {
		if step, ok := map[string]int{"left": 1, "right": -1, "h": 1, "l": -1}[key]; ok {
			if m.set.Vim || key == "left" || key == "right" {
				f.pick, f.scroll = max(min(f.pick+step, len(f.matches)-1), 0), 0
			}
			return true, nil
		}
		if key == "c" && f.detail && f.matches[f.pick].Edited {
			return true, m.showEdit(f.target, f.matches[f.pick].Event)
		}
	}
	switch key {
	case "esc", "q":
		if f.detail {
			f.detail = false
			return true, nil
		}
		return true, m.CloseFloat()
	case "enter":
		if !f.detail && !f.busy && len(f.matches) > 0 {
			f.detail = true
			f.scroll = 0
		}
		return true, nil
	case "/":
		if !f.detail {
			f.filter = NewInput(f.query, false)
		}
		return true, nil
	case "r":
		return true, f.load(m)
	}
	move, n, ok := m.nav.Feed(key)
	if !ok {
		return m.nav.Pending(), nil
	}
	page := max(1, m.slotRect(f).H-3)
	switch move {
	case keys.Down:
		f.Wheel(m, n)
	case keys.Up:
		f.Wheel(m, -n)
	case keys.HalfPageDown:
		f.Wheel(m, n*max(page/2, 1))
	case keys.HalfPageUp:
		f.Wheel(m, -n*max(page/2, 1))
	case keys.Top:
		f.Wheel(m, -1<<30)
	case keys.Bottom:
		f.Wheel(m, 1<<30)
	default:
		return false, nil
	}
	return true, nil
}

func (f *activityFloat) Paste(_ *Model, s string) bool {
	if f.filter != nil {
		f.filter.Insert(pastedSearch(s))
		f.refilter()
	}
	return true
}

func (f *activityFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft || f.detail || f.busy {
		return nil
	}
	if e.Y == 1 {
		if f.filter == nil {
			f.filter = NewInput(f.query, false)
		}
		return nil
	}
	if r := m.slotRect(f); f.tracked(r.H) && e.Y == r.H-2 {
		if to := f.trackAt(e.X, r.W); to >= 0 {
			f.pick = to
		}
		return nil
	}
	i := f.top + e.Y - 2
	if e.Y >= 2 && e.Y < m.slotRect(f).H-1 && i < len(f.matches) {
		if f.filter != nil {
			f.query = f.filter.Value()
			f.filter = nil
		}
		f.pick, f.detail, f.scroll = i, true, 0
	}
	return nil
}

func (f *activityFloat) Wheel(m *Model, delta int) {
	if f.detail {
		r := m.slotRect(f)
		f.scroll = max(0, min(f.scroll+delta, len(f.lines(m, r.W))-max(1, r.H-3)))
	} else {
		f.pick = max(0, min(f.pick+delta, len(f.matches)-1))
	}
}

// Keep indentation while stripping terminal controls from each source line.
func (f *activityFloat) lines(m *Model, w int) []string {
	r := f.matches[f.pick]
	var out []string
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	add := func(prefix, s string, style lipgloss.Style) {
		for _, line := range strings.Split(strings.ReplaceAll(s, "\t", "    "), "\n") {
			safe := strings.TrimPrefix(cleanWhole("|"+line), "|")
			for _, part := range strings.Split(ansi.Hardwrap(safe, max(2, w-6), true), "\n") {
				out = append(out, " "+style.Render(prefix+part))
			}
		}
	}
	if r.Path != "" {
		add("", r.Path, text.Bold(true))
	}
	if r.Edited {
		out = append(out, patchOf(r.Before, r.After).lines(m, w-2, false)...)
	} else {
		add("", r.Detail, text)
	}
	return out
}

// showEdit opens Changes, of the project session is in, with the edit e
// open.
func (m *Model) showEdit(session string, e activity.Event) tea.Cmd {
	at := slices.IndexFunc(m.allTabs, func(t protocol.TabInfo) bool { return t.ClaudeSession == session })
	if at < 0 {
		m.notice = "That session isn't open any more"
		return nil
	}
	project := m.allTabs[at].ProjectID
	m.closeFloats()
	cmd := m.goToChanges(project, session)
	f := m.shell.float.(*changesFloat)
	f.moved = true // it may be on the page already, further down
	s := f.state(m)
	s.query, s.open, s.pick = "", editKey(e), editKey(e)
	return cmd
}

func (f *activityFloat) View(m *Model, w, h int) string {
	if w < 3 || h < 3 {
		return boxed("", w, h)
	}
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	accent := lipgloss.NewStyle().Foreground(m.theme.Focus).Bold(true)
	page := max(0, h-3)
	n := len(f.matches)
	right := fmt.Sprintf("%d / %d", min(n, f.pick+1), n)
	status := f.status
	if f.busy {
		status = "Reading what the session did…"
	}
	if f.query != "" {
		status = "/ " + cleanWhole(f.query) + "  ·  " + status
	}
	body := []string{muted.Render(" " + status)}
	if f.filter != nil {
		s := []rune(f.filter.Value())
		p := f.filter.Cursor()
		body[0] = accent.Render(" / " + string(s[:p]) + "▏" + string(s[p:]))
	}
	switch {
	case f.busy:
		right = ""
	case n == 0:
		right = ""
		if f.unavailable {
			break
		}
		empty := nothingDone
		if len(f.rows) > 0 {
			empty = "No matches · / to change the search"
		}
		body = append(body, "")
		for _, l := range strings.Split(ansi.Wordwrap(empty, max(w-6, 1), ""), "\n") {
			body = append(body, muted.Render("  "+l))
		}
	case f.detail:
		r := f.matches[f.pick]
		body[0] = accent.Render(" "+r.Label) + "  " + muted.Render(timetext.DayTime(r.At.Local())+"  "+r.who)
		lines := f.lines(m, w)
		f.scroll = min(f.scroll, max(0, len(lines)-page))
		body = append(body, lines[f.scroll:min(len(lines), f.scroll+page)]...)
	default:
		if f.tracked(h) {
			page--
		}
		f.top = max(0, min(max(f.top, f.pick-page+1), f.pick, max(0, n-page)))
		for i := f.top; i < min(f.top+page, n); i++ {
			r := f.matches[i]
			stamp := timetext.Column(r.At.Local())
			if r.At.IsZero() {
				stamp = timetext.Pad("--:--")
			} else if w >= 75 {
				stamp = timetext.DayColumn(r.At.Local())
			}
			label := r.Label
			summary := cleanWhole(r.Detail)
			if r.Path != "" {
				summary = filepath.Base(r.Path) + "  ·  " + filepath.Dir(r.Path)
				if !r.Edited {
					summary = filepath.Base(r.Path) + "  ·  " + cleanWhole(r.Detail)
				}
			}
			if r.who != "" {
				label = ansi.Truncate(r.who, min(22, w/4), "…")
			}
			if i == f.pick {
				body = append(body, lipgloss.NewStyle().Foreground(m.theme.Text).Background(m.theme.Selected).Bold(true).Render(fit("› "+stamp+"  "+label+"  "+summary, w-2)))
			} else {
				body = append(body, "  "+muted.Render(stamp)+"  "+accent.Render(label)+"  "+summary)
			}
		}
		if f.tracked(h) {
			for len(body) < page+1 {
				body = append(body, "")
			}
			body = append(body, f.track(m, w))
		}
	}
	return m.frameBox(f.title, right, w, h, strings.Join(body, "\n"), true)
}

// The timeline's last row is a track of everything on it, the earliest at its
// left though the list has the latest first, with
// a mark at the one picked: a click on the track goes to what's there, and on
// the arrow at either end one step that way.

// tracked reports whether the list, h rows tall with its frame, has the track.
func (f *activityFloat) tracked(h int) bool {
	return !f.busy && !f.detail && len(f.matches) > 1 && h >= 8
}

// trackLen is how many cells the track has in a float w wide: the frame, a
// space, an arrow and another space are at each end.
func trackLen(w int) int { return max(w-8, 1) }

// trackAt is the event a click at column x of the track's row goes to, -1 for
// none.
func (f *activityFloat) trackAt(x, w int) int {
	last, cells := len(f.matches)-1, trackLen(w)
	switch at := x - 4; {
	case at == -2:
		return min(f.pick+1, last)
	case at == cells+1:
		return max(f.pick-1, 0)
	case at < 0 || at >= cells:
		return -1
	default:
		return last - (at*last+max(cells-1, 1)/2)/max(cells-1, 1)
	}
}

func (f *activityFloat) track(m *Model, w int) string {
	cells := trackLen(w)
	last := len(f.matches) - 1
	at := ((last-f.pick)*(cells-1) + last/2) / last // the nearest, as trackAt has it
	blue, line := lipgloss.NewStyle().Foreground(m.theme.Focus), lipgloss.NewStyle().Foreground(m.theme.Border)
	return " " + blue.Render("←") + " " + blue.Render(strings.Repeat("━", at)+"●") + line.Render(strings.Repeat("─", cells-1-at)) + " " + blue.Render("→")
}
