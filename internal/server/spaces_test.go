package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// spaceProgram writes its environment and folder to $INOUT_PLUGIN_DATA,
// named after its space and owner, then keeps running.
var spaceProgram = []string{"sh", "-c",
	`env > "$INOUT_PLUGIN_DATA/env-$INOUT_SPACE_ID-$INOUT_SPACE_OWNER"; pwd > "$INOUT_PLUGIN_DATA/pwd-$INOUT_SPACE_ID"; exec sleep 60`}

// notesSpace is a space of the plugin fake.
var notesSpace = plugin.Space{ID: "fake.notes", Title: "Notes", Icon: "✎", Command: spaceProgram}

// spaceEnv is what a space tab of fake is run with besides its own
// variables: a plugin folder and data folder of dir.
func spaceEnv(dir string) []string {
	return []string{"INOUT_PLUGIN_ID=fake", "INOUT_PLUGIN_DIR=" + dir, "INOUT_PLUGIN_DATA=" + dir}
}

// readSoon is file's text once it has some.
func readSoon(t *testing.T, file string) string {
	t.Helper()
	var text string
	eventually(t, 5*time.Second, filepath.Base(file), func() bool {
		b, err := os.ReadFile(file)
		text = string(b)
		return err == nil && strings.HasSuffix(text, "\n")
	})
	return text
}

func TestOpenSpaceStartsOnce(t *testing.T) {
	dir := setup(t)
	data := t.TempDir()
	ts := newTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	id := owner.Record.ID

	f, err := ts.OpenSpace(id, "fake", data, notesSpace, spaceEnv(data))
	if err != nil {
		t.Fatal(err)
	}
	r := f.Record
	if r.Space != "fake/fake.notes" || r.FloatOf != id || r.Kind != "command" || r.Name != "Notes" || !r.Renamed ||
		!slices.Equal(r.Argv, spaceProgram) {
		t.Fatalf("space tab %+v", r)
	}
	env := readSoon(t, filepath.Join(data, "env-fake.notes-"+id))
	for _, want := range []string{"INOUT_SPACE_OWNER=" + id, "INOUT_SPACE_ID=fake.notes", "INOUT_PLUGIN_ID=fake", "INOUT_TAB_ID=" + r.ID} {
		if !strings.Contains(env, want+"\n") {
			t.Errorf("its environment lacks %s:\n%s", want, env)
		}
	}
	// INOUT_SPACE_DIR is the folder of the tab it belongs to, where that
	// tab's floating terminal would start.
	if !strings.Contains(env, "INOUT_SPACE_DIR="+dir+"\n") && !strings.Contains(env, "INOUT_SPACE_DIR="+realPath(t, dir)+"\n") {
		t.Errorf("its environment's INOUT_SPACE_DIR isn't %s:\n%s", dir, env)
	}
	if pwd := strings.TrimSpace(readSoon(t, filepath.Join(data, "pwd-fake.notes"))); pwd != realPath(t, data) {
		t.Errorf("it runs in %s, want the plugin's folder %s", pwd, data)
	}

	again, err := ts.OpenSpace(id, "fake", data, notesSpace, spaceEnv(data))
	if err != nil || again.Record.ID != r.ID {
		t.Fatalf("opening it again gave %v, %v; want the same float", again, err)
	}
	if n := len(floatsOf(ts)); n != 1 {
		t.Fatalf("%d floats, want 1", n)
	}
	// Another space of the same owner is a space tab of its own.
	other := notesSpace
	other.ID, other.Title = "fake.record", "Claude"
	o, err := ts.OpenSpace(id, "fake", data, other, spaceEnv(data))
	if err != nil || o.Record.ID == r.ID || o.Record.Space != "fake/fake.record" {
		t.Fatalf("another space gave %+v, %v", o, err)
	}
	if _, err := ts.OpenSpace("nosuchtab", "fake", data, notesSpace, spaceEnv(data)); err == nil {
		t.Fatal("a space tab for no tab was made")
	}
	if _, err := ts.OpenSpace(r.ID, "fake", data, notesSpace, spaceEnv(data)); err == nil {
		t.Fatal("a space tab of a float was made")
	}
}

