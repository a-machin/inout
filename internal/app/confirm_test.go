package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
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
		"Close every tab and stop InOut?", "Every tab's program stops, and InOut's server with them.", "y stop everything   n / esc keep it", protocol.TypeShutdown},
	{"reload a Claude tab in place", staleTabs, []string{"ctrl+b", "2", "ctrl+b", "L"},
		"Update tab 2 to the newest InOut?", "It moves onto the newer InOut build and keeps running. Claude resumes the same session.", "y update it   n / esc not now", protocol.TypeReload},
	{"reload a shell tab in place", staleTabs, []string{"ctrl+b", "1", "ctrl+b", "L"},
		"Update tab 1 to the newest InOut?", "It moves onto the newer InOut build and keeps running.", "y update it   n / esc not now", protocol.TypeReload},
	{"reload a shell tab that must restart", staleTabs, []string{"ctrl+b", "3", "ctrl+b", "L"},
		"Update tab 3 to the newest InOut?", "Its program is from an older InOut and has to restart.", "y update it   n / esc not now", protocol.TypeReload},
	{"reload all", staleTabs, nil,
		"Update 3 tabs to the newest InOut?", "1 will restart their program.", "y update them   n / esc not now", protocol.TypeReloadAll},
	{"close a shell tab with a Claude running", withClaudeInShell(), []string{"ctrl+b", "1", "ctrl+b", "x"},
		"Close zsh?", "Its program stops. The Claude session can be resumed later.", "y close   n / esc keep it", protocol.TypeClose},
	{"reload a shell tab with a Claude running", withClaudeInShell(), []string{"ctrl+b", "1", "ctrl+b", "L"},
		"Update tab 1 to the newest InOut?", "It moves onto the newer InOut build and keeps running. Claude resumes the same session.", "y update it   n / esc not now", protocol.TypeReload},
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
		h.m.reloadAll() // no key of its own: the palette's "Reload all tabs"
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

// answerAt is where the question's box shows text, from its left end to its
// right.
func answerAt(t *testing.T, h *harness, text string) (from, to, y int) {
	t.Helper()
	box := h.m.confirmBox()
	bx, by := h.m.centred(box)
	for i, l := range strings.Split(ansi.Strip(box), "\n") {
		if before, _, ok := strings.Cut(l, text); ok {
			from = bx + ansi.StringWidth(before)
			return from, from + ansi.StringWidth(text) - 1, by + i
		}
	}
	t.Fatalf("the box has no %q:\n%s", text, ansi.Strip(box))
	return 0, 0, 0
}

// A click on an answer is its key: nothing at first, then yes or no. The rest
// of the box is neither, at a width with both on a row and one without.
func TestConfirmAnswersByClick(t *testing.T) {
	questions := []struct {
		name string
		ask  func(t *testing.T) *harness
		sent string
	}{
		{"the side view's", func(t *testing.T) *harness {
			h := sideHarness(t)
			h.sideOpens("Plan", "the plan's text", 1)
			h.press("ctrl+b", "v", "x")
			return h
		}, protocol.TypeSideClose},
		{"closing a session", func(t *testing.T) *harness {
			h := sideHarness(t)
			h.press("ctrl+b", "2", "ctrl+b", "x")
			return h
		}, protocol.TypeClose},
	}
	for _, q := range questions {
		for _, w := range []int{200, 70, 28, 24} {
			t.Run(q.name+" at "+strconv.Itoa(w), func(t *testing.T) {
				ask := func() *harness {
					h := q.ask(t)
					h.resize(w, 30)
					h.srv.take()
					if h.m.mode != modeConfirm {
						t.Fatal("no question")
					}
					return h
				}
				h := ask()
				yes, yesEnd, yesY := answerAt(t, h, "y close")
				no, noEnd, noY := answerAt(t, h, "n / esc keep it")
				if both := yesY == noY; both != (w > 28) {
					t.Errorf("both answers on a row is %v", both)
				}
				// Too soon.
				h.clicked(yes, yesY)
				h.clicked(no, noY)
				if h.m.mode != modeConfirm {
					t.Fatal("a click answered before the wait was over")
				}
				h.arm()
				// The box beside the answers, its edges and its body.
				box := h.m.confirmBox()
				bx, by := h.m.centred(box)
				for _, p := range [][2]int{{yes - 1, yesY}, {yesEnd + 1, yesY}, {no - 1, noY}, {noEnd + 1, noY},
					{yes, yesY - 1}, {no, noY + 1}, {bx, yesY}, {yes, by}} {
					h.clicked(p[0], p[1])
					if h.m.mode != modeConfirm {
						t.Fatalf("a click at %v answered, with yes at %d to %d on %d and no at %d to %d on %d", p, yes, yesEnd, yesY, no, noEnd, noY)
					}
				}
				h.update(tea.MouseClickMsg{X: yes, Y: yesY, Button: tea.MouseRight})
				h.srv.none(t, q.sent)

				for _, x := range []int{yes, yesEnd} {
					h := ask()
					h.arm()
					h.clicked(x, yesY)
					if h.m.mode == modeConfirm {
						t.Fatal("a click on y didn't answer")
					}
					h.srv.last(t, q.sent)
				}
				for _, x := range []int{no, noEnd} {
					h := ask()
					h.arm()
					h.clicked(x, noY)
					if h.m.mode == modeConfirm {
						t.Fatal("a click on n didn't answer")
					}
					h.srv.none(t, q.sent)
				}
			})
		}
	}
	// So narrow that an answer is cut, the row it's on is still its.
	h := questions[0].ask(t)
	h.resize(12, 30)
	h.arm()
	box := h.m.confirmBox()
	bx, by := h.m.centred(box)
	h.clicked(bx+3, by+strings.Count(box, "\n")-1)
	if h.m.mode == modeConfirm {
		t.Errorf("a click on a cut answer did nothing:\n%s", ansi.Strip(box))
	}
	h.srv.none(t, protocol.TypeSideClose)
}

