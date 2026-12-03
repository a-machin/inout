package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

func TestTabFails(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	const usage = "inout tab: usage: inout tab new [--under] [--claude <prompt>] [--label <name>] [--cwd <dir>] [--group <name>]\n"
	in := map[string]string{"INOUT_TAB_ID": "3"}
	for name, tc := range map[string]struct {
		args []string
		env  map[string]string
		err  error
		want string
	}{
		"no command":     {nil, in, nil, usage},
		"other command":  {[]string{"close"}, in, nil, usage},
		"unknown flag":   {[]string{"new", "--float"}, in, nil, "inout tab: don't know --float\n"},
		"missing value":  {[]string{"new", "--label"}, in, nil, usage},
		"cwd not there":  {[]string{"new", "--cwd", "/no/such/dir"}, in, nil, "inout tab: no folder at /no/such/dir\n"},
		"cwd is a file":  {[]string{"new", "--cwd", file}, in, nil, "inout tab: no folder at " + file + "\n"},
		"no tab":         {[]string{"new"}, map[string]string{}, nil, "inout tab: not running in an InOut tab, so there's no tab bar to open it in\n"},
		"floatterm tab":  {[]string{"new"}, map[string]string{"INOUT_TAB_ID": "3", "FLOATTERM_TAB_ID": "2"}, nil, "inout tab: not running in an InOut tab, so there's no tab bar to open it in\n"},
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

func TestGotoFails(t *testing.T) {
	in := map[string]string{"INOUT_TAB_ID": "3"}
	for name, tc := range map[string]struct {
		args []string
		env  map[string]string
		err  error
		want string
	}{
		"no id":          {nil, in, nil, "inout goto: give a tab id: inout goto <id>\n"},
		"two ids":        {[]string{"a", "b"}, in, nil, "inout goto: give a tab id: inout goto <id>\n"},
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
