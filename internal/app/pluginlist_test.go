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
	// It only tells the server it opened, and draws without waiting.
	if sent := h.srv.take(); len(sent) != 1 || sent[0].Type != protocol.TypeListOpened {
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

// A row for a tab shows only on that tab; a row with no tab shows on every
// tab.
func TestPluginListRowsForOtherTabHidden(t *testing.T) {
	h := listHarness(t, []protocol.ListRow{
		{ID: "mine", Text: "for a", Tab: "a"},
		{ID: "all", Text: "for every tab"},
	})
	h.focusTab("b")
	openPicker(t, h)
	if p := h.plain(); strings.Contains(p, "for a") || !strings.Contains(p, "for every tab") {
		t.Fatalf("on b:\n%s", p)
	}
	h.press("esc")
	h.focusTab("a")
	openPicker(t, h)
	if p := h.plain(); !strings.Contains(p, "for a") || !strings.Contains(p, "for every tab") {
		t.Fatalf("on a:\n%s", p)
	}
}

// Dropping the list tells the server, with the tab it was dropped on, so
// the plugin can bring that tab's rows up to date. Taking it down doesn't.
func TestPluginListSendsOpened(t *testing.T) {
	h := listHarness(t, pickerRows(2))
	h.focusTab("b")
	openPicker(t, h)
	want := []protocol.Message{{Type: protocol.TypeListOpened, List: "x.picker", Tab: "b"}}
	if got := h.srv.take(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("sent %+v, want %+v", got, want)
	}
	h.press("ctrl+b", "O")
	if got := h.srv.take(); len(got) != 0 {
		t.Fatalf("closing sent %+v", got)
	}
}

// markInfo is plugin x's list x.pins, whose rows have a mark that p (which
// keeps the list open) picks when clicked.
var markInfo = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{{ID: "x.pins", Title: "Links", List: "x.pins", Plugin: "x", PluginName: "X"}},
	Keys:     []protocol.PluginKey{{Key: "prefix O", Command: "x.pins"}},
	Lists: []protocol.PluginList{{ID: "x.pins", Title: "Links", MarkKey: "p",
		Keys: []protocol.PluginListKey{{Key: "p", Label: "pin", Stay: true}}}},
}

// markHarness is a window on tab a with x.pins open on rows.
func markHarness(t *testing.T, rows []protocol.ListRow) *harness {
	t.Helper()
	h := startTally(t, markInfo)
	h.focusTab("a")
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.pins", ListRows: rows})
	openPicker(t, h)
	h.srv.take()
	return h
}

// markAt finds glyph on the line that shows the row with text, as x, y.
func markAt(t *testing.T, h *harness, text, glyph string) (int, int) {
	t.Helper()
	_, y := at(t, h, text)
	l := strings.Split(h.plain(), "\n")[y]
	i := strings.LastIndex(l, glyph)
	if i < 0 {
		t.Fatalf("no %q on %q", glyph, l)
	}
	return ansi.StringWidth(l[:i]), y
}

var markRows = []protocol.ListRow{
	{ID: "l1", Text: "first link", Mark: "📌", MarkStyle: "accent"},
	{ID: "l2", Text: "second link", Mark: "·"},
	{ID: "l3", Text: "third link"},
}

func TestPluginListMarkClickSendsMarkKey(t *testing.T) {
	h := markHarness(t, markRows)
	x, y := markAt(t, h, "second link", "·")
	h.clicked(x, y)
	if got := chosen(h); len(got) != 1 || got[0].Row != "l2" || got[0].ListKey != "p" || got[0].Tab != "a" {
		t.Fatalf("the click on the mark sent %+v", got)
	}
	if h.m.mode != modePluginList || h.m.plist.sel != 1 {
		t.Fatalf("after the click: mode %v, list %+v", h.m.mode, h.m.plist)
	}
	// The column is the mark's whatever the row has there: a row with no
	// mark is picked with p too.
	_, y3 := at(t, h, "third link")
	h.clicked(x+1, y3)
	if got := chosen(h); len(got) != 1 || got[0].Row != "l3" || got[0].ListKey != "p" {
		t.Fatalf("the click in the third row's mark column sent %+v", got)
	}
}

func TestPluginListRowClickStillEnter(t *testing.T) {
	h := markHarness(t, markRows)
	x, y := at(t, h, "second link")
	h.clicked(x+2, y)
	if got := chosen(h); len(got) != 1 || got[0].Row != "l2" || got[0].ListKey != "enter" {
		t.Fatalf("the click on the text sent %+v", got)
	}
	if h.m.mode != modeTab {
		t.Fatalf("the click left mode %v", h.m.mode)
	}
}

