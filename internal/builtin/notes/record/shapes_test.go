package record

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// secretShapes are the ways people write a password down, with %s where it is.
// Every one is tried with each of the secrets that can be written that way.
var secretShapes = []struct {
	name, text string
	without    string // what a secret can't have in it, written so
}{
	{"colon", "password: %s", "\n"},
	{"equals", "password=%s", " \n"},
	{"equals, spaced", "password = %s", " \n"},
	{"then more", "password: %s\nNext: the photos", "\n"},
	{"in a sentence", "the password is %s", " \n"},
	{"in a sentence, quoted", "the password is \"%s\", for now", "\"\n"},
	{"in a sentence, in code", "The password for the shop is `%s`.", "`\n"},
	{"bold", "**Password:** %s", "\n"},
	{"bold, in code", "**Password**: `%s`", "`\n"},
	{"list", "- Password: %s\n- User: sam", "\n"},
	{"double quotes", `password = "%s"`, "\"\n"},
	{"single quotes", `password = '%s'`, "'\n"},
	{"code", `const dbPassword := "%s"; run()`, "\"\n"},
	{"json", `{"user": "sam", "password": "%s", "port": 1}`, "\"\\\n"},
	{"json, escaped", `{"user": "sam", "password": "Tr0ub\"%s", "port": 1}`, "\"\\\n"},
	{"json in json", `{"text": "{\"password\": \"%s\"}"}`, "\"\\\n"},
	{"json, all on one line in JSON", `{"text":"password: %s\nNext"}`, "\"\\\n"},
	{"yaml", "db:\n  password: %s\n  port: 1", "\n"},
	{"yaml, single quotes", "db:\n  password: '%s'\n  port: 1", "'\n"},
	{"yaml, folded", "db:\n  password: >-\n    %s\n  port: 1", "\n"},
	{"yaml, block", "db:\n  password: |\n    %s\n  port: 1", "\n"},
	{"env", "DB_USER=sam\nDB_PASSWORD=%s\nDB_PORT=1", " \n"},
	{"env, quoted", "DB_PASSWORD=\"%s\"\nDB_PORT=1", "\"\n"},
	{"env, exported", "export DB_PASS='%s'", "'\n"},
	{"env, before a command", "DB_PASS='%s' ./run", "'\n"},
	{"ini", "[client]\nuser=sam\npassword=%s\n", " \n"},
	{"flag, equals", "deploy --password=%s --now", " \n&;|<>`\"'$\\#"},
	{"flag, equals, single quotes", "deploy --password='%s' --now", "'\n"},
	{"flag, equals, double quotes", "deploy --password=\"%s\" --now", "\"\n"},
	{"flag, space", "deploy --password %s --now", " \n&;|<>`\"'$\\#"},
	{"flag, space, single quotes", "deploy --password '%s' --now", "'\n"},
	{"flag, whole in quotes", "deploy '--password=%s' --now", "'\n"},
	{"mysql", "mysql -u sam -p'%s' soup", "'\n"},
	{"mysql, double quotes", "mysql -u sam -p\"%s\" soup", "\"\n"},
	{"sshpass", "sshpass -p '%s' ssh sam@db", "'\n"},
	{"docker login", "docker login -u sam -p '%s' example.com", "'\n"},
	{"-p of another program", "till login -u sam -p '%s'", "'\n"},
	{"redis", "redis-cli -a '%s' ping", "'\n"},
	{"curl", "curl -u 'sam:%s' https://example.com", "'\n"},
	{"curl, no space", "curl -u'sam:%s' https://example.com", "'\n"},
	{"PGPASSWORD", "PGPASSWORD='%s' psql", "'\n"},
	{"arguments in JSON", `["mysql", "--password", "%s"]`, "\"\\\n"},
	{"arguments in JSON, -p", `["mysql", "-p%s"]`, "\"\\\n"},
	{"web link", "https://sam:%s@example.com/a", " \n\"'<>`\\/?#"},
	{"database link", "postgres://sam:%s@db/soup", " \n\"'<>`\\/?#"},
	{"link's parameter", "https://example.com/?password=%s&page=2", " \n\"'<>`\\&;#"},
	{"form", "user=sam&password=%s", " \n&"},
	{"header", "X-Api-Key: %s", " \n"},
	{"header in curl", "curl -H 'X-Api-Key: %s' https://example.com", "'\n"},
	{"authorization", "Authorization: Basic %s", "\n"},
	{"authorization in quotes", "curl -H 'Authorization: Token %s' https://example.com", "'\n"},
	{"cookie", "Cookie: session=%s", "\n"},
	{"next line", "Password:\n%s\n", "\n"},
	{"next line, in code", "Password:\n\n```\n%s\n```\n", "\n"},
	{"next line, in code in a list", "- Password:\n\n  ```\n  %s\n  ```\n", "\n"},
	{"next line, in code in a list, lower down", "1. Password:\n   ```sh\n\n   user sam\n   %s\n   ```\n2. Next", "\n"},
	{"next line, in code in a quote", "> Password:\n> ```\n> %s\n> ```\n", "\n"},
	{"next line, in code in a quote, lower down", "> - Password:\n>\n>   ```text\n>\n>   user sam\n>   %s\n>   ```\n", "\n"},
	{"next line, under a heading", "## Password\n\n`%s`\n", "`\n"},
	{"over lines, quoted", "password = \"\"\"\n%s\n\"\"\"", "\n"},
	{"table", "| Password | %s |", "|\n"},
	{"table, under a heading", "| User | Password |\n| --- | --- |\n| sam | %s |", "|\n"},
	{"xml", "<password>%s</password>", "<\n"},
	{"xml, attribute", `<add key="DbPassword" value="%s" />`, "\"\n<"},
	{"connection string", "Server=db;User=sam;Password=%s;Port=1", " \n;"},
	{"netrc", "machine example.com login sam password %s", " \n"},
	{"hash", "'password' => '%s',", "'\n"},
	{"arrow", "password -> %s", " \n"},
	{"short name", "pass: %s", "\n"},
	{"pw", "pw: %s", "\n"},
	{"pin", "PIN: %s", " \n"},
	{"credentials", "credentials: sam / %s", "\n"},
	{"login", "login: sam / %s", "\n"},
	{"list of settings", "- name: DB_PASSWORD\n  value: %s\n- name: PORT", " \n"},
	{"list of settings, JSON", `{"name": "DB_PASSWORD", "value": "%s"}`, "\"\\\n"},
	{"command in JSON", `{"command": "mysql -p'%s' soup", "timeout": 5}`, "'\"\\\n"},
	{"setting in JSON", `{"command": "DB_PASS=\"%s\" ./run", "timeout": 5}`, "\"\\\n"},
	{"question in quotes", `He asked "is the password: %s" today`, "\"\n"},
	{"sql", "ALTER USER sam WITH PASSWORD '%s';", "'\n"},
	{"list of them", "passwords: [\"abc\", \"%s\"]", "\"\\\n"},
	{"list of them, in Go", "passwords := []string{\"abc\", \"%s\"}", "\"\\\n"},
	{"list of them, not closed", "passwords: [\n%s\n\nNext", "\n[]{}"},
	{"flag, --auth", "run --auth '%s'", "'\n"},
	{"flag, --key", "run --key='%s'", "'\n"},
	{"PAT", "MY_PAT=%s", " \n"},
	{"default of a variable", "DB_PASS=${DB_PASS:-%s}", " \n}"},
	{"object of them", "{\"credentials\": {\n  \"user\": \"sam\",\n  \"value\": \"%s\"\n}, \"port\": 80}", "\"\\\n"},
	{"under a line, in a list", "Passwords:\n- staging: abc\n- live: %s", " \n"},
	{"under a line, numbered", "Password:\n1. staging Tr0ub5\n2. live %s", " \n"},
	{"no mark, in capitals", "DBPASS=%s", " \n"},
	{"flag, short", "run --pass '%s'", "'\n"},
	{"name with more after", `{"env": {"apiKeyProd": "%s"}}`, "\"\\\n"},
	{"said, with more between", "the password we use is %s", " \n"},
	{"said, set to", "set the password to `%s`", "`\n"},
	{"said the other way round", "use %s as the password", " \n"},
	{"said, short", "sudo pass is %s", " \n"},
	{"who signs in", "log in as sam / %s", " \n"},
	{"table, short", "| Site | Pass |\n|---|---|\n| Soup | %s |", "|\n"},
	{"said another way", "log in with the password %s", " \n"},
	{"said another way, quoted", "use password \"%s\" for it", "\"\n"},
}

