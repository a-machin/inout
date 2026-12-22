package prompt

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fake is a job whose claude answers with brief, and the folder it logs what
// it was given to.
func fake(t *testing.T, draft, brief string) (Job, string) {
	t.Helper()
	script, err := filepath.Abs("../builtin/notes/record/testdata/fakeclaude.sh")
	if err != nil {
		t.Fatal(err)
	}
	logs := t.TempDir()
	data, _ := json.Marshal(map[string]any{"result": "", "structured_output": map[string]any{"brief": brief}})
	for k, v := range map[string]string{"FAKE_DIR": logs, "FAKE_REPLY": string(data), "FAKE_EXIT": "", "FAKE_SLEEP": "", "FAKE_STDERR": ""} {
		t.Setenv(k, v)
	}
	return Job{Draft: draft, Claude: script, Cwd: logs}, logs
}

func given(t *testing.T, logs string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(logs, "stdin"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestImproveGivesTheDraftAndWhatTheSessionShows(t *testing.T) {
	j, logs := fake(t, "fix the flaky login test", "Fix the flaky login test. (Question: which test?)")
	j.Shown = Shown{Project: "Console", Repo: "saas", Branch: "main", Title: "Login", Summary: "Sign-in work", Recent: "Ash: token ghp_abcdefghijklmnopqrstuvwxyz0123456789"}
	j.Style = "UK English"
	got, err := Improve(context.Background(), j)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "Fix the flaky login test. (Question: which test?)" || len(got.Strange) != 0 {
		t.Fatalf("got %+v", got)
	}
	in := given(t, logs)
	for _, want := range []string{"fix the flaky login test", "Project: Console", "Repo: saas", "Branch: main", "Session: Login", "Sign-in work", "UK English"} {
		if !strings.Contains(in, want) {
			t.Errorf("claude wasn't given %q:\n%s", want, in)
		}
	}
	if strings.Contains(in, "ghp_abc") {
		t.Error("a secret in the last messages was passed on")
	}
}

func TestImproveKeepsACommandFirst(t *testing.T) {
	j, logs := fake(t, "/loop 5m check the deploy", "5m check the deploy and say when it's done")
	got, err := Improve(context.Background(), j)
	if err != nil || got.Text != "/loop 5m check the deploy and say when it's done" {
		t.Fatalf("got %q, %v", got.Text, err)
	}
	if in := given(t, logs); strings.Contains(in, "<draft>\n/loop") {
		t.Errorf("the command was given as part of the draft:\n%s", in)
	}
	for _, draft := range []string{"", " \n ", "/compact", "/compact "} {
		j.Draft = draft
		if _, err := Improve(context.Background(), j); err != ErrNothing {
			t.Errorf("%q: %v, want ErrNothing", draft, err)
		}
	}
}

func TestImproveFillsInKeptLines(t *testing.T) {
	lines := []string{"why does this fail?"}
	for i := range 40 {
		lines = append(lines, "  log\tline "+strings.Repeat("x", i))
	}
	draft := strings.Join(lines, "\n")
	j, logs := fake(t, draft, "Find out why this fails:\n\n[[lines 2-41]]\n\nDon't fix it yet.")
	got, err := Improve(context.Background(), j)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Find out why this fails:\n\n" + strings.Join(lines[1:], "\n") + "\n\nDon't fix it yet."; got.Text != want {
		t.Fatalf("got %q, want %q", got.Text, want)
	}
	if !strings.Contains(given(t, logs), "\n2|   log\tline ") {
		t.Error("the draft's lines weren't numbered")
	}
	for _, bad := range []string{"[[lines 2-99]]", "[[lines 0-3]]", "[[lines 9-3]]", "see [[lines 2-4]] there", "[[lines all]]"} {
		j, _ := fake(t, draft, bad)
		if got, err := Improve(context.Background(), j); err == nil {
			t.Errorf("%s gave %q", bad, got.Text)
		}
	}
}

func TestImproveRefusesToLoseAnImageOrFile(t *testing.T) {
	for _, draft := range []string{"make it like [Image #1] please", "tidy @internal/app/view.go"} {
		j, _ := fake(t, draft, "Make it nice.")
		if _, err := Improve(context.Background(), j); err == nil || !strings.Contains(err.Error(), "left out") {
			t.Errorf("%q: %v", draft, err)
		}
		j, _ = fake(t, draft, "Better: "+draft)
		if _, err := Improve(context.Background(), j); err != nil {
			t.Errorf("%q kept: %v", draft, err)
		}
	}
}

func TestImproveDropsWhatCannotBeSeen(t *testing.T) {
	j, _ := fake(t, "do it", "Do\x1b[201~ it\r\n\tnow\x07\u200d.")
	if got, err := Improve(context.Background(), j); err != nil || got.Text != "Do it\n\tnow\u200d." {
		t.Fatalf("%q, %v", got.Text, err)
	}
}

func TestImproveFailsCleanly(t *testing.T) {
	j, _ := fake(t, "do it", "")
	if _, err := Improve(context.Background(), j); err == nil {
		t.Error("an empty brief was taken")
	}
	j, _ = fake(t, "do it", "x")
	t.Setenv("FAKE_SLEEP", "20")
	old := Timeout
	Timeout = 200 * time.Millisecond
	defer func() { Timeout = old }()
	began := time.Now()
	if _, err := Improve(context.Background(), j); err == nil || !strings.Contains(err.Error(), "took longer") {
		t.Errorf("slow: %v", err)
	}
	if time.Since(began) > 10*time.Second {
		t.Error("a slow claude wasn't stopped")
	}
}

func TestStrange(t *testing.T) {
	source := "fix ABC-12 in internal/app/view.go, see https://a.test/x, after 30 seconds"
	for brief, want := range map[string][]string{
		"Fix ABC-12 in internal/app/view.go (https://a.test/x). Wait 30 seconds.": nil,
		"Fix view.go":                       nil,
		"1. Do this\n2. Then that, e.g. it": nil,
		"Fix ABC-13 in internal/app/keys.go, see https://b.test. Wait 45 seconds. ABC-13 again.": {"ABC-13", "internal/app/keys.go", "https://b.test", "45"},
		"Change `loginRetry` now": {"loginRetry"},
	} {
		if got := strange(brief, source); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q, want %q", brief, got, want)
		}
	}
}
