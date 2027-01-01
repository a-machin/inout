package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// sessionProjects and sessionTabs are S05's project with three sessions in
// column 2's order (1A1 and 5K1 working, 2F1 done), its forum, its main
// agent and a shell.
var sessionProjects = []protocol.ProjectInfo{{ID: "p", Name: "Decisions revamp", Main: "main"}}

func sessionTabs() []protocol.TabInfo {
	k := textBoxTab()
	k.ProjectID = "p"
	k.Decorations = []protocol.Decoration{{Plugin: "decisions", Slot: "tab.badge", Text: "◆ 1"}}
	k.Record.Links = []protocol.SessionLink{
		{URL: "https://example.test/pull/412", Label: "PR 412", Kind: "pr", State: "open"},
		{URL: "https://example.test/browse/AB-1", Label: "AB-1", Kind: "ticket"},
	}
	return []protocol.TabInfo{
		{ID: "main", Name: "Decisions revamp", Key: "main", Kind: "claude", ProjectID: "p", Running: true, State: "working",
			Since: ago(4 * time.Minute), RoleLabel: "planner", Branch: "main", Repo: "/home/me/inout",
			Record: &protocol.SessionRecord{Summary: "9 of 12 workstreams done.", Now: "esc back to Claude"}},
		{ID: "forum", Name: "forum", Kind: "forum", ProjectID: "p"},
		{ID: "a", Name: "1A1 Sending", Key: "1A1", Title: "Sending", Kind: "claude", ProjectID: "p", Running: true,
			State: "working", Since: ago(7 * time.Minute), LastPrompt: "fix the race in the ack test", Branch: "dr-sending", Repo: "/home/me/inout"},
		k,
		{ID: "f", Name: "2F1 Dashboard", Key: "2F1", Title: "Dashboard", Kind: "claude", ProjectID: "p", Running: true,
			State: "done", Since: ago(2 * time.Minute), Record: &protocol.SessionRecord{Summary: "Dashboard of decisions", PlanDone: 5, PlanTotal: 5}},
		{ID: "z", Name: "zsh", Kind: "shell", ProjectID: "p", Cwd: "/home/me/inout", Repo: "/home/me/inout", Branch: "redesign", Running: true},
	}
}

// sessionWindow is a 200×50 window at sessionNow with tab on open, of tabs.
func sessionWindow(t *testing.T, on string, tabs []protocol.TabInfo) *harness {
	t.Helper()
	return sessionWindowSize(t, 200, 50, on, tabs)
}

// sessionWindowSize is sessionWindow at w×h.
func sessionWindowSize(t *testing.T, width, height int, on string, tabs []protocol.TabInfo) *harness {
	t.Helper()
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	h := start(t, s, width, height, nil)
	h.m.now = func() time.Time { return sessionNow }
	h.m.openOn = on
	h.server(sessionMsg(tabs))
	h.srv.take()
	return h
}

func sessionMsg(tabs []protocol.TabInfo) protocol.Message {
	return protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: sessionProjects, Project: "p"}
}

// sessionText is the rows inside the Session block, as plain text.
func sessionText(h *harness) string {
	h.t.Helper()
	r, ok := h.m.blockRect(BlockSession)
	if !ok {
		return ""
	}
	var out []string
	for _, l := range strings.Split(h.plain(), "\n")[r.Y+1 : r.Y+r.H-1] {
		out = append(out, strings.TrimRight(ansi.Cut(l, r.X+2, r.X+r.W-1), " "))
	}
	return strings.Join(out, "\n")
}

// clickSession clicks where text is drawn in the Session block.
func clickSession(h *harness, text string) tea.Cmd {
	h.t.Helper()
	r, _ := h.m.blockRect(BlockSession)
	for y, l := range strings.Split(sessionText(h), "\n") {
		if at := strings.Index(l, text); at >= 0 {
			return h.update(tea.MouseClickMsg{X: r.X + 2 + ansi.StringWidth(l[:at]), Y: r.Y + 1 + y, Button: tea.MouseLeft})
		}
	}
	h.t.Fatalf("%q isn't in the Session block:\n%s", text, sessionText(h))
	return nil
}

// takeOpens stands in for the system's opener, and gives what it was asked
// to open.
func takeOpens(t *testing.T) *[]string {
	t.Helper()
	var got []string
	was := openTarget
	openTarget = func(target string, show bool) error {
		if show {
			target = "show " + target
		}
		got = append(got, target)
		return nil
	}
	t.Cleanup(func() { openTarget = was })
	return &got
}

