package app

// This file is what happens in a project's own row in column 1: naming a
// new project, renaming one, and asking before archiving one. While a row
// is up it has every key; enter or y goes ahead, esc leaves things as they
// were.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/textbox"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/AaronMachin/inout/internal/work"
)

type editKind int

const (
	editNew editKind = iota
	editRename
	editArchive
	editAddAgent // a main agent for the repo whose heading it is
)

// rowEdit is a row being typed in or asked about.
type rowEdit struct {
	kind    editKind
	row     string // the key of the row it's in
	project string // "" for a new one; for a main agent, one of the repo's
	name    string // the project's name as it was
	box     *textbox.Box
	back    BlockID // where focus goes after it, for a question asked from column 2
}

// pendingMade is a project asked for with message id: its name, the
// projects there were, so the new one is known when it comes, and the block
// the keys went back to. tab is its main agent, once the server has said.
type pendingMade struct {
	id, name string
	tab      string
	known    map[string]bool
	at       time.Time
	from     BlockID
}

// madeWait is how long after asking a new project still opens when it
// comes; later, A has moved on.
const madeWait = 30 * time.Second

const newPrompt = "New project: "

// startNew puts a row to name a new project in under No repo.
func (b *projectsBlock) startNew(m *Model) tea.Cmd {
	b.list.seen = -1 // scroll to it, wherever the wheel had gone
	b.edit = &rowEdit{kind: editNew, row: newRow, box: textbox.New(textbox.Opts{SingleLine: true}), back: BlockProjects}
	return nil
}

// newProject is New project picked from the palette: the row to name it in,
// in column 1, and esc goes back to the block the user was in.
func (m *Model) newProject() tea.Cmd {
	m.leaveSearch()
	from := m.FocusedBlock()
	m.Focus(BlockProjects)
	if m.FocusedBlock() != BlockProjects {
		m.notice = m.columnsHidden()
		return nil
	}
	b := m.shell.projects
	cmd := b.startNew(m)
	b.edit.back = from
	return cmd
}

// startRename turns project row r into a field holding its name.
func (b *projectsBlock) startRename(m *Model, r col1Row) tea.Cmd {
	name := unseen.TypedLine(m.projectInfo(r.Project).Name) // as it is, not as it's drawn
	box := textbox.New(textbox.Opts{SingleLine: true})
	box.SetValue(name)
	b.list.seen = -1 // scroll to it, wherever the wheel had gone
	b.edit = &rowEdit{kind: editRename, row: r.key(), project: r.Project, name: name, box: box, back: BlockProjects}
	return nil
}

// startArchive asks on row r whether to archive its project, the bottom bar
// naming the sessions that would stop, then the shells with something running
// in them.
func (b *projectsBlock) startArchive(m *Model, r col1Row, back BlockID) tea.Cmd {
	b.list.seen = -1 // scroll to it, wherever the wheel had gone
	b.edit = &rowEdit{kind: editArchive, row: r.key(), project: r.Project, name: r.Label, back: back}
	var running []string
	for _, t := range m.allTabs {
		if t.ProjectID != r.Project || !slices.Contains([]string{"working", "needs_you", "error", "paused"}, t.State) {
			continue
		}
		name := t.Key
		if h := harnessWord(m.projects, t); h != "" {
			name = h
		} else if name == "" || name == "main" {
			name = cleanLine(t.Name)
		}
		running = append(running, name)
	}
	for _, t := range m.floats {
		if t.FloatShell && t.ProjectID == r.Project && t.Running {
			running = append(running, cleanLine(t.Name))
		}
	}
	var says []string
	if r.Kind == col1Repo && !r.Alone {
		says = append(says, "the projects under it stay")
	}
	if len(running) > 0 {
		says = append(says, "stops "+strings.Join(running, ", "))
	}
	if using := usedElsewhere(m.projectInfo(r.Project)); using != "" {
		says = slices.Insert(says, 0, using) // first, as the line is cut at its end
	}
	// Leave room in the bottom bar for the y and n after it.
	m.notice = ansi.Truncate(strings.Join(says, " · "), max(m.shellLayout().Bar.W-24, 10), "…")
	return nil
}

