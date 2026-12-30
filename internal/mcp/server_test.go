package mcp

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// fakeServer answers calls on a socket that INOUT_SOCKET points at: each
// op's answer from answers, or an error for one in fails. It records the
// calls it gets.
type fakeServer struct {
	mu      sync.Mutex
	calls   []protocol.Message
	answers map[string]any
	fails   map[string]string
}

func startFake(t *testing.T) *fakeServer {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "iomcp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	t.Setenv("INOUT_SOCKET", socket)
	f := &fakeServer{answers: map[string]any{}, fails: map[string]string{}}
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(nc)
		}
	}()
	return f
}

func (f *fakeServer) serve(nc net.Conn) {
	defer nc.Close()
	m, err := protocol.NewDecoder(nc).Next()
	if err != nil {
		return
	}
	f.mu.Lock()
	f.calls = append(f.calls, m)
	answer, fail := f.answers[m.Op], f.fails[m.Op]
	f.mu.Unlock()
	reply := protocol.Message{Type: protocol.TypeReply, ID: m.ID, Error: fail}
	if fail == "" {
		reply.Data, _ = json.Marshal(answer)
	}
	protocol.NewEncoder(nc).Send(reply)
}

// got is the calls made, leaving out the plugin-tools and plugin-instructions
// every server in a tab makes as it starts.
func (f *fakeServer) got() []protocol.Message {
	return slices.DeleteFunc(f.all(), func(m protocol.Message) bool { return m.Op == "plugin-tools" || m.Op == "plugin-instructions" })
}

func (f *fakeServer) all() []protocol.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// connect runs an MCP server for tab and connects a client to it in memory.
func connect(t *testing.T, tab string) *sdk.ClientSession {
	t.Helper()
	return connectWith(t, tab, os.Getenv)
}

// connectWith is connect with the server started with environment env.
func connectWith(t *testing.T, tab string, env func(string) string) *sdk.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := sdk.NewInMemoryTransports()
	ss, err := NewServer(tab, env).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// callTool calls tool with args, returning its text and whether it is an error.
func callTool(t *testing.T, cs *sdk.ClientSession, tool string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("calling %s: %v", tool, err)
	}
	var text []string
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			text = append(text, tc.Text)
		}
	}
	return strings.Join(text, "\n"), res.IsError
}

// boardListSays is board_list's description, the one that takes more
// than a sentence: what it can list, and that a big board is too long to read
// whole.
const boardListSays = "This project's board cards, by column: all of them, those with a search word, or one column. With project, another project's of the same repo; with repo true, every project's, each with its id, name and cards, the repo's own project first. On a big board, give a column or a search word."

// sessionNotesSays is session_notes' description, the one that has to say
// what counts, so the agent needs no more than the tool list.
const sessionNotesSays = "Puts up to 5 short notes in your session's summary in the user's window: what they need to know about this session and can't see elsewhere, such as a choice you made that they may want to change, something you left out on purpose, a risk, or what to check first. Each call replaces the whole list, so send every note that's still true; an empty list clears them. Not for progress, what you're doing now, your plan, links or questions: those have their own places. Main session only, not a subagent."

// boardParagraph is what the instructions say of the board.
const boardParagraph = "\nIn a project, the board (board_add, board_list, board_update) holds cards in todo, doing and done. " +
	"Add a card for an idea or task you found but aren't doing now, or something the user wants later. " +
	"When you start one, move it to doing; when it's finished and checked, move it to done. " +
	"Never move a card the user added (its \"by\" key is A) to done unless you did the work.\n"

