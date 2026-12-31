package server

// This file keeps a session from starting a second copy of a dev server that's
// running: it's told where that one is instead. inout hook asks before Claude
// runs a command, and new-tab and send-tab before a session starts or types one
// in a tab. What's typed isn't sent here by the hook, which compares it itself.
// Nothing is ever ended, and nothing the user types themselves is stopped.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/devservers"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
)

func (s *Server) registerDevCopies() {
	s.calls["dev-running"] = func(caller string, _ json.RawMessage) (any, error) {
		r, err := s.callerRecord("dev-running", caller)
		if err != nil {
			return nil, err
		}
		return s.devKnown(s.devProject(r)), nil
	}
	s.callsBy["dev-copy"] = func(caller string, pid int, raw json.RawMessage) (any, error) {
		a, err := s.devAsk("dev-copy", caller, pid, raw)
		if why := s.maybeCopy(a, err); why != "" {
			return devReply{Text: why}, nil
		}
		if err != nil {
			return nil, err
		}
		return devReply{Text: s.devCopy(a)}, nil
	}
}

// devProject is the project of tab r, or of the tab it's a float of.
func (s *Server) devProject(r store.TabRecord) string {
	if of := s.tabs.Get(r.FloatOf); r.FloatOf != "" && of != nil {
		r = of.Record
	}
	return r.ProjectID
}

// devKnown is project's servers as a command is compared with them, nil while
// none runs or stopServerCopies is off. It's asked before every command a
// Claude runs, so it's from memory but for a look at where each folder is.
func (s *Server) devKnown(project string) []devservers.Known {
	if project == "" || !s.tabs.cfg().StopServerCopies {
		return nil
	}
	s.dev.mu.Lock()
	list := slices.Clone(s.dev.lists[project])
	s.dev.mu.Unlock()
	live := s.dev.runsOf(project, "")
	live = slices.DeleteFunc(live, func(r devRun) bool { return !s.devLive(r) || s.tabs.closingDown(r.Tab) })
	if len(live) == 0 {
		return nil
	}
	var out []devservers.Known
	for _, r := range live {
		k := devservers.Known{Name: r.Entry.Name, Command: r.command(), Folder: r.Dir, Port: r.port(), Running: true}
		if root, repo := sameplace.Find(r.Dir); repo != "" && !filepath.IsAbs(r.Entry.Folder) {
			if in, err := filepath.Rel(root, r.Dir); err == nil {
				k.Repo, k.Folder = repo, in
			}
			if r.Entry.PerWorktree {
				k.Root = root
			}
		}
		out = append(out, k)
	}
	_, repo := sameplace.Find(s.devRepo(project))
	for _, e := range list {
		if slices.ContainsFunc(live, func(r devRun) bool { return r.Entry.Name == e.Name }) && !e.PerWorktree {
			continue
		}
		if e.PerWorktree {
			e = e.ForPort(e.Port)
		}
		k := devservers.Known{Name: e.Name, Command: e.Command, Folder: filepath.Clean(e.Folder), Port: e.Port}
		if !filepath.IsAbs(e.Folder) {
			k.Repo = repo
		}
		out = append(out, k)
	}
	return out
}

// devCopy is what a's session is told instead of starting another copy of a's
// server, and notes that it uses that one. It's "" when that isn't running
// after all, or can't be reached and is known not to answer, so a copy may be
// all that would work.
func (s *Server) devCopy(a devAsk) string {
	got, err := s.getDev(a)
	r, _ := s.dev.run(a.project, a.key)
	if err != nil || got.State != devUp && got.State != devStarting && got.State != devSilent {
		return ""
	}
	if s.tabs.isHeldAside(r.Tab) && (got.State == devSilent && !got.unsure || r.port() == 0) {
		return ""
	}
	if got.unsure && got.State != devStarting {
		got.State = devUnsure
	}
	s.useDev(a)
	root, known := s.devRoot(a)
	home, _ := os.UserHomeDir()
	c := devCopyText{noCheckout: !known && r.inAnother(a), name: a.Name, state: got.State, at: r.address(), from: tildePath(r.Dir, home), branch: r.Branch, commit: r.Commit,
		elsewhere: root != "" && r.Root != "" && root != r.Root && !r.Entry.PerWorktree, others: len(s.devOthers(r, a.caller, a.user))}
	if c.at == "" {
		c.at = "tab " + cmp.Or(s.numberOf(r.Tab), r.Tab)
	} else if len(c.at) > 36 {
		c.at = fmt.Sprintf("port %d", r.port())
	}
	return s.spend.Text(spend.DevServerCopy, c.full(), c.short())
}

// maybeCopy is what a's session is told when err kept InOut from telling which
// server its command is a copy of, while one with that name runs. Else it's "".
func (s *Server) maybeCopy(a devAsk, err error) string {
	if err == nil || !slices.ContainsFunc(s.dev.runsOf(a.project, a.Name), s.devLive) {
		return ""
	}
	return s.spend.Text(spend.DevServerCopy,
		fmt.Sprintf("Not run: %s is running already, and InOut couldn't tell whether this is a copy of it: %v. For both: `%s <command>`.", a.Name, err, ownCopy),
		fmt.Sprintf("Not run: %s is running, and this may be a copy. Try again, or for both: `%s <command>`.", a.Name, ownCopy))
}

// devUnsure is the state, in these words only, of one whose port didn't say in
// time whether it answers.
const devUnsure = "unsure"

