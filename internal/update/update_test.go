package update

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// releases is a stand-in for the web page InOut's releases are on.
type releases struct {
	*httptest.Server
	mu     sync.Mutex
	latest string
	files  map[string]string // "<tag>/<name>"
	asked  []string
	cut    bool // a program is cut off half way
}

func newReleases(t *testing.T) *releases {
	t.Helper()
	r := &releases{files: map[string]string{}}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.asked = append(r.asked, req.URL.Path)
		at := strings.Replace(req.URL.Path, "/latest/download/", "/download/"+r.latest+"/", 1)
		body, ok := r.files[strings.TrimPrefix(at, "/download/")]
		switch {
		case !ok:
			http.NotFound(w, req)
		case r.cut && strings.HasSuffix(at, ".gz"):
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			w.Write([]byte(body[:len(body)/2]))
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		default:
			w.Write([]byte(body))
		}
	}))
	t.Cleanup(r.Close)
	return r
}

// program is a build of tag that says it's tag and can take over tabs when
// resume is 0.
func program(tag string, resume int) string {
	return fmt.Sprintf("#!/bin/sh\ncase \"$1\" in\nversion) echo %s ;;\nhold) exit %d ;;\n*) exit 2 ;;\nesac\n", tag, resume)
}

// release puts out tag with the program body, for this computer.
func (r *releases) release(tag, body string) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	z.Write([]byte(body))
	z.Close()
	name := release{tag: tag}.program(runtime.GOOS, runtime.GOARCH)
	notes := "# InOut " + tag + "\n\nNew things.\n"
	r.mu.Lock()
	defer r.mu.Unlock()
	r.latest = tag
	r.files[tag+"/"+name], r.files[tag+"/notes.md"] = b.String(), notes
	r.files[tag+"/checksums.txt"] = fmt.Sprintf("%x  %s\n%x  notes.md\n", sha256.Sum256(b.Bytes()), name, sha256.Sum256([]byte(notes)))
}

