package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// A second session in the same project and one in a different project
// all have edits in the same checkout. Scope must come from the tabs.
func activityWindow(t *testing.T) *harness {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".claude", "projects", "-home-me-inout")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}

	tabs := append(sessionTabs(), protocol.TabInfo{ID: "other", Name: "Other", ProjectID: "q", Kind: "claude", Running: true})
	files := map[string]string{"a": "alpha.go", "f": "beta.go", "other": "outside.go"}
	for i := range tabs {
		tab := &tabs[i]
		file := files[tab.ID]
		if file == "" {
			continue
		}
		tab.ClaudeSession = "session-" + tab.ID
		data := fmt.Sprintf(`{"type":"assistant","sessionId":%[1]q,"uuid":"request","timestamp":"2026-12-17T09:15:00Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"op","name":"Edit","input":{"file_path":"/home/me/inout/%[2]s","old_string":"oldValue","new_string":"newValue"}}]}}
{"type":"user","sessionId":%[1]q,"uuid":"result","timestamp":"2026-12-17T09:15:01Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"op","is_error":false,"content":"ok"}]}}
`, tab.ClaudeSession, file)
		if err := os.WriteFile(filepath.Join(dir, tab.ClaudeSession+".jsonl"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	h := sessionWindow(t, "a", tabs)
	h.m.home = home
	return h
}

func loadActivity(h *harness, cmd tea.Cmd) {
	h.t.Helper()
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			loadActivity(h, c)
		}
	default:
		h.update(msg)
	}
}

func TestSessionTimelineInspectEdit(t *testing.T) {
	h := activityWindow(t)
	loadActivity(h, h.press("ctrl+b", "Y"))
	if got := recordText(h); !strings.Contains(got, "alpha.go") || strings.Contains(got, "beta.go") || strings.Contains(got, "outside.go") {
		t.Fatalf("timeline for session a:\n%s", got)
	}
	h.press("enter")
	if got := recordText(h); !strings.Contains(got, "oldValue") || !strings.Contains(got, "newValue") {
		t.Fatalf("edit detail:\n%s", got)
	}
	h.press("esc")
	if got := recordText(h); !strings.Contains(got, "alpha.go") {
		t.Fatalf("back from detail:\n%s", got)
	}
	h.press("esc")
	if h.m.OpenFloatNow() != nil || h.m.Selection().Tab != "a" {
		t.Fatal("did not return to session a")
	}
	h.srv.none(t, protocol.TypeKey)
}

func TestProjectChangesFilterAndClick(t *testing.T) {
	h := activityWindow(t)
	loadActivity(h, h.press("ctrl+b", "V"))
	if got := recordText(h); !strings.Contains(got, "alpha.go") || !strings.Contains(got, "beta.go") || strings.Contains(got, "outside.go") {
		t.Fatalf("project changes:\n%s", got)
	}
	h.press("/", "b", "e", "t", "a", "enter")
	if got := recordText(h); strings.Contains(got, "alpha.go") || !strings.Contains(got, "beta.go") {
		t.Fatalf("filtered changes:\n%s", got)
	}
	clickRecord(h, "beta.go")
	if got := recordText(h); !strings.Contains(got, "newValue") {
		t.Fatalf("clicked edit:\n%s", got)
	}
	h.srv.none(t, protocol.TypeKey)
}

func TestActivityClosedBeforeLoad(t *testing.T) {
	h := activityWindow(t)
	old := h.press("ctrl+b", "V")
	h.press("esc")
	loadActivity(h, h.press("ctrl+b", "Y"))
	loadActivity(h, old)
	if got := recordText(h); !strings.Contains(got, "alpha.go") || strings.Contains(got, "beta.go") {
		t.Fatalf("stale project response replaced the current session:\n%s", got)
	}
}

func TestSessionTimelineRetry(t *testing.T) {
	h := activityWindow(t)
	path := filepath.Join(h.m.home, ".claude", "projects", "-home-me-inout", "session-a.jsonl")
	if err := os.Rename(path, path+".pending"); err != nil {
		t.Fatal(err)
	}
	loadActivity(h, h.press("ctrl+b", "Y"))
	if !strings.Contains(recordText(h), "unavailable") {
		t.Fatal("missing transcript should be distinguishable from an empty one")
	}
	// The key is the bottom bar's alone (guideline 16).
	if strings.Contains(recordText(h), "retry") {
		t.Errorf("the box names a key:\n%s", recordText(h))
	}
	if !slices.ContainsFunc(h.m.shell.float.(*activityFloat).Hints(h.m), func(x Hint) bool { return x.Key == "r" && x.Label == "retry" }) {
		t.Error("the bottom bar doesn't say r retries")
	}
	if err := os.Rename(path+".pending", path); err != nil {
		t.Fatal(err)
	}
	loadActivity(h, h.press("r"))
	if !strings.Contains(recordText(h), "alpha.go") {
		t.Fatal("refresh did not recover")
	}
}

// Changes is a page, not a float: it takes the window above the bottom
// bar (Ash, 22 Dec).
func TestChangesFillsTheWindow(t *testing.T) {
	h := activityWindow(t)
	loadActivity(h, h.press("ctrl+b", "V"))
	f := h.m.OpenFloatNow()
	if f == nil {
		t.Fatal("Changes did not open")
	}
	got, want := h.m.slotRect(f), Rect{W: h.m.w, H: h.m.h - 1}
	if got != want || f.Dims() {
		t.Fatalf("Changes at %+v (dims %v), want %+v", got, f.Dims(), want)
	}
}

func TestNextAndPreviousTabLeaveChanges(t *testing.T) {
	for _, key := range []string{"ctrl+shift+n", "ctrl+shift+p"} {
		h := activityWindow(t)
		loadActivity(h, h.press("ctrl+b", "V"))
		h.press(key)
		l := h.m.shell.list
		rows := l.rows(h.m)
		if h.m.OpenFloatNow() != nil || rows[l.cursor].Kind == lrChanges {
			t.Fatalf("%s on Changes: float %T, cursor on %+v", key, h.m.OpenFloatNow(), rows[l.cursor])
		}
	}
}

// Changes is one stop among the rows: stepping onto it opens it, and the
// next step goes on past it.
func TestWalkingThroughChanges(t *testing.T) {
	h := activityWindow(t)
	loadActivity(h, h.press("ctrl+shift+p"))
	if !h.m.onChanges() {
		t.Fatalf("previous from the first session: float %T", h.m.OpenFloatNow())
	}
	loadActivity(h, h.press("ctrl+shift+n"))
	if h.m.OpenFloatNow() != nil || h.m.Selection().Tab != "a" {
		t.Fatalf("next from Changes: float %T, tab %q", h.m.OpenFloatNow(), h.m.Selection().Tab)
	}
}
