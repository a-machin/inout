package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/settingslog"
	"github.com/AaronMachin/inout/internal/setupfile"
)

// ownServer is a harnessServer with a settings file of its own that has text.
func ownServer(t *testing.T, text string, names ...string) (*Server, *Tabs, map[string]string) {
	t.Helper()
	srv, ts, ids, _, _ := harnessServer(t, names...)
	srv.settingsFile = paths.Settings()
	if err := os.MkdirAll(filepath.Dir(srv.settingsFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srv.settingsFile, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return srv, ts, ids
}

// ownCall calls settings as caller, with the user answering says to anything
// they're asked. asked is the questions they had.
func ownCall(t *testing.T, srv *Server, caller, says string, args settingsAsked) (got ownSettingsAnswer, asked []questionArgs, fail string) {
	t.Helper()
	raw, _ := json.Marshal(args)
	out, err := srv.settingsCall(caller, raw, func(q questionArgs) (string, error) {
		asked = append(asked, q)
		return says, nil
	})
	if err != nil {
		return got, asked, err.Error()
	}
	raw, _ = json.Marshal(out)
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return got, asked, ""
}

// withTally gives srv a plugin that declares a setting of each type.
func withTally(t *testing.T, srv *Server) {
	t.Helper()
	installFakeWith(t, "tally", nil, nil, map[string]any{}, `
[[settings]]
key = "limit"
title = "Limit"
type = "number"
max = 9
default = 1

[[settings]]
key = "loud"
title = "Loud"
type = "bool"
default = false

[[settings]]
key = "mode"
title = "Mode"
type = "choice"
choices = ["calm", "brisk"]
default = "calm"

[[settings]]
key = "note"
title = "Note"
type = "text"
default = ""
`)
	srv.loadPlugins()
	if len(srv.declared()) < 4 {
		t.Fatalf("it declares %+v", srv.declared())
	}
}

func value(text string) *string { return &text }

// inFile is what the settings file has for name.
func inFile(t *testing.T, srv *Server, name string) string {
	t.Helper()
	raw, err := settings.RawValue(srv.settingsFile, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Any session changes InOut's own when asked. It applies at once, says who did
// it, and its id puts it back.
func TestAnAgentChangesInOutsSettings(t *testing.T) {
	srv, _, ids := ownServer(t, `{"theme": "dark"}`, "agent")
	w := pipeClient(t, srv)
	w.hello()
	got, asked, fail := ownCall(t, srv, ids["agent"], "", settingsAsked{Name: "THEME", Value: value("nord")})
	if fail != "" || len(asked) != 0 || len(got.Settings) != 1 || got.Settings[0].Value != "nord" || got.Change == "" {
		t.Fatalf("got %+v, asked %+v, %q", got, asked, fail)
	}
	w.next("the change", isType(protocol.TypeSettingsChanged))
	if is := srv.tabs.cfg().Theme.Name; is != "nord" {
		t.Errorf("the server has %q", is)
	}
	changes, err := settingslog.Changes(paths.SettingChanges(), 0)
	if err != nil || len(changes) != 1 || changes[0].By == "" || changes[0].Tab != ids["agent"] {
		t.Fatalf("the list has %+v, %v", changes, err)
	}
	if again, _, fail := ownCall(t, srv, ids["agent"], "", settingsAsked{Name: "theme", Value: value("nord")}); fail != "" || again.Change != "" || again.Note != "it was that already" {
		t.Errorf("again gave %+v, %q", again, fail)
	}
	if back, _, fail := ownCall(t, srv, ids["harness"], "", settingsAsked{Undo: got.Change}); fail != "" || back.Settings[0].Value != "dark" || inFile(t, srv, "theme") != `"dark"` {
		t.Errorf("undoing gave %+v, %q", back, fail)
	}
	if _, _, fail := ownCall(t, srv, ids["agent"], "", settingsAsked{Undo: got.Change}); !strings.Contains(fail, "undone already") {
		t.Errorf("undoing twice gave %q", fail)
	}
}

// One the user made is put back too, but only when its id is given.
func TestAnAgentUndoesTheUsersChange(t *testing.T) {
	srv, ts, ids := ownServer(t, `{}`, "agent")
	c, err := settingslog.Make(srv.settingsFile, paths.SettingChanges(), settingslog.Change{Move: settings.Move{Name: "vim", To: []byte("true")}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	about := "Rings."
	if err := srv.changeProjectSettings(p.ID, "about", &about, by{}); err != nil {
		t.Fatal(err)
	}
	list := func() (out []settingChange) {
		t.Helper()
		answer, err := srv.settingsCall(ids["agent"], []byte(`{"changes": true}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		return answer.([]settingChange)
	}
	// Any session may see another project's settings, so its changes too.
	if got := list(); len(got) != 2 || got[1].ID != c.ID || got[1].By != "the user" || string(got[1].To) != "true" {
		t.Errorf("a session outside the project has %+v", got)
	}
	inProject(ts, ids["agent"], p.ID, "builder", "1B1", "Bell")
	if got := list(); len(got) != 2 || got[0].Project != p.ID {
		t.Errorf("one in it has %+v", got)
	}
	if _, _, fail := ownCall(t, srv, ids["agent"], "", settingsAsked{Undo: c.ID}); fail != "" || inFile(t, srv, "vim") != "" {
		t.Errorf("undoing gave %q, the file has %s", fail, inFile(t, srv, "vim"))
	}
}

// What starts programs, or could leave the user without their keys, is only
// changed once they've said yes, and so is putting one back.
func TestSomeSettingsAskTheUserFirst(t *testing.T) {
	srv, _, ids := ownServer(t, `{"shell": "/bin/zsh"}`, "agent")
	fish := settingsAsked{Name: "shell", Value: value("/made/up/fish")}
	for says, want := range map[string]string{askNo: "said no", askLate: "nobody answered", askNobody: "has to be open"} {
		if _, asked, fail := ownCall(t, srv, ids["agent"], says, fish); len(asked) != 1 || !strings.Contains(fail, want) || inFile(t, srv, "shell") != `"/bin/zsh"` {
			t.Errorf("%s: asked %+v, %q, the file has %s", says, asked, fail, inFile(t, srv, "shell"))
		}
	}
	got, asked, fail := ownCall(t, srv, ids["agent"], askYes, fish)
	if fail != "" || got.Change == "" || inFile(t, srv, "shell") != `"/made/up/fish"` {
		t.Fatalf("yes gave %+v, %q", got, fail)
	}
	if q := asked[0]; !strings.Contains(q.Title, "Program for a shell tab") || !strings.Contains(q.Body, `Now: "/bin/zsh"`) || !strings.Contains(q.Body, `It would be: "/made/up/fish"`) {
		t.Errorf("the question was %+v", q)
	}
	if _, asked, _ := ownCall(t, srv, ids["agent"], askNo, fish); len(asked) != 0 {
		t.Errorf("asked about what it is already: %+v", asked)
	}
	if _, asked, fail := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Undo: got.Change}); len(asked) != 1 || !strings.Contains(fail, "said no") {
		t.Errorf("undoing asked %+v, %q", asked, fail)
	}
	if _, asked, fail := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Name: "shell", Clear: true}); len(asked) != 1 || !strings.Contains(asked[0].Body, "InOut's default") || !strings.Contains(fail, "said no") {
		t.Errorf("clearing asked %+v, %q", asked, fail)
	}
	if _, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "plugins.tally.token", Value: value("made-up-word")}); fail != "" || len(asked) != 1 {
		t.Errorf("a token asked %+v, %q", asked, fail)
	}
	if got, _, fail := ownCall(t, srv, ids["agent"], "", settingsAsked{Name: "plugins.tally.token"}); fail != "" || got.Settings[0].Value != nil || got.Settings[0].NotShown == "" {
		t.Errorf("reading the token gave %+v, %q", got, fail)
	}
}

// A yes was to what the question said, so a change made meanwhile stays.
func TestASettingChangedWhileTheUserIsAsked(t *testing.T) {
	srv, _, ids := ownServer(t, `{"shell": "/bin/zsh"}`, "agent")
	_, err := srv.settingsCall(ids["agent"], []byte(`{"name": "shell", "value": "/made/up/fish"}`), func(questionArgs) (string, error) {
		return askYes, settings.Set(srv.settingsFile, "shell", "/bin/bash")
	})
	if err == nil || !strings.Contains(err.Error(), "changed while") || inFile(t, srv, "shell") != `"/bin/bash"` {
		t.Errorf("got %v, the file has %s", err, inFile(t, srv, "shell"))
	}
}

func TestSettingsListAndWhatIsRefused(t *testing.T) {
	srv, _, ids := ownServer(t, `{"vim": true, "wheelLines": "lots"}`, "agent")
	got, _, fail := ownCall(t, srv, ids["agent"], "", settingsAsked{})
	if fail != "" || len(got.Settings) != len(settings.List()) || len(got.Problems) != 1 || !strings.Contains(got.Problems[0], "wheelLines") {
		t.Fatalf("the list is %+v, %q", got, fail)
	}
	at := slices.IndexFunc(got.Settings, func(v ownSetting) bool { return v.Name == "vim" })
	if v := got.Settings[at]; v.Value != true || !v.Set || v.About != "" {
		t.Errorf("vim is %+v", v)
	}
	one, _, _ := ownCall(t, srv, ids["agent"], "", settingsAsked{Name: "theme"})
	if v := one.Settings[0]; v.About == "" || !slices.Contains(v.Choices, any("nord")) {
		t.Errorf("theme by itself is %+v", v)
	}
	for _, tc := range []struct {
		args settingsAsked
		want string
	}{
		{settingsAsked{Name: "theme", Value: value("norse")}, "no theme called"},
		{settingsAsked{Name: "theme", Value: value(`{"light": "nord", "dark": "norse"}`)}, "no theme called"},
		{settingsAsked{Name: "thme", Value: value("nord")}, "did you mean theme"},
		{settingsAsked{Name: "colour", Value: value("#88c0d0")}, "one of a project's settings"},
		{settingsAsked{Name: "wheelLines", Value: value("900")}, "has to be"},
		{settingsAsked{Value: value("900")}, "which setting"},
		{settingsAsked{Undo: "nothere"}, "isn't in the list"},
		{settingsAsked{Name: "vim", Value: value("on"), Clear: true}, "not both"},
	} {
		if _, asked, fail := ownCall(t, srv, ids["agent"], askYes, tc.args); !strings.Contains(fail, tc.want) || len(asked) != 0 {
			t.Errorf("%+v: %q, asked %+v", tc.args, fail, asked)
		}
	}
	if _, _, fail := ownCall(t, srv, "", askYes, settingsAsked{}); fail == "" {
		t.Error("a call from no tab was answered")
	}
}

// A caller is only what INOUT_TAB_ID said, so a program outside the tab can't
// change a project's settings as it, or put a change under its name.
func TestSettingsAreChangedAsTheTabTheyreRunIn(t *testing.T) {
	_, _, ids, dial, _ := askServer(t)
	callsFrom(t, aProgramApart(t))
	nc := dial()
	if err := protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, ID: "1", Op: "settings", Caller: ids["agent"],
		Args: []byte(`{"name": "vim", "value": "on"}`)}); err != nil {
		t.Fatal(err)
	}
	nc.SetReadDeadline(time.Now().Add(busy))
	if m, err := protocol.NewDecoder(nc).Next(); err != nil || !strings.Contains(m.Error, "can't tell whether this program is running in tab") {
		t.Errorf("got %+v, %v", m, err)
	}
}

// The new value is always shown whole: something that looks like a token
// mustn't hide the command the user is saying yes to.
func TestTheQuestionShowsWhatTheyAgreeTo(t *testing.T) {
	srv, _, ids := ownServer(t, `{"plugins": {"tally": {"limit": 3, "token": "made-up-old"}}, "keys": {"forum": "prefix F", "board": "prefix B"}}`, "agent")
	withTally(t, srv)
	for _, tc := range []struct {
		name, value string
		has, hasnt  []string
	}{
		{"edit", `["sh", "-c", "made-up-command", "--token=abc"]`, []string{"made-up-command", "--token=abc"}, nil},
		{"plugins.tally", `{"limit": 4, "token": "made-up-old"}`, []string{"limit: 3, and would be 4"}, []string{"made-up-old", "token"}},
		{"plugins.tally.token", "made-up-new", []string{"not shown", "can't be undone"}, []string{"made-up-old", "made-up-new"}},
		{"keys", `{"forum": "prefix G", "board": "prefix B"}`, []string{`forum: "prefix F", and would be "prefix G"`}, []string{"board"}},
	} {
		_, asked, _ := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Name: tc.name, Value: value(tc.value)})
		if len(asked) != 1 {
			t.Fatalf("%s asked %+v", tc.name, asked)
		}
		for _, w := range tc.has {
			if !strings.Contains(asked[0].Body, w) {
				t.Errorf("%s: no %s in %s", tc.name, w, asked[0].Body)
			}
		}
		for _, w := range tc.hasnt {
			if strings.Contains(asked[0].Body, w) {
				t.Errorf("%s: %s is in %s", tc.name, w, asked[0].Body)
			}
		}
	}
}

// A change of several settings is put back with one question that has them all,
// and none is asked about one that has been changed since.
func TestUndoingAChangeOfSeveral(t *testing.T) {
	srv, _, ids := ownServer(t, `{"vim": true, "shell": "/bin/bash", "edit": ["vi"]}`, "agent")
	c, err := settingslog.Make(srv.settingsFile, paths.SettingChanges(), settingslog.Change{Move: settings.Move{Name: "vim"},
		With: []settings.Move{{Name: "shell"}, {Name: "edit"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, asked, fail := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Undo: c.ID}); len(asked) != 1 || !strings.Contains(asked[0].Body, "/bin/bash") || !strings.Contains(asked[0].Body, `["vi"]`) || !strings.Contains(fail, "said no") {
		t.Fatalf("asked %+v, %q", asked, fail)
	}
	got, _, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Undo: c.ID})
	if fail != "" || got.Change == "" || !strings.Contains(got.Note, "2 other") || inFile(t, srv, "shell") != `"/bin/bash"` || inFile(t, srv, "vim") != "true" {
		t.Fatalf("got %+v, %q", got, fail)
	}
	if err := settings.Set(srv.settingsFile, "shell", "/bin/zsh"); err != nil {
		t.Fatal(err)
	}
	if _, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Undo: got.Change}); len(asked) != 0 || !strings.Contains(fail, "changed since") {
		t.Errorf("a stale one asked %+v, %q", asked, fail)
	}
}

func TestChangingTheAgentTakesItsModelOut(t *testing.T) {
	srv, _, ids := ownServer(t, `{"model": "opus"}`, "agent")
	if _, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "agent", Value: value("codx")}); len(asked) != 0 || !strings.Contains(fail, "no such agent") {
		t.Errorf("one there isn't: asked %+v, %q", asked, fail)
	}
	got, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "agent", Value: value("codex")})
	if fail != "" || len(asked) != 1 || !strings.Contains(asked[0].Body, "model") || inFile(t, srv, "model") != "" {
		t.Fatalf("asked %+v, %q, the model is %s", asked, fail, inFile(t, srv, "model"))
	}
	if _, _, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Undo: got.Change}); fail != "" || inFile(t, srv, "model") != `"opus"` || inFile(t, srv, "agent") != "" {
		t.Errorf("undoing gave %q, the model is %s", fail, inFile(t, srv, "model"))
	}
}

// What would leave a mistake in the file is refused before anything is asked.
func TestASettingThatWouldBeAMistake(t *testing.T) {
	srv, _, ids := ownServer(t, `{"keypopup": {"delayMs": 5}, "Plugins": {"tally": {"limit": 3}}}`, "agent")
	for name, v := range map[string]string{"keys": `{"no-such-action": "ctrl+n"}`, "keyPopup.corner": "top-left", "plugins.tally.limit": "4"} {
		before, _ := os.ReadFile(srv.settingsFile)
		_, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: name, Value: value(v)})
		if after, _ := os.ReadFile(srv.settingsFile); fail == "" || len(asked) != 0 || string(after) != string(before) {
			t.Errorf("%s: %q, asked %+v, the file has %s", name, fail, asked, after)
		}
	}
}

// A project's answers leave out what looks like a password too, and a repo's
// own project keeps its name.
func TestProjectSettingsNotShownOrChanged(t *testing.T) {
	srv, _, ids, _, _ := harnessServer(t)
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(settingsAsked{Project: p.ID, Name: "about", Value: value("The password: made-up-word")})
	for _, raw := range [][]byte{args, []byte(`{"project": "` + p.ID + `"}`)} {
		got, err := srv.settingsCall(ids["harness"], raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		if out, _ := json.Marshal(got); strings.Contains(string(out), "made-up-word") {
			t.Errorf("%s gave %s", raw, out)
		}
	}
	if err := srv.work.SetHome(p.ID, "/made/up/timer"); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.settingsCall(ids["harness"], []byte(`{"project": "`+p.ID+`", "name": "name", "value": "Egg timer"}`), nil); err == nil || !strings.Contains(err.Error(), "can't be renamed") {
		t.Errorf("renaming a repo's own project gave %v", err)
	}
	if _, err := srv.settingsCall(ids["harness"], []byte(`{"project": "this", "changes": true}`), nil); err == nil {
		t.Error("changes took a project")
	}
}

// A plugin may keep a password under any name, so its text is never in an
// answer, a question or the list of changes. A switch and a number are.
func TestAPluginsTextIsNeverShown(t *testing.T) {
	const secret = "made-up-word"
	srv, _, ids := ownServer(t, `{"plugins": {"tally": {"limit": 3, "loud": true, "note": "`+secret+`", "more": {"word": ["`+secret+`"]}}}}`, "agent")
	withTally(t, srv)
	for _, name := range []string{"", "plugins", "plugins.tally", "plugins.tally.note", "plugins.tally.more"} {
		got, _, fail := ownCall(t, srv, ids["agent"], "", settingsAsked{Name: name})
		out, _ := json.Marshal(got)
		if fail != "" || strings.Contains(string(out), secret) || !strings.Contains(string(out), "notShown") {
			t.Errorf("%q gave %s, %q", name, out, fail)
		}
	}
	got, _, _ := ownCall(t, srv, ids["agent"], "", settingsAsked{Name: "plugins.tally"})
	table, _ := got.Settings[0].Value.(map[string]any)
	if table["limit"] != 3.0 || table["loud"] != true || table["note"] != notShown {
		t.Errorf("the table is %+v", table)
	}
	_, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "plugins.tally.note", Value: value("another " + secret)})
	if fail != "" || len(asked) != 1 || strings.Contains(asked[0].Body, secret) || !strings.Contains(asked[0].Body, "can't be undone") {
		t.Errorf("setting one asked %+v, %q", asked, fail)
	}
	if q := asked[0]; !strings.Contains(q.Body, "a new text of 20 characters, not shown · v shows it") || strings.Contains(q.Title, secret) || !strings.Contains(q.Whole, `"another `+secret+`" · v hides it`) || strings.Contains(q.Whole, `Now: "`) {
		t.Errorf("the question is %+v", q)
	}
	if inFile(t, srv, "plugins.tally.note") != `"another `+secret+`"` {
		t.Error("it wasn't set")
	}
	if _, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "plugins.tally.limit", Value: value("4")}); fail != "" || strings.Contains(asked[0].Body, "can't be undone") || !strings.Contains(asked[0].Body, "4") {
		t.Errorf("a number asked %+v, %q", asked, fail)
	}
	list, err := srv.settingsCall(ids["agent"], []byte(`{"changes": true}`), nil)
	if out, _ := json.Marshal(list); err != nil || strings.Contains(string(out), secret) || !strings.Contains(string(out), "plugins.tally.note") {
		t.Errorf("the list is %s, %v", out, err)
	}
	for _, name := range []string{"plugins", "plugins.tally", "plugins."} {
		if _, _, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: name, Value: value(secret)}); fail == "" || strings.Contains(fail, secret) {
			t.Errorf("a bad %s gave %q", name, fail)
		}
	}
}

// Nothing in a value can hide what's in it, once it's shown.
func TestWhatCantBeSeenIsShownAsItsNumber(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	const odd = "a\nb\x1b[8mc\u200bd\u202ee\u00a0f\u007fg\u2028h\ti"
	for name, v := range map[string]string{"plugins.tally.command": odd, "shell": odd} {
		_, asked, _ := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Name: name, Value: value(v)})
		if len(asked) != 1 {
			t.Fatalf("%s asked %+v", name, asked)
		}
		text := asked[0].Body
		if name != "shell" { // InOut knows that's a program, so it's whole from the start
			text = asked[0].Whole
		} else if asked[0].Whole != "" {
			t.Errorf("%s has something left out: %+v", name, asked[0])
		}
		if want := `"a\nb\u001b[8mc\u200bd\u202ee\u00a0f\u007fg\u2028h\ti"`; !strings.Contains(strings.ReplaceAll(text, `\x7f`, `\u007f`), want) {
			t.Errorf("%s: no %s in %s", name, want, text)
		}
	}
}

// What a plugin says is a switch, a number or one of its choices is shown, and
// an agent's change to it and its undo can both be undone. A text's can't.
func TestAPluginsSwitchCanBeUndoneTwice(t *testing.T) {
	srv, _, ids := ownServer(t, `{"plugins": {"tally": {"limit": 3, "loud": true, "mode": "calm", "note": "made-up-word"}}}`, "agent")
	withTally(t, srv)
	call := func(a settingsAsked) (ownSettingsAnswer, string) {
		t.Helper()
		got, asked, fail := ownCall(t, srv, ids["agent"], askYes, a)
		if len(asked) != 1 || strings.Contains(asked[0].Body, "can't be undone") != (a.Name == "plugins.tally.note") {
			t.Errorf("%+v asked %+v", a, asked)
		}
		return got, fail
	}
	for name, v := range map[string][3]string{"limit": {"4", "4", "3"}, "loud": {"false", "false", "true"}, "mode": {"brisk", `"brisk"`, `"calm"`}} {
		name = "plugins.tally." + name
		got, fail := call(settingsAsked{Name: name, Value: value(v[0])})
		if raw, _ := json.Marshal(got.Settings); fail != "" || got.Change == "" || !strings.Contains(string(raw), `"value":`+v[1]) {
			t.Fatalf("%s gave %+v, %q", name, got, fail)
		}
		back, fail := call(settingsAsked{Undo: got.Change})
		if fail != "" || back.Change == "" || inFile(t, srv, name) != v[2] {
			t.Fatalf("undoing %s gave %+v, %q", name, back, fail)
		}
		if again, fail := call(settingsAsked{Undo: back.Change}); fail != "" || again.Change == "" || inFile(t, srv, name) != v[1] {
			t.Errorf("undoing that gave %+v, %q", again, fail)
		}
	}
	got, fail := call(settingsAsked{Name: "plugins.tally.note", Value: value("another")})
	if fail != "" || got.Change != "" || !strings.Contains(got.Note, "can't be undone") || got.Settings[0].Value != nil {
		t.Errorf("the note gave %+v, %q", got, fail)
	}
	if log, _ := os.ReadFile(paths.SettingChanges()); strings.Contains(string(log), "made-up-word") || strings.Contains(string(log), "another") {
		t.Errorf("the list on disk has the text:\n%s", log)
	}
	// One that has gone declares nothing, so nothing of its is shown.
	if safe, _ := showable(nil, "plugins.tally.limit", []byte("3")); safe != nil {
		t.Errorf("a plugin that isn't here shows %s", safe)
	}
}

// A name that's there twice has two values, and only the last one counts. The
// other could still be a password.
func TestAPluginsNameThatsThereTwice(t *testing.T) {
	const secret = "made-up-word"
	for _, tally := range []string{`{"note": "` + secret + `", "note": null}`, `{"mode": "` + secret + `", "mode": "calm"}`} {
		srv, _, ids := ownServer(t, `{"plugins": {"tally": `+tally+`}}`, "agent")
		withTally(t, srv)
		for _, name := range []string{"", "plugins", "plugins.tally"} {
			got, _, fail := ownCall(t, srv, ids["agent"], "", settingsAsked{Name: name})
			if out, _ := json.Marshal(got); fail != "" || strings.Contains(string(out), secret) {
				t.Errorf("%q of %s gave %s, %q", name, tally, out, fail)
			}
		}
		_, asked, _ := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Name: "plugins.tally", Value: value(`{"limit": 2}`)})
		if len(asked) != 1 || strings.Contains(asked[0].Body+asked[0].Whole, secret) || !strings.Contains(asked[0].Body, "can't be undone") {
			t.Errorf("replacing %s asked %+v", tally, asked)
		}
		for name, v := range map[string]string{"plugins.tally": tally, "plugins": `{"tally": ` + tally + `}`} {
			_, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: name, Value: value(v)})
			if len(asked) != 0 || !strings.Contains(fail, "twice") || strings.Contains(fail, secret) {
				t.Errorf("setting %s to %s asked %+v, %q", name, v, asked, fail)
			}
		}
	}
}

