package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// splitAt is splitWindow with its clock at claudeNow: a has the keys and b is
// the pane to its right.
func splitAt(t *testing.T) *harness {
	t.Helper()
	h := splitWindow(t)
	h.m.now = func() time.Time { return claudeNow }
	return h
}

func asksToPush(t *protocol.TabInfo) { t.State, t.NeedsYou = "needs_you", "push the fix?" }

func TestNoPopUpForAPaneInView(t *testing.T) {
	h := splitAt(t)
	tabs := threeTabs
	for name, f := range map[string]func(*protocol.TabInfo){
		"needs you": asksToPush,
		"finished":  func(t *protocol.TabInfo) { t.State = "done" },
		"flagged":   func(t *protocol.TabInfo) { t.Look = "Which region?" },
	} {
		change(h, tabs, "b", f)
		if h.m.toast != nil {
			t.Errorf("%s: a pop-up says %+v", name, *h.m.toast)
		}
		change(h, tabs, "b", func(*protocol.TabInfo) {})
	}
	change(h, tabs, "c", asksToPush)
	if !toastShows(h) {
		t.Error("no pop-up for a tab that isn't a pane")
	}
}

func TestAPopUpGoesWhenItsTabBecomesAPane(t *testing.T) {
	h := splitAt(t)
	change(h, threeTabs, "c", func(t *protocol.TabInfo) { t.State = "done" })
	if !toastShows(h) {
		t.Fatal("no pop-up for a tab that isn't a pane")
	}
	h.m.LeaveSplit("b")
	if why := h.m.SplitBeside("c", "a", layout.SideRight); why != "" {
		t.Fatal(why)
	}
	if toastShows(h) {
		t.Error("the pop-up still shows, about a pane in view")
	}
}

func TestAPopUpForAPaneUnderAFloat(t *testing.T) {
	h := splitAt(t)
	openFloat(t, h)
	change(h, withShells(globalShell("fa", 3)), "b", asksToPush)
	if !toastShows(h) {
		t.Error("no pop-up about a pane under a float")
	}
}

func TestAPluginsPopUpShowsAboutAPane(t *testing.T) {
	h := splitAt(t)
	toastWith(h, protocol.Message{Tab: "b", Name: "Tally", Text: "hi"})
	if !toastShows(h) {
		t.Error("a plugin's pop-up about a pane doesn't show")
	}
}

func TestAPaneThatNeedsTheUserSaysSoInItsTitle(t *testing.T) {
	th := theme.Default()
	for symbol, f := range map[string]func(*protocol.TabInfo){
		"●": asksToPush,
		"✦": func(t *protocol.TabInfo) { t.State, t.Look = "done", "Which region?" },
		"◆": func(t *protocol.TabInfo) {
			t.State, t.Attention = "done", []protocol.Attention{{Source: "decisions", Mark: "◆"}}
		},
	} {
		h := splitAt(t)
		change(h, threeTabs, "b", f)
		row := ansi.Strip(ansi.Cut(h.view()[rightPane.Y], rightPane.X+1, rightPane.X+rightPane.W))
		if !strings.HasPrefix(row, " "+symbol+" Top level › claude ") {
			t.Errorf("%s: the title is %q", symbol, row)
		}
		buf := screenOfView(h)
		wantCell(t, buf, symbol+" symbol", rightPane.X+2, rightPane.Y, th.NeedsYou, nil)
		wantCell(t, buf, symbol+" title", rightPane.X+4, rightPane.Y, th.NeedsYou, nil)
		wantCell(t, buf, symbol+" corner", rightPane.X, rightPane.Y, th.Border, nil)
		wantCell(t, buf, symbol+" edge", rightPane.X+rightPane.W-2-ansi.StringWidth(unsplitLong), rightPane.Y, th.Border, nil)
	}
}

func TestAPaneThatDoesntNeedTheUserKeepsItsTitle(t *testing.T) {
	h := splitAt(t)
	pane := layout.Pane{Tab: "b", Rect: rightPane}
	want := h.m.paneFrame(pane)
	for _, state := range []string{"working", "done"} {
		change(h, threeTabs, "b", func(t *protocol.TabInfo) { t.State = state })
		if got := h.m.paneFrame(pane); got != want {
			t.Errorf("%s: drawn as %q, want %q", state, got, want)
		}
	}
}

func TestTheSymbolFitsANarrowPane(t *testing.T) {
	h := splitAt(t)
	change(h, threeTabs, "b", func(t *protocol.TabInfo) {
		asksToPush(t)
		t.Name = strings.Repeat("a long title ", 8)
	})
	top, _, _ := strings.Cut(h.m.paneFrame(layout.Pane{Tab: "b", Rect: layout.Rect{W: 42, H: 10}}), "\n")
	row := ansi.Strip(top)
	if ansi.StringWidth(row) != 42 || !strings.Contains(row, " ● a long title") || !strings.Contains(row, "… ") {
		t.Errorf("the top edge is %d wide: %q", ansi.StringWidth(row), row)
	}
}

