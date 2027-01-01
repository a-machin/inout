package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/AaronMachin/inout/internal/barorder"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
	"io/fs"
	"log"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/agent"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/unseen"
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
// Project is the InOut project's id ("" at the top level), with its name and
// its main agent's tab id; Repo is the tab's git root.
type listedTab struct {
	ID          string `json:"id"`
	Number      int    `json:"number"`
	Name        string `json:"name"`
	Emoji       string `json:"emoji,omitempty"`
	Project     string `json:"project,omitempty"`
	ProjectName string `json:"projectName,omitempty"`
	Main        string `json:"main,omitempty"`
	Repo        string `json:"repo,omitempty"`
	Role        string `json:"role,omitempty"`
	Key         string `json:"key,omitempty"`
	Title       string `json:"title,omitempty"`
	Parent      string `json:"parent,omitempty"`
	Group       string `json:"group,omitempty"`
	State       string `json:"state"`
	// NeedsYou is what the tab's Claude asked, while it waits on A.
	NeedsYou string `json:"needsYou,omitempty"`
	// Stopped is why its turn stopped, for the state error, and Background how
	// many commands and agents it left running while it says working.
	Stopped    string `json:"stopped,omitempty"`
	Background int    `json:"background,omitempty"`
	// Notes is the path of the tab's notes file, once it has one, so
	// Claude's record of it can be read beside it.
	Notes       string `json:"notes,omitempty"`
	IdleSeconds int    `json:"idleSeconds"`
	OpenedByMe  bool   `json:"openedByMe"`
	Agent       string `json:"agent,omitempty"` // the agent it runs, by id, when that isn't Claude
	// RepoHome is the repo's home; only whoami gives it.
	RepoHome *repoHome `json:"repoHome,omitempty"`
}