// openLinks runs what cmd does outside the window when it opens a link,
// and gives the window what came of it, as Bubble Tea would.
func openLinks(h *harness, cmd tea.Cmd) {
	h.t.Helper()
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			openLinks(h, c)
		}
	case linkOpenedMsg:
		h.update(msg)
	}
}

// realDir is a temp folder by its real path: macOS gives one through a
// symlink, which opening a link follows.
func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// closes is how many times the window asked the server to close tab.
func closes(sent []protocol.Message, tab string) int {
	n := 0
	for _, m := range sent {
		if m.Type == protocol.TypeClose && m.Tab == tab {
			n++
		}
	}
	return n
}

func TestSessionBlockForumRow(t *testing.T) {
	h := sessionWindow(t, "forum", sessionTabs())
	if got := sessionText(h); !strings.HasPrefix(got, "Pick a session to see it here") {
		t.Errorf("on the forum the block says:\n%s", got)
	}
	if h.m.focusable(BlockSession) {
		t.Error("the block takes focus with nothing to describe")
	}
}

func TestOpenLinkRefuses(t *testing.T) {
	opened := takeOpens(t)
	h := sessionWindow(t, "k", sessionTabs())
	for _, l := range []sessionLink{
		{Label: "X", URL: "ftp://example.test/x"}, {Label: "X", URL: "javascript:alert(1)"}, {Label: "X", URL: "-R"},
		{Label: "X", URL: "https://"}, {Label: "X", URL: "notes.md"},
	} {
		h.m.notice = ""
		openLinks(h, h.m.openLink(l))
		if h.m.notice != "Can't open X: not a web address or a path" {
			t.Errorf("%s: the bar says %q", l.URL, h.m.notice)
		}
	}
	openLinks(h, h.m.openLink(sessionLink{Label: "plan", URL: "file:///no/such/plan.md"}))
	if h.m.notice != "Can't open plan: it isn't there any more" {
		t.Errorf("a missing file: the bar says %q", h.m.notice)
	}
	if len(*opened) != 0 {
		t.Errorf("opened %q", *opened)
	}
	openTarget = func(string, bool) error { return errors.New("no opener") }
	openLinks(h, h.m.openLink(sessionLink{Label: "PR", URL: "https://example.test"}))
	if h.m.notice != "Can't open PR: no opener" {
		t.Errorf("a failed open: the bar says %q", h.m.notice)
	}
}

