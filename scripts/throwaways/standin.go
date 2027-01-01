package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AaronMachin/inout/internal/claudewire"
)

// The stand-in for Claude Code: this same program, copied into a throwaway as
// b/claude by `scripts/throwaway stand-in`. It runs InOut's hooks, calls its MCP
// tools and gives set replies, so that nobody writes a claude of their own to
// try something: one left running with no folder of its own went on renaming files
// in the user's home folder all night.
//
// What keeps it from doing that: every file it touches is opened through an os.Root
// of the throwaway's folder, which refuses a path or a link that leads out; it does nothing
// unless its home, settings and state are in there too; it runs no program but
// the throwaway's own inout; and it ends once the folder has gone or its time is up.

const (
	// shelf is the stand-ins' own folder in the throwaway: until is when
	// they all stop, answer what `claude -p` prints, and each tab has a folder
	// named after it for what it's told (tell) and its log.
	shelf = "claude"
	until = shelf + "/until"
	// answerFile is what -p prints.
	answerFile = shelf + "/answer.json"

	usualFor = time.Hour
	longest  = 4 * time.Hour // so that none is left for the night

	// standInVersion is one that knows every hook event InOut has.
	standInVersion = "2.1.335 (InOut's stand-in for Claude Code)"
	standInModel   = "claude-opus-4-5"

	lookEvery = 200 * time.Millisecond
	// toolWait is the longest one hook or tool call may take.
	toolWait = time.Minute
	// sentBack is the most times a Stop hook can have it go on in one turn.
	sentBack = 3
)

var plainName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

// addStandIn puts program in the throwaway in dir as its claude, to stop after
// lasts. Once more gives it longer.
func addStandIn(dir, program string, lasts time.Duration) error {
	if lasts <= 0 || lasts > longest {
		return fmt.Errorf("a stand-in runs for %v at most, not %v", longest, lasts)
	}
	b, err := os.ReadFile(program)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(shelf, 0o700); err != nil {
		return err
	}
	// Renamed into place, as one may be running.
	if err := root.WriteFile("b/claude.new", b, 0o700); err != nil {
		return err
	}
	if err := root.Rename("b/claude.new", "b/claude"); err != nil {
		return err
	}
	// A Mac's login shell puts the system's folders first on PATH, and there may be
	// a real claude in one.
	for _, name := range []string{"h/.zprofile", "h/.profile"} {
		if _, err := root.Lstat(name); err == nil {
			continue
		}
		if err := root.WriteFile(name, []byte("export PATH='"+dir+"/b':\"$PATH\"\n"), 0o600); err != nil {
			return err
		}
	}
	return replace(root, until, []byte(time.Now().Add(lasts).Format(time.RFC3339)+"\n"))
}

// replace writes name whole, so nothing reads half of it.
func replace(root *os.Root, name string, b []byte) error {
	if err := root.WriteFile(name+".tmp", b, 0o600); err != nil {
		return err
	}
	return root.Rename(name+".tmp", name)
}

// hasStandIn is whether the throwaway in dir has one.
func hasStandIn(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, "b", "claude"))
	return err == nil
}

// stillOn is nil while a stand-in of the throwaway in dir may run.
func stillOn(dir string) error {
	if _, err := checked(dir); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	b, err := root.ReadFile(until)
	if err != nil {
		return errors.New("it has no folder of its own here: scripts/throwaway stand-in makes one")
	}
	end, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	if left := time.Until(end); err != nil || left <= 0 || left > longest+time.Minute {
		return errors.New("its time is up: scripts/throwaway stand-in gives it more")
	}
	return nil
}

