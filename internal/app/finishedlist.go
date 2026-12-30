package app

// This file is the overview's finished sessions: the line under its filters
// that says how many there are and what they hold, and the list that opens
// from it, where the person ticks the ones to close. The server says which
// they are, and nothing closes that wasn't ticked.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// finishedSessions is what the server last said of them.
type finishedSessions struct {
	ask     string // the last ask
	asking  bool   // and it has no answer yet
	list    []protocol.FinishedSession
	closing bool   // the last ask was to close some
	said    string // how the last closing went
}

func (m *Model) takesFinished() bool {
	t, ok := m.srv.(interface{ TakesFinished() bool })
	return ok && t.TakesFinished() && m.link == linkUp
}

// askFinished asks which sessions are finished, closing those given first.
func (p *overviewPage) askFinished(m *Model, closes []protocol.FinishedSession) {
	if !m.takesFinished() {
		return
	}
	m.askSeq++
	p.done.ask, p.done.closing, p.done.said = "finished-"+strconv.Itoa(m.askSeq), len(closes) > 0, ""
	p.done.asking = true
	m.send(protocol.Message{Type: protocol.TypeFinished, ID: p.done.ask, Finished: closes})
}

// finishedAgain asks a new server, as the old one took any answer with it.
func (m *Model) finishedAgain() {
	if p := m.overviewUp(); p != nil {
		p.done.closing, p.done.asking = false, false
		p.askFinished(m, nil)
	}
}

// finishedCame takes the server's answer, if it's the overview's last.
func (m *Model) finishedCame(msg protocol.Message) {
	p := m.overviewUp()
	if p == nil || msg.ID != p.done.ask {
		if msg.Text != "" {
			m.notice = cleanLine(msg.Text) // the overview was closed meanwhile
		}
		return
	}
	p.done.list, p.done.closing, p.done.said, p.done.asking = msg.Finished, false, cleanLine(msg.Text), false
}

// none is what to say with nothing in the list.
func (d *finishedSessions) none() string {
	if d.asking {
		return "Still looking for sessions that are ready to close"
	}
	return "No sessions look ready to close"
}

// open is those of the list still open.
func (d *finishedSessions) open(m *Model) []protocol.FinishedSession {
	return slices.DeleteFunc(slices.Clone(d.list), func(f protocol.FinishedSession) bool { return !m.isTab(f.Tab) })
}

