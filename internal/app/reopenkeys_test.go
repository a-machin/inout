package app

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// named is the server moving the window to tab id.
func named(h *harness, id string) {
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: id, Focused: id})
}

// The session A was on ends as they reopen a closed tab, so the server names
// the one next to it first. What they type waits for the reopened one.
func TestAReopenedTabIsTheOneAsked(t *testing.T) {
	for _, old := range []bool{false, true} {
		h := columnWindow(t, BlockTerminal)
		h.srv.old, h.srv.silent = old, true
		h.press("ctrl+shift+t")
		ask := h.srv.last(t, protocol.TypeReopen).ID
		typeText(h, "ls")
		named(h, "b2")
		typeText(h, " -l")
		if to := typedFor(h.srv.take()); len(to) != 0 {
			t.Fatalf("old %v: at the next session, %v was sent", old, to)
		}
		newTabCame(h)
		if !old {
			h.server(protocol.Message{Type: protocol.TypeNew, ID: ask, Tab: "new"})
		}
		named(h, "new")
		if to := typedFor(h.srv.take()); len(to) != 1 || to["new"] != "ls -l" {
			t.Errorf("old %v: what was typed went to %v, want ls -l to new", old, to)
		}
	}
}

// Its conversation is open already: the server names that tab.
func TestAReopenedTabThatIsOpenAlready(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+shift+t")
	typeText(h, "ls")
	h.server(protocol.Message{Type: protocol.TypeNew, ID: h.srv.last(t, protocol.TypeReopen).ID, Tab: "b3"})
	// What the server says with it may come before the screen does.
	h.server(protocol.Message{Type: protocol.TypeToast, Name: "InOut", Text: "its folder has gone"})
	named(h, "b3")
	if to := typedFor(h.srv.take()); len(to) != 1 || to["b3"] != "ls" {
		t.Errorf("what was typed went to %v, want ls to b3", to)
	}
}

// A reopened tab that ends at once leaves the keys working, once A pauses.
func TestAReopenedTabThatEndsAtOnce(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+shift+t")
	typeText(h, "lost")
	h.server(protocol.Message{Type: protocol.TypeNew, ID: h.srv.last(t, protocol.TypeReopen).ID, Tab: "gone"})
	if h.m.notice != "4 characters not sent. "+reopenedEnded+". "+typeAgain {
		t.Errorf("it says %q", h.m.notice)
	}
	h.stillTyping()
	typeText(h, "kept")
	if to := typedFor(h.srv.take()); len(to) != 1 || to["b1"] != "kept" {
		t.Errorf("what was typed went to %v, want only kept, to b1", to)
	}
}

// A forum on its way isn't the session named before it, nor another
// project's forum.
func TestAForumIsTheOneAsked(t *testing.T) {
	h := columnWindow(t, BlockTerminal)
	h.press("ctrl+b", "f")
	typeText(h, "jj")
	named(h, "b2")
	named(h, "fa")
	typeText(h, "k")
	if to := typedFor(h.srv.take()); len(to) != 0 {
		t.Fatalf("before the forum came, %v was sent", to)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Projects: listProjects, Project: "pb",
		Tabs: append(finished(), protocol.TabInfo{ID: "fb", Kind: "forum", ProjectID: "pb"})})
	named(h, "fb")
	if to := typedFor(h.srv.take()); len(to) != 1 || to["fb"] != "jjk" {
		t.Errorf("what was typed went to %v, want jjk to fb", to)
	}
}

// A closed tab whose folder has gone is asked about before it opens anywhere
// else, and no leaves it closed.
func TestReopeningATabWhoseFolderHasGone(t *testing.T) {
	for _, yes := range []bool{true, false} {
		h := columnWindow(t, BlockTerminal)
		h.press("ctrl+shift+t")
		asked := h.srv.last(t, protocol.TypeReopen)
		if !asked.AskFolder {
			t.Fatal("the server isn't told it can ask")
		}
		typeText(h, "lost")
		h.srv.take()
		h.server(protocol.Message{Type: protocol.TypeFolderGone, ID: asked.ID, Tab: "was", Name: "Fix the kiln",
			Text: "~/src/kiln-fix has gone. It can open in ~/src/kiln, the main folder of its repo.", Path: "/src/kiln"})
		wantText(t, h, "Open Fix the kiln in another folder?", "kiln-fix has gone", "open it there", "leave it closed")
		now := h.m.now().Add(offerArm)
		h.m.now = func() time.Time { return now }
		h.press("y") // a word still being typed isn't a yes
		wantText(t, h, "Open Fix the kiln in another folder?")
		h.rests()
		h.press(map[bool]string{true: "y", false: "n"}[yes])
		var sent []protocol.Message
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeReopen {
				sent = append(sent, m)
			}
			if m.Type == protocol.TypeInput {
				t.Errorf("yes %v: %q was typed somewhere", yes, m.Text)
			}
		}
		if !yes {
			if len(sent) != 0 {
				t.Errorf("it opened all the same: %+v", sent)
			}
			continue
		}
		if len(sent) != 1 || sent[0].Tab != "was" || sent[0].Path != "/src/kiln" || sent[0].AskFolder || sent[0].ID == asked.ID {
			t.Errorf("yes sent %+v", sent)
		}
	}
}

