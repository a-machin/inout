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

// What's in an agent or role file is shown without what may be a password, and
// in doubt without more than that.
func TestAFileIsSaidWithoutPasswords(t *testing.T) {
	const kind = "Be kind."
	for _, tc := range []struct{ path, text, has string }{
		{"agents/x.json", `{"command": ["x", "--token", "Madeup7"],}`, "can't be read as JSON"},
		{"agents/x.json", "\ufeff" + `{"command": ["x", "--token", "Madeup7"]}`, NotSaid},
		{"agents/x.json", `<U+FEFF>{"command": ["x", "--token", "Madeup7"]}`, NotSaid},
		{"agents/x.json", "{\"command\": [\"x\", \"--token\",\n\"Madeup7\"]}", NotSaid},
		{"agents/x.json", `{"env": {"DB_PASS": "Madeup7"}}`, NotSaid},
		{"agents/x.json", `{"command": ["made-up-agent", "--quiet"]}`, "--quiet"},
		{"roles/x.md", "Be kind.\nAPI key: Madeup7\nRun the tests.", "Run the tests."},
		{"roles/x.md", "Be kind.\nDB_PASS: Madeup7", kind},
		{"roles/x.md", "pwd: Madeup7\nBe kind.", kind},
		{"roles/x.md", "**Token**: Madeup7\nBe kind.", kind},
		{"roles/x.md", "Use the password Madeup7 for it.\nBe kind.", kind},
		{"roles/x.md", "apiKey=Madeup7\nBe kind.", kind},
		{"roles/x.md", "client_secret is `Madeup7`\nBe kind.", kind},
		{"roles/x.md", "The password:\n\n```text\nMadeup7\n```\n\nBe kind.", NotSaid},
		{"roles/x.md", "Run it until the tests pass, then use the keyboard.", "until the tests pass, then use the keyboard."},
	} {
		got := FileSaid(tc.path, tc.text)
		if strings.Contains(got, "Madeup7") {
			t.Errorf("%q says it: %q", tc.text, got)
		}
		if !strings.Contains(got, tc.has) {
			t.Errorf("%q has lost %q: %q", tc.text, tc.has, got)
		}
	}
}
