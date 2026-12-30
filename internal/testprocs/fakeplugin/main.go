// Command fakeplugin is a plugin for tests. It follows a JSON script in
// FAKEPLUGIN and writes every message it receives, one per line, to the
// file FAKEPLUGIN_LOG names. On start it writes its folder and its INOUT_*
// and FAKE_* variables to stderr, so a test can check what it was given.
//
// Script fields:
//
//	api            the level it answers initialize with (default 1)
//	subscribe      the events it answers initialize with
//	answers        its answer to each request it says it answers, by method
//	initDelayMs    how long it waits before answering initialize
//	exitAfterInit  exit with exitCode straight after answering initialize
//	exitCode       the status it exits with
//	ignoreShutdown don't answer shutdown, and keep running
//	ignoreTerm     ignore SIGTERM
//	noRead         stop reading stdin once initialize has arrived
//	readDelayMs    how long it waits after reading each line (a slow reader)
//	garbage        write a line that isn't JSON first
//	answerDelayMs  how long it waits before answering any other request
//	toolResult     its answer to mcp/call
//	on             a list of {event, method, params, count, noWait}: when a
//	               notification or request whose method is event arrives,
//	               send request method with params count times (default 1),
//	               waiting for each answer unless noWait, before answering
//	               what arrived. In params, the string "$tab" becomes the
//	               received params.tab, "$args.tab" params.args.tab, "$call"
//	               the received request's id, and "$params.<dotted.path>"
//	               the value at that path in the received params. The
//	               method "exit" exits with exitCode instead.
//	afterInit      a list like on (event unused, plus notify: send it as a
//	               notification): sent straight after answering initialize,
//	               before anything else is read. Requests here aren't
//	               waited for.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/signal"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

