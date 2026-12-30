package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// FetchLimit is how long a fetch may take. A variable so tests can shorten it.
var FetchLimit = 60 * time.Second

// ProbeLimit is how long each of the new build's checks may take. A release
// that fails one isn't tried again, and a file macOS has never run can be slow
// to start, so it's long. Nobody waits for it.
var ProbeLimit = 20 * time.Second

// command runs in its own process group, and a cancelled context kills the
// whole group, so a stuck ssh under git goes too.
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = nil // /dev/null
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = time.Second
	return cmd
}

func gitOut(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := command(ctx, "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s in %s: %v %s", strings.Join(args, " "), dir, err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// Fetch gets origin's tags into the clone at dir. It never stops to ask for
// a password: prompts are off and SSH runs in batch mode.
func Fetch(ctx context.Context, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, FetchLimit)
	defer cancel()
	cmd := command(ctx, "git", "-C", dir, "fetch", "--tags", "--force", "--quiet", "origin")
	cmd.Env = fetchEnv(ctx, dir)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("fetching into %s took longer than %v, so it was stopped", dir, FetchLimit)
	}
	if err != nil {
		return fmt.Errorf("couldn't fetch into %s: %v %s", dir, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Tags lists the clone's tags.
func Tags(ctx context.Context, dir string) ([]string, error) {
	out, err := gitOut(ctx, dir, "tag", "--list")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

// buildToolsMissing is the exit status scripts/build uses when go or git
// can't be found.
const buildToolsMissing = 127

// Build checks out tag in the clone at dir and runs its scripts/build, with
// the build's output going to log. It returns the built binary.
//
// A clone whose tracked files have been changed is refused before anything
// is checked out: git would carry the changes into the build, which would
// then be a "-dirty" build rather than the release.
func Build(ctx context.Context, dir, tag string, log io.Writer) (string, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return "", errors.New("git isn't installed, so the update can't be built")
	}
	dirty := func() bool {
		out, err := gitOut(ctx, dir, "status", "--porcelain", "--untracked-files=no")
		return err == nil && strings.TrimSpace(out) != ""
	}
	localChanges := fmt.Errorf("the clone at %s has local changes, so %s wasn't checked out", dir, tag)
	if dirty() {
		return "", localChanges
	}
	if _, err := gitOut(ctx, dir, "checkout", "--quiet", "--detach", tag); err != nil {
		if dirty() {
			return "", localChanges
		}
		return "", err
	}
	cmd := command(ctx, filepath.Join(dir, "scripts", "build"))
	cmd.Dir = dir
	cmd.Stdout = log
	cmd.Stderr = log
	if err := cmd.Run(); err != nil {
		// scripts/build exits 127 when go or git can't be found: the machine
		// can't build, which isn't the release's fault.
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == buildToolsMissing {
			return "", fmt.Errorf("%s wasn't built: go or git isn't installed here (see the build output)", tag)
		}
		return "", &badBuild{fmt.Errorf("%s didn't build: %v", tag, err)}
	}
	return filepath.Join(dir, "bin", "inout"), nil
}

// Probe checks a new build before it's installed: `version` prints exactly
// tag, and `hold --can-resume` succeeds, so it can take over running tabs.
func Probe(ctx context.Context, bin, tag string) error {
	run := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, ProbeLimit)
		defer cancel()
		out, err := command(ctx, bin, args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	out, err := run("version")
	if err != nil {
		return &badBuild{fmt.Errorf("the new build of %s didn't say its version: %v %s", tag, err, out)}
	}
	if out != tag {
		return &badBuild{fmt.Errorf("the new build says it's %q, not %s", out, tag)}
	}
	if out, err := run("hold", "--can-resume"); err != nil {
		return &badBuild{fmt.Errorf("the new build of %s can't take over running tabs: %v %s", tag, err, out)}
	}
	return nil
}

// fetchEnv is the environment for a fetch: no terminal prompt, SSH in batch
// mode, and the askpass helpers set but empty, so git doesn't fall back to
// core.askPass or SSH_ASKPASS and pop up a password dialog. If the clone at
// dir has its own core.sshCommand (say, to pick a deploy key), that is kept,
// with BatchMode added.
func fetchEnv(ctx context.Context, dir string) []string {
	ssh := "ssh"
	if out, err := command(ctx, "git", "-C", dir, "config", "core.sshCommand").Output(); err == nil {
		if own := strings.TrimSpace(string(out)); own != "" {
			ssh = own
		}
	}
	return append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_SSH_COMMAND="+ssh+" -o BatchMode=yes",
		"GIT_ASKPASS=",
		"SSH_ASKPASS=",
	)
}
