package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/improve/repo"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
)

// inWindow stands in for InOut's window: it gives answer to every question,
// "" for no InOut running, and keeps the questions.
func inWindow(t *testing.T, answer string) *[]question {
	t.Helper()
	was, wasTerminal := call, stdinIsTerminal
	t.Cleanup(func() { call, stdinIsTerminal = was, wasTerminal })
	stdinIsTerminal = func() bool { return true }
	var asked []question
	call = func(ctx context.Context, op, caller string, args, out any) error {
		if op != "ask" {
			return was(ctx, op, caller, args, out)
		}
		asked = append(asked, args.(question))
		if answer == "" {
			return client.ErrNoServer
		}
		return json.Unmarshal([]byte(`"`+answer+`"`), out)
	}
	return &asked
}

func TestAgreed(t *testing.T) {
	t.Setenv("INOUT_SOCKET", "")
	terminalSays := func(yes bool) func() bool { return func() bool { return yes } }
	never := func() bool { t.Error("asked in the terminal"); return true }
	for name, tc := range map[string]struct {
		answer   string
		terminal func() bool
		noTerm   bool
		want     bool
		wrong    string
	}{
		"yes in the window":        {"yes", never, false, true, ""},
		"no in the window":         {"no", never, false, false, ""},
		"no answer":                {"", nil, true, false, "InOut has to be open"},
		"late":                     {"late", never, false, false, "nobody answered"},
		"no window, a terminal":    {"nobody", terminalSays(true), false, true, ""},
		"no window, no terminal":   {"nobody", never, true, false, "InOut has to be open"},
		"no window, not to ask":    {"nobody", nil, false, false, "InOut has to be open"},
		"no server, no terminal":   {"", never, true, false, "InOut has to be open"},
		"no server, terminal's no": {"", terminalSays(false), false, false, ""},
	} {
		inWindow(t, tc.answer)
		if tc.noTerm {
			stdinIsTerminal = func() bool { return false }
		}
		got, err := agreed(context.Background(), "", question{Title: "Go?"}, tc.terminal)
		if got != tc.want || (err == nil) != (tc.wrong == "") || err != nil && !strings.Contains(err.Error(), tc.wrong) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	inWindow(t, "")
	call = func(context.Context, string, string, any, any) error {
		return errors.New("the server doesn't know the call \"ask\"")
	}
	if yes, err := agreed(context.Background(), "", question{}, never); yes || err == nil {
		t.Errorf("an older InOut: %v, %v", yes, err)
	}
}

// A terminal in one of InOut's tabs may be one an agent types in.
func TestATabsTerminalAgreesToNothing(t *testing.T) {
	always := func() bool { return true }
	for _, answer := range []string{"", "nobody"} {
		inWindow(t, answer)
		t.Setenv("INOUT_SOCKET", "")
		if yes, err := agreed(context.Background(), "t1", question{}, always); yes || !errors.Is(err, errNobodyToAsk) {
			t.Errorf("%q in a tab: %v, %v", answer, yes, err)
		}
		t.Setenv("INOUT_SOCKET", "/none")
		if yes, err := agreed(context.Background(), "", question{}, always); yes || !errors.Is(err, errNobodyToAsk) {
			t.Errorf("%q with a socket given: %v, %v", answer, yes, err)
		}
	}
}

func TestStoppingACommandStopsItsQuestion(t *testing.T) {
	t.Setenv("INOUT_SOCKET", "")
	inWindow(t, "")
	call = func(ctx context.Context, _, _ string, _, _ any) error {
		<-ctx.Done()
		return errors.New("the server didn't answer ask in time")
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if yes, err := agreed(ctx, "", question{}, nil); yes || !errors.Is(err, errStopped) {
		t.Errorf("waiting on the window: %v, %v", yes, err)
	}
	inWindow(t, "")
	ctx, stop = context.WithCancel(context.Background())
	if yes, err := agreed(ctx, "", question{}, func() bool { stop(); select {} }); yes || !errors.Is(err, errStopped) {
		t.Errorf("waiting on the terminal: %v, %v", yes, err)
	}
}

// What changes while the question is up isn't lost or let in.
func TestPluginInstallAfterALongWait(t *testing.T) {
	pluginEnv(t)
	dir := pluginFiles{id: "tally"}.folder(t)
	inWindow(t, "yes")
	whileAsked := func(do func()) {
		answer := call
		call = func(ctx context.Context, op, caller string, args, out any) error {
			if op == "ask" {
				do()
			}
			return answer(ctx, op, caller, args, out)
		}
	}
	yes := call
	whileAsked(func() {
		reg := installed(t)
		reg.Put("other", plugin.Installed{Source: "/made/up", Enabled: true})
		if err := plugin.SaveRegistry(paths.PluginsFile(), reg); err != nil {
			t.Fatal(err)
		}
	})
	if code, _, errOut := runPluginAsIs(t, "", "install", dir, "--yes"); code != 0 {
		t.Fatalf("exit %d, %s", code, errOut)
	}
	if ids := installed(t).IDs; len(ids) != 2 {
		t.Errorf("installed: %v, want the one from meanwhile too", ids)
	}

	pluginEnv(t)
	dir = pluginFiles{id: "tally"}.folder(t)
	call = yes
	whileAsked(func() {
		f, err := os.OpenFile(filepath.Join(dir, plugin.ManifestFile), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString("\n[[commands]]\nid = \"tally.more\"\ntitle = \"Tally: more\"\n"); err != nil {
			t.Fatal(err)
		}
	})
	if code, _, errOut := runPluginAsIs(t, "", "install", dir, "--yes"); code != 1 || !strings.Contains(errOut, "changed while you were being asked") || len(installed(t).IDs) != 0 {
		t.Errorf("one that changed: exit %d, %s", code, errOut)
	}
}

// --yes answers nothing: a new plugin waits for the window.
func TestPluginInstallYesStillAsks(t *testing.T) {
	pluginEnv(t)
	dir := pluginFiles{id: "tally"}.folder(t)
	asked := inWindow(t, "no")
	code, out, _ := runPluginAsIs(t, "y\n", "install", dir, "--yes")
	if code != 0 || !strings.Contains(out, "Nothing changed.") || len(installed(t).IDs) != 0 {
		t.Fatalf("exit %d, %s", code, out)
	}
	if len(*asked) != 1 || (*asked)[0].Title != "Install the plugin Tally 0.1.0?" || !strings.Contains((*asked)[0].Body, "type into a tab") || !strings.Contains((*asked)[0].Body, dir) {
		t.Fatalf("asked %+v", *asked)
	}
	// The box wraps a long line, so each one says where it starts.
	if body := (*asked)[0].Body; !strings.Contains(body, "\n- tabs.read: see tab records, ") || !strings.Contains(body, "\n- tabs.read-screen: read a tab's screen") {
		t.Errorf("the permissions aren't a list in %q", body)
	}
	inWindow(t, "")
	if code, _, errOut := runPluginAsIs(t, "y\n", "install", dir, "--yes"); code != 1 || !strings.Contains(errOut, "InOut has to be open") {
		t.Fatalf("with no InOut: exit %d, %s", code, errOut)
	}
	inWindow(t, "yes")
	if code, _, errOut := runPluginAsIs(t, "", "install", dir); code != 0 || len(installed(t).IDs) != 1 {
		t.Fatalf("a yes: exit %d, %s", code, errOut)
	}
}

func TestImproveApplyAsks(t *testing.T) {
	home := improveHome(t)
	s, err := repo.Open().StartRun(context.Background(), time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(s.Tree, ".claude/CLAUDE.md"), strings.Repeat("line\n", 30)+"last\n")
	if out, err := exec.Command("git", "-C", s.Tree, "commit", "-qam", "x").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	asked := inWindow(t, "no")
	code, out, errOut := runImproveAsIs("apply", "2026-W52", "--all")
	if code != 1 || out != "" || !strings.Contains(errOut, "the answer was no") {
		t.Errorf("a no: exit %d, %q, %q", code, out, errOut)
	}
	if got, _ := os.ReadFile(home + "/.claude/CLAUDE.md"); strings.Contains(string(got), "last") {
		t.Error("the file was changed")
	}
	if len(*asked) != 1 || (*asked)[0].Title != "Apply 1 change to your instruction files?" || !strings.Contains((*asked)[0].Body, ".claude/CLAUDE.md: 1 change") || (*asked)[0].Page != improvementsTab {
		t.Fatalf("asked %+v", *asked)
	}
	// A change that can't be made isn't asked about.
	if code, _, _ := runImproveAsIs("apply", "2026-W52", "--hunks", "x:9"); code != 1 || len(*asked) != 1 {
		t.Errorf("one that isn't there: exit %d, asked %d times", code, len(*asked))
	}
	inWindow(t, "yes")
	if code, out, errOut := runImproveAsIs("apply", "2026-W52", "--all"); code != 0 || !strings.Contains(out, "accepted 1") {
		t.Errorf("a yes: exit %d, %q, %q", code, out, errOut)
	}
}

// InOut going away while it asks isn't a no.
func TestInOutStoppingIsNotANo(t *testing.T) {
	inWindow(t, "")
	call = func(context.Context, string, string, any, any) error {
		return fmt.Errorf("the server didn't answer ask: %w", io.EOF)
	}
	if yes, err := agreed(context.Background(), "", question{}, nil); yes || err == nil || !strings.Contains(err.Error(), "InOut stopped") {
		t.Errorf("%v, %v", yes, err)
	}
}

// Stopping at the first of several plugins stops, and doesn't go on to ask
// about the next.
func TestStoppingAPluginInstallStopsThemAll(t *testing.T) {
	pluginEnv(t)
	lock := map[string]plugin.Locked{}
	for _, id := range []string{"tally", "tempo"} {
		repo := newRepo(t, pluginFiles{id: id})
		lock[id] = plugin.Locked{URL: repo.url(), Tag: "v0.1.0", Commit: git(t, repo.work, "rev-parse", "HEAD")}
	}
	if err := plugin.SaveLock(paths.PluginsLock(), lock); err != nil {
		t.Fatal(err)
	}
	inWindow(t, "")
	asked := 0
	call = func(ctx context.Context, op, _ string, _, _ any) error {
		if op != "ask" {
			return client.ErrNoServer
		}
		if asked++; asked == 1 {
			syscall.Kill(os.Getpid(), syscall.SIGTERM)
		}
		select {
		case <-ctx.Done():
		case <-time.After(10 * time.Second):
		}
		return errors.New("the server didn't answer ask in time")
	}
	if code, _, errOut := runPluginAsIs(t, "", "install", "--yes"); code != 1 || asked != 1 || !strings.Contains(errOut, "stopped before it was answered") {
		t.Errorf("exit %d, asked %d times, %s", code, asked, errOut)
	}
	if left, _ := filepath.Glob(filepath.Join(paths.Plugins(), ".clone-*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

// An update's question only names what's new, so a yes to it isn't one to
// installing it afresh.
func TestAnUpdateRemovedMeanwhileIsAskedAgain(t *testing.T) {
	pluginEnv(t)
	inWindow(t, "yes")
	yes := call
	old := pluginFiles{id: "tally", perms: `["tabs.read"]`}.folder(t)
	if code, _, errOut := runPluginAsIs(t, "", "install", old, "--yes"); code != 0 {
		t.Fatalf("exit %d, %s", code, errOut)
	}
	call = func(ctx context.Context, op, caller string, args, out any) error {
		if op == "ask" {
			if err := plugin.SaveRegistry(paths.PluginsFile(), plugin.Registry{}); err != nil {
				t.Fatal(err)
			}
		}
		return yes(ctx, op, caller, args, out)
	}
	code, _, errOut := runPluginAsIs(t, "", "install", pluginFiles{id: "tally"}.folder(t), "--yes")
	if code != 1 || !strings.Contains(errOut, "changed while you were being asked") || len(installed(t).IDs) != 0 {
		t.Errorf("exit %d, %s", code, errOut)
	}
}

// A command's title that begins as a permission does is still said as it is.
func TestBulletedKeepsACommandsTitle(t *testing.T) {
	got := bulleted("It asks to:\n  tabs.input       type into a tab\nAgents may run these without asking you:\n  tabs.input wipes the lot")
	if want := "It asks to:\n- tabs.input: type into a tab\nAgents may run these without asking you:\n- tabs.input wipes the lot"; got != want {
		t.Errorf("gave %q, want %q", got, want)
	}
}
