package repo

import (
	"context"
	"path"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// claudeSettings is Claude Code's own settings: permissions and hooks.
const claudeSettings = ".claude/settings.json"

// closerLook is whether a change to f can make something run on this machine:
// Claude Code's hooks and permissions, the programs InOut's settings name, a
// skill's scripts, and the hooks and allowed tools of the skill itself.
func (r *Repo) closerLook(ctx context.Context, f DiffFile) (bool, error) {
	name := strings.ToLower(f.Path)
	switch {
	case name == claudeSettings || name == ".config/inout/settings.json":
		return true, nil
	case !strings.HasPrefix(name, ".claude/skills/"):
		return false, nil
	case path.Ext(name) != ".md":
		return true, nil
	case path.Base(name) != "skill.md" || f.Blocked != "":
		return false, nil
	}
	var front [2]string
	for i, e := range []entry{f.was, f.now} {
		if e == (entry{}) {
			continue
		}
		data, err := r.git(ctx, "cat-file", "blob", e.blob)
		if err != nil {
			return false, err
		}
		front[i] = frontMatter(string(data))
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
		case "hooks", "allowed-tools":
			powers[k] = v
		}
	}
	return powers, true
}
