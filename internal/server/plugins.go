package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/claudewire"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/AaronMachin/inout/internal/unseen"
	"github.com/AaronMachin/inout/internal/work"
)

// pluginTab is a tab as plugins are told it: listedTab's fields with what a
// plugin needs added. Number is the number the window shows for it
// (numbering, as list_tabs gives it), or 0 when it isn't in the bar; as
// each project's list starts at 1 it repeats across projects. Order is its
// place among all the bar's tabs from 1, unique, for sorting by; State
// is its Claude's (working, needs_you, done), or empty; Since is when its
// Claude went into that state, in unix seconds. Note is its note's id,
// Look the text its purple flag shows, and Mine says the plugin told of it
// opened it.
//
// Repo (sent as "project", as it always was: plugins already read it) is the
// tab's git root. ProjectID, ProjectName, GitRoot, Role and Key are the
// InOut project (ProjectID is "" at the top level), the git root's path and
// the tab's role and key in that project. Spaces are the ids of the
// plugin's own space tabs the tab has open.
type pluginTab struct {
	ID      string `json:"id"`
	Number  int    `json:"number"`
	Order   int    `json:"order"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Cwd     string `json:"cwd"`
	Repo    string `json:"project"`
	Group   string `json:"group"`
	Parent  string `json:"parent"`
	State   string `json:"state"`
	Session string `json:"session"`
	Since   int64  `json:"since"`
	FloatOf string `json:"floatOf"`
	PanelOf string `json:"panelOf"`
	Note    string `json:"note"`
	Look    string `json:"look"`
	Asked   string `json:"asked"` // in chat, still unanswered
	Mine    bool   `json:"mine"`

	ProjectID   string `json:"projectId"`
	ProjectName string `json:"projectName"`
	GitRoot     string `json:"repo"`
	Role        string `json:"role"`
	Key         string `json:"key"`

	Shown  bool     `json:"shown"`
	Spaces []string `json:"spaces"`

	Placed   *store.Placed `json:"placed,omitempty"`
	Reopened string        `json:"reopened,omitempty"`
}

// pluginRecord is r as plugin is told it, numbered number. A tab
// with no Claude of its own takes its float's, if that has one (list is the
// tabs, floats included), as plugins never see the float.
func (s *Server) pluginRecord(r store.TabRecord, number int, list []*Tab, plugin string) pluginTab {
	t := pluginTab{ID: r.ID, Number: number, Name: r.Name, Kind: r.Kind, Cwd: r.Cwd, Repo: r.Repo,
		Group: r.Group, Parent: r.Parent, Session: r.ClaudeSession, FloatOf: r.FloatOf, PanelOf: r.PanelOf,
		Note: r.NoteID, Mine: plugin != "" && r.OpenedBy != nil && r.OpenedBy.Plugin == plugin,
		ProjectID: r.ProjectID, GitRoot: r.Repo, Role: r.Role, Key: r.Key, Spaces: []string{},
		Shown: len(s.windowsOn(r.ID)) > 0, Order: barOrder(list, r.ID),
		Placed: r.Placed, Reopened: r.Reopened}
	// An open tab's never becomes unknown. To the Decisions plugin one that had a
	// placed and has none now would be a new session, which it holds down.
	if r.Placed != nil && r.Placed.How == store.PlacedUnknown {
		t.Placed = nil
	}
	for _, tab := range list {
		if tab.Record.FloatOf != r.ID {
			continue
		}
		if id, sp, ok := strings.Cut(tab.Record.Space, "/"); ok && plugin != "" && id == plugin {
			t.Spaces = append(t.Spaces, sp)
		}
	}
	if r.Claude != nil {
		t.Look = r.Claude.Look // its own: a scratch shell's flag isn't the tab's
		t.Asked = r.Claude.InChat()
	}
	t.ProjectName = s.projectName(r.ProjectID)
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
	s.pluginsLoaded.Store(true)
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
func (s *Server) tabEvent(e Event, list []*Tab, projects []work.Project, wasInBar bool, ownerChanged string) {
	if ownerChanged != "" {
		s.tabEvent(Event{EventChanged, ownerChanged}, list, projects, false, "")
	}
	if e.Kind == EventRemoved {
		s.finishClosed(e.Tab)
		s.undeliver(e.Tab, append(s.unwatchClosed(e.Tab), s.drop(e.Tab)...), "closed")
		if wasInBar {
			s.host.Event("tab/closed", map[string]any{"id": e.Tab})
		}
		return
	}
	for _, tab := range list {
		if !tab.Record.InBar() || tab.Record.ID != e.Tab {
			continue
		}
		n := numberingOf(list, projects)(e.Tab)
		name := "tab/changed"
		if e.Kind == EventAdded {
			name = "tab/opened"
		}
		rec := tab.Record
		s.host.Event(name, plugin.PerPlugin(func(id string) any {
			return map[string]any{"tab": s.pluginRecord(rec, n, list, id)}
		}))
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
	Source         string `json:"source,omitempty"`
	ToolName       string `json:"toolName,omitempty"`
	ToolSummary    string `json:"toolSummary,omitempty"`
	Float          string `json:"float,omitempty"`
}

// claudeEvents tells the plugins of a hook tab took (claude/stop and the
// like, named after the hook), then of its Claude's new state when it
// changed. A Claude that ended has no state to tell. A Claude in a float
// is told as its tab's, with float the float's id: plugins only see tabs in
// the bar. A float's own shell is told as its stand-in's (see standIn), and
// with none isn't told, nor is one in a panel.
func (s *Server) claudeEvents(tab string, e claude.Event, rec store.TabRecord, was claude.State) {
	if e.Answered {
		at := s.closingAnswered(tab, e)
		go func() {
			s.closingCost(tab, at, e, rec)
			s.answersKept(tab)
		}()
	}
	if e.Closing && e.Name != "UserPromptSubmit" {
		go s.stopped(tab) // what was held meanwhile, as its state doesn't change
	}
	stateChanged := claudeState(rec) != was
	s.stages.hook(tab, e)
	s.claudeMoved(tab, e, was, claudeState(rec))
	s.claudeCleared(tab, e, rec)
	if e.Name == "SessionEnd" && e.AgentID == "" && claude.Left(e.Reason) && !s.tabs.startsAgain(tab) {
		s.setWakeFact(tab, func(f *wakeFacts) { f.Left = time.Now() })
	}
	s.sideSessionEnded(tab, e)
	s.worksAgain(e, rec)
	if e.Name == "" { // else once the hook is answered (see handOver)
		s.finishMoved(tab, e, false)
	}
	// Signed out, the main agent is too, and A starts them all again at once.
	if stateChanged && claudeState(rec) == claude.Error && !signedOut(rec) && rec.InBar() && rec.ProjectID != "" && rec.Key != "" && rec.Key != "main" {
		go s.sayStopped(rec)
	}
	if rec.PanelOf != "" {
		return
	}
	float := ""
	if rec.InFloat() {
		if tab, float = s.standIn(rec), tab; tab == "" {
			return
		}
	}
	session := e.SessionID
	if session == "" && rec.Claude != nil {
		session = rec.Claude.ID
	}
	if session == "" {
		session = rec.ClaudeSession
	}
	// The turn that answers the closing questions isn't told, nor one that
	// writes a tour: the notes plugin would have a model write its summary again.
	if e.Name != "" && !e.Closing && !e.Tour {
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
			Model: e.Model, Source: e.Source, ToolName: e.ToolName, ToolSummary: e.ToolSummary, Float: float})
	}
	c := rec.Claude
	if !stateChanged || c == nil || c.State == "" {
		return
	}
	var since int64
	if !c.Since.IsZero() {
		since = c.Since.Unix()
	}
	params := map[string]any{"tab": tab, "session": session, "state": string(c.State), "since": since}
	if float != "" {
		params["float"] = float
	}
	s.host.Event("claude/state", params)
}

// hookEvent is the event a hook is told to plugins as: SessionStart is
// claude/sessionStart. The host drops any it doesn't know.
func hookEvent(name string) string {
	r, size := utf8.DecodeRuneInString(name)
	return "claude/" + string(unicode.ToLower(r)) + name[size:]
}

// focusMoved tells the plugins, as window/focus, when window c's focus has
// moved to another tab in the bar. A float or panel over a tab counts as that
// tab, and a panel over nothing isn't a move at all.
func (s *Server) focusMoved(c *client, focused string) {
	if c.may() != mayAll {
		return
	}
	id := c.on(focused)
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

// spaceShown tells a plugin, as space/shown, that window c has come to show
// tab id when that's the plugin's permanent tab of a float: the window, and
// the tab of the bar under the float ("" for none). It's said every time, where
// window/focus is only when that tab changes.
func (s *Server) spaceShown(c *client, id string) {
	if c.may() != mayAll {
		return
	}
	r, ok := s.tabs.listedRecord(id)
	if !ok || !r.SpaceTab() {
		return
	}
	under := c.on(id)
	if u, ok := s.tabs.listedRecord(under); !ok || !u.InBar() {
		under = ""
	}
	of, sp, _ := strings.Cut(r.Space, "/")
	params := map[string]any{"space": sp, "window": c.name, "tab": under, "projectId": r.ProjectID}
	c.mu.Lock()
	if c.asked.space == r.Space && c.asked.arg != "" {
		params["arg"] = c.asked.arg
		if c.asked.project != "" {
			params["argProject"] = c.asked.project
		}
		if c.asked.repo != "" {
			params["argRepo"] = c.asked.repo
		}
		c.asked = spaceAsk{}
	}
	c.mu.Unlock()
	s.host.EventTo(of, "space/shown", params)
}

// startedShown is spaceShown again, to each plugin that has started since it
// was last called, for what every window shows now: it heard none of it.
func (s *Server) startedShown() {
	running := map[string]bool{}
	for _, p := range s.host.Catalogue().Plugins {
		if st, _ := s.host.State(p.Manifest.ID); st == plugin.StateRunning {
			running[p.Manifest.ID] = true
		}
	}
	s.mu.Lock()
	was := s.ranPlugins
	s.ranPlugins = running
	s.mu.Unlock()
	for _, c := range s.windows() {
		id := c.focusedNow()
		r, ok := s.tabs.listedRecord(id)
		if of, _, _ := strings.Cut(r.Space, "/"); ok && running[of] && !was[of] {
			s.spaceShown(c, id)
		}
	}
}

// registerPluginCalls adds the ops inout plugin uses.
func (s *Server) registerPluginCalls() {
	s.calls["plugins-changed"] = func(_ string, raw json.RawMessage) (any, error) {
		// restart names the plugins just installed or updated: they start
		// afresh even if their manifest is the same, so a rebuilt program
		// runs and one stopped after crashing gets another go.
		var a struct {
			Restart []string `json:"restart"`
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
		}
		reg, err := plugin.LoadRegistry(paths.PluginsFile())
		if err != nil {
			return nil, err
		}
		// Install may have saved a key to the settings, or A moved one of
		// InOut's: what InOut holds is worked out again. A file that won't
		// read leaves it as it was.
		if set, err := settings.Load(paths.Settings()); err != nil {
			log.Printf("server: reading the settings again: %v", err)
		} else {
			s.host.SetReserved(plugin.ReservedFor(set))
		}
		s.host.Reload(reg, a.Restart...)
		s.closeOldSpaceTabs(a.Restart)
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
	s.calls["plugin-instructions"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Text string `json:"text"`
		}
		// late is that the MCP server got no answer as it started, so only a
		// hook can give them now, whatever the tab.
		var in struct {
			Late bool `json:"late"`
			// Again is that this Claude has been answered before, by tools that
			// ran before these, so it's owed nothing.
			Again bool `json:"again"`
		}
		if err := pluginParams(raw, &in); err != nil {
			return nil, err
		}
		if in.Late || s.toldAtStart(caller) {
			if !in.Again {
				s.rulesOwed(caller)
			}
		} else {
			a.Text = s.startInstructions(caller)
		}
		return a, nil
	}
	// rules-given is sent once the hook has printed them.
	s.calls["rules-given"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Session string `json:"session"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		s.rulesGiven(caller, a.Session)
		return "ok", nil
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
			Repo: rec.Repo, ProjectID: rec.ProjectID, Cwd: rec.Cwd, From: rec.ID}
		stand := ""
		if rec.InFloat() {
			// Plugins know a float as its tab. With none, what the plugin
			// answers or delivers later would have nowhere to go.
			stand = s.standIn(rec)
			call.Tab = stand
		}
		// An agent another one typed into a shell, which no plugin is told of, is the
		// doing of that one, whose step it goes by.
		// One started from a shell somebody else typed in is held down as itself too.
		p := rec.Placed
		started := !rec.FloatShell && p != nil && p.At > store.PlacedBefore && p.How == store.PlacedStarted
		if by := s.whoseDoing(rec.ID, 0); by != "" && by != rec.ID && !started && (rec.FloatShell || !rec.InFloat()) {
			if call.Tab = by; s.tabs.Get(by) == nil {
				return nil, errors.New("the session that started this one has closed, so a plugin can't tell whose step to go by: ask from another session instead")
			}
		}
		if rec.InFloat() {
			if call.Tab == "" {
				if rec.ProjectID == "" {
					return nil, errors.New("the main harness isn't open, so a plugin's answer couldn't get back to you: ask from a session instead")
				}
				return nil, errors.New("this project has no main agent, so a plugin's answer couldn't get back to you: ask from one of its sessions")
			}
		}
		if rec.Claude != nil && rec.Claude.ID != "" {
			call.Session = rec.Claude.ID
		}
		if from := s.tabs.Get(call.Tab); from != nil && call.Tab != rec.ID && call.Tab != stand {
			// The call is all that session's: a step goes by the tab, and an answer by
			// the session. A stand-in only lends its tab, so text for the float's own
			// session is handed back.
			call.Session = from.Record.ClaudeSession
			if c := from.Record.Claude; c != nil && c.ID != "" {
				call.Session = c.ID
			}
		}
		res, err := s.host.CallTool(context.Background(), call)
		if err != nil {
			return nil, err
		}
		return res, nil
	}
}