// standInHome is the folder of the throwaway the program at exe is the stand-in
// of. Everything InOut keeps has to be in it as well: with the user's own home
// or state, the inout it runs would change theirs.
func standInHome(exe string, getenv func(string) string) (string, error) {
	exe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	b := filepath.Dir(exe)
	dir := strings.TrimPrefix(filepath.Dir(b), "/private") // what /tmp leads to on a Mac
	if filepath.Base(b) != "b" {
		return "", errors.New("it isn't in a throwaway's folder")
	}
	if err := stillOn(dir); err != nil {
		return "", err
	}
	for _, k := range []string{"HOME", "INOUT_STATE_DIR", "INOUT_CONFIG_DIR", "INOUT_DECISIONS_DIR", "INOUT_SOCKET", "CLAUDE_CONFIG_DIR", "CLAUDE_SETTINGS_FILE"} {
		v := getenv(k)
		if v == "" && !slices.Contains([]string{"HOME", "INOUT_STATE_DIR", "INOUT_CONFIG_DIR"}, k) {
			continue
		}
		if !filepath.IsAbs(v) || claudewire.KeptIn(v) != nil {
			return "", fmt.Errorf("%s isn't in the throwaway's folder, %s", k, dir)
		}
	}
	return dir, stillOn(dir) // KeptIn lets anything by once the folder's mark has gone
}

// standIn is the program run as claude.
func standIn(exe string, args []string, getenv func(string) string) int {
	first := ""
	if len(args) > 0 {
		first = args[0]
	}
	if first == "--version" || first == "-v" {
		fmt.Println(standInVersion)
		return 0
	}
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "InOut's stand-in for claude did nothing:", err)
		return 1
	}
	dir, err := standInHome(exe, getenv)
	if err != nil {
		return fail(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fail(err)
	}
	defer root.Close()
	a := readArgs(args)
	switch {
	case first == "mcp":
		return 0
	case first == "plugin":
		if slices.Contains(args, "--json") {
			fmt.Println("[]")
		}
		return 0
	case a.print:
		b, err := root.ReadFile(answerFile)
		if err != nil {
			return fail(errors.New("it has no answer for -p: scripts/throwaway answer gives it one"))
		}
		os.Stdout.Write(b)
		return 0
	case first != "" && !strings.HasPrefix(first, "-"):
		return fail(fmt.Errorf("it doesn't know %q", first))
	}
	s, err := newStandIn(dir, root, getenv("INOUT_TAB_ID"), a)
	if err != nil {
		return fail(err)
	}
	return s.run(a.prompt)
}

// asked is what a claude command line says, as far as the stand-in goes by it.
type asked struct {
	session, source, model, prompt string
	print                          bool
}

func readArgs(args []string) asked {
	a := asked{source: "startup", model: standInModel}
	for i := 0; i < len(args); i++ {
		next := ""
		if i+1 < len(args) {
			next = args[i+1]
		}
		switch args[i] {
		case "--":
			a.prompt = next
			return a
		case "-p", "--print":
			a.print = true
		case "--session-id":
			a.session = next
			i++
		case "--resume":
			a.session, a.source = next, "resume"
			i++
		case "--model":
			a.model = cmp.Or(next, a.model)
			i++
		case "--append-system-prompt", "--settings", "--agents", "--agent", "--add-dir", "--name":
			i++ // what follows can be anything
		}
	}
	return a
}

// session is one stand-in in a tab.
type session struct {
	dir  string
	root *os.Root // the throwaway's folder, which all it reads and writes is in
	tab  string
	asked
	cwd   string
	reply string        // what it answers each prompt with
	slow  time.Duration // how long it takes to
	box   box
}

