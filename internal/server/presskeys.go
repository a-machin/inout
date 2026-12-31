package server

// This file is a session pressing keys in a shell tab it opened, such as Escape in
// vim: text always arrives as a paste, which vim takes for more words. What stops it
// answering a question that's the user's is pressHeld.

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/machine"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/unseen"
	uv "github.com/charmbracelet/ultraviolet"
)

const (
	mostKeys = 64
	mostSlow = 10 // of escape and enter: the wait after each holds up the user's own keys
	// keyGap is between two keys, for the program to have acted on the first before
	// it's looked at again. slowGap is after escape, which sooner than that a program
	// can take with the next for one key held with alt, and after enter, which can
	// start another program, one that asks something included.
	keyGap  = 20 * time.Millisecond
	slowGap = 120 * time.Millisecond
)

// pressable is the keys with a name. A character is its own name, and ctrl+ goes with
// any letter but z and y, which would leave the program stopped in the background, and
// s and q, which can stop what it shows from reaching the screen.
var pressable = map[string]rune{
	"escape": uv.KeyEscape, "enter": uv.KeyEnter, "tab": uv.KeyTab, "backspace": uv.KeyBackspace, "delete": uv.KeyDelete,
	"up": uv.KeyUp, "down": uv.KeyDown, "left": uv.KeyLeft, "right": uv.KeyRight,
	"home": uv.KeyHome, "end": uv.KeyEnd, "pageup": uv.KeyPgUp, "pagedown": uv.KeyPgDown, "space": uv.KeySpace,
}

const pressableSaid = "one character, escape, enter, tab, space, backspace, delete, up, down, left, right, home, end, pageup, pagedown, or ctrl+ and a letter other than q, s, y or z"

// keyCalled is the key with that name.
func keyCalled(name string) (k uv.Key, ok bool) {
	if utf8.RuneCountInString(name) == 1 {
		r, _ := utf8.DecodeRuneInString(name)
		if !unicode.IsPrint(r) || unicode.IsMark(r) || unseen.First(name) != "" {
			return uv.Key{}, false
		}
		if lower := unicode.ToLower(r); lower != r {
			return uv.Key{Code: lower, ShiftedCode: r, Mod: uv.ModShift, Text: name}, true
		}
		return uv.Key{Code: r, Text: name}, true
	}
	name = strings.ToLower(name)
	if letter, ctrl := strings.CutPrefix(name, "ctrl+"); ctrl {
		if len(letter) != 1 || letter[0] < 'a' || letter[0] > 'x' || letter == "q" || letter == "s" {
			return uv.Key{}, false
		}
		return uv.Key{Code: rune(letter[0]), Mod: uv.ModCtrl}, true
	}
	code, ok := pressable[name]
	k = uv.Key{Code: code}
	if code == uv.KeySpace {
		k.Text = " "
	}
	return k, ok
}

// keysCalled is the keys with those names, or why none of them is pressed: one that
// can't be would leave half a command there.
func keysCalled(names []string) ([]uv.Key, error) {
	if len(names) > mostKeys {
		return nil, fmt.Errorf("nothing was pressed: that's %d keys, and one call can press %d", len(names), mostKeys)
	}
	keys, slow := make([]uv.Key, len(names)), 0
	for i, name := range names {
		k, ok := keyCalled(name)
		if !ok {
			if r := []rune(name); len(r) > 20 {
				name = string(r[:20]) + "…"
			}
			return nil, fmt.Errorf("nothing was pressed: %+q isn't a key that can be. Each is %s", name, pressableSaid)
		}
		if waitsAfter(k) {
			slow++
		}
		keys[i] = k
	}
	if slow > mostSlow {
		return nil, fmt.Errorf("nothing was pressed: that's escape or enter %d times, and one call can press them %d", slow, mostSlow)
	}
	return keys, nil
}

// waitsAfter is whether k has slowGap after it.
func waitsAfter(k uv.Key) bool {
	return k.Code == uv.KeyEscape || k.Code == uv.KeyEnter || k.Mod == uv.ModCtrl && strings.ContainsRune("[mj", k.Code)
}

// stops is whether k is ctrl+c.
func stops(k uv.Key) bool { return protocol.KeyFrom(k).Interrupts() }

