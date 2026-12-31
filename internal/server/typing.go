package server

// This file is a plugin typing into a tab on its own (tab/send with
// tabs.type and no tool call): A is taken to the tab and asked first, in a
// popup showing exactly what would be typed. Only a yes types it.

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// typing is what a typing popup would type.
type typing struct {
	text  string
	enter bool
	seq   uint64 // the order it was asked in, among typing popups
}

const (
	// typingLength is the most text a plugin may ask to type, in
	// characters: as much as a popup's body holds.
	typingLength = popupBodyLength
	// typingAsLength is the longest name a popup shows for who's asking.
	typingAsLength = 30
)

// typingWait is how long a typing popup waits for A before it's answered
// "" for them, so a plugin isn't left unable to ask again.
var typingWait = 10 * time.Minute

// typingChoices are the typing popup's choices: No first, so it starts
// highlighted and a stray Enter says no. Yes says whether Enter follows,
// where it can't be cut off as the body's last line could.
func typingChoices(enter bool) []protocol.Choice {
	yes := "Type it"
	if enter {
		yes = "Type it, then press Enter"
	}
	return []protocol.Choice{{Key: "n", Label: "Don't type it"}, {Key: "y", Label: yes}}
}

// askToType takes the window A last used to tab id and asks there whether
// plugin caller may type text into it (then Enter, with enter). It answers
// the popup's id straight away; A's answer reaches the plugin as
// popup/answered, "y" once the text is typed. as names who's asking in
// place of the plugin's name, for a built-in only.
func (s *Server) askToType(caller, as, id, text string, enter bool) (any, error) {
	if utf8.RuneCountInString(text) > typingLength {
		return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("text over %d characters", typingLength)}
	}
	if text == "" && !enter {
		return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "nothing to type"}
	}
	if as != "" && !plugin.IsBuiltin(caller) {
		return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "only a built-in can ask as someone else"}
	}
	if _, _, err := s.barTab(id); err != nil {
		return nil, err
	}
	if why := typingRisk(s.tabs.Get(id), text, enter); why != nil {
		return nil, &plugin.Error{Code: plugin.CodeRefused, Message: s.calledTab(id) + " " + why.Error()}
	}
	if err := s.allowNotice(caller); err != nil {
		return nil, err
	}
	if s.lastUsed() == nil {
		return nil, &plugin.Error{Code: plugin.CodeRefused, Message: "no InOut window is open to ask in"}
	}
	pop := &popup{id: newID(), plugin: caller, tab: id, title: s.typingTitle(caller, as),
		body: typingBody(text), choices: typingChoices(enter), typing: &typing{text: text, enter: enter}}
	s.plugMu.Lock()
	switch {
	case !s.running(caller):
		s.plugMu.Unlock()
		return nil, notRunning(caller)
	case s.tabs.Get(id) == nil:
		s.plugMu.Unlock()
		return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no tab has the id %s", id)}
	case s.typingBy(caller):
		s.plugMu.Unlock()
		return nil, &plugin.Error{Code: plugin.CodeRefused, Message: "already waiting on an answer about typing"}
	}
	s.typingSeq++
	pop.typing.seq = s.typingSeq
	s.popups[pop.id] = pop
	// Every window keeps it until A answers, showing it whenever it's on
	// the tab. Sent under the lock, so a close can't overtake it.
	for _, c := range s.windows() {
		c.send(pop.message(true))
	}
	s.plugMu.Unlock()
	time.AfterFunc(typingWait, func() { s.typingTimedOut(pop.id) })
	// The popup waits whether or not the window gets there: A can go to
	// the tab later.
	if err := s.goTo(id); err != nil {
		log.Printf("server: asking about plugin %s typing into tab %s: %v", caller, id, err)
	}
	return map[string]string{"popup": pop.id}, nil
}

var errWouldRun = fmt.Errorf("%w, and enter would run it", errHeldDraft)

// errWouldGoOn is for a shell that waits for the rest of a line already sent.
var errWouldGoOn = errors.New("is waiting for the rest of a command or for an answer, and enter would send it")

// typingRisk is why a yes to typing text into tab would do more than its popup
// shows, nil when it wouldn't: Enter sends what's already half typed there, and
// a question up there takes any key as its answer. A line break in text can act
// as Enter, and so can other control characters: ctrl+o runs a shell's line.
func typingRisk(tab *Tab, text string, enter bool) error {
	switch {
	case tab == nil:
		return nil // the caller says so
	case asking(tab):
		return errHeldAsking
	case !enter && !strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\t' }):
		return nil
	case halfTyped(tab):
		return errWouldRun
	case hasShell(tab.Record.Argv) && tab.Term != nil && !runsClaude(tab) && !otherAgent(tab) && shellWaits(tab.Term):
		return errWouldGoOn
	}
	return nil
}

