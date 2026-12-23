package server

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// showInput has plugin id ask for text on tab and returns the input's id.
func showInput(t *testing.T, srv *Server, id, tab, title, text string) string {
	t.Helper()
	out, err := callAs(t, srv, id, "input/show", map[string]any{"tab": tab, "title": title, "text": text})
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Input string `json:"input"`
	}
	if err := json.Unmarshal(out, &p); err != nil || p.Input == "" {
		t.Fatalf("input/show answered %s %v", out, err)
	}
	return p.Input
}

// isInput matches the input message for input id.
func isInput(id string) func(protocol.Message) bool {
	return func(m protocol.Message) bool { return m.Type == protocol.TypeInput && m.ID == id }
}

// isInputClose matches the message closing input id.
func isInputClose(id string) func(protocol.Message) bool {
	return func(m protocol.Message) bool { return m.Type == protocol.TypeInputClose && m.ID == id }
}

// typedIn marks window w as the one the person last typed in, on tab id.
func typedIn(t *testing.T, srv *Server, w *testClient, id string) {
	t.Helper()
	srv.mu.Lock()
	before := srv.lastInput
	srv.mu.Unlock()
	w.send(protocol.Message{Type: protocol.TypeShow, Shown: []protocol.ShownTab{{Tab: id, Cols: 80, Rows: 24}}, Focused: id, Input: true})
	eventually(t, 5*time.Second, "the window to be the last typed in", func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return srv.lastInput != before
	})
}

func TestInputShowAnswered(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"ui.popup"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	one := windowOn(t, srv, x)
	two := windowOn(t, srv, x)
	typedIn(t, srv, one, x)

	id := showInput(t, srv, "fake", x, "Add a line\x1b[1m to\nthis tab's notes", "half\nwritten")
	want := protocol.Message{Type: protocol.TypeInput, ID: id, Tab: x, Title: "Add a line to this tab's notes", Text: "half written", Plugin: "fake"}
	if m := one.next("the input", isType(protocol.TypeInput)); !reflect.DeepEqual(m, want) {
		t.Fatalf("got %+v, want %+v", m, want)
	}
	// Only the window last typed in shows it; another on the tab gets it
	// when it goes there.
	two.none("the input in a window not typed in", 300*time.Millisecond, isInput(id))
	two.show(y, 80, 24, y)
	two.show(x, 80, 24, x)
	two.next("the input on arrival", isInput(id))

	one.send(protocol.Message{Type: protocol.TypeInputAnswer, ID: id, Text: "remember the milk"})
	two.next("the input closed", isInputClose(id))
	two.send(protocol.Message{Type: protocol.TypeInputAnswer, ID: id, Text: "too late"})
	eventually(t, 5*time.Second, "input/answered", func() bool { return len(heard(msgs, "input/answered")) >= 1 })
	time.Sleep(200 * time.Millisecond)
	got := heard(msgs, "input/answered")
	wantAnswer := []map[string]any{{"input": id, "text": "remember the milk", "cancelled": false, "tab": x}}
	if !reflect.DeepEqual(got, wantAnswer) {
		t.Fatalf("input/answered %v\nwant %v", got, wantAnswer)
	}

	// Esc is cancelled, with no text.
	id = showInput(t, srv, "fake", x, "Ask a question", "")
	one.next("the second input", isInput(id))
	one.send(protocol.Message{Type: protocol.TypeInputAnswer, ID: id, Text: "typed then", Cancelled: true})
	eventually(t, 5*time.Second, "the second answer", func() bool { return len(heard(msgs, "input/answered")) >= 2 })
	if got := heard(msgs, "input/answered")[1]; got["input"] != id || got["text"] != "" || got["cancelled"] != true {
		t.Fatalf("input/answered %v", got)
	}

	// The limits, the tab, and the permission.
	_, err := callAs(t, srv, "fake", "input/show", map[string]any{"tab": x, "title": "t", "text": strings.Repeat("x", 2001)})
	wantCode(t, err, plugin.CodeBadParams, "")
	_, err = callAs(t, srv, "fake", "input/show", map[string]any{"tab": x, "title": "t", "text": strings.Repeat("x", 2500)})
	wantCode(t, err, plugin.CodeBadParams, "")
	full := strings.Repeat("é", 2000)
	long := showInput(t, srv, "fake", x, strings.Repeat("t", 100), full)
	m := one.next("the long input", isInput(long))
	if n := len([]rune(m.Title)); n > 80 {
		t.Fatalf("title kept %d characters", n)
	}
	if m.Text != full {
		t.Fatalf("2,000 characters of text changed to %d", len([]rune(m.Text)))
	}
	_, err = callAs(t, srv, "fake", "input/show", map[string]any{"tab": "nope", "title": "t"})
	wantCode(t, err, plugin.CodeNoSuchThing, "")
	if perm := plugin.MethodPermission["input/show"]; perm != "ui.popup" {
		t.Fatalf("input/show needs %q", perm)
	}
}

