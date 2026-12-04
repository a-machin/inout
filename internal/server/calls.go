package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/work"
)

// How many lines read-tab gives: readLines unless asked, never more than
// maxReadLines.
const (
	readLines    = 50
	maxReadLines = 500
)

// listedTab is one tab as whoami and list describe it. Number is its place
// in the bar, from 1; State is its Claude's (needs_you, working, done), or
// empty for a tab with no Claude.
type listedTab struct {
	ID          string `json:"id"`
	Number      int    `json:"number"`
	Name        string `json:"name"`
	Emoji       string `json:"emoji,omitempty"`
	Repo        string `json:"project,omitempty"`
	Parent      string `json:"parent,omitempty"`
	Group       string `json:"group,omitempty"`
	State       string `json:"state"`
	IdleSeconds int    `json:"idleSeconds"`
	OpenedByMe  bool   `json:"openedByMe"`
}

// updateTabArgs is what update-tab is sent: a field left out isn't
// changed. ID defaults to the caller (a float itself); Position is 1-based
// in the bar.
type updateTabArgs struct {
	ID       string  `json:"id"`
	Name     *string `json:"name"`
	Group    *string `json:"group"`
	Position int     `json:"position"`
}

// forumPending is what forum-pending answers: the posts waiting for the
// calling tab (now marked as given to it) and the name of their project.
type forumPending struct {
	Project string      `json:"project,omitempty"`
	Posts   []work.Post `json:"posts,omitempty"`
}

