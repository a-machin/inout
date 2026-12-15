package app

// This file is Claude's record as a float: the session's own account of
// itself (what it's for, what it's on, each step of its plan, its open
// decisions and its links), which the Session block sums up. o on a
// session and ctrl+shift+o from anywhere open it. A session that keeps no
// record has the notes plugin's account of it opened instead.

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

const (
	// decisionsCommand opens the decisions overlay, and dossierCommand the
	// notes plugin's account of a session, for one with no record.
	decisionsCommand = "decisions.overlay"
	dossierCommand   = "notes.record"
)

// recordFloat is Claude's record of tab.
type recordFloat struct {
	tab    string
	pick   int // the link picked with tab, from 1; 0 for none
	scroll int // how many rows are off the top
}

// OpenRecord opens Claude's record of tab, or the notes plugin's account
// of the open session when tab has no record. It does nothing when tab
// isn't there.
func (m *Model) OpenRecord(tab string) tea.Cmd {
	t, ok := m.tabInfo(tab)
	if !ok {
		return nil
	}
	if t.Record == nil {
		if m.Selection().Tab != tab { // the account is of the open session
			m.notice = "Open it first to see its notes"
			return nil
		}
		m.openSpace(dossierCommand)
		return nil
	}
	return m.OpenFloat(&recordFloat{tab: tab})
}

// toggleRecord is ctrl+shift+o: the open session's record, or away with
// it when one is up.
func (m *Model) toggleRecord() tea.Cmd {
	if _, up := m.shell.float.(*recordFloat); up {
		return m.CloseFloat()
	}
	return m.OpenRecord(m.Selection().Tab)
}

// commandOver is 1F's RunCommandOver: it runs a plugin's command and opens
// the space it shows over the open float, which comes back when that closes.
type commandOver interface {
	RunCommandOver(plugin, command string) tea.Cmd
}

// openDecisions opens the decisions overlay over the open session, and
// over the record when that's where it was asked for.
func (m *Model) openDecisions() tea.Cmd {
	if c, ok := any(m).(commandOver); ok {
		return c.RunCommandOver(decisionsPlugin, decisionsCommand)
	}
	// Until 1F's floats are merged the overlay isn't one the record can be
	// under, so the record goes.
	m.openSpace(decisionsCommand)
	return nil
}

// openSpace runs a plugin's command that opens its space. Until 1F's
// floats are merged a space isn't a float, and only gets the keys when the
// terminal has focus.
func (m *Model) openSpace(command string) {
	m.closeFloats()
	if _, ok := any(m).(commandOver); !ok {
		m.Focus(BlockTerminal)
	}
	m.runPlugin(command)
}

func (*recordFloat) Name() string                          { return "record" }
func (*recordFloat) Rect(m *Model, window, term Rect) Rect { return FloatMedium(term) }
func (*recordFloat) Dims() bool                            { return true }
func (*recordFloat) Closed(m *Model)                       {}

// Hints are the record's keys in the bottom bar. Its own foot has them
// too, and takes the clicks; the bar can only close it.
func (*recordFloat) Hints(m *Model) []Hint {
	return []Hint{
		{Key: "tab", Label: "links"}, {Key: "⏎", Label: "open"}, {Key: "d", Label: "decision"},
		{Key: "esc", Label: "close", Action: keys.RecordFloat},
	}
}

// recordRow is one row of the record: its line, a mark at its right, and
// the link it's for, from 1.
type recordRow struct {
	line  styledLine
	right string
	link  int
}

