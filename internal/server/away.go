package server

// This file is what a window shows after a long break (internal/away works it
// out): when a window was last used, kept over restarts, and the records what
// happened meanwhile is read from. Nothing here calls a model or types into a
// session.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/away"
	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

const (
	// awaySaveEvery is how often when a window was last used is written down.
	awaySaveEvery = time.Minute
	// awayStale is how long after Ash came back their time away is still what
	// the page is about, and awayLately what it covers after that.
	awayStale, awayLately = 14 * 24 * time.Hour, 7 * 24 * time.Hour
	// awayMerges is how far back merges are looked for, as a question can be
	// older than the time away.
	awayMerges = 90 * 24 * time.Hour
	// awayText is the most characters of one text on the page.
	awayText = 600
)

// awayGit is how long git may take over a repo. A test gives it less.
var awayGit = 5 * time.Second

// awayFile is away.json. Times are unix seconds.
type awayFile struct {
	Last int64 `json:"last"`           // when a window was last used
	From int64 `json:"from,omitempty"` // the last time away
	To   int64 `json:"to,omitempty"`
	Seen bool  `json:"seen,omitempty"` // its page has been opened
	// Branches is the branch each tab was last on, by its id. A closed tab's
	// record doesn't have it, nor does one whose folder has gone.
	Branches map[string]awayBranch `json:"branches,omitempty"`
}

// awayBranch is a branch a tab was on, and when that was last so, to within
// awayBranchEvery: never later than it was.
type awayBranch struct {
	Name string `json:"name"`
	At   int64  `json:"at"`
}

// awayBranchEvery keeps a tab that stays on its branch from having the file
// written every minute.
const awayBranchEvery = 60 * 60

// awayState is awayFile as it is now, and whether that's still to be saved.
type awayState struct {
	mu     sync.Mutex
	now    awayFile
	change bool
	saving sync.Mutex // held for a save, so an older one never lands last
}

func awayPath() string { return filepath.Join(paths.StateDir(), "away.json") }

// load reads the file. One that isn't there, or can't be read, is as if no
// window was ever used, which says nothing rather than something wrong.
func (a *awayState) load() {
	data, err := os.ReadFile(awayPath())
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var f awayFile
	if err == nil {
		err = json.Unmarshal(data, &f)
	}
	if err != nil {
		log.Printf("server: can't read when InOut was last used: %v", err)
		return
	}
	a.mu.Lock()
	a.now = f
	a.mu.Unlock()
}

// save writes the file if it has changed.
func (a *awayState) save() {
	a.saving.Lock()
	defer a.saving.Unlock()
	a.mu.Lock()
	if !a.change {
		a.mu.Unlock()
		return
	}
	data, err := json.Marshal(a.now)
	a.change = false
	a.mu.Unlock()
	if err == nil {
		err = store.WriteFile(awayPath(), data)
	}
	if err != nil {
		log.Printf("server: can't save when InOut was last used: %v", err)
	}
}

// used notes that a window was used at at, and reports whether that ended a
// time away. It does no I/O, as it runs for every key.
func (a *awayState) used(at int64) (back bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.usedLocked(at)
}

func (a *awayState) usedLocked(at int64) (back bool) {
	if away.Gone(a.now.Last, at) {
		a.now.From, a.now.To, a.now.Seen, back = a.now.Last, at, false, true
	}
	if a.now.Last != at {
		a.now.Last, a.change = at, true
	}
	return back
}

// offer is the time away no window has shown yet, one that's still going on at
// at included, nil for none.
func (a *awayState) offer(at int64) *protocol.Away {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case away.Gone(a.now.Last, at):
		return &protocol.Away{From: a.now.Last, To: at}
	case a.now.From > 0 && !a.now.Seen && at-a.now.To < int64(awayStale/time.Second):
		return &protocol.Away{From: a.now.From, To: a.now.To}
	}
	return nil
}

