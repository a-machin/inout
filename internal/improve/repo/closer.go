package repo

import (
	"context"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// claudeSettings is Claude Code's own settings: permissions and hooks.
const claudeSettings = ".claude/settings.json"

// skillCommands are the commands in a skill's text that Claude Code runs as it
// loads the skill, without asking: !`command`, and a code block opened with
// ```!. The first counts only at the start of a line or after a space (any that
// JavaScript knows, as Claude Code goes by those). Its docs name only SKILL.md, so any other text is looked at to be safe.
var skillCommands = []*regexp.Regexp{ // looked for one by one, so a stray !` can't hide a block
	regexp.MustCompile("(?:^|[\\s\\v\\p{Z}\\x{FEFF}])!`[^`]+`"),
	regexp.MustCompile("(?s)```!.*?(?:```|$)"),
}

// closerLook is whether a change to f can make something run on this machine:
// Claude Code's hooks and permissions, the programs InOut's settings name, a
// skill's scripts, the hooks, allowed tools and shell of the skill itself, the
// commands in its text, and any file that becomes one that can be run.
func (r *Repo) closerLook(ctx context.Context, f DiffFile) (bool, error) {
	name := strings.ToLower(f.Path)
	switch {
	case f.now.mode == "100755" && f.was.mode != "100755":
		return true, nil
	case name == claudeSettings || name == ".config/inout/settings.json":
		return true, nil
	case !strings.HasPrefix(name, ".claude/skills/"):
		return false, nil
	case path.Ext(name) != ".md":
		return true, nil
	case f.Blocked != "":
		return false, nil
	}
	var front [2]string
	var runs [2][]string
	for i, e := range []entry{f.was, f.now} {
		if e == (entry{}) {
			continue
		}
		data, err := r.git(ctx, "cat-file", "blob", e.blob)
		if err != nil {
			return false, err
		}
		front[i] = frontMatter(string(data))
		for _, re := range skillCommands {
			runs[i] = append(runs[i], re.FindAllString(string(data), -1)...)
		}
	}
	if !slices.Equal(runs[0], runs[1]) {
		return true, nil
	}
	if path.Base(name) != "skill.md" {
		return false, nil
	}
	was, okWas := skillPowers(front[0])
	now, okNow := skillPowers(front[1])
	if !okWas || !okNow {
		return front[0] != front[1], nil // it can't be told what changed
	}
	return !reflect.DeepEqual(was, now), nil
}

// frontMatter is what is between the --- lines a file starts with, or "".
func frontMatter(text string) string {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	first, rest, _ := strings.Cut(text, "\n")
	if strings.TrimRight(first, " \t") != "---" {
		return ""
	}
	var out strings.Builder
	for _, line := range splitLines([]byte(rest)) {
		if strings.TrimRight(line, " \t\n") == "---" {
			break
		}
		out.WriteString(line)
	}
	return out.String()
}

// skillPowers is the fields of a skill's front matter that run something or
// let it run unasked. ok is false when the front matter can't be read.
func skillPowers(front string) (powers map[string]any, ok bool) {
	var all map[string]any
	if yaml.Unmarshal([]byte(front), &all) != nil {
		return nil, false
	}
	powers = map[string]any{}
	for k, v := range all {
		switch k = strings.ReplaceAll(strings.ToLower(k), "_", "-"); k {
		case "hooks", "allowed-tools", "shell":
			powers[k] = v
		}
	}
	return powers, true
}
