package server

// These tests start sessions on agents other than Claude, with a stand-in for
// each: no real agent is ever run.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
)

// standIn puts a program called name first on PATH that writes each start's
// folder and arguments to <dir>/<tab id>.starts, and then every byte typed at
// it to <dir>/<tab id>.typed. With paste it turns on bracketed paste.
func standIn(t *testing.T, dir, name string, paste bool) {
	t.Helper()
	bin := filepath.Join(dir, "bin")
	must(t, os.MkdirAll(bin, 0o700))
	mode := ""
	if paste {
		mode = `printf '\033[?2004h'` + "\n"
	}
	script := "#!/bin/sh\nstty raw -echo\nf=\"$STAND_IN_DIR/$INOUT_TAB_ID\"\n" +
		`{ cat "$f.starts" 2>/dev/null; printf 'START\0'; printf '%s\0' "$(pwd -P)"; for a in "$@"; do printf '%s\0' "$a"; done; } > "$f.tmp"` + "\n" +
		"mv \"$f.tmp\" \"$f.starts\"\n" + mode + "echo READY\nexec cat > \"$f.typed\"\n"
	must(t, os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700))
	if !strings.HasPrefix(os.Getenv("PATH"), bin+":") {
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	}
	t.Setenv("STAND_IN_DIR", dir)
}

// changeStandIn has the next start of stand-in name run script. It's a new
// file: a shell reads its script as it goes, so one that's still running would
// carry on from the middle of the new one, or stop at its end.
func changeStandIn(t *testing.T, dir, name, script string) {
	t.Helper()
	at := filepath.Join(dir, "bin", name)
	must(t, os.WriteFile(at+".new", []byte(script), 0o700))
	must(t, os.Rename(at+".new", at))
}

// startsOf is each start of a stand-in in tab id: its folder, then its arguments.
func startsOf(t *testing.T, dir, id string, want int) [][]string {
	t.Helper()
	var out [][]string
	eventually(t, 10*time.Second, "the stand-in to start", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, id+".starts"))
		out = nil
		for _, s := range strings.Split(string(b), "START\x00")[1:] {
			out = append(out, strings.Split(strings.TrimSuffix(s, "\x00"), "\x00"))
		}
		return len(out) >= want
	})
	if len(out) != want {
		t.Fatalf("the stand-in started %d times, want %d: %q", len(out), want, out)
	}
	return out
}

func typedAt(dir, id string) string {
	b, _ := os.ReadFile(filepath.Join(dir, id+".typed"))
	return string(b)
}

func writeAgent(t *testing.T, id, file string) {
	t.Helper()
	must(t, os.MkdirAll(paths.Agents(), 0o700))
	must(t, os.WriteFile(filepath.Join(paths.Agents(), id+".json"), []byte(file), 0o600))
}

func writeRole(t *testing.T, name, fields, prompt string) {
	t.Helper()
	must(t, os.MkdirAll(paths.Roles(), 0o700))
	must(t, os.WriteFile(filepath.Join(paths.Roles(), name+".md"),
		[]byte("---\nname: "+name+"\ndescription: Does "+name+".\n"+fields+"---\n"+prompt+"\n"), 0o600))
}

// startID starts a session and gives its id, and what else the answer said.
func startID(t *testing.T, srv *Server, op, caller string, args map[string]any) (id, said string) {
	t.Helper()
	got, fail := opCall(t, srv, op, caller, args)
	if fail != "" {
		t.Fatalf("%s %v failed: %s", op, args, fail)
	}
	id, said, _ = strings.Cut(got, "\n")
	return id, said
}

const message = "Say \"hi\" to 'Bob'.\nThen $HOME \\n and -- stop."

// codexTools is what a Codex session is given for InOut's tools.
func codexTools(t *testing.T) []string {
	t.Helper()
	exe, _ := json.Marshal(runningInout())
	return []string{"-c", "mcp_servers.inout.command=" + string(exe), "-c", `mcp_servers.inout.args=["mcp"]`,
		"-c", `mcp_servers.inout.env_vars=["INOUT_TAB_ID", "INOUT_SOCKET", "INOUT_STATE_DIR", "INOUT_CONFIG_DIR"]`}
}

