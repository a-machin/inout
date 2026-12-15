package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// popupLines is tabPopupLines for tab as tab 1 in a window at claudeNow.
func popupLines(t *testing.T, tab protocol.TabInfo) []string {
	t.Helper()
	h := start(t, testSettings(t), 120, 32, []protocol.TabInfo{tab})
	h.m.now = func() time.Time { return claudeNow }
	return h.m.tabPopupLines(tab, 0)
}

// hasLine fails unless lines holds want.
func hasLine(t *testing.T, lines []string, want string) {
	t.Helper()
	if !slices.Contains(lines, want) {
		t.Errorf("no line %q in:\n%s", want, strings.Join(lines, "\n"))
	}
}

func TestTabPopupLines(t *testing.T) {
	base := protocol.TabInfo{ID: "a", Name: "claude", Kind: "claude", Cwd: "/home/me/one", Running: true}
	with := func(f func(*protocol.TabInfo)) protocol.TabInfo {
		tab := base
		f(&tab)
		return tab
	}
	cases := []struct {
		name string
		tab  protocol.TabInfo
		want string
	}{
		{"stale", with(func(t *protocol.TabInfo) { t.Stale = true }), "Running on an older InOut build. Prefix then L to reload it."},
		{"working", with(func(t *protocol.TabInfo) {
			t.State, t.Since = "working", claudeNow.Add(-67*time.Minute).Unix()
		}), "Claude has been working on this turn for 1 hour 7 minutes"},
		{"compacting", with(func(t *protocol.TabInfo) { t.ContextUsed, t.ContextWindow = 94, 100 }), "94% of Claude's context used; it will compact soon"},
		{"context", with(func(t *protocol.TabInfo) { t.ContextUsed, t.ContextWindow = 38, 100 }), "38% of Claude's context used"},
		{"done", with(func(t *protocol.TabInfo) { t.State = "done" }), "Claude finished its turn and is waiting for you"},
		{"group", with(func(t *protocol.TabInfo) { t.Group = "InOut" }), "In the group InOut"},
		{"needs you", with(func(t *protocol.TabInfo) { t.State, t.NeedsYou = "needs_you", "Push to main?" }), "Claude is waiting for you: Push to main?"},
		{"look", with(func(t *protocol.TabInfo) { t.Look = "Review the plan" }), "Claude flagged this tab: Review the plan"},
		{"action", with(func(t *protocol.TabInfo) { t.State, t.LastAction = "working", "Bash go test ./..." }), "Last thing it did: Bash go test ./..."},
		{"busy shell", protocol.TabInfo{ID: "a", Name: "go", Kind: "shell", Running: true, Command: "go test ./..."}, "Running: go test ./..."},
		{"idle shell", protocol.TabInfo{ID: "a", Name: "zsh", Kind: "shell", Command: "/bin/zsh -l"}, "Idle at a prompt"},
		{"unreadable command", protocol.TabInfo{ID: "a", Name: "zsh", Kind: "shell", Running: true}, "Running a command InOut can't read"},
		{"offer", with(func(t *protocol.TabInfo) { t.Offering, t.Found = true, 1 }), "Offering a file to open"},
		{"found", with(func(t *protocol.TabInfo) { t.Found = 3 }), "3 found files you haven't opened (f)"},
		{"repo", with(func(t *protocol.TabInfo) { t.Repo, t.Colour = "/home/me/one", "#7dcfff" }), "Repo ~/one, shown in this colour"},
		{"badge", with(func(t *protocol.TabInfo) {
			t.Decorations = []protocol.Decoration{{Plugin: "tally", Slot: "tab.badge", Text: "3 open"}}
		}), "tally: 3 open"},
		{"folder", base, "In ~/one"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { hasLine(t, popupLines(t, c.tab), c.want) })
	}
}

