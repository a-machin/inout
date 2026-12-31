package proc

import (
	"os/exec"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestWaitsForLine(t *testing.T) {
	for script, want := range map[string]bool{
		"exec cat":                   true,
		"stty -echo; exec cat":       true, // a password
		"stty raw -echo; exec cat":   false,
		"stty -icanon min 1; cat; :": false, // for a program under it
	} {
		cmd := exec.Command("sh", "-c", script)
		tty, err := pty.Start(cmd)
		if err != nil {
			t.Fatal(err)
		}
		waits, ok := false, false
		for range 500 {
			if waits, ok = WaitsForLine(cmd.Process.Pid); ok && waits == want {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !ok || waits != want {
			t.Errorf("%s: %v, %v, want %v", script, waits, ok, want)
		}
		tty.Close()
		cmd.Process.Kill()
		cmd.Wait()
	}
	if _, ok := WaitsForLine(-1); ok {
		t.Error("pid -1 gives an answer")
	}
}
