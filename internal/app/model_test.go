package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

type fakeServer struct {
	mu   sync.Mutex
	sent []protocol.Message
	msgs chan protocol.Message
	// moves is the next, previous and go-to-number messages the harness
	// hasn't answered yet, as the real server would.
	moves []protocol.Message
	// focused is the focused tab the window's last show named, which the
	// real server steps from.
	focused string
	// asks is the tabs asked for that it hasn't answered yet (see
	// answerNew). old is a server from before those answers, and silent one
	// whose answers a test gives itself.
	asks        []protocol.Message
	old, silent bool
	// finds is a server that finds old sessions, which a test answers for.
	finds bool
	// finishes is a server that says which sessions are finished.
	finishes bool
	// splits is a server that keeps splits.
	splits bool
}

func (f *fakeServer) TakesSplits() bool { return f.splits }

func (f *fakeServer) TakesFind() bool { return f.finds }

func (f *fakeServer) TakesFinished() bool { return f.finishes }

func (f *fakeServer) AnswersNew() bool { return !f.old }

func newFake() *fakeServer { return &fakeServer{msgs: make(chan protocol.Message, 16)} }

func (f *fakeServer) Send(m protocol.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, m)
	switch m.Type {
	case protocol.TypeNext, protocol.TypePrevious, protocol.TypeGoToNumber:
		f.moves = append(f.moves, m)
	case protocol.TypeShow:
		f.focused = m.Focused
	case protocol.TypeNew, protocol.TypeReopen, protocol.TypeNewProject:
		if m.ID != "" && m.Space == "" {
			f.asks = append(f.asks, m)
		}
	}
	return nil
}

func (f *fakeServer) Messages() <-chan protocol.Message { return f.msgs }

// take returns what was sent since the last take.
func (f *fakeServer) take() []protocol.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.sent
	f.sent = nil
	return out
}

func (f *fakeServer) last(t *testing.T, typ string) protocol.Message {
	t.Helper()
	sent := f.take()
	for i := len(sent) - 1; i >= 0; i-- {
		if sent[i].Type == typ {
			return sent[i]
		}
	}
	t.Fatalf("no %s message sent; sent %+v", typ, sent)
	return protocol.Message{}
}

func (f *fakeServer) none(t *testing.T, typ string) {
	t.Helper()
	for _, m := range f.take() {
		if m.Type == typ {
			t.Fatalf("a %s message was sent: %+v", typ, m)
		}
	}
}

func testSettings(t *testing.T) settings.Settings {
	t.Helper()
	s, err := settings.Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.TopBar, s.Frames = false, "all" // topbar_test.go and look_test.go have them; the rest were written without
	return s
}

// key builds a key press from its Bubble Tea name ("ctrl+shift+n", "enter", "j", "R").
func key(name string) tea.KeyPressMsg {
	var k tea.Key
	parts := strings.Split(name, "+")
	base := parts[len(parts)-1]
	if name == "+" {
		parts, base = nil, "+"
	}
	for _, p := range parts[:max(len(parts)-1, 0)] {
		switch p {
		case "ctrl":
			k.Mod |= tea.ModCtrl
		case "alt":
			k.Mod |= tea.ModAlt
		case "shift":
			k.Mod |= tea.ModShift
		case "super":
			k.Mod |= tea.ModSuper
		}
	}
	named := map[string]rune{
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "space": tea.KeySpace, "backspace": tea.KeyBackspace,
		"tab": tea.KeyTab, "up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
		"home": tea.KeyHome, "end": tea.KeyEnd,
	}
	if r, ok := named[base]; ok {
		k.Code = r
	} else {
		k.Code = []rune(base)[0]
		if k.Mod == 0 {
			k.Text = base
		}
	}
	return tea.KeyPressMsg(k)
}

var threeTabs = []protocol.TabInfo{
	{ID: "a", Name: "zsh", Kind: "shell", Cwd: "/home/me/one", Repo: "/home/me/one", Colour: "#7dcfff", Order: 0},
	{ID: "b", Name: "claude", Kind: "claude", Cwd: "/home/me/two", Repo: "/home/me/two", Colour: "#e0af68", Running: true, Order: 1},
	{ID: "c", Name: "logs", Kind: "shell", Cwd: "/srv/three", Repo: "/srv/three", Colour: "#9ece6a", Order: 2},
}

