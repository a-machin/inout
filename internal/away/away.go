// Package away works out what happened while the user was away, from records
// InOut already has. It reads nothing itself and calls no model: what it's
// given goes in, and facts come out, each with where it came from.
package away

import (
	"cmp"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/timetext"
	"github.com/AaronMachin/inout/internal/work"
)

// Least is how long without a key or a click in any window counts as having
// been away: longer than a weekend.
const Least = 3 * 24 * time.Hour

// Gone reports whether from, when a window was last used, to to is long
// enough to have been away. Both are unix seconds, as the clock Go measures
// with stops while a Mac sleeps. from is 0 when no window ever was used.
func Gone(from, to int64) bool { return from > 0 && to-from >= int64(Least/time.Second) }

// What a project's facts can be, in the order they're counted.
const (
	Merged   = "merged"
	Direct   = "commit"
	Finished = "finished"
	Stopped  = "stopped"
	Closed   = "closed"
	Done     = "card"
	Answered = "answered"
	Called   = "called" // a decision a session took itself
	Posted   = "post"
	Archived = "archived"
)

var kindOrder = []string{Merged, Direct, Finished, Stopped, Closed, Done, Answered, Called, Posted, Archived}

// Project is one of the user's projects.
type Project struct {
	ID, Name, About, Repo string
	Archived              bool
	ArchivedAt            int64
	Quiet                 bool // it archived itself, for being quiet
	Stays                 bool // it's never finished: a standing one, or a repo's home
	Unread                bool // its board, forum or a session couldn't be read yet, so what's left isn't known
}

// Session is a session in a tab, open or closed. Times are unix seconds.
type Session struct {
	ID, Conversation string
	Name, Project    string
	State            string // as protocol.TabInfo.State has it
	Since            int64
	Waiting          bool   // it wants the user now, by its state or a plugin's word
	Asks             string // what it asked, or the line it or a plugin raised, while it waits
	Summary          string
	SummaryAt        int64
	Open             bool
	ClosedAt         int64
	OnPurpose        bool   // the user or an agent closed it, rather than it ending
	Why              string // why it stopped or closed
	Repo, Branch     string // Branch is the last InOut saw it on, "" when it saw none
	BranchSeen       int64  // when InOut last knew it was there, 0 for never
	FolderGone       bool
	Unheard          bool // InOut can't reach it, or it's still coming back after a start, so State is what it last said
}

// Decision is one of the decisions plugin's records. An id is only its own
// within Dir, the folder of its repo.
type Decision struct {
	ID, Dir, Title    string
	Tab, Conversation string
	State, Section    string
	Created, Updated  int64
	AnsweredAt        int64
	Answer            string
	Supersedes        string // the id of the one this replaces
}

// Commit is a commit straight on a repo's main branch. Merged is the last
// commit of what it brought in, "" when it isn't a merge.
type Commit struct {
	ID, Merged, Subject string
	At                  int64
}

// Repo is what git says of a repo: its main branch's name and commits, here
// and on origin, and the last commit of each branch here.
type Repo struct {
	Main    string
	Commits []Commit
	Tips    map[string]string
}

// Input is everything the page is worked out from. A repo git didn't answer
// for isn't in Repos.
type Input struct {
	From, To  int64
	Projects  []Project
	Sessions  []Session
	Posts     map[string][]work.Post
	Cards     map[string][]board.Card
	Decisions []Decision
	Repos     map[string]Repo
}

func (in Input) during(at int64) bool { return at >= in.From && at <= in.To }

