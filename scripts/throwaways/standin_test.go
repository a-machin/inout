package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// pretendInout is this test binary as the throwaway's inout: a hook is added to
// t/hooks and answered with t/say-<event> when there's one, and mcp has a tool.
func pretendInout(dir, command string) {
	switch command {
	case "hook", "plugin-hook":
		in, _ := io.ReadAll(os.Stdin)
		var e struct {
			Name string `json:"hook_event_name"`
		}
		json.Unmarshal(in, &e)
		f, err := os.OpenFile(filepath.Join(dir, "t", "hooks"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			os.Exit(1)
		}
		fmt.Fprintf(f, "%s %s\n", command, in)
		if bin := os.Getenv("INOUT_BIN"); bin != filepath.Join(dir, "b", "inout") {
			fmt.Fprintf(f, "another inout: %s\n", bin)
		}
		f.Close()
		b, _ := os.ReadFile(filepath.Join(dir, "t", "say-"+e.Name))
		os.Stdout.Write(b)
	case "mcp":
		s := sdk.NewServer(&sdk.Implementation{Name: "pretend", Version: "0"}, nil)
		sdk.AddTool(s, &sdk.Tool{Name: "echo"}, func(_ context.Context, _ *sdk.CallToolRequest, in struct {
			Word string `json:"word"`
		}) (*sdk.CallToolResult, any, error) {
			if in.Word == "" {
				return nil, nil, fmt.Errorf("no word")
			}
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "heard " + in.Word}}}, nil, nil
		})
		s.Run(context.Background(), &sdk.StdioTransport{})
	}
}

// madeWithStandIn is a throwaway with the stand-in in it, and the environment it
// gives a tab.
func madeWithStandIn(t *testing.T) (dir string, env []string) {
	t.Helper()
	dir = made(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := addStandIn(dir, self, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	return dir, append(environ(dir, os.Environ(), false), "INOUT_TAB_ID=t1")
}

// screen is what a stand-in has drawn.
type screen struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *screen) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(b)
}

func (s *screen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// inTab is the stand-in running in a terminal, and ended, which closes when it does.
func inTab(t *testing.T, dir string, env []string, args ...string) (tty *os.File, drawn *screen, ended chan struct{}) {
	t.Helper()
	c := exec.Command(filepath.Join(dir, "b", "claude"), args...)
	c.Env, c.Dir = env, filepath.Join(dir, "h")
	tty, err := pty.Start(c)
	if err != nil {
		t.Fatal(err)
	}
	drawn, ended = &screen{}, make(chan struct{})
	go io.Copy(drawn, tty)
	go func() { c.Wait(); close(ended) }()
	t.Cleanup(func() { c.Process.Kill(); <-ended; tty.Close() })
	return tty, drawn, ended
}

func soon(t *testing.T, what string, is func() bool) {
	t.Helper()
	for until := time.Now().Add(20 * time.Second); !is(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("it never came to %s", what)
		}
	}
}

func hooksRun(dir string) string {
	b, _ := os.ReadFile(filepath.Join(dir, "t", "hooks"))
	return string(b)
}

func told(t *testing.T, dir string, line string) (string, error) {
	t.Helper()
	var said strings.Builder
	err := tell(&said, dir, "t1", line, 20*time.Second)
	return strings.TrimSpace(said.String()), err
}