func TestStartSessionOnCodex(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", false)
	writeRole(t, "digger", "model: haiku\n", "Dig \"deep\".\nThen stop.")
	caller := ids["caller"]
	withSession(ts, caller, "sess-1")
	inProject(ts, caller, "p", "", "main", "P")
	where := filepath.Join(dir, "work")
	must(t, os.MkdirAll(where, 0o700))

	id, said := startID(t, srv, "start-session", caller, map[string]any{"role": "digger", "agent": "codex", "model": "some-model",
		"prompt": message, "key": "2D1", "title": "Second agent", "cwd": where})
	if said != "" {
		t.Errorf("said %q", said)
	}
	want := append([]string{realPath(t, where)}, codexTools(t)...)
	want = append(want, "-c", `developer_instructions="Dig \"deep\".\nThen stop."`, "--model", "some-model", "--", message)
	if got := startsOf(t, dir, id, 1)[0]; !slices.Equal(got, want) {
		t.Fatalf("codex got  %q\nwant %q", got, want)
	}
	r := ts.Get(id).Record
	if r.Kind != "agent" || r.Role != "digger" || r.Key != "2D1" || r.ProjectID != "p" || r.Parent != caller || r.ClaudeSession != "" || r.LastRan != "codex" ||
		r.OpenedBy == nil || r.OpenedBy.Session != "sess-1" || r.Agent == nil || r.Agent.Agent.ID() != "codex" || r.Agent.Model != "some-model" {
		t.Fatalf("record %+v", r)
	}
	if slices.Contains(r.Argv, message) || slices.Contains(r.Argv, "--") {
		t.Fatalf("the saved command has the first message: %q", r.Argv)
	}
	if got := agentIn(r); got.ID() != "codex" {
		t.Errorf("agentIn gives %q", got.ID())
	}
	var list []listedTab
	opAnswer(t, srv, "list", caller, nil, &list)
	for _, l := range list {
		if want := map[string]string{id: "codex"}[l.ID]; l.Agent != want {
			t.Errorf("list says tab %s runs %q, want %q", l.Name, l.Agent, want)
		}
	}
}

// Haiku is Claude's, so a role that asks for it doesn't give it to Codex.
func TestARolesModelStaysWithItsAgent(t *testing.T) {
	srv, _, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", false)
	writeRole(t, "scout", "model: haiku\n", "Look.")
	writeRole(t, "digger", "agent: codex\nmodel: deep\n", "Dig.")
	id, _ := startID(t, srv, "start-session", ids["caller"], map[string]any{"role": "scout", "agent": "codex"})
	if got := startsOf(t, dir, id, 1)[0]; slices.Contains(got, "--model") {
		t.Errorf("codex got scout's model: %q", got)
	}
	id, _ = startID(t, srv, "start-session", ids["caller"], map[string]any{"role": "digger"})
	if got := startsOf(t, dir, id, 1)[0]; !strings.Contains(strings.Join(got, " "), "--model deep") {
		t.Errorf("codex didn't get digger's model: %q", got)
	}
}

// A file with only a name and a command starts that command, and the answer
// says what it couldn't be given.
func TestStartSessionOnAPersonsOwnAgent(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "aider", false)
	writeAgent(t, "aider", `{"name": "Aider", "command": ["aider", "--dark"]}`)
	writeRole(t, "digger", "", "Dig.")
	id, said := startID(t, srv, "start-session", ids["caller"], map[string]any{"role": "digger", "agent": "aider", "model": "m", "prompt": "Go", "cwd": dir})
	if got, want := startsOf(t, dir, id, 1)[0], []string{realPath(t, dir), "--dark"}; !slices.Equal(got, want) {
		t.Fatalf("aider got %q, want %q", got, want)
	}
	for _, want := range []string{"Aider can't be started with a message", "Aider can't be given a role", "Aider can't be started on a chosen model"} {
		if !strings.Contains(said, want) {
			t.Errorf("it said %q, without %q", said, want)
		}
	}
	if r := ts.Get(id).Record; r.Kind != "agent" || r.LastRan != "aider" {
		t.Errorf("record %+v", r)
	}
}

// A wrong name, a broken file or a program that isn't there is found out
// before a worktree is made.
func TestAWrongAgentLeavesNothingBehind(t *testing.T) {
	srv, ts, _, dir := callServer(t)
	builderRole(t, dir)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	caller := worktreeCaller(t, ts, dir)
	repo := ts.Get(caller).Record.Repo
	writeAgent(t, "gone", `{"command": ["no-such-program-here"]}`)
	writeAgent(t, "broken", `{"command": "codex"}`)
	for _, tc := range []struct{ agent, model, want string }{
		{"codx", "", `there is no such agent: "codx" (there are claude, codex, gone)`},
		{"gone", "", "no-such-program-here"},
		{"broken", "", "broken.json"},
		{"claude", "--help", "can't be a model"},
	} {
		_, fail := opCall(t, srv, "start-session", caller, map[string]any{"role": "builder", "worktree": "new", "agent": tc.agent, "model": tc.model})
		if !strings.Contains(fail, tc.want) {
			t.Errorf("agent %q failed with %q, want %q", tc.agent, fail, tc.want)
		}
	}
	if _, err := os.Stat(repo + "-new"); err == nil {
		t.Error("a worktree was made")
	}
	if n := len(ts.List()); n != 1 {
		t.Errorf("%d tabs, want only the caller", n)
	}
}

