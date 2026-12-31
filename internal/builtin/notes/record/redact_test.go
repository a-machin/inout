package record

import (
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/unseen"
)

func TestRedact(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"private key", "Here:\n-----BEGIN RSA PRIVATE KEY-----\nMIIEow\nIBAAK\n-----END RSA PRIVATE KEY-----\nafter", "Here:\n[redacted]\nafter"},
		{"private key cut off", "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkq", "[redacted]"},
		{"authorisation header", "Authorization: Bearer abc12345", "Authorization: [redacted]"},
		{"bearer token", "curl -H 'X-Auth: Bearer abc12345'", "curl -H 'X-Auth: Bearer [redacted]'"},
		{"short bearer kept", "the Bearer abc scheme", "the Bearer abc scheme"},
		{"password", "password=hunter2", "password=[redacted]"},
		{"quoted api key", `{"api_key": "abc def"}`, `{"api_key": "[redacted]"}`},
		{"escaped quotes", `{\"client_secret\":\"abc\"}`, `{\"client_secret\":\"[redacted]\"}`},
		{"api key flag", "--api-key xyz", "--api-key [redacted]"},
		{"max tokens kept", "max_tokens: 4096", "max_tokens: 4096"},
		{"aws key id", "key AKIAIOSFODNN7EXAMPLE here", "key [redacted] here"},
		{"aws secret", "secret wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "secret [redacted]"},
		{"github token", "token ghp_abc123DEF456 used", "token [redacted] used"},
		{"slack token", "xoxb-123-abc", "[redacted]"},
		{"aws key ids side by side", "AKIAIOSFODNN7EXAMPLE AKIAIOSFODNN7EXAMPLE", "[redacted] [redacted]"},
		{"aws key id in a longer word kept", "xAKIAIOSFODNN7EXAMPLE AKIAIOSFODNN7EXAMPLE1", "xAKIAIOSFODNN7EXAMPLE AKIAIOSFODNN7EXAMPLE1"},
		{"github tokens side by side", "ghp_abc1 ghp_abc2,ghp_abc3", "[redacted] [redacted],[redacted]"},
		{"github token after an underscore", "a_ghp_abc1_ghp_abc2", "a_[redacted]_[redacted]"},
		{"github token in a longer word kept", "xghp_abc1", "xghp_abc1"},
		{"github fine-grained token", "\ngithub_pat_11AB_cd", "\n[redacted]"},
		{"slack token in a longer word kept", "xxoxb-123-abc", "xxoxb-123-abc"},
		{"a secret after names that aren't", "id=id=password=hunter2 next", "id=id=password=[redacted] next"},
		{"jwt", "jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl ok", "jwt [redacted] ok"},
		{"long random string", "id q8Zr3TnX1vLp6YwK2mHs9DcF4bGj7NeQ0aRu5WtVyBxZ end", "id [redacted] end"},
		{"url secret parameter", "see https://x.test/a?token=s3cret&page=2 now", "see https://x.test/a?token=[redacted]&page=2 now"},
		{"url kept whole", "https://docs.test/d/q8Zr3TnX1vLp6YwK2mHs9DcF4bGj7NeQ0aRu5WtVyBxZ/edit", "https://docs.test/d/q8Zr3TnX1vLp6YwK2mHs9DcF4bGj7NeQ0aRu5WtVyBxZ/edit"},
		{"prose", "We set max_tokens: 4096, pushed a1b2c3d4e5f6a7b8c9d0a1b2c3d4e5f6a7b8c9d0 and internal/builtin/notes/record/transcript_test.go.", "We set max_tokens: 4096, pushed a1b2c3d4e5f6a7b8c9d0a1b2c3d4e5f6a7b8c9d0 and internal/builtin/notes/record/transcript_test.go."},
	}
	for _, c := range cases {
		if got := Redact(c.in); got != c.want {
			t.Errorf("%s: Redact(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// A long command takes about as long for its length as a short one. Names,
// fine-grained and Slack tokens and JWTs were slow, as the rest of the text was
// read again at each. The others are here so they don't become slow.
func TestRedactKeepsUpWithALongCommand(t *testing.T) {
	const size = longSize
	for name, piece := range map[string]string{
		"names":              "key=",
		"quoted names":       `key="`,
		"secret names":       "token=",
		"flags":              "--token ",
		"aws key ids":        "xAKIAIOSFODNN7EXAMPLE",
		"github tokens":      "xghp_",
		"fine-grained":       "xgithub_pat_",
		"slack tokens":       "xxoxb-",
		"jwts":               "xeyJ",
		"private key starts": "-----BEGIN PRIVATE KEY-----!",
		"links":              "https://x.test/?key=",
		"link logins":        "https://a:b@",
		"other logins":       "db://a:b@",
		"said":               "the password is `a ",
		"said for something": "password for a",
		"table rows":         "| token | a1 |\n",
		"one long row":       "| token | a ",
		"programs":           "curl -u a:b ",
		"programs without":   "curl a mysql b ",
		"programs together":  "mysql redis-cli -a p ",
		"flags in a flag":    "--a \"b --c 'd ",
		"private key heads":  "-----BEGIN PRIVATE KEY-----a: !",
		"tags":               "<token>a ",
		"headings":           "| token |\n| --- |\n",
		"passwords":          "password: ",
		"passwords in words": "password: a b c ",
		"quoted flags":       "--token \"a ",
		"stripe's":           "xsk_a1",
		"hex":                "key 0a1b",
		"one long word":      "a",
		"short names":        "pass: a1 ",
		"arrows":             "token->",
		"lists":              "password: [",
		"objects":            "password: {'a",
		"open quotes":        "password: 'a ",
		"open in lines":      "password: \"a\n",
		"blocks":             "password: |\n a\n",
		"named":              `"name": "DB_PASSWORD", `,
		"named and spaced":   "name: DB_PASSWORD                              ",
		"lines under":        "Passwords:\n- a1 b2\n",
		"in quotes":          "'password=",
		"used as":            "a1b2c3 as the ",
		"signs":              "password=a&",
		"not closed":         "pass=[",
		"not closed, lines":  "password: [\n",
		"words in a list":    "password:\n- " + strings.Repeat("abc1def9 ", size/9),
		"not secrets":        "DB_PASS=\"/a ",
		"empty in quotes":    "'--auth \"a ",
		"programs in quotes": "'mysql -p\"-",
		"curl in quotes":     "'curl -u \"",
		"arrows and commas":  "pass->,,,,",
		"arrows, names":      "pass->,a,b",
		"curls":              "curl -u a ",
		"joined":             "--password 'a'\\''",
		"empty, open":        "password=\"\"\"\n",
		"in fences":          "password:\n```\n",
		"in empty fences":    "password:\n```\n\n",
		"in indented fences": "password:\n  ```\n\n",
		"fences":             "```\n\n",
		"in a list, fences":  "- password:\n  ```\n  x\n",
		"in a quote, fences": "> password:\n> ```\n",
		"fences, deeper in":  "password:\n```\n     ```\n",
		"backticks":          "password=```",
		"empty in a quote":   ">\n> ```\n",
		"variables, fenced":  "DB_PASS:\n```\n$HOME\n",
	} {
		t.Run(name, func(t *testing.T) {
			text := strings.Repeat(piece, size/len(piece)) + ".a.a"
			start := time.Now()
			Redact(text)
			if took := time.Since(start); took > longest {
				t.Errorf("%d KB took %s", len(text)>>10, took.Round(time.Millisecond))
			}
		})
	}
}

// Every one of these is made up, and zebra7 is the part that mustn't be left.
// The first 21 are finish-up-and-stop's.
func TestRedactLeavesNoSecret(t *testing.T) {
	long, lines := strings.Repeat("zebra7Q", 6), strings.Repeat("a line zebra7 of it\n", 90)
	for _, text := range []string{
		"password=zebra7", "**Password:** zebra7", "`DB_PASSWORD`: `zebra7`", "| DB password | zebra7 |", "the password is zebra7",
		"password: correct horse zebra7", "DB_PASS=zebra7", "passphrase: zebra7", "api key: zebra7", "bot token = zebra7", "STRIPE_KEY=zebra7",
		"https://sam:zebra7@example.com/soup", "postgres://sam:zebra7@db/soup", "https://hooks.slack.com/" + "services/T0/B0/zebra7",
		"sk_" + "live_zebra7zebra7", "glpat" + "-zebra7zebra7", "AIza" + long, "hf_" + long, "12345678:" + long,
		"-----BEGIN RSA PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\n\nzebra7", "-----BEGIN PRIVATE KEY-----\nzebra7\n-----END PRIVATE KEY-----",

		"**Password**: **zebra7**", "The password for the shop is `zebra7`.", "the api key is: zebra7, for now", "The secret was \"correct zebra7\"",
		"| Shop | sam | password | zebra7 |", "> | **Token** | `zebra7` |", "https://zebra7@example.com/a.git", "https://sam:p@zebra7@example.com",
		"redis://:zebra7@cache:6379", "https://api.telegram.org/bot12:zebra7/send", "https://discord.com/api/webhooks/1/zebra7",
		"sk-" + "proj-zebra7zebra7", "npm_" + long, "whsec_" + "zebra7zebra7", "https://example.com/" + "glpat" + "-zebra7zebra7",
		"Cookie: session=zebra7", "curl -s https://example.com -u sam:zebra7", "curl https://example.com \\\n  -u sam:zebra7", "sshpass -p zebra7 ssh sam@db",
		"mysql -u root -pzebra7 soup", "redis-cli -h cache -a zebra7", "--db-pass zebra7", "--password \"correct zebra7\"",
		"-----BEGIN PGP PRIVATE KEY BLOCK-----\n\nzebra7\n-----END PGP PRIVATE KEY BLOCK-----", "access key: zebra7", "dbPass=zebra7", "pwd: zebra7", `password := "correct zebra7"`,
		// What a first version let through.
		`deploy --command "run --token zebra7 now"`, `"{""password"":""zebra7""}"`, "password = ''zebra7'';", "Bearer glpat" + "-abcdefgh12345678.01.zebra7",
		"Bearer eyJhbGciOiJ.eyJzdWIi.sigsig.zebra7.tag", "id sk" + "-Ab3dE5fG7hJ9+Zq8Rt2LmXp4Vn7KdBw3Hs9JfGa6Yc1zebra7", "ghp_token=zebra7",
		"| User | Password |\n| --- | --- |\n| ann | b4 |\n| sam | zebra7 |", "| password | abc7 | token | zebra7 |", `{"text": "keys\nsk` + `-ant-zebra7zebra7"}`,
		"the password is now zebra7", "the password is now set to zebra7", `{"text":"password: correct horse zebra7"}`, `password: correct horse zebra7\nnext`,
		"DB_PASS= --token zebra7 run", "https://example.com/?sk_" + "test_1_token=zebra7", "API key (prod): zebra7", `{"password: abc token": "zebra7"}`, `password: abc secret\": \"zebra7\"`, "| token | it is zebra7 |", `password: abc token: "zebra7"`, "password: .:zebra7", "password: ab.=zebra7", `password: abc --token "zebra7"`, "-----BEGIN PRIVATE KEY----- --token zebra7", "The token was set to zebra7.", "Password (admin): zebra7", "docker login -u sam -p zebra7", "<password>zebra7</password>",
		"CREATE USER sam IDENTIFIED BY 'zebra7'", "https://sam:zebra7@dev.example.com/a",
		// Cut off with a quote open, in brackets, and joined on after a quote.
		`level=info msg="body {"password":"zebra7`, `and so on", "password": "zebra7 cut`, `the 27" monitor, password="zebra7 next`,
		"login failed: user=[sam], password=[zebra7]", "password=[abc]zebra7", "password={aB}zebra7", "password=[a1]zebra7", "password=<zebra7>",
		`password=\"\"abc1(zebra7`, "password: `(abc1`zebra7`", "--password 'abc1'zebra7", "password=[redacted]zebra7", "IDENTIFIED BY zebra7",
		"DB_PASS: `/Azebra7`", "DB_PASS: `$(Azebra7`", `--password "a1""zebra7"`, "--token (prod): [abc1}}zebra7", "token = {abc1}}zebra7", "password={{zebra7\"a", `"apiKey":>zebra7`,
		"password=ab" + strings.Repeat("c", 3000) + "zebra7", "Authorization: Token " + strings.Repeat("ab ", 900) + "zebra7",
		"run --password Zq7,zebra7:x1 --now", "run --token ab12;zebra7=ef56= x",
		"password = \"\"\"\n" + lines + "\"\"\"", "password: \"" + lines + "\"", "SIGNING_KEY='" + lines + "'", "--password \"" + lines + "\"", "password:\n```\n" + lines + "```",
		"password:\n```\n\nzebra7 maple", "password:\r\n```\r\n\r\n \r\nzebra7\r\n", "password:\n```\n\nzebra7\n" + strings.Repeat("and so on\n", 600),
		// A block that isn't seen to close must not take the next name with it before what that's given is found.
		"password:\n```\n\n" + strings.Repeat("and so on\n", 600) + "token:\n```\nzebra7\n```\n", "DB_PASS:\n```\n$HOME\n" + strings.Repeat("and so on\n", 600) + "token:\n```\nzebra7\n```\n",
		"password:\n```\n\npassphrase:\nswordfish horse battery zebra7\n", "  password:\n  ```\n\n  passphrase:\n  swordfish horse battery zebra7\n  ```\n",
		// Long ones, and one in a text that starts inside another.
		"credentials:\n```\nsk" + "-ant-abcdefghijklmnop\nzebra7 maple\n" + strings.Repeat("and so on\n", 600) + "```\n", "auth:\n```\n\nuser sam zebra7\n" + strings.Repeat("and so on\n", 600) + "```\n",
		"and so on\n```\nThen:\npassword:\n```\n\nzebra7\n" + strings.Repeat("and so on\n", 600) + "```\n",
		"and so on\n```\nThen:\npassword:\n```\n\nzebra7\n" + strings.Repeat("and so on\n", 600) + "```\nRun:\n```sh\nmake test\n```\n",
		"password: >\n  ```\n  zebra7\n  ```\nnext: 1", "password:\n>\n  ```\n\n  a\n  zebra7\n", "--login ```zebra7\nx y z\n> password:\n> ```\n> abc1\n",
		"1. ```sh\n   make\n   ```\n2. password:\n   ```\n   abc1\n   zebra7\n   ```\n3. ```sh\n   ls\n   ```\n", "password:\n- ```\n  abc1\n  zebra7\n  ```\n",
		"````md\npassword:\n```\n\nuser sam\nzebra7\n" + strings.Repeat("and so on\n", 600) + "```\n````\n", "> password:\n> ```js\n> abc1\n> zebra7\n> ```\n", ">password:\n>\n>````SH title\n>abc1\n>zebra7\n>````\n",
		"password:\n````\nabc1\n```\nzebra7\n````\n", "> login:\n> ```\n> zebra7 x\n> ```\n", "- DB_PASS:\n  ```\n\n  ~/notes\n  zebra7\n  ```\n",
		"and so on\n```\n- ```\n  ls\n  ```\n- password:\n  ```\n  abc1\n  zebra7\n  ```\nand so on\n  ```\n",
		// With part of it gone already, at its start, in its middle and at its end.
		"- password:\n  ```\n  -----BEGIN PRIVATE KEY-----\n  abc1\n  -----END PRIVATE KEY-----\n  zebra7\n  ```\n", "- password:\n  ```\n  abc1\n  zebra7 --token abc2 zebra7\n  zebra7\n  ```\n", "- password:\n  ```\n  abc1\n  zebra7\n  --token zebra7\n  ```\n",
		// In a list, in a quote and in both, with a password that isn't on the first line.
		"- password:\n  ```\n  abc1\n  zebra7\n  ```\n", "* **Password:**\n\n\t```\n\n\tzebra7\n\t```\n", "> password:\n> ```zebra7\n> ```\n", ">> token:\n>> ```json\n>> {}\n>> zebra7\n>> ```\n",
		"- password:\n  ```\n  abc1\n  zebra7\n```\n", "- password:\n  ```\n  a\n      ```\n  zebra7\n  ```\n", "- first:\n  ```\n  ls\n  ```\n- password:\n  ```\n  abc1\n  zebra7\n  ```\n",
		"password:\n```\n\n| user | login |\n|---|---|\n| sam | zebra7 |\n",
		`{"credentials": {"a": "x",` + "\n" + strings.Repeat("\"b\": \"zebra7\",\n", 90) + `"c": "d"}}`,
		"docker login -p zebra7 -u sam registry.example.com", "curl --user-agent soup -u sam:zebra7 https://x.example", "curl -u sam --proxy-user p:zebra7 https://x.example",
		"curl -d 'a;b' -u sam:zebra7 https://x.example", `curl -d "a&b" --user=sam:zebra7 https://x.example`, `["curl", "-u", "sam:zebra7"]`,
		`--password 'ab'\''zebra7' x`, `--password "ab"'c zebra7' x`, `--password "ab"\""c zebra7" x`, "--password 'ab'-zebra7", "password=[abc]-zebra7", `--password 'ab'"'"'c zebra7' x`,
		"--api-key 0a1b2c3d4e5f60718293a4b5c6d7e8f9-1234abcd-zebra7", "the key is 0a1b2c3d4e5f60718293a4b5c6d7e8f9-zebra7", "password=[redacted]-zebra7", "password=[redacted]/zebra7",
		`Secret=;Password="correct horse zebra7";Server=db`, "password =\ntoken = zebra7", "DB_PASSWORD=\nDB_TOKEN=zebra7\n", "api_key:\npassword = zebra7",
		`["mysql","--password","zebra7"]`, `"[\"mysql\",\"--password\",\"zebra7\"]"`, `{"arg": "--password=a zebra7"}`, "--password=Zq7,zebra7:x1 --now",
		`Cookie: a="b"; session=zebra7`, `curl -H 'Cookie: a="b"; session=zebra7' x`, `{"Cookie": "a=b; session=zebra7"}`,
		"Credentials: \"sam\" \"zebra7\"", "password: \"sam\" \"zebra7\"", "PGPASS:\n- zebra7", "PGPASS:\n  - abc1\n  - zebra7\nnext: 1",
		"authorization: {\n  a: zebra7\n}", "authorization: [\n  abc1,\n  zebra7\n]", "Authorization:\n  - Basic zebra7", "PGPASS: {\n  a: zebra7\n}",
		"mysql -p$zebra7 db", "curl -u sam:$zebra7 https://x.example", "postgres://sam:$zebra7@db", "https://sam:$zebra7@example.com",
	} {
		if got := Redact("Before.\n" + text); strings.Contains(got, "zebra7") || !strings.HasPrefix(got, "Before.\n") {
			t.Errorf("%q leaves %q", text, got)
		}
	}
	for _, text := range []string{"key " + strings.Repeat("0a1b", 10), "The password is swordfish.", "the token is *swordfish*", "password=[swordfish]", "password: {swordfish}", "--password [swordfish] x", "token={abcdef}", "password=<swordfish>",
		"passphrase: [swordfish horse battery key]", "WIFI_PASSWORD=<swordfish-key-maple>", "password={swordfish_key}", "mysql -p<swordfish-key> db", "--token [swordfish-secret-key]",
		"Secret=;Password : swordfish-key-maple", "password=;token: swordfish-key-maple", "password: <lantern swordfish maple>", "Password:\nthe swordfish horse battery staple lantern maple velvet river stone"} {
		if got := Redact(text); !strings.Contains(got, "[redacted]") {
			t.Errorf("%q leaves %q", text, got)
		}
	}
}

// A key known by how it starts goes even when the rest doesn't look random.
// These are made up, and split so nothing takes them for real ones.
func TestRedactKnowsKeysByTheirStart(t *testing.T) {
	letters := strings.Repeat("a", 36)
	for _, start := range []string{
		"sk-" + "ant-", "sk-" + "ant-api-", "sk-" + "proj-", "sk-" + "or-", "sk_" + "live_", "rk_" + "live_", "sk_" + "test_",
		"gh" + "p_", "gh" + "o_", "gh" + "u_", "gh" + "s_", "gh" + "r_", "github" + "_pat_", "gl" + "pat-",
		"xox" + "b-", "xox" + "p-", "xox" + "e-", "xa" + "pp-1-", "AI" + "za", "GOC" + "SPX-", "ya" + "29.", "np" + "m_", "hf" + "_", "wh" + "sec_", "PM" + "AK-", "shp" + "at_", "dop" + "_v1_", "sk" + "-",
		"glp" + "tt-", "AGE-SECRET-" + "KEY-1", "ATA" + "TT3", "gs" + "k_", "xa" + "i-", "hv" + "s.", "fig" + "d_", "lin" + "_api_", "dckr" + "_pat_", "py" + "pi-", "ya" + "29.c.",
	} {
		for _, text := range []string{"%s", "it's %s, for now", "https://example.com/%s/a", `{"a": "%s"}`, `{"a": "b\n%s\t%s\u0020%s"}`, "%s, %s", "a_%s"} {
			if got := Redact(strings.ReplaceAll(text, "%s", start+letters)); strings.Contains(got, letters) {
				t.Errorf("%s in %q leaves %q", start, text, got)
			}
		}
	}
	for _, id := range []string{"AK" + "IA", "AS" + "IA"} {
		id += strings.Repeat("A", 16)
		if got := Redact("it's " + id + `.\n` + id); got != `it's [redacted].\n[redacted]` {
			t.Errorf("%s leaves %q", id, got)
		}
	}
}

// A word that says nothing by itself goes when the rest of the value is before
// it, and so does what the next name on the line is given.
func TestRedactTakesTheWordAfter(t *testing.T) {
	for text, word := range map[string]string{
		`secrets (prod): \string} none\"`: "none",
		"DB_PASS=;login: zebra7":          "zebra7",
		"Secret:&pin : \"4821\"":          "4821",
	} {
		if got := Redact(text); strings.Contains(got, word) {
			t.Errorf("%q leaves %q", text, got)
		}
	}
}

// What comes after a secret in a command or in JSON stays, and so does JSON's shape.
func TestRedactKeepsWhatComesAfter(t *testing.T) {
	for text, want := range map[string]string{
		`{"command":"curl -H 'Authorization: Bearer abcdefgh1' https://x.example && make test","timeout":5}`:   `{"command":"curl -H 'Authorization: [redacted]' https://x.example && make test","timeout":5}`,
		`{"command":"curl -H \"Authorization: Bearer abcdefgh1\" https://x.example && make test","timeout":5}`: `{"command":"curl -H \"Authorization: [redacted]\" https://x.example && make test","timeout":5}`,
		`{"command":"curl -H 'Cookie: sid=abc1' https://x.example","timeout":5}`:                               `{"command":"curl -H 'Cookie: [redacted]=[redacted]' https://x.example","timeout":5}`,
		`{"command":"echo 'password: abc' && ls -la","timeout":5}`:                                             `{"command":"echo 'password: [redacted]' && ls -la","timeout":5}`,
		`{"command":"echo password: 'abc","timeout":5,"z":"more"}`:                                             `{"command":"echo password: '[redacted]","timeout":5,"z":"more"}`,
		`curl -d '{"note":"password: abc1","b":1}' https://x.example`:                                          `curl -d '{"note":"password: [redacted]","b":1}' https://x.example`,
		"`[\"env\", \"API_KEY=abc1\", \"vim\"]`":                                                               "`[\"env\", \"API_KEY=[redacted]\", \"vim\"]`",
		`curl -d '{"note":"password: abc1\"def2","b":1}' https://x.example`:                                    `curl -d '{"note":"password: [redacted]","b":1}' https://x.example`,
		`{"command":"PGPASSWORD=abc1 psql -h db -c 'select 1' && make test"}`:                                  `{"command":"PGPASSWORD=[redacted] psql -h db -c 'select 1' && make test"}`,
		`{"msg":"token=abc123 accepted for user sam","b":1}`:                                                   `{"msg":"token=[redacted] accepted for user sam","b":1}`,
		`{"text":"DB_PASS:\nabc1\nNext","b":1}`:                                                                `{"text":"DB_PASS:\n[redacted]\nNext","b":1}`,
		`bash -c "PGPASSWORD=abc1 psql -h db"`:                                                                 `bash -c "PGPASSWORD=[redacted] psql -h db"`,
		`docker run -e "PASSWORD=abc 1x" soup`:                                                                 `docker run -e "PASSWORD=[redacted]" soup`,
		"curl https://x.example -u \"sam:abc1\ndef2\"":                                                         "curl https://x.example -u \"sam:[redacted]\n[redacted]\"",
		"curl https://x.example && docker run -u 1000:1000 soup":                                               "curl https://x.example && docker run -u 1000:1000 soup",
		`{"password": {"type": "string", "default": "abc1"}}`:                                                  `{"password": {[redacted]}}`,
		"login:\n```\nbuild42 --token abcdef\n```\n":                                                           "login:\n```\nbuild42 --token [redacted]\n```\n",
		"login:\n```\nbuild42 --password='a b'\n```\n":                                                         "login:\n```\nbuild42 --password='[redacted]'\n```\n",
		"password:\r\nswordfish\r\nx":                                                                          "password:\r\n[redacted]\r\nx",
	} {
		if got := Redact(text); got != want {
			t.Errorf("%q becomes\n%q, not\n%q", text, got, want)
		}
	}
}

// What reads like a secret and isn't one stays, as records and the search of
// old sessions are of little use without it.
func TestRedactKeepsTheRest(t *testing.T) {
	for _, text := range []string{
		"The password reset page works. Next: the photos.", "Token use: none unasked.", "Branch login-page at 6339924a, see internal/server/finishup.go:42.",
		"- Folder: /Users/sam/recipe-app", "https://example.com/soup?page=2",
		"Pushed a1b2c3d4e5f6a7b8c9d0a1b2c3d4e5f6a7b8c9d0.", "The token is expired.", "the password is checked before the reset", "The API key is missing, so it stops.",
		"the secret is that nobody reads it", "the token is 4096 characters long", "The password is not saved", "the password is *not* saved",
		"| Password | string | what they sign in with |", "| Password | Required |", "| Name | Token |\n| --- | --- |", "echo token | grep x",
		"--- PASS: TestSoup (0.01s)", "PASS: 12", "PWD=/Users/sam/soup", "OLDPWD=/tmp", "primary_key: id", "key: 1B1", `DB_PASS="$X" run`,
		"ssh://git@example.com/a.git", "https://example.com/@sam", "npm_config_cache=/tmp/x", "sk-loading-spinner", "a task-2026-12-24-notes",
		"--ask-pass site.yml", "docker run -u 1000:1000 soup", "mysql -h db --port 3306", "Use PKCE: no client secret",
		`if token == "" { return }`, `password = "", nil`, "TestDirectKeysPass: a direct key works", "what could be a password in the wrong box, is nowhere",
		"| Token | Purpose |", "| Max token | 4096 |", "| cost per token | 0.003 |", "| API key | https://example.com/keys |", "  | grep token | sort",
		"| Password | Notes |\n| --- | --- |\n| what they type | at least 12 |", "Stop if the token is absent.", "If the password is present, go on", "The token is JSON.",
		"the token is per-user", "- First-pass: read the diff", "renderPass := begin()", "CACHE_KEY: v2-linux", "private key: ~/.ssh/id_ed25519",
		"https://git@example.com/a/b.git", "apiKeys: []", "sk-admin-dashboard", "my_sk_test_helper", "use-xapp-mode", "password: [redacted] and the rest",
		`curl -H "X-Auth: Bearer <token>" https://example.com`, "inout pair <token> <name>", "const x: Promise<Token> = get()",
		"| Secret | Used by |\n| --- | --- |\n| `DEPLOY_TOKEN` | the deploy job |", "The token is $DEPLOY_TOKEN.", "the token is `DEPLOY_TOKEN`",
		"| Token | Value |\n| --- | --- |\n| --space-2 | 8px |\n| color_bg | white |", "| Token | expires in 24h |", "token (optional): string", "first_pass: true", "--first-pass x", "Keys start sk-" + "ant-api03-.", "pypi-publish-to-the-test-index",
		"inout ack --plugin <name> [--token <token>] (--went | --back) <id>", `{"usage": {"input_tokens": 9}}`, "tokens: 128000", "for _, l := range rows[r.Y+1 : r.Y+r.H-1] {", "float64(d) / float64(time.Millisecond)",
		`pin := pinOf("p1", "a1")`, `box{name: "over", pass: map[string]bool{"ctrl+shift+g": true}}`, "DB_PASS= && run", "login: fixed in build42", "auth: see internal/server/auth.go:42", "pass: 12 of 14", "credentials: <yours>",
		"BYPASS=1", "All tests pass: 42 of 42.", "Set the password to the one from the vault.", "Use the vault for the password.", "## Password\n\nIt's kept in the vault.",
		"token: number", "Password: required", "password: <yours>", "password: {{password}}", `{"token": null, "secret": true}`, "auth: none", "PASS=$(cat key)", "--token-file x.txt", "sort --key=2", "key=value",
		`{"msg":"reset password now","id":"Ab12cd","b":1}`, `{"msg":"set the password to use","id":"Ab12cd","b":1}`, `{"msg":"the password is wrong","id":"Ab12cd","b":1}`,
		"Users are identified by their email.", "Sign in with password or key", "with password reset turned on",
		"--- PASS: ExampleFoo2 (0.00s)", "    --- PASS: FuzzFoo/seed#0 (0.00s)", "PASS: build42 done", `{"key": "ctrl+k1"}`, "SO_PEERCRED = 0x1022",
		`[{"name":"API_TOKEN","value":""},{"name":"PORT","value":"80"}]`, `<input type="password" name="password" value="">`,
		"use sha256 for the token", "use build42 as the token source", "PR1234 is the password reset change", "token bucket4j limits",
		"if token == \"\":\n    stop()\nx = \"\"", `<input name="password" value=""/>`,

		`{"password": {"type": "string", "minLength": 8}, "b": 1}`, `bash -c "echo hello"`,
		"auth: oauth2", "auth=oauth2", `{"auth": "oauth2"}`, "--auth oauth2", "sort key=value1", "run --token-file x1y2z3",
		"Copy this:\n```\nDB_USER=sam\nDB_PASSWORD=\n```\n\nThen start it.\n", "Copy this:\n```\nDB_PASSWORD=\n```\n\n" + strings.Repeat("Then start it.\n", 400) + "```\nmake test\n```\n",
		"- ```sh\n  DB_PASSWORD=\n  ```\n\n  Then start it.\n", "- Example:\n  ````md\n  ```\n  DB_PASSWORD=\n  ```\n\n  Then start it.\n  ````\n", "- Steps:\n\n  ```sh\n  make test\n  ```\n\n  Then start it.\n", "- Copy this:\n  ```\n  DB_PASSWORD=\n  ```\n\n  Then start it.\n",
		"Steps:\n```\n\n" + strings.Repeat("make test\n", 600) + "```\n", "Login:\n```\n\n" + strings.Repeat("make test\n", 600) + "```\n", "DB_PASS:\n```\n$HOME\n```\n",
		"token => token.id", "password -> hash", "the password field, then the token field", "a password can have an & or a ; in it", "mkdir -p Soup/Photos", "docker run -u 1000 -p 8080:80 soup", "ssh -p 2222 sam@db",
	} {
		if got := Redact(text); got != text {
			t.Errorf("%q becomes %q", text, got)
		}
	}
}

// A quoted sample's closing ``` can go, but not what's written under it.
func TestRedactKeepsWhatsUnderASample(t *testing.T) {
	for _, text := range []string{
		"> Copy this:\n> ```\n> DB_PASSWORD=\n> ```\n>\n> Then start it.\n",
		"> ````md\n> ```\n> DB_PASSWORD=\n> ```\n> Then start it.\n> ````\n",
	} {
		if got := Redact(text); !strings.Contains(got, "\n> Then start it.\n") {
			t.Errorf("%q becomes %q", text, got)
		}
	}
}

// Wherever a long one is cut to look at its start, all of it goes.
func TestRedactTakesALongOneWhole(t *testing.T) {
	for _, size := range []int{900, 3900, 5000, 9000} {
		for off := 0; off < 24; off += cutStep {
			pad := strings.Repeat("p", off)
			for name, text := range map[string]string{
				"yaml":  "password: |\n  " + pad + "\n" + strings.Repeat("  a zebra7\n\n", size/12) + "next: 1",
				"fence": "password:\n```\n" + pad + "x\n" + strings.Repeat("a zebra7\n", size/9) + "```\n",
				// What it starts with says nothing of the rest.
				"fence, an empty line first": "password:\n```\n\n" + pad + "x\n" + strings.Repeat("a zebra7\n", size/9) + "```\n",
				"fence, more empty lines":    "password:\r\n```\r\n\r\n \r\n" + pad + "x\r\n" + strings.Repeat("a zebra7\r\n", size/10) + "```\r\n",
				"fence, a variable first":    "DB_PASS:\n```\n$HOME\n" + pad + "x\n" + strings.Repeat("a zebra7\n", size/9) + "```\n",
				"fence, in a list":           "- password:\n  ```\n\n  " + pad + "x\n" + strings.Repeat("  a zebra7\n", size/11) + "  ```\n",
				"fence, in a quote":          "> password:\n> ```\n> " + pad + "x\n" + strings.Repeat("> a zebra7\n", size/11) + "> ```\n",
				"one line":                   "password=" + pad + strings.Repeat("zebra7.", size/7),
			} {
				if got := Redact(text); strings.Contains(got, "zebra7") {
					t.Fatalf("%s of %d, %d further on: %d left", name, size, off, strings.Count(got, "zebra7"))
				}
			}
		}
	}
}

// What doesn't show changes nothing about what's a secret, all of the text or its start.
func TestRedactSeesPastWhatIsHidden(t *testing.T) {
	const key = "swordfish77lantern"
	for _, at := range []string{"pass\u200cword: " + key, "password\u200b: " + key, "password: sword\u200cfish77lantern",
		"password: sword\x1b[1mfish77lantern"} {
		for _, got := range []string{Redact(at), RedactStart(at+strings.Repeat("\nzebra maple", 2000), 100)} {
			seen := unseen.Out(got)
			if strings.Contains(seen, "lantern") || strings.Contains(seen, "fish77") || !strings.Contains(seen, redacted) {
				t.Errorf("%+q left %.80q", at, got)
			}
		}
	}
	// Hidden only as it's written, and its words are further on too.
	line, _, _ := strings.Cut(Redact("x\u200bpwd: correct horse\npassword: zebra7\nhe is correct\nthe horse ran\n"), "\n")
	if strings.Contains(line, "correct") || strings.Contains(line, "horse") {
		t.Errorf("one whose words are further on left %+q", line)
	}
	// Only its own line changes, though its words are common ones.
	if got, want := Redact("\u200bnotes\npassword: the red kettle\nthe tests pass\nthe build is done\n"), "\nthe tests pass\nthe build is done\n"; !strings.HasSuffix(got, want) || strings.Contains(got, "kettle") {
		t.Errorf("a password of common words left %+q", got)
	}
	// Each way of looking hides another copy of one.
	if got := Redact("x\u200bghp_abc1\npass\u200bword: xghp_abc1\n"); strings.Contains(unseen.Out(got), "ghp_abc1") {
		t.Errorf("a key that's there twice left %+q", got)
	}
	// A code that lost its start with a password shows words that weren't seen, and what
	// was put in place of one key makes a word that's further on too.
	for text, gone := range map[string]string{
		"x\u200bpwd: horse\ntoken=zebra7\x1b]0;z horse\n":                                "horse",
		"ghp_zebra1-x\u200bghp_maple2\npa\u200bssword: ghp_zebra1-xghp_maple2\n":         "maple2",
		"ghp_zebra1-x\u200bghp_maple2 pa\u200bssword: ghp_zebra1-xghp_maple2\n":          "maple2",
		"Authorization: x\u2028y\npa\u200bssword: horse\ntoken=zebra7\x1b]0;z \u2028w\n": "horse",
		"pa\u200bssword: horse\ntoken=\x1b]0;zebra7 horse\n":                             "horse",
		"password: https://example.com/maple\n\x011\x02":                                 "maple",
		// Only one of the two finds the private key, so their lines aren't the same ones.
		"-----BEG\u200bIN PRIVATE KEY-----\nzebra\nmaple\n-----END PRIVATE KEY-----\nx\u200bpwd: horse\n": "horse",
	} {
		if got := Redact(text); strings.Contains(unseen.Out(got), gone) {
			t.Errorf("%+q left %+q", text, got)
		}
	}
	// A private key becomes one line, and what's round it stays where both ways agree.
	pem := "-----BEGIN PRIVATE KEY-----\nzebra\nmaple\n-----END PRIVATE KEY-----"
	if got := Redact("\u200bnotes\n" + pem + "\nthe end\n"); strings.Contains(got, "zebra") || !strings.HasSuffix(got, "\nthe end\n") {
		t.Errorf("a private key left %+q", got)
	}
	for _, s := range []string{"\x011\x02 https://example.com/a", "https://example.com/\x011\x02 \x012\x02", "https://example.com/\x019\x02"} {
		if got := Redact(s); got != s {
			t.Errorf("%+q, which has a link's place in it, became %+q", s, got)
		}
	}
	if s := "a\u200bb"; Redact(s) != s {
		t.Error("a text with no secret in it changed")
	}
	// Whatever goes from a text goes from it with something hidden put anywhere in
	// it, and so does what goes from that as it's written.
	all, random := tries(t, 2000)
	text := maker(random)
	for i := range all {
		plain := strings.ReplaceAll(text(), "\x01", "")
		if i%4 == 0 {
			plain = []string{"password:\n```\n", "- password:\n  ```\n  ", "> password:\n> ```\n> "}[random.IntN(3)] + "x\nQWa1 lantern\n```\n" + plain
		}
		runes := []rune(plain)
		at := random.IntN(len(runes) + 1)
		hidden := string(runes[:at]) + []string{"\u200b", "\u200c", "\u2060", "\x1b[1m", "\x1b]0;", "\u00a0", "\u2028", "\r", "\xff"}[random.IntN(9)] + string(runes[at:])
		got, less := unseen.Seen(Redact(hidden)), []string{unseen.Seen(redactAsIs(hidden))}
		if unseen.Seen(hidden) == plain { // it isn't where one belongs, or a space
			less = append(less, Redact(plain))
		}
		for _, half := range []string{"QWa1", "QWb2", "QWc3", "lantern", "maple"} {
			for _, less := range less {
				if strings.Contains(unseen.Seen(hidden), half) && !strings.Contains(less, half) && strings.Contains(got, half) {
					t.Fatalf("%+q\nleaves %q\nnot    %q", hidden, got, less)
				}
				// And from its own line, though it's on others.
				was, now, then := strings.Split(unseen.Seen(hidden), "\n"), strings.Split(got, "\n"), strings.Split(less, "\n")
				for i := range was {
					if len(now) == len(was) && len(then) == len(was) && strings.Contains(was[i], half) && !strings.Contains(then[i], half) && strings.Contains(now[i], half) {
						t.Fatalf("%+q\nline %d leaves %q\nnot    %q", hidden, i+1, now[i], then[i])
					}
				}
			}
		}
	}
}
