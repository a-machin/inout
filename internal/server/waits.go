package server

// This file is what sessions wait for (inout wait): a branch reaching main,
// another session finishing, a gh command's answer, a time. InOut looks, so
// the session's turn can be over and cost nothing meanwhile. A wait ends in one
// message, typed into the session or given by its next hook.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/AaronMachin/inout/internal/timetext"
	"github.com/AaronMachin/inout/internal/work"
)

const (
	waitsEvery  = 2 * time.Second  // how often the waits are gone through
	refsEvery   = 10 * time.Second // the files git keeps branches in
	gitEvery    = 5 * time.Minute  // git itself, when those say nothing moved
	checksEvery = time.Minute      // a gh command
	maxWaits    = 10               // of one tab
	minWait     = time.Minute
	lastLook    = time.Minute // how long the look at the limit may take
	maxWait     = 7 * 24 * time.Hour
)

// Vars so tests can shorten them.
var (
	// waitQuiet is how long A must have pressed no key in a session before a
	// wait's end is typed into it.
	waitQuiet = 30 * time.Second
	// waitsGrace is how long after InOut starts a tab that isn't there may
	// still be on its way back.
	waitsGrace = time.Minute
	// ranAfter is how long after Enter a shell at its prompt has run something.
	ranAfter = 4 * time.Second
)

// The kinds of wait.
const (
	waitMain    = "main"
	waitSession = "session"
	waitCheck   = "check"
	waitTime    = "time"
)

