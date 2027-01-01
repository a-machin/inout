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
	if err != nil || a.Name != "Recipe  filter" || strings.Join(a.Ways, "|") != "A float|A row on top|A page" {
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

// What the user types stays as it is, but for what a terminal would act on.
func TestTidyKeepsWhatIsTyped(t *testing.T) {
	const persian, family, chinese = "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645", "\U0001f469\u200d\U0001f467", "\u3000\u3000\u4f60\u597d"
	job := chinese + "  two  spaces\n\tand a tab\u00a0" + family + "\nodd\u200bone"
	a, err := Ask{Name: "a " + persian, Job: "\n" + job + " \r\n", Ways: []string{family + "  " + persian, "b\u200bc\nd", "\u200b", "e\x1b[31m"}}.Tidy()
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "a "+persian || a.Job != job || strings.Join(a.Ways, "|") != family+"  "+persian+"|b\u200bc d|e[31m" {
		t.Errorf("it became %+q", a)
	}
	if again, err := a.Tidy(); err != nil || again.Name != a.Name || again.Job != a.Job || strings.Join(again.Ways, "|") != strings.Join(a.Ways, "|") {
		t.Errorf("tidied again it became %+q, %v", again, err)
	}
	if _, err := (Ask{Name: "\u200b", Job: "x", Ways: []string{"a", "b"}}).Tidy(); err == nil {
		t.Error("a name with nothing to see in it is taken")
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
		"don't wait for them", "Don't merge, push or install", "Run: "} {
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

func TestRun(t *testing.T) {
	long := strings.Repeat("x", 201)
	for _, c := range []struct{ name, reply, run, rest string }{
		{"last", "It floats.\n\nRun: make demo", "make demo", "It floats."},
		{"in backticks", "It floats.\nRun: `go run ./cmd/recipes --demo`\n", "go run ./cmd/recipes --demo", "It floats."},
		{"bold", "It floats.\n**Run:** make demo", "make demo", "It floats."},
		{"bold and backticks", "**Run: `make demo`**", "make demo", ""},
		{"with more after", "It floats.\nRun: make demo\nBad: it covers the list.", "make demo", "It floats.\nBad: it covers the list."},
		{"the last of two", "Run: make old\nRun: make demo", "make demo", "Run: make old"},
		{"a command that ends in a backtick", "Run: echo `date`", "echo `date`", ""},
		{"spaces in quotes stay", `Run: demo "a  b"`, `demo "a  b"`, ""},
		{"words after it", "Run: `make demo` then open it", "", "Run: `make demo` then open it"},
		{"in the picture", "```\nRun: make demo\n```\nIt floats.", "", "```\nRun: make demo\n```\nIt floats."},
		{"none", "It floats. Run: it to see.", "", "It floats. Run: it to see."},
		{"nothing to run", "It floats.\nRun: none", "", "It floats."},
		{"empty", "It floats.\nRun:", "", "It floats."},
		{"too long", "It floats.\nRun: " + long, "", "It floats.\nRun: " + long},
	} {
		run, rest := Run(c.reply)
		if run != c.run || rest != c.rest {
			t.Errorf("%s: %q and %q", c.name, run, rest)
		}
	}
}

// Words a session wrote end up at the user's prompt, so what could enter them or
// hide something in them refuses the whole command.
func TestRunRefusesWhatCouldEnterOrHide(t *testing.T) {
	for _, c := range []string{
		"make demo\rrm -r .", "make demo\x1b[201~\rls", "\x1b[201~", "make\x9b201~demo", "make\x00demo", "make demo\x03", "make demo\x04", "make\tdemo", "make\x7f\x7f",
		"make\u0085demo", "make\u2028demo", "make\u2029demo", "make\vdemo", "make\fdemo",
		"make\u200bdemo", "make\u202edemo", "make\u00a0demo", "make\u3164demo", "make\u2800demo", "make\ufe0fdemo", "make\U000e0101demo", "make\u115fdemo", "make\uffa0demo", "make\u034fdemo", "make\u0301demo",
		"make\ufeffdemo", "!terraform", "make !!", "echo \"a!b\"", "^old^new", "make demo # then ; rm x", "#make", "echo hi >#x ; ls", "cat <#x ; ls", "true;#x", "r", "r make", "true; r", "$(fc -ln -1)", "fc -s", "builtin fc -s", "open caf\u00e9.html", "m\u0430ke demo", "make \U0001d159 demo", "make \U00013441 demo", "make \u05d0 demo", "make\U000e0041demo", "make \xff demo",
	} {
		reply := "It floats.\nRun: " + c
		if run, rest := Run(reply); run != "" || !strings.HasPrefix(rest, "It floats.") {
			t.Errorf("%q gave %q", c, run)
		}
		if Typable(c) {
			t.Errorf("%q can be typed", c)
		}
	}
	for _, c := range []string{"make -r demo", "ls r.txt dir/r", "open http://localhost:3000/#/list", "a^b", "sh ./fc.sh", `demo "a  b" && ls | wc -l`} {
		if !Typable(c) {
			t.Errorf("%q can't be typed", c)
		}
	}
	for _, c := range []string{"make demo\nls", "", " ^a^b", " make demo", "make demo "} {
		if Typable(c) {
			t.Errorf("%q can be typed", c)
		}
	}
	// Only its own line counts, whatever comes after it.
	if run, _ := Run("Run: make demo\nrm -r ."); run != "make demo" {
		t.Errorf("it took %q", run)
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
