package projectfolder

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

// tab is a tab as InOut's newest record of it is, with every conversation that
// was last in it, the newest first.
type tab struct {
	r       store.TabRecord
	closed  int64 // unix seconds, 0 while it's open
	session bool
	talks   []string
	moved   bool // a conversation it had is in another tab since
}

// known is every tab InOut has a record of, in any project. Each tab and each
// conversation is one project's, by the newest record of it, the open ones
// first: so what's written out of one project is never in another's folder too.
type known struct {
	project string
	byID    map[string]*tab
	byTalk  map[string]*tab
	now     func(id string) string // the tab one was reopened as
	tabs    []*tab                 // the project's sessions
}

func isSession(r store.TabRecord) bool {
	return r.Kind == "claude" || r.Kind == "agent" || r.Claude != nil || r.Conversation() != ""
}

func talks(r store.TabRecord) []string {
	var out []string
	if r.Claude != nil && r.Claude.ID != "" {
		out = append(out, r.Claude.ID)
	}
	if id := r.Conversation(); id != "" && !slices.Contains(out, id) {
		out = append(out, id)
	}
	return out
}

func (s Source) sessions(project string) (known, error) {
	k := known{project: project, byID: map[string]*tab{}, byTalk: map[string]*tab{}}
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
	log := store.OpenTabLog(closed)
	k.now = log.Now
	add := func(r store.TabRecord, closed int64) { // the newest first
		id := k.now(r.ID)
		t := k.byID[id]
		if t == nil {
			t = &tab{r: r, closed: closed}
			k.byID[id] = t
		}
		t.session = t.session || isSession(r)
		for _, id := range talks(r) {
			switch has := k.byTalk[id]; has {
			case nil:
				k.byTalk[id] = t
				t.talks = append(t.talks, id)
			case t:
			default:
				t.moved = true
			}
		}
	}
	for _, r := range open {
		add(r, 0)
	}
	entries := append(log.List(), log.Conversations()...)
	slices.SortStableFunc(entries, func(a, b store.TabEntry) int {
		return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(a.Record.ID, b.Record.ID))
	})
	for _, e := range entries {
		add(e.Record, e.At/1000)
	}
	for _, t := range k.byID {
		if t.session && t.r.ProjectID == project && t.r.Role != roles.Harness {
			k.tabs = append(k.tabs, t)
		}
	}
	slices.SortFunc(k.tabs, func(a, b *tab) int {
		return cmp.Or(cmp.Compare(a.r.Created, b.r.Created), cmp.Compare(a.r.ID, b.r.ID))
	})
	return k, nil
}

// bookEntry is what the decisions plugin remembers of a session.
type bookEntry struct{ Project, Seen string }

// remembered adds the project's sessions that InOut has forgotten and the plugin
// hasn't, when there's an account of them.
func (k *known) remembered(book map[string]bookEntry, written map[string]string) {
	for _, id := range slices.Sorted(maps.Keys(book)) {
		if b := book[id]; b.Project == k.project && k.byTalk[id] == nil && written[id] != "" {
			t := &tab{r: store.TabRecord{ProjectID: k.project}, session: true, talks: []string{id}, closed: max(1, when(b.Seen).Unix())}
			k.byTalk[id] = t
			k.tabs = append(k.tabs, t)
		}
	}
}

