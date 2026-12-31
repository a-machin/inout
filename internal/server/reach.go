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
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/charmbracelet/x/ansi"
)

// Why nothing is typed into a tab, or why it isn't closed.
var (
	errHeldDraft  = errors.New("has something typed and not sent")
	errHeldAsking = errors.New("is waiting on an answer from the user")
	errNoPrompt   = errors.New("isn't at a prompt")
	// errNotKnownIdle is for a Claude that mayBeBusy, which InOut may soon find
	// at rest (findClaudes).
	errNotKnownIdle = errors.New("may be in a turn InOut didn't see start")
)

// sentHides is why text a session sends to tab can't be typed there as it is: it
// has something in it that the user can't see. It's never changed instead, as it can
// be a command or have a path in it. A shell and what runs in it take keys too.
func sentHides(tab *Tab, text string) error {
	first := unseen.First(text)
	shell := tab != nil && !runsClaude(tab) && !otherAgent(tab)
	if shell {
		first = unseen.First(noKeys(text))
		if bare := wordsInCode.ReplaceAllString(text, ""); bare != text {
			first = unseen.Where(text, bare)
		}
	}
	do := "send it without them"
	switch {
	case first == "":
		return nil
	case strings.HasPrefix(first, "a return"):
		first += " (enter presses Enter once it's typed)"
	case strings.HasPrefix(first, unusualSpace):
		do = plainSpaces
	case strings.HasPrefix(first, unusualBreak):
		do = plainBreaks
	case shell && strings.HasPrefix(first, "a terminal code"):
		do = "to press Escape, send that by itself and then the rest, or else send it without the code"
	}
	return fmt.Errorf("can't take that text, as it has characters in it that don't show and the user couldn't see them. The first is %s. So nothing was typed: %s", first, do)
}

// unusualSpace is how unseen.First starts for one, and plainSpaces what to do about it:
// taking it out would join two words.
const (
	unusualSpace = "an unusual space"
	plainSpaces  = "use plain spaces all through it"

	unusualBreak = "an unusual line break"
	plainBreaks  = "use plain line breaks all through it"
)

// wordsInCode is the start of a terminal code that can have words in it, such as a
// title, with something in it. The start alone is a key held with alt.
var wordsInCode = regexp.MustCompile(`\x1b[\]PX^_][\x00-\x0c\x0e-\x1a\x1c-\x1f\x7f]*[^[:cntrl:]]`)

// noKeys is text without its control characters but line breaks, which a shell or a
// program can be sent, so that what's hidden in the rest is looked for alone.
func noKeys(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}

// argvHides is why a command can't be run for a session or a plugin: it can't
// have something in it that the user can't see. Nor can it have a key or a terminal
// code, even a colour: it isn't typed anywhere, it can start an agent, which would read
// what's in one, and numbers for colours can spell words.
func argvHides(argv []string) error {
	for i, a := range argv {
		if first := unseen.First(a); first != "" {
			do := "take them out"
			switch {
			case strings.HasPrefix(first, unusualSpace):
				do = plainSpaces
			case strings.HasPrefix(first, unusualBreak):
				do = plainBreaks
			case strings.HasPrefix(first, "a terminal code"):
				do = `take it out, or for a colour write the escape out, as in printf '\033[32m'`
			}
			return fmt.Errorf("the command has characters in it that don't show, which the user couldn't see. The first is %s, in part %d of it: %s", first, i+1, do)
		}
	}
	return nil
}

// typeFor is sendFor without why Enter was left out.
func (s *Server) typeFor(caller, id, text string, enter bool) error {
	_, err := s.sendFor(caller, s.whoseDoing(caller, 0), id, text, enter)
	return err
}

