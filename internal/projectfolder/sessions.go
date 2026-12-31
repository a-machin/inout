package projectfolder

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// tab is a session as InOut's records have it, with every Claude conversation
// that was in it, the newest first.
type tab struct {
	r      store.TabRecord
	at     int64 // when the record is from, in milliseconds
	closed int64 // unix seconds, 0 while it's open
	talks  []string
}

// known is the sessions InOut has a record of: a project's, and which tab and
// conversation any project has.
type known struct {
	tabs         []*tab
	byID, byTalk map[string]*tab // the project's
	any          map[string]bool // every tab and conversation there's a record of
}

func isSession(r store.TabRecord) bool {
	return r.InBar() && r.Role != roles.Harness && (r.Kind == "claude" || r.Kind == "agent" || r.Claude != nil || r.Conversation() != "")
}

func talk(r store.TabRecord) string {
	if r.Claude != nil && r.Claude.ID != "" {
		return r.Claude.ID
	}
	return r.Conversation()
}

func (s Source) sessions(project string) (known, error) {
	k := known{byID: map[string]*tab{}, byTalk: map[string]*tab{}, any: map[string]bool{}}
	add := func(r store.TabRecord, at int64, open bool) {
		id := talk(r)
		k.any[r.ID] = true
		if id != "" {
			k.any[id] = true
		}
		if r.ProjectID != project || !isSession(r) {
			return
		}
		t := k.byID[r.ID]
		switch {
		case t == nil:
			t = &tab{r: r, at: at}
			if !open {
				t.closed = at / 1000
			}
			k.byID[r.ID] = t
			k.tabs = append(k.tabs, t)
		case at > t.at && t.closed != 0:
			t.r, t.at, t.closed = r, at, at/1000
		}
		if id != "" && !slices.Contains(t.talks, id) {
			t.talks = append(t.talks, id)
			if k.byTalk[id] == nil {
				k.byTalk[id] = t
			}
		}
	}
	open, err := store.LoadTabs(filepath.Join(s.State, "tabs.json"))
	if err != nil {
		return k, fmt.Errorf("InOut's list of tabs can't be read: %w", err)
	}
	closed := filepath.Join(s.State, "tab-record.jsonl")
	if f, err := os.Open(closed); err == nil { // it says only in its log when it can't be read
		f.Close()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return k, fmt.Errorf("InOut's record of closed tabs can't be read: %w", err)
	}
	for _, r := range open {
		add(r, s.Now.UnixMilli(), true)
	}
	log := store.OpenTabLog(closed)
	entries := append(log.List(), log.Conversations()...)
	slices.SortStableFunc(entries, func(a, b store.TabEntry) int { return cmp.Compare(b.At, a.At) })
	for _, e := range entries {
		add(e.Record, e.At, false)
	}
	slices.SortStableFunc(k.tabs, func(a, b *tab) int {
		return cmp.Or(cmp.Compare(a.r.Created, b.r.Created), cmp.Compare(a.r.ID, b.r.ID))
	})
	return k, nil
}

// repo is the one most of the sessions were in.
func (k known) repo() string {
	n := map[string]int{}
	best := ""
	for _, t := range k.tabs {
		if t.r.Repo == "" {
			continue
		}
		n[t.r.Repo]++
		if n[t.r.Repo] > n[best] {
			best = t.r.Repo
		}
	}
	return best
}

// account is what a session's agent wrote of it, or InOut did.
type account struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Answer  string `json:"answer"` // InOut's, for an Ask
	Now     any    `json:"now"`    // {"text"}, or text in InOut's
	Plan    []Step `json:"plan"`
	Links   []Link `json:"links"`
}

func (a account) now() string {
	switch v := a.Now.(type) {
	case string:
		return v
	case map[string]any:
		text, _ := v["text"].(string)
		return text
	}
	return ""
}

// readAccount is the account at path, as much of it as can be read.
func readAccount(path string) (a account, ok bool) {
	data, err := readFile(path, maxData)
	if err != nil || loose(data, &a) != nil {
		return a, false
	}
	return a, true
}

// loose is json.Unmarshal that passes over a field of another type.
func loose(data []byte, v any) error {
	err := json.Unmarshal(data, v)
	var odd *json.UnmarshalTypeError
	if errors.As(err, &odd) {
		return nil
	}
	return err
}

