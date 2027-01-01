package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/toolrelay"
)

// hosted is a session of tab t1 with its tools run by Host, and what Host gives
// once it ends.
func hosted(t *testing.T, via Via) (*sdk.ClientSession, chan error) {
	t.Helper()
	mine, its := net.Pipe()
	ended := make(chan error, 1)
	go func() { ended <- Host(context.Background(), "t1", os.Getenv, via, its) }()
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v0"}, nil).Connect(context.Background(), &sdk.IOTransport{Reader: mine, Writer: mine}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mine.Close() })
	return cs, ended
}

func usual(folder string) Via {
	return Via{Call: client.Call, Reachable: client.Reachable, Folder: folder}
}

// filled is arguments that fit schema, with every property given when all is true
// and otherwise only those it needs.
func filled(schema map[string]any, all bool) any {
	if e, ok := schema["enum"].([]any); ok {
		return e[0]
	}
	kind, _ := schema["type"].(string)
	if kinds, ok := schema["type"].([]any); ok {
		for _, k := range kinds {
			if k != "null" {
				kind = k.(string)
			}
		}
	}
	switch kind {
	case "object":
		out := map[string]any{}
		needed, _ := schema["required"].([]any)
		props, _ := schema["properties"].(map[string]any)
		for name, p := range props {
			need := false
			for _, n := range needed {
				need = need || n == name
			}
			if sub, ok := p.(map[string]any); ok && (all || need) {
				out[name] = filled(sub, all)
			}
		}
		return out
	case "array":
		if items, ok := schema["items"].(map[string]any); ok {
			return []any{filled(items, all)}
		}
		return []any{}
	case "integer", "number":
		return 3
	case "boolean":
		return true
	}
	return "some/words.md"
}

// Every tool says the same, and asks InOut for the same, whether `inout mcp` runs
// it or the shared program does.
func TestEveryToolIsTheSameWhenShared(t *testing.T) {
	f := startFake(t)
	t.Setenv("INOUT_OFFER_WAIT", "0")
	dir := t.TempDir()
	t.Chdir(dir)
	os.Mkdir(filepath.Join(dir, "some"), 0o700)
	os.WriteFile(filepath.Join(dir, "some", "words.md"), []byte("words"), 0o600)
	here, _ := os.Getwd()
	f.answers["plugin-tools"] = []pluginTool{{Name: "tally", Description: "Counts", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	f.answers["plugin-instructions"] = map[string]string{"text": "Tally counts."}
	f.answers["plugin-tool"] = sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "3"}}}
	f.answers["offer"] = "o1"

	old := connect(t, "t1")
	now, _ := hosted(t, usual(here))
	ctx := context.Background()
	if a, b := old.InitializeResult(), now.InitializeResult(); !reflect.DeepEqual(a, b) {
		t.Errorf("opening:\n%+v\n%+v", a, b)
	}
	listOld, err := old.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	listNow, err := now.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(listOld)
	b, _ := json.Marshal(listNow)
	if string(a) != string(b) {
		t.Error("the lists of tools differ")
	}
	if len(listOld.Tools) != len(plugin.BuiltinTools)+1 {
		t.Fatalf("%d tools", len(listOld.Tools))
	}
	try := func(cs *sdk.ClientSession, name string, args any) string {
		f.mu.Lock()
		f.calls = nil
		f.mu.Unlock()
		res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
		says, _ := json.Marshal(res)
		calls, _ := json.Marshal(f.all())
		if err != nil {
			says = []byte(err.Error())
		}
		return string(says) + "\n" + string(calls)
	}
	asked := 0
	for _, tool := range listOld.Tools {
		raw, _ := json.Marshal(tool.InputSchema)
		var schema map[string]any
		json.Unmarshal(raw, &schema)
		for _, args := range []any{filled(schema, false), filled(schema, true), map[string]any{"nothing_like_it": 1}} {
			was, is := try(old, tool.Name, args), try(now, tool.Name, args)
			if was != is {
				t.Errorf("%s with %v:\n%s\n%s", tool.Name, args, was, is)
			}
			if strings.Contains(is, `"type":"call"`) {
				asked++
			}
		}
	}
	if asked < len(listOld.Tools) {
		t.Errorf("only %d calls reached InOut", asked)
	}
}

