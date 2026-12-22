package server

// This file is what a session does to another tab: typing into it and
// closing it, what stops each, and the log of what main agents did to tabs
// they didn't open. Who may touch which tab is mayTouch's (scope.go).

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// Why nothing is typed into a tab, or why it isn't closed.
var (
	errHeldDraft  = errors.New("has something typed and not sent")
	errHeldAsking = errors.New("is waiting on an answer from the user")
	errNoPrompt   = errors.New("isn't at a prompt")
)

// typeFor types text into tab id for the Claude in tab caller, then Enter
// with enter, when mayTouch and typingHeld let it. Both are asked on the tab's
// input goroutine, after every key typed there before it.
func (s *Server) typeFor(caller, id, text string, enter bool) error {
	if _, err := s.touch("send-tab", caller, id); err != nil {
		return err
	}
	var settled atomic.Bool // typed, refused or given up on
	done := make(chan error, 1)
	queued := s.input(id, "text from Claude", func(in *tabInput) {
		if !settled.CompareAndSwap(false, true) {
			return
		}
		tab, err := s.touch("send-tab", caller, id)
		if err == nil {
			from, _ := s.callerRecord("send-tab", caller)
			if why := typingHeld(tab, openedBy(from, tab.Record)); why != nil {
				err = fmt.Errorf("tab %s %w, so nothing was typed", s.numberOf(id), why)
			}
		}
		done <- err
		if err == nil {
			in.typeText(s, text, enter)
			s.acted(caller, id, "typed", "")
		}
	})
	if !queued {
		return errors.New(notTakingInput)
	}
	select {
	case err := <-done:
		return err
	case <-time.After(sendWait):
		if settled.CompareAndSwap(false, true) {
			return errors.New(notTakingInput)
		}
		return <-done
	}
}

// typingHeld is why nothing may be typed into tab now, nil when it may. A
// question up there is the user's to answer, whoever is asking. In a tab the
// caller didn't open, neither is anything added to what is half typed, nor
// typed at a program, which may be asking something InOut can't see.
func typingHeld(tab *Tab, opened bool) error {
	switch {
	case asking(tab):
		return errHeldAsking
	case opened:
		return nil
	case tab.Record.Draft:
		return errHeldDraft
	case !atPrompt(tab):
		return errNoPrompt
	}
	return nil
}

// asking reports whether tab's Claude has a permission prompt or a question
// up. Any key typed there, an arrow included, makes its state say it was
// answered, and one asking about its folder hasn't started, so the screen
// is looked at too.
func asking(tab *Tab) bool {
	r := tab.Record
	if claudeState(r) == claude.NeedsYou {
		return true
	}
	if r.Kind != "claude" && r.Claude == nil || tab.Term == nil {
		return false
	}
	lines, _, _ := tab.Term.Screen()
	return asksOnScreen(lines)
}

// choice is a numbered choice as Claude Code draws it, in a box or not, with
// ❯ at the one picked.
var choice = regexp.MustCompile(`^[\s│]*(❯)?\s*(\d+)\.\s`)

// choiceGap is the most lines between two choices: what one is about can
// take a few.
const choiceGap = 5

// asksOnScreen reports whether lines show numbered choices with one picked,
// and the one before or after it near by.
func asksOnScreen(lines []string) bool {
	at := map[int]int{} // a choice's line, by number, last seen
	picked, pickedAt := 0, 0
	near := func(n, line int) bool {
		l, ok := at[n]
		return ok && max(l-line, line-l) <= choiceGap
	}
	for i, l := range lines {
		m := choice.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		at[n] = i
		if m[1] != "" {
			picked, pickedAt = n, i
		}
		if picked > 0 && (near(picked-1, pickedAt) || near(picked+1, pickedAt)) {
			return true
		}
	}
	return false
}

// confirmedLength is the most of what the user said that the log keeps.
const confirmedLength = 200

// closeFor closes tab id for the Claude in tab caller. One it didn't open
// that closeHeld speaks up for needs confirmed, what the user said to allow
// it. It answers "ok", or that the tab can't be reopened when the tab history
// doesn't keep it.
func (s *Server) closeFor(caller, id, confirmed string) (string, error) {
	tab, err := s.touch("close-tab", caller, id)
	if err != nil {
		return "", err
	}
	from, err := s.callerRecord("close-tab", caller)
	if err != nil {
		return "", err
	}
	confirmed = strings.TrimSpace(claude.OneLine(confirmed))
	if r := []rune(confirmed); len(r) > confirmedLength {
		confirmed = string(r[:confirmedLength]) + "…"
	}
	if confirmed == "" && !openedBy(from, tab.Record) {
		if why := s.closeHeld(id); why != nil {
			return "", fmt.Errorf("tab %s %w, so it wasn't closed: ask the user, then pass confirmed, a short quote of what they said to allow it", s.numberOf(id), why)
		}
	}
	s.acted(caller, id, "closed", confirmed) // while its record is there
	s.tabs.CloseFor(id, s.closedBy(caller))
	if !tab.Record.InBar() || ownKind(tab.Record) {
		return "closed, and the tab history doesn't keep this kind of tab, so it can't be reopened from there", nil
	}
	return "ok", nil
}