// The second press of a double click on an answer, or outside the box, isn't a
// press on what was under it, and nor is its release.
func TestConfirmDoubleClick(t *testing.T) {
	for _, where := range []string{"y close", "n / esc keep it", ""} {
		h := sideHarness(t)
		now := time.Date(2026, 12, 15, 14, 5, 0, 0, time.UTC)
		h.m.now = func() time.Time { return now }
		h.sideOpens("Plan", "the plan's text", 1)
		h.tracking("a", true)
		h.press("ctrl+b", "v", "x")
		now = now.Add(offerArm)
		x, y := 80, 4
		if where != "" {
			x, _, y = answerAt(t, h, where)
		}
		h.update(click(x, y))
		if h.m.mode == modeConfirm {
			t.Fatalf("a click on %q didn't answer", where)
		}
		h.update(release(x, y))
		now = now.Add(doubleClick - time.Millisecond)
		h.update(click(x, y))
		h.update(drag(x-3, y))
		now = now.Add(offerArm) // a slow second press's release is its own
		h.update(release(x-3, y))
		if got := h.mouseSent(); len(got) != 0 || h.m.copy != nil {
			t.Errorf("after %q the session got %+v", where, got)
		}
		wantFocus(t, h, BlockSide, "the second press on "+where)
		h.clicked(80, 10)
		wantFocus(t, h, BlockTerminal, "a click later")
		if got := h.mouseSent(); len(got) != 2 {
			t.Errorf("a click later sent %+v, want a press and a release", got)
		}
	}
}

// The bottom bar has the question's answers as buttons too, with the same wait
// as the box's and the same rest after one.
func TestConfirmAnswersOnTheBar(t *testing.T) {
	for _, c := range []struct {
		text string
		yes  bool
	}{{"y close", true}, {"n/esc keep it", false}} {
		h := sideHarness(t)
		h.sideOpens("Plan", "the plan's text", 1)
		h.press("ctrl+b", "v", "x")
		h.srv.take()
		h.clickHint(c.text)
		if h.m.mode != modeConfirm {
			t.Fatalf("%q answered before the wait was over", c.text)
		}
		h.arm()
		h.clicked(h.m.shellLayout().Bar.W-5, h.m.h-1) // beside them
		if h.m.mode != modeConfirm {
			t.Fatal("a click beside the bar's answers answered")
		}
		h.clickHint(c.text)
		if h.m.mode == modeConfirm {
			t.Fatalf("a click on %q didn't answer", c.text)
		}
		if c.yes {
			h.srv.last(t, protocol.TypeSideClose)
		} else {
			h.srv.none(t, protocol.TypeSideClose)
		}
		h.clickHint("x close") // where the answers were, too soon after
		if h.m.mode == modeConfirm {
			t.Errorf("the second press on %q went to what came after it", c.text)
		}
	}
}
