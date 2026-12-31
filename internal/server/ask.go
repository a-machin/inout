package server

// This file is InOut asking A something itself, for what no agent may decide:
// whether to install a plugin, say. The command that wants to know makes the
// ask call and waits. The answer only comes from a window. It guards against a
// mistake, or an agent that was talked into something. It isn't a wall: an
// agent with a shell runs as A, and can change A's files itself.

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
)

// askWait is how long a question waits for the user, and askAsideWait how long once
// they've gone to the session that asked, to read it first.
var askWait, askAsideWait = protocol.AskWait, protocol.AskAsideWait

// questionArgs is what the ask call is sent.
type questionArgs struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Yes   string `json:"yes"` // what y does: "install it"
	// Whole is Body with what it leaves out, which shows once A presses v.
	Whole string `json:"whole,omitempty"`
	// Page is the plugin's tab, "<plugin id>/<space id>", where A has said yes
	// already when the call comes from a program in it.
	Page string `json:"page,omitempty"`
	// now is how things stand as it's asked, put after Body. It may change
	// before the answer without that being to something else (see callOrAsk).
	now string
	// about is what a yes to it is to, for a call that checks that again as it
	// runs (see saidYesTo).
	about any
	// after is what Whole has below Body and now, for one with both.
	after string
	// stays is that it has no time limit.
	stays bool
	// in is the one window it's for, where the user did what it's about, nil
	// for every window.
	in *client
	// Own has a command the user typed themselves answered askOwn, with no
	// question: it's theirs already. Changes is the folders the command
	// changes, for one that is about another InOut (see usersOwn).
	Own     bool     `json:"own,omitempty"`
	Changes []string `json:"changes,omitempty"`
}

// What the ask call answers.
const (
	askYes    = "yes"
	askNo     = "no"
	askLate   = "late"   // nobody answered in askWait
	askNobody = "nobody" // there's no window to ask in, and it isn't in a tab
	askOwn    = "own"    // the user typed the command (questionArgs.Own)
)

// asked is a question waiting for A.
type asked struct {
	in     *client
	stays  bool // see questionArgs
	msg    protocol.Message
	at     time.Time
	answer chan string   // holds one
	aside  chan struct{} // closed once it's set aside
}

// askUser is the ask call from c's program: it's answered once A has, and the
// question goes if the program does first.
func (c *client) askUser(m protocol.Message) {
	c.answerLater(m, func() (any, error) {
		pid := peerPID(c.conn)
		answer, err := c.srv.ask(m, pid, c.ended)
		var a questionArgs
		if err == nil && json.Unmarshal(m.Args, &a) == nil {
			c.srv.noteRestart(pid, m.Caller, a, answer)
		}
		return answer, err
	})
}

// answerLater answers call m with what do gives, which can wait for the user.
func (c *client) answerLater(m protocol.Message, do func() (any, error)) {
	c.mu.Lock()
	c.watching = true // it only waits from here
	c.mu.Unlock()
	if !c.srv.begin() {
		c.conn.Close()
		return
	}
	go func() {
		defer c.srv.wg.Done()
		answer, err := do()
		reply := protocol.Message{Type: protocol.TypeReply, ID: m.ID}
		if err != nil {
			reply.Error = err.Error()
		} else {
			reply.Data, _ = json.Marshal(answer)
		}
		c.conn.SetWriteDeadline(time.Now().Add(time.Second))
		if err := c.enc.Send(reply); errors.Is(err, protocol.ErrTooLong) {
			c.enc.Send(protocol.Message{Type: protocol.TypeReply, ID: m.ID, Error: "the answer to " + m.Op + " was too long to send"})
		}
		c.conn.Close()
	}()
}

// ask puts the question in m, from process pid, to A in every window, and waits
// for the answer or for gone.
func (s *Server) ask(m protocol.Message, pid int, gone <-chan struct{}) (string, error) {
	var a questionArgs
	if err := json.Unmarshal(m.Args, &a); err != nil {
		return "", err
	}
	if a.Title == "" || a.Yes == "" {
		return "", errors.New("ask needs a title and what yes does")
	}
	if of, ok := s.pluginProgram(pid); ok {
		return "", notForPlugin(of, m.Op)
	}
	if m.Caller == "" {
		if err := s.cantKnow(pid); err != nil {
			return "", err
		}
	}
	return s.put(a, m.Caller, pid, gone)
}

