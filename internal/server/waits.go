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
	"unicode"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/spend"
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
	goesOnFor   = 10 * time.Minute // how long a session given something as it stopped may say nothing
	maxWaits    = 10               // of one tab
	minWait     = time.Minute
	lastLook    = time.Minute // how long the look at the limit may take
	maxWait     = 7 * 24 * time.Hour
	// maxTyped is about how much is typed at once: Claude Code shows a longer
	// paste as "[Pasted text]", and then nobody can tell whose it is. What's
	// left goes with that prompt's own hook, so it's still one turn.
	maxTyped = 600
	// settles is how long a turn has to have been over to count as finished: a
	// plugin's hook may still send the session on.
	settles = 5 * time.Second
)

// Vars so tests can shorten them.
var (
	// waitQuiet is how long A must have pressed no key in a session before a
	// wait's end is typed into it.
	waitQuiet = 30 * time.Second
	// readsShells is how long after InOut starts it takes to know what runs in
	// each shell.
	readsShells = 10 * time.Second
	// hookGives and typedGives are how long a wait's end may take to reach its
	// session, by a hook and typed, before it's given again.
	hookGives, typedGives = 10 * time.Second, time.Minute
	// ranAfter is how long after Enter a shell at its prompt has run something.
	ranAfter = 4 * time.Second
	// enterAfter is how long after a wait's end is typed its Enter may go.
	enterAfter = 2 * time.Second
	// sameStop is how far apart two hooks for one stop may come.
	sameStop = 2 * time.Second
	// goneFor is how long an agent has to have gone from its tab before that's
	// taken for its having been closed: InOut may be bringing it back.
	goneFor = 10 * time.Second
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
	Agent bool   `json:"agent,omitempty"` // an agent was there, not only a shell

	// For a check.
	Argv   []string `json:"argv,omitempty"`
	Cwd    string   `json:"cwd,omitempty"`
	Says   string   `json:"says,omitempty"`
	Unless string   `json:"unless,omitempty"`

	// Answer is what came of it, "" while it's open.
	Answer string `json:"answer,omitempty"`
	// Typed is its end as it was last typed, "" when it wasn't or a hook was
	// given it since, and TypedAt when that was. They're kept, so that after a
	// restart InOut still knows its own text in a box.
	Typed   string    `json:"typed,omitempty"`
	TypedAt time.Time `json:"typedAt,omitzero"`

	files   string    // what the branches' files last looked like
	filesAt time.Time // when they were looked at
	ranAt   time.Time // when git or gh last ran
	running bool      // it is running
	lastAt  time.Time // when it was asked a last time, its limit being up
	giving  time.Time // until when its end is on its way to the session
	failed  bool      // the last look didn't work
	done    bool      // its session's turn was over at the last look, if only just
	goneAt  time.Time // when its session's agent was first seen to have gone
}

// waitList is every tab's.
type waitList struct {
	mu      sync.Mutex
	list    []*wait
	next    int // the last id's number: one is never used again
	started time.Time
	stopped bool // InOut is stopping: nothing changes any more

	// The file is written outside mu, which the tab list takes. saves counts
	// the changes, and saved is the last one written.
	saves   int
	writing sync.Mutex
	saved   int
}

// savedWaits is waits.json: the last id's number, and the waits.
type savedWaits struct {
	Last  int     `json:"last"`
	Waits []*wait `json:"waits"`
}

func waitsFile() string { return filepath.Join(paths.StateDir(), "waits.json") }

func (w *waitList) load() {
	w.started = time.Now()
	data, err := os.ReadFile(waitsFile())
	if err == nil {
		var saved savedWaits
		err = json.Unmarshal(data, &saved)
		w.list, w.next = slices.DeleteFunc(saved.Waits, func(x *wait) bool { return x == nil }), saved.Last
	}
	if err != nil && !os.IsNotExist(err) {
		log.Printf("server: can't read %s, so what sessions waited for is lost: %v", waitsFile(), err)
		w.list = nil
	}
}

// save takes the waits as they are, and gives what writes them, to be called
// once mu, which must be held, is let go.
func (w *waitList) save() func() {
	data, err := json.Marshal(savedWaits{w.next, w.list})
	w.saves++
	n := w.saves
	return func() {
		w.writing.Lock()
		defer w.writing.Unlock()
		if n <= w.saved {
			return // a later one has been written
		}
		if err == nil {
			err = store.WriteFile(waitsFile(), data)
		}
		if err != nil {
			log.Printf("server: can't save %s: %v", waitsFile(), err)
			return
		}
		w.saved = n
	}
}

