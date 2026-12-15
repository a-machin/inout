package app

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// claudeNow is the clock the Claude bar tests draw at.
var claudeNow = time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)

// claudeTabs are four Claude tabs: one needs you, one working with a last
// action and 38% of its context used, one done at 85% in a group, and one
// Claude flagged.
func claudeTabs() []protocol.TabInfo {
	return []protocol.TabInfo{
		{ID: "a", Name: "access logs PR", Kind: "claude", Cwd: "/home/me/cp", Repo: "/home/me/cp", Colour: "#7dcfff", Running: true, Order: 0,
			Emoji: "🐳", State: "needs_you", Since: claudeNow.Add(-12 * time.Minute).Unix(), NeedsYou: "push the fix?"},
		{ID: "b", Name: "ring buffer", Kind: "claude", Cwd: "/home/me/inout", Repo: "/home/me/inout", Colour: "#ff7eb6", Running: true, Order: 1,
			Emoji: "🦊", State: "working", Since: claudeNow.Add(-45 * time.Second).Unix(), LastAction: "Edit internal/holder/ring.go",
			ContextUsed: 76000, ContextWindow: 200000},
		{ID: "c", Name: "cell health", Kind: "claude", Cwd: "/home/me/inout", Repo: "/home/me/inout", Colour: "#ff7eb6", Running: true, Order: 2,
			Emoji: "🐝", State: "done", Group: "review", Found: 1, ContextUsed: 170000, ContextWindow: 200000},
		{ID: "d", Name: "README", Kind: "claude", Cwd: "/home/me/inout", Repo: "/home/me/inout", Colour: "#ff7eb6", Running: true, Order: 3,
			Emoji: "🦉", State: "working", Since: claudeNow.Unix(), Look: "wants you to read\nthe install steps"},
	}
}

func claudeHarness(t *testing.T, w, hgt int) *harness {
	t.Helper()
	h := start(t, testSettings(t), w, hgt, claudeTabs())
	h.m.now = func() time.Time { return claudeNow }
	return h
}

func TestLookClaudeRows(t *testing.T) {
	offScreen(t, "the tab bar")
	h := claudeHarness(t, 120, 30)
	golden(t, h, "claude")

	th := theme.Default()
	buf := screenOfView(h)
	x, y := at(t, h, "● needs you")
	wantCell(t, buf, "needs you", x, y, th.NeedsYou, nil)
	x, y = at(t, h, "◌ 45s")
	wantCell(t, buf, "working", x, y, th.Working, nil)
	x, y = at(t, h, "✓ done")
	wantCell(t, buf, "done", x, y, th.Done, nil)
	x, y = at(t, h, "85%")
	wantCell(t, buf, "context at 85%", x, y, th.Running, nil)
	x, y = at(t, h, "38%")
	wantCell(t, buf, "context at 38%", x, y, th.Muted, nil)
	x, y = at(t, h, "wants you to read")
	wantCell(t, buf, "the look line", x, y, th.LookText, th.LookBackground)
	x, y = at(t, h, "README")
	wantCell(t, buf, "the flagged tab's first row", x, y, nil, th.LookBackground)
	wantCell(t, buf, "the flagged tab's row to the edge", 25, y, nil, th.LookBackground)
	x, y = at(t, h, "review")
	wantCell(t, buf, "the group label", x, y, th.Muted, nil)
}

func TestLookClaudeRail(t *testing.T) {
	offScreen(t, "the rail")
	h := claudeHarness(t, 120, 30)
	h.press("ctrl+b", "R")
	golden(t, h, "claude-rail")

	th := theme.Default()
	buf := screenOfView(h)
	for _, c := range []struct {
		sym  string
		want color.Color
	}{{"●", th.NeedsYou}, {"◌", th.Working}, {"✓", th.Done}, {"✦", th.Look}} {
		x, y := at(t, h, c.sym)
		wantCell(t, buf, c.sym, x, y, c.want, nil)
	}
}