// A default that can't be used stops a session with nothing chosen, and never
// a main agent, which is Claude.
func TestABadDefaultIsSaid(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "claude", false)
	writeRole(t, "digger", "", "Dig.")
	for _, d := range [][2]string{{"-codex", ""}, {"co\ndex", ""}, {"", "--help"}} {
		useDefaults(ts, d[0], d[1])
		if id, fail := opCall(t, srv, "start-session", ids["caller"], map[string]any{"role": "digger"}); fail == "" {
			t.Errorf("default %q started %s", d, id)
		}
		tab, err := ts.New("claude", dir, "", nil)
		must(t, err)
		if got := startsOf(t, dir, tab.Record.ID, 1)[0]; slices.Contains(got, "--help") {
			t.Errorf("default %q gave Claude %q", d, got)
		}
	}
}

// One the settings' own checks refused is said too, and not passed over.
func TestARefusedDefaultIsSaid(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", false)
	writeRole(t, "digger", "", "Dig.")
	file := filepath.Join(dir, "s.json")
	must(t, os.WriteFile(file, []byte(`{"agent": "-codex"}`), 0o600))
	set, _ := settings.Load(file)
	set.Shell = "/bin/sh"
	ts.setSettings(set)
	if _, fail := opCall(t, srv, "start-session", ids["caller"], map[string]any{"role": "digger"}); !strings.Contains(fail, "agent can't start with -") {
		t.Errorf("it failed with %q", fail)
	}
	if id, _ := startID(t, srv, "start-session", ids["caller"], map[string]any{"role": "digger", "agent": "codex"}); id == "" {
		t.Error("one that names its agent didn't start")
	}
}

// useDefaults makes a the default agent and model.
func useDefaults(ts *Tabs, a, model string) {
	set := ts.cfg()
	set.Agent, set.Model = a, model
	ts.setSettings(set)
}

func TestTheDefaultAgent(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", false)
	standIn(t, dir, "claude", false)
	writeRole(t, "digger", "", "Dig.")
	caller := ids["caller"]
	useDefaults(ts, "codex", "some-model")

	id, _ := startID(t, srv, "start-session", caller, map[string]any{"role": "digger", "prompt": "Go"})
	if got := startsOf(t, dir, id, 1)[0]; ts.Get(id).Record.Kind != "agent" || !strings.HasSuffix(strings.Join(got, " "), "--model some-model -- Go") {
		t.Errorf("a session with nothing chosen got %q", got)
	}
	id, _ = startID(t, srv, "new-tab", caller, map[string]any{"kind": "agent", "prompt": "Go"})
	if got := ts.Get(id).Record.Agent; got == nil || got.Agent.ID() != "codex" {
		t.Errorf("a new agent tab runs %+v", got)
	}

	// These are Claude's whatever the default, and never get its model.
	digger, err := startableRole("digger")
	must(t, err)
	main, err := srv.openSession(caller, digger, Opening{Key: "main", Prompt: "Go"})
	must(t, err)
	key, err := ts.NewFromWindow(caller, "claude", dir, "", nil)
	must(t, err)
	byPlugin, err := ts.OpenFor("tally", "", Opening{Kind: "claude", Cwd: dir, Prompt: "Go"})
	must(t, err)
	flag, _ := startID(t, srv, "new-tab", caller, map[string]any{"kind": "claude", "prompt": "Go"})
	for what, id := range map[string]string{"a main agent": main.Record.ID, "the window's key": key.Record.ID, "a plugin": byPlugin.Record.ID, "--claude": flag} {
		got := startsOf(t, dir, id, 1)[0]
		if r := ts.Get(id).Record; r.Kind != "claude" || r.ClaudeSession == "" || slices.Contains(got, "some-model") {
			t.Errorf("%s: kind %q, arguments %q", what, r.Kind, got)
		}
	}
	id, _ = startID(t, srv, "start-session", caller, map[string]any{"role": "digger", "agent": "claude"})
	if got := startsOf(t, dir, id, 1)[0]; ts.Get(id).Record.Kind != "claude" || slices.Contains(got, "some-model") {
		t.Errorf("Claude asked for by name got %q", got)
	}
}