// madeUp are the secrets: each starts and ends with what mustn't be left.
var madeUp = []string{
	"Tr0ub3xyz", "Tr0ub(3xyz", "Tr0ub&3xyz", "Tr0ub;3xyz", "Tr0ub$3xyz", "$Tr0ub3xyz", "Tr0ub,3xyz", "Tr0ub.3xyz", "Tr0ub:3xyz", "Tr0ub=3xyz", "Tr0ub'3xyz", `Tr0ub"3xyz`,
	`Tr0ub\3xyz`, "Tr0ub|3xyz", "Tr0ub#3xyz", "Tr0ub`3xyz", "Tr0ub<3xyz", "Tr0ub>3xyz", "Tr0ub@3xyz", "Tr0ub/3xyz", "Tr0ub?3xyz", "Tr0ub)3xyz", "Tr0ub--3xyz", "&Tr0ub3xyz", "!Tr0ub(3xyz",
	"Tr0ub 3xyz", "Tr0ub & 3xyz", "Tr0ub, 3xyz",
}

func TestRedactShapes(t *testing.T) {
	left, all := 0, 0
	for _, shape := range secretShapes {
		var through []string
		for _, secret := range madeUp {
			if strings.ContainsAny(secret, shape.without) {
				continue
			}
			all++
			text := strings.ReplaceAll(shape.text, "%s", secret)
			got := Redact(text)
			if strings.Count(got, "\n") != strings.Count(text, "\n") {
				t.Errorf("%s: %q has another number of lines: %q", shape.name, text, got)
			}
			if at := strings.Index(text, secret); !strings.HasPrefix(got, text[:min(at, 3)]) {
				t.Errorf("%s: %q loses how it starts: %q", shape.name, text, got)
			}
			if strings.Contains(got, "Tr0ub") || strings.Contains(got, "3xyz") {
				left++
				through = append(through, secret)
			}
		}
		if through != nil {
			t.Errorf("%s: %d get through: %s", shape.name, len(through), strings.Join(through, "   "))
		}
	}
	t.Logf("%d of %d get through", left, all)
}