// A document opens; anything that might run is only shown in its folder, as
// a record's links are written by Claude.
func TestOpenLinkFiles(t *testing.T) {
	opened := takeOpens(t)
	dir := realDir(t)
	app := filepath.Join(dir, "Evil.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	doc, run := filepath.Join(dir, "my plan.md"), filepath.Join(dir, "go.command")
	for _, p := range []string{doc, run} {
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	h := sessionWindow(t, "k", sessionTabs())
	openLinks(h, h.m.openLink(sessionLink{URL: "file://" + strings.ReplaceAll(doc, " ", "%20")}))
	openLinks(h, h.m.openLink(sessionLink{URL: run}))
	openLinks(h, h.m.openLink(sessionLink{URL: app}))
	openLinks(h, h.m.openLink(sessionLink{URL: dir}))
	if want := []string{doc, "show " + run, "show " + app, dir}; !slices.Equal(*opened, want) {
		t.Errorf("opened %q, want %q", *opened, want)
	}
}

func TestSessionBlockFocusFromListEnd(t *testing.T) {
	for _, vim := range []bool{true, false} {
		h := sessionWindow(t, "z", sessionTabs())
		h.m.set.Vim = vim
		h.m.nav = keys.NewNav(vim)
		down, up := "j", "k"
		if !vim {
			down, up = "down", "up"
		}
		h.m.Focus(BlockList)
		h.press(down)
		wantFocus(t, h, BlockSession, down+" past the last row")
		h.press(down)
		wantFocus(t, h, BlockSession, down+" in the Session block")
		h.press(up)
		wantFocus(t, h, BlockList, up+" in the Session block")
	}
}

// notesTabs is sessionTabs with 5K1's summary, notes and the built-in
// summary of 1A1 (which keeps no record).
func notesTabs() []protocol.TabInfo {
	tabs := sessionTabs()
	k := &tabs[3]
	k.Record.UpdatedAt = ago(time.Minute)
	k.AgentNotes = []string{"Left paste out, it needs a server change", "Check ctrl+c in the box first"}
	k.AgentNotesAt = clock
	return tabs
}

func TestSessionBlockGoldens(t *testing.T) {
	longNotes := func() []protocol.TabInfo {
		tabs := notesTabs()
		tabs[3].AgentNotes = nil
		for i := range 5 {
			tabs[3].AgentNotes = append(tabs[3].AgentNotes, strings.Repeat("A note that runs on, number "+strconv.Itoa(i+1)+". ", 6)[:160])
		}
		return tabs
	}
	for _, c := range []struct {
		name, on string
		w, h     int
		tabs     func() []protocol.TabInfo
		press    []string
	}{
		{"session-s05", "k", 200, 50, sessionTabs, nil},
		{"session-auto", "a", 200, 50, func() []protocol.TabInfo {
			tabs := sessionTabs()
			tabs[2].Auto = &protocol.SessionRecord{Summary: "Making the ack test wait for the right event.", Now: "rerunning it with -race", PlanDone: 1, PlanTotal: 3, UpdatedAt: ago(time.Minute)}
			return tabs
		}, nil},
		{"session-notes", "k", 200, 50, notesTabs, nil},
		{"session-waiting", "k", 200, 50, func() []protocol.TabInfo {
			tabs := notesTabs()
			tabs[3].State, tabs[3].Since, tabs[3].NeedsYou = "needs_you", ago(5*time.Minute), "Shall I drop the old answer box, or keep it behind a flag until the vim keys are in?"
			return tabs
		}, nil},
		{"session-sameplace", "k", 200, 50, func() []protocol.TabInfo {
			tabs := sessionTabs()
			tabs[2].SamePlace = []protocol.SamePlace{{Tab: "k", File: "pane/text.go", Func: "drawBox"}}
			tabs[3].SamePlace = []protocol.SamePlace{{Tab: "a", File: "pane/text.go", Func: "drawBox"}}
			return tabs
		}, nil},
		{"session-norecord", "a", 200, 50, sessionTabs, nil},
		{"session-shell", "z", 200, 50, func() []protocol.TabInfo {
			tabs := sessionTabs()
			tabs[5].Command = "make test"
			return tabs
		}, nil},
		{"session-harness", "main", 200, 50, sessionTabs, nil},
		{"session-close", "k", 200, 50, sessionTabs, []string{"ctrl+shift+b", "ctrl+shift+j", "x"}},
		{"session-notes-140", "k", 140, 40, longNotes, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := sessionWindowSize(t, c.w, c.h, c.on, c.tabs())
			h.press(c.press...)
			golden(t, h, c.name)
		})
	}
}

// The block is three eighths of column 2, within 7 and 18 rows, whatever it
// says. With the keys it follows what it says, up to half of column 2.
func TestSessionBlockHeight(t *testing.T) {
	rows := func(h *harness) int {
		r, ok := h.m.blockRect(BlockSession)
		if !ok {
			t.Fatal("no Session block")
		}
		return r.H
	}
	// A line or two, the same for each session.
	for _, on := range []string{"a", "f", "z", "main"} {
		if got := rows(sessionWindow(t, on, sessionTabs())); got != 4 {
			t.Errorf("%s is %d rows, want 4", on, got)
		}
	}
	long := notesTabs()
	long[3].AgentNotes = nil
	for range 5 {
		long[3].AgentNotes = append(long[3].AgentNotes, strings.Repeat("a note that runs on ", 8)[:160])
	}
	long[3].Record.Summary = strings.Repeat("a long summary ", 20)
	long[3].State, long[3].NeedsYou = "needs_you", strings.Repeat("a long question ", 20)
	// Three rows of summary and question, a plan and five notes shown whole
	// would be more than the cap, so it's the cap: 24.
	tall := sessionWindow(t, "k", long)
	if got := rows(tall); got != 2+questionRows+1 {
		t.Errorf("one that asks is %d rows, want its question whole and a line", got)
	}
	open := func(h *harness) *harness { h.press("ctrl+b", "O"); return h }
	if got := rows(open(tall)); got != 18 {
		t.Errorf("a full block is %d rows without the keys, want 18", got)
	}
	tall.m.Focus(BlockSession)
	if got := rows(tall); got != 24 {
		t.Errorf("a full block is %d rows at 48 of column 2, want its cap of 24", got)
	}
	if got := rows(open(sessionWindowSize(t, 200, 46, "k", long))); got != 16 {
		t.Errorf("at 44 rows of column 2 the block is %d rows, want 16", got)
	}
	if got := rows(open(sessionWindowSize(t, 200, 22, "k", long))); got != 7 {
		t.Errorf("at 20 rows of column 2 the block is %d rows, want 7", got)
	}
	// The list above takes what's left and keeps its highlighted row.
	if got := sessionText(tall); !strings.Contains(got, "Claude's notes") {
		t.Errorf("a window with room cuts the notes:\n%s", got)
	}
	for _, sz := range [][2]int{{200, 50}, {140, 24}, {140, 20}} {
		h := sessionWindowSize(t, sz[0], sz[1], "k", long)
		if !strings.Contains(h.plain(), "5K1 Text box") || !strings.Contains(strings.Join(listRowsText(h), "\n"), "5K1 Text box") {
			t.Errorf("%dx%d: the list lost its highlighted row", sz[0], sz[1])
		}
	}
}

// listRowsText is what column 2 draws above the Session block.
func listRowsText(h *harness) []string {
	l, ok := h.m.blockRect(BlockList)
	if !ok {
		return nil
	}
	var out []string
	for _, ln := range strings.Split(h.plain(), "\n")[l.Y : l.Y+l.H] {
		out = append(out, ansi.Cut(ln, l.X, l.X+l.W))
	}
	return out
}

func TestSessionBlockHasNoHints(t *testing.T) {
	for _, on := range []string{"k", "a", "z", "main"} {
		got := sessionText(sessionWindow(t, on, notesTabs()))
		for _, hint := range []string{"o record", "o notes", "x close", "⏎ open", "tab links"} {
			if strings.Contains(got, hint) {
				t.Errorf("%s: the block shows %q:\n%s", on, hint, got)
			}
		}
	}
	for on, want := range map[string]string{
		"k": "⏎ open · o record · d what it decides · x close · k back to list · esc back to session",
		"a": "⏎ open · o record · d what it decides · x close · k back to list · esc back to session",
		"z": "⏎ open · x close · k back to list · esc back to session", "main": "⏎ open · o record · d what it decides · k back to list · esc back to session",
	} {
		h := sessionWindow(t, on, sessionTabs())
		h.m.Focus(BlockSession)
		if got := shellBarText(h); !strings.HasPrefix(got, want) {
			t.Errorf("%s: the bar is %q, want %q", on, got, want)
		}
	}
}

// With the close question up the block is at least as tall as the question.
func TestCloseQuestionFits(t *testing.T) {
	tabs := sessionTabs()
	h := sessionWindow(t, "a", tabs)
	h.m.Focus(BlockSession)
	h.press("x")
	want := "Close 1A1 Sending?\nIt's working (7m). Claude stops;\nits session can be resumed later.\ny close · n keep it"
	if got := strings.TrimRight(sessionText(h), "\n"); got != want {
		t.Fatalf("the question is cut:\n%s", got)
	}
	tabs[2].AgentNotes = []string{"one", "two", "three", "four", "five"}
	tabs[2].AgentNotesAt = clock
	tabs[2].Auto = &protocol.SessionRecord{Summary: strings.Repeat("a long summary ", 20), Now: "doing it"}
	h.server(sessionMsg(tabs))
	if got := strings.TrimRight(sessionText(h), "\n"); got != want {
		t.Errorf("after a tabs message the question is cut:\n%s", got)
	}
	r, _ := h.m.blockRect(BlockSession)
	if r.H < len(strings.Split(want, "\n"))+2 {
		t.Errorf("the block is %d rows", r.H)
	}
	clickSession(h, "y close")
	if n := closes(h.srv.take(), "a"); n != 1 {
		t.Errorf("a click on y close sent %d closes", n)
	}
}

func TestCloseKeepClick(t *testing.T) {
	h := sessionWindow(t, "k", sessionTabs())
	h.m.Focus(BlockSession)
	h.press("x")
	if !strings.Contains(sessionText(h), "Close 5K1") {
		t.Fatalf("no question:\n%s", sessionText(h))
	}
	clickSession(h, "n keep it")
	if strings.Contains(sessionText(h), "Close 5K1") {
		t.Error("the question is still up")
	}
	if n := closes(h.srv.take(), "k"); n != 0 {
		t.Errorf("n keep it closed the session %d times", n)
	}
}

func TestEnterInBlockGoesToTerminal(t *testing.T) {
	h := sessionWindow(t, "k", sessionTabs())
	h.m.Focus(BlockSession)
	h.press("enter")
	wantFocus(t, h, BlockTerminal, "enter in the Session block")
}

func TestSessionBlockNotASession(t *testing.T) {
	for _, kind := range []string{"notes", "forum", "board"} {
		tabs := append(sessionTabs(), protocol.TabInfo{ID: "o", Name: kind, Kind: kind, ProjectID: "p"})
		h := sessionWindow(t, "o", tabs)
		if got := sessionText(h); !strings.HasPrefix(got, "Pick a session to see it here") {
			t.Errorf("%s: the block says:\n%s", kind, got)
		}
		if h.m.focusable(BlockSession) {
			t.Errorf("%s: the block takes focus with nothing to describe", kind)
		}
	}
}

func TestSessionBlockClicks(t *testing.T) {
	h := sessionWindow(t, "k", notesTabs())
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: decisionsCommand, Title: "Decisions", Plugin: decisionsPlugin, PluginName: "Decisions"}},
	}})
	h.srv.take()
	commands := func() int {
		n := 0
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeCommand && m.Name == decisionsCommand {
				n++
			}
		}
		return n
	}
	clickSession(h, "Building")
	wantFocus(t, h, BlockSession, "a click on the block")
	for _, text := range []string{"Claude's notes", "Left paste", "server change", "Check ctrl+c", "working 2m", "Plan"} {
		clickSession(h, text)
		if n := commands(); n != 0 {
			t.Errorf("a click on %q ran the decisions", text)
		}
	}
	clickSession(h, "◆ 1 decision")
	if n := commands(); n != 1 {
		t.Errorf("a click on the decisions text ran them %d times", n)
	}
}