func TestToolsAndInstructions(t *testing.T) {
	cs := connect(t, "tab1")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if d := tool.Description; tool.Name == "board_list" {
			if d != boardListSays {
				t.Errorf("board_list's description is %q", d)
			}
		} else if tool.Name == "open_side_view" {
			// Several sentences, and worded in TestSideToolDescriptions.
		} else if tool.Name == "session_notes" {
			if d != sessionNotesSays {
				t.Errorf("session_notes' description is %q", d)
			}
		} else if d == "" || strings.Count(d, ". ") > 0 || !strings.HasSuffix(d, ".") {
			t.Errorf("%s's description %q isn't one sentence", tool.Name, d)
		}
		if tool.Name == "board_update" {
			schema, err := json.Marshal(tool.InputSchema)
			if err != nil {
				t.Fatal(err)
			}
			for _, says := range []string{`"a new title"`, `"new notes, in place of the old ones: include what should stay"`} {
				if !strings.Contains(string(schema), `"description":`+says) {
					t.Errorf("board_update's arguments don't say %s: %s", says, schema)
				}
			}
		}
	}
	slices.Sort(names)
	want := []string{"agents_list", "board_add", "board_list", "board_update", "close_side_view", "close_tab", "flag", "forum_post", "forum_read", "goto_tab", "harness_history", "list_tabs", "move_tab", "new_tab",
		"notes_path", "notifications_list", "offer_file", "open_side_view", "pins", "project_close", "project_create", "project_grow", "project_path", "project_restore", "project_set_repo", "project_status", "projects_list", "read_tab",
		"repo_home_create", "repo_memory", "role_write", "roles_list", "run_action", "send_to_tab", "session_notes", "session_open", "sessions_find", "settings", "start_session", "themes", "update_tab", "whoami"}
	if !slices.Equal(names, want) {
		t.Fatalf("tools %v, want %v", names, want)
	}
	if got := cs.InitializeResult().Instructions; got != Instructions {
		t.Fatalf("instructions %q", got)
	}
	if !strings.Contains(Instructions, "\nTo put something beside this session for the user to look at (a flowchart, an overview, a plan to read), use open_side_view. To give them a file to open or edit, such as a plan to approve, use offer_file rather than opening it yourself.\n") {
		t.Error("the instructions don't say when to use open_side_view and when offer_file")
	}
	if !strings.Contains(Instructions, "or work still running in the background. Clear it once it's settled.\nUse session_notes for what the user needs to know about this session and can't see elsewhere; the tool says what counts.\n") {
		t.Errorf("instructions lack the session_notes line after flag's")
	}
	if !strings.HasPrefix(Instructions, `You're running in a tab of InOut ("inout"), the user's own terminal app: it holds their tabs, keeps them running when its window closes, and can reload a tab onto a newer build of itself. Keep your tabs tidy:`+"\n") ||
		!strings.HasSuffix(Instructions, `"inout help" lists the other commands.`) ||
		!strings.Contains(Instructions, "use new_tab") || !strings.Contains(Instructions, "inout tab new --under --claude") ||
		!strings.Contains(Instructions, "start_session") || !strings.Contains(Instructions, boardParagraph) || !strings.Contains(Instructions, `post status with affects ["main"]`) {
		t.Fatalf("instructions aren't the brief's: %q", Instructions)
	}
	// The same as the SessionStart note (internal/cli/hook_test.go).
	for _, want := range []string{
		"send_to_tab only works on a tab this session opened",
		"Never give the user a command to type or paste, not even \"run this in any terminal\".",
		"Send it with enter, so all they do is answer the prompt.",
		"Only if you can't run it for them, because it's a security risk or they haven't OK'd it yet, type it without enter, so it waits there until they press Enter.",
		"tell them the tab's number and project",
		"Never use pkill or killall: what they match can be the user's own sessions, and on a Mac an option after the pattern counts as another pattern. To stop programs you started, list them, check each one is running from your own folder, and stop those by process id.",
		"Clear it once it's settled.",
	} {
		if !strings.Contains(Instructions, want) {
			t.Errorf("instructions lack %q", want)
		}
	}
}

func TestOutsideAnInOutTab(t *testing.T) {
	startFake(t)
	cs := connect(t, "")
	for _, tool := range []string{"whoami", "list_tabs", "notes_path"} {
		if got, isErr := callTool(t, cs, tool, nil); got != notInTab || isErr {
			t.Fatalf("%s outside a tab gave %q (error %v)", tool, got, isErr)
		}
	}
	if got, _ := callTool(t, cs, "flag", map[string]any{"text": "stuck"}); got != notInTab {
		t.Fatalf("flag outside a tab gave %q", got)
	}
}

func TestNoServer(t *testing.T) {
	t.Setenv("INOUT_SOCKET", filepath.Join(t.TempDir(), "none"))
	cs := connect(t, "tab1")
	if got, isErr := callTool(t, cs, "whoami", nil); got != noServer || isErr {
		t.Fatalf("whoami with no server gave %q (error %v)", got, isErr)
	}
}

