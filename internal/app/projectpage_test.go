package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// projectSays has the server send project id's settings, read from what its
// own file and the main one hold.
func projectSays(t *testing.T, h *harness, id string, values ...settings.Value) {
	t.Helper()
	var all []settings.Value
	for _, s := range settings.ProjectList() {
		v := settings.Value{Name: s.Name, Value: s.Default(), From: settings.FromDefault}
		if s.Name == "agent" {
			v.Value = "claude" // as the server has it
		}
		for _, given := range values {
			if given.Name == s.Name {
				v = given
			}
		}
		all = append(all, v)
	}
	h.server(protocol.Message{Type: protocol.TypeProjectSettings, ProjectSettings: []protocol.ProjectSettings{{ID: id, Name: "Panes", Settings: all}}})
}

// ownRow is pageRow for the project's setting labelled label.
func ownRow(t *testing.T, h *harness, label string) string {
	t.Helper()
	for i, r := range h.m.settingsPage.rows {
		if r.label == label && r.project != "" {
			return ansi.Strip(h.m.placeListLine(placeLine{row: i}, 50))
		}
	}
	t.Fatalf("the project has no setting %q", label)
	return ""
}

// clickOn clicks at cells past the start of text, where the settings show it.
func clickOn(t *testing.T, h *harness, text string, at int) {
	t.Helper()
	in := h.m.openScope().Inner(h.m)
	for y, l := range pageLines(t, h) {
		if i := strings.LastIndex(l, text); i >= 0 {
			h.clicked(in.X+ansi.StringWidth(l[:i])+at, in.Y+y)
			return
		}
	}
	t.Fatalf("no %q in\n%s", text, strings.Join(pageLines(t, h), "\n"))
}

func own(name string, v any) settings.Value {
	return settings.Value{Name: name, Value: v, From: settings.FromProject, Project: v}
}

func ofMain(name string, v any) settings.Value {
	return settings.Value{Name: name, Value: v, From: settings.FromMain, Main: v}
}

// projectPage is a window on project p with its settings page open.
func projectPage(t *testing.T, values ...settings.Value) *harness {
	t.Helper()
	tabs, projects := planned()
	h := colWindow(t, tabs, projects, "p")
	projectSays(t, h, "p", values...)
	h.press("ctrl+b", ".")
	if p := h.m.settingsPage; !h.m.placeShowing() || p.here != "p" || p.group != groupProject {
		t.Fatal("prefix . didn't open the project's settings")
	}
	h.srv.take()
	return h
}

// sentSet is the one change the page has sent since the last look.
func sentSet(t *testing.T, h *harness) protocol.Message {
	t.Helper()
	var got []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeProjectSet {
			got = append(got, m)
		}
	}
	if len(got) != 1 {
		t.Fatalf("it sent %+v, want one change", got)
	}
	return got[0]
}

func wantSet(t *testing.T, h *harness, name, text string, clear bool) protocol.Message {
	t.Helper()
	m := sentSet(t, h)
	if m.Project != "p" || m.Name != name || m.Text != text || m.Clear != clear || m.ID == "" {
		t.Fatalf("it sent %+v, want %s %q, clear %v", m, name, text, clear)
	}
	return m
}

func pageText(t *testing.T, h *harness) string { return strings.Join(pageLines(t, h), "\n") }

func wantSaid(t *testing.T, what, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("%s: %q doesn't say %q", what, got, w)
		}
	}
}

func TestProjectPageSaysWhereEachValueComesFrom(t *testing.T) {
	h := projectPage(t, own("agent", "codex"), ofMain("notify", false), own("sleepAfterHours", float64(0)))
	text := pageText(t, h)
	wantSaid(t, "the list", text, "ITS OWN", "FROM THE MAIN SETTINGS")
	wantSaid(t, "agent", ownRow(t, h, "Agent for new sessions"), "* Agent", "codex")
	wantSaid(t, "notify", ownRow(t, h, "Desktop notifications"), "  Desktop", "off")
	wantSaid(t, "archive", ownRow(t, h, "Archive projects"), "after 24 hours idle")
	if strings.Index(text, " Agent ") > strings.Index(text, "FROM THE MAIN") || strings.Index(text, "Desktop notifications") < strings.Index(text, "FROM THE MAIN") {
		t.Errorf("under the wrong heading:\n%s", text)
	}
	wantSaid(t, "about", ownRow(t, h, "What it's for"), "nothing written yet")
	wantSaid(t, "colour", ownRow(t, h, "Colour"), "no colour")
	goToRow(t, h, "Put sessions to sleep")
	wantSaid(t, "under sleep", foot(t, h), "This project's own.", "Without it never, the default", "Use main settings")
	goToRow(t, h, "Desktop notifications")
	wantSaid(t, "under notify", foot(t, h), "From the main settings")
}

