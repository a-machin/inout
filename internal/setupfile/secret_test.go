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