func TestTabPopupDurations(t *testing.T) {
	for d, want := range map[time.Duration]string{
		67 * time.Minute:  "1 hour 7 minutes",
		4 * time.Minute:   "4 minutes",
		time.Minute:       "1 minute",
		20 * time.Second:  "under a minute",
		2 * time.Hour:     "2 hours",
		121 * time.Minute: "2 hours 1 minute",
	} {
		if got := spelledOut(d); got != want {
			t.Errorf("spelledOut(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestTabPopupBareTab(t *testing.T) {
	// A tab with no state, group or badges: its title, folder and keys, and
	// nothing else, with no blank lines.
	lines := popupLines(t, protocol.TabInfo{ID: "a", Name: "notes", Kind: "command", Cwd: "/srv/x"})
	want := []string{"1 notes", "In /srv/x", "enter open  r rename  x close  K/J move"}
	if !slices.Equal(lines, want) {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
}

func TestTabPopupKeys(t *testing.T) {
	keysOf := func(tab protocol.TabInfo) string {
		lines := popupLines(t, tab)
		return lines[len(lines)-1]
	}
	idle := protocol.TabInfo{ID: "a", Name: "zsh", Kind: "shell", Command: "/bin/zsh -l"}
	if k := keysOf(idle); strings.Contains(k, "c whole command") || strings.Contains(k, "f found") {
		t.Errorf("an idle shell with nothing found lists %q", k)
	}
	busy := idle
	busy.Running, busy.Command, busy.Found, busy.Stale = true, "sleep 30", 2, true
	k := keysOf(busy)
	for _, want := range []string{"c whole command", "f found", "L reload"} {
		if !strings.Contains(k, want) {
			t.Errorf("keys %q lack %q", k, want)
		}
	}
}

func TestTabPopupCleansText(t *testing.T) {
	tab := protocol.TabInfo{ID: "a", Name: "sh", Kind: "shell", Running: true, Command: "printf '\x1b[31mred\x1b[0m\nnext\a'"}
	lines := popupLines(t, tab)
	for _, l := range lines {
		for _, r := range l {
			if r < 0x20 || r == 0x7f {
				t.Fatalf("line %q holds control character %q", l, r)
			}
		}
	}
}

// popupRight is what row y of the plain view shows right of the bar.
func popupRight(h *harness, y int) string {
	rows := strings.Split(h.plain(), "\n")
	if y >= len(rows) {
		return ""
	}
	return ansi.Cut(rows[y], h.m.barWidth(), h.m.w)
}

// tabPopupRow is the first row whose part right of the bar holds s, or -1.
func tabPopupRow(h *harness, s string) int {
	for y := range h.m.h {
		if strings.Contains(popupRight(h, y), s) {
			return y
		}
	}
	return -1
}

func TestTabPopupFollowsHighlight(t *testing.T) {
	offScreen(t, "the tab bar")
	h := start(t, testSettings(t), 120, 32, threeTabs)
	if tabPopupRow(h, "1 zsh") >= 0 {
		t.Fatal("the popup shows outside tab bar mode")
	}
	h.press("ctrl+shift+b")
	h.press("home") // the first tab, whichever had focus
	if y := tabPopupRow(h, "1 zsh"); y != 1 {
		t.Fatalf("popup title for tab 1 on row %d, want 1 (level with it):\n%s", y, h.plain())
	}
	h.press("down")
	if tabPopupRow(h, "1 zsh") >= 0 || tabPopupRow(h, "2 claude") != 3 {
		t.Fatalf("the popup didn't move to tab 2:\n%s", h.plain())
	}
	h.press("esc")
	if tabPopupRow(h, "2 claude") >= 0 {
		t.Fatalf("the popup stays after esc:\n%s", h.plain())
	}
}

func TestTabPopupStaysOnScreen(t *testing.T) {
	offScreen(t, "the tab bar")
	var tabs []protocol.TabInfo
	for i := range 12 {
		tabs = append(tabs, protocol.TabInfo{ID: strconv.Itoa(i), Name: "tab" + strconv.Itoa(i), Kind: "shell", Cwd: "/x", Order: i,
			Group: "Group", Running: true, Command: "sleep 30", Repo: "/x", Colour: "#7dcfff"})
	}
	h := start(t, testSettings(t), 120, 20, tabs)
	h.press("ctrl+shift+b", "end")
	box, _, y := h.m.tabPopup()
	if box == "" {
		t.Fatal("no popup")
	}
	if bottom := y + strings.Count(box, "\n"); bottom >= h.m.h-1 {
		t.Fatalf("the box's bottom row %d reaches the strip on row %d", bottom, h.m.h-1)
	}
	if tabPopupRow(h, "12 tab11") < 0 {
		t.Fatalf("the popup isn't drawn:\n%s", h.plain())
	}
}

func TestTabPopupBesideTheRail(t *testing.T) {
	offScreen(t, "the rail")
	h := start(t, testSettings(t), 80, 24, threeTabs) // a rail below 100 columns
	h.press("ctrl+shift+b", "home")
	box, x, y := h.m.tabPopup()
	// The top edge on row 0, so its first line is level with tab 1 on row 1.
	if box == "" || x != h.m.barWidth() || y != 0 {
		t.Fatalf("popup at %d,%d (box %v), want beside the rail at %d,0", x, y, box != "", h.m.barWidth())
	}
}

func TestTabPopupNotWhenNarrow(t *testing.T) {
	h := start(t, testSettings(t), 40, 20, threeTabs)
	h.press("ctrl+shift+b")
	if box, _, _ := h.m.tabPopup(); box != "" {
		t.Fatalf("a popup in a 40-column window:\n%s", box)
	}
}