// Build is what happened from in.From to in.To, the projects that need the user
// most first.
func Build(in Input) protocol.Away {
	out := protocol.Away{From: in.From, To: in.To, Read: true}
	at := map[string]*protocol.AwayProject{}
	var list []*protocol.AwayProject
	shelved := map[string]bool{}
	for _, p := range in.Projects {
		if p.Archived && !in.during(p.ArchivedAt) {
			shelved[p.ID] = true
			continue
		}
		ap := &protocol.AwayProject{ID: p.ID, Name: p.Name, About: p.About, Archived: p.Archived}
		at[p.ID], list = ap, append(list, ap)
		if p.Archived {
			text := "Archived"
			if p.Quiet {
				text = "Archived itself, finished and quiet"
			}
			ap.Facts = append(ap.Facts, protocol.AwayItem{Kind: Archived, Text: text, At: p.ArchivedAt, Source: "The project's record: archived " + when(p.ArchivedAt)})
		}
	}
	asked := in.decisions(at, shelved, &out)
	in.sessions(at, asked)
	in.commits(at, &out)
	for id, posts := range in.Posts {
		if p := at[id]; p != nil {
			in.posts(p, id, posts)
		}
	}
	for id, cards := range in.Cards {
		if p := at[id]; p != nil {
			in.cards(p, cards)
		}
	}
	for _, p := range in.Projects {
		if ap := at[p.ID]; ap != nil {
			ap.Finished = in.finished(p, ap)
		}
	}
	for _, p := range list {
		order(p)
		out.Projects = append(out.Projects, *p)
	}
	slices.SortStableFunc(out.Projects, func(a, b protocol.AwayProject) int {
		return cmp.Or(cmp.Compare(live(b), live(a)), cmp.Compare(len(b.Facts), len(a.Facts)),
			cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return out
}

// live is how many of p's questions still matter.
func live(p protocol.AwayProject) int {
	n := 0
	for _, q := range p.Questions {
		if q.Why == "" {
			n++
		}
	}
	return n
}

// order puts p's facts in the order they're counted, oldest first in each,
// and its questions oldest first.
func order(p *protocol.AwayProject) {
	slices.SortStableFunc(p.Facts, func(a, b protocol.AwayItem) int {
		return cmp.Or(cmp.Compare(slices.Index(kindOrder, a.Kind), slices.Index(kindOrder, b.Kind)), cmp.Compare(a.At, b.At))
	})
	slices.SortStableFunc(p.Questions, func(a, b protocol.AwayItem) int { return cmp.Compare(a.At, b.At) })
}

// finished reports whether nothing is left in p that InOut can see.
func (in Input) finished(p Project, ap *protocol.AwayProject) bool {
	if p.Archived || p.Stays || p.Unread || len(ap.Left) > 0 || live(*ap) > 0 {
		return false
	}
	any := len(ap.Facts) > 0
	for _, s := range in.Sessions {
		if s.Project != p.ID || !s.Open {
			continue
		}
		if s.Waiting || s.State != "done" && s.State != "" {
			return false
		}
		any = true
	}
	return any
}

// sessions puts what each session did with its project. asked is the tabs with
// a question in the list already, which is what a plugin's call on one with no
// line of its own is about.
func (in Input) sessions(at map[string]*protocol.AwayProject, asked map[string]bool) {
	for _, s := range in.Sessions {
		p := at[s.Project]
		if p == nil {
			continue
		}
		item := protocol.AwayItem{At: s.Since, Tab: s.ID}
		heard := ""
		if s.Unheard {
			heard = ", when InOut last heard from it"
		}
		says := s.Name + ": " + cmp.Or(s.Summary, "no summary was written for this session")
		written := "No summary was written for this session."
		if s.Summary != "" {
			written = "Its summary: " + s.Summary
			if s.SummaryAt > 0 {
				written += "\nWritten " + when(s.SummaryAt)
			}
		}
		source := "The session is waiting on you now. It last changed " + when(s.Since)
		if s.Unheard {
			source = "The session was waiting on you, since " + when(s.Since) + heard
		}
		if s.Open && (s.State == "needs_you" || s.Waiting && (s.Asks != "" || !asked[s.ID])) {
			p.Questions = append(p.Questions, protocol.AwayItem{Kind: "asks", Text: s.Name + ": " + cmp.Or(s.Asks, "waiting on you"),
				At: s.Since, Tab: s.ID, Source: source})
		}
		switch {
		case !s.Open:
			if in.during(s.ClosedAt) {
				p.Facts = append(p.Facts, protocol.AwayItem{Kind: Closed, Text: says, At: s.ClosedAt,
					Source: "Closed " + when(s.ClosedAt) + ": " + cmp.Or(s.Why, "InOut has no reason on record") + "\n" + written})
			}
		case s.Unheard && s.State == "working": // it may have ended since
		case s.State == "working":
			item.Kind, item.Text = "working", says
			item.Source = "Working since " + when(s.Since) + "\n" + written
			p.Left = append(p.Left, item)
		case s.State == "done" && in.during(s.Since):
			item.Kind, item.Text = Finished, says
			item.Source = "Its last turn finished " + when(s.Since) + heard + "\n" + written
			p.Facts = append(p.Facts, item)
		case (s.State == "error" || s.State == "paused") && in.during(s.Since):
			why := cmp.Or(s.Why, map[string]string{"error": "it stopped on an error", "paused": "paused"}[s.State])
			item.Kind, item.Text = Stopped, s.Name+": "+why
			item.Source = "Stopped " + when(s.Since) + heard + ": " + why + "\n" + written
			p.Facts = append(p.Facts, item)
		}
	}
}

// posts puts each post that says something happened with its project, and each
// that needs the user and has no answer with its questions.
func (in Input) posts(p *protocol.AwayProject, project string, posts []work.Post) {
	asks := in.unanswered(project, posts)
	fixes := work.FixesOf(posts)
	for i, post := range posts {
		if fixes.TakenBack(post.ID) {
			continue // its correction says what holds, and asks again if it has to
		}
		item := protocol.AwayItem{Kind: Posted, Text: post.Headline(), At: post.At, Post: post.ID,
			Source: "Forum post " + post.ID + ", a " + post.Kind + " by " + post.From.Name() + ", " + when(post.At) + "\n" + post.Text}
		if why, ok := asks[i]; ok {
			item.Why = why
			p.Questions = append(p.Questions, item)
			continue
		}
		if in.during(post.At) && !post.Woke() && (post.Kind == "status" || post.Kind == "decision" || post.NeedsUser) {
			p.Facts = append(p.Facts, item)
		}
	}
}

// unanswered is the posts that need the user and have no answer, by their place,
// each with why it no longer matters. An answer is their own reply, one from a
// main agent or its author saying it's settled, or one in the decisions pane.
// What's still asked in the pane or on the session's tab is counted there.
func (in Input) unanswered(project string, posts []work.Post) map[int]string {
	asks := map[int]string{}
	roots := work.Roots(posts)
	for i, post := range posts {
		by := post.From
		if post.Corrects != "" && post.Wrong != "" && !post.NeedsUser {
			continue // putting some words right answers nothing
		}
		for j := range asks { // the ones before it in its conversation
			if roots[j] != roots[i] {
				continue
			}
			his, author := by.Key == "A" && by.Tab == "", by.Tab != "" && by.Tab == posts[j].From.Tab
			if his || author && post.NeedsUser || (author || by.Key == "main") && post.SaysSettled() {
				delete(asks, j)
			}
		}
		if post.NeedsUser && !post.Woke() && !in.askedElsewhere(project, post) {
			asks[i] = ""
		}
	}
	for i := range asks {
		for _, s := range in.Sessions {
			if s.ID == posts[i].From.Tab && s.ID != "" {
				asks[i] = in.overtaken(posts[i].At, s)
			}
		}
	}
	return asks
}

// askedElsewhere is whether what post asks is in the decisions pane too, open
// or answered since, or is what its session's tab is waiting on.
func (in Input) askedElsewhere(project string, post work.Post) bool {
	says := post.Summary + "\n" + post.Text
	for _, s := range in.Sessions {
		if s.ID != "" && s.ID == post.From.Tab && s.Open && s.Waiting && alike(s.Asks, says, 3) {
			return true
		}
	}
	for _, d := range in.Decisions {
		open := d.State == "open" || d.State == "live"
		if d.Section != "needs-you" || !open && d.AnsweredAt < post.At {
			continue
		}
		s, of := in.asker(d), 3
		if !open {
			of = 2 // every word: two questions can differ by one, and an answered one shows nothing
		}
		if s.ID != "" && s.Project == project && (names(says, d.ID) || s.ID == post.From.Tab && alike(d.Title, says, of)) {
			return true
		}
	}
	return false
}

// asker is the session that asked d, as it is now.
func (in Input) asker(d Decision) Session {
	var by Session
	for _, s := range in.Sessions {
		if s.ID == d.Tab {
			by = s
		}
	}
	talk := cmp.Or(d.Conversation, by.Conversation)
	for _, s := range in.Sessions {
		if talk != "" && s.Conversation == talk && (by.ID == "" || !by.Open && s.Open) {
			by = s
		}
	}
	return by
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// names is whether text has id in it as a word of its own.
func names(text, id string) bool {
	return id != "" && slices.Contains(strings.FieldsFunc(text, func(r rune) bool { return !isWord(r) }), id)
}

// alike is whether at least two in every of of the longer words of title are in
// text, which is how the same question reads when it's put in two places.
func alike(title, text string, of int) bool {
	words := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !isWord(r) })
	}
	in, all, same := words(text), 0, 0
	for _, w := range words(title) {
		if len(w) < 4 {
			continue
		}
		all++
		if slices.Contains(in, w) {
			same++
		}
	}
	return all > 1 && same*of >= all*2
}

func (in Input) cards(p *protocol.AwayProject, cards []board.Card) {
	for _, c := range cards {
		item := protocol.AwayItem{Text: c.Title, At: c.Moved, Card: c.ID}
		switch {
		case c.Column == "done" && in.during(c.Moved):
			item.Kind, item.Source = Done, "Card "+c.ID+" on the board, moved to done "+when(c.Moved)
			p.Facts = append(p.Facts, item)
		case c.Column == "todo" || c.Column == "doing":
			item.Kind = c.Column
			item.Source = "Card " + c.ID + " on the board, there since " + when(c.Moved)
			if c.Notes != "" {
				item.Source += "\n" + c.Notes
			}
			p.Left = append(p.Left, item)
		}
	}
}

// mergeNames finds the branch a merge's subject names, in the words git and
// GitHub write and in "Merge login: what it does".
// Made on first use: this package is in every inout process, hooks included.
var mergeNames = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^Merge (pull request #\d+ from |remote-tracking branch |branch )?['"]?([^\s'":,]+)`)
})

