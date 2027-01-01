package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestScenesPlay checks each of the README's GIFs can be recorded: its sessions
// are ones the demo starts with a story to tell, its steps are in order and end
// before the picture does, and it's one scripts/gifs makes.
func TestScenesPlay(t *testing.T) {
	sessions := map[string]string{}
	for _, p := range recipes.projects {
		for _, s := range p.Sessions {
			sessions[s.Title] = s.Scenario
		}
	}
	script, err := os.ReadFile("../gifs")
	if err != nil {
		t.Fatal(err)
	}
	made := strings.Fields(regexp.MustCompile(`\|\| set -- (.*)`).FindStringSubmatch(string(script))[1])
	if len(made) != len(scenes) {
		t.Errorf("scripts/gifs makes %v, and there are %d scenes", made, len(scenes))
	}
	for _, name := range made {
		sc, ok := scenes[name]
		if !ok {
			t.Errorf("scripts/gifs makes %s, which isn't a scene", name)
			continue
		}
		if sessions[sc.Start] == "" {
			t.Errorf("%s starts in %q, which the demo doesn't have", name, sc.Start)
		}
		if sc.Steps[0].Caption == "" || sc.Steps[0].At != 0 {
			t.Errorf("%s has nothing written under it at the start", name)
		}
		for i, s := range sc.Steps {
			if i > 0 && s.At < sc.Steps[i-1].At || s.At >= sc.Length {
				t.Errorf("%s: step %d is out of order or after the end", name, i)
			}
			if story := strings.Split(sessions[s.Tell], ":"); s.Tell != "" && (len(story) < 3 || stories[story[2]] == nil) {
				t.Errorf("%s tells %q to go on, which has no story", name, s.Tell)
			}
		}
	}
}

// TestCaptionsAreWholeAndUnquoted checks a caption reaches ffmpeg through a
// file, as the colon and apostrophe in it would end its filter.
func TestCaptionsAreWholeAndUnquoted(t *testing.T) {
	dir := t.TempDir()
	var out strings.Builder
	if err := captions(&out, "close", "44", dir); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out.String(), "drawtext="); got != 4 {
		t.Errorf("%d captions, want 4", got)
	}
	if strings.Contains(out.String(), "it's done") {
		t.Error("the words are in the filter")
	}
	if b, _ := os.ReadFile(dir + "/caption-3.txt"); string(b) != "Open it again: it's done, and wants a yes" {
		t.Errorf("the last caption is %q", b)
	}
}