// rows is everything the record says, w cells wide. A heading with nothing
// under it is left out.
func (f *recordFloat) rows(m *Model, w int) []recordRow {
	th := m.theme
	muted := lipgloss.NewStyle().Foreground(th.Muted)
	text := lipgloss.NewStyle().Foreground(th.Text)
	var out []recordRow
	add := func(l styledLine) { out = append(out, recordRow{line: l.fit(w)}) }
	heading := func(s string) { add(styledLine{{text: s, style: muted}}) }
	section := func(title, s string) {
		if s = wholeLine(s); s == "" || w <= 0 {
			return
		}
		heading(title)
		for _, l := range strings.Split(ansi.Wrap(s, w, ""), "\n") {
			add(styledLine{{text: l, style: text}})
		}
	}

	t, ok := m.tabInfo(f.tab)
	if !ok || t.Record == nil {
		gone := "This session has closed."
		if ok {
			gone = "This session keeps no record any more."
		}
		heading(gone)
		return out
	}
	facts, r := m.factsOf(t), t.Record
	section("PURPOSE", r.Summary)
	section("NOW", r.Now)
	if r.PlanTotal > 0 {
		heading("PLAN · " + planCount(r))
		for i, s := range r.Plan {
			add(planStep(m, i+1, s))
		}
		if more := r.PlanTotal - len(r.Plan); more > 0 && len(r.Plan) > 0 {
			heading("  and " + strconv.Itoa(more) + " more")
		}
	}

	heading("DECISIONS")
	if n := openDecisions(facts.Badge); n > 0 {
		add(styledLine{
			{text: "◆ " + strconv.Itoa(n) + " waiting", style: lipgloss.NewStyle().Foreground(th.NeedsYou), act: actDecisions},
			{text: " · d to answer", style: muted, act: actDecisions},
		})
	} else if s := decisionText(facts.Badge); s != "" {
		add(styledLine{{text: s, style: muted, act: actDecisions}})
	} else {
		add(styledLine{{text: "None waiting", style: muted}})
	}

	if links := sessionLinks(t); len(links) > 0 {
		heading("LINKS")
		for i, l := range links {
			line := styledLine{{text: linkLabel(l), style: text}}
			if i+1 == f.pick {
				line = styledLine{{text: "› " + linkLabel(l), style: lipgloss.NewStyle().Foreground(focusBorder)}}
			}
			out = append(out, recordRow{line: line.fit(max(w-2, 0)), right: "⏎", link: i + 1})
		}
	}

	var times []string
	if t.Created != 0 {
		times = append(times, "STARTED "+clockTime(t.Created, facts.Now))
	}
	if t.PromptAt != 0 {
		times = append(times, "last prompt "+workingFor(facts.Now.Sub(time.Unix(t.PromptAt, 0)))+" ago")
	}
	if len(times) > 0 {
		heading(strings.Join(times, " · "))
	}
	return out
}

// planStep is step n of a plan: ticked when done, the one it's on marked
// (now), the rest dim.
func planStep(m *Model, n int, s protocol.PlanStep) styledLine {
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	say := strconv.Itoa(n) + " " + wholeLine(s.Text)
	switch s.Status {
	case "done":
		return styledLine{{text: "✓ ", style: lipgloss.NewStyle().Foreground(m.theme.Done)}, {text: say, style: text}}
	case "active":
		return styledLine{{text: "◌ ", style: lipgloss.NewStyle().Foreground(m.theme.Working)}, {text: say, style: text}, {text: " (now)", style: muted}}
	}
	return styledLine{{text: "  " + say, style: muted}}
}

// recordFoot is the record's last row: its keys, which a click runs.
func recordFoot(m *Model) styledLine {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	sep := lineSeg{text: hintSep, style: muted}
	return styledLine{
		{text: "tab links", style: muted, act: actNextLink}, sep,
		{text: "⏎ open", style: muted, act: actOpen}, sep,
		{text: "d decision", style: muted, act: actDecisions},
	}
}

// recordChrome is the rows the border and the foot take.
const recordChrome = 3

// clamp keeps the pick on a link there is and the scroll inside rows, with
// page of them showing.
func (f *recordFloat) clamp(m *Model, rows, page int) {
	t, _ := m.tabInfo(f.tab)
	f.pick = min(f.pick, len(sessionLinks(t)))
	f.scroll = max(min(f.scroll, rows-page), 0)
}