// from reports whether c brought in branch, whose last commit here is tip
// ("" once it's deleted).
func (c Commit) from(branch, tip string) bool {
	if branch == "" || c.Merged == "" {
		return false
	}
	if c.Merged == tip {
		return true
	}
	m := mergeNames().FindStringSubmatch(c.Subject)
	if m == nil {
		return false
	}
	name := strings.TrimPrefix(m[2], "origin/")
	if m[1] != "" && m[1] != "branch " {
		_, name, _ = strings.Cut(m[2], "/") // the remote, or whose it is, comes first
	}
	return name == branch
}

// commits puts each commit on a repo's main branch with the project whose
// session's branch it brought in. One that could be several projects', or
// none's, is the repo's, unless the repo has one project.
func (in Input) commits(at map[string]*protocol.AwayProject, out *protocol.Away) {
	repos := make([]string, 0, len(in.Repos))
	for root := range in.Repos {
		repos = append(repos, root)
	}
	slices.Sort(repos)
	for _, root := range repos {
		repo := in.Repos[root]
		var projects []string
		for _, p := range in.Projects {
			if p.Repo == root {
				projects = append(projects, p.ID) // an archived one too: it may have been that one's
			}
		}
		rest := protocol.AwayProject{Name: filepath.Base(root)}
		for _, c := range repo.Commits {
			if !in.during(c.At) {
				continue
			}
			var of []string
			for _, s := range in.Sessions {
				if s.Repo == root && s.Branch != repo.Main && !slices.Contains(of, s.Project) && c.from(s.Branch, repo.Tips[s.Branch]) {
					of = append(of, s.Project)
				}
			}
			if len(of) == 0 {
				of = projects
			}
			item := protocol.AwayItem{Kind: Direct, Text: c.Subject, At: c.At,
				Source: "Commit " + c.ID + " on " + repo.Main + " in " + filepath.Base(root) + ", " + when(c.At) + "\n" + c.Subject}
			if c.Merged != "" {
				item.Kind = Merged
			}
			if len(of) == 1 && at[of[0]] != nil {
				at[of[0]].Facts = append(at[of[0]].Facts, item)
			} else {
				rest.Facts = append(rest.Facts, item)
			}
		}
		if len(rest.Facts) > 0 {
			order(&rest)
			out.Repos = append(out.Repos, rest)
		}
	}
}

