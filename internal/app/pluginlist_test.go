package app

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// pickerInfo is a plugin x with the list x.picker, dropped by prefix O,
// with a key that keeps it open and one that doesn't.
var pickerInfo = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{{ID: "x.pick", Title: "Notes picker", List: "x.picker", Plugin: "x", PluginName: "X"}},
	Keys:     []protocol.PluginKey{{Key: "prefix O", Command: "x.pick"}},
	Lists: []protocol.PluginList{{ID: "x.picker", Title: "Notes", Empty: "No notes yet",
		Keys: []protocol.PluginListKey{{Key: "d", Label: "delete", Stay: true}, {Key: "a", Label: "keep"}}}},
}

// pickerRows is n rows, r1 to rn.
func pickerRows(n int) []protocol.ListRow {
	var rows []protocol.ListRow
	for i := 1; i <= n; i++ {
		rows = append(rows, protocol.ListRow{ID: fmt.Sprintf("r%d", i), Text: fmt.Sprintf("row %d", i)})
	}
	return rows
}

// listHarness is a window on tab a with x.picker's rows delivered and the
// list not yet open.
func listHarness(t *testing.T, rows []protocol.ListRow) *harness {
	t.Helper()
	h := startTally(t, pickerInfo)
	h.m.now = func() time.Time { return claudeNow }
	h.focusTab("a")
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.picker", ListRows: rows})
	h.srv.take()
	return h
}

// openPicker drops the list with prefix O.
func openPicker(t *testing.T, h *harness) {
	t.Helper()
	h.press("ctrl+b", "O")
	if h.m.mode != modePluginList || h.m.plist == nil {
		t.Fatalf("prefix O left mode %v", h.m.mode)
	}
}

// chosen is every list-chosen the window sent since the last take.
func chosen(h *harness) []protocol.Message {
	var out []protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeListChosen {
			out = append(out, m)
		}
	}
	return out
}

func TestPluginListOpensWithoutServer(t *testing.T) {
	h := listHarness(t, pickerRows(3))
	openPicker(t, h)
	if sent := h.srv.take(); len(sent) != 0 {
		t.Fatalf("opening the list sent %+v", sent)
	}
	if !strings.Contains(h.plain(), " Notes ") || !strings.Contains(h.plain(), "row 3") {
		t.Fatalf("no list in\n%s", h.plain())
	}
}

func TestPluginListMovesLikeTabHistory(t *testing.T) {
	h := listHarness(t, pickerRows(8))
	openPicker(t, h)
	for _, step := range []struct {
		keys []string
		want int
	}{
		{[]string{"j"}, 1},
		{[]string{"5", "j"}, 6},
		{[]string{"G"}, 7},
		{[]string{"g", "g"}, 0},
		{[]string{"down"}, 1},
		{[]string{"down", "up", "up"}, 0},
		{[]string{"j", "j", "k"}, 1},
		{[]string{"ctrl+d"}, 5},
		{[]string{"ctrl+d"}, 7},
		{[]string{"ctrl+u"}, 3},
	} {
		h.press(step.keys...)
		if h.m.plist.sel != step.want {
			t.Fatalf("%v: on row %d, want %d", step.keys, h.m.plist.sel, step.want)
		}
	}
}

func TestPluginListEnterSendsChosenAndCloses(t *testing.T) {
	h := listHarness(t, pickerRows(3))
	openPicker(t, h)
	h.press("j", "enter")
	got := chosen(h)
	want := []protocol.Message{{Type: protocol.TypeListChosen, List: "x.picker", Row: "r2", ListKey: "enter", Tab: "a"}}
	if !slices.EqualFunc(got, want, func(a, b protocol.Message) bool { return fmt.Sprint(a) == fmt.Sprint(b) }) {
		t.Fatalf("sent %+v, want %+v", got, want)
	}
	if h.m.mode != modeTab || h.m.plist != nil {
		t.Fatalf("the list is still open: mode %v", h.m.mode)
	}

	// A click on a row is Enter on it.
	openPicker(t, h)
	box, x, y := h.m.pluginListBox()
	if box == "" {
		t.Fatal("no box")
	}
	h.clicked(x+3, y+3)
	if got := chosen(h); len(got) != 1 || got[0].Row != "r3" || got[0].ListKey != "enter" {
		t.Fatalf("the click sent %+v", got)
	}
	if h.m.mode != modeTab {
		t.Fatalf("the click left mode %v", h.m.mode)
	}
}