// registerMCPCalls adds the ops `inout mcp` uses to see and tidy tabs
// (it also uses look, offer, new-tab, goto and notes-path).
func (s *Server) registerMCPCalls() {
	s.calls["whoami"] = func(caller string, _ json.RawMessage) (any, error) {
		from, err := s.callerRecord("whoami", caller)
		if err != nil {
			return nil, err
		}
		// A float isn't in the bar: it is its tab.
		own := s.lookTab(caller)
		for _, l := range s.listed(from, time.Now()) {
			if l.ID == own {
				if c := from.Claude; c != nil && from.FloatOf != "" {
					l.State = string(c.State) // the Claude asking is the float's
				}
				return l, nil
			}
		}
		return nil, fmt.Errorf("no tab has the id %s", own)
	}
	// A Claude in a float is its owner tab's Claude, so both ops work on
	// the owner (as queued text does).
	s.calls["forum-pending"] = func(caller string, _ json.RawMessage) (any, error) {
		if _, err := s.callerRecord("forum-pending", caller); err != nil {
			return nil, err
		}
		tab := s.lookTab(caller)
		a := forumPending{Posts: s.unseenPosts(tab)}
		if len(a.Posts) > 0 {
			a.Project = s.tabs.Get(tab).Record.ProjectID
			if s.work != nil {
				if p, ok := s.work.Get(a.Project); ok && p.Name != "" {
					a.Project = p.Name
				}
			}
		}
		return a, nil
	}
	// forum-delivered is sent once the hook has printed the posts: only then
	// are they marked as given, so a fetch whose answer is lost is offered
	// again.
	s.calls["forum-delivered"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			IDs []string `json:"ids"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if _, err := s.callerRecord("forum-delivered", caller); err != nil {
			return nil, err
		}
		s.markDelivered(s.lookTab(caller), a.IDs)
		return "ok", nil
	}
	s.calls["list"] = func(caller string, _ json.RawMessage) (any, error) {
		from, err := s.callerRecord("list", caller)
		if err != nil {
			return nil, err
		}
		return s.listed(from, time.Now()), nil
	}
	s.calls["update-tab"] = func(caller string, raw json.RawMessage) (any, error) {
		var a updateTabArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if a.ID == "" {
			a.ID = caller // a float is itself, not the tab it floats over
		}
		if _, err := s.touch("update-tab", caller, a.ID); err != nil {
			return nil, err
		}
		if a.Name != nil {
			s.tabs.Rename(a.ID, claude.OneLine(*a.Name))
		}
		if a.Group != nil {
			group := claude.OneLine(*a.Group)
			s.tabs.update(a.ID, func(r *store.TabRecord) bool {
				changed := r.Group != group
				r.Group = group
				return changed
			})
		}
		if a.Position > 0 {
			s.tabs.Move(a.ID, a.Position-1)
		}
		return "ok", nil
	}
	s.calls["close-tab"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if _, err := s.touch("close-tab", caller, a.ID); err != nil {
			return nil, err
		}
		s.tabs.Close(a.ID)
		return "ok", nil
	}
	s.calls["read-tab"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			ID    string `json:"id"`
			Lines int    `json:"lines"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		tab, err := s.touch("read-tab", caller, a.ID)
		if err != nil {
			return nil, err
		}
		n := a.Lines
		if n <= 0 {
			n = readLines
		}
		return lastLines(tab.Term, min(n, maxReadLines)), nil
	}
	s.calls["send-tab"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			ID    string `json:"id"`
			Text  string `json:"text"`
			Enter bool   `json:"enter"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if _, err := s.touch("send-tab", caller, a.ID); err != nil {
			return nil, err
		}
		if !s.typeInto(a.ID, a.Text, a.Enter) {
			return nil, errors.New(notTakingInput)
		}
		return "ok", nil
	}
}

// notTakingInput is why text can't be typed into a tab.
const notTakingInput = "the tab isn't taking input"

// typeInto types text into tab id, pressing Enter after it if enter, through
// the tab's input queue so it lands in order with A's keys. It reports
// false when the tab isn't taking input.
func (s *Server) typeInto(id, text string, enter bool) bool {
	return s.input(id, "text from Claude", func(in *tabInput) {
		in.withTerm(s, func(tm *term.Term) {
			if text != "" {
				tm.Paste(text)
			}
			if enter {
				tm.SendKey(uv.Key{Code: uv.KeyEnter})
			}
		})
	})
}

// callerRecord is the record of tab caller, which op has to come from.
func (s *Server) callerRecord(op, caller string) (store.TabRecord, error) {
	if caller == "" {
		return store.TabRecord{}, fmt.Errorf("%s has to come from an InOut tab", op)
	}
	tab := s.tabs.Get(caller)
	if tab == nil {
		return store.TabRecord{}, fmt.Errorf("no tab has the id %s", caller)
	}
	return tab.Record, nil
}

// touch is tab id, when tab caller may do op to it (see mayTouch).
func (s *Server) touch(op, caller, id string) (*Tab, error) {
	from, err := s.callerRecord(op, caller)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, errors.New("no tab id given")
	}
	tab := s.tabs.Get(id)
	if tab == nil {
		return nil, fmt.Errorf("no tab has the id %s", id)
	}
	if err := mayTouch(op, from, tab.Record, s.mainOf); err != nil {
		return nil, fmt.Errorf("tab %s %w", s.numberOf(id), err)
	}
	return tab, nil
}

// mainOf is the id of project's main agent tab (Key main), "" when it has
// none.
func (s *Server) mainOf(project string) string {
	for _, tab := range s.tabs.List() {
		if r := tab.Record; r.ProjectID == project && r.Key == "main" {
			return r.ID
		}
	}
	return ""
}

// numberOf is tab id's number in the bar (a float's is its tab's), or its
// id when it isn't in the bar.
func (s *Server) numberOf(id string) string {
	id = s.lookTab(id)
	for i, tab := range barTabs(s.tabs.List()) {
		if tab.Record.ID == id {
			return fmt.Sprint(i + 1)
		}
	}
	return id
}

// barTabs is the tabs the bar shows, in its order: every listed tab but
// floats and panels.
func barTabs(list []*Tab) []*Tab {
	return slices.DeleteFunc(list, func(t *Tab) bool { return !t.Record.InBar() })
}

// listed is every tab in the bar as caller sees it at now.
func (s *Server) listed(caller store.TabRecord, now time.Time) []listedTab {
	var out []listedTab
	for i, tab := range barTabs(s.tabs.List()) {
		r := tab.Record
		l := listedTab{ID: r.ID, Number: i + 1, Name: r.Name, Emoji: r.Emoji, Repo: r.Repo,
			Parent: r.Parent, Group: r.Group, OpenedByMe: mayTouch("close-tab", caller, r, nil) == nil,
			IdleSeconds: int(max(now.Sub(tab.LastOutput), 0) / time.Second)}
		if r.Claude != nil {
			l.State = string(r.Claude.State)
		}
		out = append(out, l)
	}
	return out
}

// lastLines is the last n lines of tm's scrollback and then screen as plain
// text: a row that wraps onto the next is joined to it, trailing spaces go,
// and blank lines at the end (the screen below the cursor) are dropped.
func lastLines(tm *term.Term, n int) string {
	// One read, so the history can't move between reads.
	rows := tm.PlainLines(0, 1<<30)
	var lines []string
	var line strings.Builder
	for _, r := range rows {
		line.WriteString(r.Text)
		if !r.Wrapped {
			lines = append(lines, strings.TrimRight(line.String(), " "))
			line.Reset()
		}
	}
	if line.Len() > 0 {
		lines = append(lines, strings.TrimRight(line.String(), " "))
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines[max(len(lines)-n, 0):], "\n")
}
