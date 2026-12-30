package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// gitEnv makes git ignore the machine's own config and gives it an author, so
// the tests behave the same everywhere.
func gitEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	t.Setenv("HOME", t.TempDir())
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// fakeBuild is the remote's scripts/build. It writes bin/inout as a shell
// script that prints the version git describes for `version` and exits with
// resume for `hold --can-resume`.
func fakeBuild(resume int) string {
	return `#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
v=$(git describe --always --dirty)
mkdir -p bin
cat > bin/inout <<EOF
#!/bin/sh
case "\$1" in
version) echo $v ;;
hold) exit ` + string(rune('0'+resume)) + ` ;;
*) exit 2 ;;
esac
EOF
chmod +x bin/inout
echo "built $v"
`
}

// remote is a fake InOut repository standing in for origin.
type remote struct {
	t   *testing.T
	dir string
	n   int
}

func newRemote(t *testing.T) *remote {
	t.Helper()
	gitEnv(t)
	r := &remote{t: t, dir: filepath.Join(t.TempDir(), "remote")}
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, r.dir, "init", "--quiet", "-b", "main")
	return r
}

// release commits a change with the given build script and makes an annotated
// tag for it, as make release does.
func (r *remote) release(tag string, resume int) {
	r.t.Helper()
	r.releaseWith(tag, fakeBuild(resume))
}

// releaseWith is release with a scripts/build of the test's own.
func (r *remote) releaseWith(tag, build string) {
	t := r.t
	t.Helper()
	r.n++
	files := map[string]string{
		"scripts/build": build,
		".gitignore":    "bin/\n",
		"README":        "release " + tag + "\n",
	}
	for name, body := range files {
		p := filepath.Join(r.dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	git(t, r.dir, "add", "-A")
	git(t, r.dir, "commit", "--quiet", "-m", "release "+tag)
	git(t, r.dir, "tag", "-a", tag, "-m", tag)
}

// clone makes InOut's own clone of the remote in <stateDir>/source.
func (r *remote) clone(stateDir string) string {
	r.t.Helper()
	src := filepath.Join(stateDir, "source")
	out, err := exec.Command("git", "clone", "--quiet", r.dir, src).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git clone: %v\n%s", err, out)
	}
	return src
}

func TestEligible(t *testing.T) {
	gitEnv(t)
	state := t.TempDir()
	source := filepath.Join(state, "source")
	if err := os.MkdirAll(filepath.Join(source, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	exe := filepath.Join(home, ".local", "bin", "inout")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "inout")
	if err := os.WriteFile(elsewhere, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		goos   string
		ver    string
		source string
		exe    string
		ok     bool
		why    string
	}{
		{"release from the clone", "darwin", "v0.1.0", source, exe, true, ""},
		{"not a release", "darwin", "v0.1.0-3-gabc123", source, exe, false, "not a release"},
		{"built elsewhere", "darwin", "v0.1.0", "/Users/a/inout", exe, false, "/Users/a/inout"},
		{"running elsewhere", "darwin", "v0.1.0", source, elsewhere, false, elsewhere},
		{"linux release from the clone", "linux", "v0.1.0", source, exe, true, ""},
		{"linux not a release", "linux", "v0.1.0-3-gabc123", source, exe, false, "not a release"},
		{"linux running elsewhere", "linux", "v0.1.0", source, elsewhere, false, elsewhere},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ok, why := Eligible(c.goos, c.ver, c.source, state, c.exe, home)
			if ok != c.ok {
				t.Fatalf("Eligible = %v (%q), want %v", ok, why, c.ok)
			}
			if !strings.Contains(why, c.why) {
				t.Fatalf("why = %q, want it to mention %q", why, c.why)
			}
			if ok && why != "" {
				t.Fatalf("why = %q for an eligible build, want empty", why)
			}
		})
	}
}