// usedElsewhere is who loses a dev server when p is archived, or "".
func usedElsewhere(p protocol.ProjectInfo) string {
	if len(p.ServersUsedBy) == 0 {
		return ""
	}
	return "stops a dev server used by " + cleanLine(strings.Join(p.ServersUsedBy, ", "))
}

// startAddAgent asks on r, the heading of a repo with no project of its own,
// whether to add a main agent, which makes it one: that starts a Claude, so a
// stray click mustn't. Where its project is archived it says that instead.
func (b *projectsBlock) startAddAgent(m *Model, r col1Row) {
	if home, ok := m.homeOf(r.Repo); ok {
		m.notice = cleanLine(home.Name) + " is archived: u on it under Archived restores it"
		return
	}
	if m.shell.repoAsk.repo == r.Repo {
		m.notice = "Adding a main agent…"
		return
	}
	i := slices.IndexFunc(m.projects, func(p protocol.ProjectInfo) bool { return !p.Archived && repoOf(p) == r.Repo })
	if i < 0 {
		return
	}
	b.list.seen = -1 // scroll to it, wherever the wheel had gone
	b.edit = &rowEdit{kind: editAddAgent, row: r.key(), project: m.projects[i].ID, name: r.Label, back: BlockProjects}
}

// archiveFrom asks about archiving the window's project from block back,
// moving focus to the project's row for the answer.
func (b *projectsBlock) archiveFrom(m *Model, back BlockID) tea.Cmd {
	if m.shell.scope != ScopeProject || m.viewed() == "" || m.shell.col1 != nil {
		m.notice = "Only a project can be archived"
		return nil
	}
	for _, r := range m.col1AllRows() {
		if !r.isProject() || r.Project != m.viewed() {
			continue
		}
		m.unfoldFor(r)
		m.Focus(BlockProjects)
		return b.startArchive(m, r, back)
	}
	return nil
}

// naming reports whether a project's name is being typed, putting the row
// back first when its project has gone.
func (b *projectsBlock) naming(m *Model) bool {
	if b.edit == nil || b.edit.box == nil {
		return false
	}
	if !slices.ContainsFunc(cursorRows(m.col1Shown()), func(r row) bool { return r.key == b.edit.row }) {
		b.edit = nil
	}
	return b.edit != nil
}

// Key has every key while a row is up, and none otherwise.
func (b *projectsBlock) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	if b.edit == nil {
		return false, nil
	}
	s := k.String()
	if b.edit.box == nil {
		if s == "y" || s == "Y" {
			return true, b.editDo(m, keys.ListOpen)
		}
		return true, b.editDo(m, keys.ListBack)
	}
	switch s {
	case "enter", "ctrl+m":
		return true, b.editDo(m, keys.ListOpen)
	case "esc":
		return true, b.editDo(m, keys.ListBack)
	}
	_, cmd := b.edit.box.Update(k)
	return true, cmd
}

// Paste puts text in the name being typed. A question takes no paste, and
// swallows it.
func (b *projectsBlock) Paste(m *Model, text string) bool {
	if b.edit == nil {
		return false
	}
	if b.edit.box != nil {
		b.edit.box.Update(tea.PasteMsg{Content: text})
	}
	return true
}

// editDo ends the row: list-open goes ahead with it, list-back drops it,
// and anything else (a hint's, as keys don't get here) leaves it up.
func (b *projectsBlock) editDo(m *Model, a keys.Action) tea.Cmd {
	e := b.edit
	switch a {
	case keys.ListOpen:
		if e.box != nil {
			if err := work.NameTooLong(unseen.TypedLine(e.box.Value())); err != nil {
				m.notice = upperFirst(err.Error())
				return nil
			}
		}
		b.submit(m, e)
	case keys.ListBack:
	default:
		return nil
	}
	b.edit = nil
	if e.kind == editNew {
		b.home(m, m.col1Shown()) // the row it was on has gone
	}
	m.Focus(e.back)
	return nil
}