// Below a plugin only what it declares is known, so not even the names in
// anything else are shown.
func TestTheNamesInAPluginsTableArentShown(t *testing.T) {
	const secret = "made-up-word"
	for _, inside := range []string{`{"` + secret + `": "x"}`, `{"` + secret + `": {}}`, `{"` + secret + `": null}`} {
		for _, key := range []string{"accounts", "note", "limit"} {
			srv, _, ids := ownServer(t, `{"plugins": {"tally": {"`+key+`": `+inside+`}}}`, "agent")
			withTally(t, srv)
			for _, name := range []string{"plugins", "plugins.tally", "plugins.tally." + key} {
				got, _, fail := ownCall(t, srv, ids["agent"], "", settingsAsked{Name: name})
				if out, _ := json.Marshal(got); fail != "" || strings.Contains(string(out), secret) || !strings.Contains(string(out), "notShown") {
					t.Errorf("%s of %s gave %s, %q", name, inside, out, fail)
				}
			}
			_, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "plugins.tally." + key, Clear: true})
			if fail != "" || len(asked) != 1 || strings.Contains(asked[0].Body+asked[0].Whole, secret) || !strings.Contains(asked[0].Body, "can't be undone") {
				t.Errorf("clearing %s of %s asked %+v, %q", key, inside, asked, fail)
			}
			if log, _ := os.ReadFile(paths.SettingChanges()); strings.Contains(string(log), secret) {
				t.Errorf("the list on disk has the name:\n%s", log)
			}
		}
	}
}