func TestPluginListStayKeyKeepsOpen(t *testing.T) {
	h := listHarness(t, pickerRows(3))
	openPicker(t, h)
	h.press("j", "d")
	if got := chosen(h); len(got) != 1 || got[0].Row != "r2" || got[0].ListKey != "d" {
		t.Fatalf("d sent %+v", got)
	}
	if h.m.mode != modePluginList {
		t.Fatalf("d closed the list: mode %v", h.m.mode)
	}
	h.press("a")
	if got := chosen(h); len(got) != 1 || got[0].Row != "r2" || got[0].ListKey != "a" {
		t.Fatalf("a sent %+v", got)
	}
	if h.m.mode != modeTab {
		t.Fatalf("a kept the list open: mode %v", h.m.mode)
	}
	// With no rows, neither Enter nor a key sends anything.
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.picker"})
	openPicker(t, h)
	if !strings.Contains(h.plain(), "No notes yet") {
		t.Fatalf("no empty text in\n%s", h.plain())
	}
	h.press("d", "enter")
	if got := chosen(h); len(got) != 0 {
		t.Fatalf("an empty list sent %+v", got)
	}
}

func TestPluginListProjectFilter(t *testing.T) {
	rows := []protocol.ListRow{
		{ID: "two", Text: "for two", Project: "/home/me/two"},
		{ID: "all", Text: "for every tab"},
		{ID: "one", Text: "for one", Project: "/home/me/one"},
	}
	h := listHarness(t, rows)
	openPicker(t, h)
	if p := h.plain(); strings.Contains(p, "for two") || !strings.Contains(p, "for one") || !strings.Contains(p, "for every tab") {
		t.Fatalf("on a:\n%s", p)
	}
	h.press("enter")
	if got := chosen(h); len(got) != 1 || got[0].Row != "all" {
		t.Fatalf("sent %+v, want all", got)
	}
	h.focusTab("b")
	openPicker(t, h)
	if p := h.plain(); !strings.Contains(p, "for two") || strings.Contains(p, "for one") {
		t.Fatalf("on b:\n%s", p)
	}
}

func TestPluginListKeepsSelectionOnUpdate(t *testing.T) {
	h := listHarness(t, pickerRows(4))
	openPicker(t, h)
	h.press("j", "j") // r3
	newer := append([]protocol.ListRow{{ID: "r0", Text: "row 0"}}, pickerRows(4)...)
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.picker", ListRows: newer})
	h.press("enter")
	if got := chosen(h); len(got) != 1 || got[0].Row != "r3" {
		t.Fatalf("sent %+v, want r3", got)
	}
	// Its row gone: the selection stays at the same place.
	openPicker(t, h)
	h.press("j", "j") // r2
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.picker", ListRows: []protocol.ListRow{newer[0], newer[1], newer[3], newer[4]}})
	if h.m.plist.sel != 2 {
		t.Fatalf("selected %d", h.m.plist.sel)
	}
	// Another list's rows leave it be.
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.other", ListRows: pickerRows(1)})
	if h.m.plist.sel != 2 || h.m.mode != modePluginList {
		t.Fatalf("another list moved it: sel %d, mode %v", h.m.plist.sel, h.m.mode)
	}
}

