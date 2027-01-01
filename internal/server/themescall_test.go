package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/acts"
)

// themesDo makes the themes call as the agent.
func themesDo(t *testing.T, srv *Server, caller string, args themesAsked) (got themeAnswer, fail string) {
	t.Helper()
	raw, _ := json.Marshal(args)
	out, err := srv.themesCall(caller, raw)
	if err != nil {
		return got, err.Error()
	}
	return out.(themeAnswer), ""
}

func themeFile(srv *Server, id string) string {
	text, _ := os.ReadFile(filepath.Join(srv.themeDir(), "themes", id+".json"))
	return string(text)
}

func TestAnAgentMakesAThemeAndUndoesIt(t *testing.T) {
	srv, _, ids := ownServer(t, `{"theme": "nord"}`, "agent")
	made, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "make", ID: "nord", Name: "Warm Nord", Colours: map[string]string{"accent": "d08770"}})
	if fail != "" || made.ID != "warm-nord" || made.Name != "Warm Nord" || !made.Own || made.InUse || made.Change == "" || !strings.Contains(themeFile(srv, "warm-nord"), "#d08770") {
		t.Fatalf("made %+v, %q, the file is %s", made, fail, themeFile(srv, "warm-nord"))
	}
	if inFile(t, srv, "theme") != `"nord"` {
		t.Error("making one used it")
	}
	was := themeFile(srv, "warm-nord")
	changed, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "change", ID: "warm-nord", Colours: map[string]string{"accent": "#ebcb8b"}})
	if fail != "" || !strings.Contains(themeFile(srv, "warm-nord"), "#ebcb8b") {
		t.Fatalf("changing gave %+v, %q", changed, fail)
	}
	// Only the last change to it can be undone.
	if _, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "undo", Change: made.Change}); !strings.Contains(fail, "changed since") {
		t.Errorf("undoing the first gave %q", fail)
	}
	if _, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "undo", Change: changed.Change}); fail != "" || themeFile(srv, "warm-nord") != was {
		t.Fatalf("undoing gave %q, the file is %s", fail, themeFile(srv, "warm-nord"))
	}
	if _, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "undo", Change: made.Change}); fail != "" || themeFile(srv, "warm-nord") != "" {
		t.Fatalf("undoing the first gave %q, the file is %s", fail, themeFile(srv, "warm-nord"))
	}
}

func TestAnAgentRenamesAndDeletesATheme(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	made, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "make", ID: "nord", Name: "Warm"})
	if fail != "" {
		t.Fatal(fail)
	}
	if got, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "rename", ID: "warm", Name: "Warmer"}); fail != "" || got.Name != "Warmer" || got.ID != "warm" {
		t.Fatalf("renaming gave %+v, %q", got, fail)
	}
	was := themeFile(srv, made.ID)
	gone, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "delete", ID: "warm"})
	if fail != "" || themeFile(srv, "warm") != "" || gone.Change == "" {
		t.Fatalf("deleting gave %+v, %q", gone, fail)
	}
	if _, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "undo", Change: gone.Change}); fail != "" || themeFile(srv, "warm") != was {
		t.Fatalf("undoing gave %q, the file is %s", fail, themeFile(srv, "warm"))
	}
}

func TestACopyOfTheUsersThemeStandsOnItsOwn(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	for _, args := range []themesAsked{
		{Action: "make", ID: "nord", Name: "Warm", Colours: map[string]string{"accent": "#d08770"}},
		{Action: "make", ID: "warm", Name: "Warmer", Colours: map[string]string{"accent": "#ebcb8b"}},
		{Action: "delete", ID: "warm"},
	} {
		if _, fail := themesDo(t, srv, ids["agent"], args); fail != "" {
			t.Fatalf("%+v gave %q", args, fail)
		}
	}
	if got, fail := themesDo(t, srv, ids["agent"], themesAsked{ID: "warmer"}); fail != "" || got.Name != "Warmer" {
		t.Errorf("the copy is %+v, %q", got, fail)
	}
}