// devCopyText is what goes in the words a session is told. Its long parts are
// cut, which keeps full under 150 tokens and short under 50.
type devCopyText struct {
	name, state, at, from, branch, commit string
	noCheckout                            bool // git was too slow to say which checkout the command is for
	elsewhere                             bool // it runs from another checkout than the command would
	others                                int  // how many others use it
}

func (c devCopyText) is() string {
	switch c.state {
	case devStarting:
		return "is starting already, at " + c.at
	case devSilent:
		return "is running already, but doesn't answer at " + c.at
	case devUnsure:
		return "is running already but may not answer, at " + c.at
	}
	return "is running already, at " + c.at
}

func (c devCopyText) full() string {
	text := fmt.Sprintf("InOut stopped this before any of it ran: %s %s, from %s", c.name, c.is(), endOf(devservers.Quote([]string{c.from}), 45))
	if c.branch != "" {
		text += " (branch " + endOf(devservers.Quote([]string{c.branch}), 30)
		if c.commit != "" {
			text += ", started at " + c.commit
		}
		text += ")"
	}
	text += ". "
	restart := "`inout dev restart " + c.name + "`"
	switch {
	case c.elsewhere:
		text += "That isn't the checkout your command is for, so changes there aren't in it: " + restart + ", from that folder, runs it from there"
		if c.others > 0 {
			text += fmt.Sprintf(", once the user agrees, as %d other%s using it", c.others, map[bool]string{true: " is", false: "s are"}[c.others == 1])
		}
		text += ". "
	case c.noCheckout:
		text += "InOut couldn't tell whether that's your checkout, as git was too slow, so your changes may not be in it: " + restart + ", from yours, runs it from there. "
	case c.state == devSilent:
		text += "To start it again: " + restart + ". "
	default:
		text += "Use that one, or " + restart + " if it has to start again. "
	}
	return text + "If both have to run, or this isn't that server, put `" + ownCopy + "` right before the command, and stop yours when you're done."
}

func (c devCopyText) short() string {
	restart := "`inout dev restart " + c.name + "`"
	then := "Use it, or " + restart
	if c.elsewhere {
		then = restart + " there moves it"
		if c.state == devUnsure {
			then = restart + " moves it" // which leaves room for that
		}
	} else if c.noCheckout {
		then = "Not yours? " + restart
	} else if c.state == devSilent {
		then = "Try " + restart
	}
	return fmt.Sprintf("Not run: %s %s. %s. For both: `%s <command>`.",
		c.name, strings.NewReplacer(" already", "", "but doesn't answer", "silent", " but may not answer,", ", maybe silent").Replace(c.is()), then, ownCopy)
}

// endOf is text, or the end of it when it's longer than most.
func endOf(text string, most int) string {
	if r := []rune(text); len(r) > most {
		return "..." + string(r[len(r)-most+3:])
	}
	return text
}

// ownCopy is what a session puts before a server's command to run a copy of
// its own all the same. It starts with env as a tab's command has no shell to
// read a variable by itself.
const ownCopy = "env " + devservers.OwnCopy + "=1"

// noDevCopy refuses what a session is about to start or type in a tab, when
// it's the command of a server that's running. typed gives that server
// and the folder the command would run in, and is asked only while one runs. The
// user's own goes through.
func (s *Server) noDevCopy(op, caller string, pid int, typed func([]devservers.Known) (k devservers.Known, dir string)) error {
	r, err := s.callerRecord(op, caller)
	if err != nil {
		return nil // which the call itself says
	}
	list := s.devKnown(s.devProject(r))
	if len(list) == 0 {
		return nil
	}
	k, dir := typed(list)
	if k.Name == "" {
		return nil
	}
	raw, err := json.Marshal(devArgs{Name: k.Name, Root: k.Root, Cwd: dir})
	if err != nil {
		return nil
	}
	a, err := s.devAsk("dev-copy", caller, pid, raw)
	if a.user {
		return nil
	}
	if why := s.maybeCopy(a, err); why != "" {
		return errors.New(why)
	}
	if err != nil {
		return nil // none runs any more
	}
	if why := s.devCopy(a); why != "" {
		return errors.New(why)
	}
	return nil
}

// noDevCopyOpened is noDevCopy for a command tab with argv.
func (s *Server) noDevCopyOpened(caller string, pid int, argv []string, dir string) error {
	if len(argv) == 0 {
		return nil
	}
	return s.noDevCopy("new-tab", caller, pid, func(list []devservers.Known) (devservers.Known, string) {
		if t := s.tabs.Get(caller); dir == "" && t != nil {
			dir = liveCwd(t)
		}
		return devservers.TypedWords(argv, dir, list)
	})
}

// noDevCopyTyped is noDevCopy for text typed into tab id and sent, while a
// shell on this computer reads it: another program there, such as ssh, does
// what it likes with it. What's left there unsent is the user's to send.
func (s *Server) noDevCopyTyped(caller string, pid int, id, text string, enter bool) error {
	tab := s.tabs.Get(id)
	if tab == nil || !enter && !strings.ContainsAny(text, "\r\n") {
		return nil
	}
	return s.noDevCopy("send-tab", caller, pid, func(list []devservers.Known) (devservers.Known, string) {
		if !shellAtPrompt(tab.Record, tab.Term) {
			return devservers.Known{}, ""
		}
		tab.Term.AskAgain() // it may have just been sent a cd
		return devservers.Typed(text, liveCwd(tab), list)
	})
}
