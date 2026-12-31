package server

import (
	"slices"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// labelDecoration is the manifest lines declaring tab.label.
const labelDecoration = "\n[[decorations]]\nslot = \"tab.label\"\n"

// A tab has one label: the latest plugin's replaces another's, and a
// plugin clearing a label it no longer has leaves the other's alone.
func TestLabelSlotOnePerTab(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"tabs.decorate"}, []string{"startup"}, map[string]any{}, labelDecoration+badgeSlot)
	installFakeWith(t, "other", []string{"tabs.decorate"}, []string{"startup"}, map[string]any{}, labelDecoration)
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	waitPlugin(t, srv, "other", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	decorate := func(id, tab, slot, text, style string) {
		t.Helper()
		if _, err := callAs(t, srv, id, "tab/decorate", map[string]any{"tab": tab, "slot": slot, "text": text, "style": style}); err != nil {
			t.Fatal(err)
		}
	}
	on := func(tab string) []protocol.Decoration {
		got, _ := decorationsOf(srv.tabsMessage(ts.List()), tab)
		return got
	}
	want := func(tab string, d ...protocol.Decoration) {
		t.Helper()
		if got := on(tab); !slices.Equal(got, d) {
			t.Fatalf("decorations %+v, want %+v", got, d)
		}
	}
	label := func(id, text, style string) protocol.Decoration {
		return protocol.Decoration{Plugin: id, Slot: "tab.label", Text: text, Style: style}
	}
	badge := protocol.Decoration{Plugin: "fake", Slot: "tab.badge", Text: "#4", Style: "muted"}

	decorate("fake", x, "tab.badge", "#4", "muted")
	decorate("fake", x, "tab.label", "✎ parked-long", "needs-you")
	want(x, badge, label("fake", "✎ parked", "needs-you"))
	decorate("other", y, "tab.label", "parked", "muted")
	decorate("other", x, "tab.label", "review", "accent")
	want(x, badge, label("other", "review", "accent"))
	// fake no longer has x's label: clearing it changes nothing.
	decorate("fake", x, "tab.label", "", "")
	want(x, badge, label("other", "review", "accent"))
	decorate("fake", x, "tab.label", "done", "done")
	want(x, badge, label("fake", "done", "done"))
	decorate("fake", x, "tab.label", "", "")
	want(x, badge)
	want(y, label("other", "parked", "muted"))
}

// A built-in's toast about a tab is titled as InOut's own are, with the
// tab's emoji and name and no plugin name; one about no tab is InOut's.
func TestBuiltinToastTitledLikeInOut(t *testing.T) {
	dir := setup(t)
	// The test binary's inout builtin echo answers as a plugin would.
	plugin.RegisterBuiltin(plugin.Builtin{ID: "echo", Manifest: []byte(`schema = 1
id = "echo"
name = "Echo"
version = "0.1.0"
api = 1
activation = ["startup"]
permissions = ["ui.notify"]
`)})
	t.Cleanup(func() { plugin.ForgetBuiltin("echo") })
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "echo", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	onY := windowOn(t, srv, y)

	if _, err := callAs(t, srv, "echo", "toast/show", map[string]any{"tab": x, "text": "line added"}); err != nil {
		t.Fatal(err)
	}
	if m := onY.next("the toast about x", isType(protocol.TypeToast)); m.Tab != x || m.Name != "" || m.Text != "line added" {
		t.Fatalf("toast %+v", m)
	}
	if _, err := callAs(t, srv, "echo", "toast/show", map[string]any{"text": "all done"}); err != nil {
		t.Fatal(err)
	}
	if m := onY.next("the toast about no tab", isType(protocol.TypeToast)); m.Tab != "" || m.Name != "InOut" || m.Text != "all done" {
		t.Fatalf("toast %+v", m)
	}
	got := srv.history.list()
	if len(got) != 2 {
		t.Fatalf("history %+v", got)
	}
	name := ts.Get(x).Record.Name
	if n := got[0]; n.Kind != protocol.NotifyInOut || n.Plugin != "InOut" || n.Tab != "" {
		t.Errorf("the toast about no tab is kept as %+v", n)
	}
	if n := got[1]; n.Kind != protocol.NotifyPlugin || n.Plugin != "" || n.Tab != x || n.Name != name {
		t.Errorf("the toast about x is kept as %+v", n)
	}
}

// Decisions is a built-in with a name of its own: its toasts are titled with it,
// which is how a window gives them their ◆ and leaves out one that says what a
// stuck session's card does.
func TestDecisionsToastKeepsItsName(t *testing.T) {
	dir := setup(t)
	srv, ts, _ := decisionsServer(t)
	x, y, _ := threeTabs(t, ts, dir)
	onY := windowOn(t, srv, y)
	for _, tab := range []string{x, ""} {
		if _, err := callAs(t, srv, "decisions", "toast/show", map[string]any{"tab": tab, "text": "Claude is waiting"}); err != nil {
			t.Fatal(err)
		}
		if m := onY.next("the toast", isType(protocol.TypeToast)); m.Tab != tab || m.Name != "Decisions" {
			t.Errorf("about %q: toast %+v", tab, m)
		}
		if n := srv.history.list()[0]; n.Kind != protocol.NotifyPlugin || n.Plugin != "Decisions" {
			t.Errorf("about %q: kept as %+v", tab, n)
		}
	}
}

// strip/say is InOut's own one-off line in the strip, shown in the windows
// on the tab and gone at their next key, as "Pinned 1 line" is.
func TestStripSay(t *testing.T) {
	dir := setup(t)
	installFake(t, "fake", []string{"ui.notify"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	onX := windowOn(t, srv, x)
	onY := windowOn(t, srv, y)

	if _, err := callAs(t, srv, "fake", "strip/say", map[string]any{"tab": x, "text": "Added to\nnotes\x1b[1m"}); err != nil {
		t.Fatal(err)
	}
	if m := onX.next("the line", isType(protocol.TypeInfo)); m.Text != "Added to notes" {
		t.Fatalf("info %+v", m)
	}
	onY.none("the line on another tab", 300*time.Millisecond, isType(protocol.TypeInfo))

	_, err := callAs(t, srv, "fake", "strip/say", map[string]any{"tab": "nope", "text": "x"})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
	_, err = callAs(t, srv, "fake", "strip/say", map[string]any{"tab": x, "text": "\x1b[1m\n"})
	wantCode(t, err, plugin.CodeBadParams, "")
}