// With no agent chosen anywhere, Claude gets just what it did before.
func TestNothingChosenIsClaudeAsBefore(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "claude", false)
	writeRole(t, "scout", "model: haiku\n", "Look.")
	scout, err := startableRole("scout")
	must(t, err)
	id, _ := startID(t, srv, "start-session", ids["caller"], map[string]any{"role": "scout", "prompt": message})
	r := ts.Get(id).Record
	saved := append(roleArgv(t, scout, ""), "--session-id", r.ClaudeSession, "--", message)
	if !slices.Equal(r.Argv, saved) || r.ClaudeArgs != nil {
		t.Errorf("saved %q (and %q)\nwant  %q", r.Argv, r.ClaudeArgs, saved)
	}
	want := append(roleArgv(t, scout, "")[1:], "--session-id", r.ClaudeSession, "--name=scout", "--", message)
	if got := startsOf(t, dir, id, 1)[0][1:]; !slices.Equal(got, want) {
		t.Errorf("claude got %q\nwant       %q", got, want)
	}
	tab, err := ts.New("claude", dir, "", nil)
	must(t, err)
	if want := []string{"claude", "--session-id", tab.Record.ClaudeSession}; !slices.Equal(tab.Record.Argv, want) {
		t.Errorf("a new Claude tab runs %q, want %q", tab.Record.Argv, want)
	}
}

// A model chosen for a Claude is still there each time it's resumed: after a
// restart, a reload and a sleep.
func TestAChosenClaudeModelIsKept(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "claude", false)
	writeRole(t, "scout", "model: haiku\n", "Look.")
	id, _ := startID(t, srv, "start-session", ids["caller"], map[string]any{"role": "scout", "model": "opus", "prompt": "Go"})
	got := startsOf(t, dir, id, 1)[0]
	if s := strings.Join(got, " "); strings.Contains(s, "haiku") || strings.Count(s, "opus") != 1 {
		t.Errorf("claude started with %q", got)
	}
	r := ts.Get(id).Record
	transcripts(t, ts, r.ClaudeSession)
	again, _ := ts.restored(r)
	asleep := r
	asleep.Claude = &claude.Session{ID: r.ClaudeSession}
	for what, argv := range map[string][]string{
		"restart": again.Argv, "reload": withRole(restartRecord(r)).Argv, "wake": awakeArgv(asleep),
	} {
		s := strings.Join(argv, "\x00")
		if !strings.Contains(s, "--resume\x00"+r.ClaudeSession+"\x00--model\x00opus") || strings.Contains(s, "Go") {
			t.Errorf("after a %s it runs %q", what, argv)
		}
	}
	useDefaults(ts, "", "sonnet")
	tab, err := ts.New("claude", dir, "", nil)
	must(t, err)
	if want := []string{"claude", "--session-id", tab.Record.ClaudeSession, "--model", "sonnet"}; !slices.Equal(tab.Record.Argv, want) {
		t.Errorf("with a default model it runs %q, want %q", tab.Record.Argv, want)
	}
	// A plugin's own model is nearer than the default.
	tab, err = ts.OpenFor("tally", "", Opening{Kind: "claude", Cwd: dir, Prompt: "Go", ClaudeArgs: []string{"--model", "opus"}})
	must(t, err)
	if want := []string{"claude", "--session-id", tab.Record.ClaudeSession, "--model", "opus", "--", "Go"}; !slices.Equal(tab.Record.Argv, want) {
		t.Errorf("a plugin's Claude runs %q, want %q", tab.Record.Argv, want)
	}
}

// A person's own Claude, by its id or by extending it, is a Claude tab.
func TestAPersonsOwnClaudeIsClaude(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "my-claude", false)
	writeAgent(t, "mine", `{"name": "Mine", "extends": "claude", "command": ["my-claude", "--fast"]}`)
	writeRole(t, "digger", "", "Dig.")
	id, _ := startID(t, srv, "start-session", ids["caller"], map[string]any{"role": "digger", "agent": "mine", "prompt": "Go"})
	r := ts.Get(id).Record
	got := startsOf(t, dir, id, 1)[0]
	if r.Kind != "claude" || r.ClaudeSession == "" || got[1] != "--fast" || !slices.Contains(got, r.ClaudeSession) ||
		!slices.Equal(got[len(got)-3:], []string{"--name=digger", "--", "Go"}) {
		t.Errorf("kind %q, arguments %q", r.Kind, got)
	}
}

