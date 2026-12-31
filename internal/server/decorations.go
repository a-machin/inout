package server

import (
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/charmbracelet/x/ansi"
)

// slotRoom is the columns each plugin has in each slot.
var slotRoom = map[string]int{"tab.badge": 6, "tab.label": 8, "strip": 40, "topbar": 8}

// labelSlot is the slot a tab has one of, whichever plugin set it last.
const labelSlot = "tab.label"

// windowSlot is the slot that belongs to the window, not a tab; its items are
// kept under the tab id "".
const windowSlot = "topbar"

// decorationStyles are the theme colours a decoration may be drawn in.
var decorationStyles = []string{"muted", "accent", "needs-you", "working", "done", "running"}

// popup is a plugin's popup waiting for A's answer.
type popup struct {
	id, plugin, tab string
	title, body     string
	choices         []protocol.Choice
	// typing, for a popup asking A whether the plugin may type into the
	// tab, is what it would type. It isn't in popupOn: it waits beside the
	// plugin's own popup on the tab rather than replacing it.
	typing *typing
}

// message is the popup message that shows p (open) or closes it.
func (p *popup) message(open bool) protocol.Message {
	m := protocol.Message{Type: protocol.TypePopup, ID: p.id, Tab: p.tab}
	if open {
		m.Name, m.Text, m.Choices, m.Open = p.title, p.body, slices.Clone(p.choices), true
		m.Typing, m.Plugin = p.typing != nil, p.plugin
	}
	return m
}

// The limits on what a plugin shows A. Toast and flag text is one line of
// at most claude.OneLineLength (200) characters, as pluginText leaves it.
const (
	popupTitleLength = 80
	popupBodyLength  = 2000
	popupChoices     = 9

	// noticeRate and noticeBurst are each plugin's allowance of toast/show,
	// tab/flag and popup/show together: noticeBurst at once, then
	// noticeRate a second.
	noticeRate  = 5
	noticeBurst = 10
)

// noticeBucket is one plugin's allowance: tokens left at last.
type noticeBucket struct {
	tokens float64
	last   time.Time
}

// allowNotice takes one of plugin id's allowance of notifications, or says
// it has none left.
func (s *Server) allowNotice(id string) error {
	s.noticeMu.Lock()
	defer s.noticeMu.Unlock()
	now := time.Now()
	b := s.notices[id]
	if b == nil {
		b = &noticeBucket{tokens: noticeBurst, last: now}
		s.notices[id] = b
	}
	b.tokens = min(noticeBurst, b.tokens+now.Sub(b.last).Seconds()*noticeRate)
	b.last = now
	if b.tokens < 1 {
		return &plugin.Error{Code: plugin.CodeRefused, Message: "too many notifications"}
	}
	b.tokens--
	return nil
}

// pluginText is text from a plugin made safe to show on one row: escape
// sequences taken out, then as claude.OneLine leaves it.
func pluginText(s string) string {
	return claude.OneLine(ansi.Strip(s))
}

// proseMost is the most of a plugin's prose that's shown, so that it can't fill
// the page its setting's value is on.
const proseMost = 600

// pluginProse is pluginText for a box that wraps it, cut only at proseMost.
func pluginProse(s string) string {
	s = claude.OneLineWhole(ansi.Strip(s))
	if r := []rune(s); len(r) > proseMost {
		return string(r[:proseMost-1]) + "…"
	}
	return s
}

// pluginName is plugin id's name, as the strip says it.
func (s *Server) pluginName(id string) string {
	if p := s.host.Catalogue().Find(id); p != nil && p.Manifest.Name != "" {
		return p.Manifest.Name
	}
	return id
}

// running says whether plugin id's process is the one running now. What a
// process pushes is kept only while it runs: a call that arrives from one
// that has just gone is refused, so nothing it left is kept after Gone.
func (s *Server) running(id string) bool {
	st, _ := s.host.State(id)
	return st == plugin.StateRunning
}

func notRunning(id string) error {
	return &plugin.Error{Code: plugin.CodeRefused, Message: fmt.Sprintf("plugin %s isn't running", id)}
}

