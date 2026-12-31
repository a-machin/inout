package server

import (
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/charmbracelet/x/ansi"
)

// This file is plugins' inputs: a line of text a plugin asks A for, typed
// in InOut's own text field. Each plugin has at most one waiting per tab.
// It shows in the window A last typed in when that window is on the tab,
// else in a window as it goes there; the first answer from any window wins.

// The limits on an input: its title, cut to fit, and the text it starts
// with, refused when longer.
const (
	inputTitleLength = 80
	inputTextLength  = 2000
)

// pluginInput is a plugin's input waiting for A's answer. command is the
// plugin's command that asked for it ("" for none): the window closes the
// input when that command's key comes again.
type pluginInput struct {
	id, plugin, tab string
	title, text     string
	command         string
}

// message is the input message that shows in.
func (in *pluginInput) message() protocol.Message {
	return protocol.Message{Type: protocol.TypeInput, ID: in.id, Tab: in.tab, Title: in.title, Text: in.text, Name: in.command, Plugin: in.plugin}
}

// registerInputMethods adds input/show.
func (s *Server) registerInputMethods() {
	s.pluginMethods["input/show"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab     string `json:"tab"`
			Title   string `json:"title"`
			Text    string `json:"text"`
			Command string `json:"command"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if p.Command != "" {
			if owner, _, ok := s.host.Catalogue().Command(p.Command); !ok || owner.Manifest.ID != c.Plugin {
				return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("the plugin has no command %q", p.Command)}
			}
		}
		text := claude.OneLineWhole(ansi.Strip(p.Text))
		if utf8.RuneCountInString(text) > inputTextLength {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("an input's text has at most %d characters", inputTextLength)}
		}
		in := &pluginInput{id: newID(), plugin: c.Plugin, tab: p.Tab,
			title: claude.Shorten(pluginText(p.Title), inputTitleLength), text: text, command: p.Command}
		if _, _, err := s.barTab(p.Tab); err != nil {
			return nil, err
		}
		if err := s.allowNotice(c.Plugin); err != nil {
			return nil, err
		}
		w := s.lastUsed()
		s.plugMu.Lock()
		switch {
		case !s.running(c.Plugin):
			s.plugMu.Unlock()
			return nil, notRunning(c.Plugin)
		case s.tabs.Get(p.Tab) == nil:
			s.plugMu.Unlock()
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no tab has the id %s", p.Tab)}
		}
		var replaced *pluginInput
		for _, old := range s.plugInputs {
			if old.plugin == c.Plugin && old.tab == p.Tab {
				replaced = old
				delete(s.plugInputs, old.id)
				s.closeInput(old, nil)
				break // a plugin has at most one input per tab
			}
		}
		s.plugInputs[in.id] = in
		if w != nil && w.onNow() == p.Tab {
			w.send(in.message())
		}
		s.plugMu.Unlock()
		if replaced != nil {
			s.inputAnswered(replaced, "", true)
		}
		return map[string]string{"input": in.id}, nil
	}
}

// closeInput tells every window but except to drop in. s.plugMu must be
// held, so no window is told to show in after it is told to drop it.
func (s *Server) closeInput(in *pluginInput, except *client) {
	msg := protocol.Message{Type: protocol.TypeInputClose, ID: in.id}
	for _, w := range s.windows() {
		if w != except {
			w.send(msg)
		}
	}
}

// inputAnswered tells in's plugin what A typed, or that they cancelled.
func (s *Server) inputAnswered(in *pluginInput, text string, cancelled bool) {
	s.inputAnsweredFor(in, text, cancelled, "")
}

// inputAnsweredFor is inputAnswered with ask, for the plugin to give tab/goto
// ("" for none), and reports whether the plugin was told.
func (s *Server) inputAnsweredFor(in *pluginInput, text string, cancelled bool, ask string) bool {
	if !cancelled {
		s.keepTyped(in.plugin, strings.TrimSpace(text)) // before it can use it
	}
	params := map[string]any{"input": in.id, "text": text, "cancelled": cancelled, "tab": in.tab}
	if ask != "" {
		params["ask"] = ask
	}
	if err := s.host.Send(in.plugin, "input/answered", params); err != nil {
		log.Printf("server: plugin %s wasn't told input %s was answered: %v", in.plugin, in.id, err)
		return false
	}
	return true
}

// typedKept is how many of a plugin's box's answers are remembered.
const typedKept = 8

// keepTyped remembers text, which the user typed in plugin's box, if there's
// something in it that would be taken out of others' words.
func (s *Server) keepTyped(plugin, text string) {
	if !hides(text) {
		return
	}
	s.plugMu.Lock()
	defer s.plugMu.Unlock()
	if s.typedInto == nil {
		s.typedInto = map[string][]string{}
	}
	list := append(slices.Clone(s.typedInto[plugin]), text)
	s.typedInto[plugin] = list[max(len(list)-typedKept, 0):]
}

// lastTyped is the last few keepTyped has for plugin: the user's own words, which
// nothing is taken out of when it gives them to a session.
func (s *Server) lastTyped(plugin string) []string {
	s.plugMu.Lock()
	defer s.plugMu.Unlock()
	return slices.Clone(s.typedInto[plugin])
}

// inputAnswer is A's answer to a plugin's input in window c. The first
// answer wins: the input closes in every other window and its plugin is
// told. Blank text is cancelled. Any later answer, or one to an input
// already gone, is ignored, but for telling a window that waits for a tab
// (m.Ask) that none will come.
func (c *client) inputAnswer(m protocol.Message) {
	s := c.srv
	s.plugMu.Lock()
	in := s.plugInputs[m.ID]
	if in == nil {
		s.plugMu.Unlock()
		if m.Ask != "" {
			c.fail(m.Ask, "That box had closed already")
		}
		return
	}
	delete(s.plugInputs, in.id)
	s.closeInput(in, c)
	s.plugMu.Unlock()
	text, cancelled := m.Text, m.Cancelled || strings.TrimSpace(m.Text) == ""
	if cancelled {
		text = ""
	}
	ask := c.askFor(m.Ask)
	if cancelled {
		ask = "" // it's answered here
	}
	if told := s.inputAnsweredFor(in, text, cancelled, ask); m.Ask != "" && (!told || cancelled) {
		c.fail(m.Ask, noAnswer(in.plugin))
	}
}

// inputsFor sends window c every input waiting on tab id.
func (c *client) inputsFor(id string) {
	s := c.srv
	s.plugMu.Lock()
	defer s.plugMu.Unlock()
	for _, in := range s.plugInputs {
		if in.tab == id {
			c.send(in.message())
		}
	}
}

// inputsGone drops plugin id's inputs, as its process has gone, closed
// with no answer. s.plugMu must be held.
func (s *Server) inputsGone(id string) {
	for _, in := range s.plugInputs {
		if in.plugin == id {
			delete(s.plugInputs, in.id)
			s.closeInput(in, nil)
		}
	}
}

// tabInputsGone drops the inputs waiting on tab id and returns them, to be
// answered cancelled once s.plugMu, which must be held, is let go.
func (s *Server) tabInputsGone(id string) []*pluginInput {
	var gone []*pluginInput
	for _, in := range s.plugInputs {
		if in.tab == id {
			delete(s.plugInputs, in.id)
			s.closeInput(in, nil)
			gone = append(gone, in)
		}
	}
	return gone
}