// gigabytes is n bytes to one place, or in MB when that would be under 0.1.
func gigabytes(n uint64) string {
	if n < 100e6 {
		return strconv.FormatUint(n/1e6, 10) + " MB"
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

// finishedLine is the page's second row, "" with none to close.
func (p *overviewPage) finishedLine(m *Model) string {
	sure, maybe, held := 0, 0, uint64(0)
	for _, f := range p.done.open(m) {
		if f.Unsure != "" {
			maybe++
			continue
		}
		sure, held = sure+1, held+f.Memory
	}
	text := ""
	switch {
	case sure > 0:
		text = plural(sure, "session") + map[bool]string{true: " looks ready to close and holds ", false: " look ready to close and hold "}[sure == 1] + gigabytes(held)
		if maybe > 0 {
			text += ", and " + strconv.Itoa(maybe) + " more may be"
		}
	case maybe > 0:
		text = plural(maybe, "session") + " may be ready to close"
	default:
		return ""
	}
	return lipgloss.NewStyle().Foreground(m.theme.Text).Render(" ✓ " + text)
}

func (p *overviewPage) finishedHints(m *Model) []Hint {
	if p.finishedLine(m) == "" {
		return nil
	}
	return []Hint{{Key: "x", Label: "ready to close", Press: "x"}}
}

func (p *overviewPage) openFinished(m *Model) tea.Cmd {
	if p.finishedLine(m) == "" {
		if m.takesFinished() {
			m.notice = p.done.none()
		}
		return nil
	}
	p.askFinished(m, nil) // what's there shows until the answer comes
	return m.OpenFloatOver(&finishedFloat{page: p, ticked: map[string]protocol.FinishedSession{}})
}

// finishedFloat is the list, over the overview.
type finishedFloat struct {
	page   *overviewPage
	ticked map[string]protocol.FinishedSession // as each was when it was ticked
	list   rowList
}

const finishedHead = 2 // the rows over the list, inside the border

func (f *finishedFloat) Name() string                     { return "finished" }
func (f *finishedFloat) Dims() bool                       { return true }
func (f *finishedFloat) Rect(_ *Model, _, term Rect) Rect { return FloatMedium(term) }
func (f *finishedFloat) Closed(*Model)                    {}

// rows is the sessions listed, with the cursor put back on its own.
func (f *finishedFloat) rows(m *Model) []protocol.FinishedSession {
	open := f.page.done.open(m)
	f.list.sync(finishedKeys(open), "")
	return open
}

func finishedKeys(open []protocol.FinishedSession) []row {
	var out []row
	for _, s := range open {
		out = append(out, row{s.Tab})
	}
	return out
}

func (f *finishedFloat) picked(m *Model) (out []protocol.FinishedSession, held uint64) {
	for _, s := range f.rows(m) {
		if f.isTicked(s) {
			out, held = append(out, s), held+s.Memory
		}
	}
	return out, held
}

func (f *finishedFloat) Hints(m *Model) []Hint {
	move := "↑/↓"
	if m.set.Vim {
		move = "j/k"
	}
	if len(f.rows(m)) == 0 {
		return []Hint{{Key: "esc", Label: "back", Press: "esc"}}
	}
	return []Hint{{Key: "space", Label: "tick", Press: "space"}, {Key: "a", Label: "tick all ready", Press: "a"}, {Key: "x", Label: "close ticked", Press: "x"},
		{Key: "⏎", Label: "open", Press: "enter"}, {Key: move, Label: "move"}, {Key: "esc", Label: "back", Press: "esc"}}
}

func (f *finishedFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if m.set.Vim {
		if arrow, ok := map[string]string{"j": "down", "k": "up"}[key]; ok {
			key = arrow
		}
	}
	rows := f.rows(m)
	switch key {
	case "esc", "q":
		return true, m.CloseFloat()
	case "up", "down":
		f.list.move(finishedKeys(rows), map[string]int{"up": -1, "down": 1}[key])
	case "space":
		if len(rows) > 0 {
			f.tick(rows[f.list.cur])
		}
	case "a":
		f.tickAll(m)
	case "x":
		f.close(m)
	case "enter":
		if len(rows) > 0 {
			return true, m.openSession(rows[f.list.cur].Tab)
		}
	default:
		return false, nil
	}
	return true, nil
}

// isTicked reports whether s is ticked and still as it was then: one that has
// done something since, or that InOut has come to doubt, has to be ticked again.
func (f *finishedFloat) isTicked(s protocol.FinishedSession) bool {
	was, ok := f.ticked[s.Tab]
	return ok && was.Unsure == s.Unsure && was.Last == s.Last
}

func (f *finishedFloat) tick(s protocol.FinishedSession) {
	if f.isTicked(s) {
		delete(f.ticked, s.Tab)
	} else {
		f.ticked[s.Tab] = s
	}
}

// tickAll ticks every one with nothing left to do, or with those all ticked
// clears them. One InOut isn't sure of is only ever ticked by itself.
func (f *finishedFloat) tickAll(m *Model) {
	rows := f.rows(m)
	some := len(rows) > 0
	sure := slices.DeleteFunc(rows, func(s protocol.FinishedSession) bool { return s.Unsure != "" })
	if some && len(sure) == 0 {
		m.notice = "None is sure to be ready, so tick those you want"
	}
	on := slices.ContainsFunc(sure, func(s protocol.FinishedSession) bool { return !f.isTicked(s) })
	for _, s := range sure {
		if on {
			f.ticked[s.Tab] = s
		} else {
			delete(f.ticked, s.Tab)
		}
	}
}

func (f *finishedFloat) close(m *Model) {
	picked, _ := f.picked(m)
	switch {
	case f.page.done.closing:
	case len(picked) == 0:
		m.notice = "Tick the ones to close first"
	default:
		f.page.askFinished(m, picked)
		f.ticked = map[string]protocol.FinishedSession{}
	}
}

// finishedButtons are the two under the list, and where each is in its row.
func (f *finishedFloat) finishedButtons(m *Model) (words [2]string, at [2]Rect) {
	picked, held := f.picked(m)
	words[0], words[1] = "Tick all ready", "Close ticked"
	if len(picked) > 0 {
		words[1] = fmt.Sprintf("Close %d, freeing %s", len(picked), gigabytes(held))
	}
	x, y := 2, m.slotRect(f).H-2
	for i, w := range words {
		at[i] = Rect{X: x, Y: y, W: len(w) + 2, H: 1}
		x += len(w) + 3
	}
	return words, at
}

// room is how many sessions show at once: the rest of the box is the rows
// over them, a blank one, what's said of the one under the cursor, and the
// buttons.
func (f *finishedFloat) room(m *Model) int { return max(m.slotRect(f).H-2-finishedHead-4, 1) }

func (f *finishedFloat) Mouse(m *Model, e BlockMouse) tea.Cmd {
	if e.Kind != MousePress || e.Button != tea.MouseLeft {
		return nil
	}
	_, at := f.finishedButtons(m)
	switch rows := f.rows(m); {
	case m.onPageClose(f, e.X, e.Y):
		return m.CloseFloat()
	case within(at[0], e.X, e.Y):
		f.tickAll(m)
	case within(at[1], e.X, e.Y):
		f.close(m)
	default:
		if i, ok := f.rowAt(m, e.X, e.Y); ok {
			f.list.at(finishedKeys(rows), i)
			f.tick(rows[i])
		}
	}
	return nil
}

// rowAt is which session is at x, y of the float.
func (f *finishedFloat) rowAt(m *Model, x, y int) (int, bool) {
	line := y - 1 - finishedHead
	i := f.list.top + line
	return i, x > 0 && x < m.slotRect(f).W-1 && line >= 0 && line < f.room(m) && i < len(f.rows(m))
}

func (f *finishedFloat) Wheel(m *Model, delta int) {
	f.list.move(finishedKeys(f.rows(m)), map[bool]int{true: 1, false: -1}[delta > 0])
}

func (f *finishedFloat) HoverAt(m *Model, x, y int) hoverSpot {
	if m.onPageClose(f, x, y) {
		return m.pageCloseHover(f, x, y)
	}
	_, at := f.finishedButtons(m)
	for _, r := range at {
		if within(r, x, y) {
			return hoverSpot{Rect: r}
		}
	}
	if _, ok := f.rowAt(m, x, y); ok {
		return rowSpot(1, y, m.slotRect(f).W-2)
	}
	return hoverSpot{}
}

func (f *finishedFloat) View(m *Model, w, h int) string {
	plain := lipgloss.NewStyle()
	muted, text := plain.Foreground(m.theme.Muted), plain.Foreground(m.theme.Text)
	inner, room, rows := max(w-2, 1), f.room(m), f.rows(m)
	f.list.top = max(min(f.list.top, f.list.cur, len(rows)-room), f.list.cur-room+1, 0)

	head := "Closing one keeps its conversation: Closed tabs opens it again."
	switch d := f.page.done; {
	case d.closing:
		head = "Checking them again and closing…"
	case d.said != "":
		head = d.said + "."
	}
	body := []string{" " + text.Render(ansi.Truncate(head, inner-2, "…")), ""}
	about := []string{"", ""}
	if len(rows) > 0 {
		says := "Nothing left that InOut can see. It misses files a shell command wrote where no git was used."
		if s := rows[f.list.cur]; s.Unsure != "" {
			says = "InOut can't tell: " + cleanLine(s.Unsure) + "."
		}
		lines := wrapTo(says, inner-2, len(about)+max(room-len(rows), 0)) // a short list leaves it more
		about = append(lines, about[min(len(lines), len(about)):]...)
	}
	for i := range room + 2 - len(about) {
		if at := f.list.top + i; at < len(rows) {
			body = append(body, f.line(m, rows[at], at == f.list.cur, inner))
		} else if i == 0 {
			body = append(body, " "+muted.Render(f.page.done.none()))
		} else {
			body = append(body, "")
		}
	}
	body = append(body, "")
	for _, l := range about {
		body = append(body, " "+muted.Render(l))
	}
	picked, _ := f.picked(m)
	words, _ := f.finishedButtons(m)
	body = append(body, " "+m.chip(words[0], false)+" "+m.chip(words[1], len(picked) > 0))
	return m.frameBox("Ready to close", pageCloseAt(w), w, h, strings.Join(body, "\n"), true)
}

// line is one session: its tick, its name and project, how long it has been
// quiet and what it holds.
func (f *finishedFloat) line(m *Model, s protocol.FinishedSession, on bool, w int) string {
	bg := lipgloss.NewStyle()
	if on {
		bg = bg.Background(m.theme.Selected)
	}
	t, _ := m.tabInfo(s.Tab)
	box := "[ ]"
	if f.isTicked(s) {
		box = "[✓]"
	}
	project := "Top level"
	if t.ProjectID != "" {
		project = cleanWhole(m.projectName(t.ProjectID))
	}
	name := " " + box + " " + cleanWhole(sessionName(m.projects, t))
	if s.Unsure != "" {
		name += " (may be ready)"
	}
	end := fmt.Sprintf(" quiet %-4s%7s ", quietFor(m.now().Sub(time.Unix(s.Last, 0))), gigabytes(s.Memory))
	room := max(w-ansi.StringWidth(end), 0)
	left := bg.Foreground(m.theme.Text).Render(ansi.Truncate(name, room, "…"))
	left += bg.Foreground(m.theme.Muted).Render(" · " + project)
	return fitStyled(left, room, bg) + bg.Foreground(m.theme.Muted).Render(end)
}

// quietFor is a time in its largest whole unit: "45m", "5h", "3d".
func quietFor(d time.Duration) string {
	switch {
	case d < time.Hour:
		return strconv.Itoa(max(int(d/time.Minute), 0)) + "m"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	}
	return strconv.Itoa(int(d/(24*time.Hour))) + "d"
}