// The first message is sent once, however the tab is started again.
func TestTheFirstMessageIsSentOnce(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", false)
	standIn(t, dir, "talker", false)
	writeAgent(t, "talker", `{"name": "Talker", "command": ["talker"], "prompt": ["--say", "{prompt}"]}`)
	writeRole(t, "digger", "", "Dig.")
	for _, name := range []string{"codex", "talker"} {
		id, _ := startID(t, srv, "start-session", ids["caller"], map[string]any{"role": "digger", "agent": name, "prompt": "ONCE"})
		if got := strings.Join(startsOf(t, dir, id, 1)[0], " "); !strings.Contains(got, "ONCE") || !strings.Contains(got, "Dig.") {
			t.Fatalf("%s started with %q", name, got)
		}
		r := ts.Get(id).Record

		// A move to a newer build that can't swap its holder.
		// With no conversation known, that's a shell.
		must(t, ts.Renew(id, restartRecord))
		if now := ts.Get(id).Record; now.Kind != "shell" || now.RanBefore != name {
			t.Errorf("%s came back as %+v", name, now)
		}
		startsOf(t, dir, id, 1)

		// A Mac restart, a lost holder and reopening from the history.
		back, _ := ts.restored(r)
		if back.Kind != "shell" || back.RanBefore != name || !slices.Equal(back.Argv, ts.shellArgv()) {
			t.Errorf("after a Mac restart %s is %+v", name, back)
		}
		ts.Close(id)
		eventually(t, 10*time.Second, "the tab to close", func() bool { return ts.Get(id) == nil })
		if c := ts.ClosedTabs()[0].Record; c.ID != id || c.Agent == nil || c.Agent.Agent.ID() != name {
			t.Errorf("the tab history has %+v", c)
		}
		got, err := ts.Reopen(id, 0, "")
		must(t, err)
		if o := got.Tab.Record; o.Kind != "shell" || o.RanBefore != name {
			t.Errorf("reopened, %s is %+v", name, o)
		}
		if n := agentIn(got.Tab.Record); !n.IsZero() {
			t.Errorf("a shell is said to run %s", n.ID())
		}
	}
}

// An agent that stops at once isn't started again.
func TestAQuickExitIsNotTriedAgain(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	bin := filepath.Join(dir, "bin")
	must(t, os.MkdirAll(bin, 0o700))
	must(t, os.WriteFile(filepath.Join(bin, "codex"), []byte("#!/bin/sh\necho x >> "+dir+"/ran\nsleep 0.3\nexit 1\n"), 0o700))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	id, _ := startID(t, srv, "new-tab", ids["caller"], map[string]any{"agent": "codex", "prompt": "ONCE"})
	eventually(t, 10*time.Second, "it to exit", func() bool { return ts.Get(id) == nil && len(ts.ClosedTabs()) == 1 })
	if ts.ClosedTabs()[0].Retry {
		t.Error("it is to be tried again")
	}
	ts.retries = ts.takeRetries()
	ts.retryResumes(nil)
	if b, _ := os.ReadFile(filepath.Join(dir, "ran")); string(b) != "x\n" {
		t.Errorf("it ran %q", b)
	}
}

// A claude run inside another agent has its hooks refused, so the tab stays
// what it is.
func TestAClaudeInsideAnotherAgentIsNotTheTabs(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	kid := pidScript(t, dir, "kid", "exec sleep 60")
	bin := filepath.Join(dir, "bin")
	must(t, os.MkdirAll(bin, 0o700))
	must(t, os.WriteFile(filepath.Join(bin, "codex"), []byte("#!/bin/sh\nsh "+kid+" & wait\n"), 0o700))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	id, _ := startID(t, srv, "new-tab", ids["caller"], map[string]any{"agent": "codex"})
	before := ts.Get(id).Record
	for _, pid := range []int{scriptPID(t, dir, "kid"), ts.Get(id).Term.ProgramPID()} {
		for _, name := range []string{"SessionStart", "UserPromptSubmit", "SessionEnd"} {
			if ts.Hook(id, pid, claude.Event{Name: name, SessionID: "s1", Cwd: dir}) {
				t.Errorf("%s from pid %d was taken", name, pid)
			}
		}
	}
	if r := ts.Get(id).Record; r.Kind != "agent" || r.Claude != nil || r.Resume != "" || r.ClaudeSession != before.ClaudeSession {
		t.Errorf("the tab changed: %+v", r)
	}
}

// A Claude someone starts in the shell an agent's tab came back as is theirs:
// it doesn't take on the old agent, or its role when it's resumed.
func TestAClaudeInALeftShellIsItsOwn(t *testing.T) {
	c, err := agent.Shipped().Choose(agent.Levels{Session: agent.Pick{Agent: "codex"}})
	must(t, err)
	r := store.TabRecord{Kind: "shell", Role: "digger", Agent: &c, RanBefore: "codex"}
	applyHook(&r, 42, claude.Event{Name: "SessionStart", SessionID: "s1"}, time.Now())
	if r.Kind != "claude" || r.Agent != nil || r.Role != "" {
		t.Errorf("got %+v", r)
	}
}

