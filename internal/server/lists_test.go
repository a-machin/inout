package server

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// pickerList is manifest text declaring the list fake.picker, with a key
// that keeps it open, and a command that drops it.
const pickerList = `
[[commands]]
id = "fake.pick"
title = "Notes picker"
list = "fake.picker"

[[lists]]
id = "fake.picker"
title = "Notes"
empty = "No notes yet"
groups = [{ id = "urls", label = "URLs" }]

[[lists.keys]]
key = "d"
label = "delete"
stay = true
`

// isRows matches the rows of list id.
func isRows(id string) func(protocol.Message) bool {
	return func(m protocol.Message) bool { return m.Type == protocol.TypeListRows && m.List == id }
}

// listServer is a server with the fake plugin, declaring fake.picker, running.
func listServer(t *testing.T, script map[string]any) (*Server, *Tabs, string) {
	t.Helper()
	msgs := installFakeWith(t, "fake", nil, []string{"startup"}, script, pickerList)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	return srv, ts, msgs
}

func setRows(t *testing.T, srv *Server, rows []map[string]any) error {
	t.Helper()
	_, err := callAs(t, srv, "fake", "list/set", map[string]any{"list": "fake.picker", "rows": rows})
	return err
}

func TestListSetSendsRows(t *testing.T) {
	setup(t)
	srv, _, _ := listServer(t, map[string]any{})
	c := pipeClient(t, srv)
	c.hello()
	c.next("no rows yet", isRows("fake.picker"))

	long := strings.Repeat("x", 300)
	if err := setRows(t, srv, []map[string]any{
		{"id": "n1", "text": "inout\x1b[31m red\nnotes", "detail": "~/inout", "when": 1733400000, "style": "accent", "project": "/home/me/inout", "new": true},
		{"id": "n2", "text": long},
		{"id": "n3", "text": "pinned", "tab": "t1", "mark": "📌", "markStyle": "accent"},
		{"id": "n4", "text": "cut", "mark": "📌\x1b[31mx"},
		{"id": "n5", "text": "grouped", "group": "urls"},
	}); err != nil {
		t.Fatal(err)
	}
	got := c.next("the rows", isRows("fake.picker"))
	want := []protocol.ListRow{
		{ID: "n1", Text: "inout red notes", Detail: "~/inout", When: 1733400000000, Style: "accent", Project: "/home/me/inout", New: true},
		{ID: "n2", Text: pluginText(long)},
		{ID: "n3", Text: "pinned", Tab: "t1", Mark: "📌", MarkStyle: "accent"},
		{ID: "n4", Text: "cut", Mark: "📌"}, // 3 cells cut to 2, with no escape codes
		{ID: "n5", Text: "grouped", Group: "urls"},
	}
	if !reflect.DeepEqual(got.ListRows, want) {
		t.Fatalf("rows %+v\nwant %+v", got.ListRows, want)
	}
	// when comes in unix seconds and goes to windows in milliseconds: a
	// December 2024 date, not one in January 1970.
	if at := time.UnixMilli(got.ListRows[0].When).UTC(); at.Year() != 2024 || at.Month() != time.December || at.Day() != 5 {
		t.Fatalf("when drew %v", at)
	}
	if n := len([]rune(got.ListRows[1].Text)); n > 200 {
		t.Fatalf("text kept %d characters", n)
	}

	// What it refuses: too many rows, a row with no id or the same id twice,
	// a style the decorations don't have.
	many := make([]map[string]any, 501)
	for i := range many {
		many[i] = map[string]any{"id": fmt.Sprint(i), "text": "x"}
	}
	wantCode(t, setRows(t, srv, many), plugin.CodeBadParams, "")
	wantCode(t, setRows(t, srv, []map[string]any{{"text": "x"}}), plugin.CodeBadParams, "")
	wantCode(t, setRows(t, srv, []map[string]any{{"id": "a"}, {"id": "a"}}), plugin.CodeBadParams, "")
	wantCode(t, setRows(t, srv, []map[string]any{{"id": "a", "style": "loud"}}), plugin.CodeBadParams, "")
	wantCode(t, setRows(t, srv, []map[string]any{{"id": "a", "mark": "x", "markStyle": "loud"}}), plugin.CodeBadParams, "")
	wantCode(t, setRows(t, srv, []map[string]any{{"id": "a", "group": "files"}}), plugin.CodeBadParams, "")

	// list/close closes it in every window.
	if _, err := callAs(t, srv, "fake", "list/close", map[string]any{"list": "fake.picker"}); err != nil {
		t.Fatal(err)
	}
	c.next("the list closed", func(m protocol.Message) bool { return m.Type == protocol.TypeListClose && m.List == "fake.picker" })
}

