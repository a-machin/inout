package setupfile

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
)

const critic = `---
name: critic
description: Reads a draft and says what is weak.
model: haiku
inout:
  label: Critic
---
Read the draft.

Say what is weak in it, <plainly> & briefly.
`

// computer is a made-up one, with programs on it.
func computer(t *testing.T, goos string, programs ...string) Computer {
	t.Helper()
	t.Setenv("SHELL", "/bin/sh")
	dir := t.TempDir()
	at := time.Date(2026, 12, 23, 22, 0, 0, 0, time.UTC)
	c := Computer{
		ConfigDir: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "state"), Home: filepath.Join(dir, "home"),
		OS: goos, Version: "v1.0.0",
		Program: func(name string) bool { return slices.Contains(programs, name) },
		Plugin:  func(id string) bool { return id == "notes" },
		Declared: func() settings.PluginSettings {
			return settings.PluginSettings{"plugins.notes.askHours": {Type: "number", Min: 1, Max: 24}, "plugins.notes.step": {Type: "number", Max: 9},
				"plugins.notes.token": {Type: "text"}, "plugins.tally.step": {Type: "number", Max: 9}}
		},
		Now: func() time.Time { at = at.Add(time.Minute); return at },
	}
	for _, d := range []string{c.ConfigDir, c.Home} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := roles.InstallBuiltins(filepath.Join(c.ConfigDir, "roles")); err != nil {
		t.Fatal(err)
	}
	return c
}

