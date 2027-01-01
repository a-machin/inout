package setupfile

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

func TestWithoutSecretsTakesOutOnlyTheSecret(t *testing.T) {
	for _, c := range []struct{ name, text, secret, want string }{
		{"an option", "Run it with --access-key hunter22 --port 80", "hunter22", "Run it with --access-key [redacted] --port 80"},
		{"a variable", "PGPASS=hunter22 psql", "hunter22", ""},
		{"a passphrase", "passphrase: correct horse battery", "correct horse battery", "passphrase: [redacted]"},
		{"a sentence", "The password is hunter22.", "hunter22", ""},
		{"an address", "postgres://sam:hunter22@db.example.com/x", "hunter22", ""},
		{"a key by its start", "it is s" + "k-live-abc12345678", "abc12345678", ""},
	} {
		got, lines := WithoutSecrets("First\n" + c.text + "\nLast")
		if strings.Contains(got, c.secret) || !strings.HasPrefix(got, "First\n") || !strings.HasSuffix(got, "\nLast") {
			t.Errorf("%s: got %q", c.name, got)
		}
		if c.want != "" && got != "First\n"+c.want+"\nLast" {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if !slices.Equal(lines, []int{2}) {
			t.Errorf("%s: lines %v, want [2]", c.name, lines)
		}
	}
}

func TestWithoutSecretsLeavesPlainWordsAlone(t *testing.T) {
	for _, text := range []string{
		"", "Nothing here\n\nat all\n",
		"Give it --key <name> and --auth $API_KEY",
		"The env_key=NAME setting is the name of a variable",
		"The token use line, and the keys after the prefix",
		"https://example.com/a?b=c and git@example.com:sam/bike-routes.git",
	} {
		if got, lines := WithoutSecrets(text); got != text || len(lines) != 0 {
			t.Errorf("%q became %q, lines %v", text, got, lines)
		}
	}
}

func TestWithoutSecretsCountsLinesPastAKeyOfSeveralLines(t *testing.T) {
	key := "-----BEGIN PRIVATE" + " KEY-----\nabc\ndef\n-----END PRIVATE" + " KEY-----"
	got, lines := WithoutSecrets("one\n" + key + "\nsix\n--token hunter22\n")
	if strings.Contains(got, "abc") || strings.Contains(got, "hunter22") || !strings.Contains(got, "\nsix\n") {
		t.Errorf("got %q", got)
	}
	if !slices.Equal(lines, []int{2, 7}) {
		t.Errorf("lines %v, want [2 7]", lines)
	}
}

func TestWithoutSecretsTakesOutWhatIsNamed(t *testing.T) {
	for text, want := range map[string]string{
		"passphrase:\ncorrect horse battery\nEnd":   "passphrase:\n[redacted]\nEnd",
		"credentials: hunter22":                     "credentials: [redacted]",
		"- **Credentials:** sam hunter22":           "- **Credentials:** [redacted]",
		`{"db_credential": "hunter22", "port": 80}`: `{"db_credential": [redacted], "port": 80}`,
		"{\"credentials\": {\n  \"user\": \"sam\",\n  \"value\": \"hunter22\"\n},\n\"port\": 80}": "{\"credentials\": [redacted]\n,\n\"port\": 80}",
		"run --access-key '{hunter22'":   "run --access-key '[redacted]'",
		`run --access-key "hunter22 and`: `run --access-key "[redacted]`,
		// Nothing in these says it's a password but the name.
		"credentials: swordfish":                                                        "credentials: [redacted]",
		"- **Credentials:** sam swordfish":                                              "- **Credentials:** [redacted]",
		"db_credential: sam swordfish":                                                  "db_credential: [redacted]",
		"private_key: correct horse battery":                                            "private_key: [redacted]",
		"passphrase: correct horse. battery staple":                                     "passphrase: [redacted]",
		`{"passphrase2": "swordfish"}`:                                                  `{"passphrase2": [redacted]}`,
		`{"passphrase for prod": "swordfish"}`:                                          `{"passphrase for prod": [redacted]}`,
		`run --credentials '{"user": "sam", "pass": "swordfish"}' --now`:                "run --credentials '[redacted]' --now",
		"passphrase:\n```\nswordfish\n```\nEnd":                                         "passphrase:\n[redacted]\nEnd",
		"credentials: ```\nswordfish\n```\nEnd":                                         "credentials: [redacted]\nEnd",
		"db_credential: hunter22, swordfish":                                            "db_credential: [redacted]",
		"- credentials: |\n    token: [\n      swordfish\n    ]\n    maple\n  port: 80": "- credentials: [redacted]\n  port: 80",
		`{"password": "{hunter22", "port": 80}`:                                         `{"password": "[redacted]", "port": 80}`,
		"AUTH=\"{\n  \"user\": \"sam\",\n  \"pass\": \"swordfish\"\n}\"\nEnd":           "AUTH=\"[redacted]\n\"\nEnd",
		"AUTH='{\n  \"note\": \"sam's\",\n  \"pass\": \"swordfish\"\n}'\nEnd":           "AUTH='[redacted]\n'\nEnd",
		"passphrase: |-\n    /swordfish maple\n    maple\nEnd":                          "passphrase: [redacted]\nEnd",
		"credentials: |2\n      swordfish\n  maple\nEnd":                                "credentials: [redacted]\nEnd",
		`"credentials": hunter22, swordfish`:                                            `"credentials": [redacted]`,
		"credentials: ```swordfish```\nNext line\nEnd":                                  "credentials: [redacted]\nNext line\nEnd",
		"credentials: \"sam\nswordfish\"\nEnd":                                          "credentials: [redacted]\nEnd",
		"**Passphrase:**\ncorrect horse battery\nEnd":                                   "**Passphrase:**\n[redacted]\nEnd",
		"**Passphrase:** correct horse battery":                                         "**Passphrase:** [redacted]",
		"**Passphrase**: |-\n  /swordfish maple\n  swordfish\nEnd":                      "**Passphrase**: [redacted]\nEnd",
		"passphrase = correct horse battery":                                            "passphrase = [redacted]",
		"db_credential = \"swordfish\"":                                                 "db_credential = [redacted]",
		"credentials:\u00a0swordfish":                                                   "credentials:\u00a0[redacted]",
		"password: [v2] swordfish":                                                      "password: [redacted]",
		`"passphrase": "sam" "swordfish"`:                                               `"passphrase": [redacted]`,
		"**Passphrase:** {\n  \"user\": \"sam\",\n  \"word\": \"swordfish\"\n}\nEnd":    "**Passphrase:** [redacted]\nEnd",
		"passphrase: [v2] correct horse battery":                                        "passphrase: [redacted]",
		"credentials: [see below\nOne\nTwo\n":                                           "credentials: [redacted] (and 2 more lines, up to an empty one)\n",
		"- passphrase: ```\n  correct horse\n  battery staple\n  ```\nEnd":              "- passphrase: [redacted]\nEnd",
		"passphrase: \"correct horse\n\nbattery staple\"\nEnd":                          "passphrase: [redacted]\nEnd",
		"passphrase: \"\"\"\ncorrect horse battery\n\"\"\"\nEnd":                        "passphrase: [redacted]\nEnd",
		"passphrase: `correct horse\nbattery staple`\nEnd":                              "passphrase: [redacted]\nEnd",
		"AUTH='{swordfish' run":                                                         "AUTH='[redacted]' run",
		"a:\n  credentials: |\n    sam\n\n    swordfish\n  port: 80":                    "a:\n  credentials: [redacted]\n  port: 80",
		"private_key: {hunter22":                                                        "private_key: [redacted]",
		"credentials: 4411, hunter22":                                                   "credentials: [redacted]",
		`Credentials: "sam" "hunter22"`:                                                 "Credentials: [redacted]",
		`credentials: null, "hunter22"`:                                                 "credentials: [redacted]",
		"secret: [{password: {value: swordfish}}]":                                      "secret: [redacted]",
		"secret: [password=swordfish]":                                                  "secret: [redacted]",
		"secret: {token [swordfish}":                                                    "secret: [redacted]",
		"Token: [see below\r\nOne\r\n\r\nTwo":                                           "Token: [redacted] (and 1 more line, up to an empty one)\n\r\nTwo",
		"Token: [see below\nOne\n \t\nTwo":                                              "Token: [redacted] (and 1 more line, up to an empty one)\n \t\nTwo",
		"Token: [see below\nOne\nTwo\n":                                                 "Token: [redacted] (and 2 more lines, up to an empty one)\n",
	} {
		got, lines := WithoutSecrets(text)
		if got != want || len(lines) != 1 {
			t.Errorf("%q\n became %q\n    not %q, lines %v", text, got, want, lines)
		}
		if again, _ := WithoutSecrets(got); again != got {
			t.Errorf("%q became %q the second time", got, again)
		}
	}
	for _, text := range []string{"credentials: <yours>", `{"credentials": {}, "my_credential": null, "passphrase": ""}`, "credentials:\n- none", "--key $(cat key) --auth {{auth}} --pass [name]", "| user | credentials: |\n|---|---|", "**Passphrase:**", "**Passphrase:**\n"} {
		if got, lines := WithoutSecrets(text); got != text || len(lines) > 0 {
			t.Errorf("%q became %q, lines %v", text, got, lines)
		}
	}
}

// What inout config save wouldn't save has to go from here too.
func TestWithoutSecretsFindsWhatSavingASetupDoes(t *testing.T) {
	n := 0
	for _, name := range []string{"password", "passwd", "pass", "passphrase", "passwords", "password_list", "secret_values", "token", "secret", "secrets", "credential", "credentials", "db_credential", "private_key", "privateKey", "private-key", "api_key", "access-key", "auth", "my_pat", "db_pwd"} {
		for _, shape := range []string{"%s: %s", "%s:\n%s", "%s=%s", "%s = %s", "--%s %s", "--%s=%s", `"%s": %s`, `{"a": 1, "%s": %s, "b": 2}`, "{\n  \"%s\":\n  %s\n}"} {
			for _, value := range []string{"hunter22", `"hunter22"`, "'hunter22'", "'{hunter22'", "{hunter22", `"hunter22`, "-hunter22", "[hunter22", `["x", "hunter22"]`, `{"x": "hunter22"}`, `"x hunter22"`, "['x', 'hunter22']", "[x, hunter22]", "[12, 44, hunter22]", "${X:-hunter22}", "{\n  \"x\": \"hunter22\",\n}", "{\n  // one\n  \"x\": \"hunter22\"\n",
				// One with no number in it is known only by its name.
				"swordfish", `"sam swordfish"`, `'{"x": "swordfish"}'`,
				// One with a sign in it goes whole.
				"hunter22&swordfish9", "hunter22;swordfish9", "hunter22,swordfish9", "hunter22'swordfish9", "hunter22\"swordfish9", `"hunter22&swordfish9"`, `"hunter22;swordfish9"`, `"hunter22,swordfish9"`, `"hunter22'swordfish9"`, `"hunter22\"swordfish9"`, "'hunter22&swordfish9'", "'hunter22;swordfish9'", "'hunter22,swordfish9'", "'hunter22\"swordfish9'"} {
				text := fmt.Sprintf(shape, name, value)
				saved := secretLine(text) == 0 && !secretArg(text) && !tellingKey().MatchString(text)
				var v any
				if json.Unmarshal([]byte(text), &v) == nil {
					saved = saved && !LooksSecret("", json.RawMessage(text))
				}
				if saved {
					continue
				}
				n++
				if got, _ := WithoutSecrets(text); strings.Contains(got, "hunter22") || strings.Contains(got, "swordfish") {
					t.Errorf("%q became %q", text, got)
				}
			}
		}
	}
	if n < 500 {
		t.Errorf("only %d of them are secrets to it", n)
	}
}

func TestWithoutSecretsCountsLinesPastSecretsAndKeys(t *testing.T) {
	key := "-----BEGIN PRIVATE" + " KEY-----\nabc\ndef\n-----END PRIVATE" + " KEY-----"
	text := "--token hunter22\n--token hunter23\n" + key + "\n--token hunter24\nplain\n" + key + "\n--token hunter25"
	if got, lines := WithoutSecrets(text); !slices.Equal(lines, []int{1, 2, 3, 7, 9, 13}) || strings.Contains(got, "hunter") {
		t.Errorf("lines %v in %q", lines, got)
	}
}

func TestWithoutSecretsTakesAllLinesOfOneInQuotes(t *testing.T) {
	key := "-----BEGIN PRIVATE" + " KEY-----\nswordfish\nmaple\n-----END PRIVATE" + " KEY-----"
	for _, text := range []string{"private_key: \"swordfish\nmaple\"\nEnd", "private_key: \"" + key + "\"\nEnd", "private_key: new one " + key + "\nEnd",
		"credentials: |\n    " + strings.ReplaceAll(key, "\n", "\n    ") + "\n    swordfish\nEnd",
		"credentials: \"" + key + "\nswordfish\"\nEnd",
		"AUTH=\"{\n  \"user\": \"sam\",\n  \"pass\": \"swordfish\"\n}\n\"\nEnd",
		"-----BEGIN PRIVATE" + " KEY-----\ntoken: [\n12\n]\n- One\nEnd"} {
		if got, _ := WithoutSecrets(text); strings.Contains(got, "swordfish") || strings.Contains(got, "maple") || strings.Contains(got, "\x00") || !strings.HasSuffix(got, "\nEnd") {
			t.Errorf("%q became %q", text, got)
		}
	}
}

// The shared check takes out what's hidden, and lines that went leave no gap.
func TestWithoutSecretsInLinesBelowTheName(t *testing.T) {
	for text, want := range map[string]string{
		"staging:\n  credentials_file: none\ncredentials: |\n  sam\n  swordfish\nEnd": "staging:\n  credentials_file: none\ncredentials: [redacted]\nEnd",
		"Passphrase:\n- correct horse battery\nEnd":                                   "Passphrase:\n[redacted] [redacted]\nEnd",
	} {
		if got, _ := WithoutSecrets(text); got != want {
			t.Errorf("%q became %q", text, got)
		}
	}
}

func TestWithoutSecretsBesideWhatIsHidden(t *testing.T) {
	for text, want := range map[string]string{
		"passphrase: \"correct horse\nbattery staple\"\npassword: hunter22\nEnd": "passphrase: [redacted]\npassword: [redacted]\nEnd",
		"One\u200b two\npassword: hunter22\nEnd":                                 "One two\npassword: [redacted]\nEnd",
	} {
		lines := []int{2}
		if strings.HasPrefix(text, "pass") {
			lines = []int{1, 3}
		}
		if got, at := WithoutSecrets(text); got != want || !slices.Equal(at, lines) {
			t.Errorf("%q became %q, lines %v", text, got, at)
		}
	}
	if got, at := WithoutSecrets("One\u200b two"); got != "One\u200b two" || len(at) > 0 {
		t.Errorf("it became %q, lines %v", got, at)
	}
}

func TestWithoutSecretsKeepsWhatIsAfterOne(t *testing.T) {
	for text, want := range map[string]string{
		`{"private_key": [12, 44, 201], "port": 80}`:     `{"private_key": [redacted], "port": 80}`,
		`{"credentials_ttl": 3600, "port": 80}`:          `{"credentials_ttl": [redacted], "port": 80}`,
		`passwords: ["hunter22"] and more words`:         `passwords: [redacted] and more words`,
		"credentials: hunter22\r\nnext\r\n":              "credentials: [redacted]\r\nnext\r\n",
		"passwords:\n  {\n  'a': 'hunter22',\n  }\nnext": "passwords:\n  [redacted]\nnext",
		"passwords: [\n  hunter22\n\nThe next paragraph": "passwords: [redacted] (and 1 more line, up to an empty one)\n\nThe next paragraph",
		"| `psql postgres://sam:hunter22@db/x` | runs |": "| `psql postgres://sam:[redacted]@db/x` | runs |",
		"AUTH=${AUTH:-hunter22} run":                     "AUTH=[redacted]} run",
	} {
		if got, lines := WithoutSecrets(text); got != want || len(lines) != 1 {
			t.Errorf("%q\n became %q\n    not %q, lines %v", text, got, want, lines)
		}
	}
}

func TestWithoutSecretsIsQuickOnOddText(t *testing.T) {
	for name, text := range map[string]string{
		"names in names":     strings.Repeat(`{"password":`, 80000),
		"many on a line":     strings.Repeat(`"credential": "x", `, 10000),
		"many of nothing":    strings.Repeat(`"credential": null, `, 10000),
		"brackets on a line": strings.Repeat("password: [v], ", 15000),
		"strings on a line":  strings.Repeat(`"passphrase": "x", `, 10000),
		"brackets in quotes": strings.Repeat("pass='['\n", 25000),
		"brackets":           strings.Repeat("[{", 500000),
		"names and brackets": strings.Repeat("a=[", 300000),
		"one bracket closed": strings.Repeat("pass=[", 170000) + "]",
		"none closed":        strings.Repeat("pass=[x\n\n", 25000),
		"deep in names":      strings.Repeat("{\"pass\":\n\n", 70000),
	} {
		at := time.Now()
		WithoutSecrets(text)
		if took := time.Since(at); took > 10*time.Second {
			// A busy computer slows the shared check as much, and that isn't this one's.
			at = time.Now()
			record.Redact(text)
			if shared := time.Since(at); took > 10*shared {
				t.Errorf("%s: %v, and the shared check alone %v", name, took, shared)
			}
		}
	}
}