func TestWhatAThemeCallRefuses(t *testing.T) {
	srv, _, ids := ownServer(t, `{"theme": "warm"}`, "agent")
	if _, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "make", ID: "nord", Name: "Wa\u200brm"}); !strings.Contains(fail, "don't show") {
		t.Errorf("a name with something hidden gave %q", fail)
	}
	if _, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "make", ID: "nord", Name: "Warm"}); fail != "" {
		t.Fatal(fail)
	}
	set := srv.tabs.cfg()
	set.Theme.Name = "warm"
	srv.tabs.setSettings(set)
	was := themeFile(srv, "warm")
	for name, tc := range map[string]struct {
		args themesAsked
		want string
	}{
		"InOut's own":    {themesAsked{Action: "change", ID: "nord", Colours: map[string]string{"accent": "#ffffff"}}, "comes with InOut"},
		"one in use":     {themesAsked{Action: "delete", ID: "warm"}, "in use"},
		"not a colour":   {themesAsked{Action: "change", ID: "warm", Colours: map[string]string{"accent": "teal"}}, "isn't a colour"},
		"no such colour": {themesAsked{Action: "change", ID: "warm", Colours: map[string]string{"glow": "#ffffff"}}, "no colour called"},
		"no colours":     {themesAsked{Action: "change", ID: "warm"}, "which colours"},
		"no such theme":  {themesAsked{Action: "change", ID: "nope", Colours: map[string]string{"accent": "#ffffff"}}, "no such file"},
		"a path":         {themesAsked{Action: "delete", ID: "../settings"}, "no such file"},
		"the wrong case": {themesAsked{Action: "delete", ID: "Warm"}, "no such file"},
		"no theme":       {themesAsked{Action: "delete"}, "which theme"},
		"no name":        {themesAsked{Action: "rename", ID: "warm"}, "new name"},
		"no such action": {themesAsked{Action: "paint"}, "no action"},
		"no such change": {themesAsked{Action: "undo", Change: "nope"}, "no change to undo"},
	} {
		if _, fail := themesDo(t, srv, ids["agent"], tc.args); !strings.Contains(fail, tc.want) {
			t.Errorf("%s gave %q, want %q", name, fail, tc.want)
		}
	}
	if themeFile(srv, "warm") != was {
		t.Error("a refusal changed the file")
	}
	list, err := srv.themesCall(ids["agent"], nil)
	must(t, err)
	at := slices.IndexFunc(list.([]themeListed), func(l themeListed) bool { return l.ID == "warm" })
	if at < 0 || !list.([]themeListed)[at].Own || !list.([]themeListed)[at].InUse {
		t.Errorf("the list is %+v", list)
	}
}

// Every setting goes back at once, asked about once and undone by one id.
func TestPuttingEverySettingBackIsOneChange(t *testing.T) {
	srv, _, ids := ownServer(t, `{"vim": true, "shell": "/bin/zsh", "theme": "nord", "plugins": {"tally": {"note": "made-up-word"}}}`, "agent")
	withTally(t, srv)
	all := settingsAsked{Name: "all", Clear: true}
	if _, asked, fail := ownCall(t, srv, ids["agent"], askNo, all); len(asked) != 1 || !strings.Contains(fail, "said no") || inFile(t, srv, "vim") != "true" {
		t.Fatalf("a no gave %q, asked %+v", fail, asked)
	}
	got, asked, fail := ownCall(t, srv, ids["agent"], askYes, all)
	if fail != "" || got.Change == "" || len(asked) != 1 || asked[0].Title != "Change 3 of your settings?" {
		t.Fatalf("a yes gave %+v, %q, asked %+v", got, fail, asked)
	}
	if inFile(t, srv, "vim")+inFile(t, srv, "shell")+inFile(t, srv, "theme") != "" {
		t.Error("some weren't put back")
	}
	// The plugin's text isn't kept, so it stays and isn't said.
	if inFile(t, srv, "plugins.tally.note") != `"made-up-word"` || !strings.Contains(got.Note, "plugins.tally.note") || strings.Contains(got.Note+asked[0].Body+asked[0].Whole, "made-up-word") {
		t.Errorf("of the plugin's it says %q", got.Note)
	}
	if _, _, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Undo: got.Change}); fail != "" || inFile(t, srv, "vim") != "true" || inFile(t, srv, "shell") != `"/bin/zsh"` || inFile(t, srv, "theme") != `"nord"` {
		t.Errorf("undoing gave %q", fail)
	}
}

// It's asked about even when no setting there asks by itself.
func TestPuttingEverySettingBackAlwaysAsks(t *testing.T) {
	srv, _, ids := ownServer(t, `{"vim": true}`, "agent")
	if _, asked, _ := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Name: "all", Clear: true}); len(asked) != 1 {
		t.Errorf("asked %+v", asked)
	}
	srv, _, ids = ownServer(t, `{}`, "agent")
	if _, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "all", Clear: true}); len(asked) != 0 || !strings.Contains(fail, "already") {
		t.Errorf("with none set it gave %q, asked %+v", fail, asked)
	}
}