// shellTab is a float's own shell as whoami describes it: a listedTab with no
// number, as it's in no list. Number hides listedTab's and is never set.
type shellTab struct {
	listedTab
	Number *int `json:"number,omitempty"`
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

// startSessionArgs is what start-session is sent: the role to start as
// (never the harness), its first prompt, the key and title that name it,
// and where it starts: cwd, or a new git worktree on branch worktree.
type startSessionArgs struct {
	Role     string `json:"role"`
	Prompt   string `json:"prompt"`
	Key      string `json:"key"`
	Title    string `json:"title"`
	Cwd      string `json:"cwd"`
	Worktree string `json:"worktree"`
	Agent    string `json:"agent"` // "" for the role's, or the default
	Model    string `json:"model"`
}

// forumPostArgs is what forum-post is sent.
type forumPostArgs struct {
	Kind    string   `json:"kind"`
	Text    string   `json:"text"`
	Affects []string `json:"affects"`
	ReplyTo string   `json:"replyTo"`
	Later   []string `json:"later"`   // those in Affects with nothing to do about it now
	Project string   `json:"project"` // another project's forum, by id or name

	Summary   string `json:"summary"`   // the post in a sentence for A ("" from an older session)
	NeedsUser bool   `json:"needsUser"` // A has to do or decide something

	Corrects string `json:"corrects"` // the poster's own post this puts right
	Wrong    string `json:"wrong"`    // the words in it that were wrong, "" for all of it
}

// errNotInProject is why the forum ops refuse a tab at the top level.
var errNotInProject = errors.New("this tab isn't in a project")

// forumPending is what forum-pending answers: the posts waiting for the
// calling tab (now marked as given to it) and the name of their project.
type forumPending struct {
	Project string      `json:"project,omitempty"`
	Posts   []work.Post `json:"posts,omitempty"`
	// Corrected is what it read that has been corrected since, in any forum.
	Corrected []correctedNote `json:"corrected,omitempty"`
}

// registerMCPCalls adds the ops `inout mcp` uses to see and tidy tabs
// (it also uses look, offer, new-tab, goto and notes-path).
func (s *Server) registerMCPCalls() {
	s.calls["whoami"] = func(caller string, _ json.RawMessage) (any, error) {
		from, err := s.callerRecord("whoami", caller)
		if err != nil {
			return nil, err
		}
		if from.FloatShell || from.SpaceTab() {
			tab := s.tabs.Get(caller)
			if tab == nil {
				return nil, fmt.Errorf("no tab has the id %s", caller)
			}
			l := s.describe(tab, from, s.mainOf, time.Now())
			l.RepoHome = s.repoHomeOf(from)
			return shellTab{listedTab: l}, nil
		}
		// A tab's float isn't in the bar: it is its tab.
		own := s.lookTab(caller)
		for _, l := range s.listed(from, time.Now()) {
			if l.ID == own {
				if from.FloatOf != "" {
					// The Claude asking is the float's, which has no role.
					l.Role = from.Role
					if c := doing(from); c != nil {
						l.State = string(c.State)
					}
				}
				l.RepoHome = s.repoHomeOf(store.TabRecord{ProjectID: l.Project, Repo: l.Repo})
				return l, nil
			}
		}
		return nil, fmt.Errorf("no tab has the id %s", own)
	}
	// A tab's posts are for its own Claude: a Claude in a float, like queued
	// text, is given none of them and marks none as given.
	s.calls["forum-pending"] = func(caller string, _ json.RawMessage) (any, error) {
		from, err := s.callerRecord("forum-pending", caller)
		if err != nil {
			return nil, err
		}
		if from.InFloat() || s.writesTour(caller) {
			return forumPending{}, nil
		}
		tab := caller
		a := forumPending{Posts: s.unseenPosts(tab)}
		a.Corrected = s.correctedFor(tab, a.Posts)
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
			IDs       []string        `json:"ids"`
			Corrected []correctedNote `json:"corrected"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		from, err := s.callerRecord("forum-delivered", caller)
		if err != nil {
			return nil, err
		}
		if !from.InFloat() {
			s.markDelivered(caller, a.IDs)
			for _, c := range a.Corrected {
				s.markTold(caller, c)
			}
		}
		return "ok", nil
	}
	// With own, only the tabs of the caller's project: what list_tabs asks
	// for, as every tab there is comes to 25 KB of a session's context. At
	// the top level it is still all of them.
	s.calls["list"] = func(caller string, raw json.RawMessage) (any, error) {
		from, err := s.callerRecord("list", caller)
		if err != nil {
			return nil, err
		}
		var a struct {
			Own bool `json:"own"`
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
		}
		list := s.listed(from, time.Now())
		if a.Own && from.ProjectID != "" {
			list = slices.DeleteFunc(list, func(l listedTab) bool { return l.Project != from.ProjectID && !l.OpenedByMe })
		}
		return list, nil
	}
	s.calls["update-tab"] = func(caller string, raw json.RawMessage) (any, error) {
		var a updateTabArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if a.ID == "" {
			a.ID = caller // a float is itself, not the tab it floats over
		}
		if err := s.touchListed("update-tab", caller, a.ID); err != nil {
			return nil, err
		}
		if a.Name != nil {
			s.tabs.Rename(a.ID, claude.OneLine(*a.Name))
			s.acted(caller, a.ID, "renamed", "")
		}
		if a.Group != nil {
			group := claude.OneLine(*a.Group)
			set := func(r *store.TabRecord) bool {
				changed := r.Group != group
				r.Group = group
				return changed
			}
			if !s.tabs.updateReturning(a.ID, set) {
				s.tabs.update(a.ID, set)
			}
			s.acted(caller, a.ID, "grouped", "")
		}
		if a.Position > 0 {
			s.tabs.Move(a.ID, a.Position-1)
			s.acted(caller, a.ID, "moved", "")
		}
		return "ok", nil
	}
	s.calls["close-tab"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			ID        string `json:"id"`
			Confirmed string `json:"confirmed"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		return s.closeFor(caller, a.ID, a.Confirmed)
	}
	s.calls["flag-tab"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if _, err := s.touch("flag-tab", caller, a.ID); err != nil {
			return nil, err
		}
		line := claude.FlagLine(a.Text)
		if line == "" {
			said, err := s.clearFlag(caller, a.ID)
			if err == nil && said == flagCleared {
				s.acted(caller, a.ID, "cleared the flag", "")
			}
			return said, err
		}
		said, err := s.lookStuck(a.ID, line, caller != a.ID)
		if err != nil {
			return nil, err
		}
		s.acted(caller, a.ID, "flagged", "")
		return said, nil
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
	s.callsBy["start-session"] = s.startSession
	s.calls["forum-post"] = func(caller string, raw json.RawMessage) (any, error) {
		var a forumPostArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		r, target, err := s.forumTarget("forum-post", caller, a.Project)
		if err != nil {
			return nil, err
		}
		if target.Archived && target.TabsKept {
			// It archived itself for being quiet, and its tabs are there.
			s.bringBackKept(target.ID)
			target.Archived = false
		}
		if target.Archived && target.ID != r.ProjectID {
			return nil, fmt.Errorf("%s is archived, so nothing is posted to its forum", target.Name)
		}
		from, err := s.forumPoster(caller, r)
		if err != nil {
			return nil, err
		}
		if target.ID != r.ProjectID {
			// Someone from outside: the post says where they are from, so
			// the project's readers can tell it from its own sessions'.
			if r.Kind == "forum" {
				return nil, errors.New("the forum tab only posts to its own project's forum")
			}
			from.Home, from.HomeID = s.homeName(r.ProjectID), r.ProjectID
			// From outside, a post is for the project's main agent and no
			// one else (it wakes it, and it decides what to do): affects is
			// main, whether given or not.
			for _, n := range a.Affects {
				if n != "main" {
					return nil, fmt.Errorf("a post to another project's forum is for its main agent only, so affects is main, not %q", n)
				}
			}
			if a.Corrects == "" || len(a.Affects) > 0 {
				a.Affects = []string{"main"}
			} // a correction is for whoever read the post, and wakes nobody unless it says so
		}
		if strings.TrimSpace(a.Text) == "" {
			return nil, errors.New("a post needs text")
		}
		records := projectRecords(s.tabs.List(), target.ID)
		if err := laterNames(records, a.Later, a.Affects); err != nil {
			return nil, err
		}
		affects, tabs, none := addressed(records, a.Affects)
		post := work.Post{From: from,
			Kind: a.Kind, Text: a.Text, Affects: affects, Tabs: tabs, ReplyTo: a.ReplyTo, Later: laterFor(records, a.Later),
			Summary: summaryOf(a.Summary), NeedsUser: a.NeedsUser}
		if a.Corrects != "" || a.Wrong != "" {
			if post, err = s.correcting(target, post, a.Corrects, a.Wrong); err != nil {
				return nil, err
			}
		}
		follows := s.followed(target.ID, records, post)
		post.Tabs = append(post.Tabs, follows...)
		posted, err := s.postToForum(target.ID, post)
		if err != nil {
			return nil, err
		}
		// History only, no toast: whether a post shows one is for the window.
		line := posted.Kind + ": " + firstLineOf(posted.Text)
		if posted.Summary != "" {
			line = posted.Kind + ": " + posted.Summary
		}
		if from.Home != "" {
			line = "(from " + from.Home + ") " + line
		}
		s.recordIn(target.ID, protocol.NotifyForum, caller, line, "")
		says := ""
		if posted.Corrects == "" {
			says = s.whoIsWoken(target.ID, posted, follows, r.Kind == "forum")
		}
		if len(none) > 0 {
			// Posted all the same: the poster is told, so a typo ("mian",
			// "1b") isn't a post nobody is ever woken for.
			where, who := "this project", ""
			if target.ID != r.ProjectID {
				where = target.Name
			} else if r.Kind != "forum" { // whose @ takes only a key
				who = whoThereIs(records, r.ID)
			}
			if says != "" {
				says = ". Also, " + says
			}
			return posted.ID + ", but " + namedNobody(records, none, where) + who + says, nil
		}
		if posted.Corrects != "" {
			return posted.ID + ", " + s.whoIsTold(target.ID, posted), nil
		}
		if says != "" {
			return posted.ID + ", " + says, nil
		}
		return posted.ID, nil
	}
	s.calls["forum-read"] = s.forumRead
	s.calls["forum-view"] = s.forumView
	s.calls["project-path"] = func(caller string, _ json.RawMessage) (any, error) {
		r, err := s.projectCaller("project-path", caller)
		if err != nil {
			return nil, err
		}
		return paths.ProjectDir(r.ProjectID), nil
	}
	s.calls["notes-line"] = s.notesLine
	s.calls["space-open"] = s.spaceOpen
	s.calls["esc-unused"] = s.escUnused
	s.calls["esc-used"] = s.escUsed
	s.callsBy["send-tab"] = func(caller string, pid int, raw json.RawMessage) (any, error) {
		var a struct {
			ID    string   `json:"id"`
			Text  string   `json:"text"`
			Enter bool     `json:"enter"`
			Keys  []string `json:"keys"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		if len(a.Keys) > 0 {
			if a.Text != "" || a.Enter {
				return nil, errors.New("nothing was typed or pressed: give either text or keys, with enter as one of the keys")
			}
			if err := s.pressFor(caller, a.ID, a.Keys); err != nil {
				return nil, err
			}
			return "ok", nil
		}
		if _, err := s.touch("send-tab", caller, a.ID); err != nil {
			return nil, err
		}
		if err := s.noDevCopyTyped(caller, pid, a.ID, a.Text, a.Enter); err != nil {
			return nil, err
		}
		noEnter, err := s.sendFor(caller, s.whoseDoing(caller, pid), a.ID, a.Text, a.Enter)
		if err != nil {
			return nil, err
		}
		if noEnter != nil {
			return "typed, but Enter wasn't pressed: " + noEnter.Error() + ". The text waits there until the user presses Enter in that tab", nil
		}
		return "ok", nil
	}
}

// startSession is start-session: a session started as a role, on the agent
// chosen for it, under the
// caller (a float's tab, for a float), in the caller's project, opened by
// the caller's session so it may send to and close it. The tab is named
// "<key> <title>", or after the role when there's no key. Nothing the
// caller sends chooses the project, and the harness's role, which may read
// every tab, is never started here.
func (s *Server) startSession(caller string, pid int, raw json.RawMessage) (any, error) {
	var a startSessionArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	if _, err := s.callerRecord("start-session", caller); err != nil {
		return nil, err
	}
	switch {
	case a.Role == "":
		return nil, errors.New("start_session needs a role")
	case strings.EqualFold(claude.OneLine(a.Key), "main"):
		// Key main is what makes a tab its project's main agent.
		return nil, errors.New("a project's main agent is made with project_create, not start_session")
	case strings.EqualFold(claude.OneLine(a.Key), aKey):
		// Key A is who A's forum posts come from.
		return nil, errors.New("key A is the user's own")
	case claude.OneLine(a.Key) == "" && strings.EqualFold(strings.TrimSpace(claude.OneLine(a.Title)), aKey):
		// With no key, the title is the session's name in the forum.
		return nil, errors.New("a session with no key can't be titled A, the user's own name in the forum")
	case a.Cwd != "" && a.Worktree != "":
		return nil, errors.New("give a cwd or a worktree, not both")
	}
	if key := claude.OneLine(a.Key); key != "" {
		// Two sessions with one key would both be woken for its posts.
		if t := s.tabs.Get(s.lookTab(caller)); t != nil && t.Record.ProjectID != "" {
			for _, r := range projectRecords(s.tabs.List(), t.Record.ProjectID) {
				if strings.EqualFold(r.Key, key) {
					return nil, fmt.Errorf("tab %s is already %s in this project", r.ID, r.Key)
				}
			}
		}
	}
	role, err := startableRole(a.Role)
	if err != nil {
		return nil, err
	}
	project := ""
	if t := s.tabs.Get(s.lookTab(caller)); t != nil {
		project = t.Record.ProjectID
	}
	choice, err := s.chooseForAgent(agent.Pick{Agent: a.Agent, Model: a.Model}, role, project)
	if err != nil {
		return nil, err
	}
	if _, err := saidPrompt(a.Prompt); err != nil { // before a worktree is made for it
		return nil, err
	}
	by := s.whoseDoing(caller, pid) // before git, as the caller may go meanwhile
	cwd := a.Cwd
	if a.Worktree != "" {
		repo := ""
		if t := s.tabs.Get(s.lookTab(caller)); t != nil {
			repo = t.Record.Repo
		}
		if cwd, err = addWorktree(repo, a.Worktree, ""); err != nil {
			return nil, err
		}
		// Open refuses a caller (or a float's tab) that closed while git ran,
		// so no session starts that nobody is waiting for.
	}
	tab, err := s.openSession(caller, role, Opening{Cwd: cwd, Prompt: a.Prompt, Key: a.Key, Title: a.Title, Under: true, Choice: &choice, PlacedBy: by})
	if err != nil {
		return nil, err
	}
	return answerOpened(tab, a.Prompt, role.Name, a.Model), nil
}

// startableRole is role name from the roles folder, for starting a session in.
// The harness's role is never started this way.
func startableRole(name string) (roles.Role, error) {
	if name == roles.Harness {
		return roles.Role{}, errors.New("only InOut starts the harness")
	}
	role, err := roles.Load(paths.Roles(), name)
	if errors.Is(err, fs.ErrNotExist) {
		return roles.Role{}, fmt.Errorf("no role %s", name)
	}
	if err != nil {
		return roles.Role{}, errors.New(roleWhy(name, err))
	}
	return role, nil
}

// openSession opens a session started as role from tab caller, on o.Choice, or
// on Claude without one (as every main agent is), placed and
// put in a project as o says, named "<key> <title>", or after the role when
// there's no key. It is what start-session, project-create and
// project-grow share; only the last two give key main.
func (s *Server) openSession(caller string, role roles.Role, o Opening) (*Tab, error) {
	o.Kind, o.Role = "claude", role
	title := claude.OneLine
	if caller == "" { // the user's, such as a project's name
		title = unseen.TypedLine
	}
	o.Key, o.Title = claude.OneLine(o.Key), title(o.Title)
	o.Name = strings.TrimSpace(o.Key + " " + o.Title)
	if o.Key == "" {
		o.Name = role.Label
		if o.Name == "" {
			o.Name = role.Name
		}
	}
	return s.tabs.Open(caller, o)
}

// worktreeWait is the most time `git worktree add` gets before it is
// stopped. The MCP side waits longer than this for a start_session with a
// worktree (mcp.worktreeCallWait), so it hears the answer. A variable so
// tests can shorten it.
var worktreeWait = 60 * time.Second

// addWorktree runs `git worktree add <repo>-<branch> -b <branch>` in repo
// and gives the new folder, at commit from, or at repo's HEAD with "". A name git wouldn't take as a branch is refused
// before anything is made; git's own refusal is the error. Git is killed
// after worktreeWait.
func addWorktree(repo, branch, from string) (string, error) {
	if repo == "" {
		return "", errors.New("this tab's repo isn't known yet")
	}
	checked := perflog.Ran("git")
	bad := strings.HasPrefix(branch, "-") || exec.Command("git", "check-ref-format", "refs/heads/"+branch).Run() != nil
	checked()
	if bad {
		return "", fmt.Errorf("%q isn't a name git takes for a branch", branch)
	}
	dir := repo + "-" + branch
	ctx, cancel := context.WithTimeout(context.Background(), worktreeWait)
	defer cancel()
	args := []string{"-C", repo, "worktree", "add", dir, "-b", branch}
	if from != "" {
		args = append(args, from)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = gitEnv()
	defer perflog.Ran("git")()
	cmd.WaitDelay = time.Second // a child holding git's output open doesn't hold the call
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", fmt.Errorf("git worktree add took longer than %v, so it was stopped (%s may be half made)", worktreeWait, dir)
	}
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}
	return dir, nil
}

// forumPoster is who a post from tab caller, speaking for r (see
// projectCaller), comes from. The forum tab's program is A's, so its posts
// come from A, with no tab. Nothing else posts as A: a float over the
// forum tab isn't the forum, and a tab with A's key is refused.
func (s *Server) forumPoster(caller string, r store.TabRecord) (work.From, error) {
	if r.Kind == "forum" {
		if r.ID != caller {
			return work.From{}, errors.New("only the forum itself posts from the forum tab")
		}
		return work.From{Key: aKey}, nil
	}
	if r.Kind == "board" {
		return work.From{}, errors.New("the board doesn't post to the forum")
	}
	if r.Kind == "notes" {
		return work.From{}, errors.New("the notes don't post to the forum")
	}
	if strings.EqualFold(r.Key, aKey) {
		return work.From{}, errors.New("only the user posts as A")
	}
	return work.From{Tab: r.ID, Key: r.Key, Title: r.Title}, nil
}

// aKey is the key A's own posts come from.
const aKey = "A"

// projectCaller is the record of the tab caller speaks for in its project
// (a float's tab, for a float), which op has to come from. A tab at the top
// level is refused.
func (s *Server) projectCaller(op, caller string) (store.TabRecord, error) {
	if _, err := s.callerRecord(op, caller); err != nil {
		return store.TabRecord{}, err
	}
	r, err := s.callerRecord(op, s.lookTab(caller))
	if err != nil {
		return store.TabRecord{}, err
	}
	if r.ProjectID == "" {
		return store.TabRecord{}, errNotInProject
	}
	return r, nil
}

// forumTarget is the tab caller speaks for (as projectCaller) and the project
// whose forum an op is about: the one named (by id, or by name ignoring
// case), else the caller's own. Any tab may name any project, a tab at the
// top level included; with none named a tab at the top level is refused. A
// name that is no project is refused, so nothing is made for a typo.
func (s *Server) forumTarget(op, caller, named string) (store.TabRecord, work.Project, error) {
	r, err := s.projectCaller(op, caller)
	if named = strings.TrimSpace(named); named != "" {
		if _, cerr := s.callerRecord(op, caller); cerr != nil {
			return store.TabRecord{}, work.Project{}, cerr
		}
		if r, err = s.callerRecord(op, s.lookTab(caller)); err != nil {
			return store.TabRecord{}, work.Project{}, err
		}
		p, ok := work.Project{}, false
		if s.work != nil {
			if p, ok = s.work.Get(named); !ok {
				p, ok = s.work.FindByName(named)
			}
		}
		if !ok && r.ProjectID != "" && named == r.ProjectID {
			// The caller's own project, even if the store doesn't list it.
			p, ok = work.Project{ID: r.ProjectID, Name: r.ProjectID}, true
		}
		if !ok {
			return store.TabRecord{}, work.Project{}, fmt.Errorf("no project is called %q (projects_list gives the ids and names)", named)
		}
		return r, p, nil
	}
	if err != nil {
		if errors.Is(err, errNotInProject) {
			err = errors.New(errNotInProject.Error() + ", so name the project with project")
		}
		return store.TabRecord{}, work.Project{}, err
	}
	p, _ := work.Project{}, false
	if s.work != nil {
		p, _ = s.work.Get(r.ProjectID)
	}
	if p.ID == "" {
		// A project the store doesn't list (an old one): its forum still works.
		p = work.Project{ID: r.ProjectID, Name: r.ProjectID}
	}
	return r, p, nil
}

// homeName is the name of project id for a post's "from", or "no project"
// for a tab at the top level.
func (s *Server) homeName(id string) string {
	if id == "" {
		return "no project"
	}
	if s.work != nil {
		if p, ok := s.work.Get(id); ok && p.Name != "" {
			return p.Name
		}
	}
	return id
}

// notTakingInput is why text can't be typed into a tab.
const notTakingInput = "the tab isn't taking input"

// typeInto types text into tab id, pressing Enter after it if enter, through
// the tab's input queue so it lands in order with A's keys. It fails when
// the tab isn't taking input, or is asleep, which wakes it.
func (s *Server) typeInto(id, text string, enter bool) error {
	if !s.up(id) {
		return s.whyAsleep(id)
	}
	if t := s.tabs.Get(id); t != nil {
		if why := untypable(t, text); why != nil {
			return fmt.Errorf("the tab %w", why)
		}
	}
	if !s.input(id, "text from Claude", func(in *tabInput) {
		if _, err := in.typeText(s, text, enter); err != nil { // it may have changed since
			log.Printf("server: text for tab %s wasn't typed: it %v", id, err)
		}
	}) {
		return errors.New(notTakingInput)
	}
	return nil
}

// typeText is typeInto on the tab's input goroutine. Everything InOut types for
// a session or a plugin comes through here, so this is where Enter is left out
// of another agent's tab when it might answer a question there: noEnter is why.
// With err nothing was typed.
func (in *tabInput) typeText(s *Server, text string, enter bool) (noEnter, err error) {
	s.tabs.readSignal(in.id)
	if t := s.tabs.Get(in.id); t != nil && otherAgent(t) {
		if err := untypable(t, text); err != nil { // it may have changed since the caller asked
			return nil, err
		}
		if enter {
			noEnter = enterHeld(t)
			enter = noEnter == nil
		}
	}
	in.withTerm(s, func(tm *term.Term) {
		// Left there without enter, it's something not sent, as if A had typed it.
		switch {
		case enter:
			s.drafting(in.id, false)
		case text != "":
			// The mark goes when an earlier prompt is taken up, though A may
			// have typed since: what is in the box unmarked is A's.
			if tab := s.tabs.Get(in.id); tab != nil && !tab.Record.Draft && halfTyped(tab) {
				s.drafting(in.id, true)
			}
			s.setWakeFact(in.id, func(f *wakeFacts) { f.Entered = false })
			s.tabs.leaveDraft(in.id)
		}
		if enter || runsALine(text) {
			s.tabs.sent(in.id, true) // before a shell can start on it
		}
		if text != "" {
			s.tabs.typedFor(in.id, text)
			tm.Paste(text)
		}
		if enter {
			s.tabs.entered(in.id)
			tm.SendKey(uv.Key{Code: uv.KeyEnter})
		}
	})
	return noEnter, nil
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
	if err := s.mayTouchNow(op, from, tab.Record); err != nil {
		return nil, err
	}
	return tab, nil
}

// touchListed is touch for an op that also reaches a tab still to be brought
// back, which has only its record.
func (s *Server) touchListed(op, caller, id string) error {
	from, err := s.callerRecord(op, caller)
	if err != nil {
		return err
	}
	if id == "" {
		return errors.New("no tab id given")
	}
	r, listed := s.tabs.listedRecord(id)
	if !listed {
		return fmt.Errorf("no tab has the id %s", id)
	}
	if err := s.mayTouchNow(op, from, r); err != nil {
		return err
	}
	return nil
}

// mainOf is the id of project's main agent tab (Key main), "" when it has
// none.
func (s *Server) mainOf(project string) string {
	return mainIn(s.tabs.List(), project)
}

// mainIn is mainOf for list, by Order: the first of project's tabs with
// key main.
func mainIn(list []*Tab, project string) string {
	for _, tab := range list {
		if r := tab.Record; r.ProjectID == project && r.Key == "main" {
			return r.ID
		}
	}
	return ""
}

// numberOf is tab id's number in its list on screen (a float's is its
// tab's), "" when it isn't in one, as a main agent isn't.
func (s *Server) numberOf(id string) string {
	id = s.lookTab(id)
	if n := s.numbering()(id); n > 0 {
		return fmt.Sprint(n)
	}
	return ""
}

// calledTab is tab id in a refusal: "tab 3", or "the tab kitchen" for one with
// no number.
func (s *Server) calledTab(id string) string {
	if n := s.numberOf(id); n != "" {
		return "tab " + n
	}
	if r, ok := s.tabs.listedRecord(id); ok {
		return "the tab " + tabTitle(r)
	}
	return "tab " + id
}

// andNumber is ", tab 3" to follow tab id's name, "" for one with no number.
func (s *Server) andNumber(id string) string {
	if n := s.numberOf(id); n != "" {
		return ", tab " + n
	}
	return ""
}

// numbering is a tab's number as the window's list shows it: its place in
// its own project's list, the top level's counting a row for each project
// (barorder.Number), 0 for a tab not in the bar.
func (s *Server) numbering() func(id string) int { return numberingOf(s.tabs.List(), s.projects()) }

// projects is the InOut projects, none when there is no store.
func (s *Server) projects() []work.Project {
	if s.work == nil {
		return nil
	}
	return s.work.List()
}

// projectName is project id's name, "" for the top level or one gone.
func (s *Server) projectName(id string) string {
	if id != "" && s.work != nil {
		if p, ok := s.work.Get(id); ok {
			return p.Name
		}
	}
	return ""
}

// numberingOf is numbering for the tabs in all (floats and panels are left
// out) and those projects, so an event numbers tabs as they were when it
// happened.
func numberingOf(all []*Tab, projects []work.Project) func(id string) int {
	tabs, infos := numberingInfos(all, projects)
	return func(id string) int { return barorder.Number(tabs, infos, id) }
}

// numberingInfos is the tabs and projects numberingOf gives barorder, in the
// bar's order. Each tab has what the window's own list gives it to number by:
// its kind, key, role, project, depth, and its Claude's state and what it
// asked, so a number can follow the state shown in the second column.
func numberingInfos(all []*Tab, projects []work.Project) ([]protocol.TabInfo, []protocol.ProjectInfo) {
	list, depth := inTreeOrder(barTabs(slices.Clone(all)), projects)
	tabs := make([]protocol.TabInfo, len(list))
	for i, tab := range list {
		r := tab.Record
		tabs[i] = protocol.TabInfo{ID: r.ID, Kind: r.Kind, Key: r.Key, Role: r.Role, ProjectID: r.ProjectID, Depth: depth[r.ID]}
		if c := doing(r); c != nil {
			tabs[i].State, tabs[i].NeedsYou = shownState(c)
		}
	}
	infos := make([]protocol.ProjectInfo, len(projects))
	for i, p := range projects {
		infos[i] = protocol.ProjectInfo{ID: p.ID, Archived: p.Archived}
	}
	return tabs, infos
}

// barTabs is the tabs the bar shows, in its order: every listed tab but
// floats and panels.
func barTabs(list []*Tab) []*Tab {
	return slices.DeleteFunc(list, func(t *Tab) bool { return !t.Record.InBar() })
}

// listed is the tabs in the bar as caller sees them at now: every tab, in
// every project and the top level, each with its project. Numbers are as
// the window's list shows them (see numbering).
func (s *Server) listed(caller store.TabRecord, now time.Time) []listedTab {
	list := s.tabs.List()
	mains := map[string]string{} // project id to its main agent's tab, from mainOf
	number := s.numbering()
	var out []listedTab
	mainOf := func(project string) string {
		main, ok := mains[project]
		if !ok {
			main = s.mainOf(project)
			mains[project] = main
		}
		return main
	}
	for _, tab := range barTabs(list) {
		l := s.describe(tab, caller, mainOf, now)
		l.Number = number(l.ID)
		out = append(out, l)
	}
	return out
}

// describe is tab as caller sees it at now, without its number. mainOf gives
// a project's main agent's tab.
func (s *Server) describe(tab *Tab, caller store.TabRecord, mainOf func(project string) string, now time.Time) listedTab {
	r := tab.Record
	l := listedTab{ID: r.ID, Name: r.Name, Emoji: r.Emoji, Project: r.ProjectID, Repo: r.Repo,
		Role: r.Role, Key: r.Key, Title: r.Title,
		Parent: r.Parent, Group: r.Group, OpenedByMe: openedBy(caller, r),
		IdleSeconds: int(max(now.Sub(tab.LastOutput), 0) / time.Second)}
	if r.Kind == agentKind {
		l.Agent = agentIn(r).ID()
	}
	if r.ProjectID != "" {
		l.Main = mainOf(r.ProjectID)
		if s.work != nil {
			if p, ok := s.work.Get(r.ProjectID); ok {
				l.ProjectName = p.Name
				if l.Main == "" {
					l.Main = p.Main
				}
			}
		}
	}
	if c := doing(r); c != nil {
		l.Stopped, l.Background = c.Stopped, c.Background
		l.State, l.NeedsYou = shownState(c)
		if r.Asleep {
			l.State = "asleep"
		}
	}
	if r.NoteID != "" {
		l.Notes = filepath.Join(paths.Notes(s.tabs.repoOf(r)), r.NoteID+".md")
	}
	return l
}

// joinRows joins the rows that wrap onto the next into lines, with trailing
// spaces trimmed. rowLine[i] is the index in lines of rows[i].
func joinRows(rows []term.Plain) (lines []string, rowLine []int) {
	var line strings.Builder
	for _, r := range rows {
		rowLine = append(rowLine, len(lines))
		line.WriteString(r.Text)
		if !r.Wrapped {
			lines = append(lines, strings.TrimRight(line.String(), " "))
			line.Reset()
		}
	}
	if line.Len() > 0 {
		lines = append(lines, strings.TrimRight(line.String(), " "))
	}
	return lines, rowLine
}

// lastLines is the last n lines of tm's scrollback and then screen as plain
// text: a row that wraps onto the next is joined to it, trailing spaces go,
// and blank lines at the end (the screen below the cursor) are dropped.
func lastLines(tm *term.Term, n int) string {
	// One read, so the history can't move between reads.
	lines, _ := joinRows(tm.PlainLines(0, 1<<30))
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines[max(len(lines)-n, 0):], "\n")
}

// spaceOpen is the space-open call: a program in a tab asks for plugin
// Plugin's space Space to open over the tab. The window opens it, as if A
// had asked there, so it shows; the server only checks the space is real and
// that the plugin has it, and asks every window showing the tab. Arg goes to
// the plugin with the space/shown that follows, with where the caller is
// (askedFrom), as a decision's id is only its own within a repository. The
// notes are a tab now and not a space: asked for as one, the windows go to it.
func (s *Server) spaceOpen(caller string, raw json.RawMessage) (any, error) {
	var a struct {
		Plugin string `json:"plugin"`
		Space  string `json:"space"`
		Arg    string `json:"arg"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	if a.Plugin+"/"+a.Space == projectNotesSpace {
		if err := s.openNotesFrom(caller); err != nil {
			return nil, err
		}
		return "ok", nil
	}
	if p, _, ok := s.host.Catalogue().Space(a.Space); !ok || p.Manifest.ID != a.Plugin {
		return nil, fmt.Errorf("plugin %q has no space %q", a.Plugin, a.Space)
	}
	tab := s.toldTab(caller)
	windows := s.windowsOn(tab)
	for _, w := range s.clientsNow() {
		if w.searchedFrom(tab) {
			windows = append(windows, w) // it opens once A is back from the search
		}
	}
	if len(windows) == 0 {
		return nil, s.notOnTab(tab)
	}
	ask := spaceAsk{space: a.Plugin + "/" + a.Space, arg: a.Arg}
	if a.Arg != "" {
		ask.project, ask.repo = s.askedFrom(tab)
	}
	for _, w := range windows {
		w.mu.Lock()
		w.asked = ask
		w.mu.Unlock()
		w.send(protocol.Message{Type: protocol.TypeOpenSpace, Tab: tab, Space: a.Space})
	}
	return "ok", nil
}

// askedFrom is where tab is: its project's name and that project's repo, ""
// for a project with none, or with no project the tab's own repo.
func (s *Server) askedFrom(tab string) (project, repo string) {
	r, ok := s.tabs.listedRecord(tab)
	if !ok {
		return "", ""
	}
	if r.ProjectID == "" {
		return "", r.Repo
	}
	p, err := s.project(r.ProjectID)
	if err != nil {
		return "", r.Repo
	}
	repo, _, _ = projectRepo(p, s.tabs.List())
	return p.Name, repo
}

// escUnused is the esc-unused call: A pressed esc in tab caller and its
// program had nothing to leave. Every window showing the tab now is told, as
// what esc does there is the window's to say. None showing it isn't an error,
// as A may have just left.
func (s *Server) escUnused(caller string, _ json.RawMessage) (any, error) {
	return s.tellShowing("esc-unused", protocol.TypeEscUnused, caller)
}

// escUsed is the esc-used call: A pressed esc in tab caller and its program
// used it, so a float that esc would close stays up.
func (s *Server) escUsed(caller string, _ json.RawMessage) (any, error) {
	return s.tellShowing("esc-used", protocol.TypeEscUsed, caller)
}

// tellShowing sends every window showing tab caller a message of type kind.
func (s *Server) tellShowing(op, kind, caller string) (any, error) {
	if _, err := s.callerRecord(op, caller); err != nil {
		return nil, err
	}
	for _, w := range s.windows() {
		w.mu.Lock()
		showing := slices.Contains(w.inViewLocked(), caller)
		w.mu.Unlock()
		if showing {
			w.send(protocol.Message{Type: kind, Tab: caller})
		}
	}
	return "ok", nil
}