// setup is a web page with v0.1.0 on it, and v0.1.0 installed at
// <home>/.local/bin/inout.
type setup struct {
	r               *releases
	dest, statePath string
	log             *bytes.Buffer
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	s := &setup{r: newReleases(t), statePath: filepath.Join(t.TempDir(), "update.json"), log: &bytes.Buffer{}}
	s.r.release("v0.1.0", program("v0.1.0", 0))
	s.dest = filepath.Join(t.TempDir(), ".local", "bin", "inout")
	if err := os.MkdirAll(filepath.Dir(s.dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.dest, []byte(program("v0.1.0", 0)), 0o755); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *setup) options() Options {
	return Options{URL: s.r.URL, Dest: s.dest, Version: "v0.1.0", StatePath: s.statePath, Log: s.log}
}

func (s *setup) run(force bool) (Result, error) {
	o := s.options()
	o.Force = force
	return Run(context.Background(), o)
}

// untouched checks that what's installed is still v0.1.0 and no download is left.
func (s *setup) untouched(t *testing.T) {
	t.Helper()
	if got := output(t, s.dest, "version"); got != "v0.1.0" {
		t.Errorf("installed build says %q", got)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(s.statePath), "update-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestRunInstallsANewerRelease(t *testing.T) {
	s := newSetup(t)
	s.r.release("v0.2.0", program("v0.2.0", 0))
	os.MkdirAll(filepath.Join(filepath.Dir(s.statePath), "update-killed"), 0o755)
	res, err := s.run(false)
	if err != nil || !res.Installed || res.To != "v0.2.0" || res.From != "v0.1.0" {
		t.Fatalf("Run = %+v, %v\n%s", res, err, s.log)
	}
	if now, old := output(t, s.dest, "version"), output(t, s.dest+".old", "version"); now != "v0.2.0" || old != "v0.1.0" {
		t.Errorf("installed %q, kept %q", now, old)
	}
	if st := LoadState(s.statePath); st.Newest != "v0.2.0" || st.Announce != "v0.2.0" || st.LastCheck.IsZero() {
		t.Errorf("state %+v", st)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(s.statePath), "update-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestRunUpToDate(t *testing.T) {
	s := newSetup(t)
	res, err := s.run(false)
	if err != nil || res.Installed || res.To != "" || res.Note == "" {
		t.Fatalf("Run = %+v, %v", res, err)
	}
	if len(s.r.asked) != 1 || !strings.HasSuffix(s.r.asked[0], "/latest/download/checksums.txt") {
		t.Errorf("it asked for %v, want the one small file", s.r.asked)
	}
}

// A look says there's one and gets nothing else.
func TestALookDownloadsNothing(t *testing.T) {
	s := newSetup(t)
	s.r.release("v0.2.0", program("v0.2.0", 0))
	o := s.options()
	o.Look = true
	res, err := Run(context.Background(), o)
	if err != nil || res.To != "v0.2.0" || res.Installed || res.Note != "" || len(s.r.asked) != 1 {
		t.Errorf("Run = %+v, %v, asked for %v", res, err, s.r.asked)
	}
	s.untouched(t)
}

// A yes to one release is no yes to one that came out since.
func TestOnlyTheReleaseAgreedTo(t *testing.T) {
	s := newSetup(t)
	s.r.release("v0.3.0", program("v0.3.0", 0))
	o := s.options()
	o.Only = "v0.2.0"
	if res, err := Run(context.Background(), o); err != nil || res.Installed || !strings.Contains(res.Note, "v0.3.0") {
		t.Errorf("Run = %+v, %v", res, err)
	}
	s.untouched(t)
}

// What goes wrong on the way leaves what's installed, isn't held against the
// release, and works the next time.
func TestADownloadThatGoesWrong(t *testing.T) {
	name := release{tag: "v0.2.0"}.program(runtime.GOOS, runtime.GOARCH)
	for what, c := range map[string]struct {
		spoil func(r *releases)
		want  string
	}{
		"a wrong checksum": {func(r *releases) {
			r.files["v0.2.0/checksums.txt"] = strings.Repeat("ab", 32) + "  " + name + "\n"
		}, "checksum is wrong"},
		"another program": {func(r *releases) { r.files["v0.2.0/"+name] = "something else" }, "checksum is wrong"},
		"cut off":         {func(r *releases) { r.cut = true }, "cut off"},
		"not for this computer": {func(r *releases) {
			r.files["v0.2.0/checksums.txt"] = strings.Repeat("ab", 32) + "  inout-v0.2.0-plan9-mips.gz\n"
		}, "no build for"},
		"missing": {func(r *releases) { delete(r.files, "v0.2.0/"+name) }, "has no " + name},
	} {
		t.Run(what, func(t *testing.T) {
			s := newSetup(t)
			s.r.release("v0.2.0", program("v0.2.0", 0))
			c.spoil(s.r)
			res, err := s.run(false)
			if err == nil || !strings.Contains(err.Error(), c.want) || res.Installed || res.Failed {
				t.Errorf("Run = %+v, %v, want %q", res, err, c.want)
			}
			s.untouched(t)
			if st := LoadState(s.statePath); st.Failed != "" || st.LastCheck.IsZero() {
				t.Errorf("state %+v", st)
			}
			s.r.cut = false
			s.r.release("v0.2.0", program("v0.2.0", 0))
			if res, err := s.run(false); err != nil || !res.Installed {
				t.Errorf("once it's right: %+v, %v", res, err)
			}
		})
	}
}

func TestWithNothingThere(t *testing.T) {
	s := newSetup(t)
	s.r.latest = "none"
	if _, err := s.run(false); !errors.Is(err, ErrNoRelease) {
		t.Errorf("with no release: %v", err)
	}
	s.r.Close()
	if _, err := s.run(false); err == nil || !strings.Contains(err.Error(), "couldn't reach") {
		t.Errorf("with no network: %v", err)
	}
	s.untouched(t)
}

func TestAnAddressThatNeverAnswers(t *testing.T) {
	defer func(was time.Duration) { lookLimit = was }(lookLimit)
	lookLimit = 100 * time.Millisecond
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-hang }))
	defer srv.Close()
	defer close(hang)
	if _, err := newest(context.Background(), srv.URL); err == nil {
		t.Error("it waited for nothing and found a release")
	}
}

