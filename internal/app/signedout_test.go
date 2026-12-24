package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// stopTabs is tabs with ids stopped by a failed sign-in, the first longest ago.
func stopTabs(tabs []protocol.TabInfo, ids ...string) []protocol.TabInfo {
	out := slices.Clone(tabs)
	for i := range out {
		if at := slices.Index(ids, out[i].ID); at >= 0 {
			out[i].State, out[i].Stopped, out[i].NeedsYou = "error", claude.SignedOut, ""
			out[i].Since = col1Now.Unix() - 100 + int64(at)
		}
	}
	return out
}

// The sessions a failed sign-in stops have one toast between them, put up when
// the server says so, whatever A is looking at. It counts up while it shows,
// and isn't put up again once it has gone until the server says so again.
func TestSignedOutToast(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	all := h.m.allTabs
	stop := func(ids ...string) string {
		t.Helper()
		old := h.m.allTabs
		h.m.allTabs = stopTabs(all, ids...)
		h.m.toastChanges(old)
		if h.m.shownToast() == nil {
			return ""
		}
		return strings.Join(strings.Fields(ansi.Strip(h.m.toastView(h.m.toast, toastBoxWidth))), " ")
	}
	at := int64(0)
	say := func() {
		at++
		h.server(protocol.Message{Type: protocol.TypeNotified, Notifications: []protocol.Notification{{At: at, Kind: protocol.NotifySignedOut, Why: claude.SignedOut, Text: "x"}}})
	}
	say() // before the tabs that say so
	if got := stop("o"); !strings.Contains(got, "✗ Signed out · 1 stopped so far") || !strings.Contains(got, "/login in one, then Carry on in the palette") {
		t.Errorf("the first, which A is looking at, says %q", got)
	}
	if got := stop("o", "g", "d", "seen"); !strings.Contains(got, "· 4 stopped so far") || h.m.toast.tab != "g" {
		t.Errorf("with three more it says %q and goes to %q, want g: A is on o", got, h.m.toast.tab)
	}
	h.m.clearToast()
	if got := stop("o", "g", "d", "seen", "w1"); got != "" {
		t.Errorf("one more once it has gone put up %q", got)
	}
	say() // it worked and failed again, with these never carried on
	if got := stop("o", "g", "d", "seen", "w1"); !strings.Contains(got, "· 5 stopped so far") {
		t.Errorf("the next time it says %q", got)
	}
}

// They're one row under Needs you, which opens the first that stopped, and
// the entry that said so isn't shown with it.
func TestSignedOutIsOneRow(t *testing.T) {
	in := noteInput{
		History: []protocol.Notification{{At: rowAt(10, 0), Kind: protocol.NotifySignedOut, Why: claude.SignedOut, Text: "Signed out, so sessions are stopping"}},
		Tabs: []protocol.TabInfo{
			{ID: "a", State: "error", Stopped: claude.SignedOut, Since: 200},
			{ID: "b", State: "needs_you", Since: 150},
			{ID: "c", State: "error", Stopped: claude.SignedOut, Since: 100},
			{ID: "d", State: "error", Stopped: "account on hold", Since: 250}},
		Now: noteNow,
	}
	rows := noteRows(in)
	wantRows(t, rows, "NEEDS YOU", "✗ c", "● b", "✗ d", "SINCE YOU LOOKED")
	if r := rows[1]; noteRowText(r) != "✗ Signed out: 2 sessions stopped" || !r.Unread {
		t.Errorf("the row is %+v, %q", r, noteRowText(r))
	}
	flagged := in
	flagged.Tabs = slices.Clone(in.Tabs)
	flagged.Tabs[0].Look, flagged.Tabs[0].LookAt = "Which colour?", 50
	rows = noteRows(flagged)
	wantRows(t, rows, "NEEDS YOU", "✗ c", "✦ a", "● b", "✗ d", "SINCE YOU LOOKED")
	if !strings.Contains(noteRowText(rows[2]), "Which colour?") {
		t.Errorf("one that flagged too: %+v", rows[1:3])
	}
	if r := rows[1]; r.At != 100*1000 {
		t.Errorf("a flag from before it stopped has the row say since %d", r.At)
	}
	in.Count = true
	if n := noteUnread(noteRows(in)); n != 1 {
		t.Errorf("%d unread, want 1", n)
	}
	in.Count, in.Tabs = false, in.Tabs[1:2]
	if rows := noteRows(in); noteRowText(rows[len(rows)-1]) != "✗ Signed out, so sessions are stopping" {
		t.Errorf("once they're going again: %+v", rows)
	}
}

// Catch me up starts with it, and the palette carries them all on, only while
// there are any.
func TestSignedOutCatchUpAndPalette(t *testing.T) {
	carry := func(h *harness) *palItem {
		h.press("ctrl+alt+p")
		typeText(h, "carry on")
		for _, it := range h.m.paletteResults() {
			if it.action == keys.CarryOn {
				return &it
			}
		}
		return nil
	}
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	if it := carry(h); it != nil {
		t.Errorf("with none stopped it has %+v", it)
	}
	h = col1Window(t, overviewProjects, stopTabs(catchupTabs(), "g", "d"), "o")
	h.press("ctrl+b", "y")
	if out := h.plain(); !strings.Contains(out, `Signed out: 2 sessions stopped. Type /login in one, then "Carry on stopped sessions" in the palette.`) {
		t.Errorf("Catch me up:\n%s", out)
	}
	h.press("esc")
	it := carry(h)
	if it == nil || it.label != "Carry on stopped sessions · 2" {
		t.Fatalf("the palette has %+v", it)
	}
	h.press("enter")
	h.srv.last(t, protocol.TypeCarryOn)
}