// A new value that isn't text says so, not how long its JSON is.
func TestAPluginsNewValueThatIsntText(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	withTally(t, srv)
	_, asked, _ := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Name: "plugins.tally.accounts", Value: value(`{"made-up-word": 1}`)})
	if len(asked) != 1 || !strings.Contains(asked[0].Body, "a new value, not shown · v shows it") || strings.Contains(asked[0].Body, "made-up-word") || !strings.Contains(asked[0].Whole, `{"made-up-word":1}`) {
		t.Errorf("it asked %+v", asked)
	}
}

// Whatever keeps a change from being undone, the question says so first.
func TestTheQuestionSaysWhatCantBeUndone(t *testing.T) {
	const secret = `["made-up-editor", "--token=made-up-3f9a1c"]`
	for file, to := range map[string]string{`{}`: secret, `{"edit": ` + secret + `}`: `["vi"]`} {
		srv, _, ids := ownServer(t, file, "agent")
		got, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "edit", Value: value(to)})
		if fail != "" || len(asked) != 1 || !strings.Contains(asked[0].Body, "can't be undone") || got.Change != "" {
			t.Errorf("%s to %s asked %+v and gave %+v, %q", file, to, asked, got, fail)
		}
	}
	srv, _, ids := ownServer(t, `{}`, "agent")
	if _, asked, _ := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Name: "edit", Value: value(`["vi"]`)}); len(asked) != 1 || strings.Contains(asked[0].Body, "undone") {
		t.Errorf("one that can be asked %+v", asked)
	}
}