func newStandIn(dir string, root *os.Root, tab string, a asked) (*session, error) {
	if !plainName.MatchString(tab) {
		return nil, errors.New("it isn't in an InOut tab")
	}
	if a.session == "" {
		a.session = "stand-in-" + strings.ToLower(rand.Text())
	}
	if !plainName.MatchString(a.session) {
		return nil, fmt.Errorf("%q isn't a session's id", a.session)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	s := &session{dir: dir, root: root, tab: tab, asked: a, cwd: cwd, reply: "Done.", box: box{out: os.Stdout, width: 80}}
	for _, d := range []string{s.own(""), filepath.Dir(s.transcript())} {
		if err := root.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	// What an earlier one in this tab never took isn't for this one.
	for _, name := range s.told() {
		root.Remove(name)
	}
	return s, nil
}

// own is a file in this tab's own folder, and transcript the conversation, where
// InOut looks for it. Both are under root.
func (s *session) own(name string) string { return filepath.Join(shelf, s.tab, name) }
func (s *session) transcript() string {
	return filepath.Join("h", ".claude", "projects", "stand-in", s.session+".jsonl")
}

// run is the session until its terminal goes, it's told to end, or stillOn says
// it's over, which is looked at on its own in case a hook never comes back.
func (s *session) run(prompt string) int {
	restore := func() {}
	if fd := os.Stdin.Fd(); term.IsTerminal(fd) {
		if was, err := term.MakeRaw(fd); err == nil {
			restore = func() { term.Restore(fd, was) }
			s.box.raw = true
		}
	}
	began := time.Now()
	go func() {
		for {
			time.Sleep(time.Second)
			err := stillOn(s.dir)
			if time.Since(began) > longest { // whatever the clock has been set to
				err = errors.New("its time is up")
			}
			if err != nil {
				// A terminal nobody reads can hold up what's written to it.
				time.AfterFunc(2*time.Second, func() { os.Exit(0) })
				restore()
				fmt.Fprintln(os.Stderr, "\nInOut's stand-in for claude stopped:", err)
				os.Exit(0)
			}
		}
	}()
	defer restore()
	typed := make(chan []byte, 64)
	go func() {
		defer close(typed)
		for {
			b := make([]byte, 4096)
			n, err := os.Stdin.Read(b)
			if n > 0 {
				typed <- b[:n]
			}
			if err != nil {
				return
			}
		}
	}()

	s.print("InOut's stand-in for Claude Code. Nothing here is a model.")
	s.hook("SessionStart", map[string]any{"source": s.source, "model": s.model})
	if prompt != "" {
		s.turn(prompt)
	}
	s.box.draw()
	look := time.NewTicker(lookEvery)
	for {
		select {
		case b, ok := <-typed:
			if !ok {
				return 0
			}
			sent, end := s.box.take(b)
			for _, text := range sent {
				s.turn(text)
			}
			if end {
				s.end()
				return 0
			}
			s.box.draw()
		case <-look.C:
			if s.takeTold() {
				s.end()
				return 0
			}
		}
	}
}

func (s *session) end() { s.hook("SessionEnd", map[string]any{"reason": "prompt_input_exit"}) }

// print is text on the screen, above the box.
func (s *session) print(text string) { s.box.print(text) }

// turn is one prompt and its answer, as Claude Code's hooks tell it.
func (s *session) turn(prompt string) {
	s.print("> " + prompt)
	s.write("user", map[string]any{"message": map[string]any{"role": "user", "content": prompt}})
	s.hook("UserPromptSubmit", map[string]any{"prompt": prompt})
	for n := 0; ; n++ {
		time.Sleep(s.slow)
		s.print("● " + s.reply)
		s.write("assistant", map[string]any{"message": map[string]any{
			"role": "assistant", "model": s.model, "content": []any{map[string]any{"type": "text", "text": s.reply}},
			"usage": map[string]int{"input_tokens": 20_000, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0},
		}})
		got := s.hook("Stop", map[string]any{"last_assistant_message": s.reply, "stop_hook_active": n > 0})
		if got.block == "" || n == sentBack {
			break
		}
		s.print("(a Stop hook sent it back: " + got.block + ")")
		s.write("user", map[string]any{"message": map[string]any{"role": "user", "content": got.block}})
	}
	s.write("system", map[string]any{"subtype": "turn_duration"})
}

// write adds a line to the conversation.
func (s *session) write(kind string, more map[string]any) {
	line := map[string]any{"type": kind, "sessionId": s.session, "cwd": s.cwd, "timestamp": time.Now().UTC().Format(time.RFC3339Nano)}
	for k, v := range more {
		line[k] = v
	}
	s.add(s.transcript(), line)
}

func (s *session) add(name string, line any) {
	b, err := json.Marshal(line)
	if err != nil {
		return
	}
	f, err := s.root.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return // its throwaway is going, and so is it
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

// inout is the throwaway's own inout with args. No other program is ever run.
func (s *session) inout(ctx context.Context, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, filepath.Join(s.dir, "b", "inout"), args...)
	c.WaitDelay = time.Second
	// Made afresh, as INOUT_BIN has inout run another one for a plugin's hook.
	c.Env = append(environ(s.dir, os.Environ(), false), "INOUT_BIN="+c.Path, "INOUT_TAB_ID="+s.tab)
	for _, k := range []string{"INOUT_SOCKET", "INOUT_START_NOTE"} {
		if v := os.Getenv(k); v != "" {
			c.Env = append(c.Env, k+"="+v)
		}
	}
	return c
}

// hooked is what a hook event's hooks came back with.
type hooked struct {
	said  string // all they printed
	block string // why a Stop has to go on
}

// hook runs what InOut has Claude Code run for an event, as its own child, which
// is how InOut tells it from a hook of something else's. Each goes in the log.
func (s *session) hook(event string, more map[string]any) hooked {
	e := map[string]any{"session_id": s.session, "transcript_path": filepath.Join(s.dir, s.transcript()), "cwd": s.cwd}
	for k, v := range more {
		e[k] = v
	}
	e["hook_event_name"] = event
	in, err := json.Marshal(e)
	if err != nil {
		return hooked{said: err.Error()}
	}
	commands := []string{"hook"}
	if slices.Contains(claudewire.PluginHookEvents, event) {
		commands = append(commands, "plugin-hook")
	}
	var got hooked
	for _, command := range commands {
		ctx, cancel := context.WithTimeout(context.Background(), toolWait)
		c := s.inout(ctx, command)
		c.Stdin = bytes.NewReader(in)
		out, err := c.Output()
		cancel()
		said := strings.TrimSpace(string(out))
		if err != nil {
			said = strings.TrimSpace(said + "\n(inout " + command + ": " + err.Error() + ")")
		}
		var answer struct{ Decision, Reason string }
		if json.Unmarshal(out, &answer) == nil && answer.Decision == "block" && got.block == "" {
			got.block = cmp.Or(answer.Reason, "no reason given")
		}
		got.said = strings.TrimSpace(got.said + "\n" + said)
		s.add(s.own("log"), map[string]any{"at": time.Now().Format(time.TimeOnly), "ran": "inout " + command, "event": e, "said": said})
	}
	return got
}

// tool calls one of InOut's MCP tools, through a real `inout mcp` of this tab's.
func (s *session) tool(name string, args map[string]any) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), toolWait)
	defer cancel()
	c, err := sdk.NewClient(&sdk.Implementation{Name: "stand-in", Version: "0"}, nil).
		Connect(ctx, &sdk.CommandTransport{Command: s.inout(ctx, "mcp")}, nil)
	if err != nil {
		return "", fmt.Errorf("can't start inout mcp: %w", err)
	}
	defer c.Close()
	res, err := c.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return "", err
	}
	var parts []string
	for _, p := range res.Content {
		if t, ok := p.(*sdk.TextContent); ok {
			parts = append(parts, t.Text)
		}
	}
	said := strings.Join(parts, "\n")
	if res.IsError {
		return "", errors.New(said)
	}
	return said, nil
}

