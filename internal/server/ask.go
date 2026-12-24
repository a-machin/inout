package server

// This file is InOut asking A something itself, for what no agent may decide:
// whether to install a plugin, say. The command that wants to know makes the
// ask call and waits. The answer only comes from a window. It guards against a
// mistake, or an agent that was talked into something. It isn't a wall: an
// agent with a shell runs as A, and can change A's files itself.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/protocol"
)

// askWait is how long a question waits for A.
var askWait = 10 * time.Minute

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
}

// What the ask call answers.
const (
	askYes    = "yes"
	askNo     = "no"
	askLate   = "late"   // nobody answered in askWait
	askNobody = "nobody" // there's no window to ask in, and it isn't in a tab
)

// asked is a question waiting for A.
type asked struct {
	msg    protocol.Message
	answer chan string // holds one
}

// askUser is the ask call from c's program: it's answered once A has, and the
// question goes if the program does first.
func (c *client) askUser(m protocol.Message) {
	c.answerLater(m, func() (any, error) { return c.srv.ask(m, proc.Peer(c.conn), c.ended) })
}

// answerLater answers call m with what do gives, which can wait for the user.
func (c *client) answerLater(m protocol.Message, do func() (any, error)) {
	c.mu.Lock()
	c.watching = true // it only waits from here
	c.mu.Unlock()
	go func() {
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
	if s.answeredThere(pid, a.Page) {
		return askYes, nil
	}
	by := "\n\nAsked by " + s.whoAsks(pid)
	q := &asked{answer: make(chan string, 1), msg: protocol.Message{Type: protocol.TypeAsk, ID: newID(), Open: true, Name: a.Title,
		Text: a.Body + by, Choices: []protocol.Choice{{Key: "y", Label: a.Yes}, {Key: "n", Label: "don't"}}}}
	if a.Whole != "" {
		q.msg.Whole = a.Whole + by
	}
	s.askMu.Lock()
	shown := false
	for _, w := range s.windows() {
		if w.showsAsks() {
			w.send(q.msg)
			shown = true
		}
	}
	if !shown {
		s.askMu.Unlock()
		if s.tabOf(pid) != "" {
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
	s.tellDesktop("", "InOut asks: "+claude.OneLine(a.Title))
	late := time.NewTimer(askWait)
	defer late.Stop()
	answer := askNo
	var err error
	select {
	case answer = <-q.answer:
	case <-late.C:
		answer = askLate
	case <-gone:
	case <-s.done:
		err = errors.New("InOut stopped before you were asked, so nothing was agreed: run it again")
	}
	s.askDone(q.msg.ID)
	return answer, err
}

// askDone takes question id away in every window, and is it, nil when it had
// gone already.
func (s *Server) askDone(id string) *asked {
	s.askMu.Lock()
	defer s.askMu.Unlock()
	q := s.asks[id]
	if q == nil {
		return nil
	}
	delete(s.asks, id)
	for _, w := range s.windows() {
		if w.showsAsks() {
			w.send(protocol.Message{Type: protocol.TypeAsk, ID: id})
		}
	}
	return q
}

// askAnswer is A's answer in window c. Anything but y is no.
func (c *client) askAnswer(m protocol.Message) {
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
	s.askMu.Lock()
	defer s.askMu.Unlock()
	for _, q := range s.asks {
		c.send(q.msg)
	}
}

// asksWaiting reports whether a question is waiting for A.
func (s *Server) asksWaiting() bool {
	s.askMu.Lock()
	defer s.askMu.Unlock()
	return len(s.asks) > 0
}

// tabOf is the tab process pid runs in, "" for none: the one whose program is
// the first among pid and what started it.
func (s *Server) tabOf(pid int) string {
	program := map[int]string{}
	for _, tab := range s.tabs.List() {
		if tab.Term != nil {
			program[tab.Term.ProgramPID()] = tab.Record.ID
		}
	}
	for ; pid > 1 && pid != os.Getpid(); pid = proc.Parent(pid) {
		if tab, ok := program[pid]; ok {
			return tab
		}
	}
	return ""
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
		return "a program outside InOut's tabs"
	}
	return fmt.Sprintf("%s, tab %s", claude.OneLine(r.Name), s.numberOf(id))
}