// sendFor types text into tab id for the session in tab caller, then Enter
// with enter, when mayTouch and typingHeld let it. Both are asked on the tab's
// input goroutine, after every key typed there before it. noEnter is why
// Enter was asked for and left out, nil when it wasn't (see enterHeld). by is whose
// doing it is, as whoseDoing has it.
func (s *Server) sendFor(caller, by, id, text string, enter bool) (noEnter, err error) {
	if _, err := s.touch("send-tab", caller, id); err != nil {
		return nil, err
	}
	if !s.up(id) {
		return nil, s.whyAsleep(id)
	}
	if err := sentHides(s.tabs.Get(id), text); err != nil {
		return nil, fmt.Errorf("%s %w", s.calledTab(id), err)
	}
	if err := pasteTakesKeys(s.tabs.Get(id), text); err != nil {
		return nil, fmt.Errorf("%s %w", s.calledTab(id), err)
	}
	return s.queueText(id, by, text, enter, func(tab *Tab) error {
		if _, err := s.touch("send-tab", caller, id); err != nil {
			return err
		}
		if !s.up(id) {
			return errAsleep // it began to go to sleep meanwhile
		}
		from, _ := s.callerRecord("send-tab", caller)
		if err := sentHides(tab, text); err != nil { // a Claude may have started in it
			return fmt.Errorf("%s %w", s.calledTab(id), err)
		}
		opened := openedBy(from, tab.Record)
		why := typingHeld(tab, opened)
		if _, unread := s.tabs.commandToRead(id); unread && opened && why == nil {
			why = errToRead
		}
		if why == nil && opened {
			why = answerHeld(tab)
		}
		if why == nil {
			why = untypable(tab, text) // which refuses keys in it
		}
		if why != nil {
			return fmt.Errorf("%s %w, so nothing was typed", s.calledTab(id), why)
		}
		if err := pasteTakesKeys(tab, text); err != nil { // its program may have turned that on since
			return fmt.Errorf("%s %w", s.calledTab(id), err)
		}
		switch {
		case !opened:
			s.tabs.userIn(id, true) // what runs next isn't by the session that opened it
		case (enter || runsALine(text)) && tab.Record.UserIn && !usersDraft(tab) && !bringsBack(text) && shellAtPrompt(tab.Record, tab.Term) && nothingStopped(tab):
			s.tabs.userIn(id, false) // what runs next is the session's own
		}
		return nil
	}, func() { s.acted(caller, id, "typed", "") })()
}

// queueText has text typed into tab id, then Enter with enter, after every key
// typed there before it. may is asked then, on the tab's input goroutine, and
// an error from it is why nothing is typed. typed, when not nil, runs once it
// has been. What it returns waits for that, and says how it went. by is whose doing
// it is, as for sendFor: "" for the user's.
func (s *Server) queueText(id, by, text string, enter bool, may func(*Tab) error, typed func()) (wait func() (noEnter, err error)) {
	var settled atomic.Bool // typed, refused or given up on
	type answer struct{ noEnter, err error }
	done := make(chan answer, 1)
	queued := s.input(id, "text from Claude", func(in *tabInput) {
		if !settled.CompareAndSwap(false, true) {
			return
		}
		s.tabs.readSignal(id)
		tab := s.tabs.Get(id)
		if tab == nil {
			done <- answer{err: fmt.Errorf("no tab has the id %s", id)}
			return
		}
		if err := may(tab); err != nil {
			done <- answer{err: err}
			return
		}
		if enter || runsALine(text) {
			s.tabs.sentBy(id, by)
		}
		held, err := in.typeText(s, text, enter)
		if err != nil {
			done <- answer{err: fmt.Errorf("%s %w, so nothing was typed", s.calledTab(id), err)}
			return
		}
		done <- answer{noEnter: held}
		if typed != nil {
			typed()
		}
	})
	return func() (noEnter, err error) {
		if !queued {
			return nil, errors.New(notTakingInput)
		}
		select {
		case a := <-done:
			return a.noEnter, a.err
		case <-time.After(sendWait):
			if settled.CompareAndSwap(false, true) {
				return nil, errors.New(notTakingInput)
			}
			a := <-done
			return a.noEnter, a.err
		}
	}
}

