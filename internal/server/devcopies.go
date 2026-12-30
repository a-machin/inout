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
	var live []devRun
	for _, r := range s.dev.saved.Runs[project] {
		live = append(live, *r)
	}
	s.dev.mu.Unlock()
	live = slices.DeleteFunc(live, func(r devRun) bool { return !s.devLive(r) || s.tabs.closingDown(r.Tab) })
	if len(live) == 0 {
		return nil
	}
	var out []devservers.Known
	for _, r := range live {
		k := devservers.Known{Name: r.Entry.Name, Command: r.Entry.Command, Folder: r.Dir, Running: true}
		if root, repo := sameplace.Find(r.Dir); repo != "" && !filepath.IsAbs(r.Entry.Folder) {
			if in, err := filepath.Rel(root, r.Dir); err == nil {
				k.Repo, k.Folder = repo, in
			}
		}
		out = append(out, k)
	}
	_, repo := sameplace.Find(s.devRepo(project))
	for _, e := range list {
		if slices.ContainsFunc(live, func(r devRun) bool { return r.Entry.Name == e.Name }) {
			continue
		}
		k := devservers.Known{Name: e.Name, Command: e.Command, Folder: filepath.Clean(e.Folder)}
		if !filepath.IsAbs(e.Folder) {
			k.Repo = repo
		}
		out = append(out, k)
	}
	return out
}

// devCopy is what a's session is told instead of starting another copy of a's
// server, and notes that it uses that one. It's "" when that isn't running
// after all, or neither answers nor can be restarted, so a copy may be all
// that would work.
func (s *Server) devCopy(a devAsk) string {
	got, err := s.getDev(a)
	r, _ := s.dev.run(a.project, a.Name)
	if err != nil || got.State != devUp && got.State != devStarting && (got.State != devSilent || s.tabs.isHeldAside(r.Tab)) {
		return ""
	}
	s.useDev(a)
	home, _ := os.UserHomeDir()
	at := cmp.Or(r.Entry.Address(), "tab "+cmp.Or(s.numberOf(r.Tab), r.Tab))
	from := devservers.Quote([]string{tildePath(r.Dir, home)})
	is := "is running already, at " + at
	switch got.State {
	case devStarting:
		is = "is starting already, and will be at " + at
	case devSilent:
		is = "is running already, but doesn't answer at " + at
	}
	root, _ := s.devRoot(a)
	elsewhere := root != "" && r.Root != "" && root != r.Root
	restart := fmt.Sprintf("`inout dev restart %s`", a.Name)

	short := fmt.Sprintf("Not run: %s %s, from %s.", a.Name, is, from)
	full := fmt.Sprintf("InOut stopped this before any of it ran, as it would start a second copy of %s, which %s. It runs from %s", a.Name, is, from)
	if r.Branch != "" {
		full += fmt.Sprintf(" (branch %s, started at %s)", r.Branch, cmp.Or(r.Commit, "a commit InOut couldn't read"))
	}
	full += ". "
	switch {
	case elsewhere:
		short += fmt.Sprintf(" %s runs it from yours, or put %s before the command if you need both.", restart, ownCopy)
		full += fmt.Sprintf("That isn't your checkout, so your changes aren't in it: %s runs it from yours", restart)
		if n := len(s.devOthers(r, a.caller, a.user)); n > 0 {
			full += fmt.Sprintf(", once the user agrees, as %d other%s using it", n, map[bool]string{true: " is", false: "s are"}[n == 1])
		}
		full += fmt.Sprintf(". Only if both have to run at once, put %s before the command, with another port, and stop yours when you're done.", ownCopy)
	case got.State == devSilent:
		short += " " + restart + " starts it again."
		full += "To start it again: " + restart + "."
	default:
		full += "Use that one. " + restart + " starts it again if it needs it."
	}
	return s.spend.Text(spend.DevServerCopy, full, short)
}

// ownCopy is what a session puts before a server's command to run a copy of
// its own all the same. Any variable a server might read makes it another one
// to devservers.Typed, so nothing looks for this by name.
const ownCopy = "INOUT_OWN_COPY=1"

// noDevCopy refuses what a session is about to start or type in a tab when
// typed says it's the command of a server that's running. The user's own goes
// through.
func (s *Server) noDevCopy(op, caller string, pid int, dir string, typed func([]devservers.Known) string) error {
	r, err := s.callerRecord(op, caller)
	if err != nil {
		return nil // which the call itself says
	}
	name := typed(s.devKnown(s.devProject(r)))
	if name == "" {
		return nil
	}
	raw, err := json.Marshal(devArgs{Name: name, Cwd: dir})
	if err != nil {
		return nil
	}
	a, err := s.devAsk("dev-copy", caller, pid, raw)
	if err != nil || a.user {
		return nil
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
	if t := s.tabs.Get(caller); dir == "" && t != nil {
		dir = liveCwd(t)
	}
	return s.noDevCopy("new-tab", caller, pid, dir, func(list []devservers.Known) string {
		return devservers.TypedWords(argv, dir, list)
	})
}

// noDevCopyTyped is noDevCopy for text typed into tab id and sent. What's left
// there unsent is the user's to send.
func (s *Server) noDevCopyTyped(caller string, pid int, id, text string, enter bool) error {
	tab := s.tabs.Get(id)
	if tab == nil || !enter && !strings.ContainsAny(text, "\r\n") || runsClaude(tab) || otherAgent(tab) {
		return nil
	}
	dir := liveCwd(tab)
	return s.noDevCopy("send-tab", caller, pid, dir, func(list []devservers.Known) string {
		return devservers.Typed(text, dir, list)
	})
}
