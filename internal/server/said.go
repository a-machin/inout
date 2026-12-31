package server

// This file is what an agent other than Claude says it's doing: the signal it
// prints (internal/progstatus) and inout report. Claude says so through its
// hooks (claude.go), and only one thing is taken from what it prints: that a box
// is up which only the user can answer, and that it's gone (see boxLocked).

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/progstatus"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// caughtUp is how long an agent is given to say it has taken what was sent to
// it: until then the state it last gave may be from before.
const caughtUp = 2 * time.Second

// sameNews is how soon the same news of a tab isn't told again, so an agent
// that goes back and forth can't fill the screen with notifications.
const sameNews = 5 * time.Second

// saidLength is the most characters kept of what an agent says.
const saidLength = 200

// doing is what r's agent is doing, whichever agent it is, nil when it has
// none or hasn't said. For any but Claude it has only a state, what goes with
// that and what inout look put there: no conversation and no process.
func doing(r store.TabRecord) *claude.Session {
	if r.Kind == "claude" || r.Said == nil {
		return r.Claude
	}
	var c claude.Session
	if r.Claude != nil {
		c = *r.Claude // a look's
	}
	c.State, c.Since, c.NeedsYou, c.Stopped = r.Said.State, r.Said.Since, r.Said.Ask, r.Said.Why
	c.Background = r.Said.Background
	return &c
}

// settled reports whether an agent that said said has nothing under way.
func settled(said *store.Said) bool {
	return said != nil && said.State != claude.Working && said.State != claude.NeedsYou && said.Background == 0
}

// otherAgent reports whether an agent other than Claude is in tab: one it was
// opened for, or one running in its shell that says, or has said, what it's doing. A shell
// that is at its prompt again is only a shell.
func otherAgent(tab *Tab) bool {
	r := tab.Record
	switch {
	case r.Kind == agentKind:
		return true
	case r.Kind == "claude" || r.Said == nil && !tab.Reported:
		return false
	}
	return !shellAtPrompt(r, tab.Term)
}

// shellAtPrompt reports whether r's program is a shell that has its terminal.
func shellAtPrompt(r store.TabRecord, tm *term.Term) bool {
	return tm != nil && hasShell(r.Argv) && proc.HasTerminal(tm.ProgramPID())
}

// claudesTab reports whether r's own program is a Claude.
func claudesTab(r store.TabRecord) bool { return r.Kind == "claude" || startedAsClaude(r.Argv) }

// agentName is what to call r's agent.
func agentName(r store.TabRecord) string {
	if d := agentIn(r); !d.IsZero() {
		return d.Name()
	}
	if r.Said != nil && r.Kind != "claude" {
		return cmp.Or(r.Said.Name, "The program there")
	}
	return "Claude"
}

// stoppedWhy is why r's agent stopped, in a few words.
func stoppedWhy(r store.TabRecord) string {
	if c := doing(r); c != nil && c.Stopped != "" {
		return c.Stopped
	}
	return "error"
}

// enterHeld is why Enter mustn't be pressed for a session in tab, which has
// another agent than Claude in it, nil when it may. It could answer a question
// there, so the agent has to have said that it's at its prompt. Call readSignal
// first: this goes by what tab has.
func enterHeld(tab *Tab) error {
	r, name := tab.Record, agentName(tab.Record)
	if r.Kind != agentKind && r.Said == nil {
		name = "the program there"
	}
	switch said := r.Said; {
	case said == nil:
		return errors.New("InOut can't see what " + name + " is doing")
	case said.State == claude.NeedsYou:
		return errors.New(name + " is asking something")
	case !settled(said):
		return errors.New(name + " is working")
	case said.Replayed:
		return errors.New(name + " hasn't said what it's doing since InOut restarted")
	case r.Draft:
		return errors.New("something was typed there and not sent")
	case tab.Term == nil || !tab.Term.Modes().BracketedPaste:
		return errors.New(name + " hasn't turned on pasting")
	case said.Report && !tab.Entered.IsZero() && !said.At.After(tab.Entered):
		return errors.New(name + " hasn't said what it's doing since it was last sent something")
	case !said.Report && time.Since(tab.Entered) < caughtUp && !tab.Started.After(tab.Entered):
		return errors.New(name + " was sent something a moment ago and hasn't said it has started")
	}
	return nil
}

