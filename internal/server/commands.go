package server

// This file is a project's saved commands: what a window asks about them, what
// agents ask (inout commands), typing one in a shell for the user, and how it
// went. The list itself is internal/savedcommands.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/savedcommands"
	"github.com/AaronMachin/inout/internal/setupfile"
	"github.com/AaronMachin/inout/internal/shellmarks"
	"github.com/AaronMachin/inout/internal/shelltext"
	"github.com/AaronMachin/inout/internal/work"
)

// savedCommands is each project's list, opened when first used, and the ones
// typed in a shell that hasn't run anything since.
type savedCommands struct {
	mu    sync.Mutex
	lists map[string]*savedcommands.Store
	typed map[string]typedCommand // by tab
}

// typedCommand is a saved command as it was typed in a shell.
type typedCommand struct {
	list     *savedcommands.Store
	id, from string
	words    string // as it was typed, with one space between words
}

// commandsOf is project's list.
func (s *Server) commandsOf(project string) (*savedcommands.Store, error) {
	if project == "" {
		return nil, errors.New("commands are saved in a project, and this is the top level")
	}
	if _, err := s.project(project); err != nil {
		return nil, err
	}
	s.commands.mu.Lock()
	defer s.commands.mu.Unlock()
	list := s.commands.lists[project]
	if list == nil {
		list = savedcommands.Open(paths.ProjectDir(project), paths.CommandsKnown(project))
		if s.commands.lists == nil {
			s.commands.lists = map[string]*savedcommands.Store{}
		}
		s.commands.lists[project] = list
	}
	return list, nil
}

// ---- secrets ----

const secretInCommand = "this looks like it has a password or key in it, so it isn't saved. Put a blank there, such as {token}, and it's asked for each time"

// askedFor stands for a blank, or a variable of the shell's, while a command is
// looked at.
const askedFor = "\x01"

var (
	// shellVariable is $TOKEN or ${TOKEN}, and loudVariable one in capitals.
	shellVariable = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^\$(?:\w+|\{\w+\})`) })
	loudVariable  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^\$(?:[A-Z_][A-Z0-9_]*\b|\{[A-Z_][A-Z0-9_]*\})`) })
	// shellRuns is $(a command), with no other in it.
	shellRuns = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^\$\(([^()]*)\)`) })
)

// notSecret are values that give nothing away though what's beside them sounds
// like it, each with what it becomes. They're made when first needed. The value has to end there: {env}abc is
// still looked at.
var notSecret = sync.OnceValue(func() []harmless {
	return []harmless{
		{regexp.MustCompile(`://(?:` + askedFor + `:)?` + askedFor + `@`), "://"},
		// A name and a value that's asked for: --token {t}, sam:{p}, "key": "{k}".
		{regexp.MustCompile(`(?i)(?:\bauthorization[\\"']*: *[\\"']*[a-z]{3,10} +|[\w-]+[\\"']* *[:=] *|(?:^|\s)--?[\w-]+ +)[\\"']*` +
			askedFor + `(?::` + askedFor + `)?[\\"']*($|[\s,;}@&|)])`), " - $1"},
		{regexp.MustCompile(`(^|\s)-\w` + askedFor + `($|\s)`), "$1-$2"},
		// Who signs in, with no password: ssh://git@host.
		{regexp.MustCompile(`(?i)\b((?:ssh|git|sftp|postgres|postgresql|mysql)://)[a-z][\w.-]{0,19}@`), "$1"},
		// What names a commit or an image.
		{regexp.MustCompile(`(\bgit (?:show|log|diff|checkout|switch|branch|tag|merge|rebase|reset|revert|cherry-pick|rev-parse|worktree) (?:[^;&|]*\s)?)[0-9a-f]{40}($|[\s:^~.])`), "$1-$2"},
		{regexp.MustCompile(`\bsha256:[0-9a-f]{64}\b`), "-"},
		// A --key that's a column to sort by, or a file in a folder.
		{regexp.MustCompile(`(\bsort (?:[^;&|]*\s)?)--key[= ]\d[\d.,a-z]{0,7}($|\s)`), "$1-$2"},
		{regexp.MustCompile(`(^|\s)--key[= ](?:(?:[\w.-]+|` + askedFor + `)/)+(?:[\w.-]+\.[a-z0-9]{2,5}|` + askedFor + `(?:\.[a-z0-9]{2,5})?)($|\s)`), "$1-$2"},
	}
})

// harmless is what gives nothing away, and what takes its place.
type harmless struct {
	find *regexp.Regexp
	with string
}

// hasSecretIn reports whether a command looks like it has a password or key in
// it. It's said to whoever saves it, so one that's wrong costs them a blank.
func hasSecretIn(text string) bool {
	text = withAsked(text)
	for _, n := range notSecret() {
		// Again while it finds more: one may end with the space the next needs.
		for was := ""; was != text; {
			was, text = text, n.find.ReplaceAllString(text, n.with)
		}
	}
	text = strings.ReplaceAll(text, askedFor, "x")
	return setupfile.Said(text) == setupfile.NotSaid || cleanSecrets(text) != text
}

