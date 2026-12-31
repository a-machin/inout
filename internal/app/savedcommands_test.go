package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

func siteCommands() []protocol.SavedCommand {
	at := col1Now.Unix()
	return []protocol.SavedCommand{
		{ID: "c1", Name: "Release an episode", Text: "npm run publish -- --episode {number} --at {time}", Ran: at - 3*86400, Used: at - 3*86400},
		{ID: "c2", Name: "Check the feed", Text: "make feed", By: "2A1 Site", New: true, Was: "make old-feed"},
		{ID: "c3", Name: "Clear the cache", Text: "rm -rf cache/{name}", Ran: at - 86400, Failed: true},
	}
}

// commandsWindow is a window on a session of a project whose list has come.
func commandsWindow(t *testing.T) *harness {
	t.Helper()
	tabs := finishTabs()
	for i := range tabs {
		if tabs[i].ID == "o" {
			tabs[i].ProjectID, tabs[i].Cwd = "p", "/home/me/podcast-site"
		}
	}
	h := col1Window(t, overviewProjects, tabs, "o")
	h.press("ctrl+alt+p")
	h.listCame(t, "p", siteCommands()...)
	h.press("esc", "esc")
	h.srv.take()
	return h
}

// listCame answers the last ask about saved commands.
func (h *harness) listCame(t *testing.T, project string, list ...protocol.SavedCommand) {
	t.Helper()
	asked := h.commandsSent()
	if len(asked) == 0 {
		t.Fatal("the window asked nothing about saved commands")
	}
	last := asked[len(asked)-1]
	if last.Commands.Project != project {
		t.Fatalf("it asked about %q", last.Commands.Project)
	}
	h.server(protocol.Message{Type: protocol.TypeCommands, ID: last.ID, Commands: &protocol.Commands{Do: last.Commands.Do, Project: project, List: list}})
}

func (h *harness) commandsSent() (out []protocol.Message) {
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeCommands {
			out = append(out, m)
		}
	}
	return out
}

func TestSavedCommandsInThePalette(t *testing.T) {
	h := commandsWindow(t)
	h.press("ctrl+alt+p")
	typeText(h, "episode")
	out := h.plain()
	for _, want := range []string{"COMMANDS IN PLUGINS", "Release an episode", "worked 3 days ago", "npm run publish -- --episode {number} --at {time}"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	golden(t, h, "commands-palette-200x50")
	h.press("esc", "esc", "ctrl+alt+p")
	typeText(h, "feed")
	if out := h.plain(); !strings.Contains(out, "not used yet · from 2A1 Site") {
		t.Errorf("an agent's isn't marked:\n%s", out)
	}
	h.press("esc", "esc", "ctrl+alt+p")
	typeText(h, "cache")
	if out := h.plain(); !strings.Contains(out, "failed yesterday") {
		t.Errorf("one that failed doesn't say so:\n%s", out)
	}
}

// From the palette to a filled command on its way to a shell is five keys with
// two blanks, beside what's typed.
func TestFillingASavedCommand(t *testing.T) {
	h := commandsWindow(t)
	h.press("ctrl+alt+p")
	typeText(h, "episode")
	h.press("enter")
	golden(t, h, "commands-fill-200x50")
	typeText(h, "42")
	h.press("tab")
	typeText(h, "18:00")
	if out := h.plain(); !strings.Contains(out, "npm run publish -- --episode 42 --at 18:00") || !strings.Contains(out, "~/podcast-site") {
		t.Errorf("it isn't filled as it's typed:\n%s", out)
	}
	h.srv.take()
	h.press("enter")
	var got []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNew {
			got = append(got, m)
		}
	}
	if len(got) != 1 {
		t.Fatalf("it asked for %d shells", len(got))
	}
	m := got[0]
	if m.Kind != "shell" || m.Text != "npm run publish -- --episode 42 --at 18:00" || m.Cwd != "/home/me/podcast-site" ||
		m.Commands == nil || m.Commands.CommandID != "c1" || m.Commands.Project != "p" || m.Commands.From != siteCommands()[0].Text {
		t.Errorf("it asked %+v, %+v", m, m.Commands)
	}
	// An enter pressed again as the shell comes isn't kept for it.
	h.press("enter")
	if !strings.Contains(h.m.notice, "left out") || len(h.m.tabTyped) != 0 {
		t.Errorf("a key as it came was kept: %q", h.m.notice)
	}
}

func TestEnterGoesToAnEmptyBlank(t *testing.T) {
	h := commandsWindow(t)
	h.press("ctrl+alt+p")
	typeText(h, "episode")
	h.press("enter")
	h.plain()
	typeText(h, "42")
	h.srv.take()
	h.press("enter")
	typeText(h, "9")
	if out := h.plain(); !strings.Contains(out, "--episode 42 --at 9") {
		t.Errorf("enter didn't go to the blank that's empty:\n%s", out)
	}
	h.press("backspace", "enter")
	if out := h.plain(); !strings.Contains(out, "time is still empty") {
		t.Errorf("it doesn't say why nothing was typed:\n%s", out)
	}
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNew {
			t.Error("a command with an empty blank was typed")
		}
	}
}

