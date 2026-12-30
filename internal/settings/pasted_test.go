package settings_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/settings"
	_ "github.com/AaronMachin/inout/internal/setupfile" // knows what looks like a password
)

// A password pasted where a name goes isn't in what's said of the file,
// however the name is written.
func TestAPastedPasswordIsntSaid(t *testing.T) {
	const pasted = "ghp_0123456789abcdefghijABCDEFGHIJ012345"
	for _, text := range []string{
		`{"` + pasted + `": 1}`, `{"keys.` + pasted + `": "ctrl+n"}`, `{"keyPopup.` + pasted + `": 1}`, `{"keyPopup": {"` + pasted + `": 1}}`,
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := settings.Load(path)
		if err != nil || len(s.Problems) != 1 {
			t.Fatalf("%s: %+v, %v", text, s.Problems, err)
		}
		if said := s.Problems[0].Text; strings.Contains(said, pasted[:12]) {
			t.Errorf("%s: it says %q", text, said)
		}
	}
	if err := settings.ForProject(pasted); err == nil || strings.Contains(err.Error(), pasted[:12]) {
		t.Errorf("for a project it says %v", err)
	}
}