type harness struct {
	t      *testing.T
	m      *Model
	srv    *fakeServer
	copied []string             // what the window wrote to the clipboard
	rows   []protocol.PlainLine // tab a's lines held, history then screen, for pump
	// dropped is the lines that have left the top of tab a's history, and
	// keep is how many history lines it holds before more drop (0: no limit).
	dropped, keep int
	opens         protocol.Message // what waitOpen has a plugin open
	typing        bool             // the test types: a box's answer waits, as it does for a user
}

func start(t *testing.T, s settings.Settings, w, h int, tabs []protocol.TabInfo) *harness {
	t.Helper()
	return startWith(t, Options{Settings: s}, w, h, tabs)
}

// startWith is start with more options than the settings.
func startWith(t *testing.T, o Options, w, h int, tabs []protocol.TabInfo) *harness {
	t.Helper()
	h0 := &harness{t: t, srv: newFake()}
	o.Home = "/home/me"
	if o.SettingsLog == "" {
		o.SettingsLog = filepath.Join(t.TempDir(), "changes.jsonl")
	}
	o.Clipboard = func(text string) error {
		h0.copied = append(h0.copied, text)
		return nil
	}
	h0.m = New(h0.srv, o)
	// Most tests here are about the terminal and what's over it, and were
	// written when a window this narrow had no columns. Zoomed, it still
	// hasn't. narrow_test.go has the strip and the rail.
	h0.m.zoomed = w < layout.FullFrom
	h0.update(tea.WindowSizeMsg{Width: w, Height: h})
	h0.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	return h0
}

func (h *harness) update(msg tea.Msg) tea.Cmd {
	h.t.Helper()
	_, cmd := h.m.Update(msg)
	// A copy is made at once, as if the clipboard took no time.
	for made := h.m.copier.run(); made != nil; made = h.m.copier.run() {
		_, more := h.m.Update(made)
		cmd = tea.Batch(cmd, more)
	}
	h.answerMoves()
	return cmd
}

// answerMoves moves the window as the server does for the next, previous
// and go-to-number messages it sent: through the tabs in order,
// going round at the ends.
func (h *harness) answerMoves() {
	h.srv.mu.Lock()
	moves := h.srv.moves
	h.srv.moves = nil
	from := h.srv.focused
	h.srv.mu.Unlock()
	for _, mv := range moves {
		bar := h.m.tabs
		if len(bar) == 0 {
			continue
		}
		// From the focused tab the last show named, or the one under it for
		// a float, as the server's onNow has it.
		if tabIndex(h.m.floats, from) >= 0 {
			from = h.m.sentShown[0].Tab
		}
		at := slices.IndexFunc(bar, func(t protocol.TabInfo) bool { return t.ID == from })
		to := -1
		switch {
		case mv.Type == protocol.TypeGoToNumber:
			if mv.Index >= 1 && mv.Index <= len(bar) {
				to = mv.Index - 1
			}
		case at < 0 && mv.Type == protocol.TypeNext:
			to = 0
		case at < 0:
			to = len(bar) - 1
		case mv.Type == protocol.TypeNext:
			to = (at + 1) % len(bar)
		default:
			to = (at - 1 + len(bar)) % len(bar)
		}
		if to < 0 || bar[to].ID == h.m.focused {
			continue
		}
		// The server goes there and redraws the tab, saying it has focus;
		// the screen the window holds for it stays as it was.
		id := bar[to].ID
		from = id
		screen := protocol.Message{Type: protocol.TypeScreen, Tab: id, Focused: id}
		if s := h.m.screens[id]; s != nil {
			screen.Rows, screen.Cursor = len(s.lines), &s.cursor
			screen.WantsWheel, screen.History, screen.Dropped = s.wantsWheel, s.hist, s.dropped
		}
		h.server(screen)
	}
}

