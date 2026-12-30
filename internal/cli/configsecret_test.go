package cli

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/setups"
)

// kept is a settings file with a made-up password in each place one could be.
const kept = `{
	"edit": ["env", "NOTES_TOKEN=Madeup-edit-1", "vi"],
	"view": ["less", "--password", "Madeup-view-2"],
	"shell": "PGPASS=Madeup-shell-3 zsh",
	"contextWindows": {"sk-Madeup-window-4": 1000000},
	"standingProjects": [{"name": "Garden", "prompt": "The password: Madeup-prompt-5"}],
	"plugins": {"tally": {"note": "Madeup-plugin-6", "token: Madeup-name-7": 1}},
	"password: Madeup-unknown-8": true,
	"vim": false
}`

func noneSaid(t *testing.T, what, text string) {
	t.Helper()
	if strings.Contains(strings.ToLower(text), "madeup") {
		t.Errorf("%s has one:\n%s", what, text)
	}
}

// Whoever runs inout config, an agent say, is never told a password this
// computer's settings have, in the answer, an error, the log or the question.
func TestConfigNeverSaysAPasswordThatsHere(t *testing.T) {
	t.Setenv("INOUT_SOCKET", "")
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	for name, setup := range map[string]string{
		"nothing the same": `{"stopPkill": false}`,
		"all of it":        `{"edit": ["vi"], "view": ["less"], "shell": "zsh", "contextWindows": {"big": 5}, "standingProjects": [{"name": "garden"}], "plugins": {"tally": {"note": "x"}}}`,
		"all of it wrong":  `{"edit": 3, "view": {"a": 1}, "shell": [], "contextWindows": 1, "standingProjects": {}, "plugins": []}`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newConfigRun(t)
			mine := filepath.Join(r.computer.ConfigDir, "settings.json")
			r.write(mine, kept)
			file := r.write(filepath.Join(r.computer.Home, "setup.json"), `{"inoutSetup": 1, "settings": `+setup+`}`)
			_, out := r.run(nil, "save")
			noneSaid(t, "save", out)
			saved, _ := os.ReadFile(filepath.Join(r.computer.Home, setups.Name))
			noneSaid(t, "the saved file", string(saved))
			_, out = r.run(nil, "load", file)
			noneSaid(t, "load with nobody to ask", out)
			if !strings.Contains(out, setupfile.NotSaid) && !strings.Contains(strings.Join(strings.Fields(out), " "), setupfile.NotSaid) {
				t.Errorf("load doesn't say something isn't shown:\n%s", out)
			}
			r.tab = "t1"
			asked := inWindow(t, "yes")
			_, out = r.run(nil, "load", file)
			noneSaid(t, "load", out)
			for i := range 2 { // back to the passwords, then away from them again
				_, out = r.run(nil, "undo")
				noneSaid(t, "undo", out)
				if i == 0 && name != "all of it wrong" && r.settings() != kept {
					t.Errorf("undo left %s", r.settings())
				}
			}
			for _, q := range *asked {
				noneSaid(t, "the question "+q.Title, q.Title+q.Body+q.Yes+q.Whole)
			}
			// Changed by hand to what can't be read.
			r.write(mine, strings.Replace(kept, `"vim": false`, `"vim": false,,`, 1))
			for _, args := range [][]string{{"save"}, {"load", file}, {"undo"}} {
				_, out = r.run(nil, args...)
				noneSaid(t, "a broken file's "+args[0], out)
			}
		})
	}
	noneSaid(t, "the log", logged.String())
}

// What a setup brings is shown whole, as somebody has to see what it starts.
func TestConfigLoadShowsWhatASetupBrings(t *testing.T) {
	r := newConfigRun(t)
	file := r.write(filepath.Join(r.computer.Home, "setup.json"), `{"inoutSetup": 1, "settings": {"edit": ["env", "KEY_TOKEN=Madeup-1", "vi"]}}`)
	if _, out := r.run(nil, "load", file); strings.Count(out, "KEY_TOKEN=Madeup-1") != 2 {
		t.Errorf("it isn't shown:\n%s", out)
	}
}

