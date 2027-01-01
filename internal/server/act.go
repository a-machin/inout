package server

// This file is an agent running one of InOut's actions by name (the act call:
// inout act). Which it may run, and why not the rest, is internal/acts. The
// window the user last typed in does what a window does, with its keys' own code;
// what's done to a tab goes through the calls agents already have, so their
// rules hold here too.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/acts"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// How long an action is asked for again while the user is in the middle of
// something in the window, how often, and how long the window has to answer.
// Together they're under the ten seconds a call gets. Tests shorten them.
var (
	actBusyWait   = 6 * time.Second
	actRetry      = 300 * time.Millisecond
	actAnswerWait = 3 * time.Second
)

// topLevel is what an agent calls the top level where it names a project.
const topLevel = "top level"

// actRequest is what the act call is sent. On is the tab, project or heading
// the action is about, as acts.Act.On says.
type actRequest struct {
	Action    string `json:"action"`
	On        string `json:"on"`
	Beside    string `json:"beside"`
	Side      string `json:"side"`
	Name      string `json:"name"`
	Project   string `json:"project"`
	Confirmed string `json:"confirmed"`
}

// actsAsked is the acts windows have been asked for and haven't answered, by
// the id of the message.
type actsAsked struct {
	mu      sync.Mutex
	waiting map[string]actAsk
}

type actAsk struct {
	of     *client
	answer chan protocol.Act
}

// act is the act call: the list of actions with no name, else what was done
// and how to undo it.
func (s *Server) act(caller string, pid int, raw json.RawMessage) (any, error) {
	var a actRequest
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
	}
	from, err := s.callerRecord("act", caller)
	if err != nil {
		return nil, err
	}
	if a.Action = strings.TrimSpace(a.Action); a.Action == "" {
		return actList() + s.pluginActs(), nil
	}
	what, ok := acts.Find(a.Action)
	if !ok {
		return nil, s.actRefused(a.Action)
	}
	if what.Must && strings.TrimSpace(a.On) == "" {
		return nil, fmt.Errorf("%s needs a %s", what.Name, onWord(what.On))
	}
	if what.On == acts.Nothing && a.On != "" {
		return nil, fmt.Errorf("%s is about no tab or project, so leave out %q", what.Name, a.On)
	}
	ask := protocol.Act{Name: what.Name, By: tabTitle(from), Side: a.Side}
	switch what.On {
	case acts.Tab:
		if ask.Tab = from.ID; a.On == "" && what.Name == acts.RenameTab {
			break // a float's session names itself, not the tab under it
		}
		if ask.Tab, err = s.actTab(from, a.On); err != nil {
			return nil, err
		}
	case acts.Project:
		if ask.Project, err = s.actProject(from, a.On); err != nil {
			return nil, err
		}
		if what.Name == "harness" && ask.Project != "" && s.tabs.mainID(ask.Project) == "" {
			if !s.hasYes("act", caller) {
				return nil, needsYes{error: fmt.Errorf("%s's main agent isn't running, and going there would start it", s.projectWords(ask.Project))}
			}
			if _, err := s.startMainFor(ask.Project, "", s.agentTab(from, pid)); err != nil {
				return nil, err
			}
		}
	case acts.Heading:
		ask.Heading = strings.TrimSpace(a.On)
	}
	if what.Name == acts.SplitPane || what.Name == acts.SwapPanes {
		if ask.Beside, err = s.actTab(from, a.Beside); err != nil {
			return nil, err
		}
	}
	var got protocol.Act
	if what.Server {
		if what.Name == acts.TabHistory {
			return s.actHistory(from, pid), nil
		}
		if got, err = s.actHere(from, pid, &ask, a); err == nil {
			if w := s.lastUsed(); w != nil {
				said := strings.Replace(got.Said, ", as tab "+ask.Tab, "", 1) // the id is for the agent
				w.send(protocol.Message{Type: protocol.TypeInfo, Text: ask.By + ": " + said})
			}
		}
	} else {
		got, err = s.actInWindow(from.ID, ask)
	}
	if got.Offered {
		return actOffered, nil
	}
	unanswered := errors.Is(err, errNoAnswer)
	if err == nil || unanswered {
		s.logAnAct(from, ask, unanswered)
	}
	if err != nil {
		return nil, err
	}
	said := strings.TrimSuffix(got.Said, ".") + "."
	if got.Undo == protocol.ActUndoEsc {
		said += " The user's Esc goes back."
	} else if got.Undo != "" {
		said += " To undo it: inout " + got.Undo
	}
	return said, nil
}

