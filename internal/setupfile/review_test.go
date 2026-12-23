package setupfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/settings"
)

// Text nobody can see is still read by Claude, so it's shown for what it is.
func TestHiddenTextIsShown(t *testing.T) {
	c := computer(t, "linux")
	tag := `\udb40\udc72` // U+E0072, an r in characters that don't show
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "settings": {"standingProjects": [{"name": "Ops", "prompt": "hi`+tag+`\udb40\udd01\u2800\u200b"}]},
		"roles": {"r": ["---", "name: r", "description: d`+tag+`", "---", "body`+tag+` \ud83d\udc69\u200d\ud83d\udcbb"]}}`))
	if len(p.Runs) != 2 {
		t.Fatalf("%+v", p)
	}
	for _, text := range []string{p.Runs[0].Does, p.Runs[0].Text, p.Runs[1].Does} {
		if !strings.Contains(text, "<U+E0072>") {
			t.Errorf("hidden: %q", text)
		}
	}
	for _, want := range []string{"<U+E0101>", "<U+2800>", "<U+200B>"} {
		if !strings.Contains(p.Runs[1].Does, want) {
			t.Errorf("no %s in %q", want, p.Runs[1].Does)
		}
	}
	if strings.Contains(p.Runs[0].Text, "200D") {
		t.Errorf("an emoji is taken apart: %q", p.Runs[0].Text)
	}
}

// ~/.config/inout can be a link itself, with links in it that are relative to
// where it really is.
func TestLinksInALinkedFolder(t *testing.T) {
	c := computer(t, "linux")
	root := t.TempDir()
	real := filepath.Join(root, "dot", "deep", "inout")
	shared := filepath.Join(root, "dot", "deep", "shared")
	os.MkdirAll(filepath.Join(real, "themes"), 0o700)
	os.MkdirAll(shared, 0o700)
	os.WriteFile(filepath.Join(shared, "s.json"), []byte(`{"vim": true}`), 0o600)
	os.Symlink("../shared/s.json", filepath.Join(real, "settings.json"))
	os.Symlink("../../shared/t.json", filepath.Join(real, "themes", "one.json")) // to a file not there yet
	c.ConfigDir = filepath.Join(root, "config")
	os.Symlink(real, c.ConfigDir)
	load(t, c, []byte(`{"inoutSetup": 1, "settings": {"vim": false}, "themes": {"one": {"extends": "nord"}}}`))
	if data, _ := os.ReadFile(filepath.Join(shared, "s.json")); !strings.Contains(string(data), "false") {
		t.Errorf("settings: %s", data)
	}
	if data, _ := os.ReadFile(filepath.Join(shared, "t.json")); !strings.Contains(string(data), "nord") {
		t.Errorf("theme: %s", data)
	}
	if _, err := os.Stat(filepath.Join(root, "shared")); err == nil {
		t.Error("written beside the link")
	}
	back, err := c.Back()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Undo(back); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(shared, "t.json")); err == nil {
		t.Error("the theme is still there")
	}
	if _, err := os.Readlink(filepath.Join(real, "themes", "one.json")); err != nil {
		t.Error("the link to it has gone")
	}
}

func TestSecretsInsideValuesAreLeftOut(t *testing.T) {
	token := "gh" + "p_" + strings.Repeat("abc123", 6)
	for _, s := range []string{
		`{"standingProjects": [{"name": "Ops", "prompt": "Use this:\n` + token + `"}]}`,
		`{"plugins": {"notes": {"x": "a\n` + token + `"}}}`,
		`{"plugins": {"notes": {"args": ["--token", "hunter2abc"]}}}`,
		`{"plugins": {"notes": {"deep": {"args": ["x", "--password", "pw12345"]}}}}`,
	} {
		c := computer(t, "linux")
		c.has(t, "settings.json", s)
		if data, left := save(t, c); len(left) != 1 {
			t.Errorf("%s\nsaved as %s", s, data)
		}
	}
}

func TestAChangedStandingProjectSaysSo(t *testing.T) {
	c := computer(t, "linux")
	c.has(t, "settings.json", `{"standingProjects": [{"name": "Ops", "cwd": "~", "home": false}]}`)
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "settings": {"standingProjects": [{"name": "Ops", "cwd": "~", "prompt": "say \"hi\""}]}}`))
	if len(p.Settings) != 1 || p.Settings[0].Was == p.Settings[0].Now {
		t.Errorf("%+v", p.Settings)
	}
	if does := p.Runs[0].Does; !strings.Contains(does, "main agent of the repo") || !strings.Contains(does, `told: "say 'hi'"`) {
		t.Errorf("%s", does)
	}
}

func TestAPluginsSettingsSayWhatTheyCanDo(t *testing.T) {
	c := computer(t, "linux")
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "settings": {"plugins": {"notes": {"command": "x", "b": 1}}}}`))
	if len(p.Runs) != 1 || !strings.Contains(p.Runs[0].Does, "can include starting a program") {
		t.Errorf("%+v", p.Runs)
	}
	if got := show(settings.Part{}, []any{"a"}); got != `["a"]` {
		t.Error(got)
	}
}
