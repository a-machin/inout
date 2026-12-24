package server

import (
	"maps"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// pinAnswer is the pins call's answer.
type pinAnswer struct {
	Tab  string
	Text string
	Cut  bool
	Undo string
	Pin  pinShown
	Pins []pinShown
}

// pinCall asks for action as tab caller, and gives why it was refused.
func pinCall(t *testing.T, srv *Server, action, caller string, args map[string]any, out any) string {
	t.Helper()
	with := map[string]any{"action": action}
	maps.Copy(with, args)
	return boardCall(t, srv, "pins", caller, with, out)
}

func TestASessionsOwnPins(t *testing.T) {
	srv, ts, dir := forumServer(t)
	ts.setSettings(settings.Settings{Shell: "/bin/sh", Scrollback: 1000, View: []string{"/usr/bin/tail", "-f"}})
	me, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	other, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	var got pinAnswer
	call := func(op string, args map[string]any) string {
		t.Helper()
		return pinCall(t, srv, op, me, args, &got)
	}
	if fail := call("add", map[string]any{"text": "The plan\nstep one\n"}); fail != "" || got.Tab != me || got.Pin.First != "The plan" || got.Pin.Lines != 2 {
		t.Fatalf("%+v %q", got, fail)
	}
	id := got.Pin.ID
	call("add", map[string]any{"text": "Second"})
	// Newest first, as Ash's list has them.
	if fail := call("list", nil); fail != "" || len(got.Pins) != 2 || got.Pins[0].First != "Second" || got.Pins[1].ID != id || got.Pins[1].Open != "" {
		t.Fatalf("%+v %q", got, fail)
	}
	if fail := call("list", map[string]any{"id": id}); fail != "" || got.Text != "The plan\nstep one\n" || got.Cut {
		t.Errorf("%+v %q", got, fail)
	}
	if fail := call("open", map[string]any{"id": id}); fail != "" || ts.Get(got.Pin.Open) == nil || ts.Get(got.Pin.Open).Record.FloatOf != me {
		t.Fatalf("%+v %q", got, fail)
	}
	open := got.Pin.Open
	if call("list", nil); got.Pins[1].Open != open {
		t.Errorf("it isn't said to be open: %+v", got)
	}
	if fail := call("remove", map[string]any{"id": id}); fail != "" || got.Pin.ID != id || got.Undo == "" {
		t.Errorf("%+v %q", got, fail)
	}
	if call("list", nil); len(got.Pins) != 1 {
		t.Errorf("%+v", got)
	}
	// It goes back where it was, once.
	if fail := call("restore", map[string]any{"id": id}); fail != "" || got.Pin.ID != id {
		t.Errorf("%+v %q", got, fail)
	}
	if call("list", nil); len(got.Pins) != 2 || got.Pins[1].ID != id {
		t.Errorf("%+v", got)
	}
	if fail := call("restore", map[string]any{"id": id}); fail == "" {
		t.Error("put back twice")
	}
	for op, args := range map[string]map[string]any{
		"list": {"id": "nosuch"}, "open": {"id": "nosuch"}, "remove": {"id": "nosuch"}, "restore": {"id": "nosuch"}, "add": {"text": "x", "id": id}, "bin": nil, "": {"text": "x"},
	} {
		if call(op, args) == "" {
			t.Errorf("%s took %v", op, args)
		}
	}
	// Another session's are not its to see or change.
	for _, op := range []string{"list", "add", "open", "remove", "restore"} {
		if fail := call(op, map[string]any{"tab": other, "id": id, "text": "x"}); !strings.Contains(fail, "main agent") {
			t.Errorf("%s on another session: %q", op, fail)
		}
	}
}

// What Ash deletes himself is not kept to be put back.
func TestAPinAshDeletesIsGone(t *testing.T) {
	srv, ts, dir := forumServer(t)
	me, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	var got pinAnswer
	pinCall(t, srv, "add", me, map[string]any{"text": "x"}, &got)
	ts.RemovePin(me, got.Pin.ID)
	if fail := pinCall(t, srv, "restore", me, map[string]any{"id": got.Pin.ID}, nil); fail == "" {
		t.Error("it came back")
	}
}

func TestAMainAgentsPinsReachAnySession(t *testing.T) {
	srv, ts, dir := forumServer(t)
	main, _ := mainTab(t, ts, dir, claude.Done)
	if err := srv.work.SetMain("ab-616", main); err != nil {
		t.Fatal(err)
	}
	other, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	float, _ := sessionTab(t, ts, dir, "", claude.Done)
	ts.update(float, func(r *store.TabRecord) bool { r.FloatOf, r.ProjectID, r.Title = main, "", ""; return true })
	var got pinAnswer
	if fail := pinCall(t, srv, "add", main, map[string]any{"tab": other, "text": "For you"}, &got); fail != "" || got.Tab != other {
		t.Fatalf("%+v %q", got, fail)
	}
	id := got.Pin.ID
	if fail := pinCall(t, srv, "list", float, map[string]any{"tab": other}, nil); !strings.Contains(fail, "main agent") {
		t.Errorf("a float over a main agent: %q", fail)
	}
	// The float's own are those of the tab it's over.
	if fail := pinCall(t, srv, "add", float, map[string]any{"text": "From the float"}, &got); fail != "" || got.Tab != main {
		t.Errorf("%+v %q", got, fail)
	}
	if fail := pinCall(t, srv, "remove", main, map[string]any{"tab": other, "id": id}, nil); fail != "" {
		t.Error(fail)
	}
	// The session has its own back only when it's asked for there.
	if fail := pinCall(t, srv, "restore", main, map[string]any{"id": id}, nil); fail == "" {
		t.Error("another tab's pin was put on this one")
	}
	if fail := pinCall(t, srv, "restore", other, map[string]any{"id": id}, &got); fail != "" || got.Tab != other {
		t.Errorf("%+v %q", got, fail)
	}
}

func TestALongPinIsCut(t *testing.T) {
	srv, ts, dir := forumServer(t)
	me, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	var got pinAnswer
	pinCall(t, srv, "add", me, map[string]any{"text": strings.Repeat("é", maxPinRead+1)}, &got)
	if fail := pinCall(t, srv, "list", me, map[string]any{"id": got.Pin.ID}, &got); fail != "" || !got.Cut || got.Text != strings.Repeat("é", maxPinRead) {
		t.Errorf("cut %v, %d long, %q", got.Cut, len(got.Text), fail)
	}
}