// open is the time the page is about, opened at at: the last time away, or
// with none, or once that's long past, the last few days (none true).
func (a *awayState) open(at int64) (from, to int64, none bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.usedLocked(at) // opening it is using the window
	if !a.now.Seen {
		a.now.Seen, a.change = true, true
	}
	if a.now.From == 0 || at-a.now.To >= int64(awayStale/time.Second) {
		return at - int64(awayLately/time.Second), at, true
	}
	return a.now.From, a.now.To, false
}

func (a *awayState) branches() map[string]awayBranch {
	a.mu.Lock()
	defer a.mu.Unlock()
	return maps.Clone(a.now.Branches)
}

// sawBranches keeps the branch each tab in seen is on at at, and forgets the
// tabs that aren't in known.
func (a *awayState) sawBranches(at int64, seen map[string]string, known map[string]bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.now.Branches == nil {
		a.now.Branches = map[string]awayBranch{}
	}
	for id, b := range seen {
		if was := a.now.Branches[id]; was.Name != b || at-was.At >= awayBranchEvery {
			a.now.Branches[id], a.change = awayBranch{b, at}, true
		}
	}
	for id := range a.now.Branches {
		if !known[id] {
			delete(a.now.Branches, id)
			a.change = true
		}
	}
}

// watchAway saves when a window was last used, and which branch each session
// is on, every awaySaveEvery until the server closes.
func (s *Server) watchAway() {
	defer s.wg.Done()
	tick := time.NewTicker(awaySaveEvery)
	defer tick.Stop()
	for {
		s.noteBranches()
		s.away.save()
		select {
		case <-s.done:
			s.away.save()
			return
		case <-tick.C:
		}
	}
}

func (s *Server) noteBranches() {
	seen, known := map[string]string{}, map[string]bool{}
	for _, r := range s.tabs.allRecords() {
		known[r.ID] = true
	}
	for _, c := range s.tabs.ClosedTabs() {
		known[c.Record.ID] = true
	}
	for _, t := range s.tabs.List() {
		if isSession(t.Record) && t.Branch != "" && !shortCommit(t.Branch) && !folderGone(t.Record.Cwd) {
			seen[t.Record.ID] = t.Branch
		}
	}
	s.away.sawBranches(s.now().Unix(), seen, known)
}

// shortCommit reports whether branch, as branchOf gives it, may be a commit
// checked out with no branch.
func shortCommit(branch string) bool {
	return len(branch) == 7 && strings.Trim(branch, "0123456789abcdef") == ""
}

// isSession reports whether r is a session in the list, whichever agent it is, not a shell nor one
// of InOut's own tabs. The main harness isn't one: it's for no project, and it
// finishes each time it is talked to.
func isSession(r store.TabRecord) bool {
	return r.InBar() && !ownKind(r) && r.Role != roles.Harness && (r.Claude != nil || r.Said != nil || r.Kind == "claude" || r.Kind == agentKind)
}

// cameBack tells the windows Ash has been away, and saves it.
func (s *Server) cameBack() {
	if !s.begin() {
		return
	}
	go func() {
		defer s.wg.Done()
		s.away.save()
		if o := s.away.offer(s.now().Unix()); o != nil {
			for _, w := range s.windows() {
				w.send(protocol.Message{Type: protocol.TypeAway, Away: o})
			}
		}
	}()
}

// sendAwayTo tells window c, which has just said hello, that Ash has been away.
func (s *Server) sendAwayTo(c *client) {
	if o := s.away.offer(s.now().Unix()); o != nil {
		c.send(protocol.Message{Type: protocol.TypeAway, Away: o})
	}
}

// awayPage is what happened while Ash was away, now he's opening the page. It
// reads files and asks git, so never on a window's reader.
func (s *Server) awayPage() *protocol.Away {
	from, to, none := s.away.open(s.now().Unix())
	s.away.save()
	return s.awayIn(from, to, none)
}

