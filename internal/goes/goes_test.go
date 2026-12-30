package goes

import (
	"strings"
	"testing"
)

func filter() Ask {
	return Ask{Name: " Recipe  filter ", Job: "Let people filter the recipe list.\n", Ways: []string{"A float", " ", "A row on top", "A page"}}
}

func TestTidy(t *testing.T) {
	a, err := filter().Tidy()
	if err != nil || a.Name != "Recipe filter" || strings.Join(a.Ways, "|") != "A float|A row on top|A page" {
		t.Fatalf("%+v, %v", a, err)
	}
	for why, change := range map[string]func(*Ask){
		"it needs a short name":               func(a *Ask) { a.Name = " \x1b" },
		"longer than 40":                      func(a *Ask) { a.Name = strings.Repeat("a", 41) },
		"a letter or a number":                func(a *Ask) { a.Name = "!!" },
		"it needs the job":                    func(a *Ask) { a.Job = "\n" },
		"the job is longer":                   func(a *Ask) { a.Job = strings.Repeat("a", 9000) },
		"at least 2 ways":                     func(a *Ask) { a.Ways = []string{"A float", ""} },
		"at most 4 ways":                      func(a *Ask) { a.Ways = []string{"a", "b", "c", "d", "e"} },
		"ways 1 and 3 are the same":           func(a *Ask) { a.Ways = []string{"A float", "A page", "a FLOAT"} },
		"way 2 is longer than 200 characters": func(a *Ask) { a.Ways = []string{"A float", strings.Repeat("a", 201)} },
	} {
		a := filter()
		change(&a)
		if _, err := a.Tidy(); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%q gave %v", why, err)
		}
	}
}

// An agent has to say it's small, or quote the user on a large one.
func TestWorthIt(t *testing.T) {
	for _, c := range []struct {
		size, direction string
		ok              bool
	}{{"", "", false}, {"medium", "Try three", false}, {Large, "", false}, {Large, "A filter, not a search", true}, {Small, "", true}} {
		if err := (Ask{Size: c.size, Direction: c.direction}).WorthIt(); (err == nil) != c.ok {
			t.Errorf("%q with %q gave %v", c.size, c.direction, err)
		}
	}
}

func TestNames(t *testing.T) {
	if got := Branch("Récipe  Filter: v2!", 2); got != "r-cipe-filter-v2-go-2" {
		t.Errorf("the branch is %q", got)
	}
	if got := TabName("Recipe filter", "The smallest change that does it, with nothing moved", 1); got != "Recipe filter 1 · The smallest change that does…" {
		t.Errorf("the tab is %q", got)
	}
}

func TestPrompt(t *testing.T) {
	a, _ := filter().Tidy()
	got := Prompt(a, 2, "/work/recipes-recipe-filter-go-2", "recipe-filter-go-2")
	for _, want := range []string{"Let people filter", "Go about it this way: A row on top", "go 2 of 3", "A float; A page.", "/work/recipes-recipe-filter-go-2", "branch recipe-filter-go-2",
		"don't wait for them", "Don't merge, push or install"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	two := Prompt(Ask{Job: "j", Ways: []string{"a", "b"}}, 1, "d", "b")
	if !strings.Contains(two, "Another session is doing") {
		t.Errorf("of two:\n%s", two)
	}
}

// InOut's words are at most 220 tokens, at four characters each.
func TestWordsAreShort(t *testing.T) {
	words := Words(2, 4, nil, "/Users/sam/work/recipes-recipe-filter-go-2", "recipe-filter-go-2")
	n := (len(words) + 3) / 4
	t.Logf("%d tokens", n)
	if n > 220 {
		t.Errorf("%d tokens", n)
	}
}

func TestPicture(t *testing.T) {
	for _, c := range []struct{ name, reply, picture, rest string }{
		{"first", "```text\n\n╭ Filter ╮\n╰────────╯\n```\nIt floats.\n\nGood: small.", "╭ Filter ╮\n╰────────╯", "It floats.\n\nGood: small."},
		{"in the middle", "Done.\n~~~\n quick  veg\n~~~\nIt's a row.", " quick  veg", "Done.\n\nIt's a row."},
		{"only the first", "```\na\n```\nthen\n```\nb\n```", "a", "then\n```\nb\n```"},
		{"a longer fence", "````\n```\n````\nx", "```", "x"},
		{"none", "It floats.", "", "It floats."},
		{"never closed", "```\na", "", "```\na"},
		{"empty", "```\n\n```\nx", "", "```\n\n```\nx"},
		{"inline", "```a``` is it", "", "```a``` is it"},
	} {
		picture, rest := Picture(c.reply)
		if got := strings.Join(picture, "\n"); got != c.picture || rest != c.rest {
			t.Errorf("%s: %q and %q", c.name, got, rest)
		}
	}
}

func TestPlain(t *testing.T) {
	if got := Plain("a\tb\r\n\x1b[2Jc\u202e"); got != "a    b\n[2Jc" {
		t.Errorf("%q", got)
	}
}

func TestTimes(t *testing.T) {
	if Times(2) != "about twice what one session would use on it" || Times(3) != "about 3 times what one session would use on it" {
		t.Error(Times(2), Times(3))
	}
}
