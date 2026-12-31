package shellmarks

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestParse(t *testing.T) {
	for mark, want := range map[string]Run{
		"133;C;inout=1700000000000;npm test":            {Words: "npm test", Started: 1700000000000},
		"133;C;inout=1700000000000;":                    {Started: 1700000000000},
		"133;C;inout=1700000000000;true ; echo ; false": {Words: "true ; echo ; false", Started: 1700000000000},
		"133;D;0;inout=1700000000000;4200":              {Started: 1700000000000, Ended: true, Took: 4200},
		"133;D;130;inout=1700000000000;7":               {Started: 1700000000000, Ended: true, Exit: 130, Took: 7},
		"133;D;1;inout=1700000000000;-5":                {Started: 1700000000000, Ended: true, Exit: 1}, // the clock was put back
		"133;D;;inout=0":                                {},
	} {
		if got, ok := Parse([]byte(mark)); !ok || got != want {
			t.Errorf("%q is %+v, %v, want %+v", mark, got, ok, want)
		}
	}
	for _, mark := range []string{
		"", "133", "133;A", "133;B", "133;C", "133;C;", "133;C;cmdline=npm;x", "133;C;cmdline_url=npm%20test",
		"133;D", "133;D;0", "133;D;1;aid=42", "133;D;1;aid=42;5", "133;D;0;inout=170", "133;D;x;inout=170;5",
		"133;D;0;inout=170;x", "133;C;inout=x;npm", "133;C;inout=-1;npm", "7501;C;inout=170;npm",
	} {
		if got, ok := Parse([]byte(mark)); ok {
			t.Errorf("%q, which isn't InOut's, is %+v", mark, got)
		}
	}
}

