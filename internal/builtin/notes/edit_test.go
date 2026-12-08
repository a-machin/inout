package notes

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// fakeInOut answers every call on a socket of its own with path, as the
// server answers notes-path, and sends each call it got on the channel.
func fakeInOut(t *testing.T, path string) chan protocol.Message {
	t.Helper()
	return fakeInOutFailing(t, path, 0)
}

// fakeInOutFailing is fakeInOut answering its first fails calls "no such
// tab", as the server does while a new tab is still starting.
func fakeInOutFailing(t *testing.T, path string, fails int) chan protocol.Message {
	t.Helper()
	// Under /tmp: a unix socket's path can't be as long as t.TempDir's.
	dir, err := os.MkdirTemp("/tmp", "nt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	t.Setenv("INOUT_SOCKET", sock)
	calls := make(chan protocol.Message, 100)
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			m, err := protocol.NewDecoder(nc).Next()
			if err == nil {
				calls <- m
				data, _ := json.Marshal(path)
				reply := protocol.Message{Type: protocol.TypeReply, Data: data}
				if fails > 0 {
					fails--
					reply = protocol.Message{Type: protocol.TypeReply, Error: "no such tab"}
				}
				protocol.NewEncoder(nc).Send(reply)
			}
			nc.Close()
		}
	}()
	return calls
}

// recordExec swaps the exec for one that keeps the argv it was given.
func recordExec(t *testing.T) *[]string {
	t.Helper()
	var got []string
	old := execProgram
	execProgram = func(argv []string) error {
		got = slices.Clone(argv)
		return nil
	}
	t.Cleanup(func() { execProgram = old })
	return &got
}

func writeSettings(t *testing.T, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(paths.Settings()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.Settings(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestEditProgramArgv(t *testing.T) {
	const note = "/work/.nvim/fterm/notes/20261205-ab12.md"
	for _, tc := range []struct {
		name, settings, editor string
		want                   []string
	}{
		{"the edit setting", `{"edit": ["fake-edit", "-R"]}`, "ed", []string{"fake-edit", "-R", note}},
		{"no settings file", ``, "ed", []string{"nvim", note}},
		{"empty edit, EDITOR", `{"edit": []}`, "code -w", []string{"code", "-w", note}},
		{"empty edit, no EDITOR", `{"edit": []}`, "", []string{"vi", note}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testDirs(t)
			if tc.settings != "" {
				writeSettings(t, tc.settings)
			}
			t.Setenv("EDITOR", tc.editor)
			t.Setenv("INOUT_TAB_ID", "f1")
			calls := fakeInOut(t, note)
			got := recordExec(t)
			var out bytes.Buffer
			if code := editProgram(nil, strings.NewReader(""), &out, &out); code != 0 {
				t.Fatalf("exit %d: %s", code, out.String())
			}
			if !slices.Equal(*got, tc.want) {
				t.Fatalf("ran %q, want %q", *got, tc.want)
			}
			m := <-calls
			if m.Type != protocol.TypeCall || m.Op != "notes-path" || m.Caller != "f1" {
				t.Fatalf("asked %+v", m)
			}
		})
	}
}

// A failure says what went wrong on one line and waits for a key, so the
// float doesn't flash up and vanish.
func TestEditProgramFailureWaitsForAKey(t *testing.T) {
	t.Run("not in a tab", func(t *testing.T) {
		testDirs(t)
		got := recordExec(t)
		in := strings.NewReader("x")
		var out bytes.Buffer
		if code := editProgram(nil, in, &out, &out); code != 1 {
			t.Fatalf("exit %d", code)
		}
		if *got != nil {
			t.Fatalf("ran %q", *got)
		}
		if lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "Press any key") {
			t.Fatalf("said %q", out.String())
		}
		if in.Len() != 0 {
			t.Fatal("it didn't wait for a key")
		}
	})
	t.Run("the edit program won't start", func(t *testing.T) {
		testDirs(t)
		writeSettings(t, `{"edit": ["no-such-editor"]}`)
		t.Setenv("INOUT_TAB_ID", "f1")
		fakeInOut(t, "/n.md")
		old := execProgram
		execProgram = func([]string) error { return errors.New(`"no-such-editor" isn't installed`) }
		t.Cleanup(func() { execProgram = old })
		in := strings.NewReader("x")
		var out bytes.Buffer
		if code := editProgram(nil, in, &out, &out); code != 1 {
			t.Fatalf("exit %d", code)
		}
		if !strings.Contains(out.String(), "no-such-editor") || strings.Count(strings.TrimRight(out.String(), "\n"), "\n") != 0 || in.Len() != 0 {
			t.Fatalf("said %q, left %d unread", out.String(), in.Len())
		}
	})
}

// The Notes tab's program can start before InOut has its tab: it asks
// again until InOut knows it, rather than failing.
func TestEditProgramAsksAgainWhileTabStarts(t *testing.T) {
	testDirs(t)
	writeSettings(t, `{"edit": ["fake-edit"]}`)
	t.Setenv("INOUT_TAB_ID", "f1")
	calls := fakeInOutFailing(t, "/n.md", 3)
	got := recordExec(t)
	var out bytes.Buffer
	if code := editProgram(nil, strings.NewReader(""), &out, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if !slices.Equal(*got, []string{"fake-edit", "/n.md"}) || len(calls) != 4 {
		t.Fatalf("ran %q after %d calls", *got, len(calls))
	}
}

// The editor runs in the folder of the tab the notes belong to, as that
// tab's floating terminal does, not in InOut's folder for the built-in, so
// gf and :! work on the project. A folder that's gone leaves it where it is.
func TestEditProgramRunsInTheTabsFolder(t *testing.T) {
	testDirs(t)
	writeSettings(t, `{"edit": ["fake-edit"]}`)
	t.Setenv("INOUT_TAB_ID", "f1")
	fakeInOut(t, "/n.md")
	start, _ := os.Getwd()
	t.Chdir(start) // put back after the test
	var ranIn string
	old := execProgram
	execProgram = func([]string) error { ranIn, _ = os.Getwd(); return nil }
	t.Cleanup(func() { execProgram = old })

	project := t.TempDir()
	t.Setenv("INOUT_SPACE_DIR", project)
	var out bytes.Buffer
	if code := editProgram(nil, strings.NewReader(""), &out, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if real, _ := filepath.EvalSymlinks(project); ranIn != real && ranIn != project {
		t.Fatalf("ran in %s, want %s", ranIn, project)
	}

	os.Chdir(start)
	t.Setenv("INOUT_SPACE_DIR", filepath.Join(project, "gone"))
	if code := editProgram(nil, strings.NewReader(""), &out, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if ranIn != start {
		t.Fatalf("with the folder gone it ran in %s, want %s", ranIn, start)
	}
}