// A plugin's word for a session (the notes plugin's "review") shows after
// its state, and not while it works, when the word is from before.
func TestSessionLabel(t *testing.T) {
	for state, want := range map[string]string{"done": "✓ finished 10:58 · review", "working": "◌ working 2m"} {
		tabs := sessionTabs()
		k := &tabs[slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == "k" })]
		k.State, k.Tool, k.Since = state, "", ago(2*time.Minute)
		k.Decorations = []protocol.Decoration{{Plugin: "notes", Slot: "tab.label", Text: "review", Style: "accent"}}
		h := sessionWindow(t, "k", tabs)
		if lines := strings.Split(sessionText(h), "\n"); !slices.ContainsFunc(lines, func(l string) bool { return strings.TrimSpace(l) == want }) {
			t.Errorf("%s: no line reads %q:\n%s", state, want, sessionText(h))
		}
	}
}

func TestAskCloseText(t *testing.T) {
	for _, c := range []struct {
		name, on string
		set      func(*protocol.TabInfo)
		want     string
	}{
		{"working", "k", func(t *protocol.TabInfo) { t.Decorations = nil },
			"Close 5K1 Text box?\nIt's working (2m). Claude stops;\nits record stays.\ny close · n keep it"},
		{"an open decision", "k", func(*protocol.TabInfo) {},
			"Close 5K1 Text box?\nIt's working (2m). It has 1 open\ndecision. Claude stops; its\nrecord stays.\ny close · n keep it"},
		{"needs you", "k", func(t *protocol.TabInfo) { t.Decorations, t.State, t.Since = nil, "needs_you", ago(5*time.Minute) },
			"Close 5K1 Text box?\nIt has a question you haven't\nanswered (5m). Claude stops; its\nrecord stays.\ny close · n keep it"},
		{"no record", "a", func(*protocol.TabInfo) {},
			"Close 1A1 Sending?\nIt's working (7m). Claude stops;\nits session can be resumed later.\ny close · n keep it"},
		{"shell", "z", func(*protocol.TabInfo) {},
			"Close zsh?\nIts program stops.\ny close · n keep it"},
	} {
		tabs := sessionTabs()
		c.set(&tabs[slices.IndexFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == c.on })])
		h := sessionWindow(t, c.on, tabs)
		h.m.Focus(BlockSession)
		h.press("x")
		if got := strings.TrimRight(sessionText(h), "\n"); got != c.want {
			t.Errorf("%s: the block says\n%s\nwant\n%s", c.name, got, c.want)
		}
		if got := shellBarText(h); !strings.HasPrefix(got, "y close · n keep it") {
			t.Errorf("%s: the bar is %q", c.name, got)
		}
	}
}

