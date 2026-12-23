package agent_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/agent"
)

// own is a library with a person's files, by id.
func own(t *testing.T, files map[string]string) agent.Library {
	t.Helper()
	dir := t.TempDir()
	for id, text := range files {
		if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return agent.Open(dir)
}

func TestExtendingClaudeToChangeOnlyItsModel(t *testing.T) {
	l := own(t, map[string]string{"mine": `{"extends":"claude","model":["--model={model}"],"models":[{"id":"opus"}]}`})
	c, err := l.Choose(agent.Levels{Role: agent.Pick{Model: "haiku"}, Global: agent.Pick{Agent: "mine"}})
	if err != nil {
		t.Fatal(err)
	}
	// It has Claude's roles, so a role's model is for it too.
	if c.Agent.Name() != "mine" || c.Model != "haiku" || !slices.Equal(c.Agent.ModelChoices(), []agent.Option{{ID: "opus", Name: "opus"}}) {
		t.Errorf("%q on %q, models %v", c.Agent.Name(), c.Model, c.Agent.ModelChoices())
	}
	role := &agent.Role{Name: "r", Description: "d", Text: "t"}
	c.Model, c.ModelFrom = "opus", agent.FromSession
	want := claude(t)
	want.Model, want.ModelFrom = c.Model, c.ModelFrom
	line := argv(t, want, agent.Launch{Session: "s", Role: role, Name: "n", Prompt: "p"})
	at := slices.Index(line, "--model")
	line = slices.Replace(line, at, at+2, "--model=opus")
	same(t, argv(t, c, agent.Launch{Session: "s", Role: role, Name: "n", Prompt: "p"}), line)
}

func TestAPersonsOwnFiles(t *testing.T) {
	l := own(t, map[string]string{
		"aider":  `{"name":"Aider","command":["aider"]}`,
		"codex":  `{"extends":"codex","name":"My Codex","resume":null,"colour":"red"}`,
		"broken": "{\n  \"command\": [\"b\"],\n  \"prompt\": [\"{promt}\"]\n}",
		"typo":   "{\n  \"command\" [\n",
	})
	list, errs := l.Agents()
	want := []agent.Option{{ID: "claude", Name: "Claude"}, {ID: "codex", Name: "My Codex"}, {ID: "aider", Name: "Aider"}}
	if !slices.Equal(list, want) || len(errs) != 2 {
		t.Errorf("%v, %v", list, errs)
	}
	d, warnings, err := l.Get("codex")
	if err != nil || d.Can(agent.Resume) || !d.Can(agent.Models) {
		t.Errorf("%v, resume %v", err, d.Can(agent.Resume))
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0].Error(), "codex.json line 1") || !strings.Contains(warnings[0].Error(), "colour") {
		t.Errorf("warnings %v", warnings)
	}
	if _, _, err := l.Get("broken"); err == nil || !strings.Contains(err.Error(), "broken.json line 3") || !strings.Contains(err.Error(), "{promt}") {
		t.Errorf("broken: %v", err)
	}
	if _, _, err := l.Get("typo"); err == nil || errors.Is(err, agent.ErrUnknown) {
		t.Errorf("typo: %v", err)
	}
	for _, id := range []string{"codx", "../aider", ""} {
		if _, _, err := l.Get(id); !errors.Is(err, agent.ErrUnknown) {
			t.Errorf("%q: %v", id, err)
		}
	}
	// No folder of their own yet.
	if got, errs := agent.Open(filepath.Join(t.TempDir(), "none")).Agents(); len(got) != 2 || len(errs) > 0 {
		t.Errorf("%v, %v", got, errs)
	}
}

func TestEveryFolderIsGiven(t *testing.T) {
	got := argv(t, agent.Choice{Agent: parse(t, `{"command":["a"],"folder":["-f","{folder}"]}`)}, agent.Launch{Folders: []string{"/a", "/b"}})
	same(t, got, []string{"a", "-f", "/a", "-f", "/b"})
}
