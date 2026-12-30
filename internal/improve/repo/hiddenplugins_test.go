package repo

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	_ "github.com/AaronMachin/inout/internal/builtin/notes" // a plugin that declares its settings
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
)

// pluginSettings is InOut's settings with what a built-in plugin declares,
// and text of a plugin that declares nothing.
func pluginSettings(tok string) string {
	return `{
  "theme": "dark",
  "keys": {"new.session": "ctrl+n"},
  "plugins": {
    "notes": {
      "record": true,
      "model": "haiku",
      "askHours": 6
    },
    "madeup": {
      "token": "` + tok + `",
      "pin": 90817263,
      "more": {"hosts": ["made-up-host-1"]}
    }
  },
  "wheelLines": 3
}
`
}

func (r run) editInout(oldNew ...string) {
	r.t.Helper()
	was := r.tree(inoutSettings)
	now := strings.NewReplacer(oldNew...).Replace(was)
	if was == now {
		r.t.Fatalf("nothing to change in\n%s", was)
	}
	r.propose(inoutSettings, now)
	r.save()
}

func pluginRun(t *testing.T) run {
	t.Helper()
	f := newFixture(t)
	f.write(inoutSettings, pluginSettings(token))
	return f.start()
}

func TestHiddenPluginValuesStayOutOfTheHistoryTheRunAndTheDiff(t *testing.T) {
	r := pluginRun(t)
	r.editInout(`"theme": "dark"`, `"theme": "light"`, `"wheelLines": 3`, `"wheelLines": 5`)
	r.hides(token, "90817263", "made-up-host-1")
	p := r.patch()
	if strings.Contains(p, token) || strings.Contains(p, "90817263") || !strings.Contains(p, "light") {
		t.Errorf("the diff is\n%s", p)
	}
	kept := r.git("show", "main:"+inoutSettings)
	for _, shown := range []string{`"record": true`, `"model": "haiku"`, `"askHours": 6`, `"ctrl+n"`, `"token": "<hidden by InOut: plugins.madeup.token>"`} {
		if !strings.Contains(kept, shown) {
			t.Errorf("no %s in the history:\n%s", shown, kept)
		}
	}
	// A new token by hand, then every change accepted.
	r.write(inoutSettings, pluginSettings(token2))
	if a := r.apply(Choice{All: true}); len(a.Accepted) == 0 || len(a.Skipped) != 0 {
		t.Errorf("%+v", a)
	}
	want := strings.NewReplacer(`"dark"`, `"light"`, `"wheelLines": 3`, `"wheelLines": 5`).Replace(pluginSettings(token2))
	if got := r.read(inoutSettings); got != want {
		t.Errorf("the real settings are\n%s", got)
	}
	r.hides(token, token2, "90817263")
}

func TestAHiddenPluginValueIsNeverWrittenOver(t *testing.T) {
	line := `      "token": "<hidden by InOut: plugins.madeup.token>",` + "\n"
	for name, c := range map[string]struct {
		change []string
		want   func(string) string // nil when nothing may be written
	}{
		"the line below": {[]string{`"askHours": 6`, `"askHours": 8`}, func(s string) string { return strings.Replace(s, `"askHours": 6`, `"askHours": 8`, 1) }},
		"renamed":        {[]string{`"token":`, `"key":`}, func(s string) string { return strings.Replace(s, `"token":`, `"key":`, 1) }},
		"removed":        {[]string{line, ""}, nil},
		"given a value":  {[]string{"<hidden by InOut: plugins.madeup.token>", "something"}, nil},
		"shown":          {[]string{line, "", `"theme": "dark"`, `"theme": "<hidden by InOut: plugins.madeup.token>"`}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r := pluginRun(t)
			r.editInout(c.change...)
			a := r.apply(Choice{All: true})
			want := pluginSettings(token)
			if c.want != nil {
				want = c.want(want)
			}
			if got := r.read(inoutSettings); got != want {
				t.Errorf("%+v\n%s", a, got)
			}
			r.hides(token)
		})
	}
}

func TestInoutSettingsThatDontParseAreLeftOut(t *testing.T) {
	f := newFixture(t)
	f.write(claudeMD, "one\n")
	f.write(inoutSettings, pluginSettings(token)+"}")
	c := f.commit()
	if !slices.Equal(skippedPaths(c.Skipped), []string{inoutSettings}) || !slices.Equal(f.tracked(), []string{claudeMD}) {
		t.Errorf("%+v, tracked %q", c, f.tracked())
	}
	f.hides(token)
}