// registerDecorationMethods adds tab/decorate, toast/show, tab/flag and
// popup/show.
func (s *Server) registerDecorationMethods() {
	m := s.pluginMethods
	m["tab/decorate"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab   string `json:"tab"`
			Slot  string `json:"slot"`
			Text  string `json:"text"`
			Style string `json:"style"`
			// Command is a command of the plugin a click on a topbar item runs.
			Command string `json:"command"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		cp := s.host.Catalogue().Find(c.Plugin)
		if cp == nil || !slices.ContainsFunc(cp.Manifest.Decorations, func(d plugin.Decoration) bool { return d.Slot == p.Slot }) {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: fmt.Sprintf("slot %q isn't in the plugin's manifest", p.Slot)}
		}
		text := ansi.Truncate(pluginText(p.Text), slotRoom[p.Slot], "")
		if text != "" && !slices.Contains(decorationStyles, p.Style) {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("style %q: want muted, accent, needs-you, working, done or running", p.Style)}
		}
		if p.Slot == windowSlot {
			return s.decorateWindow(c, cp, p.Tab, protocol.Decoration{Plugin: c.Plugin, Slot: p.Slot, Text: text, Style: p.Style, Command: pluginText(p.Command)})
		}
		tab := s.tabs.Get(p.Tab)
		switch {
		case tab == nil:
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no tab has the id %s", p.Tab)}
		case !tab.Record.InBar():
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: "only tabs in the bar take decorations"}
		}
		s.plugMu.Lock()
		// Checked under plugMu, as a plugin going and a tab closing clear
		// under it: nothing is set after either has been cleared.
		switch {
		case !s.running(c.Plugin):
			s.plugMu.Unlock()
			return nil, notRunning(c.Plugin)
		case s.tabs.Get(p.Tab) == nil:
			s.plugMu.Unlock()
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no tab has the id %s", p.Tab)}
		}
		changed := s.setDecoration(p.Tab, protocol.Decoration{Plugin: c.Plugin, Slot: p.Slot, Text: text, Style: p.Style})
		s.plugMu.Unlock()
		if changed {
			s.resendTabs()
		}
		return nil, nil
	}
	// tab/attention sets, or with no text clears, the plugin's own call for A
	// on a tab. It can't touch the agent's look flag or another plugin's.
	m["tab/attention"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab  string `json:"tab"`
			Text string `json:"text"`
			// Mark is the glyph the tab's row shows for this plugin, one
			// character; "◇" when it gives none.
			Mark string `json:"mark"`
			// About is what the tab's session can't go on without, oldest
			// first, which a card says until the user dismisses it.
			About []blockedOn `json:"about"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if _, _, err := s.barTab(p.Tab); err != nil {
			return nil, err
		}
		text := pluginText(p.Text)
		s.plugMu.Lock()
		if !s.running(c.Plugin) {
			s.plugMu.Unlock()
			return nil, notRunning(c.Plugin)
		}
		_, had := s.attention[p.Tab][c.Plugin]
		called := time.Now()
		changed := s.setAttention(p.Tab, c.Plugin, text, markOf(p.Mark), cleanBlocked(c.Plugin, p.About)...)
		// One that a restart has the plugin make again keeps its old time.
		// It's told only if it was left out for a call that has ended since.
		began := !had && text != "" &&
			(!s.attention[p.Tab][c.Plugin].at.Before(called) || s.told.owed(p.Tab, c.Plugin))
		s.plugMu.Unlock()
		if changed {
			if r, ok := s.tabs.listedRecord(p.Tab); ok && text != "" {
				s.bringBackKept(r.ProjectID) // A is needed there
			}
			s.resendTabs()
		}
		if text == "" && changed {
			s.waitOver(p.Tab, c.Plugin)
		}
		if began && len(lookedAt(s.windowsOn(p.Tab))) == 0 {
			s.waitsNews(p.Tab, c.Plugin, text)
		}
		return nil, nil
	}
	// strip/say is InOut's own one-off line in the strip ("Pinned 1 line"):
	// shown in the windows on the tab, in the text colour at the strip's
	// left end, until their next key.
	m["strip/say"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p tabParam
		var q struct {
			Text string `json:"text"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if err := pluginParams(raw, &q); err != nil {
			return nil, err
		}
		text := pluginText(q.Text)
		if text == "" {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "give a line"}
		}
		if !s.running(c.Plugin) {
			return nil, notRunning(c.Plugin)
		}
		if _, _, err := s.barTab(p.Tab); err != nil {
			return nil, err
		}
		if err := s.allowNotice(c.Plugin); err != nil {
			return nil, err
		}
		for _, w := range s.windowsOn(p.Tab) {
			w.send(protocol.Message{Type: protocol.TypeInfo, Tab: p.Tab, Text: text})
		}
		return nil, nil
	}
	m["toast/show"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab  string `json:"tab"`
			Text string `json:"text"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		text := pluginText(p.Text)
		if text == "" {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "give a line"}
		}
		if !s.running(c.Plugin) {
			return nil, notRunning(c.Plugin)
		}
		if err := s.allowNotice(c.Plugin); err != nil {
			return nil, err
		}
		var on []*client
		if p.Tab != "" {
			if _, _, err := s.barTab(p.Tab); err != nil {
				return nil, err
			}
			on = s.windowsOn(p.Tab)
		}
		// A plugin's toast is titled with its name; a built-in's is InOut's
		// own, titled as InOut's are: about a tab, with the tab's emoji and
		// name alone, and about no tab, "InOut".
		name, kind := s.pluginName(c.Plugin), protocol.NotifyPlugin
		if cp := s.host.Catalogue().Find(c.Plugin); cp != nil && cp.Builtin {
			name = ""
			if p.Tab == "" {
				name, kind = "InOut", protocol.NotifyInOut
			}
		}
		s.record(kind, p.Tab, text, name)
		msg := protocol.Message{Type: protocol.TypeToast, Tab: p.Tab, Name: name, Text: text}
		for _, w := range s.windows() {
			if !slices.Contains(on, w) {
				w.send(msg)
			}
		}
		return nil, nil
	}
	m["tab/flag"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab  string `json:"tab"`
			Text string `json:"text"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		line := claude.FlagLine(pluginText(p.Text))
		if line == "" {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "give a line"}
		}
		// A float's id is its tab's, as for inout look.
		id := s.toldTab(p.Tab)
		if _, _, err := s.barTab(id); err != nil {
			return nil, err
		}
		if err := s.allowNotice(c.Plugin); err != nil {
			return nil, err
		}
		if c.Plugin == notesPlugin && s.flagSettled(id) {
			return nil, nil // what it has read is from before that
		}
		if _, err := s.look(id, line, false); err != nil {
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: err.Error()}
		}
		return nil, nil
	}
	m["popup/show"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab     string            `json:"tab"`
			Title   string            `json:"title"`
			Body    string            `json:"body"`
			Choices []protocol.Choice `json:"choices"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if looksLikeTyping(p.Title) {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "a popup's title can't look like InOut asking about typing"}
		}
		if len(p.Choices) > popupChoices {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("a popup has at most %d choices", popupChoices)}
		}
		pop := &popup{id: newID(), plugin: c.Plugin, tab: p.Tab, title: claude.Shorten(pluginText(p.Title), popupTitleLength),
			body: claude.Lines(ansi.Strip(p.Body), popupBodyLength)}
		for _, ch := range p.Choices {
			ch := protocol.Choice{Key: pluginText(ch.Key), Label: pluginText(ch.Label)}
			if ch.Key == "" || slices.ContainsFunc(pop.choices, func(o protocol.Choice) bool { return o.Key == ch.Key }) {
				return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("choice key %q: each choice needs a key of its own", ch.Key)}
			}
			pop.choices = append(pop.choices, ch)
		}
		if len(pop.choices) == 0 {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "a popup needs at least one choice"}
		}
		if _, _, err := s.barTab(p.Tab); err != nil {
			return nil, err
		}
		if err := s.allowNotice(c.Plugin); err != nil {
			return nil, err
		}
		s.plugMu.Lock()
		switch {
		case !s.running(c.Plugin):
			s.plugMu.Unlock()
			return nil, notRunning(c.Plugin)
		case s.tabs.Get(p.Tab) == nil:
			s.plugMu.Unlock()
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no tab has the id %s", p.Tab)}
		}
		replaced := s.popups[s.popupOn[p.Tab]]
		if replaced != nil {
			delete(s.popups, replaced.id)
		}
		s.popups[pop.id] = pop
		s.popupOn[p.Tab] = pop.id
		if replaced != nil {
			s.closePopup(replaced, nil)
		}
		for _, w := range s.windowsOn(p.Tab) {
			w.send(pop.message(true))
		}
		s.plugMu.Unlock()
		if replaced != nil {
			s.popupAnswered(replaced, "")
		}
		return map[string]string{"popup": pop.id}, nil
	}
}