// A list with no MarkKey draws the marks but a click on one is Enter.
func TestPluginListMarkClickWithoutMarkKey(t *testing.T) {
	h := listHarness(t, []protocol.ListRow{{ID: "r1", Text: "row 1", Mark: "·"}})
	openPicker(t, h)
	x, y := markAt(t, h, "row 1", "·")
	h.clicked(x, y)
	if got := chosen(h); len(got) != 1 || got[0].ListKey != "enter" {
		t.Fatalf("sent %+v", got)
	}
}

func TestPluginListMarkDrawn(t *testing.T) {
	h := markHarness(t, markRows)
	box, _, _ := h.m.pluginListBox()
	lines := strings.Split(ansi.Strip(box), "\n")
	// The mark ends each row, a cell in from the box's right edge, padded
	// to 2 cells: the pin is 2 wide, the dot 1 and a space.
	for i, want := range []string{"📌 │", "·  │", "   │"} {
		if l := lines[1+i]; !strings.HasSuffix(l, want) {
			t.Errorf("row %d %q doesn't end %q", i, l, want)
		}
	}
	h.press("j") // the selection off the first row, so its colours are its own
	buf := screenOfView(h)
	x, y := markAt(t, h, "first link", "📌")
	wantCell(t, buf, "the pin", x, y, h.m.decorationColour("accent"), nil)
	x, y = markAt(t, h, "second link", "·")
	wantCell(t, buf, "the dot", x, y, h.m.theme.Text, nil)

	// No row with a mark: no column, so the rows run to the edge as before.
	plain := listHarness(t, []protocol.ListRow{{ID: "r1", Text: strings.Repeat("x", 200)}})
	openPicker(t, plain)
	box, _, _ = plain.m.pluginListBox()
	if l := strings.Split(ansi.Strip(box), "\n")[1]; !strings.HasSuffix(l, "x… │") {
		t.Fatalf("a row with no marks %q", l)
	}
}

// A list opened and not yet moved keeps its highlight on the top row when
// newer rows arrive at the top, so Enter straight away picks the newest.
func TestPluginListUnmovedStaysOnTop(t *testing.T) {
	h := listHarness(t, pickerRows(3))
	openPicker(t, h)
	newer := append([]protocol.ListRow{{ID: "r0", Text: "row 0"}}, pickerRows(3)...)
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.picker", ListRows: newer})
	h.press("enter")
	if got := chosen(h); len(got) != 1 || got[0].Row != "r0" {
		t.Fatalf("sent %+v, want r0", got)
	}
	// Moved down and back up, it follows its row as before.
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.picker", ListRows: pickerRows(3)})
	openPicker(t, h)
	h.press("j", "k") // r1, moved
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.picker", ListRows: newer})
	h.press("enter")
	if got := chosen(h); len(got) != 1 || got[0].Row != "r1" {
		t.Fatalf("after moving sent %+v, want r1", got)
	}
}

// With a harness up the list is the harness's, not the session's under it.
func TestPluginListIsTheOpenHarnesss(t *testing.T) {
	h := mainWindow(t, "sd-616")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: markInfo})
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.pins", ListRows: []protocol.ListRow{
		{ID: "r1", Text: "the shell's link", Tab: "sh"}, {ID: "r2", Text: "the planner's link", Tab: "main"}}})
	openHarness(t, h, "main", "ctrl+shift+s")
	h.srv.take()
	openPicker(t, h)
	if got := h.srv.last(t, protocol.TypeListOpened).Tab; got != "main" {
		t.Errorf("the list opened for %q, want the harness", got)
	}
	if s := h.plain(); !strings.Contains(s, "the planner's link") || strings.Contains(s, "the shell's link") {
		t.Errorf("the list isn't the harness's:\n%s", s)
	}
	h.press("enter")
	if got := h.srv.last(t, protocol.TypeListChosen).Tab; got != "main" {
		t.Errorf("the row was chosen for %q, want the harness", got)
	}
}

// A project with nothing open has no links: not those of the session left
// behind in another one.
func TestPluginListWithNothingOpen(t *testing.T) {
	projects := append(findProjectsNow(), protocol.ProjectInfo{ID: "empty", Name: "Empty one"})
	h := col1Window(t, projects, findTabsNow(), "5k1")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: markInfo})
	h.server(protocol.Message{Type: protocol.TypeListRows, List: "x.pins", ListRows: []protocol.ListRow{{ID: "r1", Text: "5K1's link", Tab: "5k1"}}})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: findTabsNow(), Projects: projects, Project: "empty"})
	if !h.m.nothingOpen() {
		t.Fatal("something is open")
	}
	h.srv.take()
	openPicker(t, h)
	if got := h.srv.last(t, protocol.TypeListOpened).Tab; got != "" {
		t.Errorf("the list opened for %q, want none", got)
	}
	if strings.Contains(h.plain(), "5K1's link") {
		t.Error("the list shows a session in another project")
	}
}