func TestAskCloseDoneNoQuestion(t *testing.T) {
	h := sessionWindow(t, "f", sessionTabs())
	h.m.Focus(BlockSession)
	h.press("x")
	sent := h.srv.take()
	if closes(sent, "f") != 1 || shown(sent) != "z" {
		t.Errorf("x on a finished session sent %+v, want its close and the next row shown", sent)
	}
}

func TestAskCloseYes(t *testing.T) {
	h := sessionWindow(t, "k", sessionTabs())
	h.m.Focus(BlockList)
	h.m.shell.session.AskClose(h.m, "k")
	wantFocus(t, h, BlockSession, "the close question")
	h.press("j", "l", "x", "enter")
	if n := closes(h.srv.take(), "k"); n != 0 {
		t.Fatalf("keys that aren't y closed it %d times", n)
	}
	h.press("y")
	sent := h.srv.take()
	if closes(sent, "k") != 1 {
		t.Errorf("y sent %d closes", closes(sent, "k"))
	}
	// Column 2 is 1A1, 5K1, then 2F1 and zsh.
	if s := h.m.Selection().Tab; s != "f" {
		t.Errorf("the terminal shows %q after the close, want the next row, f", s)
	}
	wantFocus(t, h, BlockList, "y, asked from the list")
}

func TestAskCloseNo(t *testing.T) {
	for _, k := range []string{"n", "esc"} {
		h := sessionWindow(t, "k", sessionTabs())
		h.m.Focus(BlockList)
		h.m.shell.session.AskClose(h.m, "k")
		h.press(k)
		h.srv.none(t, protocol.TypeClose)
		wantFocus(t, h, BlockList, k)
		if strings.Contains(sessionText(h), "Close 5K1") {
			t.Errorf("%s leaves the question up", k)
		}
	}
}