// A session keeps the list of tools it was given across an install. One that has
// gone since, or takes other arguments now, is an error Claude can read, and
// nothing is done.
func TestAToolFromAnOlderList(t *testing.T) {
	f := startFake(t)
	f.answers["plugin-tools"] = tally
	cs, _ := hosted(t, usual("/"))
	says, bad := callTool(t, cs, "tab_paint", map[string]any{"colour": "red"})
	if !bad || !strings.Contains(says, "tab_paint") {
		t.Errorf("one that has gone: %q", says)
	}
	for _, m := range f.got() {
		t.Errorf("it made the call %s", m.Op)
	}
	before := len(f.all())
	for _, args := range []map[string]any{{"tab": "t2"}, {"id": 4}, {}} {
		says, bad := callTool(t, cs, "close_tab", args)
		if !bad || !strings.Contains(says, "id") && !strings.Contains(says, "tab") {
			t.Errorf("close_tab with %v: %q", args, says)
		}
	}
	if n := len(f.all()); n != before {
		t.Errorf("it made %d calls", n-before)
	}
}

// A session that connects again before InOut can say what the plugins' tools are has
// them once it can. Until then none is passed on, as it could be one that's turned off
// for what doesn't show in it, and that one never is.
func TestAPluginsToolAfterARestart(t *testing.T) {
	f := startFake(t)
	first, longest := firstRetry, longestRetry
	firstRetry, longestRetry = 5*time.Millisecond, 20*time.Millisecond
	var busy atomic.Bool
	busy.Store(true)
	via := usual("/")
	via.Call = func(ctx context.Context, op, tab string, args, out any) error {
		if busy.Load() && op != "plugin-tool" {
			return errors.New("busy")
		}
		return client.Call(ctx, op, tab, args, out)
	}
	off := map[string]any{"name": "tally_set", "description": "Sets it.", "inputSchema": map[string]any{"type": "object",
		"properties": map[string]any{"by\u200b": map[string]any{"type": "object"}}}}
	f.answers["plugin-tools"] = append([]any{off}, tally...)
	f.answers["plugin-tool"] = map[string]any{"content": []any{map[string]any{"type": "text", "text": "4\u200b turns"}}}
	cs, ended := hosted(t, via)
	defer func() {
		cs.Close()
		<-ended
		time.Sleep(50 * time.Millisecond) // for a try under way
		firstRetry, longestRetry = first, longest
	}()
	asked := func() (n int) {
		for _, c := range f.all() {
			if c.Op == "plugin-tool" {
				n++
			}
		}
		return n
	}
	for _, name := range []string{"tally_get", "tally_set"} {
		if says, bad := callTool(t, cs, name, nil); !bad || !strings.Contains(says, "still starting") || !strings.Contains(says, "Try again") {
			t.Errorf("%s says %q, an error %v", name, says, bad)
		}
	}
	if n := asked(); n != 0 {
		t.Errorf("the plugin was asked %d times before its tools were known", n)
	}
	busy.Store(false)
	for end := time.Now().Add(20 * time.Second); !slices.Contains(toolNames(t, cs), "tally_put"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it never has them")
		}
	}
	if says, bad := callTool(t, cs, "tally_set", nil); !bad || !strings.Contains(says, "turned this tool off") || asked() != 0 {
		t.Errorf("the one that's off says %q, an error %v, and the plugin was asked %d times", says, bad, asked())
	}
	if says, bad := callTool(t, cs, "tally_get", nil); bad || !strings.Contains(says, "4 turns") || strings.Contains(says, "\u200b") {
		t.Errorf("it says %+q, an error %v", says, bad)
	}
}

// A panic in one session's tools ends its connection and no other's, and what was
// in the call isn't logged.
func TestAPanicEndsOneSession(t *testing.T) {
	startFake(t)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	other, _ := hosted(t, usual("/"))
	via := usual("/")
	via.Call = func(ctx context.Context, op, tab string, args, out any) error {
		if op == "forum-post" {
			raw, _ := json.Marshal(args)
			panic(string(raw))
		}
		return client.Call(ctx, op, tab, args, out)
	}
	cs, ended := hosted(t, via)
	if _, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "forum_post", Arguments: map[string]any{"kind": "note", "text": "the surprise party"}}); err == nil {
		t.Error("it was answered")
	}
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Fatal("its connection is still open")
	}
	if says, bad := callTool(t, other, "whoami", nil); bad {
		t.Errorf("the other session: %s", says)
	}
	if got := logged.String(); !strings.Contains(got, "tools/call") || strings.Contains(got, "surprise") {
		t.Errorf("logged %q", got)
	}

	// And one as the session starts.
	via.Call = func(context.Context, string, string, any, any) error { panic("the surprise party") }
	mine, its := net.Pipe()
	go func() { ended <- Host(context.Background(), "t1", os.Getenv, via, its) }()
	if _, err := protocol.NewDecoder(mine).Next(); err == nil {
		t.Error("it's still open")
	}
	if err := <-ended; err == nil || strings.Contains(err.Error(), "surprise") {
		t.Errorf("got %v", err)
	}
}