// Settings files write one in lists, objects and brackets too, some not closed.
func TestRedactSettings(t *testing.T) {
	all := 0
	for _, name := range []string{"password", "passwd", "pass", "passphrase", "passwords", "password_list", "secret_values", "token", "secret", "secrets", "credential", "credentials", "db_credential", "private_key", "privateKey", "private-key", "api_key", "access-key", "auth", "my_pat", "db_pwd", "authorization", "PGPASS", "creds", "signing-key", "bearer", "logon", "log-in", "sign-in", "pin"} {
		for _, shape := range []string{"%s: %s", "%s:\n%s", "%s=%s", "%s = %s", "--%s %s", "--%s=%s", `"%s": %s`, `{"a": 1, "%s": %s, "b": 2}`, "%s: {\n  a: %s\n}", "%s: [\n  abc,\n  %s\n]", "%s:\n  - abc\n  - %s\nb: 1", "%s:\n- %s", "{\n  \"%s\":\n  %s\n}"} {
			for _, value := range []string{"hunter22", `"hunter22"`, "'hunter22'", "'{hunter22'", "{hunter22", `"hunter22`, "-hunter22", "[hunter22", `["x", "hunter22"]`, `{"x": "hunter22"}`, `"x hunter22"`, "['x', 'hunter22']", "[x, hunter22]", "[12, 44, hunter22]", "${X:-hunter22}", "{\n  \"x\": \"hunter22\",\n}", "{\n  // one\n  \"x\": \"hunter22\"\n"} {
				all++
				text := fmt.Sprintf(shape, name, value)
				if got := Redact(text); strings.Contains(got, "hunter22") {
					t.Errorf("%q leaves %q", text, got)
				} else if strings.Count(got, "\n") != strings.Count(text, "\n") {
					t.Errorf("%q has another number of lines: %q", text, got)
				}
			}
		}
	}
	t.Logf("%d tried", all)
}

