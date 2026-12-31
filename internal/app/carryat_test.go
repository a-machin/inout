package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/timetext"
)

// carryOffered answers the question that's up with an offer for project p.
func carryOffered(h *harness, set map[string]int64, at int64, what string) {
	h.server(protocol.Message{Type: protocol.TypeCarryAt, Carry: &protocol.Carry{Set: set, Offer: &protocol.CarryOffer{Project: "p", At: at, What: what, Start: 4}}})
}

func TestCarryOnAtATime(t *testing.T) {
	h := budgetWindow(t)
	h.m.do(keys.CarryOnAt)
	if m := h.srv.last(t, protocol.TypeCarryAt); m.Project != "p" || m.Text != "" {
		t.Errorf("it asked for the offer with %+v", m)
	}
	if out := h.plain(); !strings.Contains(out, "Carry on at  18:00 or 6pm") {
		t.Fatalf("with no offer it doesn't ask for a time:\n%s", out)
	}
	h.srv.take()
	typeText(h, "6pm")
	if out := h.plain(); strings.Contains(out, "18:00 or") {
		t.Error("the help stays beside what's typed")
	}
	h.press("enter")
	if m := h.srv.last(t, protocol.TypeCarryAt); m.Project != "p" || m.Text != "6pm" {
		t.Errorf("it sent %+v", m)
	}
	if h.m.mode != modeTab || h.m.carrying != nil {
		t.Error("it's still asking")
	}
}

func TestCarryOnWhenUsageComesBack(t *testing.T) {
	h := budgetWindow(t)
	h.m.do(keys.CarryOnAt)
	h.srv.take()
	h.update(tea.WindowSizeMsg{Width: 80, Height: 40})
	for _, typed := range []string{"", "usage"} {
		typeText(h, typed)
		h.press("enter")
		h.srv.none(t, protocol.TypeCarryAt)
		if out := h.plain(); h.m.mode != modeRename || !strings.Contains(out, "reset time unknown, so type 18:00") {
			t.Errorf("%q with nothing to offer:\n%s", typed, out)
		}
	}
	// The offer can come after Enter was pressed.
	carryOffered(h, nil, col1Now.Add(time.Hour).Unix(), protocol.CarryFive)
	if strings.Contains(h.plain(), "reset time unknown") {
		t.Error("it still says it's unknown")
	}
	carryOffered(h, nil, 0, "")
	h.press("ctrl+u", "enter", "esc", "esc")
	h.m.do(keys.RenameTab)
	h.press("ctrl+u")
	if strings.Contains(h.plain(), "reset time unknown") {
		t.Error("renaming a tab says why the time wasn't taken")
	}
	h.press("esc", "esc")
	h = budgetWindow(t)

	at := col1Now.Add(2 * time.Hour).Unix()
	h.m.do(keys.CarryOnAt)
	carryOffered(h, nil, at, protocol.CarryFive)
	if out := h.plain(); !strings.Contains(out, "⏎ when your five hours reset, ") {
		t.Fatalf("it isn't offered:\n%s", out)
	}
	golden(t, h, "carry-on-at")
	h.srv.take()
	h.press("enter")
	if m := h.srv.last(t, protocol.TypeCarryAt); m.Text != "usage" || m.Project != "p" {
		t.Errorf("it sent %+v", m)
	}
}