func TestEligibleStateDirThroughLink(t *testing.T) {
	gitEnv(t)
	real := t.TempDir()
	if err := os.MkdirAll(filepath.Join(real, "state", "source", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	exe := filepath.Join(home, ".local", "bin", "inout")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	// The build recorded the resolved path, the state folder is given through the link.
	ok, why := Eligible("darwin", "v0.1.0", filepath.Join(resolved, "state", "source"), filepath.Join(link, "state"), exe, home)
	if !ok {
		t.Fatalf("Eligible = false, %q", why)
	}
	// And the other way round.
	ok, why = Eligible("darwin", "v0.1.0", filepath.Join(link, "state", "source"), filepath.Join(resolved, "state"), exe, home)
	if !ok {
		t.Fatalf("Eligible = false, %q", why)
	}
}

func TestEligibleNoGitFolder(t *testing.T) {
	state := t.TempDir()
	source := filepath.Join(state, "source")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	exe := filepath.Join(home, ".local", "bin", "inout")
	ok, why := Eligible("darwin", "v0.1.0", source, state, exe, home)
	if ok || !strings.Contains(why, "isn't a git checkout") {
		t.Fatalf("Eligible = %v, %q", ok, why)
	}
}

func TestNewest(t *testing.T) {
	if got := Newest([]string{"v0.9.0", "v0.10.0", "v1.0.0-rc1", "nightly"}); got != "v0.10.0" {
		t.Errorf("Newest = %q, want v0.10.0", got)
	}
	if got := Newest(nil); got != "" {
		t.Errorf("Newest(nil) = %q, want empty", got)
	}
	if !Newer("v0.10.0", "v0.9.0") {
		t.Error("v0.10.0 should be newer than v0.9.0")
	}
	if Newer("v0.1.0", "v0.1.0") {
		t.Error("v0.1.0 shouldn't be newer than itself")
	}
	if !Newer("v0.1.0", "e34c3b8") {
		t.Error("a release should be newer than a non-release")
	}
	if Newer("e34c3b8", "v0.1.0") {
		t.Error("a non-release shouldn't be newer than anything")
	}
}

func TestFetchNeverPrompts(t *testing.T) {
	r := newRemote(t)
	r.release("v0.1.0", 0)
	src := r.clone(t.TempDir())
	git(t, src, "remote", "set-url", "origin", "ssh://git@127.0.0.1:1/x.git")

	defer func(d time.Duration) { FetchLimit = d }(FetchLimit)
	FetchLimit = 5 * time.Second
	start := time.Now()
	err := Fetch(context.Background(), src)
	if err == nil {
		t.Fatal("Fetch from an unreachable origin should fail")
	}
	if d := time.Since(start); d > 6*time.Second {
		t.Fatalf("Fetch took %v", d)
	}
}

// setup is a remote at v0.1.0, InOut's clone of it, and an installed v0.1.0
// at <home>/.local/bin/inout.
type setup struct {
	r                    *remote
	src, dest, statePath string
	log                  *bytes.Buffer
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	r := newRemote(t)
	r.release("v0.1.0", 0)
	state := t.TempDir()
	s := &setup{r: r, src: r.clone(state), statePath: filepath.Join(state, "update.json"), log: &bytes.Buffer{}}
	s.dest = filepath.Join(t.TempDir(), ".local", "bin", "inout")
	if err := os.MkdirAll(filepath.Dir(s.dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.dest, []byte("#!/bin/sh\necho v0.1.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *setup) run(force bool) (Result, error) {
	return Run(context.Background(), Options{Dir: s.src, Dest: s.dest, Version: "v0.1.0", StatePath: s.statePath, Log: s.log, Force: force})
}

func output(t *testing.T, bin string, args ...string) string {
	t.Helper()
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		t.Fatalf("%s %v: %v", bin, args, err)
	}
	return strings.TrimSpace(string(out))
}

func TestRunInstallsNewerTag(t *testing.T) {
	s := newSetup(t)
	s.r.release("v0.2.0", 0)

	res, err := s.run(false)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, s.log)
	}
	if res.From != "v0.1.0" || res.To != "v0.2.0" || !res.Installed {
		t.Fatalf("Result = %+v", res)
	}
	if got := LoadState(s.statePath).Announce; got != "v0.2.0" {
		t.Errorf("announce = %q, want the release just installed", got)
	}
	if got := output(t, s.dest, "version"); got != "v0.2.0" {
		t.Fatalf("installed build says %q", got)
	}
	if got := output(t, s.dest+".old", "version"); got != "v0.1.0" {
		t.Fatalf("inout.old says %q", got)
	}
	raw, err := os.ReadFile(s.statePath)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if _, failed := fields["failed"]; fields["newest"] != "v0.2.0" || failed {
		t.Fatalf("state file = %s", raw)
	}
	if st := LoadState(s.statePath); st.LastCheck.IsZero() {
		t.Fatal("lastCheck wasn't recorded")
	}
}

func TestRunUpToDate(t *testing.T) {
	s := newSetup(t)
	res, err := s.run(false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Note != "up to date" || res.Installed {
		t.Fatalf("Result = %+v", res)
	}
	if _, err := os.Stat(s.dest + ".old"); !os.IsNotExist(err) {
		t.Fatal("nothing should have been installed")
	}
	if s.log.Len() != 0 {
		t.Fatalf("nothing should have been built:\n%s", s.log)
	}
}

func TestRunDirtyClone(t *testing.T) {
	s := newSetup(t)
	s.r.release("v0.2.0", 0)
	before, _ := os.ReadFile(s.dest)
	if err := os.WriteFile(filepath.Join(s.src, "README"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := s.run(false)
	if err == nil || !strings.Contains(err.Error(), "local changes") {
		t.Fatalf("Run error = %v, want one about local changes", err)
	}
	after, _ := os.ReadFile(s.dest)
	if !bytes.Equal(before, after) {
		t.Fatal("the installed build changed")
	}
	if st := LoadState(s.statePath); st.Failed != "" {
		t.Fatalf("a dirty clone isn't the release's fault, but failed = %q", st.Failed)
	}
}

func TestRunRemembersFailedTag(t *testing.T) {
	s := newSetup(t)
	s.r.release("v0.2.0", 1)

	res, err := s.run(false)
	if err == nil {
		t.Fatal("Run should fail when the new build can't resume a holder")
	}
	if !res.Failed || res.To != "v0.2.0" {
		t.Fatalf("Result = %+v, want v0.2.0 failed", res)
	}
	st := LoadState(s.statePath)
	if st.Failed != "v0.2.0" || st.FailedErr == "" {
		t.Fatalf("state = %+v", st)
	}
	if got := output(t, s.dest, "version"); got != "v0.1.0" {
		t.Fatalf("a failed build was installed: %q", got)
	}

	s.log.Reset()
	res, err = s.run(false)
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if res.Installed || res.Failed || res.Note == "" {
		t.Fatalf("Result = %+v", res)
	}
	if s.log.Len() != 0 {
		t.Fatalf("the failed tag was built again:\n%s", s.log)
	}

	if _, err := s.run(true); err == nil {
		t.Fatal("forced Run should fail again")
	}
	if s.log.Len() == 0 {
		t.Fatal("Force should build the failed tag again")
	}
}

func TestRunMissingToolsIsNotTheReleasesFault(t *testing.T) {
	s := newSetup(t)
	s.r.releaseWith("v0.2.0", "#!/bin/sh\necho 'no go here'\nexit 127\n")

	res, err := s.run(false)
	if err == nil || !strings.Contains(err.Error(), "go or git isn't installed") {
		t.Fatalf("Run error = %v", err)
	}
	if res.Failed {
		t.Fatal("a machine without go isn't the release's fault, but Result says it failed")
	}
	if st := LoadState(s.statePath); st.Failed != "" {
		t.Fatalf("a machine without go isn't the release's fault, but failed = %q", st.Failed)
	}
	// An ordinary build failure still counts.
	s.r.releaseWith("v0.3.0", "#!/bin/sh\nexit 1\n")
	if _, err := s.run(false); err == nil {
		t.Fatal("Run should fail")
	}
	if st := LoadState(s.statePath); st.Failed != "v0.3.0" {
		t.Fatalf("failed = %q, want v0.3.0", st.Failed)
	}
}

func TestProbe(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "inout")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n[ \"$1\" = version ] && echo v0.2.0\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Probe(context.Background(), bin, "v0.2.0"); err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if err := Probe(context.Background(), bin, "v0.3.0"); err == nil {
		t.Fatal("Probe should fail when the version doesn't match")
	}
}

func TestStateMissingOrBroken(t *testing.T) {
	dir := t.TempDir()
	if st := LoadState(filepath.Join(dir, "none.json")); st != (State{}) {
		t.Fatalf("missing = %+v", st)
	}
	p := filepath.Join(dir, "broken.json")
	if err := os.WriteFile(p, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if st := LoadState(p); st != (State{}) {
		t.Fatalf("broken = %+v", st)
	}
	want := State{LastCheck: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC), Newest: "v0.2.0", Failed: "v0.2.0", FailedErr: "boom"}
	p = filepath.Join(dir, "sub", "update.json")
	if err := want.Save(p); err != nil {
		t.Fatal(err)
	}
	if got := LoadState(p); !got.LastCheck.Equal(want.LastCheck) || got.Newest != want.Newest || got.Failed != want.Failed || got.FailedErr != want.FailedErr {
		t.Fatalf("round trip = %+v", got)
	}
}

func TestFetchTurnsOffPasswordHelpers(t *testing.T) {
	t.Setenv("GIT_ASKPASS", "/somewhere/askpass")
	t.Setenv("SSH_ASKPASS", "/somewhere/ssh-askpass")
	want := map[string]string{
		"GIT_TERMINAL_PROMPT": "0",
		"GIT_SSH_COMMAND":     "ssh -o BatchMode=yes",
		"GIT_ASKPASS":         "",
		"SSH_ASKPASS":         "",
	}
	got := map[string]string{}
	// The last of each name wins, as it does for exec.
	for _, kv := range fetchEnv(context.Background(), t.TempDir()) {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s = %q (set %v), want %q", k, g, ok, v)
		}
	}
}

// cancelOnWrite cancels the update as soon as the build prints anything,
// as if the server were shutting down mid-build.
type cancelOnWrite struct {
	cancel context.CancelFunc
	buf    bytes.Buffer
}

func (c *cancelOnWrite) Write(p []byte) (int, error) {
	c.cancel()
	return c.buf.Write(p)
}

func TestRunCancelledDoesNotRememberFailure(t *testing.T) {
	s := newSetup(t)
	s.r.releaseWith("v0.2.0", "#!/bin/sh\necho building\nsleep 30\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &cancelOnWrite{cancel: cancel}

	start := time.Now()
	_, err := Run(ctx, Options{Dir: s.src, Dest: s.dest, Version: "v0.1.0", StatePath: s.statePath, Log: w})
	if err == nil {
		t.Fatal("a cancelled Run should return an error")
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("Run took %v after being cancelled", d)
	}
	if st := LoadState(s.statePath); st.Failed != "" || st.FailedErr != "" {
		t.Fatalf("a cancelled update isn't the release's fault, but state = %+v", st)
	}
}

func TestFetchKeepsCloneSSHCommand(t *testing.T) {
	r := newRemote(t)
	r.release("v0.1.0", 0)
	src := r.clone(t.TempDir())
	get := func() string {
		for _, kv := range fetchEnv(context.Background(), src) {
			if v, ok := strings.CutPrefix(kv, "GIT_SSH_COMMAND="); ok {
				return v
			}
		}
		return ""
	}
	if got := get(); got != "ssh -o BatchMode=yes" {
		t.Errorf("without core.sshCommand: %q", got)
	}
	git(t, src, "config", "core.sshCommand", "ssh -i /keys/deploy")
	if got := get(); got != "ssh -i /keys/deploy -o BatchMode=yes" {
		t.Errorf("with core.sshCommand: %q", got)
	}
}

func TestFetchMovedTag(t *testing.T) {
	r := newRemote(t)
	r.release("v0.1.0", 0)
	src := r.clone(t.TempDir())
	r.n++
	if err := os.WriteFile(filepath.Join(r.dir, "README"), []byte("again\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, r.dir, "commit", "--quiet", "-am", "again")
	git(t, r.dir, "tag", "-f", "-a", "v0.1.0", "-m", "v0.1.0 again")
	want := git(t, r.dir, "rev-parse", "v0.1.0^{commit}")
	if err := Fetch(context.Background(), src); err != nil {
		t.Fatalf("Fetch with a re-made tag: %v", err)
	}
	if got := git(t, src, "rev-parse", "v0.1.0^{commit}"); got != want {
		t.Errorf("tag at %s, want %s", got, want)
	}
}

func TestFetchLimitStopsAHungOrigin(t *testing.T) {
	r := newRemote(t)
	r.release("v0.1.0", 0)
	src := r.clone(t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close() // held open, never answered
		}
	}()
	git(t, src, "remote", "set-url", "origin", "ssh://"+ln.Addr().String()+"/x")
	defer func(d time.Duration) { FetchLimit = d }(FetchLimit)
	FetchLimit = time.Second
	start := time.Now()
	err = Fetch(context.Background(), src)
	if err != nil && strings.Contains(err.Error(), "No user exists for uid") {
		t.Skip("ssh can't start here: this machine has no passwd entry for the current user (a bare container)")
	}
	if err == nil || !strings.Contains(err.Error(), "took longer than") {
		t.Fatalf("err = %v, want one saying it took longer than", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("Fetch took %v", d)
	}
}

func TestRunOneAtATime(t *testing.T) {
	s := newSetup(t)
	started := filepath.Join(t.TempDir(), "started")
	proceed := filepath.Join(t.TempDir(), "proceed")
	s.r.releaseWith("v0.2.0", "#!/bin/sh\ntouch "+started+"\nwhile [ ! -e "+proceed+" ]; do sleep 0.05; done\n"+fakeBuild(0)[len("#!/bin/sh\n"):])
	first := make(chan error, 1)
	go func() { _, err := s.run(false); first <- err }()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first update never reached its build")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := s.run(false); !errors.Is(err, ErrBusy) {
		t.Errorf("second Run: %v, want ErrBusy", err)
	}
	if err := os.WriteFile(proceed, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := <-first; err != nil {
		t.Fatalf("first Run: %v", err)
	}
	if _, err := s.run(false); err != nil {
		t.Errorf("Run after the first finished: %v", err)
	}
}

// The lock file's folder is made if it isn't there yet.
func TestLockMakesItsFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "update.lock")
	unlock, err := lock(path)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	unlock()
}

// An Announce cleared while a run is busy stays cleared: the run writes
// only what it learned, not the whole state it read at the start.
func TestRunKeepsAnAnnounceClearedMeanwhile(t *testing.T) {
	s := newSetup(t)
	if err := (State{Announce: "v0.0.9"}).Save(s.statePath); err != nil {
		t.Fatal(err)
	}
	started := filepath.Join(t.TempDir(), "started")
	proceed := filepath.Join(t.TempDir(), "proceed")
	s.r.releaseWith("v0.2.0", "#!/bin/sh\ntouch "+started+"\nwhile [ ! -e "+proceed+" ]; do sleep 0.05; done\nexit 1\n")
	done := make(chan error, 1)
	go func() { _, err := s.run(false); done <- err }()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the build never started")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := ClearAnnounce(s.statePath, "v0.0.9"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(proceed, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("the build should have failed")
	}
	st := LoadState(s.statePath)
	if st.Announce != "" || st.Failed != "v0.2.0" {
		t.Errorf("state = %+v, want announce cleared and v0.2.0 failed", st)
	}
}

// Cancelling a run part-way through a build kills the whole build, not just
// scripts/build: nothing it started is left running.
func TestRunCancelledKillsTheWholeBuild(t *testing.T) {
	s := newSetup(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	s.r.releaseWith("v0.2.0", "#!/bin/sh\nsleep 60 &\necho $! > "+pidFile+".tmp\nmv "+pidFile+".tmp "+pidFile+"\nwait\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := Run(ctx, Options{Dir: s.src, Dest: s.dest, Version: "v0.1.0", StatePath: s.statePath, Log: s.log})
		done <- err
	}()
	var pid int
	deadline := time.Now().Add(20 * time.Second)
	for {
		if b, err := os.ReadFile(pidFile); err == nil {
			if _, err := fmt.Sscan(string(b), &pid); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the build never started its child")
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
	deadline = time.Now().Add(5 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("the build's child is still running")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Edit never loses a change when two writers go at once.
func TestEditKeepsEveryChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			Edit(path, func(s *State) { s.FailedErr += string(rune('a' + i)) })
		}()
	}
	wg.Wait()
	if n := len(LoadState(path).FailedErr); n != 20 {
		t.Errorf("%d of 20 changes kept", n)
	}
}

// A release whose build fails its checks is never tried again, so one macOS
// holds for about 3 seconds before any of it runs hasn't failed them.
func TestProbeOfABuildHeldAsItStarts(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "inout")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n[ \"$1\" = version ] && sleep 5.5 && echo v0.2.0\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Probe(context.Background(), bin, "v0.2.0"); err != nil {
		t.Errorf("Probe: %v", err)
	}
}
