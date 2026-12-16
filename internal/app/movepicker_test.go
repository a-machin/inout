package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// moveProjects are board W3's projects, with Decisions revamp the one the
// window is in and an archived one.
func moveProjects() []protocol.ProjectInfo {
	return []protocol.ProjectInfo{
		{ID: "dr", Name: "Decisions revamp", Repo: "/r/inout", Main: "m", Working: 3, NeedsYou: 1, Done: 6},
		{ID: "io", Name: "InOut", Repo: "/r/inout"},
		{ID: "sd616", Name: "SD-616 Session policy", Repo: "/r/control-plane"},
		{ID: "adr", Name: "ADR-117 Platform API", Repo: "/r/control-plane"},
		{ID: "sd478", Name: "SD-478 PR 65 review", Repo: "/r/control-plane"},
		{ID: "old", Name: "SD-1 Old", Repo: "/r/control-plane", Archived: true},
		{ID: "tickets", Name: "SD-478/SD-887 tickets"},
	}
}

// moveWindow is decisionsWindow among moveProjects, open on tab on with
// column 2 focused.
func moveWindow(t *testing.T, on string) *harness {
	t.Helper()
	h := decisionsWindow(t, boardSessions(), on)
	h.server(moveTabs(h, moveProjects()))
	h.m.Focus(BlockList)
	h.srv.take()
	return h
}

// moveTabs is a tabs message with the window's tabs as they are, and
// projects.
func moveTabs(h *harness, projects []protocol.ProjectInfo) protocol.Message {
	return protocol.Message{Type: protocol.TypeTabs, Tabs: slices.Clone(h.m.allTabs), Projects: projects, Project: "dr"}
}

// pickerUp is whether the move picker is open.
func pickerUp(h *harness) bool {
	f := h.m.OpenFloatNow()
	return f != nil && f.Name() == "move-picker"
}