func TestCloseSendsOnce(t *testing.T) {
	tabs := sessionTabs()
	h := sessionWindow(t, "k", tabs)
	h.m.Focus(BlockSession)
	h.press("x", "x")
	tabs[3].State = "done" // it finished while the question was up
	h.server(sessionMsg(tabs))
	h.press("y", "y")
	if n := closes(h.srv.take(), "k"); n != 1 {
		t.Errorf("sent %d closes, want 1", n)
	}
	// The only session: nothing to go on to, so it's still the open one
	// until the server takes it away.
	only := tabs[4:5]
	h = sessionWindow(t, "f", only)
	h.m.Focus(BlockSession)
	h.press("x", "x")
	if n := closes(h.srv.take(), "f"); n != 1 {
		t.Errorf("x twice on the only session sent %d closes, want 1", n)
	}
}

func TestAskCloseHidden(t *testing.T) {
	h := sessionWindow(t, "k", sessionTabs())
	h.m.SelectEverything()
	h.m.Focus(BlockList)
	h.m.shell.session.AskClose(h.m, "k")
	if h.m.confirm == nil || !strings.Contains(h.plain(), "Close 5K1 Text box?") {
		t.Fatalf("no pop-up asks with the block hidden:\n%s", h.plain())
	}
	h.arm()
	h.press("y")
	if n := closes(h.srv.take(), "k"); n != 1 {
		t.Errorf("y in the pop-up sent %d closes", n)
	}
	wantFocus(t, h, BlockList, "y in the pop-up")
}

// The question goes with what it was about: the tab closed elsewhere,
// another session opened, or focus moved off the block.
func TestAskCloseGoes(t *testing.T) {
	for name, do := range map[string]func(h *harness){
		"closed elsewhere": func(h *harness) {
			tabs := sessionTabs()
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: slices.Delete(tabs, 3, 4), Projects: sessionProjects, Project: "p"})
		},
		"another session": func(h *harness) { h.m.SelectTab("a") },
		"focus moved":     func(h *harness) { h.press("ctrl+shift+l") },
	} {
		h := sessionWindow(t, "k", sessionTabs())
		h.m.Focus(BlockSession)
		h.press("x")
		do(h)
		if strings.Contains(h.plain(), "Close 5K1") {
			t.Errorf("%s: the question is still up", name)
		}
		h.m.Focus(BlockSession)
		h.press("y")
		if n := closes(h.srv.take(), "k"); n != 0 {
			t.Errorf("%s: y still closes it", name)
		}
	}
}

func TestNextRow(t *testing.T) {
	h := sessionWindow(t, "k", sessionTabs())
	for tab, want := range map[string]string{"a": "k", "k": "f", "f": "z", "z": "f", "main": ""} {
		if got := nextRow(h.m, tab); got != want {
			t.Errorf("after %s comes %q, want %q", tab, got, want)
		}
	}
	h = sessionWindow(t, "k", sessionTabs()[3:4])
	if got := nextRow(h.m, "k"); got != "" {
		t.Errorf("after the only session comes %q", got)
	}
}