// Nor in what's wrong with something here, as that can quote it, or part of it.
func TestConfigDoesntQuoteAPasswordInWhatsWrong(t *testing.T) {
	const agent = `{"name": "Mine", "command": ["goose"], "prompt": ["{prompt}"], `
	for name, tc := range map[string]struct{ file, text, setup string }{
		"a shortcut":         {"settings.json", `{"prefix": "sk-Madeup-12345678"}`, `{}`},
		"a long address":     {"settings.json", `{"prefix": "postgres://admin:Madeup-1-long-password-xyz@db"}`, `{}`},
		"a theme's name":     {"settings.json", `{"theme": "sk-Madeup-12345678"}`, `{"settings": {"theme": "nord"}}`},
		"the agent":          {"settings.json", `{"agent": "sk-Madeup-12345678"}`, `{"settings": {"model": "opus"}}`},
		"a theme":            {"themes/mine.json", `{"extends": "nord", "colours": {"accent": "sk-Madeup-12345678"}}`, `{"settings": {"theme": "mine"}}`},
		"a theme's theme":    {"themes/mine.json", `{"extends": "nord", "colours": {"accent": "sk-Madeup-12345678"}}`, `{"themes": {"theirs": {"extends": "mine"}}}`},
		"an agent's model":   {"agents/mine.json", agent + `"models": [{"id": "-sk-Madeup-12345678", "name": "Big"}]}`, `{"agents": {"theirs": {"extends": "mine"}}}`},
		"a broken agent":     {"agents/mine.json", `{"command": ["--token", Madeup-1]}`, `{"agents": {"theirs": {"extends": "mine"}}}`},
		"an agent's field":   {"agents/mine.json", agent + `"API_TOKEN=Madeup-1": 1}`, `{"agents": {"theirs": {"extends": "mine"}}}`},
		"an agent's program": {"agents/mine.json", `{"name": "Mine", "command": ["API_TOKEN=Madeup-1 goose"], "prompt": ["{prompt}"]}`, `{"settings": {"agent": "mine"}, "roles": {"helper": ["---", "name: helper", "description: Helps.", "agent: mine", "---", "Help."]}}`},
		"a role":             {"roles/helper.md", "---\nname: helper\ndescription: Helps.\ninout:\n  plugins: sk-Madeup-12345\n---\nHelp.\n", `{}`},
		"a role's field":     {"roles/helper.md", "---\nname: helper\nsk-Madeup-12345678: x\n---\nHelp.\n", `{}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("INOUT_SOCKET", "")
			r := newConfigRun(t)
			r.computer.Program = func(name string) bool { return name == "goose" }
			r.write(filepath.Join(r.computer.ConfigDir, tc.file), tc.text)
			_, out := r.run(nil, "save")
			said := out
			file := r.write(filepath.Join(r.computer.Home, "setup.json"), strings.Replace(tc.setup, "{", `{"inoutSetup": 1, `, 1))
			if tc.setup == `{}` {
				file = r.write(file, `{"inoutSetup": 1, "settings": {"vim": true}}`)
			}
			_, out = r.run(nil, "load", file)
			said += out
			if !strings.Contains(said, "Nothing was changed") && !strings.Contains(said, "nothing to change") {
				t.Errorf("it wasn't read:\n%s", said)
			}
			if said = strings.ToLower(said); strings.Contains(said, "madeup") || strings.Contains(said, "sk-m") || strings.Contains(said, "'m'") {
				t.Errorf("it's quoted:\n%s", said)
			}
		})
	}
}

// A shortcut or a number isn't a password, whatever it's for.
func TestConfigSavesWhatOnlySoundsLikeAPassword(t *testing.T) {
	r := newConfigRun(t)
	r.computer.Declared = func() settings.PluginSettings {
		return settings.PluginSettings{"plugins.1password.minutes": {Type: "number", Max: 60}}
	}
	r.write(filepath.Join(r.computer.ConfigDir, "settings.json"), `{"keys": {"passwords.copy": "prefix P"}, "plugins": {"1password": {"minutes": 30}}}`)
	if _, out := r.run(nil, "save"); !strings.Contains(out, "2 settings") {
		t.Errorf("one is left out:\n%s", out)
	}
}

// What only sounds like one is said and saved: an always-there project's name,
// and what's wrong with something that the setup brings itself.
func TestConfigSaysWhatsHarmless(t *testing.T) {
	r := newConfigRun(t)
	r.write(filepath.Join(r.computer.ConfigDir, "settings.json"), `{"standingProjects": [{"name": "Credential rotation"}]}`)
	if _, out := r.run(nil, "save"); !strings.Contains(out, "1 setting") {
		t.Errorf("the project is left out:\n%s", out)
	}
	file := r.write(filepath.Join(r.computer.Home, "setup.json"), `{"inoutSetup": 1, "roles": {"helper": ["---", "name: helper", "description: Helps.", "agent: nowhere", "---", "Run it with --token $TOKEN."]}}`)
	_, out := r.run(nil, "load", file)
	if out = strings.Join(strings.Fields(out), " "); !strings.Contains(out, "there's no file for it") {
		t.Errorf("why isn't said:\n%s", out)
	}
}

// The question about undoing a setup shows the agent and role files that come
// back without what may be a password in them.
func TestUndoAsksWithoutThePasswordsInAFile(t *testing.T) {
	r := newConfigRun(t)
	r.write(filepath.Join(r.computer.ConfigDir, "roles", "critic.md"), "---\nname: critic\ndescription: Mine.\n---\nAPI key: Madeup-1\n")
	r.write(filepath.Join(r.computer.ConfigDir, "roles", "kind.md"), "---\nname: kind\ndescription: Mine.\n---\nBe kind.\n")
	r.write(filepath.Join(r.computer.ConfigDir, "agents", "helper.json"), `{"name": "Helper", "command": ["x", "--token", "Madeup-2"],}`)
	file := r.write(filepath.Join(r.computer.Home, "setup.json"), `{"inoutSetup": 1,
		"roles": {"critic": ["---", "name: critic", "description: Theirs.", "---", "Be blunt."], "kind": ["---", "name: kind", "description: Theirs.", "---", "Be blunt."]},
		"agents": {"helper": {"name": "Helper", "command": ["y"]}}}`)
	r.tab = "t1"
	asked := inWindow(t, "yes")
	if code, out := r.run(nil, "load", file); code != 0 {
		t.Fatal(out)
	}
	if code, out := r.run(nil, "undo"); code != 0 {
		t.Fatal(out)
	}
	q := (*asked)[len(*asked)-1]
	noneSaid(t, "the question "+q.Title, q.Body+q.Whole)
	if !strings.Contains(q.Whole, "Be kind.") || !strings.Contains(q.Whole, "can't be read as JSON") {
		t.Errorf("it doesn't show the rest:\n%s", q.Whole)
	}
}

// Undoing a setup says what an always-there project that comes back is first
// told, unless it mentions a password: which words are the password can't be told.
func TestUndoAsksWithoutAPromptThatMentionsAPassword(t *testing.T) {
	r := newConfigRun(t)
	r.write(filepath.Join(r.computer.ConfigDir, "settings.json"), `{"standingProjects": [{"name": "Garden", "prompt": "Log in with the password Madeup-1"}, {"name": "Kitchen", "prompt": "Wash up."}]}`)
	file := r.write(filepath.Join(r.computer.Home, "setup.json"), `{"inoutSetup": 1, "settings": {"standingProjects": [{"name": "Garden", "prompt": "Weed it."}, {"name": "Kitchen", "prompt": "Dry up."}]}}`)
	r.tab = "t1"
	asked := inWindow(t, "yes")
	if code, out := r.run(nil, "load", file); code != 0 {
		t.Fatal(out)
	}
	code, out := r.run(nil, "undo")
	if code != 0 {
		t.Fatal(out)
	}
	q := (*asked)[len(*asked)-1]
	said := strings.Join(strings.Fields(out+q.Body+q.Whole), " ")
	noneSaid(t, "undo", said)
	if !strings.Contains(said, setupfile.PromptNotSaid) || !strings.Contains(said, "Wash up.") {
		t.Errorf("it doesn't say there's a prompt, or the other one:\n%s", said)
	}
}