// Some characters are blank though Unicode has them as letters or marks, and
// JSON can spell any letter as a number.
func TestTheQuestionReadsAsTheCommandWill(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	for text, want := range map[string]string{
		`["sh", "-c", "\u0072\u006d made-up"]`: `"rm made-up"`,
		`["sh", "-c", "a\\u0072 <b> & c"]`:     `"a\\u0072 <b> & c"`,
		"[\"a\u2800b\"]":                       `"a\u2800b"`,
		"[\"a\u3164b\"]":                       `"a\u3164b"`,
		"[\"a\uffa0b\"]":                       `"a\uffa0b"`,
		"[\"a\ufe0fb\"]":                       `"a\ufe0fb"`,
		"[\"a\u034fb\"]":                       `"a\u034fb"`,
		"[\"a\U000e0100b\"]":                   `"a\U000e0100b"`,
	} {
		_, asked, fail := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Name: "edit", Value: value(text)})
		if len(asked) != 1 || !strings.Contains(asked[0].Body, want) {
			t.Errorf("%q asked %+v, %q", text, asked, fail)
		}
	}
}

// An agent's undo is the agent's in the list, not the user's.
func TestAnAgentsUndoIsListedAsItsOwn(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	got, _, fail := ownCall(t, srv, ids["agent"], "", settingsAsked{Name: "wheelLines", Value: value("5")})
	if fail != "" {
		t.Fatal(fail)
	}
	if _, _, fail = ownCall(t, srv, ids["agent"], "", settingsAsked{Undo: got.Change}); fail != "" {
		t.Fatal(fail)
	}
	all, err := settingslog.Changes(paths.SettingChanges(), 0)
	if err != nil || len(all) != 2 || all[0].Undoes != got.Change || all[0].By == "" || all[0].Tab != ids["agent"] {
		t.Errorf("the list is %+v, %v", all, err)
	}
}

