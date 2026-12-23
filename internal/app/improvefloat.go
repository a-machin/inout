package app

// This file is improving a prompt: a float over a Claude session with what's
// typed in its box beside a full brief written from it. Enter has the server
// put the brief in the box, unsent; esc leaves the box as it was. Nothing
// typed here ever reaches Claude.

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

// Where an improveFloat has got to.
type improveStep int

const (
	improveReading improveStep = iota // the draft is being read
	improveWriting                    // the brief is being written
	improveReady                      // the brief is there to take
	improveTaking                     // it's on its way to Claude's box
	improveStuck                      // it can't go on, and why says so
)

const (
	// improveSplit is the inside width from which the draft and the brief go
	// side by side.
	improveSplit = 90
	// sendGuard is how long after a brief lands in the box an enter there is
	// taken for a second press of the one that took it, not for sending it.
	sendGuard = time.Second

	improveLost   = "InOut restarted. Your draft is as it was"
	improveOldEnd = "The InOut server is older than this window. Restart InOut to use this"
)

type improveFloat struct {
	tab, name string
	id        string // of the ask, on every message about it
	step      improveStep
	why       string // what went wrong, in improveReady too when taking failed
	draft     string
	brief     string
	strange   []string
	was, now  [][]markedWord
	shown     time.Time // when the brief came
	scroll    int
}

// openImprove is the improve key: it has the open session's draft improved,
// or puts the float away when it's up.
func (m *Model) openImprove() tea.Cmd {
	if _, up := m.shell.float.(*improveFloat); up {
		return m.CloseFloat()
	}
	id := m.aboutTab()
	if m.openTabFloat() != nil {
		id = m.termID()
	}
	t, ok := m.tabInfo(id)
	if !ok || !hasClaude(t) {
		m.notice = "Only a Claude session has a prompt to improve"
		return nil
	}
	f := &improveFloat{tab: id, name: cleanWhole(sessionName(m.projects, t))}
	f.start(m)
	return m.OpenFloatOver(f)
}

// start has the draft read and improved, afresh.
func (f *improveFloat) start(m *Model) {
	m.reqSeq++
	*f = improveFloat{tab: f.tab, name: f.name, id: "improve-" + strconv.Itoa(m.reqSeq)}
	f.ask(m, protocol.Improve{Do: protocol.ImproveStart})
}

func (f *improveFloat) ask(m *Model, i protocol.Improve) {
	m.send(protocol.Message{Type: protocol.TypeImprove, ID: f.id, Tab: f.tab, Improve: &i})
}

// improveUp is the improve float that's open, on top or under another.
func (m *Model) improveUp() *improveFloat {
	for _, f := range append([]Float{m.shell.float}, m.shell.under...) {
		if i, ok := f.(*improveFloat); ok {
			return i
		}
	}
	return nil
}

// improveArrived is the server's next word on an improvement. One for a
// float that's gone, or an earlier ask, is ignored.
func (m *Model) improveArrived(msg protocol.Message) {
	f, a := m.improveUp(), msg.Improve
	if a == nil {
		return
	}
	if msg.ID != "" && msg.ID == m.takingID {
		tab := m.takingTab
		m.takingID, m.takingTab = "", ""
		if a.State == protocol.ImproveTaken {
			m.briefTab, m.briefAt = tab, m.now()
		}
		if f == nil || f.id != msg.ID { // something closed it: say how it ended
			m.notice = "The brief is in Claude's box, not sent"
			if a.State != protocol.ImproveTaken {
				m.notice = upperFirst(cleanWhole(a.Error))
			}
			return
		}
	}
	if f == nil || msg.ID != f.id {
		return
	}
	switch a.State {
	case protocol.ImproveDraft:
		f.step, f.draft = improveWriting, a.Draft
		f.was, _ = markChanges(a.Draft, a.Draft)
	case protocol.ImproveBrief:
		f.step, f.draft, f.brief, f.strange, f.shown, f.scroll = improveReady, a.Draft, a.Brief, a.Strange, m.now(), 0
		f.was, f.now = markChanges(a.Draft, a.Brief)
	case protocol.ImproveTaken:
		m.takeDownFloats(func(x Float) bool { return x == Float(f) })
		if m.termID() != f.tab { // an agent moved the window meanwhile
			m.stopTyping("The brief is in " + f.name + "'s box, not sent. The window is on another session")
			return
		}
		m.notice = "The brief is in Claude's box, not sent. ctrl+_ there brings your draft back"
	case protocol.ImproveFailed:
		f.failed(a.Error)
	}
}