// decorateWindow sets (or clears) plugin c's topbar item. The slot
// is the window's, so it takes no tab, and a command it names must be one
// of the plugin's own.
func (s *Server) decorateWindow(c plugin.Caller, cp *plugin.Plugin, tab string, d protocol.Decoration) (any, error) {
	if tab != "" {
		return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "the topbar slot is window-wide: leave out the tab"}
	}
	if d.Command != "" && !slices.ContainsFunc(cp.Commands, func(cmd plugin.Command) bool { return cmd.ID == d.Command }) {
		return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("command %q isn't one of the plugin's commands", d.Command)}
	}
	if d.Text == "" {
		d.Command = ""
	}
	s.plugMu.Lock()
	if !s.running(c.Plugin) {
		s.plugMu.Unlock()
		return nil, notRunning(c.Plugin)
	}
	changed := s.setDecoration("", d)
	s.plugMu.Unlock()
	if changed {
		s.resendTabs()
	}
	return nil, nil
}

// setDecoration sets (or, with no text, clears) one plugin's text in one
// slot of tab, and says whether that changed anything. A tab has one label:
// setting it takes any other plugin's off, so clearing clears only a label
// the plugin still has. s.plugMu must be held.
func (s *Server) setDecoration(tab string, d protocol.Decoration) bool {
	byPlugin := s.decorations[tab]
	old, had := byPlugin[d.Plugin][d.Slot]
	took := false
	if d.Slot == labelSlot && d.Text != "" {
		for id, slots := range byPlugin {
			if _, ok := slots[labelSlot]; ok && id != d.Plugin {
				delete(slots, labelSlot)
				if len(slots) == 0 {
					delete(byPlugin, id)
				}
				took = true
			}
		}
	}
	if d.Text == "" {
		if !had {
			return false
		}
		delete(byPlugin[d.Plugin], d.Slot)
		if len(byPlugin[d.Plugin]) == 0 {
			delete(byPlugin, d.Plugin)
		}
		if len(byPlugin) == 0 {
			delete(s.decorations, tab)
		}
		return true
	}
	if had && old == d {
		return took
	}
	if byPlugin == nil {
		byPlugin = map[string]map[string]protocol.Decoration{}
		s.decorations[tab] = byPlugin
	}
	if byPlugin[d.Plugin] == nil {
		byPlugin[d.Plugin] = map[string]protocol.Decoration{}
	}
	byPlugin[d.Plugin][d.Slot] = d
	return true
}

