package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// pluginTab is a tab as plugins are told it: listedTab's fields with what a
// plugin needs added. Number is its place in the bar from 1, or 0 when it
// isn't in the bar; State is its Claude's (working, needs_you, done), or
// empty; Since is when its Claude went into that state, in unix seconds.
type pluginTab struct {
	ID      string `json:"id"`
	Number  int    `json:"number"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Cwd     string `json:"cwd"`
	Project string `json:"project"`
	Group   string `json:"group"`
	Parent  string `json:"parent"`
	State   string `json:"state"`
	Session string `json:"session"`
	Since   int64  `json:"since"`
	FloatOf string `json:"floatOf"`
	PanelOf string `json:"panelOf"`
}

// pluginRecord is r as a plugin is told it, at number in the bar. A tab
// with no Claude of its own takes its float's, if that has one (list is the
// tabs, floats included), as plugins never see the float.
func pluginRecord(r store.TabRecord, number int, list []*Tab) pluginTab {
	t := pluginTab{ID: r.ID, Number: number, Name: r.Name, Kind: r.Kind, Cwd: r.Cwd, Project: r.Project,
		Group: r.Group, Parent: r.Parent, Session: r.ClaudeSession, FloatOf: r.FloatOf, PanelOf: r.PanelOf}
	c := r.Claude
	if c == nil {
		c = floatClaude(list, r.ID)
	}
	if c != nil {
		t.State = string(c.State)
		if c.ID != "" {
			t.Session = c.ID
		}
		if !c.Since.IsZero() {
			t.Since = c.Since.Unix()
		}
	}
	return t
}

// floatClaude is the Claude in owner's float, or nil.
func floatClaude(list []*Tab, owner string) *claude.Session {
	for _, tab := range list {
		if tab.Record.FloatOf == owner {
			return tab.Record.Claude
		}
	}
	return nil
}

// claudeKey is what a plugin sees of c on its owner's record: its state and
// session. "" for no Claude.
func claudeKey(c *claude.Session) string {
	if c == nil {
		return ""
	}
	return string(c.State) + "\x00" + c.ID
}

// pluginState is one plugin in plugin-status's answer.
type pluginState struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
}

// loadPlugins reads plugins.json into the host, which starts the plugins
// activated on startup. One that can't be read is logged and counts as
// none installed.
func (s *Server) loadPlugins() {
	reg, err := plugin.LoadRegistry(paths.PluginsFile())
	if err != nil {
		log.Printf("server: %s can't be read, so no plugins were loaded: %v", paths.PluginsFile(), err)
	}
	s.host.Load(reg)
}

// say puts text in every window's strip.
func (s *Server) say(text string) {
	for _, w := range s.windows() {
		w.send(protocol.Message{Type: protocol.TypeInfo, Text: text})
	}
}

// tabEvent tells the plugins what e did to a tab in the bar: opened,
// changed or closed. list is the tabs after it; wasInBar says the tab was
// in the bar before (the only way to know for one that has gone). Floats
// and panels are never told of; ownerChanged, when not "", is a tab whose
// record changed because its float's Claude did, which gets tab/changed.
func (s *Server) tabEvent(e Event, list []*Tab, wasInBar bool, ownerChanged string) {
	if ownerChanged != "" {
		s.tabEvent(Event{EventChanged, ownerChanged}, list, false, "")
	}
	if e.Kind == EventRemoved {
		if wasInBar {
			s.host.Event("tab/closed", map[string]any{"id": e.Tab})
		}
		return
	}
	n := 0
	for _, tab := range list {
		if !tab.Record.InBar() {
			continue
		}
		n++
		if tab.Record.ID != e.Tab {
			continue
		}
		name := "tab/changed"
		if e.Kind == EventAdded {
			name = "tab/opened"
		}
		s.host.Event(name, map[string]any{"tab": pluginRecord(tab.Record, n, list)})
		return
	}
}

// claudeHookParams is a claude/<hook> event's params.
type claudeHookParams struct {
	Tab            string `json:"tab"`
	Session        string `json:"session"`
	Cwd            string `json:"cwd"`
	TranscriptPath string `json:"transcriptPath"`
	Prompt         string `json:"prompt,omitempty"`
	Message        string `json:"message,omitempty"`
	Reason         string `json:"reason,omitempty"`
	Model          string `json:"model,omitempty"`
	ToolName       string `json:"toolName,omitempty"`
	ToolSummary    string `json:"toolSummary,omitempty"`
}

// claudeEvents tells the plugins of a hook tab took (claude/stop and the
// like, named after the hook), then of its Claude's new state when it
// changed. A Claude that ended has no state to tell. A Claude in a float
// is told as its tab's: plugins only see tabs in the bar. One in a panel
// isn't told at all.
func (s *Server) claudeEvents(tab string, e claude.Event, rec store.TabRecord, stateChanged bool) {
	if rec.PanelOf != "" {
		return
	}
	if rec.FloatOf != "" {
		tab = rec.FloatOf
	}
	session := e.SessionID
	if session == "" && rec.Claude != nil {
		session = rec.Claude.ID
	}
	if session == "" {
		session = rec.ClaudeSession
	}
	if e.Name != "" {
		cwd := e.Cwd
		if cwd == "" {
			cwd = rec.Cwd
		}
		transcript := e.TranscriptPath
		if transcript == "" && rec.Claude != nil {
			transcript = rec.Claude.Transcript
		}
		s.host.Event(hookEvent(e.Name), claudeHookParams{Tab: tab, Session: session, Cwd: cwd,
			TranscriptPath: transcript, Prompt: e.Prompt, Message: e.Message, Reason: e.Reason,
			Model: e.Model, ToolName: e.ToolName, ToolSummary: e.ToolSummary})
	}
	c := rec.Claude
	if !stateChanged || c == nil || c.State == "" {
		return
	}
	var since int64
	if !c.Since.IsZero() {
		since = c.Since.Unix()
	}
	s.host.Event("claude/state", map[string]any{"tab": tab, "session": session, "state": string(c.State), "since": since})
}

// hookEvent is the event a hook is told to plugins as: SessionStart is
// claude/sessionStart. The host drops any it doesn't know.
func hookEvent(name string) string {
	r, size := utf8.DecodeRuneInString(name)
	return "claude/" + string(unicode.ToLower(r)) + name[size:]
}

// focusMoved tells the plugins, as window/focus, when window c's focus has
// moved to another tab in the bar. A float counts as its tab, and a panel
// isn't a move at all.
func (s *Server) focusMoved(c *client, focused string) {
	id := s.lookTab(focused)
	if tab := s.tabs.Get(id); tab == nil || !tab.Record.InBar() {
		return
	}
	s.mu.Lock()
	if !s.clients[c] || s.focusSent[c] == id {
		s.mu.Unlock()
		return
	}
	s.focusSent[c] = id
	s.mu.Unlock()
	s.host.Event("window/focus", map[string]any{"window": c.name, "tab": id})
}

// registerPluginCalls adds the ops inout plugin uses.
func (s *Server) registerPluginCalls() {
	s.calls["plugins-changed"] = func(string, json.RawMessage) (any, error) {
		reg, err := plugin.LoadRegistry(paths.PluginsFile())
		if err != nil {
			return nil, err
		}
		s.host.Reload(reg)
		return "ok", nil
	}
	s.calls["plugin-status"] = func(string, json.RawMessage) (any, error) {
		reg, err := plugin.LoadRegistry(paths.PluginsFile())
		if err != nil {
			return nil, err
		}
		out := []pluginState{}
		for _, id := range reg.IDs {
			st, why := s.host.State(id)
			if st == "" && !reg.Plugins[id].Enabled {
				st = "disabled"
			}
			out = append(out, pluginState{ID: id, State: st, Why: why})
		}
		return out, nil
	}
	s.calls["plugin-tools"] = func(string, json.RawMessage) (any, error) {
		out := []pluginTool{}
		for _, p := range s.host.Catalogue().Plugins {
			for _, t := range p.Tools {
				out = append(out, pluginTool{Name: t.Name, Description: t.Description, InputSchema: t.Schema})
			}
		}
		return out, nil
	}
	// plugin-tool blocks for up to plugin.MCPToolWait, on the call's own
	// connection, which serves nothing else.
	s.calls["plugin-tool"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Tool string          `json:"tool"`
			Args json.RawMessage `json:"args"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		rec, err := s.callerRecord("plugin-tool", caller)
		if err != nil {
			return nil, err
		}
		call := plugin.MCPCall{Tool: a.Tool, Args: a.Args, Tab: rec.ID, Session: rec.ClaudeSession,
			Project: rec.Project, Cwd: rec.Cwd, From: rec.ID}
		if rec.FloatOf != "" {
			call.Tab = rec.FloatOf // plugins know a float as its tab
		}
		if rec.Claude != nil && rec.Claude.ID != "" {
			call.Session = rec.Claude.ID
		}
		res, err := s.host.CallTool(context.Background(), call)
		if err != nil {
			return nil, err
		}
		return res, nil
	}
}

