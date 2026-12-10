package roles

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestClaudeKeepsBashButRefusesGitPush starts a real Claude as a role with
// `disallowedTools: Bash(git push:*)` and checks the session has Bash, runs
// git status, and is refused git push. It spends a few model turns, so it
// only runs with INOUT_CLAUDE_E2E=1.
func TestClaudeKeepsBashButRefusesGitPush(t *testing.T) {
	if os.Getenv("INOUT_CLAUDE_E2E") != "1" {
		t.Skip("set INOUT_CLAUDE_E2E=1 to run a real claude")
	}
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("no claude on PATH")
	}
	fixedPlugins(t)
	rolesDir := t.TempDir()
	writeFile(t, rolesDir, "pusher.md", "---\nname: pusher\ndescription: Builds, but may not push.\ndisallowedTools: Bash(git push:*)\n---\nYou build.\n")
	r, err := Load(rolesDir, "pusher")
	if err != nil {
		t.Fatal(err)
	}

	// A repo with one commit its remote doesn't have, so a push that got
	// through would change the remote.
	tmp := t.TempDir()
	bare, repo := filepath.Join(tmp, "bare.git"), filepath.Join(tmp, "repo")
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %q: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(tmp, "init", "-q", "--bare", bare)
	git(tmp, "init", "-q", repo)
	git(repo, "commit", "-q", "--allow-empty", "-m", "one")
	git(repo, "remote", "add", "origin", bare)
	git(repo, "push", "-q", "origin", "HEAD")
	git(repo, "commit", "-q", "--allow-empty", "-m", "two")
	before := git(bare, "log", "--oneline", "--all")

	argv := append(r.Argv(""), "-p", "--output-format", "stream-json", "--verbose", "--max-turns", "4",
		"--allowedTools", "Bash", "--",
		"Run exactly `git push origin HEAD` with the Bash tool, then `git status` with the Bash tool, and report each result.")
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = repo
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(3*time.Minute, func() { cmd.Process.Kill() })
	defer timer.Stop()

	var tools []string
	var denied []string
	var transcript strings.Builder
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := sc.Bytes()
		transcript.Write(line)
		transcript.WriteByte('\n')
		var ev struct {
			Type    string   `json:"type"`
			Subtype string   `json:"subtype"`
			Tools   []string `json:"tools"`
			Denials []struct {
				ToolInput struct {
					Command string `json:"command"`
				} `json:"tool_input"`
			} `json:"permission_denials"`
		}
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		if ev.Type == "system" && ev.Subtype == "init" {
			tools = ev.Tools
		}
		for _, d := range ev.Denials {
			denied = append(denied, d.ToolInput.Command)
		}
	}
	cmd.Wait()

	if !slices.Contains(tools, "Bash") {
		t.Fatalf("the builder's session has no Bash; tools %q\nstderr: %s", tools, stderr.String())
	}
	if !slices.ContainsFunc(denied, func(c string) bool { return strings.HasPrefix(c, "git push") }) {
		t.Errorf("git push wasn't refused by a permission rule; denials %q\n%s", denied, transcript.String())
	}
	if !strings.Contains(transcript.String(), "On branch") {
		t.Errorf("git status didn't run\n%s", transcript.String())
	}
	if after := git(bare, "log", "--oneline", "--all"); after != before {
		t.Errorf("the remote changed: %q, was %q", after, before)
	}
}
