package record

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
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

// Whatever else changes, Redact never shows what the check InOut had first hid.
// Random texts are put together from the parts people write one with, and each has
// a made-up secret in two halves with something between them.
func TestRedactShowsNothingTheFirstHid(t *testing.T) {
	parts := func(s string) []string { return strings.Split(s, "·") }
	names := parts(`password·"password"·DB_PASS·token·"apiKey"·**Password**·--password·--token·Authorization·Cookie: sid·curl -u sam·mysql -p·docker login -p ·sshpass -p ·the password is·secret_key·"name": "TOKEN", "value"·| Password |·bearer·IDENTIFIED BY`)
	links := parts("=·: · = ·:· := · ·=\"·\": \"·='·: '·\": '·:\n  ·: `·=\\\"·\\\": \\\"·==·:** · (prod): ·: |\n  ·=[·: {·://sam:·=>·->")
	signs := parts("·&·$·[·]·{·}·(·)·<·>·\"·'·`·\\·\\n·\\\"·,·;·:·=·==·|·#·--·/·.· ·!·${·$(·{{·}}·],·\"}·''·\"\"·\\\\·@·-·\t·\r\n·\x01·é·'\\''·, b=·;c=")
	ends := parts("·\"·'·`·\\\"· next·\" next·' next·\n·\nnext line·\"}·\"]}·\",\"b\":2}·, b· && make test·|·@db/soup·</password>")
	starts := parts("·ok ·# ·- ·  ·export ·{·say \"·it's '·https://x.example/a?b=1 ·user: sam\n")
	joins := parts("-key-· key · secret ·-secret-·-here-·_name_· your ·-value-·-· ·_· the ·-token ·: · = ·${Hunter name ")
	joining, opening := parts("-key-· key · secret ·-here-·_name_·-value-·-· ·_"), parts("·[·<·{·(·\"·'·`")
	random := rand.New(rand.NewPCG(7, 7))
	any := func(of []string) string { return of[random.IntN(len(of))] }
	hid := 0
	for range 20000 {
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
	if hid < 13000 {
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
