package agent_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/roles"
)

// get is a shipped agent.
func get(t *testing.T, id string) agent.Definition {
	t.Helper()
	d, warnings, err := agent.Shipped().Get(id)
	if err != nil || len(warnings) > 0 {
		t.Fatalf("Get(%q): %v, %v", id, warnings, err)
	}
	return d
}

// parse is an agent from a file's text.
func parse(t *testing.T, text string) agent.Definition {
	t.Helper()
	d, _, err := agent.Parse("mine", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func argv(t *testing.T, c agent.Choice, l agent.Launch) []string {
	t.Helper()
	got, err := c.Command(l)
	if err != nil {
		t.Fatal(err)
	}
	return got.Argv
}

func same(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// claude is a session on Claude with nothing chosen, as every one is today.
func claude(t *testing.T) agent.Choice {
	t.Helper()
	c, err := agent.Shipped().Choose(agent.Levels{})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// asRole is r as the server would hand it over, off being the plugins that
// r turns off.
func asRole(r roles.Role, off ...string) *agent.Role {
	return &agent.Role{Name: r.Name, Description: r.Description, Text: r.Prompt, Model: r.Model, PluginsOff: off}
}

// Each want is the list the named function in internal/server builds, copied
// from it as it isn't exported.
func TestClaudeStartsAsItDoesToday(t *testing.T) {
	plugin := []string{"--append-system-prompt=Answer briefly.\nNo tools.", "--add-dir", "/tmp/notes", "--add-dir", "/tmp", "--model", "claude-sonnet-4.5"}
	with := func(base []string, more ...string) []string { return append(slices.Clone(base), more...) }
	started := []string{"claude", "--session-id", "s1"}
	resumed := []string{"claude", "--resume", "s1"}
	for what, c := range map[string]struct {
		launch agent.Launch
		want   []string
	}{
		"newRecord":                         {agent.Launch{Session: "s1"}, started},
		"newRecord with a prompt":           {agent.Launch{Session: "s1", Prompt: "-n is \"mine\"\nand more"}, with(started, "--", "-n is \"mine\"\nand more")},
		"resumeArgv, restartRecord":         {agent.Launch{Session: "s1", Resume: true}, resumed},
		"launchArgv":                        {agent.Launch{Session: "s1", Name: "Plan review", Prompt: "go"}, with(started, "--name=Plan review", "--", "go")},
		"launchArgv resumed":                {agent.Launch{Session: "s1", Resume: true, Name: "- odd"}, with(resumed, "--name=- odd")},
		"OpenFor":                           {agent.Launch{Session: "s1", Extra: plugin, Prompt: "what's left?"}, with(with(started, plugin...), "--", "what's left?")},
		"OpenFor resumed":                   {agent.Launch{Session: "s1", Resume: true, Extra: plugin, Prompt: "-carry on"}, with(with(resumed, plugin...), "--", "-carry on")},
		"claudeOptions.args with no model":  {agent.Launch{Session: "s1", Instructions: "--dangerously-skip-permissions", Folders: []string{"/a", "/b"}}, with(started, "--append-system-prompt=--dangerously-skip-permissions", "--add-dir", "/a", "--add-dir", "/b")},
		"tools it has already add no words": {agent.Launch{Session: "s1", Tools: []string{"/opt/inout", "mcp"}}, started},
	} {
		t.Run(what, func(t *testing.T) { same(t, argv(t, claude(t), c.launch), c.want) })
	}

	// claudeOptions.args with a model.
	c := claude(t)
	c.Model, c.ModelFrom = "claude-sonnet-4.5", agent.FromSession
	same(t, argv(t, c, agent.Launch{Session: "s1", Instructions: "Answer briefly.\nNo tools.", Folders: []string{"/tmp/notes", "/tmp"}}), with(started, plugin...))
}

// Every role InOut ships, and one with everything, against the command InOut
// put together by hand before it had definitions.
func TestClaudeRolesStartAsTheyDoToday(t *testing.T) {
	was := roles.InstalledPlugins
	t.Cleanup(func() { roles.InstalledPlugins = was })
	roles.InstalledPlugins = func() []string { return []string{"z@market", "decisions@inout", "a@synced"} }

	dir := t.TempDir()
	if err := roles.InstallBuiltins(dir); err != nil {
		t.Fatal(err)
	}
	list, err := roles.List(dir)
	if err != nil || len(list) == 0 {
		t.Fatalf("%d roles, %v", len(list), err)
	}
	list = append(list, roles.Role{Name: "odd", Description: `Says "hi" & <b>`, Prompt: "One\ntwo \\ \"three\" <&> é\u2028", Model: "opus", Plugins: []string{"decisions"}})
	for _, r := range list {
		var off []string
		if r.Plugins != nil {
			off = []string{"z@market", "a@synced"}
		}
		l := agent.Launch{Session: "s1", Role: asRole(r, off...), Prompt: "Build it."}
		t.Run(r.Name, func(t *testing.T) {
			same(t, argv(t, claude(t), l), append(handMade(r, off, ""), "--session-id", "s1", "--", "Build it."))
			l.Resume, l.Prompt = true, ""
			same(t, argv(t, claude(t), l), handMade(r, off, "s1"))
			l.Extra, l.Name = []string{"--model", "opus"}, "Lee"
			same(t, argv(t, claude(t), l), append(handMade(r, off, "s1"), "--model", "opus", "--name=Lee"))
		})
	}
}

// A model chosen for the session stands instead of the role's, and is never
// sent beside it.
func TestAChosenModelReplacesTheRoles(t *testing.T) {
	c := claude(t)
	c.Model, c.ModelFrom = "opus", agent.FromSession
	got := argv(t, c, agent.Launch{Session: "s", Role: &agent.Role{Name: "scout", Description: "d", Text: "t", Model: "haiku"}})
	same(t, got, []string{"claude", "--agents", `{"scout":{"description":"d","prompt":"t"}}`, "--agent", "scout", "--session-id", "s", "--model", "opus"})
}

func TestCodex(t *testing.T) {
	c := agent.Choice{Agent: get(t, "codex"), Model: "gpt-9", ModelFrom: agent.FromGlobal}
	message := "-say \"hi\"\n{model} it's"
	got := argv(t, c, agent.Launch{
		Role:         &agent.Role{Name: "odd", Text: "Say \"C:\\dir\"\n\tthen '''x''' = [1]\x7f\x01 é"},
		Instructions: "Be brief.", Folders: []string{"/a"}, Tools: []string{"/opt/in out/inout", "mcp"}, Prompt: message,
	})
	same(t, got, []string{"codex",
		"-c", `mcp_servers.inout.command="/opt/in out/inout"`,
		"-c", `mcp_servers.inout.args=["mcp"]`,
		"-c", `mcp_servers.inout.env_vars=["INOUT_TAB_ID", "INOUT_SOCKET", "INOUT_STATE_DIR", "INOUT_CONFIG_DIR"]`,
		"-c", `developer_instructions="Say \"C:\\dir\"\n\tthen '''x''' = [1]\u007F\u0001 é\n\nBe brief."`,
		"--add-dir", "/a", "--model", "gpt-9", "--", message})

	same(t, argv(t, agent.Choice{Agent: c.Agent}, agent.Launch{Session: "0199-a", Resume: true, Prompt: "go on"}),
		[]string{"codex", "resume", "0199-a", "--", "go on"})
}

func TestARoleWithNowhereOfItsOwn(t *testing.T) {
	role := &agent.Role{Name: "scout", Text: "You read."}
	talks := agent.Choice{Agent: parse(t, `{"command":["a"],"prompt":["--","{prompt}"],"resume":["-r","{session}"]}`)}
	same(t, argv(t, talks, agent.Launch{Role: role, Prompt: "Find it."}), []string{"a", "--", "You read.\n\nFind it."})
	same(t, argv(t, talks, agent.Launch{Role: role}), []string{"a", "--", "You read."})
	// It's in the conversation already.
	same(t, argv(t, talks, agent.Launch{Role: role, Session: "s", Resume: true, Prompt: "And?"}), []string{"a", "-r", "s", "--", "And?"})

	mute := agent.Choice{Agent: parse(t, `{"command":["a"]}`), Model: "m", ModelFrom: agent.FromGlobal}
	got, err := mute.Command(agent.Launch{Role: &agent.Role{Name: "scout", Text: "x", PluginsOff: []string{"p"}},
		Instructions: "i", Folders: []string{"/a"}, Tools: []string{"inout"}, Name: "n", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	same(t, got.Argv, []string{"a"})
	want := []agent.Ability{agent.Roles, agent.RolePlugins, agent.Tools, agent.Instructions, agent.Folders, agent.Models, agent.SessionName, agent.FirstMessage}
	if !slices.Equal(got.LeftOut, want) {
		t.Errorf("left out %q, want %q", got.LeftOut, want)
	}
}

func TestADashIsNeverAnOption(t *testing.T) {
	for file, want := range map[string]string{
		`["{prompt}"]`:               " -x",
		`["-i","{prompt}"]`:          " -x",
		`["--","{prompt}"]`:          "-x",
		`["--interactive={prompt}"]`: "--interactive=-x",
	} {
		c := agent.Choice{Agent: parse(t, `{"command":["a"],"prompt":`+file+`}`)}
		got := argv(t, c, agent.Launch{Prompt: "-x"})
		if last := got[len(got)-1]; last != want {
			t.Errorf("%s: %q, want %q", file, last, want)
		}
	}
	for _, bad := range []string{"-x", "a\nb", "a\rb"} {
		c := claude(t)
		if _, err := c.Command(agent.Launch{Session: bad, Resume: true}); err == nil {
			t.Errorf("session %q was taken", bad)
		}
		c.Model, c.ModelFrom = bad, agent.FromSession
		if _, err := c.Command(agent.Launch{Session: "s"}); err == nil {
			t.Errorf("model %q was taken", bad)
		}
	}
}

func TestStartsThatCantBeMade(t *testing.T) {
	codex := agent.Choice{Agent: get(t, "codex")}
	for what, c := range map[string]struct {
		choice agent.Choice
		launch agent.Launch
		want   string
	}{
		"no agent":                         {agent.Choice{}, agent.Launch{}, "no agent"},
		"Claude with no session":           {claude(t), agent.Launch{}, "session"},
		"an id for one that picks its own": {codex, agent.Launch{Session: "s"}, "its own"},
		"resuming with no session":         {codex, agent.Launch{Resume: true}, "session"},
		"resuming one that can't":          {agent.Choice{Agent: parse(t, `{"name":"Aider","command":["aider"]}`)}, agent.Launch{Session: "s", Resume: true}, "Aider"},
	} {
		if _, err := c.choice.Command(c.launch); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q in it", what, err, c.want)
		}
	}
}

func TestAbilities(t *testing.T) {
	all := []agent.Ability{agent.FirstMessage, agent.Roles, agent.RolePlugins, agent.Instructions, agent.Models, agent.Folders,
		agent.Tools, agent.SessionName, agent.PicksSession, agent.Resume, agent.State, agent.Conversation}
	can := func(d agent.Definition) (out []agent.Ability) {
		for _, a := range all {
			why := d.Why(a)
			if d.Can(a) {
				out = append(out, a)
				if why != "" {
					t.Errorf("%s can %s, but %q", d.Name(), a, why)
				}
			} else if !strings.Contains(why, d.Name()) {
				t.Errorf("%s can't %s: %q doesn't name it", d.Name(), a, why)
			}
		}
		return out
	}
	if got := can(get(t, "claude")); !slices.Equal(got, all) {
		t.Errorf("Claude can %q", got)
	}
	want := []agent.Ability{agent.FirstMessage, agent.Roles, agent.Instructions, agent.Models, agent.Folders, agent.Tools, agent.Resume, agent.State}
	if got := can(get(t, "codex")); !slices.Equal(got, want) {
		t.Errorf("Codex can %q", got)
	}
	if got := get(t, "codex").Why(agent.Conversation); got != "Codex doesn't share its conversation with InOut yet" {
		t.Error(got)
	}
	if got := can(parse(t, `{"name":"Aider","command":["aider"]}`)); len(got) > 0 {
		t.Errorf("the smallest file can %q", got)
	}
	// What this build doesn't know is never a yes.
	odd := parse(t, `{"name":"Odd","command":["a"],"state":["telepathy"],"conversation":"tea-leaves"}`)
	if got := can(odd); len(got) > 0 || odd.Conversation() != "" || len(odd.StateSources()) > 0 {
		t.Errorf("can %q", got)
	}
	if odd.Can("fly") || odd.Why("fly") == "" || (agent.Definition{}).Can(agent.State) {
		t.Error("an unknown ability is a yes")
	}
	if got := get(t, "claude").StateSources(); !slices.Equal(got, []string{"claude-hooks", "signal", "report"}) {
		t.Errorf("state from %q", got)
	}
	if got := get(t, "claude").ModelChoices(); len(got) == 0 || got[0] != (agent.Option{ID: "opus", Name: "Opus"}) {
		t.Errorf("models %v", got)
	}
}

func TestMistakesInAFile(t *testing.T) {
	for text, want := range map[string]string{
		`{"name":"A"}`:                                          "command",
		`{"command":[]}`:                                        "command",
		`{"command":[""]}`:                                      "command",
		`{"command":"aider --dark"}`:                            "list",
		`{"command":["a","{prompt}"]}`:                          "command",
		`{"command":["a"],"prompt":["-i"]}`:                     "{prompt}",
		`{"command":["a"],"prompt":["{promt}"]}`:                "{promt}",
		`{"command":["a"],"model":["{model:yaml}"]}`:            "yaml",
		`{"command":["a"],"role":["{role}"]}`:                   "{role}",
		`{"command":["a"],"rolePlugins":["{pluginsOff}"]}`:      "{pluginsOff}",
		`{"command":["a"],"prompt":["{prompt:claude-agents}"]}`: "claude-agents",
		`{"command":["a"],"models":["opus"]}`:                   "models",
		`{"command":["a"],"models":[{"name":"x"}]}`:             "models",
		`{"command":["a"],"models":[{"id":"-x"}]}`:              "models",
		`{"command":["a"],"name":7}`:                            "name",
		`{"command":["a"],"name":"a\nb"}`:                       "name",
		`{"command":["a"],"extends":"claude"}`:                  "extends",
		`["a"]`:                                                 "object",
		`{`:                                                     "",
	} {
		if _, _, err := agent.Parse("mine", []byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q in it", text, err, want)
		}
	}
	_, warnings, err := agent.Parse("mine", []byte(`{"command":["a"],"colour":"red","state":["telepathy"],"conversation":"x","session":null}`))
	if err != nil || len(warnings) != 3 {
		t.Errorf("warnings %v, %v", warnings, err)
	}
	// Braces that aren't a placeholder are only text.
	d := parse(t, `{"command":["a","{\"b\": 1}","{ }"]}`)
	same(t, argv(t, agent.Choice{Agent: d}, agent.Launch{}), []string{"a", `{"b": 1}`, "{ }"})
	if d.Name() != "mine" || d.ID() != "mine" {
		t.Errorf("named %q, id %q", d.Name(), d.ID())
	}
}

func TestAChoiceReadsBackTheSame(t *testing.T) {
	d := parse(t, `{"name":"A & <b>","command":["a"],"later":{"n":12345678901234567890,"list":[1, 2]},"prompt":["{prompt}"]}`)
	was := agent.Choice{Agent: d, AgentFrom: agent.FromRole, Model: "m", ModelFrom: agent.FromProject}
	b, err := json.MarshalIndent(was, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "12345678901234567890") {
		t.Errorf("the field it doesn't know went: %s", b)
	}
	var got agent.Choice
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	again, _ := json.MarshalIndent(got, "", "  ")
	if string(again) != string(b) || got.Agent.ID() != "mine" || got.Agent.Name() != "A & <b>" ||
		got.AgentFrom != was.AgentFrom || got.Model != "m" || got.ModelFrom != was.ModelFrom {
		t.Errorf("read back %s\nfrom      %s", again, b)
	}
	same(t, argv(t, got, agent.Launch{Prompt: "hi"}), []string{"a", "hi"})

	var none agent.Choice
	b, _ = json.Marshal(none)
	if err := json.Unmarshal(b, &none); err != nil || !none.Agent.IsZero() {
		t.Errorf("no agent, saved as %s: %v", b, err)
	}
}

// A session saved by a later build mustn't stop the others loading.
func TestASavedAgentThisBuildCantStart(t *testing.T) {
	in := `{"agent":{"id":"new","file":{"command":["n"],"name":"New","prompt":["{prompt:cbor}"]}}}`
	var c agent.Choice
	if err := json.Unmarshal([]byte(in), &c); err != nil {
		t.Fatal(err)
	}
	if c.Agent.ID() != "new" || c.Agent.Name() != "New" || c.Agent.Can(agent.FirstMessage) {
		t.Errorf("read as %q, %q", c.Agent.ID(), c.Agent.Name())
	}
	if _, err := c.Command(agent.Launch{}); err == nil || !strings.Contains(err.Error(), "cbor") {
		t.Errorf("it started: %v", err)
	}
	if b, _ := json.Marshal(c); !strings.Contains(string(b), "{prompt:cbor}") {
		t.Errorf("saved again as %s", b)
	}
}

// What Codex reads back is what was written, by a real TOML reader.
func TestTOMLReadsBackTheSame(t *testing.T) {
	var all strings.Builder
	for r := rune(0); r < 0x100; r++ {
		all.WriteRune(r)
	}
	for _, text := range []string{all.String(), "'''\n\"\"\"\n", `\u0041 \`, "# not = [a comment]", "é\u2028🚀", " spaces "} {
		got := argv(t, agent.Choice{Agent: get(t, "codex")}, agent.Launch{Instructions: text, Tools: []string{text, text, "b"}})
		var read struct {
			Instructions string `toml:"developer_instructions"`
			Servers      map[string]struct {
				Command string
				Args    []string
			} `toml:"mcp_servers"`
		}
		doc := got[8] + "\n" + got[2] + "\n" + got[4]
		if err := toml.Unmarshal([]byte(doc), &read); err != nil {
			t.Fatalf("%v in %s", err, doc)
		}
		if s := read.Servers["inout"]; read.Instructions != text || s.Command != text || !slices.Equal(s.Args, []string{text, "b"}) {
			t.Errorf("%q read back as %+v", text, read)
		}
	}
}

func TestStartsLikeAndResumes(t *testing.T) {
	parse := func(file string) agent.Definition {
		d, _, err := agent.Parse("a", []byte(file))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	a := parse(`{"name": "A", "command": ["a"], "resume": ["resume", "{session}"], "model": ["-m", "{model}"]}`)
	if !a.StartsLike(parse(`{"name": "B", "command": ["a"], "resume": ["resume", "{session}"], "model": ["-m", "{model}"], "models": [{"id": "x"}], "state": ["report"]}`)) {
		t.Error("one that only shows differently isn't alike")
	}
	for _, file := range []string{
		`{"command": ["a", "-x"], "resume": ["resume", "{session}"], "model": ["-m", "{model}"]}`,
		`{"command": ["a"], "resume": ["-r", "{session}"], "model": ["-m", "{model}"]}`,
		`{"command": ["a"], "resume": ["resume", "{session}"]}`,
	} {
		if a.StartsLike(parse(file)) || parse(file).StartsLike(a) {
			t.Errorf("%s is alike", file)
		}
	}
	for _, tc := range []struct {
		argv []string
		want bool
	}{{[]string{"a", "resume", "s1", "-m", "x"}, true}, {[]string{"a", "resume", "s2"}, false}, {[]string{"a", "s1", "resume"}, false}, {[]string{"a", "resume"}, false}} {
		if got := a.Resumes(tc.argv, "s1"); got != tc.want {
			t.Errorf("%q resumes: %v", tc.argv, got)
		}
	}
	if a.Resumes([]string{"a", "resume", ""}, "") || parse(`{"command": ["a"]}`).Resumes([]string{"a"}, "s1") {
		t.Error("nothing to resume, yet it does")
	}
}

// handMade is how InOut made the command for a Claude in role r, with the
// plugins off turned off, before it came from the definition. It's kept to
// compare with, so don't change it.
func handMade(r roles.Role, off []string, resume string) []string {
	model := r.Model
	if r.Agent != "" && r.Agent != "claude" {
		model = ""
	}
	type entry struct {
		Description string `json:"description"`
		Prompt      string `json:"prompt"`
		Model       string `json:"model,omitempty"`
	}
	agents := marshal(map[string]entry{r.Name: {r.Description, r.Prompt, model}})
	argv := []string{"claude", "--agents", agents, "--agent", r.Name}
	settings := map[string]any{}
	if ids := off; len(ids) > 0 {
		turned := map[string]bool{}
		for _, id := range ids {
			turned[id] = false
		}
		settings["enabledPlugins"] = turned
	}
	if len(settings) > 0 {
		argv = append(argv, "--settings", marshal(settings))
	}
	if resume != "" {
		argv = append(argv, "--resume", resume)
	}
	return argv
}

// marshal is v as JSON without HTML escaping, so a prompt's < and & stay
// readable in the saved command.
func marshal(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err) // maps of strings and string lists always encode
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func TestModelInArguments(t *testing.T) {
	c := claude(t).Agent
	for _, tt := range []struct{ args, want []string }{
		{nil, nil},
		{[]string{"--add-dir", "/x"}, nil},
		{[]string{"--model"}, nil},
		{[]string{"--add-dir", "/x", "--model", "opus", "--model", "haiku"}, []string{"--model", "opus"}},
	} {
		same(t, c.ModelIn(tt.args), tt.want)
	}
	same(t, c.ModelArgs("opus"), []string{"--model", "opus"})
	same(t, c.ModelArgs(""), nil)
	same(t, c.NameArgs("--x y"), []string{"--name=--x y"})
	one, _, err := agent.Parse("one", []byte(`{"command": ["one"], "model": ["-m={model}!"]}`))
	if err != nil {
		t.Fatal(err)
	}
	same(t, one.ModelIn([]string{"-m=", "-m=a", "-m=b!"}), []string{"-m=b!"})
	if one.NameArgs("x") != nil {
		t.Error("it has no way to be named")
	}
}