func TestListRowsToNewWindow(t *testing.T) {
	setup(t)
	srv, _, _ := listServer(t, map[string]any{})
	if err := setRows(t, srv, []map[string]any{{"id": "n1", "text": "one"}}); err != nil {
		t.Fatal(err)
	}
	c := pipeClient(t, srv)
	c.hello()
	got := c.next("the rows", isRows("fake.picker"))
	if want := []protocol.ListRow{{ID: "n1", Text: "one"}}; !reflect.DeepEqual(got.ListRows, want) {
		t.Fatalf("rows %+v", got.ListRows)
	}
}

func TestListChosenReachesPlugin(t *testing.T) {
	dir := setup(t)
	srv, ts, msgs := listServer(t, map[string]any{})
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := setRows(t, srv, []map[string]any{{"id": "n1", "text": "one"}}); err != nil {
		t.Fatal(err)
	}
	c := pipeClient(t, srv)
	c.hello()
	c.next("the rows", isRows("fake.picker"))
	id := tab.Record.ID
	c.send(protocol.Message{Type: protocol.TypeListChosen, List: "fake.picker", Row: "n1", ListKey: "enter", Tab: id})
	c.send(protocol.Message{Type: protocol.TypeListChosen, List: "fake.picker", Row: "n1", ListKey: "d", Tab: id})
	// Ignored: a key the list hasn't, a row it hasn't, a list nobody has.
	c.send(protocol.Message{Type: protocol.TypeListChosen, List: "fake.picker", Row: "n1", ListKey: "q", Tab: id})
	c.send(protocol.Message{Type: protocol.TypeListChosen, List: "fake.picker", Row: "gone", ListKey: "enter", Tab: id})
	c.send(protocol.Message{Type: protocol.TypeListChosen, List: "other.list", Row: "n1", ListKey: "enter", Tab: id})
	eventually(t, 5*time.Second, "list/chosen twice", func() bool { return len(heard(msgs, "list/chosen")) >= 2 })
	time.Sleep(200 * time.Millisecond)
	got := heard(msgs, "list/chosen")
	window := onlyWindow(t, srv)
	want := []map[string]any{
		{"list": "fake.picker", "row": "n1", "key": "enter", "tab": id, "window": window},
		{"list": "fake.picker", "row": "n1", "key": "d", "tab": id, "window": window},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("list/chosen %v\nwant %v", got, want)
	}
}

// A window waiting for the tab a row goes to hears which it is as the plugin
// goes there, before it's moved, and hears of a row that has gone.
func TestListChosenAnswersWithItsTab(t *testing.T) {
	dir := setup(t)
	srv, ts, msgs := listServer(t, map[string]any{})
	a, b, _ := threeTabs(t, ts, dir)
	if err := setRows(t, srv, []map[string]any{{"id": "n1", "text": "one"}}); err != nil {
		t.Fatal(err)
	}
	w := windowOn(t, srv, a)
	w.send(protocol.Message{Type: protocol.TypeListChosen, ID: "ask-1", List: "fake.picker", Row: "n1", ListKey: "enter", Tab: a})
	eventually(t, 5*time.Second, "list/chosen", func() bool { return len(heard(msgs, "list/chosen")) == 1 })
	ask, _ := heard(msgs, "list/chosen")[0]["ask"].(string)
	if ask == "" {
		t.Fatalf("no ask in %v", heard(msgs, "list/chosen"))
	}
	if _, err := callMethod(t, srv, "tab/goto", map[string]any{"tab": b, "ask": ask}); err != nil {
		t.Fatal(err)
	}
	got := w.next("the answer or the move", func(m protocol.Message) bool {
		return m.Type == protocol.TypeNew || m.Type == protocol.TypeScreen && m.Focused == b
	})
	if got.Type != protocol.TypeNew || got.ID != "ask-1" || got.Tab != b {
		t.Fatalf("first %+v", got)
	}
	w.next("the move", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Focused == b })

	// It's this window that goes, though another has been used since, and the
	// plugin can say that nothing came of it.
	windowOn(t, srv, b)
	if _, err := callMethod(t, srv, "tab/goto", map[string]any{"tab": a, "ask": ask}); err != nil {
		t.Fatal(err)
	}
	w.next("the move back", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Focused == a })
	if _, err := callMethod(t, srv, "tab/goto", map[string]any{"tab": "", "ask": ask}); err != nil {
		t.Fatal(err)
	}
	w.next("that nothing came", func(m protocol.Message) bool { return m.Type == protocol.TypeError && m.ID == "ask-1" })

	w.send(protocol.Message{Type: protocol.TypeListChosen, ID: "ask-2", List: "fake.picker", Row: "gone", ListKey: "enter", Tab: b})
	w.next("that it's gone", func(m protocol.Message) bool { return m.Type == protocol.TypeError && m.ID == "ask-2" })
}

