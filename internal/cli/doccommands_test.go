package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every inout command the guide and the docs name is one it has, with its
// subcommand and flags, so one renamed or taken out fails here. Those that
// aren't run by hand need only be there.
func TestEveryCommandTheDocsNameExists(t *testing.T) {
	var internal []string
	for _, c := range internalCommands {
		internal = append(internal, c.name)
	}
	seen := 0
	files, err := filepath.Glob("../../docs/*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range append(files, "../../README.md", "../../CONTRIBUTING.md") {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile("`inout ([a-z][^`]*)`").FindAllStringSubmatch(string(text), -1) {
			seen++
			words := strings.Fields(m[1])
			if slices.Contains(internal, words[0]) {
				continue
			}
			u, ok := lookupUsage(words)
			if !ok {
				t.Errorf("%s names `inout %s`, which isn't a command", file, m[1])
				continue
			}
			if len(words) > 1 && regexp.MustCompile(`^[a-z]+$`).MatchString(words[1]) && usages[words[0]+" "+words[1]].what == "" {
				for name := range usages {
					if strings.HasPrefix(name, words[0]+" ") {
						t.Errorf("%s names `inout %s`, and %s has no %s", file, m[1], words[0], words[1])
						break
					}
				}
			}
			for _, w := range words[1:] {
				w = strings.Trim(w, "[]")
				if w == "--" {
					break // the rest is another program's
				}
				if name, _, _ := strings.Cut(w, "="); strings.HasPrefix(w, "--") && name != "--help" && !slices.Contains(flagNames(u.flags), name) && !strings.Contains(strings.Join(u.forms, "\n"), name) {
					t.Errorf("%s names `inout %s`, which has no %s", file, m[1], name)
				}
			}
		}
	}
	if seen < 50 {
		t.Errorf("found only %d commands", seen)
	}
}