func TestCopyingASavedCommand(t *testing.T) {
	h := commandsWindow(t)
	h.press("ctrl+alt+p")
	typeText(h, "episode")
	h.copyKeys("alt+c") // as it is, from its row
	h.wantCopied("npm run publish -- --episode {number} --at {time}")
	if h.m.shell.float != nil {
		t.Error("the palette stays")
	}
	h.press("ctrl+alt+p")
	typeText(h, "episode")
	h.press("enter")
	h.plain()
	typeText(h, "42")
	h.press("tab")
	typeText(h, `"6 o'clock" $X!`)
	h.copyKeys("alt+c")
	h.wantCopied(`npm run publish -- --episode 42 --at "6 o'clock" $X!`)
	if h.m.shell.float != nil {
		t.Error("the form stays")
	}
	h.press("ctrl+alt+p")
	typeText(h, "episode")
	h.press("enter")
	h.plain()
	typeText(h, "42")
	h.copyKeys("alt+c")
	h.wantCopied("npm run publish -- --episode 42 --at {time}")
	if !strings.Contains(h.m.notice, "time is still a blank") {
		t.Errorf("it says %q", h.m.notice)
	}
}

// An agent's that hasn't been used is always seen whole first, and then it's
// the user's.
func TestAnAgentsCommandIsSeenFirst(t *testing.T) {
	h := commandsWindow(t)
	h.press("ctrl+alt+p")
	typeText(h, "feed")
	h.copyKeys("alt+c")
	h.wantCopied()
	out := h.plain()
	for _, want := range []string{"make feed", "since it was changed, by 2A1 Site", "make old-feed"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	h.srv.take()
	h.copyKeys("alt+c")
	h.wantCopied()
	h.press("enter")
	if sent := h.srv.take(); h.m.shell.float == nil || len(sent) != 0 {
		t.Fatalf("a second press, before it could be read, sent %+v", sent)
	}
	now := h.m.now().Add(offerArm)
	h.m.now = func() time.Time { return now }
	h.copyKeys("alt+c")
	h.wantCopied("make feed")
	if sent := h.commandsSent(); len(sent) != 1 || sent[0].Commands.Do != protocol.CommandsUsed || sent[0].Commands.CommandID != "c2" || sent[0].Commands.From != "make feed" {
		t.Errorf("it told the server %+v", sent)
	}
	h.press("ctrl+alt+p")
	typeText(h, "feed")
	h.press("enter")
	h.plain()
	h.srv.take()
	h.press("alt+z")
	if sent := h.commandsSent(); len(sent) != 1 || sent[0].Commands.Do != protocol.CommandsPutBack {
		t.Errorf("putting it back told the server %+v", sent)
	}
}

func TestWhatAShellWouldMisreadIsOnlyCopied(t *testing.T) {
	h := commandsWindow(t)
	h.press("ctrl+alt+p")
	typeText(h, "cache")
	h.press("enter")
	h.plain()
	typeText(h, "old")
	if out := h.plain(); !strings.Contains(out, "It's typed in") || !strings.Contains(out, "What you fill in") {
		t.Errorf("it doesn't say where it's typed:\n%s", out)
	}
	typeText(h, "!")
	if out := h.plain(); !strings.Contains(out, "because of the !") || strings.Contains(out, "It's typed in") || strings.Contains(strings.ToLower(out), "type it in a shell") {
		t.Errorf("it doesn't say before enter that it can't be typed:\n%s", out)
	}
	h.srv.take()
	h.press("enter")
	if out := h.plain(); !strings.Contains(out, "because of the !") {
		t.Errorf("it doesn't say why:\n%s", out)
	}
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNew {
			t.Error("it was typed")
		}
	}
	h.copyKeys("alt+c")
	h.wantCopied("rm -rf cache/old!")
}

// A command with no blanks says nothing about what's filled in.
func TestNoBlanksSaysNothingOfThem(t *testing.T) {
	h := commandsWindow(t)
	h.press("ctrl+alt+p")
	typeText(h, "feed")
	h.press("enter")
	if out := h.plain(); !strings.Contains(out, "It's typed in") || strings.Contains(out, "fill in") {
		t.Errorf("the form:\n%s", out)
	}
}