// awayIn is what happened between from and to, none as in protocol.Away. It
// doesn't count as Ash being back. As awayPage, never on a window's reader.
func (s *Server) awayIn(from, to int64, none bool) *protocol.Away {
	branches := s.away.branches()
	in := away.Input{From: from, To: to, Posts: map[string][]work.Post{}, Cards: map[string][]board.Card{}}
	var missing []string
	list, coming, unheard, back := s.awayTabs()
	if back > 0 {
		missing = append(missing, fmt.Sprintf("Sessions still coming back after InOut started, so what they're doing isn't here: %d. Open this again in a moment to see.", back))
	}
	if n := len(unheard) - back; n > 0 {
		missing = append(missing, fmt.Sprintf("Sessions InOut can't reach until it next starts, so what they're doing isn't here: %d.", n))
	}
	in.Projects = append(in.Projects, away.Project{Name: "Top level", About: "Sessions in no project", Stays: true})
	for _, p := range s.projects() {
		if p.Archived && (p.ArchivedAt < from || p.ArchivedAt > to) {
			// Kept for its commits: one that brings in its branch is its own.
			repo, _, _ := projectRepo(p, list)
			in.Projects = append(in.Projects, away.Project{ID: p.ID, Name: awayLine(s.projectLabel(p.ID)), Repo: repo, Archived: true, ArchivedAt: p.ArchivedAt})
			continue
		}
		about, _ := s.projectAbout(p.ID)
		repo, _, _ := projectRepo(p, list)
		ap := away.Project{ID: p.ID, Name: awayLine(s.projectLabel(p.ID)), About: awayLine(about), Repo: repo,
			Archived: p.Archived, ArchivedAt: p.ArchivedAt, Quiet: p.TabsKept, Stays: s.staysOpen(p), Unread: coming[p.ID]}
		pf, err := s.forumFor(p.ID)
		if err == nil {
			in.Posts[p.ID], err = pf.forum.Read("", "")
		}
		if err != nil {
			ap.Unread, missing = true, append(missing, "The forum of "+ap.Name+" couldn't be read.")
		}
		b, err := s.boardFor(p.ID)
		if err == nil {
			in.Cards[p.ID], err = b.List("", "")
		}
		if err != nil {
			ap.Unread, missing = true, append(missing, "The board of "+ap.Name+" couldn't be read.")
		}
		if repo != "" && folderGone(filepath.Join(repo, ".git")) {
			missing = append(missing, "The repo of "+ap.Name+" isn't at "+awayLine(repo)+" any more, so what was merged there isn't here.")
		}
		in.Projects = append(in.Projects, ap)
	}
	in.Sessions = s.awaySessions(list, unheard, branches)
	if closed := s.tabs.ClosedTabs(); len(closed) >= closedKept && closed[len(closed)-1].At/1000 > from {
		missing = append(missing, fmt.Sprintf("InOut lists the last %d closed tabs, so sessions closed before %s aren't here.",
			closedKept, time.UnixMilli(closed[len(closed)-1].At).Format("2 Jan")))
	}
	bad := 0
	in.Decisions, bad = readDecisions(decisionsDir())
	if bad > 0 {
		missing = append(missing, fmt.Sprintf("Decision records that couldn't be read: %d.", bad))
	}
	var silent []string
	in.Repos, silent = awayRepos(in, min(from, to-int64(awayMerges/time.Second)))
	for _, r := range silent {
		missing = append(missing, "Git didn't answer for "+filepath.Base(r)+", so what was merged there isn't here.")
	}
	clean(&in)
	out := away.Build(in)
	out.None, out.Missing = none, missing
	return &out
}

// awayTabs is every open tab, those the server is still bringing back after a
// start included, as their records left them. A page opened in a window's first
// moments would otherwise miss most of them. Those held aside
// are there too. unheard is the sessions among both, by id: what they were doing
// is only what InOut last heard, and back is how many are on their way. coming is the projects with either,
// which can't be said to have nothing left.
func (s *Server) awayTabs() (list []*Tab, coming, unheard map[string]bool, back int) {
	list, coming, unheard = s.tabs.Listed(), map[string]bool{}, map[string]bool{}
	here := map[string]bool{}
	for _, t := range list {
		here[t.Record.ID] = true
		if t.Returning {
			coming[t.Record.ProjectID] = true
			if isSession(t.Record) {
				unheard[t.Record.ID] = true // its program has gone, whatever it was doing
				back++
			}
		}
	}
	for _, t := range s.tabs.asideTabs() {
		r := t.Record
		if here[r.ID] || r.Closing {
			continue
		}
		list = append(list, t)
		coming[r.ProjectID] = true
		if isSession(r) {
			unheard[r.ID] = true
		}
	}
	return list, coming, unheard, back
}

