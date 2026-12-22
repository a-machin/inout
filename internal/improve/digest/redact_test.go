package digest

import (
	"strings"
	"testing"
)

// personal is made-up personal data that must never reach a digest, each in
// a message, with the pieces that would give it away.
var personal = []struct {
	name, text string
	never      []string
}{
	{"email", "no, send the report to zebedee.quill@example.com and not to me", []string{"zebedee", "quill", "example.com"}},
	{"aws key", "no, the key is AKIAIOSFODNN7EXAMPLE and it should stay in the config", []string{"AKIA", "EXAMPLE"}},
	{"github token", "no, use ghp_abcdefghijklmnopqrstuvwxyz0123456789 to clone the repo", []string{"ghp_"}},
	{"ip", "no, the server is at 10.20.30.40 so use that one instead", []string{"10.20", "30.40"}},
	{"hostname", "no, deploy it to db01.zebcorp.internal and not to staging", []string{"db01", "zebcorp"}},
	{"full name", "no, ask Zebedee Quill about the design before you change it", []string{"Zebedee", "Quill"}},
	{"lower-case name", "no, ask zebedee about the design before you change it", []string{"zebedee"}},
	{"possessive", "no, use Zebedee's version of the page and not the old one", []string{"Zebedee"}},
	{"accents", "no, ask Željka about the design before you change it", []string{"Željka", "eljka"}},
	{"phone", "no, the phone number is 07700 900 123 and it was wrong", []string{"07700", "900", "123"}},
	{"url", "no, open https://zebcorp.example/a?token=abc123 and look at the page", []string{"zebcorp", "abc123", "http"}},
	{"path", "no, the file is in /Users/zebedee/work/plan.md and not in docs", []string{"zebedee", "plan.md"}},
	{"customer of ordinary words", "no, the site for Blue River Council should not change at all", []string{"Blue", "River", "Council"}},
	{"customer at the start", "Blue River Council said the page is wrong so change it back", []string{"Blue", "River", "Council"}},
	{"name in capitals", "no, ask ZEBEDEE about the design before you change it", []string{"ZEBEDEE"}},
	{"first name that is a word", "no, ask mark about the design before you change it", []string{"mark"}},
	{"after a title", "no, talk to Dr. Green about it before you change the page", []string{"Green"}},
}

func TestExcerptHides(t *testing.T) {
	for _, p := range personal {
		got := excerpt(p.text)
		for _, never := range p.never {
			if strings.Contains(strings.ToLower(got), strings.ToLower(never)) {
				t.Errorf("%s: %q shows %q", p.name, got, never)
			}
		}
	}
}

func TestExcerptKeeps(t *testing.T) {
	for in, want := range map[string]string{
		"no, this doesn't sound like me, make it shorter":        "no, this doesn't sound like me, make it shorter",
		"Why did you change that? I asked Claude to use Jira":    "Why did you change that? I asked Claude to use Jira",
		"no, ask zebedee about the design\nbefore you change it": "no, ask [...] about the design before you change it",
		"that’s not what I asked for, DO NOT push it":            "that's not what I asked for, DO NOT push it",
		"no, it's the session's own page that is wrong":          "no, it's the session's own page that is wrong",
		"don't do that again please ```\nsecret stuff\n```":      "don't do that again please",
	} {
		if got := excerpt(in); got != want {
			t.Errorf("excerpt(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestExcerptDrops(t *testing.T) {
	for _, in := range []string{
		"",
		"no thanks",
		"```\nno, this is a pasted block of text\n```",
		"zebedee quill visited zebcorp and quuxville with the team",
		"no, the password=hunter2 is what I told you to use for this",
	} {
		if got := excerpt(in); got != "" {
			t.Errorf("excerpt(%q) = %q, want none", in, got)
		}
	}
}

func TestExcerptLength(t *testing.T) {
	got := excerpt(strings.Repeat("no, that is not what I asked for. ", 40))
	if n := len([]rune(got)); n > maxExcerpt || n < maxExcerpt-20 {
		t.Fatalf("%d characters: %q", n, got)
	}
}

func TestSafeName(t *testing.T) {
	for _, keep := range []string{"inout", "control-plane", "Bash", "mcp__inout__forum_post", "weekly-improvement-suggestions-from-transcripts", "next.js"} {
		if got := safeName(keep, "x"); got != keep {
			t.Errorf("safeName(%q) = %q", keep, got)
		}
	}
	for _, hide := range []string{"", "a@b.com", "10.20.30.40", "zebcorp.com", "db01.zebcorp.internal", "ghp_abcdefghijklmnopqrstuvwxyz0123456789",
		"a|b", "a\nb", "customer-07700900123", "0b9c3a52-1f0e-4d3c-9a52-aaaaaaaaaaaa", strings.Repeat("a", 90)} {
		if got := safeName(hide, "x"); got != "x" {
			t.Errorf("safeName(%q) = %q, want it hidden", hide, got)
		}
	}
}

func TestWordsHaveNoFirstNames(t *testing.T) {
	for _, name := range []string{"mark", "grace", "bill", "jane", "ash", "aaron", "aaronmachin", "jack", "rose", "smith", "baker"} {
		if ordinary[name] {
			t.Errorf("%q is on the list of ordinary words", name)
		}
	}
	if len(ordinary) < 2000 {
		t.Fatalf("only %d words", len(ordinary))
	}
}