// treeGone is the question about a tab whose worktree has gone.
func treeGone(id, tab string, open bool) protocol.Message {
	return protocol.Message{Type: protocol.TypeFolderGone, ID: id, Tab: tab, Name: "Fix the kiln", Open: open, Path: "/src/kiln",
		Text:    "~/src/kiln-fix has gone.\nIts branch kiln-fix is still there, so the worktree can be made again.\nOr it can open in ~/src/kiln, the main folder of its repo, which is on main.",
		Choices: []protocol.Choice{{Key: protocol.OpenInWorktree, Label: "make the worktree again"}, {Key: protocol.OpenInMain, Label: "open it in the main folder"}}}
}

// For a worktree there are three answers, by key and by click.
func TestReopeningATabWhoseWorktreeHasGone(t *testing.T) {
	for key, want := range map[string]string{"y": protocol.OpenInWorktree, "m": protocol.OpenInMain, "n": "", "esc": ""} {
		for _, click := range []bool{false, true} {
			if click && key == "esc" {
				continue
			}
			h := columnWindow(t, BlockTerminal)
			h.press("ctrl+shift+t")
			asked := h.srv.last(t, protocol.TypeReopen)
			h.srv.take()
			h.server(treeGone(asked.ID, "was", false))
			wantText(t, h, "Where should Fix the kiln open?", "kiln-fix has gone", "make the worktree again", "open it in the main folder", "leave it closed", "which is on main")
			now := h.m.now().Add(offerArm)
			h.m.now = func() time.Time { return now }
			h.rests()
			if click {
				h.clickAnswer(key)
			} else {
				h.press(key)
			}
			got := ""
			for _, m := range h.srv.take() {
				if m.Type == protocol.TypeReopen {
					got = m.Choice
					if m.Tab != "was" || m.AskFolder || m.Path != "/src/kiln" {
						t.Errorf("%s sent %+v", key, m)
					}
				}
			}
			if got != want || h.m.mode != modeTab {
				t.Errorf("%s, clicked %v, opens it in %q, want %q", key, click, got, want)
			}
		}
	}
}

// clickAnswer clicks the answer key of the question showing.
func (h *harness) clickAnswer(key string) {
	h.t.Helper()
	box := h.m.confirmBox()
	bx, by := h.m.centred(box)
	for y := range h.m.h {
		for x := range h.m.w {
			if h.m.confirmAnswerAt(box, bx, by, x, y) == key {
				h.clicked(x, y)
				return
			}
		}
	}
	h.t.Fatalf("no answer %s", key)
}

// A sleeping session whose worktree has gone is asked about as the user goes to it.
// A y of what they're typing is no answer, and one from another window, or going
// somewhere else, takes the question away.
func TestASleepingTabWhoseWorktreeHasGone(t *testing.T) {
	sent := func(h *harness) (out []string) {
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeOpenWhere {
				out = append(out, m.Tab+" "+m.Choice)
			}
		}
		return out
	}
	open := func(t *testing.T) *harness {
		h := columnWindow(t, BlockTerminal)
		h.server(treeGone("", h.m.focused, true))
		wantText(t, h, "Where should Fix the kiln open?", "make the worktree again", "open it in the main folder", "leave it asleep")
		h.srv.take()
		return h
	}
	for key, want := range map[string]string{"y": " worktree", "m": " main", "n": ""} {
		h := open(t)
		on := h.m.focused
		h.press("y")
		h.press("m")
		if got := sent(h); len(got) != 0 {
			t.Fatalf("typing answered it: %v", got)
		}
		now := h.m.now().Add(typingPause)
		h.m.now = func() time.Time { return now }
		h.press(key)
		got := strings.Join(sent(h), ",")
		if want != "" {
			want = on + want
		}
		if got != want || h.m.mode != modeTab {
			t.Errorf("%s sent %q, want %q", key, got, want)
		}
	}
	h := columnWindow(t, BlockTerminal)
	typeText(h, "still typing at it")
	h.server(treeGone("", h.m.focused, true))
	wantText(t, h, "Where should Fix the kiln open?") // at once: nothing takes what they type
	h = open(t)
	h.server(treeGone("", h.m.focused, false))
	if h.m.mode != modeTab {
		t.Error("it's still asked once another window has answered")
	}
	h.server(treeGone("", "some-other-tab", true))
	if h.m.mode != modeTab || h.m.whereAsked != nil {
		t.Error("it's asked about a tab that isn't in the window")
	}
}