func TestProjectPagePutsOneBack(t *testing.T) {
	v := own("sleepAfterHours", float64(6))
	v.Main = float64(48)
	h := projectPage(t, v)
	goToRow(t, h, "Put sessions to sleep")
	wantSaid(t, "under it", foot(t, h), "Without it after 48 hours idle, from the main settings")
	h.press("enter", "ctrl+u", "enter")
	wantSet(t, h, "sleepAfterHours", "", true)
	projectSays(t, h, "p", ofMain("sleepAfterHours", float64(48)))
	wantSaid(t, "once back", ownRow(t, h, "Put sessions to sleep"), "  Put sessions to sleep", "after 48 hours idle")
	h.press("u")
	if got := h.srv.take(); len(got) != 0 {
		t.Errorf("u on one that isn't its own sent %+v", got)
	}
}

func TestProjectPageChangesEachKind(t *testing.T) {
	h := projectPage(t)
	goToRow(t, h, "Desktop notifications")
	h.press("right")
	wantSet(t, h, "notify", "false", false)
	goToRow(t, h, "Archive projects")
	h.press("left")
	wantSet(t, h, "archiveAfterHours", "0", false)
	goToRow(t, h, "Colour")
	h.press("right")
	wantSet(t, h, "colour", theme.RepoColours[0], false)
	goToRow(t, h, "Model for new sessions")
	h.press("enter")
	h.typed("fast")
	h.press("enter")
	wantSet(t, h, "model", "fast", false)
}

// A colour that isn't one is said, and what was typed stays to be put right.
func TestProjectPageTypedColour(t *testing.T) {
	h := projectPage(t)
	goToRow(t, h, "Colour")
	h.press("enter")
	h.m.settingsPage.on = len(h.m.rowNow().choices) // another colour
	h.press("enter")
	h.typed("teal")
	h.press("enter")
	if got := h.srv.take(); len(got) != 0 {
		t.Fatalf("it sent %+v", got)
	}
	wantSaid(t, "the refusal", foot(t, h), `"teal" isn't a colour`)
	wantSaid(t, "the box", foot(t, h), "› teal")
	h.press("ctrl+u")
	h.typed("88C0D0")
	h.press("enter")
	m := wantSet(t, h, "colour", "#88c0d0", false)
	h.server(protocol.Message{Type: protocol.TypeProjectSet, ID: m.ID})
	projectSays(t, h, "p", own("colour", "#88c0d0"))
	if h.m.settingsPage.typing() {
		t.Error("the box stayed up")
	}
	wantSaid(t, "the row", ownRow(t, h, "Colour"), "* Colour", "■ #88c0d0")
}

func TestProjectPageWarnsOfAStateColour(t *testing.T) {
	h := projectPage(t, own("colour", theme.Keys(theme.Default())["needsYou"]))
	goToRow(t, h, "Colour")
	wantSaid(t, "under it", foot(t, h), `"needs you"`)
}

// The server's own words are shown when it refuses a name, which stays typed.
func TestProjectPageRefusedName(t *testing.T) {
	h := projectPage(t)
	goToRow(t, h, "Name")
	h.press("enter")
	h.typed(" two\u3000")
	h.press("enter")
	m := sentSet(t, h)
	if m.Name != "name" || !strings.HasSuffix(m.Text, " two\u3000") {
		t.Fatalf("it sent %+v", m)
	}
	h.server(protocol.Message{Type: protocol.TypeError, ID: m.ID, Text: `another project is called "Panes two"`})
	wantSaid(t, "the refusal", foot(t, h), `another project is called "Panes two"`)
	wantSaid(t, "the box", foot(t, h), " two")
	if h.m.settingsPage.input == nil {
		t.Error("what was typed went")
	}
}