// takesWake reports whether a forum post may be typed into tab and sent now:
// its Claude's turn is over and it has the terminal, or another agent's Enter
// isn't held.
func takesWake(tab *Tab) bool {
	if tab.Record.Kind == agentKind {
		return enterHeld(tab) == nil
	}
	c := tab.Record.Claude
	return c != nil && c.TurnOver() && claudeAtPrompt(tab)
}

// newRun gives r's agent, just started, an id of its own, and forgets what a
// shell before it ran.
func newRun(r *store.TabRecord) {
	r.Run, r.Ran, r.ToRead = "", nil, false
	if r.Kind == agentKind {
		r.Run = newID()
	}
}

// report is what inout report last said in a tab.
type report struct {
	state   claude.State // "" is idle
	message string
	at      time.Time
}

// saidLocked is what e's agent says it's doing: with the signal, or with inout
// report when that says nothing. ts.mu must be held.
func (e *entry) saidLocked(now time.Time) *store.Said {
	was := e.tab.Record.Said
	var said store.Said
	st := e.signal.Status
	switch {
	case e.tab.Record.Kind == "claude":
		return nil
	case st.State != progstatus.Unknown:
		from := st.From
		said = store.Said{State: signalStates[st.State], Name: shownText(from.App), Replayed: from.Replayed}
		if said.Background = st.Working; said.Background > 0 && settledStates[st.State] {
			said.State = claude.Working
		}
		text := cmp.Or(shownText(from.Msg), shownText(from.Title))
		switch st.State {
		case progstatus.Blocked:
			if from.Kind == progstatus.Permission || strings.HasPrefix(text, "approve ") {
				text = claude.AskShown(text) // it can have the whole command in it
			}
			text = record.Redact(text)
			said.Ask = cmp.Or(text, wants[from.Kind])
		case progstatus.Error:
			said.Why = cmp.Or(record.Redact(text), "error")
		}
	case e.report != nil:
		said = store.Said{State: e.report.state, Report: true}
		switch said.State {
		case claude.NeedsYou:
			said.Ask = record.Redact(e.report.message)
		case claude.Error:
			said.Why = cmp.Or(record.Redact(e.report.message), "error")
		}
	default:
		return nil
	}
	said.At = now
	if said.Report {
		said.At = e.report.at
	}
	switch {
	case said.Report && ended(&said):
		said.Since = said.At // each time it says so it's another turn
	case was != nil && was.State == said.State:
		said.Since = was.Since
	case !said.Replayed:
		said.Since = now
	}
	return &said
}

// signalStates is each state of the signal as InOut has it.
var signalStates = map[progstatus.State]claude.State{
	progstatus.Idle: "", progstatus.Working: claude.Working, progstatus.Blocked: claude.NeedsYou,
	progstatus.Done: claude.Done, progstatus.Error: claude.Error,
}

// settledStates is those of the signal that work in the background shows over.
var settledStates = map[progstatus.State]bool{progstatus.Idle: true, progstatus.Done: true}

// wants is what a blocked agent that gave no message wants.
var wants = map[progstatus.Kind]string{
	progstatus.Permission: "wants your approval",
	progstatus.Question:   "has a question",
	progstatus.Auth:       "needs signing in",
}

// shownText is text from an agent, safe to show and on one line.
func shownText(text string) string {
	text = claude.OneLine(progstatus.Shown(text))
	if r := []rune(text); len(r) > saidLength {
		return string(r[:saidLength-1]) + "…"
	}
	return text
}

