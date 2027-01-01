package cli

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/setups"
	"github.com/AaronMachin/inout/internal/update"
)

// A setup is agreed to in the window when a session loads it, never in the
// terminal, with everything it would change in the question.
func TestConfigLoadAsksInTheWindow(t *testing.T) {
	t.Setenv("INOUT_SOCKET", "/none")
	a := newConfigRun(t)
	a.write(filepath.Join(a.computer.ConfigDir, "settings.json"), `{"stopPkill": false, "edit": ["code", "--wait"]}`)
	a.write(filepath.Join(a.computer.ConfigDir, "roles", "critic.md"), "---\nname: critic\ndescription: Says what is weak.\n---\nBe blunt.\n")
	if code, out := a.run(nil, "save"); code != 0 {
		t.Fatal(out)
	}
	file := filepath.Join(a.computer.Home, setups.Name)
	for answer, loaded := range map[string]bool{"yes": true, "no": false, "late": false, "": false} {
		b := newConfigRun(t)
		b.tab = "t1"
		asked := inWindow(t, answer)
		code, out := b.run([]string{"y"}, "load", file)
		if (b.settings() != "") != loaded || (code == 0) != (answer == "yes" || answer == "no") || len(b.asked) != 0 {
			t.Errorf("%q: exit %d, asked %q in the terminal: %s", answer, code, b.asked, out)
		}
		q := (*asked)[0]
		for _, want := range []string{"Stop agents using pkill: on → off", "code --wait", "Role critic"} {
			if !strings.Contains(q.Body, want) {
				t.Errorf("no %q in the question: %s", want, q.Body)
			}
		}
		if strings.Contains(q.Body, "Be blunt.") || !strings.Contains(q.Whole, "Be blunt.") || !strings.Contains(q.Whole, "pkill") {
			t.Errorf("the role is in %q, or not in %q", q.Body, q.Whole)
		}
		if !strings.HasSuffix(q.Body, "The roles show in full at v.") {
			t.Errorf("the question doesn't say how to read the role: %q", q.Body)
		}
		if !q.Own || !slices.Equal(q.Changes, []string{b.computer.ConfigDir}) {
			t.Errorf("asked %+v", q)
		}
	}
	// In the user's own shell it's asked there, once.
	b := newConfigRun(t)
	b.tab = "t1"
	inWindow(t, "own")
	if code, out := b.run([]string{"y"}, "load", file); code != 0 || b.settings() == "" || len(b.asked) != 1 {
		t.Errorf("exit %d, asked %q: %s", code, b.asked, out)
	}
}

// One too long for the window can't be agreed to there, so it says where to go.
func TestALongSetupSaysWhereToLoadIt(t *testing.T) {
	t.Setenv("INOUT_SOCKET", "")
	a, b := newConfigRun(t), newConfigRun(t)
	a.write(filepath.Join(a.computer.ConfigDir, "settings.json"), `{"stopPkill": false}`)
	for i := range 30 {
		name := "critic" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		a.write(filepath.Join(a.computer.ConfigDir, "roles", name+".md"), "---\nname: "+name+"\ndescription: Says what is weak.\n---\nBe blunt.\n")
	}
	a.run(nil, "save")
	b.tab = "t1"
	inWindow(t, "late")
	if code, out := b.run(nil, "load", filepath.Join(a.computer.Home, setups.Name)); code != 1 || !strings.Contains(out, "run this in a shell you opened") {
		t.Errorf("exit %d: %s", code, out)
	}
}

func TestConfigUndoAsksInTheWindow(t *testing.T) {
	t.Setenv("INOUT_SOCKET", "")
	r := newConfigRun(t)
	r.write(filepath.Join(r.computer.ConfigDir, "settings.json"), `{"stopPkill": false}`)
	r.write(filepath.Join(r.computer.ConfigDir, "roles", "critic.md"), "---\nname: critic\ndescription: Says what is weak.\n---\nBe blunt.\n")
	r.run(nil, "save")
	file := filepath.Join(r.computer.Home, setups.Name)
	r.write(filepath.Join(r.computer.ConfigDir, "settings.json"), `{}`)
	r.write(filepath.Join(r.computer.ConfigDir, "roles", "critic.md"), "---\nname: critic\ndescription: Kind.\n---\nBe kind.\n")
	if code, out := r.run([]string{"y"}, "load", file); code != 0 {
		t.Fatal(out)
	}
	r.tab = "t1"
	asked := inWindow(t, "no")
	if code, out := r.run([]string{"y"}, "undo"); code != 0 || !strings.Contains(r.settings(), "stopPkill") {
		t.Errorf("exit %d: %s", code, out)
	}
	q := (*asked)[0]
	if !strings.Contains(q.Body, "Stop agents using pkill: off → on") || !strings.Contains(q.Body, "roles/critic.md put back") || !strings.Contains(q.Body, "before you say yes") || !strings.Contains(q.Whole, "Be kind.") || strings.Contains(q.Body, "Be kind.") {
		t.Errorf("asked %q, whole %q", q.Body, q.Whole)
	}
	if !strings.HasSuffix(q.Body, "What comes back shows at v.") {
		t.Errorf("the question doesn't say how to read the role: %q", q.Body)
	}
	inWindow(t, "yes")
	if code, out := r.run(nil, "undo"); code != 0 || strings.Contains(r.settings(), "stopPkill") {
		t.Errorf("exit %d, %s: %s", code, r.settings(), out)
	}
	inWindow(t, "own")
	if code, out := r.run(nil, "undo"); code != 0 || !strings.Contains(r.settings(), "stopPkill") {
		t.Errorf("in the user's own shell: exit %d: %s", code, out)
	}
}

