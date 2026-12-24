package app

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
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
	if !strings.Contains(last, "● 2 need you") {
		t.Errorf("the strip doesn't say ● 2 need you: %q", last)
	}
	x, y := at(t, h, "● 2 need you")
	wantCell(t, screenOfView(h), "the waiting count", x, y, theme.Default().NeedsYou, nil)

	h2 := start(t, testSettings(t), 120, 30, lookTabs)
	if strings.Contains(h2.plain(), "need you") {
		t.Error("the strip says some need you when none do")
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

// With keyHints off the strip loses the general key hints for the tab but
// keeps a notice and what a mode shows once you are in it. (At 160 columns
// the columns show, so the waiting count is Everything's, not the bar's.)
func TestKeyHintsOffHidesOnlyTheTabsKeyHints(t *testing.T) {
	h := claudeHarness(t, 160, 30)
	last := func() string {
		lines := strings.Split(h.plain(), "\n")
		return lines[len(lines)-1]
	}
	if !strings.Contains(last(), "more keys") {
		t.Fatalf("hints are missing by default: %q", last())
	}
	s := h.m.set
	s.KeyHints = false
	h.m.applySettings(s)
	h.m.notice = "something happened"
	got := last()
	for _, hint := range []string{"more keys", "palette", "go to"} {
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
