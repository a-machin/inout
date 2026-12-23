package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/client"
)

// The flags become the new-tab op's arguments, and the new tab's id is printed.
func TestTabNewFlags(t *testing.T) {
	dir := t.TempDir()
	real, _ := filepath.EvalSymlinks(dir)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"plain":        {[]string{"new"}, `{"kind":"shell"}`},
		"under":        {[]string{"new", "--under"}, `{"kind":"shell","under":true}`},
		"label":        {[]string{"new", "--label", "logs"}, `{"kind":"shell","name":"logs"}`},
		"group":        {[]string{"new", "--group", "deploy"}, `{"kind":"shell","group":"deploy"}`},
		"cwd resolved": {[]string{"new", "--cwd", link}, `{"kind":"shell","cwd":"` + real + `"}`},
		"claude": {[]string{"new", "--under", "--claude", "-v \"quoted\"\nnext line", "--label", "fix"},
			`{"kind":"claude","prompt":"-v \"quoted\"\nnext line","name":"fix","under":true}`},
		"agent": {[]string{"new", "--agent", "codex", "--label", "fix"}, `{"kind":"agent","name":"fix","agent":"codex"}`},
		"agent and all": {[]string{"new", "--prompt", "-v\nnext", "--model", "m", "--agent", "codex"},
			`{"kind":"agent","prompt":"-v\nnext","agent":"codex","model":"m"}`},
		"default agent":    {[]string{"new", "--prompt", "go"}, `{"kind":"agent","prompt":"go"}`},
		"claude and model": {[]string{"new", "--model", "opus", "--claude", "go"}, `{"kind":"claude","prompt":"go","model":"opus"}`},
		"claude no prompt": {[]string{"new", "--claude", ""}, `{"kind":"claude"}`},
	} {
		t.Run(name, func(t *testing.T) {
			calls := answering(t, "4f2a", nil)
			var out, errOut bytes.Buffer
			if code := Tab(tc.args, &out, &errOut, inTab); code != 0 {
				t.Fatalf("exit %d, stderr %q", code, errOut.String())
			}
			if out.String() != "4f2a\n" || errOut.Len() != 0 {
				t.Fatalf("stdout %q, stderr %q", out.String(), errOut.String())
			}
			if len(*calls) != 1 || (*calls)[0].op != "new-tab" || (*calls)[0].caller != "3" || string((*calls)[0].args) != tc.want {
				t.Fatalf("calls %+v, want new-tab from 3 with %s", *calls, tc.want)
			}
		})
	}
}

// What the agent couldn't be given goes to stderr, so stdout is only the id.
func TestTabNewSaysWhatTheAgentCouldntBeGiven(t *testing.T) {
	answering(t, "4f2a\nAider can't be started with a message, so it wasn't.", nil)
	var out, errOut bytes.Buffer
	if code := Tab([]string{"new", "--agent", "aider", "--prompt", "go"}, &out, &errOut, inTab); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if out.String() != "4f2a\n" || errOut.String() != "inout tab: Aider can't be started with a message, so it wasn't.\n" {
		t.Fatalf("stdout %q, stderr %q", out.String(), errOut.String())
	}
}

func TestTabFails(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	in := map[string]string{"INOUT_TAB_ID": "3"}
	for name, tc := range map[string]struct {
		args []string
		env  map[string]string
		err  error
		want string
	}{
		"cwd not there":  {[]string{"new", "--cwd", "/no/such/dir"}, in, nil, "inout tab: no folder at /no/such/dir\n"},
		"cwd is a file":  {[]string{"new", "--cwd", file}, in, nil, "inout tab: no folder at " + file + "\n"},
		"no tab":         {[]string{"new"}, map[string]string{}, nil, "inout tab: not running in an InOut tab, so there's no window to open it in\n"},
		"floatterm tab":  {[]string{"new"}, map[string]string{"INOUT_TAB_ID": "3", "FLOATTERM_TAB_ID": "2"}, nil, "inout tab: not running in an InOut tab, so there's no window to open it in\n"},
		"no server":      {[]string{"new"}, in, fmt.Errorf("%w (dial)", client.ErrNoServer), "inout tab: InOut didn't answer\n"},
		"too slow":       {[]string{"new"}, in, context.DeadlineExceeded, "inout tab: InOut didn't answer\n"},
		"server refused": {[]string{"new"}, in, errors.New("no tab has the id 3"), "inout tab: no tab has the id 3\n"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := answering(t, "", tc.err)
			var out, errOut bytes.Buffer
			if code := Tab(tc.args, &out, &errOut, envOf(tc.env)); code != 1 {
				t.Fatalf("exit %d", code)
			}
			if errOut.String() != tc.want || out.Len() != 0 {
				t.Fatalf("stdout %q, stderr %q, want %q", out.String(), errOut.String(), tc.want)
			}
			if tc.err == nil && len(*calls) != 0 {
				t.Fatalf("called the server: %+v", *calls)
			}
		})
	}
}