// A harness isn't closed from its block: x does nothing there.
func TestHarnessNotClosedFromBlock(t *testing.T) {
	h := sessionWindow(t, "main", sessionTabs())
	h.m.Focus(BlockSession)
	h.press("x")
	h.srv.none(t, protocol.TypeClose)
	if h.m.confirm != nil || strings.Contains(h.plain(), "Close Decisions") {
		t.Error("x on a harness asks to close it")
	}
}

// With Everything picked column 2 is all lists: no Session block, and the
// list has its rows.
func TestSessionBlockHiddenWithEverything(t *testing.T) {
	h := sessionWindow(t, "k", sessionTabs())
	_, whole := h.m.blockRect(BlockList)
	if !whole {
		t.Fatal("no list")
	}
	h.m.SelectEverything()
	if _, shows := h.m.blockRect(BlockSession); shows || h.m.focusable(BlockSession) {
		t.Error("the Session block shows with Everything picked")
	}
	if r, _ := h.m.blockRect(BlockList); r.H != h.m.shellLayout().Col2.H {
		t.Errorf("the list is %d rows of the column's %d", r.H, h.m.shellLayout().Col2.H)
	}
}

// A second x, or x held down, lands on the next row, which nobody asked to
// close: after a close x rests until it's been let go for a moment.
func TestHeldXClosesOne(t *testing.T) {
	tabs := sessionTabs()
	tabs[2].State, tabs[3].State, tabs[3].Decorations = "done", "done", nil
	h := sessionWindow(t, "a", tabs)
	at := sessionNow
	h.m.now = func() time.Time { return at }
	h.m.Focus(BlockSession)
	for range 5 {
		h.press("x")
		at = at.Add(closeRest - time.Millisecond)
	}
	sent := h.srv.take()
	if closes(sent, "a") != 1 || closes(sent, "k") != 0 || closes(sent, "f") != 0 {
		t.Fatalf("x held down sent %+v, want only a's close", sent)
	}
	at = at.Add(closeRest)
	h.press("x")
	if n := closes(h.srv.take(), "k"); n != 1 {
		t.Errorf("x after a rest sent %d closes of the next session, want 1", n)
	}
}

// A finished session still asks when something in it waits for A.
func TestAskCloseDoneWaiting(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*protocol.TabInfo)
		want string
	}{
		"an open decision": {func(*protocol.TabInfo) {}, "It has 1 open"},
		"flagged":          {func(t *protocol.TabInfo) { t.Decorations, t.Look = nil, "which colour?" }, "It needs you"},
	} {
		tabs := sessionTabs()
		tabs[3].State = "done"
		c.set(&tabs[3])
		h := sessionWindow(t, "k", tabs)
		h.m.Focus(BlockSession)
		h.press("x")
		if n := closes(h.srv.take(), "k"); n != 0 {
			t.Errorf("%s: x closed it without asking", name)
		}
		if got := sessionText(h); !strings.Contains(got, c.want) {
			t.Errorf("%s: the question says:\n%s", name, got)
		}
	}
}

