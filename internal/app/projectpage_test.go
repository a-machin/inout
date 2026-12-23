package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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
	if p := h.m.settingsPage; h.m.mode != modeSettings || p == nil || p.project != "p" {
		t.Fatalf("prefix . left the window in mode %v", h.m.mode)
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

// foot is the page's text under its rows as one line.
func foot(t *testing.T, h *harness) string {
	t.Helper()
	inner, _ := h.m.settingsInner()
	lines, _ := h.m.settingsAbout(inner)
	return strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
}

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
	wantSaid(t, "the title", pageLines(t, h)[0], "Settings · ")
	wantSaid(t, "agent", pageRow(t, h, "Agent for new sessions"), "codex", "this project")
	wantSaid(t, "notify", pageRow(t, h, "Desktop notifications"), "‹ off ›", "main settings")
	wantSaid(t, "archive", pageRow(t, h, "Archive projects"), "after 24 idle hours", "default")
	// With no main setting behind them, these have nothing rather than a default.
	for label, want := range map[string]string{"What it's for": "nothing written yet", "Colour": "‹ off ›"} {
		if l := pageRow(t, h, label); !strings.Contains(l, want) || strings.Contains(l, "default") {
			t.Errorf("%s reads %q", label, l)
		}
	}
	goToRow(t, h, "Put sessions to sleep")
	wantSaid(t, "under sleep", foot(t, h), "This project's own.", "u puts back \"never\", the default")
	goToRow(t, h, "Desktop notifications")
	wantSaid(t, "under notify", foot(t, h), "From the main settings")
}

func TestProjectPagePutsOneBack(t *testing.T) {
	v := own("sleepAfterHours", float64(6))
	v.Main = float64(48)
	h := projectPage(t, v)
	goToRow(t, h, "Put sessions to sleep")
	wantSaid(t, "under it", foot(t, h), "u puts back \"after 48 idle hours\", from the main settings")
	h.press("u")
	wantSet(t, h, "sleepAfterHours", "", true)
	projectSays(t, h, "p", ofMain("sleepAfterHours", float64(48)))
	wantSaid(t, "once back", pageRow(t, h, "Put sessions to sleep"), "after 48 idle hours", "main settings")
	h.press("u")
	if got := h.srv.take(); len(got) != 0 {
		t.Errorf("u on one that isn't its own sent %+v", got)
	}
}

func TestProjectPageChangesEachKind(t *testing.T) {
	h := projectPage(t)
	goToRow(t, h, "Desktop notifications")
	h.press("l")
	wantSet(t, h, "notify", "false", false)
	goToRow(t, h, "Archive projects")
	h.press("h")
	wantSet(t, h, "archiveAfterHours", "0", false)
	goToRow(t, h, "Colour")
	h.press("l")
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
	h.typed("teal")
	h.press("enter")
	if got := h.srv.take(); len(got) != 0 {
		t.Fatalf("it sent %+v", got)
	}
	wantSaid(t, "the refusal", foot(t, h), `"teal" isn't a colour`)
	wantSaid(t, "the box", pageRow(t, h, "Colour"), "teal")
	h.press("ctrl+u")
	h.typed("88C0D0")
	h.press("enter")
	m := wantSet(t, h, "colour", "#88c0d0", false)
	h.server(protocol.Message{Type: protocol.TypeProjectSet, ID: m.ID})
	projectSays(t, h, "p", own("colour", "#88c0d0"))
	if h.m.settingsPage.typing() {
		t.Error("the box stayed up")
	}
	wantSaid(t, "the row", pageRow(t, h, "Colour"), "■ #88c0d0", "this project")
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
	h.typed(" two")
	h.press("enter")
	m := sentSet(t, h)
	if m.Name != "name" || !strings.HasSuffix(m.Text, " two") {
		t.Fatalf("it sent %+v", m)
	}
	h.server(protocol.Message{Type: protocol.TypeError, ID: m.ID, Text: `another project is called "Panes two"`})
	wantSaid(t, "the refusal", foot(t, h), `another project is called "Panes two"`)
	wantSaid(t, "the box", pageRow(t, h, "Name"), " two")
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
	wantSaid(t, "agent", pageRow(t, h, "Agent for new sessions"), "codex", "this project")
	if h.m.projectColour("p") == nil {
		t.Error("the project has no colour")
	}
}

