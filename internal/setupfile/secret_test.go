package setupfile

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWhatLooksLikeAPassword(t *testing.T) {
	for text, want := range map[string]bool{
		"env NOTES_TOKEN=Madeup-1 vi": true, "tool --token Madeup-1": true, "tool --token=Madeup-1": true, "API_KEY=Madeup-1": true,
		"https://bob:Madeup-1@host": true, "redis://:Madeup-1@host": true, "Authorization: Bearer Madeup-12": true,
		"tool --passphrase Madeup-1": true, "GPG_PASSPHRASE=Madeup-1": true, "passphrase: Madeup-1": true, "DB_PWD=Madeup-1": true, "GITHUB_PAT=Madeup-1": true,
		"code --wait": false, "PWD=/src zsh": false, "https://host:8080/a@b": false, "opus": false, "Water the garden.": false, "ctrl+k": false,
	} {
		raw, _ := json.Marshal(text)
		if got := LooksSecret("", raw); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

// A file that can't be read is looked through too, as far as it goes.
func TestABrokenFileIsLookedThroughAndLeft(t *testing.T) {
	for _, text := range []string{`{"command": ["--token", Madeup-1]}`, `[[[x`, `[{"a": [1, ,]}`, `["a" "b"]`, `[tru`, `{"a": [`} {
		allOf(json.NewDecoder(strings.NewReader(text)))
	}
}

// An agent or role file that comes back is shown only when nothing in it says
// there may be a password, however it's laid out.
func TestAFileIsSaidWithoutPasswords(t *testing.T) {
	const s = "Madeup7xyz"
	for path, texts := range map[string][]string{
		"roles/x.md": {
			"password: " + s, "The password is " + s, "The password is\n" + s, "Password:\n\n" + s, "## Password\n" + s, "## Password\n\n" + s,
			"- **Token**:\n  - " + s, "| user | password |\n|---|---|\n| sam | " + s + " |", "log in as sam / " + s, "login: sam " + s,
			"export DB_PASS=" + s, "run mysql -u root --pass " + s, "https://sam:" + s + "@db.example/x", "the pin is " + s, "Authorization: Bearer " + s,
			"use " + s + " as the password", "Passwords:\nsam a\nbo " + s, "Password:\n```\nsam\n\n" + s + "\n```", "dbPassword=" + s, "tokenValue: " + s,
			"API key for staging:\n" + s, "pwd: " + s, "client_secret is `" + s + "`", "MY_AUTH " + s, "sign-in: " + s,
		},
		"agents/x.json": {
			`{"command": ["x", "--token", "` + s + `"],}`, "\ufeff" + `{"command": ["x", "--token", "` + s + `"]}`, `<U+FEFF>{"command": ["x", "--token", "` + s + `"]}`,
			"{\"command\": [\"x\", \"--pass\",\n\"" + s + "\"]}", `{"env": {"DB_PASS": "` + s + `"}}`, `{"env": {"apiKeyProd": "` + s + `"}}`,
			`{"args": ["-p` + s + `"]}`, `{"env": {"AUTH": "` + s + `"}}`, `{"env": {"pass\u0077ord": "` + s + `"}}`, `{"args": ["https://sam:` + s + `@db.example"]}`, "{token " + s,
		},
	} {
		for _, text := range texts {
			if got := FileSaid(path, text); !strings.HasPrefix(got, "not shown") || strings.Contains(got, s) {
				t.Errorf("%q is said: %q", text, got)
			}
		}
	}
	for path, text := range map[string]string{
		"roles/x.md":    "Run it until the tests pass, then use the keyboard. Ask the author.",
		"agents/x.json": `{"name": "Codex", "command": ["codex", "--fast"]}`,
	} {
		if got := FileSaid(path, text); got != text {
			t.Errorf("%q is said as %q", text, got)
		}
	}
}

// The file at that path now is the loaded setup's, not the one coming back.
func TestAFileNotShownSaysWhenToReadIt(t *testing.T) {
	got := FileSaid("roles/critic.md", "The password is made-up.")
	if !strings.Contains(got, "once it's back") {
		t.Errorf("it says %q", got)
	}
}

// What's hidden is taken out along with a secret, and isn't one.
func TestTheLineOfASecretIsItsOwn(t *testing.T) {
	for text, want := range map[string]int{
		"# note\u200b\npassword: maple77":       2,
		"# note\u200b\npass\u200bword: maple77": 2,
		"a\u2028b\npassword: maple77\nc":        2,
		"password: maple77\n# note\u200b":       1,
		"# note\u200b":                          0,
	} {
		if got := secretLine(text); got != want {
			t.Errorf("%+q is on line %d, want %d", text, got, want)
		}
	}
}