func TestFlagReachesLook(t *testing.T) {
	f := startFake(t)
	f.answers["look"] = "flagged"
	cs := connect(t, "tab1")
	if got, isErr := callTool(t, cs, "flag", map[string]any{"text": "Which region?"}); got != "flagged" || isErr {
		t.Fatalf("flag gave %q (error %v)", got, isErr)
	}
	calls := f.got()
	if len(calls) != 1 || calls[0].Op != "look" || calls[0].Caller != "tab1" || string(calls[0].Args) != `{"text":"Which region?"}` {
		t.Fatalf("the server got %+v", calls)
	}
}

func TestSessionNotesReachTheServer(t *testing.T) {
	f := startFake(t)
	f.answers["session-notes"] = "The user can see 1 note."
	cs := connect(t, "tab1")
	if got, isErr := callTool(t, cs, "session_notes", map[string]any{"notes": []string{"a"}}); got != "The user can see 1 note." || isErr {
		t.Fatalf("session_notes gave %q (error %v)", got, isErr)
	}
	if got, _ := callTool(t, cs, "session_notes", map[string]any{"notes": []string{}}); got != "The user can see 1 note." {
		t.Fatalf("an empty list gave %q", got)
	}
	calls := f.got()
	if len(calls) != 2 || calls[0].Op != "session-notes" || calls[0].Caller != "tab1" || string(calls[0].Args) != `{"notes":["a"]}` || string(calls[1].Args) != `{"notes":[]}` {
		t.Fatalf("the server got %+v", calls)
	}
	if got, _ := callTool(t, connect(t, ""), "session_notes", map[string]any{"notes": []string{"a"}}); got != notInTab {
		t.Fatalf("outside a tab gave %q", got)
	}
}

func TestOpErrorsAreToolErrors(t *testing.T) {
	f := startFake(t)
	f.fails["send-tab"] = "tab 4 wasn't opened by this session"
	cs := connect(t, "tab1")
	got, isErr := callTool(t, cs, "send_to_tab", map[string]any{"id": "x", "text": "ls", "enter": true})
	if !isErr || got != "tab 4 wasn't opened by this session" {
		t.Fatalf("send_to_tab gave %q (error %v)", got, isErr)
	}
	if calls := f.got(); len(calls) != 1 || string(calls[0].Args) != `{"id":"x","text":"ls","enter":true}` {
		t.Fatalf("the server got %+v", calls)
	}
}

// offer_file waits for A's pick like inout offer, and gives a relative
// path as a full one.
func TestOfferFileWaits(t *testing.T) {
	f := startFake(t)
	f.answers["offer"] = "o1"
	f.answers["offer-result"] = "viewed"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plan.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	cs := connect(t, "tab1")
	if got, isErr := callTool(t, cs, "offer_file", map[string]any{"path": "plan.md", "line": 3}); got != "viewed" || isErr {
		t.Fatalf("offer_file gave %q (error %v)", got, isErr)
	}
	calls := f.got()
	var args struct {
		Path string `json:"path"`
		Line int    `json:"line"`
	}
	json.Unmarshal(calls[0].Args, &args)
	if calls[0].Op != "offer" || args.Path != filepath.Join(dir, "plan.md") || args.Line != 3 || calls[1].Op != "offer-result" {
		t.Fatalf("the server got %+v", calls)
	}
}

// offer_file waits as long as INOUT_OFFER_WAIT in the environment it was
// started with says, and an offer InOut didn't take is a tool error.
func TestOfferFileWaitAndRefusal(t *testing.T) {
	f := startFake(t)
	f.answers["offer"] = "o1"
	f.answers["offer-result"] = ""
	path := filepath.Join(t.TempDir(), "plan.md")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(k string) string {
		if k == "INOUT_OFFER_WAIT" {
			return "0.3"
		}
		return ""
	}
	cs := connectWith(t, "tab1", env)
	start := time.Now()
	if got, isErr := callTool(t, cs, "offer_file", map[string]any{"path": path}); got != "still waiting" || isErr {
		t.Fatalf("offer_file gave %q (error %v)", got, isErr)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("waited %v with INOUT_OFFER_WAIT=0.3", took)
	}
	f.mu.Lock()
	f.answers["offer"] = ""
	f.mu.Unlock()
	if got, isErr := callTool(t, cs, "offer_file", map[string]any{"path": path}); got != "InOut didn't take the offer" || !isErr {
		t.Fatalf("an offer not taken gave %q (error %v)", got, isErr)
	}
}

