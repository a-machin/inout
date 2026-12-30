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
		list = savedcommands.Open(paths.ProjectDir(project))
		if s.commands.lists == nil {
			s.commands.lists = map[string]*savedcommands.Store{}
		}
		s.commands.lists[project] = list
	}
	return list, nil
}

// ---- secrets ----

// blankValue is an option, a variable or a header whose value is a blank or a
// variable of the shell's, so what it's called gives nothing away.
var blankValue = regexp.MustCompile(`(?i)(?:(?:^|\s)--?[\w-]+[= ]|\b\w+=|\bauthorization: *(?:\w+ +)?|://[^/\s:@{]*(?:\{[^{}]+\})?:)["']?(?:\{[^{}]+\}|\$\{?\w+\}?)["']?`)

const secretInCommand = "this looks like it has a password or key in it, so it isn't saved. Put a blank there, such as {token}, and it's asked for each time"

// hasSecretIn reports whether a command looks like it has a password or key in
// it. It's said to whoever saves it, so one that's wrong costs them a blank.
func hasSecretIn(text string) bool {
	text = blankValue.ReplaceAllString(text, " - ")
	return setupfile.Said(text) == setupfile.NotSaid || cleanSecrets(text) != text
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

// commandRan is told what tab's shell runs. The first command after a saved one
// was typed there is that one, unless the user has made it another, and says
// how it went. Only a shell that marks its commands says so.
func (s *Server) commandRan(tab string, run shellmarks.Run) {
	s.commands.mu.Lock()
	x, ok := s.commands.typed[tab]
	its := run.Words != "" && strings.Contains(" "+x.words, " "+run.Words)
	if ok && (run.Ended || !its) {
		delete(s.commands.typed, tab)
	}
	s.commands.mu.Unlock()
	if !ok || !its || !run.Ended || run.Exit == stoppedByHand {
		return
	}
	go x.note(func() error { return x.list.Went(x.id, x.from, run.Exit == 0, s.now()) })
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
			b.WriteString(" (from " + cmp.Or(x.By, "a session") + ", not used yet by the user)")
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