// pluginCall is one plugin's call for A on a tab.
type pluginCall struct {
	text, mark string
	at         time.Time // when it began
	about      []blockedOn
	plugin     string // set in what blocked gives
}

// setAttention sets plugin's attention on tab to text, or clears it for "",
// and reports whether that changed anything. s.plugMu must be held.
func (s *Server) setAttention(tab, plugin, text, mark string, about ...blockedOn) bool {
	by := s.attention[tab]
	old, had := by[plugin]
	if text == "" {
		if !had {
			return false
		}
		delete(by, plugin)
		s.callTimes.end(tab, plugin)
		if len(by) == 0 {
			delete(s.attention, tab)
		}
		return true
	}
	if had && old.text == text && old.mark == mark && slices.Equal(old.about, about) {
		return false
	}
	if by == nil {
		by = map[string]pluginCall{}
		s.attention[tab] = by
	}
	at := old.at // new wording is the same wait
	if !had {
		at = s.callTimes.begin(tab, plugin)
	}
	by[plugin] = pluginCall{text: text, mark: mark, at: at, about: about}
	return true
}

// markOf is the one character a plugin's attention shows on a row.
func markOf(m string) string {
	if r := []rune(pluginText(m)); len(r) > 0 {
		return string(r[0])
	}
	return "◇"
}