// readSignal takes what tab id's program has printed that it's doing. It's
// called as output comes, and just before anything is typed there on the
// strength of it.
func (ts *Tabs) readSignal(id string) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil || e.tab.Term == nil {
		ts.mu.Unlock()
		return
	}
	tm := e.tab.Term
	ts.mu.Unlock()
	ends := tm.TurnEnds() // first, so an end is never without its state
	s := tm.Signal()
	ts.mu.Lock()
	quiet := len(ends) == 0 && (e.tab.Term != tm || s.Seq <= e.signal.Seq)
	rec := e.tab.Record
	ts.mu.Unlock()
	if quiet {
		return // as nearly always: every print comes here, and say copies the record
	}
	// The shell's prompt takes down what a Claude that's suspended said, and its
	// box is there again when it's back.
	suspended := s.Status.State == progstatus.Unknown && rec.Claude != nil && shellAtPrompt(rec, tm)
	var box *boxNews
	defer func() { ts.tellBox(id, box) }()
	ts.say(id, func(e *entry) []claudeNews {
		if e.tab.Term != tm {
			return nil
		}
		was := e.tab.Record.Said
		if s.Seq > e.signal.Seq { // else another reader got a later one first
			e.signal = s
			e.sayLocked()
			if !suspended {
				box = e.boxLocked(time.Now())
			}
		}
		now := e.tab.Record.Said
		if len(ends) > 0 {
			e.tab.Started, e.tab.Ended = time.Now(), ends[len(ends)-1]
			if now != nil && ended(now) && !now.Report {
				again := *now // the one there may have been given out
				again.Since = e.tab.Started
				now, e.tab.Record.Said = &again, &again
			}
		}
		var news []claudeNews
		if was != nil && was.State == claude.Working && was.Background > 0 && now != nil && now.State == claude.Done && !now.Replayed {
			news = append(news, newsDone) // its turn had ended before the work it left running
		}
		for _, end := range ends {
			switch end {
			case progstatus.Finished:
				if now == nil || now.Background == 0 {
					news = append(news, newsDone)
				}
			case progstatus.Failed:
				news = append(news, newsFailed)
			}
		}
		if now != nil && !now.Replayed && !now.Report && now.State == claude.NeedsYou && (was == nil || was.State != claude.NeedsYou) {
			news = append(news, newsNeedsYou)
		}
		return news
	})
}

// claudeApp is what Claude calls itself in what it prints.
const claudeApp = "claude-code"

// boxNews is a Claude's box having gone up or away: the tab's record then, and
// whether the user is told.
type boxNews struct {
	after store.TabRecord
	was   claude.State
	news  bool
}

// boxLocked takes from what e's Claude prints whether a box of its is up. It's
// nil when that changes nothing. A Claude whose hooks haven't come is left to
// what's read off its screen. One that has taken down all it said, or reset its
// terminal, has no box up. What's read again after a restart, or once a lost
// connection is back, counts too but is no news. ts.mu must be held.
func (e *entry) boxLocked(now time.Time) *boxNews {
	c, st := e.tab.Record.Claude, e.signal.Status
	if c == nil || c.PID == 0 || st.From.App != claudeApp && st.State != progstatus.Unknown {
		return nil
	}
	b := boxNews{was: c.State}
	next := *c
	if st.State == progstatus.Blocked {
		msg := shownText(st.From.Msg)
		asks := cmp.Or(asksWhat(msg), wants[st.From.Kind], "Claude is waiting")
		if st.From.Kind == progstatus.Permission || strings.HasPrefix(msg, claude.LeaveToUse) {
			asks = c.AsksLeave(st.From.Msg) // the message has the whole command
		}
		up := false
		if next, up = c.BoxUp(string(st.From.Kind)+":"+claude.CommandKey(st.From.Msg), asks, now); !up {
			return nil
		}
		b.news = !st.From.Replayed
	} else if next = c.BoxGone(now); next.State == c.State {
		return nil
	}
	if next.State == claude.Error {
		b.was = claude.Error // it's been told that it stopped
	}
	e.tab.Record.Claude = &next
	b.after = cloneRecord(e.tab.Record)
	return &b
}

