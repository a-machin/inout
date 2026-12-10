package roles

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const writerFile = `---
name: writer
description: Drafts messages and documents in A's voice. No code changes.
model: opus
tools: Read, Grep, Glob, WebFetch, Write
disallowedTools: Bash(git push:*)
# InOut's own fields
inout:
  mcp: [claude_ai_Slack, claude_ai_Jira]
  plugins: [decisions, workstream-planning]
  label: Writer
---
You draft messages, replies and documents for A.

Keep A's voice.
`

// fixedPlugins makes InstalledPlugins return ids for the length of a test.
func fixedPlugins(t *testing.T, ids ...string) {
	t.Helper()
	old := InstalledPlugins
	InstalledPlugins = func() []string { return ids }
	t.Cleanup(func() { InstalledPlugins = old })
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func loadWriter(t *testing.T) Role {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "writer.md", writerFile)
	r, err := Load(dir, "writer")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestLoadRole(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "writer.md", writerFile)
	r, err := Load(dir, "writer")
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		field string
		got   any
		want  any
	}{
		{"Name", r.Name, "writer"},
		{"Description", r.Description, "Drafts messages and documents in A's voice. No code changes."},
		{"Model", r.Model, "opus"},
		{"Tools", r.Tools, []string{"Read", "Grep", "Glob", "WebFetch", "Write"}},
		{"DisallowedTools", r.DisallowedTools, []string{"Bash(git push:*)"}},
		{"MCP", r.MCP, []string{"claude_ai_Slack", "claude_ai_Jira"}},
		{"Plugins", r.Plugins, []string{"decisions", "workstream-planning"}},
		{"Label", r.Label, "Writer"},
		{"Prompt", r.Prompt, "You draft messages, replies and documents for A.\n\nKeep A's voice."},
		{"Path", r.Path, filepath.Join(dir, "writer.md")},
	}
	for _, c := range checks {
		g, _ := json.Marshal(c.got)
		w, _ := json.Marshal(c.want)
		if string(g) != string(w) {
			t.Errorf("%s = %s, want %s", c.field, g, w)
		}
	}
}

func TestLoadToolsAsAList(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "scout.md", "---\nname: scout\ndescription: Reads code.\ntools:\n  - Read\n  - Bash(ls -a, -l)\n---\nYou read.\n")
	r, err := Load(dir, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Tools, []string{"Read", "Bash(ls -a, -l)"}) {
		t.Fatalf("tools %q", r.Tools)
	}
}

func TestToolsLineKeepsCommasInsideBrackets(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "scout.md", "---\nname: scout\ndescription: Reads code.\ntools: Read, Bash(ls -a, -l), Grep\n---\nYou read.\n")
	r, err := Load(dir, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Tools, []string{"Read", "Bash(ls -a, -l)", "Grep"}) {
		t.Fatalf("tools %q", r.Tools)
	}
}

func TestLoadRefusesANameThatIsNotTheFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "other.md", writerFile)
	if _, err := Load(dir, "other"); err == nil {
		t.Fatal("loaded a file whose name field says writer as other")
	}
}

func TestLoadRefusesAPathAsAName(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "roles")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "writer.md", writerFile)
	for _, name := range []string{"../writer", "a/b", "", "Writer", ".hidden"} {
		if _, err := Load(sub, name); err == nil {
			t.Errorf("Load took the name %q", name)
		}
	}
}

// agentJSON decodes the --agents value of argv.
func agentJSON(t *testing.T, argv []string) map[string]map[string]any {
	t.Helper()
	if len(argv) < 3 || argv[0] != "claude" || argv[1] != "--agents" {
		t.Fatalf("argv %q doesn't start claude --agents", argv)
	}
	var agents map[string]map[string]any
	if err := json.Unmarshal([]byte(argv[2]), &agents); err != nil {
		t.Fatalf("--agents isn't JSON: %v", err)
	}
	return agents
}