// withAsked is text with askedFor in place of each blank, and of each variable
// and $(command) whose value the shell would put there. In single quotes it
// wouldn't, but one in capitals after a space is for the shell at the other end
// of an ssh.
func withAsked(text string) string {
	var blanks strings.Builder
	for _, p := range savedcommands.Parts(text) {
		if p.Blank {
			blanks.WriteString(askedFor)
		} else {
			blanks.WriteString(strings.ReplaceAll(p.Text, askedFor, "?"))
		}
	}
	text = blanks.String()
	var out strings.Builder
	single, double := false, false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\\' && !single && i+1 < len(text):
			out.WriteByte(c)
			i++
		case c == '\'' && !double:
			single = !single
		case c == '"' && !single:
			double = !double
		case c == '$':
			v := ""
			if single {
				if text[i-1] == ' ' {
					v = loudVariable().FindString(text[i:])
				}
			} else if m := shellRuns().FindStringSubmatch(text[i:]); m != nil && !hasSecretIn(m[1]) {
				v = m[0]
			} else {
				v = shellVariable().FindString(text[i:])
			}
			if v != "" {
				out.WriteString(askedFor)
				i += len(v) - 1
				continue
			}
		}
		out.WriteByte(text[i])
	}
	return out.String()
}

// saveCommand is list.Save, without one that has a secret in it.
func saveCommand(list *savedcommands.Store, a savedcommands.Ask, now time.Time) (savedcommands.Command, error) {
	if hasSecretIn(a.Text) || hasSecretIn(a.Name) {
		return savedcommands.Command{}, errors.New(secretInCommand)
	}
	return list.Save(a, now)
}

// ---- windows ----

// commands answers what a window asks about a project's saved commands. It
// reads and writes a file, so it's never on the reader's goroutine.
func (c *client) commands(m protocol.Message) {
	a := m.Commands
	if a == nil {
		return
	}
	out := protocol.Commands{Do: a.Do, Project: a.Project, CommandID: a.CommandID}
	list, err := c.srv.commandsOf(a.Project)
	if err == nil {
		now := c.srv.now()
		switch a.Do {
		case protocol.CommandsList:
		case protocol.CommandsSave:
			var saved savedcommands.Command
			saved, err = saveCommand(list, savedcommands.Ask{ID: a.CommandID, From: a.From, Name: a.Name, Text: a.Text}, now)
			out.CommandID = cmp.Or(saved.ID, a.CommandID)
		case protocol.CommandsRemove:
			err = list.Remove(a.CommandID, a.From)
		case protocol.CommandsPutBack:
			err = list.PutBack(a.CommandID, a.From, now)
		case protocol.CommandsUsed:
			err = list.Used(a.CommandID, a.From, now)
		default:
			err = fmt.Errorf("don't know %q", a.Do)
		}
		all, lerr := list.List()
		err = cmp.Or(err, lerr)
		for _, x := range all {
			out.List = append(out.List, protocol.SavedCommand{ID: x.ID, Name: x.Name, Text: x.Text, By: x.By, New: x.New, Was: x.Was,
				Used: x.Used, Ran: x.Ran, Failed: x.Failed})
		}
	}
	if err != nil {
		out.Why = err.Error()
	}
	c.send(protocol.Message{Type: protocol.TypeCommands, ID: m.ID, Commands: &out})
}

// typeSaved types the saved command that came filled with m, an ask for a
// shell, in tab. It's the user's own from then on, and how it goes is kept.
func (c *client) typeSaved(tab string, m protocol.Message) {
	can := func(text string) bool { return shelltext.WhyNot(text, savedcommands.MostTyped) == "" }
	c.typeAtPrompt(m.ID, tab, sameplace.Real(m.Cwd), m.Text, can, func() {
		list, err := c.srv.commandsOf(m.Commands.Project)
		if err != nil {
			return
		}
		x := typedCommand{list: list, id: m.Commands.CommandID, from: m.Commands.From, words: strings.Join(strings.Fields(m.Text), " ")}
		all := &c.srv.commands
		all.mu.Lock()
		for id := range all.typed {
			if c.srv.tabs.Get(id) == nil {
				delete(all.typed, id)
			}
		}
		if all.typed == nil {
			all.typed = map[string]typedCommand{}
		}
		all.typed[tab] = x
		all.mu.Unlock()
		go x.note(func() error { return list.Used(x.id, x.from, c.srv.now()) })
	})
}

// note does do, which may find that the command has changed since.
func (x typedCommand) note(do func() error) {
	if err := do(); err != nil && !errors.Is(err, savedcommands.ErrChanged) {
		log.Printf("server: can't note how a saved command went: %v", err)
	}
}