// With no room for all of it, nothing is typed.
func TestACommandNotAllShownIsntTyped(t *testing.T) {
	h := commandsWindow(t)
	long := protocol.SavedCommand{ID: "c9", Name: "Long", Text: strings.Repeat("word ", 95) + "end"}
	h.press("ctrl+alt+p")
	h.listCame(t, "p", long)
	typeText(h, "long")
	h.press("enter")
	h.update(tea.WindowSizeMsg{Width: 60, Height: 9})
	h.plain()
	h.srv.take()
	h.press("enter")
	if out := h.plain(); !strings.Contains(h.m.notice, "taller window") {
		t.Errorf("it says %q:\n%s", h.m.notice, out)
	}
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNew {
			t.Error("it was typed")
		}
	}
	h.update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if out := h.plain(); !strings.Contains(out, "end") {
		t.Fatalf("it isn't all there:\n%s", out)
	}
	h.press("enter")
	found := false
	for _, m := range h.srv.take() {
		found = found || m.Type == protocol.TypeNew && m.Text == long.Text
	}
	if !found {
		t.Error("with room for it, it isn't typed")
	}
}

func TestSavingACommandFromTheLetters(t *testing.T) {
	h := commandsWindow(t)
	h.showRows("o", "  npm test -- src/login", "")
	h.press("ctrl+b", "h")
	h.press("+")
	if out := h.plain(); !strings.Contains(out, "save") {
		t.Errorf("the bar doesn't say what a letter does now:\n%s", out)
	}
	h.copyKeys("a")
	h.wantCopied()
	golden(t, h, "commands-save-200x50")
	typeText(h, "Test one part")
	h.press("tab", "alt+backspace")
	typeText(h, "{part}")
	if out := h.plain(); !strings.Contains(out, "asks for part") {
		t.Errorf("it doesn't say what its blanks are:\n%s", out)
	}
	h.srv.take()
	h.press("enter")
	sent := h.commandsSent()
	if len(sent) != 1 || sent[0].Commands.Do != protocol.CommandsSave || sent[0].Commands.Name != "Test one part" || sent[0].Commands.Text != "npm test -- {part}" || sent[0].Commands.Project != "p" {
		t.Fatalf("it sent %+v", sent)
	}
	h.server(protocol.Message{Type: protocol.TypeCommands, ID: sent[0].ID, Commands: &protocol.Commands{Do: "save", Project: "p", Why: "there's already a command with that name"}})
	if out := h.plain(); !strings.Contains(out, "There's already a command") {
		t.Errorf("it doesn't say why it wasn't saved:\n%s", out)
	}
	h.press("enter")
	sent = h.commandsSent()
	h.server(protocol.Message{Type: protocol.TypeCommands, ID: sent[0].ID, Commands: &protocol.Commands{Do: "save", Project: "p", List: siteCommands()}})
	if h.m.shell.float != nil || !strings.Contains(h.m.notice, "Saved") {
		t.Errorf("once saved it says %q", h.m.notice)
	}
}

func TestChangingAndRemovingASavedCommand(t *testing.T) {
	h := commandsWindow(t)
	open := func() {
		h.press("ctrl+alt+p")
		typeText(h, "cache")
		h.press("enter", "alt+e")
		h.srv.take()
	}
	open()
	h.press("tab")
	typeText(h, " -v")
	h.press("enter")
	sent := h.commandsSent()
	if len(sent) != 1 || sent[0].Commands.CommandID != "c3" || sent[0].Commands.From != "rm -rf cache/{name}" || sent[0].Commands.Text != "rm -rf cache/{name} -v" {
		t.Fatalf("a change sent %+v", sent)
	}
	h.press("esc")
	open()
	h.press("alt+x")
	if sent := h.commandsSent(); len(sent) != 0 || h.m.confirm == nil {
		t.Fatalf("removing asked nothing first, and sent %+v", sent)
	}
	h.m.confirm.shown = h.m.confirm.shown.Add(-offerArm)
	h.press("y")
	if sent := h.commandsSent(); len(sent) != 1 || sent[0].Commands.Do != protocol.CommandsRemove || sent[0].Commands.CommandID != "c3" {
		t.Errorf("a yes sent %+v", sent)
	}
}

func TestSavedCommandsByMouse(t *testing.T) {
	h := commandsWindow(t)
	h.press("ctrl+alt+p")
	typeText(h, "feed")
	h.press("enter")
	x, y := at(t, h, "Copy")
	now := h.m.now().Add(offerArm)
	h.m.now = func() time.Time { return now }
	h.copied = nil
	h.update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	h.pump()
	h.wantCopied("make feed")
}

func TestNoListAtTheTopLevel(t *testing.T) {
	h := col1Window(t, overviewProjects, finishTabs(), "o")
	h.m.do(keys.SaveCommand)
	if h.m.viewed() == "" && (h.m.shell.float != nil || !strings.Contains(h.m.notice, "in a project")) {
		t.Errorf("at the top level it says %q", h.m.notice)
	}
}