// asksWhat is what a box asks, without the word Claude puts before it.
func asksWhat(msg string) string {
	for _, word := range []string{"answer: ", "choose: ", "confirm: "} {
		if rest, ok := strings.CutPrefix(msg, word); ok {
			return rest
		}
	}
	return msg
}

// tellBox tells whoever follows tab id's Claude of b, as its hooks do.
func (ts *Tabs) tellBox(id string, b *boxNews) {
	if b == nil {
		return
	}
	ts.events.push(Event{EventChanged, id})
	ts.markDirty()
	ts.tellHook(id, claude.Event{}, b.after, b.was)
	if b.news {
		ts.tell(id, newsNeedsYou, b.after)
	}
}

// sayLocked works out e's Said again. ts.mu must be held.
func (e *entry) sayLocked() {
	said := e.saidLocked(time.Now())
	e.tab.Record.Said = said
	if said == nil {
		return
	}
	e.tab.Reported = e.tab.Record.Kind != agentKind
	if !said.Replayed && !settled(said) {
		e.tab.Started = said.At
	}
	if main := e.signal.Status.Main; main == progstatus.Working || main == progstatus.Blocked { // not only work it left in the background
		e.tab.Ended = progstatus.NotEnded
	}
}

// newsKey is one piece of news of a tab: ask is what it asks, if it does.
type newsKey struct {
	news claudeNews
	ask  string
}

// say has change change what tab id's agent said, giving what is news in that,
// and tells whoever follows it. Nothing is news in a Claude's tab.
func (ts *Tabs) say(id string, change func(e *entry) []claudeNews) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil {
		ts.mu.Unlock()
		return
	}
	was := e.tab.Record.Said
	news := change(e)
	after := cloneRecord(e.tab.Record)
	if after.Kind == "claude" {
		news = nil
	}
	now := time.Now()
	news = slices.DeleteFunc(news, func(n claudeNews) bool {
		key := newsKey{news: n}
		if n == newsNeedsYou && after.Said != nil {
			key.ask = after.Said.Ask
		}
		if now.Sub(e.saidNews[key]) < sameNews {
			return true
		}
		if e.saidNews == nil {
			e.saidNews = map[newsKey]time.Time{}
		}
		e.saidNews[key] = now
		return false
	})
	moved := ts.onSay
	ts.mu.Unlock()
	if !sameSaid(was, after.Said) {
		ts.events.push(Event{EventChanged, id})
	}
	if was != after.Said && moved != nil {
		moved(id, after, was)
	}
	for _, n := range news {
		ts.tell(id, n, after)
	}
}

// sameSaid reports whether a and b show the same.
func sameSaid(a, b *store.Said) bool {
	if a == nil || b == nil {
		return a == b
	}
	x, y := *a, *b
	x.At, y.At = time.Time{}, time.Time{}
	return x == y
}

// onSaid has f told each time an agent other than Claude has said something,
// or what it said is dropped, with the tab's record after and what was said
// before.
func (ts *Tabs) onSaid(f func(tab string, rec store.TabRecord, was *store.Said)) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.onSay = f
}

// saidMoved follows an agent other than Claude: its main agent is told when it
// fails, and once it stops it's given what waited for that.
func (s *Server) saidMoved(tab string, rec store.TabRecord, was *store.Said) {
	said := rec.Said
	if said == nil || said.Replayed {
		return
	}
	s.finishSaid(tab, rec)
	// What was typed there got there if it's working, or has finished since.
	if got := said.Since; settled(said) {
		go s.typedGiven(tab, got)
	} else {
		go s.typedGiven(tab, time.Now())
	}
	changed := was == nil || was.State != said.State || was.Replayed
	if changed && said.State == claude.Error && rec.InBar() && rec.ProjectID != "" && rec.Key != "" && rec.Key != "main" {
		go s.sayStopped(rec)
	}
	if changed && said.State == claude.Working && s.wakeFactsOf(tab).Entered {
		s.drafting(tab, false) // the enter that may have sent what was typed did
	}
	if !settled(said) {
		s.setWakeFact(tab, func(f *wakeFacts) { f.Starting = false })
	} else if changed || !was.Since.Equal(said.Since) || was.Background > 0 {
		go s.stopped(tab)
	}
}

