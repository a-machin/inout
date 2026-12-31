package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
)

// clicks is a fake of the program that shows notifications to click. can is
// whether it's there.
type clicks struct {
	can bool
	got []note
}

func (c *clicks) show(n note) bool {
	if c.can {
		c.got = append(c.got, n)
	}
	return c.can
}

// With clicking on, a session's notification says whose it is, so a click can go
// there, and nothing else is shown for it.
func TestANotificationToClickHasItsSession(t *testing.T) {
	srv, ts, n, id, _ := notifyServer(t, true)
	c := &clicks{can: true}
	srv.clickable = c.show
	set := ts.cfg()
	set.Notifications.Click = true
	ts.setSettings(set)
	pid := pidOf(ts, id)
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1"})
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", Message: "May I?"})
	want := []note{{title: notifyTitle, text: who(ts, id) + " needs you: May I?", tab: id}}
	if !slices.Equal(c.got, want) || len(n.take()) != 0 {
		t.Fatalf("shown to click: %+v, want %+v", c.got, want)
	}

	// Without the program it comes as it always did.
	c.can, c.got = false, nil
	mustTake(t, ts, id, pid, claude.Event{Name: "Stop", SessionID: "s1"})
	if got := n.take(); len(got) != 1 || !strings.Contains(got[0], "has finished") {
		t.Fatalf("with nothing to click with: %q", got)
	}

	// Off, the program isn't asked.
	c.can = true
	set.Notifications.Click = false
	ts.setSettings(set)
	mustTake(t, ts, id, pid, claude.Event{Name: "Notification", SessionID: "s1", Message: "And now?"})
	if len(c.got) != 0 || len(n.take()) != 1 {
		t.Fatalf("with clicking off it was shown to click: %+v", c.got)
	}
}

// A notification about a project's session names the project.
func TestANotificationNamesTheProject(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "a")
	n := &notified{}
	srv.notify = n.notify
	set := ts.cfg()
	set.Notify, set.Notifications = true, everyKind
	ts.setSettings(set)
	p, err := srv.work.Create("Kiln timer", "", srv.now())
	must(t, err)
	srv.tellDesktop(ids["a"], p.ID, "a has finished")
	srv.tellDesktop(ids["a"], "", "a has finished")
	if got, want := n.take(), []string{"InOut · Kiln timer: a has finished", "InOut: a has finished"}; !slices.Equal(got, want) {
		t.Fatalf("notified %q, want %q", got, want)
	}
}

// A click goes to the session in the window last used, and says how to bring
// that window to the front.
func TestAClickGoesToTheSession(t *testing.T) {
	srv, _, ids, _ := callServer(t, "a", "b")
	const url = "warp://session/0123456789abcdef0123456789abcdef"
	click := func(tab string) (protocol.Front, string) {
		t.Helper()
		raw, fail := opCallAny(t, srv, "notification-clicked", "", map[string]string{"id": tab})
		var at protocol.Front
		if fail == "" {
			must(t, json.Unmarshal(raw, &at))
		}
		return at, fail
	}
	if _, fail := click(ids["b"]); !strings.Contains(fail, "no InOut window is open") {
		t.Fatalf("with no window a click said %q", fail)
	}
	w := pipeClient(t, srv)
	w.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version, Front: &protocol.Front{URL: url, App: "dev.warp.Warp-Stable"}})
	w.next("welcome", isType(protocol.TypeWelcome))
	w.show(ids["a"], 80, 24, ids["a"])
	w.next("a's screen", isType(protocol.TypeScreen))
	at, fail := click(ids["b"])
	if fail != "" || at != (protocol.Front{URL: url, App: "dev.warp.Warp-Stable"}) {
		t.Fatalf("the click said %+v, %q", at, fail)
	}
	w.next("the window going there", func(m protocol.Message) bool { return m.Focused == ids["b"] })
	// One whose session has closed still brings the window up.
	if at, fail := click("gone"); fail != "" || at.URL != url {
		t.Fatalf("a click on a closed session's said %+v, %q", at, fail)
	}
}

// What a window says of itself is opened by a click, so only a terminal's own
// address and an app's id are kept.
func TestOnlyATerminalsAddressIsOpened(t *testing.T) {
	good := protocol.Front{URL: "warppreview://session/0123456789abcdef0123456789abcdef", App: "com.example.Term-2"}
	if got := frontOf(&good); got != good {
		t.Errorf("%+v became %+v", good, got)
	}
	for _, bad := range []protocol.Front{{URL: "https://example.com"}, {URL: "file:///tmp/run.command"}, {URL: "warp://action/new_tab?path=/tmp"},
		{URL: "warp://session/0123456789abcdef0123456789abcdef\n-a"}, {App: "-a Till"}, {App: "../till"}, {App: "com.example\nx"}} {
		if got := frontOf(&bad); got != (protocol.Front{}) {
			t.Errorf("%+v was kept as %+v", bad, got)
		}
	}
	if got := frontOf(nil); got != (protocol.Front{}) {
		t.Errorf("an older window gave %+v", got)
	}
}

// What's run says the text on its input, where nothing in it is taken for an
// option, and the click runs InOut with every odd character quoted.
func TestClickCommand(t *testing.T) {
	args := clickArgs(note{title: "InOut · Kiln timer", text: "-remove ALL", sound: "Glass", tab: "ab12"}, "/opt/in out/inout", "/tmp/it's/inout.sock")
	want := []string{"-title", "InOut · Kiln timer", "-group", "inout-ab12", "-execute",
		`INOUT_SOCKET='/tmp/it'\''s/inout.sock' '/opt/in out/inout' notification-clicked ab12`, "-sound", "Glass"}
	if !slices.Equal(args, want) {
		t.Errorf("args are %q\nwant %q", args, want)
	}
}

// Turning it on shows one to click, or says what's missing.
func TestTurningClicksOnShowsOne(t *testing.T) {
	srv, ts, n, _, _ := notifyServer(t, true)
	c := &clicks{can: true}
	srv.clickable = c.show
	set := ts.cfg()
	set.Notifications.Click = true
	srv.useSettings(set, nil, false)
	if len(c.got) != 1 || c.got[0].text != clickTry || len(n.take()) != 0 {
		t.Fatalf("turning it on showed %+v", c.got)
	}
	set.Scrollback++
	srv.useSettings(set, nil, false)
	if len(c.got) != 1 {
		t.Fatalf("another setting showed %+v", c.got[1:])
	}
	set.Notifications.Click = false
	srv.useSettings(set, nil, false)
	c.can = false
	set.Notifications.Click = true
	srv.useSettings(set, nil, false)
	if got := n.take(); !slices.Equal(got, []string{"InOut: " + clickMissing}) {
		t.Fatalf("with nothing to click with it said %q", got)
	}
}
