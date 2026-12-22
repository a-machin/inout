package app

// This file is peek: a look at a session, over what A is doing, without
// going there. It shows what the session says about itself and the last
// lines of its terminal, and reads only: nothing is focused, resized or
// marked read.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/keys"
)

// peekFloat is peek in the float slot.
type peekFloat struct {
	ids []string // the sessions of the list it was opened from, j and k's
	at  int
}

// openPeek shows session id, one of the list ids.
func (m *Model) openPeek(ids []string, id string) tea.Cmd {
	at := slices.Index(ids, id)
	if at < 0 {
		return nil
	}
	return m.OpenFloatOver(&peekFloat{ids: ids, at: at})
}

func (f *peekFloat) tab() string { return f.ids[f.at] }

func (f *peekFloat) Name() string                     { return "peek" }
func (f *peekFloat) Dims() bool                       { return true }
func (f *peekFloat) Rect(_ *Model, _, term Rect) Rect { return FloatMedium(term) }
func (f *peekFloat) Closed(*Model)                    {}
func (f *peekFloat) Mouse(*Model, BlockMouse) tea.Cmd { return nil }
func (f *peekFloat) snapshotTabs(*Model) []string     { return []string{f.tab()} }

func (f *peekFloat) Hints(m *Model) []Hint {
	move := "j/k"
	if !m.set.Vim {
		move = "↑/↓"
	}
	return []Hint{{Key: "⏎", Label: "open", Press: "enter"}, {Key: move, Label: "next"}, {Key: "esc", Label: "close", Press: "esc"}}
}

func (f *peekFloat) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc", "space", "q":
		return true, m.CloseFloat()
	case "enter":
		return true, m.openSession(f.tab())
	case "down", "j":
		if k.String() == "j" && !m.set.Vim {
			return true, nil
		}
		f.at = min(f.at+1, len(f.ids)-1)
		return true, nil
	case "up", "k":
		if k.String() == "k" && !m.set.Vim {
			return true, nil
		}
		f.at = max(f.at-1, 0)
		return true, nil
	}
	return false, nil
}

// openSession goes to session id: one that's waiting as the waiting rows do,
// and any other in the terminal.
func (m *Model) openSession(id string) tea.Cmd {
	m.closeFloats()
	if slices.ContainsFunc(m.waitingSessions(), func(s waitingSession) bool { return s.tab.ID == id }) || !m.isTab(id) {
		return m.goToWaitingTab(id)
	}
	cmd := m.SelectTab(id)
	m.Focus(BlockTerminal)
	return cmd
}

func (f *peekFloat) View(m *Model, w, h int) string {
	t, ok := m.toastTab(f.tab())
	if !ok {
		return m.frameBox("Gone", "read only", w, h, " That session has closed.", true)
	}
	inner := max(w-4, 1)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	text := lipgloss.NewStyle().Foreground(m.theme.Text)
	now := m.now()
	body := []string{" " + stateLine(m.theme, sessionFacts{Tab: t, Now: now}).fit(inner).render()}
	what := cleanWhole(t.NeedsYou)
	if what == "" {
		what = cleanWhole(t.Look)
	}
	a := accountOf(t)
	if what == "" && a.Now != "" {
		what = nowLabel(a, now) + a.Now
	}
	if what == "" {
		what = a.Summary
	}
	for _, line := range wrapTo(what, inner, 3) {
		body = append(body, " "+text.Render(line))
	}
	body = append(body, lipgloss.NewStyle().Foreground(m.theme.Border).Render(strings.Repeat("─", max(w-2, 0))))
	room := max(h-2-len(body), 0)
	lines, held := m.snaps.lines[f.tab()]
	switch {
	case !held:
		body = append(body, " "+muted.Render("Fetching its screen…"))
	case len(lines) == 0:
		body = append(body, " "+muted.Render("Nothing on its screen"))
	default:
		for _, l := range lines[max(len(lines)-room, 0):] {
			body = append(body, " "+text.Render(cut(l, inner)))
		}
	}
	title := cleanWhole(sessionName(m.projects, t))
	if t.ProjectID != "" {
		title += " · " + cleanWhole(m.projectName(t.ProjectID))
	}
	return m.frameBox(title, "read only", w, h, strings.Join(body, "\n"), true)
}

// peekHint is the key that peeks a session row, for the bottom bar.
var peekHint = Hint{Key: "space", Label: "peek", Action: keys.ListFold}