// failed says why it can't go on. A brief that couldn't be put in the box is
// still there to try again or copy.
func (f *improveFloat) failed(why string) {
	f.why = cleanWhole(upperFirst(why))
	if f.step == improveTaking {
		f.step = improveReady
		return
	}
	f.step = improveStuck
}

// improveRefused is the server refusing the message with id, as one from
// before this does.
func (m *Model) improveRefused(id string) bool {
	f := m.improveUp()
	if f == nil || id == "" || id != f.id {
		return false
	}
	f.failed(improveOldEnd)
	return true
}

// improveReconnected is a new server, which knows nothing of what the last
// one was asked.
func (m *Model) improveReconnected() {
	m.takingID, m.takingTab = "", ""
	f := m.improveUp()
	if f == nil {
		return
	}
	switch f.step {
	case improveReading, improveWriting:
		f.failed(improveLost)
	case improveTaking:
		f.failed("InOut restarted. Look in Claude's box to see whether it has the brief")
	}
}

// secondEnter reports whether k is an enter so soon after a brief landed in
// the box that it's the end of the press that took it. It mustn't send it.
func (m *Model) secondEnter(k string) bool {
	if k != "enter" || m.shell.float != nil && m.openTabFloat() == nil || m.mode != modeTab || m.briefTab == "" || m.termID() != m.briefTab ||
		m.now().Sub(m.briefAt) >= sendGuard {
		return false
	}
	m.briefAt = m.now() // a held key goes on being one
	m.notice = "The brief is in Claude's box. Enter again sends it"
	return true
}

func (f *improveFloat) busy() bool {
	return f.step == improveReading || f.step == improveWriting || f.step == improveTaking
}

func (*improveFloat) Name() string                       { return string(keys.ImprovePrompt) }
func (*improveFloat) Rect(_ *Model, window, _ Rect) Rect { return FloatFrame(window) }
func (*improveFloat) Dims() bool                         { return true }

func (f *improveFloat) Closed(m *Model) {
	if f.step == improveReading || f.step == improveWriting {
		f.ask(m, protocol.Improve{Do: protocol.ImproveStop})
	}
}

func (f *improveFloat) Hints(*Model) []Hint {
	switch f.step {
	case improveReady:
		return []Hint{{Key: "⏎", Label: "use the brief", Press: "enter"}, {Key: "esc", Label: "keep mine", Press: "esc"},
			{Key: "↑↓", Label: "scroll"}, {Key: "y", Label: "copy the brief", Press: "y"}}
	case improveTaking:
		return nil
	case improveStuck:
		return []Hint{{Key: "r", Label: "try again", Press: "r"}, {Key: "esc", Label: "close", Press: "esc"}}
	}
	return []Hint{{Key: "esc", Label: "cancel", Press: "esc"}}
}