// stoppedByHand is how a command ends that the user stopped with ctrl+c.
const stoppedByHand = 130

// notFound is how a command ends that the shell doesn't know.
const notFound = 127

// commandRan is told what tab's shell runs. The first command after a saved one
// was typed there is that one, unless the user has made it another, and says
// how it went. Only a shell that marks its commands says so.
func (s *Server) commandRan(tab string, run shellmarks.Run) {
	s.commands.mu.Lock()
	x, ok := s.commands.typed[tab]
	// The shell doesn't say the words of a command it doesn't know.
	unknown := run.Words == "" && (!run.Ended || run.Exit == notFound)
	its := unknown || isCommand(x.words, run.Words)
	if ok && (run.Ended || !its) {
		delete(s.commands.typed, tab)
	}
	s.commands.mu.Unlock()
	if !ok || !its || !run.Ended || run.Exit == stoppedByHand {
		return
	}
	go x.note(func() error { return x.list.Went(x.id, x.from, run.Exit == 0, s.now()) })
}

// mostRan is how many words of a command its shell gives.
const mostRan = 4

var (
	shellOperator = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`[|&;<>]+`) })
	setsVariables = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^(?:[A-Za-z_]\w*=(?:"[^"]*"|'[^']*'|[^\s"'])*\s+)+`) })
)

// isCommand reports whether ran, a command's first words as its shell gives
// them (zshenv), are those of typed. The shell leaves out any VAR=value in
// front, and a cd that something follows.
func isCommand(typed, ran string) bool {
	words := func(s string) []string { return strings.Fields(shellOperator().ReplaceAllString(s, " $0 ")) }
	for {
		typed = strings.TrimSpace(setsVariables().ReplaceAllString(typed, ""))
		_, then, more := strings.Cut(typed, "&&")
		if _, after, ok := strings.Cut(typed, ";"); ok && (!more || len(after) > len(then)) {
			then, more = after, true
		}
		if !strings.HasPrefix(typed, "cd ") || !more || strings.TrimSpace(then) == "" {
			break
		}
		typed = strings.TrimSpace(then)
	}
	t, r := words(typed), words(ran)
	if len(r) == 0 || len(r) > len(t) || len(r) < mostRan && len(r) != len(t) {
		return false
	}
	return slices.Equal(t[:len(r)], r)
}

// ---- agents ----

type commandsArgs struct {
	Do      string `json:"do"`
	Name    string `json:"name,omitempty"`
	Text    string `json:"text,omitempty"`
	Replace bool   `json:"replace,omitempty"`
}

// registerCommands is what inout commands asks. What's saved this way counts as
// a session's, and only the user removes one.
func (s *Server) registerCommands() {
	s.calls["commands"] = func(caller string, raw json.RawMessage) (any, error) {
		var a commandsArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		r, err := s.projectCaller("commands", caller)
		if err != nil {
			return nil, err
		}
		list, err := s.commandsOf(r.ProjectID)
		if err != nil {
			return nil, err
		}
		switch a.Do {
		case "list":
			all, err := list.List()
			if err != nil {
				return nil, err
			}
			return commandsSaid(all), nil
		case "save":
			by := strings.TrimSpace(work.OneLine(r.Key + " " + sessionTitle(r)))
			x, err := saveCommand(list, savedcommands.Ask{Name: a.Name, Text: a.Text, Agent: true, By: by, Replace: a.Replace}, s.now())
			if errors.Is(err, savedcommands.ErrTaken) {
				err = fmt.Errorf("%w: --replace changes it, and the user is shown what it was", err)
			}
			if err != nil {
				return nil, err
			}
			blanks := "It has no blanks."
			if b := savedcommands.Blanks(x.Text); len(b) > 0 {
				blanks = "Its blanks are " + strings.Join(b, ", ") + "."
			}
			return "Saved " + x.Name + ": " + x.Text + "\n" + blanks + " The user finds it in the palette, marked as yours until they've used it.", nil
		}
		return nil, fmt.Errorf("commands does list or save, not %q. Only the user removes one, in InOut's window", a.Do)
	}
}

// commandsSaid is the list as an agent reads it.
func commandsSaid(all []savedcommands.Command) string {
	if len(all) == 0 {
		return "This project has no saved commands."
	}
	var b strings.Builder
	for _, x := range all {
		b.WriteString(x.Name + ": " + x.Text)
		if x.New {
			from := ""
			if x.By != "" {
				from = "from " + x.By + ", "
			}
			b.WriteString(" (" + from + "not used yet by the user)")
		}
		if x.Ran > 0 {
			how := "worked"
			if x.Failed {
				how = "failed"
			}
			b.WriteString(" (last " + how + " on " + time.Unix(x.Ran, 0).Format("2 January") + ")")
		}
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}