// A window waiting for the tab that comes of it hears of it once the plugin
// goes there, and when it answers too late that there's none.
func TestInputAnswerWaitsForItsTab(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"ui.popup"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	one := windowOn(t, srv, x)
	typedIn(t, srv, one, x)
	id := showInput(t, srv, "fake", x, "Ask a question", "")
	one.next("the input", isInput(id))
	one.send(protocol.Message{Type: protocol.TypeInputAnswer, ID: id, Text: "why?", Ask: "ask-1"})
	eventually(t, 5*time.Second, "the answer", func() bool { return len(heard(msgs, "input/answered")) >= 1 })
	ask, _ := heard(msgs, "input/answered")[0]["ask"].(string)
	if ask == "" {
		t.Fatalf("no ask in %v", heard(msgs, "input/answered")[0])
	}
	if err := srv.goToFor(y, ask); err != nil {
		t.Fatal(err)
	}
	if m := one.next("its tab", isType(protocol.TypeNew)); m.ID != "ask-1" || m.Tab != y {
		t.Fatalf("answered %+v", m)
	}
	one.send(protocol.Message{Type: protocol.TypeInputAnswer, ID: id, Text: "again", Ask: "ask-2"})
	one.next("that there's none", func(m protocol.Message) bool { return m.Type == protocol.TypeError && m.ID == "ask-2" })
}

func TestInputReplacedAnswersCancelled(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"ui.popup"}, []string{"startup"}, map[string]any{})
	otherMsgs := installFake(t, "other", []string{"ui.popup"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	waitPlugin(t, srv, "other", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	w := windowOn(t, srv, x)
	typedIn(t, srv, w, x)

	first := showInput(t, srv, "fake", x, "First", "")
	w.next("the first input", isInput(first))
	// Another plugin's input on the same tab doesn't replace it.
	theirs := showInput(t, srv, "other", x, "Theirs", "")
	w.next("the other plugin's input", isInput(theirs))
	second := showInput(t, srv, "fake", x, "Second", "")
	w.next("the first input closed", isInputClose(first))
	w.next("the second input", isInput(second))
	eventually(t, 5*time.Second, "the first answered", func() bool { return len(heard(msgs, "input/answered")) == 1 })
	if got := heard(msgs, "input/answered")[0]; got["input"] != first || got["text"] != "" || got["cancelled"] != true || got["tab"] != x {
		t.Fatalf("input/answered %v", got)
	}
	time.Sleep(200 * time.Millisecond)
	if got := heard(otherMsgs, "input/answered"); len(got) != 0 {
		t.Fatalf("the other plugin's input was answered: %v", got)
	}

	// A tab that closes takes its inputs with it, each answered cancelled.
	ts.Close(x)
	eventually(t, 5*time.Second, "the closed tab's inputs to go", func() bool {
		srv.plugMu.Lock()
		defer srv.plugMu.Unlock()
		return len(srv.plugInputs) == 0
	})
	eventually(t, 5*time.Second, "both answered", func() bool {
		return len(heard(msgs, "input/answered")) == 2 && len(heard(otherMsgs, "input/answered")) == 1
	})
	if got := heard(msgs, "input/answered")[1]; got["input"] != second || got["cancelled"] != true {
		t.Fatalf("input/answered %v", got)
	}
	if got := heard(otherMsgs, "input/answered")[0]; got["input"] != theirs || got["cancelled"] != true {
		t.Fatalf("input/answered %v", got)
	}
}

func TestInputWaitsForWindowOnTab(t *testing.T) {
	dir := setup(t)
	msgs := installFake(t, "fake", []string{"ui.popup"}, []string{"startup"}, map[string]any{})
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, y, _ := threeTabs(t, ts, dir)
	w := windowOn(t, srv, y)
	typedIn(t, srv, w, y)

	id := showInput(t, srv, "fake", x, "Ask a question", "")
	w.none("the input on another tab", 300*time.Millisecond, isInput(id))
	w.show(x, 80, 24, x)
	w.next("the input on arrival", isInput(id))
	// It waits while the person is away, and shows again when they come back.
	w.show(y, 80, 24, y)
	w.show(x, 80, 24, x)
	w.next("the input again", isInput(id))

	// A plugin that stops takes its input down, unanswered.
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
	w.next("the input closed", isInputClose(id))
	w.send(protocol.Message{Type: protocol.TypeInputAnswer, ID: id, Text: "late"})
	time.Sleep(200 * time.Millisecond)
	if got := heard(msgs, "input/answered"); len(got) != 0 {
		t.Fatalf("a stopped plugin's input was answered: %v", got)
	}
}

// An input can name the command that asked for it, one of the plugin's
// own, and the window is told, so the same key closes it.
func TestInputShowCommand(t *testing.T) {
	dir := setup(t)
	installFakeWith(t, "fake", []string{"ui.popup"}, []string{"startup"}, map[string]any{},
		"\n[[commands]]\nid = \"fake.line\"\ntitle = \"Add a line\"\n")
	installFakeWith(t, "other", []string{"ui.popup"}, []string{"startup"}, map[string]any{},
		"\n[[commands]]\nid = \"other.line\"\ntitle = \"Add a line\"\n")
	srv, ts := pluginServer(t)
	waitPlugin(t, srv, "fake", plugin.StateRunning)
	x, _, _ := threeTabs(t, ts, dir)
	one := windowOn(t, srv, x)
	typedIn(t, srv, one, x)

	out, err := callAs(t, srv, "fake", "input/show", map[string]any{"tab": x, "title": "Add a line", "command": "fake.line"})
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Input string `json:"input"`
	}
	json.Unmarshal(out, &p)
	if m := one.next("the input", isInput(p.Input)); m.Name != "fake.line" {
		t.Fatalf("the input's command %q", m.Name)
	}
	// Only a command of its own.
	for _, cmd := range []string{"other.line", "fake.nothing"} {
		_, err = callAs(t, srv, "fake", "input/show", map[string]any{"tab": x, "title": "t", "command": cmd})
		wantCode(t, err, plugin.CodeBadParams, "")
	}
}
