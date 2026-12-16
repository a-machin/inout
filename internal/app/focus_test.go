package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// testBlock stands in for a column block: it records the actions it's
// given and where focus came from, and takes the actions in takes.
type testBlock struct {
	emptyBlock
	takes map[keys.Action]bool
	did   []keys.Action
	from  []BlockID
}

func (b *testBlock) Title(m *Model) (string, string) { return "TEST", "" }
func (b *testBlock) Rows(m *Model, w, avail int) int { return 0 }
func (b *testBlock) Focused(m *Model, from BlockID)  { b.from = append(b.from, from) }
func (b *testBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) {
	b.did = append(b.did, a)
	return b.takes[a], nil
}

// stand puts b in slot id for the test.
func stand(h *harness, id BlockID, b Block) {
	if h.m.shell.stand == nil {
		h.m.shell.stand = map[BlockID]Block{}
	}
	h.m.shell.stand[id] = b
}

func wantFocus(t *testing.T, h *harness, want BlockID, after string) {
	t.Helper()
	if got := h.m.FocusedBlock(); got != want {
		t.Fatalf("after %s focus is %v, want %v", after, got, want)
	}
}

func TestCtrlShiftHFromTerminalFocusesList(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+h")
	wantFocus(t, h, BlockList, "ctrl+shift+h")
}

func TestCtrlShiftHTwiceFocusesProjects(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+h", "ctrl+shift+h")
	wantFocus(t, h, BlockProjects, "ctrl+shift+h twice")
	h.press("ctrl+shift+h")
	wantFocus(t, h, BlockProjects, "ctrl+shift+h from column 1, which has nothing to its left")
}

func TestCtrlShiftLFromListFocusesTerminal(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+h", "ctrl+shift+l")
	wantFocus(t, h, BlockTerminal, "ctrl+shift+l from the list")
}

// The neighbour table, walked with ctrl+shift+arrows and ctrl+shift+j/k.
func TestCtrlShiftArrowsMoveFocus(t *testing.T) {
	h := shellHarness(t)
	for _, step := range []struct {
		key  string
		want BlockID
	}{
		{"ctrl+shift+left", BlockList},
		{"ctrl+shift+down", BlockSession},
		{"ctrl+shift+down", BlockSession},
		{"ctrl+shift+up", BlockList},
		{"ctrl+shift+up", BlockList},
		{"ctrl+shift+left", BlockProjects},
		{"ctrl+shift+up", BlockEverything},
		{"ctrl+shift+j", BlockProjects},
		{"ctrl+shift+k", BlockEverything},
		{"ctrl+shift+right", BlockList},
		{"ctrl+shift+j", BlockSession},
		{"ctrl+shift+left", BlockProjects},
		{"ctrl+shift+right", BlockList},
		{"ctrl+shift+right", BlockTerminal},
		{"ctrl+shift+right", BlockTerminal},
		{"ctrl+shift+down", BlockTerminal},
	} {
		h.press(step.key)
		wantFocus(t, h, step.want, step.key)
	}
}

func TestCtrlShiftBFocusesList(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+b")
	wantFocus(t, h, BlockList, "ctrl+shift+b")
	h.press("ctrl+shift+h", "ctrl+shift+b")
	wantFocus(t, h, BlockList, "ctrl+shift+b from column 1")
}

func TestEscAndQInListBackToTerminal(t *testing.T) {
	for _, k := range []string{"esc", "q"} {
		for _, from := range []string{"ctrl+shift+b", "ctrl+shift+j"} {
			h := shellHarness(t)
			h.press("ctrl+shift+b")
			if from != "ctrl+shift+b" {
				h.press(from)
			}
			h.srv.take()
			h.press(k)
			wantFocus(t, h, BlockTerminal, k)
			h.srv.none(t, protocol.TypeKey)
		}
	}
}