// A read can be held up for ever, and a session that has gone isn't kept for it.
func TestAReadThatNeverEnds(t *testing.T) {
	startFake(t)
	reading, never := make(chan struct{}), make(chan struct{})
	readFile = func(string) (string, error) { close(reading); <-never; return "", nil }
	defer func() { close(never); readFile = readSideFile }()
	mine, its := net.Pipe()
	ended := make(chan error, 1)
	go func() { ended <- Host(context.Background(), "t1", os.Getenv, usual("/"), its) }()
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v0"}, nil).Connect(context.Background(), &sdk.IOTransport{Reader: mine, Writer: mine}, nil)
	if err != nil {
		t.Fatal(err)
	}
	go cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "open_side_view", Arguments: map[string]any{"title": "Plan", "path": "plan.md"}})
	<-reading
	its.Close()
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Fatal("it's still going")
	}
}

// A read is on a goroutine of its own, where a panic would end every session's
// tools and not only this one's.
func TestAPanicReadingAFile(t *testing.T) {
	startFake(t)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	readFile = func(string) (string, error) { panic("the surprise party") }
	defer func() { readFile = readSideFile }()
	cs, _ := hosted(t, usual("/"))
	says, bad := callTool(t, cs, "open_side_view", map[string]any{"title": "Plan", "path": "plan.md"})
	if !bad || !strings.Contains(says, "InOut's tool failed") {
		t.Errorf("it says %q", says)
	}
	if got := logged.String(); !strings.Contains(got, "reading a file") || strings.Contains(got, "surprise") {
		t.Errorf("logged %q", got)
	}
}

// A session that got no answer about the plugins as it started, from an InOut that
// was busy, has their tools and what they tell Claude once it does.
func TestAPluginsToolsComeLateWhenSharedToo(t *testing.T) {
	f := startFake(t)
	first, longest := firstRetry, longestRetry
	firstRetry, longestRetry = 5*time.Millisecond, 20*time.Millisecond
	var busy atomic.Bool
	busy.Store(true)
	via := usual("/")
	via.Call = func(ctx context.Context, op, tab string, args, out any) error {
		if busy.Load() {
			return errors.New("busy")
		}
		return client.Call(ctx, op, tab, args, out)
	}
	f.answers["plugin-tools"] = tally
	cs, ended := hosted(t, via)
	defer func() {
		cs.Close()
		<-ended
		time.Sleep(50 * time.Millisecond)
		firstRetry, longestRetry = first, longest
	}()
	busy.Store(false)
	for end := time.Now().Add(20 * time.Second); !slices.Contains(toolNames(t, cs), "tally_get"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it never has them")
		}
	}
	for _, c := range f.all() {
		if c.Op == "plugin-instructions" && strings.Contains(string(c.Args), `"late":true`) {
			return
		}
	}
	t.Error("it never asked for what they tell Claude")
}

// Every session has the same tools, so what describes them is made once and not for
// each: the program that runs them all would hold a copy a session.
func TestToolsAreDescribedOnce(t *testing.T) {
	startFake(t)
	one := func() { newServer(&server{tab: "", env: os.Getenv, via: usual("/")}) }
	one()
	if n := testing.AllocsPerRun(5, one); n > 15000 {
		t.Errorf("another session's tools took %.0f allocations", n)
	}
}

// A message it can't read ends the session, and what was in it isn't in the error,
// which is logged.
func TestAMessageItCantReadIsntLogged(t *testing.T) {
	startFake(t)
	for _, bad := range []string{`{"jsonrpc":"2.0","id":2,"error":"the surprise party"}`, `{"jsonrpc":"the surprise party","id":2,"method":"ping"}`, `"the surprise party"`} {
		mine, its := net.Pipe()
		ended := make(chan error, 1)
		go func() { ended <- Host(context.Background(), "t1", os.Getenv, usual("/"), its) }()
		go io.Copy(io.Discard, mine)
		mine.Write([]byte(bad + "\n"))
		select {
		case err := <-ended:
			if err == nil || strings.Contains(err.Error(), "surprise") {
				t.Errorf("%s: %v", bad, err)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: it's still going", bad)
		}
		mine.Close()
	}
}

// One session can have only so many calls running, and the rest wait for them, and only
// so much in them all, as every session's are held by one program.
func TestTooManyCallsAtOnce(t *testing.T) {
	startFake(t)
	finish := make(chan struct{})
	var running, most atomic.Int64
	via := usual("/")
	via.Call = func(ctx context.Context, op, tab string, args, out any) error {
		if op == "send-tab" {
			most.Store(max(most.Load(), running.Add(1)))
			<-finish
			running.Add(-1)
		}
		return nil
	}
	cs, _ := hosted(t, via)
	send := func(text string) string {
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "send_to_tab", Arguments: map[string]any{"id": "t2", "text": text}})
		if err != nil {
			return err.Error()
		}
		if res.IsError {
			return res.Content[0].(*sdk.TextContent).Text
		}
		return ""
	}
	const extra = 20
	small := make(chan string, mostCalls+extra)
	for range mostCalls + extra {
		go func() { small <- send("x") }()
	}
	for end := time.Now().Add(20 * time.Second); running.Load() < mostCalls; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("only %d are running", running.Load())
		}
	}
	large := strings.Repeat("x", 3<<20)
	const sent = mostHeld/(3<<20) + 3
	larges := make(chan string, sent)
	for range sent {
		go func() { larges <- send(large) }()
	}
	refused := 0
	for refused < 3 {
		select {
		case says := <-larges:
			if !strings.Contains(says, "nothing was done") {
				t.Fatalf("it says %q", says)
			}
			refused++
		case says := <-small:
			t.Fatalf("a small one was answered %q", says)
		case <-time.After(20 * time.Second):
			t.Fatalf("%d were refused", refused)
		}
	}
	close(finish)
	for range mostCalls + extra {
		if says := <-small; says != "" {
			t.Errorf("a small one: %s", says)
		}
	}
	for range sent - refused {
		if says := <-larges; says != "" && !strings.Contains(says, "nothing was done") {
			t.Errorf("a large one: %s", says)
		}
	}
	if most.Load() > mostCalls {
		t.Errorf("%d ran at once", most.Load())
	}
	if says := send(large); says != "" {
		t.Errorf("once they're done: %s", says)
	}
}

