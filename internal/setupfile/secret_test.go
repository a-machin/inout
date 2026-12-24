package setupfile

import (
	"encoding/json"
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