// The README and guides write about passwords, tokens and keys all through, and
// are still to be read afterwards. The few lines that go have an example in them.
func TestRedactKeepsTheDocs(t *testing.T) {
	files, _ := filepath.Glob("../../../../docs/*.md")
	files = append(files, "../../../../README.md")
	lines, gone := 0, []string{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		was, now := strings.Split(string(data), "\n"), strings.Split(Redact(string(data)), "\n")
		if len(was) != len(now) {
			t.Fatalf("%s had %d lines and has %d", file, len(was), len(now))
		}
		lines += len(was)
		for i := range was {
			if was[i] != now[i] {
				gone = append(gone, fmt.Sprintf("%s:%d: %s", filepath.Base(file), i+1, now[i]))
			}
		}
	}
	if len(gone) > 5 || lines < 1000 {
		t.Errorf("%d of %d lines changed:\n%s", len(gone), lines, strings.Join(gone, "\n"))
	}
}

// tries is how many random texts a test makes, usual unless INOUT_TEST_REDACT says
// how many. Then they start somewhere new each time. Give it 400000 after changing
// what Redact takes: INOUT_TEST_REDACT=400000 scripts/test ./internal/builtin/notes/record
func tries(t *testing.T, usual int) (int, *rand.Rand) {
	asked := os.Getenv("INOUT_TEST_REDACT")
	if asked == "" {
		return usual, rand.New(rand.NewPCG(7, 7))
	}
	n, err := strconv.Atoi(asked)
	if err != nil || n < 1 {
		t.Fatalf("INOUT_TEST_REDACT is a number of texts, not %q", asked)
	}
	start := rand.Uint64()
	t.Logf("%d texts from %d", n, start)
	return n, rand.New(rand.NewPCG(start, 7))
}

// maker makes random texts from the parts people write a secret with. Each has a
// made-up one in two halves with something between them.
func maker(random *rand.Rand) func() string {
	parts := func(s string) []string { return strings.Split(s, "·") }
	names := parts(`password·"password"·DB_PASS·token·"apiKey"·**Password**·--password·--token·Authorization·Cookie: sid·curl -u sam·mysql -p·docker login -p ·sshpass -p ·the password is·secret_key·"name": "TOKEN", "value"·| Password |·bearer·IDENTIFIED BY`)
	links := parts("=·: · = ·:· := · ·=\"·\": \"·='·: '·\": '·:\n  ·: `·=\\\"·\\\": \\\"·==·:** · (prod): ·: |\n  ·=[·: {·://sam:·=>·->")
	signs := parts("·&·$·[·]·{·}·(·)·<·>·\"·'·`·\\·\\n·\\\"·,·;·:·=·==·|·#·--·/·.· ·!·${·$(·{{·}}·],·\"}·''·\"\"·\\\\·@·-·\t·\r\n·\x01·é·'\\''·, b=·;c=")
	ends := parts("·\"·'·`·\\\"· next·\" next·' next·\n·\nnext line·\"}·\"]}·\",\"b\":2}·, b· && make test·|·@db/soup·</password>")
	starts := parts("·ok ·# ·- ·  ·export ·{·say \"·it's '·https://x.example/a?b=1 ·user: sam\n")
	joins := parts("-key-· key · secret ·-secret-·-here-·_name_· your ·-value-·-· ·_· the ·-token ·: · = ·${Hunter name ")
	joining, opening := parts("-key-· key · secret ·-here-·_name_·-value-·-· ·_"), parts("·[·<·{·(·\"·'·`")
	any := func(of []string) string { return of[random.IntN(len(of))] }
	return func() string {
		// Half of them are plain words, with one between them that by itself says
		// there's no password. Some are all such words: <hidden-key-optional>.
		before, one, two, between := any(signs), "QWa1", "QWb2", any(signs)
		if random.IntN(2) == 0 {
			one, two, between = "lantern", "maple", any(joins)
			if random.IntN(3) == 0 {
				before, one, two, between = any(opening), "hidden", "optional", any(joining)
			}
		}
		text := any(starts) + any(names) + any(links) + before + one + between + two + any(ends)
		if random.IntN(3) == 0 {
			text += any(signs) + any(names) + any(links) + "QWc3" + any(ends)
		}
		return text
	}
}