// runsALine is whether text can have a shell run what's on its line by itself:
// enter does, and so can any other control key but tab.
func runsALine(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool { return r != '\t' && unicode.IsControl(r) })
}

// typingHeld is why nothing may be typed into tab now, nil when it may. A
// question up there is the user's to answer, whoever is asking. In a tab the
// caller didn't open, neither is anything added to what is half typed, nor
// typed at a program, which may be asking something InOut can't see (one the caller
// did open has answerHeld). A Claude
// there has to have its prompt box open and empty.
func typingHeld(tab *Tab, opened bool) error {
	switch {
	case asking(tab):
		return errHeldAsking
	case opened:
		return nil
	case halfTyped(tab):
		return errHeldDraft
	case otherAgent(tab):
		return nil // Enter is left out unless it's safe (see typeText)
	case !atPrompt(tab):
		return errNoPrompt
	case runsClaude(tab):
		if _, open := boxOf(tab); !open {
			return errNoPrompt
		}
	case shellWaits(tab.Term):
		return errNoPrompt
	}
	return nil
}

// runsClaude reports whether a Claude runs in tab, or is starting in it.
// Another agent's tab can have a Claude's record, for a look, with no Claude.
func runsClaude(tab *Tab) bool {
	return tab.Record.Kind == "claude" || tab.Record.Claude != nil && tab.Record.Kind != agentKind && !otherAgent(tab)
}

// asking reports whether tab's agent has a permission prompt or a question
// up. For any but Claude it's what the agent says. A Claude's state isn't enough: any key typed there, an arrow included, and any
// other tool finishing make it say the question was answered, and one asking
// whether to trust its folder hasn't started. Claude Code puts its prompt box
// away for a question, so with no box a choice picked on the screen is one.
func asking(tab *Tab) bool {
	if c := doing(tab.Record); c != nil && c.State == claude.NeedsYou {
		return true
	}
	if !runsClaude(tab) || tab.Term == nil {
		return false
	}
	_, open := boxOf(tab)
	return !open && slices.ContainsFunc(tab.Term.SolidLines(), picked.MatchString)
}

// drawWait is how long Claude Code is given to draw what was typed.
const drawWait = 2 * time.Second

// halfTyped reports whether tab holds something typed and not sent. The mark
// kept as keys arrive goes out when a prompt sent earlier is taken up, and
// stays on when what was typed is deleted, so where Claude's box is open that
// says, once it has had time to draw the last key and has drawn something
// since: a Claude that hangs still shows the box as it was. A key in a forum or
// a board is mostly a command, so there it's what the view itself says that
// counts, and notes save what's typed.
func halfTyped(tab *Tab) bool {
	if r := tab.Record; r.Kind == "notes" || isView(r) && len(r.Hints) > 0 {
		return begunIn(tab)
	}
	if !runsClaude(tab) || tab.Term == nil {
		return tab.Record.Draft
	}
	text, open := boxOf(tab)
	if open && time.Since(tab.Typed) > drawWait && tab.LastOutput.After(tab.Typed) {
		return text != ""
	}
	return tab.Record.Draft || text != ""
}

// picked is a choice with Claude Code's ❯ at it. Choices are indented or in a
// box; the prompt box and the prompts above it have theirs at the edge.
var picked = regexp.MustCompile(`^[\s│]+❯\s*\S`)

func boxOf(tab *Tab) (text string, open bool) {
	if tab.Term == nil {
		return "", false
	}
	return promptBox(tab.Term.SolidLines())
}

// boxRule is a rule of Claude Code's prompt box, which starts at the edge:
// what is typed in it is indented by two. One with an arrow says how much of a
// long draft is out of sight past it. The session's name is at the end of the
// top one, and a long name leaves few dashes before it, or only a space.
var boxRule = regexp.MustCompile(`^(────|─── ([↑↓])|─{0,3} \S.* ─\s*$)`)