func stringList(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestArgvForAgent(t *testing.T) {
	fixedPlugins(t, "decisions@claude-decisions", "postman@claude-plugins-official",
		"superpowers@claude-plugins-official", "superpowers@synced", "workstream-planning@claude-skills")
	r := loadWriter(t)
	argv := r.Argv("")
	agents := agentJSON(t, argv)
	if len(agents) != 1 {
		t.Fatalf("want one agent, got %v", agents)
	}
	w := agents["writer"]
	if w["prompt"] != r.Prompt || w["description"] != r.Description || w["model"] != "opus" {
		t.Fatalf("agent %v", w)
	}
	wantTools := []string{"Read", "Grep", "Glob", "WebFetch", "Write", "mcp__claude_ai_Slack", "mcp__claude_ai_Jira", "Skill"}
	if got := stringList(w["tools"]); !slices.Equal(got, wantTools) {
		t.Fatalf("tools %q, want %q", got, wantTools)
	}
	if d, ok := w["disallowedTools"]; ok {
		t.Fatalf("disallowedTools %v: Bash(git push:*) belongs in the deny rules", d)
	}
	if !slices.Equal(argv[3:5], []string{"--agent", "writer"}) {
		t.Fatalf("argv %q: want --agent writer after the JSON", argv)
	}
	if len(argv) != 7 || argv[5] != "--settings" {
		t.Fatalf("argv %q: want --settings and nothing more", argv)
	}
	var settings struct {
		EnabledPlugins map[string]bool `json:"enabledPlugins"`
		Permissions    struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(argv[6]), &settings); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(settings.Permissions.Deny, []string{"Bash(git push:*)"}) {
		t.Fatalf("deny rules %q, want Bash(git push:*)", settings.Permissions.Deny)
	}
	want := map[string]bool{"postman@claude-plugins-official": false,
		"superpowers@claude-plugins-official": false, "superpowers@synced": false}
	if len(settings.EnabledPlugins) != len(want) {
		t.Fatalf("enabledPlugins %v, want %v", settings.EnabledPlugins, want)
	}
	for id := range want {
		if on, ok := settings.EnabledPlugins[id]; !ok || on {
			t.Fatalf("enabledPlugins %v, want %v", settings.EnabledPlugins, want)
		}
	}
}

func TestArgvResume(t *testing.T) {
	fixedPlugins(t, "postman@claude-plugins-official")
	r := loadWriter(t)
	argv := r.Argv("abc")
	if !slices.Equal(argv[len(argv)-2:], []string{"--resume", "abc"}) {
		t.Fatalf("argv %q doesn't end --resume abc", argv)
	}
	if !slices.Equal(argv[:len(argv)-2], r.Argv("")) {
		t.Fatalf("resume changed the rest of the command: %q", argv)
	}
}

// A role that doesn't list plugins leaves them as they are; one that lists
// none turns every one off.
func TestArgvPluginsUnlistedOrEmpty(t *testing.T) {
	fixedPlugins(t, "postman@claude-plugins-official")
	dir := t.TempDir()
	writeFile(t, dir, "scout.md", "---\nname: scout\ndescription: Reads code.\ntools: Read\n---\nYou read.\n")
	writeFile(t, dir, "bare.md", "---\nname: bare\ndescription: No plugins.\ntools: Read\ninout:\n  plugins: []\n---\nYou read.\n")
	scout, err := Load(dir, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if argv := scout.Argv(""); slices.Contains(argv, "--settings") {
		t.Fatalf("argv %q: a role without plugins turned some off", argv)
	}
	bare, err := Load(dir, "bare")
	if err != nil {
		t.Fatal(err)
	}
	argv := bare.Argv("")
	if i := slices.Index(argv, "--settings"); i < 0 || argv[i+1] != `{"enabledPlugins":{"postman@claude-plugins-official":false}}` {
		t.Fatalf("argv %q: want postman turned off", argv)
	}
}

// settingsJSON decodes the --settings value of argv, or fails when there is
// none.
func settingsJSON(t *testing.T, argv []string) map[string]any {
	t.Helper()
	i := slices.Index(argv, "--settings")
	if i < 0 || i+1 >= len(argv) {
		t.Fatalf("argv %q has no --settings", argv)
	}
	var settings map[string]any
	if err := json.Unmarshal([]byte(argv[i+1]), &settings); err != nil {
		t.Fatalf("--settings isn't JSON: %v", err)
	}
	return settings
}

// denyRules is permissions.deny in a --settings value.
func denyRules(t *testing.T, settings map[string]any) []string {
	t.Helper()
	perms, ok := settings["permissions"].(map[string]any)
	if !ok {
		t.Fatalf("settings %v has no permissions", settings)
	}
	return stringList(perms["deny"])
}

// A rule for one command, such as Bash(git push:*), in an agent's
// disallowedTools takes the whole tool away (Claude Code's agent files work
// that way), so it goes to Claude as a permission deny rule instead: the
// role keeps Bash and only git push is refused. A bare tool name still takes
// the tool away.
func TestArgvCommandRuleBlocksOnlyThatCommand(t *testing.T) {
	fixedPlugins(t)
	dir := t.TempDir()
	writeFile(t, dir, "builder.md", "---\nname: builder\ndescription: Builds.\ndisallowedTools: Edit, Bash(git push:*)\n---\nYou build.\n")
	r, err := Load(dir, "builder")
	if err != nil {
		t.Fatal(err)
	}
	argv := r.Argv("")
	w := agentJSON(t, argv)["builder"]
	if got := stringList(w["disallowedTools"]); !slices.Equal(got, []string{"Edit"}) {
		t.Fatalf("agent disallowedTools %q, want only Edit: a rule there takes all of Bash away", got)
	}
	settings := settingsJSON(t, argv)
	if got := denyRules(t, settings); !slices.Equal(got, []string{"Bash(git push:*)"}) {
		t.Fatalf("deny rules %q, want Bash(git push:*)", got)
	}
	if _, ok := settings["enabledPlugins"]; ok {
		t.Fatalf("settings %v: a role without plugins turned some off", settings)
	}
}

// The builder and harness InOut ships are a normal Claude session: no tools
// taken away and no deny rules on top of what Claude Code already gives.
func TestBuiltinBuilderAndHarnessRestrictNothing(t *testing.T) {
	fixedPlugins(t)
	dir := t.TempDir()
	if err := InstallBuiltins(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"builder", Harness} {
		r, err := Load(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		argv := r.Argv("")
		w := agentJSON(t, argv)[name]
		for _, field := range []string{"tools", "disallowedTools"} {
			if v, ok := w[field]; ok {
				t.Errorf("%s: agent %s %v limits its tools", name, field, v)
			}
		}
		if slices.Contains(argv, "--settings") {
			t.Errorf("%s: argv %q adds settings on top of A's", name, argv)
		}
	}
}

func TestArgvNoToolsLeavesThemOut(t *testing.T) {
	fixedPlugins(t)
	dir := t.TempDir()
	writeFile(t, dir, "builder.md", "---\nname: builder\ndescription: Builds.\n---\nYou build.\n")
	r, err := Load(dir, "builder")
	if err != nil {
		t.Fatal(err)
	}
	w := agentJSON(t, r.Argv(""))["builder"]
	if _, ok := w["tools"]; ok {
		t.Fatalf("agent %v: a role with no tools listed should have every tool", w)
	}
	if _, ok := w["model"]; ok {
		t.Fatalf("agent %v: no model was set", w)
	}
}

func TestDescribe(t *testing.T) {
	r := loadWriter(t)
	want := "Writer: Opus, tools Read Grep Glob WebFetch Write, MCP: Slack, Jira, plugins: decisions, workstream-planning (and A's own skills)"
	if got := r.Describe(); got != want {
		t.Fatalf("Describe() = %q\nwant         %q", got, want)
	}
	bare := Role{Name: "builder"}
	if got := bare.Describe(); got != "builder: all tools" {
		t.Fatalf("Describe() = %q", got)
	}
}

func TestWriteSavesAndLoads(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "roles")
	r, err := Write(dir, "writer", writerFile)
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "writer" || r.Path != filepath.Join(dir, "writer.md") {
		t.Fatalf("role %+v", r)
	}
	b, err := os.ReadFile(r.Path)
	if err != nil || string(b) != writerFile {
		t.Fatalf("file %q, %v", b, err)
	}
}

func TestWriteRefusesBadFrontmatter(t *testing.T) {
	cases := map[string]string{
		"no frontmatter":          "You draft.\n",
		"unclosed":                "---\nname: writer\ndescription: x\nYou draft.\n",
		"not YAML":                "---\nname: [writer\n---\nYou draft.\n",
		"no description":          "---\nname: writer\n---\nYou draft.\n",
		"another name":            "---\nname: reader\ndescription: x\n---\nYou draft.\n",
		"unknown field":           "---\nname: writer\ndescription: x\ncolour: blue\n---\nYou draft.\n",
		"skills off, no tools":    "---\nname: writer\ndescription: x\ninout:\n  skills: false\n---\nYou draft.\n",
		"skills off with Skill":   "---\nname: writer\ndescription: x\ntools: Read, Skill\ninout:\n  skills: false\n---\nYou draft.\n",
		"frontmatter a list":      "---\n- name\n---\nYou draft.\n",
		"unknown inout field":     "---\nname: writer\ndescription: x\ninout:\n  skills: [a]\n---\nYou draft.\n",
		"MCP without tools":       "---\nname: writer\ndescription: x\ninout:\n  mcp: [inout]\n---\nYou draft.\n",
		"no prompt":               "---\nname: writer\ndescription: x\n---\n\n",
		"tools of the wrong type": "---\nname: writer\ndescription: x\ntools: {a: b}\n---\nYou draft.\n",
	}
	for what, content := range cases {
		dir := t.TempDir()
		if _, err := Write(dir, "writer", content); err == nil {
			t.Errorf("%s: Write took it", what)
		}
		if _, err := os.Stat(filepath.Join(dir, "writer.md")); !os.IsNotExist(err) {
			t.Errorf("%s: a file was saved", what)
		}
	}
}

func TestWriteRefusesExisting(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "writer.md", "mine")
	if _, err := Write(dir, "writer", writerFile); err == nil {
		t.Fatal("Write replaced a role that was there")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "writer.md")); string(b) != "mine" {
		t.Fatalf("file now %q", b)
	}
}