// pressFor presses the keys called names in tab id for the session in tab caller, one
// at a time. pressHeld is asked before each, on the tab's input goroutine, so after
// every key the user typed there first. The error says how many went.
func (s *Server) pressFor(caller, id string, names []string) error {
	keys, err := keysCalled(names)
	if err != nil {
		return err
	}
	from, err := s.callerRecord("send-tab", caller)
	if err != nil {
		return err
	}
	tab := s.tabs.Get(id)
	if tab == nil {
		return fmt.Errorf("no tab has the id %s", id)
	}
	// Before touch, which would have the user asked about a tab that isn't its own.
	// No yes covers keys there, nor does being a main agent.
	if !openedBy(from, tab.Record) {
		return fmt.Errorf("%s %w, so no key was pressed in it", s.calledTab(id), errNotOpenedHere)
	}
	agents := agentPrograms() // read from files, so once
	var settled atomic.Bool   // begun or given up on
	done := make(chan error, 1)
	came := s.userCame(id, 0)
	if !s.input(id, "keys from Claude", func(in *tabInput) {
		if !settled.CompareAndSwap(false, true) {
			return
		}
		done <- in.press(s, caller, names, keys, agents, came)
	}) {
		return errors.New(notTakingInput)
	}
	select {
	case err = <-done:
	case <-time.After(sendWait):
		if settled.CompareAndSwap(false, true) {
			return errors.New(notTakingInput)
		}
		err = <-done
	}
	return err
}

// userCame counts n more keys, pastes or clicks of the user's for tab id as they arrive,
// and gives the count. One waits in the queue behind a session's keys, which stop for it.
func (s *Server) userCame(id string, n int64) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in := s.inputs[id]; in != nil {
		in.came += n
		return in.came
	}
	return 0
}

// press presses keys, or none of them when one couldn't be pressed as things are now.
// came is userCame from before they were queued.
func (in *tabInput) press(s *Server, caller string, names []string, keys []uv.Key, agents []string, came int64) error {
	hardest := keys[0]
	if i := slices.IndexFunc(keys, func(k uv.Key) bool { return !stops(k) }); i >= 0 {
		hardest = keys[i]
	}
	if _, why := s.pressHeld(caller, in.id, hardest, agents); why != nil {
		return fmt.Errorf("nothing was pressed: %s %w. Read it with read_tab before trying again", s.calledTab(in.id), why)
	}
	for i, k := range keys {
		if i > 0 {
			gap := keyGap
			if waitsAfter(keys[i-1]) {
				gap = slowGap
			}
			select {
			case <-time.After(gap):
			case <-s.done:
				return errors.New(notTakingInput)
			}
		}
		tm, why := s.pressHeld(caller, in.id, k, agents)
		if s.userCame(in.id, 0) != came {
			why = errUserIn
		}
		if why == nil {
			tm.SendKey(k)
			if tab := s.tabs.Get(in.id); stops(k) && tab != nil && shellAtPrompt(tab.Record, tab.Term) {
				s.drafting(in.id, false) // text it left there goes
			}
			continue
		}
		if i == 0 {
			return fmt.Errorf("nothing was pressed: %s %w. Read it with read_tab before trying again", s.calledTab(in.id), why)
		}
		return fmt.Errorf("only the first %d of %d keys were pressed (%s), not %s or what comes after: %s %w. Read it with read_tab before trying again, as those keys have done something",
			i, len(keys), strings.Join(names[:i], " "), names[i], s.calledTab(in.id), why)
	}
	return nil
}

// Why no key is pressed in a tab.
var (
	errNotAShell   = errors.New("isn't a shell, and that's the only kind of tab keys can be pressed in")
	errUserIn      = errors.New("has had a key pressed in it by the user, so it's theirs until its shell is back at the prompt")
	errAtPrompt    = errors.New("is at a shell's prompt, where only ctrl+c can be pressed: send a command as text")
	errToRead      = errors.New("has a command typed for the user to read and enter")
	errWaitsLine   = errors.New("has a program that waits for a whole line, which can be a password or a yes or no that's the user's to give: only ctrl+c can be pressed")
	errUnknownWait = errors.New("has a program in it, and InOut can't tell what it waits for: only ctrl+c can be pressed")
	errShowsAsk    = errors.New("seems to show a question, which is the user's to answer: only ctrl+c can be pressed")
	errCantLook    = errors.New("has a program in it that InOut can't look into: only ctrl+c can be pressed")
	errInner       = errors.New("has a program in a terminal of its own inside it, where InOut can't tell what's asked: only ctrl+c can be pressed")
	errProgramGone = errors.New("has gone, or its program has")
)

