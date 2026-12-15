package links

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
)

// recordExec swaps the exec for one that keeps the argv it was given and
// the folder it ran in.
func recordExec(t *testing.T) (argv *[]string, ranIn *string) {
	t.Helper()
	var got []string
	var in string
	old := execProgram
	execProgram = func(a []string) error {
		got = slices.Clone(a)
		in, _ = os.Getwd()
		return nil
	}
	t.Cleanup(func() { execProgram = old })
	return &got, &in
}

// fileSpaceEnv sets up the file space tab's environment for tab t1, with
// open/t1.json holding body, and returns the data folder.
func fileSpaceEnv(t *testing.T, body string) string {
	t.Helper()
	testDirs(t)
	data := t.TempDir()
	t.Setenv("INOUT_PLUGIN_DATA", data)
	t.Setenv("INOUT_SPACE_OWNER", "t1")
	t.Setenv("INOUT_SPACE_DIR", "")
	if body != "" {
		if err := os.MkdirAll(filepath.Join(data, "open"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(data, "open", "t1.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	start, _ := os.Getwd()
	t.Chdir(start) // put back after the test
	return data
}

func TestFileProgramArgs(t *testing.T) {
	file := filepath.Join(t.TempDir(), "b.go")
	for _, tc := range []struct {
		name, settings, editor string
		line                   int
		want                   []string
	}{
		{"the edit setting first", `{"edit": ["fake-edit", "-R"]}`, "fake-ed", 42, []string{"fake-edit", "-R", "+42", file}},
		{"no line", `{"edit": ["fake-edit"]}`, "", 0, []string{"fake-edit", file}},
		{"no settings file", "", "fake-ed", 7, []string{"nvim", "+7", file}},
		{"empty edit, $EDITOR", `{"edit": []}`, "fake-ed -w", 3, []string{"fake-ed", "-w", "+3", file}},
		{"empty edit, no $EDITOR", `{"edit": []}`, "", 3, []string{"vi", "+3", file}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fileSpaceEnv(t, fmt.Sprintf(`{"path":%q,"line":%d}`, file, tc.line))
			if tc.settings != "" {
				if err := os.MkdirAll(filepath.Dir(paths.Settings()), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(paths.Settings(), []byte(tc.settings), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("EDITOR", tc.editor)
			got, _ := recordExec(t)
			var out bytes.Buffer
			if code := fileProgram(nil, strings.NewReader(""), &out, &out); code != 0 {
				t.Fatalf("exit %d: %s", code, out.String())
			}
			if !slices.Equal(*got, tc.want) {
				t.Fatalf("ran %q, want %q", *got, tc.want)
			}
		})
	}
}

// The editor runs in the tab's folder, as its floating terminal does.
func TestFileProgramRunsInTheTabsFolder(t *testing.T) {
	fileSpaceEnv(t, `{"path":"/x/b.go","line":1}`)
	t.Setenv("EDITOR", "fake-ed")
	project := t.TempDir()
	t.Setenv("INOUT_SPACE_DIR", project)
	_, ranIn := recordExec(t)
	var out bytes.Buffer
	if code := fileProgram(nil, strings.NewReader(""), &out, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if real, _ := filepath.EvalSymlinks(project); *ranIn != real && *ranIn != project {
		t.Fatalf("ran in %s, want %s", *ranIn, project)
	}
}

// A failure says what went wrong on one line and waits for a key, so the
// float doesn't flash up and vanish.
func TestFileProgramFailureWaitsForAKey(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		exec       error
	}{
		{"no open file", "", nil},
		{"no path", `{"line":3}`, nil},
		{"the editor won't start", `{"path":"/x/b.go"}`, errors.New(`no-such-editor isn't installed`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fileSpaceEnv(t, tc.body)
			t.Setenv("EDITOR", "no-such-editor")
			old := execProgram
			execProgram = func([]string) error { return tc.exec }
			t.Cleanup(func() { execProgram = old })
			in := strings.NewReader("x")
			var out bytes.Buffer
			if code := fileProgram(nil, in, &out, &out); code != 1 {
				t.Fatalf("exit %d", code)
			}
			if lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "Press any key") {
				t.Fatalf("said %q", out.String())
			}
			if in.Len() != 0 {
				t.Fatal("it didn't wait for a key")
			}
		})
	}
}