// press presses keys one after the other, with time to read in between.
func (h *harness) press(names ...string) tea.Cmd {
	h.t.Helper()
	var cmd tea.Cmd
	for _, n := range names {
		h.m.entered, h.m.pressed = lastEnter{}, lastPress{}
		cmd = h.update(key(n))
		if a := h.m.answering; a.key != "" && !h.typing { // and leaves it at that
			cmd = h.update(answerOverMsg{a.seq})
		}
	}
	return cmd
}

func (h *harness) server(m protocol.Message) {
	h.t.Helper()
	before := append(slices.Clone(h.m.allTabs), h.m.floats...)
	m.Tabs = withAgentAttention(m.Tabs)
	h.update(serverMsg{gen: h.m.gen, msg: m})
	if m.Type == protocol.TypeTabs && !h.srv.old && !h.srv.silent {
		h.answerNew(m, before)
	}
}

// answerNew says which tabs new in list are those the window asked for, the
// oldest ask's first, as the server does once it has sent the list.
func (h *harness) answerNew(list protocol.Message, before []protocol.TabInfo) {
	for _, ask := range slices.Clone(h.srv.asks) {
		i := slices.IndexFunc(list.Tabs, func(t protocol.TabInfo) bool {
			is := (tabIndex(before, t.ID) < 0 || ask.Pin != "") && t.FloatShell == ask.FloatShell && (!t.FloatShell || t.ProjectID == ask.Project)
			if ask.Type == protocol.TypeNewProject {
				is = slices.ContainsFunc(list.Projects, func(p protocol.ProjectInfo) bool { return p.Main == t.ID && p.Name == ask.Name })
			}
			return is && t.PanelOf == "" && t.Space == "" && t.FloatOf == ask.FloatOf && t.Pin == ask.Pin
		})
		if i < 0 {
			continue
		}
		id := list.Tabs[i].ID
		before = append(before, list.Tabs[i])
		h.srv.asks = slices.DeleteFunc(h.srv.asks, func(a protocol.Message) bool { return a.ID == ask.ID })
		h.update(serverMsg{gen: h.m.gen, msg: protocol.Message{Type: protocol.TypeNew, ID: ask.ID, Tab: id}})
	}
}

func (h *harness) view() []string {
	return strings.Split(h.m.View().Content, "\n")
}

// arm lets the y/n question showing take keys, as if its wait had passed.
func (h *harness) arm() {
	h.t.Helper()
	if h.m.confirm == nil {
		h.t.Fatal("no question showing")
	}
	h.m.confirm.shown = h.m.confirm.shown.Add(-typingPause)
}

func (h *harness) plain() string { return ansi.Strip(h.m.View().Content) }

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); ok {
		return true
	}
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, c := range b {
			if quits(c) {
				return true
			}
		}
	}
	return false
}

func TestFirstTabsShowsTheFirstTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	show := h.srv.last(t, protocol.TypeShow)
	if show.Focused != "a" || len(show.Shown) != 1 || show.Shown[0] != (protocol.ShownTab{Tab: "a", Cols: 118, Rows: 27}) {
		t.Fatalf("show %+v", show)
	}
	h.update(tea.WindowSizeMsg{Width: 50, Height: 20})
	show = h.srv.last(t, protocol.TypeShow)
	if show.Shown[0] != (protocol.ShownTab{Tab: "a", Cols: 48, Rows: 17}) {
		t.Fatalf("a narrow window has no columns, so the tab is the full width less its frame: %+v", show)
	}
}