func (f *recordFloat) View(m *Model, w, h int) string {
	if w < 2 || h < 2 {
		return boxed("", w, h)
	}
	in, page := max(w-4, 0), max(h-recordChrome, 0)
	rows := f.rows(m, in)
	f.clamp(m, len(rows), page)
	line := lipgloss.NewStyle().Foreground(focusBorder)
	e := m.theme.Edge
	name := "Claude"
	if t, ok := m.tabInfo(f.tab); ok {
		name = sessionName(t)
	}
	side := func(s string) string { return line.Render(e.Left) + fit(s, w-2) + line.Render(e.Right) }
	out := []string{line.Render(e.TopLeft) + m.edgeTitle(name+" · record", "o / esc close", w-2, line) + line.Render(e.TopRight)}
	for i := range page {
		row := ""
		if at := f.scroll + i; at < len(rows) {
			r := rows[at]
			row = " " + r.line.render()
			if r.right != "" && in > 2 {
				gap := in - ansi.StringWidth(r.line.text()) - 1
				row += strings.Repeat(" ", max(gap, 0)) + lipgloss.NewStyle().Foreground(m.theme.Muted).Render(r.right)
			}
		}
		out = append(out, side(row))
	}
	if h >= recordChrome {
		out = append(out, side(" "+recordFoot(m).fit(in).render()))
	}
	out = append(out, line.Render(e.BottomLeft+strings.Repeat(e.Bottom, w-2)+e.BottomRight))
	return strings.Join(out, "\n")
}

// size is the width inside the record's margins and how many rows show.
func (f *recordFloat) size(m *Model) (in, page int) {
	r := m.slotRect(f)
	return max(r.W-4, 0), max(r.H-recordChrome, 0)
}

// Wheel scrolls the record, stopping at its ends.
func (f *recordFloat) Wheel(m *Model, delta int) {
	in, page := f.size(m)
	f.scroll += delta
	f.clamp(m, len(f.rows(m, in)), page)
}

// walk picks the link d after the picked one, going through none picked
// between the last and the first, and scrolls to it.
func (f *recordFloat) walk(m *Model, d int) {
	t, _ := m.tabInfo(f.tab)
	n := len(sessionLinks(t)) + 1
	f.pick = (f.pick + d + n) % n
	in, page := f.size(m)
	for i, r := range f.rows(m, in) {
		if r.link == 0 || r.link != f.pick {
			continue
		}
		f.scroll = min(f.scroll, i)
		f.scroll = max(f.scroll, i-page+1)
	}
}

// openPicked opens link n of the record, from 1; 0 opens nothing.
func (f *recordFloat) openPicked(m *Model, n int) tea.Cmd {
	t, _ := m.tabInfo(f.tab)
	links := sessionLinks(t)
	if n < 1 || n > len(links) {
		return nil
	}
	return m.openLink(links[n-1])
}

// decisions opens the overlay, which is about the open session, so only
// while that's the one the record is of.
func (f *recordFloat) decisions(m *Model) tea.Cmd {
	if m.Selection().Tab != f.tab {
		return nil
	}
	if _, ok := m.tabInfo(f.tab); !ok {
		return nil
	}
	return m.openDecisions()
}

// Key is the record's keys. What it doesn't know (esc, the prefix, the
// window's direct keys, ctrl+shift+o among them) is the shell's.
func (f *recordFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	name := k.String()
	if name == "d" {
		return true, f.decisions(m)
	}
	if name == "esc" {
		return false, nil
	}
	if a, ok := m.keymap.List(name); ok {
		switch a {
		case keys.NextLink:
			f.walk(m, 1)
			return true, nil
		case keys.PrevLink:
			f.walk(m, -1)
			return true, nil
		case keys.ListOpen:
			return true, f.openPicked(m, f.pick)
		case keys.Record, keys.ListBack:
			return true, m.CloseFloat()
		}
	}
	move, n, ok := m.nav.Feed(name)
	if !ok {
		return m.nav.Pending(), nil
	}
	_, page := f.size(m)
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
		f.scroll = 0
	case keys.Bottom:
		in, _ := f.size(m)
		f.scroll = len(f.rows(m, in))
		f.Wheel(m, 0)
	default:
		return false, nil
	}
	return true, nil
}

// Mouse opens the link clicked, the decisions, or runs the key clicked on
// the foot.
func (f *recordFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	in, page := f.size(m)
	rows := f.rows(m, in)
	y, act := e.Y-1, actNone
	switch {
	case y == page:
		act = recordFoot(m).actAt(e.X - 2)
	case y >= 0 && y < page && f.scroll+y < len(rows):
		r := rows[f.scroll+y]
		if r.link > 0 {
			return f.openPicked(m, r.link)
		}
		act = r.line.actAt(e.X - 2)
	}
	switch act {
	case actDecisions:
		return f.decisions(m)
	case actNextLink:
		f.walk(m, 1)
	case actOpen:
		return f.openPicked(m, f.pick)
	}
	return nil
}