// A space tab that was closed but whose program hasn't ended yet (it
// ignores the hangup) isn't the space tab any more: opening the space
// again starts a new one, and space/close and space/hide don't find it.
func TestOpenSpaceAfterCloseStartsNew(t *testing.T) {
	dir := setup(t)
	data := t.TempDir()
	ts := newTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	id := owner.Record.ID
	stubborn := notesSpace
	stubborn.Command = []string{"sh", "-c", `trap "" HUP; echo $$ > "$INOUT_PLUGIN_DATA/pid-$INOUT_TAB_ID"; exec sleep 60`}

	first, err := ts.OpenSpace(id, "fake", data, stubborn, spaceEnv(data))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(readSoon(t, filepath.Join(data, "pid-"+first.Record.ID))))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) }) // it ignores the hangup
	ts.Close(first.Record.ID)
	if ts.Get(first.Record.ID) == nil {
		t.Fatal("the closed space tab went at once, though its program ignores the hangup")
	}
	if got := ts.spaceTab(id, "fake/fake.notes"); got != nil {
		t.Fatalf("spaceTab found the closed space tab %s", got.Record.ID)
	}

	again, err := ts.OpenSpace(id, "fake", data, stubborn, spaceEnv(data))
	if err != nil {
		t.Fatal(err)
	}
	if again.Record.ID == first.Record.ID {
		t.Fatal("opening the space again gave the closed space tab")
	}
	ts.mu.Lock()
	e := ts.tabs[again.Record.ID]
	hung := e == nil || e.hungUp
	ts.mu.Unlock()
	if hung {
		t.Fatal("the new space tab is hung up")
	}
	if got := ts.spaceTab(id, "fake/fake.notes"); got == nil || got.Record.ID != again.Record.ID {
		t.Fatalf("spaceTab gave %v, want the new space tab", got)
	}
}

// The server restarting leaves a space tab's program running, and the new
// server lists it as the same space tab of the same tab.
func TestSpaceSurvivesRestart(t *testing.T) {
	dir := setup(t)
	data := t.TempDir()
	first := newTabs(t)
	owner, _ := first.New("command", dir, "", []string{"sleep", "60"})
	f, err := first.OpenSpace(owner.Record.ID, "fake", data, notesSpace, spaceEnv(data))
	if err != nil {
		t.Fatal(err)
	}
	pid, _, _ := f.Term.Info()
	first.DetachAll()

	rec := savedRecord(t, f.Record.ID, func(store.TabRecord) bool { return true })
	if rec.Space != "fake/fake.notes" {
		t.Fatalf("saved %+v", rec)
	}
	second := newTabs(t)
	Start(second, saved(t))
	back := second.Get(f.Record.ID)
	if back == nil || back.Record.Space != "fake/fake.notes" || back.Record.FloatOf != owner.Record.ID || back.Record.Name != "Notes" {
		t.Fatalf("the space tab after the restart: %+v", back)
	}
	if p, _, _ := back.Term.Info(); p != pid {
		t.Fatalf("its program is %d, was %d", p, pid)
	}
	if again, err := second.OpenSpace(owner.Record.ID, "fake", data, notesSpace, spaceEnv(data)); err != nil || again.Record.ID != f.Record.ID {
		t.Fatalf("opening it after the restart gave %v, %v; want the same float", again, err)
	}
}

// A space tab whose program went with the machine restarting runs its
// program again, not a shell, as a pin's float shows its pin again.
func TestSpaceFloatAfterReboot(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, spacesManifest)
	data := t.TempDir()
	recs := []store.TabRecord{
		{ID: "o1", Kind: "command", Cwd: dir, Argv: []string{"sleep", "60"}, Order: 0},
		{ID: "f1", Kind: "command", Cwd: data, Argv: spaceProgram, Name: "Notes", Renamed: true,
			FloatOf: "o1", Space: "fake/fake.notes", Env: append(spaceEnv(data), "INOUT_SPACE_OWNER=o1", "INOUT_SPACE_ID=fake.notes"), Order: 1},
	}
	ts := newTabs(t)
	Start(ts, recs)
	back := ts.Get("f1")
	if back == nil || back.Record.Kind != "command" || back.Record.Space != "fake/fake.notes" || !slices.Equal(back.Record.Argv, spaceProgram) {
		t.Fatalf("the space tab after Start: %+v", back)
	}
	readSoon(t, filepath.Join(data, "env-fake.notes-o1"))
}