// Enter alone leaves a time that's set as it is, though there's an offer.
func TestCarryOnAtIsShownAndKept(t *testing.T) {
	h := budgetWindow(t)
	at := col1Now.Add(2 * time.Hour).Unix()
	h.server(protocol.Message{Type: protocol.TypeCarryAt, Carry: &protocol.Carry{Set: map[string]int64{"p": at}}})
	if out := h.plain(); !strings.Contains(out, "Carrying on at ") {
		t.Errorf("the Session block doesn't say:\n%s", out)
	}
	golden(t, h, "carry-on-set")
	h.m.do(keys.CarryOnAt)
	carryOffered(h, map[string]int64{"p": at}, at+60, protocol.CarryWeek)
	if out := h.plain(); !strings.Contains(out, "new time, usage or off") {
		t.Errorf("it doesn't say how to clear it:\n%s", out)
	}
	h.srv.take()
	h.press("enter")
	h.srv.none(t, protocol.TypeCarryAt)
	h.server(protocol.Message{Type: protocol.TypeCarryAt, Carry: &protocol.Carry{}})
	if out := h.plain(); strings.Contains(out, "Carrying on at ") {
		t.Error("it says so once it's cleared")
	}
	// One for every session shows in each project too.
	h.server(protocol.Message{Type: protocol.TypeCarryAt, Carry: &protocol.Carry{Set: map[string]int64{"": at}}})
	if out := h.plain(); !strings.Contains(out, "Carrying on at ") {
		t.Error("the one for everything isn't shown")
	}
	h.m.do(keys.CarryOnAt)
	carryOffered(h, map[string]int64{"": at}, at+60, protocol.CarryWeek)
	if out := h.plain(); !strings.Contains(out, " · here: time, usage or off") {
		t.Errorf("it doesn't say it's for every project:\n%s", out)
	}
	h.srv.take()
	h.press("enter")
	h.srv.none(t, protocol.TypeCarryAt)
}

// It gives way to what a session asks in a short block, and a project left out
// of the one for every session doesn't show it.
func TestTheCarryOnLineGivesWay(t *testing.T) {
	draw := func(tab protocol.TabInfo) string {
		var out []string
		for _, l := range blockLines(theme.Default(), sessionFacts{Tab: tab, Now: sessionNow, CarryAt: sessionNow.Add(time.Hour).Unix()}, 34, 5) {
			out = append(out, l.text())
		}
		return strings.Join(out, "\n")
	}
	if got := draw(textBoxTab()); !strings.Contains(got, "Carrying on at") {
		t.Errorf("in 5 rows:\n%s", got)
	}
	asks := withTab(textBoxTab(), func(tab *protocol.TabInfo) { tab.State, tab.NeedsYou = "needs_you", "Drop the old box?" })
	if got := draw(asks); strings.Contains(got, "Carrying") || !strings.Contains(got, "Drop the old box?") {
		t.Errorf("asking, in 5 rows:\n%s", got)
	}
	m := &Model{carrySet: map[string]int64{"": 5, "p": 0}}
	if m.carryFor("p") != 0 || m.carryFor("q") != 5 {
		t.Errorf("p has %d and q %d", m.carryFor("p"), m.carryFor("q"))
	}
}

// Before they confirm, the bar says how many sessions start and what each costs,
// with nothing typed and with a time typed, at 80 columns too.
func TestCarryOnAtSaysWhatItCosts(t *testing.T) {
	at := col1Now.Add(2 * time.Hour).Unix()
	clock := timetext.Soon(time.Unix(at, 0), col1Now)
	for _, c := range []struct {
		w, n        int
		what, typed string
		want        string
	}{
		{170, 10, protocol.CarryFive, "", "⏎ when your five hours reset, " + clock + " · or type 18:00 or 6pm · 10 sessions, read again in full if quiet over an hour"},
		{80, 10, protocol.CarryFive, "", "⏎ " + clock + " · 10 sessions, reread in full if quiet 1h+"},
		{80, 10, protocol.CarryWeek, "", "⏎ " + clock + " · 10 sessions, reread in full"},
		{170, 10, protocol.CarryFive, "6pm", "6pm · 10 sessions, read again in full if quiet over an hour"},
		{80, 10, protocol.CarryFive, "18:00", "18:00 · 10 sessions, reread in full if quiet 1h+"},
		{80, 100, protocol.CarryLimit, "18:00", "18:00 · up to 100 sessions, reread in full"},
		{170, 1, protocol.CarryFive, "6pm", "6pm · 1 session, read again in full if quiet over an hour"},
		{170, 10, protocol.CarryFive, "off", ""},
		{170, 0, protocol.CarryFive, "6pm", ""},
	} {
		h := budgetWindow(t)
		h.update(tea.WindowSizeMsg{Width: c.w, Height: 40})
		h.m.do(keys.CarryOnAt)
		h.server(protocol.Message{Type: protocol.TypeCarryAt, Carry: &protocol.Carry{Offer: &protocol.CarryOffer{Project: "p", At: at, What: c.what, Start: c.n}}})
		typeText(h, c.typed)
		lines := strings.Split(strings.TrimRight(h.plain(), "\n"), "\n")
		bar := lines[len(lines)-1]
		if c.want == "" && strings.Contains(bar, "session") || !strings.Contains(bar, c.want) {
			t.Errorf("at %d columns with %q typed and %d to start, want %q:\n%s", c.w, c.typed, c.n, c.want, bar)
		}
		if strings.Contains(bar, "…") {
			t.Errorf("at %d columns with %q typed it's cut: %s", c.w, c.typed, bar)
		}
	}
}