func TestWriteRefusesAPathAsAName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "roles")
	content := strings.Replace(writerFile, "name: writer", "name: ../evil", 1)
	if _, err := Write(dir, "../evil", content); err == nil {
		t.Fatal("Write took ../evil")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil.md")); !os.IsNotExist(err) {
		t.Fatal("a file was written outside the roles folder")
	}
}

func TestList(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "writer.md", writerFile)
	writeFile(t, dir, "builder.md", "---\nname: builder\ndescription: Builds.\n---\nYou build.\n")
	writeFile(t, dir, "broken.md", "no frontmatter")
	writeFile(t, dir, "notes.txt", "not a role")
	got, err := List(dir)
	if err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("err %v: want it to name broken.md", err)
	}
	var names []string
	for _, r := range got {
		names = append(names, r.Name)
	}
	if !slices.Equal(names, []string{"builder", "writer"}) {
		t.Fatalf("listed %q", names)
	}
	none, err := List(filepath.Join(dir, "missing"))
	if err != nil || len(none) != 0 {
		t.Fatalf("missing folder: %v, %v", none, err)
	}
}

func TestInstallBuiltinsNeverOverwrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "roles")
	if err := InstallBuiltins(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"harness", "planner", "builder", "reviewer", "scout", "writer"} {
		if _, err := Load(dir, name); err != nil {
			t.Errorf("builtin %s: %v", name, err)
		}
	}
	planner := filepath.Join(dir, "planner.md")
	edited := "---\nname: planner\ndescription: Mine now.\n---\nA's edit.\n"
	if err := os.WriteFile(planner, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "scout.md")); err != nil {
		t.Fatal(err)
	}
	if err := InstallBuiltins(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(planner); string(b) != edited {
		t.Fatalf("planner.md overwritten: %q", b)
	}
	if _, err := Load(dir, "scout"); err != nil {
		t.Fatalf("a builtin that had gone wasn't put back: %v", err)
	}
}