func TestAnAgentTurnsAPairOver(t *testing.T) {
	s := themedServer(t, `{"theme": {"light": "solarized-light", "dark": "nord"}}`)
	s.shows("nord")
	if said, err := s.turnSide(); err != nil || !strings.Contains(said, "solarized-light") {
		t.Fatalf("gave %q, %v", said, err)
	}
	s.shows("solarized-light")
	one := themedServer(t, `{"theme": "nord"}`)
	if _, err := one.turnSide(); err == nil {
		t.Error("one theme has another side")
	}
	if _, can := acts.Find("toggle-theme"); !can {
		t.Error("an agent can't run it")
	}
}

func TestABrokenThemeIsDeletedAndPutBack(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	path := filepath.Join(srv.themeDir(), "themes", "torn.json")
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	const torn = "{\"name\": \"Caf\xe9\", " // cut off, and not UTF-8
	must(t, os.WriteFile(path, []byte(torn), 0o644))
	gone, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "delete", ID: "torn"})
	if fail != "" || themeFile(srv, "torn") != "" {
		t.Fatalf("deleting gave %+v, %q", gone, fail)
	}
	if _, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "undo", Change: gone.Change}); fail != "" || themeFile(srv, "torn") != torn {
		t.Errorf("undoing gave %q, the file is %q", fail, themeFile(srv, "torn"))
	}
}

func TestALinkedThemeIsntDeleted(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	path := filepath.Join(srv.themeDir(), "themes", "warm.json")
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	kept := filepath.Join(t.TempDir(), "warm.json")
	must(t, os.WriteFile(kept, []byte(`{"name": "Warm", "extends": "nord"}`), 0o644))
	must(t, os.Symlink(kept, path))
	if _, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "delete", ID: "warm"}); !strings.Contains(fail, "is a link") || themeFile(srv, "warm") == "" {
		t.Errorf("gave %q", fail)
	}
}

// One of the user's that changes InOut's own of the same name is copied whole.
func TestACopyOfAThemeOverInOutsOwn(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	path := filepath.Join(srv.themeDir(), "themes", "nord.json")
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte(`{"name": "My Nord", "extends": "nord", "colours": {"accent": "#d08770"}}`), 0o644))
	made, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "make", ID: "nord", Name: "Copy"})
	if fail != "" || strings.Contains(themeFile(srv, made.ID), "extends") {
		t.Fatalf("made %+v, %q: %s", made, fail, themeFile(srv, made.ID))
	}
	if _, fail := themesDo(t, srv, ids["agent"], themesAsked{Action: "delete", ID: "nord"}); fail != "" {
		t.Errorf("deleting the first gave %q", fail)
	}
}

// The window only takes a yes to what it has room to show.
func TestPuttingManySettingsBackIsAShortQuestion(t *testing.T) {
	srv, _, ids := ownServer(t, `{"vim": true, "shell": "/bin/zsh", "theme": "nord", "motion": "off", "layout": "compact", "keys": {"new-tab": "ctrl+n"}}`, "agent")
	_, asked, _ := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Name: "all", Clear: true})
	if len(asked) != 1 || strings.Contains(asked[0].Body, "\n") || len(asked[0].Body) > 500 || !strings.Contains(asked[0].Body, "/bin/zsh") || !strings.Contains(asked[0].Body, "back to InOut's defaults") {
		t.Errorf("asked %+v", asked)
	}
}

func TestAPairWithABrokenSideIsntTurnedOver(t *testing.T) {
	s := themedServer(t, `{"theme": {"light": "mine", "dark": "nord"}}`)
	if said, err := s.turnSide(); err == nil || s.themed.light {
		t.Errorf("gave %q, %v", said, err)
	}
}

// A Mac's disk finds the user's Nord.json for nord, which is InOut's own.
func TestInOutsOwnThemeIsntTheUsersInAnotherCase(t *testing.T) {
	srv, _, ids := ownServer(t, `{}`, "agent")
	path := filepath.Join(srv.themeDir(), "themes", "Nord.json")
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte(`{"name": "Mine", "extends": "nord"}`), 0o644))
	for _, args := range []themesAsked{{Action: "delete", ID: "nord"}, {Action: "change", ID: "nord", Colours: map[string]string{"accent": "#ffffff"}}} {
		if _, fail := themesDo(t, srv, ids["agent"], args); !strings.Contains(fail, "comes with InOut") {
			t.Errorf("%s gave %q", args.Action, fail)
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Error("the user's own went")
	}
}