// Text goes to an agent whose state isn't known without Enter, and the answer
// says so.
func TestSendToAnotherAgentLeavesOutEnter(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller", "main", "other")
	standIn(t, dir, "codex", false)
	standIn(t, dir, "paster", true)
	writeAgent(t, "paster", `{"command": ["paster"]}`)
	withSession(ts, ids["caller"], "sess-1")
	withSession(ts, ids["main"], "sess-2")
	inProject(ts, ids["main"], "p", "", "main", "P")
	ready := func(id string) {
		eventually(t, 10*time.Second, "the stand-in to be ready", func() bool { return strings.Contains(lastLines(ts.Get(id).Term, 40), "READY") })
	}
	id, _ := startID(t, srv, "new-tab", ids["caller"], map[string]any{"agent": "codex"})
	ready(id)
	// With no bracketed paste, a letter could answer something it's asking.
	_, fail := opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": "hello", "enter": true})
	wantFail(t, "with no pasting", fail, "hasn't turned on pasting")
	if err := srv.typeInto(id, "!", true); err == nil {
		t.Error("a plugin's text was typed with no pasting")
	}

	id, _ = startID(t, srv, "new-tab", ids["caller"], map[string]any{"agent": "paster"})
	ready(id)
	said, fail := opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": "hello", "enter": true})
	if fail != "" || !strings.Contains(said, "Enter wasn't pressed") {
		t.Errorf("answered %q, %q", said, fail)
	}
	paste := func(s string) string { return "\x1b[200~" + s + "\x1b[201~" }
	eventually(t, 10*time.Second, "the text", func() bool { return typedAt(dir, id) == paste("hello") })

	// A main agent types there too, though it didn't open it, but not after
	// something half typed.
	_, fail = opCall(t, srv, "send-tab", ids["main"], map[string]any{"id": id, "text": "more"})
	wantFail(t, "a main agent, with text there", fail, "something typed and not sent")
	srv.drafting(id, false)
	if _, fail = opCall(t, srv, "send-tab", ids["main"], map[string]any{"id": id, "text": " more", "enter": true}); fail != "" {
		t.Errorf("a main agent's text failed with %q", fail)
	}
	// The way a plugin's text goes in once the user has said yes to it.
	must(t, srv.typeInto(id, "!", true))
	eventually(t, 10*time.Second, "all the text", func() bool { return typedAt(dir, id) == paste("hello")+paste(" more")+paste("!") })
	if err := srv.typeInto(id, "a\rb", false); err != nil {
		t.Errorf("a line break in a paste: %v", err)
	}

	id, _ = startID(t, srv, "new-tab", ids["caller"], map[string]any{"agent": "paster"})
	ready(id)
	if _, fail = opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": "one\ntwo", "enter": true}); fail != "" {
		t.Errorf("two lines pasted failed with %q", fail)
	}
	eventually(t, 10*time.Second, "the paste", func() bool { return typedAt(dir, id) == "\x1b[200~one\ntwo\x1b[201~" })
	// This would end the paste and press Enter.
	if _, fail = opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": "x\x1b[201~\r"}); fail == "" {
		t.Error("text that ends the paste was typed")
	}
	// A flagged tab is still another agent's.
	srv.tabs.flagLook(id, "look here", false)
	if said, _ = opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": "y", "enter": true}); !strings.Contains(said, "Enter") {
		t.Errorf("once flagged, it answered %q", said)
	}
	time.Sleep(200 * time.Millisecond)
	if got := typedAt(dir, id); strings.ContainsRune(got, '\r') {
		t.Errorf("Enter was pressed: %q", got)
	}

	// A shell is as it was.
	if said, fail = opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": ids["other"], "text": "x", "enter": true}); said == "ok" || fail == "" {
		t.Errorf("a tab the caller didn't open: %q, %q", said, fail)
	}
}

// A tab nobody named is named after its agent, whatever program that runs (the
// stand-in becomes a cat, as Codex is a node).
func TestAnUnnamedAgentsTabIsNamedAfterIt(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", false)
	id, _ := startID(t, srv, "new-tab", ids["caller"], map[string]any{"agent": "codex"})
	startsOf(t, dir, id, 1)
	eventually(t, 10*time.Second, "the stand-in to become a cat", func() bool {
		_, name, _ := ts.Get(id).Term.Info()
		return name == "cat"
	})
	ts.refreshInfo(id, ts.Get(id).Term)
	if got := ts.Get(id).Record.Name; got != "Codex" {
		t.Errorf("it's named %q", got)
	}
	ts.Rename(id, "mine")
	ts.Rename(id, "")
	ts.refreshInfo(id, ts.Get(id).Term)
	if got := ts.Get(id).Record.Name; got != "Codex" {
		t.Errorf("with its name taken off, it's named %q", got)
	}
}

