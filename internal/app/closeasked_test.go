package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// Closing a session says it has a question up, one asked in chat as well as one
// in a box, however it's closed.
func TestClosingSaysAQuestionIsUnanswered(t *testing.T) {
	for name, inChat := range map[string]bool{"in a box": false, "in chat": true} {
		for how, press := range map[string]func(h *harness){
			"the key": func(h *harness) { h.m.closeTab(tabIndex(h.m.tabs, "r1")) },
			"x":       func(h *harness) { h.m.shell.session.AskClose(h.m, "r1") },
		} {
			h, _ := focusHarness(t)
			tabs := nowAsks(focusTabsList(), "r1", "push it?", h.m.now())
			tabs[0].InChat, tabs[0].Running = inChat, true
			h.focusOn(nil, tabs...)
			h.srv.take()
			press(h)
			got := ""
			if c := h.m.confirm; c != nil {
				got = c.body
			} else if b := h.m.shell.session; b.asking { // in the Session block
				for _, l := range closeLines(h.m, h.m.factsOf(tabs[0]), 34) {
					got += l.text() + " "
				}
			}
			if !strings.Contains(got, "It has a question you haven't answered") {
				t.Errorf("%s, by %s: it says %q", name, how, got)
			}
			for _, m := range h.srv.take() {
				if m.Type == protocol.TypeClose {
					t.Errorf("%s, by %s: closed without a yes", name, how)
				}
			}
		}
	}
}

func TestClosingTheOtherGoesSaysAQuestionIsUnanswered(t *testing.T) {
	h := goesWindow(t)
	for i := range h.m.allTabs {
		if h.m.allTabs[i].ID == "row" {
			h.m.allTabs[i].State, h.m.allTabs[i].NeedsYou, h.m.allTabs[i].InChat = "needs_you", "Which side?", true
		}
	}
	h.press("p")
	if got := h.m.confirm.body; !strings.Contains(got, "A row on top has a question you haven't answered. ") {
		t.Errorf("it says %q", got)
	}
}
