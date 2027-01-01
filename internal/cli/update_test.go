package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/AaronMachin/inout/internal/update"
)

type updateRig struct {
	env         updateEnv
	home, state string
	newest      string // the newest release there is
	swaps       int
	asks        []string
	answer      bool
}

// newUpdateRig is a temp home and state folder with v0.2.0 the newest release.
// The build is the downloaded one the test pretends to be running.
func newUpdateRig(t *testing.T, running string) *updateRig {
	t.Helper()
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	t.Setenv("INOUT_SOCKET", "")
	t.Setenv("INOUT_TAB_ID", "")
	r := &updateRig{home: t.TempDir(), state: t.TempDir(), newest: "v0.2.0"}
	t.Setenv("HOME", r.home)
	os.MkdirAll(filepath.Join(r.home, ".local", "bin"), 0o755)
	exe := filepath.Join(r.home, ".local", "bin", "inout")
	os.WriteFile(exe, []byte("new"), 0o755)
	r.env = updateEnv{
		home: r.home, stateDir: r.state, exe: exe,
		build: update.Build{Version: running, Downloaded: true}, url: "https://releases.example",
		run: func(_ context.Context, o update.Options) (update.Result, error) {
			if !update.Newer(r.newest, o.Version) {
				return update.Result{From: o.Version, Note: "up to date"}, nil
			}
			return update.Result{From: o.Version, To: r.newest, Installed: !o.Look}, nil
		},
		ask:  func(q string) bool { r.asks = append(r.asks, q); return r.answer },
		swap: func(context.Context) error { r.swaps++; return nil },
	}
	return r
}

func (r *updateRig) run(args ...string) (string, string, int) {
	var out, errb bytes.Buffer
	code := runUpdate(args, r.env, &out, &errb)
	return out.String(), errb.String(), code
}

func TestUpdateCheckReportsNewerTag(t *testing.T) {
	r := newUpdateRig(t, "v0.1.0")
	out, errs, code := r.run("--check")
	if code != 0 || !strings.Contains(out, "v0.2.0 is newer than this build (v0.1.0)") {
		t.Errorf("exit %d\n%s%s", code, out, errs)
	}
	if r.swaps != 0 {
		t.Error("--check swapped the server")
	}
	r.env.build.Version = "v0.2.0"
	out, _, _ = r.run("--check")
	if !strings.Contains(out, "Up to date") {
		t.Errorf("up to date build:\n%s", out)
	}
}

func TestUpdateIneligibleExplains(t *testing.T) {
	r := newUpdateRig(t, "abc1234-dirty")
	r.env.build.Downloaded = false // and nothing says where it's from
	out, _, code := r.run()
	if code != 1 || !strings.Contains(out, "Not updating: this is a build of abc1234-dirty") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if len(r.asks) != 0 || r.swaps != 0 {
		t.Errorf("asked %v, swapped %d", r.asks, r.swaps)
	}
}

func TestUpdateOwnBuildAsksAndStopsOnNo(t *testing.T) {
	r := newUpdateRig(t, "abc1234")
	own := t.TempDir()
	r.env.build = update.Build{Version: "abc1234", Source: own}
	r.env.run = func(context.Context, update.Options) (update.Result, error) {
		t.Error("ran after n")
		return update.Result{}, nil
	}
	out, _, code := r.run()
	want := "This replaces your own build from " + own + ". Go on?"
	if code != 0 || len(r.asks) != 1 || r.asks[0] != want {
		t.Errorf("exit %d asks %q\n%s", code, r.asks, out)
	}
}

func TestUpdateOwnBuildYesInstallsTheRelease(t *testing.T) {
	r := newUpdateRig(t, "abc1234")
	own := t.TempDir()
	r.env.build = update.Build{Version: "abc1234", Source: own}
	r.answer = true
	var got update.Options
	r.env.run = func(_ context.Context, o update.Options) (update.Result, error) {
		got = o
		return update.Result{From: o.Version, To: "v0.2.0", Installed: true}, nil
	}
	out, _, code := r.run()
	if code != 0 || !got.Force || got.URL != r.env.url || got.Look || r.swaps != 1 {
		t.Errorf("exit %d opts %+v swaps %d\n%s", code, got, r.swaps, out)
	}
	if got.Dest != filepath.Join(r.home, ".local", "bin", "inout") {
		t.Errorf("dest %q", got.Dest)
	}
}