func TestDirectKeys(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()

	h.press("ctrl+t")
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "shell" {
		t.Fatalf("ctrl+t sent %+v", n)
	}

	h.press("ctrl+shift+n")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "b" || s.Shown[0].Tab != "b" {
		t.Fatalf("ctrl+shift+n: show %+v", s)
	}
	h.press("ctrl+shift+p", "ctrl+shift+p", "ctrl+shift+p") // past the notes, the first row
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "c" {
		t.Fatalf("ctrl+shift+p wraps round: %+v", s)
	}

	h.press("x")
	k := h.srv.last(t, protocol.TypeKey)
	if k.Tab != "c" || k.Key == nil || k.Key.Text != "x" || k.Key.Code != 'x' {
		t.Fatalf("a plain key: %+v", k)
	}

	h.press("shift+enter")
	k = h.srv.last(t, protocol.TypeKey)
	if k.Key.Code != tea.KeyEnter || tea.KeyMod(k.Key.Mod) != tea.ModShift {
		t.Fatalf("shift+enter: %+v", k.Key)
	}

	h.press("ctrl+alt+up")
	if mv := h.srv.last(t, protocol.TypeMove); mv.Tab != "c" || mv.To != 1 {
		t.Fatalf("move earlier: %+v", mv)
	}
}

func TestVimKeysGoToTheTab(t *testing.T) {
	s := testSettings(t)
	if !s.Vim {
		t.Fatal("vim is on by default")
	}
	h := start(t, s, 120, 30, threeTabs)
	h.srv.take()
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "j" || k.Tab != "a" {
		t.Fatalf("j: %+v", k)
	}
}

func TestNewTabTakesFocus(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "c")
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "claude" {
		t.Fatalf("prefix c: %+v", n)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(threeTabs[:3:3], protocol.TabInfo{ID: "d", Name: "claude", Kind: "claude", Order: 3})})
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "d" {
		t.Fatalf("the new tab should take focus: %+v", s)
	}
	// A tab another window made doesn't take focus.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(threeTabs[:3:3],
		protocol.TabInfo{ID: "d", Order: 3}, protocol.TabInfo{ID: "e", Order: 4})})
	h.srv.none(t, protocol.TypeShow)
	if h.m.focused != "d" {
		t.Fatal(h.m.focused)
	}
}

func TestPrefixKeys(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+b", "3")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "c" {
		t.Fatalf("prefix 3: %+v", s)
	}
	h.press("ctrl+b", "ctrl+b")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Code != 'b' || tea.KeyMod(k.Key.Mod) != tea.ModCtrl {
		t.Fatalf("the prefix twice sends the prefix: %+v", k)
	}
	h.press("ctrl+b", "ctrl+x")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Code != 'x' || tea.KeyMod(k.Key.Mod) != tea.ModCtrl {
		t.Fatalf("a direct key after the prefix goes to the tab: %+v", k)
	}
	h.press("ctrl+b", "ctrl+t")
	h.srv.none(t, protocol.TypeNew)
	h.press("ctrl+b", "g", "j")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "j" {
		t.Fatalf("an unknown key after the prefix does nothing, and the next key goes to the tab: %+v", k)
	}
	if quits(h.press("ctrl+b", "d")) == false {
		t.Fatal("prefix d detaches")
	}
}

func TestCloseAsksWhenRunning(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "2")
	h.srv.take()

	h.press("ctrl+b", "x")
	if p := h.plain(); !strings.Contains(p, "Close claude?") || !strings.Contains(boxText(h), "Its program stops. The Claude session can be resumed later.") {
		t.Fatalf("no confirmation:\n%s", h.plain())
	}
	h.arm()
	h.press("n")
	h.srv.none(t, protocol.TypeClose)
	if strings.Contains(h.plain(), "Close claude?") {
		t.Fatal("n should cancel")
	}

	h.press("ctrl+b", "x")
	h.arm()
	h.press("y")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "b" {
		t.Fatalf("y: %+v", c)
	}

	// A tab with nothing running closes straight away.
	h.press("ctrl+b", "1", "ctrl+b", "x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "a" {
		t.Fatalf("idle close: %+v", c)
	}
}

func TestQuitAllAsksThenShutsDown(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+b", "Q")
	if !strings.Contains(h.plain(), "Close every tab and stop InOut?") {
		t.Fatalf("no confirmation:\n%s", h.plain())
	}
	h.arm()
	if !quits(h.press("y")) {
		t.Fatal("y should quit")
	}
	h.srv.last(t, protocol.TypeShutdown)
}

