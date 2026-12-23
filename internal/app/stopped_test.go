package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// A session that stopped on an error waits on A with why, in the list and in
// Catch me up. One A paused is listed there too, but asks for nothing.
func TestStoppedAndPausedSessions(t *testing.T) {
	tabs := catchupTabs()
	tabs = append(tabs,
		protocol.TabInfo{ID: "failed", Name: "kettle", Kind: "claude", Running: true, State: "error", Stopped: "usage limit until 9pm", Since: col1Now.Unix() - 300},
		protocol.TabInfo{ID: "held", Name: "teapot", Kind: "claude", Running: true, State: "paused", Since: col1Now.Unix() - 300})
	h := col1Window(t, overviewProjects, tabs, "o")
	failed, _ := h.m.tabInfo("failed")
	held, _ := h.m.tabInfo("held")
	if sym, right := stateRight(failed, col1Now); sym != "✗" || right != "✗" || !wantsYou(sym) || !hasState(failed, "waiting") {
		t.Errorf("the failed one's row has %q %q, or isn't found by waiting", sym, right)
	}
	if sym, right := stateRight(held, col1Now); sym != "‖" || right != "‖" || wantsYou(sym) || held.NeedsAttention() || !hasState(held, "paused") {
		t.Errorf("the paused one's row has %q %q, or isn't found by paused", sym, right)
	}
	if _, n, _, _ := h.m.everythingCounts(); n != 3 {
		t.Errorf("All projects counts %d waiting, want the two that ask and the failed one", n)
	}
	h.press("ctrl+b", "y")
	out := h.plain()
	waiting, paused := strings.Index(out, "WAITING FOR YOU · 3"), strings.Index(out, "PAUSED · 1")
	line, name := strings.Index(out, "stopped: usage limit until 9pm"), strings.LastIndex(out, "teapot")
	if waiting < 0 || line < waiting || paused < line || name < paused {
		t.Errorf("Catch me up:\n%s", out)
	}
}

// Stopping on an error puts up a toast with why; being paused by A doesn't.
func TestStoppedToast(t *testing.T) {
	for state, want := range map[string]string{"error": "stopped", "paused": ""} {
		tabs := catchupTabs()
		h := col1Window(t, overviewProjects, tabs, "o")
		old := h.m.allTabs
		now := append([]protocol.TabInfo(nil), old...)
		for i := range now {
			if now[i].State == "working" && now[i].ID != h.m.Selection().Tab {
				now[i].State, now[i].Stopped = state, "account on hold"
			}
		}
		h.m.toast, h.m.allTabs = nil, now
		h.m.toastChanges(old)
		if want == "" {
			if h.m.toast != nil {
				t.Errorf("%s put up %+v", state, h.m.toast)
			}
			continue
		}
		if h.m.toast == nil {
			t.Fatalf("%s put up no toast", state)
		}
		if glyph, _, word, message := h.m.toastLook(h.m.toast); glyph != "✗" || word != want || message != "account on hold" {
			t.Errorf("the toast says %q %q %q", glyph, word, message)
		}
	}
}

// The Overview's card and a peek give why a session stopped once, with what it
// was doing under it. One too narrow for all of it has the rest below.
func TestWhyASessionStoppedIsSaidOnce(t *testing.T) {
	why := "stopped: usage limit until 9pm"
	tab := protocol.TabInfo{State: "error", Stopped: "usage limit until 9pm", Since: col1Now.Unix() - 300}
	if got := underState(tab, 50); got != "" {
		t.Errorf("wide, %q is said again", got)
	}
	if got := underState(tab, 20); got != why {
		t.Errorf("cut short, it is followed by %q", got)
	}
	// The narrowest that has it all is a cell wider, as what comes after it is
	// cut to "…", and two more for a flag's mark.
	for look, narrowest := range map[string]int{"": 33, "Which colour?": 35} {
		tab.Look = look
		for w := narrowest - 1; w <= narrowest; w++ {
			whole := strings.Contains(stateLine(theme.Default(), sessionFacts{Tab: tab, Now: col1Now}).fit(w).text(), why)
			if again := underState(tab, w) == why; whole != (w == narrowest) || again == whole {
				t.Errorf("flagged %q, %d wide: whole %t, said again %t", look, w, whole, again)
			}
		}
	}
	tab.Look = "Which colour?"
	if got := underState(tab, 50); got != "Which colour?" {
		t.Errorf("flagged too, it is followed by %q", got)
	}
	tabs := append(catchupTabs(), protocol.TabInfo{ID: "failed", Name: "kettle", Kind: "claude", Running: true, State: "error",
		Stopped: "usage limit until 9pm", Since: col1Now.Unix() - 300, Record: &protocol.SessionRecord{Now: "descaling it"}})
	h := col1Window(t, overviewProjects, tabs, "o")
	h.press("ctrl+b", "w")
	if out := h.plain(); strings.Count(out, why) != 1 || !strings.Contains(out, "descaling it") {
		t.Errorf("the Overview:\n%s", out)
	}
}