func TestProjectPageOfARepoAndTheTopLevel(t *testing.T) {
	h := colWindow(t, nil, []protocol.ProjectInfo{{ID: "p", Name: "Old name", Repo: "/src/panes", Home: "/src/panes"}}, "p")
	h.press("ctrl+b", ".")
	wantSaid(t, "the name", pageRow(t, h, "Name"), "panes")
	if got := (settingRow{key: "repo"}).fit("/a/long/way/down/to/panes", 9); got != "…to/panes" {
		t.Errorf("a repo's folder is cut to %q", got)
	}
	wantSaid(t, "archiving", pageRow(t, h, "Archive projects"), "never")
	h.srv.take()
	goToRow(t, h, "Name")
	h.press("enter")
	if h.m.settingsPage.typing() || len(h.srv.take()) != 0 {
		t.Error("a repo's own project can be renamed")
	}
	h.press("ctrl+b", ".")
	if h.m.settingsPage != nil {
		t.Fatal("prefix . didn't close it")
	}
	h.m.openProjectSettings("")
	if p := h.m.settingsPage; p == nil || p.project != "" || !strings.Contains(h.m.notice, "no project here") {
		t.Errorf("the top level gave %+v and said %q", p, h.m.notice)
	}
}

func TestProjectPageByMouse(t *testing.T) {
	h := projectPage(t)
	_, bx, by := h.m.settingsBox()
	for i, l := range pageLines(t, h) {
		if at := strings.Index(l, " ■"); at > 0 && strings.Contains(l, "Colour") {
			h.m.settingsClick(bx+ansi.StringWidth(l[:at])+2, by+i) // just beside it
		}
	}
	wantSet(t, h, "colour", theme.RepoColours[0], false)
	projectSays(t, h, "p", own("colour", theme.RepoColours[0]))
	found := false
	for _, hint := range h.m.settingsHints() {
		found = found || hint.Press == "u"
	}
	if !found {
		t.Error("nothing to click to put it back")
	}
}