// gatherSessions gives g its sessions and decisions.
func (s Source) gatherSessions(c *checker, g *Gathered, project string, k known, repo string) {
	var sessions []Session
	written := map[string]string{} // a conversation's account
	var files []string
	if s.Decisions != "" {
		all, _ := filepath.Glob(filepath.Join(s.Decisions, "*", "session-*.json"))
		for _, f := range all {
			id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "session-"), ".json")
			if written[id] == "" {
				written[id] = f
			}
		}
		files, _ = filepath.Glob(filepath.Join(s.Decisions, "*", "d[0-9]*.json"))
	}
	ids := map[*tab]string{}
	for _, t := range k.tabs {
		one := Session{ID: fmt.Sprintf("s%d", len(sessions)+1)}
		ids[t] = one.ID
		sessions = append(sessions, s.session(c, one, t, written))
	}
	read := make([]pluginDecision, len(files))
	var lost atomic.Int64
	atOnce(len(files), func(i int) {
		data, err := readFile(files[i], maxData)
		if errors.Is(err, fs.ErrNotExist) {
			return // gone since it was listed
		}
		if err != nil || loose(data, &read[i]) != nil || read[i].ID == "" {
			read[i] = pluginDecision{}
			lost.Add(1)
		}
	})
	if n := int(lost.Load()); n > 0 {
		c.skip(count(n, "decision")+" in the decisions folder", "can't be read, so whether this project made them isn't known")
	}
	var own []Decision
	book := s.pluginBook()
	for _, d := range read {
		if d.ID == "" || d.State == "clarity-check" {
			continue // being checked before the user sees it
		}
		t := k.byTalk[d.Session]
		if t == nil && book[d.Session].Project == project {
			own = append(own, d.decision(c, "")) // the plugin remembers what InOut has forgotten
			continue
		}
		if _, placed := book[d.Session]; t == nil && (placed || k.any[d.Session]) {
			continue // another project's, though its tab may have been in this one
		}
		if t == nil {
			t = k.byID[d.Tab]
		}
		if t == nil {
			if d.Project != "" && d.Project == repo && !k.any[d.Tab] {
				g.Unplaced++
			}
			continue
		}
		own = append(own, d.decision(c, ids[t]))
	}
	slices.SortStableFunc(own, func(a, b Decision) int { return when(a.Asked).Compare(when(b.Asked)) })
	g.Sessions, g.Decisions = sessions, own
}

// pluginBook is which project each session was in, as the decisions plugin
// keeps it.
func (s Source) pluginBook() map[string]struct{ Project string } {
	var f struct {
		Sessions map[string]struct{ Project string }
	}
	if data, err := readFile(filepath.Join(s.State, "plugin-data", "decisions", "sessions.json"), maxData); err == nil {
		_ = loose(data, &f)
	}
	return f.Sessions
}

// when is an RFC 3339 time, the first of all for one that isn't.
func when(at string) time.Time {
	t, _ := time.Parse(time.RFC3339, at)
	return t
}

