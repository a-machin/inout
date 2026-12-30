package app

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// ranFor is command having started d before the tests' clock, still running.
func ranFor(command string, d time.Duration) *protocol.ShellRun {
	return &protocol.ShellRun{Command: command, Started: colNow.Add(-d).UnixMilli()}
}

// endedIn is command having ended with exit after d.
func endedIn(command string, exit int, d time.Duration) *protocol.ShellRun {
	return &protocol.ShellRun{Command: command, Started: colNow.Add(-time.Hour).UnixMilli(), Ended: true, Exit: exit, Took: d.Milliseconds()}
}

func TestShellRow(t *testing.T) {
	shell := protocol.TabInfo{Kind: "shell", Name: "zsh"}
	named := endedIn("make", 2, time.Minute)
	named.Named = true
	for _, c := range []struct {
		run         *protocol.ShellRun
		tab         string
		name, right string
	}{
		{ranFor("npm run dev", 2*time.Hour), "zsh", "npm run dev", "◌2h"},
		{ranFor("sleep …", -time.Second), "zsh", "sleep …", "◌0s"}, // the clock was put back
		{endedIn("git pull", 0, 4300*time.Millisecond), "zsh", "git pull", "✓ 4s"},
		{endedIn("true", 0, 20*time.Millisecond), "zsh", "true", "✓"},
		{endedIn("npm test", 1, 3*time.Minute), "zsh", "npm test", "✗ exit 1 3m"},
		{endedIn("false", 1, 0), "zsh", "false", "✗ exit 1"},
		{endedIn("", 127, 0), "zsh", "zsh", "✗ exit 127"},
		{named, "Logs", "Logs", "✗ exit 2 1m"},
	} {
		tab := shell
		tab.Name, tab.Ran = c.tab, c.run
		name, right := shellRow(tab, shellRun(tab), "", colNow)
		if right = strings.ReplaceAll(right, "\u00a0", " "); name != c.name || right != c.right {
			t.Errorf("%+v is %q, %q, want %q, %q", *c.run, name, right, c.name, c.right)
		}
	}
	if _, right := shellRow(shell, endedIn("true", 0, 0), "✦", colNow); right != "✦ ✓" {
		t.Errorf("a flagged shell has %q", right)
	}
}

// Only a shell's own command counts: not a Claude's tab, nor one where an
// agent says what it's doing.
func TestShellRunGivesWayToAnAgent(t *testing.T) {
	run := ranFor("codex", time.Minute)
	for name, tab := range map[string]protocol.TabInfo{
		"nothing ran":   {Kind: "shell"},
		"a Claude":      {Kind: "claude", Ran: run},
		"one working":   {Kind: "shell", Ran: run, State: "working", OtherAgent: "Codex"},
		"one at a rest": {Kind: "shell", Ran: run, OtherAgent: "Codex"},
	} {
		if got := shellRun(tab); got != nil || shellRunning(tab) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if shellRun(protocol.TabInfo{Kind: "shell", Ran: endedIn("codex", 0, time.Minute), OtherAgent: "Codex"}) == nil {
		t.Error("an agent that has gone still hides the result")
	}
}

func shellTabsRan() []protocol.TabInfo {
	return []protocol.TabInfo{
		{ID: "1A1", Key: "1A1", Name: "1A1 Login page", Title: "Login page", Kind: "claude", ProjectID: "ra", State: "working", Since: colAgo(14)},
		{ID: "s1", Kind: "shell", Name: "zsh", ProjectID: "ra", Ran: endedIn("npm test", 1, 3*time.Minute)},
		{ID: "s2", Kind: "shell", Name: "node", ProjectID: "ra", Running: true, Command: "npm run dev", Ran: ranFor("npm run dev", 2*time.Hour)},
		{ID: "s3", Kind: "shell", Name: "zsh", ProjectID: "ra", Ran: endedIn("git pull", 0, 4*time.Second)},
		{ID: "s4", Kind: "shell", Name: "zsh", ProjectID: "ra"},
		{ID: "s5", Kind: "shell", Name: "zsh", ProjectID: "ra", RanBefore: "make"},
	}
}

func TestShellRowsLook(t *testing.T) {
	h := colWindow(t, shellTabsRan(), []protocol.ProjectInfo{{ID: "ra", Name: "Recipe app", Repo: "/r/recipes", Working: 1}}, "ra")
	h.m.SelectTab("s1")
	h.srv.take()
	golden(t, h, "col2-shells")
}

// A failed command is red with its code, and nothing about a shell is purple.
func TestShellRowColours(t *testing.T) {
	h := colWindow(t, shellTabsRan(), []protocol.ProjectInfo{{ID: "ra", Name: "Recipe app", Repo: "/r/recipes"}}, "ra")
	row := rowWith(t, colRows(h), "npm test")
	if row.Purple || row.Symbol != "" || row.Dim {
		t.Errorf("the row waits on the user: %+v", row)
	}
	red := lipgloss.NewStyle().Foreground(h.m.theme.Red).Render(exitMark + "1")
	if got := h.m.stateText(row.Right, lipgloss.NewStyle()); !strings.Contains(got, red) {
		t.Errorf("%q has no %q", got, red)
	}
}

// The time of a running command goes up with no session working, and nothing
// ticks once it has ended.
func TestARunningShellKeepsTime(t *testing.T) {
	for want, run := range map[bool]*protocol.ShellRun{true: ranFor("make", time.Minute), false: endedIn("make", 0, time.Minute)} {
		h := colWindow(t, []protocol.TabInfo{{ID: "s", Kind: "shell", Name: "zsh", Ran: run}}, nil, "")
		if got := h.m.anyWorking(); got != want {
			t.Errorf("%+v: ticking is %v", *run, got)
		}
	}
}

func TestSessionBlockSaysHowAShellsCommandEnded(t *testing.T) {
	for want, tab := range map[string]protocol.TabInfo{
		"zsh · shell|✗ npm test · exit 1 after 3m|/srv":      {Ran: endedIn("npm test", 1, 3*time.Minute)},
		"zsh · shell|✗ false · exit 1|/srv":                  {Ran: endedIn("false", 1, 0)},
		"zsh · shell|✗ exit 127|/srv":                        {Ran: endedIn("", 127, 0), RanBefore: "make"},
		"zsh · shell|✓ git pull · took 4s|/srv":              {Ran: endedIn("git pull", 0, 4*time.Second)},
		"zsh · shell|✓ true|/srv":                            {Ran: endedIn("true", 0, 0)},
		"zsh · shell|✓|/srv":                                 {Ran: endedIn("", 0, 0)},
		"zsh · shell|$ npm run dev --host|◌ running 2h|/srv": {Running: true, Command: "npm run dev --host", Ran: ranFor("npm run dev …", 2*time.Hour)},
		// Which program has the terminal is looked at every 2 seconds, so for a
		// moment it's the one that has ended.
		"zsh · shell|✓ make|/srv": {Running: true, Command: "make", Ran: endedIn("make", 0, 0)},
	} {
		tab.Kind, tab.Name, tab.Cwd = "shell", "zsh", "/srv"
		var block []string
		for _, l := range blockLines(theme.Default(), sessionFacts{Tab: tab, Now: colNow}, 60, unbounded) {
			block = append(block, ansi.Strip(l.text()))
		}
		if got := strings.Join(block, "|"); got != want {
			t.Errorf("%s\nwant %s", got, want)
		}
	}
}
