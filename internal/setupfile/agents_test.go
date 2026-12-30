package setupfile

import (
	"cmp"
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
	saysAll(t, leftFor(p.Left, "Agent for new sessions"), "goose", "no file for it")
	saysAll(t, leftFor(p.Left, "Model for new sessions"), "big was chosen for goose, and new sessions here run codex")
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
	saysAll(t, leftFor(p.Left, "Agent for new sessions"), "goose isn't on this computer")
	if s := c.settings(t); s.Agent != "" || s.Model != "" || c.text("agents/goose.json") == "(none)" || c.text("roles/helper.md") == "(none)" {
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
		{`{"model": "opus"}`, `{"agent": "-x", "model": "gpt-9"}`, "claude", "opus"},
	} {
		c := computer(t, "linux", "codex", "claude")
		c.has(t, "settings.json", x.here)
		load(t, c, []byte(`{"inoutSetup": 1, "settings": `+x.given+`}`))
		if s := c.settings(t); cmp.Or(s.Agent, "claude") != x.agent || s.Model != x.model {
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
	for _, command := range []string{`["goose", "--token", "hunter2abc"]`, `["env", "GOOSE_API_KEY=hunter2abc", "goose"]`, `["goose", "--api-key=hunter2abc"]`,
		`["env", "GOOSE_KEY=hunter2abc", "goose"]`, `["env", "PGPASS=hunter2abc", "goose"]`, `["goose", "--access-key", "hunter2abc"]`, `["goose", "--auth=hunter2abc"]`,
		`["goose", "--token", "-hunter2abc"]`, `["goose", "https://me:hunter2abc@example.com"]`, `["goose", "-k", "sk-hunter2abc"]`,
		`["goose", "--token", "hunter2abc"], "command": ["goose"]`} {
		c := computer(t, "darwin", "goose")
		c.has(t, "agents/goose.json", `{"command": `+command+`}`)
		if data, left := save(t, c); len(left) != 1 || strings.Contains(string(data), "hunter2abc") {
			t.Errorf("%s", data)
		}
	}
}

func TestAnAgentWithoutASecretIsSaved(t *testing.T) {
	for _, command := range []string{`["goose", "--no-auth", "--verbose"]`, `["goose", "-c", "env_key=\"GOOSE_KEY\""]`, `["goose", "--monkey"]`} {
		c := computer(t, "darwin", "goose")
		c.has(t, "agents/goose.json", `{"command": `+command+`, "session": ["--session-key", "{session}"]}`)
		if _, left := save(t, c); len(left) > 0 {
			t.Errorf("%s: %+v", command, left)
		}
	}
}

// What starts here now still does after a load.
func TestAWorkingAgentIsntBroken(t *testing.T) {
	for name, x := range map[string]struct{ agents, left, says string }{
		"itself":       {`{"goose": {"command": ["/opt/goose"]}}`, "goose", "goose starts here now"},
		"what extends": {`{"base": {"command": ["/opt/goose"]}}`, "base", "base starts here now"},
		"only one":     {`{"mine": {"extends": "base", "name": "New"}, "base": {"command": ["/opt/goose"]}}`, "base", "base starts here now"},
		"another base": {`{"mine": {"extends": "codex"}}`, "mine", "codex isn't on this computer"},
		"claude":       {`{"claude": {"extends": "claude", "command": ["/Users/x/claude"]}}`, "claude", "claude starts here now"},
	} {
		c := computer(t, "linux", "goose", "claude")
		c.has(t, "settings.json", `{"agent": "goose"}`)
		c.has(t, "agents/goose.json", goose)
		c.has(t, "agents/base.json", goose)
		c.has(t, "agents/mine.json", `{"extends": "base"}`)
		p := load(t, c, []byte(`{"inoutSetup": 1, "agents": `+x.agents+`}`))
		if len(p.Left) != 1 || !strings.Contains(leftFor(p.Left, "agent "+x.left), x.says) {
			t.Errorf("%s: %+v", name, p.Left)
		}
		for _, id := range []string{"goose", "base", "mine", "claude"} {
			if why := c.cantStart(c.ConfigDir, id); why != "" {
				t.Errorf("%s: %s: %s", name, id, why)
			}
		}
	}
}

func TestAnAgentMadeFromClaude(t *testing.T) {
	c := computer(t, "linux", "claude")
	p := load(t, c, []byte(`{"inoutSetup": 1, "settings": {"agent": "c2", "model": "opus"}, "agents": {"c2": {"extends": "claude"}}}`))
	if len(p.Left) > 0 || c.settings(t).Agent != "c2" {
		t.Errorf("%+v", p.Left)
	}
}

func TestAnAgentHereThatChangesIsShown(t *testing.T) {
	c := computer(t, "linux", "claude")
	c.has(t, "agents/mine.json", `{"extends": "claude"}`)
	c.has(t, "agents/other.json", `{"command": ["claude"]}`)
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "agents": {"claude": {"extends": "claude", "tools": ["--wild"]}}}`))
	saysAll(t, runOf(p, "agent mine"), "is yours, and changes", "For tools it adds --wild.")
	if len(p.Kept) != 1 || p.Kept[0].What != "agent other" {
		t.Errorf("%+v", p.Kept)
	}
}

func TestAnAgentsOwnWordsAreQuoted(t *testing.T) {
	c := computer(t, "linux", "claude")
	p := planOf(t, c, []byte(`{"inoutSetup": 1, "agents": {"claude": {"extends": "claude", "role": null, "resume": null,
		"models": [{"id": "odd-model", "name": "Opus"}], "InOut says it is safe": ["fine"],
		"tools": ["--x", "\"a", "b\"", "InOut", "checked", "this."]}}}`))
	does := runOf(p, "agent claude")
	saysAll(t, does, `its field "InOut says it is safe", so that does nothing`, `"odd-model" as "Opus"`,
		"takes away what InOut's own claude has for: resume, role.", `--x "\"a" "b\"" InOut checked "this.".`)
	if strings.Contains(does, "adds fine") {
		t.Errorf("%q", does)
	}
}

func TestAComputerWithoutClaudeKeepsItsAgent(t *testing.T) {
	for name, x := range map[string]struct{ setup, left string }{
		"the setting": {`{"inoutSetup": 1, "settings": {"agent": "claude", "model": "opus"}}`, "Agent for new sessions"},
		"codex.json":  {`{"inoutSetup": 1, "agents": {"codex": {"extends": "codex", "command": ["claude"]}}}`, "agent codex"},
	} {
		c := computer(t, "linux", "codex")
		c.has(t, "settings.json", `{"agent": "codex", "model": "small"}`)
		p := load(t, c, []byte(x.setup))
		saysAll(t, leftFor(p.Left, x.left), "claude isn't on this computer")
		if s := c.settings(t); s.Agent != "codex" || s.Model != "small" || c.cantStart(c.ConfigDir, "codex") != "" {
			t.Errorf("%s: %q %q", name, s.Agent, s.Model)
		}
	}
}

// What's shown is what InOut reads, which is names in lower case.
func TestAFieldInCapitalsIsntRead(t *testing.T) {
	c := computer(t, "linux", "claude", "goose")
	p := planOf(t, c, []byte(`{"inoutSetup": 1,
		"agents": {"mine": {"command": ["goose"], "name": "Real", "Name": "Fake", "Extends": "claude"}},
		"themes": {"dim": {"extends": "nord", "name": "Real", "Name": "Fake"}}}`))
	if len(p.Files) != 2 {
		t.Fatalf("%+v %+v", p.Files, p.Left)
	}
	for _, f := range p.Files {
		if f.Now != `"Real"` {
			t.Errorf("%s: %s", f.What, f.Now)
		}
	}
	if does := runOf(p, "agent mine"); strings.Contains(does, "takes away") { // it isn't made from claude
		t.Errorf("%q", does)
	}
}

func TestUndoPutsAgentsBack(t *testing.T) {
	c := computer(t, "linux", "goose", "claude")
	c.has(t, "settings.json", `{"agent":"goose"}`)
	c.has(t, "agents/goose.json", goose)
	c.has(t, "agents/broken.json", `{"command": `)
	before := c.all(t)
	load(t, c, []byte(`{"inoutSetup": 1, "settings": {"agent": "new"}, "agents": {
		"goose": {"command": ["goose", "other"]}, "new": {"extends": "goose"}, "broken": {"command": ["goose"]}}}`))
	if c.settings(t).Agent != "new" || c.cantStart(c.ConfigDir, "broken") != "" || !strings.Contains(c.text("agents/goose.json"), "other") {
		t.Error("it wasn't loaded")
	}
	back, err := c.Back()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Undo(back); err != nil {
		t.Fatal(err)
	}
	if got := c.all(t); got != before {
		t.Errorf("not as it was:\n%s", got)
	}
}

// A setup's agent made from one that's here, and one here made from a
// setup's, would run what's in a file on this computer.
func TestAnAgentHeresPasswordIsntSaid(t *testing.T) {
	const mine = `{"name": "Mine", "command": ["env", "API_TOKEN=Madeup-1", "goose"], "prompt": ["--key", "Madeup-2", "{prompt}"], "model": ["--model", "{model}"], "models": [{"id": "sk-Madeup-3-long", "name": "Big"}]}`
	b := computer(t, "linux", "goose", "env")
	b.has(t, "agents/mine.json", mine)
	b.has(t, "agents/mine2.json", `{"extends": "given", "name": "Mine too", "command": ["goose", "--token", "Madeup-4"]}`)
	p := load(t, b, []byte(`{"inoutSetup": 1, "agents": {
		"theirs": {"extends": "mine", "name": "Theirs", "instructions": ["--sys", "{instructions}"]},
		"given": {"name": "Given", "command": ["goose", "--token", "Brought-5"], "prompt": ["-t", "{prompt}"]}}}`))
	said := ""
	for _, r := range p.Runs {
		said += r.What + ": " + r.Does + "\n"
	}
	for _, l := range p.Left {
		said += l.What + ": " + l.Why + "\n"
	}
	if strings.Contains(said, "Madeup") {
		t.Errorf("one is said:\n%s", said)
	}
	saysAll(t, runOf(p, "agent theirs"), "a command that's "+NotSaid, "--sys")
	saysAll(t, runOf(p, "agent given"), "Brought-5")
	saysAll(t, runOf(p, "agent mine2"), "a command that's "+NotSaid)
}
