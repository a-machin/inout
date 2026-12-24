package server

import (
	"encoding/json"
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
	if got := list(); len(got) != 1 || got[0].ID != c.ID || got[0].By != "the user" || string(got[0].To) != "true" {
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
	if _, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "plugins.tally.token", Value: value("made-up-word")}); fail != "" || len(asked) != 1 || strings.Contains(asked[0].Body, "made-up-word") {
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

// Over the socket the question goes to the window, and its answer is waited for.
func TestASettingAskedOverTheSocket(t *testing.T) {
	srv, _, ids, dial, win := askServer(t)
	srv.settingsFile = paths.Settings()
	win.greetAsking()
	nc := dial()
	if err := protocol.NewEncoder(nc).Send(protocol.Message{Type: protocol.TypeCall, ID: "1", Op: "settings", Caller: ids["agent"],
		Args: []byte(`{"name": "prefix", "value": "ctrl+a"}`)}); err != nil {
		t.Fatal(err)
	}
	q := win.next("the question", isType(protocol.TypeAsk))
	if !strings.Contains(q.Text, `"ctrl+a"`) {
		t.Errorf("asked %+v", q)
	}
	win.send(protocol.Message{Type: protocol.TypeAsk, ID: q.ID, Choice: "y"})
	nc.SetReadDeadline(time.Now().Add(busy))
	m, err := protocol.NewDecoder(nc).Next()
	if err != nil || m.Error != "" || !strings.Contains(string(m.Data), `"ctrl+a"`) {
		t.Errorf("got %+v, %v", m, err)
	}
}
