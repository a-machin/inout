package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// demoProject is one project of the canvas's example (S01). Cwd is where
// its main agent starts, relative to the throwaway's folder ("" is the
// project's own folder, outside git). Main is its main agent's scenario.
type demoProject struct {
	Name, Ticket, Shape, Cwd, Main string
	Sessions                       []demoSession
	// Record is its main agent's record, if it has one.
	Record *demoRecord
	For    string // what it's for, as its settings have it
}

// demoSession is one session under a project's main agent. Cwd "" starts
// it where the main agent is.
type demoSession struct {
	Key, Title, Cwd, Scenario string
	Record                    *demoRecord
	// Auto is the summary InOut writes after each turn, for a session
	// with no record, and Notes what its agent has put in its summary.
	Auto  *demoAuto
	Notes []string
}

// demoAuto is the summary InOut writes after each turn, as the notes
// plugin writes it (its .claude.json).
type demoAuto struct {
	Title     string     `json:"title"`
	Summary   string     `json:"summary"`
	Now       string     `json:"now"`
	Tasks     []demoTask `json:"tasks"`
	Links     []demoLink `json:"links"`
	Decisions []string   `json:"decisions"`
	Details   []string   `json:"details"`
	Session   string     `json:"session"`
	At        int64      `json:"at"`
}

type demoTask struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

type demoLink struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Note  string `json:"note"`
}

// demoRecord is a session record as the decisions plugin writes it.
type demoRecord struct {
	Title, Summary, Now string
	Plan                []planItem
	Links               []recordLink
}

type planItem struct {
	Text   string `json:"text"`
	Status string `json:"status"`
}

