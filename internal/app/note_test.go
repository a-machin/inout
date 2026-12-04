package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// noteHarness is lookHarness with its clock under the test's control.
func noteHarness(t *testing.T) (*harness, *time.Time) {
	t.Helper()
	h := lookHarness(t)
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	h.m.now = func() time.Time { return now }
	return h, &now
}

const noteText = "The deploy needs your OK before it touches the staging database, and the migration it runs can't be undone without a restore"

// noteToast is the note's toast as drawn: its rows and where its top left is.
func noteToast(t *testing.T, h *harness) (x, y int, rows []string) {
	t.Helper()
	return toastRows(t, h)
}

func TestNoteShowsAsATopCentreToast(t *testing.T) {
	h, _ := noteHarness(t)
	before := screenOfView(h)
	h.server(protocol.Message{Type: protocol.TypeNote, Tab: "b", Text: noteText})

	x, y, rows := noteToast(t, h)
	ox, oy := h.m.tabOrigin()
	tabW, _ := h.m.tabArea()
	box, _, _ := h.m.toastBox(h.m.toast)
	width := ansi.StringWidth(strings.Split(box, "\n")[0])
	if y != oy || x != ox+(tabW-width)/2 {
		t.Fatalf("the note is at %d,%d, %d wide: want the top centre of the tab area (%d,%d wide %d)", x, y, width, ox, oy, tabW)
	}
	if width > toastWidth {
		t.Fatalf("the note is %d wide", width)
	}
	if rows[0] != edgeGlyph+"stage 1 plan  needs you" {
		t.Fatalf("first row %q", rows[0])
	}
	// The look text is cut to fit, on one row.
	if len(rows) != 2 || !strings.HasPrefix(rows[1], edgeGlyph+"The deploy needs your OK") || !strings.HasSuffix(rows[1], "…") {
		t.Fatalf("rows %q", rows)
	}
	if strings.Contains(h.plain(), "Claude found") {
		t.Fatal("the old title is still there")
	}
	th := theme.Default()
	buf := screenOfView(h)
	wantCell(t, buf, "the edge", x, y, th.Accent, th.Raised)
	wantCell(t, buf, "the title", x+1, y, th.Accent, th.Raised)
	wantCell(t, buf, "the text", x+1, y+1, th.Text, th.Raised)
	// Nothing is dimmed: the bar and the tab keep their colours.
	for _, c := range []struct {
		what string
		x, y int
	}{{"the bar", 3, 1}, {"the tab's first row", ox, oy + 3}, {"the tab under the toast", ox + 2, oy + 4}} {
		was := before.CellAt(c.x, c.y)
		wantCell(t, buf, c.what, c.x, c.y, was.Style.Fg, was.Style.Bg)
	}
}

func TestNoteGoesAfterSixSeconds(t *testing.T) {
	h, now := noteHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNote, Tab: "b", Text: "Which region?"})
	*now = now.Add(5900 * time.Millisecond)
	if !strings.Contains(h.plain(), "Which region?") {
		t.Fatal("the note went before 6 s")
	}
	*now = now.Add(100 * time.Millisecond)
	h.update(toastGoneMsg{})
	if strings.Contains(h.plain(), "Which region?") {
		t.Fatalf("the note is still there after 6 s:\n%s", h.plain())
	}
}

// A note is about its tab: it shows only while the window is on it.
func TestNoteOnlyOverItsTab(t *testing.T) {
	h, _ := noteHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNote, Tab: "a", Text: "Over there"})
	if strings.Contains(h.plain(), "Over there") {
		t.Fatal("a note for tab a shows over tab b")
	}
	h.press("ctrl+b", "1")
	if !strings.Contains(h.plain(), "Over there") {
		t.Fatal("going to tab a in time doesn't show its note")
	}
}

// A newer note replaces the last, and has its own 6 s; a toast replaces a
// note too.
func TestNoteNewerReplaces(t *testing.T) {
	h, now := noteHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNote, Tab: "b", Text: "First"})
	*now = now.Add(4 * time.Second)
	h.server(protocol.Message{Type: protocol.TypeNote, Tab: "b", Text: "Second"})
	*now = now.Add(4 * time.Second)
	h.update(toastGoneMsg{})
	if p := h.plain(); strings.Contains(p, "First") || !strings.Contains(p, "Second") {
		t.Fatalf("after a second note:\n%s", p)
	}
	h.server(protocol.Message{Type: protocol.TypeToast, Name: "Tally", Text: "A toast"})
	if p := h.plain(); strings.Contains(p, "Second") || !strings.Contains(p, "A toast") {
		t.Fatalf("after a toast:\n%s", p)
	}
}

func TestToastShowsTheSymbolInItsColour(t *testing.T) {
	h, _ := noteHarness(t)
	h.m.set.TabIcons = "symbols"
	for i := range h.m.tabs {
		h.m.tabs[i].Emoji = []string{"🦊", "🐙", "🌵", "🍋", "🐝", "🦉"}[i%6]
		h.m.allTabs[i].Emoji = h.m.tabs[i].Emoji
	}
	h.server(protocol.Message{Type: protocol.TypeNote, Tab: "b", Text: noteText})
	x, y, rows := noteToast(t, h)
	var tab protocol.TabInfo
	for _, tb := range h.m.tabs {
		if tb.ID == "b" {
			tab = tb
		}
	}
	shape, slot := symbolFor(h.m.symbolSlots(), "b", tab.Emoji)
	if tab.Emoji == "" || !strings.HasPrefix(rows[0], edgeGlyph+shape+" ") {
		t.Fatalf("first row %q, want it to open with %q (emoji %q)", rows[0], shape, tab.Emoji)
	}
	th := theme.Default()
	buf := screenOfView(h)
	wantCell(t, buf, "the symbol", x+1, y, th.Symbols[slot/8], th.Raised)
	wantCell(t, buf, "the name after it", x+3, y, th.Accent, th.Raised)
}
