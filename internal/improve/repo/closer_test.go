package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What can make something run on this machine is marked.
func TestCloserLook(t *testing.T) {
	const front = "---\nname: a\ndescription: d\n"
	const run, fence = "!`make x`\n", "```!\nmake x\n```\n" // Claude Code runs these as it loads a skill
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
		skill("runs"):                 front + "---\none\n",
		skill("after"):                front + "---\nSay `done!` at the end. State: !`make x`\n",
		skill("stray"):                front + "---\nrun !`foo\n" + fence,
		skill("space"):                front + "---\nKEY=!`make x`\n",
		skill("text"):                 front + "---\nKEY=!`make x`\n",
		skill("fence"):                front + "---\none\n",
		skill("ran"):                  front + "---\none\n" + run + fence,
		skill("shell"):                front + "---\none\n",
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
		skill("after"):                    {front + "---\nSay `done!` at the end. State: !`make y`\n", true},
		skill("stray"):                    {front + "---\nrun !`foo\n" + strings.Replace(fence, "make x", "make y", 1), true},
		skill("space"):                    {front + "---\nKEY= !`make x`\n", true},
		skill("text"):                     {front + "---\nKEY=!`make y`\n", false}, // Claude Code leaves it as text
		skill("nbsp"):                     {front + "---\nState:\u00a0!`make x`\n", true},
		skill("runs"):                     {front + "---\none\n- the state: " + run, true},
		skill("fence"):                    {front + "---\none\n" + fence, true},
		skill("ran"):                      {front + "---\ntwo!\n" + run + "a `b`\n" + fence, false},
		skill("shell"):                    {front + "shell: powershell\n---\none\n", true},
		".claude/skills/new/more.md":      {"see " + run, true},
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

// A file that becomes runnable is marked, whatever it's called.
func TestCloserLookAtAFileThatCanBeRun(t *testing.T) {
	f := newFixture(t)
	const old, added = ".claude/skills/a/old.md", ".claude/skills/a/new.md"
	f.write(old, "x\n")
	r := f.start()
	r.propose(added, "x\n")
	for _, p := range []string{old, added} {
		if err := os.Chmod(filepath.Join(r.Tree, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r.save()
	d := r.diff()
	if len(d.Files) != 2 || !d.Files[0].CloserLook || !d.Files[1].CloserLook {
		t.Fatalf("%+v", d.Files)
	}
}