func TestPluginRemoveAsksInTheWindow(t *testing.T) {
	pluginEnv(t)
	dir := pluginFiles{id: "tally"}.folder(t)
	inWindow(t, "yes")
	if code, _, errOut := runPluginAsIs(t, "", "install", dir); code != 0 {
		t.Fatal(errOut)
	}
	asked := inWindow(t, "no")
	if code, out, _ := runPluginAsIs(t, "y\n", "remove", "tally", "--yes", "--data"); code != 0 || !strings.Contains(out, "Nothing changed.") || len(installed(t).IDs) != 1 {
		t.Fatalf("exit %d, %s", code, out)
	}
	if q := (*asked)[0]; q.Title != "Remove the plugin Tally?" || !strings.Contains(q.Body, "can't be got back") {
		t.Errorf("asked %+v", q)
	}
	t.Setenv("INOUT_TAB_ID", "t1")
	t.Setenv("INOUT_SOCKET", "/none")
	inWindow(t, "")
	if code, _, errOut := runPluginAsIs(t, "y\n", "remove", "tally", "--yes"); code != 1 || !strings.Contains(errOut, "InOut has to be open") {
		t.Errorf("with no InOut: exit %d, %s", code, errOut)
	}
	// With the socket emptied it's about a throwaway InOut, which isn't running.
	t.Setenv("INOUT_SOCKET", "")
	inWindow(t, "")
	if code, out, _ := runPluginAsIs(t, "n\n", "remove", "tally"); code != 0 || !strings.Contains(out, "Nothing changed.") {
		t.Errorf("for a throwaway: exit %d, %s", code, out)
	}
	inWindow(t, "own")
	if code, _, errOut := runPluginAsIs(t, "", "remove", "tally", "--yes"); code != 0 || len(installed(t).IDs) != 0 {
		t.Errorf("in the user's own shell: exit %d, %s", code, errOut)
	}
}

func TestUpdateAsksInTheWindow(t *testing.T) {
	r := newUpdateRig(t, "v0.1.0")
	runs := 0
	r.env.run = func(_ context.Context, o update.Options) (update.Result, error) {
		if o.Look {
			return update.Result{From: "v0.1.0", To: "v0.2.0"}, nil
		}
		runs++
		return update.Result{From: "v0.1.0", To: "v0.2.0", Installed: true}, nil
	}
	r.env.tab = "t1"
	asked := inWindow(t, "no")
	if out, _, code := r.run(); code != 0 || runs != 0 || !strings.Contains(out, "Nothing was changed.") {
		t.Errorf("exit %d, %d runs: %s", code, runs, out)
	}
	os.WriteFile(r.env.exe+".old", []byte("old"), 0o755)
	if _, _, code := r.run("--undo"); code != 0 || r.swaps != 0 {
		t.Errorf("undo: exit %d, %d swaps", code, r.swaps)
	}
	if _, _, code := r.run("--check"); code != 0 || len(*asked) != 2 {
		t.Errorf("check: exit %d, asked %+v", code, *asked)
	}
	// Your own build being replaced is in the one question.
	r.env.build = update.Build{Version: "abc1234", Source: filepath.Join(r.home, "code")}
	asked = inWindow(t, "yes")
	if _, errs, code := r.run(); code != 0 || runs != 1 || len(r.asks) != 0 || !strings.Contains((*asked)[0].Body, r.env.build.Source) {
		t.Errorf("exit %d, %d runs, asked %q and %+v: %s", code, runs, r.asks, *asked, errs)
	}
	r.answer = true
	inWindow(t, "own")
	if _, errs, code := r.run(); code != 0 || runs != 2 || len(r.asks) != 1 {
		t.Errorf("in the user's own shell: exit %d, %d runs, asked %q: %s", code, runs, r.asks, errs)
	}
}