func TestUpdateOwnBuildNoTerminal(t *testing.T) {
	r := newUpdateRig(t, "abc1234")
	r.env.build, r.env.ask = update.Build{Version: "abc1234", Source: t.TempDir()}, nil
	_, errs, code := r.run()
	if code != 1 || !strings.Contains(errs, "terminal") {
		t.Errorf("exit %d\n%s", code, errs)
	}
}

func TestUpdateBusy(t *testing.T) {
	r := newUpdateRig(t, "v0.1.0")
	r.env.run = nil // the real one
	// Another update holds the lock, as update.Run takes it.
	f, err := os.OpenFile(filepath.Join(r.state, "update.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	_, errs, code := r.run()
	if code != 1 || !strings.Contains(errs, "an update is already running") || r.swaps != 0 {
		t.Errorf("exit %d swaps %d\n%s", code, r.swaps, errs)
	}
}

func TestUpdateRunFailureAndNothingNew(t *testing.T) {
	r := newUpdateRig(t, "v0.2.0")
	r.env.run = func(context.Context, update.Options) (update.Result, error) {
		return update.Result{From: "v0.2.0", Note: "up to date"}, nil
	}
	out, _, code := r.run()
	if code != 0 || !strings.Contains(out, "Nothing installed: up to date.") || r.swaps != 0 {
		t.Errorf("exit %d swaps %d\n%s", code, r.swaps, out)
	}
	r.env.run = func(context.Context, update.Options) (update.Result, error) {
		return update.Result{To: "v0.3.0", Failed: true}, errors.New("boom")
	}
	_, errs, code := r.run()
	if code != 1 || !strings.Contains(errs, "v0.3.0 failed its checks") || r.swaps != 0 {
		t.Errorf("exit %d\n%s", code, errs)
	}
}

func TestUpdateUndoPutsOldBack(t *testing.T) {
	r := newUpdateRig(t, "v0.2.0")
	dest := r.env.exe
	os.WriteFile(dest+".old", []byte("old"), 0o755)
	out, errs, code := r.run("--undo")
	if code != 0 || r.swaps != 1 {
		t.Fatalf("exit %d swaps %d\n%s%s", code, r.swaps, out, errs)
	}
	if b, _ := os.ReadFile(dest); string(b) != "old" {
		t.Errorf("binary is %q", b)
	}
	if st := update.LoadState(filepath.Join(r.state, "update.json")); st.Failed != "v0.2.0" {
		t.Errorf("recorded %+v", st)
	}
	// With nothing to go back to it says so and doesn't swap.
	_, errs, code = r.run("--undo")
	if code != 1 || !strings.Contains(errs, "no previous build") || r.swaps != 1 {
		t.Errorf("exit %d swaps %d\n%s", code, r.swaps, errs)
	}
}

func TestUpdateBadFlag(t *testing.T) {
	r := newUpdateRig(t, "v0.1.0")
	if _, _, code := r.run("--nope"); code != 2 {
		t.Errorf("exit %d", code)
	}
	if _, _, code := r.run("--check", "--undo"); code != 2 {
		t.Errorf("exit %d", code)
	}
}

// A release recorded as failed is tried again by inout update: run by hand
// is the retry, so it must pass Force even on a build that updates itself.
func TestUpdateByHandRetriesAFailedRelease(t *testing.T) {
	r := newUpdateRig(t, "v0.1.0")
	var got update.Options
	r.env.run = func(_ context.Context, o update.Options) (update.Result, error) {
		got = o
		return update.Result{From: o.Version, To: "v0.2.0", Installed: true}, nil
	}
	if err := update.Edit(filepath.Join(r.state, "update.json"), func(st *update.State) {
		st.Failed, st.FailedErr = "v0.2.0", "proxy was down"
	}); err != nil {
		t.Fatal(err)
	}
	out, _, code := r.run()
	if code != 0 || !got.Force || r.swaps != 1 {
		t.Errorf("exit %d opts %+v swaps %d\n%s", code, got, r.swaps, out)
	}
}