func TestProjectPageAboutIsTypedUnderTheRows(t *testing.T) {
	h := projectPage(t, own("about", "Panes."))
	goToRow(t, h, "What it's for")
	h.press("enter")
	long := " " + strings.Repeat("Side by side in one window. ", 6)
	h.typed(long)
	if got := foot(t, h); strings.Count(got, "Side by side") < 6 {
		t.Errorf("the box shows %q", got)
	}
	h.press("enter")
	m := sentSet(t, h)
	if m.Name != "about" || m.Text != strings.TrimSpace("Panes."+long) {
		t.Fatalf("it sent %+v", m)
	}
	h.press("esc")
	if h.m.settingsPage == nil || h.m.settingsPage.typing() {
		t.Error("esc should only close the box")
	}
}

// Emptied, it's meant to be empty, which isn't the same as not set.
func TestProjectPageEmptiedAbout(t *testing.T) {
	h := projectPage(t, own("about", "P"))
	goToRow(t, h, "What it's for")
	h.press("enter", "backspace", "enter")
	wantSet(t, h, "about", "", false)
}

// A second window changed it, or an agent did: an open page follows.
func TestProjectPageFollowsAChangeElsewhere(t *testing.T) {
	h := projectPage(t)
	projectSays(t, h, "p", own("colour", "#7dcfff"), own("agent", "codex"))
	wantSaid(t, "agent", ownRow(t, h, "Agent for new sessions"), "* Agent", "codex")
	if h.m.projectColour("p") == nil {
		t.Error("the project has no colour")
	}
}

func TestProjectPageOfARepoAndTheTopLevel(t *testing.T) {
	h := colWindow(t, nil, []protocol.ProjectInfo{{ID: "p", Name: "Old name", Repo: "/src/panes", Home: "/src/panes"}}, "p")
	h.press("ctrl+b", ".")
	wantSaid(t, "the name", ownRow(t, h, "Name"), "panes")
	if got := (settingRow{key: "repo"}).fit("/a/long/way/down/to/panes", 9); got != "…to/panes" {
		t.Errorf("a repo's folder is cut to %q", got)
	}
	wantSaid(t, "archiving", ownRow(t, h, "Archive projects"), "never")
	h.srv.take()
	goToRow(t, h, "Name")
	h.press("enter", "enter")
	if h.m.settingsPage.typing() || len(h.srv.take()) != 0 {
		t.Error("a repo's own project can be renamed")
	}
	h.press("esc", "esc", "esc", "ctrl+b", ".")
	if h.m.placeShowing() {
		t.Fatal("prefix . didn't close it")
	}
	h.m.openProjectSettings("")
	if p := h.m.settingsPage; !h.m.placeShowing() || p.group == groupProject || !strings.Contains(h.m.notice, "no project here") {
		t.Errorf("the top level gave %+v and said %q", p, h.m.notice)
	}
}

// Column 1 marks a project with a colour, and nothing else about its row
// moves. The rest look as they did.
func TestColumn1MarksAProjectsColour(t *testing.T) {
	projects := []protocol.ProjectInfo{{ID: "a", Name: "Alpha", Repo: "/src/x"}, {ID: "b", Name: "Beta", Repo: "/src/x"}}
	h := colWindow(t, nil, projects, "a")
	draw := func() []string { return strings.Split(ansi.Strip(h.m.shell.projects.View(h.m, 30, 20, false)), "\n") }
	was := draw()
	projectSays(t, h, "b", own("colour", "#7dcfff"))
	now := draw()
	for i := range was {
		if strings.Contains(was[i], "Beta") {
			if want := strings.Replace(was[i], "   ", " "+projectMark+" ", 1); now[i] != want {
				t.Errorf("it reads %q, want %q", now[i], want)
			}
		} else if was[i] != now[i] {
			t.Errorf("%q became %q", was[i], now[i])
		}
	}
}

