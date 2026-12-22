package repo

import "testing"

// What can make something run on this machine is marked.
func TestCloserLook(t *testing.T) {
	const front = "---\nname: a\ndescription: d\n"
	const hooks = "hooks:\n  Stop:\n    - hooks:\n        - type: command\n          command: x\n"
	skill := func(n string) string { return ".claude/skills/" + n + "/SKILL.md" }
	f := newFixture(t)
	was := map[string]string{
		claudeMD:                      "one\n",
		".claude/settings.json":       "{}\n",
		".config/inout/settings.json": "{}\n",
		skill("body"):                 front + hooks + "---\none\n",
		skill("hook"):                 front + "---\none\n",
		skill("tools"):                front + "allowed-tools: Read\n---\none\n",
		skill("less"):                 front + hooks + "---\none\n",
		skill("broken"):               front + "---\none\n",
	}
	for p, text := range was {
		f.write(p, text)
	}
	r := f.start()
	want := map[string]bool{}
	for p, c := range map[string]struct {
		text   string
		closer bool
	}{
		claudeMD:                          {"two\n", false},
		".claude/settings.json":           {"{\"a\": 1}\n", true},
		".config/inout/settings.json":     {"{\"shell\": \"x\"}\n", true},
		".config/inout/roles/r.md":        {"---\nname: r\nhooks: x\n---\n", false}, // InOut ignores a role's hooks
		".claude/skills/new/run.py":       {"x\n", true},
		".claude/skills/new/reference.md": {"about hooks: and allowed-tools:\n", false},
		skill("body"):                     {front + hooks + "---\ntwo\n", false},
		skill("hook"):                     {front + hooks + "---\none\n", true},
		skill("tools"):                    {front + "allowed-tools: Read, Bash\n---\none\n", true},
		skill("less"):                     {front + "---\none\n", true},
		skill("broken"):                   {front + "\"hooks\" : [\n---\none\n", true},
		skill("plain"):                    {"no front matter\nhooks: x\n", false},
		skill("new"):                      {"---\r\nname: new\r\nallowed-tools: Bash\r\n---\r\nx\r\n", true},
		".claude/projects/-x/memory/a.md": {"x\n", false},
	} {
		r.propose(p, c.text)
		want[p] = c.closer
	}
	r.save()
	d := r.diff()
	if len(d.Files) != len(want) {
		t.Fatalf("%d files, not %d", len(d.Files), len(want))
	}
	for _, file := range d.Files {
		if file.CloserLook != want[file.Path] {
			t.Errorf("%s: closer look %v", file.Path, file.CloserLook)
		}
	}
}