// What didn't get in the list was still made.
func TestAChangeThatCouldntBeNotedWasMade(t *testing.T) {
	c, err := noted(settingslog.Change{}, settingslog.ErrNotNoted)
	if got := madeOf(c); err != nil || !strings.Contains(got.Note, "couldn't be noted") {
		t.Errorf("%+v, %v", got, err)
	}
}

// An agent InOut has just stopped from using pkill can't turn that off by itself,
// nor by undoing the change that turned it on.
func TestTurningOffASafeguardAsks(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	off := settingsAsked{Name: "stopPkill", Value: value("off")}
	_, asked, fail := ownCall(t, srv, ids["agent"], askNo, off)
	if len(asked) != 1 || !strings.Contains(asked[0].Title, "Stop agents using pkill") || !strings.Contains(asked[0].Body, "It would be: false") || !strings.Contains(fail, "said no") || inFile(t, srv, "stopPkill") != "" {
		t.Errorf("no gave %+v, %q, and it's %s", asked, fail, inFile(t, srv, "stopPkill"))
	}
	if _, _, fail = ownCall(t, srv, ids["agent"], askNobody, off); fail == "" || inFile(t, srv, "stopPkill") != "" {
		t.Errorf("with no window it gave %q", fail)
	}
	if _, _, fail = ownCall(t, srv, ids["agent"], askYes, off); fail != "" || inFile(t, srv, "stopPkill") != "false" {
		t.Errorf("yes gave %q", fail)
	}
	on, _, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "stopPkill", Clear: true})
	if fail != "" {
		t.Fatal(fail)
	}
	if _, asked, fail = ownCall(t, srv, ids["agent"], askNo, settingsAsked{Undo: on.Change}); len(asked) != 1 || fail == "" || inFile(t, srv, "stopPkill") != "" {
		t.Errorf("undoing it gave %+v, %q", asked, fail)
	}
}