// asideTabs is the tabs held aside until the next start.
func (ts *Tabs) asideTabs() (out []*Tab) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for _, r := range ts.heldAside {
		t := &Tab{Record: r, Returning: true}
		ts.savedRepoLocked(t)
		out = append(out, t)
	}
	return out
}

// clean makes the texts that come from cards and posts safe to draw. The rest
// are made safe as they're read.
func clean(in *away.Input) {
	for _, posts := range in.Posts {
		for i := range posts {
			posts[i].Text, posts[i].Summary = awayLines(posts[i].Text), awayLine(posts[i].Summary)
		}
	}
	for _, cards := range in.Cards {
		for i := range cards {
			cards[i].Title, cards[i].Notes = awayLine(cards[i].Title), awayLines(cards[i].Notes)
		}
	}
}

func awayLine(s string) string {
	return claude.Shorten(claude.OneLineWhole(ansi.Strip(s)), awayText)
}

func awayLines(s string) string { return claude.Lines(ansi.Strip(s), awayText) }

// awaySessions is every session InOut has a record of: those open, and those
// closed lately. unheard is as awayTabs gives it, branches the branch
// each was last seen on.
func (s *Server) awaySessions(list []*Tab, unheard map[string]bool, branches map[string]awayBranch) []away.Session {
	called := s.calledFor()
	closed := s.tabs.ClosedTabs() // after list: one that closed meanwhile is only in here
	ended := map[string]bool{}
	for _, c := range closed {
		ended[c.Record.ID] = true
	}
	// saved is the summary on disk, the one its agent wrote first, for a tab
	// that isn't running here. The folders are listed once for all of them.
	written := map[string]string{}
	if dir := decisionsDir(); dir != "" {
		files, _ := filepath.Glob(filepath.Join(dir, "*", "session-*.json"))
		for _, f := range files {
			id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "session-"), ".json")
			if written[id] == "" {
				written[id] = f
			}
		}
	}
	saved := func(r store.TabRecord) *protocol.SessionRecord {
		id := r.ClaudeSession
		if r.Claude != nil && r.Claude.ID != "" {
			id = r.Claude.ID
		}
		if path := written[id]; path != "" {
			if got, err := readRecord(path); err == nil && got.Summary != "" {
				return got
			}
		}
		if path := s.tabs.autoPath(r); path != "" {
			if got, session, err := readAuto(path); err == nil && (session == "" || session == id) {
				return got
			}
		}
		return nil
	}
	var out []away.Session
	add := func(r store.TabRecord, rec *protocol.SessionRecord) *away.Session {
		a := away.Session{ID: r.ID, Conversation: r.ClaudeSession, Name: cmp.Or(awayLine(r.Title), awayLine(r.Name), "A session with no name"),
			Project: r.ProjectID, Repo: r.Repo, Branch: branches[r.ID].Name, BranchSeen: branches[r.ID].At, FolderGone: folderGone(r.Cwd)}
		if r.Claude != nil && r.Claude.ID != "" {
			a.Conversation = r.Claude.ID
		}
		if rec != nil && rec.Summary != "" {
			a.Summary, a.SummaryAt = awayLine(rec.Summary), rec.UpdatedAt
		}
		out = append(out, a)
		return &out[len(out)-1]
	}
	for _, t := range list {
		if !isSession(t.Record) || ended[t.Record.ID] {
			continue
		}
		rec := t.Auto
		if t.Returning {
			rec = saved(t.Record)
		}
		if t.Session != nil && t.Session.Summary != "" {
			rec = t.Session // the one its agent wrote
		}
		a := add(t.Record, rec)
		a.Open, a.Unheard = true, unheard[t.Record.ID]
		if t.Branch != "" && !shortCommit(t.Branch) && t.Branch != a.Branch {
			a.Branch, a.BranchSeen = t.Branch, 0
		}
		if c := doing(t.Record); c != nil {
			a.State, a.Why, a.Asks = string(c.State), awayLine(c.Stopped), awayLine(cmp.Or(c.NeedsYou, c.Look))
			if !c.Since.IsZero() {
				a.Since = c.Since.Unix()
			}
			a.Waiting = c.State == claude.NeedsYou || c.Look != ""
		}
		a.Waiting = a.Waiting || called[t.Record.ID]
	}
	records := make([]*protocol.SessionRecord, len(closed))
	eachAtOnce(len(closed), func(i int) {
		if isSession(closed[i].Record) {
			records[i] = saved(closed[i].Record)
		}
	})
	for i, c := range closed {
		if !isSession(c.Record) {
			continue
		}
		a := add(c.Record, records[i])
		a.ClosedAt, a.Why, a.OnPurpose = c.At/1000, awayLine(c.Reason), onPurpose(c.Reason)
	}
	return out
}