// pressHeld is why key k can't be pressed in tab id now for the session in tab
// caller, or the terminal to press it in. ctrl+c stops a program and answers nothing
// but no, so it goes where other keys don't, though never to an agent. agents is agentPrograms.
func (s *Server) pressHeld(caller, id string, k uv.Key, agents []string) (*term.Term, error) {
	s.tabs.readSignal(id)
	tab := s.tabs.Get(id)
	if tab == nil || tab.Term == nil || tab.Term.ProgramPID() == 0 {
		return nil, errProgramGone
	}
	from, err := s.callerRecord("send-tab", caller)
	if err != nil {
		return nil, errNotOpenedHere // it has closed
	}
	r, tm := tab.Record, tab.Term
	if err := mayTouch("send-tab", from, r, s.mainOf); err != nil {
		return nil, err
	}
	_, unread := s.tabs.commandToRead(id)
	switch {
	case !openedBy(from, r):
		return nil, errNotOpenedHere
	case r.Kind != "shell":
		return nil, errNotAShell
	case runsClaude(tab) || otherAgent(tab) || asking(tab):
		return nil, errors.New("has an agent in it, where a key could answer what it asks the user")
	case r.UserIn && !shellAtPrompt(r, tm):
		return nil, errUserIn
	case unread:
		return nil, errToRead
	case r.Draft && !r.DraftLeft:
		return nil, errHeldDraft
	}
	top := tm.ProgramPID()
	list, err := programsUnder(top)
	hides, unsure := agentIn(list, agents)
	if hides != "" {
		return nil, fmt.Errorf("has %s running in it, where a key could answer something the user is asked", hides)
	}
	prompt := shellInFront(tab)
	switch {
	case stops(k):
		return tm, nil
	case prompt:
		return nil, errAtPrompt
	case unsure || err != nil:
		return nil, errCantLook
	case innerTerminal(top, list):
		return nil, errInner
	}
	program, named := keyProgramIn(top, list)
	if !named {
		return nil, fmt.Errorf("has a program in front that keys don't go to: they go to %s. Only ctrl+c can be pressed", keyProgramsSaid())
	}
	switch waits, ok := waitsForLine(top); {
	case !ok:
		return nil, errUnknownWait
	case waits:
		return nil, errWaitsLine
	case !program.ownText && showsAsk(tm.SolidLines()):
		return nil, errShowsAsk
	}
	return tm, nil
}

// waitsForLine is proc.WaitsForLine. A var so tests can stand in for it.
var waitsForLine = proc.WaitsForLine

// shellInFront is whether a shell has tab's terminal: its own, or one begun in it.
func shellInFront(tab *Tab) bool {
	if shellAtPrompt(tab.Record, tab.Term) {
		return true
	}
	front := processArgs(proc.Front(tab.Term.ProgramPID()))
	return len(front) > 0 && hasShell(append([]string{strings.TrimPrefix(front[0], "-")}, front[1:]...))
}

// asksHere is a line that ends in a question or asks for something secret, and
// choosesHere one that starts as a question or a choice does.
var (
	asksHere    = regexp.MustCompile(`(?i)(\?|[\[(](y|n|[a-z]+(/[a-z]+)+)[\])]|\b(password|passphrase|passcode|pin|code|token|secret)\b[^:]*:)[\s:>›❯]*$`)
	choosesHere = regexp.MustCompile(`^[\s│]*(\?|[●○◉◯◻◼▸►»]) \s*\S`)
)

// askLines is how many of the last lines are looked at for a question: the answers can
// be under it, with the cursor anywhere or hidden.
const askLines = 8

// showsAsk is whether lines, the screen of a program, has a question or a choice in it.
func showsAsk(lines []string) bool {
	left := askLines
	for _, l := range slices.Backward(lines) {
		if picked.MatchString(l) || choosesHere.MatchString(l) {
			return true
		}
		if strings.TrimSpace(l) != "" && left > 0 {
			if left--; asksHere.MatchString(l) {
				return true
			}
		}
	}
	return false
}

// otherAgents are agents that people start by hand with no file for them in InOut.
var otherAgents = []string{"claude", "codex", "gemini", "aider", "opencode", "amp", "goose", "crush", "cursor-agent", "copilot", "qwen", "droid"}

