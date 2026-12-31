package paths

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

// refusal is what f panicked with, "" when it didn't.
func refusal(f func() string) (said string) {
	defer func() {
		if r := recover(); r != nil {
			said = fmt.Sprint(r)
		}
	}()
	f()
	return ""
}

func TestATestIsRefusedTheRealFolders(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range []struct {
		name string
		real string
		give func() string
	}{
		{"INOUT_STATE_DIR", filepath.Join(me.HomeDir, ".local", "share", "inout"), StateDir},
		{"INOUT_CONFIG_DIR", filepath.Join(me.HomeDir, ".config", "inout"), ConfigDir},
	} {
		t.Setenv("HOME", me.HomeDir)
		t.Setenv(one.name, "")
		if said := refusal(one.give); !strings.Contains(said, one.name) || !strings.Contains(said, "t.TempDir()") {
			t.Errorf("with no %s it said %q", one.name, said)
		}
		for _, d := range []string{one.real, one.real + "/", filepath.Join(one.real, "more")} {
			t.Setenv(one.name, d)
			if refusal(one.give) == "" {
				t.Errorf("%s=%s was let through", one.name, d)
			}
		}
		dir := t.TempDir()
		t.Setenv(one.name, dir)
		if got := one.give(); got != dir {
			t.Errorf("set to %s, it gave %s", dir, got)
		}
		t.Setenv(one.name, "")
		t.Setenv("HOME", dir)
		if got := one.give(); !strings.HasPrefix(got, dir) {
			t.Errorf("with a home of its own it gave %s", got)
		}
	}
}

// A link to the real folder is the real folder.
func TestALinkToTheRealFolderIsRefused(t *testing.T) {
	real, link := t.TempDir(), filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if !within(link, real) || !within(filepath.Join(real, "in"), real) || within(real+"-other", real) || within(filepath.Dir(real), real) {
		t.Error("the wrong folders are taken as the real one")
	}
}
