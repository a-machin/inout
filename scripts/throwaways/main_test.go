package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/testprocs"
)

func made(t *testing.T) string {
	t.Helper()
	dir, err := makeFolder("/bin/sleep")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestOnlyAThrowawaysFolderIsTaken(t *testing.T) {
	dir := made(t)
	if got, err := checked(dir); err != nil || got != dir {
		t.Fatalf("its own folder: %q, %v", got, err)
	}
	home, _ := os.UserHomeDir()
	copied := t.TempDir() // a mark copied somewhere else isn't that folder's
	if err := os.WriteFile(filepath.Join(copied, mark), []byte(dir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", " ", "/", ".", "..", "/tmp", "/private/tmp", home, dir + "/b", filepath.Base(dir), t.TempDir(), copied, dir + "gone"} {
		if got, err := checked(bad); err == nil {
			t.Errorf("%q was taken, as %s", bad, got)
		}
	}
}

func TestTheEnvironmentIsTheThrowawaysAlone(t *testing.T) {
	was := []string{"HOME=/home/bob", "PATH=/usr/bin", "INOUT_SOCKET=/real/inout.sock", "INOUT_TAB_ID=t1", "INOUT_STATE_DIR=/real",
		"INOUT_ANYTHING=1", "CLAUDE_CODE_PLUGIN_DIRS=/real", "CLAUDECODE=1", "FLOATTERM_TAB_ID=3", "SECRET_TOKEN=x", "USER=bob", "TERM=xterm-kitty"}
	for real, home := range map[bool]string{false: "/tmp/t/h", true: "/home/bob"} {
		got := environ("/tmp/t", was, real)
		want := []string{"HOME=" + home, "INOUT_STATE_DIR=/tmp/t/s", "INOUT_CONFIG_DIR=/tmp/t/c", "INOUT_DECISIONS_DIR=/tmp/t/d",
			"PATH=/tmp/t/b:/usr/bin", "USER=bob", "TERM=xterm-kitty"}
		for _, kv := range want {
			if !slices.Contains(got, kv) {
				t.Errorf("home %v: no %s in %q", real, kv, got)
			}
		}
		for _, kv := range got {
			for _, not := range []string{"INOUT_SOCKET", "INOUT_TAB_ID", "INOUT_ANYTHING", "CLAUDE", "FLOATTERM_", "SECRET_"} {
				if strings.HasPrefix(kv, not) {
					t.Errorf("home %v: it has %s", real, kv)
				}
			}
		}
	}
}

// TestStopEndsOnlyItsOwn: one program runs from the throwaway, and one only has
// its folder in its arguments, as an agent's own shell does.
func TestStopEndsOnlyItsOwn(t *testing.T) {
	dir := made(t)
	start := func(name string, args ...string) *exec.Cmd {
		c := exec.Command(name, args...)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Process.Kill() })
		return c
	}
	its := start(filepath.Join(dir, "b", "inout"), "60")
	other := start("sh", "-c", "sleep 60; : "+dir+"/b/inout")
	ended := make(chan struct{})
	go func() { its.Wait(); close(ended) }()
	var said strings.Builder
	if err := stop(&said, dir); err != nil {
		t.Fatalf("%v\n%s", err, said.String())
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("its program still runs")
	}
	if !slices.ContainsFunc(testprocs.List(), func(p testprocs.Proc) bool { return p.PID == other.Process.Pid }) {
		t.Fatal("it stopped a program that only names the folder")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("stop took the folder away too")
	}
}
