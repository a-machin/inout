package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// grabScreen is what a made-up Claude has said.
var grabScreen = []string{
	"⏺ The fix is on \x1b[1mfix/login-timeout\x1b[m, commit 4f1c09e.",
	"",
	"  It changes src/login/form.ts:88 and src/login/form.test.ts.",
	"",
	"  npm test -- src/login",
	"",
	"  https://example.com/recipes/12",
}

// showRows has tab id show rows, padded to its size.
func (h *harness) showRows(id string, rows ...string) {
	h.t.Helper()
	_, n := h.m.termArea()
	lines := map[int]string{}
	for y, row := range rows {
		lines[y] = row
	}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: id, Rows: n, Full: true, Lines: lines, Cursor: &protocol.Cursor{}})
}

// grabHarness is on tab b, a Claude, with letters on rows.
func grabHarness(t *testing.T, rows ...string) *harness {
	t.Helper()
	h := start(t, testSettings(t), 120, 30, lookTabs)
	h.press("ctrl+b", "2")
	h.showRows("b", rows...)
	h.press("ctrl+b", "h")
	h.srv.take()
	return h
}

// pasted is what was typed into tabs since the last take, as "tab: text".
func (h *harness) pasted() []string {
	var out []string
	for _, m := range h.srv.take() {
		switch m.Type {
		case protocol.TypePaste:
			out = append(out, m.Tab+": "+m.Text)
		case protocol.TypeKey:
			out = append(out, m.Tab+": a key")
		}
	}
	return out
}

func (h *harness) wantNothingTyped() {
	h.t.Helper()
	if got := h.pasted(); got != nil {
		h.t.Fatalf("%q reached a program", got)
	}
}

func TestGrabLook(t *testing.T) {
	h := grabHarness(t, grabScreen...)
	golden(t, h, "grab")
}

// The letter and what it takes are the same colour, and two on a row aren't.
func TestGrabColoursMatch(t *testing.T) {
	h := grabHarness(t, grabScreen...)
	buf := screenOfView(h)
	x, y := at(t, h, "https://example.com")
	link := buf.CellAt(x, y).Style.Bg
	if link == nil || sameColour(link, h.m.theme.NeedsYou) {
		t.Fatalf("the link is on %v", link)
	}
	wantCell(t, buf, "the link's letter", 0, y, nil, link)
	wantCell(t, buf, "the end of the link", x+len("https://example.com/recipes/12")-1, y, nil, link)
	if after := buf.CellAt(x+len("https://example.com/recipes/12"), y); after != nil && sameColour(after.Style.Bg, link) {
		t.Error("the colour goes on past the link")
	}

	branch, y := at(t, h, "fix/login-timeout")
	commit, _ := at(t, h, "4f1c09e")
	one, two := buf.CellAt(branch, y).Style.Bg, buf.CellAt(commit, y).Style.Bg
	if one == nil || two == nil || sameColour(one, two) {
		t.Fatalf("the branch is on %v and the commit on %v", one, two)
	}
	wantCell(t, buf, "the branch's letter", 0, y, nil, one)
	wantCell(t, buf, "the commit's letter", 1, y, nil, two)
}

func TestGrabColoursStayAwayFromPurple(t *testing.T) {
	for name, th := range map[string]theme.Theme{"dark": theme.Default(), "light": theme.Light()} {
		cs := grabColours(th)
		if len(cs) < 2 {
			t.Errorf("%s has %d colours, so two on a row look alike", name, len(cs))
		}
		for _, c := range cs {
			if colourGap(c, th.NeedsYou) < 60 {
				t.Errorf("%s: %v is close to purple", name, c)
			}
		}
	}
}

func TestALetterCopies(t *testing.T) {
	for letter, want := range map[string]string{
		"a": "https://example.com/recipes/12", "s": "npm test -- src/login", "d": "src/login/form.ts:88",
		"f": "src/login/form.test.ts", "g": "fix/login-timeout", "h": "4f1c09e",
	} {
		h := grabHarness(t, grabScreen...)
		h.press(letter)
		h.wantCopied(want)
		h.wantNothingTyped()
		if h.m.mode != modeTab || h.m.grab != nil {
			t.Errorf("%s left the letters up", letter)
		}
		if p := h.plain(); !strings.Contains(p, "Copied "+want) {
			t.Errorf("the bar doesn't say what was copied:\n%s", p)
		}
	}
}