func TestPluginListPrefixKeyCloses(t *testing.T) {
	for name, press := range map[string][]string{"esc": {"esc"}, "prefix O": {"ctrl+b", "O"}} {
		h := listHarness(t, pickerRows(3))
		openPicker(t, h)
		h.press(press...)
		if h.m.mode != modeTab || h.m.plist != nil {
			t.Errorf("%s left mode %v", name, h.m.mode)
		}
		if got := chosen(h); len(got) != 0 {
			t.Errorf("%s sent %+v", name, got)
		}
	}
	// A click outside the box closes it.
	h := listHarness(t, pickerRows(3))
	openPicker(t, h)
	box, x, y := h.m.pluginListBox()
	h.clicked(x+ansi.StringWidth(strings.Split(ansi.Strip(box), "\n")[0])+2, y+1)
	if h.m.mode != modeTab {
		t.Fatalf("a click outside left mode %v", h.m.mode)
	}
	// The plugin closing it, or going, closes it.
	openPicker(t, h)
	h.server(protocol.Message{Type: protocol.TypeListClose, List: "x.picker"})
	if h.m.mode != modeTab {
		t.Fatalf("list-close left mode %v", h.m.mode)
	}
	openPicker(t, h)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{}})
	if h.m.mode != modeTab || h.m.plist != nil {
		t.Fatalf("the plugin going left mode %v", h.m.mode)
	}
}

func TestPluginListFooter(t *testing.T) {
	h := listHarness(t, []protocol.ListRow{{ID: "r1", Text: "inout", Detail: "~/inout", When: noteAt(3, 10, 4)}})
	openPicker(t, h)
	p := h.plain()
	if !strings.Contains(p, " enter open   d delete   a keep   j/k move   esc close ") {
		t.Fatalf("footer in\n%s", p)
	}
	if !strings.Contains(p, "10:04      inout  ~/inout") {
		t.Fatalf("row in\n%s", p)
	}
}

// The box is the tab history's: given the same rows, it has the same edges,
// colours, rows and footer layout, in the same place.
func TestPluginListLooksLikeTabHistory(t *testing.T) {
	h, _ := toastHarness(t)
	h.m.home = "/home/me"
	closed := []protocol.ClosedTab{
		{ID: "x1", Name: "deploy", Kind: "shell", Cwd: "/home/me/inout", At: noteAt(3, 10, 4)},
		{ID: "x2", Name: "Plan review", Kind: "claude", Cwd: "/home/me/cp/docs", At: noteAt(2, 17, 0)},
		{ID: "x3", Name: "logs", Kind: "shell", Cwd: "/var/log", At: noteAt(1, 8, 30)},
	}
	h.press("ctrl+b", "H")
	h.server(protocol.Message{Type: protocol.TypeClosedTabs, ID: closedAsk, Closed: closed})
	h.press("j")
	hist, hx, hy := h.m.tabHistoryBox()
	h.press("esc")

	info := &protocol.PluginsInfo{
		Commands: []protocol.PluginCommand{{ID: "x.hist", Title: "History", List: "x.hist", Plugin: "x", PluginName: "X"}},
		Keys:     []protocol.PluginKey{{Key: "prefix O", Command: "x.hist"}},
		Lists:    []protocol.PluginList{{ID: "x.hist", Title: "Tab history"}},
	}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: info})
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.hist", ListRows: []protocol.ListRow{
		{ID: "x1", Text: "deploy", Detail: "~/inout", When: noteAt(3, 10, 4)},
		{ID: "x2", Text: "Plan review", Detail: "~/cp/docs", When: noteAt(2, 17, 0)},
		{ID: "x3", Text: "logs", Detail: "/var/log", When: noteAt(1, 8, 30)},
	}})
	h.press("ctrl+b", "O", "j")
	box, x, y := h.m.pluginListBox()
	if x != hx || y != hy {
		t.Fatalf("at %d,%d, the tab history at %d,%d", x, y, hx, hy)
	}
	got, want := strings.Split(box, "\n"), strings.Split(hist, "\n")
	if len(got) != len(want) {
		t.Fatalf("%d lines, the tab history %d", len(got), len(want))
	}
	// The footer differs only in its word for Enter: "open" is two shorter
	// than "reopen", so the edge runs two further.
	last := len(want) - 1
	want[last] = strings.Replace(strings.Replace(want[last], " enter reopen ", " enter open ", 1), "─", "───", 1)
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d\n got %q\nwant %q", i, got[i], want[i])
		}
	}
	golden(t, h, "plugin-list-120x30")
}