func TestTheEndKeepsTheStartsWords(t *testing.T) {
	start, end := Run{Words: "npm test", Started: 5}, Run{Started: 5, Ended: true, Exit: 1, Took: 9}
	if got, want := start.Then(end), (Run{Words: "npm test", Started: 5, Ended: true, Exit: 1, Took: 9}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	other := Run{Started: 6, Ended: true}
	if got := start.Then(other); got != other {
		t.Errorf("another command's end took its words: %+v", got)
	}
	if got := start.Then(Run{}); got != (Run{}) {
		t.Errorf("exec left %+v", got)
	}
}

// zshRuns runs lines in an interactive zsh started as InOut starts one, with
// rc as its .zshrc, and gives the commands it marked and what it printed.
func zshRuns(t *testing.T, env []string, rc string, lines ...string) (runs []Run, out string) {
	t.Helper()
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("no zsh here")
	}
	home, hook := t.TempDir(), t.TempDir()
	for path, text := range map[string]string{
		filepath.Join(home, ".zshrc"):  rc,
		filepath.Join(home, ".zshenv"): "FROM_ZSHENV=yes\n",
		filepath.Join(hook, ".zshenv"): string(Zshenv),
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(zsh, "-l")
	cmd.Dir = home
	cmd.Env = append([]string{"HOME=" + home, "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "TERM=xterm-256color", "ZDOTDIR=" + hook}, env...)
	tty, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	stuck := time.AfterFunc(30*time.Second, func() { cmd.Process.Kill() })
	defer stuck.Stop()
	if _, err := io.WriteString(tty, strings.Join(append(lines, "exit"), "\r")+"\r"); err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(tty) // it ends in an error on Linux
	cmd.Wait()
	out = string(b)
	var last Run
	for _, part := range strings.Split(out, "\x1b]")[1:] {
		mark, _, _ := strings.Cut(part, "\x07")
		if r, ok := Parse([]byte(mark)); ok {
			if last = last.Then(r); r.Ended || r == (Run{}) {
				runs = append(runs, last)
			}
		}
	}
	return runs, out
}

func TestZshMarksItsCommands(t *testing.T) {
	runs, out := zshRuns(t, nil, "alias again='true x' leave='exec true'\nOWN=yes\n",
		"echo env=$FROM_ZSHENV rc=$OWN dir=${ZDOTDIR-none} was=${INOUT_ZDOTDIR-none}",
		"", // a bare Enter is no command
		"(exit 7)", "false", "echo code=$?", "again", "TOKEN='a hunter2 b' N=1 true x",
		"cd /tmp && true y", "hunter2", "A=(true hunter)", "true a b c d", "leave")
	if want := "env=yes rc=yes dir=none was=none"; !strings.Contains(out, want) {
		t.Errorf("the shell's own files: no %q in\n%s", want, out)
	}
	if !strings.Contains(out, "code=1") {
		t.Errorf("$? was lost:\n%s", out)
	}
	type is struct {
		words string
		exit  int
	}
	want := []is{{"echo env=$FROM_ZSHENV rc=$OWN dir=${ZDOTDIR-none}", 0}, {"", 7}, {"false", 1}, {"echo code=$?", 0}, {"again", 0},
		{"true x", 0}, {"true y", 0}, {"", 127}, {"", 0}, {"true a b c", 0}, {"", 0}}
	if len(runs) != len(want) {
		t.Fatalf("%d commands, want %d: %+v", len(runs), len(want), runs)
	}
	for i, r := range runs {
		if (is{r.Words, r.Exit}) != want[i] {
			t.Errorf("command %d is %+v, want %+v", i, r, want[i])
		}
	}
	if last := runs[len(runs)-1]; last != (Run{}) {
		t.Errorf("exec left %+v", last)
	}
}

// A shell's own hooks still run and still see the exit code, and its own
// ZDOTDIR is where the rest of its files are read from.
func TestZshKeepsItsOwnSetup(t *testing.T) {
	runs, out := zshRuns(t, nil, "mine() { print code-$? }\nprecmd_functions+=(mine)\nsetopt ksharrays nounset noclobber noglob errreturn\n", "false")
	if len(runs) != 1 || runs[0].Exit != 1 || !strings.Contains(out, "code-1") {
		t.Errorf("%+v from\n%s", runs, out)
	}
	own := t.TempDir()
	if err := os.WriteFile(filepath.Join(own, ".zshrc"), []byte("print own-rc $ZDOTDIR\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runs, out = zshRuns(t, []string{Was + "=" + own}, "print wrong-rc\n", "true")
	if len(runs) != 1 || !strings.Contains(out, "own-rc "+own) || strings.Contains(out, "wrong-rc") {
		t.Errorf("%+v from\n%s", runs, out)
	}
	if runs, _ := zshRuns(t, nil, "precmd_functions=()\n", "true"); len(runs) != 0 {
		t.Errorf("a shell that clears its hooks marked %+v", runs)
	}
	// Cleared later, what follows isn't marked as started: nothing would end it.
	if _, out := zshRuns(t, nil, "", "precmd_functions=()", "true"); strings.Count(out, "\x1b]133;C;") != 1 {
		t.Errorf("starts are marked with nothing to mark the ends:\n%s", out)
	}
}

// The shell says that it marks its commands before there's one, and only if it
// does.
func TestZshSaysThatItMarks(t *testing.T) {
	for rc, want := range map[string]int{"": 1, "precmd_functions=()\n": 0} {
		_, out := zshRuns(t, nil, rc, "true", "true")
		said, first := 0, -1
		for i, part := range strings.Split(out, "\x1b]")[1:] {
			mark, _, _ := strings.Cut(part, "\x07")
			if Marks([]byte(mark)) {
				said++
			} else if _, ok := Parse([]byte(mark)); ok && first < 0 {
				first = i
				if said != want {
					t.Errorf("with %q it hadn't said so by its first command", rc)
				}
			}
		}
		if said != want {
			t.Errorf("with %q it said so %d times, want %d", rc, said, want)
		}
	}
	if _, ok := Parse([]byte("133;D;;inout=marks")); ok {
		t.Error("it's taken for a command")
	}
}