// wait is one thing a tab waits for, as it's saved. It's only ever changed
// under waits.mu.
type wait struct {
	ID    string `json:"id"`
	Tab   string `json:"tab"`
	Kind  string `json:"kind"`
	What  string `json:"what"`  // "offline-mode to reach main"
	Since int64  `json:"since"` // unix seconds, as Until is
	Until int64  `json:"until"`

	// For main: the git folder, the full names of the branches (Ref is "" for
	// a commit), and the commit looked for, a branch's last known one.
	Git    string `json:"git,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Into   string `json:"into,omitempty"`
	Commit string `json:"commit,omitempty"`
	IntoAt string `json:"intoAt,omitempty"` // where Into was when it was set
	Moved  bool   `json:"moved,omitempty"`  // Into has moved since, without Commit

	// For a session: its tab, what it was called, and whether it has been seen
	// at work since.
	On    string `json:"on,omitempty"`
	Name  string `json:"name,omitempty"`
	Began bool   `json:"began,omitempty"`

	// For a check.
	Argv   []string `json:"argv,omitempty"`
	Cwd    string   `json:"cwd,omitempty"`
	Says   string   `json:"says,omitempty"`
	Unless string   `json:"unless,omitempty"`

	// Answer is what came of it, "" while it's open.
	Answer string `json:"answer,omitempty"`

	files    string    // what the branches' files last looked like
	filesAt  time.Time // when they were looked at
	ranAt    time.Time // when git or gh last ran
	running  bool      // it is running
	last     bool      // it has been asked a last time, its limit being up
	lastFail string    // why it last didn't work
}

// waitList is every tab's.
type waitList struct {
	mu      sync.Mutex
	list    []*wait
	started time.Time
}

func waitsFile() string { return filepath.Join(paths.StateDir(), "waits.json") }

func (w *waitList) load() {
	w.started = time.Now()
	data, err := os.ReadFile(waitsFile())
	if err == nil {
		err = json.Unmarshal(data, &w.list)
	}
	if err != nil && !os.IsNotExist(err) {
		log.Printf("server: can't read %s, so what sessions waited for is lost: %v", waitsFile(), err)
		w.list = nil
	}
}

// save writes the waits. mu must be held.
func (w *waitList) save() {
	data, err := json.Marshal(w.list)
	if err == nil {
		err = store.WriteFile(waitsFile(), data)
	}
	if err != nil {
		log.Printf("server: can't save %s: %v", waitsFile(), err)
	}
}

// of is copies of tab's waits, open and ended.
func (w *waitList) of(tab string) []wait {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []wait
	for _, x := range w.list {
		if x.Tab == tab {
			out = append(out, *x)
		}
	}
	return out
}

// any reports whether tab has a wait, one whose end it hasn't been given yet
// included.
func (w *waitList) any(tab string) bool { return len(w.of(tab)) > 0 }

// change makes a change to wait id while it's open, and reports whether it did.
func (w *waitList) change(id string, save bool, f func(*wait)) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	i := slices.IndexFunc(w.list, func(x *wait) bool { return x.ID == id && x.Answer == "" })
	if i < 0 {
		return false
	}
	f(w.list[i])
	if save {
		w.save()
	}
	return true
}

// waitsShown is tab's waits for a window.
func (s *Server) waitsShown(tab string) []protocol.Wait {
	var out []protocol.Wait
	held := s.waitsHeld(tab)
	for _, w := range s.waits.of(tab) {
		out = append(out, protocol.Wait{ID: w.ID, What: w.What, On: w.On, Branch: strings.TrimPrefix(w.Ref, "refs/heads/"),
			Since: w.Since, Until: w.Until, Ended: w.Answer != "", Held: w.Answer != "" && held})
	}
	return out
}

// waitArgs is what the wait op is sent. Do is "list", "end" (ID, or all of the
// tab's without one) or a kind of wait.
type waitArgs struct {
	Do     string   `json:"do"`
	ID     string   `json:"id,omitempty"`
	What   string   `json:"what,omitempty"` // the branch, commit or session
	Into   string   `json:"into,omitempty"`
	Next   bool     `json:"next,omitempty"`
	Argv   []string `json:"argv,omitempty"`
	Says   string   `json:"says,omitempty"`
	Unless string   `json:"unless,omitempty"`
	Cwd    string   `json:"cwd,omitempty"`
	For    int64    `json:"for,omitempty"` // seconds
	At     int64    `json:"at,omitempty"`  // unix seconds, for a time
}

func (s *Server) registerWaits() {
	s.calls["wait"] = func(caller string, raw json.RawMessage) (any, error) {
		var a waitArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		t := s.tabs.Get(caller)
		if t == nil {
			return nil, errors.New("only a session in an InOut tab can wait")
		}
		switch a.Do {
		case "list":
			return s.listWaits(caller), nil
		case "end":
			return s.stopWaiting(caller, a.ID)
		}
		return s.setWait(t.Record, a)
	}
}

func (s *Server) listWaits(tab string) string {
	var b strings.Builder
	for _, w := range s.waits.of(tab) {
		fmt.Fprintf(&b, "%s  %s, until %s\n", w.ID, w.What, s.clockText(w.Until))
	}
	return cmp.Or(strings.TrimSuffix(b.String(), "\n"), "This session isn't waiting for anything.")
}

// stopWaiting takes wait id, or all of them, from the session that set it,
// which knows, so nothing is said to it.
func (s *Server) stopWaiting(tab, id string) (string, error) {
	n := s.dropWaits(func(w *wait) bool { return w.Tab == tab && (id == "" || w.ID == id) })
	if n == 0 && id != "" {
		return "", fmt.Errorf("this session has no wait %q: inout wait list says what it has", id)
	}
	return "Stopped waiting for " + plural(n, "thing") + ".", nil
}

// dropWaits removes the waits that is says, and is how many.
func (s *Server) dropWaits(is func(*wait) bool) int {
	w := &s.waits
	w.mu.Lock()
	had := len(w.list)
	w.list = slices.DeleteFunc(w.list, is)
	n := had - len(w.list)
	if n > 0 {
		w.save()
	}
	w.mu.Unlock()
	if n > 0 {
		s.resendTabs()
	}
	return n
}

// setWait has r's session wait for what a says, unless that's so already, and
// is what to tell it.
func (s *Server) setWait(r store.TabRecord, a waitArgs) (string, error) {
	if r.Kind != agentKind && (r.Kind != "claude" || r.Claude == nil) {
		return "", errors.New("InOut can only wake an agent it started in a tab of its own, and this isn't one")
	}
	now := time.Now()
	w := &wait{Tab: r.ID, Kind: a.Do, Since: now.Unix(), Until: now.Unix() + a.For}
	if a.Do == waitTime {
		w.Until = a.At
	}
	switch left := time.Duration(w.Until-w.Since) * time.Second; {
	case a.Do != waitTime && a.For <= 0:
		return "", errors.New("say how long to wait at most, such as --for 60m, so a thing that never happens can't leave you waiting")
	case a.Do != waitTime && left < minWait, left <= 0:
		return "", errors.New("that's too soon: a wait is a minute at least")
	case left > maxWait:
		return "", errors.New("that's too long: a wait is 7 days at most")
	}
	var already string
	var err error
	switch a.Do {
	case waitTime:
		w.What = s.clockText(w.Until)
	case waitMain:
		already, err = w.setMain(a)
	case waitSession:
		already, err = s.setOnSession(w, r, a)
	case waitCheck:
		already, err = w.setCheck(a)
	default:
		err = fmt.Errorf("there's no wait called %q", claude.OneLine(a.Do))
	}
	if err != nil {
		return "", err
	}
	if already != "" {
		return already + " So nothing is being waited for: carry on.", nil
	}

	list := &s.waits
	list.mu.Lock()
	n := 0
	for _, x := range list.list {
		if x.Tab != r.ID || x.Answer != "" {
			continue
		}
		if n++; x.Kind == w.Kind && x.What == w.What {
			list.mu.Unlock()
			return "", fmt.Errorf("this session is waiting for that already, as %s: end that one first to change how long", x.ID)
		}
	}
	if n >= maxWaits {
		list.mu.Unlock()
		return "", fmt.Errorf("a session can wait for %d things at once: end one first (inout wait list)", maxWaits)
	}
	last := 0
	for _, x := range list.list {
		n, _ := strconv.Atoi(strings.TrimPrefix(x.ID, "w"))
		last = max(last, n)
	}
	w.ID = "w" + strconv.Itoa(last+1)
	list.list = append(list.list, w)
	list.save()
	list.mu.Unlock()
	s.resendTabs()
	return fmt.Sprintf("Waiting for %s, until %s at the latest (%s). Finish what else you have, then end your turn: InOut wakes you with the answer. Don't sleep or look yourself.",
		w.What, s.clockText(w.Until), w.ID), nil
}

// clockText is when at is: "15:04", with the day when it isn't today.
func (s *Server) clockText(at int64) string {
	t, now := time.Unix(at, 0), time.Now()
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return timetext.Time(t)
	}
	return timetext.DayTime(t)
}

// gitWait is how long git, and ghWait how long gh, may take.
const (
	gitWait = 10 * time.Second
	ghWait  = 20 * time.Second
)

// errNo is git answering no, not failing.
var errNo = errors.New("no")

// inGit runs git on the repo whose git folder is dir. A plain no (it exits
// with 1) is errNo.
func inGit(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitWait)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", append([]string{"--git-dir=" + dir}, args...)...).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		err = errNo
	}
	return strings.TrimSpace(string(out)), err
}

// commitOf is the commit at the end of ref, errNo when there's no such ref.
func commitOf(dir, ref string) (string, error) {
	return inGit(dir, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
}

// fullRef is the branch called name, one of this Mac's before a remote's.
func fullRef(dir, name string) (string, error) {
	for _, ref := range []string{"refs/heads/" + name, "refs/remotes/" + name} {
		if _, err := commitOf(dir, ref); err == nil {
			return ref, nil
		} else if !errors.Is(err, errNo) {
			return "", err
		}
	}
	return "", errNo
}

func (w *wait) setMain(a waitArgs) (already string, err error) {
	name, into := strings.TrimSpace(a.What), cmp.Or(strings.TrimSpace(a.Into), "main")
	if name == "" || strings.HasPrefix(name, "-") || strings.HasPrefix(into, "-") {
		return "", errors.New("say which branch or commit: inout wait main offline-mode --for 60m")
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitWait)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", a.Cwd, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return "", errors.New("this folder isn't in a git repo, so run it from the one the branch is in")
	}
	w.Git = strings.TrimSpace(string(out))
	if w.Into, err = fullRef(w.Git, into); err != nil {
		return "", fmt.Errorf("there's no branch %q here", claude.OneLine(into))
	}
	if w.Ref, err = fullRef(w.Git, name); errors.Is(err, errNo) {
		w.Ref = "" // it may be a commit
		w.Commit, err = commitOf(w.Git, name)
	}
	if err != nil {
		return "", fmt.Errorf("there's no branch or commit %q here", claude.OneLine(name))
	}
	w.IntoAt, _ = commitOf(w.Git, w.Into)
	if w.Ref == w.Into {
		return "", errors.New("that's the same branch twice")
	}
	w.What = claude.OneLine(name) + " to reach " + claude.OneLine(into)
	seen := *w
	already, ended, _ := seen.askGit()
	if ended && w.Ref != "" {
		already += " If it has no commits of its own yet, wait for the session that's making them instead."
	}
	if ended {
		return already, nil
	}
	w.Commit = seen.Commit
	return "", nil
}

// branchName is how a ref is said.
func branchName(ref string) string {
	return claude.OneLine(strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/remotes/"))
}

// askGit is whether w's commit has got there, and the answer when that's
// settled either way. It keeps the branch's last commit in w, so one that's
// deleted once it's merged is still found.
func (w *wait) askGit() (answer string, ended bool, err error) {
	if info, err := os.Stat(w.Git); err != nil || !info.IsDir() {
		return "It can't happen any more: the repo has gone.", true, nil
	}
	into := branchName(w.Into)
	gone := false
	if w.Ref != "" {
		commit, err := commitOf(w.Git, w.Ref)
		switch {
		case errors.Is(err, errNo):
			gone = true
		case err != nil:
			return "", false, err
		default:
			w.Commit = commit
		}
	}
	at, err := commitOf(w.Git, w.Into)
	if errors.Is(err, errNo) {
		return "It can't happen any more: the branch " + into + " has gone.", true, nil
	}
	short := w.Commit[:min(9, len(w.Commit))]
	what := short
	if w.Ref != "" {
		what = branchName(w.Ref) + " (" + short + ")"
	}
	_, err = inGit(w.Git, "merge-base", "--is-ancestor", w.Commit, w.Into)
	switch {
	case err == nil:
		return what + " is in " + into + ".", true, nil
	case !errors.Is(err, errNo):
		return "", false, err
	}
	w.Moved = at != w.IntoAt
	if gone {
		return "It can't happen any more: the branch " + branchName(w.Ref) + " was deleted, and its last commit " + short + " isn't in " + into + ".", true, nil
	}
	return "", false, nil
}

// refFiles is what the files that change when a branch of w moves look like.
func (w *wait) refFiles() string {
	var b strings.Builder
	for _, name := range []string{w.Ref, w.Into, "packed-refs", "reftable/tables.list"} {
		if name == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(w.Git, name)); err == nil {
			fmt.Fprintf(&b, "%s %d %d\n", name, info.Size(), info.ModTime().UnixNano())
		}
	}
	return b.String()
}

func (s *Server) setOnSession(w *wait, r store.TabRecord, a waitArgs) (already string, err error) {
	if strings.TrimSpace(a.What) == "" {
		return "", errors.New("say which session, by its number, name or id: inout wait session 3 --for 2h")
	}
	id, err := s.actTab(r, a.What)
	if err != nil {
		return "", err
	}
	t := s.tabs.Get(id)
	switch {
	case t == nil:
		return "", errors.New("that session isn't open")
	case id == r.ID:
		return "", errors.New("that's this session, which can't wait for itself")
	case s.waitsOn(id, r.ID, nil):
		return "", errors.New("that session is waiting for this one, so both would wait until their time ran out: settle it between you first")
	}
	w.On, w.Name = id, claude.OneLine(cmp.Or(t.Record.Name, "that session"))
	w.What = w.Name + " to finish"
	over, answer := s.sessionOver(t)
	if t.Record.Kind == "shell" && doing(t.Record) == nil {
		w.Began = t.Busy
		if !t.Busy {
			w.What = "a command to end in " + w.Name
		}
		return "", nil // at its prompt: the next one is meant
	}
	w.Began = !over
	if over && !a.Next {
		return answer + " To wait for the next time it finishes, add --next.", nil
	}
	return "", nil
}

// waitsOn reports whether tab waits for target, itself or through another.
func (s *Server) waitsOn(tab, target string, been []string) bool {
	if slices.Contains(been, tab) {
		return false
	}
	for _, w := range s.waits.of(tab) {
		if w.Answer == "" && w.On != "" && (w.On == target || s.waitsOn(w.On, target, append(been, tab))) {
			return true
		}
	}
	return false
}

// sessionOver is whether what t is at has ended, and how. One that waits for
// something itself, or left work running, hasn't.
func (s *Server) sessionOver(t *Tab) (bool, string) {
	name := claude.OneLine(t.Record.Name)
	c := doing(t.Record)
	switch {
	case c == nil && t.Record.Kind == "shell":
		return !t.Busy, "The command in " + name + " has ended. InOut can't say whether it worked: read_tab shows what it printed."
	case c == nil:
		return false, "" // it hasn't said yet
	case c.State == claude.Error:
		return true, name + " stopped part way through: " + claude.OneLine(stoppedWhy(t.Record)) + "."
	case c.State == claude.Paused:
		return true, name + " was stopped by the user part way through."
	case c.State == claude.Done && c.Background == 0 && !s.waits.any(t.Record.ID):
		return true, name + " has finished."
	}
	return false, ""
}

// lookAtSession is whether the session w waits for is over.
func (s *Server) lookAtSession(w wait) (string, bool) {
	t := s.tabs.Get(w.On)
	if t == nil {
		if s.settlingWaits() {
			return "", false // it may be on its way back
		}
		return "It can't happen any more: " + w.Name + " has closed.", true
	}
	over, answer := s.sessionOver(t)
	since := time.Unix(w.Since, 0)
	began := w.Began || !over
	if !began { // it may have started and finished between two looks
		c := doing(t.Record)
		began = c != nil && c.PromptAt.After(since) ||
			c == nil && t.Entered.After(since) && time.Since(t.Entered) > ranAfter
	}
	if began && !w.Began {
		s.waits.change(w.ID, true, func(w *wait) { w.Began = true })
	}
	return answer, over && began
}

// checks are the gh commands a wait may run: ones that only read. InOut runs
// them, outside whatever the session itself may do, so nothing else is taken.
var checks = [][2]string{{"pr", "view"}, {"pr", "checks"}, {"run", "view"}, {"issue", "view"}, {"release", "view"}}

func checkable(argv []string) error {
	if len(argv) < 3 || argv[0] != "gh" || !slices.Contains(checks, [2]string{argv[1], argv[2]}) {
		return errors.New("a wait only runs gh pr view, gh pr checks, gh run view, gh issue view and gh release view. For anything else, run it in a shell tab and wait for that session")
	}
	for _, arg := range argv[3:] {
		// --web opens a browser, and --watch never ends.
		for _, bad := range []string{"--web", "--watch"} {
			if name, _, _ := strings.Cut(arg, "="); name != "--" && len(name) > 2 && strings.HasPrefix(bad, name) {
				return errors.New(bad + " can't be used in a wait")
			}
		}
		if len(arg) > 1 && arg[0] == '-' && arg[1] != '-' && strings.ContainsAny(arg, "w") {
			return errors.New("-w can't be used in a wait")
		}
	}
	return nil
}

func (w *wait) setCheck(a waitArgs) (already string, err error) {
	if err := checkable(a.Argv); err != nil {
		return "", err
	}
	if w.Says, w.Unless = strings.TrimSpace(a.Says), strings.TrimSpace(a.Unless); w.Says == "" {
		return "", errors.New("give the word to wait for: --says MERGED")
	}
	w.Argv, w.Cwd = a.Argv, a.Cwd
	w.What = claude.OneLine(strings.Join(a.Argv[:min(4, len(a.Argv))], " ") + " to say " + w.Says)
	answer, ended, err := w.askGH()
	if err != nil {
		return "", fmt.Errorf("the command doesn't work, so nothing is being waited for: %w", err)
	}
	if ended {
		return answer, nil
	}
	return "", nil
}

// askGH runs w's command. What it prints isn't in the answer, as others may
// have written it.
func (w *wait) askGH() (answer string, ended bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), ghWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, w.Argv[0], w.Argv[1:]...)
	cmd.Dir = w.Cwd
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_PAGER=cat", "NO_COLOR=1")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	said := strings.Join(w.Argv[:min(4, len(w.Argv))], " ")
	switch {
	case len(out) == 0 && err != nil: // with an answer it's one: checks that fail exit with 1
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			err = errors.New(claude.OneLine(string(exit.Stderr)))
		}
		return "", false, err
	case strings.Contains(string(out), w.Says):
		return claude.OneLine(said + " says " + w.Says + "."), true, nil
	case w.Unless != "" && strings.Contains(string(out), w.Unless):
		return claude.OneLine("It can't happen any more: " + said + " says " + w.Unless + "."), true, nil
	}
	return "", false, nil
}

// settlingWaits reports whether InOut has only just started, so tabs may still
// be coming back.
func (s *Server) settlingWaits() bool {
	s.waits.mu.Lock()
	defer s.waits.mu.Unlock()
	return time.Since(s.waits.started) < waitsGrace
}

// watchWaits goes through the waits until the server stops.
func (s *Server) watchWaits() {
	tick := time.NewTicker(waitsEvery)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			s.lookAtWaits(time.Now())
		case <-s.done:
			return
		}
	}
}

// lookAtWaits ends the waits that are over, and gives sessions the ends they
// haven't been given yet.
func (s *Server) lookAtWaits(now time.Time) {
	s.waits.mu.Lock()
	list := make([]wait, len(s.waits.list))
	for i, w := range s.waits.list {
		list[i] = *w
	}
	s.waits.mu.Unlock()
	var give []string
	for _, w := range list {
		if why := s.waiterGone(w); why != "" {
			if s.dropWaits(func(x *wait) bool { return x.ID == w.ID }) > 0 {
				s.recordIn("", protocol.NotifyInOut, "", "No longer waiting for "+w.What+": the session that was "+why, "")
			}
			continue
		}
		if w.Answer == "" {
			answer, ended := s.lookAtWait(w, now)
			if late := now.Unix() - w.Until; !ended && late >= 0 && (w.last && !w.running || w.Kind == waitSession || w.Kind == waitTime || late >= int64(lastLook/time.Second)) {
				answer, ended = timeUp(w), true
			}
			if !ended {
				continue
			}
			s.endWait(w.ID, answer)
		}
		if !slices.Contains(give, w.Tab) {
			give = append(give, w.Tab)
		}
	}
	for _, tab := range give {
		s.giveWaits(tab)
	}
}

// waiterGone is why nobody is there any more to tell of w, "" when somebody is.
func (s *Server) waiterGone(w wait) string {
	if s.tabs.Get(w.Tab) == nil {
		if s.settlingWaits() {
			return ""
		}
		return "has closed"
	}
	if s.wakeFactsOf(w.Tab).Cleared.at.After(time.Unix(w.Since, 0)) {
		return "was cleared"
	}
	return ""
}

func timeUp(w wait) string {
	if w.Kind == waitTime {
		if now := time.Now(); now.Unix()-w.Until >= 60 {
			return w.What + " has passed: it's " + timetext.Time(now) + " now."
		}
		return "It's " + w.What + "."
	}
	text := "The time ran out: still waiting for " + w.What + "."
	if w.Moved {
		text += " " + branchName(w.Into) + " has moved since, but without it."
	}
	if w.lastFail != "" {
		text += " The last look didn't work: " + w.lastFail + "."
	}
	return text
}

// lookAtWait is whether w is over by now, and the answer. What needs a program
// run is run apart, and ends the wait itself. Once its limit is up it's asked a
// last time: the Mac may have slept through both.
func (s *Server) lookAtWait(w wait, now time.Time) (string, bool) {
	last := now.Unix() >= w.Until
	if last && w.last {
		return "", false
	}
	switch w.Kind {
	case waitSession:
		return s.lookAtSession(w)
	case waitMain:
		if w.running || !last && now.Sub(w.filesAt) < refsEvery {
			return "", false
		}
		files := w.refFiles()
		ask := last || files != w.files || now.Sub(w.ranAt) >= gitEvery
		s.waits.change(w.ID, false, func(w *wait) {
			w.files, w.filesAt = files, now
			if ask {
				w.ranAt, w.running, w.last = now, true, last
			}
		})
		if ask {
			go s.askWait(w, (*wait).askGit)
		}
	case waitCheck:
		if w.running || !last && now.Sub(w.ranAt) < checksEvery {
			return "", false
		}
		s.waits.change(w.ID, false, func(w *wait) { w.ranAt, w.running, w.last = now, true, last })
		go s.askWait(w, (*wait).askGH)
	}
	return "", false
}

// askWait runs what says whether w, a copy, is over.
func (s *Server) askWait(w wait, ask func(*wait) (string, bool, error)) {
	had, moved := w.Commit, w.Moved
	answer, ended, err := ask(&w)
	s.waits.change(w.ID, w.Commit != had || w.Moved != moved, func(x *wait) {
		x.running, x.Commit, x.Moved, x.lastFail = false, w.Commit, w.Moved, ""
		if err != nil {
			x.lastFail = strings.TrimSuffix(claude.OneLine(err.Error()), ".")
		}
	})
	if ended && s.endWait(w.ID, answer) {
		s.giveWaits(w.Tab)
	}
}

// endWait ends wait id with answer, unless it has ended.
func (s *Server) endWait(id, answer string) bool {
	ended := s.waits.change(id, true, func(w *wait) { w.Answer = answer })
	if ended {
		s.resendTabs()
	}
	return ended
}

// endedByUser ends wait id of tab, or all its open ones without an id, because
// A said so. The session is told, as it would sit there for good otherwise.
func (s *Server) endedByUser(tab, id string) {
	for _, w := range s.waits.of(tab) {
		if w.Answer == "" && (id == "" || w.ID == id) {
			s.endWait(w.ID, "The user ended it before it happened. Carry on without it if you can, and otherwise say what you need.")
		}
	}
	go s.giveWaits(tab)
}

// waitsHeld reports whether tab's project has been asked to stop, so a wait
// that ends meanwhile is given once its sessions are let carry on.
//
// STOPS NOW: join with finish-up-and-stop: stopsNow of tab's project.
var waitsHeld = func(s *Server, tab string) bool { return false }

func (s *Server) waitsHeld(tab string) bool { return waitsHeld(s, tab) }

// takeEnded takes tab's ended waits, so that they're given once, and is the
// message for them, "" for none.
func (s *Server) takeEnded(tab string) string {
	if s.waitsHeld(tab) {
		return ""
	}
	w := &s.waits
	w.mu.Lock()
	var texts []string
	w.list = slices.DeleteFunc(w.list, func(x *wait) bool {
		if x.Tab != tab || x.Answer == "" {
			return false
		}
		texts = append(texts, fmt.Sprintf("InOut: a wait you set at %s, for %s, has ended. %s", s.clockText(x.Since), x.What, x.Answer))
		return true
	})
	if len(texts) > 0 {
		w.save()
	}
	w.mu.Unlock()
	if len(texts) > 0 {
		go s.resendTabs() // a hook is waiting for this
	}
	return strings.Join(texts, " ")
}

// mayGive reports whether tab may be typed into now, by the rules for a forum
// post (mayWake), save that A only has to have stopped typing there: a session
// they sit watching is woken too.
func (s *Server) mayGive(t *Tab) bool {
	r, facts := t.Record, s.wakeFactsOf(t.Record.ID)
	facts.Held = time.Since(t.Keyed) < waitQuiet
	r.ProjectID = cmp.Or(r.ProjectID, topLevel) // which has no forum, but has waits
	return !facts.Sleeping && !r.Waking && mayWake(r, work.Post{ID: "wait", From: inoutFrom}, r.ProjectID, facts) == nil
}

// giveWaits types what came of tab's ended waits into it and presses Enter, if
// it may be typed into. If not, it's tried again by lookAtWaits, and a hook of
// the session's may take them first.
func (s *Server) giveWaits(id string) {
	t := s.tabs.Get(id)
	if t == nil || s.waitsHeld(id) || !slices.ContainsFunc(s.waits.of(id), func(w wait) bool { return w.Answer != "" }) || !s.mayGive(t) {
		return
	}
	if t.Record.Asleep {
		s.wakeAsleep(id)
		return
	}
	if boxHeld(t) || s.cardFirst(t.Record) || !s.claimStart(id) {
		return
	}
	release := func() {
		s.setWakeFact(id, func(f *wakeFacts) { f.Starting = false })
		go s.sendHeld(id)
	}
	queued := s.input(id, "a wait's end", func(in *tabInput) {
		s.tabs.readSignal(id)
		t := s.tabs.Get(id)
		if t == nil || !takesWake(t) || s.wakeFactsOf(id).Draft || !s.up(id) || boxHeld(t) {
			release()
			return
		}
		text := s.takeEnded(id)
		if text == "" { // a hook had them
			release()
			return
		}
		in.withTerm(s, func(tm *term.Term) {
			tm.Paste(text)
			s.tabs.entered(id)
			tm.SendKey(uv.Key{Code: uv.KeyEnter})
		})
	})
	if !queued {
		release()
	}
}