// Nothing of a release comes over http once it's asked for over https.
func TestNeverFromHTTPSToHTTP(t *testing.T) {
	plain := newReleases(t)
	plain.release("v0.2.0", program("v0.2.0", 0))
	srv := httptest.NewTLSServer(http.RedirectHandler(plain.URL+"/latest/download/checksums.txt", http.StatusFound))
	defer srv.Close()
	was := web.Transport
	web.Transport = srv.Client().Transport
	defer func() { web.Transport = was }()
	if r, err := newest(context.Background(), srv.URL); err == nil || !strings.Contains(err.Error(), "isn't https") {
		t.Errorf("found %q, %v", r.tag, err)
	}
}

func TestChecksumsOfTwoReleases(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	if _, err := readSums(sum + "  inout-v0.1.0-linux-arm64.gz\n" + sum + "  inout-v0.2.0-linux-amd64.gz\n"); err == nil {
		t.Error("two releases in one file were taken")
	}
	if r, err := readSums(sum + " *inout-v0.1.0-linux-arm64.gz\nnonsense\n"); err != nil || r.tag != "v0.1.0" || len(r.sums) != 1 {
		t.Errorf("%+v, %v", r, err)
	}
}

func TestNotes(t *testing.T) {
	r := newReleases(t)
	r.release("v0.2.0", program("v0.2.0", 0))
	if got := Notes(context.Background(), r.URL, "v0.2.0"); !strings.Contains(got, "New things.") {
		t.Errorf("notes %q", got)
	}
	r.files["v0.2.0/notes.md"] = "changed on the way"
	if got := Notes(context.Background(), r.URL, "v0.2.0"); got != "" {
		t.Errorf("notes that don't match their checksum: %q", got)
	}
}

// A release that fails its checks is left alone until there's a newer one, or
// it's tried by hand.
func TestRunRemembersAReleaseThatFails(t *testing.T) {
	for what, body := range map[string]string{"can't take tabs over": program("v0.2.0", 1), "another version": program("v0.9.0", 0)} {
		s := newSetup(t)
		s.r.release("v0.2.0", body)
		if res, err := s.run(false); err == nil || !res.Failed || res.Installed {
			t.Errorf("%s: %+v, %v", what, res, err)
		}
		s.untouched(t)
		asked := len(s.r.asked)
		if res, err := s.run(false); err != nil || res.Installed || res.Note == "" || len(s.r.asked) != asked+1 {
			t.Errorf("%s, again: %+v, %v", what, res, err)
		}
		if res, err := s.run(true); err == nil || !res.Failed {
			t.Errorf("%s, by hand: %+v, %v", what, res, err)
		}
		s.r.release("v0.3.0", program("v0.3.0", 0))
		if res, err := s.run(false); err != nil || res.To != "v0.3.0" || !res.Installed {
			t.Errorf("%s, a newer one: %+v, %v", what, res, err)
		}
	}
}

// busy has s run a v0.2.0 that waits in its check, and is how to let it go on
// and what came of it.
func busy(t *testing.T, s *setup, ctx context.Context, then string) (goOn func(), done chan error) {
	t.Helper()
	started, proceed := filepath.Join(t.TempDir(), "started"), filepath.Join(t.TempDir(), "proceed")
	s.r.release("v0.2.0", "#!/bin/sh\n[ -e "+proceed+" ] || touch "+started+"\nwhile [ ! -e "+proceed+" ]; do sleep 0.05; done\n"+then)
	done = make(chan error, 1)
	go func() { _, err := Run(ctx, s.options()); done <- err }()
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the update never reached its check")
		}
	}
	return func() { os.WriteFile(proceed, nil, 0o644) }, done
}

func TestRunOneAtATime(t *testing.T) {
	s := newSetup(t)
	goOn, done := busy(t, s, context.Background(), strings.TrimPrefix(program("v0.2.0", 0), "#!/bin/sh\n"))
	if _, err := s.run(false); !errors.Is(err, ErrBusy) {
		t.Errorf("second Run: %v, want ErrBusy", err)
	}
	goOn()
	if err := <-done; err != nil {
		t.Fatalf("first Run: %v", err)
	}
	if _, err := s.run(false); err != nil {
		t.Errorf("Run after the first finished: %v", err)
	}
}