// Changing tab while the list shows keeps the highlight on its row, though
// the other tab's project shows other rows above it.
func TestPluginListKeepsSelectionOnFocusChange(t *testing.T) {
	h := listHarness(t, []protocol.ListRow{
		{ID: "two", Text: "for two", Project: "/home/me/two"},
		{ID: "r2", Text: "row 2"},
		{ID: "r3", Text: "row 3"},
	})
	openPicker(t, h)
	h.press("j") // r3, the second row on a
	h.focusTab("b")
	if h.m.plist == nil || h.m.plist.sel != 2 {
		t.Fatalf("on b the highlight is on %v", h.m.plist)
	}
	h.press("enter")
	if got := chosen(h); len(got) != 1 || got[0].Row != "r3" {
		t.Fatalf("sent %+v, want r3", got)
	}
}

// A row's when (unix ms from the server, which had unix seconds from the
// plugin) draws as a date, as the tab history draws one.
func TestPluginListDrawsWhen(t *testing.T) {
	h := listHarness(t, []protocol.ListRow{{ID: "r1", Text: "older", Detail: "~/inout", When: 1733400000 * 1000}})
	openPicker(t, h)
	if p := h.plain(); !strings.Contains(p, "05 Dec     older  ~/inout") {
		t.Fatalf("row in\n%s", p)
	}
}

// A list's note goes after its title as the notifications list's "· N new"
// does, and a list without one has just its title.
func TestPluginListTitleNote(t *testing.T) {
	h := listHarness(t, pickerRows(2))
	openPicker(t, h)
	box, _, _ := h.m.pluginListBox()
	if top := ansi.Strip(strings.Split(box, "\n")[0]); !strings.Contains(top, " Notes ") || strings.Contains(top, "·") {
		t.Fatalf("title without a note %q", top)
	}
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.picker", ListRows: pickerRows(2), ListNote: "2 new"})
	box, _, _ = h.m.pluginListBox()
	// The same title string as the notifications list's " Notifications · 3 new ",
	// through the same box.
	if top := ansi.Strip(strings.Split(box, "\n")[0]); !strings.Contains(top, " Notes · 2 new ") {
		t.Fatalf("title with a note %q", top)
	}
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.picker", ListRows: pickerRows(2)})
	box, _, _ = h.m.pluginListBox()
	if top := ansi.Strip(strings.Split(box, "\n")[0]); strings.Contains(top, "·") {
		t.Fatalf("the note stayed %q", top)
	}
}

// A row marked new is drawn whole in the text colour, time, text and
// detail, as the notifications list draws a new entry; a read row given the
// muted style is muted whole, as a read entry is.
func TestPluginListDrawsNewRows(t *testing.T) {
	h := listHarness(t, []protocol.ListRow{
		{ID: "r1", Text: "fresh", Detail: "its answer", When: 1733400000 * 1000, New: true},
		{ID: "r2", Text: "older", Detail: "read answer", When: 1733400000 * 1000, Style: "muted"},
		{ID: "r3", Text: "plain", Detail: "plain answer"},
	})
	openPicker(t, h)
	h.press("j") // the selection off the new row, so its colours are its own
	buf := screenOfView(h)
	th := h.m.theme
	for _, c := range []struct {
		text string
		fg   any
	}{{"05 Dec", th.Text}, {"fresh", th.Text}, {"its answer", th.Text},
		{"older", th.Muted}, {"read answer", th.Muted},
		{"plain", th.Text}, {"plain answer", th.Muted}} {
		x, y := at(t, h, c.text)
		wantCell(t, buf, c.text, x, y, c.fg.(color.Color), nil)
	}
}