// An agent that flagged its tab and then exits is no Claude that stopped.
func TestAnAgentThatFlaggedAndExitsIsNoNews(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", false)
	var news atomic.Int32
	ts.listen(func(string, claudeNews, store.TabRecord) { news.Add(1) })
	id, _ := startID(t, srv, "new-tab", ids["caller"], map[string]any{"agent": "codex"})
	startsOf(t, dir, id, 1)
	ts.flagLook(id, "look", false)
	ts.takeLook(id)
	news.Store(0)
	must(t, syscall.Kill(ts.Get(id).Term.ProgramPID(), syscall.SIGKILL))
	eventually(t, 10*time.Second, "the tab to go", func() bool { return ts.Get(id) == nil && len(ts.ClosedTabs()) == 1 })
	time.Sleep(200 * time.Millisecond)
	if n := news.Load(); n != 0 {
		t.Errorf("%d pieces of news about a Claude", n)
	}
}

// A main agent is Claude even when its role names another agent, and
// project_create says so.
func TestProjectCreateSaysItsMainAgentIsClaude(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "claude", false)
	writeRole(t, "digger", "agent: codex\nmodel: deep\n", "Dig.")
	writeRole(t, "plain", "", "Dig.")
	inProject(ts, ids["caller"], "", roles.Harness, "", "")
	for role, want := range map[string]string{"digger": "codex", "plain": ""} {
		made, err := srv.makeProject(ids["caller"], projectCreateArgs{Name: "Dig " + role, Shape: "single", Role: role})
		must(t, err)
		if ts.Get(made.Tab).Record.Kind != "claude" || (made.Note != "") != (want != "") || !strings.Contains(made.Note, want) {
			t.Errorf("role %s: %+v", role, made)
		}
	}
}

// A plugin that resumes a conversation InOut knows gets the model it was
// started on, unless the plugin gives its own.
func TestAPluginsResumeKeepsTheModel(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "claude", false)
	id, _ := startID(t, srv, "new-tab", ids["caller"], map[string]any{"kind": "claude", "model": "opus"})
	session := ts.Get(id).Record.ClaudeSession
	for _, tc := range []struct{ args, want []string }{
		{nil, []string{"--model", "opus"}},
		{[]string{"--add-dir", "/x"}, []string{"--model", "opus", "--add-dir", "/x"}},
		{[]string{"--model", "haiku"}, []string{"--model", "haiku"}},
	} {
		tab, err := ts.OpenFor("tally", "", Opening{Kind: "claude", Cwd: dir, Resume: session, ClaudeArgs: tc.args})
		must(t, err)
		if want := append([]string{"claude", "--resume", session}, tc.want...); !slices.Equal(tab.Record.Argv, want) {
			t.Errorf("with %q it runs %q, want %q", tc.args, tab.Record.Argv, want)
		}
		ts.Close(tab.Record.ID)
		eventually(t, 10*time.Second, "it to close", func() bool { return ts.Get(tab.Record.ID) == nil })
	}
}

// new-tab says no to what makes no sense rather than guessing.
func TestNewTabAgentRefusals(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", false)
	for _, args := range []map[string]any{
		{"kind": "claude", "agent": "codex"},
		{"kind": "command", "argv": []string{"ls"}, "agent": "codex"},
		{"kind": "shell", "model": "m"},
		{"agent": "codx"},
		{"agent": "codex", "model": "-m"},
	} {
		if id, fail := opCall(t, srv, "new-tab", ids["caller"], args); fail == "" {
			t.Errorf("%v opened %s", args, id)
		}
	}
	if n := len(ts.List()); n != 1 {
		t.Errorf("%d tabs, want only the caller", n)
	}
}

// Another agent's output is activity: its state isn't known, so output is all
// there is to go by.
func TestAnotherAgentKeepsItsProjectOpen(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", false)
	old := time.Now().Add(-10 * 24 * time.Hour)
	p, err := srv.work.Create("Quiet", "", old)
	must(t, err)
	id, _ := startID(t, srv, "new-tab", ids["caller"], map[string]any{"agent": "codex"})
	inProject(ts, id, p.ID, "", "1A1", "")
	srv.tabs.flagLook(id, "look", false) // which gives it a Claude's record, with no Claude
	srv.tabs.takeLook(id)
	if got := srv.autoArchive(time.Now()); len(got) != 0 {
		t.Errorf("archived %v", got)
	}
}

