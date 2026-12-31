package app

import (
	"os"
	"strings"
	"testing"
)

// decisionsOn goes by the names the bundled plugin gives itself.
func TestDecisionsOnKnowsTheBundledPlugin(t *testing.T) {
	data, err := os.ReadFile("../builtin/decisions/inout-plugin.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{decisionsPlugin, decisionsCommand} {
		if !strings.Contains(string(data), `id = "`+id+`"`) {
			t.Errorf("the plugin has nothing called %s", id)
		}
	}
}
