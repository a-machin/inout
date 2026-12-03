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

// noteRows are the rows of the view from the note's title down, cut to the box.
func noteRows(t *testing.T, h *harness) (x, y int, rows []string) {
	t.Helper()
	x, y = at(t, h, " Claude found ")
	x-- // the corner before the title
	lines := strings.Split(h.plain(), "\n")
	for _, l := range lines[y:] {
		box := ansi.Cut(l, x, x+70)
		rows = append(rows, box)
		if strings.HasPrefix(box, "╰") {
			break
		}
	}
	return x, y, rows
}

func TestNoteShowsAtTheTopRight(t *testing.T) {
	h, _ := noteHarness(t)
	before := screenOfView(h)
	h.server(protocol.Message{Type: protocol.TypeNote, Tab: "b", Text: noteText})

	x, y, rows := noteRows(t, h)
	ox, oy := h.m.tabOrigin()
	tabW, _ := h.m.tabArea()
	// The box's top edge ends at its corner; the frame's border follows.
	corner := strings.Index(rows[0], "╮")
	if corner < 0 {
		t.Fatalf("no top right corner in %q", rows[0])
	}
	width := ansi.StringWidth(rows[0][:corner]) + 1
	if y != oy || x+width != ox+tabW {
		t.Fatalf("the note is at %d,%d, %d wide: want its top right at the tab area's (%d,%d)", x, y, width, ox+tabW, oy)
	}
	if width > 70 {
		t.Fatalf("the note is %d wide, more than 70", width)
	}
	// Wrapped on words: every word of the line is there whole.
	var text []string
	for _, r := range rows[1 : len(rows)-1] {
		r = ansi.Cut(r, 0, width)
		text = append(text, strings.TrimSpace(strings.Trim(r, "│")))
	}
	if got := strings.Join(text, " "); got != noteText || len(text) < 2 {
		t.Fatalf("the note says %q over %d rows, want %q wrapped", got, len(text), noteText)
	}

	th := theme.Default()
	buf := screenOfView(h)
	wantCell(t, buf, "the note's border", x, y, th.Look, nil)
	tx, ty := at(t, h, "Claude found")
	wantCell(t, buf, "the note's title", tx, ty, th.Look, nil)
	bx, by := at(t, h, "The deploy")
	wantCell(t, buf, "the note's text", bx, by, th.LookText, th.LookBackground)
	wantCell(t, buf, "the space before it", bx-1, by, nil, th.LookBackground)

	// Nothing is dimmed: the bar and the tab keep their colours.
	for _, c := range []struct {
		what string
		x, y int
	}{{"the bar", 3, 1}, {"the tab's first row", ox, oy}, {"the green mark", ox, oy + 4}, {"the tab under the note's row", ox + 2, oy + len(rows) + 1}} {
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
	h.update(noteGoneMsg{})
	if strings.Contains(h.plain(), "Claude found") || strings.Contains(h.plain(), "Which region?") {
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

// A newer note replaces the last, and has its own 6 s.
func TestNoteNewerReplaces(t *testing.T) {
	h, now := noteHarness(t)
	h.server(protocol.Message{Type: protocol.TypeNote, Tab: "b", Text: "First"})
	*now = now.Add(4 * time.Second)
	h.server(protocol.Message{Type: protocol.TypeNote, Tab: "b", Text: "Second"})
	*now = now.Add(4 * time.Second)
	h.update(noteGoneMsg{})
	if p := h.plain(); strings.Contains(p, "First") || !strings.Contains(p, "Second") {
		t.Fatalf("after a second note:\n%s", p)
	}
}