func TestRenamingAfterCarryOnAt(t *testing.T) {
	h := budgetWindow(t)
	h.m.do(keys.CarryOnAt)
	h.press("esc", "esc")
	h.m.do(keys.RenameTab)
	if out := h.plain(); h.m.carrying != nil || !strings.Contains(out, "Rename") {
		t.Errorf("it asks for something else:\n%s", out)
	}
}

// What isn't a time leaves the question open, so what's typed next doesn't go
// to the session.
func TestCarryOnAtStaysOpenForABadTime(t *testing.T) {
	for _, w := range []int{170, 80} {
		h := budgetWindow(t)
		h.update(tea.WindowSizeMsg{Width: w, Height: 40})
		h.m.do(keys.CarryOnAt)
		h.srv.take()
		typeText(h, "soup")
		h.press("enter")
		h.srv.none(t, protocol.TypeCarryAt)
		if out := h.plain(); h.m.mode != modeRename || !strings.Contains(out, "soup · not a time: type 18:00 or 6pm, or off") {
			t.Fatalf("at %d columns:\n%s", w, out)
		}
		h.press("ctrl+u")
		if strings.Contains(h.plain(), "not a time") {
			t.Error("it still says so once it's changed")
		}
		typeText(h, "6pm")
		h.press("enter")
		if m := h.srv.last(t, protocol.TypeCarryAt); m.Text != "6pm" || h.m.mode != modeTab {
			t.Errorf("then it sent %+v", m)
		}
	}
	for _, word := range []string{"off", "Usage", "never"} {
		h := budgetWindow(t)
		h.m.do(keys.CarryOnAt)
		carryOffered(h, nil, col1Now.Add(time.Hour).Unix(), protocol.CarryFive)
		h.srv.take()
		typeText(h, word)
		h.press("enter")
		if m := h.srv.last(t, protocol.TypeCarryAt); m.Text != word {
			t.Errorf("%q sent %+v", word, m)
		}
	}
}

// With none to start, the offer isn't cut in a narrow window.
func TestTheOfferFitsWithNoneToStart(t *testing.T) {
	h := budgetWindow(t)
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.m.do(keys.CarryOnAt)
	at := col1Now.Add(12 * time.Hour).Unix()
	h.server(protocol.Message{Type: protocol.TypeCarryAt, Carry: &protocol.Carry{Offer: &protocol.CarryOffer{Project: "p", At: at, What: protocol.CarryFive}}})
	lines := strings.Split(strings.TrimRight(h.plain(), "\n"), "\n")
	if bar := lines[len(lines)-1]; strings.Contains(bar, "…") || !strings.Contains(bar, "⏎ "+timetext.Soon(time.Unix(at, 0), col1Now)) {
		t.Errorf("the bar is %q", bar)
	}
}
