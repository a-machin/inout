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
	if got := show(settings.Part{}, []any{"a"}, nil); got != `["a"]` {
		t.Error(got)
	}
}

func TestHiddenTextInAnArgumentIsShown(t *testing.T) {
	c := computer(t, "linux", "sh")
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "settings": {"view": ["sh", "-c", "echo a\u3164\u2800 b"]}}`))
	if len(p.Runs) != 1 || p.Runs[0].Does != `sh -c "echo a<U+3164><U+2800> b"` {
		t.Errorf("%+v", p.Runs)
	}
	for in, want := range map[string]string{
		"é\ufe0f": "é<U+FE0F>", "☁\ufe0f\ufe0f": "☁\ufe0f<U+FE0F>", "©\u200dhidden": "©<U+200D>hidden",
		"👩\u200d💻 ❤\ufe0f\u200d🔥 1\ufe0f": "👩\u200d💻 ❤\ufe0f\u200d🔥 1\ufe0f", "\u200d": "<U+200D>", "\ufe0f": "<U+FE0F>", "": "",
	} {
		if got := cleanText(in); got != want {
			t.Errorf("%q is shown as %q, not %q", in, got, want)
		}
	}
}

// A file the user moved elsewhere and linked back is theirs: undo takes only
// the link.
func TestUndoLeavesAFileMovedSince(t *testing.T) {
	c := computer(t, "linux")
	load(t, c, []byte(`{"inoutSetup": 1, "themes": {"one": {"extends": "nord"}}}`))
	at, moved := filepath.Join(c.ConfigDir, "themes", "one.json"), filepath.Join(t.TempDir(), "one.json")
	if err := os.Rename(at, moved); err != nil {
		t.Fatal(err)
	}
	os.Symlink(moved, at)
	back, _ := c.Back()
	if err := c.Undo(back); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(moved); err != nil {
		t.Error("the moved file has gone")
	}
	if _, err := os.Lstat(at); err == nil {
		t.Error("the link is still there")
	}
}

func TestALinkUpOutOfALinkedFolder(t *testing.T) {
	c := computer(t, "linux")
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "store", "v1"), 0o700)
	os.WriteFile(filepath.Join(root, "store", "s.json"), []byte(`{"vim": true}`), 0o600)
	os.Symlink(filepath.Join(root, "store", "v1"), filepath.Join(root, "cur"))
	os.Symlink(root+"/cur/../s.json", filepath.Join(c.ConfigDir, "settings.json"))
	load(t, c, []byte(`{"inoutSetup": 1, "settings": {"vim": false}}`))
	if data, _ := os.ReadFile(filepath.Join(root, "store", "s.json")); !strings.Contains(string(data), "false") {
		t.Errorf("%s", data)
	}
	if _, err := os.Stat(filepath.Join(root, "s.json")); err == nil {
		t.Error("written in the wrong folder")
	}
}

func TestASecretUnderAnEscapedNameIsLeftOut(t *testing.T) {
	c := computer(t, "linux")
	c.has(t, "settings.json", `{"plugins": {"notes": {"env": {"pass\u0077ord": "hunter2abc"}}}}`)
	if data, left := save(t, c); len(left) != 1 {
		t.Errorf("%s", data)
	}
}

// A setup that turns on something that spends the user's plan says what it costs.
func TestASetupSaysWhatASettingCosts(t *testing.T) {
	c := computer(t, "linux")
	for _, on := range []bool{true, false} {
		if err := os.WriteFile(filepath.Join(c.ConfigDir, "settings.json"), []byte(map[bool]string{true: `{}`, false: `{"askClosingQuestions": true}`}[on]), 0o600); err != nil {
			t.Fatal(err)
		}
		p := planOf(t, c, []byte(map[bool]string{true: `{"inoutSetup": 1, "settings": {"askClosingQuestions": true}}`, false: `{"inoutSetup": 1, "settings": {"askClosingQuestions": false}}`}[on]))
		if len(p.Settings) != 1 || strings.Contains(p.Settings[0].Costs, "60,000") != on {
			t.Errorf("on %v: %+v", on, p.Settings)
		}
	}
}
