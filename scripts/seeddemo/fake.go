package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeModel is the model the fake says it runs: a 200k window, so a
// scenario's context figure is a share of 200,000 tokens.
const fakeModel = "claude-opus-4-5"

// fakeWindow is fakeModel's context window in tokens.
const fakeWindow = 200_000

// pollEvery is how often the fake looks for a control file.
const pollEvery = 500 * time.Millisecond

// scenario is what a seeded session's first prompt asks the fake to act
// out: `demo:<state>:<tool>:<context %>` on the first line, then what A
// typed. Tool is the tool running ("Edit pane/text.go"), or for flagged
// the line the tab is lit up with.
type scenario struct {
	State   string
	Tool    string
	Context int
	Prompt  string
}

// states are the states a scenario may start a session in. idle sends
// nothing after SessionStart.
var states = map[string]bool{"working": true, "needs-you": true, "done": true, "flagged": true, "idle": true, "story": true}

// parseScenario reads a seeded prompt. The state is up to the first colon
// after "demo:" and the context after the last, so the tool can hold colons.
func parseScenario(prompt string) (scenario, error) {
	first, rest, _ := strings.Cut(prompt, "\n")
	body, ok := strings.CutPrefix(first, "demo:")
	if !ok {
		return scenario{}, errors.New("not a demo prompt: it starts demo:<state>:<tool>:<context %>")
	}
	state, more, ok := strings.Cut(body, ":")
	i := strings.LastIndex(more, ":")
	if !ok || i < 0 {
		return scenario{}, fmt.Errorf("%q isn't demo:<state>:<tool>:<context %%>", first)
	}
	if !states[state] {
		return scenario{}, fmt.Errorf("%q isn't a state: working, needs-you, done, flagged or idle", state)
	}
	pct, err := strconv.Atoi(more[i+1:])
	if err != nil || pct < 0 || pct > 100 {
		return scenario{}, fmt.Errorf("%q isn't a context figure from 0 to 100", more[i+1:])
	}
	return scenario{State: state, Tool: more[:i], Context: pct, Prompt: rest}, nil
}

// hookEvent is a hook event's JSON as Claude Code sends it, cut down to the
// fields InOut reads.
type hookEvent struct {
	HookEventName    string            `json:"hook_event_name"`
	SessionID        string            `json:"session_id"`
	TranscriptPath   string            `json:"transcript_path"`
	Cwd              string            `json:"cwd"`
	Model            string            `json:"model,omitempty"`
	Source           string            `json:"source,omitempty"`
	Prompt           string            `json:"prompt,omitempty"`
	NotificationType string            `json:"notification_type,omitempty"`
	Message          string            `json:"message,omitempty"`
	ToolName         string            `json:"tool_name,omitempty"`
	ToolInput        map[string]string `json:"tool_input,omitempty"`
}

// fakeSession is the fake Claude's own session: its tab, session id,
// transcript and folder.
type fakeSession struct {
	Tab, Session, Transcript, Cwd, Model string
}

func (f fakeSession) event(name string) hookEvent {
	return hookEvent{HookEventName: name, SessionID: f.Session, TranscriptPath: f.Transcript, Cwd: f.Cwd}
}

func (f fakeSession) sessionStart() hookEvent {
	e := f.event("SessionStart")
	e.Model, e.Source = f.Model, "startup"
	return e
}

func (f fakeSession) promptSubmit(text string) hookEvent {
	e := f.event("UserPromptSubmit")
	e.Prompt = text
	return e
}

func (f fakeSession) preTool(tool string) hookEvent {
	e := f.event("PreToolUse")
	e.ToolName, e.ToolInput = f.toolInput(tool)
	return e
}

func (f fakeSession) postTool(tool string) hookEvent {
	e := f.event("PostToolUse")
	e.ToolName, e.ToolInput = f.toolInput(tool)
	return e
}

func (f fakeSession) notify(text string) hookEvent {
	e := f.event("Notification")
	e.NotificationType, e.Message = "permission_prompt", text
	return e
}