func TestProjectSettingsIsInTheMenuAndThePalette(t *testing.T) {
	h := projectPage(t)
	h.press("esc", "esc")
	if a, _ := h.m.keymap.AfterPrefix("."); a != keys.ProjectSettings {
		t.Errorf("prefix . is %q", a)
	}
	h.press("ctrl+alt+p")
	h.typed("project settings")
	h.press("enter")
	if p := h.m.settingsPage; !h.m.placeShowing() || p.here != "p" || p.group != groupProject {
		t.Error("the palette's row didn't open it")
	}
}

// By mouse alone, the project's name at the top of column 2 is the way in.
func TestClickOnAProjectsNameOpensItsSettings(t *testing.T) {
	tabs, projects := planned()
	h := colWindow(t, tabs, projects, "p")
	r, _ := h.m.blockRect(BlockList)
	name := h.m.projectName("p")
	h.point(r.X+2, r.Y+1)
	if got := h.lit(); got != name {
		t.Errorf("the pointer on the name lights %q", got)
	}
	had := h.m.shell.focus
	h.update(tea.MouseClickMsg{X: r.X + 2, Y: r.Y + 1, Button: tea.MouseLeft})
	if p := h.m.settingsPage; !h.m.placeShowing() || p.here != "p" || p.group != groupProject {
		t.Fatalf("a click on %q opened %+v", name, p)
	}
	if h.m.shell.focus != had {
		t.Errorf("the keys went from %v to %v", had, h.m.shell.focus)
	}
}

// Enter on Colour has dials under the rows. They follow what's typed, and the
// box follows them.
func TestProjectPageMixesAColour(t *testing.T) {
	h := projectPage(t, own("colour", "#88c0d0"))
	goToRow(t, h, "Colour")
	h.press("enter")
	h.m.settingsPage.on = len(h.m.rowNow().choices)
	h.press("enter")
	p := h.m.settingsPage
	if got := foot(t, h); !strings.Contains(ansi.Strip(got), "Hue") || !strings.Contains(ansi.Strip(got), "Strength") {
		t.Fatalf("under the rows: %q", got)
	}
	h.press("tab", "right")
	if got := p.input.Value(); got == "#88c0d0" || got != p.mix.hex() || p.mix.on != dialLight {
		t.Errorf("the box has %q with the dials at %s", got, p.mix.hex())
	}
	h.press("ctrl+u")
	h.typed(theme.Keys(theme.Default())["needsYou"])
	if got := ansi.Strip(foot(t, h)); !strings.Contains(got, `"needs you"`) {
		t.Errorf("nothing warns of it: %q", got)
	}
	// By mouse: a cell of the first dial.
	clickOn(t, h, "Hue", dialLabelW+3)
	if p.mix.on != dialHue || p.mix.at[dialHue] != 3 || p.input.Value() != p.mix.hex() {
		t.Errorf("the click left dial %d at %v, and the box %q", p.mix.on, p.mix.at, p.input.Value())
	}
	want := p.mix.hex()
	h.press("enter")
	wantSet(t, h, "colour", want, false)
}

func setAnswered(h *harness, m protocol.Message) {
	h.server(protocol.Message{Type: protocol.TypeProjectSet, ID: m.ID})
}

// An answer only closes the box it's about, as it was sent.
func TestALateAnswerKeepsWhatsTyped(t *testing.T) {
	h := projectPage(t, own("model", "fast"), own("about", "x"))
	goToRow(t, h, "Model for new sessions")
	clickOn(t, h, "Use main settings", 2)
	first := sentSet(t, h)
	h.press("enter")
	h.typed("er")
	setAnswered(h, first)
	if in := h.m.settingsPage.input; in == nil || in.Value() != "faster" {
		t.Fatal("the answer to the button closed the box opened since")
	}
	h.press("esc", "esc")
	goToRow(t, h, "What it's for")
	h.press("enter")
	h.typed(" one")
	h.press("enter")
	sent := sentSet(t, h)
	h.typed(" and more")
	setAnswered(h, sent)
	if box := h.m.settingsPage.box; box == nil || box.Value() != "x one and more" {
		t.Fatal("what was typed after enter went")
	}
	h.press("enter")
	setAnswered(h, wantSet(t, h, "about", "x one and more", false))
	if h.m.settingsPage.typing() {
		t.Error("the box stayed open")
	}
}

