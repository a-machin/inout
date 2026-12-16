package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// shellOf is a floating shell named name, owned by owner, the order'th tab.
func shellOf(id, owner, name string, order int) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: name, Kind: "shell", Cwd: "/home/me/one", FloatOf: owner, Order: order}
}

// spaceOpen is the floating space when it's the open float, else nil.
func spaceOpen(h *harness) *floatSpace { return h.m.openFloatSpace() }

// wantSpace checks the floating space is open on tab, "" for it waiting.
func wantSpace(t *testing.T, h *harness, when, tab string) {
	t.Helper()
	f := spaceOpen(h)
	if f == nil {
		t.Fatalf("%s: %v is open, want the floating space", when, h.m.OpenFloatNow())
	}
	if f.Tab() != tab {
		t.Fatalf("%s: the space shows %q, want %q", when, f.Tab(), tab)
	}
}

// newsIn is the new messages in sent.
func newsIn(sent []protocol.Message) []protocol.Message {
	return slices.DeleteFunc(slices.Clone(sent), func(m protocol.Message) bool { return m.Type != protocol.TypeNew })
}

// space opens the floating space, or puts it away, as the palette does.
func (h *harness) space() {
	h.t.Helper()
	h.m.toggleFloatSpace()
	h.update(harnessSlowMsg{}) // what every message is followed by
}

// toggled opens the floating space on the shells the server has.
func toggled(t *testing.T, h *harness, shells ...protocol.TabInfo) *floatSpace {
	t.Helper()
	bring(h, shells...)
	h.space()
	if spaceOpen(h) == nil {
		t.Fatalf("%v is open, want the floating space", h.m.OpenFloatNow())
	}
	return spaceOpen(h)
}

func TestFloatSpaceOwnedByTopHarness(t *testing.T) {
	h := listWindow(t, "a1")
	h.space()
	news := newsIn(h.srv.take())
	if len(news) != 1 || news[0].Kind != "shell" || news[0].FloatOf != "h" || news[0].Tab != "a1" || news[0].Another {
		t.Fatalf(`it sent %+v, want one new shell of h, from a1`, news)
	}
	// It's up at once, saying so, and shows the shell once it's there.
	wantSpace(t, h, "before it comes", "")
	if !strings.Contains(h.plain(), shellStarting) {
		t.Fatalf("no line while the shell starts:\n%s", h.plain())
	}
	bring(h, shellOf("s1", "h", "zsh", 20))
	wantSpace(t, h, "once it comes", "s1")
	wantShows(t, h, "once it comes", "a1+s1:s1")
}

// A plugin's space of the harness isn't a shell, and the server would give
// that one back for a plain ask.
func TestFloatSpaceAsksForAnotherBesideAPluginSpace(t *testing.T) {
	h := listWindow(t, "a1")
	bring(h, notesOf("n1", "h", 20))
	h.space()
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "h" || !n.Another {
		t.Fatalf("sent %+v, want another of h", n)
	}
}

// noTop is listTabs without the main harness.
func noTop() []protocol.TabInfo { return listTabs[1:] }

// listNoTop sends noTop and extra as the server's list for project pa.
func listNoTop(h *harness, extra ...protocol.TabInfo) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(slices.Clone(noTop()), extra...), Projects: listProjects, Project: "pa"})
}

func TestFloatSpaceNoHarnessYet(t *testing.T) {
	h := listWindow(t, "a1")
	listNoTop(h)
	h.srv.take()
	h.space()
	ask := h.srv.last(t, protocol.TypeHarness)
	if ask.Project != "" || ask.ID == "" {
		t.Fatalf("asked for %+v, want the main harness", ask)
	}
	h.srv.none(t, protocol.TypeNew)
	wantSpace(t, h, "while the harness is made", "")
	h.press("l")
	h.srv.none(t, protocol.TypeKey)
	h.srv.take()

	bring(h) // the list with the harness comes before the answer
	h.srv.none(t, protocol.TypeNew)
	answerHarness(h, ask, "h")
	sent := h.srv.take()
	if news := newsIn(sent); len(news) != 1 || news[0].FloatOf != "h" || news[0].Kind != "shell" || news[0].Tab != "a1" {
		t.Fatalf("at the harness sent %+v, want one shell of h", news)
	}
	// The server counts the harness as shown from its answer.
	if got := showsIn(sent); !slices.Equal(got, []string{"a1:a1"}) {
		t.Fatalf("shows %q, want a1 alone", got)
	}
	wantSpace(t, h, "at the harness", "")
	bring(h, shellOf("s1", "h", "zsh", 20))
	wantSpace(t, h, "once the shell comes", "s1")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"s1"}) {
		t.Fatalf("the key went to %q, want s1", got)
	}
}

// Closed before the harness comes, no shell is asked for and nothing opens.
func TestFloatSpaceClosedBeforeTheHarness(t *testing.T) {
	h := listWindow(t, "a1")
	listNoTop(h)
	h.srv.take()
	h.space()
	ask := h.srv.last(t, protocol.TypeHarness)
	h.space()
	bring(h)
	answerHarness(h, ask, "h")
	h.srv.none(t, protocol.TypeNew)
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%v is open", f)
	}
}