// Nothing else on screen says why: no toast shows for a pane in view.
func TestAPaneThatStoppedSaysWhyInItsTitle(t *testing.T) {
	th := theme.Default()
	h := splitAt(t)
	change(h, threeTabs, "b", func(t *protocol.TabInfo) { t.State, t.Stopped = "error", "usage limit" })
	row := ansi.Strip(ansi.Cut(h.view()[rightPane.Y], rightPane.X+1, rightPane.X+rightPane.W))
	if !strings.HasPrefix(row, " ✗ Top level › claude · stopped: usage limit ") {
		t.Errorf("the title is %q", row)
	}
	wantCell(t, screenOfView(h), "✗", rightPane.X+2, rightPane.Y, th.Red, nil)

	change(h, threeTabs, "b", func(t *protocol.TabInfo) {
		t.State, t.Stopped, t.Name = "error", "usage limit", strings.Repeat("a long title ", 8)
	})
	top, _, _ := strings.Cut(h.m.paneFrame(layout.Pane{Tab: "b", Rect: layout.Rect{W: 50, H: 10}}), "\n")
	if row := ansi.Strip(top); ansi.StringWidth(row) != 50 || !strings.Contains(row, "✗ a long title a") || !strings.Contains(row, "… · stopped: usage limit ") {
		t.Errorf("with a long title the top edge is %d wide: %q", ansi.StringWidth(row), row)
	}
}

// The time a limit ends is at the end of the reason, so the title gives way,
// where the tab is first.
func TestAStoppedPaneKeepsItsReasonWhole(t *testing.T) {
	for width, reason := range map[int]string{66: "usage limit until Dec 8 at 7pm", 50: "usage limit until 9pm", 42: "usage limit"} {
		h := splitAt(t)
		change(h, threeTabs, "b", func(t *protocol.TabInfo) { t.State, t.Stopped = "error", reason })
		top, _, _ := strings.Cut(h.m.paneFrame(layout.Pane{Tab: "b", Rect: layout.Rect{W: width, H: 10}}), "\n")
		if row := ansi.Strip(top); ansi.StringWidth(row) != width || !strings.Contains(row, "claude · stopped") || !strings.Contains(row, " · stopped: "+reason+" ") {
			t.Errorf("%d wide: %q", width, row)
		}
	}
}

// Side by side, two that stopped could be told apart only by the list.
func TestTwoStoppedPanesSayWhichTheyAre(t *testing.T) {
	h := splitAt(t)
	stop := func(id, key, name, why string) {
		h.m.allTabs = change(h, h.m.allTabs, id, func(t *protocol.TabInfo) {
			t.ProjectID, t.Repo, t.Role = "p", "inout", "builder"
			t.Key, t.Name, t.State, t.Stopped = key, key+" "+name, "error", why
		})
		h.m.projects = []protocol.ProjectInfo{{ID: "p", Name: "Decisions revamp"}}
	}
	const limit = "usage limit until 10:30pm"
	stop("a", "1A1", "Sending you can see from here", limit)
	stop("b", "1C1", "Popover float", limit)
	row := func(id string, width int) string {
		top, _, _ := strings.Cut(h.m.paneFrame(layout.Pane{Tab: id, Rect: layout.Rect{W: width, H: 10}}), "\n")
		if w := ansi.StringWidth(top); w != width {
			t.Errorf("%s at %d is drawn %d wide", id, width, w)
		}
		return ansi.Strip(top)
	}
	for _, c := range []struct {
		id    string
		width int
		want  string
	}{
		{"a", rightPane.W, " ✗ 1A1 Sending you c… · stopped: " + limit + " "},
		{"b", rightPane.W, " ✗ 1C1 Popover float · stopped: " + limit + " "},
		{"b", 100, " ✗ inout › Decisions revamp › 1C1 Popover float · stopped: " + limit + " "}, // it fits
		{"b", 85, " ✗ Decisions revamp › 1C1 Popover float · stopped: " + limit + " "},
		{"b", 42, " ✗ 1C1 Po… · stopped: "},
	} {
		if got := row(c.id, c.width); !strings.Contains(got, c.want) {
			t.Errorf("%s at %d: %q, want %q", c.id, c.width, got, c.want)
		}
	}
	stop("b", "10B12-long", "Popover float", limit)
	if got := row("b", 42); !strings.Contains(got, " ✗ 10B12-long… · stopped: ") {
		t.Errorf("a long key: %q", got)
	}
	stop("b", "10B12-long", "", limit)
	h.m.allTabs = change(h, h.m.allTabs, "b", func(t *protocol.TabInfo) { t.Name = t.Key }) // as with no title
	if got := row("b", 42); !strings.Contains(got, " ✗ 10B12-long · stopped: ") {
		t.Errorf("only a long key: %q", got)
	}
}

// A session flags its tab in the middle of a turn, and neither a toast nor the
// desktop says so for a pane in view.
func TestAPaneFlaggedWhileItWorksSaysSoInItsTitle(t *testing.T) {
	h := splitAt(t)
	change(h, threeTabs, "b", func(t *protocol.TabInfo) { t.State, t.Look = "working", "Which region?" })
	row := ansi.Strip(ansi.Cut(h.view()[rightPane.Y], rightPane.X+1, rightPane.X+rightPane.W))
	if !strings.HasPrefix(row, " ✦ Top level › claude ") {
		t.Errorf("the title is %q", row)
	}
	wantCell(t, screenOfView(h), "✦", rightPane.X+2, rightPane.Y, theme.Default().NeedsYou, nil)
}

func TestAThemeChangeRedrawsEveryPane(t *testing.T) {
	h := splitAt(t)
	h.view() // in the old colours first
	was := h.m.theme.Border
	h.m.takeTheme(settings.NamedTheme("solarized-light"))
	if h.m.theme.Border == was {
		t.Fatal("both themes have the same border, so this shows nothing")
	}
	wantCell(t, screenOfView(h), "the other pane's corner", rightPane.X, rightPane.Y, h.m.theme.Border, nil)
}