// put is ask for question a, claimed being the tab the call said it's from.
func (s *Server) put(a questionArgs, claimed string, pid int, gone <-chan struct{}) (string, error) {
	if s.answeredThere(pid, a.Page) {
		return askYes, nil
	}
	if a.Own && s.usersOwn(pid, claimed, a.Changes) {
		return askOwn, nil
	}
	by, from := "\n\nAsked by "+s.whoAsks(pid), s.tabOf(pid)
	switch {
	case a.in != nil:
		by, from = "", "" // the user asked, in that window
	case a.stays:
		by, from = "", claimed // it's about who's asking
	}
	q := &asked{in: a.in, stays: a.stays, at: time.Now(), answer: make(chan string, 1), aside: make(chan struct{}),
		msg: protocol.Message{Type: protocol.TypeAsk, ID: newID(), Open: true, Tab: s.goesTo(from), Name: a.Title,
			Text: a.Body + by, Choices: []protocol.Choice{{Key: "y", Label: a.Yes}, {Key: "n", Label: "don't"}}}}
	if a.Whole != "" {
		q.msg.Whole = a.Whole + by
	}
	s.askMu.Lock()
	shown := false
	for _, w := range s.windows() {
		if (a.in == nil || a.in == w) && w.showsAsks() {
			w.send(q.msg)
			shown = true
		}
	}
	if !shown {
		s.askMu.Unlock()
		if a.Own || s.tabOf(pid) != "" {
			// Its terminal may be one an agent types in.
			return "", errors.New("open InOut's window, as only the person using it can say yes to this, there")
		}
		return askNobody, nil
	}
	if s.asks == nil {
		s.asks = map[string]*asked{}
	}
	s.asks[q.msg.ID] = q
	s.askMu.Unlock()
	if a.in == nil {
		s.resendTabs() // its session needs the user
		s.tellDesktop(q.msg.Tab, "", "InOut asks: "+claude.OneLine(a.Title))
	}
	timer := time.NewTimer(askWait)
	defer timer.Stop()
	late, aside := timer.C, q.aside
	if a.stays {
		late, aside = nil, nil
	}
	answer := askNo
	var err error
	for waits := true; waits; {
		waits = false
		select {
		case answer = <-q.answer:
		case <-aside:
			timer.Reset(askAsideWait)
			aside, waits = nil, true
		case <-late:
			answer = askLate
		case <-gone:
		case <-s.done:
			err = errors.New("InOut stopped before you were asked, so nothing was agreed: run it again")
		}
	}
	if s.askDone(q.msg.ID) == nil && answer == askLate {
		answer = <-q.answer // it came just as the time ran out
	}
	return answer, err
}

// goesTo is the tab a window goes to for what runs in tab id: its owner, for a
// plugin's page over it or a panel. It's "" when there's none to go to.
func (s *Server) goesTo(id string) string {
	r, ok := s.tabs.listedRecord(id)
	switch {
	case !ok, r.SpaceTab(): // a plugin's own page is no session
		return ""
	case r.PanelOf != "":
		return r.PanelOf
	case r.FloatOf != "" && r.Space != "":
		return r.FloatOf
	}
	return id
}

// asksByTab is the questions waiting for the user, as what the row of the
// session that asked each has.
func (s *Server) asksByTab() map[string][]protocol.Attention {
	out := map[string][]protocol.Attention{}
	s.askMu.Lock()
	asks := s.asksSorted()
	s.askMu.Unlock()
	for _, q := range asks {
		if q.msg.Tab != "" {
			out[q.msg.Tab] = append(out[q.msg.Tab], protocol.Attention{Source: protocol.AttentionAsks, Text: "InOut asks: " + claude.OneLine(q.msg.Name), Mark: "?", At: q.at.Unix()})
		}
	}
	return out
}