// decisions puts each decision with its session's project, and gives the open
// tabs that have a question in the list. Every open question is listed or
// counted: none goes without a word.
func (in Input) decisions(at map[string]*protocol.AwayProject, shelved map[string]bool, out *protocol.Away) (asked map[string]bool) {
	asked = map[string]bool{}
	tabs, talks := map[string]Session{}, map[string]Session{}
	for _, s := range in.Sessions {
		tabs[s.ID] = s
		if had, ok := talks[s.Conversation]; s.Conversation != "" && (!ok || !had.Open && s.Open) {
			talks[s.Conversation] = s
		}
	}
	for _, d := range in.Decisions {
		open := d.State == "open" || d.State == "live"
		s, known := tabs[d.Tab]
		if now, ok := talks[cmp.Or(d.Conversation, s.Conversation)]; ok && (!known || !s.Open && now.Open) {
			s, known = now, true // where its conversation is now
		}
		p := at[s.Project]
		if !known || p == nil {
			switch {
			case !open || d.Section != "needs-you":
			case known && shelved[s.Project]:
				out.Shelved++
			default:
				out.Loose++
			}
			continue
		}
		item := protocol.AwayItem{Text: d.Title, At: d.Created, Source: "Decision " + d.ID + ", asked " + when(d.Created) + " by " + s.Name}
		if s.Open {
			item.Tab = s.ID
		}
		switch {
		case !open && in.during(d.AnsweredAt):
			item.Kind, item.At = Answered, d.AnsweredAt
			item.Source += "\nAnswered " + when(d.AnsweredAt)
			if d.Answer != "" {
				item.Source += ": " + d.Answer
			}
			p.Facts = append(p.Facts, item)
		case d.Section == "claudes-call" && in.during(d.Created) && (open || d.State == "sent" || d.State == "ready"):
			item.Kind = Called
			item.Source += "\nThe session took it itself. You can overrule it in the decisions pane"
			if d.Answer != "" {
				item.Source += ". It picked: " + d.Answer
			}
			p.Facts = append(p.Facts, item)
		case open && d.Section == "needs-you":
			item.Kind, item.Why = "question", in.settled(d, s)
			p.Questions = append(p.Questions, item)
			if item.Why == "" {
				asked[s.ID] = true
			}
		}
	}
	return asked
}