// A value shown when the run started, of a plugin that was taken out since:
// nothing says what it can be any more, so it's hidden.
func TestAValueHiddenSinceTheRunStartedIsKept(t *testing.T) {
	f := newFixture(t)
	manifest := "schema = 1\nid = \"madeup\"\nname = \"Made up\"\nversion = \"0.1.0\"\ndescription = \"x\"\napi = 1\n[run]\ncommand = [\"x\"]\n" +
		"[[settings]]\nkey = \"pin\"\ntitle = \"Pin\"\ntype = \"number\"\nmin = 1\nmax = 99999999\ndefault = 1\n"
	dir := paths.PluginDir("madeup")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(dir+"/inout-plugin.toml", []byte(manifest), 0o644)
	os.WriteFile(paths.PluginsFile(), []byte(`{"madeup": {"enabled": true}}`), 0o644)
	f.write(inoutSettings, pluginSettings(token))
	r := f.start()
	if !strings.Contains(r.tree(inoutSettings), "90817263") {
		t.Fatalf("a number the plugin declares is hidden:\n%s", r.tree(inoutSettings))
	}
	// What the plugin's value is, in another setting: it's no secret, as it was
	// shown when the run started.
	r.editInout(`"theme": "dark"`, `"theme": "light"`, `"wheelLines": 3`, `"wheelLines": 90817263`)
	os.Remove(paths.PluginsFile())
	if p, _ := r.Patch(context.Background(), r.ID); strings.Contains(string(p), `"pin": 90817263`) {
		t.Errorf("the diff shows it:\n%s", p)
	}
	if a := r.apply(Choice{All: true}); len(a.Accepted) == 0 || len(a.Skipped) != 0 {
		t.Errorf("%+v", a)
	}
	got := r.read(inoutSettings)
	if back := strings.NewReplacer(`"light"`, `"dark"`, `"wheelLines": 90817263`, `"wheelLines": 3`).Replace(got); back != pluginSettings(token) {
		t.Errorf("the real settings are\n%s", got)
	}
}

func TestWhatIsHiddenInInoutsSettings(t *testing.T) {
	newFixture(t)
	for in, hidden := range map[string]bool{
		`{"plugins": {"notes": {"model": "opus-typed"}}}`: true, // not one of its choices
		`{"plugins": {"notes": {"askHours": 5000}}}`:      true,
		`{"plugins": {"notes": {"claude": "x"}}}`:         true,
		`{"plugins": {"notes": {"record": [true]}}}`:      true,
		`{"Plugins": {"x": {"a": "b"}}}`:                  true,
		`{"plugins.madeup.host": "x"}`:                    true, // slips InOut's loader names
		`{"plugins.madeup": {"pin": 7}}`:                  true,
		`{"plugin": {"madeup": {"a": "b"}}}`:              true,
		`{"standingProjects": [{"name": "Webhook relay", "about": "Session: weekly notes. Fix key: rotation"}]}`:                                 false,
		`{"theme": "dark", "keyPopup": {"corner": "x"}, "improvements": {"enabled": true, "day": "monday"}, "notifications": {"quiet": "22-8"}}`: false,
		`{"plugins": "x"}`:                                      true,
		`{"shell": "API_TOKEN=abc zsh"}`:                        true,
		`{"plugins": {"notes": {"model": "sonnet"}}}`:           false,
		`{"plugins": {"notes": {"record": null}}}`:              false,
		`{"keys": {"open.key": "ctrl+k"}, "shell": "/bin/zsh"}`: false,
	} {
		b, why := hide(inoutSettings, testKey, []byte(in))
		if why != "" || (len(b.made) > 0) != hidden || !json.Valid(b.data) {
			t.Errorf("%s became %s, %s", in, b.data, why)
		}
	}
}

// A token saved in InOut while a change is accepted: one waits for the other.
func TestATokenSavedDuringAnAcceptIsKept(t *testing.T) {
	f := newFixture(t)
	for i := range 120 {
		rel := inoutSettings
		if i%2 == 1 {
			rel = ".Config/inout/settings.json" // the list may name it so, on a Mac
		}
		f.write(rel, pluginSettings(token))
		b, why := hide(rel, testKey, []byte(pluginSettings(token)))
		if why != "" {
			t.Fatal(why)
		}
		want := &file{"100644", bytes.Replace(b.data, []byte(`"dark"`), []byte(`"light"`), 1)}
		var both sync.WaitGroup
		var saved error
		both.Add(1)
		go func() {
			defer both.Done()
			saved = settings.Swap(f.path(rel), []settings.Move{{Name: "plugins.madeup.token", To: json.RawMessage(`"` + token2 + `"`), From: json.RawMessage(`"` + token + `"`)}}, func() error { return nil })
		}()
		f.put(testKey, rel, entry{"100644", blobID(b.data)}, want)
		both.Wait()
		if saved == nil && !strings.Contains(f.read(rel), token2) {
			t.Fatalf("time %d: the new token was lost", i)
		}
	}
}

// The digest is looked over for what is hidden in the settings also when the
// history leaves them out.
func TestScrubReadsSettingsTheHistoryLeavesOut(t *testing.T) {
	f := newFixture(t)
	f.write("dotfiles/inout.json", pluginSettings(token))
	os.MkdirAll(filepath.Dir(f.path(inoutSettings)), 0o755)
	if err := os.Symlink(f.path("dotfiles/inout.json"), f.path(inoutSettings)); err != nil {
		t.Fatal(err)
	}
	f.write(claudeSettings, secretSettings(token2)+"}")
	f.commit()
	got, err := f.Scrub([]byte("a " + token + " b " + token2 + " c " + inAuth + " the model is haiku"))
	if err != nil || string(got) != "a [hidden] b [hidden] c [hidden] the model is haiku" {
		t.Errorf("%s, %v", got, err)
	}
}