// A role with no skills leaves Skill out of its tools and says so.
func TestArgvNoSkills(t *testing.T) {
	fixedPlugins(t)
	dir := t.TempDir()
	writeFile(t, dir, "scout.md", "---\nname: scout\ndescription: Reads code.\ntools: Read, Grep\ninout:\n  skills: false\n---\nYou read.\n")
	r, err := Load(dir, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if !r.NoSkills {
		t.Fatal("NoSkills not set")
	}
	if got := stringList(agentJSON(t, r.Argv(""))["scout"]["tools"]); !slices.Equal(got, []string{"Read", "Grep"}) {
		t.Fatalf("tools %q, want no Skill", got)
	}
	if got := r.Describe(); got != "scout: tools Read Grep, no skills" {
		t.Fatalf("Describe() = %q", got)
	}
}

// A role that lists Skill itself doesn't get it twice.
func TestArgvSkillListedOnce(t *testing.T) {
	fixedPlugins(t)
	dir := t.TempDir()
	writeFile(t, dir, "scout.md", "---\nname: scout\ndescription: Reads code.\ntools: Read, Skill\n---\nYou read.\n")
	r, err := Load(dir, "scout")
	if err != nil {
		t.Fatal(err)
	}
	if got := stringList(agentJSON(t, r.Argv(""))["scout"]["tools"]); !slices.Equal(got, []string{"Read", "Skill"}) {
		t.Fatalf("tools %q", got)
	}
}

// Claude Code's own agent fields are accepted, so an agent file works as a
// role, but they don't go into the command.
func TestLoadTakesClaudeCodeAgentFields(t *testing.T) {
	fixedPlugins(t)
	dir := t.TempDir()
	writeFile(t, dir, "scout.md", "---\nname: scout\ndescription: Reads code.\ncolor: blue\npermissionMode: plan\nmaxTurns: 5\n---\nYou read.\n")
	r, err := Load(dir, "scout")
	if err != nil {
		t.Fatal(err)
	}
	agent := agentJSON(t, r.Argv(""))["scout"]
	for _, f := range []string{"color", "permissionMode", "maxTurns"} {
		if _, ok := agent[f]; ok {
			t.Errorf("%s went into the command: %v", f, agent)
		}
	}
}

// Only InstallBuiltins writes the harness role: a tab in it may read every tab.
func TestWriteRefusesHarness(t *testing.T) {
	dir := t.TempDir()
	content := strings.Replace(writerFile, "name: writer", "name: harness", 1)
	if _, err := Write(dir, "harness", content); err == nil {
		t.Fatal("Write wrote the harness role")
	}
	if _, err := os.Stat(filepath.Join(dir, "harness.md")); !os.IsNotExist(err) {
		t.Fatal("harness.md was written")
	}
	if err := InstallBuiltins(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir, "harness"); err != nil {
		t.Fatalf("InstallBuiltins should still write it: %v", err)
	}
}