// pickerLines is what the open move picker draws inside its border, blank
// rows left out, each trimmed.
func pickerLines(t *testing.T, h *harness) []string {
	t.Helper()
	if !pickerUp(h) {
		t.Fatalf("no move picker is up: %v", h.m.OpenFloatNow())
	}
	r := h.m.slotRect(h.m.OpenFloatNow())
	var out []string
	for i, l := range columnText(h, r.X, r.W) {
		if i <= r.Y || i >= r.Y+r.H-1 {
			continue
		}
		if l = strings.TrimSpace(strings.Trim(l, "│")); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func wantPicker(t *testing.T, h *harness, after string, want ...string) {
	t.Helper()
	if got := pickerLines(t, h); !slices.Equal(got, want) {
		t.Fatalf("after %s the picker shows %q, want %q", after, got, want)
	}
}

// wantMoved fails unless all that was sent is tab moving to project.
func wantMoved(t *testing.T, h *harness, after, tab, project string) {
	t.Helper()
	got := h.srv.take()
	got = slices.DeleteFunc(got, func(m protocol.Message) bool { return m.Type != protocol.TypeMoveTab })
	if len(got) != 1 || got[0].Tab != tab || got[0].Project != project {
		t.Fatalf("after %s sent %+v, want %s moved to %q", after, got, tab, project)
	}
}

func TestMovePicker(t *testing.T) {
	h := moveWindow(t, "5K1")
	cursorTo(t, h, "5J1")
	y := rowY(t, h, "5J1")
	h.press("m")
	// This project and the archived one are left out.
	wantPicker(t, h, "m", "/ ▏", "⌂ Top level", "inout", "InOut",
		"control-plane", "SD-616 Session policy", "ADR-117 Platform API", "SD-478 PR 65 review",
		"No repo", "SD-478/SD-887 tickets", "+ New project…")
	f := h.m.OpenFloatNow()
	if r := h.m.slotRect(f); r != (Rect{X: 69, Y: y, W: 32, H: 14}) || f.Dims() {
		t.Errorf("the picker is at %+v, dims %v; want it beside row %d", r, f.Dims(), y)
	}
	if !strings.Contains(h.plain(), "Move 5J1 Esc back to Claude…") {
		t.Errorf("no title:\n%s", h.plain())
	}
	// Letters type, j and k too; matching ignores case.
	h.press("s", "d")
	wantPicker(t, h, "sd", "/ sd▏", "control-plane", "SD-616 Session policy", "SD-478 PR 65 review",
		"No repo", "SD-478/SD-887 tickets", "+ New project…")
	h.press("j", "k")
	wantPicker(t, h, "sdjk", "/ sdjk▏", "No project matches.", "+ New project…")
	h.press("backspace", "backspace")
	if sent := h.srv.take(); len(sent) != 0 {
		t.Fatalf("typing sent %+v", sent)
	}
	h.press("enter")
	wantMoved(t, h, "enter", "5J1", "sd616")
	if pickerUp(h) {
		t.Fatal("enter left the picker up")
	}
	wantFocus(t, h, BlockList, "moving")

	// The highlight moves with the keys that don't type.
	for _, c := range []struct {
		keys []string
		to   string
	}{
		{[]string{"down"}, "io"}, {[]string{"ctrl+j", "ctrl+n"}, "sd616"},
		{[]string{"down", "down", "down", "ctrl+k", "ctrl+p"}, "io"}, {[]string{"down", "up", "up"}, ""},
		{[]string{"down", "down", "down", "down", "down"}, "tickets"},
		{[]string{"t", "o", "p"}, ""}, // ⌂ Top level is matched by its name
	} {
		h := moveWindow(t, "5K1")
		cursorTo(t, h, "5J1")
		h.press("m")
		h.press(c.keys...)
		h.press("enter")
		wantMoved(t, h, fmt.Sprint(c.keys), "5J1", c.to)
	}

	// Esc and the prefix then m put it away, sending nothing.
	for _, ks := range [][]string{{"esc"}, {"ctrl+b", "m"}} {
		h := moveWindow(t, "5K1")
		h.press("m", "s")
		h.press(ks...)
		if pickerUp(h) {
			t.Fatalf("%v left the picker up", ks)
		}
		h.srv.none(t, protocol.TypeMoveTab)
		wantFocus(t, h, BlockList, fmt.Sprint(ks))
	}

	for _, row := range []string{"Project harness", "# Forum", "Board", "SESSIONS"} {
		h := moveWindow(t, "5K1")
		cursorTo(t, h, row)
		h.press("m")
		if h.m.OpenFloatNow() != nil || h.m.mode != modeTab {
			t.Errorf("m on %s opened something", row)
		}
	}
}

// A session at the top level isn't offered the top level.
func TestMovePickerFromTopLevel(t *testing.T) {
	h := colWindow(t, topTabs(), []protocol.ProjectInfo{{ID: "p", Name: "InOut"}}, "")
	h.m.SelectTab("l1")
	h.m.Focus(BlockList)
	cursorTo(t, h, "look at")
	h.press("m")
	wantPicker(t, h, "m", "/ ▏", "No repo", "InOut", "+ New project…")
	h.press("esc")
	cursorTo(t, h, `\ Floating space`)
	h.press("m")
	if h.m.OpenFloatNow() != nil {
		t.Error("m on Floating space opened something")
	}
}

func TestMovePickerNewProject(t *testing.T) {
	h := moveWindow(t, "5K1")
	cursorTo(t, h, "5J1")
	h.press("m", "I", "n", "O", "u", "t", "down", "enter")
	if got := strings.Join(pickerLines(t, h), "\n"); !strings.Contains(got, "InOut▏") || strings.Contains(got, "/ ") {
		t.Fatalf("+ New project… asks with %q", got)
	}
	h.press("enter")
	if n := h.srv.last(t, protocol.TypeNewProject); n.Name != "InOut" {
		t.Fatalf("enter on the name sent %+v", n)
	}
	if pickerUp(h) {
		t.Fatal("the picker is still up")
	}
	// There's an InOut already: the session waits for the new one.
	h.server(moveTabs(h, moveProjects()))
	h.srv.none(t, protocol.TypeMoveTab)
	made := append(moveProjects(), protocol.ProjectInfo{ID: "io2", Name: "InOut", Main: "m2"})
	h.server(moveTabs(h, made))
	wantMoved(t, h, "the project coming", "5J1", "io2")
	h.server(moveTabs(h, made))
	h.srv.none(t, protocol.TypeMoveTab)

	// Esc and an empty name make nothing.
	for _, ks := range [][]string{{"esc"}, {"ctrl+u", "enter"}} {
		h := moveWindow(t, "5K1")
		h.press("m", "q", "q", "enter")
		h.press(ks...)
		h.srv.none(t, protocol.TypeNewProject)
		if pickerUp(h) {
			t.Fatalf("%v left the picker up", ks)
		}
	}

	// A project that comes long after isn't the one asked for, and a
	// session that closed while it was made isn't moved.
	for _, c := range []string{"late", "closed"} {
		h := moveWindow(t, "5K1")
		cursorTo(t, h, "5J1")
		h.press("m", "q", "q", "enter", "enter")
		h.srv.take()
		msg := moveTabs(h, append(moveProjects(), protocol.ProjectInfo{ID: "qq", Name: "qq", Main: "m2"}))
		if c == "late" {
			h.m.now = func() time.Time { return colNow.Add(time.Minute) }
		} else {
			msg.Tabs = slices.DeleteFunc(msg.Tabs, func(t protocol.TabInfo) bool { return t.ID == "5J1" })
		}
		h.server(msg)
		h.srv.none(t, protocol.TypeMoveTab)
	}
}

func TestMovePickerKeepsFilter(t *testing.T) {
	h := moveWindow(t, "5K1")
	cursorTo(t, h, "5J1")
	h.press("m", "s", "d", "down")
	// The project above the highlighted one goes, and another comes.
	projects := moveProjects()
	projects[2].Archived = true
	projects = append(projects, protocol.ProjectInfo{ID: "sd9", Name: "SD-9 New", Repo: "/r/aaa"})
	h.server(moveTabs(h, projects))
	wantPicker(t, h, "a tabs message", "/ sd▏", "control-plane", "SD-478 PR 65 review", "aaa", "SD-9 New",
		"No repo", "SD-478/SD-887 tickets", "+ New project…")
	h.press("enter")
	wantMoved(t, h, "enter", "5J1", "sd478")
}

// The picker goes when its session closes; another one closing is nothing
// to it.
func TestMovePickerSessionCloses(t *testing.T) {
	for _, c := range []struct {
		tab string
		up  bool
	}{{"5J1", false}, {"1C1", true}} {
		h := moveWindow(t, "5K1")
		cursorTo(t, h, "5J1")
		h.press("m")
		msg := moveTabs(h, moveProjects())
		msg.Tabs = slices.DeleteFunc(msg.Tabs, func(t protocol.TabInfo) bool { return t.ID == c.tab })
		h.server(msg)
		says := ""
		if !c.up {
			says = "5J1 Esc back to Claude ended. " + typeAgain
		}
		if pickerUp(h) != c.up || h.m.notice != says {
			t.Errorf("%s closing: picker up %v, notice %q, want %q", c.tab, pickerUp(h), h.m.notice, says)
		}
		wantFocus(t, h, BlockList, c.tab+" closing")
	}
}

// The window's MoveTab action, from the prefix or the palette: the open
// session, as rename and close act on, wherever focus is (m in column 1
// too). m in column 2 is the highlighted row's.
func TestMoveTabActionOpensPicker(t *testing.T) {
	for _, c := range []struct {
		focus BlockID
		keys  []string
		tab   string
	}{
		{BlockList, []string{"ctrl+b", "m"}, "5K1"},
		{BlockList, []string{"m"}, "5J1"},
		{BlockTerminal, []string{"ctrl+b", "m"}, "5K1"},
		{BlockProjects, []string{"m"}, "5K1"},
	} {
		h := moveWindow(t, "5K1")
		if c.focus == BlockList {
			cursorTo(t, h, "5J1")
		}
		h.m.Focus(c.focus)
		h.press(c.keys...)
		if !pickerUp(h) || h.m.mode != modeTab {
			t.Fatalf("%v from %v opened %v, mode %v", c.keys, c.focus, h.m.OpenFloatNow(), h.m.mode)
		}
		if r := h.m.slotRect(h.m.OpenFloatNow()); r.Y != rowY(t, h, c.tab) {
			t.Errorf("%v from %v: at row %d, want beside %s", c.keys, c.focus, r.Y, c.tab)
		}
		h.press("enter")
		wantMoved(t, h, fmt.Sprint(c.keys, c.focus), c.tab, "")
		wantFocus(t, h, c.focus, "moving")
	}
	// What the server won't move has no picker.
	for _, tab := range []string{"f", "bd", "nt", "th"} {
		h := moveWindow(t, "5K1")
		msg := moveTabs(h, moveProjects())
		msg.Tabs = append(msg.Tabs, protocol.TabInfo{ID: "bd", Kind: "board", Name: "board", ProjectID: "dr"},
			protocol.TabInfo{ID: "nt", Kind: "notes", Name: "Notes", ProjectID: "dr"},
			protocol.TabInfo{ID: "th", Kind: "claude", Name: "harness", Role: "harness"})
		h.server(msg)
		h.m.Focus(BlockTerminal)
		if cmd := h.m.OpenMovePicker(tab, 0); cmd != nil || h.m.OpenFloatNow() != nil {
			t.Errorf("%s has a picker", tab)
		}
	}
	h0 := moveWindow(t, "f")
	h0.m.Focus(BlockTerminal)
	h0.press("ctrl+b", "m")
	if h0.m.OpenFloatNow() != nil || h0.m.mode != modeTab {
		t.Error("the forum has a picker from the keys")
	}
	// A rename under way ends.
	h := moveWindow(t, "5K1")
	h.press("r", "!", "ctrl+b", "m")
	if wantNotTyped(t, h, "ctrl+b m"); !pickerUp(h) {
		t.Error("ctrl+b m in a rename opened nothing")
	}
}

// The server allows a project one main agent, so moving one (or a session
// with one under it) offers only where there's none: a new project comes
// with its own. The open one's key says it's always there.
func TestMovePickerMainAgent(t *testing.T) {
	h := moveWindow(t, "m")
	msg := moveTabs(h, moveProjects())
	msg.Tabs = append(msg.Tabs, protocol.TabInfo{ID: "m2", Key: "main", Name: "main", Kind: "claude", ProjectID: "sd616"})
	h.server(msg)
	h.m.Focus(BlockTerminal)
	h.m.OpenMovePicker("m", 5)
	h.press("s", "d")
	wantPicker(t, h, "a main agent", "/ sd▏", "control-plane", "SD-478 PR 65 review", "No repo", "SD-478/SD-887 tickets")
}

// The window's own keys work over the picker, and a refusal shows as any
// error does.
func TestMovePickerWindowKeys(t *testing.T) {
	h := moveWindow(t, "5K1")
	h.press("m", "ctrl+t")
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "shell" {
		t.Fatalf("ctrl+t sent %+v", n)
	}
	h = moveWindow(t, "5K1")
	h.press("m", "ctrl+shift+h")
	if h.m.OpenFloatNow() != nil || h.m.FocusedBlock() == BlockTerminal {
		t.Fatalf("ctrl+shift+h: %v up, focus %v", h.m.OpenFloatNow(), h.m.FocusedBlock())
	}
	h.server(protocol.Message{Type: protocol.TypeError, Text: "no project x"})
	if h.m.notice != "no project x" {
		t.Fatalf("notice %q", h.m.notice)
	}
}

func TestMovePickerPaste(t *testing.T) {
	h := moveWindow(t, "5K1")
	h.press("m")
	h.update(tea.PasteMsg{Content: "SD-6\n"})
	wantPicker(t, h, "a paste", "/ SD-6 ▏", "control-plane", "SD-616 Session policy", "+ New project…")
	// Into a new project's name too.
	h.press("down", "enter", "ctrl+u")
	h.update(tea.PasteMsg{Content: "Pasted"})
	h.press("enter")
	if n := h.srv.last(t, protocol.TypeNewProject); n.Name != "Pasted" {
		t.Fatalf("a pasted name sent %+v", n)
	}
	// A float with no box still swallows one: it never reaches the terminal.
	h.m.OpenFloat(&testFloat{name: "f"})
	h.update(tea.PasteMsg{Content: "x"})
	h.srv.none(t, protocol.TypePaste)
}

// The tabs under a session in its project move with it, however deep, and
// the picker says how many. One moved elsewhere on its own stays there, and
// so do those under it.
func TestMovePickerTabsUnder(t *testing.T) {
	child := func(id, parent, project string) protocol.TabInfo {
		return protocol.TabInfo{ID: id, Name: id, Kind: "shell", Parent: parent, ProjectID: project}
	}
	for _, c := range []struct {
		more []protocol.TabInfo
		want string
	}{
		{[]protocol.TabInfo{child("u1", "5J1", "dr"), child("away", "5J1", "io"), child("u3", "away", "dr")}, "with 1 tab under it"},
		{[]protocol.TabInfo{child("u1", "5J1", "dr"), child("u2", "u1", "dr"), child("other", "1A1", "dr")}, "with 2 tabs under it"},
	} {
		h := moveWindow(t, "5K1")
		msg := moveTabs(h, moveProjects())
		msg.Tabs = append(msg.Tabs, c.more...)
		h.server(msg)
		cursorTo(t, h, "5J1")
		h.press("m", "a", "d", "r")
		wantPicker(t, h, "m", c.want, "/ adr▏", "control-plane", "ADR-117 Platform API", "+ New project…")
		// Clicks land on the rows as drawn under it.
		r := h.m.slotRect(h.m.OpenFloatNow())
		for i, l := range columnText(h, r.X, r.W) {
			if strings.Contains(l, "ADR-117") {
				h.clicked(r.X+3, i)
				break
			}
		}
		wantMoved(t, h, "a click", "5J1", "adr")
		h.press("m", "q", "q", "enter")
		if got := pickerLines(t, h); got[0] != c.want {
			t.Errorf("naming a project shows %q", got)
		}
	}
}

func TestMovePickerMouse(t *testing.T) {
	h := moveWindow(t, "5K1")
	cursorTo(t, h, "5J1")
	open := func() Rect {
		h.press("m")
		if !pickerUp(h) {
			t.Fatal("m opened nothing")
		}
		return h.m.slotRect(h.m.OpenFloatNow())
	}
	lineOf := func(r Rect, text string) int {
		for i, l := range columnText(h, r.X, r.W) {
			if i > r.Y && strings.Contains(l, text) {
				return i
			}
		}
		t.Fatalf("%q isn't drawn", text)
		return 0
	}
	r := open()
	h.clicked(r.X+3, lineOf(r, "control-plane")) // a heading is nothing to click
	if !pickerUp(h) {
		t.Fatal("a click on a heading closed the picker")
	}
	h.clicked(r.X+3, lineOf(r, "ADR-117"))
	wantMoved(t, h, "a click", "5J1", "adr")
	r = open()
	h.clicked(r.X+3, lineOf(r, "+ New project"))
	if got := pickerLines(t, h); strings.Contains(strings.Join(got, "\n"), "Top level") {
		t.Fatalf("a click on + New project… shows %q", got)
	}
	h.press("esc")
	open()
	h.clicked(barX(t, h, "cancel"), h.m.shellLayout().Bar.Y)
	if pickerUp(h) {
		t.Fatal("clicking cancel left the picker up")
	}
	h.srv.none(t, protocol.TypeMoveTab)
}

// More projects than fit scroll under the filter, the highlight's heading
// with it, and + New project… stays at the bottom. Low rows push the
// picker up to fit.
func TestMovePickerScrolls(t *testing.T) {
	h := decisionsWindow(t, busySessions(), "1A1")
	projects := moveProjects()[:1]
	for i := range 20 {
		projects = append(projects, protocol.ProjectInfo{ID: fmt.Sprint("n", i), Name: fmt.Sprint("Project ", i), Repo: fmt.Sprint("/r/repo", i/10)})
	}
	h.server(moveTabs(h, projects))
	h.m.Focus(BlockList)
	h.press("G")
	wheelUp := tea.MouseWheelMsg{X: 40, Y: 10, Button: tea.MouseWheelUp}
	for range 6 {
		h.update(wheelUp)
		h.plain()
	}
	h.press("m")
	if l := h.m.shell.list; l.cursor < l.top || l.cursor >= l.top+listHeight(h) {
		t.Errorf("m left its row %d off screen (top %d)", l.cursor, l.top)
	}
	if r := h.m.slotRect(h.m.OpenFloatNow()); r.H != 14 || r.Y+r.H > 50 {
		t.Errorf("the picker is at %+v", r)
	}
	for i := range 20 {
		h.press("down")
		got := pickerLines(t, h)
		if !slices.ContainsFunc(got, func(l string) bool { return strings.TrimRight(l, " │┃") == fmt.Sprint("Project ", i) }) || got[len(got)-1] != "+ New project…" {
			t.Fatalf("Project %d highlighted, showing %q", i, got)
		}
	}
	for range 10 {
		h.press("up")
	}
	if got := strings.Join(pickerLines(t, h), "\n"); !strings.Contains(got, "repo0") && !strings.Contains(got, "repo1") {
		t.Errorf("no heading in sight: %q", got)
	}
	for range 10 {
		h.press("up")
	}
	if got := pickerLines(t, h); !strings.HasPrefix(got[1], "⌂ Top level") {
		t.Errorf("back at the top it shows %q", got)
	}
}

// Without the columns the picker is still inside the window.
func TestMovePickerZoomed(t *testing.T) {
	h := moveWindow(t, "5K1")
	h.m.Focus(BlockTerminal)
	h.press("ctrl+b", "z", "ctrl+b", "m")
	if !pickerUp(h) {
		t.Fatal("no picker while zoomed")
	}
	if r := h.m.slotRect(h.m.OpenFloatNow()); r.W != 32 || r.H != 14 {
		t.Errorf("zoomed the picker is at %+v", r)
	}
}

// A tabs message that shortens the list while + New project… is highlighted
// and the list is scrolled doesn't leave the list scrolled past its end.
func TestMovePickerShrinksUnderNew(t *testing.T) {
	h := moveWindow(t, "5K1")
	var many []protocol.ProjectInfo
	many = append(many, protocol.ProjectInfo{ID: "dr", Name: "Decisions revamp", Repo: "/r/inout", Main: "m"})
	for i := 0; i < 15; i++ {
		many = append(many, protocol.ProjectInfo{ID: fmt.Sprint("x", i), Name: fmt.Sprint("Proj", i)})
	}
	h.server(moveTabs(h, many))
	h.press("m")
	for i := 0; i < 30; i++ {
		h.press("down")
		h.plain() // draws, scrolling to keep the highlight in sight
	}
	few := append(many[:1:1], many[1:4]...)
	h.server(moveTabs(h, few))
	got := pickerLines(t, h)
	if !slices.Contains(got, "Proj0") || !slices.Contains(got, "Proj2") || got[len(got)-1] != "+ New project…" {
		t.Errorf("after the list shrank the picker shows %q", got)
	}
}

// Two sessions sent to the same new project before it's there make one
// project, and both move to it.
func TestMovePickerTwoToOneNewProject(t *testing.T) {
	h := moveWindow(t, "5K1")
	for _, row := range []string{"5J1", "1C1"} {
		cursorTo(t, h, row)
		h.press("m", "q", "q", "enter", "enter")
	}
	made := 0
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNewProject {
			made++
		}
	}
	if made != 1 {
		t.Fatalf("asked for %d projects, want 1", made)
	}
	h.server(moveTabs(h, append(moveProjects(), protocol.ProjectInfo{ID: "qq", Name: "qq", Main: "m2"})))
	var moved []string
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeMoveTab {
			moved = append(moved, m.Tab+" "+m.Project)
		}
	}
	slices.Sort(moved)
	if want := []string{"1C1 qq", "5J1 qq"}; !slices.Equal(moved, want) {
		t.Fatalf("moved %q, want %q", moved, want)
	}
	// An ask too old to count doesn't stop the next one.
	cursorTo(t, h, "5J1")
	h.press("m", "z", "z", "enter", "enter")
	h.m.now = func() time.Time { return colNow.Add(time.Minute) }
	h.srv.take()
	cursorTo(t, h, "1C1")
	h.press("m", "z", "z", "enter", "enter")
	if n := h.srv.last(t, protocol.TypeNewProject); n.Name != "zz" {
		t.Fatalf("sent %+v", n)
	}
}

// A new project the server refuses is asked for again on the next try, by
// the same session or another, and so is one whose ask went with a lost
// server.
func TestMovePickerRefusedNewProject(t *testing.T) {
	h := moveWindow(t, "5K1")
	ask := func(row string) protocol.Message {
		t.Helper()
		h.srv.take()
		cursorTo(t, h, row)
		h.press("m", "q", "q", "enter", "enter")
		return h.srv.last(t, protocol.TypeNewProject)
	}
	first := ask("5J1")
	h.server(protocol.Message{Type: protocol.TypeError, ID: first.ID, Text: "no room for another project"})
	second := ask("5J1")
	h.server(protocol.Message{Type: protocol.TypeError, ID: second.ID, Text: "no room for another project"})
	ask("1C1")
	h.m.shell.list.reconnected()
	ask("5J1")
}