// A harness the server can't make closes it, and says why.
func TestFloatSpaceHarnessRefused(t *testing.T) {
	h := listWindow(t, "a1")
	listNoTop(h)
	h.srv.take()
	h.space()
	ask := h.srv.last(t, protocol.TypeHarness)
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "the harness couldn't be opened"})
	if f := h.m.OpenFloatNow(); f != nil || h.m.notice != "the harness couldn't be opened. "+typeAgain {
		t.Fatalf("%v is open, notice %q", f, h.m.notice)
	}
}

func TestFloatSpaceSameAcrossProjects(t *testing.T) {
	h := listWindow(t, "a1")
	s1, s2 := shellOf("s1", "h", "zsh", 20), shellOf("s2", "h", "go", 21)
	toggled(t, h, s1, s2)
	wantSpace(t, h, "the first time", "s1")
	h.press("ctrl+shift+n")
	h.space()
	moveTo(h, "pb", s1, s2)
	land(h, "b1")
	h.srv.take()
	h.space()
	wantSpace(t, h, "in pb", "s2")
	sent := h.srv.take()
	if got := showsIn(sent); !slices.Equal(got, []string{"b1+s2:s2"}) || len(newsIn(sent)) != 0 {
		t.Fatalf("sent %+v, want s2 shown over b1 and nothing asked for", sent)
	}
	// Going to another tab closes it.
	h.press("ctrl+b", "1")
	if h.m.OpenFloatNow() != nil || h.m.focused == "b1" {
		t.Fatalf("on %q with %v open", h.m.focused, h.m.OpenFloatNow())
	}
	h.space()
	wantSpace(t, h, "from there", "s2")
}

// Shells and pins opened over ordinary tabs are in it, oldest first, and a
// plugin's spaces aren't.
func TestFloatSpaceShowsOldShells(t *testing.T) {
	h := listWindow(t, "a1")
	pin := shellOf("p1", "b1", "panic: oops", 22)
	pin.Pin, pin.Kind = "pin1", "command"
	toggled(t, h, shellOf("s2", "h", "zsh", 23), notesOf("n1", "a1", 19), pin, shellOf("s1", "l1", "go", 20))
	var ids []string
	for _, tab := range h.m.FloatingSpaceTabs() {
		ids = append(ids, tab.ID)
	}
	if !slices.Equal(ids, []string{"s1", "p1", "s2"}) {
		t.Fatalf("the space's tabs are %q", ids)
	}
	term := termRect(h)
	row := strings.Split(h.plain(), "\n")[term.Y+1]
	one, two, three := strings.Index(row, "⌗ 1 go"), strings.Index(row, "📌 2 panic: oops"), strings.Index(row, "⌗ 3 zsh")
	if one < 0 || two < one || three < two || strings.Contains(row, "Notes") {
		t.Fatalf("the space's row is %q", row)
	}
	wantSpace(t, h, "opening it", "s1")
}

func TestFloatSpaceExcludesPluginSpaces(t *testing.T) {
	h := listWindow(t, "a1")
	bring(h, notesOf("n1", "h", 20))
	if tabs := h.m.FloatingSpaceTabs(); len(tabs) != 0 {
		t.Fatalf("the space's tabs are %+v, want none", tabs)
	}
}

func TestFloatSpaceRectIsTerm(t *testing.T) {
	h := listWindow(t, "a1")
	f := toggled(t, h, shellOf("s1", "h", "zsh", 20))
	term := termRect(h)
	if r := h.m.slotRect(f); r != term {
		t.Fatalf("it's at %+v, want the terminal area %+v", r, term)
	}
	if f.Dims() || f.Name() != "floating-space" {
		t.Fatalf("dims %v, named %q", f.Dims(), f.Name())
	}
	// One tab: the title names it and there is no row under it.
	if show, _ := h.m.shown(); show[1].Cols != term.W-2 || show[1].Rows != term.H-2 {
		t.Fatalf("shown %+v, want all of the box's inside", show)
	}
	h.server(screenOf("s1", term.H-2, map[int]string{0: "shell first"}))
	rows := strings.Split(h.plain(), "\n")
	top := ansi.Cut(rows[term.Y], term.X, term.X+term.W)
	if !strings.HasPrefix(top, "╭ Floating space · zsh ─") || !strings.HasSuffix(top, `─ ^\ hide ╮`) {
		t.Fatalf("top border %q", top)
	}
	if row := ansi.Cut(rows[term.Y+1], term.X+1, term.X+12); row != "shell first" {
		t.Fatalf("under the title is %q", row)
	}
	// A second brings the row, which takes one from the terminal.
	bring(h, shellOf("s1", "h", "zsh", 20), shellOf("s2", "h", "go", 21))
	if show, _ := h.m.shown(); show[1].Tab != "s1" || show[1].Rows != term.H-3 {
		t.Fatalf("shown %+v, want s1 a row shorter", show)
	}
	if s := h.srv.last(t, protocol.TypeShow); s.Shown[1].Rows != term.H-3 {
		t.Fatalf("the server was told %+v", s)
	}
}

func TestFloatSpaceEscToShell(t *testing.T) {
	h := listWindow(t, "a1")
	toggled(t, h, shellOf("s1", "h", "zsh", 20))
	h.srv.take()
	h.press("esc", "esc", "ctrl+shift+h", "ctrl+shift+j", "ctrl+shift+k", "ctrl+shift+l", "x")
	if got := keysTo(h.srv.take()); !slices.Equal(got, slices.Repeat([]string{"s1"}, 7)) {
		t.Fatalf("the keys went to %q, want all seven to s1", got)
	}
	wantSpace(t, h, "after esc", "s1")
}