// TestMain keeps every test off A's live InOut: no call reaches a server
// the test didn't start.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "inout-mcp-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("INOUT_CONFIG_DIR", filepath.Join(dir, "config"))
	os.Setenv("INOUT_STATE_DIR", filepath.Join(dir, "state"))
	os.Setenv("INOUT_SOCKET", "")
	os.Setenv("INOUT_TAB_ID", "")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// toolNames is the tools cs lists, sorted.
func toolNames(t *testing.T, cs *sdk.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}

func TestOwnToolsMatchBuiltinList(t *testing.T) {
	f := startFake(t)
	f.answers["plugin-tools"] = []any{}
	want := slices.Clone(plugin.BuiltinTools)
	slices.Sort(want)
	if got := toolNames(t, connect(t, "tab1")); !slices.Equal(got, want) {
		t.Fatalf("own tools %v, plugin.BuiltinTools %v", got, want)
	}
}

func TestPluginToolsListed(t *testing.T) {
	f := startFake(t)
	f.answers["plugin-tools"] = []any{
		map[string]any{"name": "tally_get", "description": "How many turns.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}},
		// Never listed: not an object schema, and one of inout mcp's own.
		map[string]any{"name": "tally_bad", "description": "Bad.", "inputSchema": map[string]any{"type": "array"}},
		map[string]any{"name": "whoami", "description": "Mine.", "inputSchema": map[string]any{"type": "object"}},
	}
	f.answers["plugin-tool"] = map[string]any{"content": []any{map[string]any{"type": "text", "text": "4 turns"}}}
	cs := connect(t, "tab1")
	names := toolNames(t, cs)
	if len(names) != len(plugin.BuiltinTools)+1 || !slices.Contains(names, "tally_get") {
		t.Fatalf("tools %v", names)
	}
	res, _ := cs.ListTools(context.Background(), nil)
	for _, tool := range res.Tools {
		if tool.Name == "whoami" && tool.Description == "Mine." {
			t.Error("a plugin's tool replaced whoami")
		}
	}

	if got, isErr := callTool(t, cs, "tally_get", map[string]any{"tab": "t2"}); got != "4 turns" || isErr {
		t.Fatalf("tally_get gave %q (error %v)", got, isErr)
	}
	var last protocol.Message
	for _, c := range f.got() {
		if c.Op == "plugin-tool" {
			last = c
		}
	}
	if last.Caller != "tab1" || string(last.Args) != `{"tool":"tally_get","args":{"tab":"t2"}}` {
		t.Fatalf("the server got %+v", last)
	}

	f.mu.Lock()
	f.answers["plugin-tool"] = map[string]any{"content": []any{map[string]any{"type": "text", "text": "no such tab"}}, "isError": true}
	f.mu.Unlock()
	if got, isErr := callTool(t, cs, "tally_get", nil); got != "no such tab" || !isErr {
		t.Fatalf("an isError answer gave %q (error %v)", got, isErr)
	}

	f.mu.Lock()
	f.fails["plugin-tool"] = "Tally didn't answer in time"
	f.mu.Unlock()
	if got, isErr := callTool(t, cs, "tally_get", nil); got != "Tally didn't answer in time" || !isErr {
		t.Fatalf("a failed call gave %q (error %v)", got, isErr)
	}

	t.Setenv("INOUT_SOCKET", filepath.Join(t.TempDir(), "none"))
	if got, isErr := callTool(t, cs, "tally_get", nil); got != noServer || isErr {
		t.Fatalf("with no server gave %q (error %v)", got, isErr)
	}
}

// Outside a tab, or with no server at start, only its own tools are listed.
func TestPluginToolsNeedATabAndAServer(t *testing.T) {
	f := startFake(t)
	f.answers["plugin-tools"] = []any{map[string]any{"name": "tally_get", "description": "How many turns.", "inputSchema": map[string]any{"type": "object"}}}
	if got := toolNames(t, connect(t, "")); len(got) != len(plugin.BuiltinTools) {
		t.Errorf("outside a tab: %v", got)
	}
	if calls := f.all(); len(calls) != 0 {
		t.Errorf("outside a tab it called %+v", calls)
	}
	t.Setenv("INOUT_SOCKET", filepath.Join(t.TempDir(), "none"))
	if got := toolNames(t, connect(t, "tab1")); len(got) != len(plugin.BuiltinTools) {
		t.Errorf("with no server: %v", got)
	}
}

// What plugins tell Claude is added after inout mcp's own instructions, and
// only inside a tab with a server running.
func TestPluginInstructionsAppended(t *testing.T) {
	f := startFake(t)
	f.answers["plugin-instructions"] = map[string]any{"text": "\n\n## Fake\n\nAsk before you add."}
	if got, want := connect(t, "tab1").InitializeResult().Instructions, Instructions+"\n\n## Fake\n\nAsk before you add."; got != want {
		t.Errorf("in a tab: %q", got)
	}
	if got := connect(t, "").InitializeResult().Instructions; got != Instructions {
		t.Errorf("outside a tab: %q", got)
	}
	t.Setenv("INOUT_SOCKET", filepath.Join(t.TempDir(), "none"))
	if got := connect(t, "tab1").InitializeResult().Instructions; got != Instructions {
		t.Errorf("with no server: %q", got)
	}
}

// The project tools (start_session, the forum's, project_path and the
// harness's) each make their call with what Claude gave, a relative cwd
// made full.
func TestProjectToolsReachTheServer(t *testing.T) {
	f := startFake(t)
	f.answers["start-session"] = "t9"
	f.answers["forum-post"] = "p3"
	f.answers["forum-read"] = []map[string]any{{"id": "p1", "kind": "note", "text": "hi"}}
	f.answers["board-add"] = "b12"
	f.answers["board-list"] = []map[string]any{{"id": "b12", "column": "todo"}}
	f.answers["board-update"] = "b12"
	f.answers["project-path"] = "/state/projects/ab-616"
	f.answers["projects-list"] = []map[string]any{{"id": "ab-616"}}
	f.answers["project-status"] = map[string]any{"id": "ab-616"}
	f.answers["project-set-repo"] = map[string]any{"project": "ab-616", "repo": "/src/kitchen-timer"}
	f.answers["repo-home-create"] = "made"
	f.answers["repo-memory"] = "## For good"
	f.answers["project-create"] = map[string]any{"project": "ab-901", "tab": "t10"}
	f.answers["move-tab"] = "moved 1 tabs"
	f.answers["themes"] = "made"
	f.answers["roles-list"] = []map[string]any{{"name": "writer"}}
	f.answers["role-write"] = "/roles/tester.md"
	f.answers["project-grow"] = "t11"
	f.answers["harness-history"] = "2026-12-01 A: AB-616"
	f.answers["project-restore"] = "restored ab-616"
	f.answers["project-close"] = "closed ab-616: 3 tabs"
	dir := t.TempDir()
	t.Chdir(dir)
	cs := connect(t, "tab1")
	for _, tc := range []struct {
		tool   string
		args   map[string]any
		answer string
		op     string
		sent   string
	}{
		{"start_session", map[string]any{"role": "builder", "prompt": "Build 1B.", "key": "1B1", "title": "Expired sign-in", "cwd": "sub"}, "t9",
			"start-session", `{"role":"builder","prompt":"Build 1B.","key":"1B1","title":"Expired sign-in","cwd":"` + filepath.Join(dir, "sub") + `"}`},
		{"start_session", map[string]any{"role": "reviewer", "worktree": "1b-review"}, "t9",
			"start-session", `{"role":"reviewer","worktree":"1b-review"}`},
		{"forum_post", map[string]any{"kind": "status", "text": "1B is done.", "affects": []string{"main"}, "replyTo": "p2"}, "p3",
			"forum-post", `{"kind":"status","text":"1B is done.","affects":["main"],"replyTo":"p2"}`},
		{"forum_read", map[string]any{"since": "p0"}, `[{"id":"p1","kind":"note","text":"hi"}]`,
			"forum-read", `{"since":"p0"}`},
		{"board_add", map[string]any{"title": "Try the board", "notes": "Later.", "column": "doing"}, "b12",
			"board-add", `{"title":"Try the board","notes":"Later.","column":"doing"}`},
		{"board_add", map[string]any{"title": "Only a title"}, "b12", "board-add", `{"title":"Only a title"}`},
		{"board_list", map[string]any{"search": "board", "column": "todo"}, `[{"column":"todo","id":"b12"}]`,
			"board-list", `{"search":"board","column":"todo"}`},
		{"board_list", nil, `[{"column":"todo","id":"b12"}]`, "board-list", `{}`},
		// Only what's given is sent: a move must not blank the title or notes, nor clear who's on the card.
		{"board_update", map[string]any{"id": "b12", "column": "doing"}, "b12", "board-update", `{"id":"b12","column":"doing"}`},
		{"board_update", map[string]any{"id": "b12", "title": "New", "notes": "More", "take": true}, "b12",
			"board-update", `{"id":"b12","title":"New","notes":"More","take":true}`},
		{"board_update", map[string]any{"id": "b12", "take": false}, "b12", "board-update", `{"id":"b12"}`},
		{"project_path", nil, "/state/projects/ab-616", "project-path", ``},
		{"projects_list", nil, `[{"id":"ab-616"}]`, "projects-list", ``},
		{"project_status", map[string]any{"project": "ab-616"}, `{"id":"ab-616"}`, "project-status", `{"project":"ab-616"}`},
		{"project_set_repo", map[string]any{"repo": "kitchen-timer"}, `{"project":"ab-616","repo":"/src/kitchen-timer"}`,
			"project-set-repo", `{"repo":"kitchen-timer"}`},
		{"repo_home_create", map[string]any{"repo": "kitchen-timer"}, "made",
			"repo-home-create", `{"repo":"kitchen-timer"}`},
		{"repo_home_create", map[string]any{"repo": "./sub", "project": "ab-616"}, "made",
			"repo-home-create", `{"repo":"` + filepath.Join(dir, "sub") + `","project":"ab-616"}`},
		{"repo_memory", nil, "## For good", "repo-memory", ``},
		{"project_create", map[string]any{"name": "AB-901", "shape": "single", "role": "writer", "prompt": "Draft it.", "cwd": "sub"},
			`{"project":"ab-901","tab":"t10"}`, "project-create",
			`{"name":"AB-901","shape":"single","role":"writer","prompt":"Draft it.","cwd":"` + filepath.Join(dir, "sub") + `"}`},
		{"move_tab", map[string]any{"id": "t3", "project": ""}, "moved 1 tabs", "move-tab", `{"id":"t3","project":""}`},
		{"themes", map[string]any{"action": "make", "id": "nord", "colours": map[string]any{"accent": "#d08770"}}, "made", "themes", `{"action":"make","id":"nord","colours":{"accent":"#d08770"}}`},
		{"roles_list", nil, `[{"name":"writer"}]`, "roles-list", ``},
		{"role_write", map[string]any{"name": "tester", "content": "x"}, "/roles/tester.md", "role-write", `{"name":"tester","content":"x"}`},
		{"project_grow", map[string]any{"brief": "Bigger."}, "t11", "project-grow", `{"brief":"Bigger."}`},
		{"project_restore", map[string]any{"project": "ab-616"}, "restored ab-616", "project-restore", `{"project":"ab-616"}`},
		{"project_close", map[string]any{"project": "ab-616"}, "closed ab-616: 3 tabs", "project-close", `{"project":"ab-616"}`},
		{"project_close", nil, "closed ab-616: 3 tabs", "project-close", `{}`},
		{"harness_history", map[string]any{"query": "AB-616"}, "2026-12-01 A: AB-616", "harness-history", `{"query":"AB-616"}`},
	} {
		before := len(f.got())
		if got, isErr := callTool(t, cs, tc.tool, tc.args); got != tc.answer || isErr {
			t.Errorf("%s gave %q (error %v)", tc.tool, got, isErr)
		}
		calls := f.got()
		if len(calls) != before+1 || calls[before].Op != tc.op || string(calls[before].Args) != tc.sent {
			t.Errorf("%s: the server got %+v, want %s %s", tc.tool, calls[before:], tc.op, tc.sent)
		}
	}
}

// A start_session with a worktree waits longer than the server lets git
// run, so Claude hears how it went; without one it waits as long as any call.
func TestStartSessionWaitsForTheWorktree(t *testing.T) {
	if got := startWait(startArgs{Role: "builder", Worktree: "1b"}); got != worktreeCallWait || got <= 60*time.Second {
		t.Fatalf("with a worktree it waits %v", got)
	}
	if got := startWait(startArgs{Role: "builder"}); got != callWait {
		t.Fatalf("without one it waits %v", got)
	}
}
