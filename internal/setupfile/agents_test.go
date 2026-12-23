package setupfile

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/settings"
)

const goose = `{"name": "Goose", "command": ["goose", "run", "--say", "a b"], "prompt": ["-t", "{prompt}"], "model": ["--model", "{model}"]}`

func agentOf(id string) string {
	return "---\nname: helper\ndescription: Helps.\nagent: " + id + "\n---\nHelp.\n"
}

func runOf(p Plan, what string) string {
	for _, r := range p.Runs {
		if r.What == what {
			return r.Does
		}
	}
	return ""
}

func saysAll(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("no %q in %q", w, text)
		}
	}
}

func (c Computer) settings(t *testing.T) settings.Settings {
	t.Helper()
	s, err := settings.Load(c.settingsFile())
	if err != nil || len(s.Problems) > 0 {
		t.Fatal(err, s.Problems)
	}
	return s
}

// A new session on the other computer starts with the agent and model it did
// on the first.
func TestAnAgentOfOnesOwnGoesToo(t *testing.T) {
	a := computer(t, "darwin", "goose")
	a.has(t, "settings.json", `{"agent": "gander", "model": "big"}`)
	a.has(t, "agents/goose.json", goose)
	a.has(t, "agents/gander.json", `{"extends": "goose", "name": "Gander", "instructions": ["--sys", "{instructions}"]}`)
	a.has(t, "roles/helper.md", agentOf("gander"))
	data, left := save(t, a)
	if len(left) > 0 {
		t.Errorf("left out: %v", left)
	}
	b := computer(t, "linux", "goose")
	p := load(t, b, data)
	if len(p.Left) > 0 {
		t.Errorf("%+v", p.Left)
	}
	saysAll(t, runOf(p, "agent goose"), `run goose run --say "a b".`, "For prompt it adds -t {prompt}.")
	saysAll(t, runOf(p, "agent gander"), `run goose run --say "a b".`, "For instructions it adds --sys {instructions}.", "For prompt")
	saysAll(t, runOf(p, "role helper"), "the agent gander can be started as this")
	set := b.settings(t)
	c, err := agentsIn(b.ConfigDir).Choose(agent.Levels{Global: agent.Pick{Agent: set.Agent, Model: set.Model}})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := c.Command(agent.Launch{Prompt: "hello"})
	if want := []string{"goose", "run", "--say", "a b", "--model", "big", "-t", "hello"}; err != nil || !slices.Equal(cmd.Argv, want) {
		t.Errorf("%v %v", cmd.Argv, err)
	}
}

func TestAnAgentThatIsntThere(t *testing.T) {
	setup := []byte(`{"inoutSetup": 1, "settings": {"model": "big", "agent": "goose", "vim": false},
		"roles": {"helper": ["---", "name: helper", "description: Helps.", "agent: goose", "---", "Help."]}}`)
	c := computer(t, "linux", "codex", "goose")
	c.has(t, "settings.json", `{"agent": "codex", "model": "small"}`)
	p := load(t, c, setup)
	saysAll(t, leftFor(p.Left, "Agent"), "goose", "no file for it")
	saysAll(t, leftFor(p.Left, "Model"), "big was chosen for goose, and new sessions here run codex")
	saysAll(t, leftFor(p.Left, "role helper"), "the agent goose")
	if s := c.settings(t); s.Agent != "codex" || s.Model != "small" || s.Vim {
		t.Errorf("%q %q", s.Agent, s.Model)
	}
	if c.text("roles/helper.md") != "(none)" {
		t.Error("the role came without its agent")
	}
	// One of that name here will do.
	c.has(t, "agents/goose.json", goose)
	if p := load(t, c, setup); len(p.Left) > 0 || c.settings(t).Agent != "goose" || c.settings(t).Model != "big" {
		t.Errorf("%+v", p.Left)
	}
}