func TestProjectPageFitsWhateverTheWidth(t *testing.T) {
	h := projectPage(t, own("colour", "#123456"), own("about", strings.Repeat("words ", 60)))
	for i := range 60 {
		w, high := []int{200, 100, 80, 60, 44}[i%5], []int{30, 14, 12, 11, 10, 9}[i%6]
		h.m.settingsPage.sel = i % len(h.m.settingsRows())
		h.m.Update(tea.WindowSizeMsg{Width: w, Height: high})
		box, x, _ := h.m.settingsBox()
		if box == "" {
			continue
		}
		if _, tabH := h.m.tabArea(); lipgloss.Height(box) > tabH {
			t.Errorf("at %dx%d, it's %d rows in %d", w, high, lipgloss.Height(box), tabH)
		}
		width := lipgloss.Width(box)
		for _, l := range strings.Split(box, "\n") {
			if lipgloss.Width(l) != width || x+width > w {
				t.Errorf("at %d, a line is %d of %d wide: %q", w, lipgloss.Width(l), width, ansi.Strip(l))
			}
		}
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
	h.press("esc")
	if a, _ := h.m.keymap.AfterPrefix("."); a != keys.ProjectSettings {
		t.Errorf("prefix . is %q", a)
	}
	h.press("ctrl+alt+p")
	h.typed("project settings")
	h.press("enter")
	if p := h.m.settingsPage; p == nil || p.project != "p" {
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
	if p := h.m.settingsPage; p == nil || p.project != "p" {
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
	_, bx, by := h.m.settingsBox()
	h.m.settingsClick(bx+2+dialLabelW+3, by+1+len(h.m.settingsRows())+1)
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
	h.press("u")
	first := sentSet(t, h)
	h.press("enter")
	h.typed("er")
	setAnswered(h, first)
	if in := h.m.settingsPage.input; in == nil || in.Value() != "faster" {
		t.Fatal("the answer to u closed the box opened since")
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
	wantSaid(t, "under it", foot(t, h), "esc again")
	h.press("esc")
	if h.m.settingsPage == nil || h.m.settingsPage.typing() {
		t.Error("the second should close the box alone")
	}
}

// Steps taken faster than the server answers all count.
func TestQuickStepsAllCount(t *testing.T) {
	h := projectPage(t, ofMain("sleepAfterHours", float64(0)))
	goToRow(t, h, "Put sessions to sleep")
	h.press("l")
	first := sentSet(t, h)
	h.press("l")
	second := sentSet(t, h)
	if first.Text == second.Text {
		t.Fatalf("both sent %s", first.Text)
	}
	setAnswered(h, first)
	h.press("l")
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
		if h.m.settingsPage == nil {
			t.Fatalf("nothing opened, saying %q", h.m.notice)
		}
		if got := h.m.settingsPage.project; got == "" && !strings.Contains(h.m.notice, "no project here") {
			t.Errorf("the main settings opened, saying %q", h.m.notice)
		}
		h.m.closeSettings()
	}
}

// Unset, the agent and model say what a session gets, on both pages.
func TestAnUnsetAgentSaysWhatSessionsGet(t *testing.T) {
	h := projectPage(t)
	wantSaid(t, "the project's agent", pageRow(t, h, "Agent for new sessions"), "claude", "default")
	wantSaid(t, "the project's model", pageRow(t, h, "Model for new sessions"), "the agent's own choice", "default")
	h.press("esc", "ctrl+b", ",")
	for label, want := range map[string]string{"Agent for new sessions": "claude", "Model for new sessions": "the agent's own choice"} {
		found := false
		for _, r := range h.m.settingsRows() {
			found = found || r.label == label && r.empty == want
		}
		if !found {
			t.Errorf("the main page's %s doesn't say %q", label, want)
		}
	}
}

// A click elsewhere is a way out of a text box, so it drops what was typed
// only the second time, as esc does.
func TestClickKeepsWhatsTypedUntilTheSecond(t *testing.T) {
	for _, tt := range []struct {
		name    string
		row     string
		project bool
		outside bool
	}{
		{"a description, on another row", "What it's for", true, false},
		{"a description, outside", "What it's for", true, true},
		{"a name, on another row", "Name", true, false},
		{"a main setting, outside", "Program for a shell tab", false, true},
		{"a main setting, on another row", "Program for a shell tab", false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var h *harness
			if tt.project {
				h = projectPage(t)
			} else {
				h = start(t, testSettings(t), 120, 40, nil)
				h.press("ctrl+b", ",")
			}
			goToRow(t, h, tt.row)
			h.press("enter")
			h.press("x")
			p := h.m.settingsPage
			typed, was := p.typed(), p.sel
			click := func() {
				_, bx, by := h.m.settingsBox()
				if tt.outside {
					h.clicked(bx-1, by+1)
					return
				}
				at := p.sel - p.top + 1
				if p.sel > p.top {
					at = p.sel - p.top - 1
				}
				h.clicked(bx+3, by+1+at)
			}
			click()
			if h.m.settingsPage != p || p.typed() != typed || p.sel != was {
				t.Fatalf("one click dropped %q", typed)
			}
			if !strings.Contains(h.plain(), "Not saved.") {
				t.Errorf("it doesn't say it isn't saved:\n%s", h.plain())
			}
			h.press("y") // typing again starts over
			click()
			if h.m.settingsPage != p || !p.typing() {
				t.Fatal("a click after more typing dropped it")
			}
			click()
			if h.m.settingsPage != nil && (tt.outside || p.typing()) {
				t.Errorf("the second click kept it")
			}
		})
	}
}

func TestClickLeavesAnUntouchedBoxAtOnce(t *testing.T) {
	h := projectPage(t)
	goToRow(t, h, "What it's for")
	h.press("enter")
	_, bx, by := h.m.settingsBox()
	h.clicked(bx-1, by+1)
	if h.m.settingsPage != nil {
		t.Error("the page stayed")
	}
}
