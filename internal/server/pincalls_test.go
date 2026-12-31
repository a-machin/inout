package server

import (
	"encoding/json"
	"maps"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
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
	// Newest first, as the user's list has them.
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

// What the user deletes themselves is not kept to be put back.
func TestAPinTheUserDeletesIsGone(t *testing.T) {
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
	other, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	float, _ := sessionTab(t, ts, dir, "", claude.Done)
	ts.update(float, func(r *store.TabRecord) bool {
		r.FloatOf, r.ProjectID, r.Title, r.Role = main, "", "", roles.Harness
		return true
	})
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

func TestARestoredPinGoesBackInItsPlace(t *testing.T) {
	srv, ts, dir := forumServer(t)
	me, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	ids := map[string]string{}
	do := func(action, name string) {
		t.Helper()
		args := map[string]any{"id": ids[name]}
		if action == "add" {
			args = map[string]any{"text": name}
		}
		var got pinAnswer
		if fail := pinCall(t, srv, action, me, args, &got); fail != "" {
			t.Fatalf("%s %s: %s", action, name, fail)
		}
		ids[name] = got.Pin.ID
	}
	order := func(want string) {
		t.Helper()
		got := ""
		for _, p := range ts.Get(me).Record.Pins {
			got += p.Text
		}
		if got != want {
			t.Errorf("order %s, want %s", got, want)
		}
	}
	do("add", "A")
	do("add", "B")
	do("add", "C")
	do("remove", "B")
	do("restore", "B")
	order("ABC")
	do("remove", "C")
	do("remove", "B")
	do("restore", "C")
	do("restore", "B")
	order("ABC")
	// Even one made in the same moment as the one that was removed.
	ts.update(me, func(r *store.TabRecord) bool {
		r.Pins = slices.Clone(r.Pins)
		r.Pins[2].At = time.Now().Add(time.Minute).UnixMilli()
		return true
	})
	do("remove", "C")
	do("add", "D")
	do("restore", "C")
	order("ABCD")
}

func TestHowManyPinsAreKept(t *testing.T) {
	srv, ts, dir := forumServer(t)
	me, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	var ids []string
	add := func(n int) string {
		var got pinAnswer
		fail := pinCall(t, srv, "add", me, map[string]any{"text": strconv.Itoa(n)}, &got)
		ids = append(ids, got.Pin.ID)
		return fail
	}
	by := func(action string, n int) string {
		return pinCall(t, srv, action, me, map[string]any{"id": ids[n]}, nil)
	}
	for n := range maxPins {
		if fail := add(n); fail != "" {
			t.Fatal(fail)
		}
	}
	if fail := add(maxPins); !strings.Contains(fail, "remove one first") {
		t.Errorf("one too many: %q", fail)
	}
	for n := range maxUnpinned + 1 {
		if fail := by("remove", n); fail != "" {
			t.Fatal(fail)
		}
	}
	if by("restore", 0) == "" || by("restore", 1) != "" {
		t.Error("the last 20 removed are the ones kept")
	}
	// One there's no room for is kept for when there is.
	for n := len(ts.Get(me).Record.Pins); n < maxPins; n++ {
		add(n)
	}
	if fail := by("restore", 2); !strings.Contains(fail, "remove one first") {
		t.Errorf("restored to a full tab: %q", fail)
	}
	if by("remove", 50) != "" || by("restore", 2) != "" {
		t.Error("it can't be put back once there's room")
	}
}

// A tab closed and reopened has another id, and is still where its pin was.
func TestAPinIsPutBackOnAReopenedTab(t *testing.T) {
	srv, ts, dir := forumServer(t)
	was, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	now, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	var got pinAnswer
	pinCall(t, srv, "add", was, map[string]any{"text": "x"}, &got)
	id := map[string]any{"id": got.Pin.ID}
	pinCall(t, srv, "remove", was, id, nil)
	if pinCall(t, srv, "restore", now, id, nil) == "" {
		t.Fatal("put on another tab")
	}
	ts.record.Reopened(ts.Get(was).Record, now)
	if fail := pinCall(t, srv, "restore", now, id, nil); fail != "" {
		t.Error(fail)
	}
}

func TestTabsWithNoPins(t *testing.T) {
	srv, ts, dir := forumServer(t)
	for name, change := range map[string]func(*store.TabRecord){
		"a shell in a float": func(r *store.TabRecord) { r.FloatShell = true },
		"a plugin's panel":   func(r *store.TabRecord) { r.PanelOf = "someone" },
	} {
		id, _ := sessionTab(t, ts, dir, "", claude.Done)
		ts.update(id, func(r *store.TabRecord) bool { change(r); return true })
		if fail := pinCall(t, srv, "add", id, map[string]any{"text": "x"}, nil); !strings.Contains(fail, "can't have pins") {
			t.Errorf("%s: %q", name, fail)
		}
	}
}

// Whose pins they are goes by the tab, so the call has to come from it.
func TestPinsAreUsedFromTheirTab(t *testing.T) {
	srv, ts, dir := forumServer(t)
	me, _ := sessionTab(t, ts, dir, "1B1", claude.Done)
	other, _ := sessionTab(t, ts, dir, "1B2", claude.Done)
	callsFrom(t, ts.Get(other).Term.ProgramPID())
	ln, err := net.Listen("unix", filepath.Join(dir, "s.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if nc, err := ln.Accept(); err == nil {
			srv.addClient(nc)
		}
	}()
	nc, err := net.Dial("unix", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	must(t, protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, ID: "1", Op: "pins", Caller: me, Args: json.RawMessage(`{}`)}))
	nc.SetReadDeadline(time.Now().Add(busy))
	var reply protocol.Message
	must(t, json.NewDecoder(nc).Decode(&reply))
	if !strings.Contains(reply.Error, "came from a program running in tab") {
		t.Errorf("answered %+v", reply)
	}
}