// typeAsked types what pop asked about, now that the user has said yes in
// window c, and tells its plugin. The tab is looked at again first, as it may
// have changed since the popup came: then nothing is typed, and the window
// says why.
func (s *Server) typeAsked(c *client, pop *popup) {
	id, t := pop.tab, pop.typing
	var wait func() (noEnter, err error)
	if !s.up(id) {
		why := s.whyAsleep(id)
		wait = func() (error, error) { return nil, why }
	} else {
		wait = s.queueText(id, "", t.text, t.enter, func(tab *Tab) error {
			why := typingRisk(tab, t.text, t.enter)
			if why == nil {
				why = untypable(tab, t.text)
			}
			if why != nil {
				return fmt.Errorf("%s %w, so nothing was typed", s.calledTab(id), why)
			}
			return nil
		}, nil)
	}
	go func() { // it's in the tab's queue, so keys the user types next go after it
		choice := "y"
		noEnter, err := wait()
		if err == nil && noEnter != nil {
			err = fmt.Errorf("enter wasn't pressed in %s: %w", s.calledTab(id), noEnter)
		}
		if err != nil {
			log.Printf("server: plugin %s typing into tab %s: %v", pop.plugin, id, err)
			if noEnter == nil || t.text == "" {
				choice = "" // nothing was typed
			}
			why := err.Error()
			c.send(protocol.Message{Type: protocol.TypeInfo, Tab: id, Text: strings.ToUpper(why[:1]) + why[1:]})
		}
		s.popupAnswered(pop, choice)
	}()
}

// typingTimedOut answers typing popup id "" if A still hasn't.
func (s *Server) typingTimedOut(id string) {
	s.plugMu.Lock()
	pop := s.popups[id]
	if pop == nil {
		s.plugMu.Unlock()
		return
	}
	delete(s.popups, id)
	s.closePopup(pop, nil)
	s.plugMu.Unlock()
	s.popupAnswered(pop, "")
}

// typingTitle is the typing popup's title: "<name> wants to type here". A
// plugin that isn't built in is called a plugin, so it can't pass for one
// of InOut's own.
func (s *Server) typingTitle(caller, as string) string {
	name := pluginText(as)
	if name == "" {
		name = caller
		if cp := s.host.Catalogue().Find(caller); cp != nil && cp.Manifest.Name != "" {
			name = pluginText(cp.Manifest.Name)
		}
	}
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > typingAsLength {
		name = string([]rune(name)[:typingAsLength]) + "…"
	}
	if !plugin.IsBuiltin(caller) {
		name = "The " + name + " plugin"
	}
	return name + " wants to type here"
}

// typingBody is text as A should read it before saying yes: each line break
// shown as ⏎ at the end of its line (pasted where a program doesn't take
// pastes, a line break acts as Enter), every other control character as
// its symbol (␛ for ESC, ⇥ for a tab), and characters that hide or turn
// the text around them as �.
func typingBody(text string) string {
	var b strings.Builder
	for _, r := range text {
		switch {
		case r == '\n':
			b.WriteString("⏎\n")
		case r == '\t':
			b.WriteRune('⇥')
		case r < 0x20:
			b.WriteRune(0x2400 + r)
		case r == 0x7f:
			b.WriteRune('␡')
		case r >= 0x80 && r < 0xa0, hidden(r):
			b.WriteRune('�')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// hidden says whether r changes how the text around it reads without
// showing itself: formatting characters (the marks that turn text right to
// left, zero-width ones, tags) bar the joiner emoji are built with, and the
// Unicode line and paragraph separators.
func hidden(r rune) bool {
	return (unicode.Is(unicode.Cf, r) && r != 0x200d) || r == 0x2028 || r == 0x2029
}

// typingBy says whether plugin id has a typing popup waiting. plugMu is
// held.
func (s *Server) typingBy(id string) bool {
	for _, p := range s.popups {
		if p.typing != nil && p.plugin == id {
			return true
		}
	}
	return false
}

// typingOn is the typing popups waiting on tab id, oldest first. plugMu is
// held.
func (s *Server) typingOn(id string) []*popup {
	var on []*popup
	for _, p := range s.popups {
		if p.typing != nil && p.tab == id {
			on = append(on, p)
		}
	}
	slices.SortFunc(on, func(a, b *popup) int { return cmp.Compare(a.typing.seq, b.typing.seq) })
	return on
}