// Whatever else changes, Redact never shows what the check InOut had first hid.
func TestRedactShowsNothingTheFirstHid(t *testing.T) {
	all, random := tries(t, 20000)
	text, hid := maker(random), 0
	for range all {
		text := text()
		first, now := firstRedact(text).text, Redact(text)
		for _, half := range []string{"QWa1", "QWb2", "QWc3", "lantern", "maple", "hidden", "optional"} {
			if !strings.Contains(text, half) || strings.Contains(first, half) {
				continue
			}
			if hid++; strings.Contains(now, half) {
				t.Fatalf("%q\nwas  %q\nis   %q", text, first, now)
			}
		}
		if strings.Count(now, "\n") != strings.Count(text, "\n") {
			t.Fatalf("%q has another number of lines: %q", text, now)
		}
	}
	if hid < all*13/20 {
		t.Errorf("the first check hid only %d halves, so this says little", hid)
	}
	// Words are hidden too, but for those that say nothing.
	for text, want := range map[string]string{
		"password=soup":       "password=[redacted]",
		"password=null":       "password=null",
		"token: <token>":      "token: <token>",
		"token: <your token>": "token: <[redacted]>",
	} {
		if got := Redact(text); got != want {
			t.Errorf("%q becomes %q, not %q", text, got, want)
		}
	}
}