// On is a switch's true, and not a new text of 2 characters. What doesn't fit is
// refused before anyone is asked.
func TestAPluginsSwitchTakesOnAndOff(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	withTally(t, srv)
	got, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "plugins.tally.loud", Value: value("on")})
	if fail != "" || len(asked) != 1 || !strings.Contains(asked[0].Body, "It would be: true") || asked[0].Whole != "" || inFile(t, srv, "plugins.tally.loud") != "true" || got.Change == "" {
		t.Errorf("on asked %+v and gave %+v, %q", asked, got, fail)
	}
	for name, v := range map[string]string{"plugins.tally.loud": "made-up-word", "plugins.tally.limit": "10", "plugins.tally.mode": "made-up-word", "plugins.tally": `{"loud": "on"}`} {
		if _, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: name, Value: value(v)}); fail == "" || len(asked) != 0 || strings.Contains(fail, "made-up-word") {
			t.Errorf("%s as %s asked %+v, %q", name, v, asked, fail)
		}
	}
}

// A password in one of InOut's own settings is never in an answer, an error,
// a question, the list of changes or the log.
func TestAPasswordInASettingIsNeverSaid(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	srv, _, ids := ownServer(t, `{"edit": ["env", "NOTES_TOKEN=Madeup-1", "vi"], "view": ["less", "--password", "Madeup-2"], "shell": "PGPASS=Madeup-3 zsh",
		"standingProjects": [{"name": "Garden", "prompt": "The password: Madeup-4"}]}`, "agent")
	said := ""
	call := func(a settingsAsked) (ownSettingsAnswer, string) {
		t.Helper()
		got, asked, fail := ownCall(t, srv, ids["agent"], askYes, a)
		out, _ := json.Marshal(got)
		shown, _ := json.Marshal(asked)
		said += fmt.Sprintf("%+v: %s, %s, %s\n", a.Name, out, shown, fail)
		return got, fail
	}
	call(settingsAsked{})
	for name, v := range map[string]string{"edit": `["vi"]`, "view": `["less"]`, "shell": "zsh", "standingProjects": `[]`} {
		call(settingsAsked{Name: name})
		call(settingsAsked{Name: name, Value: value(`{"not": "right"`)})
		got, _ := call(settingsAsked{Name: name, Value: value(v)})
		call(settingsAsked{Undo: got.Change})
		call(settingsAsked{Name: name, Clear: true})
	}
	list, err := srv.settingsCall(ids["agent"], []byte(`{"changes": true}`), nil)
	must(t, err)
	out, _ := json.Marshal(list)
	changes, _ := os.ReadFile(paths.SettingChanges())
	for what, text := range map[string]string{"what's said": said, "the list": string(out), "the list's file": string(changes), "the log": logged.String()} {
		if strings.Contains(text, "Madeup") {
			t.Errorf("%s has one:\n%s", what, text)
		}
	}
	if !strings.Contains(said, looksSecret) {
		t.Errorf("nothing was held back:\n%s", said)
	}
}