// pluginAttention is each tab's plugin attention, the plugins in install order.
func (s *Server) pluginAttention() map[string][]protocol.Attention {
	var order []string
	for _, p := range s.host.Catalogue().Plugins {
		order = append(order, p.Manifest.ID)
	}
	s.plugMu.Lock()
	defer s.plugMu.Unlock()
	out := map[string][]protocol.Attention{}
	for tab, by := range s.attention {
		for _, id := range order {
			if kept, ok := by[id]; ok {
				out[tab] = append(out[tab], protocol.Attention{Source: id, Text: kept.text, Mark: kept.mark, At: kept.at.Unix()})
			}
		}
	}
	return out
}

// calledFor is the tabs a plugin is calling for A on, or that InOut has asked
// something for.
func (s *Server) calledFor() map[string]bool {
	out := map[string]bool{}
	for tab := range s.asksByTab() {
		out[tab] = true
	}
	s.plugMu.Lock()
	defer s.plugMu.Unlock()
	for tab := range s.attention {
		out[tab] = true
	}
	return out
}

// tabDecorations is each tab's decorations, the plugins in install order
// and each plugin's slots in the order plugin.Slots lists them.
func (s *Server) tabDecorations() map[string][]protocol.Decoration {
	var order []string
	for _, p := range s.host.Catalogue().Plugins {
		order = append(order, p.Manifest.ID)
	}
	s.plugMu.Lock()
	defer s.plugMu.Unlock()
	out := map[string][]protocol.Decoration{}
	for tab, byPlugin := range s.decorations {
		for _, id := range order {
			for _, slot := range plugin.Slots {
				if d, ok := byPlugin[id][slot]; ok {
					out[tab] = append(out[tab], d)
				}
			}
		}
	}
	return out
}

// pluginGone drops what plugin id pushed, as its process has gone: its
// decorations, its lists' rows, and its popups and inputs, closed with no
// answer.
func (s *Server) pluginGone(id string) {
	s.listsGone(id)
	s.plugMu.Lock()
	s.callTimes.until[id] = time.Now().Add(callsAgainWithin) // it may be back
	s.dropOldCallsLater()
	cleared := false
	var over []string // the tabs it called for A on
	for tab, by := range s.attention {
		if _, ok := by[id]; ok {
			delete(by, id)
			cleared = true
			over = append(over, tab)
		}
		if len(by) == 0 {
			delete(s.attention, tab)
		}
	}
	for tab, byPlugin := range s.decorations {
		if _, ok := byPlugin[id]; ok {
			delete(byPlugin, id)
			cleared = true
		}
		if len(byPlugin) == 0 {
			delete(s.decorations, tab)
		}
	}
	for pid, pop := range s.popups {
		if pop.plugin == id {
			delete(s.popups, pid)
			if s.popupOn[pop.tab] == pid {
				delete(s.popupOn, pop.tab)
			}
			s.closePopup(pop, nil)
		}
	}
	s.inputsGone(id)
	steps := id == decisionsPlugin && s.decides != nil
	if steps {
		s.decides = nil
	}
	s.plugMu.Unlock()
	if steps {
		s.sendDecides(s.windows())
	}
	for _, tab := range over {
		s.waitOver(tab, id)
	}
	if cleared {
		s.resendTabs()
	}
}