// pluginTool is one tool in plugin-tools' answer.
type pluginTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// pluginParams reads a method's params into v.
func pluginParams(raw json.RawMessage, v any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return &plugin.Error{Code: plugin.CodeBadParams, Message: err.Error()}
	}
	return nil
}

// barTab is tab id and its number in the bar, or -32002 when it isn't a
// tab in the bar.
func (s *Server) barTab(id string) (*Tab, int, error) {
	if id != "" {
		for i, tab := range barTabs(s.tabs.List()) {
			if tab.Record.ID == id {
				return tab, i + 1, nil
			}
		}
	}
	return nil, 0, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no tab %q in the bar", id)}
}

type tabParam struct {
	Tab string `json:"tab"`
}

// registerPluginMethods adds the tab methods plugins call. The host checks
// each caller's permission first, and serves log itself.
func (s *Server) registerPluginMethods() {
	s.registerDecorationMethods()
	m := s.pluginMethods
	m["tabs/list"] = func(plugin.Caller, json.RawMessage) (any, error) {
		out := []pluginTab{}
		list := s.tabs.List()
		for i, tab := range barTabs(slices.Clone(list)) {
			out = append(out, pluginRecord(tab.Record, i+1, list))
		}
		return out, nil
	}
	m["tab/get"] = func(_ plugin.Caller, raw json.RawMessage) (any, error) {
		var p tabParam
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		tab, n, err := s.barTab(p.Tab)
		if err != nil {
			return nil, err
		}
		return pluginRecord(tab.Record, n, s.tabs.List()), nil
	}
	m["tab/read"] = func(_ plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab   string `json:"tab"`
			Lines int    `json:"lines"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		tab, _, err := s.barTab(p.Tab)
		if err != nil {
			return nil, err
		}
		n := p.Lines
		if n <= 0 {
			n = readLines
		}
		return map[string]string{"text": lastLines(tab.Term, min(n, maxReadLines))}, nil
	}
	m["tab/open"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Kind   string   `json:"kind"`
			Cwd    string   `json:"cwd"`
			Name   string   `json:"name"`
			Argv   []string `json:"argv"`
			Prompt string   `json:"prompt"`
			Group  string   `json:"group"`
			After  string   `json:"after"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		switch {
		case p.Kind != "shell" && p.Kind != "claude" && p.Kind != "command":
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("kind %q: want shell, claude or command", p.Kind)}
		case p.Kind == "command" && len(p.Argv) == 0:
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "a command tab needs argv"}
		}
		if p.After != "" {
			if _, _, err := s.barTab(p.After); err != nil {
				return nil, err
			}
		}
		if p.Kind != "claude" {
			p.Prompt = ""
		}
		tab, err := s.tabs.OpenFor(c.Plugin, p.After, Opening{Kind: p.Kind, Cwd: p.Cwd, Name: claude.OneLine(p.Name),
			Prompt: p.Prompt, Argv: p.Argv, Group: claude.OneLine(p.Group)})
		if err != nil {
			return nil, err
		}
		return map[string]string{"tab": tab.Record.ID}, nil
	}
	m["tab/update"] = func(_ plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab      string  `json:"tab"`
			Name     *string `json:"name"`
			Group    *string `json:"group"`
			Position int     `json:"position"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if _, _, err := s.barTab(p.Tab); err != nil {
			return nil, err
		}
		if p.Name != nil {
			s.tabs.Rename(p.Tab, claude.OneLine(*p.Name))
		}
		if p.Group != nil {
			group := claude.OneLine(*p.Group)
			s.tabs.update(p.Tab, func(r *store.TabRecord) bool {
				changed := r.Group != group
				r.Group = group
				return changed
			})
		}
		if p.Position > 0 {
			s.tabs.Move(p.Tab, p.Position-1)
		}
		return nil, nil
	}
	m["tab/send"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab   string `json:"tab"`
			Text  string `json:"text"`
			Enter bool   `json:"enter"`
			Call  int64  `json:"call"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		call, ok := s.host.OpenCall(c.Plugin, p.Call)
		if !ok {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: "there's no open mcp/call with that id"}
		}
		if s.tabs.Get(p.Tab) == nil {
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no tab has the id %s", p.Tab)}
		}
		// The Claude whose call it is asks, under the rule its own
		// send_to_tab follows.
		if _, err := s.touch("send-tab", call.From, p.Tab); err != nil {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: err.Error()}
		}
		if !s.typeInto(p.Tab, p.Text, p.Enter) {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: notTakingInput}
		}
		return nil, nil
	}
	m["tab/close"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p tabParam
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		tab, n, err := s.barTab(p.Tab)
		if err != nil {
			return nil, err
		}
		if o := tab.Record.OpenedBy; o == nil || o.Plugin != c.Plugin {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: fmt.Sprintf("tab %d wasn't opened by this plugin", n)}
		}
		s.tabs.Close(p.Tab)
		return nil, nil
	}
}