// Nor in what's wrong with one, the name of an entry, or what a project has in
// place of the main one.
func TestAPasswordInAMistakeIsNeverSaid(t *testing.T) {
	srv, _, ids := ownServer(t, `{"prefix": "sk-Madeup-12345678", "API_TOKEN=Madeup-1": true, "model": "sk-Madeup-22345678", "contextWindows": {"sk-Madeup-32345678": 1000000}, "notifications": {"sound": "sk-Madeup-42345678"},
		"plugins": {"tally": {"token: Madeup-5": 1}}}`, "agent")
	withTally(t, srv)
	p, err := srv.work.Create("Kitchen timer", "", time.Now())
	must(t, err)
	must(t, os.MkdirAll(srv.themeDir()+"/themes", 0o700))
	must(t, os.WriteFile(srv.themeDir()+"/themes/mine.json", []byte(`{"extends": "nord", "colours": {"accent": "sk-Madeup-62345678"}}`), 0o600))
	said := ""
	for _, a := range []settingsAsked{{}, {Name: "prefix"}, {Name: "contextWindows"}, {Name: "plugins"}, {Name: "theme", Value: value("mine")}, {Name: "contextWindows", Value: value(`{}`)}} {
		got, asked, fail := ownCall(t, srv, ids["agent"], askNo, a)
		out, _ := json.Marshal([]any{got, asked})
		said += string(out) + fail + "\n"
	}
	for _, raw := range []string{`{"project": "` + p.ID + `", "name": "model", "value": "opus"}`, `{"project": "` + p.ID + `"}`} {
		got, err := srv.settingsCall(ids["harness"], []byte(raw), nil)
		out, _ := json.Marshal(got)
		said += string(out) + fmt.Sprint(err) + "\n"
	}
	if strings.Contains(said, "Madeup") {
		t.Errorf("one is said:\n%s", said)
	}
	if !strings.Contains(said, "what's wrong is "+setupfile.NotSaid) {
		t.Errorf("nothing is said to be wrong:\n%s", said)
	}
}

// Nor the first letter of a file that can't be read, a name with nothing in
// it, or what a change noted by an older InOut had.
func TestAPasswordInAnOddPlaceIsNeverSaid(t *testing.T) {
	srv, _, ids := ownServer(t, `{"edit": ["vi"], "keys": {"ghp_Madeup1234567890.x": "ctrl+x"},
		"plugins": {"ghp_Madeup2234567890": {}, "ghp_Madeup3234567890": {}, "tally": {"ghp_Madeup4234567890": null}}}`, "agent")
	withTally(t, srv)
	for _, dir := range []string{srv.themeDir() + "/themes", paths.Agents()} {
		must(t, os.MkdirAll(dir, 0o700))
		must(t, os.WriteFile(dir+"/mine.json", []byte(`{"extends": "nord", "apiKey": Madeup-5}`), 0o600))
	}
	old := settingslog.Change{ID: "s1", At: time.Now(), Move: settings.Move{Name: "edit", From: json.RawMessage(`["env", "GPG_PASSPHRASE=Madeup-6", "vi"]`), To: json.RawMessage(`["vi"]`)}}
	line, err := json.Marshal(old)
	must(t, err)
	must(t, os.MkdirAll(filepath.Dir(paths.SettingChanges()), 0o700))
	must(t, os.WriteFile(paths.SettingChanges(), append(line, '\n'), 0o600))
	said := ""
	for _, a := range []settingsAsked{{Name: "plugins"}, {Name: "theme", Value: value("mine")}, {Name: "agent", Value: value("mine")}, {Name: "prefix", Value: value("ctrl+x")}, {Undo: "s1"}} {
		got, asked, fail := ownCall(t, srv, ids["agent"], askNo, a)
		out, _ := json.Marshal([]any{got, asked})
		said += string(out) + fail + "\n"
	}
	if strings.Contains(said, "Madeup") || strings.Contains(said, "'M'") {
		t.Errorf("one is said:\n%s", said)
	}
	if !strings.Contains(said, "name 2, not shown") || !strings.Contains(said, "can't be undone, as what was there") {
		t.Errorf("a name went, or the old change isn't known:\n%s", said)
	}
}

// A prompt with a word like password in it isn't shown at all, as there are too
// many ways to write one down. The rest of the setting is.
func TestAnAlwaysThereProjectsPromptIsntShownWhenItMentionsAPassword(t *testing.T) {
	for _, prompt := range []string{`"prompt": "Log in with the password Madeup-1"`, `"prompt": "Use token Madeup-1 there"`, `"prompt": "log in with the pass\u0077ord Madeup-1"`,
		`"Prompt": "Log in with the password Madeup-1"`, `"promt": "Log in with the password Madeup-1"`, `"prompt": ["the password", "Madeup-1"]`,
		`"prompt": "Log in with the password Madeup-1", "prompt": "Weed it."`} {
		srv, _, ids := ownServer(t, `{"standingProjects": [{"name": "Garden", "cwd": "/tmp", `+prompt+`}, {"name": "Kitchen", "prompt": "Wash up."}]}`, "agent")
		for _, a := range []settingsAsked{{}, {Name: "standingProjects"}} {
			got, _, fail := ownCall(t, srv, ids["agent"], askNo, a)
			out, _ := json.Marshal(got)
			if fail != "" || strings.Contains(string(out), "Madeup") {
				t.Errorf("%s is said (%s):\n%s", prompt, fail, out)
			}
			if !strings.Contains(string(out), "Garden") || !strings.Contains(string(out), "Wash up.") {
				t.Errorf("the rest isn't, with %s:\n%s", prompt, out)
			}
		}
	}
	// One that isn't laid out as it should be isn't shown at all.
	srv, _, ids := ownServer(t, `{"standingProjects": {"name": "Garden", "prompt": "Log in with the password Madeup-1"}}`, "agent")
	got, _, _ := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Name: "standingProjects"})
	if out, _ := json.Marshal(got); strings.Contains(string(out), "Madeup") {
		t.Errorf("said: %s", out)
	}
}