// The window is told an agent's name only where it isn't the default.
func TestTheWindowIsToldTheAgent(t *testing.T) {
	srv, ts, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", false)
	standIn(t, dir, "claude", false)
	codex, _ := startID(t, srv, "new-tab", ids["caller"], map[string]any{"agent": "codex"})
	cl, _ := startID(t, srv, "new-tab", ids["caller"], map[string]any{"kind": "claude"})
	ts.update(cl, func(r *store.TabRecord) bool { r.Agent = nil; return true }) // as an older build saved it
	ts.mu.Lock()
	ts.tabs[codex].tab.Command = "codex -c developer_instructions=Dig"
	ts.mu.Unlock()
	for _, tc := range []struct {
		def  string
		want map[string]string
	}{{"", map[string]string{codex: "Codex"}}, {"codex", map[string]string{cl: "Claude"}}} {
		useDefaults(ts, tc.def, "")
		for _, tab := range srv.tabsMessage(ts.List()).Tabs {
			if tab.ID == codex && tab.Command != "" {
				t.Errorf("the window is told the agent's command: %q", tab.Command)
			}
			if tab.Agent != tc.want[tab.ID] {
				t.Errorf("default %q: tab %s (%s) is told as %q, want %q", tc.def, tab.Name, tab.Kind, tab.Agent, tc.want[tab.ID])
			}
		}
	}
}

// Records a build from before this wrote load, and run, as they did.
func TestOldRecordsAreAsTheyWere(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	transcripts(t, ts, "s1")
	var recs []store.TabRecord
	must(t, json.Unmarshal([]byte(`[
		{"id":"a","name":"x","kind":"claude","argv":["claude","--session-id","s1","--","Go"],"claudeSession":"s1","claudeArgs":["--model","opus"]},
		{"id":"b","name":"y","kind":"shell","argv":["/bin/sh","-l"]},
		{"id":"c","name":"z","kind":"command","argv":["npm","run","dev"]}]`), &recs))
	a, _ := ts.restored(recs[0])
	if want := []string{"claude", "--resume", "s1", "--model", "opus"}; a.Kind != "claude" || !slices.Equal(a.Argv, want) {
		t.Errorf("the Claude runs %q, want %q", a.Argv, want)
	}
	b, _ := ts.restored(recs[1])
	c, _ := ts.restored(recs[2])
	if b.Kind != "shell" || c.Kind != "shell" || c.RanBefore == "" {
		t.Errorf("the others are %+v and %+v", b, c)
	}
	if got := agentIn(recs[0]); got.ID() != "claude" || !got.Can(agent.Resume) {
		t.Errorf("an old Claude's agent is %q", got.ID())
	}
	if got := agentIn(recs[1]); !got.IsZero() {
		t.Errorf("a shell's agent is %q", got.ID())
	}
}

// roleArgv is InOut's Claude started as role, or resuming session resume when
// it isn't "". The new session's id is left off. The lines themselves are held
// by claudelines_test.go.
func roleArgv(t *testing.T, role roles.Role, resume string) []string {
	t.Helper()
	l := agent.Launch{Session: "new", Role: asRole(role, shippedClaude())}
	if resume != "" {
		l.Session, l.Resume = resume, true
	}
	cmd, err := agent.Choice{Agent: shippedClaude()}.Command(l)
	must(t, err)
	if resume != "" {
		return cmd.Argv
	}
	return cmd.Argv[:len(cmd.Argv)-2]
}

// Another agent's notes aren't shown anywhere, so it isn't told they are, even
// once it has flagged its tab.
func TestAnotherAgentsNotesAreRefused(t *testing.T) {
	srv, _, ids, dir := callServer(t, "caller")
	standIn(t, dir, "codex", true)
	id, _ := startID(t, srv, "new-tab", ids["caller"], map[string]any{"agent": "codex"})
	for _, when := range []string{"at first", "once flagged"} {
		if _, fail := opCall(t, srv, "session-notes", id, map[string]any{"notes": []string{"Look at this"}}); fail != "InOut doesn't show notes for Codex sessions yet" {
			t.Errorf("%s: %q", when, fail)
		}
		srv.tabs.flagLook(id, "stuck", false)
	}
}

// What one session sends another has nothing in it that the user can't see.
func TestSendToAnotherAgentHidesNothing(t *testing.T) {
	srv, _, ids, dir := callServer(t, "caller")
	standIn(t, dir, "paster", true)
	writeAgent(t, "paster", `{"command": ["paster"]}`)
	withSession(srv.tabs, ids["caller"], "sess-1")
	id, _ := startID(t, srv, "new-tab", ids["caller"], map[string]any{"agent": "paster"})
	eventually(t, 10*time.Second, "the stand-in to be ready", func() bool { return strings.Contains(lastLines(srv.tabs.Get(id).Term, 40), "READY") })
	if _, fail := opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": tags}); !strings.Contains(fail, "nothing was typed") {
		t.Fatalf("it gave %q", fail)
	}
	if _, fail := opCall(t, srv, "send-tab", ids["caller"], map[string]any{"id": id, "text": "hello"}); fail != "" {
		t.Fatal(fail)
	}
	eventually(t, 10*time.Second, "the text", func() bool { return typedAt(dir, id) == "\x1b[200~hello\x1b[201~" })
}