func TestStateColoursAreNotRepoColours(t *testing.T) {
	th := theme.Default()
	for _, c := range theme.RepoColours {
		for name, s := range map[string]color.Color{"NeedsYou": th.NeedsYou, "Working": th.Working, "Done": th.Done, "Look": th.Look} {
			if sameColour(s, lipgloss.Color(c)) {
				t.Errorf("%s is the repo colour %s", name, c)
			}
		}
	}
}

func TestWorkingTimeReadsFourMinutesAfterAClockStep(t *testing.T) {
	offScreen(t, "the tab bar")
	h := claudeHarness(t, 120, 30)
	if !strings.Contains(h.plain(), "◌ 45s") {
		t.Fatalf("no 45s on the working tab:\n%s", h.plain())
	}
	h.m.now = func() time.Time { return claudeNow.Add(4 * time.Minute) }
	h.update(workingTickMsg{})
	if !strings.Contains(h.plain(), "◌ 4m ·") {
		t.Errorf("the working time doesn't read 4m after four minutes:\n%s", h.plain())
	}
}

func TestWorkingFor(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0s", 45 * time.Second: "45s", 59 * time.Second: "59s", time.Minute: "1m", 4*time.Minute + 30*time.Second: "4m",
		time.Hour + 5*time.Minute: "1h 5m", 2 * time.Hour: "2h", -time.Second: "0s",
	} {
		if got := workingFor(d); got != want {
			t.Errorf("workingFor(%v) = %q, want %q", d, got, want)
		}
	}
}

// The tick runs only while some tab is working or waiting on A (how long
// for shows), and stops when none is.
func TestWorkingTickRunsOnlyWhileATabWorks(t *testing.T) {
	h := claudeHarness(t, 120, 30)
	if !h.m.ticking {
		t.Fatal("no tick with a tab working")
	}
	if cmd := h.update(workingTickMsg{}); cmd == nil {
		t.Error("the tick didn't go on while a tab works")
	}
	tabs := claudeTabs()
	for i := range tabs {
		tabs[i].State, tabs[i].NeedsYou, tabs[i].Look = "done", "", ""
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	if cmd := h.update(workingTickMsg{}); cmd != nil || h.m.ticking {
		t.Errorf("the tick went on with nothing working (cmd %v, ticking %v)", cmd != nil, h.m.ticking)
	}
	h2 := start(t, testSettings(t), 120, 30, lookTabs)
	if h2.m.ticking {
		t.Error("a tick started with no Claude working")
	}
}

func TestStripCountsTabsWaitingOnYou(t *testing.T) {
	h := claudeHarness(t, 120, 30)
	lines := strings.Split(h.plain(), "\n")
	last := lines[len(lines)-1]
	if !strings.Contains(last, "● 2 waiting") {
		t.Errorf("the strip doesn't say ● 2 waiting: %q", last)
	}
	x, y := at(t, h, "● 2 waiting")
	wantCell(t, screenOfView(h), "the waiting count", x, y, theme.Default().NeedsYou, nil)

	h2 := start(t, testSettings(t), 120, 30, lookTabs)
	if strings.Contains(h2.plain(), "waiting") {
		t.Error("the strip shows waiting with nothing waiting")
	}
}

func TestClaudeRowsFitASmallWindow(t *testing.T) {
	for _, size := range [][2]int{{40, 8}, {80, 8}} {
		h := claudeHarness(t, size[0], size[1])
		for i, l := range strings.Split(h.plain(), "\n") {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%dx%d: row %d is %d wide: %q", size[0], size[1], i, w, l)
			}
		}
	}
}

func TestTabIconsOffDropsTheEmoji(t *testing.T) {
	offScreen(t, "the tab bar")
	s := testSettings(t)
	s.TabIcons = "off"
	h := start(t, s, 120, 30, claudeTabs())
	if strings.Contains(h.plain(), "🐳") {
		t.Errorf("an emoji shows with tabIcons off:\n%s", h.plain())
	}
	h2 := claudeHarness(t, 120, 30)
	if !strings.Contains(h2.plain(), "1 🐳 access") {
		t.Errorf("no emoji between the number and the name:\n%s", h2.plain())
	}
}

