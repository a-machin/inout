package server

// This file is a session asking the user something in the reply that ends its
// turn, by claude.AsksInChat: it needs the user until a prompt answers it or it's
// settled in a plugin. It reads the reply the Stop hook hands over and nothing
// else, and asks no model.

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/plugin"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// chatAsk is whose call a question in chat is, in waitsNews.
const chatAsk = "chat"

// Vars so tests can shorten them.
var (
	// stopHooksWait is how much longer than its longest timeout the plugins'
	// Stop hooks are waited for: they run beside InOut's own, and one may send
	// Claude back.
	stopHooksWait = time.Second
	// sentBackFor is how long a session a hook has sent back may do nothing
	// before it counts as finished after all.
	sentBackFor = goesOnFor
	// questionWait is how long a plugin has to say a question is its own.
	questionWait = 2 * time.Second
)

// stopSaid is how the plugins' Stop hooks took each tab's last reply that asks
// something, for whichever of the two hooks comes second.
type stopSaid struct {
	mu    sync.Mutex
	last  map[string]stopTook
	moved chan struct{} // closed and made again as last changes
}

// stopTook is which reply, by its key, and whether Claude was sent back.
type stopTook struct {
	key  string
	kept bool
}

func (w *stopSaid) put(tab string, t stopTook) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last == nil {
		w.last = map[string]stopTook{}
	}
	w.last[tab] = t
	if w.moved != nil {
		close(w.moved)
		w.moved = nil
	}
}

// take waits up to d for how the hooks took the reply key in tab, and forgets
// it. With no answer by then Claude wasn't sent back.
func (w *stopSaid) take(tab, key string, d time.Duration) (kept bool) {
	late := time.After(d)
	for {
		w.mu.Lock()
		if t, ok := w.last[tab]; ok && t.key == key {
			delete(w.last, tab)
			w.mu.Unlock()
			return t.kept
		}
		if w.moved == nil {
			w.moved = make(chan struct{})
		}
		moved := w.moved
		w.mu.Unlock()
		select {
		case <-moved:
		case <-late:
			return false
		}
	}
}

func (w *stopSaid) forget(tab string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.last, tab)
}

// stopHooksFor is how long the plugins' Stop hooks may take, 0 with none.
func (s *Server) stopHooksFor() time.Duration {
	most := time.Duration(0)
	for _, p := range s.host.Catalogue().Plugins {
		if !p.Installed.Enabled || p.Builtin || !slices.Contains(p.Installed.Granted, "claude.hooks") {
			continue
		}
		for _, h := range p.Manifest.ClaudeHooks {
			if h.Event == "Stop" {
				most = max(most, time.Duration(h.Timeout)*time.Second+stopHooksWait)
			}
		}
	}
	return most
}

// cleanInChat has what e's reply asks as a flag's line, less any secret in it.
func cleanInChat(e *claude.Event) {
	if e.InChat == nil {
		return
	}
	asked := *e.InChat
	if asked.Question = claude.FlagLine(record.Redact(asked.Question)); asked.Question == "" {
		e.InChat = nil
		return
	}
	e.InChat = &asked
}

// askedInChat settles whether tab's session, whose turn has just ended with
// Stop e, needs the user for what its reply asks. Not when a plugin's hook has
// sent it back, nor when a plugin has the question. It waits for both, so never
// on the hook's own time. Anything else that has Claude go on, such as text
// InOut gives it as it stops, isn't an answer.
func (s *Server) askedInChat(tab string, e claude.Event) {
	r, ok := s.tabs.listedRecord(tab)
	if e.InChat == nil || !ok || r.Claude == nil || r.Claude.PendingKey != e.InChat.Key {
		return
	}
	at := r.Claude.PendingAt
	if d := s.stopHooksFor(); d > 0 && s.stopSaid.take(tab, e.InChat.Key, d) {
		s.sentBack(tab, at)
		return
	}
	asks := r.PanelOf == "" && !s.pluginHas(r, e)
	after, ok := s.tabs.changeClaude(tab, func(c *claude.Session) bool {
		if !c.PendingAt.Equal(at) {
			return false // answered, settled or asked something else meanwhile
		}
		if asks {
			c.Ask(time.Now())
		} else {
			key := c.PendingKey
			c.Pending, c.PendingAt, c.PendingKey = "", time.Time{}, ""
			c.AskedKey = key
		}
		return true
	})
	if !ok {
		return
	}
	if asks {
		s.bringBackKept(after.ProjectID)
		s.askedNews(tab, after)
	} else if after.Claude.State == claude.Done {
		s.tabs.tell(tab, newsDone, after)
	}
}

// sentBack drops what tab's session asked at the Stop that came at, as a hook
// has sent it back. Until it does something it isn't said to have finished.
func (s *Server) sentBack(tab string, at time.Time) {
	stopped := false
	_, ok := s.tabs.changeClaude(tab, func(c *claude.Session) bool {
		if !c.PendingAt.Equal(at) {
			return false
		}
		c.Pending, c.PendingAt, c.PendingKey = "", time.Time{}, ""
		if stopped = c.State == claude.Done; stopped {
			c.SentBack = at
		}
		return true
	})
	if !ok || !stopped {
		return
	}
	select {
	case <-time.After(sentBackFor):
	case <-s.done:
		return
	}
	if after, ok := s.tabs.changeClaude(tab, func(c *claude.Session) bool {
		is := c.SentBack.Equal(at)
		c.SentBack = time.Time{}
		return is
	}); ok && after.Claude.State == claude.Done {
		s.tabs.tell(tab, newsDone, after)
	}
}