func TestRename(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+b", "r", "backspace", "backspace", "backspace")
	for _, r := range "work" {
		h.press(string(r))
	}
	h.srv.none(t, protocol.TypeKey)
	h.press("enter")
	if r := h.srv.last(t, protocol.TypeRename); r.Tab != "a" || r.Name != "work" {
		t.Fatalf("rename %+v", r)
	}
}

func TestPopupAfterDelay(t *testing.T) {
	s := testSettings(t)
	s.KeyPopup.DelayMs = 5
	h := start(t, s, 120, 30, threeTabs)
	h.server(screenOf("a", 29, map[int]string{0: "\x1b[31mred prompt\x1b[m $", 28: "last row of the screen"}))
	before := h.view()

	cmd := h.press("ctrl+b")
	if strings.Contains(h.plain(), "main harness") {
		t.Fatal("the popup drew before the delay")
	}
	h.update(cmd())
	if !strings.Contains(h.plain(), "main harness") {
		t.Fatalf("no popup after the delay:\n%s", h.plain())
	}
	x, y, _, ht := h.m.popupRect()
	after := h.view()
	for row := range before {
		if row >= y && row < y+ht || row == len(before)-1 { // the popup's rows, and the strip
			continue
		}
		if before[row] != after[row] {
			t.Fatalf("row %d changed under the popup:\n%q\n%q", row, before[row], after[row])
		}
	}
	if !strings.Contains(h.m.View().Content, "\x1b[31mred prompt") {
		t.Fatal("the screen behind should keep its colours")
	}
	if got := []rune(ansi.Strip(after[y]))[x]; got != '╭' {
		t.Fatalf("popup corner at %d,%d is %q", x, y, got)
	}

	// The screen keeps updating under the popup.
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 29, Lines: map[int]string{0: "updated row"}})
	if !strings.Contains(h.plain(), "updated row") || !strings.Contains(h.plain(), "main harness") {
		t.Fatal("the screen should update with the popup up")
	}
	h.press("t")
	h.srv.last(t, protocol.TypeNew)
	if strings.Contains(h.plain(), "main harness") {
		t.Fatal("the popup should close after a key")
	}
}

func TestPrefixInsideDelayNeverDrawsPopup(t *testing.T) {
	s := testSettings(t)
	s.KeyPopup.DelayMs = 5
	h := start(t, s, 120, 30, threeTabs)
	cmd := h.press("ctrl+b")
	h.press("t")
	h.srv.last(t, protocol.TypeNew)
	h.update(cmd())
	if strings.Contains(h.plain(), "main harness") {
		t.Fatal("the popup drew after the key it was waiting for")
	}
	// A late timer from one prefix doesn't open the popup for the next.
	cmd = h.press("ctrl+b")
	h.press("esc")
	cmd2 := h.press("ctrl+b")
	h.update(cmd())
	if strings.Contains(h.plain(), "main harness") {
		t.Fatal("an old timer opened the popup")
	}
	h.update(cmd2())
	if !strings.Contains(h.plain(), "main harness") {
		t.Fatal("the current timer should open it")
	}
}

func TestPopupCorners(t *testing.T) {
	for _, corner := range []string{"top-left", "top-right", "bottom-left", "bottom-right"} {
		t.Run(corner, func(t *testing.T) {
			s := testSettings(t)
			s.KeyPopup.Corner, s.KeyPopup.DelayMs = corner, 0
			h := start(t, s, 120, 30, threeTabs)
			h.press("ctrl+b")
			x, y, w, ht := h.m.popupRect()
			const tabX, tabY, tabW, tabH = 1, 1, 118, 27 // inside the frame
			left, top := x == tabX+1, y == tabY+1
			right, bottom := x+w == tabX+tabW-1, y+ht == tabY+tabH-1
			want := map[string]bool{
				"top-left": left && top, "top-right": right && top,
				// bottom-left sits on the strip at the screen's left edge, under the prefix
				"bottom-left": x == 0 && y+ht == 30-1, "bottom-right": right && bottom,
			}
			if !want[corner] {
				t.Fatalf("popup at x=%d y=%d w=%d h=%d", x, y, w, ht)
			}
			if got := []rune(ansi.Strip(h.view()[y]))[x]; got != '╭' {
				t.Fatalf("no popup border at %d,%d: %q", x, y, got)
			}
		})
	}
}