// setPluginEnabled turns plugin id on or off in plugins.json.
func setPluginEnabled(t *testing.T, id string, on bool) {
	t.Helper()
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		t.Fatal(err)
	}
	in := reg.Plugins[id]
	in.Enabled = on
	reg.Put(id, in)
	if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
		t.Fatal(err)
	}
}

// A space tab whose plugin was turned off doesn't run its program again
// after the machine restarted.
func TestStraySpaceNotRunAfterReboot(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, spacesManifest)
	setPluginEnabled(t, "fake", false)
	data := t.TempDir()
	recs := []store.TabRecord{
		{ID: "o1", Kind: "command", Cwd: dir, Argv: []string{"sleep", "60"}, Order: 0},
		{ID: "f1", Kind: "command", Cwd: data, Argv: spaceProgram, Name: "Notes", Renamed: true,
			FloatOf: "o1", Space: "fake/fake.notes", Env: append(spaceEnv(data), "INOUT_SPACE_OWNER=o1", "INOUT_SPACE_ID=fake.notes"), Order: 1},
		{ID: "f2", Kind: "command", Cwd: data, Argv: spaceProgram, Name: "Gone", Renamed: true,
			FloatOf: "o1", Space: "nobody/nobody.notes", Env: append(spaceEnv(data), "INOUT_SPACE_OWNER=o1", "INOUT_SPACE_ID=nobody.notes"), Order: 2},
	}
	ts := newTabs(t)
	Start(ts, recs)
	if ts.Get("f1") != nil || ts.Get("f2") != nil {
		t.Fatal("a space tab whose plugin is off or gone came back")
	}
	if ts.Get("o1") == nil {
		t.Fatal("its tab didn't come back")
	}
	time.Sleep(200 * time.Millisecond)
	for _, f := range []string{"env-fake.notes-o1", "env-nobody.notes-o1"} {
		if _, err := os.Stat(filepath.Join(data, f)); err == nil {
			t.Errorf("the program of a stray space tab ran (%s)", f)
		}
	}
}

// A space tab still running when its plugin is turned off is closed: when
// plugins load after a server restart, and when the plugins change.
func TestStraySpaceClosed(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, nil, map[string]any{}, spacesManifest)
	first := NewTabs(testSettings)
	srv := newServer(first, "test")
	go srv.readEvents()
	srv.loadPlugins()
	owner, err := first.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	f, err := srv.openSpace(owner.Record.ID, "fake.notes")
	if err != nil {
		t.Fatal(err)
	}
	srv.host.Stop()
	first.DetachAll()
	srv.close()

	setPluginEnabled(t, "fake", false)
	second := newTabs(t)
	srv2 := newServer(second, "test")
	t.Cleanup(srv2.close)
	go srv2.readEvents()
	srv2.loadPlugins()
	Start(second, saved(t))
	eventually(t, 5*time.Second, "the stray space tab to close", func() bool { return second.Get(f.Record.ID) == nil })
	if second.Get(owner.Record.ID) == nil {
		t.Fatal("its tab closed too")
	}

	// Turned on again and opened, then turned off while the server runs.
	setPluginEnabled(t, "fake", true)
	if reply := srv2.call(protocol.Message{Type: protocol.TypeCall, Op: "plugins-changed"}); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	g, err := srv2.openSpace(owner.Record.ID, "fake.notes")
	if err != nil {
		t.Fatal(err)
	}
	setPluginEnabled(t, "fake", false)
	if reply := srv2.call(protocol.Message{Type: protocol.TypeCall, Op: "plugins-changed"}); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	eventually(t, 5*time.Second, "the space tab to close", func() bool { return second.Get(g.Record.ID) == nil })
}

func TestSpaceClosesWithOwner(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	data := t.TempDir()
	f, err := ts.OpenSpace(owner.Record.ID, "fake", data, notesSpace, spaceEnv(data))
	if err != nil {
		t.Fatal(err)
	}
	ts.Close(owner.Record.ID)
	eventually(t, 5*time.Second, "the space tab to go", func() bool { return ts.Get(f.Record.ID) == nil })
}