// asksSorted is a copy of each question waiting, oldest first. s.askMu must be held.
func (s *Server) asksSorted() []asked {
	var out []asked
	for _, q := range s.asks {
		out = append(out, *q)
	}
	slices.SortFunc(out, func(a, b asked) int { return a.at.Compare(b.at) })
	return out
}

// askDone takes question id away in every window, and is it, nil when it had
// gone already.
func (s *Server) askDone(id string) *asked {
	s.askMu.Lock()
	q := s.asks[id]
	if q == nil {
		s.askMu.Unlock()
		return nil
	}
	delete(s.asks, id)
	for _, w := range s.windows() {
		if w.showsAsks() {
			w.send(protocol.Message{Type: protocol.TypeAsk, ID: id})
		}
	}
	s.askMu.Unlock()
	s.resendTabs()
	return q
}

// askAside has question id wait while the user reads the session that asked: in
// every window, as they may answer in any.
func (s *Server) askAside(id string) {
	s.askMu.Lock()
	defer s.askMu.Unlock()
	q := s.asks[id]
	if q == nil || q.msg.Choice == protocol.AskAside {
		return
	}
	q.msg.Choice = protocol.AskAside
	close(q.aside)
	for _, w := range s.windows() {
		if w.showsAsks() {
			w.send(q.msg)
		}
	}
}

// askAnswer is A's answer in window c. Anything but y is no.
func (c *client) askAnswer(m protocol.Message) {
	if m.Choice == protocol.AskAside {
		c.srv.askAside(m.ID)
		return
	}
	q := c.srv.askDone(m.ID)
	if q == nil {
		return
	}
	if m.Choice == "y" {
		q.answer <- askYes
		return
	}
	q.answer <- askNo
}

// showsAsks is whether c is a window that can show a question.
func (c *client) showsAsks() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.greeted && c.takesAsks
}

// sendAsksTo sends window c, which has just opened, what is waiting for A.
func (s *Server) sendAsksTo(c *client) {
	if !c.showsAsks() {
		return
	}
	s.askMu.Lock() // to the end, so none is sent after it's answered
	defer s.askMu.Unlock()
	for _, q := range s.asksSorted() {
		if q.in == nil {
			c.send(q.msg)
		}
	}
}

// asksWaiting reports whether a question is waiting for A. One with no time
// limit doesn't count, as it would hold up an update for days: the next server
// asks it again.
func (s *Server) asksWaiting() bool {
	s.askMu.Lock()
	defer s.askMu.Unlock()
	for _, q := range s.asks {
		if !q.stays {
			return true
		}
	}
	return false
}

// tabOf is the tab process pid runs in, "" for none: the one whose program is
// the first among pid and what started it, or whose terminal session pid is in
// when what started it has gone, or whose command that terminal session was
// (see tabRuns), or the one the user said it's in (see apart).
func (s *Server) tabOf(pid int) string {
	if in := s.tabHolds(pid); in != "" {
		return in
	}
	if in := s.runs.tab(proc.Session(pid)); in != "" && s.tabs.Get(in) != nil {
		return in
	}
	return ""
}

// tabHolds is tabOf without what is only known from tabRuns.
func (s *Server) tabHolds(pid int) string {
	program := s.tabPrograms()
	for p := pid; p > 1; p = proc.Parent(p) {
		if tab, ok := program[p]; ok {
			return tab
		}
		if apartFrom(p) {
			break
		}
		if tab := s.tabs.apart.tab(p); tab != "" {
			return tab
		}
	}
	if first := proc.Session(pid); first > 1 {
		return cmp.Or(program[first], s.tabs.apart.tab(first))
	}
	return ""
}

// tabPrograms is the tab each program that a tab started is in.
func (s *Server) tabPrograms() map[int]string {
	program := map[int]string{}
	for _, tab := range s.tabs.List() {
		if tab.Term != nil {
			program[tab.Term.ProgramPID()] = tab.Record.ID
		}
	}
	return program
}

// answeredThere is whether pid runs in the plugin's tab page, where A has just
// pressed the key for it. No agent types there (see mayTouch).
func (s *Server) answeredThere(pid int, page string) bool {
	if page == "" {
		return false
	}
	r, ok := s.tabs.listedRecord(s.tabOf(pid))
	return ok && r.SpaceTab() && r.Space == page
}