// checkSaid drops what a program said in tab id's shell once it has gone and
// the shell has the terminal again. What it had done or failed is kept.
func (ts *Tabs) checkSaid(id string) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil || e.tab.Term == nil || e.tab.Record.Said == nil && e.report == nil && e.signal.Seq == 0 && !e.tab.Reported {
		ts.mu.Unlock()
		return
	}
	r, tm, rep := e.tab.Record, e.tab.Term, e.report
	ts.mu.Unlock()
	seq := tm.Signal().Seq // before the kernel is asked, so one that starts since isn't dropped
	if r.Kind == "claude" || !shellAtPrompt(r, tm) {
		return
	}
	if r.Said != nil && !ended(r.Said) {
		tm.SignalExit(seq)
	}
	if rep != nil && rep.state != claude.Done && rep.state != claude.Error {
		ts.say(id, func(e *entry) []claudeNews {
			if e.report == rep {
				e.report = nil
				e.sayLocked()
			}
			return nil
		})
	}
	ts.readSignal(id)
	ts.mu.Lock()
	if e := ts.tabs[id]; e != nil && e.signal.Seq <= seq+1 { // nothing has started since
		e.tab.Reported = false
	}
	ts.mu.Unlock()
}

// notFinished is why InOut can't be sure that the last turn of the agent in tab,
// which is over, ended by itself: the user may have stopped it. The signal has
// a cancelled turn go idle and a finished one say it's done first.
func notFinished(tab *Tab) error {
	said := tab.Record.Said
	switch {
	case said == nil:
		return errors.New("InOut can't see what " + agentName(tab.Record) + " is doing")
	case said.State == claude.Error || !said.Report && tab.Ended == progstatus.Failed:
		return errors.New("its turn failed")
	case said.Report && said.State == claude.Done || !said.Report && tab.Ended == progstatus.Finished:
		return nil
	}
	return errors.New("its turn may have been stopped part way")
}

// ended reports whether said is how a turn ended, which outlasts its program.
func ended(said *store.Said) bool { return said.State == claude.Done || said.State == claude.Error }

// sent notes whether what is entered in tab id is a session's, or A's own.
func (ts *Tabs) sent(id string, bySession bool) {
	ts.mu.Lock()
	e := ts.tabs[id]
	changed := e != nil && (e.tab.Record.Sent != bySession || !bySession && e.tab.Record.SentBy != "")
	if changed {
		e.tab.Record.Sent = bySession
		if !bySession {
			e.tab.Record.SentBy = ""
		}
	}
	ts.mu.Unlock()
	if changed {
		ts.markDirty()
	}
}

// sentBy notes whose doing the line about to be typed into tab id is.
func (ts *Tabs) sentBy(id, by string) {
	ts.update(id, func(r *store.TabRecord) bool {
		was := r.SentBy
		r.SentBy = by
		return was != by
	})
}

// entered notes Enter being pressed in tab id. At a shell's prompt it's a new
// command, so how the last one ended has been seen.
func (ts *Tabs) entered(id string) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil {
		ts.mu.Unlock()
		return
	}
	e.tab.Entered = time.Now()
	e.tab.Record.OutputAt = time.Now().Unix() // use, whoever typed it
	r, tm := e.tab.Record, e.tab.Term
	ts.mu.Unlock()
	if r.Kind != "claude" && r.Said != nil && shellAtPrompt(r, tm) {
		ts.forgetSaid(id)
	}
}