// A mistake in how tab is run prints the usage of tab (or tab new), points
// at inout help and exits 2, without calling the server.
func TestTabUsageErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		why  string
		with string
	}{
		"no command":    {nil, "", "usage: inout tab new "},
		"other command": {[]string{"close"}, "inout tab: don't know close\n", "usage: inout tab new "},
		"unknown flag":  {[]string{"new", "--float"}, "inout tab new: don't know --float\n", "  --label <name>  "},
		"missing value": {[]string{"new", "--label"}, "inout tab new: --label needs a value\n", "  --label <name>  "},
	} {
		t.Run(name, func(t *testing.T) {
			calls := answering(t, "", nil)
			var out, errOut bytes.Buffer
			if code := Tab(tc.args, &out, &errOut, inTab); code != 2 {
				t.Fatalf("exit %d", code)
			}
			got := errOut.String()
			if out.Len() != 0 || !strings.HasPrefix(got, tc.why) || !strings.Contains(got, tc.with) ||
				!strings.HasSuffix(got, "Run \"inout help\" to list every command.\n") || len(*calls) != 0 {
				t.Fatalf("stdout %q, stderr %q, calls %v", out.String(), got, *calls)
			}
		})
	}
}

// tab new --help (or -h) lists every flag the parser takes, with one
// example, exits 0 and doesn't call the server, even outside an InOut tab.
func TestTabNewHelp(t *testing.T) {
	for _, args := range [][]string{{"new", "--help"}, {"new", "-h"}, {"new", "--label", "x", "--help"}} {
		calls := answering(t, "", nil)
		var out, errOut bytes.Buffer
		if code := Tab(args, &out, &errOut, envOf(nil)); code != 0 || errOut.Len() != 0 || len(*calls) != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, errOut.String())
		}
		for _, f := range tabNewFlags {
			if !strings.Contains(out.String(), f.label()) || !strings.Contains(out.String(), f.what) {
				t.Errorf("%v: help has no %q:\n%s", args, f.label(), out.String())
			}
		}
		if !strings.Contains(out.String(), `inout tab new --under --claude "Review the plan in docs/plan.md" --label "Plan review"`) ||
			!strings.Contains(out.String(), `inout tab new --cwd ~/project --label "Logs"`) {
			t.Errorf("%v: no examples:\n%s", args, out.String())
		}
	}
	var out, errOut bytes.Buffer
	if code := Tab([]string{"--help"}, &out, &errOut, envOf(nil)); code != 0 || !strings.Contains(out.String(), "--group") {
		t.Fatalf("tab --help: exit %d, %q", code, out.String())
	}
}

// Every flag in the table is one Tab parses, and it takes the value whole.
func TestTabFlagsInTheTableAreParsed(t *testing.T) {
	for _, f := range tabNewFlags {
		calls := answering(t, "7", nil)
		args := []string{"new", f.name}
		if f.value != "" {
			args = append(args, "--odd value")
		}
		if f.name == "--cwd" {
			args[2] = t.TempDir()
		}
		var out, errOut bytes.Buffer
		if code := Tab(args, &out, &errOut, inTab); code != 0 || len(*calls) != 1 {
			t.Errorf("%s: exit %d, stderr %q", f.name, code, errOut.String())
		}
	}
}