// pluginHas asks the plugins that answer claude/question whether what r's
// session asked is one of theirs. One that doesn't answer in time hasn't it.
func (s *Server) pluginHas(r store.TabRecord, e claude.Event) bool {
	ids := s.host.Answering("claude/question")
	if len(ids) == 0 {
		return false
	}
	p := struct {
		Tab        string `json:"tab"`
		Session    string `json:"session"`
		Cwd        string `json:"cwd"`
		Transcript string `json:"transcriptPath"`
		Prompt     string `json:"promptId,omitempty"`
		Question   string `json:"question"`
		End        string `json:"replyEnd"`
		Float      string `json:"float,omitempty"`
	}{r.ID, r.Claude.ID, r.Cwd, r.Claude.Transcript, e.InChat.Prompt, e.InChat.Question, e.InChat.End, ""}
	if e.Cwd != "" {
		p.Cwd = e.Cwd
	}
	if r.InFloat() {
		if p.Tab, p.Float = s.standIn(r), r.ID; p.Tab == "" {
			return false
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), questionWait)
	defer cancel()
	has := make(chan bool, len(ids))
	for _, id := range ids {
		go func() {
			var a struct {
				Taken bool `json:"taken"`
			}
			res, err := s.host.Request(ctx, id, "claude/question", p)
			has <- err == nil && json.Unmarshal(res, &a) == nil && a.Taken
		}()
	}
	for range ids {
		if <-has {
			return true
		}
	}
	return false
}

// changeClaude has change alter a copy of tab id's Claude, and gives the record
// after. ok is false with no Claude there or when change says it changed nothing.
func (ts *Tabs) changeClaude(id string, change func(*claude.Session) bool) (after store.TabRecord, ok bool) {
	ts.update(id, func(r *store.TabRecord) bool {
		if r.Claude == nil {
			return false
		}
		next := *r.Claude // Get hands out the pointer
		next.Prompts = slices.Clone(next.Prompts)
		if !change(&next) {
			return false
		}
		r.Claude = &next
		after, ok = cloneRecord(*r), true
		return true
	})
	return after, ok
}

// shownState is what c does and asks as a window is told it.
func shownState(c *claude.Session) (state, asks string) {
	st, asks := c.Shows()
	return string(st), asks
}

// askedNews tells the user that the session in tab id asked them something in
// chat, as claudeNews does of what else it did, once for each question.
func (s *Server) askedNews(id string, r store.TabRecord) {
	if _, ok := s.tabs.changeClaude(id, func(c *claude.Session) bool {
		is := !c.AskedTold && c.Asked == r.Claude.Asked
		c.AskedTold = true
		return is
	}); !ok {
		return
	}
	tab, about := s.lookTab(id), id
	if r.Space != "" {
		about = tab
	}
	name, emoji, project := r.Name, r.Emoji, r.ProjectID
	if owner := s.tabs.Get(r.FloatOf); owner != nil {
		if project == "" {
			project = owner.Record.ProjectID
		}
		if r.Space != "" {
			name, emoji = owner.Record.Name, owner.Record.Emoji
		}
	}
	s.recordEntry(protocol.Notification{Tab: about, Name: claude.OneLine(name), Emoji: emoji, Project: project,
		Kind: protocol.NotifyNeedsYou, Text: r.Claude.Asked})
	if len(s.windowsOn(tab)) == 0 {
		s.waitsNews(about, chatAsk, r.Claude.Asked)
	}
}

// untoldQuestions tells the user of what was asked as InOut stopped, before it
// could.
func (s *Server) untoldQuestions() {
	for _, t := range s.tabs.List() {
		if c := t.Record.Claude; c != nil && c.InChat() != "" && !c.AskedTold {
			s.askedNews(t.Record.ID, t.Record)
		}
	}
}

// inChatSettled takes down what the session with that id asked in chat, in tab
// or a float of it, as it has been settled elsewhere.
func (s *Server) inChatSettled(tab, session string) {
	for _, t := range s.tabs.List() {
		if r := t.Record; r.ID != tab && s.toldTab(r.ID) != tab || r.Claude == nil || session != "" && r.Claude.ID != session {
			continue
		}
		s.clearInChat(t.Record.ID)
	}
}

// clearInChat takes down what the session in tab id asked in chat, and reports
// whether there was anything.
func (s *Server) clearInChat(id string) bool {
	pending := false
	after, ok := s.tabs.changeClaude(id, func(c *claude.Session) bool {
		if c.Asked == "" && c.Pending == "" {
			return false
		}
		if pending = c.Pending != ""; pending {
			c.AskedKey = c.PendingKey
		}
		c.ClearInChat()
		return true
	})
	if !ok {
		return false
	}
	if about := s.lookTab(id); after.Space != "" {
		s.waitOver(about, chatAsk) // as askedNews has it
	} else {
		s.waitOver(id, chatAsk)
	}
	if pending && after.Claude.State == claude.Done {
		s.tabs.tell(id, newsDone, after) // it was held until this was known
	}
	return true
}

func (s *Server) registerInChat() {
	// stop-took is how the plugins' Stop hooks took a reply that asks something.
	s.calls["stop-took"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			Key  string `json:"key"`
			Kept bool   `json:"kept"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if s.tabs.Get(caller) != nil {
			s.stopSaid.put(caller, stopTook{a.Key, a.Kept})
		}
		return "ok", nil
	}
	s.pluginMethods["claude/questionSettled"] = func(_ plugin.Caller, raw json.RawMessage) (any, error) {
		var p struct {
			Tab     string `json:"tab"`
			Session string `json:"session"`
		}
		if err := pluginParams(raw, &p); err != nil {
			return nil, err
		}
		if _, _, err := s.barTab(p.Tab); err != nil {
			return nil, err
		}
		s.inChatSettled(p.Tab, p.Session)
		return struct{}{}, nil
	}
}
