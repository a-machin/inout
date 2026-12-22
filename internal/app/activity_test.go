package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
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
	case changesGit: // the next checkout is asked once this one has answered
		loadActivity(h, h.update(msg))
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

// Changes is a page, not a float: it takes the panel the session is in,
// with the columns and the bottom bar still showing (Ash, 22 Dec).
func TestChangesFillsTheSessionPanel(t *testing.T) {
	h := activityWindow(t)
	loadActivity(h, h.press("ctrl+b", "V"))
	f := h.m.OpenFloatNow()
	if f == nil {
		t.Fatal("Changes did not open")
	}
	panel := h.m.shellLayout().Term
	if panel.X == 0 {
		t.Fatal("no columns to stay clear of")
	}
	got, want := h.m.slotRect(f), Rect{X: panel.X, Y: panel.Y, W: panel.W, H: panel.H}
	if got != want || f.Dims() {
		t.Fatalf("Changes at %+v (dims %v), want %+v", got, f.Dims(), want)
	}
}

// Column 2 marks the Changes row while its page is up, not the session
// that was in the panel before.
func TestChangesRowIsMarkedOpen(t *testing.T) {
	h := activityWindow(t)
	loadActivity(h, h.press("ctrl+b", "V"))
	rows := h.m.shell.list.rows(h.m)
	if i := openRow(h.m, rows); i < 0 || rows[i].Kind != lrChanges {
		t.Fatalf("open row %d of %+v", i, rows)
	}
	marked := func() (out []string) {
		for _, l := range strings.Split(ansi.Strip(h.m.View().Content), "\n") {
			col2 := ansi.Cut(l, h.m.shellLayout().Col2.X, h.m.shellLayout().Term.X)
			if strings.HasPrefix(col2, "│▎") {
				out = append(out, col2)
			}
		}
		return out
	}
	if got := marked(); len(got) != 1 || !strings.Contains(got[0], "Changes") {
		t.Fatalf("marked in column 2: %q", got)
	}
	h.press("esc")
	rows = h.m.shell.list.rows(h.m)
	if i := openRow(h.m, rows); i < 0 || rows[i].Tab != "a" {
		t.Fatalf("after esc the open row is %d", i)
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

// A column that has slid out over the panel stays over it, so Changes
// starts where the column ends and none of it is hidden.
func TestChangesStartsBesideASlidOutColumn(t *testing.T) {
	h := activityWindow(t)
	h.update(tea.WindowSizeMsg{Width: 100, Height: 40})
	h.m.Focus(BlockList)
	h.update(tea.FocusMsg{}) // the column is out before the page opens
	loadActivity(h, h.m.openActivity(keys.Changes))
	sh := h.m.shellLayout()
	if sh.Over != 2 {
		t.Fatalf("column 2 isn't slid out: %+v", sh)
	}
	r, col := h.m.slotRect(h.m.OpenFloatNow()), overRect(sh)
	if r.X != col.X+col.W || r.X+r.W != sh.Term.X+sh.Term.W {
		t.Fatalf("Changes at %+v, column at %+v, panel %+v", r, col, sh.Term)
	}
}

// The columns beside Changes still scroll; the page keeps its own wheel.
func TestWheelBesideChangesIsTheColumns(t *testing.T) {
	h := activityWindow(t)
	loadActivity(h, h.press("ctrl+b", "V"))
	col := h.m.shellLayout().Col2
	if h.m.tabFloatWheel(tea.MouseWheelMsg{X: col.X + 2, Y: col.Y + 2, Button: tea.MouseWheelDown}) {
		t.Fatal("the wheel over column 2 was swallowed")
	}
	r := h.m.slotRect(h.m.OpenFloatNow())
	if !h.m.tabFloatWheel(tea.MouseWheelMsg{X: r.X + 2, Y: r.Y + 2, Button: tea.MouseWheelDown}) {
		t.Fatal("the wheel over Changes went past it")
	}
}

// The Session block doesn't describe a session the panel isn't showing.
func TestSessionBlockOnChanges(t *testing.T) {
	h := activityWindow(t)
	loadActivity(h, h.press("ctrl+b", "V"))
	if tab := h.m.shell.session.about(h.m); tab != "" {
		t.Fatalf("the Session block is about %q", tab)
	}
}

// A float over Changes leaves it in the panel: the page still shows round
// the float, column 2 still marks its row, and the session it hides still
// isn't described or counted as looked at.
func TestFloatOverChangesKeepsThePage(t *testing.T) {
	for _, key := range []string{"Y", "?"} {
		h := activityWindow(t)
		loadActivity(h, h.press("ctrl+b", "V"))
		page := h.m.OpenFloatNow()
		if got := h.m.looking(); slices.Contains(got, "a") {
			t.Errorf("on Changes: looking at %v", got)
		}
		loadActivity(h, h.press("ctrl+b", key))
		if h.m.OpenFloatNow() == page {
			t.Fatalf("%s opened nothing over Changes", key)
		}
		rows := h.m.shell.list.rows(h.m)
		if i := openRow(h.m, rows); i < 0 || rows[i].Kind != lrChanges {
			t.Errorf("%s: open row %d", key, i)
		}
		if tab := h.m.shell.session.about(h.m); tab != "" {
			t.Errorf("%s: the Session block is about %q", key, tab)
		}
		if got := h.m.looking(); slices.Contains(got, "a") {
			t.Errorf("%s: looking at %v", key, got)
		}
		r := h.m.slotRect(page)
		top := ansi.Cut(strings.Split(ansi.Strip(h.m.View().Content), "\n")[r.Y], r.X, r.X+r.W)
		if key == "Y" && !strings.Contains(top, "Changes") {
			t.Errorf("%s: the panel's top line is %q", key, top)
		}
		h.press("esc")
		if h.m.OpenFloatNow() != page {
			t.Errorf("%s then esc: float %T", key, h.m.OpenFloatNow())
		}
	}
}