// A shell tab keeps running or idle and its folder.
func TestShellTabKeepsItsFolderRow(t *testing.T) {
	offScreen(t, "the tab bar")
	h := start(t, testSettings(t), 120, 30, lookTabs)
	if p := h.plain(); !strings.Contains(p, "idle · ~/inout") || !strings.Contains(p, "running · ~/notes") {
		t.Errorf("a shell tab lost its row:\n%s", p)
	}
}

// The group label always has a blank cell before it, so it never reads as
// part of the name, and gives way before the name is cut under 8 cells.
func TestGroupLabelStandsApartFromTheName(t *testing.T) {
	offScreen(t, "the tab bar")
	h := claudeHarness(t, 120, 30)
	_, y := at(t, h, "review")
	row := strings.Split(h.plain(), "\n")[y]
	if strings.Contains(row, "health review") || !strings.Contains(row, "  review") {
		t.Errorf("the group runs into the name: %q", row)
	}
	tabs := claudeTabs()
	tabs[2].Group = "stage 2 review"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	row = strings.Split(h.plain(), "\n")[5]
	if strings.Contains(row, "stage 2") || !strings.Contains(row, "cell health") {
		t.Errorf("a long group squeezed the name instead of giving way: %q", row)
	}
}

// A flagged row keeps its purple when it's the selected row in the bar: its
// edge takes the selection colour and its name goes bold, so the cursor is
// still seen there.
func TestSelectedFlaggedRowStillShowsTheCursor(t *testing.T) {
	offScreen(t, "the tab bar")
	h := claudeHarness(t, 120, 30)
	th := theme.Default()
	h.press("ctrl+b", "b")
	if h.m.mode != modeTabBar {
		t.Fatalf("mode %v, want the tab bar", h.m.mode)
	}
	for h.m.barSel != 3 {
		h.press("down")
	}
	buf := screenOfView(h)
	x, y := at(t, h, "README")
	wantCell(t, buf, "the selected flagged name", x, y, th.Text, th.LookBackground)
	if c := buf.CellAt(x, y); c == nil || c.Style.Attrs&uv.AttrBold == 0 {
		t.Errorf("the selected flagged tab's name isn't bold")
	}
	wantCell(t, buf, "the selected flagged edge", 1, y, lipgloss.Color("#ff7eb6"), th.Selected)
	wantCell(t, buf, "the selected flagged edge, second row", 1, y+1, nil, th.Selected)
	wantCell(t, buf, "the look line", x, y+1, nil, th.LookBackground)

	h.press("up")
	buf = screenOfView(h)
	wantCell(t, buf, "the flagged edge once the cursor leaves", 1, y, nil, th.LookBackground)
	if c := buf.CellAt(x, y); c == nil || c.Style.Attrs&uv.AttrBold != 0 {
		t.Errorf("the unselected flagged tab's name is bold")
	}
}

// With keyHints off the strip loses the general key hints for the tab but
// keeps a notice and what a mode shows once you are in it. (At 160 columns
// the columns show, so the waiting count is Everything's, not the bar's.)
func TestKeyHintsOffHidesOnlyTheTabsKeyHints(t *testing.T) {
	h := claudeHarness(t, 160, 30)
	last := func() string {
		lines := strings.Split(h.plain(), "\n")
		return lines[len(lines)-1]
	}
	if !strings.Contains(last(), "prefix") {
		t.Fatalf("hints are missing by default: %q", last())
	}
	s := h.m.set
	s.KeyHints = false
	h.m.applySettings(s)
	h.m.notice = "something happened"
	got := last()
	for _, hint := range []string{"prefix", "palette", "next"} {
		if strings.Contains(got, hint) {
			t.Errorf("strip still has %q: %q", hint, got)
		}
	}
	for _, keep := range []string{"something happened"} {
		if !strings.Contains(got, keep) {
			t.Errorf("strip lost %q: %q", keep, got)
		}
	}
	h.press("ctrl+b")
	if got := last(); !strings.Contains(got, "waiting for a key") {
		t.Errorf("the prefix's line is gone: %q", got)
	}
}