// promptBox is what is typed in the Claude prompt box on rows, a screen with
// what is drawn faint left out, and whether there is one: the rows between
// the lowest two rules, starting with ❯, or with ! for a shell command, which
// counts as something typed, or scrolled. A choice picked below it means it
// isn't open.
func promptBox(rows []string) (text string, open bool) {
	end, scrolled := -1, false // the lower rule, and whether either has an arrow
	for i := len(rows) - 1; i >= 0; i-- {
		if end < 0 && picked.MatchString(rows[i]) {
			return "", false
		}
		m := boxRule.FindStringSubmatch(rows[i])
		if m == nil {
			continue
		}
		scrolled = scrolled || m[2] != ""
		if end < 0 {
			end = i
			continue
		}
		text = strings.TrimSpace(strings.TrimPrefix(strings.Join(rows[i+1:end], "\n"), "❯"))
		if scrolled || end > i+1 && (strings.HasPrefix(rows[i+1], "❯") || strings.HasPrefix(rows[i+1], "!")) {
			return text, true
		}
		return "", false
	}
	return "", false
}

// shellAsks is a shell's cursor row when it wants more than a command: zsh's and
// bash's prompts for the rest of a line ("dquote> ", "> "), and a question.
var shellAsks = regexp.MustCompile(`^([a-z]+ ?)*>\s*$|\?\s*$|\[[ynaeYNAE/]+\]:?\s*$`)

// shellWaits reports whether the shell on tm asks for the rest of a command,
// or a question of its own.
func shellWaits(tm *term.Term) bool {
	lines, cursor, _ := tm.Screen()
	if cursor.Y < 0 || cursor.Y >= len(lines) {
		return false
	}
	return shellAsks.MatchString(ansi.Strip(lines[cursor.Y]))
}

// confirmedLength is the most of what the user said that the log keeps.
const confirmedLength = 200

// quoted is what the user said as the log keeps it: one line, "" for none.
func quoted(confirmed string) string {
	confirmed = strings.TrimSpace(claude.OneLine(confirmed))
	if r := []rune(confirmed); len(r) > confirmedLength {
		return string(r[:confirmedLength]) + "…"
	}
	return confirmed
}

// closeFor closes tab id for the Claude in tab caller. One that closeHeld
// speaks up for needs confirmed, what the user said to allow it. It answers
// "ok", or that the tab can't be reopened when the tab history doesn't keep it.
func (s *Server) closeFor(caller, id, confirmed string) (string, error) {
	tab, err := s.touch("close-tab", caller, id)
	if err != nil {
		return "", err
	}
	from, err := s.callerRecord("close-tab", caller)
	if err != nil {
		return "", err
	}
	confirmed = quoted(confirmed)
	about, yes := s.saidYesTo("close-tab", caller)
	if yes {
		confirmed = yesInWindow
	}
	if using := s.devTabUsers(tab.Record, caller); len(using) > 0 && (!yes || !reflect.DeepEqual(about, any(using))) {
		if yes {
			return "", errChangedMeanwhile
		}
		return "", needsYes{error: errors.New("others are using the dev server in it")}
	}
	if confirmed == "" {
		if why := s.closeHeld(id, openedBy(from, tab.Record)); why != nil {
			return "", fmt.Errorf("%s %w, so it wasn't closed: ask the user, then pass confirmed, a short quote of what they said to allow it", s.calledTab(id), why)
		}
	}
	answer := "ok"
	if s.closeSoon(id, s.closedBy(caller), nil, false, func() {
		s.acted(caller, id, "closed", confirmed) // while its record is there
		answer = s.closesMain(tab.Record)
	}) {
		return "closing: it's giving its closing answers first, which takes a minute at most. It stays open if the user gives it something else to do meanwhile", nil
	}
	if !tab.Record.InBar() || ownKind(tab.Record) {
		return "closed, and Closed tabs doesn't keep this kind of tab, so it can't be reopened from there", nil
	}
	return answer, nil
}

