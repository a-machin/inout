package server

// This file is a plugin typing into a tab on its own (tab/send with
// tabs.type and no tool call): A is taken to the tab and asked first, in a
// popup showing exactly what would be typed. Only a yes types it.

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
)

// typing is what a typing popup would type.
type typing struct {
	text  string
	enter bool
}

const (
	// typingLength is the most text a plugin may ask to type, in
	// characters: as much as a popup's body holds.
	typingLength = popupBodyLength
	// typingAsLength is the longest name a built-in may ask under.
	typingAsLength = 30
)

// The typing popup's choices: No first, so it starts highlighted and a stray
// Enter says no.
var typingChoices = []protocol.Choice{{Key: "n", Label: "Don't type it"}, {Key: "y", Label: "Type it"}}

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
	if err := s.allowNotice(caller); err != nil {
		return nil, err
	}
	w := s.lastUsed()
	if w == nil {
		return nil, &plugin.Error{Code: plugin.CodeRefused, Message: "no InOut window is open to ask in"}
	}
	pop := &popup{id: newID(), plugin: caller, tab: id, title: s.typingTitle(caller, as),
		body: typingBody(text, enter), choices: slices.Clone(typingChoices), typing: &typing{text: text, enter: enter}}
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
	s.popups[pop.id] = pop
	s.plugMu.Unlock()
	// Every window keeps it until A answers, showing it whenever it's on
	// the tab; the one A last used goes there now.
	for _, c := range s.windows() {
		c.send(pop.message(true))
	}
	// The popup waits whether or not the window gets there: A can go to
	// the tab later.
	if err := s.goTo(id); err != nil {
		log.Printf("server: asking about plugin %s typing into tab %s: %v", caller, id, err)
	}
	return map[string]string{"popup": pop.id}, nil
}

// typingTitle is the typing popup's title: "<name> wants to type here".
func (s *Server) typingTitle(caller, as string) string {
	name := pluginText(as)
	if name == "" {
		name = caller
		if cp := s.host.Catalogue().Find(caller); cp != nil && cp.Manifest.Name != "" {
			name = cp.Manifest.Name
		}
	}
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > typingAsLength {
		name = string([]rune(name)[:typingAsLength]) + "…"
	}
	return name + " wants to type here"
}

// typingBody is text as A should read it before saying yes: its line breaks
// kept and every other control character shown as its symbol (␛ for ESC,
// ⇥ for a tab), then a line saying Enter follows, with enter.
func typingBody(text string, enter bool) string {
	var b strings.Builder
	for _, r := range strings.ReplaceAll(text, "\r\n", "\n") {
		switch {
		case r == '\n':
			b.WriteRune(r)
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
	if enter {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("Then presses Enter.")
	}
	return b.String()
}

// hidden says whether r changes how the text around it reads without
// showing itself: the marks that turn text right to left, and the
// zero-width ones that aren't part of an emoji.
func hidden(r rune) bool {
	return r == 0x200b || r == 0x200e || r == 0x200f || r == 0x2060 || r == 0xfeff ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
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

// typingOn is the typing popups waiting on tab id, oldest id first. plugMu
// is held.
func (s *Server) typingOn(id string) []*popup {
	var on []*popup
	for _, p := range s.popups {
		if p.typing != nil && p.tab == id {
			on = append(on, p)
		}
	}
	slices.SortFunc(on, func(a, b *popup) int { return strings.Compare(a.id, b.id) })
	return on
}