// settled is why question d, from session s, no longer matters, "" while it
// may. It goes only by what is on record: anything less sure leaves the
// question in the list.
func (in Input) settled(d Decision, s Session) string {
	touched := max(d.Created, d.Updated)
	for _, by := range in.Decisions {
		if by.Dir == d.Dir && by.ID != d.ID && by.Supersedes == d.ID && by.AnsweredAt > touched {
			return "replaced by a later question"
		}
	}
	return in.overtaken(touched, s)
}

// overtaken is why something session s asked at touched no longer matters, ""
// while it may.
func (in Input) overtaken(touched int64, s Session) string {
	if !s.Open && s.OnPurpose && s.ClosedAt > touched {
		return "the session was closed on " + onDay(s.ClosedAt)
	}
	repo, read := in.Repos[s.Repo]
	if !read || s.Branch == "" || s.Branch == repo.Main || s.Waiting || s.Unheard || s.State == "working" || s.State == "needs_you" {
		return ""
	}
	tip, there := repo.Tips[s.Branch]
	if !there {
		if s.FolderGone && s.BranchSeen >= touched {
			// It was there after the question was asked, so it went since.
			return "its branch was deleted"
		}
		return ""
	}
	for name, other := range repo.Tips {
		if other == tip && name != s.Branch {
			return "" // it may be a new branch with nothing on it yet
		}
	}
	for _, c := range repo.Commits {
		if c.Merged == tip && c.At > touched {
			return "its branch was merged on " + onDay(c.At)
		}
	}
	return ""
}

func when(at int64) string {
	if at <= 0 {
		return "at a time InOut has no record of"
	}
	return timetext.DayTime(time.Unix(at, 0))
}

func onDay(at int64) string { return timetext.Day(time.Unix(at, 0)) }

// Days is how many days from from to to is, as people count them: by the
// date, whatever the hour.
func Days(from, to time.Time) int {
	a := time.Date(from.Year(), from.Month(), from.Day(), 12, 0, 0, 0, time.UTC)
	b := time.Date(to.Year(), to.Month(), to.Day(), 12, 0, 0, 0, time.UTC)
	return int(b.Sub(a) / (24 * time.Hour))
}

// labels is each kind of fact for one and for more, after its number.
var labels = map[string][2]string{
	Merged: {"merged", "merged"}, Direct: {"commit", "commits"}, Finished: {"session finished", "sessions finished"},
	Stopped: {"session stopped part way", "sessions stopped part way"}, Closed: {"session closed", "sessions closed"},
	Done: {"card done", "cards done"}, Answered: {"decision answered", "decisions answered"},
	Called: {"decision taken without you", "decisions taken without you"}, Posted: {"forum post", "forum posts"},
	"todo": {"card to do", "cards to do"}, "doing": {"card being done", "cards being done"},
	"working": {"session still working", "sessions still working"},
}

// Counts is items as a line: "3 merged · 2 sessions finished". Every number
// is of items in the list.
func Counts(items []protocol.AwayItem) string {
	n := map[string]int{}
	var kinds []string
	for _, i := range items {
		if n[i.Kind] == 0 {
			kinds = append(kinds, i.Kind)
		}
		n[i.Kind]++
	}
	var out []string
	for _, k := range kinds {
		l, ok := labels[k]
		switch {
		case !ok:
			out = append(out, k)
		case n[k] == 1:
			out = append(out, "1 "+l[0])
		default:
			out = append(out, strconv.Itoa(n[k])+" "+l[1])
		}
	}
	return strings.Join(out, " · ")
}
