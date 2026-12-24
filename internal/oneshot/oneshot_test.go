package oneshot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/spend"
)

// A program that can't be started is said by the setting that names it, and
// its name, which could be a password in the wrong box, is nowhere.
func TestAProgramsNameIsNeverSaid(t *testing.T) {
	const key = "made-up-key-4821"
	dir := t.TempDir()
	shut := filepath.Join(dir, key)
	if err := os.WriteFile(shut, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	odd := filepath.Join(dir, key+"-odd")
	if err := os.WriteFile(odd, []byte("not a program"), 0o700); err != nil {
		t.Fatal(err)
	}
	p, err := spend.New(spend.High).Asked(context.Background(), spend.Records)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Done()
	for _, c := range []struct{ program, cwd, want string }{
		{key, dir, "there's no such program"},
		{"/" + key + "/claude", dir, "there's no such program"},
		{shut, dir, "it isn't allowed to run"},
		{odd, dir, "couldn't be started"},
		{odd, filepath.Join(dir, "gone"), "the folder it was to work in isn't there"},
	} {
		_, err := Run(Ask{Permit: p, Claude: c.program, From: NotesSetting, Cwd: c.cwd, Timeout: 5 * time.Second})
		if err == nil || strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), c.want) ||
			!strings.HasPrefix(err.Error(), `The program in the notes plugin's "claude" setting couldn't be started: `) {
			t.Errorf("%s in %s: %v", c.program, c.cwd, err)
		}
	}
}