type onEntry struct {
	Event  string          `json:"event"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Count  int             `json:"count"`
	NoWait bool            `json:"noWait"`
	Notify bool            `json:"notify"`
}

type script struct {
	API            *int                       `json:"api"`
	Subscribe      []string                   `json:"subscribe"`
	Answers        map[string]json.RawMessage `json:"answers"`
	InitDelayMs    int                        `json:"initDelayMs"`
	ExitAfterInit  bool                       `json:"exitAfterInit"`
	ExitCode       int                        `json:"exitCode"`
	IgnoreShutdown bool                       `json:"ignoreShutdown"`
	IgnoreTerm     bool                       `json:"ignoreTerm"`
	NoRead         bool                       `json:"noRead"`
	ReadDelayMs    int                        `json:"readDelayMs"`
	Garbage        bool                       `json:"garbage"`
	AnswerDelayMs  int                        `json:"answerDelayMs"`
	ToolResult     json.RawMessage            `json:"toolResult"`
	On             []onEntry                  `json:"on"`
	AfterInit      []onEntry                  `json:"afterInit"`
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

var (
	sc      script
	outMu   sync.Mutex
	logMu   sync.Mutex
	logFile *os.File

	waitMu  sync.Mutex
	nextID  int64
	waiting = map[int64]chan struct{}{}
)

func main() {
	if s := os.Getenv("FAKEPLUGIN"); s != "" {
		if err := json.Unmarshal([]byte(s), &sc); err != nil {
			fmt.Fprintln(os.Stderr, "fakeplugin: bad script:", err)
			os.Exit(70)
		}
	}
	if p := os.Getenv("FAKEPLUGIN_LOG"); p != "" {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fakeplugin: log:", err)
			os.Exit(70)
		}
		logFile = f
	}
	if sc.IgnoreTerm {
		signal.Ignore(syscall.SIGTERM)
	}
	tellStart()
	if sc.Garbage {
		write([]byte("this line is not JSON"))
	}

	incoming := make(chan message, 4096)
	go read(incoming)
	for m := range incoming {
		handle(m)
	}
	os.Exit(sc.ExitCode)
}

// tellStart writes the folder and the variables a test checks to stderr.
func tellStart() {
	wd, _ := os.Getwd()
	fmt.Fprintf(os.Stderr, "fakeplugin: pid %d\n", os.Getpid())
	fmt.Fprintln(os.Stderr, "fakeplugin: cwd "+wd)
	var vars []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "INOUT_") || strings.HasPrefix(kv, "FAKE_") {
			vars = append(vars, kv)
		}
	}
	sort.Strings(vars)
	for _, kv := range vars {
		fmt.Fprintln(os.Stderr, "fakeplugin: env "+kv)
	}
}

// read logs every line, hands answers to whoever waits for them, and passes
// requests and notifications on.
func read(incoming chan<- message) {
	br := bufio.NewReaderSize(os.Stdin, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		time.Sleep(time.Duration(sc.ReadDelayMs) * time.Millisecond)
		if len(strings.TrimSpace(string(line))) > 0 {
			logLine(line)
			var m message
			if json.Unmarshal(line, &m) == nil {
				if m.Method == "" {
					answered(m)
				} else {
					incoming <- m
					if m.Method == "initialize" && sc.NoRead {
						for { // stop reading; signals still end it (a bare select{} would be reported as a deadlock)
							time.Sleep(time.Hour)
						}
					}
				}
			}
		}
		if err != nil {
			close(incoming)
			return
		}
	}
}

func logLine(line []byte) {
	if logFile == nil {
		return
	}
	logMu.Lock()
	defer logMu.Unlock()
	logFile.Write([]byte(strings.TrimRight(string(line), "\r\n") + "\n"))
}

func answered(m message) {
	var id int64
	if json.Unmarshal(m.ID, &id) != nil {
		return
	}
	waitMu.Lock()
	ch, ok := waiting[id]
	delete(waiting, id)
	waitMu.Unlock()
	if ok {
		close(ch)
	}
}

func write(line []byte) {
	outMu.Lock()
	defer outMu.Unlock()
	os.Stdout.Write(append(line, '\n'))
}

func send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakeplugin: encode:", err)
		return
	}
	write(b)
}

func handle(m message) {
	for _, on := range sc.On {
		if on.Event == m.Method {
			run(on, m)
		}
	}
	if len(m.ID) == 0 {
		return
	}
	switch m.Method {
	case "initialize":
		time.Sleep(time.Duration(sc.InitDelayMs) * time.Millisecond)
		api := 1
		if sc.API != nil {
			api = *sc.API
		}
		sub := sc.Subscribe
		if sub == nil {
			sub = []string{}
		}
		answer(m.ID, map[string]any{"api": api, "subscribe": sub, "answers": slices.Sorted(maps.Keys(sc.Answers))})
		for _, after := range sc.AfterInit {
			after.NoWait = true
			run(after, m)
		}
		if sc.ExitAfterInit {
			os.Exit(sc.ExitCode)
		}
	case "shutdown":
		if sc.IgnoreShutdown {
			return
		}
		answer(m.ID, nil)
		os.Exit(0)
	case "mcp/call":
		time.Sleep(time.Duration(sc.AnswerDelayMs) * time.Millisecond)
		res := sc.ToolResult
		if res == nil {
			res = json.RawMessage(`{"content":[{"type":"text","text":"ok"}]}`)
		}
		answer(m.ID, res)
	default:
		time.Sleep(time.Duration(sc.AnswerDelayMs) * time.Millisecond)
		answer(m.ID, sc.Answers[m.Method])
	}
}

func answer(id json.RawMessage, result any) {
	send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

// run carries out one on entry for the message m that triggered it.
func run(on onEntry, m message) {
	if on.Method == "exit" {
		os.Exit(sc.ExitCode)
	}
	var received map[string]any
	_ = json.Unmarshal(m.Params, &received)
	var params any
	if len(on.Params) > 0 {
		_ = json.Unmarshal(on.Params, &params)
	}
	var call any
	_ = json.Unmarshal(m.ID, &call)
	params = substitute(params, received, call)
	count := on.Count
	if count < 1 {
		count = 1
	}
	for range count {
		if on.Notify {
			send(map[string]any{"jsonrpc": "2.0", "method": on.Method, "params": params})
			continue
		}
		waitMu.Lock()
		nextID++
		id := nextID
		ch := make(chan struct{})
		waiting[id] = ch
		waitMu.Unlock()
		send(map[string]any{"jsonrpc": "2.0", "id": id, "method": on.Method, "params": params})
		if !on.NoWait {
			<-ch
		}
	}
}

func substitute(v any, received map[string]any, call any) any {
	switch t := v.(type) {
	case string:
		switch {
		case t == "$tab":
			return lookup(received, "tab")
		case t == "$args.tab":
			return lookup(received, "args.tab")
		case t == "$call":
			return call
		case strings.HasPrefix(t, "$params."):
			return lookup(received, strings.TrimPrefix(t, "$params."))
		}
		return t
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = substitute(x, received, call)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = substitute(x, received, call)
		}
		return out
	}
	return v
}

// lookup is the value at a dotted path in m, or nil.
func lookup(m map[string]any, path string) any {
	var cur any = m
	for _, part := range strings.Split(path, ".") {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = obj[part]
	}
	return cur
}