// spacesManifest is manifest text declaring fake's space fake.notes, run
// by spaceProgram.
const spacesManifest = `
[[spaces]]
id = "fake.notes"
title = "Notes"
icon = "✎"
command = ["sh", "-c", "env > \"$INOUT_PLUGIN_DATA/env-$INOUT_SPACE_ID-$INOUT_SPACE_OWNER\"; exec sleep 60"]
`

// spaceTabOf is owner's float of space ("<plugin>/<space id>"), or nil.
func spaceTabOf(ts *Tabs, owner, space string) *Tab {
	for _, tab := range floatsOf(ts) {
		if tab.Record.FloatOf == owner && tab.Record.Space == space {
			return tab
		}
	}
	return nil
}

func TestSpaceOpenMethod(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, spacesManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	onX := windowOn(t, srv, x)

	if _, err := callAs(t, srv, "fake", "space/open", map[string]any{"tab": x, "space": "fake.notes"}); err != nil {
		t.Fatal(err)
	}
	f := spaceTabOf(ts, x, "fake/fake.notes")
	if f == nil {
		t.Fatal("no space tab was opened")
	}
	if f.Record.Cwd != paths.PluginDir("fake") || f.Record.Name != "Notes" {
		t.Fatalf("space tab %+v", f.Record)
	}
	env := readSoon(t, filepath.Join(paths.PluginData("fake"), "env-fake.notes-"+x))
	for _, want := range []string{"INOUT_PLUGIN_ID=fake", "INOUT_PLUGIN_DIR=" + paths.PluginDir("fake"), "INOUT_COLOUR_ACCENT="} {
		if !strings.Contains(env, want) {
			t.Errorf("its environment lacks %s", want)
		}
	}
	// The window A last typed in is on x, so it shows the space there.
	onX.next("the tabs with the space tab", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && slices.ContainsFunc(m.Tabs, func(i protocol.TabInfo) bool {
			return i.ID == f.Record.ID && i.Space == "fake/fake.notes" && i.FloatOf == x
		})
	})
	onX.next("the space to show", func(m protocol.Message) bool { return m.Type == protocol.TypeSpace && m.Tab == f.Record.ID })

	// Again: the same space tab. On y, with the window on x, it opens but
	// the window isn't moved.
	if _, err := callAs(t, srv, "fake", "space/open", map[string]any{"tab": x, "space": "fake.notes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := callAs(t, srv, "fake", "space/open", map[string]any{"tab": y, "space": "fake.notes"}); err != nil {
		t.Fatal(err)
	}
	var onY *Tab
	eventually(t, 5*time.Second, "y's space tab", func() bool { onY = spaceTabOf(ts, y, "fake/fake.notes"); return onY != nil })
	if n := len(floatsOf(ts)); n != 2 {
		t.Fatalf("%d floats, want 2", n)
	}
	onX.next("x's space to show again", func(m protocol.Message) bool { return m.Type == protocol.TypeSpace && m.Tab == f.Record.ID })
	onX.none("a second space message", 300*time.Millisecond, func(m protocol.Message) bool { return m.Type == protocol.TypeSpace })

	var perr *plugin.Error
	if _, err := callAs(t, srv, "fake", "space/open", map[string]any{"tab": f.Record.ID, "space": "fake.notes"}); !errors.As(err, &perr) || perr.Code != plugin.CodeNoSuchThing {
		t.Fatalf("space/open on a float: %v", err)
	}
	if _, err := callAs(t, srv, "fake", "space/open", map[string]any{"tab": x, "space": "fake.nothing"}); !errors.As(err, &perr) || perr.Code != plugin.CodeNoSuchThing {
		t.Fatalf("space/open of no space: %v", err)
	}
}

// popoverManifest declares fake's popover fake.pop beside its plain space fake.notes.
const popoverManifest = spacesManifest + `
[[spaces]]
id = "fake.pop"
title = "Peek"
kind = "popover"
width = 40
height = 8
command = ["sh", "-c", "exec sleep 60"]
`