// What's left out where a text has nothing for a pass to find changes nothing,
// in either check. Capitals, an old long s and a kelvin sign are all the same to
// a pattern that takes any case.
func TestRedactSkipsNothing(t *testing.T) {
	compare := func(text string) {
		t.Helper()
		held, urls := setLinksAside(text)
		first, now := firstRedact(held).text, redact(held).text
		seeAll = true
		defer func() { seeAll = false }()
		if _, all := setLinksAside(text); !slices.Equal(urls, all) {
			t.Fatalf("%q\nlinks  %q\nwhole  %q", text, urls, all)
		}
		if all := firstRedact(held).text; first != all {
			t.Fatalf("the first check: %q\nleaves %q\nwhole  %q", text, first, all)
		}
		if all := redact(held).text; now != all {
			t.Fatalf("%q\nleaves %q\nwhole  %q", text, now, all)
		}
	}
	key := strings.Repeat("aB3dE6gH", 6)
	for _, text := range []string{
		"the paſſword is zebra7", "the ſecret iſ: zebra7", "https://x.example/ghp_abc1?a=sk-ant-" + key, "ASIAIOSFODNN7EXAMPLE", key[:40], "api \u212aey: zebra7", "the \u212aey", "password->zebra7", "pin-code→4821", "--pin-code 4821", "x \\nghp_abc1 y", `\u000aghp_abc1`,
		"x_ghp_abc1", "AKIAIOSFODNN7EXAMPLE", key, "12345678:" + key, "SG." + key + "." + key, "glpat-" + key, "whsec_" + key, "npm_" + key, "hf_" + key, "PMAK-" + key, "shpat_" + key,
		"dop_v1_" + key, "AGE-SECRET-KEY-1" + key, "gsk_" + key, "xai-" + key, "lin_api_" + key, "pypi-" + key, "tskey-auth-" + key, "pplx-" + key, "r8_" + key, "ATATT3" + key, "hvs." + key,
		"figd_" + key, "dckr_pat_" + key, "nvapi-" + key, "AIza" + key, "GOCSPX-" + key, "ya29." + key, "sk-ant-" + key, "sk-proj-" + key, "rk_live_" + key, "sk_test_" + key, "pk_a1b2c3d4", "xapp-1-abc1",
		"eyJabc.eyJdef.ghi1", "key " + strings.Repeat("0a1b", 8), "KEY: " + strings.Repeat("0A1B", 8), "till login\t-p\tzebra7", "sign-in as sam: Zebra71", "Pass was Zebra71", "log in with sam / Zebra71",
		"identified by 'zebra7'", "with password 'zebra7'", "<DbToken>zebra7</DbToken>", "| pin | zebra7 |", "|keys|\n|---|\n|zebra7|", "name: X_PAT\nvalue: zebra7", "Bearer abcdefgh1", "db://sam:zebra7@x",
		"## Signing key\n\nzebra7", "use zebra7 as the passcode", "otp: 482193", "my_pat=zebra7", "secret (prod) : zebra7", "access key \t= zebra7",
	} {
		compare(text)
	}
	// Each name and start of a key by itself, written out again here so that one
	// that's misspelt in skip.go is seen.
	for _, name := range strings.Fields(`password passwd passphrase passcode pass pw pwd db_pass PGPASS dbPass secret token tokens creds credential credentials
		login log_in log-in logon log_on log-on signin sign_in sign-in signon sign_on sign-on auth authorization bearer key api_key api-key apiKeys
		private_keys privateKeyFile access-key signing_key encryptionKey DB_KEY pat my-pat X_PAT pin pincode pin_code pin-code otp 2fa`) {
		for _, shape := range []string{"%s: Zebra71", "%s=Zebra71", "\"%s\": \"4821\"", "%s->Zebra71", "%s → Zebra71", "**%s:** Zebra71", "%s (prod): Zebra71", "--%s Zebra71", "| %s | Zebra71 |", "%s is Zebra71", "x %s Zebra71", "Zebra71 as the %s", "name: %s\nvalue: Zebra71", "%s:\n\nZebra71"} {
			compare(fmt.Sprintf(shape, name))
			compare(strings.ToUpper(fmt.Sprintf(shape, name)))
		}
	}
	for _, start := range strings.Fields(`ghp_ gho_ ghu_ ghs_ ghr_ github_pat_ xoxb- xapp-1 sk- sk-ant- sk-proj- sk-svcacct- sk-admin- sk-or-v1- sk_live_ sk_test_ rk_live_ rk_test_ sk_ rk_ rk- pk_ pk-
		glpat- gldt- glrt- glptt- glcbt- glsoat- whsec_ AIza GOCSPX- ya29. npm_ hf_ PMAK- shpat_ shpss_ shpca_ dop_v1_ AGE-SECRET-KEY-1 gsk_ xai- lin_api_ pypi- tskey-auth- pplx- r8_ ATATT3 hvs. figd_ dckr_pat_ nvapi-`) {
		compare("x " + start + key[:24])
		compare(`a\n` + start + key[:24])
	}
	for _, shape := range secretShapes {
		for _, secret := range madeUp {
			text := strings.ReplaceAll(shape.text, "%s", secret)
			compare(text)
			compare(strings.ToUpper(text))
		}
	}
	all, random := tries(t, 2000)
	text := maker(random)
	for range all {
		compare(text())
	}
	// And code, which has few secrets in it but much that's like one.
	files, _ := filepath.Glob("../../../*/*.go")
	const size = 2 << 10
	for read := 0; read < docPieces && len(files) > 0; {
		data, err := os.ReadFile(files[random.IntN(len(files))])
		if err != nil {
			t.Fatal(err)
		}
		at := random.IntN(len(data))
		compare(string(data[at:min(at+size, len(data))]))
		read++
	}
}

