package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// limitTabs is tabs with ids stopped at a limit until when that lifts then.
func limitTabs(tabs []protocol.TabInfo, when string, lifts int64, ids ...string) []protocol.TabInfo {
	out := stopTabs(tabs, ids...)
	for i := range out {
		if slices.Contains(ids, out[i].ID) {
			out[i].Stopped, out[i].Lifts = "usage limit until "+when, lifts
		}
	}
	return out
}

// Sessions stopped at a limit have one toast with when it lifts, counting only
// those of that limit.
func TestLimitToast(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	lifts := col1Now.Unix() + 3600
	old := h.m.allTabs
	h.m.allTabs = limitTabs(limitTabs(old, "9pm", lifts, "g", "d"), "Dec 28 at 7pm", lifts+9999, "seen")
	h.m.toastChanges(old)
	if h.m.toast != nil {
		t.Fatalf("one of them has a toast of its own: %+v", h.m.toast)
	}
	h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{{At: 1, Kind: protocol.NotifyLimit, Why: "usage limit until 9pm", Lifts: lifts, Text: "x"}}})
	if h.m.toast == nil {
		t.Fatal("no toast")
	}
	got := strings.Join(strings.Fields(ansi.Strip(h.m.toastView(h.m.toast, toastBoxWidth))), " ")
	if !strings.Contains(got, "✗ Usage limit until 9pm · 2 stopped") || !strings.Contains(got, "They should carry on when it lifts") || h.m.toast.tab != "g" {
		t.Errorf("it says %q and goes to %q", got, h.m.toast.tab)
	}
}

// Each limit is one row, which says so once it has lifted with some left.
func TestALimitIsOneRow(t *testing.T) {
	now := noteNow.Unix()
	in := noteInput{
		History: []protocol.Notification{{At: rowAt(10, 0), Kind: protocol.NotifyLimit, Why: "usage limit until 9pm", Lifts: now + 60, Text: "Usage limit until 9pm, so sessions are stopping"}},
		Tabs: []protocol.TabInfo{
			{ID: "a", State: "error", Stopped: "usage limit until 9pm", Lifts: now + 60, Since: 200},
			{ID: "b", State: "error", Stopped: "usage limit until Dec 28 at 7pm", Lifts: now + 9999, Since: 150},
			{ID: "c", State: "error", Stopped: "usage limit until 9pm", Lifts: now + 60, Since: 100}},
		Now: noteNow,
	}
	rows := noteRows(in)
	wantRows(t, rows, "NEEDS YOU", "✗ c", "✗ b", "SINCE YOU LOOKED")
	if a, b := noteRowText(rows[1]), noteRowText(rows[2]); a != "✗ Usage limit until 9pm: 2 sessions stopped" || b != "✗ Usage limit until Dec 28 at 7pm: 1 session stopped" {
		t.Errorf("the rows are %q and %q", a, b)
	}
	if keyOfNote(rows[1]) == keyOfNote(rows[2]) {
		t.Error("the two rows are one to the cursor")
	}
	// One left from yesterday's, that lifted at the same time of day.
	in.Tabs[2].Lifts = now - 86400
	rows = noteRows(in)
	wantRows(t, rows, "NEEDS YOU", "✗ c", "✗ b", "✗ a", "SINCE YOU LOOKED")
	if c, a := noteRowText(rows[1]), noteRowText(rows[3]); c != "✗ Usage limit over: 1 session still stopped" || a != "✗ Usage limit until 9pm: 1 session stopped" {
		t.Errorf("yesterday's is %q and today's %q", c, a)
	}
	// Another agent's limit is its own.
	in.Tabs[1].OtherAgent = "Codex"
	if got := noteRows(in)[2]; got.Together != (cause{}) {
		t.Errorf("another agent's row is %+v", got)
	}
}

// Catch me up says it, and the palette offers to carry on only those that a
// lifted limit left behind.
func TestLimitCatchUpAndPalette(t *testing.T) {
	for _, c := range []struct {
		lifts int64
		says  string
		offer string
	}{
		{3600, "Usage limit until 9pm: 2 sessions stopped. They should carry on by themselves when it lifts.", ""},
		{-60, "Usage limit until 9pm: 2 sessions stopped.", ""},
		{-600, `Usage limit over: 2 sessions still stopped. Pick "Carry on stopped sessions" in the palette.`, "Carry on stopped sessions · 2"},
	} {
		h := col1Window(t, overviewProjects, limitTabs(catchupTabs(), "9pm", col1Now.Unix()+c.lifts, "g", "d"), "o")
		h.press("ctrl+b", "y")
		if out := h.plain(); !strings.Contains(out, c.says) {
			t.Errorf("lifting in %d, want %q:\n%s", c.lifts, c.says, out)
		}
		h.press("esc", "ctrl+alt+p")
		typeText(h, "carry on")
		got := ""
		for _, it := range h.m.paletteResults() {
			if it.action == keys.CarryOn {
				got = it.label
			}
		}
		if got != c.offer {
			t.Errorf("lifting in %d the palette has %q, want %q", c.lifts, got, c.offer)
		}
	}
}

// With one limit running and another lifted, Catch me up starts with those
// the lifted one left behind, though they stopped later.
func TestCatchUpStartsWithThoseToCarryOn(t *testing.T) {
	now := col1Now.Unix()
	tabs := limitTabs(limitTabs(catchupTabs(), "9pm", now+3600, "g", "d"), "3pm", now-600, "seen")
	for i := range tabs {
		if tabs[i].ID == "seen" {
			tabs[i].Since = now - 50
		}
	}
	h := col1Window(t, overviewProjects, tabs, "o")
	h.press("ctrl+b", "y")
	if out := h.plain(); !strings.Contains(out, "Usage limit over: 1 session still stopped.") {
		t.Errorf("Catch me up:\n%s", out)
	}
}