// toldAtStart reports whether the Claude in tab id is given the plugins'
// instructions by its SessionStart hook (see handOver), whole and again after a
// compaction, so that the MCP server needn't send them too. A Claude typed into
// a shell counts from its first hook on, so it may be sent them both ways. A
// subagent is sent neither: it shares the MCP server, and has no such hook.
func (s *Server) toldAtStart(id string) bool {
	tab := s.tabs.Get(id)
	if tab == nil || tab.Record.Kind != "claude" {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	path := claudewire.SettingsPath(os.Getenv, home)
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" && os.Getenv("CLAUDE_SETTINGS_FILE") == "" {
		path = filepath.Join(dir, "settings.json")
	}
	return claudewire.TellsAtStart(path)
}

// rulesTold is where a tab's Claude is with the plugins' instructions.
type rulesTold struct {
	session string // the Claude session it's about, "" when not known yet
	given   bool   // the hook has said it printed them
	tries   int    // how often they were offered since a session last started
}

// rulesTries is how often they're offered to one session: a hook from before
// it said what it printed would otherwise be given them at every tool call.
const rulesTries = 3

// rulesFor is the plugins' instructions if e, a hook of the Claude in tab id,
// is to give them: a session starting always is, and a prompt or a tool call is
// until a hook says it printed them (rulesGiven), as one that gave up waiting
// has told Claude nothing. A session not heard of before counts as one whose
// start was missed. A tab not heard of at all is left alone, or every session
// would be told again whenever InOut restarts.
func (s *Server) rulesFor(id string, e claude.Event) string {
	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()
	r, known := s.rules[id]
	switch e.Name {
	case "SessionStart":
		r = rulesTold{session: e.SessionID}
	case "UserPromptSubmit", "PostToolUse":
		if !known {
			return ""
		}
		if e.SessionID != "" && e.SessionID != r.session {
			r = rulesTold{session: e.SessionID}
		}
		if r.given || r.tries >= rulesTries {
			return ""
		}
	default:
		return ""
	}
	text := strings.TrimLeft(s.startInstructions(id), "\n")
	r.tries++
	r.given = text == ""
	s.rules[id] = r
	return text
}

