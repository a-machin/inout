package points

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	for name, c := range map[string]struct {
		message string
		intro   string
		points  []string
		own     bool
	}{
		"numbered lines": {"really good!\n1. the map jumps\n2) fewer colours\n3. where did search go", "really good!",
			[]string{"the map jumps", "fewer colours", "where did search go"}, true},
		"numbered in a paragraph": {"really good! but 1. the map jumps 2. fewer colours\n3. where did search go", "really good! but",
			[]string{"the map jumps", "fewer colours", "where did search go"}, true},
		"bullets": {"- the map jumps\n* fewer colours\n• search", "", []string{"the map jumps", "fewer colours", "search"}, false},
		"bullets under a number are part of it": {"1. the map\n- jumps\n- flickers\n2. colours\n   - fewer\n\n   and softer\n3. search", "",
			[]string{"the map\n- jumps\n- flickers", "colours\n   - fewer\n\n   and softer", "search"}, true},
		"indented bullets are part of the one above": {"- the map\n  - jumps\n- colours\n- search", "", []string{"the map\n  - jumps", "colours", "search"}, false},
		"a paragraph after the list is a point": {"1. the map\n2. colours\n3. search\n\nalso the footer is wrong\n\nthanks!", "thanks!",
			[]string{"the map", "colours", "search", "also the footer is wrong"}, false},
		"so is one after a paragraph's numbers": {"1. the map 2. colours 3. search\n\nalso the footer is wrong", "",
			[]string{"the map", "colours", "search", "also the footer is wrong"}, false},
		"and one between bullets":   {"- the map\n- colours\n\nalso the footer\n\n- search", "", []string{"the map", "colours", "also the footer", "search"}, false},
		"bullets after the numbers": {"1. the map\n2. colours\n\n- search\n- the footer", "", []string{"the map", "colours", "search", "the footer"}, false},
		"two lists": {"Login page:\n1. the button\n2. the logo\n\nRecipe page:\n1. the photo\n2. the title", "Login page:",
			[]string{"the button", "the logo", "Recipe page: the photo", "Recipe page: the title"}, false},
		"a line straight under the last is a point": {"1. the map\n2. colours\n3. search\nalso the footer is wrong", "",
			[]string{"the map", "colours", "search", "also the footer is wrong"}, false},
		"and under a paragraph's numbers": {"1. the map 2. colours 3. search\nalso the footer is wrong", "",
			[]string{"the map", "colours", "search", "also the footer is wrong"}, false},
		"but not thanks":        {"1. the map\n2. colours\n3. search\nthanks!", "thanks!", []string{"the map", "colours", "search"}, true},
		"nor the name under it": {"- the map\n- colours\n- search\n\nThanks\nSam", "Thanks\nSam", []string{"the map", "colours", "search"}, false},
		"a heading straight under it": {"1. the map\n2. colours\n3. search\nAlso:\n- the logo\n- the photo", "",
			[]string{"the map", "colours", "search", "Also: the logo", "Also: the photo"}, false},
		"two lists with no gap": {"1. the map\n2. colours\nHome:\n1. logo\n2. photo\nalso the footer is wrong", "",
			[]string{"the map", "colours", "Home: logo", "Home: photo", "also the footer is wrong"}, false},
		"thanks, then one more": {"1. the map\n2. colours\n3. search\nthanks!\nalso the footer is wrong", "thanks!",
			[]string{"the map", "colours", "search", "also the footer is wrong"}, false},
		"thanks under a heading":            {"1. the map\n2. colours\nHome:\n1. logo\n2. photo\nthanks!\nfooter too", "thanks!", []string{"the map", "colours", "Home: logo", "Home: photo", "footer too"}, false},
		"thanks, then two words":            {"1. the map\n2. colours\n3. search\nthanks!\nfooter too", "thanks!", []string{"the map", "colours", "search", "footer too"}, false},
		"a name under a paragraph's thanks": {"1. the map 2. colours 3. search\n\nThanks\nSam", "Thanks\nSam", []string{"the map", "colours", "search"}, true},
		"one that ends in a colon": {"1. the map\n2. colours\n3. search\nalso I get this error:\n```\nno map\n```", "",
			[]string{"the map", "colours", "search", "also I get this error:\n```\nno map\n```"}, false},
		"unless they all run over lines": {"1. the map\njumps\n2. colours\n3. search\nhas gone", "", []string{"the map\njumps", "colours", "search\nhas gone"}, true},
		"thanks with more to it is a point": {"- the map\n- colours\n- search\n\nthanks, footer broken too", "",
			[]string{"the map", "colours", "search", "thanks, footer broken too"}, false},
		"a heading ends with its list": {"- logo\n\nRecipe page:\n- photo\n- title\n\nalso the site is slow", "",
			[]string{"logo", "Recipe page: photo", "Recipe page: title", "also the site is slow"}, false},
		"numbers in code don't count": {"1. run this\n```\n1. not a point\n7. nor this\n- or this\n```\n2. colours\n3. search", "",
			[]string{"run this\n```\n1. not a point\n7. nor this\n- or this\n```", "colours", "search"}, true},
		"a step mentioned in a point": {"1. the map\n2. go back to step 4. it was better\n3. search", "", []string{"the map", "go back to step 4. it was better", "search"}, true},
	} {
		got, ok := Split(c.message)
		if !ok || got.Intro != c.intro || !slices.Equal(got.Points, c.points) || got.Own != c.own {
			t.Errorf("%s: %v intro %q own %v\n%q\nwant intro %q own %v\n%q", name, ok, got.Intro, got.Own, got.Points, c.intro, c.own, c.points)
		}
	}
}

func TestNoListWhenShortOrUnsure(t *testing.T) {
	var many strings.Builder
	for i := range Most + 1 {
		many.WriteString(strconv.Itoa(i+1) + ". thing\n")
	}
	for name, message := range map[string]string{
		"nothing":              "",
		"one line":             "fix the map please",
		"two":                  "1. the map\n2. colours",
		"two and thanks":       "1. the map\n2. colours\nthanks",
		"run together":         "the map jumps and the colours are too much, also where did search go",
		"a gap in the numbers": "1. the map\n2. colours\n4. search\n5. footer",
		"from the middle":      "2. yes\n3. no\n4. the second",
		"only in code":         "why does this fail?\n```\n1. a\n2. b\n3. c\n```",
		"only quoted":          "> 1. a\n> 2. b\n> 3. c\nwhat's this?",
		"an empty one":         "1. the map\n2.\n3. search",
		"bullets then numbers": "- a\n- b\n1. c\n2. d\n3. e",
		"a version":            "it broke on 1.2.3 and 4.5.6 and 7.8.9",
		"pasted":               many.String(),
	} {
		if got, ok := Split(message); ok {
			t.Errorf("%s: a list of %d: %q", name, len(got.Points), got.Points)
		}
	}
}

func BenchmarkSplit(b *testing.B) {
	message := strings.Repeat("1. the map jumps when I scroll\nand the colours are too much\n", 340) // 20,000 characters
	for b.Loop() {
		Split(message)
	}
}