// A block that takes list-back keeps focus: esc is its own there (closing
// a search field, say).
func TestListBackTakenByBlockKeepsFocus(t *testing.T) {
	h := shellHarness(t)
	b := &testBlock{takes: map[keys.Action]bool{keys.ListBack: true}}
	stand(h, BlockList, b)
	h.press("ctrl+shift+b", "esc")
	wantFocus(t, h, BlockList, "esc the block took")
}

func TestHLInListMoveFocus(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+b")
	for _, step := range []struct {
		key  string
		want BlockID
	}{
		{"h", BlockProjects}, {"h", BlockProjects}, {"l", BlockList}, {"l", BlockTerminal},
	} {
		h.press(step.key)
		wantFocus(t, h, step.want, step.key)
	}
	h.press("ctrl+shift+b")
	for _, step := range []struct {
		key  string
		want BlockID
	}{
		{"left", BlockProjects}, {"right", BlockList}, {"right", BlockTerminal},
	} {
		h.press(step.key)
		wantFocus(t, h, step.want, step.key)
	}
}

func TestHLInListWithVimOff(t *testing.T) {
	s := testSettings(t)
	s.Vim = false
	h := start(t, s, 200, 50, lookTabs)
	stand(h, BlockList, &testBlock{}) // a list with no rows: down goes on to the Session block
	h.press("ctrl+shift+b", "h")
	wantFocus(t, h, BlockList, "h with vim off")
	h.press("l")
	wantFocus(t, h, BlockList, "l with vim off")
	h.press("left")
	wantFocus(t, h, BlockProjects, "left with vim off")
	h.press("right")
	wantFocus(t, h, BlockList, "right with vim off")
	h.press("j")
	wantFocus(t, h, BlockList, "j with vim off")
	h.press("down")
	wantFocus(t, h, BlockSession, "down with vim off")
}

// j at the end of a list carries on into the block below, and k at the
// top of the Session block into the list above; a block still moving its
// own rows keeps focus.
func TestJAtEndOfListFocusesSession(t *testing.T) {
	h := shellHarness(t)
	end := &testBlock{}
	stand(h, BlockList, end)
	h.press("ctrl+shift+b", "j")
	wantFocus(t, h, BlockSession, "j at the end of the list")
	if len(end.did) != 1 || end.did[0] != keys.ListDown {
		t.Errorf("the list was given %v, want list-down once", end.did)
	}
	h.press("k")
	wantFocus(t, h, BlockList, "k at the top of the Session block")

	h = shellHarness(t)
	moving := &testBlock{takes: map[keys.Action]bool{keys.ListDown: true, keys.ListUp: true}}
	stand(h, BlockList, moving)
	h.press("ctrl+shift+b", "j", "down", "k", "up", "G", "g", "g")
	wantFocus(t, h, BlockList, "moves the list took")
	want := []keys.Action{keys.ListDown, keys.ListDown, keys.ListUp, keys.ListUp, keys.ListBottom, keys.ListTop}
	if strings.Join(actionNames(moving.did), " ") != strings.Join(actionNames(want), " ") {
		t.Errorf("the list was given %v, want %v", moving.did, want)
	}
}

func actionNames(as []keys.Action) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = string(a)
	}
	return out
}

// Focus keys move focus and never reach the program, and while a list
// block has focus no key reaches it.
func TestFocusKeysNeverReachProgram(t *testing.T) {
	h := shellHarness(t)
	h.srv.take()
	for _, k := range []string{"ctrl+shift+h", "ctrl+shift+l", "ctrl+shift+left", "ctrl+shift+right", "ctrl+shift+b", "ctrl+shift+l"} {
		h.press(k)
		h.srv.none(t, protocol.TypeKey)
	}
	// A list whose enter opens nothing, so focus stays in it.
	stand(h, BlockList, &testBlock{})
	h.press("ctrl+shift+b")
	for _, k := range []string{"w", "y", "ctrl+h", "enter", "space", "z", "a"} {
		h.press(k)
		h.srv.none(t, protocol.TypeKey)
	}
}

