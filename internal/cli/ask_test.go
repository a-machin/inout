package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/improve/repo"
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
		got, err := agreed("", question{Title: "Go?"}, tc.terminal)
		if got != tc.want || (err == nil) != (tc.wrong == "") || err != nil && !strings.Contains(err.Error(), tc.wrong) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	inWindow(t, "")
	call = func(context.Context, string, string, any, any) error {
		return errors.New("the server doesn't know the call \"ask\"")
	}
	if yes, err := agreed("", question{}, never); yes || err == nil {
		t.Errorf("an older InOut: %v, %v", yes, err)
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