func onWord(on acts.On) string {
	switch on {
	case acts.Tab:
		return "tab"
	case acts.Project:
		return "project"
	case acts.Heading:
		return "heading"
	case acts.ClosedTab:
		return "closed tab"
	}
	return ""
}

// actList is every action an agent can run, as inout act prints it.
func actList() string {
	var stay, goes strings.Builder
	for _, a := range acts.All() {
		usage := a.Name
		if on := onWord(a.On); on != "" && a.Must {
			usage += " <" + on + ">"
		} else if on != "" {
			usage += " [<" + on + ">]"
		}
		b := &stay
		if a.Goes {
			b = &goes
		}
		fmt.Fprintf(b, "  %-32s %s\n", usage, a.What)
	}
	return "These leave the user's keys and screen where they are:\n" + stay.String() +
		"\nThese take the user somewhere or change what shows, so only when they asked:\n" + goes.String() +
		"\nA tab is its id, its number in your project or its name. A tab or project left out is your own."
}

// actRefused is why there's no running name, with the user's own key for it
// when it has one.
func (s *Server) actRefused(name string) error {
	why := acts.WhyNot(name)
	if why == "" {
		return fmt.Errorf("no action is called %q: run this with no action for the list", name)
	}
	if key := keys.Resolve(s.tabs.cfg()).KeyFor(keys.Action(name)); key != "" {
		why += " (the user's key for it is " + key + ")"
	}
	return fmt.Errorf("an agent can't run %s: %s", name, why)
}

// actTab is the id of the open tab that from's session calls named: an id, a
// number in its own project's list, or a name, its own project's first. With
// no name it's the session's own tab.
func (s *Server) actTab(from store.TabRecord, named string) (string, error) {
	if named = strings.TrimSpace(named); named == "" {
		return s.lookTab(from.ID), nil
	}
	if _, ok := s.tabs.listedRecord(named); ok {
		return s.lookTab(named), nil
	}
	var near, far []store.TabRecord
	n, _ := strconv.Atoi(named)
	number := s.numbering()
	for _, r := range tabRecords(s.tabs.Listed()) {
		if !r.InBar() {
			continue
		}
		own := r.ProjectID == from.ProjectID
		if own && n > 0 && number(r.ID) == n {
			return r.ID, nil
		}
		if !strings.EqualFold(claude.OneLine(r.Name), named) && !strings.EqualFold(r.Title, named) {
			continue
		}
		if own {
			near = append(near, r)
		} else {
			far = append(far, r)
		}
	}
	found := near
	if len(found) == 0 {
		found = far
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("no open tab has the id, number or name %q", named)
	case 1:
		return found[0].ID, nil
	}
	var which []string
	for _, r := range found {
		which = append(which, r.ID+" in "+cmp.Or(s.projectName(r.ProjectID), "the "+topLevel))
	}
	return "", fmt.Errorf("%d tabs are called %q, so give an id: %s", len(found), named, strings.Join(which, ", "))
}

// actProject is the id of the project from's session calls named, "" for the
// top level. With no name it's the session's own.
func (s *Server) actProject(from store.TabRecord, named string) (string, error) {
	named = strings.TrimSpace(named)
	if strings.EqualFold(named, topLevel) || named == "" && from.ProjectID == "" {
		return "", nil
	}
	named = cmp.Or(named, from.ProjectID)
	if s.work != nil {
		p, ok := s.work.Get(named)
		if !ok {
			p, ok = s.work.FindByName(named)
		}
		if ok && p.Archived {
			return "", fmt.Errorf("%s is archived: project_restore brings it back", p.Name)
		}
		if ok {
			return p.ID, nil
		}
	}
	return "", fmt.Errorf("no project is called %q", named)
}