// A row that hasn't room for all of a command opens it, rather than copying
// what can't be read.
func TestARowThatCutsACommandOpensIt(t *testing.T) {
	h := commandsWindow(t)
	h.press("ctrl+alt+p")
	h.listCame(t, "p", protocol.SavedCommand{ID: "c9", Name: "Long", Text: strings.Repeat("word ", 50) + "end"})
	typeText(h, "long")
	h.copyKeys("alt+c")
	h.wantCopied()
	if out := h.plain(); !strings.Contains(out, "end") {
		t.Errorf("it isn't open:\n%s", out)
	}
	h.copyKeys("alt+c")
	h.wantCopied(strings.Repeat("word ", 50) + "end")
}

// When the shell can't have it typed nothing opens by itself, as the user may be
// typing there. Opened again, the form has what was filled in, that once.
func TestWhatWasFilledInIsStillThere(t *testing.T) {
	h := commandsWindow(t)
	open := func() string {
		h.press("ctrl+alt+p")
		typeText(h, "cache")
		h.press("enter")
		return h.plain()
	}
	open()
	typeText(h, "old")
	h.srv.take()
	h.press("enter")
	ask := ""
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNew {
			ask = m.ID
		}
	}
	h.server(protocol.Message{Type: protocol.TypeInfo, ID: ask, Text: "The shell wasn't ready"})
	if h.m.shell.float != nil || !strings.Contains(h.m.notice, "wasn't ready") {
		t.Fatalf("it says %q, and the window is\n%s", h.m.notice, h.plain())
	}
	if out := open(); !strings.Contains(out, "rm -rf cache/old") {
		t.Errorf("the form:\n%s", out)
	}
	h.press("esc")
	if out := open(); strings.Contains(out, "rm -rf cache/old") {
		t.Errorf("the form still has it later:\n%s", out)
	}
}

// A copy that fails hasn't used the command.
func TestACopyThatFailsIsntAUse(t *testing.T) {
	h := commandsWindow(t)
	h.m.clipboard = func(string) error { return errors.New("no") }
	h.press("ctrl+alt+p")
	typeText(h, "episode")
	h.srv.take()
	h.copyKeys("alt+c")
	for _, m := range h.commandsSent() {
		if m.Commands.Do == protocol.CommandsUsed {
			t.Error("it counts as used")
		}
	}
	if !strings.Contains(h.m.notice, "Couldn't copy") {
		t.Errorf("it says %q", h.m.notice)
	}
}

// Whatever a session is called, its command's row says it isn't used yet.
func TestNotUsedYetIsNeverCutOff(t *testing.T) {
	h := commandsWindow(t)
	h.press("ctrl+alt+p")
	h.listCame(t, "p", protocol.SavedCommand{ID: "c9", Name: "Demo", Text: "make demo", New: true, By: strings.Repeat("Recipe ", 20)})
	typeText(h, "demo")
	if out := h.plain(); !strings.Contains(out, "not used yet") {
		t.Errorf("the row:\n%s", out)
	}
	h.press("enter")
	if out := h.plain(); !strings.Contains(out, "haven't used") {
		t.Errorf("the form:\n%s", out)
	}
}

// One that another program put in the file has nobody's name on it.
func TestOneFromNobodyKnownIsMarked(t *testing.T) {
	h := commandsWindow(t)
	h.press("ctrl+alt+p")
	h.listCame(t, "p", protocol.SavedCommand{ID: "c9", Name: "Demo", Text: "make other", New: true, Was: "make demo"})
	typeText(h, "demo")
	if out := h.plain(); !strings.Contains(out, "not used yet") || strings.Contains(out, "from an agent") {
		t.Errorf("the row:\n%s", out)
	}
	h.press("enter")
	if out := h.plain(); !strings.Contains(out, "You haven't used this since it was changed") || !strings.Contains(out, "make demo") || strings.Contains(out, "an agent") {
		t.Errorf("the form:\n%s", out)
	}
}

// The shell may take seconds to say it can't, and by then the form may be open
// again, or another one have been.
func TestWhatWasFilledInWaitsForTheAnswer(t *testing.T) {
	for _, between := range []string{"", "episode"} {
		h := commandsWindow(t)
		open := func(name string) string {
			h.press("ctrl+alt+p")
			typeText(h, name)
			h.press("enter")
			return h.plain()
		}
		open("cache")
		typeText(h, "old")
		h.srv.take()
		h.press("enter")
		ask := ""
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeNew {
				ask = m.ID
			}
		}
		if between != "" {
			open(between)
			h.press("esc")
		}
		open("cache")
		h.server(protocol.Message{Type: protocol.TypeInfo, ID: ask, Text: "The shell wasn't ready"})
		if out := h.plain(); !strings.Contains(out, "rm -rf cache/old") {
			t.Errorf("after opening %q the form is\n%s", between, out)
		}
	}
}