// What RedactStart has is what Redact has there, wherever the text is cut and
// whatever lies over that place or where it stops reading.
func TestRedactStartIsTheSame(t *testing.T) {
	var checked, whole string // the last text, and what's left of all of it
	compare := func(text string, n int) bool {
		t.Helper()
		if text != checked {
			checked, whole = text, Redact(text)
		}
		start, part := redactStart(text, n)
		if !part {
			return false // RedactStart is Redact then
		}
		if len(start) <= n || !strings.HasPrefix(whole, start) {
			same := 0
			for same < min(len(start), len(whole)) && start[same] == whole[same] {
				same++
			}
			t.Fatalf("%d of %q\nis    %q\nwhole %q", n, text, start[max(0, same-200):], whole[max(0, same-200):min(len(whole), same+200)])
		}
		return true
	}
	all, random := tries(t, startTexts)
	if all != startTexts {
		all = all/100 + 1 // these are far longer than the other tests' texts
	}
	text := maker(random)
	// Long ones, which can start before the cut and end after it, or never.
	middle := func() string {
		return strings.Repeat([]string{"zebra7 maple\n", "  lantern\n", "x1y2z3", "a, \"b\"\n\n", "'zebra7'", "\n", "  - zebra7\n"}[random.IntN(7)], random.IntN(1500))
	}
	long := []func() string{
		func() string { return "password: \"\"\"\n" + middle() + "\"\"\"\n" },
		func() string { return "password = \"" + middle() + "\"\n" },
		func() string { return "password:\n```\n" + middle() + "\n```\n" },
		func() string { return "secrets: [\n" + middle() + "]\n" },
		func() string { return "tokens: {" + middle() + "}\n" },
		func() string { return "password: |\n" + middle() },
		func() string { return "passwords:\n- zebra7\n" + middle() },
		func() string { return "-----BEGIN PRIVATE KEY-----\n" + middle() + "-----END PRIVATE KEY-----\n" },
		func() string { return "https://sam:" + strings.ReplaceAll(middle(), "\n", "") + "@example.com\n" },
		func() string { return "curl -u 'sam:" + middle() + "' \\\n" + middle() + " x\n" },
		func() string { return "use zebra7 as the password " + strings.Repeat(" \n", random.IntN(4000)) },
		func() string { return "```\n" },
		// Not closed, or only much later: these change where the ones before them end.
		func() string { return "sshpass -p 'abc\nthey said \"hi\" to us\n" },
		func() string { return "Cookie: sid=\"abc\nit's here\n" },
		func() string { return "token = '" + middle() + "\n" },
		func() string { return []string{"'\n", "\"\n", "]\n", "}\n", "\n\n"}[random.IntN(5)] },
	}
	parts := 0
	for range all {
		n := 20 + random.IntN(2000)
		var out strings.Builder
		often := []int{40, 150, 400}[random.IntN(3)] // of many lines, how few have one
		for size := n + past + farthestClose + random.IntN(8000); out.Len() < size; {
			switch random.IntN(often) {
			case 0, 9:
				out.WriteString(long[random.IntN(len(long))]())
			case 1, 2, 3, 4, 5, 6, 7, 8:
				out.WriteString(strings.ReplaceAll(text(), "\x01", "") + "\n")
			case 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20:
				out.WriteString("\t}\n")
			default:
				out.WriteString("\tfor _, one := range of { count += one.size } // and so on\n")
			}
		}
		if compare(out.String(), n) {
			parts++
		}
	}
	if parts < all/10 {
		t.Errorf("only %d of %d were read in part, so this says little", parts, all)
	}
	// A second one, open where the part ends, once hid the quote that kept the first
	// from closing, so all its lines but one were shown.
	line := "\"and so on, with nothing in it that anyone would want to hide from a reader\n"
	chained := strings.Repeat(line, 14) + "password = \"zebra7\n" + strings.Repeat("maple lantern, line two\n", 110) + "sshpass -p 'abc\nthey said \"hi\" to us\n"
	for between := 51 % cutStep; between < 80; between += cutStep {
		plain := chained + strings.Repeat("and so on, line by line\n", 3*between) + "'\n\"\n" + strings.Repeat("and so on, line by line\n", 300)
		text := chained + strings.Repeat(line, between) + "'\n\"\n" + strings.Repeat(line, 100)
		if between == 51 && strings.Contains(Redact(text), "maple") {
			t.Error("the chained ones are no longer hidden, so they test nothing")
		}
		for _, n := range []int{500, 1100, 2000, 4000} {
			compare(text, n)
		}
		for _, n := range []int{500, 1100, 2000, 4000} {
			compare(plain, n)
		}
	}
	// What's in brackets is taken when there's a lot after it, and not near the end.
	// And a block or a list, open where the part ends, can hide such a quote too.
	plain := "and so on, line by line\n"
	for _, open := range []string{
		"credentials: {swordfish lantern}\n", "credentials: [swordfish, lantern]\n", "tokens: [maple, lantern]\n", "--auth [lantern maple]\n",
		"password = \"zebra7\n" + strings.Repeat("maple lantern\n", 60) + "tokens: |\n" + strings.Repeat("  they said\n", 300) + "  \"hi\" to us\n\"\n",
		"password = \"zebra7\n" + strings.Repeat("maple lantern\n", 60) + "tokens:\n" + strings.Repeat("- zebra7\n", 400) + "- \"zebra7\" x\n\"\n",
		"password = \"zebra7\n" + strings.Repeat("maple lantern\n", 60) + "db_pass:\n```\n" + strings.Repeat("they said\n", 300) + "\"hi\" to us\n```\n\"\n",
		"password = \"zebra7\n" + strings.Repeat("maple lantern\n", 60) + "secrets: [\n" + strings.Repeat("they said\n", 300) + "\"hi\", to us\n]\n\"\n",
		"- password:\n  ```\n\n" + strings.Repeat("  zebra7 maple\n", 300) + "  ```\n", "> password:\n> ```\n>\n" + strings.Repeat("> zebra7 maple\n", 300) + "> ```\n",
		"-----BEGIN PRIVATE KEY-----\n" + strings.Repeat("zebra7, maple.\n", 400) + "-----END PRIVATE KEY-----\n",
	} {
		for before := 0; before < 200; before += 7 * cutStep {
			text := strings.Repeat(plain, before) + open + strings.Repeat(plain, 400)
			for _, n := range []int{200, 1000, 2048} {
				compare(text, n)
			}
		}
	}
	// A row that's the last line to be read looks like one that gives a password. The line
	// under it says it's the headings, which stay, so it can't be where reading stops.
	for _, row := range []string{"| pin | zebra7 |\n", "> | pin | zebra7 |\n", "| **login** | zebra7 |\n"} {
		quoted := ""
		if row[0] == '>' {
			quoted = "> "
		}
		for _, n := range []int{200, 1000, 2048} {
			until := n + past - 5
			text := plain[len(plain)-until%len(plain):] + strings.Repeat(plain, until/len(plain)) + row + quoted + "|---|---|\n" + quoted + "| one | two |\n" + strings.Repeat(plain, 200)
			if !strings.Contains(Redact(text), row) {
				t.Errorf("%q is hidden as a heading too, so it tests nothing", row)
			}
			if !compare(text, n) {
				t.Errorf("%q: it wasn't read in part, so it tests nothing", row)
			}
		}
	}
	// What's below where reading stops can say where a block ends, and which fences
	// open one.
	for _, text := range []string{
		"> password:\n> ```\n> zebra7\n" + strings.Repeat(plain, 400) + "```\n",
		"> ```\n> DB_PASSWORD=\n> ```\n> Then start it.\n" + strings.Repeat(plain, 400) + "```\n",
	} {
		for _, n := range []int{20, 200, 1000} {
			compare(text, n)
		}
	}
	// The same secrets with the cut at every place in them.
	after := strings.Repeat("and so on, line by line\n", 400)
	for _, secret := range []string{
		"password: \"zebra7 maple\"\n", "password:\n```\nzebra7\nmaple\n```\n", "- password:\n  ```\n\n  zebra7\n  maple\n  ```\n", "> password:\n> ```\n> zebra7\n> maple\n> ```\n", "password: [\n  \"zebra7\",\n  \"maple\"\n]\n", "https://sam:zebra7@example.com/a\n",
		"-----BEGIN PRIVATE KEY-----\nzebra7\n-----END PRIVATE KEY-----\n", "ghp_zebra7maple\n", "| Password | zebra7 |\n", "the password is zebra7.\n",
	} {
		text := "Before.\n" + secret + after
		for n := 1; n < len(secret)+20; n++ {
			compare(text, n)
			if start := RedactStart(text, n); strings.Contains(start, "zebra") {
				t.Fatalf("cut at %d, %q leaves %q", n, secret, start[:min(len(start), 200)])
			}
		}
	}
}