func (s Source) session(c *checker, one Session, t *tab, written map[string]string) Session {
	where := "sessions/, " + strings.TrimSpace(c.text("a session's key", t.r.Key)+" "+one.ID)
	var a account
	for _, id := range t.talks {
		if got, ok := readAccount(written[id]); ok && got.Summary != "" {
			a = got
			break
		}
	}
	if a.Summary == "" && t.r.NoteID != "" && t.r.Repo != "" {
		if got, ok := readAccount(filepath.Join(t.r.Repo, ".nvim", "fterm", "notes", t.r.NoteID+".claude.json")); ok {
			a = got
			a.Summary = cmp.Or(a.Summary, a.Answer)
		}
	}
	one.Key = c.text(where, t.r.Key)
	one.Title = c.text(where, strings.TrimSpace(cmp.Or(t.r.Title, strings.TrimPrefix(t.r.Name, t.r.Key+" "), a.Title)))
	one.Role = c.text(where, t.r.Role)
	if t.r.Agent != nil {
		one.Agent = c.text(where, cmp.Or(t.r.Agent.Agent.Name(), t.r.Agent.Agent.ID()))
	}
	one.Started, one.Closed = t.r.Created, t.closed
	branch := ""
	if t.closed == 0 && t.r.Cwd != "" {
		branch = s.Branch(t.r.Cwd)
	}
	if branch == "" && t.r.Worktree != nil {
		branch = t.r.Worktree.Branch
	}
	one.Branch = c.text(where, branch)
	one.Summary, one.Now = c.text(where+", its summary", a.Summary), c.text(where+", what it was doing", a.now())
	one.Plan = steps(c, where+", its plan", a.Plan)
	odd := 0
	for _, l := range a.Links {
		if u, err := url.Parse(l.URL); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
			odd++ // a file on this computer, say
		} else {
			one.Links = append(one.Links, Link{c.text(where+", its links", l.URL), c.text(where+", its links", l.Label), c.text(where+", its links", l.State)})
		}
	}
	if odd > 0 {
		c.skip(where+", "+count(odd, "link"), "not a web address")
	}
	if t.r.AgentNotes != nil {
		one.Notes = c.texts(where+", its notes", t.r.AgentNotes.Notes)
	}
	if t.r.ClosingAnswers != nil {
		one.Closing = c.texts(where+", its closing answers", t.r.ClosingAnswers.Answers)
	}
	return one
}

func steps(c *checker, where string, all []Step) []Step {
	var out []Step
	for _, s := range all {
		out = append(out, Step{c.text(where, s.Text), c.text(where, s.Status), c.text(where, s.Note), steps(c, where, s.Steps)})
	}
	return out
}

// pluginDecision is what's read of one of the decisions plugin's files.
type pluginDecision struct {
	ID, Title, Kind, Group, State, Section string
	Problem, Scenario                      string
	Session, Tab, Project, DecidedBy       string
	CreatedAt, UpdatedAt, SentAt, AgreedAt string
	TakenAt, WithdrawnReason, ParkedReason string
	Overruled                              bool
	Options                                []struct {
		ID             int
		Label, Changes string
		Pros, Cons     []string
	}
	Recommendation *struct {
		Option int
		Reason string
	}
	Answer *struct {
		Option                                      *int
		Text, Condition, AnsweredAt, OverruleReason string
	}
	Outcomes []struct{ Did string }
}

func (d pluginDecision) label(option int) string {
	for i, o := range d.Options {
		if o.ID == option || o.ID == 0 && i+1 == option {
			return o.Label
		}
	}
	return ""
}

func (d pluginDecision) decision(c *checker, session string) Decision {
	where := "decisions.md, " + c.text("a decision's id", d.ID)
	text := func(s string) string { return c.text(where, s) }
	out := Decision{ID: text(d.ID), Title: text(d.Title), Kind: text(d.Kind), Group: text(d.Group), State: text(d.State),
		Problem: text(d.Problem), Scenario: text(d.Scenario), Asked: text(d.CreatedAt), Session: session}
	for _, o := range d.Options {
		out.Options = append(out.Options, Option{text(o.Label), text(o.Changes), c.texts(where, o.Pros), c.texts(where, o.Cons)})
	}
	if r := d.Recommendation; r != nil {
		out.Recommended, out.Why = text(d.label(r.Option)), text(r.Reason)
	}
	switch a := d.Answer; {
	case a != nil && (a.Option != nil || a.Text != ""):
		out.By = "user"
		if a.Option != nil {
			out.Chose = text(d.label(*a.Option))
		}
		out.Said, out.Condition, out.Reason = text(a.Text), text(a.Condition), text(a.OverruleReason)
		out.Answered = text(a.AnsweredAt)
	}
	if (out.By == "" && (d.Section == "claudes-call" || d.Section == "already-decided") || d.DecidedBy == "claude") && !d.Overruled {
		out.By = "claude"
		out.Chose = cmp.Or(out.Chose, out.Recommended)
		out.Answered = cmp.Or(out.Answered, text(d.TakenAt), text(d.SentAt))
	}
	if d.State == "withdrawn" {
		out.By = ""
	}
	for _, o := range d.Outcomes {
		out.Outcomes = append(out.Outcomes, text(o.Did))
	}
	return out
}