// A prompt typed or given at the start has the hooks of a real turn, with the set
// reply in its Stop, and a conversation where InOut looks for it.
func TestTheStandInHasTurns(t *testing.T) {
	dir, env := madeWithStandIn(t)
	tty, drawn, ended := inTab(t, dir, env, "--session-id", "s-1", "--model", "sonnet", "--", "plan the shed")
	soon(t, "its first turn", func() bool { return strings.Contains(hooksRun(dir), `"Done."`) })
	if _, err := told(t, dir, "reply All four tests pass."); err != nil {
		t.Fatal(err)
	}
	io.WriteString(tty, "\x1b[200~paint it\rgreen\x1b[201~")
	soon(t, "what's typed in its box", func() bool { return strings.Contains(drawn.String(), "❯ paint it\r\n  green\r\n────") })
	if strings.Contains(hooksRun(dir), "paint it") {
		t.Error("it was sent before Enter")
	}
	io.WriteString(tty, "\r")
	soon(t, "its second turn", func() bool { return strings.Contains(hooksRun(dir), "All four tests pass.") })
	hooks := hooksRun(dir)
	at := -1
	for _, want := range []string{`"SessionStart"`, `"prompt":"plan the shed"`, `"last_assistant_message":"Done."`, `"prompt":"paint it\ngreen"`, `"last_assistant_message":"All four tests pass."`} {
		i := strings.Index(hooks, want)
		if i <= at {
			t.Errorf("%s isn't next in the hooks:\n%s", want, hooks)
		}
		at = i
	}
	if !strings.Contains(hooks, `plugin-hook {`) || strings.Count(hooks, `"session_id":"s-1"`) != strings.Count(hooks, "\n") {
		t.Errorf("the hooks:\n%s", hooks)
	}
	b, err := os.ReadFile(filepath.Join(dir, "h", ".claude", "projects", "stand-in", "s-1.jsonl"))
	if err != nil || !strings.Contains(string(b), "turn_duration") || !strings.Contains(string(b), `"model":"sonnet"`) {
		t.Errorf("the conversation: %v\n%s", err, b)
	}
	if _, err := told(t, dir, "end"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Fatal("it didn't end when told to")
	}
	if !strings.Contains(hooksRun(dir), `"SessionEnd"`) {
		t.Error("no SessionEnd")
	}
}

// Any hook and any tool can be had of it, and what came back is given.
func TestTheStandInDoesWhatItsTold(t *testing.T) {
	dir, env := madeWithStandIn(t)
	if err := os.WriteFile(filepath.Join(dir, "t", "say-PreToolUse"), []byte("not that one"), 0o600); err != nil {
		t.Fatal(err)
	}
	inTab(t, dir, append(env, "INOUT_BIN=/elsewhere/inout"))
	soon(t, "its start", func() bool { return strings.Contains(hooksRun(dir), "SessionStart") })
	if strings.Contains(hooksRun(dir), "another inout") {
		t.Errorf("its hooks would run another inout:\n%s", hooksRun(dir))
	}
	said, err := told(t, dir, `hook PreToolUse {"tool_name": "Bash"}`)
	if err != nil || !strings.Contains(said, "not that one") || !strings.Contains(hooksRun(dir), `"tool_name":"Bash"`) {
		t.Errorf("the hook: %q, %v", said, err)
	}
	if said, err := told(t, dir, `tool echo {"word": "kiln"}`); err != nil || said != "heard kiln" {
		t.Errorf("the tool: %q, %v", said, err)
	}
	for _, bad := range []string{`tool echo {"word": ""}`, "tool echo nonsense", "hook ../x", "slow 2h", "rm everything", "prompt"} {
		if said, err := told(t, dir, bad); err == nil {
			t.Errorf("%s gave no error, and said %q", bad, said)
		}
	}
	if err := tell(io.Discard, dir, "../t", "say hello", time.Second); err == nil {
		t.Error("it took a tab that isn't one")
	}
}