func TestACapitalTypesIntoTheSession(t *testing.T) {
	for _, press := range []string{"D", "shift+d"} {
		h := grabHarness(t, grabScreen...)
		h.press(press)
		if got := h.pasted(); len(got) != 1 || got[0] != "b: src/login/form.ts:88" {
			t.Fatalf("%s typed %q", press, got)
		}
		h.wantCopied()
		h.press("x")
		if got := h.pasted(); len(got) != 1 || got[0] != "b: a key" {
			t.Fatalf("after %s, x typed %q", press, got)
		}
	}
}

func TestGrabKeysStayOutOfTheProgram(t *testing.T) {
	h := grabHarness(t, grabScreen...)
	h.press("z", "1", "enter", "up", "ctrl+a", "Z")
	if h.m.mode != modeGrab {
		t.Fatal("a key with nothing to take ended it")
	}
	if !strings.Contains(h.plain(), "Nothing has the letter z") {
		t.Errorf("Z says nothing:\n%s", h.plain())
	}
	h.wantNothingTyped()
	h.press("esc")
	h.wantNothingTyped()
	h.wantCopied()
	if h.m.mode != modeTab {
		t.Fatal("esc didn't leave")
	}
	h.press("a")
	if got := h.pasted(); len(got) != 1 {
		t.Fatalf("after esc a typed %q", got)
	}
}

// The prefix starts a shortcut, so the key after it takes nothing.
func TestThePrefixWhileTheLettersAreUp(t *testing.T) {
	h := grabHarness(t, grabScreen...)
	h.press("ctrl+b", "h")
	h.wantCopied()
	if h.m.mode != modeGrab {
		t.Fatal("prefix h again didn't put them up again")
	}
	h.press("q")
	if h.m.mode != modeTab {
		t.Fatal("q didn't leave")
	}
}

func TestNothingToGrab(t *testing.T) {
	h := grabHarness(t, "⏺ All done.")
	if h.m.mode != modeTab || !strings.Contains(h.plain(), nothingToGrab) {
		t.Fatalf("mode %v:\n%s", h.m.mode, h.plain())
	}
}

func TestMoreThingsThanLetters(t *testing.T) {
	var rows []string
	for i := range 27 {
		rows = append(rows, fmt.Sprintf("  src/recipe%d.go", i))
	}
	h := grabHarness(t, rows...)
	if n := len(h.m.grab.rows); n < 27 {
		t.Fatalf("only %d rows show", n)
	}
	if !strings.Contains(h.plain(), "Copy by letter · 25 of 27, the lowest") {
		t.Errorf("the bar doesn't say so:\n%s", h.plain())
	}
	h.press("m") // the last letter, two rows from the top
	h.wantCopied("src/recipe2.go")
}

func TestTheSameTextHasOneLetter(t *testing.T) {
	h := grabHarness(t, "  src/a.go", "  src/b.go", "  src/a.go")
	if len(h.m.grab.texts) != 2 || h.m.grab.marks[0][0].letter != "a" || h.m.grab.marks[2][0].letter != "a" {
		t.Fatalf("letters %v on %v", h.m.grab.texts, h.m.grab.marks)
	}
}

func TestTheViewIsFrozenMeanwhile(t *testing.T) {
	h := grabHarness(t, grabScreen...)
	h.showRows("b", "  src/other.go")
	if p := h.plain(); strings.Contains(p, "other.go") || !strings.Contains(p, "fix/login-timeout") {
		t.Fatalf("the rows changed under the letters:\n%s", p)
	}
	h.press("a")
	h.wantCopied("https://example.com/recipes/12")
	if !strings.Contains(h.plain(), "other.go") {
		t.Error("the live screen didn't come back")
	}
}

// The session ending under the letters doesn't send the next one to another.
func TestTheSessionEndsUnderTheLetters(t *testing.T) {
	h := grabHarness(t, grabScreen...)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withoutTab(lookTabs, "b")})
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Focused: "a", Rows: 27, Full: true})
	if h.m.grab != nil {
		t.Fatal("the letters are still up")
	}
	h.srv.take()
	h.press("A")
	h.wantNothingTyped()
}

// Nor does a letter after the window changes size, or over a plugin's float.
func TestAResizeUnderTheLetters(t *testing.T) {
	h := grabHarness(t, grabScreen...)
	h.resize(110, 28)
	if h.m.grab != nil {
		t.Fatal("the letters are still up")
	}
	h.press("d")
	h.wantNothingTyped()
}

// The server coming back takes the letters away with the session still there.
// What's pressed next isn't sent to it after a pause, as typing would be.
func TestAReconnectUnderTheLetters(t *testing.T) {
	h := grabHarness(t, grabScreen...)
	h.update(reconnectedMsg{srv: h.srv})
	if h.m.grab != nil {
		t.Fatal("the letters are still up")
	}
	if h.m.stoppedAt.IsZero() || h.m.stopped.tab != "" {
		t.Fatalf("a letter would go to %q", h.m.stopped.tab)
	}
	h.press("d")
	h.wantNothingTyped()
}

