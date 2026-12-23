package settings

import (
	"errors"
	"os"
	"path/filepath"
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