func (f fakeSession) stop() hookEvent { return f.event("Stop") }

// toolInput splits a tool line ("Edit pane/text.go", "Bash make test")
// into the tool's name and the input Claude Code would give it: a file
// under the session's folder for the file tools, a command for Bash.
func (f fakeSession) toolInput(tool string) (string, map[string]string) {
	name, rest, _ := strings.Cut(strings.TrimSpace(tool), " ")
	if rest == "" {
		return name, nil
	}
	switch name {
	case "Edit", "Write", "Read", "NotebookEdit":
		return name, map[string]string{"file_path": filepath.Join(f.Cwd, rest)}
	case "Bash":
		return name, map[string]string{"command": rest}
	}
	return name, nil
}

// writeTranscript writes a transcript at path whose one assistant message
// used pct% of fakeModel's window, which is all ReadContext reads.
func writeTranscript(path string, pct int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	line := map[string]any{"type": "assistant", "message": map[string]any{
		"model": fakeModel,
		"usage": map[string]int{"input_tokens": fakeWindow * pct / 100, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0},
	}}
	b, err := json.Marshal(line)
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

// fake is the fake Claude: a running copy of this program called claude.
type fake struct {
	s     fakeSession
	inout string          // the inout that runs hooks
	out   io.Writer       // the tab's terminal
	dir   string          // where control files and transcripts live
	tool  string          // the name of the tool last started, for a permission prompt's text
	goOn  chan<- struct{} // tells a story to go on, nil with none playing
}

// runFake is the program run as claude. `claude plugin ...` and `claude
// mcp ...` answer at once, as InOut expects. Anything else is a session in
// a throwaway's tab: it acts out the scenario in its prompt through real
// `inout hook` calls, then takes commands from its control file until it
// is killed.
func runFake(args []string, getenv func(string) string, home string) int {
	if len(args) > 0 {
		switch args[0] {
		case "plugin":
			if len(args) > 2 && args[1] == "list" && args[2] == "--json" {
				fmt.Println("[]")
			}
			return 0
		case "mcp":
			return 0
		case "--version", "-v":
			fmt.Println("0.0.0 (seed-demo's fake Claude Code)")
			return 0
		}
	}
	if slices.Contains(args, "-p") {
		// InOut asking a small Claude something: whether a decision reads
		// clearly. OK is that it does.
		fmt.Println(`{"result":"OK"}`)
		return 0
	}
	state, tab := getenv("INOUT_STATE_DIR"), getenv("INOUT_TAB_ID")
	realState := filepath.Join(home, ".local", "share", "inout")
	if tab == "" || state == "" || !filepath.IsAbs(state) || within(filepath.Clean(state), realState) {
		fmt.Fprintln(os.Stderr, "This claude is seed-demo's fake. It only runs in a throwaway InOut's tab (INOUT_STATE_DIR set, and not A's own).")
		return 1
	}
	inout := getenv("INOUT_BIN")
	if inout == "" {
		inout = "inout"
	}
	cwd, _ := os.Getwd()
	dir := filepath.Join(state, "demo")
	f := &fake{inout: inout, out: os.Stdout, dir: dir, s: fakeSession{Tab: tab, Session: "demo-" + tab,
		Transcript: filepath.Join(dir, "demo-"+tab+".jsonl"), Cwd: cwd, Model: fakeModel}}
	sc, err := parseScenario(promptArg(args))
	if err != nil {
		// A prompt that isn't a scenario (the harness's own) leaves the
		// session idle after one turn.
		sc = scenario{State: "done", Context: 8}
	}
	if err := writeTranscript(f.s.Transcript, sc.Context); err != nil {
		fmt.Fprintln(os.Stderr, "seed-demo's fake: can't write a transcript:", err)
	}
	f.act(sc)
	f.listen()
	return 0
}

// promptArg is the prompt on a claude command line: whatever follows "--".
func promptArg(args []string) string {
	for i, a := range args {
		if a == "--" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// act fires the events that put the session in sc's state, printing a few
// lines of conversation as it goes.
func (f *fake) act(sc scenario) {
	f.fire(f.s.sessionStart())
	if sc.State == "idle" {
		f.say("✻ Ready")
		return
	}
	if sc.State == "story" {
		f.story(sc)
		return
	}
	prompt := strings.TrimSpace(sc.Prompt)
	if prompt == "" {
		prompt = "carry on with the plan"
	}
	f.say("> " + strings.ReplaceAll(prompt, "\n", "\n  "))
	f.say("")
	f.fire(f.s.promptSubmit(prompt))
	f.say("● I'll pick up where the plan says and keep going.")
	f.say("")
	switch sc.State {
	case "working", "needs-you":
		// A finished tool first, so the server reads the transcript's
		// context figure (it does on PostToolUse and Stop).
		read := "Read README.md"
		if name, rest, _ := strings.Cut(sc.Tool, " "); rest != "" && name != "Bash" {
			read = "Read " + rest
		}
		f.fire(f.s.preTool(read))
		f.fire(f.s.postTool(read))
		f.say("● " + toolCall(read))
		f.say("  ⎿ 212 lines")
		if sc.Tool != "" {
			f.fire(f.s.preTool(sc.Tool))
			f.say("● " + toolCall(sc.Tool))
		}
		if sc.State == "needs-you" {
			f.needsYou("")
		} else {
			f.say("✻ Working… (esc to interrupt)")
		}
	case "done", "flagged":
		f.fire(f.s.stop())
		f.say("● Done for now.")
		if sc.State == "flagged" {
			f.flag(sc.Tool)
		}
	}
}

// toolCall is a tool line as Claude Code prints it: Edit(pane/text.go).
func toolCall(tool string) string {
	name, rest, _ := strings.Cut(tool, " ")
	if rest == "" {
		return name
	}
	return name + "(" + rest + ")"
}

func (f *fake) needsYou(text string) {
	if text == "" {
		text = "Claude needs your permission to use " + cmp.Or(f.tool, "Bash")
	}
	f.fire(f.s.notify(text))
	f.say("")
	f.say("● " + text)
	f.say("  ❯ 1. Yes   2. No, and tell Claude what to do differently")
}

func (f *fake) flag(text string) {
	if text == "" {
		text = "needs a look"
	}
	cmd := exec.Command(f.inout, "look", text)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		f.say("(inout look failed: " + err.Error() + ")")
		return
	}
	f.say("● " + text)
}

// listen acts on the control file seed-demo state writes, every pollEvery,
// for ever: `needs-you [text]`, `flagged [text]`, `working [tool]`, `done`
// `tool <name> <json>` (call an inout mcp tool) or `call <op> <json>` (make a
// server call, see callFrom) and `go` (a story goes on). The file is removed once read.
func (f *fake) listen() {
	path := filepath.Join(f.dir, f.s.Tab+".cmd")
	for {
		time.Sleep(pollEvery)
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		os.Remove(path)
		f.command(strings.TrimSpace(string(b)))
	}
}

// command does one control file command.
func (f *fake) command(line string) {
	verb, text, _ := strings.Cut(line, " ")
	text = strings.TrimSpace(text)
	switch verb {
	case "needs-you":
		f.needsYou(text)
	case "flagged":
		f.flag(text)
	case "working":
		if text == "" {
			text = "Bash go test ./..."
		}
		f.say("")
		f.fire(f.s.promptSubmit("keep going"))
		f.fire(f.s.preTool(text))
		f.say("● " + toolCall(text))
	case "done":
		f.fire(f.s.stop())
		f.say("● Done for now.")
	case "tool":
		f.callTool(text)
	case "call":
		f.call(text)
	case "go":
		select {
		case f.goOn <- struct{}{}:
		default: // no story, or it has been told
		}
	default:
		f.say("(seed-demo: no such command " + verb + ")")
	}
}

// callAnswer is what a call the fake made gave, for callFrom.
type callAnswer struct {
	Data  json.RawMessage
	Error string
}

// call makes a server call from this tab, `<op> <json>`, and leaves the
// answer beside the control file.
func (f *fake) call(text string) {
	op, args, _ := strings.Cut(text, " ")
	var a callAnswer
	if err := call(op, f.s.Tab, json.RawMessage(args), &a.Data); err != nil {
		a = callAnswer{Error: err.Error()}
	}
	b, err := json.Marshal(a)
	path := filepath.Join(f.dir, f.s.Tab+".answer")
	if err == nil {
		err = os.WriteFile(path+".tmp", b, 0o600)
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		f.say("(seed-demo: " + err.Error() + ")")
	}
}

// toolWait is the longest the fake gives one tool call: a command in
// open_side_view runs for up to 30 seconds.
const toolWait = time.Minute

// toolNameOK is whether name could be a tool's: lower case letters, digits
// and underscores.
func toolNameOK(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r != '_' && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// toolCommand is the control file line for calling tool name with args, a
// JSON object ("" for none). It is one line: whatever layout args had is
// closed up, and a newline inside a string stays the escape \n.
func toolCommand(name, args string) (string, error) {
	if !toolNameOK(name) {
		return "", fmt.Errorf("%q isn't a tool name: lower case letters, digits and underscores", name)
	}
	if strings.TrimSpace(args) == "" {
		args = "{}"
	}
	var obj map[string]any
	dec := json.NewDecoder(strings.NewReader(args))
	if err := dec.Decode(&obj); err != nil || obj == nil {
		return "", fmt.Errorf("the arguments aren't a JSON object: %v", cmp.Or(err, errors.New("null")))
	}
	if dec.More() {
		return "", errors.New("the arguments are more than one JSON value")
	}
	var one bytes.Buffer
	if err := json.Compact(&one, []byte(args)); err != nil {
		return "", err
	}
	return name + " " + one.String(), nil
}

// parseToolCommand is toolCommand's line taken apart.
func parseToolCommand(text string) (string, map[string]any, error) {
	name, raw, _ := strings.Cut(strings.TrimSpace(text), " ")
	if !toolNameOK(name) {
		return "", nil, fmt.Errorf("%q isn't a tool name", name)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(raw), &args); err != nil || args == nil {
		return "", nil, fmt.Errorf("the arguments aren't a JSON object: %q", raw)
	}
	return name, args, nil
}

// callTool has the fake do what Claude Code would: start a real `inout mcp`
// in this tab (it has the tab's INOUT_TAB_ID and INOUT_SOCKET, and its
// folder), call the tool over MCP and print its answer. text is
// toolCommand's line. It runs only here, after runFake's checks that this
// is a throwaway's tab.
func (f *fake) callTool(text string) {
	name, args, err := parseToolCommand(text)
	if err != nil {
		f.say("(seed-demo: " + err.Error() + ")")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), toolWait)
	defer cancel()
	cmd := exec.Command(f.inout, "mcp")
	cmd.Stderr = io.Discard
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "seed-demo", Version: "0"}, nil).Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		f.say("(seed-demo: can't start inout mcp: " + err.Error() + ")")
		return
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		f.say("(seed-demo: " + name + " failed: " + err.Error() + ")")
		return
	}
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	answer := strings.Join(parts, "\n")
	if res.IsError {
		answer = "Error: " + answer
	}
	f.say("")
	f.say("● " + strings.ReplaceAll(answer, "\n", "\n  "))
}

// fire runs `inout hook` with e on its stdin, as this program's own child,
// so the server sees the hook come from the tab's program. What the hook
// prints is Claude's context and is dropped.
func (f *fake) fire(e hookEvent) {
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	if e.HookEventName == "PreToolUse" {
		f.tool = e.ToolName
	}
	cmd := exec.Command(f.inout, "hook")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(b), io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		f.say("(inout hook failed: " + err.Error() + ")")
	}
}

func (f *fake) say(line string) { fmt.Fprintln(f.out, line) }
