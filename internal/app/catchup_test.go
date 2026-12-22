package app

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

func catchupTabs() []protocol.TabInfo {
	at := col1Now.Unix()
	return []protocol.TabInfo{
		{ID: "o", Name: "open one", Kind: "claude", Running: true, ProjectID: "p", Order: 0},
		{ID: "w2", Name: "text box", Kind: "claude", Running: true, ProjectID: "q", Order: 1,
			State: "needs_you", NeedsYou: "Push to main?", Since: at - 120},
		{ID: "w1", Name: "release", Kind: "claude", Running: true, ProjectID: "p", Order: 2,
			State: "needs_you", NeedsYou: "Include the new plugin?", Since: at - 900},
		{ID: "d", Name: "history", Kind: "claude", Running: true, ProjectID: "p", Order: 3, State: "done", Since: at - 700,
			Record: &protocol.SessionRecord{Summary: "Restored the last active tab"}},
		{ID: "seen", Name: "already read", Kind: "claude", Running: true, ProjectID: "p", Order: 4, State: "done", Since: at - 700},
		{ID: "g", Name: "palette", Kind: "claude", Running: true, ProjectID: "q", Order: 5, State: "working", Since: at - 420,
			PromptAt: at - 60, Record: &protocol.SessionRecord{Now: "Running keyboard tests", UpdatedAt: at - 420}},
	}
}

func catchupWindow(t *testing.T) *harness {
	t.Helper()
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	h.m.reads.visit("seen", col1Now.UnixMilli())
	h.press("ctrl+b", "y")
	return h
}

func catchup(h *harness) *catchupPage {
	h.t.Helper()
	p, ok := h.m.shell.float.(*catchupPage)
	if !ok {
		h.t.Fatalf("Catch me up isn't up:\n%s", h.plain())
	}
	return p
}

func TestCatchUpSections(t *testing.T) {
	h := catchupWindow(t)
	out := h.plain()
	at := -1
	for _, want := range []string{"Global › Catch me up", "Start with release. 2 waiting.", "WAITING FOR YOU · 2",
		"release · Plugins", "Include the new plugin?", "text box · Release", "Push to main?",
		"FINISHED SINCE YOU LOOKED · 1", "Restored the last active tab", "IN PROGRESS · 1", "At 09:", "Running keyboard tests"} {
		i := strings.Index(out, want)
		if want == "At 09:" {
			if !strings.Contains(out, "At ") {
				t.Errorf("an old line says when it was written:\n%s", out)
			}
			continue
		}
		if i < at {
			t.Errorf("%q missing or out of order:\n%s", want, out)
		}
		at = i
	}
	if strings.Contains(out[strings.Index(out, "FINISHED"):], "already read") {
		t.Errorf("a finished session A has looked at is listed:\n%s", out)
	}
}

func TestCatchUpMarksNothingRead(t *testing.T) {
	h := col1Window(t, overviewProjects, catchupTabs(), "o")
	before := maps.Clone(h.m.reads.Visited)
	seen := h.m.reads.Seen
	h.srv.take()
	h.press("ctrl+b", "y", "j", "space", "esc", "esc")
	if !maps.Equal(h.m.reads.Visited, before) || h.m.reads.Seen != seen {
		t.Fatalf("reads %v, were %v", h.m.reads.Visited, before)
	}
	if h.m.focused != "o" {
		t.Fatalf("focus moved to %q", h.m.focused)
	}
}

func TestCatchUpMovesAndOpens(t *testing.T) {
	h := catchupWindow(t)
	p := catchup(h)
	if p.selected(h.m) != "w1" {
		t.Fatalf("starts on %q", p.selected(h.m))
	}
	h.press("j", "j")
	if p.selected(h.m) != "d" {
		t.Fatalf("j j on %q", p.selected(h.m))
	}
	h.press("enter")
	if h.m.shell.float != nil || h.m.focused != "d" {
		t.Fatalf("enter went to %q", h.m.focused)
	}
	h.press("ctrl+b", "y")
	x, y := cellOf(t, h, "Push to main?")
	h.clicked(x, y)
	if h.m.focused != "w2" {
		t.Fatalf("a click went to %q", h.m.focused)
	}
}

func TestCatchUpTimelineAndChanges(t *testing.T) {
	h := catchupWindow(t)
	p := catchup(h)
	h.press("t")
	f, ok := h.m.shell.float.(*activityFloat)
	if !ok || f.action != keys.Timeline || !strings.Contains(f.title, "release") {
		t.Fatalf("t did not open the row's timeline: %+v", h.m.shell.float)
	}
	h.press("esc")
	if h.m.shell.float != p {
		t.Fatal("esc from the timeline goes back")
	}
	h.press("j", "c")
	f, ok = h.m.shell.float.(*activityFloat)
	if !ok || f.action != keys.Changes || f.target != "q" {
		t.Fatalf("c did not open that project's changes: %+v", h.m.shell.float)
	}
}

func TestCatchUpWithNothing(t *testing.T) {
	h := col1Window(t, overviewProjects, []protocol.TabInfo{{ID: "o", Name: "zsh", Kind: "shell", ProjectID: "p"}}, "o")
	h.press("ctrl+b", "y")
	if !strings.Contains(h.plain(), "Nothing blocking your agents.") {
		t.Fatalf("empty state:\n%s", h.plain())
	}
	h.press("ctrl+b", "y")
	if h.m.shell.float != nil {
		t.Fatal("the same key closes it")
	}
}

func TestNextAndPreviousWalkThroughThePages(t *testing.T) {
	h := catchupWindow(t)
	h.press("ctrl+shift+p")
	overview(h)
	h.press("ctrl+shift+n")
	catchup(h)
	h.press("ctrl+shift+n")
	if h.m.shell.float != nil || h.m.shell.scope != ScopeEverything {
		t.Fatalf("next after Catch me up is the first session in Everything's lists:\n%s", h.plain())
	}
	if got := h.m.focused; !slices.Contains([]string{"w1", "w2"}, got) {
		t.Fatalf("on %q", got)
	}
}