func TestAPluginsFloatWaitsForTheLetters(t *testing.T) {
	h := grabHarness(t, grabScreen...)
	if !h.m.pluginFloatWaits(protocol.Message{Type: protocol.TypePanel, Name: "recipes"}) {
		t.Fatal("it would open under the next letter")
	}
}

func withoutTab(tabs []protocol.TabInfo, id string) []protocol.TabInfo {
	var out []protocol.TabInfo
	for _, t := range tabs {
		if t.ID != id {
			out = append(out, t)
		}
	}
	return out
}

func TestAClickPutsTheLettersAway(t *testing.T) {
	h := grabHarness(t, grabScreen...)
	h.update(click(20, 5))
	if h.m.mode != modeTab || h.m.grab != nil {
		t.Fatal("still up after a click")
	}
	h.wantNothingTyped()
	h.wantCopied()
}

// The second press of a double click isn't for what was under the letters: on
// another session's row it would go there, as a later click does.
func TestADoubleClickOnlyPutsTheLettersAway(t *testing.T) {
	h := start(t, testSettings(t), 200, 50, lookTabs)
	h.press("ctrl+b", "2")
	h.showRows("b", grabScreen...)
	pass := slowClock(h)
	h.press("ctrl+b", "h")
	if h.m.mode != modeGrab {
		t.Fatal("no letters")
	}
	h.srv.take()
	x, y := wordCell(t, h, "zsh")
	h.clicked(x, y)
	pass(doubleClick - time.Millisecond)
	h.clickedAgain(x, y)
	if h.m.mode != modeTab || h.m.grab != nil {
		t.Fatal("still up after a double click")
	}
	if got := h.m.termID(); got != "b" {
		t.Fatalf("a double click went to tab %q", got)
	}
	h.wantNothingTyped()
	h.wantCopied()
	pass(time.Second)
	h.clickedAgain(x, y)
	if got := h.m.termID(); got != "a" {
		t.Fatalf("a click later is on tab %q, want a", got)
	}
}

func TestAPasteGoesNowhereMeanwhile(t *testing.T) {
	h := grabHarness(t, grabScreen...)
	h.update(tea.PasteMsg{Content: "some text"})
	h.wantNothingTyped()
	if h.m.mode != modeGrab {
		t.Fatal("a paste ended it")
	}
}

// Scrolled back, the letters are for the rows the user is reading, and copying
// leaves them there.
func TestGrabbingScrolledBack(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	rows := screenRows("nothing here")
	rows[36].Text = "changed src/login/form.go"
	h.fill(rows, protocol.Cursor{})
	h.m.scrollBy(10)
	h.pump()
	top := h.m.viewTop()
	h.copyKeys("ctrl+b", "h", "a")
	h.wantCopied("src/login/form.go")
	if !h.m.scrolledBack() || h.m.viewTop() != top {
		t.Fatalf("the view moved from %d to %d", top, h.m.viewTop())
	}
	h.copyKeys("ctrl+b", "h", "A")
	if h.m.scrolledBack() {
		t.Error("typing it in left the view scrolled back")
	}
}

// What pressing prefix h costs, on a screen with something on every row.
func BenchmarkGrab(b *testing.B) {
	m := fullWindow(b)
	_, rows := m.termArea()
	lines := map[int]string{}
	for y := range rows {
		lines[y] = fmt.Sprintf("  \x1b[1mfix/photos-%d\x1b[m is commit 4f1c09e and changes src/recipe%d.go:88, see https://example.com/recipes/%d", y, y, y)
	}
	m.Update(serverMsg{gen: m.gen, msg: protocol.Message{Type: protocol.TypeScreen, Tab: m.termID(), Rows: rows, Full: true,
		Lines: lines, Cursor: &protocol.Cursor{}}})
	b.ReportAllocs()
	for b.Loop() {
		m.startGrab()
		if m.grab == nil {
			b.Fatal("no letters")
		}
		m.leaveGrab()
	}
}

// When the bar says already what took the letters away, it goes on saying it.
func TestTheLettersGoWithAReason(t *testing.T) {
	h := grabHarness(t, grabScreen...)
	h.m.leaveGrab()
	h.m.stopTyping("The window went to Login page")
	h.m.stopped.tab = h.m.focused
	h.m.grabGone(reconnectedMsg{})
	if h.m.stopped.tab != "" || !strings.Contains(h.m.notice, "Login page") {
		t.Fatalf("held for %q, and the bar says %q", h.m.stopped.tab, h.m.notice)
	}
}