// folderGone reports whether folder dir isn't there any more.
func folderGone(dir string) bool {
	if dir == "" {
		return false
	}
	_, err := os.Stat(dir)
	return errors.Is(err, fs.ErrNotExist)
}

// onPurpose reports whether a tab closed for reason was closed by Ash or by an
// agent, or with its project, rather than its program ending or being lost.
func onPurpose(reason string) bool {
	return reason == whyWindow || reason == whyArchived || reason == whyFinished || reason == "close_tab" || strings.HasPrefix(reason, "close_tab, ")
}

// awayDecision is the shape of one of the decisions plugin's records; only
// what the page goes by is read.
type awayDecision struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Session   string `json:"session"`
	Tab       string `json:"tab"`
	State     string `json:"state"`
	Section   string `json:"section"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	Answer    struct {
		Option     int    `json:"option"`
		Text       string `json:"text"`
		AnsweredAt string `json:"answeredAt"`
	} `json:"answer"`
	Options []struct {
		Label string `json:"label"`
	} `json:"options"`
	Supersedes string `json:"supersedes"`
}

// awayReaders is how many files are opened at once. Opening one can take 2ms
// where something checks each, so 2,000 in turn took seconds.
const awayReaders = 32

// eachAtOnce does do for 0 to n-1, awayReaders at a time, and waits for them.
func eachAtOnce(n int, do func(i int)) {
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(awayReaders, n) {
		wg.Go(func() {
			for i := range next {
				do(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
}

// readDecisions is every decision under dir (dir/<repo folder>/d<n>.json),
// and how many couldn't be read. Folders of replayed test runs are left out.
func readDecisions(dir string) (out []away.Decision, bad int) {
	if dir == "" {
		return nil, 0
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*", "d[0-9]*.json"))
	files = slices.DeleteFunc(files, func(file string) bool {
		return strings.Contains(filepath.Base(filepath.Dir(file)), "replay")
	})
	read := make([]away.Decision, len(files)) // in the files' order, whichever is read first
	eachAtOnce(len(files), func(i int) { read[i] = readDecision(files[i]) })
	for _, d := range read {
		if d.ID == "" {
			bad++
			continue
		}
		out = append(out, d)
	}
	return out, bad
}

// readDecision is the decision in file. One that couldn't be read has no ID.
func readDecision(file string) away.Decision {
	data, err := os.ReadFile(file)
	if err != nil {
		return away.Decision{}
	}
	var f awayDecision
	if err := decodeLoose(data, &f); err != nil || f.ID == "" {
		return away.Decision{}
	}
	d := away.Decision{ID: f.ID, Dir: filepath.Base(filepath.Dir(file)), Title: awayLine(f.Title), Tab: f.Tab, Conversation: f.Session, State: f.State, Section: f.Section,
		Created: unixOf(f.CreatedAt), Updated: unixOf(f.UpdatedAt), AnsweredAt: unixOf(f.Answer.AnsweredAt), Supersedes: f.Supersedes}
	if n := f.Answer.Option; n > 0 && n <= len(f.Options) {
		d.Answer = awayLine(f.Options[n-1].Label)
	}
	if t := awayLine(f.Answer.Text); t != "" {
		d.Answer = strings.TrimPrefix(d.Answer+". "+t, ". ")
	}
	return d
}

func unixOf(at string) int64 {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// awayRepos asks git about every repo of in's projects and sessions at once,
// for commits since since. silent is those it didn't answer for.
func awayRepos(in away.Input, since int64) (read map[string]away.Repo, silent []string) {
	var roots []string
	for _, p := range in.Projects {
		roots = append(roots, p.Repo)
	}
	for _, s := range in.Sessions {
		roots = append(roots, s.Repo)
	}
	slices.Sort(roots)
	read = map[string]away.Repo{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, root := range slices.Compact(roots) {
		if _, err := os.Stat(filepath.Join(root, ".git")); root == "" || err != nil {
			continue // a folder in no repo has nothing to ask about
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := awayRepo(root, since)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				log.Printf("server: git can't say what happened in %s: %v", root, err)
				silent = append(silent, root)
				return
			}
			read[root] = r
		}()
	}
	wg.Wait()
	slices.Sort(silent)
	return read, silent
}

// awayRepo is the repo at root: its branches, and what went on to its main
// branch since since, here or on origin as last fetched.
func awayRepo(root string, since int64) (away.Repo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), awayGit)
	defer cancel()
	refs, err := gitSays(ctx, root, "for-each-ref", "--format=%(refname) %(objectname) %(symref)", "refs/heads", "refs/remotes/origin")
	if err != nil {
		return away.Repo{}, err
	}
	r := away.Repo{Tips: map[string]string{}}
	remote := map[string]bool{}
	for line := range strings.Lines(refs) {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		if name, ok := strings.CutPrefix(f[0], "refs/heads/"); ok {
			r.Tips[name] = f[1]
		} else if name := strings.TrimPrefix(f[0], "refs/remotes/origin/"); name != "HEAD" {
			remote[name] = true
		} else if len(f) == 3 {
			r.Main = strings.TrimPrefix(f[2], "refs/remotes/origin/")
		}
	}
	for _, name := range []string{"main", "master"} {
		if r.Main == "" && (r.Tips[name] != "" || remote[name]) {
			r.Main = name
		}
	}
	var from []string
	if r.Tips[r.Main] != "" {
		from = append(from, "refs/heads/"+r.Main)
	}
	if remote[r.Main] {
		from = append(from, "refs/remotes/origin/"+r.Main)
	}
	if len(from) == 0 {
		return r, nil // no main branch to have had anything merged
	}
	args := append([]string{"log", "--first-parent", "--since=@" + strconv.FormatInt(since, 10), "--format=%h%x1f%P%x1f%ct%x1f%s"}, from...)
	said, err := gitSays(ctx, root, append(args, "--")...)
	if err != nil {
		return away.Repo{}, err
	}
	for line := range strings.Lines(said) {
		f := strings.SplitN(strings.TrimSuffix(line, "\n"), "\x1f", 4)
		if len(f) < 4 {
			continue
		}
		c := away.Commit{ID: f[0], Subject: awayLine(f[3])}
		c.At, _ = strconv.ParseInt(f[2], 10, 64)
		if parents := strings.Fields(f[1]); len(parents) > 1 {
			c.Merged = parents[1]
		}
		r.Commits = append(r.Commits, c)
	}
	return r, nil
}

// gitSays is what git prints for args in the repo at root. It takes no locks,
// so it's never in the way of a session's own git.
func gitSays(ctx context.Context, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "-C", root}, args...)...)
	cmd.WaitDelay = time.Second
	var errs bytes.Buffer
	cmd.Stderr = &errs
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, claude.OneLine(errs.String()))
	}
	return string(out), nil
}
