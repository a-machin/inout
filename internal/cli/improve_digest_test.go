package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// digestHome makes a home folder with one made-up session in it, and points
// everything InOut reads at temporary folders.
func digestHome(t *testing.T) (config string) {
	t.Helper()
	home, config := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("INOUT_CONFIG_DIR", config)
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	at := func(ago time.Duration) string { return time.Now().Add(-ago).UTC().Format(time.RFC3339) }
	body := `{"type":"user","uuid":"1","timestamp":"` + at(50*time.Hour) + `","cwd":"/work/inout","message":{"content":"do it please"}}
{"type":"assistant","uuid":"2","timestamp":"` + at(49*time.Hour) + `","cwd":"/work/inout","message":{"content":[{"type":"text","text":"done"}]}}
{"type":"user","uuid":"3","timestamp":"` + at(48*time.Hour) + `","cwd":"/work/inout","message":{"content":"no, this doesn't sound like me"}}
{"type":"user","uuid":"4","timestamp":"` + at(time.Hour) + `","cwd":"/work/inout","message":{"content":"carry on then"}}
`
	dir := filepath.Join(home, ".claude", "projects", "-work-inout")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "s.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return config
}

func runDigest(t *testing.T, want int, args ...string) (stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := improveDigest(args, &out, &errOut); code != want {
		t.Fatalf("%v: exit %d, want %d: %s", args, code, want, errOut.String())
	}
	return out.String(), errOut.String()
}

const digestQuote = `"no, this doesn't sound like me"`

func TestImproveDigestPrints(t *testing.T) {
	digestHome(t)
	out, _ := runDigest(t, 0)
	for _, want := range []string{"# Weekly digest: ", "Messages from Ash: 3.", "- 1 x wording, inout (1 session)", digestQuote} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
}

func TestImproveDigestOut(t *testing.T) {
	digestHome(t)
	file := filepath.Join(t.TempDir(), "runs", "2026-W52", "digest.md")
	for range 2 { // the second time over the first
		if out, _ := runDigest(t, 0, "--out", file); out != "" {
			t.Errorf("printed %q", out)
		}
	}
	data, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(data), "# Weekly digest: ") {
		t.Fatalf("%v %s", err, data)
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	if left, _ := os.ReadDir(filepath.Dir(file)); len(left) != 1 {
		t.Errorf("left behind: %v", left)
	}
	if _, errOut := runDigest(t, 1, "--out", filepath.Join(file, "x.md")); !strings.HasPrefix(errOut, "inout improve digest: ") {
		t.Errorf("said %q", errOut)
	}
}

func TestImproveDigestSince(t *testing.T) {
	digestHome(t)
	for since, want := range map[string]string{"36h": "Messages from Ash: 1.", "1d": "Messages from Ash: 1.", "7d": "Messages from Ash: 3."} {
		if out, _ := runDigest(t, 0, "--since", since); !strings.Contains(out, want) {
			t.Errorf("--since %s lacks %q", since, want)
		}
	}
	for _, bad := range [][]string{{"--since", "x"}, {"--since", "-3d"}, {"--since", "0d"}, {"--since", "99999999999d"}, {"--since"}, {"--out"}, {"--out", ""}, {"--nope"}, {"x"}} {
		if _, errOut := runDigest(t, 2, bad...); !strings.Contains(errOut, "usage: inout improve digest") {
			t.Errorf("%v said %q", bad, errOut)
		}
	}
	if out, _ := runDigest(t, 0, "--help"); !strings.Contains(out, "--no-excerpts") {
		t.Errorf("help is %q", out)
	}
}

func TestImproveDigestWithoutExcerpts(t *testing.T) {
	config := digestHome(t)
	if out, _ := runDigest(t, 0, "--no-excerpts"); strings.Contains(out, digestQuote) {
		t.Error("--no-excerpts quotes")
	}
	settings := filepath.Join(config, "settings.json")
	// A broken file gives counts only: a slip in it never turns quotes on.
	for _, body := range []string{`{"improvements": {"excerpts": false}}`, `{"improvements": {"excerpts": false},}`} {
		if err := os.WriteFile(settings, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		out, _ := runDigest(t, 0)
		if strings.Contains(out, digestQuote) || !strings.Contains(out, "- 1 x wording") {
			t.Errorf("settings %s:\n%s", body, out)
		}
	}
	if err := os.WriteFile(settings, []byte(`{"vim": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, _ := runDigest(t, 0); !strings.Contains(out, digestQuote) {
		t.Error("the default doesn't quote")
	}
}