// toldWhat is what a stand-in can be told.
const toldWhat = `hook <event> [json], tool <name> [json], reply <text>, slow <time>, say <text>, prompt <text> or end`

// do is one line it's told, and what came of it.
func (s *session) do(line string) (said string, end bool, err error) {
	verb, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
	rest = strings.TrimSpace(rest)
	switch verb {
	case "hook", "tool":
		name, raw, _ := strings.Cut(rest, " ")
		if !plainName.MatchString(name) {
			return "", false, fmt.Errorf("%q isn't a name: %s", name, toldWhat)
		}
		args := map[string]any{}
		if raw = strings.TrimSpace(raw); raw != "" {
			if err := json.Unmarshal([]byte(raw), &args); err != nil || args == nil {
				return "", false, fmt.Errorf("%s isn't a JSON object", raw)
			}
		}
		if verb == "hook" {
			got := s.hook(name, args)
			s.print("(" + name + " hook)")
			return got.said, false, nil
		}
		said, err = s.tool(name, args)
		s.print("● " + name + ": " + cmp.Or(said, fmt.Sprint(err)))
		return said, false, err
	case "reply":
		s.reply = cmp.Or(rest, "Done.")
		return "", false, nil
	case "slow":
		d, err := time.ParseDuration(rest)
		if err != nil || d < 0 || d > toolWait {
			return "", false, fmt.Errorf("%q isn't a time from 0s to %v", rest, toolWait)
		}
		s.slow = d
		return "", false, nil
	case "say":
		s.print("● " + rest)
		return "", false, nil
	case "prompt":
		if rest == "" {
			return "", false, errors.New("there's no prompt")
		}
		s.turn(rest)
		return "", false, nil
	case "end":
		return "", true, nil
	}
	return "", false, fmt.Errorf("%q isn't something to tell it: %s", verb, toldWhat)
}