// stop keeps the waits as they are from now on, for the server that comes
// next: the tabs are about to be let go of, which isn't their having closed.
func (w *waitList) stop() {
	w.mu.Lock()
	w.stopped = true
	w.mu.Unlock()
	w.writing.Lock() // one being written ends first
	w.writing.Unlock()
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
	i := slices.IndexFunc(w.list, func(x *wait) bool { return x.ID == id && x.Answer == "" })
	if i < 0 || w.stopped {
		w.mu.Unlock()
		return false
	}
	f(w.list[i])
	write := func() {}
	if save {
		write = w.save()
	}
	w.mu.Unlock()
	write()
	return true
}

// waitsShown is tab's waits for a window.
func (s *Server) waitsShown(tab string) []protocol.Wait {
	waits := s.waits.of(tab)
	if len(waits) == 0 {
		return nil // most tabs, each time the list is sent
	}
	var out []protocol.Wait
	held := s.waitsHeld(tab)
	for _, w := range waits {
		out = append(out, protocol.Wait{ID: w.ID, What: w.What, On: w.On, Branch: strings.TrimPrefix(w.Ref, "refs/heads/"),
			Since: w.Since, Until: w.Until, Ended: w.Answer != "", Held: w.Answer != "" && held, Time: w.Kind == waitTime})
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
	// goes-on is a plugin's hook having kept the session going as it stopped.
	s.calls["goes-on"] = func(caller string, _ json.RawMessage) (any, error) {
		s.setWakeFact(caller, func(f *wakeFacts) { f.GoesOn, f.KeptAt = time.Now().Add(goesOnFor), time.Now() })
		return "ok", nil
	}
	s.calls["waits-given"] = func(caller string, raw json.RawMessage) (any, error) {
		var a struct {
			IDs []string `json:"ids"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		s.dropWaits(func(w *wait) bool { return w.Tab == caller && w.Answer != "" && slices.Contains(a.IDs, w.ID) })
		return "ok", nil
	}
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
		fmt.Fprintf(&b, "%s  %s", w.ID, w.What)
		if w.Kind != waitTime {
			b.WriteString(", until " + s.clockText(w.Until))
		}
		b.WriteByte('\n')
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
	if w.stopped {
		w.mu.Unlock()
		return 0
	}
	had := len(w.list)
	w.list = slices.DeleteFunc(w.list, is)
	n := had - len(w.list)
	if n == 0 {
		w.mu.Unlock()
		return 0
	}
	write := w.save()
	w.mu.Unlock()
	write()
	s.resendTabs()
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
	if list.stopped {
		list.mu.Unlock()
		return "", errors.New("InOut is restarting: try again in a few seconds")
	}
	list.next++
	w.ID = "w" + strconv.Itoa(list.next)
	list.list = append(list.list, w)
	write := list.save()
	list.mu.Unlock()
	write()
	if w.On != "" && s.waitsOn(w.On, r.ID, nil) { // the other one's was set meanwhile
		s.dropWaits(func(x *wait) bool { return x.ID == w.ID })
		return "", errWaitsBack
	}
	s.resendTabs()
	limit := ""
	if w.Kind != waitTime {
		limit = ", until " + s.clockText(w.Until) + " at the latest"
	}
	return fmt.Sprintf("Waiting for %s%s (%s). Finish what else you have, then end your turn: InOut wakes you with the answer. Don't sleep or look yourself.",
		w.What, limit, w.ID), nil
}

// clockText is when at is: "15:04", with the day when it isn't today.
func (s *Server) clockText(at int64) string {
	t, now := time.Unix(at, 0), time.Now()
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return timetext.Time(t)
	}
	return timetext.DayTime(t)
}

// waitsGit is how long git, and ghWait how long gh, may take.
const (
	waitsGit = 10 * time.Second
	ghWait   = 20 * time.Second
)

// errNo is git answering no, not failing.
var errNo = errors.New("no")

// inGit runs git on the repo whose git folder is dir. A plain no (it exits
// with 1) is errNo.
func inGit(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), waitsGit)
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
	ctx, cancel := context.WithTimeout(context.Background(), waitsGit)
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
		// It may be a commit. Asked for in the session's own folder, as HEAD is
		// another one in each worktree.
		w.Ref = ""
		out, err = exec.CommandContext(ctx, "git", "-C", a.Cwd, "rev-parse", "--verify", "--quiet", "--end-of-options", name+"^{commit}").Output()
		w.Commit = strings.TrimSpace(string(out))
		name = w.Commit[:min(9, len(w.Commit))]
	}
	if err != nil {
		return "", fmt.Errorf("there's no branch or commit %q here", claude.OneLine(a.What))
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
		return "It can't happen any more: the branch " + branchName(w.Ref) + " was deleted, and the last commit InOut saw on it, " + short + ", isn't in " + into + ". If it was rebased or squashed first, look in " + into + " for the work itself.", true, nil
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

var errWaitsBack = errors.New("that session is waiting for this one, so both would wait until their time ran out: settle it between you first")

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
		return "", errWaitsBack
	}
	w.On, w.Name = id, claude.OneLine(cmp.Or(t.Record.Name, "that session"))
	w.What = w.Name + " to finish"
	w.Agent = !plainShell(t.Record)
	over, answer := s.sessionOver(t)
	if plainShell(t.Record) {
		w.Began = t.Busy
		if !t.Busy {
			w.What = "a command to end in " + w.Name
		}
		return "", nil // at its prompt: the next one is meant, as What says
	}
	w.Began = !over && !(a.Next && s.settling(t)) // the turn that has just ended isn't the next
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
	case t.Record.Kind == agentKind: // one that's idle has nothing to say, but is done
		over := settled(t.Record.Said) && !t.Record.Said.Replayed && !s.waits.any(t.Record.ID) && !s.goesOn(t.Record.ID)
		if over && (c == nil || c.State != claude.Error && c.State != claude.Paused) {
			return true, name + " has finished."
		} else if !over {
			return false, ""
		}
	case plainShell(t.Record):
		return !t.Busy, "The command in " + name + " has ended. InOut can't say whether it worked: read_tab shows what it printed."
	}
	switch {
	case c == nil:
		return false, "" // it hasn't said yet
	case c.State == claude.Error:
		return true, name + " stopped part way through: " + claude.OneLine(stoppedWhy(t.Record)) + "."
	case c.State == claude.Paused:
		return true, name + " was stopped by the user part way through."
	case c.State == claude.Done && c.Background == 0 && !s.waits.any(t.Record.ID) && !s.goesOn(t.Record.ID) && time.Since(c.Since) >= settles:
		return true, name + " has finished."
	}
	return false, ""
}

// plainShell reports whether r is a shell with no agent in it. A flag on its tab
// leaves a Claude there that says nothing.
func plainShell(r store.TabRecord) bool {
	c := doing(r)
	return r.Kind == "shell" && (c == nil || r.Said == nil && c.State == "" && c.PID == 0)
}

// settling reports whether t's Claude has ended its turn and only the moment
// that's given for a plugin to send it on is left.
func (s *Server) settling(t *Tab) bool {
	c := t.Record.Claude
	return t.Record.Kind == "claude" && c != nil && c.State == claude.Done && c.Background == 0 && time.Since(c.Since) < settles &&
		!s.waits.any(t.Record.ID) && !s.goesOn(t.Record.ID)
}

// goesOn reports whether tab's agent, which says it's done, was given something
// since that it's taken to be going on with.
func (s *Server) goesOn(tab string) bool { return time.Now().Before(s.wakeFactsOf(tab).GoesOn) }

// lookAtSession is whether the session w waits for is over.
func (s *Server) lookAtSession(w wait) (string, bool) {
	if s.tabs.startsAgain(w.On) {
		return "", false // its program is being started again, and it goes on after
	}
	t := s.tabs.Get(w.On)
	if t == nil {
		if _, coming := s.tabs.listedRecord(w.On); coming || s.tabs.isClosed() {
			return "", false
		}
		if w.done {
			return w.Name + " has finished, and has closed since.", true
		}
		return "It can't happen any more: " + w.Name + " has closed.", true
	}
	if t.Record.Kind == "shell" && s.waits.young() {
		return "", false // what runs in it isn't known yet
	}
	if r := t.Record; w.Agent && plainShell(r) {
		if r.Asleep || r.Waking || s.wakeFactsOf(w.On).Sleeping {
			return "", false
		}
		if w.goneAt.IsZero() {
			s.waits.change(w.ID, false, func(w *wait) { w.goneAt = time.Now() })
			w.goneAt = time.Now()
		}
		if time.Since(w.goneAt) < goneFor {
			return "", false
		}
		if w.done {
			return w.Name + " has finished, and was closed since.", true
		}
		return "It can't happen any more: what ran in " + w.Name + " was closed before it said it had finished.", true
	}
	settling := s.settling(t)
	if done := settling && (w.Began || w.done); done != w.done || !w.goneAt.IsZero() {
		s.waits.change(w.ID, false, func(w *wait) { w.done, w.goneAt = done, time.Time{} })
	}
	if settling {
		return "", false
	}
	over, answer := s.sessionOver(t)
	since := time.Unix(w.Since, 0)
	began := w.Began || !over
	if !began { // it may have started and finished between two looks
		c := doing(t.Record)
		began = c != nil && c.PromptAt.After(since) ||
			plainShell(t.Record) && t.Entered.After(since) && time.Since(t.Entered) > ranAfter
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
	// Here as well as when it's set: this one may have been read from the file.
	if checkable(w.Argv) != nil {
		return "It can't happen any more: that isn't a command a wait may run.", true, nil
	}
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
	case hasWord(string(out), w.Says):
		return claude.OneLine(said + " says " + w.Says + "."), true, nil
	case w.Unless != "" && hasWord(string(out), w.Unless):
		return claude.OneLine("It can't happen any more: " + said + " says " + w.Unless + "."), true, nil
	}
	return "", false, nil
}

// hasWord reports whether text has word in it by itself: MERGED isn't in
// UNMERGED.
func hasWord(text, word string) bool {
	letter := func(r rune, n int) bool { return n > 0 && (r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)) }
	for from := 0; ; {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return false
		}
		at, end := from+i, from+i+len(word)
		before, n := utf8.DecodeLastRuneInString(text[:at])
		first, _ := utf8.DecodeRuneInString(word)
		after, m := utf8.DecodeRuneInString(text[end:])
		last, _ := utf8.DecodeLastRuneInString(word)
		if !(letter(before, n) && letter(first, 1)) && !(letter(after, m) && letter(last, 1)) {
			return true
		}
		from = at + 1
	}
}

// young reports whether InOut has only just started, so it doesn't know yet
// what runs in each shell.
func (w *waitList) young() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return time.Since(w.started) < readsShells
}

// watchWaits goes through the waits until the server stops.
func (s *Server) watchWaits() {
	tick := time.NewTicker(waitsEvery)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			s.lookAtPrograms()
			s.noteRuns()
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
				s.recordIn("", protocol.NotifyInOut, "", s.waiterName(w.Tab)+" "+why+", so it's no longer waiting for "+w.What, "")
			}
			continue
		}
		if w.Answer == "" {
			answer, ended := s.lookAtWait(w, now)
			if late := now.Unix() - w.Until; !ended && late >= 0 && (w.Kind == waitSession || w.Kind == waitTime || !w.lastAt.IsZero() && (!w.running || now.Sub(w.lastAt) >= lastLook)) {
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
	if _, there := s.tabs.listedRecord(w.Tab); !there {
		if s.tabs.isClosed() {
			return "" // InOut is stopping, and the next one has it
		}
		return "has closed"
	}
	facts := s.wakeFactsOf(w.Tab)
	if facts.Cleared.at.After(time.Unix(w.Since, 0)) {
		return "was cleared"
	}
	if facts.Left.After(time.Unix(w.Since, 0)) {
		return "was closed, or left for another"
	}
	return ""
}

// waiterName is what the session in tab is called, or was if it has closed.
func (s *Server) waiterName(tab string) string {
	r, ok := s.tabs.listedRecord(tab)
	if !ok {
		for _, c := range s.tabs.ClosedTabs() {
			if c.Record.ID == tab {
				r = c.Record
				break
			}
		}
	}
	return cmp.Or(claude.OneLine(r.Name), "A session")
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
	if w.failed {
		text += " The last look didn't work, so try it yourself."
	}
	return text
}

// lookAtWait is whether w is over by now, and the answer. What needs a program
// run is run apart, and ends the wait itself. Once its limit is up it's asked a
// last time: the Mac may have slept through both.
func (s *Server) lookAtWait(w wait, now time.Time) (string, bool) {
	last := now.Unix() >= w.Until
	if !w.lastAt.IsZero() {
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
				w.ranAt, w.running = now, true
				if last {
					w.lastAt = now
				}
			}
		})
		if ask {
			go s.askWait(w, (*wait).askGit)
		}
	case waitCheck:
		if w.running || !last && now.Sub(w.ranAt) < checksEvery {
			return "", false
		}
		s.waits.change(w.ID, false, func(w *wait) {
			w.ranAt, w.running = now, true
			if last {
				w.lastAt = now
			}
		})
		go s.askWait(w, (*wait).askGH)
	}
	return "", false
}

// askWait runs what says whether w, a copy, is over.
func (s *Server) askWait(w wait, ask func(*wait) (string, bool, error)) {
	had, moved := w.Commit, w.Moved
	answer, ended, err := ask(&w)
	open := s.waits.change(w.ID, ended || w.Commit != had || w.Moved != moved, func(x *wait) {
		x.running, x.Commit, x.Moved, x.failed = false, w.Commit, w.Moved, err != nil
		if ended {
			x.Answer = answer
		}
	})
	if open && ended {
		s.resendTabs()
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
	w := &s.waits
	w.mu.Lock()
	n := 0
	for _, x := range w.list {
		if x.Tab == tab && x.Answer == "" && (id == "" || x.ID == id) && !w.stopped {
			x.Answer = "The user ended it before it happened. Carry on without it if you can, and otherwise say what you need."
			n++
		}
	}
	if n == 0 {
		w.mu.Unlock()
		return
	}
	write := w.save()
	w.mu.Unlock()
	write()
	s.resendTabs()
	s.giveWaits(tab)
}

// waitsHeld reports whether tab's project has been asked to stop, so a wait
// that ends meanwhile is given once its sessions are let carry on.
//
// It asks for the record and not the tab, as a tab still being brought back has
// one too.
var waitsHeld = func(s *Server, tab string) bool {
	r, ok := s.tabs.listedRecord(tab)
	return ok && s.stopsNow(s.carryProject(r))
}

func (s *Server) waitsHeld(tab string) bool { return waitsHeld(s, tab) }

// takeEnded is the message for tab's ended waits, "" for none. They're on their
// way from then on, typed or by a hook, and gone once waits-given or
// typedGiven says they got there. One that didn't is given again.
func (s *Server) takeEnded(tab string, typed bool) (text string, ids []string) {
	if s.waitsHeld(tab) {
		return "", nil
	}
	w := &s.waits
	w.mu.Lock()
	defer w.mu.Unlock()
	now, takes := time.Now(), hookGives
	if typed {
		takes = typedGives
	}
	var texts []string
	size := 0
	for _, x := range w.list {
		if x.Tab != tab || x.Answer == "" || now.Before(x.giving) || w.stopped {
			continue
		}
		said := s.endText(x)
		if size += len(said); typed && size > maxTyped && len(texts) > 0 {
			break
		}
		x.giving, x.Typed, x.TypedAt = now.Add(takes), "", now
		if typed {
			x.Typed = said
		}
		texts, ids = append(texts, said), append(ids, x.ID)
	}
	if len(ids) > 0 {
		go w.save()()
	}
	return strings.Join(texts, " "), ids
}

// withEnded is texts with what came of tab's ended waits, for a hook to give,
// and which waits those are.
func (s *Server) withEnded(texts []string, tab string) ([]string, []string) {
	ended, ids := s.takeEnded(tab, false)
	if ended = s.spend.Text(spend.WaitEnded, ended, ended); ended != "" {
		texts = append(texts, ended)
	}
	return texts, ids
}

// typedGiven forgets the ended waits that were typed into tab before at, when
// it started a turn or ended one.
func (s *Server) typedGiven(tab string, at time.Time) {
	s.dropWaits(func(w *wait) bool { return w.Tab == tab && w.Answer != "" && w.Typed != "" && w.TypedAt.Before(at) })
}

// endText is what the session is told of w, which has ended.
func (s *Server) endText(w *wait) string {
	return fmt.Sprintf("InOut: a wait you set at %s, for %s, has ended. %s", s.clockText(w.Since), typedLine(w.What), typedWhole(w.Answer))
}

// leftInBox reports whether what was typed into t, for ended, is in its box
// still with no key pressed since: its Enter didn't take. Another agent's box
// can't be read: there it's that the agent is at its prompt and said nothing.
func (s *Server) leftInBox(t *Tab, ended []wait) bool {
	var texts []string
	var last time.Time
	for i := range ended {
		if w := &ended[i]; w.Typed != "" && t.Keyed.Before(w.TypedAt) {
			texts = append(texts, w.Typed)
			last = w.TypedAt
		}
	}
	if otherAgent(t) {
		// It needn't have spoken since it was sent something, when that was this.
		if at := *t; at.Entered.Sub(last) < enterAfter {
			at.Entered = time.Time{}
			t = &at
		}
		return len(texts) > 0 && enterHeld(t) == nil
	}
	box, open := boxOf(t)
	bare := func(s string) string { return strings.Join(strings.Fields(s), "") } // the box wraps it
	return open && len(texts) > 0 && !asking(t) && bare(box) == bare(strings.Join(texts, " "))
}

// mayGive reports whether tab may be typed into now, by the rules for a forum
// post (mayWake), save that A only has to have stopped typing there: a session
// they sit watching is woken too.
func (s *Server) mayGive(t *Tab) bool {
	r, facts := t.Record, s.wakeFactsOf(t.Record.ID)
	facts.Held = time.Since(t.Keyed) < waitQuiet
	facts.Draft = facts.Draft && halfTyped(t)   // the mark stays when what was typed is deleted
	r.ProjectID = cmp.Or(r.ProjectID, topLevel) // which has no forum, but has waits
	r = wakeable(r)
	return !facts.Sleeping && !r.Waking && mayWake(r, work.Post{ID: "wait", From: inoutFrom}, r.ProjectID, facts) == nil
}

// wakeable is r with its Claude's turn over when it's one that a wait's end
// may be typed into though it doesn't say so: started again, by a reload or
// after a restart of the Mac, it says nothing until its next prompt (once it's
// known to be at rest, see findClaudes), and one
// that stopped on an error may as well go on. One A paused isn't: what it
// waited for goes with their next prompt there.
func wakeable(r store.TabRecord) store.TabRecord {
	if c := r.Claude; r.Kind == "claude" && c != nil && (c.State == "" && !mayBeBusy(r) || c.State == claude.Error && !time.Now().Before(c.Lifts)) {
		over := *c
		over.State = claude.Done
		r.Claude = &over
	}
	return r
}

// enterAgain presses Enter for ended, which was typed into tab id's box and is
// there still.
func (s *Server) enterAgain(id string, ended []wait) {
	s.input(id, "a wait's Enter", func(in *tabInput) {
		t := s.tabs.Get(id)
		if t == nil || !s.up(id) || !otherAgent(t) && !claudeAtPrompt(t) || !s.leftInBox(t, ended) {
			return
		}
		s.waits.mu.Lock()
		for _, x := range s.waits.list {
			if x.Tab == id && x.Typed != "" {
				x.giving = time.Now().Add(typedGives)
			}
		}
		s.waits.mu.Unlock()
		in.withTerm(s, func(tm *term.Term) {
			s.tabs.entered(id)
			tm.SendKey(uv.Key{Code: uv.KeyEnter})
		})
		if otherAgent(t) { // it may never say it started, and it has them now
			s.setWakeFact(id, func(f *wakeFacts) { f.GoesOn = time.Now().Add(typedGives) })
			s.typedGiven(id, time.Now())
		}
	})
}

// giveWaits types what came of tab's ended waits into it and presses Enter, if
// it may be typed into. If not, it's tried again by lookAtWaits, and a hook of
// the session's may take them first.
func (s *Server) giveWaits(id string) {
	t := s.tabs.Get(id)
	due := func(w wait) bool { return w.Answer != "" && !time.Now().Before(w.giving) }
	ended := slices.DeleteFunc(s.waits.of(id), func(w wait) bool { return !due(w) })
	if t == nil || s.waitsHeld(id) || len(ended) == 0 || !s.spend.MayWake(spend.WaitEnded, true) {
		return
	}
	if slices.ContainsFunc(ended, func(w wait) bool { return w.Typed != "" }) {
		// It was typed and no turn came of it.
		s.setWakeFact(id, func(f *wakeFacts) { f.Starting = false })
		if s.leftInBox(t, ended) {
			s.enterAgain(id, ended)
			return
		}
		if s.goesOn(id) {
			return // it's busy with what a hook gave it, and reads this after
		}
	}
	if !s.mayGive(t) {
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
		if t == nil || !takesWake(&Tab{Record: wakeable(t.Record), Term: t.Term, Entered: t.Entered, Started: t.Started}) || s.wakeFactsOf(id).Draft && halfTyped(t) || !s.up(id) || boxHeld(t) {
			release()
			return
		}
		text, _ := s.takeEnded(id, true)
		if text == "" { // a hook has them
			release()
			return
		}
		s.tabs.typedByInOut(id, text)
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