// A link named as a document but pointing at something that runs is shown,
// not opened.
func TestOpenLinkSymlink(t *testing.T) {
	opened := takeOpens(t)
	dir := realDir(t)
	run, doc := filepath.Join(dir, "go.command"), filepath.Join(dir, "plan.md")
	if err := os.WriteFile(run, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(run, doc); err != nil {
		t.Fatal(err)
	}
	h := sessionWindow(t, "k", sessionTabs())
	openLinks(h, h.m.openLink(sessionLink{URL: doc}))
	if want := []string{"show " + run}; !slices.Equal(*opened, want) {
		t.Errorf("opened %q, want %q", *opened, want)
	}
}

// Opening a link looks at the disk and starts a program, so the window
// doesn't wait for it: a path on a dead network drive would freeze it.
func TestOpenLinkOutsideUpdate(t *testing.T) {
	opened := takeOpens(t)
	h := sessionWindow(t, "k", sessionTabs())
	cmd := h.m.openLink(sessionLink{Label: "PR", URL: "https://example.test"})
	if len(*opened) != 0 {
		t.Fatal("the link opened inside Update")
	}
	openLinks(h, cmd)
	if len(*opened) != 1 {
		t.Errorf("the command opened %q", *opened)
	}
}

// highlight stands in for column 2's cursor row (listBlock.Highlighted).
func highlight(t *testing.T, tab string, harness bool) {
	t.Helper()
	was := highlighted
	highlighted = func(*Model) (string, bool) { return tab, harness }
	t.Cleanup(func() { highlighted = was })
}

// The harness's row opens nothing when the cursor lands on it, but the
// block describes it.
func TestHighlightedHarness(t *testing.T) {
	highlight(t, "main", true)
	h := recordWindow(t, "k", sessionTabs())
	if got := sessionText(h); !strings.Contains(got, "9 of 12 workstreams done.") || strings.Contains(got, "x close") {
		t.Fatalf("with the harness's row highlighted the block says:\n%s", got)
	}
	h.m.Focus(BlockSession)
	h.press("x")
	h.srv.none(t, protocol.TypeClose)
	h.press("o")
	if got := recordText(h); !strings.Contains(got, "9 of 12 workstreams done.") {
		t.Errorf("o opened another record:\n%s", got)
	}
	h.press("esc")
	h.press("enter")
	if s := h.m.Selection().Tab; s != "main" {
		t.Errorf("enter leaves %q open, want the harness", s)
	}
}

func TestHighlightedHarnessNotOpen(t *testing.T) {
	highlight(t, "", true)
	h := sessionWindow(t, "k", sessionTabs())
	if got := sessionText(h); !strings.Contains(got, "This harness isn't open") || strings.Contains(got, "5K1") {
		t.Errorf("the block says:\n%s", got)
	}
	if h.m.focusable(BlockSession) {
		t.Error("the block takes focus with nothing to act on")
	}
}

// A highlighted row that isn't a harness changes nothing: the open session
// is the one described, and the one x closes.
func TestHighlightedSession(t *testing.T) {
	highlight(t, "f", false)
	h := sessionWindow(t, "k", sessionTabs())
	if got := sessionText(h); !strings.Contains(got, "5K1 Text box") {
		t.Errorf("the block says:\n%s", got)
	}
}

// A project's last session closes with the block focused and its forum
// takes the window: focus can't stay on a block with no session, or the
// next key is typed into the forum.
func TestFocusLeavesWithLastSession(t *testing.T) {
	tabs := sessionTabs()
	forum, k := tabs[1], tabs[3]
	h := sessionWindow(t, "k", []protocol.TabInfo{forum, k})
	h.m.Focus(BlockSession)
	h.server(sessionMsg([]protocol.TabInfo{forum}))
	h.m.SelectTab("forum")
	h.m.shell.focus = BlockSession // as the server's own move leaves it
	h.server(sessionMsg([]protocol.TabInfo{forum}))
	wantFocus(t, h, BlockList, "the last session closing")
	h.srv.take()
	h.press("k")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey {
			t.Errorf("k was typed into %q", m.Tab)
		}
	}
}

// One that waits for something isn't finished: closing it loses the wait, and
// ends those of the sessions that wait for it.
func TestAskCloseWaiting(t *testing.T) {
	tabs := waitingTabs()
	h := sessionWindow(t, "m", tabs)
	h.m.Focus(BlockSession)
	h.press("x")
	if n := closes(h.srv.take(), "m"); n != 0 {
		t.Fatal("it closed without asking")
	}
	got := strings.Join(strings.Fields(sessionText(h)), " ")
	if !strings.Contains(got, "It's waiting for Photo upload to finish. 1 session is waiting for it.") {
		t.Errorf("it asks %q", got)
	}
	// Finished, and waited for by another: that one's wait would end too.
	tabs[2].Waits = nil
	h = sessionWindow(t, "m", tabs)
	h.m.Focus(BlockSession)
	h.press("x")
	if n := closes(h.srv.take(), "m"); n != 0 {
		t.Error("one that another waits for closed without asking")
	}
	h.press("n")
	h.m.do(keys.CloseTab)
	if out := strings.Join(strings.Fields(h.plain()), " "); !strings.Contains(out, "1 session is waiting for it.") {
		t.Errorf("the prefix then x asks:\n%s", h.plain())
	}
	shell := protocol.TabInfo{ID: "z", Kind: "shell", Name: "zsh", Running: true}
	if got := closeBody(sessionFacts{Tab: shell, WaitedFor: 2}); got != "2 sessions are waiting for it. Its program stops." {
		t.Errorf("a shell: %q", got)
	}
}