// submit asks the server for what row e says.
func (b *projectsBlock) submit(m *Model, e *rowEdit) {
	if e.kind == editAddAgent {
		m.makeRepoAgentFor(m.projectInfo(e.project))
		return
	}
	if e.kind == editArchive {
		m.send(protocol.Message{Type: protocol.TypeArchiveProject, Project: e.project})
		return
	}
	name := unseen.TypedLine(e.box.Value()) // as the server keeps it (projectMade)
	if name == "" || name == e.name {
		return
	}
	if e.kind == editRename {
		m.send(protocol.Message{Type: protocol.TypeRenameProject, Project: e.project, Name: name})
		return
	}
	m.letFixedGo()
	known := map[string]bool{}
	for _, p := range m.projects {
		known[p.ID] = true
	}
	m.askSeq++
	b.made = &pendingMade{id: "made-" + strconv.Itoa(m.askSeq), name: name, known: known, at: m.now(), from: e.back}
	m.tabAsked(b.made.id)
	m.send(protocol.Message{Type: protocol.TypeNewProject, ID: b.made.id, Name: name})
}

// projectMade opens the project A asked for once the server has made it and
// moved the window to its harness: column 1 is on it and its harness has the
// keys.
func (m *Model) projectMade() tea.Cmd {
	b := m.shell.projects
	if b.made == nil {
		return nil
	}
	if m.now().Sub(b.made.at) > madeWait {
		b.made = nil
		return nil
	}
	if b.made.tab != "" && !m.isTab(b.made.tab) {
		b.made, m.notice = nil, newTabEnded
		return nil
	}
	for _, p := range m.projects {
		if p.Main == "" || m.focused != p.Main {
			continue
		}
		if m.answersNew() {
			if p.Main != b.made.tab {
				continue
			}
			m.askCame(b.made.id, p.Main)
		} else if b.made.known[p.ID] || p.Name != b.made.name {
			continue // and what was typed for it is dropped: the name is a guess
		}
		b.made = nil
		if b.edit != nil || m.searching() != nil || m.shell.float != nil && m.midTyping() {
			return nil // A is typing in another row, in search or in another float: leave the keys there
		}
		if m.col1Folded[repoRow(p.Repo)] {
			m.col1Fold(repoRow(p.Repo))
		}
		m.shell.scope = ScopeProject
		b.list.find(cursorRows(m.col1Shown()), projectRow(p.ID))
		return m.GoToFixed(p.ID, "harness")
	}
	return nil
}

// draw is the row, w cells wide, on the selected background.
func (e *rowEdit) draw(m *Model, w int) string {
	if e.kind == editAddAgent {
		room := w - ansi.StringWidth(" Main agent for ? y / n")
		return col1Line{selected: true, name: seg{text: "Main agent for " + ansi.Truncate(e.name, max(room, 1), "…") + "? y / n", fg: m.theme.Text}}.draw(m, w)
	}
	if e.kind == editArchive {
		// Its answers are part of the question, as in a yes/no box.
		room := w - ansi.StringWidth(" Archive ? y / n")
		l := col1Line{selected: true, name: seg{text: "Archive " + ansi.Truncate(e.name, max(room, 1), "…") + "? y / n", fg: m.theme.Text}}
		return l.draw(m, w)
	}
	prompt := ""
	// The box keeps a cell for its cursor. A name too long to sit after
	// the prompt has the row to itself.
	room := w - 3
	if e.kind == editNew && ansi.StringWidth(newPrompt+e.box.Value()) < room {
		prompt = newPrompt
	}
	text := lipgloss.NewStyle().Foreground(m.theme.Muted).Background(m.theme.Selected).Render("   "+prompt) +
		lipgloss.NewStyle().Foreground(m.theme.Text).Background(m.theme.Selected).Render(fit(ansi.Strip(e.box.View(room-ansi.StringWidth(prompt))), room-ansi.StringWidth(prompt)))
	return fit(text, w)
}

// hints are the bottom bar's buttons while the row is up.
func (e *rowEdit) hints() []Hint {
	yes, no := [2]string{"⏎", "create"}, [2]string{"esc", "cancel"}
	switch e.kind {
	case editRename:
		yes[1] = "rename"
	case editArchive:
		yes, no = [2]string{"y", "archive"}, [2]string{"n", "keep it"}
	case editAddAgent:
		yes, no = [2]string{"y", "add main agent"}, [2]string{"n", "not now"}
	}
	return []Hint{{Key: yes[0], Label: yes[1], Action: keys.ListOpen}, {Key: no[0], Label: no[1], Action: keys.ListBack}}
}
