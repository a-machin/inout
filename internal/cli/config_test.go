package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/setups"
)

// configRun is a computer to run inout config on, with somebody to answer.
type configRun struct {
	t        *testing.T
	computer setupfile.Computer
	asked    []string
	tab      string // it's run in
}

func newConfigRun(t *testing.T) *configRun {
	dir := t.TempDir()
	at := time.Date(2026, 12, 23, 22, 0, 0, 0, time.UTC)
	r := &configRun{t: t, computer: setupfile.Computer{
		ConfigDir: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "state"), Home: filepath.Join(dir, "home"),
		OS: "linux", Version: "v1", Program: func(string) bool { return true }, Plugin: func(string) bool { return true },
		Now: func() time.Time { at = at.Add(time.Second); return at },
	}}
	for _, d := range []string{r.computer.ConfigDir, r.computer.Home} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// run is one inout config with answers typed in turn, nil for nobody there.
func (r *configRun) run(answers []string, args ...string) (int, string) {
	var out bytes.Buffer
	c := configCmd{computer: r.computer, out: &out, err: &out, width: 80, tab: r.tab}
	if answers != nil {
		c.ask = func(q string) string {
			r.asked = append(r.asked, q)
			out.WriteString(q + "\n")
			if len(answers) == 0 {
				return ""
			}
			a := answers[0]
			answers = answers[1:]
			return a
		}
	}
	code := c.run(args)
	return code, out.String()
}

func (r *configRun) write(path, text string) string {
	r.t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
	return path
}

func (r *configRun) settings() string {
	data, _ := os.ReadFile(filepath.Join(r.computer.ConfigDir, "settings.json"))
	return string(data)
}

func TestConfigSaveLoadUndo(t *testing.T) {
	a, b := newConfigRun(t), newConfigRun(t)
	a.write(filepath.Join(a.computer.ConfigDir, "settings.json"), `{"vim": false, "edit": ["code", "--wait"]}`)
	a.write(filepath.Join(a.computer.ConfigDir, "roles", "critic.md"), "---\nname: critic\ndescription: Says what is weak.\n---\nBe blunt.\n")
	if code, out := a.run(nil, "save"); code != 0 || !strings.Contains(out, "Saved this setup to ~/inout-setup.json: 2 settings, no themes, no agents and 1") {
		t.Fatalf("%d %s", code, out)
	}
	file := filepath.Join(a.computer.Home, setups.Name)
	if st, err := os.Stat(file); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", st, err)
	}

	// Nobody to ask: it's shown, and nothing changes.
	code, out := b.run(nil, "load", file)
	if code != 0 || b.settings() != "" || !strings.Contains(out, "Vim keys: on → off") || !strings.Contains(out, "Nothing was changed. This only") {
		t.Errorf("%d %s", code, out)
	}
	if code, out = b.run([]string{""}, "load", file); code != 0 || b.settings() != "" || !strings.Contains(out, "Nothing was changed.") {
		t.Errorf("enter loaded it: %d %s", code, out)
	}
	if code, out = b.run([]string{"r", "y"}, "load", file); code != 0 || !strings.Contains(b.settings(), `"vim": false`) {
		t.Errorf("%d %s", code, out)
	}
	for _, want := range []string{"Program for editing files: code --wait", "Role critic: Claude can be started as this. \"Says", "Be blunt.", "Loaded."} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if code, out = b.run(nil, "undo"); code != 0 || b.settings() != "" || !strings.Contains(out, "settings.json taken away") {
		t.Errorf("%d %s", code, out)
	}
	if code, _ = b.run(nil, "undo"); code != 0 || !strings.Contains(b.settings(), `"vim": false`) {
		t.Errorf("the undo wasn't undone: %d %s", code, b.settings())
	}
	b.write(filepath.Join(b.computer.ConfigDir, "settings.json"), `{"vim": true}`)
	if code, out = b.run(nil, "undo"); code != 1 || b.settings() != `{"vim": true}` {
		t.Errorf("took out a change without asking: %d %s", code, out)
	}
	if code, _ = b.run([]string{"y"}, "undo"); code != 0 || b.settings() != "" {
		t.Errorf("%d %s", code, b.settings())
	}
}

func TestConfigSaveKeepsWhatIsThere(t *testing.T) {
	r := newConfigRun(t)
	other := r.write(filepath.Join(r.computer.Home, "notes.json"), `{"mine": 1}`)
	if code, out := r.run([]string{"y"}, "save", other); code != 1 || len(r.asked) > 0 || !strings.Contains(out, "isn't a setup") {
		t.Errorf("%d %s", code, out)
	}
	r.run(nil, "save", "~/s.json")
	was, _ := os.ReadFile(filepath.Join(r.computer.Home, "s.json"))
	r.write(filepath.Join(r.computer.ConfigDir, "settings.json"), `{"vim": false}`)
	if code, _ := r.run(nil, "save", "~/s.json"); code != 1 {
		t.Error("replaced with nobody to ask")
	}
	r.run([]string{"n"}, "save", "~/s.json")
	if now, _ := os.ReadFile(filepath.Join(r.computer.Home, "s.json")); !bytes.Equal(was, now) {
		t.Error("replaced after a no")
	}
	r.run([]string{"y"}, "save", "~/s.json")
	if now, _ := os.ReadFile(filepath.Join(r.computer.Home, "s.json")); bytes.Equal(was, now) {
		t.Error("not replaced after a yes")
	}
}