// What it's told comes as a file in its tab's folder, <n>.do, and what came of it
// goes back as <n>.did.

type did struct{ Said, Error string }

func (s *session) told() []string {
	f, err := s.root.Open(s.own(""))
	if err != nil {
		return nil
	}
	defer f.Close()
	all, _ := f.ReadDir(-1)
	var names []string
	for _, e := range all {
		if strings.HasSuffix(e.Name(), ".do") {
			names = append(names, s.own(e.Name()))
		}
	}
	slices.Sort(names)
	return names
}

// takeTold does all it has been told, and is whether one was to end.
func (s *session) takeTold() bool {
	for _, name := range s.told() {
		b, err := s.root.ReadFile(name)
		if err != nil || s.root.Remove(name) != nil {
			continue
		}
		said, end, err := s.do(string(b))
		d := did{Said: said}
		if err != nil {
			d.Error = err.Error()
		}
		if b, err := json.Marshal(d); err == nil {
			replace(s.root, strings.TrimSuffix(name, ".do")+".did", b)
		}
		s.box.draw()
		if end {
			return true
		}
	}
	return false
}

// standInTabs is the tabs a stand-in has run in.
func standInTabs(root *os.Root) []string {
	f, err := root.Open(shelf)
	if err != nil {
		return nil
	}
	defer f.Close()
	all, _ := f.ReadDir(-1)
	var tabs []string
	for _, e := range all {
		if e.IsDir() {
			tabs = append(tabs, e.Name())
		}
	}
	slices.Sort(tabs)
	return tabs
}

// tell has the stand-in in tab do line, and writes what came of it to w. It has
// taken to take it, and as long again as a turn can last to do it.
func tell(w io.Writer, dir, tab, line string, taken time.Duration) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if tabs := standInTabs(root); !slices.Contains(tabs, tab) {
		return fmt.Errorf("no stand-in has run in a tab with the id %q. They have in: %s", tab, cmp.Or(strings.Join(tabs, ", "), "none"))
	}
	name := filepath.Join(shelf, tab, fmt.Sprintf("%020d", time.Now().UnixNano()))
	if err := replace(root, name+".do", []byte(line)); err != nil {
		return err
	}
	start := time.Now()
	for ; ; time.Sleep(lookEvery / 4) {
		b, err := root.ReadFile(name + ".did")
		if err == nil {
			root.Remove(name + ".did")
			var d did
			if err := json.Unmarshal(b, &d); err != nil {
				return err
			}
			if d.Said != "" {
				fmt.Fprintln(w, d.Said)
			}
			if d.Error != "" {
				return errors.New(d.Error)
			}
			return nil
		}
		if _, err := root.Stat(name + ".do"); err == nil && time.Since(start) > taken {
			root.Remove(name + ".do")
			return fmt.Errorf("the stand-in in tab %s didn't take it: it has stopped, or is in a slow turn", tab)
		}
		if time.Since(start) > taken+5*toolWait {
			return fmt.Errorf("the stand-in in tab %s took it and never said what came of it", tab)
		}
	}
}

// setAnswer is what `claude -p` prints from now on: raw as its structured output,
// in the form it has with --output-format json.
func setAnswer(dir, raw string) error {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return fmt.Errorf("the answer isn't JSON: %w", err)
	}
	b, err := json.Marshal(map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": raw, "structured_output": v})
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(shelf, 0o700); err != nil {
		return err
	}
	return replace(root, answerFile, append(b, '\n'))
}