func (f *improveFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	if f.step == improveTaking {
		return true, nil // Claude can't take keys either until it has the brief
	}
	key := k.String()
	switch key {
	case "esc":
		return true, m.CloseFloat()
	case "enter":
		if f.step == improveReady && m.now().Sub(f.shown) >= offerArm {
			if !m.listed(f.tab) {
				f.failed("That session has ended. y copies the brief")
				f.step = improveReady
				return true, nil
			}
			f.step, f.why = improveTaking, ""
			m.takingID, m.takingTab = f.id, f.tab
			f.ask(m, protocol.Improve{Do: protocol.ImproveTake, Draft: f.draft, Brief: f.brief})
		}
		return true, nil
	case "y":
		if f.step == improveReady {
			m.writeClipboard(f.brief, nil)
		}
		return true, nil
	case "r":
		if f.step == improveStuck {
			f.start(m)
		}
		return true, nil
	}
	move, n, ok := m.nav.Feed(key)
	if !ok {
		return m.nav.Pending(), nil
	}
	page := max(1, m.slotRect(f).H-4)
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

// Paste goes nowhere: there's nothing to type in here, and it isn't for the
// session under it.
func (*improveFloat) Paste(m *Model, _ string) bool {
	m.notice = "Not pasted: close this first"
	return true
}

func (*improveFloat) Mouse(*Model, BlockMouse) tea.Cmd { return nil }

func (f *improveFloat) Wheel(m *Model, delta int) {
	r := m.slotRect(f)
	top, body, foot := f.parts(m, max(r.W-4, 2))
	f.scroll = max(0, min(f.scroll+delta, len(body)-max(1, r.H-2-len(top)-len(foot))))
}

// parts is the float's rows, w cells wide: the headings, what scrolls and
// what's under it.
func (f *improveFloat) parts(m *Model, w int) (top, body, foot []string) {
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	was := markStyles{plain: text, changed: lipgloss.NewStyle().Foreground(m.theme.NeedsYou).Strikethrough(true), asks: text}
	now := markStyles{plain: text, changed: lipgloss.NewStyle().Foreground(m.theme.Done),
		asks: lipgloss.NewStyle().Foreground(m.theme.Accent).Bold(true)}

	wait := map[improveStep]string{improveReading: "Reading your draft…", improveWriting: "Writing the brief…",
		improveTaking: "Putting the brief in Claude's box…"}[f.step]
	if wait != "" {
		wait = lipgloss.NewStyle().Foreground(m.theme.Focus).Render(m.workingMark() + " " + wait)
	}
	warn := func(s string) {
		for _, l := range strings.Split(ansi.Wrap(s, w, ""), "\n") {
			foot = append(foot, lipgloss.NewStyle().Foreground(m.theme.NeedsYou).Render(l))
		}
	}
	if f.why != "" {
		warn(f.why)
	}
	if len(f.strange) > 0 {
		warn("Not in your draft or this session: " + cleanWhole(strings.Join(f.strange, ", ")))
	}
	if f.step == improveTaking {
		foot = append(foot, wait)
	}
	if len(foot) > 0 {
		foot = append([]string{""}, foot...)
	}

	if f.draft == "" { // nothing to show but how it's going
		if f.step == improveStuck {
			return nil, foot[1:], nil
		}
		return nil, []string{wait}, foot
	}
	brief := func(w int) []string {
		if f.brief == "" {
			return []string{wait}
		}
		return wrapMarked(f.now, w, now)
	}
	const mine, theirs = "YOUR DRAFT", "BRIEF"
	if w < improveSplit {
		body = append([]string{muted.Render(theirs)}, brief(w)...)
		body = append(body, "", muted.Render(mine))
		return nil, append(body, wrapMarked(f.was, w, was)...), foot
	}
	half := (w - 3) / 2
	rule := lipgloss.NewStyle().Foreground(m.theme.Border).Render(" │ ")
	left, right := wrapMarked(f.was, half, was), brief(w-3-half)
	for i := range max(len(left), len(right), m.slotRect(f).H-3-len(foot)) { // the rule goes all the way down
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		body = append(body, fit(l, half)+rule+r)
	}
	return []string{fit(muted.Render(mine), half) + rule + muted.Render(theirs)}, body, foot
}

// questions is how many the brief leaves A to answer.
func (f *improveFloat) questions() int { return strings.Count(f.brief, "(Question:") }

func (f *improveFloat) View(m *Model, w, h int) string {
	if w < 5 || h < 3 {
		return boxed("", w, h)
	}
	top, body, foot := f.parts(m, w-4)
	page := max(h-2-len(top)-len(foot), 1)
	f.scroll = max(0, min(f.scroll, len(body)-page))
	more := len(body) - f.scroll - page
	body = body[f.scroll:min(len(body), f.scroll+page)]
	for len(body) < page {
		body = append(body, "")
	}
	var note []string
	if n := f.questions(); n > 0 {
		note = append(note, plural(n, "question")+" to fill in")
	}
	if f.step == improveReady && f.brief == f.draft {
		note = append(note, "nothing to change")
	}
	if more > 0 {
		note = append(note, "↓ "+strconv.Itoa(more)+" more")
	}
	rows := append(append(top, body...), foot...)
	for i := range rows {
		rows[i] = " " + rows[i]
	}
	return m.frameBox("Improve prompt · "+f.name, strings.Join(note, " · "), w, h, strings.Join(rows, "\n"), true)
}