// whoAsks names what process pid runs in, for A. It goes by the process, not
// by what the call says of itself.
func (s *Server) whoAsks(pid int) string {
	id := s.tabOf(pid)
	r, ok := s.tabs.listedRecord(id)
	if !ok {
		if s.leftBy(pid) {
			return "a program left running by a tab that has closed"
		}
		return "a program outside InOut's tabs"
	}
	return tabTitle(r) + s.andNumber(id)
}

// usersOwn is whether the command process pid runs is the user's own doing: one
// they typed in a shell they opened, or outside InOut. A session's isn't, nor
// one in a shell a session opened or last pressed enter in. claimed is the tab
// it says it's in, for a program that has left the tab it was started in. One
// that changes none of this InOut's folders is a test's or a throwaway
// InOut's, which is nobody's to ask about here.
func (s *Server) usersOwn(pid int, claimed string, changes []string) bool {
	if len(changes) > 0 && !slices.ContainsFunc(changes, inOutsOwn) {
		return true
	}
	if s.notOutside(pid) != nil || hasGone(pid) {
		return false
	}
	in := s.tabOf(pid)
	if in == "" {
		if heldTab(pid) != "" {
			return false // in a tab that's opening, closing or coming back, so nothing says whose
		}
		if s.leftBy(pid) {
			return false // of a closed tab, where a session may have typed since it was opened
		}
	}
	id := cmp.Or(in, claimed)
	if id == "" {
		return true
	}
	return s.usersShell(id, pid)
}

// usersShell is whether tab id is a shell the user opened, with no agent in it
// that runs process pid.
func (s *Server) usersShell(id string, pid int) bool {
	tab := s.tabs.Get(id)
	if tab == nil {
		return false // it has closed, or isn't back yet after a restart
	}
	r := tab.Record
	return (r.Kind == "shell" || r.Kind == "command") && !r.PluginsOwn() && r.OpenedBy == nil && r.Server == "" && !r.Sent && !otherAgent(tab) && !underAnAgent(pid, tab)
}

// runners are what a script is often run with, so they say nothing of what it is.
var runners = []string{"sh", "bash", "node", "bun", "deno", "npx", "bunx", "python", "python3", "uv", "uvx", "ruby", "env"}

// underAnAgent is whether an agent InOut knows of runs process pid in tab, for
// one that hasn't said what it's doing. One whose parent has ended may be an
// agent's as well, as nothing says what started it.
func underAnAgent(pid int, tab *Tab) bool {
	if tab.Term == nil {
		return false
	}
	lib := agent.Open(paths.Agents())
	list, _ := lib.Agents()
	var programs []string
	for _, a := range list {
		if d, _, err := lib.Get(a.ID); err == nil && !slices.Contains(shells, d.Program()) && !slices.Contains(runners, d.Program()) {
			programs = append(programs, d.Program())
		}
	}
	top, there := tab.Term.ProgramPID(), proc.Session(pid)
	for ; pid > 1; pid = proc.Parent(pid) {
		args := proc.Args(pid)
		if len(args) > 1 && slices.Contains(runners, filepath.Base(args[0])) {
			args = args[1:] // "node /usr/bin/codex"
		}
		if len(args) > 0 && slices.Contains(programs, filepath.Base(args[0])) {
			return true
		}
		if pid == top {
			return false
		}
	}
	// Not from the tab's program by its parents: in its terminal all the same,
	// or in another, as in tmux, which the user has said is in this tab.
	return there > 0 && there == proc.Session(top)
}

// inOutsOwn is whether dir is a folder this InOut keeps its files or its
// program in, by whatever name.
func inOutsOwn(dir string) bool {
	home, _ := os.UserHomeDir()
	exe, _ := os.Executable()
	at, err := os.Stat(dir)
	for _, own := range []string{paths.ConfigDir(), paths.StateDir(), filepath.Join(home, ".local", "bin"), filepath.Dir(exe)} {
		if there, wrong := os.Stat(own); err == nil && wrong == nil && os.SameFile(at, there) || filepath.Clean(dir) == filepath.Clean(own) {
			return true
		}
	}
	return false
}