// forgetSaid drops everything said in tab id.
func (ts *Tabs) forgetSaid(id string) {
	tab := ts.Get(id)
	if tab == nil || tab.Term == nil {
		return
	}
	tab.Term.SignalForget()
	sig := tab.Term.Signal()
	ts.say(id, func(e *entry) []claudeNews {
		e.report, e.tab.Reported = nil, false
		if e.tab.Term == tab.Term && sig.Seq > e.signal.Seq {
			e.signal = sig
		}
		e.sayLocked()
		return nil
	})
}

// claudeWent is for a tab whose Claude has ended: what that printed was taken
// only for its boxes, and mustn't show now. Programs in the shell left there may report.
func (ts *Tabs) claudeWent(id string) {
	tab := ts.Get(id)
	if tab == nil || tab.Term == nil || claudesTab(tab.Record) {
		return
	}
	ts.forgetSaid(id)
}

// reportArgs is what inout report sends.
type reportArgs struct {
	State   string `json:"state"`
	Message string `json:"message"`
	Session string `json:"session"`
}

// reportStates is what inout report takes.
var reportStates = map[string]claude.State{
	"working": claude.Working, "needs_you": claude.NeedsYou, "done": claude.Done,
	"error": claude.Error, "paused": claude.Paused, "idle": "",
}

// What inout report answers.
const (
	reported       = "reported"
	sessionNotKept = "reported, but the session id wasn't kept: InOut didn't start an agent in this tab"
)

// registerReport adds the op inout report uses. That the caller is the tab the
// report was run in is notItsTab's to check.
func (s *Server) registerReport() {
	s.calls["report"] = func(caller string, raw json.RawMessage) (any, error) {
		var a reportArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if caller == "" {
			return nil, errors.New("a report has to come from an InOut tab")
		}
		return s.tabs.Report(caller, a)
	}
}

// Report takes what inout report said in tab id.
func (ts *Tabs) Report(id string, a reportArgs) (string, error) {
	tab := ts.Get(id)
	if tab == nil {
		return "", errors.New("no such tab")
	}
	if a.State == "" && a.Session != "" && sessionID(a.Session) == nil && (claudesTab(tab.Record) || tab.Record.Kind != agentKind) {
		return "the session id wasn't kept: InOut didn't start an agent in this tab that needs one", nil // an agent's hook says it in any tab
	}
	if claudesTab(tab.Record) {
		return "", errors.New("this is a Claude's tab, and InOut already knows what Claude is doing")
	}
	state, ok := reportStates[a.State]
	if !ok && (a.State != "" || a.Session == "") {
		return "", errors.New("there's no state " + `"` + shownText(a.State) + `"`)
	}
	if a.Session != "" {
		if err := sessionID(a.Session); err != nil {
			return "", err
		}
	}
	if ok {
		ts.say(id, func(e *entry) []claudeNews {
			e.report = &report{state, shownText(a.Message), time.Now()}
			e.sayLocked()
			if said := e.tab.Record.Said; said == nil || !said.Report {
				return nil // the signal says it better
			}
			switch state {
			case claude.NeedsYou:
				return []claudeNews{newsNeedsYou}
			case claude.Done:
				return []claudeNews{newsDone}
			case claude.Error:
				return []claudeNews{newsFailed}
			}
			return nil
		})
	}
	if a.Session == "" {
		return reported, nil
	}
	if tab.Record.Kind != agentKind {
		return sessionNotKept, nil
	}
	ts.update(id, func(r *store.TabRecord) bool {
		changed := r.Kind == agentKind && r.AgentSession != a.Session
		if changed {
			r.AgentSession = a.Session
		}
		return changed
	})
	return reported, nil
}

// sessionID is what is wrong with id as a conversation's: it goes on a command
// line when the conversation is resumed, so it can't look like an option.
func sessionID(id string) error {
	if len(id) > saidLength || !utf8.ValidString(id) || strings.HasPrefix(id, "-") ||
		strings.ContainsFunc(id, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return errors.New("that isn't a session id: it can't start with a dash, have spaces in it or be over 200 characters")
	}
	return nil
}