// With no file it asks for one, which can be dropped on the terminal.
func TestConfigLoadAsksForTheFile(t *testing.T) {
	r := newConfigRun(t)
	file := r.write(filepath.Join(r.computer.Home, "my setups", "one.json"), `{"inoutSetup": 1, "settings": {"vim": false}}`)
	for _, typed := range []string{"~/my setups/one.json", strings.ReplaceAll(file, " ", `\ `) + " ", "'" + file + "'"} {
		if code, out := r.run([]string{typed}, "load"); code != 0 || !strings.Contains(out, "Vim keys") {
			t.Errorf("%s: %d %s", typed, code, out)
		}
	}
	if code, _ := r.run(nil, "load"); code != 2 {
		t.Error("nobody to ask and no file")
	}
	if code, out := r.run([]string{}, "load", "--wait", file+"x"); code != 1 || !strings.Contains(out, "Nothing was changed") || !strings.Contains(out, "Press enter to close this.") {
		t.Errorf("%d %s", code, out)
	}
	for _, args := range [][]string{{}, {"send"}, {"load", "a", "b"}, {"undo", "x"}, {"save", "--force"}} {
		if code, _ := r.run(nil, args...); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}
}

func TestSetupSaysHowToBringASetup(t *testing.T) {
	noSystemClaude(t)
	for _, fresh := range []bool{true, false} {
		var out, errOut bytes.Buffer
		home := t.TempDir()
		runSetup(setupEnv{getenv: envOf(map[string]string{"PATH": filepath.Join(home, ".local", "bin")}), home: home, goos: "darwin", fresh: fresh}, &out, &errOut)
		if strings.Contains(out.String(), "inout config load") != fresh {
			t.Errorf("fresh %v: %s", fresh, out.String())
		}
	}
}

func TestProgramHereFindsClaudeOffPath(t *testing.T) {
	noSystemClaude(t)
	home := t.TempDir()
	getenv := envOf(map[string]string{"PATH": t.TempDir()})
	if programHere(getenv, home, "claude") {
		t.Error("there is none")
	}
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !programHere(getenv, home, "claude") {
		t.Error("one off PATH wasn't found")
	}
}

// None of a broken file's text is printed, as it may be a password.
func TestConfigPrintsNothingFromABrokenFile(t *testing.T) {
	for _, text := range []string{
		`{"plugins": {"tally": {"token": Qwerty-made-up-1}}}`,
		"{\"plugins\": {\"tally\": {\"token\": \"Qwerty-made-up-1\",\noops}}}",
		"{\"plugins\": {\"tally\": {oops,\n\"token\": \"Qwerty-made-up-1\"}}}",
	} {
		r := newConfigRun(t)
		good := r.write(filepath.Join(r.computer.Home, "good.json"), `{"inoutSetup": 1, "settings": {"vim": false}}`)
		bad := r.write(filepath.Join(r.computer.Home, "bad.json"), text)
		r.write(filepath.Join(r.computer.ConfigDir, "settings.json"), text)
		_, saved := r.run(nil, "save")
		_, loaded := r.run([]string{"y"}, "load", good)
		_, badly := r.run([]string{"y"}, "load", bad)
		if !strings.Contains(saved, "line ") {
			t.Errorf("save doesn't say where: %s", saved)
		}
		for _, part := range []string{"Qwerty", "made-up", "oops", "invalid character"} {
			if strings.Contains(saved+loaded+badly, part) {
				t.Errorf("%s is printed:\n%s\n%s\n%s", part, saved, loaded, badly)
			}
		}
	}
}

// Nor is a shortcut that isn't nearly one, though the file can be read.
func TestConfigDoesntPrintWhatIsntAShortcut(t *testing.T) {
	r := newConfigRun(t)
	const text = `{"vim": false, "keys": {"zoom": "Qwerty", "help": "ctrl+y"}}`
	r.write(filepath.Join(r.computer.ConfigDir, "settings.json"), text)
	bad := r.write(filepath.Join(r.computer.Home, "bad.json"), `{"inoutSetup": 1, "settings": `+text+`}`)
	_, saved := r.run(nil, "save")
	_, loaded := r.run([]string{"y"}, "load", bad)
	if all := saved + loaded; strings.Contains(all, "Qwerty") {
		t.Errorf("it's printed:\n%s", all)
	}
	slip := r.write(filepath.Join(r.computer.Home, "slip.json"), `{"inoutSetup": 1, "settings": {"keys": {"zoom": "ctlr+g"}}}`)
	if _, out := r.run([]string{"y"}, "load", slip); !strings.Contains(out, "ctlr+g") {
		t.Errorf("the slip isn't said:\n%s", out)
	}
}

// What was left out is named, so it can be set on the other computer.
func TestConfigSaveNamesWhatItLeftOut(t *testing.T) {
	r := newConfigRun(t)
	r.write(filepath.Join(r.computer.ConfigDir, "settings.json"), `{"vim": false, "plugins": {"notes": {"token": "Qwerty"}, "tally": {"note": "hello-there"}}}`)
	code, out := r.run(nil, "save")
	if code != 0 || !strings.Contains(strings.Join(strings.Fields(out), " "), "Left out, as they could be passwords: notes.token, tally.note.") {
		t.Errorf("%d %s", code, out)
	}
	saved, _ := os.ReadFile(filepath.Join(r.computer.Home, setups.Name))
	if all := out + string(saved); strings.Contains(all, "Qwerty") || strings.Contains(all, "hello-there") {
		t.Errorf("a value is in %s", all)
	}
}
