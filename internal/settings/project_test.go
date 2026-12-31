package settings

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// projectFiles writes a main settings file and a project's, either "" for
// none, and gives their paths.
func projectFiles(t *testing.T, main, project string) (mainFile, projectFile string) {
	t.Helper()
	dir := t.TempDir()
	mainFile, projectFile = filepath.Join(dir, "main.json"), filepath.Join(dir, "demo", "settings.json")
	for path, text := range map[string]string{mainFile: main, projectFile: project} {
		if text == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return mainFile, projectFile
}

func readProject(t *testing.T, mainFile, projectFile string) Project {
	t.Helper()
	p, err := ReadProject(mainFile, projectFile)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// readTwo is readProject for files holding main and project.
func readTwo(t *testing.T, main, project string) Project {
	t.Helper()
	mainFile, projectFile := projectFiles(t, main, project)
	return readProject(t, mainFile, projectFile)
}

// wantValue checks what counts for name and where it came from.
func wantValue(t *testing.T, p Project, name string, value any, from Level) {
	t.Helper()
	for _, v := range p.Values {
		if v.Name == name {
			if v.Value != value || v.From != from {
				t.Errorf("%s is %v from %s, want %v from %s", name, v.Value, v.From, value, from)
			}
			return
		}
	}
	t.Errorf("%s isn't there: %+v", name, p.Values)
}

func TestProjectValueWinsOverTheMainFile(t *testing.T) {
	p := readTwo(t, `{"agent": "claude", "model": "opus"}`,
		`{"colour": "#88C0D0", "agent": "codex", "model": "fast", "about": "Timers.\nFor kitchens."}`)
	wantValue(t, p, "colour", "#88C0D0", FromProject)
	wantValue(t, p, "agent", "codex", FromProject)
	wantValue(t, p, "model", "fast", FromProject)
	wantValue(t, p, "about", "Timers.\nFor kitchens.", FromProject)
	if len(p.Problems) != 0 {
		t.Errorf("problems: %v", p.Problems)
	}
}

func TestProjectWithNothingSetFollowsTheMainFile(t *testing.T) {
	p := readTwo(t, `{"agent": "codex", "model": "fast", "colour": "#112233"}`, "")
	wantValue(t, p, "agent", "codex", FromMain)
	wantValue(t, p, "model", "fast", FromMain)
	// Projects only: the main file can't give every project a colour.
	wantValue(t, p, "colour", "", FromDefault)
	wantValue(t, p, "about", "", FromDefault)
	if _, set := p.Own("agent"); set {
		t.Error("agent counts as the project's own")
	}
	p = readTwo(t, "", "")
	wantValue(t, p, "agent", "claude", FromDefault)
	wantValue(t, p, "model", "", FromDefault)
}

// A model is only good for the agent it was chosen with.
func TestProjectAgentDoesNotTakeTheMainModel(t *testing.T) {
	p := readTwo(t, `{"model": "opus"}`, `{"agent": "codex"}`)
	wantValue(t, p, "model", "", FromDefault)
	p = readTwo(t, `{"agent": "codex", "model": "fast"}`, `{"agent": "", "model": ""}`)
	wantValue(t, p, "agent", "codex", FromMain) // empty is the next level out
	wantValue(t, p, "model", "", FromProject)   // empty is the agent's own default
	if v, set := p.OwnText("model"); v != "" || !set {
		t.Errorf("model set to empty reads as %q, %v", v, set)
	}
	if v, set := p.OwnText("agent"); v != "" || !set {
		t.Errorf("agent set to empty reads as %q, %v", v, set)
	}
}

func TestProjectBadValuesCostOnlyThemselves(t *testing.T) {
	p := readTwo(t, `{"agent": 3}`, `{
  "colour": "teal",
  "agent": "codex",
  "model": 4,
  "shell": "/bin/evil",
  "vim": false,
  "nonsense": 1,
  "about": "`+strings.Repeat("a", MaxAbout+1)+`"
}`)
	wantValue(t, p, "agent", "codex", FromProject)
	wantValue(t, p, "colour", "", FromDefault)
	wantValue(t, p, "model", "", FromDefault)
	wantValue(t, p, "about", "", FromDefault)
	want := []struct {
		line int
		key  string
		text string
	}{{2, "colour", "#rrggbb"}, {4, "model", "text"}, {5, "shell", "can't be set for one project"},
		{6, "vim", "can't be set for one project"}, {7, "nonsense", "isn't a setting"}, {8, "about", "500"}}
	if len(p.Problems) != len(want) {
		t.Fatalf("problems: %v", p.Problems)
	}
	for i, w := range want {
		if g := p.Problems[i]; g.Line != w.line || g.Key != w.key || !strings.Contains(g.Text, w.text) {
			t.Errorf("problem %d is line %d %s %q, want line %d %s with %q", i, g.Line, g.Key, g.Text, w.line, w.key, w.text)
		}
	}
	if got := p.Problems[0].Error(); !strings.HasPrefix(got, "settings.json line 2: colour ") {
		t.Errorf("it reads %q", got)
	}
}

func TestProjectBrokenFileSaysTheLine(t *testing.T) {
	main, project := projectFiles(t, "", "{\n  \"colour\": \"#88c0d0\",\n  \"agent\" \"codex\"\n}")
	_, err := ReadProject(main, project)
	var p *Problem
	if !errors.Is(err, ErrUnreadable) || !errors.As(err, &p) || p.Line != 3 {
		t.Fatalf("got %v", err)
	}
	if err := ChangeProject(project, map[string]any{"colour": "#000000"}, nil); !errors.Is(err, ErrUnreadable) {
		t.Errorf("changing it gave %v", err)
	}
}

func TestChangeProject(t *testing.T) {
	main, project := projectFiles(t, `{"agent": "claude", "model": "opus"}`, "")
	change := func(set map[string]any, clear ...string) Project {
		t.Helper()
		if err := ChangeProject(project, set, clear); err != nil {
			t.Fatal(err)
		}
		return readProject(t, main, project)
	}
	p := change(map[string]any{"agent": "codex", "model": "fast", "colour": "#88c0d0"})
	wantValue(t, p, "model", "fast", FromProject)
	wantValue(t, change(map[string]any{"agent": "codex"}), "model", "fast", FromProject) // no change of agent
	p = change(map[string]any{"agent": "other"})
	if _, set := p.Own("model"); set {
		t.Error("the model stayed after its agent changed")
	}
	change(map[string]any{"model": "slow"})
	p = change(nil, "agent")
	wantValue(t, p, "agent", "claude", FromMain)
	wantValue(t, p, "model", "opus", FromMain)
	wantValue(t, p, "colour", "#88c0d0", FromProject)
	change(nil, "colour")
	if data, _ := os.ReadFile(project); strings.TrimSpace(string(data)) != "{}" {
		t.Errorf("everything cleared leaves %s", data)
	}
}

func TestChangeProjectKeepsWhatItDoesNotKnow(t *testing.T) {
	_, project := projectFiles(t, "", `{"later": [1], "colour": "#000000"}`)
	if err := ChangeProject(project, map[string]any{"colour": "#ffffff"}, nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(project); !strings.Contains(string(data), `"later"`) || !strings.Contains(string(data), "#ffffff") {
		t.Errorf("the file is %s", data)
	}
}

func TestChangeProjectRefuses(t *testing.T) {
	_, project := projectFiles(t, "", "")
	for name, tc := range map[string]struct {
		set   map[string]any
		clear []string
		want  string
	}{
		"a command":       {set: map[string]any{"shell": "/bin/sh"}, want: "shell can't be set for one project"},
		"unknown":         {set: map[string]any{"color": "#000000"}, want: "color isn't a setting"},
		"unknown cleared": {clear: []string{"nope"}, want: "nope isn't a setting"},
		"a bad colour":    {set: map[string]any{"colour": "#12345"}, want: "#rrggbb"},
		"an option":       {set: map[string]any{"model": "--danger"}, want: "model can't start with -"},
		"two lines":       {set: map[string]any{"agent": "a\nb"}, want: "agent has to be one line"},
		"wrong type":      {set: map[string]any{"agent": true}, want: "agent has to be text"},
		"one of two":      {set: map[string]any{"agent": "codex", "colour": "x"}, want: "#rrggbb"},
		"both":            {set: map[string]any{"agent": "codex"}, clear: []string{"agent"}, want: "agent is both set and cleared"},
	} {
		if err := ChangeProject(project, tc.set, tc.clear); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
	if _, err := os.Stat(project); !os.IsNotExist(err) {
		t.Error("a refused change made the file")
	}
}

// What a file says ends up in the bottom bar, so nothing in it can move the
// cursor or break the line.
func TestProjectProblemsAreSafeToShow(t *testing.T) {
	p := readTwo(t, "", `{"x\u001b[2J\nq`+strings.Repeat("y", 200)+`": 1, "about": "a\u001b[2Jb"}`)
	if len(p.Problems) != 2 {
		t.Fatalf("problems: %v", p.Problems)
	}
	for _, problem := range p.Problems {
		if s := problem.Error(); strings.ContainsAny(s, "\x1b\n") || len(s) > 160 {
			t.Errorf("not safe to show: %q", s)
		}
	}
}

func TestProjectFileHasToBeAnOrdinaryOne(t *testing.T) {
	dir := t.TempDir()
	fifo, big := filepath.Join(dir, "fifo"), filepath.Join(dir, "big")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(big, []byte(`{"about":"`+strings.Repeat(" ", maxFile)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{fifo, big, dir} {
		if _, err := ReadProject("", path); err == nil {
			t.Errorf("%s was read", path)
		}
	}
}

func TestChangeProjectWithAKeyGivenTwice(t *testing.T) {
	main, project := projectFiles(t, "", `{"agent": "a", "agent": "b"}`)
	if err := ChangeProject(project, map[string]any{"agent": "claude"}, nil); err != nil {
		t.Fatal(err)
	}
	wantValue(t, readProject(t, main, project), "agent", "claude", FromProject)
}

// The model was chosen for the agent that won't do.
func TestProjectRefusedAgentTakesItsModel(t *testing.T) {
	p := readTwo(t, "", `{"agent": "-x", "model": "fast"}`)
	wantValue(t, p, "agent", "claude", FromDefault)
	wantValue(t, p, "model", "", FromDefault)
}

func TestProjectCanHaveASwitchAndANumber(t *testing.T) {
	p := readTwo(t, `{"notify": false, "sleepAfterHours": 12}`, `{"sleepAfterHours": 0, "archiveAfterHours": 48}`)
	wantValue(t, p, "notify", false, FromMain)
	wantValue(t, p, "sleepAfterHours", 0, FromProject) // never, which isn't the same as not set
	wantValue(t, p, "archiveAfterHours", 48, FromProject)
	if n, set := p.OwnNumber("sleepAfterHours"); n != 0 || !set {
		t.Errorf("its own sleepAfterHours is %d, %v", n, set)
	}
	if _, set := p.OwnBool("notify"); set {
		t.Error("notify counts as the project's own")
	}
	p = readTwo(t, "", "")
	wantValue(t, p, "notify", defaults().Notify, FromDefault)
	wantValue(t, p, "sleepAfterHours", defaults().SleepAfterHours, FromDefault)
	wantValue(t, p, "archiveAfterHours", 24, FromDefault)
}

func TestProjectSwitchAndNumberHaveToBeThat(t *testing.T) {
	p := readTwo(t, "", `{"notify": "loud", "sleepAfterHours": 9999, "archiveAfterHours": 1.5}`)
	if len(p.Problems) != 3 {
		t.Fatalf("problems: %v", p.Problems)
	}
	for i, want := range []string{"notify has to be true or false", "sleepAfterHours has to be 0 to 168", "archiveAfterHours has to be a whole number"} {
		if !strings.Contains(p.Problems[i].Text, want) {
			t.Errorf("problem %d is %q, want %q", i, p.Problems[i].Text, want)
		}
	}
}

func TestParseProject(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       any
	}{{"notify", "off", false}, {"notify", "true", true}, {"sleepAfterHours", " 24 ", 24}, {"colour", "#88c0d0", "#88c0d0"}, {"model", "", ""}} {
		if got, err := ParseProject(tc.name, tc.text); err != nil || got != tc.want {
			t.Errorf("%s %q is %v, %v", tc.name, tc.text, got, err)
		}
	}
	for name, text := range map[string]string{"notify": "maybe", "sleepAfterHours": "a day", "archiveAfterHours": "-1", "shell": "/bin/sh"} {
		if got, err := ParseProject(name, text); err == nil {
			t.Errorf("%s %q gave %v", name, text, got)
		}
	}
}

// A project's folder is somewhere agents write, so nothing there is run.
func TestProjectNeverHasACommand(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range ProjectList() {
		if s.Kind == Words || s.Name == "shell" || s.Label == "" || s.About == "" || seen[s.Name] {
			t.Errorf("%+v", s)
		}
		seen[s.Name] = true
	}
	for _, name := range []string{"about", "colour", "agent", "model", "notify", "sleepAfterHours", "archiveAfterHours", "whenStuck"} {
		if !seen[name] {
			t.Errorf("%s isn't in the list", name)
		}
	}
}

// Drawing asks for defaults, so they can't look through PATH for a program.
func TestAProjectsDefaultsLookForNoProgram(t *testing.T) {
	was, looked := hasNvim, 0
	t.Cleanup(func() { hasNvim = was })
	hasNvim = func() bool { looked++; return true }
	for _, s := range ProjectList() {
		s.Default()
	}
	if looked != 0 {
		t.Errorf("looked %d times", looked)
	}
}

// The main settings count here as InOut reads them.
func TestAProjectSeesTheMainSettingsAsInOutDoes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, c := range []struct {
		text, name string
		want       any
		from       Level
	}{
		{`{"Notify": false}`, "notify", false, FromMain},
		{`{"sleepAfterHours": 9000}`, "sleepAfterHours", MaxSleepAfter, FromMain},
		{`{"notify": "maybe"}`, "notify", true, FromDefault},
		{`{}`, "notify", true, FromDefault},
	} {
		if err := os.WriteFile(path, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		p, err := ReadProject(path, filepath.Join(t.TempDir(), "none.json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range p.Values {
			if v.Name == c.name && (v.Value != c.want || v.From != c.from) {
				t.Errorf("%s gives %+v", c.text, v)
			}
		}
	}
}

// "How to stop at that usage: finish first" has to fit the list of settings,
// which cut a longer word off in a window of 80 columns.
func TestTheStopChoicesAreShort(t *testing.T) {
	for _, s := range ProjectList() {
		if s.Name != "weekBudgetStop" {
			continue
		}
		var got []string
		for _, c := range s.Choices() {
			got = append(got, c.Label)
		}
		if want := []string{"finish first", "at once"}; !slices.Equal(got, want) {
			t.Errorf("the choices are %q, want %q", got, want)
		}
		return
	}
	t.Error("no weekBudgetStop")
}