// The prefix then \ hides it, and so does a click outside; its shells run on.
func TestFloatSpaceHides(t *testing.T) {
	for name, hide := range map[string]func(*harness){
		"prefix":        func(h *harness) { h.press("ctrl+b", `\`) },
		"click outside": func(h *harness) { h.clicked(10, 20) },
	} {
		h := listWindow(t, "a1")
		toggled(t, h, shellOf("s1", "h", "zsh", 20))
		h.srv.take()
		hide(h)
		if f := h.m.OpenFloatNow(); f != nil {
			t.Fatalf("%s: %v is open", name, f)
		}
		h.srv.none(t, protocol.TypeClose)
	}
}

// The session under it ending leaves it up, with its keys.
func TestFloatSpaceStaysWhenTheSessionUnderItEnds(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := shellOf("s1", "h", "zsh", 20)
	toggled(t, h, s1)
	without(h, "a1", s1)
	wantSpace(t, h, "a1 ended", "s1")
	wantKeyTo(t, h, "a1 ended", "s1")
	// A shell that session owned goes with it, and the next shows.
	h = listWindow(t, "a1")
	toggled(t, h, shellOf("old", "a1", "zsh", 19), s1)
	wantSpace(t, h, "before", "old")
	without(h, "a1", s1)
	wantSpace(t, h, "a1 ended with its shell", "s1")
}

// endShell is what the server does as the shell the window is focused on
// ends: the list without it, then focus on the tab under it, base, and
// nothing more when base is "".
func endShell(h *harness, base string, left ...protocol.TabInfo) {
	h.t.Helper()
	bring(h, left...)
	if base != "" {
		h.server(protocol.Message{Type: protocol.TypeScreen, Tab: base, Focused: base})
	}
}

// A shell ending leaves the window on the tab under it and in its project.
func TestFloatSpaceShellEndingLeavesTheWindow(t *testing.T) {
	s1, s2 := shellOf("s1", "h", "zsh", 20), shellOf("s2", "h", "go", 21)
	// The only one: the space closes, on the session under it.
	h := listWindow(t, "a1")
	toggled(t, h, s1)
	h.srv.take()
	endShell(h, "a1")
	if h.m.OpenFloatNow() != nil || h.m.focused != "a1" || h.m.project != "pa" {
		t.Fatalf("%v open, on %q in %q; want a1 alone", h.m.OpenFloatNow(), h.m.focused, h.m.project)
	}
	wantShows(t, h, "the only one ended", "a1:a1")
	wantKeyTo(t, h, "the only one ended", "a1")

	// One of two: the next shows, and stays.
	h = listWindow(t, "a1")
	toggled(t, h, s1, s2)
	h.srv.take()
	endShell(h, "a1", s2)
	wantSpace(t, h, "one of two ended", "s2")
	if h.m.focused != "a1" || h.m.project != "pa" || h.m.awaiting {
		t.Fatalf("on %q in %q, waiting %v", h.m.focused, h.m.project, h.m.awaiting)
	}
	wantShows(t, h, "one of two ended", "a1+s2:s2")
	wantKeyTo(t, h, "one of two ended", "s2")

	// The server taking the window to the main harness straight after, as
	// inout goto does, is obeyed.
	moveTo(h, "", s2)
	land(h, "h")
	if h.m.project != "" || h.m.focused != "h" {
		t.Fatalf("on %q in %q after going to the harness", h.m.focused, h.m.project)
	}
}

// Shells and pins of sessions in other projects never take the window there:
// not by opening, next and previous, closing or ending.
func TestFloatSpaceOthersTabsKeepTheProject(t *testing.T) {
	h := listWindow(t, "a1")
	s1, old := shellOf("s1", "h", "zsh", 20), shellOf("old", "b1", "zsh", 21)
	pin := shellOf("p1", "b2", "a pin", 22)
	pin.Pin, pin.Kind = "pin1", "command"
	in := func(when, tab string) {
		t.Helper()
		wantSpace(t, h, when, tab)
		if h.m.focused != "a1" || h.m.project != "pa" || h.m.showMoved || h.m.awaiting {
			t.Fatalf("%s: on %q in %q, show moves to %q (%v), waiting %v; want a1 in pa", when, h.m.focused, h.m.project, h.m.showTo, h.m.showMoved, h.m.awaiting)
		}
	}
	toggled(t, h, s1, old, pin)
	in("opened", "s1")
	h.press("ctrl+shift+n")
	in("next, a shell of b1's", "old")
	h.press("ctrl+shift+n")
	in("next, a pin of b2's", "p1")
	h.press("ctrl+b", "x")
	in("the pin closed", "old")
	bring(h, s1, old)
	in("the pin gone", "old")
	endShell(h, "a1", s1)
	in("b1's shell ended", "s1")

	// The server going to another project while one of its shells shows is
	// the window moving: the window waits to hear which tab, and goes.
	bring(h, s1, old)
	h.press("ctrl+shift+n")
	moveTo(h, "pb", s1, old)
	if !h.m.awaiting {
		t.Fatal("the window took going to pb for its shell's doing")
	}
	land(h, "b3")
	if h.m.focused != "b3" || h.m.project != "pb" || h.m.OpenFloatNow() != nil {
		t.Fatalf("on %q in %q with %v open, want b3", h.m.focused, h.m.project, h.m.OpenFloatNow())
	}
}

// The tab under the space moving project takes the window along, with the
// space still up.
func TestFloatSpaceStaysWhenTheTabUnderItMoves(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := shellOf("s1", "h", "zsh", 20)
	toggled(t, h, s1)
	tabs := append(slices.Clone(listTabs), s1)
	for i := range tabs {
		if tabs[i].ID == "a1" {
			tabs[i].ProjectID = "pb"
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pb"})
	wantSpace(t, h, "a1 moved", "s1")
	if h.m.awaiting || h.m.focused != "a1" || h.m.project != "pb" {
		t.Fatalf("on %q in %q, waiting %v; want a1 in pb", h.m.focused, h.m.project, h.m.awaiting)
	}
	wantKeyTo(t, h, "a1 moved", "s1")
}

// Opening a pin opens the space on it, and it keeps its own tab as owner.
func TestFloatSpaceOpensAPin(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := shellOf("s1", "h", "zsh", 20)
	bring(h, s1)
	h.srv.take()
	h.m.openPin("pin1")
	news := newsIn(h.srv.take())
	if len(news) != 1 || news[0].FloatOf != "a1" || news[0].Pin != "pin1" {
		t.Fatalf("sent %+v, want a1's pin", news)
	}
	wantSpace(t, h, "before it comes", "")
	pin := shellOf("p1", "a1", "panic: oops", 21)
	pin.Pin, pin.Kind = "pin1", "command"
	bring(h, s1, pin)
	wantSpace(t, h, "once it comes", "p1")
	if !strings.Contains(h.plain(), "Floating space · panic: oops") {
		t.Fatalf("the title doesn't name the pin:\n%s", h.plain())
	}
	// Open already: it shows, with nothing asked for.
	h.press("ctrl+shift+n")
	wantSpace(t, h, "next", "s1")
	h.srv.take()
	h.m.openPin("pin1")
	wantSpace(t, h, "again", "p1")
	h.srv.none(t, protocol.TypeNew)
}

// A refused pin with a shell there shows the shell, and what was typed for
// the pin isn't sent to it.
func TestFloatSpacePinRefusedShowsTheShell(t *testing.T) {
	h := listWindow(t, "a1")
	bring(h, shellOf("s1", "h", "zsh", 20))
	h.m.openPin("pin1")
	ask := h.srv.last(t, protocol.TypeNew)
	h.press("q")
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "that pin has gone"})
	wantSpace(t, h, "refused", "s1")
	h.srv.none(t, protocol.TypeKey)
}

// A long row of names scrolls so the one showing is always on it, and a
// click lands on the name drawn there.
func TestFloatSpaceLongRow(t *testing.T) {
	h := listWindow(t, "a1")
	var shells []protocol.TabInfo
	for i := range 12 {
		shells = append(shells, shellOf("s"+string(rune('a'+i)), "h", "a shell with a long name", 20+i))
	}
	toggled(t, h, shells...)
	h.press("ctrl+shift+p")
	wantSpace(t, h, "the last", "sl")
	term := termRect(h)
	row := ansi.Cut(strings.Split(h.plain(), "\n")[term.Y+1], term.X, term.X+term.W)
	at := strings.Index(row, "⌗ 11 ")
	if !strings.Contains(row, "⌗ 12 a shell with a long name") || at < 0 {
		t.Fatalf("row %q", row)
	}
	h.clicked(term.X+ansi.StringWidth(row[:at])+1, term.Y+1)
	wantSpace(t, h, "a click on 11", "sk")
}

// The space's shells are still there after a reconnect, and one asked for
// from the old server is forgotten.
func TestFloatSpaceOverAReconnect(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := shellOf("s1", "h", "zsh", 20)
	toggled(t, h, s1)
	h.press("ctrl+t")
	h.update(reconnectedMsg{h.srv})
	bring(h, s1)
	wantSpace(t, h, "reconnected", "s1")
	bring(h) // s1 ends: nothing else is on its way
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%v is open with nothing in it", f)
	}
}

// With no session open the space still opens.
func TestFloatSpaceWithNothingOpen(t *testing.T) {
	h := listWindow(t, "b1")
	s1 := shellOf("s1", "h", "zsh", 20)
	moveTo(h, "pc", s1)
	h.srv.take()
	h.space()
	wantSpace(t, h, "over nothing", "s1")
	wantShows(t, h, "over nothing", "-+s1:s1")
	h.press("ctrl+t")
	if n := h.srv.last(t, protocol.TypeNew); n.Tab != "" || n.FloatOf != "h" {
		t.Fatalf("sent %+v, want a shell from no tab", n)
	}
}

// shellScreen is what the golden's shell shows.
var shellScreen = []string{
	"~/code/decisions $ go test ./pane",
	"ok      github.com/AaronMachin/decisions/pane   0.412s",
	"~/code/decisions $ git status --short",
	" M pane/send.go",
	" M pane/send_test.go",
	"~/code/decisions $ ",
}

func TestFloatSpaceGolden(t *testing.T) {
	h := s01Window(t, "1a1")
	_, rows := h.m.tabArea()
	fillScreen(h, "1a1", rows, sessionScreen)
	s1, s2 := shellOf("s1", "h", "zsh", 90), shellOf("s2", "h", "lazygit", 91)
	s1.Cwd = "/home/me/code/decisions"
	tabs := append(slices.Clone(s01Tabs()), s1, s2)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: s01Projects(), Project: h.m.project})
	before := screenOfView(h).CellAt(5, 5).Style.Fg
	h.space()
	f := spaceOpen(h)
	fillScreen(h, "s1", f.Inner(h.m).H, shellScreen)
	golden(t, h, "float-space")
	buf := screenOfView(h)
	r := h.m.slotRect(f)
	wantCell(t, buf, "the space's corner", r.X, r.Y, focusBorder, nil)
	if !sameColour(before, buf.CellAt(5, 5).Style.Fg) {
		t.Error("column 1 is dimmed under the space")
	}
}

// The wheel and a selection in it are the shell's, as in the terminal.
func TestFloatSpaceMouseIsTheShells(t *testing.T) {
	h := listWindow(t, "a1")
	h.m.set.LineNumbers = "off"
	toggled(t, h, shellOf("s1", "h", "zsh", 20), shellOf("s2", "h", "go", 21))
	in := spaceOpen(h).Inner(h.m)
	msg := screenOf("s1", in.H, map[int]string{0: "pick me"})
	msg.WantsWheel = true
	h.server(msg)
	h.srv.take()
	h.update(tea.MouseWheelMsg{X: in.X + 2, Y: in.Y, Button: tea.MouseWheelUp})
	if w := h.srv.last(t, protocol.TypeWheel); w.Tab != "s1" || w.X != 2 || w.Y != 0 {
		t.Fatalf("wheel %+v, want s1's top row", w)
	}
	h.update(click(in.X, in.Y))
	h.update(drag(in.X+3, in.Y))
	h.update(release(in.X+3, in.Y))
	if len(h.copied) != 1 || h.copied[0] != "pick" {
		t.Fatalf("copied %q", h.copied)
	}
}

// A Claude that finishes in the shell A is looking at brings no toast, though
// the shell is the main harness's; one in a shell that's hidden does.
func TestFloatSpaceNoToastForTheShellShowing(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := shellOf("s1", "h", "zsh", 20)
	s1.State = "working"
	toggled(t, h, s1)
	done := s1
	done.State = "done"
	bring(h, done)
	if h.m.toast != nil {
		t.Fatalf("toast %+v for the shell showing", h.m.toast)
	}
	bring(h, s1)
	h.space()
	bring(h, done)
	if h.m.toast == nil {
		t.Fatal("no toast for a hidden shell")
	}
}

// In a project with nothing open, a shell ending keeps the window there.
func TestFloatSpaceShellEndingOverNothing(t *testing.T) {
	h := listWindow(t, "b1")
	s1 := shellOf("s1", "h", "zsh", 20)
	moveTo(h, "pc", s1)
	h.space()
	h.srv.take()
	endShell(h, "")
	h.srv.none(t, protocol.TypeProject)
	if h.m.OpenFloatNow() != nil || h.m.project != "pc" || !h.m.nothingOpen() || h.m.awaiting {
		t.Fatalf("%v open, in %q, waiting %v; want pc with nothing open", h.m.OpenFloatNow(), h.m.project, h.m.awaiting)
	}
}

// needsYou is shell t with a Claude in it waiting on A since since.
func needsYou(t protocol.TabInfo, since int64) protocol.TabInfo {
	t.State, t.NeedsYou, t.Since = "needs_you", "which branch?", since
	return t
}

// bringQuiet sends quietTabs and extra as the server's list: only extra can
// be waiting on A.
func bringQuiet(h *harness, extra ...protocol.TabInfo) {
	h.t.Helper()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(quietTabs(), extra...), Projects: listProjects, Project: h.m.project})
}

// ctrl+shift+g opens the space on a shell whose Claude waits on A, whoever
// owns the shell, and goes round from the one showing.
func TestFloatSpaceGoToAWaitingShell(t *testing.T) {
	h := listWindow(t, "a1")
	s1, s2, s3 := shellOf("s1", "h", "zsh", 20), shellOf("s2", "h", "claude", 21), shellOf("s3", "b1", "old", 22)
	bringQuiet(h, s1, needsYou(s2, 1), needsYou(s3, 2))
	h.m.toast = nil
	if got := h.m.waitingOrder(); !slices.Equal(got, []string{"s2", "s3"}) {
		t.Fatalf("waiting %q, want s2 then s3", got)
	}
	h.srv.take()
	h.press("ctrl+shift+g")
	wantSpace(t, h, "from a1", "s2")
	h.srv.none(t, protocol.TypeHarness)
	if h.m.focused != "a1" {
		t.Fatalf("%q is under it, want a1", h.m.focused)
	}
	wantKeyTo(t, h, "from a1", "s2")
	h.press("ctrl+shift+g")
	wantSpace(t, h, "from s2", "s3")
	h.press("ctrl+shift+g")
	wantSpace(t, h, "round again", "s2")

	// With only the one showing waiting there's nowhere to go.
	bringQuiet(h, s1, needsYou(s2, 1), s3)
	h.press("ctrl+shift+g")
	wantSpace(t, h, "only s2 waits", "s2")

	// The tab under the space isn't where A is, so it can be gone to.
	tabs := append(waiting("a1"), s1, needsYou(s2, 9), s3)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects, Project: "pa"})
	h.m.toast = nil
	h.press("ctrl+shift+g")
	if h.m.OpenFloatNow() != nil || h.m.focused != "a1" {
		t.Fatalf("%v open over %q, want a1 alone", h.m.OpenFloatNow(), h.m.focused)
	}
}

// A plugin's space still stands for its tab.
func TestFloatSpaceWaitingPluginSpaceIsItsOwner(t *testing.T) {
	h := listWindow(t, "a1")
	bringQuiet(h, needsYou(notesOf("n1", "b1", 20), 1))
	if got := h.m.waitingOrder(); !slices.Equal(got, []string{"b1"}) {
		t.Fatalf("waiting %q, want b1", got)
	}
}

// A shell's toast names the shell, and ctrl+shift+g goes to it. Neither
// shows for the shell A is looking at.
func TestFloatSpaceToastIsAboutTheShell(t *testing.T) {
	h := listWindow(t, "a1")
	s1, s2 := shellOf("s1", "h", "zsh", 20), shellOf("s2", "h", "scratch claude", 21)
	bringQuiet(h, s1, s2)
	bringQuiet(h, s1, needsYou(s2, 1))
	if h.m.toast == nil || h.m.toast.tab != "s2" || h.m.shownToast() == nil {
		t.Fatalf("toast %+v, want one about s2 showing", h.m.toast)
	}
	if s := h.plain(); !strings.Contains(s, "● scratch claude · needs you") || !strings.Contains(s, "which branch?") {
		t.Fatalf("the toast doesn't name the shell:\n%s", s)
	}
	h.press("ctrl+shift+g")
	wantSpace(t, h, "from the toast", "s2")
	if h.m.toast != nil {
		t.Fatalf("toast %+v for the shell showing", h.m.toast)
	}

	// Going to it any other way takes its toast down too.
	bringQuiet(h, s1, s2)
	h.press("ctrl+shift+p")
	bringQuiet(h, s1, needsYou(s2, 2))
	if spaceShows(h) != "s1" || h.m.shownToast() == nil {
		t.Fatalf("on %q with toast %+v, want s1 and one about s2", spaceShows(h), h.m.toast)
	}
	h.press("ctrl+shift+n")
	if spaceShows(h) != "s2" || h.m.toast != nil {
		t.Fatalf("on %q with toast %+v, want s2 and none", spaceShows(h), h.m.toast)
	}
}

// A window too small for the space says so and stays where it is.
func TestFloatSpaceGoToAWaitingShellTooSmall(t *testing.T) {
	h := listWindow(t, "a1")
	bringQuiet(h, needsYou(shellOf("s1", "h", "zsh", 20), 1))
	h.m.toast = nil
	h.update(tea.WindowSizeMsg{Width: 20, Height: 5})
	h.m.goToNeedsYou()
	if h.m.OpenFloatNow() != nil || h.m.focused != "a1" || h.m.notice != "The window is too small for the floating space" {
		t.Fatalf("%v open over %q, notice %q", h.m.OpenFloatNow(), h.m.focused, h.m.notice)
	}
}

// A window opens on a waiting shell in the space, over the top level's first
// tab. The server names the shell's owner as what waits.
func TestStartsOnAWaitingShell(t *testing.T) {
	s1, s2 := shellOf("s1", "h", "zsh", 20), shellOf("s2", "h", "claude", 21)
	for _, c := range []struct {
		name, openOn string
		tabs         []protocol.TabInfo
		space, under string
	}{
		{"the shell waits longest", "", append(waiting("b3"), s1, needsYou(s2, 0)), "s2", "l1"},
		{"the server names its owner", "h", append(quietTabs(), s1, needsYou(s2, 1)), "s2", "l1"},
		{"another tab waits longer", "b3", append(waiting("b3"), s1, needsYou(s2, 9)), "", "b3"},
	} {
		h := newWindow(t, c.openOn)
		h.first(c.tabs)
		if got := spaceShows(h); got != c.space || h.m.focused != c.under {
			t.Errorf("%s: the space shows %q over %q, want %q over %q", c.name, got, h.m.focused, c.space, c.under)
		}
		h.srv.none(t, protocol.TypeHarness)
		h.srv.none(t, protocol.TypeNew)
		if c.space != "" {
			h.space()
			h.first(c.tabs)
			if f := h.m.OpenFloatNow(); f != nil {
				t.Errorf("%s: %v open at a later list", c.name, f)
			}
		}
	}

	// The harness itself waiting longest is the harness.
	tabs := append(waiting("h"), needsYou(s2, 5))
	h := newWindow(t, "h")
	h.first(tabs)
	wantHarness(t, h, "the harness waits longest", "global-float")

	// The size can come after the tabs.
	h = &harness{t: t, srv: newFake()}
	h.m = New(h.srv, Options{Settings: testSettings(t), Home: "/home/me", NeedsYou: "h"})
	h.first(append(quietTabs(), s1, needsYou(s2, 1)))
	if f := h.m.OpenFloatNow(); f != nil || h.m.notice != "" {
		t.Fatalf("%v open with no size, notice %q", f, h.m.notice)
	}
	h.update(tea.WindowSizeMsg{Width: 200, Height: 50})
	wantSpace(t, h, "once it has a size", "s2")
}

// A shell being closed stays in the server's list until its program exits.
// The space is done with it at once.
func TestFloatSpaceClosingShellIsLeftOut(t *testing.T) {
	h := listWindow(t, "a1")
	now := clocked(h)
	s1 := shellOf("s1", "h", "zsh", 20)
	toggled(t, h, s1)
	h.press("ctrl+b", "x")
	if f := h.m.OpenFloatNow(); f != nil {
		t.Fatalf("%v is open with its only shell closing", f)
	}
	h.srv.take()
	h.space()
	wantSpace(t, h, "straight away", "")
	if news := newsIn(h.srv.take()); len(news) != 1 || !news[0].Another {
		t.Fatalf("sent %+v, want another shell", news)
	}
	h.press("l")
	bring(h, s1) // still exiting
	wantSpace(t, h, "still exiting", "")
	h.srv.take()
	s2 := shellOf("s2", "h", "zsh", 21)
	bring(h, s1, s2)
	wantSpace(t, h, "the new one comes", "s2")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"s2"}) {
		t.Fatalf("the key went to %q, want s2", got)
	}
	if strings.Contains(h.plain(), "⌗ 2") {
		t.Fatalf("the row names the closing shell:\n%s", h.plain())
	}
	h.press("ctrl+shift+n")
	wantSpace(t, h, "next", "s2")
	if n := len(h.m.FloatingSpaceTabs()); n != 2 {
		t.Fatalf("FloatingSpaceTabs has %d, want both", n)
	}

	// One that won't close is back after a while.
	*now = now.Add(spaceClosingFor)
	h.press("ctrl+shift+n")
	wantSpace(t, h, "after 5 seconds", "s1")

	// Once it has left the list, nothing is remembered of it.
	h.press("ctrl+b", "x")
	bring(h, s2)
	wantSpace(t, h, "gone", "s2")
	if len(h.m.spaceClosing) != 0 {
		t.Fatalf("still remembers %v", h.m.spaceClosing)
	}
}

// Keys typed after ctrl+t are the new shell's, never the one that showed.
func TestFloatSpaceHoldsKeysForANewShell(t *testing.T) {
	h := listWindow(t, "a1")
	s1, s2, s3 := shellOf("s1", "h", "zsh", 20), shellOf("s2", "h", "zsh", 21), shellOf("s3", "h", "zsh", 22)
	toggled(t, h, s1, s2)
	h.press("ctrl+shift+n")
	h.press("ctrl+t", "l")
	wantSpace(t, h, "asked", "")
	if !strings.Contains(h.plain(), shellStarting) {
		t.Fatalf("no starting line:\n%s", h.plain())
	}
	h.srv.none(t, protocol.TypeKey)
	bring(h, s1, s2, s3)
	wantSpace(t, h, "it comes", "s3")
	if got := keysTo(h.srv.take()); !slices.Equal(got, []string{"s3"}) {
		t.Fatalf("the key went to %q, want s3", got)
	}

	// Refused: back to the one that showed, without what was typed.
	h.press("ctrl+shift+p") // s2
	h.press("ctrl+t", "q")
	ask := h.srv.last(t, protocol.TypeNew)
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "no"})
	wantSpace(t, h, "refused", "s2")
	h.srv.none(t, protocol.TypeKey)
	wantKeyTo(t, h, "refused, still typing", "")
	h.rests()
	wantKeyTo(t, h, "refused", "s2")

	// Hidden while it's made: the one that showed is the last one.
	h.press("ctrl+t")
	h.space()
	h.space()
	wantSpace(t, h, "hidden and back", "s2")

	// The one that showed ends while it's made, and the new one is refused.
	h.press("ctrl+t")
	ask = h.srv.last(t, protocol.TypeNew)
	bring(h, s1, s3)
	wantSpace(t, h, "s2 ended", "")
	h.server(protocol.Message{Type: protocol.TypeError, ID: ask.ID, Text: "no"})
	wantSpace(t, h, "s2 ended and refused", "s3")

	// A reconnect forgets the ask: back to the one that showed.
	h.press("ctrl+t", "z")
	h.update(reconnectedMsg{h.srv})
	wantSpace(t, h, "reconnected", "s3")
	bring(h, s1, s3)
	h.srv.none(t, protocol.TypeKey)
}

// A pin opened while a shell shows is the same.
func TestFloatSpaceHoldsKeysForAPin(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := shellOf("s1", "h", "zsh", 20)
	toggled(t, h, s1)
	h.m.openPin("pin1")
	h.press("q")
	wantSpace(t, h, "asked", "")
	h.srv.none(t, protocol.TypeKey)
	pin := shellOf("p1", "a1", "a pin", 21)
	pin.Pin = "pin1"
	bring(h, s1, pin)
	wantSpace(t, h, "it comes", "p1")
}

// A shell its Claude flagged is named by the toast and by NEEDS YOU, and
// ctrl+shift+g goes to it, not to the session that opened it.
func TestAFlaggedShellIsNamedItself(t *testing.T) {
	h := listWindow(t, "a1")
	s1 := shellOf("s1", "b1", "scratch claude", 20)
	bringQuiet(h, s1)
	lit := s1
	lit.Look, lit.LookAt = "Run it?", 1
	bringQuiet(h, lit)
	if h.m.toast == nil || h.m.toast.tab != "s1" || h.m.shownToast() == nil {
		t.Fatalf("toast %+v, want one about s1 showing", h.m.toast)
	}
	if s := h.plain(); !strings.Contains(s, "scratch claude") || !strings.Contains(s, "Run it?") {
		t.Fatalf("the toast doesn't name the shell:\n%s", s)
	}
	w := h.m.waitingSessions()
	if len(w) != 1 || w[0].tab.ID != "s1" || w[0].glyph != "✦" || !strings.HasPrefix(h.m.waitingText(w[0].tab, 40), "scratch claude ·") {
		t.Fatalf("NEEDS YOU lists %+v, want the shell alone, flagged", w)
	}
	h.m.toast = nil
	h.press("ctrl+shift+g")
	wantSpace(t, h, "from a1", "s1")
}

// The line a scratch shell's Claude flagged it with shows while A looks at
// that shell, whether A was there already or has just opened it. One for a
// shell that isn't showing draws nothing.
func TestAShellsLineShowsOverIt(t *testing.T) {
	h := listWindow(t, "a1")
	s1, s2 := shellOf("s1", "h", "zsh", 20), shellOf("s2", "b1", "scratch claude", 21)
	note := func(tab, line string) {
		h.server(protocol.Message{Type: protocol.TypeNote, Tab: tab, Text: line})
	}
	bringQuiet(h, s1, s2)
	note("s2", "Too early")
	if strings.Contains(h.plain(), "Too early") {
		t.Fatal("a note for a shell shows with no shell open")
	}

	// Opening a flagged one: the server answers the show with its line.
	lit := s2
	lit.Look, lit.LookAt = "Run it?", 1
	bringQuiet(h, s1, lit)
	h.m.toast = nil
	h.press("ctrl+shift+g")
	wantSpace(t, h, "from a1", "s2")
	bringQuiet(h, s1, s2)
	note("s2", "Run it?")
	if p := h.plain(); !strings.Contains(p, "Run it?") || !strings.Contains(p, "✦ scratch claude · flagged") {
		t.Fatalf("the line doesn't show over the shell opened:\n%s", p)
	}

	// Already there.
	note("s2", "And this?")
	if !strings.Contains(h.plain(), "And this?") {
		t.Fatalf("the line doesn't show over the shell A is in:\n%s", h.plain())
	}
	// Another shell's doesn't, and the tab's under it does, as it did.
	note("s1", "Elsewhere")
	if strings.Contains(h.plain(), "Elsewhere") {
		t.Fatal("a hidden shell's line shows over another shell")
	}
	note("a1", "Under it")
	if !strings.Contains(h.plain(), "Under it") {
		t.Fatal("the line of the tab under the shell doesn't show")
	}
}

// ownShell is a shell named name that belongs to a float: project's, or "" for
// a global one.
func ownShell(id, project, name string, order int) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: name, Kind: "shell", Cwd: "/home/me/one", FloatShell: true, ProjectID: project, Order: order}
}

// A float's own shell is in no list of sessions. Until there are floats for
// it, the floating space has it: it's shown, stepped through, closed and
// followed there as a shell of the harness's is.
func TestFloatShellIsNotASession(t *testing.T) {
	h := listWindow(t, "a1")
	before := len(h.m.allTabs)
	s1, s2, s3 := ownShell("s1", "pa", "zsh", 20), ownShell("s2", "", "htop", 21), shellOf("s3", "h", "logs", 22)
	toggled(t, h, s1, s2, s3)
	if len(h.m.allTabs) != before || tabIndex(h.m.tabs, "s1") >= 0 || tabIndex(h.m.allTabs, "s2") >= 0 {
		t.Fatalf("the sessions are %+v", h.m.allTabs)
	}
	h.srv.none(t, protocol.TypeNew) // there are shells already
	wantSpace(t, h, "opened", "s1")
	h.press("ctrl+shift+n")
	wantSpace(t, h, "next", "s2")
	h.press("ctrl+shift+n", "ctrl+shift+n")
	wantSpace(t, h, "round to the first", "s1")
	h.press("ctrl+b", "x")
	if m := h.srv.last(t, protocol.TypeClose); m.Tab != "s1" {
		t.Fatalf("closed %q, want s1", m.Tab)
	}
	wantSpace(t, h, "s1 closed", "s2")
	bring(h, s3) // s2's program exited
	wantSpace(t, h, "s2 gone", "s3")
	// A new one comes from the harness still, and isn't taken for another's.
	h.press("ctrl+t")
	bring(h, s3, ownShell("s4", "pa", "zsh", 23), shellOf("s5", "h", "zsh", 24))
	wantSpace(t, h, "a new shell", "s5")
}

// A new window opens on a float's own shell that waits on A.
func TestFloatShellWaitingOpensItself(t *testing.T) {
	waits := ownShell("s1", "pa", "zsh", 20)
	waits.State, waits.NeedsYou = "needs_you", "Which region?"
	h := startWith(t, Options{NeedsYou: "s1"}, 200, 50, append(quietTabs(), waits))
	wantSpace(t, h, "a new window", "s1")
}