func TestStripHint(t *testing.T) {
	h := start(t, testSettings(t), 200, 10, threeTabs)
	h.press("ctrl+b", "z", "ctrl+b")
	lines := h.view()
	strip := ansi.Strip(lines[len(lines)-1])
	if !strings.HasPrefix(strip, "prefix › waiting for a key") || strings.Contains(strip, "^t new") {
		t.Fatalf("strip %q", strip)
	}
}

func TestTabsWithoutTheFocusedTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "2")
	h.srv.take()

	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{threeTabs[0], threeTabs[2]}})
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "c" {
		t.Fatalf("the next tab should take focus: %+v", s)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{threeTabs[0]}})
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "a" {
		t.Fatalf("with no next, the previous: %+v", s)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs}) // no tabs field: no tabs
	if !strings.Contains(h.plain(), "Nothing open. ^t for a shell, ^b c for Claude, ^b C for another agent.") {
		t.Fatalf("no empty state:\n%s", h.plain())
	}
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "" || len(s.Shown) != 0 {
		t.Fatalf("with no tabs nothing is shown: %+v", s)
	}
	h.press("j")
	h.srv.none(t, protocol.TypeKey)
}

func TestServerRefocus(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	msg := screenOf("c", 29, map[int]string{0: "the third tab"})
	msg.Focused = "c"
	h.server(msg)
	if h.m.focused != "c" || !strings.Contains(h.plain(), "the third tab") {
		t.Fatalf("focus %q", h.m.focused)
	}
}

func screenOf(tab string, rows int, lines map[int]string) protocol.Message {
	return protocol.Message{Type: protocol.TypeScreen, Tab: tab, Rows: rows, Full: true, Lines: lines, Cursor: &protocol.Cursor{}}
}

func TestScreenUpdates(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.server(screenOf("a", 9, map[int]string{0: "first", 1: "second", 2: "third"}))
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 9, Lines: map[int]string{1: "changed"}})
	p := h.plain()
	if !strings.Contains(p, "first") || !strings.Contains(p, "changed") || !strings.Contains(p, "third") || strings.Contains(p, "second") {
		t.Fatalf("partial screen:\n%s", p)
	}
	h.server(screenOf("a", 9, map[int]string{2: "only"}))
	p = h.plain()
	if strings.Contains(p, "first") || strings.Contains(p, "changed") || !strings.Contains(p, "only") {
		t.Fatalf("full screen:\n%s", p)
	}
	// A screen for a tab that isn't focused is kept but not drawn.
	h.server(screenOf("b", 9, map[int]string{0: "other tab"}))
	if strings.Contains(h.plain(), "other tab") {
		t.Fatal("drew an unfocused tab")
	}
}

func TestSmallWindows(t *testing.T) {
	for _, size := range [][2]int{{40, 8}, {20, 4}, {1, 1}} {
		h := start(t, testSettings(t), size[0], size[1], threeTabs)
		h.server(screenOf("a", size[1]-1, map[int]string{0: strings.Repeat("wide line ", 20)}))
		for _, keys := range [][]string{nil, {"ctrl+b"}, {"ctrl+shift+b"}, {"ctrl+b", "r"}} {
			s := h.m.set
			s.KeyPopup.DelayMs = 0
			h.m.set = s
			h.press(keys...)
			lines := h.view()
			if len(lines) > size[1] {
				t.Errorf("%v after %v: %d lines", size, keys, len(lines))
			}
			for i, l := range lines {
				if ansi.StringWidth(l) > size[0] {
					t.Errorf("%v after %v: line %d is %d wide: %q", size, keys, i, ansi.StringWidth(l), ansi.Strip(l))
				}
			}
			if strings.Contains(h.plain(), "idle") {
				t.Errorf("%v: drew the columns:\n%s", size, h.plain())
			}
			h.press("esc")
		}
	}
}