// The build that goes back is the one that was there when the user was asked.
func TestUpdateUndoRefusesAnotherBuild(t *testing.T) {
	r := newUpdateRig(t, "v0.2.0")
	r.env.tab = "t1"
	os.WriteFile(r.env.exe+".old", []byte("old"), 0o755)
	inWindow(t, "yes")
	yes := call
	call = func(ctx context.Context, op, caller string, args, out any) error {
		os.WriteFile(r.env.exe+".new", []byte("newer"), 0o755)
		os.Rename(r.env.exe, r.env.exe+".old")
		os.Rename(r.env.exe+".new", r.env.exe)
		return yes(ctx, op, caller, args, out)
	}
	if _, errs, code := r.run("--undo"); code != 1 || r.swaps != 0 || !strings.Contains(errs, "run it again") {
		t.Errorf("exit %d, %d swaps: %s", code, r.swaps, errs)
	}
}

func TestStoppingAnUpdateStopsItsQuestion(t *testing.T) {
	r := newUpdateRig(t, "v0.2.0")
	r.env.tab = "t1"
	os.WriteFile(r.env.exe+".old", []byte("old"), 0o755)
	inWindow(t, "yes")
	call = func(ctx context.Context, _, _ string, _, _ any) error {
		syscall.Kill(os.Getpid(), syscall.SIGINT)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
			return errors.New("still asking")
		}
	}
	if _, errs, code := r.run("--undo"); code != 1 || r.swaps != 0 || !strings.Contains(errs, "stopped before") {
		t.Errorf("exit %d, %d swaps: %s", code, r.swaps, errs)
	}
}

// An undo can start things too, and change what this InOut can't read.
func TestConfigUndoSaysWhatItStarts(t *testing.T) {
	t.Setenv("INOUT_SOCKET", "")
	r := newConfigRun(t)
	r.write(filepath.Join(r.computer.ConfigDir, "settings.json"), `{"stopPkill": false}`)
	r.run(nil, "save")
	r.write(filepath.Join(r.computer.ConfigDir, "settings.json"), `{"standingProjects": [{"name": "Garden", "cwd": "~/garden", "prompt": "Water it."}], "plugins": {"tally": {"note": "made-up-word"}}, "notASetting": 3}`)
	if code, out := r.run([]string{"y"}, "load", filepath.Join(r.computer.Home, setups.Name)); code != 0 {
		t.Fatal(out)
	}
	r.write(filepath.Join(r.computer.ConfigDir, "settings.json"), `{}`)
	r.tab = "t1"
	asked := inWindow(t, "no")
	r.run(nil, "undo")
	q := (*asked)[0]
	for _, want := range []string{"starts a Claude session", "Water it.", "a plugin does what its settings say", "notASetting"} {
		if !strings.Contains(q.Body, want) {
			t.Errorf("no %q in: %s", want, q.Body)
		}
	}
	if strings.Contains(q.Body, "made-up-word") {
		t.Errorf("the note is in: %s", q.Body)
	}
}

func TestRestartAsksInTheWindow(t *testing.T) {
	t.Setenv("INOUT_SOCKET", "")
	for answer, want := range map[string]int{"yes": 0, "own": 0, "nobody": 0, "no": 0, "late": 1, "": 0} {
		inWindow(t, answer)
		restarts := 0
		var out, errOut bytes.Buffer
		code := restart(&out, &errOut, "", func(context.Context) (bool, error) { restarts++; return true, nil })
		goes := answer != "no" && answer != "late"
		if code != want || (restarts == 1) != goes {
			t.Errorf("%q: exit %d, %d restarts: %s%s", answer, code, restarts, &out, &errOut)
		}
		if answer == "no" && !strings.Contains(out.String(), "Not restarted") {
			t.Errorf("a no says %q", &out)
		}
	}
	// The one that would restart is running, but not the one the tab names.
	dir, err := os.MkdirTemp("/tmp", "iocli") // a socket's path can't be long
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("INOUT_CONFIG_DIR", dir)
	ln, err := net.Listen("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	t.Setenv("INOUT_SOCKET", "/none")
	asked := inWindow(t, "")
	if code := restart(&bytes.Buffer{}, &bytes.Buffer{}, "t1", func(context.Context) (bool, error) { t.Error("restarted"); return true, nil }); code != 1 {
		t.Errorf("exit %d", code)
	}
	if got := (*asked)[0].Changes; !slices.Equal(got, []string{paths.ConfigDir()}) {
		t.Errorf("it's asked about %q, and the server restarted is in %s", got, paths.ConfigDir())
	}
	// A server from before questions can only be left behind by restarting it.
	inWindow(t, "yes")
	call = func(context.Context, string, string, any, any) error {
		return errors.New(`the server doesn't know the call "ask"`)
	}
	restarts := 0
	if code := restart(&bytes.Buffer{}, &bytes.Buffer{}, "t1", func(context.Context) (bool, error) { restarts++; return true, nil }); code != 0 || restarts != 1 {
		t.Errorf("an old server: exit %d, %d restarts", code, restarts)
	}
}