// whose is what a decision made in conversation talk and tab id belongs to: its
// tab, when there's a record of it, and whether it's the project's. sure is
// false when nothing says.
func (k known) whose(talk, id string, book map[string]bookEntry) (t *tab, ours, sure bool) {
	if t = k.byTalk[talk]; t != nil {
		return t, t.r.ProjectID == k.project, true
	}
	if b, ok := book[talk]; ok && talk != "" { // the plugin remembers what InOut has forgotten
		return nil, b.Project == k.project, true
	}
	if t = k.byID[k.now(id)]; t != nil {
		return t, t.r.ProjectID == k.project, true
	}
	return nil, false, false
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
	Session string `json:"session"` // in InOut's, the conversation it's of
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

// readAccount is the account at path, as much of it as can be read. ok is false
// when there's none.
func readAccount(path string) (a account, ok bool, err error) {
	data, err := readFile(path, maxData)
	if errors.Is(err, fs.ErrNotExist) {
		return a, false, nil
	}
	if err == nil && loose(data, &a) != nil {
		err = errors.New("it's damaged")
	}
	return a, err == nil, err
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
func (s Source) gatherSessions(c *checker, g *Gathered, k known, repo string) {
	var sessions []Session
	written := map[string]string{} // a conversation's account
	files := s.decisionFiles(c, written)
	book, err := s.pluginBook()
	if err != nil {
		c.skip("the decisions pane's list of sessions", err.Error()+". A decision by a session InOut has forgotten may be missing")
	}
	k.remembered(book, written)
	ids := map[*tab]string{}
	for _, t := range k.tabs {
		// A floating one, such as a quick question, is only here when somebody
		// wrote down what it was for.
		if !t.r.InBar() && !slices.ContainsFunc(t.talks, func(id string) bool { return written[id] != "" }) {
			continue
		}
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
	for _, d := range read {
		if d.ID == "" || d.State == "clarity-check" {
			continue // being checked before the user sees it
		}
		t, ours, sure := k.whose(d.Session, d.Tab, book)
		if ours {
			own = append(own, d.decision(c, ids[t]))
		} else if !sure && d.Project != "" && d.Project == repo {
			g.Unplaced++
		}
	}
	slices.SortStableFunc(own, func(a, b Decision) int { return when(a.Asked).Compare(when(b.Asked)) })
	g.Sessions, g.Decisions = sessions, own
}

// decisionFile is the name of a decision's file, as the decisions pane has it. What
// else it keeps there, such as an answer that's half written, isn't one.
var decisionFile = regexp.MustCompile(`^d[0-9]+\.json$`)

// decisionFiles is every file of a decision, for any project, and puts in
// written that of each conversation's account.
func (s Source) decisionFiles(c *checker, written map[string]string) (files []string) {
	if s.Decisions == "" {
		return nil
	}
	folders, err := os.ReadDir(s.Decisions)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		c.skip("the decisions folder", "it can't be opened, so there may be decisions and accounts of sessions that aren't here")
	}
	shut := 0
	for _, f := range folders {
		dir := filepath.Join(s.Decisions, f.Name())
		all, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, syscall.ENOTDIR) && !errors.Is(err, fs.ErrNotExist) {
			shut++
		}
		for _, one := range all {
			name, path := one.Name(), filepath.Join(dir, one.Name())
			if decisionFile.MatchString(name) {
				files = append(files, path)
			} else if ok, _ := filepath.Match("session-*.json", name); ok {
				if id := strings.TrimSuffix(strings.TrimPrefix(name, "session-"), ".json"); written[id] == "" {
					written[id] = path
				}
			}
		}
	}
	if shut > 0 {
		c.skip(count(shut, "folder")+" in the decisions folder", "can't be opened, so there may be decisions and accounts of sessions that aren't here")
	}
	return files
}

// pluginBook is which project each session was in, as the decisions plugin
// keeps it.
func (s Source) pluginBook() (map[string]bookEntry, error) {
	var f struct {
		Sessions map[string]bookEntry
	}
	data, err := readFile(filepath.Join(s.State, "plugin-data", "decisions", "sessions.json"), maxData)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil && loose(data, &f) != nil {
		err = errors.New("it's damaged")
	}
	return f.Sessions, err
}

// when is an RFC 3339 time, the first of all for one that isn't.
func when(at string) time.Time {
	t, _ := time.Parse(time.RFC3339, at)
	return t
}

func (s Source) session(c *checker, one Session, t *tab, written map[string]string) Session {
	where := "sessions/, " + strings.TrimSpace(c.text("a session's key", t.r.Key)+" "+one.ID)
	var a account
	read := func(path string) (account, bool) {
		got, ok, err := readAccount(path)
		if err != nil {
			c.skip(where+", what it was for", err.Error())
			one.Unread = true
		}
		return got, ok
	}
	for _, id := range t.talks {
		if written[id] == "" {
			continue
		}
		if got, ok := read(written[id]); ok && got.Summary != "" {
			a = got
			break
		}
	}
	// What a conversation that's elsewhere now was for goes with it.
	one.Moved = t.moved && len(t.talks) == 0
	if a.Summary == "" && !one.Moved && t.r.NoteID != "" && t.r.Repo != "" {
		if got, ok := read(filepath.Join(paths.NotesIn(s.State, t.r.Repo), t.r.NoteID+".claude.json")); ok {
			// The tab's file is of the last conversation it had, which may be
			// in another tab since.
			if got.Session == "" && !t.moved || slices.Contains(t.talks, got.Session) {
				a = got
				a.Summary = cmp.Or(a.Summary, a.Answer)
			}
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