// closeHeld is why closing tab id, and the floats that go with it, would lose
// something of the user's: something half typed, a question, or something the
// tab is waiting on them for (a flag or a plugin's call).
func (s *Server) closeHeld(id string) error {
	if s.calledFor()[id] {
		return errHeldAsking
	}
	for _, tab := range s.tabs.List() {
		r := tab.Record
		if r.ID != id && r.FloatOf != id {
			continue
		}
		switch {
		case r.Draft:
			return errHeldDraft
		case asking(tab), r.Claude != nil && r.Claude.Look != "":
			return errHeldAsking
		}
	}
	return nil
}

// loggedAct is a line of the log: when, who, what and which tab. Confirmed is
// what the user said to allow a close. What was typed is never in it.
type loggedAct struct {
	At        string   `json:"at"`
	By        actedTab `json:"by"`
	Did       string   `json:"did"`
	Tab       actedTab `json:"tab"`
	Confirmed string   `json:"confirmed,omitempty"`
}

type actedTab struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Project string `json:"project,omitempty"`
}

// acted notes that the main agent in tab caller did something to tab id: a
// line in the log, and the tab's last one for the Session block. Its own tab
// and one it opened aren't noted, nor what any other session does.
func (s *Server) acted(caller, id, did, confirmed string) {
	from, err := s.callerRecord(did, caller)
	r, ok := s.tabs.listedRecord(id)
	if err != nil || !ok || caller == id || openedBy(from, r) || !mainAgent(from, s.mainOf) {
		return
	}
	now := s.clock()
	who := "Harness"
	if from.Role != roles.Harness {
		who = claude.OneLine(cmp.Or(s.projectName(from.ProjectID), from.ProjectID))
	}
	s.updateListed(id, func(r *store.TabRecord) bool {
		r.Acted = &protocol.Acted{By: who, Did: did, At: now.Unix()}
		return true
	})
	about := func(r store.TabRecord) actedTab {
		return actedTab{ID: r.ID, Name: claude.OneLine(r.Name), Project: r.ProjectID}
	}
	line, err := json.Marshal(loggedAct{At: now.Format(time.RFC3339), By: about(from), Did: did, Tab: about(r), Confirmed: confirmed})
	if err == nil {
		err = appendLine(paths.MainAgentActs(), line)
	}
	if err != nil {
		log.Printf("server: couldn't log that %s %s tab %s: %v", caller, did, id, err)
	}
}

// appendLine adds line to the end of file path in one write.
func appendLine(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return errors.Join(err, f.Close())
}

// asMainAgent are the calls that let a main agent do more than another
// session, and plugin-tool, as a plugin types into tabs for whoever called.
var asMainAgent = map[string]bool{
	"read-tab": true, "send-tab": true, "close-tab": true, "update-tab": true, "flag-tab": true, "move-tab": true,
	"plugin-tool": true, "project-create": true, "project-grow": true, "project-restore": true, "project-close": true,
	"project-set-repo": true, "repo-home-create": true, "role-write": true, "roles-list": true, "harness-history": true,
}

// notItsTab is why call m is refused when it says it's from a main agent's
// tab and the program on the other end of conn isn't running in that tab. The
// caller is only what INOUT_TAB_ID said, which any session can set.
func (s *Server) notItsTab(m protocol.Message, conn net.Conn) error {
	if !asMainAgent[m.Op] {
		return nil
	}
	r, ok := s.tabs.listedRecord(m.Caller)
	if !ok || !mainAgent(r, s.mainOf) || s.runsIn(proc.Peer(conn), r.ID) {
		return nil
	}
	return fmt.Errorf("this call says it's from tab %s, a main agent, but it didn't come from a program in that tab", s.numberOf(r.ID))
}

// runsIn reports whether process pid runs in tab id: the tab's own program is
// the first of any tab's among pid and what started it.
func (s *Server) runsIn(pid int, id string) bool {
	program := map[int]string{}
	for _, tab := range s.tabs.List() {
		if tab.Term != nil {
			program[tab.Term.ProgramPID()] = tab.Record.ID
		}
	}
	for ; pid > 1 && pid != os.Getpid(); pid = proc.Parent(pid) {
		if tab, ok := program[pid]; ok {
			return tab == id
		}
	}
	return false
}
