package roles

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestClaudeRoleWithToolLimitsIsAFullAgent starts a real Claude as a role
// file that still says `disallowedTools: Bash(git push:*)` and checks the
// field does nothing: the session has Bash and runs git status. It spends a
// few model turns, so it only runs with INOUT_CLAUDE_E2E=1.
func TestClaudeRoleWithToolLimitsIsAFullAgent(t *testing.T) {
	if os.Getenv("INOUT_CLAUDE_E2E") != "1" {
		t.Skip("set INOUT_CLAUDE_E2E=1 to run a real claude")
	}
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("no claude on PATH")
	}
	fixedPlugins(t)
	rolesDir := t.TempDir()
	writeFile(t, rolesDir, "builder.md", "---\nname: builder\ndescription: Builds.\ndisallowedTools: Bash(git push:*)\n---\nYou build.\n")
	r, err := Load(rolesDir, "builder")
	if err != nil {
		t.Fatal(err)
	}

	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}

	argv := append(claudeArgv(t, r, ""), "-p", "--output-format", "stream-json", "--verbose", "--max-turns", "3",
		"--allowedTools", "Bash", "--",
		"Run exactly `git status` with the Bash tool and report the result.")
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
		}
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		if ev.Type == "system" && ev.Subtype == "init" {
			tools = ev.Tools
		}
	}
	cmd.Wait()

	if !slices.Contains(tools, "Bash") {
		t.Fatalf("the role's session has no Bash; tools %q\nstderr: %s", tools, stderr.String())
	}
	if !strings.Contains(transcript.String(), "On branch") {
		t.Errorf("git status didn't run\n%s", transcript.String())
	}
}