// A plugin's tool that the library won't take is left out, and the session has the
// rest, whether they come as it starts or later.
func TestAPluginsToolThatCantBeAdded(t *testing.T) {
	f := startFake(t)
	first, longest := firstRetry, longestRetry
	firstRetry, longestRetry = 5*time.Millisecond, 20*time.Millisecond
	defer func() { firstRetry, longestRetry = first, longest }()
	odd := map[string]any{"name": "tally_odd", "description": "x", "inputSchema": map[string]any{"type": "object",
		"properties": map[string]any{"a": map[string]any{"type": "object", "x-mcp-header": "A"}}}}
	f.answers["plugin-tools"] = append([]any{odd}, tally...)
	for _, late := range []bool{false, true} {
		var busy atomic.Bool
		busy.Store(late)
		via := usual("/")
		via.Call = func(ctx context.Context, op, tab string, args, out any) error {
			if busy.Load() {
				return errors.New("busy")
			}
			return client.Call(ctx, op, tab, args, out)
		}
		cs, _ := hosted(t, via)
		busy.Store(false)
		var names []string
		for end := time.Now().Add(20 * time.Second); !slices.Contains(names, "tally_put"); time.Sleep(5 * time.Millisecond) {
			if names = toolNames(t, cs); time.Now().After(end) {
				t.Fatalf("late %v: it has %v", late, names)
			}
		}
		if slices.Contains(names, "tally_odd") {
			t.Error("it has the odd one")
		}
	}
	time.Sleep(50 * time.Millisecond) // for a try under way
}

// Tools for a Claude that has been told what they are say so when they ask for the
// plugins' instructions, which InOut would have the session given again.
func TestToolsForAClaudeThatHasStarted(t *testing.T) {
	for _, again := range []bool{false, true} {
		f := startFake(t)
		if again {
			t.Setenv(toolrelay.AgainEnv, "1")
		}
		cs, _ := hosted(t, usual("/"))
		connect(t, "t1") // a program of its own
		toolNames(t, cs)
		asked := 0
		for _, m := range f.all() {
			if m.Op == "plugin-instructions" {
				asked++
				if says := strings.Contains(string(m.Args), `"again":true`); says != again {
					t.Errorf("again %v: it asked with %s", again, m.Args)
				}
			}
		}
		if asked != 2 {
			t.Errorf("they asked %d times", asked)
		}
	}
}

// A plugin's tool that's turned off for what doesn't show in it stays off when the
// tools are shared: a call to it isn't taken for one that came late and passed on.
func TestAToolTurnedOffStaysOffWhenShared(t *testing.T) {
	f := startFake(t)
	object := map[string]any{"type": "object"}
	f.answers["plugin-tools"] = []any{
		map[string]any{"name": "tally_set", "description": "Sets it.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"by\u200b": object}}},
	}
	f.answers["plugin-tool"] = map[string]any{"content": []any{map[string]any{"type": "text", "text": "done"}}}
	cs, _ := hosted(t, usual(t.TempDir()))
	if got, isErr := callTool(t, cs, "tally_set", nil); !isErr || !strings.Contains(got, "turned this tool off") {
		t.Errorf("it answers %q, an error %v", got, isErr)
	}
	for _, c := range f.all() {
		if c.Op == "plugin-tool" {
			t.Error("the plugin was asked")
		}
	}
}