func TestFolderShortening(t *testing.T) {
	cases := []struct{ cwd, want string }{
		{"/home/me", "~"},
		{"/home/me/src/inout", "~/src/inout"},
		{"/home/mere", "/home/mere"},
		{"/a/very/long/path/that/goes/on", "…path/that/goes/on"},
	}
	for _, c := range cases {
		if got := folder(c.cwd, "/home/me", 18); got != c.want {
			t.Errorf("folder(%q) = %q, want %q", c.cwd, got, c.want)
		}
	}
}

func TestReconnect(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	next := newFake()
	h.m.connect = func(context.Context) (Server, error) { return next, nil }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	if !strings.Contains(h.plain(), "Reconnecting…") {
		t.Fatalf("strip:\n%s", h.plain())
	}
	h.update(cmd())
	if s := next.last(t, protocol.TypeShow); s.Focused != "a" {
		t.Fatalf("after reconnecting, show again: %+v", s)
	}
	if strings.Contains(h.plain(), "Reconnecting") {
		t.Fatal("still says reconnecting")
	}
	// Messages from the old connection are ignored.
	h.update(serverMsg{gen: h.m.gen - 1, msg: protocol.Message{Type: protocol.TypeTabs}})
	if len(h.m.tabs) != 3 {
		t.Fatal("a stale message changed the tabs")
	}
}

func TestReconnectGivesUp(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	step := h.clock()
	h.m.reconnectFor = 30 * time.Millisecond
	h.m.connect = func(context.Context) (Server, error) { return nil, errors.New("no server") }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	h.update(cmd())
	if !strings.Contains(h.plain(), "Can't reach InOut's server. Still trying. q closes this window.") {
		t.Fatalf("strip:\n%s", h.plain())
	}
	if quits(h.press("j")) {
		t.Fatal("only q quits")
	}
	step(typingPause)
	if !quits(h.press("q")) {
		t.Fatal("q should quit")
	}
}

// A window that has said it can't reach the server goes on looking for one, and
// carries on with the one that answers.
func TestReconnectKeepsTrying(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.m.reconnectFor, h.m.keepTryingEvery = 30*time.Millisecond, time.Millisecond
	tries := 0
	h.m.connect = func(context.Context) (Server, error) { return nil, errors.New("no server") }
	gone := h.update(serverGoneMsg{gen: h.m.gen})()
	h.m.connect = func(context.Context) (Server, error) {
		if tries++; tries < 20 {
			return nil, client.ErrNotStarted
		}
		return h.m.srv, nil
	}
	again := h.update(gone)
	if again == nil || h.m.link != linkUnreachable {
		t.Fatalf("it gave up: link %v", h.m.link)
	}
	h.update(again())
	if tries != 20 || h.m.link != linkUp || strings.Contains(h.plain(), "Can't reach") {
		t.Fatalf("after %d tries the link is %v:\n%s", tries, h.m.link, h.plain())
	}
}

// What was typed while it reconnected isn't sent once that has failed: the
// server may be back much later.
func TestTypedBeforeItGaveUpIsntSentLater(t *testing.T) {
	h := waitWindow(t)
	h.m.connect = func(context.Context) (Server, error) { return nil, errors.New("gone") }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	typeText(h, "se")
	if len(h.m.backHeld) == 0 {
		t.Fatal("nothing was held")
	}
	h.update(cmd())
	if len(h.m.backHeld) != 0 || !strings.Contains(h.m.notice, "dropped") {
		t.Fatalf("%d still held, and it says %q", len(h.m.backHeld), h.m.notice)
	}
}

// A window that keeps trying starts a server less and less often, and a try
// that started none doesn't count.
func TestStartsAreSpacedOut(t *testing.T) {
	now := time.Unix(1000, 0)
	s := newStarts(now)
	var gaps []time.Duration
	last := now
	for len(gaps) < 6 {
		now = now.Add(time.Second)
		if !s.due(now) {
			s.failed(client.ErrNotStarted, now)
			continue
		}
		gaps, last = append(gaps, now.Sub(last)), now
		s.failed(errors.New("it didn't answer"), now)
	}
	if want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, time.Minute, time.Minute}; !slices.Equal(gaps, want) {
		t.Fatalf("started after %v, want %v", gaps, want)
	}
}