// ctrl+h is backspace in many programs: only ctrl+shift+h is InOut's.
func TestCtrlHStillReachesProgram(t *testing.T) {
	h := shellHarness(t)
	h.srv.take()
	h.press("ctrl+h")
	if k := h.srv.last(t, protocol.TypeKey); k.Key == nil || k.Key.Code != 'h' || tea.KeyMod(k.Key.Mod) != tea.ModCtrl {
		t.Fatalf("ctrl+h sent %+v", k.Key)
	}
	wantFocus(t, h, BlockTerminal, "ctrl+h")
}

func TestCtrlSpaceDropsMainHarness(t *testing.T) {
	h := mainWindow(t, "sd-616")
	if ask := askedHarness(t, h, "ctrl+space"); ask.Project != "" {
		t.Fatalf("ctrl+space asked for project %q, want the main harness", ask.Project)
	}
}

func TestCtrlShiftSGoesToProjectHarness(t *testing.T) {
	h := mainWindow(t, "sd-616")
	h.press("ctrl+shift+s")
	if s := h.m.Selection(); s.Tab != "main" || h.m.OpenFloatNow() != nil {
		t.Fatalf("ctrl+shift+s went to %+v with %v up, want main alone", s, h.m.OpenFloatNow())
	}
}

// Moving a tab keeps ctrl+alt+arrows; ctrl+shift+k/j went to focus.
func TestCtrlAltArrowsStillMoveTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+shift+n", "ctrl+shift+n")
	h.srv.take()
	h.press("ctrl+alt+up")
	if mv := h.srv.last(t, protocol.TypeMove); mv.Tab != "c" || mv.To != 1 {
		t.Fatalf("ctrl+alt+up: %+v", mv)
	}
	h.press("ctrl+shift+k")
	h.srv.none(t, protocol.TypeMove)
}

// New project is column 1's: n in column 2 does nothing and says nothing.
func TestNewProjectKeyInListDoesNothing(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+h")
	h.srv.take()
	h.press("n")
	if h.m.notice != "" {
		t.Fatalf("n in column 2: notice %q", h.m.notice)
	}
	if m := h.srv.take(); len(m) != 0 {
		t.Fatalf("n in column 2 sent %+v", m)
	}
}

// z then a folds, as space does: the list is given list-fold.
func TestZAInListFolds(t *testing.T) {
	h := shellHarness(t)
	b := &testBlock{takes: map[keys.Action]bool{keys.ListFold: true}}
	stand(h, BlockList, b)
	h.press("ctrl+shift+b", "z", "a", "space")
	if got := strings.Join(actionNames(b.did), " "); got != "list-fold list-fold" {
		t.Fatalf("z a, space gave the list %q", got)
	}
}

// Enter on a project (the Projects block) moves focus into column 2.
func TestEnterInProjectsFocusesList(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+h", "ctrl+shift+h", "enter")
	wantFocus(t, h, BlockList, "enter in Projects")
}

// Focus tells the block it arrived and where from.
func TestFocusTellsTheBlockWhereFrom(t *testing.T) {
	h := shellHarness(t)
	b := &testBlock{}
	stand(h, BlockList, b)
	h.press("ctrl+shift+h", "ctrl+shift+h", "l")
	if len(b.from) != 2 || b.from[0] != BlockTerminal || b.from[1] != BlockProjects {
		t.Fatalf("the list was told focus came from %v, want terminal then projects", b.from)
	}
}

// A window too narrow for the columns has nowhere for focus to go but the
// terminal: the focus keys go nowhere and reach no program.
func TestNoColumnFocusInTermOnly(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+shift+h", "ctrl+shift+b", "ctrl+shift+j")
	wantFocus(t, h, BlockTerminal, "focus keys in a terminal-only window")
	h.srv.none(t, protocol.TypeKey)
}

// Zooming hides the columns: a list block that had focus gives it back to
// the terminal, so keys aren't swallowed by a block nobody can see.
func TestZoomWithListFocusedGivesKeysToTheTerminal(t *testing.T) {
	h := shellHarness(t)
	h.press("ctrl+shift+b", "ctrl+b", "z")
	h.srv.take()
	h.press("w")
	if k := h.srv.last(t, protocol.TypeKey); k.Key == nil || k.Key.Text != "w" {
		t.Fatalf("w after zoom sent %+v", k.Key)
	}
	wantFocus(t, h, BlockTerminal, "a key while zoomed")
}