// An Announce cleared while a run is busy stays cleared: the run writes
// only what it learned, not the whole state it read at the start.
func TestRunKeepsAnAnnounceClearedMeanwhile(t *testing.T) {
	s := newSetup(t)
	if err := (State{Announce: "v0.0.9", NotNow: "v0.2.0"}).Save(s.statePath); err != nil {
		t.Fatal(err)
	}
	goOn, done := busy(t, s, context.Background(), "exit 1\n")
	if err := ClearAnnounce(s.statePath, "v0.0.9"); err != nil {
		t.Fatal(err)
	}
	goOn()
	if err := <-done; err == nil {
		t.Fatal("the check should have failed")
	}
	if st := LoadState(s.statePath); st.Announce != "" || st.Failed != "v0.2.0" || st.NotNow != "v0.2.0" {
		t.Errorf("state = %+v, want announce cleared, v0.2.0 failed and the not now kept", st)
	}
}

// Cancelling a run in its checks leaves nothing running, and isn't the
// release's fault.
func TestRunCancelled(t *testing.T) {
	s := newSetup(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	s.r.release("v0.2.0", "#!/bin/sh\nsleep 60 &\necho $! > "+pidFile+".tmp\nmv "+pidFile+".tmp "+pidFile+"\nwait\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := Run(ctx, s.options()); done <- err }()
	var pid int
	for end := time.Now().Add(15 * time.Second); pid == 0; time.Sleep(20 * time.Millisecond) {
		if b, err := os.ReadFile(pidFile); err == nil {
			fmt.Sscan(string(b), &pid)
		}
		if time.Now().After(end) {
			t.Fatal("the check never started its child")
		}
	}
	cancel()
	if err := <-done; err == nil {
		t.Error("a cancelled run said nothing")
	}
	for end := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("the check's child is still running")
		}
	}
	if st := LoadState(s.statePath); st.Failed != "" {
		t.Errorf("%s was held against the release", st.Failed)
	}
	s.untouched(t)
}

func TestNotNowIsForAWeekOrTheNextRelease(t *testing.T) {
	at := time.Unix(1_000_000_000, 0)
	s := State{NotNow: "v0.2.0", NotNowAt: at}
	if s.MayAsk("v0.2.0", at.Add(7*24*time.Hour-time.Second)) || !s.MayAsk("v0.2.0", at.Add(7*24*time.Hour)) || !s.MayAsk("v0.3.0", at) {
		t.Error("not now isn't for a week of that release alone")
	}
}

func TestEligible(t *testing.T) {
	home := t.TempDir()
	dest := filepath.Join(home, ".local", "bin", "inout")
	elsewhere := filepath.Join(home, "inout")
	os.MkdirAll(filepath.Dir(dest), 0o755)
	writeBin(t, dest, "x")
	writeBin(t, elsewhere, "x")
	for _, c := range []struct {
		b    Build
		exe  string
		want string
	}{
		{Build{Version: "v0.1.0", Downloaded: true}, dest, ""},
		{Build{Version: "v0.1.0", Source: "/src/inout"}, dest, "from /src/inout"},
		{Build{Version: "dev"}, dest, "a build of dev"},
		{Build{Version: "v0.1.0-3-gabc", Downloaded: true}, dest, "isn't a release's"},
		{Build{Version: "v0.1.0", Downloaded: true}, elsewhere, "running from"},
	} {
		ok, why := Eligible(c.b, c.exe, home)
		if ok != (c.want == "") || !strings.Contains(why, c.want) {
			t.Errorf("%+v at %s: %v, %q", c.b, c.exe, ok, why)
		}
	}
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	if ok, why := Eligible(Build{Version: "v0.1.0", Downloaded: true}, dest, link); !ok {
		t.Errorf("with a link for a home: %s", why)
	}
}

func output(t *testing.T, bin string, args ...string) string {
	t.Helper()
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		t.Fatalf("%s %v: %v", bin, args, err)
	}
	return strings.TrimSpace(string(out))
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

// The lock file's folder is made if it isn't there yet.
func TestLockMakesItsFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "update.lock")
	unlock, err := lock(path)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	unlock()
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