func TestSpaceHideMethod(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, popoverManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	onX := windowOn(t, srv, x)
	onY := windowOn(t, srv, y)

	if _, err := callAs(t, srv, "fake", "space/open", map[string]any{"tab": x, "space": "fake.pop"}); err != nil {
		t.Fatal(err)
	}
	f := spaceTabOf(ts, x, "fake/fake.pop")
	if f == nil {
		t.Fatal("no popover tab was opened")
	}
	res, err := callAs(t, srv, "fake", "space/hide", map[string]any{"tab": x, "space": "fake.pop"})
	if err != nil || string(res) != "null" {
		t.Fatalf("space/hide gave %s, %v, want null", res, err)
	}
	for name, w := range map[string]*testClient{"x's window": onX, "y's window": onY} {
		w.next(name+" to be told to hide the popover", func(m protocol.Message) bool {
			return m.Type == protocol.TypeSpaceHide && m.Tab == f.Record.ID
		})
	}
	// Hiding is not closing: its program keeps running.
	time.Sleep(100 * time.Millisecond)
	if ts.Get(f.Record.ID) == nil || spaceTabOf(ts, x, "fake/fake.pop") == nil {
		t.Fatal("space/hide closed the popover's tab")
	}
}

func TestSpaceHideNotOpen(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, popoverManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	var perr *plugin.Error
	if _, err := callAs(t, srv, "fake", "space/hide", map[string]any{"tab": x, "space": "fake.pop"}); !errors.As(err, &perr) || perr.Code != plugin.CodeNoSuchThing {
		t.Fatalf("space/hide of a popover never opened: %v", err)
	}
}

func TestSpaceHideNotAPopover(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, popoverManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	if _, err := callAs(t, srv, "fake", "space/open", map[string]any{"tab": x, "space": "fake.notes"}); err != nil {
		t.Fatal(err)
	}
	var perr *plugin.Error
	if _, err := callAs(t, srv, "fake", "space/hide", map[string]any{"tab": x, "space": "fake.notes"}); !errors.As(err, &perr) || perr.Code != plugin.CodeNoSuchThing {
		t.Fatalf("space/hide of a plain space: %v", err)
	}
}

