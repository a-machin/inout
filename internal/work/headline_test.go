package work

import (
	"strings"
	"testing"
)

// A post without a summary goes by its first sentence, in plain words.
func TestHeadline(t *testing.T) {
	for _, c := range []struct{ name, key, summary, text, want string }{
		{"the summary", "1B1", "The emails go out in batches.", "1B: long text", "The emails go out in batches."},
		{"a summary over lines", "1B1", " Two\n lines ", "x", "Two lines"},
		{"the first sentence", "", "", "The bar is done. It has tests.", "The bar is done."},
		{"the first line", "", "", "The bar is done\n\nIt has tests", "The bar is done"},
		{"who it's from is taken off", "main", "", "main: the build is ready. Go on.", "the build is ready."},
		{"so is their workstream", "6P1", "", "6P: done. My full run is stopped.", "done. My full run is stopped."},
		{"and who it's to", "1F1", "", "1F to main: the floats are ready to merge", "the floats are ready to merge"},
		{"someone else's key stays", "main", "", "7V: thanks for that work", "7V: thanks for that work"},
		{"a word and a colon stay", "main", "", "Beware: the lock is held", "Beware: the lock is held"},
		{"markdown", "", "", "**Both are fixed** on `ask-keys`, see [the page](https://example.com/a).", "Both are fixed on ask-keys, see the page."},
		{"a heading", "", "", "## What changed\nLots of it", "What changed: Lots of it"},
		{"a line ending in a colon", "", "", "Three things are left:\n- the bar\n- the list", "Three things are left: the bar"},
		{"a bullet", "", "", "- the first thing is done\n- so is the next", "the first thing is done"},
		{"names keep their marks", "", "", "snake_case_name and a * b and 2*3*4 stay", "snake_case_name and a * b and 2*3*4 stay"},
		{"short first sentences take the next", "", "", "Done. The branch is ready to merge. More.", "Done. The branch is ready to merge."},
		{"abbreviations and versions", "", "", "Use a tool, e.g. the linter at 1.2.3 for it. Then stop.", "Use a tool, e.g. the linter at 1.2.3 for it."},
		{"a sentence that ends in bold", "", "", "**The workers are ready to merge.** They take a minute.", "The workers are ready to merge."},
		{"only code", "", "", "```diff\n+ a line\n```", "a line"},
		{"nothing", "", "", "  \n ", ""},
		{"escapes and controls", "", "", "\x1b[31mred\x1b[0m\x07 alert", "red alert"},
	} {
		if got := (Post{From: From{Key: c.key}, Summary: c.summary, Text: c.text}).Headline(); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	long := (Post{Text: strings.Repeat("word ", 200)}).Headline()
	if n := len([]rune(long)); n > SummaryMax || !strings.HasSuffix(long, "word…") {
		t.Errorf("a long one is %d long: %q", n, long)
	}
}

func TestWoke(t *testing.T) {
	for _, c := range []struct {
		p    Post
		want bool
	}{
		{Post{From: From{Key: "InOut"}, Kind: "note", Text: "woke 1B1"}, true},
		{Post{From: From{Key: "InOut", Tab: "t1"}, Kind: "note", Text: "woke 1B1"}, false}, // a session called InOut
		{Post{From: From{Key: "main"}, Kind: "note", Text: "woke 1B1"}, false},
		{Post{From: From{Key: "InOut"}, Kind: "note", Text: "The main agent ended"}, false},
	} {
		if got := c.p.Woke(); got != c.want {
			t.Errorf("%+v: %v", c.p, got)
		}
	}
}