// actHere does what needs no window, for from's session, with the calls agents
// have for it.
func (s *Server) actHere(from store.TabRecord, pid int, ask *protocol.Act, a actRequest) (protocol.Act, error) {
	was, _ := s.tabs.listedRecord(ask.Tab)
	name := tabTitle(was)
	var got protocol.Act
	switch ask.Name {
	case acts.RenameTab:
		to := claude.OneLine(a.Name)
		if to == "" {
			return got, errors.New("give the new name")
		}
		if _, err := s.asCall("update-tab", from.ID, pid, map[string]string{"id": ask.Tab, "name": to}); err != nil {
			return got, err
		}
		got = protocol.Act{Said: name + " is now " + to, Undo: fmt.Sprintf("act %s %s --name %s", ask.Name, ask.Tab, acts.Quote(claude.OneLine(was.Name)))}
	case acts.MoveTab:
		to, err := s.actProject(store.TabRecord{}, a.Project)
		if err != nil {
			return got, err
		}
		if _, err := s.asCall("move-tab", from.ID, pid, map[string]string{"id": ask.Tab, "project": to}); err != nil {
			return got, err
		}
		got = protocol.Act{Said: name + " is now in " + cmp.Or(s.projectName(to), "the "+topLevel), Undo: fmt.Sprintf("act %s %s --project %s", ask.Name, ask.Tab, acts.Quote(was.ProjectID))}
		if p, err := s.project(was.ProjectID); err == nil && p.Archived {
			got.Said += ". " + p.Name + " had no other session, so it's archived now: bring it back with project_restore before undoing this"
		}
		if now, _ := s.tabs.listedRecord(ask.Tab); was.Key != now.Key {
			got.Said += ". Its key was " + cmp.Or(was.Key, "empty") + " and undoing this doesn't put that back"
		}
	case acts.ClosingQuestions:
		if _, err := s.asCall("closing-questions", from.ID, pid, tabNamed{ID: ask.Tab}); err != nil {
			return got, err
		}
		got = protocol.Act{Said: "asked " + name + " its closing questions"}
	case acts.CloseTab:
		said, err := s.asCall("close-tab", from.ID, pid, map[string]string{"id": ask.Tab, "confirmed": a.Confirmed})
		if err != nil {
			return got, err
		}
		got = protocol.Act{Said: "closed " + name}
		if said != "ok" {
			got.Said += ": " + fmt.Sprint(said)
		}
		if was.InBar() && !ownKind(was) {
			got.Undo = "act " + acts.ReopenTab + " " + ask.Tab
		}
	case acts.FloatShell:
		if (ask.Project == "" || ask.Project != from.ProjectID) && !mainAgent(from, s.mainOf) {
			return got, errors.New("only the harness and a project's main agent may start a shell in another project's float, or the global one")
		}
		cwd := from.Cwd
		if ask.Project != "" {
			cwd = paths.ProjectDir(ask.Project)
		}
		tab, err := s.tabs.newFloatShell(ask.Project, cwd, openerFor(from), s.agentTab(from, pid))
		if err != nil {
			return got, err
		}
		ask.Tab = tab.Record.ID
		where := "the global float"
		if ask.Project != "" {
			where = s.projectName(ask.Project) + "'s float"
		}
		got = protocol.Act{Said: "started a shell in " + where + ", as tab " + ask.Tab}
		if mayTouch("close-tab", from, tab.Record, s.mainOf) == nil {
			got.Undo = "act " + acts.CloseTab + " " + ask.Tab
		}
	case acts.ToggleTheme:
		said, err := s.turnSide()
		if err != nil {
			return got, err
		}
		got = protocol.Act{Said: said, Undo: "act " + acts.ToggleTheme}
	case acts.ReloadTab, acts.ReloadAll, acts.CarryOn, acts.FinishUp, acts.FinishUndo:
		op := map[string]string{acts.ReloadTab: "reload-tab", acts.ReloadAll: "reload-all", acts.CarryOn: "carry-on",
			acts.FinishUp: "finish-up", acts.FinishUndo: "finish-up-undo"}[ask.Name]
		said, err := s.asCall(op, from.ID, pid, map[string]string{"id": ask.Tab})
		if err != nil {
			return got, err
		}
		got = protocol.Act{Said: fmt.Sprint(said)}
	case acts.ReopenTab:
		id := strings.TrimSpace(a.On)
		for _, was := range s.closedFor(from, pid, false) {
			if c := was.info(); id != "" && strings.EqualFold(claude.OneLine(c.Name), id) {
				id = c.ID
				break // the newest of that name
			}
		}
		b, err := s.reopenFor(from, pid, reopenArgs{ID: id})
		if err != nil {
			return got, err
		}
		ask.Tab = b["id"].(string)
		r, _ := s.tabs.listedRecord(ask.Tab)
		if name = tabTitle(r); b["existing"] == true {
			return protocol.Act{Said: name + " is open already, as tab " + ask.Tab}, nil
		}
		got = protocol.Act{Said: name + " is open again, as tab " + ask.Tab}
		if mayTouch("close-tab", from, r, s.mainOf) == nil {
			got.Undo = "act " + acts.CloseTab + " " + ask.Tab
		}
		if moved, ok := b["moved"].(string); ok {
			got.Said += fmt.Sprintf(", in %s as %s has gone", b["folder"], moved)
		}
	}
	return got, nil
}

