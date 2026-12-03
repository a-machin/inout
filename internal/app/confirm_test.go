package app

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// confirmCase is one of InOut's own questions: how to ask it, the box it
// shows (title, body and keys line, verbatim) and what answering yes sends.
type confirmCase struct {
	name  string
	tabs  []protocol.TabInfo
	keys  []string // ask it
	title string
	body  string
	keysL string
	sent  string // the message type y sends; "" for a quit
}

var confirmCases = []confirmCase{
	{"close a Claude tab", threeTabs, []string{"ctrl+b", "2", "ctrl+b", "x"},
		"Close claude?", "Its program stops. The Claude session can be resumed later.", "y close   n / esc keep it", protocol.TypeClose},
	{"close a shell tab", withRunning(), []string{"ctrl+b", "1", "ctrl+b", "x"},
		"Close zsh?", "Its program stops. This can't be undone.", "y close   n / esc keep it", protocol.TypeClose},
	{"quit all", staleTabs, []string{"ctrl+b", "Q"},
		"Close every tab and stop InOut?", "Every tab's program stops, and InOut's server with them.", "y stop everything   n / esc cancel", protocol.TypeShutdown},
	{"reload a Claude tab in place", staleTabs, []string{"ctrl+b", "2", "ctrl+b", "L"},
		"Reload tab 2?", "It moves onto the newer InOut build and keeps running. Claude resumes the same session.", "y reload   n / esc keep it", protocol.TypeReload},
	{"reload a shell tab in place", staleTabs, []string{"ctrl+b", "1", "ctrl+b", "L"},
		"Reload tab 1?", "It moves onto the newer InOut build and keeps running.", "y reload   n / esc keep it", protocol.TypeReload},
	{"reload a shell tab that must restart", staleTabs, []string{"ctrl+b", "3", "ctrl+b", "L"},
		"Reload tab 3?", "Its program is from an older InOut and has to restart.", "y reload   n / esc keep it", protocol.TypeReload},
	{"reload all", staleTabs, nil,
		"Reload 3 tabs?", "1 will restart their program.", "y reload   n / esc cancel", protocol.TypeReloadAll},
	{"close a shell tab with a Claude running", withClaudeInShell(), []string{"ctrl+b", "1", "ctrl+b", "x"},
		"Close zsh?", "Its program stops. The Claude session can be resumed later.", "y close   n / esc keep it", protocol.TypeClose},
	{"reload a shell tab with a Claude running", withClaudeInShell(), []string{"ctrl+b", "1", "ctrl+b", "L"},
		"Reload tab 1?", "It moves onto the newer InOut build and keeps running. Claude resumes the same session.", "y reload   n / esc keep it", protocol.TypeReload},
}

// withRunning is the three tabs with the first running something.
func withRunning() []protocol.TabInfo {
	tabs := append([]protocol.TabInfo(nil), threeTabs...)
	tabs[0].Running = true
	return tabs
}

// boxText is what the confirm box says: its rows' text with the wrapping
// undone (each row trimmed, joined by a space), cut out of the screen.
func boxText(h *harness) string {
	box := h.m.confirmBox()
	bx, by := h.m.centred(box)
	w, rows := lipgloss.Width(box), strings.Split(h.plain(), "\n")
	var out []string
	for _, l := range rows[by+1 : by+lipgloss.Height(box)-1] {
		out = append(out, strings.TrimSpace(ansi.Cut(l, bx+2, bx+w-2)))
	}
	return strings.Join(out, " ")
}

// withClaudeInShell is the three tabs with a Claude running in the first,
// a shell tab.
func withClaudeInShell() []protocol.TabInfo {
	tabs := withRunning()
	tabs[0].State = "working"
	return tabs
}

func askFor(t *testing.T, c confirmCase) *harness {
	t.Helper()
	h := start(t, testSettings(t), 120, 30, c.tabs)
	h.srv.take()
	if c.keys == nil {
		h.m.reloadAll(modeTab) // no key of its own: the palette's "Reload all tabs"
	} else {
		h.press(c.keys...)
	}
	if h.m.mode != modeConfirm {
		t.Fatalf("%s: mode %v, no question\n%s", c.name, h.m.mode, h.plain())
	}
	return h
}

func TestConfirmBoxWording(t *testing.T) {
	for _, c := range confirmCases {
		t.Run(c.name, func(t *testing.T) {
			h := askFor(t, c)
			p := h.plain()
			if got := boxText(h); got != c.body+"  "+c.keysL {
				t.Errorf("the box says %q, want %q then %q", got, c.body, c.keysL)
			}
			if !strings.Contains(p, c.title) {
				t.Errorf("no title %q:\n%s", c.title, p)
			}
			if strings.Contains(p, "y/n") {
				t.Errorf("the strip still carries the question:\n%s", p)
			}
			// Centred in the tab area.
			box := h.m.confirmBox()
			bx, by := h.m.centred(box)
			x, y := at(t, h, c.title)
			if y != by || x <= bx || x > bx+3 {
				t.Errorf("title at %d,%d, box at %d,%d", x, y, bx, by)
			}
		})
	}
}

func TestConfirmAnswers(t *testing.T) {
	for _, c := range confirmCases {
		t.Run(c.name, func(t *testing.T) {
			// A key before the box is armed does nothing.
			h := askFor(t, c)
			h.press("y")
			h.press("n")
			if h.m.mode != modeConfirm {
				t.Fatalf("a key before arming answered: mode %v", h.m.mode)
			}
			h.srv.none(t, c.sent)

			// Another key after arming does nothing.
			h.arm()
			h.press("x")
			if h.m.mode != modeConfirm {
				t.Fatal("another key answered")
			}

			// n and Esc say no.
			for _, no := range []string{"n", "esc"} {
				h.press(no)
				if h.m.mode == modeConfirm {
					t.Fatalf("%s didn't answer", no)
				}
				h.srv.none(t, c.sent)
				h = askFor(t, c)
				h.arm()
			}

			// y says yes.
			cmd := h.press("y")
			if c.sent == protocol.TypeShutdown {
				if !quits(cmd) {
					t.Fatal("y should quit")
				}
			}
			h.srv.last(t, c.sent)
		})
	}
}

func TestConfirmDimsAndLeavesTheStripAlone(t *testing.T) {
	h := askFor(t, confirmCases[3])
	if _, dim := h.m.overDimmed(); !dim {
		t.Error("the screen isn't dimmed")
	}
	if got := h.m.strip(); strings.Contains(got, "Reload") {
		t.Errorf("the strip shows the question: %q", got)
	}
}

func TestClickOutsideTheConfirmBoxSaysNo(t *testing.T) {
	h := askFor(t, confirmCases[3])
	box := h.m.confirmBox()
	bx, by := h.m.centred(box)
	// Inside the box does nothing, armed or not.
	h.arm()
	h.clicked(bx+2, by+1)
	if h.m.mode != modeConfirm {
		t.Fatal("a click in the box answered")
	}
	// Outside before arming does nothing.
	h = askFor(t, confirmCases[3])
	h.clicked(0, 0)
	if h.m.mode != modeConfirm {
		t.Fatal("a click before arming answered")
	}
	h.arm()
	h.clicked(0, 0)
	if h.m.mode == modeConfirm {
		t.Fatal("a click outside didn't say no")
	}
	h.srv.none(t, protocol.TypeReload)
}

func TestConfirmGolden(t *testing.T) {
	h := askFor(t, confirmCases[3])
	h.m.easeStart = h.m.easeStart.Add(-easeInFor)
	golden(t, h, "confirm-reload-120x30")
}
