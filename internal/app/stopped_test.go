package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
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