func (c Computer) has(t *testing.T, path, text string) {
	t.Helper()
	path = filepath.Join(c.ConfigDir, path)
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (c Computer) text(path string) string {
	data, err := os.ReadFile(filepath.Join(c.ConfigDir, path))
	if err != nil {
		return "(none)"
	}
	return string(data)
}

// all is every file in the config folder, to see that nothing changed.
func (c Computer) all(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(c.ConfigDir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(path)
			b.WriteString(path + "\n" + string(data) + "\n")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func save(t *testing.T, c Computer) ([]byte, []Left) {
	t.Helper()
	data, _, left, err := c.Save()
	if err != nil {
		t.Fatal(err)
	}
	return data, left
}

func planOf(t *testing.T, c Computer, data []byte) Plan {
	t.Helper()
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.Plan(f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func load(t *testing.T, c Computer, data []byte) Plan {
	t.Helper()
	p := planOf(t, c, data)
	if err := c.Load(p); err != nil {
		t.Fatal(err)
	}
	return p
}

func leftFor(left []Left, what string) string {
	for _, l := range left {
		if l.What == what {
			return l.Why
		}
	}
	return ""
}

func whats(cs []Change) string {
	var out []string
	for _, c := range cs {
		out = append(out, c.What)
	}
	return strings.Join(out, ", ")
}

func TestThereAndBack(t *testing.T) {
	mac := computer(t, "darwin", "code")
	mac.has(t, "settings.json", `{"theme": "mine", "scrollback": 50000, "edit": ["code", "--wait"], "keys": {"help": "f1"}, "model": "opus"}`)
	mac.has(t, "themes/base.json", `{"name": "Base", "extends": "nord", "colours": {"accent": "#ffcc00"}}`)
	mac.has(t, "themes/mine.json", `{"name": "Mine", "extends": "base", "glow": 1}`)
	mac.has(t, "roles/critic.md", critic)
	data, left := save(t, mac)
	if len(left) > 0 {
		t.Errorf("left out: %v", left)
	}
	if strings.Contains(string(data), "standing") {
		t.Errorf("InOut's own roles are in it:\n%s", data)
	}

	pc := computer(t, "linux", "code")
	p := load(t, pc, data)
	if len(p.Left) > 0 {
		t.Errorf("doesn't fit: %v", p.Left)
	}
	want, _ := settings.Load(filepath.Join(mac.ConfigDir, "settings.json"))
	got, _ := settings.Load(filepath.Join(pc.ConfigDir, "settings.json"))
	if got.Theme != want.Theme || got.Scrollback != 50000 || got.Edit[0] != "code" || got.Keys["help"] != "f1" {
		t.Errorf("settings: %+v", got)
	}
	if pc.text("roles/critic.md") != critic {
		t.Errorf("role: %q", pc.text("roles/critic.md"))
	}
	if !strings.Contains(pc.text("themes/mine.json"), `"glow": 1`) {
		t.Errorf("theme: %s", pc.text("themes/mine.json"))
	}
	again, _ := save(t, pc)
	f, _ := Parse(data)
	g, _ := Parse(again)
	if !sameJSON(f.Settings, g.Settings) || len(g.Folders["themes"]) != 2 || len(g.Folders["roles"]) != 1 {
		t.Errorf("saved again it's\n%s\nnot\n%s", again, data)
	}
	if p := planOf(t, pc, data); !p.Nothing() || len(p.Settings)+len(p.Files)+len(p.Runs) > 0 {
		t.Errorf("loading it twice changes something: %+v", p)
	}
}

func TestAMacsSetupOnLinux(t *testing.T) {
	mac := computer(t, "darwin", "/opt/fish", "mate", "nvim")
	os.MkdirAll(filepath.Join(mac.Home, "ops"), 0o700)
	mac.has(t, "settings.json", `{"shell": "/opt/fish", "edit": ["mate", "-w"], "view": ["nvim", "-R"], "vim": false,
		"standingProjects": [{"name": "Ops", "cwd": "~/ops", "prompt": "Check\nthe queue"}, {"name": "Lab", "role": "chemist"}, {"name": "Read", "role": "critic", "prompt": "Hello"}],
		"plugins": {"notes": {"askHours": 3}, "tally": {"step": 2}}}`)
	mac.has(t, "roles/critic.md", critic)
	data, _ := save(t, mac)

	pc := computer(t, "linux", "nvim")
	pc.has(t, "settings.json", `{"shell": "/usr/bin/zsh"}`)
	p := load(t, pc, data)
	for what, why := range map[string]string{
		"Program for a shell tab": "/opt/fish isn't on this computer", "Program for editing files": "mate isn't on this computer",
		"Always-there project Ops": "there is no folder ~/ops here", "Always-there project Lab": "there is no role chemist here",
		"Plugin tally, step": "that plugin isn't installed here",
	} {
		if got := leftFor(p.Left, what); got != why {
			t.Errorf("%s: %q, not %q", what, got, why)
		}
	}
	got, _ := settings.Load(filepath.Join(pc.ConfigDir, "settings.json"))
	if got.Shell != "/usr/bin/zsh" || got.Vim || len(got.StandingProjects) != 1 || len(got.Plugins) != 1 {
		t.Errorf("%+v", got)
	}
	var runs string
	for _, r := range p.Runs {
		runs += r.What + ": " + r.Does + "\n"
	}
	for _, want := range []string{"Always-there project Read: each time InOut's server starts, it starts a Claude session", "as the role critic. The session is first told: \"Hello\"", "role critic: Claude can be started as this. \"Reads a draft"} {
		if !strings.Contains(runs, want) {
			t.Errorf("what it could run doesn't say %q:\n%s", want, runs)
		}
	}
	if strings.Contains(runs, "mate") {
		t.Errorf("says it would run what it leaves out:\n%s", runs)
	}
}

// What a setup would change, and what undo puts back, say a theme's name.
func TestAThemeIsSaidByItsName(t *testing.T) {
	a := computer(t, "darwin")
	a.has(t, "settings.json", `{"theme": "x1"}`)
	a.has(t, "themes/x1.json", `{"name": "Sea", "extends": "nord"}`)
	data, _ := save(t, a)
	b := computer(t, "linux")
	b.has(t, "settings.json", `{"theme": {"light": "x1", "dark": "x2"}}`)
	b.has(t, "themes/x1.json", `{"name": "Sand", "extends": "light"}`)
	b.has(t, "themes/x2.json", `{"name": "Night", "extends": "nord"}`)
	p := load(t, b, data)
	i := slices.IndexFunc(p.Settings, func(c Change) bool { return c.What == "Theme" })
	if i < 0 || p.Settings[i].Was != "Sand when it's light, Night when it's dark" || p.Settings[i].Now != "Sea" {
		t.Fatalf("settings: %+v", p.Settings)
	}
	k, err := b.Back()
	if err != nil {
		t.Fatal(err)
	}
	i = slices.IndexFunc(k.Settings, func(c Change) bool { return c.What == "Theme" })
	if i < 0 || k.Settings[i].Was != "Sea" || k.Settings[i].Now != "Sand when it's light, Night when it's dark" {
		t.Errorf("undo: %+v", k.Settings)
	}
}

func TestJoiningTwoThatDiffer(t *testing.T) {
	a := computer(t, "darwin")
	a.has(t, "settings.json", `{"vim": false, "motion": "off", "keys": {"help": "f1", "zoom": "f2"}}`)
	a.has(t, "themes/one.json", `{"extends": "nord"}`)
	a.has(t, "themes/both.json", `{"extends": "nord"}`)
	data, _ := save(t, a)

	b := computer(t, "linux")
	b.has(t, "settings.json", `{"motion": "on", "scrollback": 2000, "topBar": true, "keys": {"zoom": "f3", "palette": "f4"}, "sparkle": 1}`)
	b.has(t, "themes/both.json", `{"extends": "dracula"}`)
	b.has(t, "themes/here.json", `{"extends": "dracula"}`)
	p := load(t, b, data)
	if got := whats(p.Settings); got != "Vim keys, Animation, Shortcut for help, Shortcut for zoom" {
		t.Errorf("changes: %s", got)
	}
	if c := p.Settings[1]; c.Was != "on" || c.Now != "off" {
		t.Errorf("motion: %+v", c)
	}
	if got := whats(p.Files); got != "theme both, theme one" || p.Files[0].Was != "yours here" || p.Files[1].Was != "" {
		t.Errorf("files: %+v", p.Files)
	}
	// topBar is set to what it would be anyway, so there's nothing to say of it.
	if got := whats(p.Kept); got != "theme here, How far back you can scroll, Shortcut for palette" {
		t.Errorf("kept: %s", got)
	}
	got, _ := settings.Load(filepath.Join(b.ConfigDir, "settings.json"))
	if got.Vim || got.Motion != "off" || got.Scrollback != 2000 || got.Keys["help"] != "f1" || got.Keys["zoom"] != "f2" || got.Keys["palette"] != "f4" {
		t.Errorf("%+v", got)
	}
	if !strings.Contains(b.text("settings.json"), "sparkle") || !strings.Contains(b.text("themes/here.json"), "dracula") {
		t.Error("something only here has gone")
	}
}

func TestAFileThatIsntRightChangesNothing(t *testing.T) {
	good, _ := save(t, func() Computer {
		c := computer(t, "darwin")
		c.has(t, "settings.json", `{"vim": false}`)
		c.has(t, "roles/critic.md", critic)
		return c
	}())
	for name, c := range map[string]struct{ text, says string }{
		"half of it":      {string(good[:len(good)/2]), "stops before its end"},
		"all but the end": {strings.TrimSuffix(string(good), "}\n"), "stops before its end"},
		"empty":           {"", ""},
		"a slip":          {"{\n\"inoutSetup\": 1,\n\"settings\": {vim: 1}}", "line 3"},
		"more after it":   {string(good) + "{}", "JSON"},
		"a theme":         {`{"extends": "nord"}`, "isn't a setup"},
		"a list":          {`[]`, "isn't a setup"},
		"newer":           {`{"inoutSetup": 3, "from": {"inout": "v9.0.0"}, "settings": {"vim": false}}`, "newer InOut (v9.0.0)"},
		"settings a list": {`{"inoutSetup": 1, "settings": []}`, "has to be an object"},
		"role as text":    {`{"inoutSetup": 1, "settings": {"vim": false}, "roles": {"critic": "x"}}`, "list of its lines"},
		"up a folder":     {`{"inoutSetup": 1, "roles": {"../critic": ["x"]}}`, "can't be the name of a file"},
		"theme up":        {`{"inoutSetup": 1, "themes": {"../settings": {"extends": "nord"}}}`, "can't be the name of a file"},
		"from the root":   {`{"inoutSetup": 1, "themes": {"/tmp/x": {}}}`, "can't be the name of a file"},
		"hidden":          {`{"inoutSetup": 1, "themes": {".x": {}}}`, "can't be the name of a file"},
		"backslash":       {`{"inoutSetup": 1, "themes": {"..\\x": {}}}`, "can't be the name of a file"},
		"one by case":     {`{"inoutSetup": 1, "themes": {"Nord": {}, "nord": {}}}`, "two themes"},
	} {
		if _, err := Parse([]byte(c.text)); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, not %q", name, err, c.says)
		}
	}
}

func TestWhatANewerOneAddsIsLeftOut(t *testing.T) {
	c := computer(t, "linux")
	p := load(t, c, []byte(`{"inoutSetup": 1, "from": {"inout": "v1.9.0", "mood": "good"},
		"settings": {"vim": false, "sparkle": true, "motion": "wobble"},
		"gadgets": {"other": {}},
		"themes": {"new": {"extends": "not-yet"}, "newer": {"extends": "new"}, "ok": {"extends": "nord"}},
		"roles": {"odd": ["---", "name: odd", "description: d", "sparkle: 1", "---", "x"], "other": ["---", "name: else", "description: d", "---", "x"]}}`))
	for _, what := range []string{"sparkle", "Animation", "gadgets", "theme new", "theme newer", "role odd", "role other"} {
		if leftFor(p.Left, what) == "" {
			t.Errorf("doesn't say %s was left out: %+v", what, p.Left)
		}
	}
	if got, _ := settings.Load(filepath.Join(c.ConfigDir, "settings.json")); got.Vim || len(got.Problems) > 0 {
		t.Errorf("%+v", got)
	}
	if c.text("themes/new.json") != "(none)" || c.text("themes/ok.json") == "(none)" || c.text("roles/odd.md") != "(none)" {
		t.Error("the wrong files were written")
	}
}

func TestAThemeThatIsntThereIsntChosen(t *testing.T) {
	c := computer(t, "linux")
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "settings": {"theme": {"light": "light", "dark": "gone"}}}`))
	if why := leftFor(p.Left, "Theme"); !strings.Contains(why, `no theme called "gone"`) || !p.Nothing() {
		t.Errorf("%+v", p)
	}
}

func TestUndo(t *testing.T) {
	c := computer(t, "linux")
	c.has(t, "settings.json", `{"vim":true}`)
	c.has(t, "themes/mine.json", `{"extends": "dracula"}`)
	before := c.all(t)
	if _, err := c.Back(); !errors.Is(err, ErrNothingKept) {
		t.Errorf("with nothing loaded: %v", err)
	}
	setup := []byte(`{"inoutSetup": 1, "settings": {"vim": false}, "themes": {"mine": {"extends": "nord"}, "two": {"extends": "nord"}}}`)
	load(t, c, setup)
	after := c.all(t)
	back, err := c.Back()
	if err != nil || len(back.Files) != 3 || len(back.Edited) > 0 {
		t.Fatalf("%+v %v", back, err)
	}
	if err := c.Undo(back); err != nil {
		t.Fatal(err)
	}
	if got := c.all(t); got != before {
		t.Errorf("not as it was:\n%s", got)
	}
	// And an undo can be undone.
	if back, err = c.Back(); err != nil {
		t.Fatal(err)
	}
	if err := c.Undo(back); err != nil {
		t.Fatal(err)
	}
	if got := c.all(t); got != after {
		t.Errorf("the setup isn't back:\n%s", got)
	}
	c.has(t, "settings.json", `{"vim": false, "motion": "off"}`)
	if back, _ = c.Back(); !slices.Equal(back.Edited, []string{"settings.json"}) {
		t.Errorf("edited: %v", back.Edited)
	}
}

func TestAWriteThatFailsChangesNothing(t *testing.T) {
	c := computer(t, "linux")
	c.has(t, "settings.json", `{"vim": true}`)
	c.has(t, "themes/one.json", `{"extends": "dracula"}`)
	before := c.all(t)
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "settings": {"vim": false}, "themes": {"one": {"extends": "nord"}, "two": {"extends": "nord"}}}`))
	p.writes[len(p.writes)-1].Path = "themes/one.json/no.json" // a file in a file can't be written
	p.writes[len(p.writes)-1].Existed = false
	if err := c.write(p.writes); err == nil {
		t.Fatal("it was written")
	}
	if got := c.all(t); got != before {
		t.Errorf("not as it was:\n%s", got)
	}
}

func TestAFileChangedMeanwhileStopsIt(t *testing.T) {
	c := computer(t, "linux")
	c.has(t, "settings.json", `{"vim": true}`)
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "settings": {"vim": false}, "themes": {"one": {"extends": "nord"}}}`))
	c.has(t, "settings.json", `{"vim": true, "motion": "off"}`)
	before := c.all(t)
	if err := c.Load(p); !errors.Is(err, ErrMoved) || c.all(t) != before {
		t.Errorf("%v", err)
	}
}

func TestSettingsHereThatCantBeReadStopIt(t *testing.T) {
	c := computer(t, "linux")
	c.has(t, "settings.json", `{"vim": `)
	f, _ := Parse([]byte(`{"inoutSetup": 1, "themes": {"one": {"extends": "nord"}}}`))
	if _, err := c.Plan(f); err == nil || !strings.Contains(err.Error(), "here can't be read") {
		t.Errorf("%v", err)
	}
	if _, _, _, err := c.Save(); err == nil {
		t.Error("half a settings.json was saved")
	}
}

func TestALinkStaysALink(t *testing.T) {
	c := computer(t, "linux")
	real := filepath.Join(t.TempDir(), "dotfiles.json")
	os.WriteFile(real, []byte(`{"vim": true}`), 0o640)
	at := filepath.Join(c.ConfigDir, "settings.json")
	if err := os.Symlink(real, at); err != nil {
		t.Fatal(err)
	}
	load(t, c, []byte(`{"inoutSetup": 1, "settings": {"vim": false}}`))
	st, _ := os.Lstat(at)
	data, _ := os.ReadFile(real)
	if st.Mode()&os.ModeSymlink == 0 || !strings.Contains(string(data), "false") {
		t.Errorf("%v %s", st.Mode(), data)
	}
}

func TestSecretsAreLeftOut(t *testing.T) {
	c := computer(t, "darwin", "code")
	c.has(t, "settings.json", `{"vim": false, "edit": ["code", "--token", "abc123"],
		"plugins": {"notes": {"apiKey": "hunter2", "askHours": 3}},
		"standingProjects": [{"name": "Ops", "prompt": "the password: hunter2"}]}`)
	c.has(t, "roles/critic.md", critic+"\nUse api_key=hunter2 for it.\n")
	c.has(t, "themes/mine.json", `{"extends": "nord", "secret": "hunter2"}`)
	data, left := save(t, c)
	if strings.Contains(string(data), "hunter2") || strings.Contains(string(data), "abc123") || !strings.Contains(string(data), "askHours") {
		t.Errorf("%s", data)
	}
	if len(left) != 5 || !strings.Contains(leftFor(left, "role critic"), "line 12") {
		t.Errorf("left: %+v", left)
	}
}

func TestAnOldShippedRoleIsntCarried(t *testing.T) {
	c := computer(t, "darwin")
	c.has(t, "roles/scout.md", c.text("roles/scout.md")+"\nThe user's own rule.\n")
	data, _ := save(t, c)
	f, _ := Parse(data)
	if got := f.Folders["roles"]; len(got) != 1 || got[0].ID != "scout" {
		t.Errorf("%d roles", len(got))
	}
	pc := computer(t, "linux")
	if p := planOf(t, pc, data); len(p.Files) != 1 || p.Files[0].Was != "InOut's own" {
		t.Errorf("%+v", p.Files)
	}
}

// What a file says can't move the cursor, hide itself or start a new line.
func TestNothingInAFileReachesTheTerminal(t *testing.T) {
	c := computer(t, "linux", "x\x1b[2Jy")
	bad := `\u001b[2J\u202e\r\u0007`
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "from": {"os": "`+bad+`"}, "`+bad+`": 1,
		"settings": {"edit": ["x\u001b[2Jy"], "keys": {"a`+bad+`": "f1"}, "`+bad+`": 1,
			"standingProjects": [{"name": "N`+bad+`", "prompt": "p`+bad+`\nq"}]},
		"themes": {"one": {"name": "T`+bad+`", "extends": "nord"}},
		"roles": {"r": ["---", "name: r", "description: \"d`+strings.ReplaceAll(bad, `\`, `\\`)+`\"", "---", "body`+bad+`"]}}`))
	if len(p.Runs) != 3 || len(p.Files) != 2 {
		t.Errorf("%+v", p)
	}
	check := func(texts ...string) {
		for _, s := range texts {
			if strings.ContainsAny(s, "\x1b\r\a\u202e") {
				t.Errorf("%q", s)
			}
		}
	}
	check(p.From.OS, p.From.InOut)
	for _, x := range append(append(p.Settings, p.Files...), p.Kept...) {
		check(x.What, x.Was, x.Now)
	}
	for _, x := range p.Left {
		check(x.What, x.Why)
	}
	for _, x := range p.Runs {
		check(x.What, x.Does, x.Text)
	}
}

// What a setup would change is printed, so none of a plugin's text is in it.
// One saved before that was left out still loads.
func TestAPluginsTextIsNotInThePlan(t *testing.T) {
	c := computer(t, "darwin")
	c.has(t, "settings.json", `{"plugins": {"notes": {"token": "Qwerty-1", "note": "Qwerty-2", "step": 2}}}`)
	p := load(t, c, []byte(`{"inoutSetup": 1, "settings": {"plugins": {"notes": {"token": "Qwerty-3", "step": 5}, "tally": {"token": "Qwerty-4"}}}}`)) // tally isn't installed
	said := fmt.Sprintf("%+v %+v %+v %+v", p.Settings, p.Kept, p.Left, p.Runs)
	if strings.Contains(said, "Qwerty") || strings.Count(said, hiddenValue) < 2 || !strings.Contains(said, "Was:2 Now:5") || !strings.Contains(said, "tally") {
		t.Error(said)
	}
	got, _ := os.ReadFile(c.settingsFile())
	if !strings.Contains(string(got), "Qwerty-3") || !strings.Contains(string(got), "Qwerty-2") {
		t.Errorf("loaded as %s", got)
	}
}

// What was left out of a setup stays as it is where that's loaded, and undo
// brings back the rest beside it.
func TestWhatWasLeftOutStaysWhereItsLoaded(t *testing.T) {
	a, b := computer(t, "darwin"), computer(t, "linux")
	a.has(t, "settings.json", `{"plugins": {"notes": {"token": "Qwerty-1", "undeclared": 7, "step": 5}}}`)
	data, left := save(t, a)
	if strings.Contains(string(data), "Qwerty") || leftFor(left, "notes.token") != MayBeSecret || leftFor(left, "notes.undeclared") != MayBeSecret || len(left) != 2 {
		t.Fatalf("saved %s, and left %+v", data, left)
	}
	b.has(t, "settings.json", `{"plugins": {"notes": {"token": "Qwerty-9", "step": 2}}}`)
	of := func() string {
		s, _ := settings.Load(b.settingsFile())
		return string(s.Plugins["notes"])
	}
	load(t, b, data)
	if got := of(); !strings.Contains(got, `"Qwerty-9"`) || !strings.Contains(got, "5") {
		t.Errorf("loaded as %s", got)
	}
	back, err := b.Back()
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Undo(back); err != nil {
		t.Fatal(err)
	}
	if got := of(); !strings.Contains(got, `"Qwerty-9"`) || !strings.Contains(got, "2") {
		t.Errorf("undone it's %s", got)
	}
}

// A plugin's table that it doesn't declare is left out and named, empty or not,
// and never the names in it. Where the setup is loaded, its own stays.
func TestAPluginsTableItDoesntDeclareIsLeftOut(t *testing.T) {
	for _, table := range []string{`{}`, `{"Qwerty-1": {}}`, `{"Qwerty-1": {"Qwerty-2": 3}}`} {
		a, b := computer(t, "darwin"), computer(t, "linux")
		a.has(t, "settings.json", `{"plugins": {"notes": {"accounts": `+table+`, "step": 5}}}`)
		data, left := save(t, a)
		if len(left) != 1 || left[0] != (Left{"notes.accounts", MayBeSecret}) || strings.Contains(string(data), "accounts") || strings.Contains(string(data), "Qwerty") {
			t.Fatalf("%s: saved %s, and left %+v", table, data, left)
		}
		b.has(t, "settings.json", `{"plugins": {"notes": {"accounts": {"theirs": {}}, "step": 2}}}`)
		load(t, b, data)
		s, _ := settings.Load(b.settingsFile())
		if got := string(s.Plugins["notes"]); !strings.Contains(got, `"theirs"`) || !strings.Contains(got, "5") {
			t.Errorf("%s: loaded as %s", table, got)
		}
	}
}

// A key taken away goes along, and is said in words.
func TestKeysTakenAwayGoAlong(t *testing.T) {
	a := computer(t, "darwin")
	a.has(t, "settings.json", `{"keys": {"new-tab": "none prefix T", "zoom": "prefix none", "board": "none prefix none", "help": "", "forum": "f1"}}`)
	data, _ := save(t, a)
	b := computer(t, "linux")
	p := load(t, b, data)
	got := map[string]string{}
	for _, c := range p.Settings {
		got[c.What] = c.Now
	}
	want := map[string]string{"Shortcut for new-tab": "no key at any time, prefix T", "Shortcut for zoom": "no key after the prefix", "Shortcut for board": "no key",
		"Shortcut for help": "no key at any time", "Shortcut for forum": "f1"}
	if !maps.Equal(got, want) {
		t.Errorf("said %v, want %v", got, want)
	}
	s, _ := settings.Load(filepath.Join(b.ConfigDir, "settings.json"))
	if s.Keys["new-tab"] != "none prefix T" || s.Keys["board"] != "none prefix none" {
		t.Errorf("loaded %v", s.Keys)
	}
}