type recordLink struct {
	URL   string `json:"url"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	State string `json:"state"`
}

// plan is n plan items, the first done done and the next one active.
func plan(n, done int, what string) []planItem {
	var out []planItem
	for i := range n {
		status := "todo"
		switch {
		case i < done:
			status = "done"
		case i == done:
			status = "active"
		}
		out = append(out, planItem{Text: fmt.Sprintf("%s %d", what, i+1), Status: status})
	}
	return out
}

// demoPost is one of S04's forum posts in Decisions revamp, from the
// session with key From.
type demoPost struct {
	From, Kind, Text string
	Affects          []string
	Summary          string
	ReplyTo          string // posts count from p1
}

const decisionsRevamp = "Decisions revamp"

// example is S01's projects, in S01's order, with S04 and S05's sessions
// in Decisions revamp. Sessions in Decisions revamp that are done start
// after the forum posts, so the posts don't wake them (see seed).
var example = []demoProject{
	{Name: "InOut", Shape: "single", Cwd: "repos/inout", Main: "demo:working:Edit internal/app/home.go:52\nsort the home screen by repo",
		Sessions: []demoSession{{Title: "Home by repo", Scenario: "demo:done::30"}}},
	{Name: decisionsRevamp, Shape: "planned", Cwd: "repos/inout", Main: "demo:working::31\nrun the decisions revamp plan",
		Record: &demoRecord{Title: decisionsRevamp, Summary: "9 of 12 workstreams done.",
			Now: "esc back to Claude (5J1) and the text box (5K1)", Plan: plan(12, 9, "Workstream")},
		Sessions: []demoSession{
			{Key: "1A1", Title: "Sending you can see", Cwd: "repos/inout-dr-sending", Scenario: "demo:working:Bash go test ./pane/...:41",
				Record: &demoRecord{Title: "Sending you can see", Summary: "Shows a send while it's on its way, with an undo line.",
					Now: "the undo line after a send", Plan: plan(5, 4, "Step")},
				Notes: []string{"Undo only covers the last send. Older ones would need a change on the server.",
					"Check the 5 second wait feels right before this is merged."}},
			{Key: "1C1", Title: "Popover float", Scenario: "demo:working::22",
				Auto: &demoAuto{Title: "Popover float", Summary: "Moves the decisions popover into a float, so it keeps its size when the window changes.",
					Now: "making esc put the keys back", Tasks: []demoTask{{"Float frame", "done", ""}, {"Keep its size", "done", ""},
						{"Esc and focus", "in_progress", "keys go to the wrong block"}, {"Tests", "pending", ""}},
					Links:     []demoLink{{"PR 398 popover float", "https://example.invalid/inout/pull/398", "Opened"}},
					Decisions: []string{"The float uses the same frame as the others, so there is one size rule."},
					Details:   []string{"Branch dr-popover, 4 commits."}}},
			{Key: "5J1", Title: "Esc back to Claude", Scenario: "demo:working:Bash make test:27\nesc from the pane goes back to Claude"},
			{Key: "5K1", Title: "Text box", Cwd: "repos/inout-dr-textbox", Scenario: "demo:working:Edit pane/text.go:38\nmake the text box take vim keys, as the palette's does",
				Record: &demoRecord{Title: "Text box", Summary: "Building the answer box in the decisions pane, with vim keys.",
					Now: "wiring vim keys into the box",
					Plan: []planItem{{"Box in the pane", "done"}, {"Key handler", "done"}, {"Palette's line editor", "done"},
						{"Vim keys", "active"}, {"Tests", "todo"}},
					Links: []recordLink{{URL: "https://example.invalid/inout/pull/412", Label: "PR 412", Kind: "pr", State: "open"}}}},
			{Key: "1B1", Title: "Session records", Scenario: "demo:done::64"},
			{Key: "2D1", Title: "Overlay", Scenario: "demo:done::55"},
			{Key: "2E1", Title: "Clarity check", Scenario: "demo:done::47"},
			{Key: "2F1", Title: "Dashboard", Scenario: "demo:done::71"},
			{Key: "3G1", Title: "Floating panel", Scenario: "demo:done::36"},
			{Key: "4H1", Title: "Integration", Scenario: "demo:done::59"},
		}},
	{Name: "InOut plugins", Shape: "single", Cwd: "repos/inout", Main: "demo:working:Edit plugins/tally/main.go:19"},
	{Name: "InOut redesign", Shape: "planned", Cwd: "repos/inout", Main: "demo:working:Read canvas/S01-top-level.dc.html:63"},
	{Name: "AB-642 Picnic weekend", Ticket: "AB-642", Shape: "single", Cwd: "repos/kitchen-timer-ab-642", Main: "demo:working:Edit app/Policies/PicnicPolicy.php:47"},
	{Name: "RFC-117 Shopping API", Ticket: "RFC-117", Shape: "planned", Cwd: "repos/kitchen-timer", Main: "demo:working:WebFetch:58"},
	// Its main agent is in no repo and its sessions are in two, so the guess is
	// unsure (the ?).
	{Name: "AB-425 PR 12 review", Ticket: "AB-425", Shape: "single", Main: "demo:working:Bash gh pr diff 12:35",
		Sessions: []demoSession{{Key: "P1", Title: "book-clue-dev side", Cwd: "repos/book-clue-dev", Scenario: "demo:done::18"},
			{Key: "P2", Title: "kitchen-timer side", Cwd: "repos/kitchen-timer", Scenario: "demo:done::22"}}},
	{Name: "Dev Env tooling", Shape: "single", Cwd: "repos/kitchen-timer", Main: "demo:done::26"},
	{Name: "Foundry game", Shape: "planned", Cwd: "repos/foundry-game-cardboard", Main: "demo:working::40",
		Sessions: []demoSession{{Key: "6.1", Title: "Panels", Scenario: "demo:working:Edit src/ui/panels.ts:33"}}},
	{Name: "General", Shape: "single", Cwd: "folders/general", Main: "demo:done::14"},
	{Name: "book-clue-dev catch-up", Shape: "single", Main: "demo:done::20",
		Sessions: []demoSession{{Key: "R1", Title: "release.sh change report", Scenario: "demo:done::29"}}},
	{Name: "AB-412 runbook", Ticket: "AB-412", Shape: "single", Main: "demo:done::11"},
	{Name: "AB-425/AB-864 tickets", Shape: "single", Main: "demo:done::9"},
}

// posts are S04's five posts in Decisions revamp.
var posts = []demoPost{
	{"main", "decision", "Text box uses the palette's line editor; no second vim implementation.", []string{"all"},
		"The answer box will edit text just as the palette does, vim keys included.", ""},
	{"5K1", "contract", "Esc in the text box first leaves insert mode; a second esc leaves the box.", []string{"5J1"}, "", ""},
	{"5J1", "question", "Does the box swallow esc while a send is pending?", []string{"5K1"}, "", ""},
	{"5K1", "note", "No: a pending send shows its undo line and esc still leaves.", []string{"5J1"}, "", "p3"},
	{"main", "status", "2F1 Dashboard merged.", []string{"main"}, "", ""},
}

// flips are the states seed-demo state gives once everything has started:
// 5J1 waits on A, and R1 in book-clue-dev catch-up flags A.
var flips = []demoFlip{
	{"5J1", "needs-you", "wants to run make test"},
	{"R1", "flagged", "can't find the old release tag"},
}

// repoNames are the git repos the example's sessions work in, and
// worktrees the branches checked out beside them.
var (
	repoNames = []string{"inout", "kitchen-timer", "foundry-game-cardboard", "book-clue-dev"}
	worktrees = []demoTree{{"inout", "dr-textbox"}, {"inout", "dr-sending"}, {"kitchen-timer", "ab-642"}}
)

// seedMarker is the file that says seed-demo made a folder, so a second
// run may remove it.
const seedMarker = ".seed-demo"

// callWait is the most time one server call gets.
const callWait = 10 * time.Second

// demo is what one throwaway is filled with.
type demo struct {
	projects  []demoProject
	posts     []demoPost
	postsIn   string // the project the posts are in
	flips     []demoFlip
	repos     []string
	worktrees []demoTree
	// The sessions settle waits for, by key: with a record read, waiting on
	// the user and flagged. Either of the last two can be "".
	records           []string
	needsYou, flagged string
}

// demoFlip is a state seed-demo state gives once everything has started.
type demoFlip struct{ Key, State, Text string }

// demoTree is a branch checked out beside its repo.
type demoTree struct{ Repo, Branch string }

// canvas is the canvas's example.
var canvas = demo{projects: example, posts: posts, postsIn: decisionsRevamp, flips: flips, repos: repoNames, worktrees: worktrees,
	records: []string{decisionsRevamp, "1A1", "5K1"}, needsYou: "5J1", flagged: "R1"}

// seeder fills one throwaway.
type seeder struct {
	demo
	root      string // the throwaway's folder, above its state
	decisions string
	harness   string // the main harness's tab
	out       io.Writer
	keys      map[string]string // session key (and project name for main agents) to tab id
}

// seed fills the throwaway named by the environment (guard has passed).
func seed(out io.Writer, d demo) (*seeder, error) {
	s := &seeder{demo: d, root: filepath.Dir(filepath.Clean(os.Getenv("INOUT_STATE_DIR"))),
		decisions: filepath.Clean(os.Getenv("INOUT_DECISIONS_DIR")), out: out, keys: map[string]string{}}
	var err error
	if s.harness, err = waitForHarness(); err != nil {
		return nil, err
	}
	if err := s.makeFolders(); err != nil {
		return nil, err
	}
	if err := ensureRoles(); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(s.decisions); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(s.decisions, "demo"), 0o700); err != nil {
		return nil, err
	}
	// Decisions revamp's sessions that are done start after its posts: a
	// post naming "all" wakes every session that has stopped, and each
	// wake adds a "woke" post, which would make more than S04's five.
	var later []func() error
	for _, p := range s.projects {
		main, err := s.project(p)
		if err != nil {
			return nil, err
		}
		for _, sess := range p.Sessions {
			start := func() error { return s.session(p, main, sess) }
			if p.Name == s.postsIn && strings.HasPrefix(sess.Scenario, "demo:done:") {
				later = append(later, start)
				continue
			}
			if err := start(); err != nil {
				return nil, err
			}
		}
	}
	for _, p := range s.posts {
		if err := s.post(p); err != nil {
			return nil, err
		}
	}
	// A wake skips posts older than the session, counted in whole seconds.
	time.Sleep(1100 * time.Millisecond)
	for _, start := range later {
		if err := start(); err != nil {
			return nil, err
		}
	}
	for _, f := range s.flips {
		if err := writeCommand(s.keys[f.Key], f.State, f.Text); err != nil {
			return nil, err
		}
	}
	fmt.Fprintf(out, "Seeded %d projects. Waiting for the server to show every state and record...\n", len(s.projects))
	if err := s.settle(); err != nil {
		return nil, err
	}
	return s, s.agentNotes()
}

// waitForHarness is the main harness's tab, once the throwaway has opened it.
func waitForHarness() (string, error) {
	deadline := time.Now().Add(15 * time.Second)
	for {
		m, err := snapshot()
		if err != nil {
			return "", err
		}
		for _, t := range m.Tabs {
			if t.Role == "harness" && t.ProjectID == "" && t.FloatOf == "" && t.PanelOf == "" {
				return t.ID, nil
			}
		}
		if time.Now().After(deadline) {
			return "", errors.New("the throwaway has no harness tab yet")
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// makeFolders makes the git repos, worktrees and plain folders the
// example's sessions work in, under the throwaway's folder. Folders an
// earlier run made are made again; any other folder in the way is refused.
func (s *seeder) makeFolders() error {
	for _, top := range []string{"repos", "folders"} {
		dir := filepath.Join(s.root, top)
		if _, err := os.Stat(dir); err == nil {
			if _, err := os.Stat(filepath.Join(dir, seedMarker)); err != nil {
				return fmt.Errorf("%s is there and seed-demo didn't make it, so it's left alone: move it out of the way", dir)
			}
			if err := os.RemoveAll(dir); err != nil {
				return err
			}
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, seedMarker), nil, 0o600); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Join(s.root, "folders", "general"), 0o700); err != nil {
		return err
	}
	for _, name := range s.repos {
		dir := filepath.Join(s.root, "repos", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# "+name+"\n\nMade by seed-demo.\n"), 0o600); err != nil {
			return err
		}
		if err := git(dir, "init", "-q", "-b", "main"); err != nil {
			return err
		}
		if err := git(dir, "add", "README.md"); err != nil {
			return err
		}
		if err := git(dir, "commit", "-q", "-m", "First commit"); err != nil {
			return err
		}
	}
	for _, w := range s.worktrees {
		repo := filepath.Join(s.root, "repos", w.Repo)
		if err := git(repo, "worktree", "add", "-q", "-b", w.Branch, repo+"-"+w.Branch); err != nil {
			return err
		}
	}
	return nil
}

// git runs git in dir with none of A's own git settings (no global or
// system config, so no signing or hooks) and a made-up author.
func git(dir string, args ...string) error {
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=seed-demo", "-c", "user.email=seed-demo@example.invalid",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s in %s: %v: %s", strings.Join(args, " "), dir, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ensureRoles makes sure the throwaway has the builder and planner roles.
// The server copies InOut's own roles in when it starts, so this only
// writes one that is missing.
func ensureRoles() error {
	for _, name := range []string{"builder", "planner"} {
		path := filepath.Join(paths.Roles(), name+".md")
		if _, err := os.Stat(path); err == nil {
			continue
		}
		if err := os.MkdirAll(paths.Roles(), 0o700); err != nil {
			return err
		}
		body := "---\nname: " + name + "\ndescription: seed-demo's " + name + ".\n---\nYou are a " + name + " in seed-demo's throwaway InOut.\n"
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// call makes one server call for tab caller, the one this runs in.
func call(op, caller string, args, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	if err := client.Call(ctx, op, caller, args, out); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// callFrom has the fake Claude in tab make the call, as a tab's call has to come
// from a program in it. out is nil when the answer isn't wanted.
func callFrom(tab, op string, args, out any) error {
	b, err := json.Marshal(args)
	if err != nil {
		return err
	}
	answer := filepath.Join(paths.StateDir(), "demo", tab+".answer")
	os.Remove(answer)
	if err := writeCommand(tab, "call", op+" "+string(b)); err != nil {
		return err
	}
	for end := time.Now().Add(2 * callWait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		b, err := os.ReadFile(answer)
		if err != nil {
			continue
		}
		os.Remove(answer)
		var a callAnswer
		if err := json.Unmarshal(b, &a); err != nil {
			return err
		}
		if a.Error != "" {
			return errors.New(a.Error)
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(a.Data, out)
	}
	return fmt.Errorf("%s: the fake Claude in tab %s didn't answer", op, tab)
}

// project makes p through project-create, from the main harness, and gives
// its main agent's tab.
func (s *seeder) project(p demoProject) (string, error) {
	cwd := ""
	if p.Cwd != "" {
		cwd = filepath.Join(s.root, p.Cwd)
	}
	role := "builder"
	if p.Shape == "planned" {
		role = "planner"
	}
	var made struct {
		Project string `json:"project"`
		Tab     string `json:"tab"`
	}
	// new, as two of the example's projects share a ticket.
	args := map[string]any{"name": p.Name, "ticket": p.Ticket, "shape": p.Shape, "role": role, "prompt": p.Main, "cwd": cwd, "new": true}
	if err := callFrom(s.harness, "project-create", args, &made); err != nil {
		return "", fmt.Errorf("%s: %w", p.Name, err)
	}
	s.keys[p.Name] = made.Tab
	fmt.Fprintf(s.out, "%-24s %s, main agent tab %s\n", p.Name, made.Project, made.Tab)
	if p.Record != nil {
		if err := s.writeRecord(made.Tab, *p.Record); err != nil {
			return "", err
		}
	}
	if p.For != "" {
		if err := setForProject(made.Project, "about", p.For); err != nil {
			return "", fmt.Errorf("%s: %w", p.Name, err)
		}
	}
	return made.Tab, nil
}

// session starts sess under p's main agent through start-session, as the
// main agent asking.
func (s *seeder) session(p demoProject, main string, sess demoSession) error {
	cwd := ""
	if sess.Cwd != "" {
		cwd = filepath.Join(s.root, sess.Cwd)
	}
	var tab string
	args := map[string]string{"role": "builder", "prompt": sess.Scenario, "key": sess.Key, "title": sess.Title, "cwd": cwd}
	if err := callFrom(main, "start-session", args, &tab); err != nil {
		return fmt.Errorf("%s %s: %w", sess.Key, sess.Title, err)
	}
	s.keys[sess.Title] = tab
	if sess.Key == "" {
		// Without a key it's named for its role, so it's renamed as a user would.
		if err := callFrom(tab, "update-tab", map[string]any{"name": sess.Title}, nil); err != nil {
			return fmt.Errorf("naming %s: %w", sess.Title, err)
		}
	}
	if sess.Key != "" {
		s.keys[sess.Key] = tab
	}
	fmt.Fprintf(s.out, "  %-4s %-24s tab %s\n", sess.Key, sess.Title, tab)
	if sess.Record != nil {
		if err := s.writeRecord(tab, *sess.Record); err != nil {
			return err
		}
	}
	if sess.Auto != nil {
		return s.writeAuto(tab, *sess.Auto)
	}
	return nil
}

// writeAuto writes tab's summary where InOut's own goes: beside the tab's
// notes file, as .claude.json.
func (s *seeder) writeAuto(tab string, a demoAuto) error {
	var path string
	if err := callFrom(tab, "notes-path", nil, &path); err != nil {
		return err
	}
	a.Session, a.At = "demo-"+tab, time.Now().Unix()
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return os.WriteFile(strings.TrimSuffix(path, ".md")+".claude.json", b, 0o600)
}

// agentNotes puts each session's notes in its summary. It comes after
// settle, as only a session whose Claude has started can have any.
func (s *seeder) agentNotes() error {
	for _, p := range s.projects {
		for _, sess := range p.Sessions {
			if len(sess.Notes) == 0 {
				continue
			}
			if err := callFrom(s.keys[sess.Title], "session-notes", map[string]any{"notes": sess.Notes}, nil); err != nil {
				return fmt.Errorf("notes for %s: %w", sess.Title, err)
			}
		}
	}
	return nil
}

// writeRecord writes tab's session record where the server looks for it:
// <decisions>/<repo folder>/session-<session id>.json, the fake's session
// id being demo-<tab>.
func (s *seeder) writeRecord(tab string, r demoRecord) error {
	file := map[string]any{"version": 1, "session": "demo-" + tab, "title": r.Title, "summary": r.Summary,
		"now": map[string]string{"text": r.Now}, "plan": r.Plan, "links": r.Links,
		"updatedAt": time.Now().UTC().Format(time.RFC3339), "updatedBy": "claude"}
	if r.Links == nil {
		file["links"] = []recordLink{}
	}
	b, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.decisions, "demo", "session-demo-"+tab+".json"), b, 0o600)
}

// post posts p to Decisions revamp's forum from the session with p's key.
func (s *seeder) post(p demoPost) error {
	from := s.keys[p.From]
	if p.From == "main" {
		from = s.keys[s.postsIn]
	}
	args := map[string]any{"kind": p.Kind, "text": p.Text, "affects": p.Affects, "summary": p.Summary, "replyTo": p.ReplyTo}
	var id string
	if err := callFrom(from, "forum-post", args, &id); err != nil {
		return fmt.Errorf("post from %s: %w", p.From, err)
	}
	return nil
}

// settle waits until the server shows what was seeded: every Claude tab
// with a state, the flips taken, and every record read. It prints what
// still hasn't arrived if that takes too long.
func (s *seeder) settle() error {
	var records []string
	for _, key := range s.records {
		records = append(records, s.keys[key])
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		m, err := snapshot()
		if err != nil {
			return err
		}
		missing := waitingOn(m, records, s.keys[s.needsYou], s.keys[s.flagged])
		if len(missing) == 0 {
			fmt.Fprintln(s.out, "Every session shows its state and every record has been read.")
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("still waiting on: " + strings.Join(missing, "; "))
		}
		time.Sleep(time.Second)
	}
}

// waitingOn is what m doesn't show yet: a Claude tab with no state, a tab
// in records with no record, needsYou not needing A, or flagged with no look.
func waitingOn(m protocol.Message, records []string, needsYou, flagged string) []string {
	byID := map[string]protocol.TabInfo{}
	var missing []string
	for _, t := range m.Tabs {
		byID[t.ID] = t
		if t.Kind == "claude" && t.FloatOf == "" && t.PanelOf == "" && t.State == "" {
			missing = append(missing, "a state for "+t.Name)
		}
	}
	for _, id := range records {
		if byID[id].Record == nil {
			missing = append(missing, "the record of "+byID[id].Name)
		}
	}
	if needsYou != "" && byID[needsYou].State != "needs_you" {
		missing = append(missing, byID[needsYou].Name+" needing you")
	}
	if flagged != "" && byID[flagged].Look == "" {
		missing = append(missing, byID[flagged].Name+"'s flag")
	}
	return missing
}

// writeCommand writes tab's control file, which its fake Claude acts on
// within half a second. It is written whole and then moved into place, so
// the fake never reads half of it.
func writeCommand(tab, state, text string) error {
	if tab == "" {
		return errors.New("no tab to send a command to")
	}
	switch state {
	case "needs-you", "flagged", "working", "done", "tool", "call", "go":
	default:
		return fmt.Errorf("%q isn't a state: needs-you, flagged, working, done or tool", state)
	}
	dir := filepath.Join(paths.StateDir(), "demo")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	line := strings.TrimSpace(state + " " + text)
	tmp := filepath.Join(dir, tab+".cmd.tmp")
	if err := os.WriteFile(tmp, []byte(line+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, tab+".cmd"))
}

// flipState is seed-demo state: target is a session key or a tab id.
func flipState(out io.Writer, target, state, text string) error {
	m, err := snapshot()
	if err != nil {
		return err
	}
	tab, err := findTab(m, target)
	if err != nil {
		return err
	}
	if err := writeCommand(tab, state, text); err != nil {
		return err
	}
	fmt.Fprintf(out, "Told tab %s: %s %s\n", tab, state, text)
	return nil
}

// callTool is seed-demo tool: target is a session key or a tab id. The
// fake in that tab calls tool name with args (a JSON object) through a real
// inout mcp.
func callTool(out io.Writer, target, name, args string) error {
	line, err := toolCommand(name, args)
	if err != nil {
		return err
	}
	m, err := snapshot()
	if err != nil {
		return err
	}
	tab, err := findTab(m, target)
	if err != nil {
		return err
	}
	if err := writeCommand(tab, "tool", line); err != nil {
		return err
	}
	fmt.Fprintf(out, "Told tab %s: call %s\n", tab, name)
	return nil
}

// findTab is the tab in m with id target, or else the one tab with key
// target (any case).
func findTab(m protocol.Message, target string) (string, error) {
	var keyed []string
	for _, t := range m.Tabs {
		if t.ID == target {
			return t.ID, nil
		}
		if t.FloatOf == "" && t.PanelOf == "" && t.Key != "" && strings.EqualFold(t.Key, target) {
			keyed = append(keyed, t.ID)
		}
	}
	switch len(keyed) {
	case 1:
		return keyed[0], nil
	case 0:
		return "", fmt.Errorf("no tab has the id or key %s", target)
	}
	return "", fmt.Errorf("more than one tab has the key %s (%s): give a tab id", target, strings.Join(keyed, ", "))
}
