package server

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// What runs is the words the user was shown, whatever their shell makes of
// quotes, backslashes and an = at the start.
func TestTheShellGetsTheWordsAsTheyAre(t *testing.T) {
	home := t.TempDir()
	hit := filepath.Join(home, "hit")
	exe, err := exec.LookPath("printf")
	if err != nil {
		t.Skip("no printf")
	}
	words := []string{`a\`, "; touch " + hit + " #", `it's`, "=ls", "$HOME", "$(touch " + hit + ")", "*", "", "a b", "-x", `\'`}
	for _, name := range []string{"sh", "bash", "zsh", "dash", "ksh", "fish"} {
		t.Run(name, func(t *testing.T) {
			shell, err := exec.LookPath(name)
			if err != nil {
				t.Skip("not on this machine")
			}
			argv := devArgv(shell, append([]string{exe, "[%s]\n"}, words...))
			cmd := exec.Command(argv[0], argv[1:]...)
			cmd.Env = append(os.Environ(), "HOME="+home, "ZDOTDIR="+home, "XDG_CONFIG_HOME="+home, "XDG_DATA_HOME="+home, "ENV=")
			out, err := cmd.Output()
			if want := "[" + strings.Join(words, "]\n[") + "]\n"; err != nil || string(out) != want {
				t.Errorf("it got %q, %v, not %q", out, err, want)
			}
			if _, err := os.Stat(hit); err == nil {
				t.Error("a word was run")
			}
		})
	}
}

// Two calls at once that say they're the same one don't share a yes.
func TestAYesIsItsOwnCalls(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	change := func(more string) {
		e := w.entry()
		e.Command = append(e.Command, more)
		if err := devservers.Write(devListFile(w.project), []devservers.Entry{e}); err != nil {
			t.Fatal(err)
		}
	}
	change("--one")
	raw := json.RawMessage(`{"name":"web","call":"same","cwd":` + strconv.Quote(w.repo) + `}`)
	turn, _ := w.srv.yesTurns.LoadOrStore(w.a, new(sync.Mutex))
	done := make(chan error, 1)
	answered := make(chan bool)
	go func() {
		_, err := w.srv.callOrAsk(protocol.Message{Op: "dev-start", Caller: w.a, Args: raw}, func(q questionArgs) (string, error) {
			if !strings.Contains(q.Body, "--one") {
				t.Errorf("asked %q", q.Body)
			}
			turn.(*sync.Mutex).Lock() // so it waits once it has its yes
			close(answered)
			return askYes, nil
		})
		done <- err
	}()
	<-answered
	time.Sleep(500 * time.Millisecond)
	change("--two")
	if _, err := yesFirst["dev-start"](w.srv, w.ts.Get(w.a).Record, raw); err != nil {
		t.Fatal(err)
	}
	turn.(*sync.Mutex).Unlock()
	if err := <-done; err != errChangedMeanwhile {
		t.Errorf("a yes to --one with --two on the list: %v", err)
	}
	if w.started() != 0 {
		t.Error("it ran")
	}
}

// A yes covers the command in one folder. Another, though it calls itself a
// checkout, is asked about, once.
func TestANewFolderIsAskedAbout(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	other := gitRepo(t, "copy")
	real, err := filepath.EvalSymlinks(other)
	if err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{w.b, w.usersShell()} {
		for _, op := range []string{"dev-start", "dev-restart"} {
			if _, q, err := w.do(op, from, askNo, devArgs{Name: "web", Cwd: other}); err == nil || q == nil || !strings.Contains(q.Body, real) {
				t.Errorf("%s: asked %+v, %v", op, q, err)
			}
		}
	}
	if w.started() != 0 {
		t.Error("it ran")
	}
	if _, q, err := w.do("dev-start", w.b, askYes, devArgs{Name: "web", Cwd: other}); err != nil || q == nil {
		t.Fatalf("asked %+v, %v", q, err)
	}
	for _, cwd := range []string{w.repo, other} { // both have their yes now
		if _, q, err := w.do("dev-restart", w.b, askNo, devArgs{Name: "web", Cwd: cwd}); err != nil || q != nil {
			t.Errorf("%s: asked %+v, %v", cwd, q, err)
		}
	}
}

// The folder is the one it comes to, so a link that's moved is another.
func TestALinkedFolderIsWhereItGoes(t *testing.T) {
	w := devWorldWith(t)
	one, two := filepath.Join(w.repo, "one"), filepath.Join(w.repo, "two")
	for _, dir := range []string{one, two} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(w.repo, "site")
	if err := os.Symlink(one, link); err != nil {
		t.Fatal(err)
	}
	e := w.entry()
	e.Folder = "site"
	_, q, err := w.do("dev-add", w.a, askYes, devArgs{Name: "web", Entry: &e})
	if real, _ := filepath.EvalSymlinks(one); err != nil || q == nil || !strings.Contains(q.Body, real) {
		t.Fatalf("asked %+v, %v", q, err)
	}
	os.Remove(link)
	if err := os.Symlink(two, link); err != nil {
		t.Fatal(err)
	}
	if _, q, err := w.do("dev-start", w.a, askNo, devArgs{Name: "web"}); err == nil || q == nil || w.started() != 0 {
		t.Errorf("asked %+v, %v, started %d times", q, err, w.started())
	}
}

// What's kept of a server can't have InOut close a tab that isn't its own.
func TestStopClosesOnlyTheServersTab(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	other := devservers.Entry{Name: "worker", Command: []string{"sleep", "120"}}
	w.must("dev-add", w.a, devArgs{Name: "worker", Entry: &other})
	w.must("dev-start", w.a, devArgs{Name: "worker"})
	worker, _ := w.srv.dev.run(w.project, "worker")
	for _, tab := range []string{w.b, worker.Tab} {
		for _, op := range []string{"dev-stop", "dev-restart"} {
			w.srv.dev.change(func(d *devSaved) {
				d.Runs[w.project]["web"] = &devRun{Tab: tab, Entry: w.entry(), Dir: w.repo}
			})
			w.do(op, w.a, askYes, devArgs{Name: "web"})
			if w.ts.Get(tab) == nil || w.ts.closingDown(tab) {
				t.Fatalf("%s closed a tab that isn't web's", op)
			}
		}
	}
}

// The question shows the folder so that no two look the same.
func TestTheQuestionShowsWhatCantBeSeen(t *testing.T) {
	w := devWorldWith(t)
	for _, name := range []string{"site\u3164", "site\u2800", "site\ufe0f", "s\u0456te", "si  te"} {
		dir := filepath.Join(t.TempDir(), name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
		e := w.entry()
		_, q, _ := w.do("dev-add", w.a, askNo, devArgs{Name: "web", Cwd: dir, Entry: &e})
		if q == nil || !strings.Contains(q.Body, `\`) || strings.Contains(q.Body, name) {
			t.Errorf("%q: asked %+v", name, q)
		}
	}
}

// With its folder gone it isn't started, there or anywhere else.
func TestAServerWhoseFolderHasGone(t *testing.T) {
	w := devWorldWith(t)
	gone := filepath.Join(w.dir, "gone")
	key := w.project + "/web"
	if tab, err := w.ts.Open("", Opening{Kind: "command", Project: w.project, Server: key, Cwd: gone, Name: "web", Argv: []string{"sleep", "120"}}); err == nil {
		t.Errorf("it was started in %s", tab.Record.Cwd)
	}
	if rec := restartRecord(store.TabRecord{ID: "x", Kind: "command", Server: key, Cwd: gone}); rec.Cwd != gone {
		t.Errorf("a reload would run it in %s", rec.Cwd)
	}
	if _, err := w.ts.launchOnce(store.TabRecord{ID: newID(), Kind: "command", Server: key, Cwd: gone, Argv: []string{"sleep", "120"}}, ""); err == nil {
		t.Error("it was launched")
	}
}

// A yes is kept when the port turns out to be taken.
func TestAYesOutlivesATakenPort(t *testing.T) {
	w := devWorldWith(t)
	if err := devservers.Write(devListFile(w.project), []devservers.Entry{w.entry()}); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "localhost:"+strconv.Itoa(w.port))
	if err != nil {
		t.Fatal(err)
	}
	if _, q, err := w.do("dev-start", w.a, askYes, devArgs{Name: "web"}); err == nil || q == nil {
		t.Errorf("asked %+v, %v", q, err)
	}
	ln.Close()
	if _, q, err := w.do("dev-start", w.a, askNo, devArgs{Name: "web"}); err != nil || q != nil {
		t.Errorf("asked again: %+v, %v", q, err)
	}
}

// What's kept is only believed where it could have been written by InOut.
func TestWhatsKeptIsChecked(t *testing.T) {
	w := devWorldWith(t)
	bad := w.entry()
	bad.Command = append(bad.Command, "\u3164")
	raw, _ := json.Marshal(map[string]any{
		"agreed": map[string]any{w.project: map[string]any{"web": map[string]any{"entry": bad, "folders": []string{w.repo}}}},
		"runs":   map[string]any{w.project: map[string]any{"web": devRun{Tab: w.b, Entry: devservers.Entry{Name: "other"}}}},
	})
	if err := os.WriteFile(devStateFile(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	w.srv.dev.load()
	if _, ok := w.srv.dev.run(w.project, "web"); ok || !reflect.ValueOf(w.srv.dev.saved.Agreed[w.project]).IsZero() && len(w.srv.dev.saved.Agreed[w.project]) > 0 {
		t.Errorf("kept %+v", w.srv.dev.saved)
	}
}

// A program in the user's shell, such as a Makefile's, can add one too, so what
// it adds is shown whoever's shell it's in.
func TestAddingIsAlwaysAsked(t *testing.T) {
	w := devWorldWith(t)
	e := w.entry()
	if _, q, err := w.do("dev-add", w.usersShell(), askNo, devArgs{Name: "web", Entry: &e}); err == nil || q == nil {
		t.Errorf("asked %+v, %v", q, err)
	}
	if list, _ := w.srv.devServers(w.project); len(list) != 0 {
		t.Errorf("it's on the list: %+v", list)
	}
}

// One the user started is theirs to lose.
func TestTheUsersOwnServerIsAskedAbout(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.usersShell(), devArgs{Name: "web"})
	for _, op := range []string{"dev-stop", "dev-restart"} {
		if _, q, err := w.do(op, w.a, askNo, devArgs{Name: "web"}); err == nil || q == nil || !strings.Contains(q.Body, "you") || !strings.Contains(q.Body, "Using it now") {
			t.Errorf("%s: asked %+v, %v", op, q, err)
		}
	}
	w.must("dev-restart", w.a, devArgs{Name: "web"})
	if _, q, err := w.do("dev-stop", w.a, askNo, devArgs{Name: "web"}); err == nil || q == nil {
		t.Errorf("after a restart: asked %+v, %v", q, err)
	}
}

// A main agent may close any tab, but not a server's from under those using it,
// whatever it says the user said.
func TestClosingAServersTabIsAskedAbout(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	run, _ := w.srv.dev.run(w.project, "web")
	main := w.session("Harness")
	w.ts.update(main, func(r *store.TabRecord) bool { r.Role = roles.Harness; return true })
	raw, _ := json.Marshal(map[string]string{"id": run.Tab, "confirmed": "yes, close it"})
	m := protocol.Message{Op: "close-tab", Caller: main, Args: raw}
	var asked *questionArgs
	answer := askNo
	ask := func(q questionArgs) (string, error) { asked = &q; return answer, nil }
	if _, err := w.srv.callOrAsk(m, ask); err == nil || asked == nil || !strings.Contains(asked.Body, "Tag filter") {
		t.Errorf("asked %+v, %v", asked, err)
	}
	if w.ts.Get(run.Tab) == nil || w.ts.closingDown(run.Tab) {
		t.Fatal("it was closed")
	}
	answer = askYes
	if _, err := w.srv.callOrAsk(m, ask); err != nil {
		t.Errorf("after a yes: %v", err)
	}
}

// Those using it still do once it has ended by itself and is started again, and
// under the id a reopened session has.
func TestUsersAreKept(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	w.srv.dev.change(func(d *devSaved) {
		r := d.Runs[w.project]["web"]
		r.Tab, r.Ended, r.How = "gone", true, "status 1"
		r.Entry.Port = 0
	})
	for _, tab := range w.ts.Listed() {
		if tab.Record.Server != "" {
			w.ts.Close(tab.Record.ID)
			eventually(t, busy, "it to go", func() bool { return w.ts.ended(tab.Record.ID) })
		}
	}
	w.must("dev-start", w.b, devArgs{Name: "web"})
	run, _ := w.srv.dev.run(w.project, "web")
	if got := w.srv.devOthers(run, w.b, false); len(got) != 1 || got[0] != "Tag filter" {
		t.Errorf("others are %q", got)
	}
}

// A server's tab stays with its project, or archiving another would close it.
func TestAServersTabStaysInItsProject(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.a, devArgs{Name: "web"})
	p, err := w.srv.work.Create("Menu app", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	run, _ := w.srv.dev.run(w.project, "web")
	for _, to := range []string{p.ID, ""} {
		if _, err := w.srv.moveTab(run.Tab, to); err == nil {
			t.Errorf("it was moved to %q", to)
		}
	}
}

// A restart that can't start it again leaves those who used it as its users.
func TestAFailedRestartKeepsTheUsers(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.b, devArgs{Name: "web"})
	w.isUp(w.b)
	taken := make(chan net.Listener, 1)
	go func() { // something else takes the port as it's let go of
		for late := time.Now().Add(busy); time.Now().Before(late); time.Sleep(time.Millisecond) {
			if ln, err := net.Listen("tcp", "localhost:"+strconv.Itoa(w.port)); err == nil {
				taken <- ln
				return
			}
		}
		close(taken)
	}()
	if _, _, err := w.do("dev-restart", w.a, askYes, devArgs{Name: "web"}); err == nil {
		t.Skip("the server had the port back first")
	}
	if ln := <-taken; ln != nil {
		ln.Close()
	}
	w.must("dev-start", w.a, devArgs{Name: "web"})
	if _, q, err := w.do("dev-stop", w.a, askNo, devArgs{Name: "web"}); err == nil || q == nil || !strings.Contains(q.Body, "Photo upload") {
		t.Errorf("asked %+v, %v", q, err)
	}
	// One that was stopped for good starts with nobody.
	w.must("dev-stop", w.a, devArgs{Name: "web"})
	w.must("dev-start", w.a, devArgs{Name: "web"})
	if _, q, err := w.do("dev-stop", w.a, askNo, devArgs{Name: "web"}); err != nil || q != nil {
		t.Errorf("after a stop: asked %+v, %v", q, err)
	}
}

// Who uses one InOut lost track of isn't known, so it's asked about.
func TestOneWithNothingNotedIsAskedAbout(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.b, devArgs{Name: "web"})
	run, _ := w.srv.dev.run(w.project, "web")
	forget := func() { w.srv.dev.change(func(d *devSaved) { delete(d.Runs, w.project) }) }
	forget()
	main := w.session("Harness")
	w.ts.update(main, func(r *store.TabRecord) bool { r.Role = roles.Harness; return true })
	raw, _ := json.Marshal(map[string]string{"id": run.Tab})
	var asked *questionArgs
	if _, err := w.srv.callOrAsk(protocol.Message{Op: "close-tab", Caller: main, Args: raw}, func(q questionArgs) (string, error) { asked = &q; return askNo, nil }); err == nil || asked == nil {
		t.Errorf("closing it: asked %+v, %v", asked, err)
	}
	forget()
	if _, q, err := w.do("dev-stop", w.a, askNo, devArgs{Name: "web"}); err == nil || q == nil {
		t.Errorf("stopping it: asked %+v, %v", q, err)
	}
}

// pluginPage is a plugin's page open over tab.
func (w *devWorld) pluginPage(tab string) string {
	w.t.Helper()
	page, err := w.ts.New("command", w.dir, "Recipe ideas", []string{"sleep", "120"})
	if err != nil {
		w.t.Fatal(err)
	}
	w.ts.update(page.Record.ID, func(r *store.TabRecord) bool {
		r.ProjectID, r.FloatOf, r.Space = w.project, tab, "ideas"
		return true
	})
	return page.Record.ID
}

// What a plugin's page adds or starts is asked about, as anyone's is.
func TestAPluginsPageIsAskedAboutAServer(t *testing.T) {
	w := devWorldWith(t)
	page := w.pluginPage(w.a)
	e := w.entry()
	if _, q, err := w.do("dev-add", page, askNo, devArgs{Name: "web", Entry: &e}); err == nil || q == nil {
		t.Errorf("adding: asked %+v, %v", q, err)
	}
	if err := devservers.Write(devListFile(w.project), []devservers.Entry{e}); err != nil {
		t.Fatal(err)
	}
	if _, q, err := w.do("dev-start", page, askNo, devArgs{Name: "web"}); err == nil || q == nil || w.started() != 0 {
		t.Errorf("starting: asked %+v, %v", q, err)
	}
}

// Nor is a page the user, whose own server it would stop.
func TestAPluginsPageDoesntStopTheUsersServer(t *testing.T) {
	w := devWorldWith(t)
	w.add()
	w.must("dev-start", w.usersShell(), devArgs{Name: "web"})
	page := w.pluginPage(w.a)
	for _, op := range []string{"dev-stop", "dev-restart"} {
		if _, q, err := w.do(op, page, askNo, devArgs{Name: "web"}); err == nil || q == nil || !strings.Contains(q.Body, "you") {
			t.Errorf("%s: asked %+v, %v", op, q, err)
		}
	}
}
