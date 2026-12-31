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
	case changesGit, changesRead: // the next checkout or session is read once this one has been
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
	promptedAt(h, "a", 1)
	path := filepath.Join(h.m.home, ".claude", "projects", "-home-me-inout", "session-a.jsonl")
	if err := os.Rename(path, path+".pending"); err != nil {
		t.Fatal(err)
	}
	loadActivity(h, h.press("ctrl+b", "Y"))
	if !strings.Contains(recordText(h), "Claude Code has no conversation for this session") {
		t.Fatal("missing transcript should be distinguishable from an empty one")
	}
	// The key is the bottom bar's alone (guideline 16).
	if strings.Contains(recordText(h), "again") {
		t.Errorf("the box names a key:\n%s", recordText(h))
	}
	if !slices.ContainsFunc(h.m.shell.float.(*activityFloat).Hints(h.m), func(x Hint) bool { return x.Key == "r" && x.Label == "try again" }) {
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
// with the columns and the bottom bar still showing (the user, 22 Dec).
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

// Changes has no row in column 2, which goes on marking the session the page
// was opened over.
func TestChangesHasNoRow(t *testing.T) {
	h := activityWindow(t)
	loadActivity(h, h.press("ctrl+b", "V"))
	rows := h.m.shell.list.rows(h.m)
	if slices.ContainsFunc(rows, func(r listRow) bool { return strings.Contains(r.Left, "Changes") }) {
		t.Fatalf("a Changes row: %+v", rows)
	}
	if i := openRow(h.m, rows); i < 0 || rows[i].Tab != "a" {
		t.Fatalf("on Changes the open row is %d", i)
	}
}

// Next and previous go round every row without opening Changes, which reads
// transcripts and asks git, and from the page they go on from the session
// under it.
func TestSteppingNeverOpensChanges(t *testing.T) {
	for _, key := range []string{"ctrl+shift+n", "ctrl+shift+p"} {
		h := activityWindow(t)
		stops := h.m.shell.list.stops(h.m)
		for range len(stops) + 1 {
			h.press(key)
			if h.m.changesUp() {
				t.Fatalf("%s opened Changes", key)
			}
		}
		from, on := activityWindow(t), activityWindow(t)
		from.press(key)
		loadActivity(on, on.press("ctrl+b", "V"))
		on.press(key)
		if got, want := on.m.Selection().Tab, from.m.Selection().Tab; got != want || on.m.OpenFloatNow() != nil {
			t.Fatalf("%s from Changes: tab %q, float %T, want %q", key, got, on.m.OpenFloatNow(), want)
		}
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
// the float, and the session it hides still isn't described or counted as
// looked at.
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
		if i := openRow(h.m, rows); i < 0 || rows[i].Tab != "a" {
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

func promptedAt(h *harness, tab string, at int64) {
	tabs := slices.Clone(h.m.allTabs)
	tabs[tabIndex(tabs, tab)].PromptAt = at
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: h.m.projects, Project: h.m.project})
}

// A session that hasn't been asked anything has no conversation yet, so its
// timeline says what will be there and not that something is wrong.
func TestTimelineOfANewSession(t *testing.T) {
	h := activityWindow(t)
	promptedAt(h, "a", 0)
	if err := os.Remove(filepath.Join(h.m.home, ".claude", "projects", "-home-me-inout", "session-a.jsonl")); err != nil {
		t.Fatal(err)
	}
	loadActivity(h, h.press("ctrl+b", "Y"))
	if got := recordText(h); !strings.Contains(got, "Nothing yet. What this session reads") || strings.Contains(got, "has no conversation") {
		t.Errorf("it says:\n%s", got)
	}

	// A Claude that has only just opened hasn't said which conversation it's in.
	// Read again once it has, the timeline has what it did.
	h = activityWindow(t)
	named := slices.Clone(h.m.allTabs)
	i := tabIndex(named, "a")
	session := named[i].ClaudeSession
	tell := func(id string) {
		named[i].Kind, named[i].ClaudeSession, named[i].PromptAt = "claude", id, 0
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: slices.Clone(named), Projects: h.m.projects, Project: h.m.project})
	}
	tell("")
	loadActivity(h, h.press("ctrl+b", "Y"))
	if got := recordText(h); !strings.Contains(got, "Nothing yet. What this session reads") {
		t.Errorf("just opened it says:\n%s", got)
	}
	tell(session)
	if loadActivity(h, h.press("r")); !strings.Contains(recordText(h), "alpha.go") {
		t.Errorf("read again it says:\n%s", recordText(h))
	}
}