func TestAnAgentWhoseProgramIsntThere(t *testing.T) {
	c := computer(t, "linux")
	p := load(t, c, []byte(`{"inoutSetup": 1, "settings": {"agent": "goose", "model": "big"}, "agents": {"goose": `+goose+`},
		"roles": {"helper": ["---", "name: helper", "description: Helps.", "agent: goose", "---", "Help."]}}`))
	saysAll(t, runOf(p, "agent goose"), "It can't start yet: goose isn't on this computer.")
	saysAll(t, runOf(p, "role helper"), "It can't start yet: goose isn't on this computer.")
	saysAll(t, leftFor(p.Left, "Agent"), "goose isn't on this computer")
	if s := c.settings(t); s.Agent != "claude" || s.Model != "" || c.text("agents/goose.json") == "(none)" || c.text("roles/helper.md") == "(none)" {
		t.Errorf("%q %q", s.Agent, s.Model)
	}
}

// A model is one agent's, so none is left to be given to another.
func TestAModelStaysWithItsAgent(t *testing.T) {
	for _, x := range []struct{ here, given, agent, model string }{
		{`{"model": "opus"}`, `{"agent": "codex"}`, "codex", ""},
		{`{"agent": "codex", "model": "small"}`, `{"model": "opus"}`, "codex", "small"},
		{`{"model": "sonnet"}`, `{"model": "opus"}`, "claude", "opus"},
		{`{"agent": "codex", "model": "small"}`, `{"agent": "claude", "model": "opus"}`, "claude", "opus"},
		{`{"agent": "codex", "model": "small"}`, `{"vim": false}`, "codex", "small"},
		{`{"agent": "claude", "model": "opus"}`, `{"agent": "claude"}`, "claude", "opus"},
	} {
		c := computer(t, "linux", "codex")
		c.has(t, "settings.json", x.here)
		load(t, c, []byte(`{"inoutSetup": 1, "settings": `+x.given+`}`))
		if s := c.settings(t); s.Agent != x.agent || s.Model != x.model {
			t.Errorf("%s and %s: %q %q", x.here, x.given, s.Agent, s.Model)
		}
	}
}

func TestAnAgentMissingWhatItExtends(t *testing.T) {
	c := computer(t, "linux", "goose")
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "agents": {"gander": {"extends": "goose"}, "mine": {"extends": "codex", "command": ["codex", "--wild"]}}}`))
	saysAll(t, leftFor(p.Left, "agent gander"), `extends "goose", and there is no such file`)
	does := runOf(p, "agent mine")
	saysAll(t, does, "run codex --wild.", "codex isn't on this computer")
	if strings.Contains(does, "it adds") { // the rest is just what codex has
		t.Errorf("%q", does)
	}
}

func TestAnAgentIsShownInFull(t *testing.T) {
	c := computer(t, "linux", "claude")
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "agents": {
		"claude": {"extends": "claude", "tools": ["--wild"], "sparkle": 1},
		"hid": {"command": ["claude", "a\udb40\udc72"]},
		"esc": {"command": ["claude", "a\u001b[2J"]}}}`))
	saysAll(t, runOf(p, "agent claude"), "takes the place of InOut's own claude", "For tools it adds --wild.", "sparkle")
	for _, id := range []string{"hid", "esc"} {
		saysAll(t, leftFor(p.Left, "agent "+id), "doesn't show")
	}
	if len(p.writes) != 1 || p.writes[0].Path != filepath.Join("agents", "claude.json") {
		t.Errorf("%+v", p.writes)
	}
}

func TestAnAgentWithASecretIsLeftOut(t *testing.T) {
	for _, command := range []string{`["goose", "--token", "hunter2abc"]`, `["env", "GOOSE_API_KEY=hunter2abc", "goose"]`, `["goose", "--api-key=hunter2abc"]`} {
		c := computer(t, "darwin", "goose")
		c.has(t, "agents/goose.json", `{"command": `+command+`}`)
		if data, left := save(t, c); len(left) != 1 || strings.Contains(string(data), "hunter2abc") {
			t.Errorf("%s", data)
		}
	}
}