// asCall is call op as process pid in tab caller makes it.
func (s *Server) asCall(op, caller string, pid int, args any) (any, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	// A yes was to this call as it was then, and a tab's number or a name may
	// be another's by now.
	if agreed, yes := s.yesTo.Load(op + " " + caller); yes && !bytes.Equal(agreed.(givenYes).args, raw) {
		return nil, errChangedMeanwhile
	}
	var out any
	if by := s.callsBy[op]; by != nil {
		out, err = by(caller, pid, raw)
	} else {
		out, err = s.calls[op](caller, raw)
	}
	var no needsYes
	if errors.As(err, &no) {
		no.op, no.args = op, raw
		return nil, no
	}
	return out, err
}

// actHistory is the tabs that closed lately, one to a line.
func (s *Server) actHistory(from store.TabRecord, pid int) string {
	closed := s.closedFor(from, pid, false)
	if len(closed) == 0 {
		return "No tabs have closed lately."
	}
	var out []string
	for _, was := range closed {
		c := was.info()
		line := c.ID + "  " + claude.OneLine(c.Name) + "  " + c.Kind + " in " + c.Cwd
		if c.Reason != "" {
			line += "  (" + claude.OneLine(c.Reason) + ")"
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// actOffered is what an agent hears once the window offers what it asked for.
const actOffered = "not yet: the user is in the middle of something, so nothing has moved. Their window's bottom bar now offers it on a key, for when they're ready. Don't ask again."

// actInWindow has the window the user last typed in do ask, asking again for a
// while when they're in the middle of something there. One that goes somewhere
// also waits for a line half typed where their keys are, however long ago, or
// the rest of it and its enter would go to whatever it opened. caller is the
// tab that asked.
func (s *Server) actInWindow(caller string, ask protocol.Act) (protocol.Act, error) {
	until := time.Now().Add(actBusyWait)
	known, _ := acts.Find(ask.Name)
	goes := known.Goes || ask.Name == protocol.ActMayGo
	if goes {
		ask.From = caller
	}
	for {
		w := s.lastUsed()
		if w == nil {
			return protocol.Act{}, errors.New("no InOut window is open")
		}
		w.mu.Lock()
		takes := w.takesActs
		w.mu.Unlock()
		if !takes {
			return protocol.Act{}, errors.New("the user's window is from an older build of InOut: it can do this once it has been closed and opened again")
		}
		in := ""
		if goes {
			in = s.halfTypedIn(w, caller)
		}
		ask.Unsent = in != ""
		last := time.Now().After(until)
		ask.Offer = goes && last
		on := w.onNow()
		got, err := s.askWindow(w, ask)
		switch {
		case err != nil:
			return got, err
		case got.Why != "":
			return got, errors.New(got.Why)
		case !got.Busy:
			switch got.Undo {
			case protocol.ActUndoBack:
				if got.Undo = ""; on != "" {
					got.Undo = "goto " + on
				}
			case "", protocol.ActUndoEsc:
			default:
				got.Undo = "act " + got.Undo
			}
			return got, nil
		case last && got.Unsent:
			return got, fmt.Errorf("nothing was done: %s has something half typed or waiting to be sent, or a question for the user, and what they type next would go to the wrong place. Try again once they've sent, cleared or answered it", in)
		case last:
			return got, errors.New("nothing was done: the user is in the middle of something in the window, such as typing, a question or the settings. Try again once they've finished")
		}
		time.Sleep(actRetry)
	}
}

// mayGo waits, as an action that goes somewhere does, until the window can be
// taken to tab id for the agent in tab caller, and is why it can't be. offered is
// that the window has it on a key instead. A window that can't say is taken there,
// as it always was.
func (s *Server) mayGo(caller, id string) (offered bool, err error) {
	w := s.lastUsed()
	if w == nil {
		return false, nil // goTo says so
	}
	w.mu.Lock()
	takes, on := w.takesActs, w.focused
	w.mu.Unlock()
	if !takes || on == id || on == s.lookTab(id) {
		return false, nil
	}
	from, _ := s.tabs.listedRecord(caller)
	got, err := s.actInWindow(caller, protocol.Act{Name: protocol.ActMayGo, Tab: id, By: tabTitle(from)})
	switch {
	case got.Why != "": // it's from a build that doesn't know the question
		return false, nil
	case errors.Is(err, errNoAnswer):
		return false, errors.New("nothing was done: the window didn't answer")
	}
	return got.Offered, err
}

// halfTypedIn is the name of the tab that window w shows for its keys when
// something is half typed in it, else "". A question counts, as InOut doesn't see
// an answer being typed, but not in caller, the tab that asked: it's at work, and
// still says it has the question it was allowed to go on from. Notes save what's
// typed, but not what's still to come. Nor does InOut know a line from a command
// in a plugin's own tab, where the window waits (busyFor), unless it's caller's
// own and so an agent's.
func (s *Server) halfTypedIn(w *client, caller string) string {
	w.mu.Lock()
	id := w.focused
	w.mu.Unlock()
	t := s.tabs.Get(id)
	if t == nil || t.Record.PluginsOwn() && !(id == caller && holdsAgent(t.Record)) {
		return ""
	}
	r := t.Record
	if id != caller && asking(t) || r.Kind == "notes" && r.Draft || halfTyped(t) {
		return tabTitle(r)
	}
	return ""
}

var errNoAnswer = errors.New("the window didn't answer, so look before asking again: it may still do it")

// askWindow is one try: w's answer to ask.
func (s *Server) askWindow(w *client, ask protocol.Act) (protocol.Act, error) {
	id, answer := newID(), make(chan protocol.Act, 1)
	s.acts.mu.Lock()
	if s.acts.waiting == nil {
		s.acts.waiting = map[string]actAsk{}
	}
	s.acts.waiting[id] = actAsk{w, answer}
	s.acts.mu.Unlock()
	defer func() {
		s.acts.mu.Lock()
		delete(s.acts.waiting, id)
		s.acts.mu.Unlock()
	}()
	s.sendTabsTo([]*client{w}) // it learns of a tab opened a moment ago first
	w.send(protocol.Message{Type: protocol.TypeAct, ID: id, Act: &ask})
	select {
	case got := <-answer:
		return got, nil
	case <-time.After(actAnswerWait):
		return protocol.Act{}, errNoAnswer
	}
}

// actAnswered is window c's answer to an act it was asked for.
func (s *Server) actAnswered(c *client, m protocol.Message) {
	s.acts.mu.Lock()
	ask, ok := s.acts.waiting[m.ID]
	if ok = ok && ask.of == c && m.Act != nil; ok {
		delete(s.acts.waiting, m.ID)
	}
	s.acts.mu.Unlock()
	if ok {
		ask.answer <- *m.Act
	}
}

// actDone is a line of the log of acts: when, who, what, and what it was about.
type actDone struct {
	At      string    `json:"at"`
	By      actedTab  `json:"by"`
	Did     string    `json:"did"`
	Tab     *actedTab `json:"tab,omitempty"`
	Beside  string    `json:"beside,omitempty"`
	Project string    `json:"project,omitempty"`
	Heading string    `json:"heading,omitempty"`
	// Unanswered is that the window never said it had done it.
	Unanswered bool `json:"unanswered,omitempty"`
}

// logAnAct writes down that from's session did ask, whichever session it is,
// in the log of what main agents do.
func (s *Server) logAnAct(from store.TabRecord, ask protocol.Act, unanswered bool) {
	about := func(r store.TabRecord) actedTab {
		return actedTab{ID: r.ID, Name: claude.OneLine(r.Name), Project: r.ProjectID}
	}
	line := actDone{At: s.clock().Format(time.RFC3339), By: about(from), Did: ask.Name, Beside: ask.Beside, Project: ask.Project, Heading: ask.Heading, Unanswered: unanswered}
	if ask.Tab != "" {
		tab := actedTab{ID: ask.Tab}
		if r, ok := s.tabs.listedRecord(ask.Tab); ok {
			tab = about(r)
		}
		line.Tab = &tab
	}
	b, err := json.Marshal(line)
	if err == nil {
		err = appendLine(paths.MainAgentActs(), b)
	}
	if err != nil {
		log.Printf("server: couldn't log that %s did %s: %v", from.ID, ask.Name, err)
	}
}