// rulesOwed notes that tab id's MCP server was told the hook gives the plugins'
// instructions, which is all there is to go by when the hook never got here.
func (s *Server) rulesOwed(id string) {
	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()
	if _, known := s.rules[id]; !known {
		s.rules[id] = rulesTold{}
	}
}

// rulesGiven notes that the hook printed the plugins' instructions for session.
func (s *Server) rulesGiven(id, session string) {
	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()
	if r, known := s.rules[id]; known && r.session == session {
		r.given = true
		s.rules[id] = r
	}
}

// pluginInstructions is each plugin's instructions text in catalogue order,
// each under a heading with the plugin's name, or "" when none has any.
func (s *Server) pluginInstructions() string {
	var out strings.Builder
	for _, p := range s.host.Catalogue().Plugins {
		if text := p.Manifest.InstructionsText; text != "" {
			out.WriteString("\n\n## " + p.Manifest.Name + "\n\n" + text)
		}
	}
	return out.String()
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

// barOrder is tab id's place among the bar's tabs in list from 1, 0 when
// it isn't one.
func barOrder(list []*Tab, id string) int {
	n := 0
	for _, tab := range list {
		if tab.Record.InBar() {
			n++
			if tab.Record.ID == id {
				return n
			}
		}
	}
	return 0
}

// barTab is tab id and the number the window shows for it, or -32002
// when it isn't a tab in the bar.
func (s *Server) barTab(id string) (*Tab, int, error) {
	if id != "" {
		list := s.tabs.List()
		for _, tab := range barTabs(slices.Clone(list)) {
			if tab.Record.ID == id {
				return tab, numberingOf(list, s.projects())(id), nil
			}
		}
	}
	return nil, 0, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no tab %q in the bar", id)}
}

type tabParam struct {
	Tab string `json:"tab"`
}

// registerPluginMethods adds the tab and panel methods plugins call. The
// host checks each caller's permission first, and serves log itself.
func (s *Server) registerPluginMethods() {
	s.registerDecorationMethods()
	s.registerDecides()
	s.loadSteps()
	s.registerListMethods()
	s.registerInputMethods()
	s.registerPanelMethods()
	s.registerSpaceMethods()
	s.registerDeliverMethods()
	m := s.pluginMethods
	m["tabs/list"] = func(c plugin.Caller, _ json.RawMessage) (any, error) {
		out := []pluginTab{}
		list := s.tabs.List()
		number := numberingOf(list, s.projects())
		for _, tab := range barTabs(slices.Clone(list)) {
			out = append(out, s.pluginRecord(tab.Record, number(tab.Record.ID), list, c.Plugin))
		}
		return out, nil
	}
	m["tab/get"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p tabParam
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		tab, n, err := s.barTab(p.Tab)
		if err != nil {
			return nil, err
		}
		return s.pluginRecord(tab.Record, n, s.tabs.List(), c.Plugin), nil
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
	m["tab/links"] = func(_ plugin.Caller, raw json.RawMessage) (any, error) {
		var p tabParam
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		tab, _, err := s.barTab(p.Tab)
		if err != nil {
			return nil, err
		}
		return map[string][]tabLink{"links": tabLinks(tab.Term)}, nil
	}
	m["tab/open"] = func(c plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Kind   string         `json:"kind"`
			Cwd    string         `json:"cwd"`
			Name   string         `json:"name"`
			Argv   []string       `json:"argv"`
			Prompt string         `json:"prompt"`
			Resume string         `json:"resume"`
			Group  string         `json:"group"`
			After  string         `json:"after"`
			First  bool           `json:"first"`
			Claude *claudeOptions `json:"claude"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		typed := s.lastTyped(c.Plugin)
		if p.Claude != nil {
			p.Claude.AppendSystemPrompt = unseen.SaidBut(p.Claude.AppendSystemPrompt, typed...)
		}
		claudeArgs, err := p.Claude.args()
		if err != nil {
			return nil, err
		}
		switch {
		case p.Claude != nil && p.Kind != "claude":
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "only a claude tab takes claude options"}
		case p.Kind != "shell" && p.Kind != "claude" && p.Kind != "command":
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("kind %q: want shell, claude or command", p.Kind)}
		case p.Kind == "command" && len(p.Argv) == 0:
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "a command tab needs argv"}
		case argvHides(p.Argv) != nil:
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: argvHides(p.Argv).Error()}
		case p.Resume != "" && p.Kind != "claude":
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: "only a claude tab can resume a session"}
		case p.Resume != "" && !plainSessionID(p.Resume):
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("resume %q: want a session id (letters, digits and -, not starting with -)", p.Resume)}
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
			Prompt: p.Prompt, Typed: typed, Resume: p.Resume, Argv: p.Argv, Group: claude.OneLine(p.Group), ClaudeArgs: claudeArgs, First: p.First})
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
			Note     *string `json:"note"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if p.Note != nil && *p.Note != "" && !noteIDPattern.MatchString(*p.Note) {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("note %q: want a note id, YYYYMMDD-xxxx", *p.Note)}
		}
		if _, _, err := s.barTab(p.Tab); err != nil {
			return nil, err
		}
		if p.Note != nil {
			s.tabs.attachNote(p.Tab, *p.Note)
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
			As    string `json:"as"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if p.Call == 0 && slices.Contains(c.Granted, "tabs.type") {
			return s.askToType(c.Plugin, p.As, p.Tab, p.Text, p.Enter)
		}
		if !slices.Contains(c.Granted, "tabs.input") {
			return nil, &plugin.Error{Code: plugin.CodeNotPermitted, Message: "tab/send needs the tabs.input permission"}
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
		if err := s.typeFor(call.From, p.Tab, p.Text, p.Enter); err != nil {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: err.Error()}
		}
		return nil, nil
	}
	m["tab/goto"] = func(_ plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			tabParam
			Ask string `json:"ask"` // what it's for (see askFor)
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if p.Tab == "" && p.Ask != "" {
			return nil, s.goToFor("", p.Ask) // nothing came of it
		}
		if _, _, err := s.barTab(p.Tab); err != nil {
			return nil, err
		}
		if err := s.goToFor(p.Tab, p.Ask); err != nil {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: err.Error()}
		}
		return nil, nil
	}
	m["tab/notes"] = func(_ plugin.Caller, raw json.RawMessage) (any, error) {
		var p tabParam
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		tab := s.toldTab(p.Tab)
		if _, _, err := s.barTab(tab); err != nil {
			return nil, err
		}
		path, err := s.notesPath(tab)
		if err != nil {
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: err.Error()}
		}
		return map[string]string{"path": path}, nil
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
			where := fmt.Sprint(n)
			if name := s.projectName(tab.Record.ProjectID); name != "" {
				where += " in " + name
			}
			return nil, &plugin.Error{Code: plugin.CodeRefused, Message: fmt.Sprintf("tab %s wasn't opened by this plugin", where)}
		}
		s.closeSoon(p.Tab, "closed by the "+c.Plugin+" plugin", nil, false, nil)
		return nil, nil
	}
}

// claudeOptions are tab/open's options for a Claude tab.
type claudeOptions struct {
	AppendSystemPrompt string   `json:"appendSystemPrompt"`
	AddDirs            []string `json:"addDirs"`
	Model              string   `json:"model"`
}

// args is o on claude's command line, or -32602 for a folder that isn't
// absolute or a model that isn't a plain name.
func (o *claudeOptions) args() ([]string, error) {
	if o == nil {
		return nil, nil
	}
	var out []string
	if o.AppendSystemPrompt != "" {
		// One item, so a prompt starting with - can't be read as an option.
		out = append(out, "--append-system-prompt="+o.AppendSystemPrompt)
	}
	for _, d := range o.AddDirs {
		if !filepath.IsAbs(d) {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("addDirs %q: want an absolute folder", d)}
		}
		out = append(out, "--add-dir", d)
	}
	if o.Model != "" {
		if !modelPattern.MatchString(o.Model) {
			return nil, &plugin.Error{Code: plugin.CodeBadParams, Message: fmt.Sprintf("model %q: want letters, digits, - and ., not starting with -", o.Model)}
		}
		out = append(out, "--model", o.Model)
	}
	return out, nil
}

// modelPattern is a model name claude can only read as one: letters,
// digits, - and ., not an option.
var modelPattern = regexp.MustCompile(`^[A-Za-z0-9.][A-Za-z0-9.-]*$`)

// noteIDPattern is a note id, YYYYMMDD-xxxx, as newNoteID makes them.
var noteIDPattern = regexp.MustCompile(`^[0-9]{8}-[a-z0-9]{4}$`)

// plainSessionID says whether id can only be read as a Claude session id
// on a command line: letters, digits and -, and not an option.
func plainSessionID(id string) bool {
	if id == "" || id[0] == '-' {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// panelState is one panel as one window last said it was: docked there,
// and with the keys. tab is the panel tab the window was given for it, and
// plugin whose panel it is; both "" until it has been.
type panelState struct {
	open, focused bool
	tab, plugin   string
}

// possessive is "Fake's" and "Decisions'".
func possessive(name string) string {
	if strings.HasSuffix(name, "s") {
		return name + "'"
	}
	return name + "'s"
}

// manifestName is m's name, as the strip says it.
func manifestName(m *plugin.Manifest) string {
	if m.Name != "" {
		return m.Name
	}
	return m.ID
}

// pluginsMessage is what the plugins add, for a window: every accepted
// plugin's commands (stopped when it has stopped), keys, panels (each with
// its tab once it has one), spaces, lists, selections and settings.
func (s *Server) pluginsMessage() protocol.Message {
	panelTab := map[string]string{}
	for _, tab := range s.tabs.List() {
		if of := tab.Record.PanelOf; of != "" {
			panelTab[of] = tab.Record.ID
		}
	}
	info := &protocol.PluginsInfo{}
	for _, p := range s.host.Catalogue().Plugins {
		id, name := p.Manifest.ID, manifestName(p.Manifest)
		info.Installed = append(info.Installed, protocol.PluginName{ID: id, Name: pluginText(name), About: pluginText(p.Manifest.Description)})
		st, _ := s.host.State(id)
		when := map[string][]string{}
		for _, c := range p.Commands {
			when[c.ID] = c.When
			info.Commands = append(info.Commands, protocol.PluginCommand{ID: c.ID, Title: pluginText(c.Title),
				When: slices.Clone([]string(c.When)), Panel: c.Panel, Space: c.Space, List: c.List, Typed: pluginText(c.Typed), Plugin: id, PluginName: name,
				Builtin: p.Builtin, Stopped: st == plugin.StateStopped})
		}
		for _, k := range p.Keys {
			w := slices.Clone([]string(k.When))
			for _, c := range when[k.Command] {
				if !slices.Contains(w, c) {
					w = append(w, c)
				}
			}
			info.Keys = append(info.Keys, protocol.PluginKey{Key: k.Key, Command: k.Command, When: w, Group: k.Group, Label: pluginText(k.Label)})
		}
		for _, pn := range p.Panels {
			info.Panels = append(info.Panels, protocol.PluginPanel{ID: pn.ID, Title: pluginText(pn.Title), Width: pn.Width, Dock: dockOf(pn),
				Plugin: id, PluginName: name, Tab: panelTab[panelOf(id, pn.ID, "")]})
		}
		for _, sp := range p.Spaces {
			info.Spaces = append(info.Spaces, protocol.PluginSpace{ID: sp.ID, Title: pluginText(sp.Title), Icon: sp.Icon,
				Kind: sp.Kind, Width: sp.Width, Height: sp.Height, Scope: sp.Scope, Plugin: id})
		}
		for _, l := range p.Lists {
			pl := protocol.PluginList{ID: l.ID, Title: pluginText(l.Title), Empty: pluginText(l.Empty), MarkKey: l.MarkKey}
			for _, k := range l.Keys {
				pl.Keys = append(pl.Keys, protocol.PluginListKey{Key: k.Key, Label: pluginText(k.Label), Stay: k.Stay})
			}
			pl.Filter = l.Filter
			for _, g := range l.Groups {
				pl.Groups = append(pl.Groups, protocol.PluginListGroup{ID: g.ID, Label: pluginText(g.Label)})
			}
			info.Lists = append(info.Lists, pl)
		}
		for _, sel := range p.Selections {
			info.Selections = append(info.Selections, protocol.PluginSelection{Key: sel.Key, Command: sel.Command, Label: pluginText(sel.Label)})
		}
		for _, set := range p.Manifest.Settings {
			info.Settings = append(info.Settings, protocol.PluginSetting{Plugin: id, Key: set.Key, Title: pluginText(set.Title),
				About: pluginProse(set.About), Type: set.Type, Choices: slices.Clone(set.Choices), Min: set.Min, Max: set.Max, Default: set.Default, Shown: set.Shown, Runs: set.Runs})
		}
	}
	return protocol.Message{Type: protocol.TypePlugins, Plugins: info}
}

// sendPluginsTo sends each of clients what the plugins add as it is now.
func (s *Server) sendPluginsTo(clients []*client) {
	s.pluginsMu.Lock()
	defer s.pluginsMu.Unlock()
	msg := s.pluginsMessage()
	for _, c := range clients {
		c.sendReplacing(msg)
	}
}

// pluginsChanged is the host's Changed: the catalogue or a plugin's state
// changed. Panels and space tabs whose plugin has gone are closed, and
// every window is sent the plugins again.
func (s *Server) pluginsChanged() {
	s.catalogueLoaded.Store(true)
	s.closeStrayPanels()
	s.closeStraySpaces()
	s.sendPluginsTo(s.clientsNow())
	s.startedShown()
}

// closeStrayPanels closes every panel tab whose plugin isn't in the
// catalogue (removed, turned off or refused), or no longer declares that
// panel (an update dropped it, or changed whether it runs per window), and
// every per-window panel tab whose window isn't open or that runs another
// program than its plugin's (see closeStraySpaces), once plugins have been
// loaded.
func (s *Server) closeStrayPanels() {
	if !s.pluginsLoaded.Load() {
		return
	}
	cat := s.host.Catalogue()
	// Tabs before windows, so every tab listed belongs to a window that had
	// already connected: one that connects now isn't taken for gone.
	tabs := s.tabs.List()
	windows := map[string]bool{}
	for _, c := range s.clientsNow() {
		windows[c.name] = true
	}
	for _, tab := range tabs {
		of := tab.Record.PanelOf
		if of == "" {
			continue
		}
		id, panel, window := splitPanelOf(of)
		if p := cat.Find(id); p != nil && slices.ContainsFunc(p.Panels, func(pn plugin.Panel) bool {
			return pn.ID == panel && pn.PerWindow == (window != "") && (!pn.PerWindow || slices.Equal(tab.Record.Argv, p.Manifest.Argv(pn.Command)))
		}) && (window == "" || windows[window]) {
			continue
		}
		s.closePanelTab(tab.Record.ID)
	}
}

// panelOf is a panel tab's PanelOf: "<plugin id>/<panel id>", with
// "@<window name>" added for a panel run once per window.
func panelOf(plugin, panel, window string) string {
	of := plugin + "/" + panel
	if window != "" {
		of += "@" + window
	}
	return of
}

// splitPanelOf is the plugin, panel and window (or "") of a PanelOf.
func splitPanelOf(of string) (plugin, panel, window string) {
	plugin, rest, _ := strings.Cut(of, "/")
	panel, window, _ = strings.Cut(rest, "@")
	return plugin, panel, window
}

// closePanelTab closes a panel's tab on purpose, so no window is told its
// program exited.
func (s *Server) closePanelTab(id string) {
	s.mu.Lock()
	s.closingPanels[id] = true
	s.mu.Unlock()
	// Close writes to the holder, which a stuck program may not read.
	go s.tabs.Close(id)
}

// tellPanel sends plugin id one of its panel notifications. One the plugin
// can't take (it has stopped or gone) is logged and dropped.
func (s *Server) tellPanel(id, method string, params map[string]any) {
	if err := s.host.Send(id, method, params); err != nil {
		log.Printf("server: plugin %s wasn't sent %s: %v", id, method, err)
	}
}

// panelEvent deals with a panel tab being added, given the tabs listed: it
// changes what the plugins message says, and one whose plugin has gone is
// closed.
func (s *Server) panelEvent(e Event, list []*Tab) {
	if e.Kind == EventAdded && slices.ContainsFunc(list, func(tab *Tab) bool {
		return tab.Record.ID == e.Tab && tab.Record.PanelOf != ""
	}) {
		s.closeStrayPanels()
		s.sendPluginsTo(s.clientsNow())
	}
}

// panelGone undocks the panel whose tab id has gone, in every window that
// was given that tab for it, and tells its plugin. Unless the server closed it, the windows
// are told its program exited.
func (s *Server) panelGone(id string) {
	pluginID, panelID := "", ""
	s.mu.Lock()
	onPurpose := s.closingPanels[id]
	delete(s.closingPanels, id)
	var windows []*client
	for c, panels := range s.docked {
		for name, st := range panels {
			if st.open && st.tab == id {
				pluginID, panelID = st.plugin, name
				delete(panels, name)
				windows = append(windows, c)
			}
		}
	}
	s.mu.Unlock()
	line := possessive(s.pluginName(pluginID)) + " panel exited"
	for _, c := range windows {
		c.send(protocol.Message{Type: protocol.TypePanel, Name: panelID, Exited: !onPurpose})
		if !onPurpose {
			c.send(protocol.Message{Type: protocol.TypeInfo, Text: line})
		}
		s.tellPanel(pluginID, "panel/closed", map[string]any{"panel": panelID, "window": c.name})
	}
}

// panel is window c's state for one panel (a panel message). The plugin
// hears what changed: panel/opened, panel/closed or panel/focused. A panel
// opened here starts its tab if it isn't running, and the window is sent
// the tab once there is one. A per-window panel closed here has its tab
// closed.
func (c *client) panel(m protocol.Message) {
	s := c.srv
	p, pn, ok := s.host.Catalogue().Panel(m.Name)
	if !ok {
		c.fail(m.ID, fmt.Sprintf("no plugin has the panel %q", m.Name))
		return
	}
	// Not counted as A using the window: the app also reports changes the
	// server or a plugin made, and keys and clicks already count.
	now := panelState{open: m.Open, focused: m.Open && m.Focus}
	s.mu.Lock()
	if !s.clients[c] {
		s.mu.Unlock()
		return
	}
	was := s.docked[c][m.Name]
	if now.open {
		if s.docked[c] == nil {
			s.docked[c] = map[string]panelState{}
		}
		now.tab, now.plugin = was.tab, was.plugin
		s.docked[c][m.Name] = now
	} else {
		delete(s.docked[c], m.Name)
	}
	closing := ""
	if pn.PerWindow && was.open && !now.open && was.tab != "" {
		// Marked before the lock goes, so docking it again waits for a new one.
		closing = was.tab
		s.closingPanels[closing] = true
	}
	s.mu.Unlock()
	if closing != "" {
		s.closePanelTab(closing)
	}

	id := p.Manifest.ID
	switch {
	case now.open && !was.open:
		s.tellPanel(id, "panel/opened", map[string]any{"panel": m.Name, "tab": s.toldTab(c.onNow()), "window": c.name})
	case !now.open && was.open:
		s.tellPanel(id, "panel/closed", map[string]any{"panel": m.Name, "window": c.name})
	}
	if now.open && now.focused != was.focused {
		s.tellPanel(id, "panel/focused", map[string]any{"panel": m.Name, "window": c.name, "focused": now.focused})
	}
	if now.open && !was.open {
		// Starting a holder takes a moment: never on the reader.
		go s.startPanel(c, p.Manifest, pn, m.Before)
	}
}

// panelWait is how often startPanel looks again for a panel whose record
// Start hasn't reached yet.
const panelWait = 50 * time.Millisecond

// startPanel finds panel pn's tab, starting it when it isn't running, and
// sends window c the panel with its tab while c still docks it. A panel
// still being brought back by Start is waited for rather than started a
// second time. A per-window panel's tab is c's own, so one c stopped
// docking (or c closed) while it started is closed. before is the tab it had
// with the last server, "" for none.
func (s *Server) startPanel(c *client, m *plugin.Manifest, pn plugin.Panel, before string) {
	window := ""
	if pn.PerWindow {
		window = c.name
	}
	tab, err := s.panelTab(m, pn, window, before)
	s.mu.Lock()
	st, open := s.docked[c][pn.ID]
	closing := !open && err == nil && window != ""
	switch {
	case closing:
		s.closingPanels[tab.Record.ID] = true
	case !open:
	case err != nil:
		delete(s.docked[c], pn.ID)
	default:
		st.tab, st.plugin = tab.Record.ID, m.ID
		s.docked[c][pn.ID] = st
	}
	s.mu.Unlock()
	switch {
	case closing:
		s.closePanelTab(tab.Record.ID)
	case !open:
	case err != nil:
		log.Printf("server: panel %s/%s couldn't be started: %v", m.ID, pn.ID, err)
		c.send(protocol.Message{Type: protocol.TypePanel, Name: pn.ID})
		c.send(protocol.Message{Type: protocol.TypeError, Text: fmt.Sprintf("%s panel couldn't start: %v", possessive(manifestName(m)), err)})
		s.tellPanel(m.ID, "panel/closed", map[string]any{"panel": pn.ID, "window": c.name})
	case s.tabs.Get(tab.Record.ID) == nil:
		// It went before the window was given it, so panelGone may not
		// have seen the window: undock it here, unless that has.
		s.panelGone(tab.Record.ID)
	default:
		c.send(protocol.Message{Type: protocol.TypePanel, Name: pn.ID, Open: true, Focus: st.focused, Tab: tab.Record.ID, Started: true})
	}
}

// panelTab is panel pn's tab for window (its name for a per-window panel,
// "" for one shared by every window), started if it isn't running. One
// panel tab is started at a time, so two windows docking a shared panel at
// once share one. One the server is closing is waited for and replaced. A
// per-window one's program is told before, the tab the window had it in with
// the last server, and is always a new one then.
func (s *Server) panelTab(m *plugin.Manifest, pn plugin.Panel, window, before string) (*Tab, error) {
	of := panelOf(m.ID, pn.ID, window)
	for {
		s.panelMu.Lock()
		tab, where := s.tabs.findPanel(of)
		if where == panelListed {
			s.mu.Lock()
			if s.closingPanels[tab.Record.ID] {
				where = panelPending
			}
			s.mu.Unlock()
		}
		if where == panelListed && window != "" && before != "" {
			// Another window had the name with the last server, or this one did and
			// its program is the old build's.
			s.panelMu.Unlock()
			s.closePanelTab(tab.Record.ID)
			continue
		}
		switch where {
		case panelListed:
			s.panelMu.Unlock()
			return tab, nil
		case panelHeldAside:
			s.panelMu.Unlock()
			return nil, errors.New("it is running but can't be reached")
		case panelPending:
			s.panelMu.Unlock()
			select {
			case <-s.done:
				return nil, errStopping
			case <-time.After(panelWait):
			}
			continue
		}
		env, err := pluginEnv(m)
		if err != nil {
			s.panelMu.Unlock()
			return nil, err
		}
		env = append(env, "INOUT_PANEL_ID="+pn.ID)
		if window != "" {
			env = append(env, "INOUT_PANEL_WINDOW="+window)
			if validPinID(before) { // a tab's id has the same form
				env = append(env, "INOUT_PANEL_BEFORE="+before)
			}
		}
		tab, err = s.tabs.OpenPanel(of, m.Dir, m.Argv(pn.Command), env, pluginText(pn.Title))
		s.panelMu.Unlock()
		return tab, err
	}
}

// pluginEnv is what plugin m's panels and space tabs are run with besides
// a tab's own variables: the four plugin variables and InOut's theme
// colours. Its data folder is made if it isn't there.
func pluginEnv(m *plugin.Manifest) ([]string, error) {
	data := paths.PluginData(m.ID)
	if err := os.MkdirAll(data, 0o755); err != nil {
		return nil, err
	}
	return append([]string{
		"INOUT_PLUGIN_ID=" + m.ID,
		"INOUT_PLUGIN_DIR=" + m.Dir,
		"INOUT_PLUGIN_DATA=" + data,
		"INOUT_PLUGIN_API=" + strconv.Itoa(plugin.APILevel),
		// Where the person's own settings are (vim, say), to be read as
		// they change.
		"INOUT_SETTINGS=" + paths.Settings(),
	}, theme.Env(theme.Current())...), nil
}

// windowGone tells the plugins of each panel window c docked that it
// closed there, as the window has gone, and closes c's per-window panel
// tabs. Once the server is closing (it drops every window) they are left
// alone, and the next server closes any whose window doesn't come back.
func (s *Server) windowGone(c *client, panels map[string]panelState) {
	select {
	case <-s.done:
	default:
		for _, tab := range s.tabs.List() {
			if _, _, window := splitPanelOf(tab.Record.PanelOf); window == c.name {
				s.closePanelTab(tab.Record.ID)
			}
		}
	}
	if len(panels) == 0 || s.host.Closed() {
		return // a stopped host has nothing to tell
	}
	cat := s.host.Catalogue()
	for id, st := range panels {
		if p, _, ok := cat.Panel(id); ok && st.open {
			s.tellPanel(p.Manifest.ID, "panel/closed", map[string]any{"panel": id, "window": c.name})
		}
	}
}

// showPanel sends the window A last typed in (w, or the last used when nil)
// panel id's new state, for a
// plugin's panel/show, panel/hide or panel/focus. The window docks,
// undocks or focuses it and says so with a panel message of its own, which
// is when the plugin hears of it.
func (s *Server) showPanel(w *client, id string, open, focus bool) error {
	if w == nil {
		w = s.lastUsed()
	}
	if w == nil {
		return &plugin.Error{Code: plugin.CodeRefused, Message: "no InOut window is open"}
	}
	p, pn, ok := s.host.Catalogue().Panel(id)
	if !ok {
		return &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no panel %q", id)}
	}
	window := ""
	if pn.PerWindow {
		window = w.name
	}
	msg := protocol.Message{Type: protocol.TypePanel, Name: id, Open: open, Focus: open && focus}
	if tab, where := s.tabs.findPanel(panelOf(p.Manifest.ID, id, window)); where == panelListed {
		msg.Tab = tab.Record.ID
	}
	w.send(msg)
	return nil
}

// registerPanelMethods adds panel/show, panel/hide and panel/focus. The
// host has already checked the panel is the caller's own.
func (s *Server) registerPanelMethods() {
	m := s.pluginMethods
	// dock/size and dock/leave are a strip's own asks of one window: how many
	// rows it wants under the terminal, and the keys handed back. The window
	// has the last word on the rows.
	dock := func(leave bool) func(plugin.Caller, json.RawMessage) (any, error) {
		return func(_ plugin.Caller, raw json.RawMessage) (any, error) {
			var p struct {
				Panel  string `json:"panel"`
				Window string `json:"window"`
				Rows   int    `json:"rows"`
				Focus  bool   `json:"focus"`
				Keep   bool   `json:"keep"`
				Tab    string `json:"tab"`
				Why    string `json:"why"`
			}
			if err := pluginParams(raw, &p); err != nil {
				return nil, err
			}
			for _, c := range s.clientsNow() {
				if c.name == p.Window {
					c.send(protocol.Message{Type: protocol.TypeDock, Name: p.Panel, Rows: max(p.Rows, 0), Leave: leave, Text: pluginText(unseen.Said(p.Why)), Focus: p.Focus, Keep: p.Keep, Focused: p.Tab})
					return nil, nil
				}
			}
			return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no window is called %s", p.Window)}
		}
	}
	m["dock/card"] = func(_ plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Panel  string `json:"panel"`
			Window string `json:"window"`
			Text   string `json:"text"`
			Tab    string `json:"tab"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		for _, c := range s.clientsNow() {
			if c.name == p.Window {
				c.send(protocol.Message{Type: protocol.TypeDock, Name: p.Panel, Card: true, Text: pluginText2(p.Text), Focused: p.Tab})
				return nil, nil
			}
		}
		return nil, &plugin.Error{Code: plugin.CodeNoSuchThing, Message: fmt.Sprintf("no window is called %s", p.Window)}
	}
	m["dock/size"] = dock(false)
	m["dock/leave"] = dock(true)
	m["panel/show"] = func(_ plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Panel string `json:"panel"`
			Focus bool   `json:"focus"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		return nil, s.showPanel(nil, p.Panel, true, p.Focus)
	}
	m["panel/hide"] = func(_ plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Panel string `json:"panel"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		return nil, s.showPanel(nil, p.Panel, false, false)
	}
	m["panel/focus"] = func(_ plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Panel   string `json:"panel"`
			Focused bool   `json:"focused"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		w := s.lastUsed()
		docked := false
		if w != nil {
			s.mu.Lock()
			docked = s.docked[w][p.Panel].open
			s.mu.Unlock()
		}
		// Giving a panel the keys docks it; taking them from one that isn't
		// docked leaves it as it is.
		if !docked && !p.Focused {
			return nil, nil
		}
		return nil, s.showPanel(w, p.Panel, true, p.Focused)
	}
}

// command runs a plugin's command for window c (a command message): its
// plugin is sent command/run, starting it if need be. A stopped plugin's
// line goes to the window's strip instead. A command from a copy mode
// selection key has text and source too.
func (c *client) command(m protocol.Message) {
	s := c.srv
	p, cmd, ok := s.host.Catalogue().Command(m.Name)
	switch {
	case !ok:
		c.fail(m.ID, fmt.Sprintf("no plugin has the command %q", m.Name))
		return
	// A strip is the window's to show: its command is the plugin's to
	// answer, as any other.
	case cmd.Panel != "" && !slices.ContainsFunc(p.Manifest.Panels, func(pn plugin.Panel) bool { return pn.ID == cmd.Panel && dockOf(pn) == "below" }):
		c.fail(m.ID, fmt.Sprintf("%s shows a panel: send a panel message for %s", m.Name, cmd.Panel))
		return
	case cmd.Space != "":
		c.fail(m.ID, fmt.Sprintf("%s opens a space tab: send a new message for %s", m.Name, cmd.Space))
		return
	}
	s.used(c) // A ran it here
	// Plugins know a float as its tab.
	params := map[string]any{"command": cmd.ID, "tab": s.toldTab(m.Tab), "window": c.name}
	if m.Text != "" {
		params["text"] = m.Text
		if m.Source == "" { // typed in the palette. With one it was selected or suggested
			s.keepTyped(p.Manifest.ID, strings.TrimSpace(m.Text)) // before it can use it
		}
	}
	if m.Source != "" {
		params["source"] = m.Source
	}
	if m.ID != "" {
		params["ask"] = c.askFor(m.ID)
	}
	if err := s.host.Send(p.Manifest.ID, "command/run", params); err != nil {
		if m.ID != "" {
			c.fail(m.ID, err.Error())
			return
		}
		c.send(protocol.Message{Type: protocol.TypeInfo, Tab: m.Tab, Text: err.Error()})
	}
}

// dockOf is "below" for a strip under the terminal, "" for a float.
func dockOf(pn plugin.Panel) string {
	if pn.Dock == "below" {
		return "below"
	}
	return ""
}

// pluginText2 is a card's text: lines kept, each made plain as pluginText does.
func pluginText2(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = pluginText(l)
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}