func TestSpaceCloseMethod(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, spacesManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	shell, err := ts.NewFloat(x, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := callAs(t, srv, "fake", "space/open", map[string]any{"tab": x, "space": "fake.notes"}); err != nil {
		t.Fatal(err)
	}
	f := spaceTabOf(ts, x, "fake/fake.notes")
	if f == nil {
		t.Fatal("no space tab was opened")
	}
	if _, err := callAs(t, srv, "fake", "space/close", map[string]any{"tab": x, "space": "fake.notes"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "the space tab to go", func() bool { return ts.Get(f.Record.ID) == nil })
	if ts.Get(shell.Record.ID) == nil || ts.Get(x) == nil {
		t.Fatal("closing the space tab closed more than it")
	}
	// Closing one that isn't open does nothing.
	if _, err := callAs(t, srv, "fake", "space/close", map[string]any{"tab": x, "space": "fake.notes"}); err != nil {
		t.Fatal(err)
	}
	var perr *plugin.Error
	if _, err := callAs(t, srv, "fake", "space/close", map[string]any{"tab": "nosuchtab", "space": "fake.notes"}); !errors.As(err, &perr) || perr.Code != plugin.CodeNoSuchThing {
		t.Fatalf("space/close on no tab: %v", err)
	}
}

// A window asks for a space tab with new: the one already open, or a new
// one.
func TestSpaceOverTheProtocol(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, spacesManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	c := windowOn(t, srv, x)
	c.send(protocol.Message{Type: protocol.TypeNew, FloatOf: x, Space: "fake.notes"})
	c.next("tabs with the space tab", func(m protocol.Message) bool {
		return m.Type == protocol.TypeTabs && slices.ContainsFunc(m.Tabs, func(i protocol.TabInfo) bool {
			return i.FloatOf == x && i.Space == "fake/fake.notes"
		})
	})
	c.send(protocol.Message{Type: protocol.TypeNew, FloatOf: x, Space: "fake.notes"})
	c.send(protocol.Message{Type: protocol.TypeNew, ID: "float-9", FloatOf: x, Space: "nobody.notes"})
	if m := c.next("an error", isType(protocol.TypeError)); m.ID != "float-9" {
		t.Fatalf("error %+v", m)
	}
	if n := len(floatsOf(ts)); n != 1 {
		t.Fatalf("%d floats, want 1", n)
	}
}

// A tab record says which of the plugin's own space tabs the tab has open,
// so the notes picker can leave a note alone while it's open in nvim.
func TestTabRecordSaysOpenSpaces(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", nil, []string{"startup"}, map[string]any{}, spacesManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	if _, err := ts.NewFloat(x, dir, false); err != nil { // a terminal isn't a space
		t.Fatal(err)
	}
	spaces := func(id, as string) []string {
		t.Helper()
		raw, err := callAs(t, srv, as, "tab/get", map[string]any{"tab": id})
		if err != nil {
			t.Fatal(err)
		}
		var rec struct {
			Spaces []string `json:"spaces"`
		}
		if err := json.Unmarshal(raw, &rec); err != nil || !strings.Contains(string(raw), `"spaces":[`) {
			t.Fatalf("tab/get gave %s", raw)
		}
		return rec.Spaces
	}
	if got := spaces(x, "fake"); len(got) != 0 {
		t.Fatalf("before opening: %v", got)
	}
	if _, err := callAs(t, srv, "fake", "space/open", map[string]any{"tab": x, "space": "fake.notes"}); err != nil {
		t.Fatal(err)
	}
	if got := spaces(x, "fake"); !slices.Equal(got, []string{"fake.notes"}) {
		t.Fatalf("with it open: %v", got)
	}
	if got := spaces(y, "fake"); len(got) != 0 {
		t.Fatalf("another tab: %v", got)
	}
	if got := spaces(x, "other"); len(got) != 0 {
		t.Fatalf("another plugin is told of it: %v", got)
	}
	raw, _ := callAs(t, srv, "fake", "tabs/list", nil)
	if !strings.Contains(string(raw), `"spaces":["fake.notes"]`) {
		t.Fatalf("tabs/list gave %s", raw)
	}
	if _, err := callAs(t, srv, "fake", "space/close", map[string]any{"tab": x, "space": "fake.notes"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "the space to close", func() bool { return len(spaces(x, "fake")) == 0 })
}

// Opening or closing a space tab changes its owner's record (its spaces),
// so the owner's tab/changed says so.
func TestSpaceOpenAndCloseChangeOwner(t *testing.T) {
	dir := setup(t)
	msgs := installFakeWith(t, "fake", []string{"tabs.read"}, []string{"startup"},
		map[string]any{"subscribe": []string{"tab/changed"}}, spacesManifest)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	x := tab.Record.ID
	quiet := func() {
		t.Helper()
		// Until nothing else about x has changed for a second, so what
		// follows is the space's doing.
		n := -1
		eventually(t, 10*time.Second, "x to settle", func() bool {
			now := len(heard(msgs, "tab/changed"))
			if now == n {
				return true
			}
			n = now
			time.Sleep(time.Second)
			return false
		})
	}
	changed := func(from int, want []string) func() bool {
		return func() bool {
			for _, p := range heard(msgs, "tab/changed")[from:] {
				r, _ := p["tab"].(map[string]any)
				if r["id"] != x {
					continue
				}
				var got []string
				for _, s := range r["spaces"].([]any) {
					got = append(got, s.(string))
				}
				if slices.Equal(got, want) {
					return true
				}
			}
			return false
		}
	}
	quiet()
	before := len(heard(msgs, "tab/changed"))
	if _, err := callAs(t, srv, "fake", "space/open", map[string]any{"tab": x, "space": "fake.notes"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "tab/changed with the space open", changed(before, []string{"fake.notes"}))
	quiet()
	before = len(heard(msgs, "tab/changed"))
	f := spaceTabOf(ts, x, "fake/fake.notes")
	ts.Close(f.Record.ID) // as its program exiting, or the prefix then x
	eventually(t, 5*time.Second, "tab/changed with the space closed", changed(before, nil))

	for _, p := range heard(msgs, "tab/changed") {
		if tabOf(p) == f.Record.ID {
			t.Fatalf("a space tab was told of: %v", p)
		}
	}
}