// A window dropping a list tells its plugin, with the tab it was dropped on
// (a float's own tab, as list/chosen does); a list nobody has is ignored.
func TestListOpenedReachesPlugin(t *testing.T) {
	dir := setup(t)
	srv, ts, msgs := listServer(t, map[string]any{})
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := pipeClient(t, srv)
	c.hello()
	c.next("the rows", isRows("fake.picker"))
	id := tab.Record.ID
	c.send(protocol.Message{Type: protocol.TypeListOpened, List: "other.list", Tab: id})
	c.send(protocol.Message{Type: protocol.TypeListOpened, List: "fake.picker", Tab: id})
	eventually(t, 5*time.Second, "list/opened", func() bool { return len(heard(msgs, "list/opened")) >= 1 })
	time.Sleep(200 * time.Millisecond)
	got := heard(msgs, "list/opened")
	want := []map[string]any{{"list": "fake.picker", "tab": id, "window": onlyWindow(t, srv)}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("list/opened %v\nwant %v", got, want)
	}
}

// onlyWindow is the name of srv's one window.
func onlyWindow(t *testing.T, srv *Server) string {
	t.Helper()
	ws := srv.windows()
	if len(ws) != 1 {
		t.Fatalf("%d windows", len(ws))
	}
	return ws[0].name
}

func TestListClearedWhenPluginStops(t *testing.T) {
	setup(t)
	srv, _, _ := listServer(t, map[string]any{})
	c := pipeClient(t, srv)
	c.hello()
	c.next("no rows yet", isRows("fake.picker"))
	if err := setRows(t, srv, []map[string]any{{"id": "n1", "text": "one"}}); err != nil {
		t.Fatal(err)
	}
	c.next("the rows", func(m protocol.Message) bool { return isRows("fake.picker")(m) && len(m.ListRows) == 1 })

	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		t.Fatal(err)
	}
	reg.Remove("fake")
	if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
		t.Fatal(err)
	}
	if reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: "plugins-changed"}); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	c.next("the rows cleared", func(m protocol.Message) bool { return isRows("fake.picker")(m) && len(m.ListRows) == 0 })
	srv.plugMu.Lock()
	left := len(srv.lists)
	srv.plugMu.Unlock()
	if left != 0 {
		t.Fatalf("%d lists kept after the plugin went", left)
	}
	later := pipeClient(t, srv)
	later.hello()
	later.none("rows of a plugin that has gone", 300*time.Millisecond, func(m protocol.Message) bool {
		return isRows("fake.picker")(m) && len(m.ListRows) > 0
	})
}

func TestListSetRefusesUnknownList(t *testing.T) {
	setup(t)
	installFakeWith(t, "other", nil, []string{"startup"}, map[string]any{}, "")
	srv, _, _ := listServer(t, map[string]any{})
	_, err := callAs(t, srv, "fake", "list/set", map[string]any{"list": "fake.nope", "rows": []any{}})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
	// Another plugin's list is refused just the same.
	_, err = callAs(t, srv, "other", "list/set", map[string]any{"list": "fake.picker", "rows": []any{}})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
	_, err = callAs(t, srv, "other", "list/close", map[string]any{"list": "fake.picker"})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
}

// list/set's note goes to the windows cleaned and cut, and to a window that
// connects later; rows without one clear it.
func TestListSetNote(t *testing.T) {
	setup(t)
	srv, _, _ := listServer(t, map[string]any{})
	c := pipeClient(t, srv)
	c.hello()
	c.next("no rows yet", isRows("fake.picker"))
	rows := []map[string]any{{"id": "n1", "text": "one"}}
	if _, err := callAs(t, srv, "fake", "list/set", map[string]any{"list": "fake.picker", "rows": rows, "note": "2\x1b[31m new\n" + strings.Repeat("x", 40)}); err != nil {
		t.Fatal(err)
	}
	want := "2 new " + strings.Repeat("x", 24)
	if got := c.next("the rows", isRows("fake.picker")); got.ListNote != want {
		t.Fatalf("note %q, want %q", got.ListNote, want)
	}
	later := pipeClient(t, srv)
	later.hello()
	if got := later.next("the rows on hello", isRows("fake.picker")); got.ListNote != want {
		t.Fatalf("a new window's note %q", got.ListNote)
	}
	if err := setRows(t, srv, rows); err != nil {
		t.Fatal(err)
	}
	if got := c.next("the rows again", isRows("fake.picker")); got.ListNote != "" {
		t.Fatalf("the note stayed: %q", got.ListNote)
	}
}