// builtinNotes is the notes plugin's spaces, and its command that the window
// action record-float stands for, with the manifest's key.
var builtinNotes = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "notes.record", Title: "Claude's record for this tab", Space: "notes.record", Plugin: "notes", PluginName: "Notes", Builtin: true},
	},
	Spaces: []protocol.PluginSpace{{ID: "notes.project", Title: "Notes", Icon: "✎"}, {ID: "notes.notes", Title: "Notes", Icon: "✎"}, {ID: "notes.record", Title: "Claude", Icon: "✳"}},
	Keys: []protocol.PluginKey{
		{Key: "prefix C", Command: "notes.record", Group: "Claude"},
	},
}

// askedSpace is the space the window asked the server to open after keys.
func askedSpace(t *testing.T, h *harness, keys ...string) string {
	t.Helper()
	h.srv.take()
	h.press(keys...)
	return h.srv.last(t, protocol.TypeNew).Space
}

// The open tab keeps no record, and Claude's record opens all the same: it
// no longer hands over to the notes plugin.
func TestCtrlShiftOOpensRecord(t *testing.T) {
	h := startTally(t, builtinNotes)
	h.focusTab("b")
	if a, _ := h.m.keymap.Direct("ctrl+shift+o"); a != keys.RecordFloat {
		t.Fatalf("ctrl+shift+o is %q, want record-float", a)
	}
	h.srv.take()
	h.press("ctrl+shift+o")
	if !recordUp(h) {
		t.Fatal("ctrl+shift+o didn't open Claude's record")
	}
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeNew || m.Type == protocol.TypeCommand {
			t.Errorf("ctrl+shift+o sent %q", m.Type)
		}
	}
}

func TestCtrlShiftEOpensNotes(t *testing.T) {
	for _, press := range [][]string{{"ctrl+shift+e"}, {"ctrl+b", "e"}} {
		h := startTally(t, builtinNotes)
		h.focusTab("a")
		if space := askedSpace(t, h, press...); space != "notes.project" {
			t.Fatalf("%v opened %q, want notes.project", press, space)
		}
	}
}

// The prefix is ctrl+b: ctrl is still held for the key after it.
func TestCtrlSpaceAfterPrefixIsSpace(t *testing.T) {
	h := mainWindow(t, "sd-616")
	if ask := askedHarness(t, h, "ctrl+b", "ctrl+space"); ask.Project != "" {
		t.Fatalf("prefix ctrl+space asked for project %q, want the main harness as prefix space does", ask.Project)
	}
}

// A list key that's another block's (n is column 1's, o and tab the Session
// block's) does nothing in a block that doesn't take it: focus stays, the
// bottom bar says nothing, and no key reaches the program.
func TestAnotherBlocksKeysAreSwallowed(t *testing.T) {
	h := shellHarness(t)
	for _, id := range []BlockID{BlockProjects, BlockList, BlockSession} {
		b := &testBlock{}
		stand(h, id, b)
		h.m.Focus(id)
		h.srv.take()
		ks := []string{"n", "u", "o", "tab", "shift+tab", "space"}
		h.press(ks...)
		want := []keys.Action{keys.NewProject, keys.Restore, keys.Record, keys.NextLink, keys.PrevLink, keys.ListFold}
		if !slices.Equal(b.did, want) {
			t.Fatalf("%v was asked for %q, want %q", id, b.did, want)
		}
		wantFocus(t, h, id, strings.Join(ks, ", "))
		if h.m.notice != "" || h.m.mode != modeTab || h.m.shell.float != nil {
			t.Errorf("%v: notice %q, mode %v, float %v", id, h.m.notice, h.m.mode, h.m.shell.float)
		}
		if sent := h.srv.take(); len(sent) != 0 {
			t.Errorf("%v sent %+v", id, sent)
		}
	}
}
