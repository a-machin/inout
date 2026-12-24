package cli

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/setupfile"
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
		"nothing the same": `{"cursor": "bar"}`,
		"all of it":        `{"edit": ["vi"], "view": ["less"], "shell": "zsh", "contextWindows": {"big": 5}, "standingProjects": [{"name": "garden"}], "plugins": {"tally": {"note": "x"}}}`,
		"all of it wrong":  `{"edit": 3, "view": {"a": 1}, "shell": [], "contextWindows": 1, "standingProjects": {}, "plugins": []}`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newConfigRun(t)
			settings := filepath.Join(r.computer.ConfigDir, "settings.json")
			r.write(settings, kept)
			file := r.write(filepath.Join(r.computer.Home, "setup.json"), `{"inoutSetup": 1, "settings": `+setup+`}`)
			_, out := r.run(nil, "save")
			noneSaid(t, "save", out)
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
			r.write(settings, strings.Replace(kept, `"vim": false`, `"vim": false,,`, 1))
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