// A password in a theme's file is never in what the tool answers.
func TestAPasswordInAThemesFileIsNeverSaid(t *testing.T) {
	srv, _, ids := ownServer(t, `{"theme": {"light": "nord", "dark": "bad"}, "plugins": {"ghp_Madeup1234567890": {"a.b": 1}}}`, "agent")
	must(t, os.MkdirAll(filepath.Join(srv.themeDir(), "themes"), 0o700))
	for id, text := range map[string]string{
		"bad":    `{"extends": "nord", "colours": {"accent": "sk-Madeup-12345678"}}`,
		"broken": `{"extends": "nord", "apiKey": Madeup-2}`,
		"long":   `{"extends": "nord", "name": "Warm colours for long dark evenings sk-Madeup-12345678"}`,
		"leans":  `{"extends": "long", "name": "Warm colours for long dark evening too sk-Madeup-12345678"}`,
		"odd":    `{"extends": "nord", "name": "password: Madeup-3", "API_TOKEN=Madeup-4": 1}`,
	} {
		must(t, os.WriteFile(filepath.Join(srv.themeDir(), "themes", id+".json"), []byte(text), 0o600))
	}
	said := ""
	add := func(out any, err error) {
		text, _ := json.Marshal(out)
		said += string(text) + "\n"
		if err != nil {
			said += err.Error() + "\n"
		}
	}
	add(srv.themesCall(ids["agent"], nil))
	for _, id := range []string{"bad", "broken", "long", "odd"} {
		for _, a := range []themesAsked{{ID: id}, {Action: "make", ID: id}, {Action: "change", ID: id, Colours: map[string]string{"accent": "#ebcb8b"}}, {Action: "rename", ID: id, Name: "Mine"}} {
			raw, _ := json.Marshal(a)
			add(srv.themesCall(ids["agent"], raw))
		}
	}
	add(srv.themesCall(ids["agent"], []byte(`{"action": "delete", "id": "long"}`)))
	got, asked, fail := ownCall(t, srv, ids["agent"], askNo, settingsAsked{Name: allSettings, Clear: true})
	add([]any{got, asked, fail}, nil)
	if low := strings.ToLower(said); strings.Contains(low, "madeup") || strings.Contains(low, "sk-m") || strings.Contains(low, "'m'") {
		t.Errorf("one is said:\n%s", said)
	}
	if !strings.Contains(said, "not shown, as it looks like") {
		t.Errorf("nothing was held back:\n%s", said)
	}
}

func TestTheOtherSideSaysNoPassword(t *testing.T) {
	dir := setup(t)
	must(t, os.MkdirAll(filepath.Join(dir, "themes"), 0o700))
	must(t, os.WriteFile(filepath.Join(dir, "themes", "bad.json"), []byte(`{"extends": "nord", "colours": {"accent": "sk-Madeup-12345678"}}`), 0o600))
	s := themedServerIn(t, dir, `{"theme": {"light": "bad", "dark": "nord"}}`)
	s.settingsMu.Lock()
	s.themed.light = false
	s.settingsMu.Unlock()
	if _, err := s.turnSide(); err == nil || strings.Contains(err.Error(), "Madeup") || !strings.Contains(err.Error(), "not shown") {
		t.Errorf("it says %v", err)
	}
}

// Undoing that turns closing questions back on among others, and says what they cost.
func TestSeveralSettingsAtOnceSayWhatOneCosts(t *testing.T) {
	srv, _, ids := ownServer(t, `{"vim": true, "shell": "/bin/zsh", "askClosingQuestions": true}`, "agent")
	got, asked, fail := ownCall(t, srv, ids["agent"], askYes, settingsAsked{Name: "all", Clear: true})
	if fail != "" || len(asked) != 1 || strings.Contains(asked[0].Body, "60,000") {
		t.Fatalf("turning it off gave %q, asked %+v", fail, asked)
	}
	_, asked, fail = ownCall(t, srv, ids["agent"], askYes, settingsAsked{Undo: got.Change})
	if fail != "" || len(asked) != 1 || !strings.Contains(asked[0].Body, "60,000") {
		t.Errorf("turning it on gave %q, asked %+v", fail, asked)
	}
}
