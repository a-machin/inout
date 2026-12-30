package record

import (
	"strings"
	"testing"
	"time"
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
		{"a secret after names that aren't", "key=key=password=hunter2 next", "key=key=password=[redacted] next"},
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
	const size = 128 << 10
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
	} {
		t.Run(name, func(t *testing.T) {
			text := strings.Repeat(piece, size/len(piece)) + ".a.a"
			start := time.Now()
			Redact(text)
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("%d KB took %s", len(text)>>10, took.Round(time.Millisecond))
			}
		})
	}
}

// Every one of these is made up, and zebra7 is the part that mustn't be left.
// The first 21 are finish-up-and-stop's.
func TestRedactLeavesNoSecret(t *testing.T) {
	long := strings.Repeat("zebra7Q", 6)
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
	} {
		if got := Redact("Before.\n" + text); strings.Contains(got, "zebra7") || !strings.HasPrefix(got, "Before.\n") {
			t.Errorf("%q leaves %q", text, got)
		}
	}
	for _, text := range []string{"key " + strings.Repeat("0a1b", 10), "The password is swordfish.", "the token is *swordfish*"} {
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
	} {
		if got := Redact(text); got != text {
			t.Errorf("%q becomes %q", text, got)
		}
	}
}
