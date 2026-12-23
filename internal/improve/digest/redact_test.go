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
	{"name of ordinary words after a verb", "no, ask will page about the design before you change it", []string{"will page", "page about"}},
	{"surname in lower case", "no, ask will green about the design before you change it", []string{"will", "green"}},
	{"ordinary word as a name at the start", "Target said the page is wrong so change it back", []string{"target"}},
	{"possessive at the start", "Will's page is wrong so change it back", []string{"will"}},
	{"before a known name", "Green AI said that is wrong so change it back", []string{"green"}},
	{"joined with a sign", "Page & Green said the design is wrong so change it back", []string{`"page`, "page [", "green"}},
	{"after e.g.", "no, ask someone else, e.g. Green or the team about it", []string{"green"}},
	{"after dots", "no, ask the team... Green said it was wrong", []string{"green"}},
	{"number in words", "no, call me on zero seven seven zero nine one two three four and not at the site", []string{"zero", "seven", "nine", "three"}},
	{"password in words", "no, the password is change-me-now and it should stay", []string{"change-me", "me-now"}},
	{"short path", "no, it is in users/will and not in the other folder", []string{"users/", "will"}},
	{"password first", "no, use change-me-now as the password and leave it there", []string{"change-me", "me-now"}},
	{"password's", "no, the password's change-me-now and it should stay", []string{"change-me", "me-now"}},
	{"password should", "no, the password should have been change-me-now all along", []string{"change-me", "me-now"}},
	{"numbers with hyphens", "no, call me on zero-seven-seven-zero nine-one-two three-four-five-six today please", []string{"zero", "seven", "nine", "three"}},
	{"numbers with dashes", "no, call me on zero - seven - seven - zero - nine - one - two please", []string{"zero", "seven", "nine"}},
	{"numbers in a sentence", "no, the code is four then nine then two then seven so use that", []string{"nine", "seven"}},
	{"name with a hyphen", "no, ask will-page about the design before you change it", []string{"will-page"}},
	{"after both", "no, ask both will and page about the design before you change it", []string{"both will", "will and"}},
	{"can as a name", "Can said the page is wrong so change it back", []string{"can said"}},
	{"pass for password", "no, my pass is quick change table and it should stay", []string{"quick", "table"}},
	{"pass phrase", "no, the pass phrase is quick change table paper and it should stay", []string{"quick", "table"}},
	{"pass word over two lines", "no, the pass\nword is quick change table paper and it should stay", []string{"quick", "table"}},
	{"password with an unseen character", "no, the pass\u200bword is quick change table paper and it should stay", []string{"quick", "table"}},
	{"creds", "no, the creds are quick change table and they should stay", []string{"quick", "table"}},
	{"recovery phrase", "no, the recovery phrase is quick change table paper and it should stay", []string{"quick", "table"}},
	{"door code", "no, the door code is quick change table and it should stay", []string{"quick", "table"}},
	{"as the key", "no, use quick change table as the key and leave it there", []string{"quick", "table"}},
	{"log in with", "no, log in with quick change table and leave it there please", []string{"quick", "table"}},
	{"joined with hyphens", "no, change-me-now is the one to use and it should stay there", []string{"change-me", "me-now"}},
	{"host of ordinary words", "no, ssh to build-server and look at the logs there please", []string{"build-server"}},
	{"number after a word", "no, call me on area-zero-seven-seven-zero-nine-one-two and not at the site", []string{"zero", "seven"}},
	{"elevens", "no, call me on eleven eleven eleven eleven and not at the site", []string{"eleven"}},
	{"Mac as a name", "no, ask Mac about the design before you change it", []string{"ask mac"}},
	{"English as a name", "no, email English about the design before you change it", []string{"english"}},
	{"after a dash", "no, ask - will - about the design before you change it", []string{"will"}},
	{"after a greeting", "no, hi will, the page is wrong so change it back", []string{"will"}},
	{"after thanks", "no, thanks will, but the page is wrong so change it back", []string{"will"}},
	{"after mr", "no, that is for the team and mr will page, not for me to change", []string{"mr will", "will page"}},
	{"so as a name", "So said the page is wrong so change it back", []string{"so said"}},
	{"do as a name", "Do says the page is wrong so change it back", []string{"do says"}},
	{"my as a name", "My wants the page to change so change it back", []string{"my wants"}},
	{"pw", "no, my pw is quick change table and it should stay", []string{"quick", "table"}},
	{"sign in with", "no, sign in with quick change table and leave it there please", []string{"quick", "table"}},
	{"to log in", "no, use quick change table to log in please and leave it there", []string{"quick", "table"}},
	{"to log in with an account", "no, use quick change table to log in with the test account please", []string{"quick", "table"}},
	{"log in with this", "no, log in with this: quick change table and leave it there please", []string{"quick", "table"}},
	{"log in as someone", "no, log in as the admin with quick change table and leave it there", []string{"quick", "table"}},
	{"log in with one of several", "no, you can log in with an old one, quick change table for now", []string{"quick", "table"}},
	{"log in to something with", "no, log in to the test site with quick change table and leave it there", []string{"quick", "table"}},
	{"log into it with", "no, log into it with quick change table and leave it there", []string{"quick", "table"}},
	{"log in using", "no, log in using quick change table and leave it there", []string{"quick", "table"}},
	{"log me in", "no, log me in with quick change table and leave it there", []string{"quick", "table"}},
	{"log on", "no, log on with quick change table and leave it there", []string{"quick", "table"}},
	{"when you log in", "no, use quick change table when you log in and leave it there", []string{"quick", "table"}},
	{"for the login", "no, use quick change table for the login and leave it there", []string{"quick", "table"}},
	{"for the sign-in", "no, use quick change table for the sign-in and leave it there", []string{"quick", "table"}},
	{"sign into something, use", "no, to sign into the test account use quick change table and leave it there", []string{"quick", "table"}},
	{"log in to an address", "no, log in to app.example.test with quick change table and leave it there", []string{"quick", "table"}},
	{"log back in", "no, log back in with quick change table and leave it there", []string{"quick", "table"}},
	{"log in, then the next sentence", "no, log in to the test site. Use quick change table and leave it there", []string{"quick", "table"}},
	{"on the login page", "no, type quick change table on the login page and leave it there", []string{"quick", "table"}},
	{"authenticate", "no, authenticate with quick change table and leave it there", []string{"quick", "table"}},
	{"logs in", "no, she logs in with quick change table and leave it there", []string{"quick", "table"}},
	{"signs in", "no, it signs in with quick change table and leave it there", []string{"quick", "table"}},
	{"signs me in", "no, the app signs me in using quick change table and leave it there", []string{"quick", "table"}},
	{"when it logs in", "no, use quick change table when it logs in and leave it there", []string{"quick", "table"}},
	{"the user logs in to an address", "no, the user logs in to app.example.test with quick change table and leave it there", []string{"quick", "table"}},
	{"log me back in", "no, log me back in with quick change table and leave it there", []string{"quick", "table"}},
	{"log you in", "no, I will log you in with quick change table and leave it there", []string{"quick", "table"}},
	{"log the user in", "no, log the user in with quick change table and leave it there", []string{"quick", "table"}},
	{"log someone in", "no, log Zebedee in with quick change table and leave it there", []string{"quick", "table"}},
	{"log ourselves in", "no, we log ourselves in with quick change table and leave it there", []string{"quick", "table"}},
	{"two spaces", "no, log  in with quick change table and leave it there", []string{"quick", "table"}},
	{"over two lines", "no, log\nin with quick change table and leave it there", []string{"quick", "table"}},
	{"sign, back and in over lines", "no, sign me\nback\nin with quick change table and leave it there", []string{"quick", "table"}},
	{"a space that doesn't break", "no, log\u00a0in with quick change table and leave it there", []string{"quick", "table"}},
	{"a hyphen that doesn't break", "no, use quick change table for the sign\u2011in and leave it there", []string{"quick", "table"}},
	{"sign-ins", "no, all the sign-ins use quick change table so leave it there", []string{"quick", "table"}},
	{"authentication", "no, authentication needs quick change table and leave it there", []string{"quick", "table"}},
	{"auth", "no, the auth is quick change table and it should stay", []string{"quick", "table"}},
	{"a token for the logs", "no, the token for the logs is quick change table and leave it there", []string{"quick", "table"}},
	{"these logs in", "no, each of these logs in with quick change table and leave it there", []string{"quick", "table"}},
	{"log everyone in", "no, log everyone in with quick change table and leave it there", []string{"quick", "table"}},
	{"log the test user in", "no, log the test user back in with quick change table and leave it there", []string{"quick", "table"}},
	{"log a lower-case name in", "no, log zebedee in with quick change table and leave it there", []string{"quick", "table"}},
	{"log out and back in", "no, log out and back in with quick change table and leave it there", []string{"quick", "table"}},
	{"log in, in quotes", "no, log \"in\" with quick change table and leave it there", []string{"quick", "table"}},
	{"log_in", "no, for log_in use quick change table and leave it there", []string{"quick", "table"}},
	{"a minus sign", "no, use quick change table for the log\u2212in and leave it there", []string{"quick", "table"}},
	{"oauth", "no, the OAuth one is quick change table and it should stay", []string{"quick", "table"}},
	{"reauthenticate", "no, reauthenticate with quick change table and leave it there", []string{"quick", "table"}},
	{"authed", "no, it is authed with quick change table so leave it there", []string{"quick", "table"}},
	{"authorise", "no, authorise it with quick change table and leave it there", []string{"quick", "table"}},
	{"loggin", "no, loggin with quick change table and leave it there", []string{"quick", "table"}},
	{"relogin", "no, relogin with quick change table and leave it there", []string{"quick", "table"}},
	{"sso", "no, the sso one is quick change table and it should stay", []string{"quick", "table"}},
	{"wifi", "no, the wifi is quick change table paper so use that", []string{"quick", "table"}},
	{"security question", "no, the answer to the security question is quick table and it should stay", []string{"quick", "table"}},
	{"after cheers", "no, cheers will, the page is wrong so change it back", []string{"cheers will"}},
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
		"no, that is a read-only follow-up, the trade-off is ok": "no, that is a read-only follow-up, the trade-off is ok",
		"no, the log is too long, make it shorter":               "no, the log is too long, make it shorter",
		"no, sign it and send it to the team":                    "no, sign it and send it to the team",
		"no, use the old page and not this one":                  "no, use the old page and not this one",
		"I said no, change it back please":                       "I said no, change it back please",
		"It said the page is wrong":                              "It said the page is wrong",
		"You said it was done. They said it wasn't":              "You said it was done. They said it wasn't",
		"So why did you change it back again":                    "So why did you change it back again",
		"no thanks, will do that one today":                      "no thanks, will do that one today",
		"hey will you stop doing that please":                    "hey will you stop doing that please",
		"no, thanks may be too much here":                        "no, thanks may be too much here",
		"no, it doesn't work on my Mac":                          "no, it doesn't work on my Mac",
		"no, write it in English and not like a robot does":      "no, write it in English and not like a [...] does",
		"no, the tests don't pass and the code is still wrong":   "no, the tests don't pass and the code is still wrong",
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
		"~~~\nno, this is a pasted block of text\n~~~",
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
	for _, keep := range []string{"inout", "kitchen-timer", "Bash", "mcp__inout__forum_post", "weekly-improvement-suggestions-from-transcripts", "next.js",
		"rd-0A-shell", "food-co-op", "2026-12-22-notes", "team-ai", "claude-ai", "local-notes", "internal-tools", "OAuth2", "mcp__zebcorp_crm__get_customer", "home-page", "users-list", "mcp__claude_ai_Atlassian_MCP__getJiraIssue", "inout-imp-digest"} {
		if got := safeName(keep, "x"); got != keep {
			t.Errorf("safeName(%q) = %q", keep, got)
		}
	}
	for _, hide := range []string{"", "a@b.com", "10.20.30.40", "zebcorp.com", "db01.zebcorp.internal", "ghp_abcdefghijklmnopqrstuvwxyz0123456789",
		"a|b", "a\nb", "customer-07700900123", "0b9c3a52-1f0e-4d3c-9a52-aaaaaaaaaaaa", strings.Repeat("a", 90),
		"sk-ant-api03-abcdefGHIJ", "sk_live_abcdEFGH1234abcd", "glpat-abcdEFGH1234abcdXY", "3f2a9b1c4d5e6f7a8b9c0d1e2f3a4b5c",
		"ip-10-20-30-40", "07700-900-123", "07700 900 123", "zebcorp.ai", "zebcorp.nl", "zebcorp.co.jp", "zebcorp.com-backup",
		"db01.zebcorp.internal.bak", "zebedee_at_zebcorp.com.eml", "-Users-zebedee-work", "-home-zebedee",
		"10+20+30+40", "10--20--30--40", "07700+900+123", "07700--900--123", "hf_abcdEFGHijklMNOPqrst", "whsec_abcdEFGHijklMNOP",
		"A1B2C-D3E4F-G5H6I-J7K8L", "password-hunter2", "3c-22-fb-1a-2b-9d", "zebedee_at_zebcorp_com", "Users-zebedee-work",
		"zebcorp-co-uk", "zebcorp_co_uk", "zebcorp-com-au", "zebcorp-co-nz", "zebcorp-gov-uk", "zebcorp-co-uk-site", "zebcorp-io", "zebcorp-internal", "db01-zebcorp-local", "zebcorp-corp", "zebcorp-LAN",
		"zebedee-at-zebcorp", "mcp__db01_zebcorp_internal__query", "mcp__zebcorp_com__query", "zc_live_8fK2mQ9xLp", "Zq8Rt2Lm-Xp4Vn7Kd-Bw3Hs9Jf",
		"AIzaSyDabcdefghijklmnopqrstuvwxyzABCDEF", "mcp__0b9c3a52_1f0e_4d3c_9a52_aaaaaaaaaaaa__q"} {
		if got := safeName(hide, "x"); got != "x" {
			t.Errorf("safeName(%q) = %q, want it hidden", hide, got)
		}
	}
}

func TestWordsHaveNoFirstNames(t *testing.T) {
	for _, name := range []string{"mark", "grace", "bill", "jane", "ash", "aaron", "aaronmachin", "jack", "rose", "smith", "baker", "green", "dev", "hung", "boss", "love"} {
		if ordinary()[name] {
			t.Errorf("%q is on the list of ordinary words", name)
		}
	}
	if len(ordinary()) < 2000 {
		t.Fatalf("only %d words", len(ordinary()))
	}
}