// A Stop hook that has it go on does so a few times at most.
func TestABlockedStopGoesOnButNotForEver(t *testing.T) {
	dir, env := madeWithStandIn(t)
	if err := os.WriteFile(filepath.Join(dir, "t", "say-Stop"), []byte(`{"decision": "block", "reason": "not yet"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	inTab(t, dir, env, "--", "go")
	talk := func() string {
		names, _ := filepath.Glob(filepath.Join(dir, "h", ".claude", "projects", "stand-in", "*.jsonl"))
		if len(names) != 1 {
			return ""
		}
		b, _ := os.ReadFile(names[0])
		return string(b)
	}
	soon(t, "the turn's end", func() bool { return strings.Contains(talk(), "turn_duration") })
	if n := strings.Count(talk(), `"type":"assistant"`); n != 1+sentBack {
		t.Errorf("it answered %d times", n)
	}
	if !strings.Contains(hooksRun(dir), `"stop_hook_active":true`) {
		t.Error("the later Stops don't say one was blocked")
	}
}

// It ends by itself once its throwaway has gone, and once its time is up, and then
// doesn't start again.
func TestTheStandInEndsByItself(t *testing.T) {
	for what, over := range map[string]func(dir string) error{
		"gone": func(dir string) error { return os.Remove(filepath.Join(dir, mark)) },
		"up": func(dir string) error {
			return os.WriteFile(filepath.Join(dir, until), []byte(time.Now().Add(-time.Second).Format(time.RFC3339)), 0o600)
		},
		"set for a year by hand": func(dir string) error {
			return os.WriteFile(filepath.Join(dir, until), []byte(time.Now().AddDate(1, 0, 0).Format(time.RFC3339)), 0o600)
		},
	} {
		t.Run(what, func(t *testing.T) {
			dir, env := madeWithStandIn(t)
			_, _, ended := inTab(t, dir, env)
			soon(t, "its start", func() bool { return strings.Contains(hooksRun(dir), "SessionStart") })
			if err := over(dir); err != nil {
				t.Fatal(err)
			}
			select {
			case <-ended:
			case <-time.After(20 * time.Second):
				t.Fatal("it still runs")
			}
			refused(t, dir, env, "")
		})
	}
	dir := made(t)
	self, _ := os.Executable()
	for _, lasts := range []time.Duration{0, -time.Hour, longest + time.Second} {
		if err := addStandIn(dir, self, lasts); err == nil || hasStandIn(dir) {
			t.Errorf("one was made for %v", lasts)
		}
	}
}

// refused fails the test unless the claude in dir ends at once with an error, says
// why and makes nothing.
func refused(t *testing.T, dir string, env []string, why string, args ...string) {
	t.Helper()
	before := names(t, dir)
	c := exec.Command(filepath.Join(dir, "b", "claude"), args...)
	c.Env, c.Dir = env, filepath.Join(dir, "h")
	out, err := c.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "did nothing") || !strings.Contains(string(out), why) {
		t.Errorf("%q wasn't refused for %q: %v\n%s", args, why, err, out)
	}
	if after := names(t, dir); !slices.Equal(before, after) {
		t.Errorf("it changed the folder from %q to %q", before, after)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	var all []string
	filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
		all = append(all, path)
		return err
	})
	return all
}

// --version is answered anywhere, and anything else only in a throwaway whose
// home, settings and state are its own.
func TestTheStandInDoesNothingElsewhere(t *testing.T) {
	dir, env := madeWithStandIn(t)
	outside := t.TempDir()
	with := func(kv string) []string { return append(slices.Clone(env), kv) }
	for _, k := range []string{"HOME", "INOUT_STATE_DIR", "INOUT_CONFIG_DIR", "INOUT_DECISIONS_DIR", "INOUT_SOCKET", "CLAUDE_CONFIG_DIR", "CLAUDE_SETTINGS_FILE"} {
		refused(t, dir, with(k+"="+outside), k)
		refused(t, dir, with(k+"="+outside), k, "-p", "sum up")
	}
	refused(t, dir, with("HOME="), "HOME")
	link := filepath.Join(dir, "t", "out")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	refused(t, dir, with("HOME="+link), "HOME")
	refused(t, dir, with("INOUT_TAB_ID="), "tab")
	refused(t, dir, with("INOUT_TAB_ID=../x"), "tab")
	refused(t, dir, env, "session", "--session-id", "../../x")
	refused(t, dir, env, "update", "update")

	// A copy of it that's somebody's claude, as the ones sessions wrote were.
	b, err := os.ReadFile(filepath.Join(dir, "b", "claude"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(outside, "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(outside, "h"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "b", "claude"), b, 0o700); err != nil {
		t.Fatal(err)
	}
	refused(t, outside, with("HOME="+outside), "")
	c := exec.Command(filepath.Join(outside, "b", "claude"), "--version")
	c.Env = []string{"HOME=" + outside}
	if out, err := c.Output(); err != nil || !strings.HasPrefix(string(out), "2.1.335 ") {
		t.Errorf("--version: %q, %v", out, err)
	}
	if left, _ := os.ReadDir(outside); len(left) != 2 {
		t.Errorf("it left something: %v", left)
	}
}

// A link out of the throwaway is never followed, whatever it's in place of.
func TestTheStandInFollowsNoLinkOut(t *testing.T) {
	dir, env := madeWithStandIn(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "h", ".claude")); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(filepath.Join(dir, "b", "claude"), "--", "go")
	c.Env, c.Dir = env, dir
	if out, err := c.CombinedOutput(); err == nil {
		t.Errorf("it ran:\n%s", out)
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Errorf("it wrote outside: %v", left)
	}
}

func TestTheStandInAnswersWhatInOutRunsClaudeFor(t *testing.T) {
	dir, env := madeWithStandIn(t)
	env = append(env, "INOUT_TAB_ID=", "INOUT_SOCKET=") // as oneshot has it
	run := func(args ...string) string {
		c := exec.Command(filepath.Join(dir, "b", "claude"), args...)
		c.Env = env
		out, err := c.Output()
		if err != nil {
			t.Errorf("%q: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	if got := run("plugin", "list", "--json"); got != "[]" {
		t.Errorf("its plugins: %q", got)
	}
	run("mcp", "get", "inout")
	refused(t, dir, env, "no answer", "-p", "sum up")
	if err := setAnswer(dir, "{"); err == nil {
		t.Error("an answer that isn't JSON was taken")
	}
	if err := setAnswer(dir, `{"ok": true}`); err != nil {
		t.Fatal(err)
	}
	if got := run("-p", "sum up", "--output-format", "json"); !strings.Contains(got, `"structured_output":{"ok":true}`) {
		t.Errorf("its answer: %s", got)
	}
}

// A login shell in the throwaway finds the stand-in, whatever the system puts first.
func TestALoginShellFindsTheStandIn(t *testing.T) {
	dir, env := madeWithStandIn(t)
	for _, shell := range []string{"/bin/zsh", "/bin/sh"} {
		if _, err := os.Stat(shell); err != nil {
			continue
		}
		c := exec.Command(shell, "-l", "-c", "command -v claude")
		c.Env = append(slices.Clone(env), "PATH=/usr/bin:/bin:"+dir+"/b")
		out, err := c.Output()
		if want := dir + "/b/claude"; err != nil || strings.TrimSpace(string(out)) != want {
			t.Errorf("%s: %q, %v", shell, out, err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "h", ".zprofile"))
	if !strings.Contains(string(b), dir+"/b") {
		t.Errorf("zsh's: %q", b)
	}
}

// One with the stand-in isn't run with the user's own home.
func TestTheStandInNeverHasTheRealHome(t *testing.T) {
	dir, _ := madeWithStandIn(t)
	if err := do([]string{"run", "--real-home", dir, "no-such-program"}); err == nil || !strings.Contains(err.Error(), "stand-in") {
		t.Errorf("it gave %v", err)
	}
}

func TestTheBoxTakesKeys(t *testing.T) {
	for _, c := range []struct {
		typed []string
		sent  []string
		left  string
		end   bool
	}{
		{typed: []string{"hello\r"}, sent: []string{"hello"}},
		{typed: []string{"helo\x7f\x7flo"}, left: "helo"},
		{typed: []string{"caf\xc3", "\xa9"}, left: "café"},
		{typed: []string{"\x1b[200~one\rtwo", "\x1b[2", "01~\r"}, sent: []string{"one\ntwo"}},
		{typed: []string{"a\x1b[", "1;2Db"}, left: "ab"},
		{typed: []string{"a\x1b\rb"}, left: "a\nb"},
		{typed: []string{"a\x1b", "[200~b\x1b[201~"}, left: "ab"},
		{typed: []string{"\x1b\x1b[200~b\x1b[201~"}, left: "b"},
		{typed: []string{"\x1b", "b"}, left: "b"},
		{typed: []string{"half\x03"}},
		{typed: []string{"\r \r"}},
		{typed: []string{"x\x04"}, left: "x"},
		{typed: []string{"\x04"}, end: true},
	} {
		b := box{}
		var sent []string
		end := false
		for _, s := range c.typed {
			more, e := b.take([]byte(s))
			sent, end = append(sent, more...), end || e
		}
		if !slices.Equal(sent, c.sent) || b.text != c.left || end != c.end {
			t.Errorf("%q sent %q, left %q, ended %v", c.typed, sent, b.text, end)
		}
	}
}