func TestEnterOnAnUntouchedBoxChangesNothing(t *testing.T) {
	h := projectPage(t)
	for _, label := range []string{"Name", "What it's for", "Colour", "Git repo", "Agent for new sessions", "Model for new sessions", "Put sessions to sleep"} {
		goToRow(t, h, label)
		h.press("enter", "enter")
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeProjectSet {
				t.Errorf("%s sent %+v", label, m)
			}
		}
		if h.m.settingsPage.typing() {
			t.Errorf("%s's box stayed open", label)
		}
	}
}

func TestEscKeepsADescriptionUntilTheSecond(t *testing.T) {
	h := projectPage(t)
	goToRow(t, h, "What it's for")
	h.press("enter")
	h.typed("Two sentences.")
	h.press("esc")
	if box := h.m.settingsPage.box; box == nil || box.Value() != "Two sentences." {
		t.Fatal("one esc threw it away")
	}
	wantSaid(t, "under it", foot(t, h), "isn't saved")
	h.press("esc")
	if h.m.settingsPage == nil || h.m.settingsPage.typing() {
		t.Error("the second should close the box alone")
	}
}

// Steps taken faster than the server answers all count.
func TestQuickStepsAllCount(t *testing.T) {
	h := projectPage(t, ofMain("sleepAfterHours", float64(0)))
	goToRow(t, h, "Put sessions to sleep")
	h.press("right")
	first := sentSet(t, h)
	h.press("right")
	second := sentSet(t, h)
	if first.Text == second.Text {
		t.Fatalf("both sent %s", first.Text)
	}
	setAnswered(h, first)
	h.press("right")
	if third := sentSet(t, h); third.Text == second.Text {
		t.Errorf("an older answer lost a step: %s again", third.Text)
	}
}

func TestDotOnRowsThatArentProjects(t *testing.T) {
	h := colWindow(t, nil, []protocol.ProjectInfo{{ID: "p", Name: "Loose"}}, "p")
	h.m.Focus(BlockProjects)
	for range 8 {
		h.press("j")
		h.m.notice = ""
		h.press(".")
		if !h.m.placeShowing() {
			t.Fatalf("nothing opened, saying %q", h.m.notice)
		}
		if got := h.m.settingsPage.group; got != groupProject && !strings.Contains(h.m.notice, "no project here") {
			t.Errorf("the main settings opened, saying %q", h.m.notice)
		}
		h.m.closeFloats()
	}
}

// Unset, the agent and model say what a session gets, on both pages.
func TestAnUnsetAgentSaysWhatSessionsGet(t *testing.T) {
	h := projectPage(t)
	wantSaid(t, "the project's agent", ownRow(t, h, "Agent for new sessions"), "claude")
	wantSaid(t, "the project's model", ownRow(t, h, "Model for new sessions"), "the agent's own choice")
	h.press("esc", "ctrl+b", ",")
	for label, want := range map[string]string{"Agent for new sessions": "claude", "Model for new sessions": "the agent's own choice"} {
		found := false
		for _, r := range h.m.settingsPage.rows {
			found = found || r.label == label && r.empty == want
		}
		if !found {
			t.Errorf("the main page's %s doesn't say %q", label, want)
		}
	}
}

// What only a project can have isn't said to come from the main settings.
func TestAProjectsBudgetIsItsOwn(t *testing.T) {
	h := projectPage(t)
	for _, r := range h.m.settingsPage.rows {
		if r.project != "" && strings.HasPrefix(r.key, "weekBudget") && (ownFirst(r) != 0 || strings.Contains(r.source, "main settings")) {
			t.Errorf("%s is under %q, and says %q", r.label, headMain, r.source)
		}
	}
}