// closesMain is the answer to closing r's tab. When r is a project's main
// agent the project stays open without it, so the answer says how to archive
// it and the project is marked (work.Project.MainFinished). One that always
// has a main agent is left as it is.
func (s *Server) closesMain(r store.TabRecord) string {
	s.mainMu.Lock() // so a new main agent, taking over just now, isn't marked
	defer s.mainMu.Unlock()
	if r.ProjectID == "" || s.mainOf(r.ProjectID) != r.ID {
		return "ok"
	}
	p, err := s.project(r.ProjectID)
	if err != nil || p.Archived || s.staysOpen(p) {
		return "ok"
	}
	if err := s.work.FinishMain(p.ID); err != nil {
		log.Printf("server: can't note that %s's main agent was closed: %v", p.ID, err)
	}
	return fmt.Sprintf("ok, but %s is still open without its main agent: if it's finished, archive it with project_close %s", claude.OneLine(p.Name), p.ID)
}

// closeHeld is why closing tab id, and the floats that go with it, would lose
// something of the user's: something half typed, a question, or something the
// tab is waiting on them for (a flag or a plugin's call). In a tab the caller
// opened, only what the user typed counts: an answer they have started on, but
// not a question alone, nor text a session left there itself.
func (s *Server) closeHeld(id string, opened bool) error {
	if !opened && s.calledFor()[id] {
		return errHeldAsking
	}
	for _, tab := range s.tabs.List() {
		r := tab.Record
		if r.ID != id && r.FloatOf != id {
			continue
		}
		switch {
		case halfTyped(tab) && !(opened && r.DraftLeft):
			return errHeldDraft
		case opened:
			// A Claude that says working with its question still on the screen
			// has had a key typed at it: A is part way through an answer.
			if claudeState(r) == claude.Working && asking(tab) {
				return errHeldAsking
			}
		case asking(tab), r.Claude != nil && (r.Claude.Look != "" || r.Claude.InChat() != "" || r.Claude.Pending != ""):
			return errHeldAsking
		}
	}
	return nil
}

// loggedAct is a line of the log: when, who, what and which tab or project. Confirmed is
// what the user said to allow a close. What was typed is never in it.
type loggedAct struct {
	At        string    `json:"at"`
	By        actedTab  `json:"by"`
	Did       string    `json:"did"`
	Project   string    `json:"project,omitempty"`
	Tab       *actedTab `json:"tab,omitempty"`
	Confirmed string    `json:"confirmed,omitempty"`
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
	yes := s.hasYes("update-tab", caller) || s.hasYes("close-tab", caller) || s.hasYes("move-tab", caller) || s.hasYes("flag-tab", caller)
	r, ok := s.tabs.listedRecord(id)
	if err != nil || !ok || caller == id || openedBy(from, r) || !mainAgent(from, s.mainOf) && !yes {
		return
	}
	now := s.clock()
	who := "Harness"
	if from.Role != roles.Harness {
		who = claude.OneLine(cmp.Or(s.projectLabel(from.ProjectID), from.ProjectID))
	}
	if yes {
		who = tabTitle(from)
	}
	s.updateListed(id, func(r *store.TabRecord) bool {
		r.Acted = &protocol.Acted{By: who, Did: did, At: now.Unix()}
		return true
	})
	about := aboutTab(r)
	s.logAct(from, loggedAct{Did: did, Tab: &about, Confirmed: confirmed})
}

func aboutTab(r store.TabRecord) actedTab {
	return actedTab{ID: r.ID, Name: claude.OneLine(r.Name), Project: r.ProjectID}
}

// logAct adds what the main agent in from's tab did to the log.
func (s *Server) logAct(from store.TabRecord, act loggedAct) {
	act.At, act.By = s.clock().Format(time.RFC3339), aboutTab(from)
	line, err := json.Marshal(act)
	if err == nil {
		err = appendLine(paths.MainAgentActs(), line)
	}
	if err != nil {
		log.Printf("server: couldn't log that %s %s %+v: %v", from.ID, act.Did, act, err)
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