// tabGone drops tab id's decorations, its popup, which is answered "" as a
// replaced one is, and its inputs, answered cancelled, so a plugin not told
// of tabs closing learns it went.
func (s *Server) tabGone(id string) {
	s.told.forget(id)
	s.stopSaid.forget(id)
	s.plugMu.Lock()
	delete(s.decorations, id)
	delete(s.attention, id)
	s.callTimes.end(id, "")
	pop := s.popups[s.popupOn[id]]
	if pop != nil {
		delete(s.popups, pop.id)
		s.closePopup(pop, nil)
	}
	delete(s.popupOn, id)
	asks := s.typingOn(id)
	for _, a := range asks {
		delete(s.popups, a.id)
		s.closePopup(a, nil)
	}
	inputs := s.tabInputsGone(id)
	s.plugMu.Unlock()
	if pop != nil {
		s.popupAnswered(pop, "")
	}
	for _, a := range asks {
		s.popupAnswered(a, "")
	}
	for _, in := range inputs {
		s.inputAnswered(in, "", true)
	}
}

// closePopup tells every window but except to close pop. s.plugMu must be
// held, so no window is told to show pop after it is told to close it.
func (s *Server) closePopup(pop *popup, except *client) {
	msg := pop.message(false)
	for _, w := range s.windows() {
		if w != except {
			w.send(msg)
		}
	}
}

// popupAnswered tells pop's plugin what A picked.
func (s *Server) popupAnswered(pop *popup, choice string) {
	if err := s.host.Send(pop.plugin, "popup/answered", map[string]string{"popup": pop.id, "choice": choice, "tab": pop.tab}); err != nil {
		log.Printf("server: plugin %s wasn't told popup %s was answered: %v", pop.plugin, pop.id, err)
	}
}

// popupAnswer is A's answer to a plugin's popup in window c. The first
// answer wins: the popup closes in every other window and its plugin is
// told. Any later answer, or one to a popup already gone, is ignored.
func (c *client) popupAnswer(m protocol.Message) {
	s := c.srv
	s.plugMu.Lock()
	pop := s.popups[m.ID]
	if pop == nil {
		s.plugMu.Unlock()
		return
	}
	if m.Choice != "" && !slices.ContainsFunc(pop.choices, func(ch protocol.Choice) bool { return ch.Key == m.Choice }) {
		s.plugMu.Unlock()
		c.fail(m.ID, fmt.Sprintf("popup %s has no choice %q", m.ID, m.Choice))
		return
	}
	delete(s.popups, pop.id)
	if s.popupOn[pop.tab] == pop.id {
		delete(s.popupOn, pop.tab)
	}
	s.closePopup(pop, c)
	s.plugMu.Unlock()
	choice := m.Choice
	if pop.typing != nil && choice == "y" {
		if err := s.typeInto(pop.tab, pop.typing.text, pop.typing.enter); err != nil {
			log.Printf("server: plugin %s's text for tab %s wasn't typed: %v", pop.plugin, pop.tab, err)
			choice = ""
		}
	}
	s.popupAnswered(pop, choice)
}

// popupFor sends window c the popup waiting on tab id, if there is one.
func (c *client) popupFor(id string) {
	s := c.srv
	s.plugMu.Lock()
	defer s.plugMu.Unlock()
	if pop := s.popups[s.popupOn[id]]; pop != nil {
		c.send(pop.message(true))
	}
	for _, a := range s.typingOn(id) {
		c.send(a.message(true))
	}
}

// looksLikeTyping says whether a popup's title reads like InOut asking
// about a plugin typing, with spaces of every kind made one. It's a first
// check only: what marks a typing popup is its edge and footer, which a
// plugin's popup can't have.
func looksLikeTyping(title string) bool {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case unicode.IsSpace(r) || unicode.Is(unicode.Zs, r):
			b.WriteRune(' ')
		case unicode.Is(unicode.Cf, r):
		default:
			b.WriteRune(r)
		}
	}
	return strings.Contains(strings.Join(strings.Fields(b.String()), " "), "wants to type")
}
