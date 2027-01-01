package update

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// ProbeLimit is how long each of the new build's checks may take. A release
// that fails one isn't tried again, and a file macOS has never run can be slow
// to start, so it's long. Nobody waits for it.
var ProbeLimit = 20 * time.Second

// command runs in its own process group, and a cancelled context kills the
// whole group, so nothing it started is left.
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