// A description has a button that saves it, for a hand on the mouse.
func TestADescriptionIsSavedByAClick(t *testing.T) {
	h := projectPage(t)
	goToRow(t, h, "What it's for")
	h.press("enter")
	if h.m.settingsPage.box == nil {
		t.Fatal("no box opened")
	}
	typeText(h, "Panes for all")
	clickOn(t, h, " Save ", 2)
	set := wantSet(t, h, "about", "Panes for all", false)
	h.server(protocol.Message{Type: protocol.TypeProjectSet, ID: set.ID})
	if strings.Contains(h.m.notice, "closed") {
		t.Errorf("it says %q", h.m.notice)
	}
}

// agentsAre answers the page's question of which agents a session in the
// project could run.
func agentsAre(t *testing.T, h *harness, rows ...protocol.AgentChoice) {
	t.Helper()
	p := h.m.settingsPage
	if p.agentsAsk == "" || p.agentsOf != "p" {
		t.Fatalf("the page asked %q about %q", p.agentsAsk, p.agentsOf)
	}
	h.server(protocol.Message{Type: protocol.TypeAgents, ID: p.agentsAsk, Agents: rows})
}

func TestAProjectsAgentIsChosenFromThoseInstalled(t *testing.T) {
	claude, codex := protocol.AgentChoice{ID: "claude", Name: "Claude"}, protocol.AgentChoice{ID: "codex", Name: "Codex"}
	gone := protocol.AgentChoice{ID: "codex", Name: "Codex", Why: "not installed"}
	labels := func(r settingRow) (out []string) {
		for _, c := range r.choices {
			out = append(out, c.label)
		}
		return out
	}
	agentRow := func(h *harness) settingRow { goToRow(t, h, "Agent for new sessions"); return h.m.rowNow() }

	h := projectPage(t)
	if r := agentRow(h); r.kind != rowText {
		t.Error("before the agents are here it isn't typed")
	}
	agentsAre(t, h, claude, codex)
	if r := agentRow(h); r.kind != rowChoice || !slices.Equal(labels(r), []string{"Claude", "Codex"}) || r.value != "claude" {
		t.Fatalf("it offers %q, on %v", labels(r), r.value)
	}
	h.srv.take()
	h.press("enter", "down", "enter")
	wantSet(t, h, "agent", "codex", false)

	h = projectPage(t) // Claude, which it has as nobody chose one, can be chosen to stay
	agentsAre(t, h, claude, codex)
	agentRow(h)
	h.srv.take()
	h.press("left") // which has nowhere to go
	if got := h.srv.take(); len(got) != 0 {
		t.Errorf("left on the first of them sent %+v", got)
	}
	h.press("enter", "enter")
	wantSet(t, h, "agent", "claude", false)
	r := h.m.rowNow()
	h.m.paletteChose(h.m.rowNow(), choiceAt(r, "claude"))
	wantSet(t, h, "agent", "claude", false)

	h = projectPage(t)
	agentsAre(t, h, claude, gone)
	if r := agentRow(h); !slices.Equal(labels(r), []string{"Claude"}) {
		t.Errorf("with Codex not installed it offers %q", labels(r))
	}
	h = projectPage(t, own("agent", "codex"))
	agentsAre(t, h, claude, gone)
	if r := agentRow(h); !slices.Equal(labels(r), []string{"Claude", "Codex, not installed"}) || r.value != "codex" || !strings.HasPrefix(r.usual, "Claude") {
		t.Errorf("with the one it has gone, it offers %q on %v, without it %q", labels(r), r.value, r.usual)
	}
	h = projectPage(t, own("agent", "mine"))
	agentsAre(t, h, claude)
	if r := agentRow(h); !slices.Equal(labels(r), []string{"Claude", "mine"}) {
		t.Errorf("with one InOut doesn't know, it offers %q", labels(r))
	}

	// The model is still typed, and so is the agent while its box is open.
	goToRow(t, h, "Model for new sessions")
	if r := h.m.rowNow(); r.kind != rowText {
		t.Error("the model isn't typed")
	}
	h = projectPage(t)
	agentRow(h)
	h.press("enter")
	typeText(h, "cod")
	agentsAre(t, h, claude, codex)
	if p := h.m.settingsPage; p.input == nil || !strings.HasSuffix(p.input.Value(), "cod") || h.m.rowNow().kind != rowText {
		t.Error("the box went as the agents came")
	}
}