func TestGoto(t *testing.T) {
	calls := answering(t, "ok", nil)
	var out, errOut bytes.Buffer
	if code := Goto([]string{"9c1e"}, &out, &errOut, inTab); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if out.String() != "ok\n" || len(*calls) != 1 || (*calls)[0].op != "goto" || (*calls)[0].caller != "3" ||
		string((*calls)[0].args) != `{"id":"9c1e"}` {
		t.Fatalf("stdout %q, calls %+v", out.String(), *calls)
	}
}

func TestGotoUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{"no id": nil, "two ids": {"a", "b"}} {
		var out, errOut bytes.Buffer
		if code := Goto(args, &out, &errOut, inTab); code != 2 || out.Len() != 0 ||
			!strings.HasPrefix(errOut.String(), "inout goto: give a tab id: inout goto <id>\nusage: inout goto <id>\n") {
			t.Errorf("%s: exit %d, stderr %q", name, code, errOut.String())
		}
	}
}

func TestGotoFails(t *testing.T) {
	in := map[string]string{"INOUT_TAB_ID": "3"}
	for name, tc := range map[string]struct {
		args []string
		env  map[string]string
		err  error
		want string
	}{
		"no tab":         {[]string{"a"}, map[string]string{}, nil, "inout goto: not running in an InOut tab, so there's no window to switch\n"},
		"floatterm tab":  {[]string{"a"}, map[string]string{"INOUT_TAB_ID": "3", "FLOATTERM_TAB_ID": "2"}, nil, "inout goto: not running in an InOut tab, so there's no window to switch\n"},
		"no server":      {[]string{"a"}, in, fmt.Errorf("%w (dial)", client.ErrNoServer), "inout goto: InOut didn't answer\n"},
		"no such tab":    {[]string{"a"}, in, errors.New("no tab has the id a"), "inout goto: no tab has the id a\n"},
		"no window open": {[]string{"a"}, in, errors.New("no InOut window is open"), "inout goto: no InOut window is open\n"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := answering(t, "", tc.err)
			var out, errOut bytes.Buffer
			if code := Goto(tc.args, &out, &errOut, envOf(tc.env)); code != 1 {
				t.Fatalf("exit %d", code)
			}
			if errOut.String() != tc.want || out.Len() != 0 {
				t.Fatalf("stdout %q, stderr %q, want %q", out.String(), errOut.String(), tc.want)
			}
			if tc.err == nil && len(*calls) != 0 {
				t.Fatalf("called the server: %+v", *calls)
			}
		})
	}
}

func TestNotesPath(t *testing.T) {
	calls := answering(t, "/work/.nvim/fterm/notes/20261203-ab12.md", nil)
	var out, errOut bytes.Buffer
	if code := NotesPath(nil, &out, &errOut, inTab); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if out.String() != "/work/.nvim/fterm/notes/20261203-ab12.md\n" || len(*calls) != 1 || (*calls)[0].op != "notes-path" || (*calls)[0].caller != "3" {
		t.Fatalf("stdout %q, calls %+v", out.String(), *calls)
	}
}

func TestNotesPathFails(t *testing.T) {
	const notInTab = "inout notes-path: not running in an InOut tab, so there are no notes\n"
	for name, tc := range map[string]struct {
		env  map[string]string
		err  error
		want string
	}{
		"no tab":        {map[string]string{}, nil, notInTab},
		"floatterm tab": {map[string]string{"INOUT_TAB_ID": "3", "FLOATTERM_TAB_ID": "2"}, nil, notInTab},
		"no server":     {map[string]string{"INOUT_TAB_ID": "3"}, fmt.Errorf("%w (dial)", client.ErrNoServer), "inout notes-path: InOut didn't answer\n"},
	} {
		t.Run(name, func(t *testing.T) {
			answering(t, "", tc.err)
			var out, errOut bytes.Buffer
			if code := NotesPath(nil, &out, &errOut, envOf(tc.env)); code != 1 {
				t.Fatalf("exit %d", code)
			}
			if errOut.String() != tc.want || out.Len() != 0 {
				t.Fatalf("stdout %q, stderr %q, want %q", out.String(), errOut.String(), tc.want)
			}
		})
	}
}