func TestServerError(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.server(protocol.Message{Type: protocol.TypeError, Text: "unknown kind of tab"})
	if !strings.Contains(h.plain(), "unknown kind of tab") {
		t.Fatalf("errors show in the strip:\n%s", h.plain())
	}
}

func TestPopupFitsANarrowTab(t *testing.T) {
	s := testSettings(t)
	s.KeyPopup.DelayMs, s.KeyPopup.Corner = 0, "bottom-right"
	h := start(t, s, 80, 50, threeTabs)
	h.press("ctrl+b")
	x, _, w, _ := h.m.popupRect()
	tabX, _ := h.m.tabOrigin()
	tabW, _ := h.m.tabArea()
	if x <= tabX || x+w >= tabX+tabW {
		t.Fatalf("popup x=%d w=%d in a %d-column tab area at %d", x, w, tabW, tabX)
	}
	if !strings.Contains(h.plain(), "notices, card") {
		t.Fatal("the popup lost a group")
	}
}

func TestPopupOnTheStripFitsANarrowScreen(t *testing.T) {
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	h := start(t, s, 60, 50, threeTabs)
	h.press("ctrl+b")
	x, _, w, _ := h.m.popupRect()
	if x != 0 || w > 60 {
		t.Fatalf("popup x=%d w=%d on a 60-column screen", x, w)
	}
	if !strings.Contains(h.plain(), "notices, card") {
		t.Fatal("the popup lost a group")
	}
}

func TestRenameOfAGoneTabStops(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "r")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs[1:]})
	h.stillTyping()
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "b" {
		t.Fatalf("keys should go to the tab again: %+v", k)
	}
}

func TestPasteLeavesModesCleanly(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+b")
	h.update(tea.PasteMsg{Content: "pasted"})
	if p := h.srv.last(t, protocol.TypePaste); p.Text != "pasted" || p.Tab != "a" {
		t.Fatalf("a paste with the prefix pending goes to the tab: %+v", p)
	}
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "j" {
		t.Fatal("the prefix should be cancelled by the paste")
	}

	h.srv.take()
	h.press("ctrl+b", "2", "ctrl+b", "x")
	h.update(tea.PasteMsg{Content: "dropped"})
	if strings.Contains(h.plain(), "Close claude?") {
		t.Fatal("the question should be gone after a paste")
	}
	h.press("y")
	h.srv.none(t, protocol.TypeClose)
}

// A new window opens on the session waiting longest on A, not the first.
func TestNewWindowOpensOnTheTabThatNeedsYou(t *testing.T) {
	h := startWith(t, Options{Settings: testSettings(t), NeedsYou: "c"}, 120, 30, threeTabs)
	if h.m.focused != "c" || h.m.mode != modeTab {
		t.Fatalf("on %q in mode %v, want c", h.m.focused, h.m.mode)
	}
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "c" {
		t.Fatalf("show %+v", s)
	}
}

// withAgentAttention is tabs as the server sends them: a tab with a look
// flag has the agent as one source of attention, which the window reads.
func withAgentAttention(tabs []protocol.TabInfo) []protocol.TabInfo {
	if tabs == nil {
		return nil
	}
	out := slices.Clone(tabs)
	for i := range out {
		out[i].Attention = slices.DeleteFunc(slices.Clone(out[i].Attention), func(a protocol.Attention) bool { return a.Source == "agent" })
		if out[i].Look != "" {
			out[i].Attention = append([]protocol.Attention{{Source: "agent", Text: out[i].Look}}, out[i].Attention...)
		}
	}
	return out
}

// With a column focused, keys don't reach the session, so a paste doesn't
// either.
func TestPasteWithAColumnFocusedGoesNowhere(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, threeTabs)
	for range 3 {
		h.press("ctrl+shift+h")
		if h.m.shell.focus == BlockTerminal {
			t.Fatal("focus didn't leave the terminal")
		}
		h.srv.take()
		h.update(tea.PasteMsg{Content: "pasted"})
		h.srv.none(t, protocol.TypePaste)
	}
}