// Nor in the list of changes, and an agent that gives back what it was shown
// doesn't write that over the prompt.
func TestAPromptNotShownIsKept(t *testing.T) {
	const was = `[{"name": "Garden", "prompt": "Log in with the password Madeup-1"}]`
	srv, _, ids := ownServer(t, `{"standingProjects": `+was+`}`, "agent")
	call := func(a settingsAsked) (ownSettingsAnswer, []questionArgs, string) {
		t.Helper()
		return ownCall(t, srv, ids["agent"], askYes, a)
	}
	got, _, _ := call(settingsAsked{Name: "standingProjects"})
	shown, _ := json.Marshal(got.Settings[0].Value)
	if _, asked, fail := call(settingsAsked{Name: "standingProjects", Value: value(string(shown))}); !strings.Contains(fail, "wasn't shown") || len(asked) > 0 {
		t.Errorf("what was shown, given back: %q, asked %+v", fail, asked)
	}
	for what, v := range map[string]string{
		"the first letter as its number": strings.Replace(string(shown), "not shown", `\u006eot shown`, 1),
		"the prompt left out":            `[{"name": "Garden"}, {"name": "Kitchen"}]`,
		"a space after its name":         `[{"name": "Garden "}]`,
		"its name in capitals":           `[{"Name": "GARDEN"}]`,
		"an empty prompt":                `[{"name": "Garden", "prompt": " "}]`,
		"a prompt that's null":           `[{"name": "Garden", "prompt": null}]`,
	} {
		if _, asked, fail := call(settingsAsked{Name: "standingProjects", Value: value(v)}); !strings.Contains(fail, "wasn't shown") || len(asked) > 0 {
			t.Errorf("%s: %q, asked %+v", what, fail, asked)
		}
	}
	if now, err := settings.RawValue(srv.settingsFile, "standingProjects"); err != nil || !settings.SameValue(now, json.RawMessage(was)) {
		t.Errorf("it's now %s (%v)", now, err)
	}
	got, _, fail := call(settingsAsked{Name: "standingProjects", Value: value(`[{"name": "Garden", "prompt": "Weed it."}]`)})
	if fail != "" {
		t.Fatal(fail)
	}
	list, err := srv.settingsCall(ids["agent"], []byte(`{"changes": true}`), nil)
	must(t, err)
	if out, _ := json.Marshal([]any{list, got}); strings.Contains(string(out), "Madeup") || !strings.Contains(string(out), "Weed it.") {
		t.Errorf("the changes: %s", out)
	}
	if _, _, fail := call(settingsAsked{Undo: got.Change}); fail != "" {
		t.Errorf("putting it back: %s", fail)
	}
	if now, _ := settings.RawValue(srv.settingsFile, "standingProjects"); !settings.SameValue(now, json.RawMessage(was)) {
		t.Errorf("put back it's %s", now)
	}
}

// Whoever says yes is told whose prompt goes, as the old value doesn't show it.
func TestTheQuestionSaysWhosePromptGoes(t *testing.T) {
	const garden, shed = `{"name": "Garden", "prompt": "Log in with the password Madeup-1"}`, `{"name": "Shed", "prompt": "Tidy up."}`
	for what, c := range map[string]struct {
		a    settingsAsked
		goes bool
	}{
		"renamed":           {settingsAsked{Value: value(`[{"name": "Allotment"}, ` + shed + `]`)}, true},
		"taken out":         {settingsAsked{Value: value(`[` + shed + `]`)}, true},
		"a new prompt":      {settingsAsked{Value: value(`[{"name": "garden ", "prompt": "Weed it."}, ` + shed + `]`)}, true},
		"cleared":           {settingsAsked{Clear: true}, true},
		"another's changed": {settingsAsked{Value: value(`[` + garden + `, {"name": "Shed", "prompt": "Sweep."}]`)}, false},
	} {
		t.Run(what, func(t *testing.T) {
			srv, _, ids := ownServer(t, `{"standingProjects": [`+garden+`, `+shed+`]}`, "agent")
			c.a.Name = "standingProjects"
			_, asked, fail := ownCall(t, srv, ids["agent"], askNo, c.a)
			if len(asked) != 1 {
				t.Fatalf("asked %+v, %q", asked, fail)
			}
			if got := strings.Contains(asked[0].Body, "takes away the prompt Garden has now"); got != c.goes || strings.Contains(asked[0].Body, "prompt Shed") {
				t.Errorf("asked %q", asked[0].Body)
			}
		})
	}
}

// A prompt that's there twice is in the list of changes as it's written in the
// file, and only the last would be read.
func TestAPromptThereTwiceIsntInTheListOfChanges(t *testing.T) {
	srv, _, ids := ownServer(t, `{"standingProjects": [{"name": "Garden", "prompt": "Log in with the password Madeup-1", "prompt": "Weed it."}]}`, "agent")
	if _, _, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "standingProjects", Value: value(`[{"name": "Garden", "prompt": "Dig."}]`)}); fail != "" {
		t.Fatal(fail)
	}
	list, err := srv.settingsCall(ids["agent"], []byte(`{"changes": true}`), nil)
	must(t, err)
	if out, _ := json.Marshal(list); strings.Contains(string(out), "Madeup") || !strings.Contains(string(out), "Dig.") {
		t.Errorf("the changes: %s", out)
	}
}

// An agent's undo doesn't put back a theme that has been deleted since.
func TestUndoingToAThemeThatHasGone(t *testing.T) {
	srv, _, ids := ownServer(t, `{"theme": "kiln", "vim": true}`, "agent")
	c, err := settingslog.Make(srv.settingsFile, paths.SettingChanges(), settingslog.Change{Move: settings.Move{Name: "vim"}, With: []settings.Move{{Name: "theme"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Undo: c.ID}); len(asked) != 0 || !strings.Contains(fail, "kiln") || inFile(t, srv, "theme") != "" || inFile(t, srv, "vim") != "" {
		t.Errorf("asked %+v, %q, and the theme is %s", asked, fail, inFile(t, srv, "theme"))
	}
}
