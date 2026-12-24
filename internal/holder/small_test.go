package holder

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/testprocs"
)

// installHolding is installInout for an inout with the small holder in it,
// which is put in state as a server that has tried it would.
func installHolding(t *testing.T, path, version, state string) {
	t.Helper()
	bin := filepath.Join(testRun.Dir, "inout-"+version)
	if err := testprocs.BuildInoutHolding(bin, version); err != nil {
		t.Fatal(err)
	}
	builds[version] = bin
	installInout(t, path, version)
	b, err := os.ReadFile(bin + "-hold")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	small := filepath.Join(state, "bin", "inout-hold-"+hex.EncodeToString(sum[:8]))
	if err := os.MkdirAll(filepath.Dir(small), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(small, b, 0o700); err != nil {
		t.Fatal(err)
	}
}

// runs is the program process pid is, as ps names it.
func runs(t *testing.T, pid int) string {
	t.Helper()
	out, err := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		t.Fatal(err)
	}
	program, _, _ := strings.Cut(filepath.Base(strings.Fields(string(out))[0]), " ")
	return program
}

// A tab goes from a build whose holder is inout itself to one with a small
// holder, on to a newer one, and back to the first, and its program, its
// output and its keys carry on throughout.
func TestATabGoesBetweenHoldersOfEitherKind(t *testing.T) {
	dir := shortDir(t)
	bin, state := filepath.Join(dir, "inout"), filepath.Join(dir, "s")
	installInout(t, bin, "plain1")
	h := startRealHolder(t, bin, state, "h1", "sh", "-c", `stty raw -echo; echo "from[$INOUT_HOLDER_FROM]"; exec cat`)
	c := dialRetry(t, h.socket)
	readUntil(t, c, "from[]")
	program := c.Hello().PID
	if got := runs(t, h.pid); got != "inout" {
		t.Fatalf("it's held by %s", got)
	}
	for _, next := range []struct {
		version string
		small   bool
	}{{"small1", true}, {"small2", true}, {"plain1", false}, {"small2", true}} {
		if next.small {
			installHolding(t, bin, next.version, state)
		} else {
			installInout(t, bin, next.version)
		}
		if err := c.Send(Reexec, nil); err != nil {
			t.Fatal(err)
		}
		closedWithout(t, c, ReexecFailed)
		c = dialRetry(t, h.socket)
		if c.Hello().Build != next.version {
			t.Fatalf("it's build %s, not %s", c.Hello().Build, next.version)
		}
		if c.Hello().PID != program {
			t.Fatalf("%s: program %d, was %d", next.version, c.Hello().PID, program)
		}
		if got := strings.HasPrefix(runs(t, h.pid), "inout-hold-"); got != next.small {
			t.Fatalf("%s: it's held by %s", next.version, runs(t, h.pid))
		}
		readUntil(t, c, "from[]") // what it had printed before
		if err := c.Send(Input, []byte("typed at "+next.version)); err != nil {
			t.Fatal(err)
		}
		readUntil(t, c, "typed at "+next.version)
	}
}

// A tab opened by an inout with a small holder is held by it, and what the
// program is given is the same as from inout itself.
func TestInoutHoldBecomesTheSmallOne(t *testing.T) {
	dir := shortDir(t)
	bin, state := filepath.Join(dir, "inout"), filepath.Join(dir, "s")
	installHolding(t, bin, "small1", state)
	h := startRealHolder(t, bin, state, "h2", "sh", "-c", `echo "from[$INOUT_HOLDER_FROM] tab[$INOUT_TAB_ID]"; exec cat`)
	readUntil(t, dialRetry(t, h.socket), "from[] tab[h2]")
	if got := runs(t, h.pid); !strings.HasPrefix(got, "inout-hold-") {
		t.Fatalf("it's held by %s", got)
	}
}

// Each server that connects is sent a copy of the output, which isn't kept.
func TestACopyOfTheOutputIsHandedBack(t *testing.T) {
	freed := make(chan bool, 10)
	was := freeMemory
	freeMemory = func() { freed <- true }
	t.Cleanup(func() { freeMemory = was })
	// It prints once asked, so the first to connect is sent no copy.
	r := start(t, "", "sh", "-c", "read x; head -c 1000000 /dev/zero | tr '\\0' x; echo done; exec cat")
	c := dial(t, r.opts.Socket)
	c.Send(Input, []byte("go\r"))
	readUntil(t, c, "done")
	dial(t, r.opts.Socket)
	waitFor(t, func() bool { return len(freed) == 1 }, "the copy to be handed back")

	quiet := start(t, "", "sh", "-c", "echo done; exec cat")
	readUntil(t, dial(t, quiet.opts.Socket), "done")
	dial(t, quiet.opts.Socket)
	if len(freed) != 1 {
		t.Fatal("a little output had memory handed back for it")
	}
}