// outOfSight are programs that can have an agent in them where InOut can't see it: on
// another computer, or under a server of their own.
var outOfSight = []string{
	"tmux", "screen", "zellij", "abduco", "dtach", "byobu", "ssh", "mosh", "mosh-client", "et", "telnet",
	"docker", "podman", "nerdctl", "kubectl", "limactl", "lima", "colima", "orb", "orbctl", "vagrant", "multipass",
}

// allPrograms is machine.Processes. A var so tests can stand in for it.
var allPrograms = machine.Processes

// agentIn names the first of list that is an agent, may have one out of sight or is
// InOut. A window of InOut's asks the user things too. unsure is that there's one it
// can't tell of, such as another user's.
func agentIn(list []machine.Process, agents []string) (name string, unsure bool) {
	for _, p := range list {
		args := processArgs(p.PID)
		if name := agentNamed(p.FullName(), args, agents); name != "" {
			return name, false
		}
		if len(args) == 0 && proc.Alive(p.PID) {
			unsure = true
		}
	}
	return "", unsure
}

// onlyShell is whether nothing but its shell runs in tab, so there's nothing of the
// user's for fg to bring back.
func onlyShell(tab *Tab) bool {
	list, err := programsUnder(tab.Term.ProgramPID())
	return err == nil && len(list) <= 1
}

// programsUnder is program top, those it has started and those that share its terminal.
func programsUnder(top int) (in []machine.Process, err error) {
	list, err := allPrograms()
	if err != nil {
		return nil, err
	}
	parent, session := parents(list), proc.Session(top)
	under := func(pid int) bool {
		for range len(list) {
			if pid == top {
				return true
			}
			if pid = parent[pid]; pid <= 1 {
				return false
			}
		}
		return false
	}
	for _, p := range list {
		if under(p.PID) || session != 0 && proc.Session(p.PID) == session {
			in = append(in, p)
		}
	}
	return in, nil
}

// agentNamed is what the program with that name and arguments is called, when it's one
// that agentIn looks for, "" when it isn't.
func agentNamed(name string, args, agents []string) string {
	ran := []string{name}
	if len(args) > 0 {
		ran = append(ran, args[0])
		if by := programCalled(args[0]); slices.Contains(runners, by) || strings.HasPrefix(by, "python") {
			ran = append(ran, args[1:]...) // "node --require x /usr/bin/codex"
		}
	}
	for _, path := range ran {
		is := programCalled(path)
		switch {
		case slices.Contains(agents, is), slices.Contains(outOfSight, is):
			return is
		case strings.HasPrefix(is, "inout"):
			return "InOut"
		}
		// Its program can be called by its version, or cli.js.
		for _, folder := range strings.Split(path, "/") {
			if folder == "claude" || folder == "claude-code" {
				return "claude"
			}
		}
	}
	return ""
}

// programCalled is the name of the program at path, as people say it.
func programCalled(path string) string {
	name := strings.ToLower(filepath.Base(strings.TrimPrefix(path, "-")))
	for _, end := range []string{".js", ".mjs", ".cjs", ".py", ".exe"} {
		name = strings.TrimSuffix(name, end)
	}
	return name
}

// agentPrograms is the names of the programs that are agents: those InOut has a file
// for, and otherAgents.
func agentPrograms() []string { return append(knownAgents(), otherAgents...) }

// knownAgents is the programs of the agents InOut has a file for, less any that runs
// other things too.
func knownAgents() (programs []string) {
	lib := agent.Open(paths.Agents())
	list, _ := lib.Agents()
	for _, a := range list {
		if d, _, err := lib.Get(a.ID); err == nil && !slices.Contains(shells, d.Program()) && !slices.Contains(runners, d.Program()) {
			programs = append(programs, d.Program())
		}
	}
	return programs
}

// pasteTakesKeys is why text with a key in it can't be typed into tab: its program
// takes what's typed there as a paste, so Escape or ctrl+c would only be more text. A
// shell at its prompt is left as it was, as no key but ctrl+c could be pressed instead.
func pasteTakesKeys(tab *Tab, text string) error {
	if tab == nil || tab.Term == nil || runsClaude(tab) || otherAgent(tab) || shellInFront(tab) || !tab.Term.Modes().BracketedPaste ||
		!strings.ContainsFunc(text, func(r rune) bool { return r != '\n' && r != '\r' && r != '\t' && unicode.IsControl(r) }) {
		return nil
	}
	return errors.New("takes text as a paste, so Escape and other control keys in it would only be more text. Nothing was typed: press them with keys")
}
