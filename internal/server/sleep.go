package server

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/conversation"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
	"github.com/charmbracelet/x/ansi"
)

// sleepEvery is how often the server looks for sessions to put to sleep,
// ownWorkAfter how long after its Claude a process has to have started to
// count as the session's own work, and glance how long a window has to show
// a sleeping tab to wake it, so going past one doesn't.
const (
	sleepEvery   = 5 * time.Minute
	ownWorkAfter = time.Minute
	glance       = 300 * time.Millisecond
)

// asleepArgv is the program a sleeping session's tab runs: it only waits,
// whatever is typed.
var asleepArgv = waitingProgram("Asleep since it sat idle. It starts again when you open it.")

// waitingProgram says text, which has no quotes in it, and waits.
func waitingProgram(text string) []string {
	return []string{"/bin/sh", "-c", `trap '' INT QUIT TSTP; stty -echo; printf '` + text + `\r\n'; exec tail -f /dev/null`}
}

// waitingArgs is what that shell becomes.
var waitingArgs = []string{"tail", "-f", "/dev/null"}

// awakeArgv is the program a session waking up runs. A var so tests can run
// one that isn't Claude.
var awakeArgv = func(r store.TabRecord) []string {
	argv, _ := resumeCommand(r, roles.Role{}) // a Claude's doesn't fail
	return argv
}

var errAsleep = errors.New("that session is asleep and is being woken: try again in half a minute")

// runSleep puts idle sessions to sleep, every sleepEvery, until the server
// closes.
func (s *Server) runSleep() {
	defer s.wg.Done()
	tick := time.NewTicker(sleepEvery)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
			s.askQuiet(s.now()) // before one sleeps, which would lose what's cached
			s.sleepIdle(s.now())
		}
	}
}

// sleepIdle ends the Claude of every session idle for sleepAfterHours, its
// project's own or the main one, at now, leaving its tab as it is, and returns their tabs. wakeAsleep starts
// one again.
func (s *Server) sleepIdle(now time.Time) []string {
	main, own := s.tabs.cfg().SleepAfterHours, map[string]time.Duration{}
	afterOf := func(t *Tab) time.Duration {
		id := t.Record.ProjectID
		if _, known := own[id]; !known {
			hours, unsure := s.ownOr(id, "sleepAfterHours", main)
			if unsure {
				hours = 0 // it may say never
			}
			own[id] = time.Duration(hours) * time.Hour
		}
		return own[id]
	}
	idle := slices.DeleteFunc(s.tabs.List(), func(t *Tab) bool { return !s.maySleep(t, now, afterOf(t)) })
	if len(idle) == 0 {
		return nil
	}
	procs, err := listProcesses()
	if err != nil {
		log.Printf("server: can't list the processes, so no session is put to sleep: %v", err)
		return nil
	}
	var slept []string
	for _, t := range idle {
		id, c := t.Record.ID, t.Record.Claude
		select {
		case <-s.done:
			return slept
		default:
		}
		if startedBySession(procs, c.PID) || s.setsTimers(c.Transcript) {
			continue
		}
		// Those before it can have taken minutes, so look again.
		t = s.tabs.Get(id)
		if t == nil || !s.maySleep(t, now, afterOf(t)) || !s.claimSleep(id) {
			continue
		}
		// What was already on its way into it has been typed by the time this
		// is over, and shows.
		s.typedOut(id)
		if t = s.tabs.Get(id); t == nil || !s.maySleep(t, now, afterOf(t)) {
			s.setWakeFact(id, func(f *wakeFacts) { f.Sleeping = false })
			s.feed(id) // what came meanwhile
			s.wakeWaiting(id)
			continue
		}
		c = t.Record.Claude
		err := s.tabs.Renew(id, func(r store.TabRecord) store.TabRecord {
			if r.Draft || r.Claude == nil || !reflect.DeepEqual(*r.Claude, *c) {
				return store.TabRecord{} // it was used meanwhile
			}
			return asleepRecord(r)
		})
		s.setWakeFact(id, func(f *wakeFacts) { f.Sleeping = false })
		if errors.Is(err, errStopping) {
			return slept
		}
		if err != nil {
			log.Printf("server: couldn't put tab %s to sleep: %v", id, err)
			s.feed(id)
		} else {
			slept = append(slept, id)
		}
		// What came while its Claude was ending found it not yet asleep.
		s.wakeIfShown(id)
		if s.deliveries.hasVisible(id) {
			s.wakeAsleep(id)
		}
		s.wakeWaiting(id)
	}
	return slept
}

// typedOut waits a moment for what is queued to be typed into tab id.
func (s *Server) typedOut(id string) {
	done := make(chan struct{})
	if !s.input(id, "going to sleep", func(*tabInput) { close(done) }) {
		return
	}
	select {
	case <-done:
		time.Sleep(200 * time.Millisecond) // for Claude to draw it
	case <-time.After(2 * time.Second):
	case <-s.done:
	}
}

// claimSleep keeps anything from being typed into tab id while its Claude
// is ended, and reports false when something already is on its way.
func (s *Server) claimSleep(id string) bool {
	t := s.tabs.Get(id)
	if t == nil {
		return false
	}
	claimed := false
	s.setWakeFact(id, func(f *wakeFacts) {
		starting := f.Starting && f.StartedAt.Equal(finishedAt(t.Record, *f))
		claimed = !starting && !f.Sleeping && !f.Rousing && !f.Settling
		f.Sleeping = f.Sleeping || claimed
	})
	return claimed
}

// maySleep reports whether t has sat idle for at least after (0 is never) at
// now, with nothing that keeps it awake but what it may be running (see sleepIdle).
func (s *Server) maySleep(t *Tab, now time.Time, after time.Duration) bool {
	id := t.Record.ID
	if after <= 0 || now.Sub(s.tabs.lastUse(id)) < after || !sleepable(t, now, after) || s.mainOf(t.Record.ProjectID) == id || s.calledFor()[id] || s.shownInWindow(id) || !atRest(s.screen(id)) {
		return false
	}
	return !slices.ContainsFunc(s.tabs.List(), func(o *Tab) bool { return o.Record.FloatOf == id || o.Record.PanelOf == id })
}

// sleepable reports whether t, as far as its record says, is a session that
// has sat idle for at least after, with nothing waiting on the user.
func sleepable(t *Tab, now time.Time, after time.Duration) bool {
	r, c := t.Record, t.Record.Claude
	switch {
	case r.Kind != "claude" || c == nil || r.Asleep || r.Waking || r.Closing:
		return false
	case !r.InBar() || r.Role == roles.Harness || r.Key == "main" || !resumable(r):
		return false
	case r.SwitchedPID == c.PID || !firstConversation(r):
		return false
	case c.State != claude.Done && c.State != "" || c.Look != "" || c.LookFlagged || c.InChat() != "" || c.Pending != "" || r.Draft:
		return false
	case c.ID == "" || c.PID == 0 || c.PID != t.Term.ProgramPID():
		return false // none, or one started by hand in a shell
	case now.Sub(c.Since) < after:
		return false
	}
	if usableDir(r.Cwd) != r.Cwd {
		return false // its folder has gone, and it would be resumed in another
	}
	info, err := os.Stat(c.Transcript)
	return err == nil && info.Mode().IsRegular()
}

// firstConversation reports whether r's Claude is in the conversation it was
// started with. After a /clear it isn't, and what it ran in the background
// or set to wake it before that may go on, with nothing in its transcript to
// say so. Its state, none, is then no sign that it is idle either: one with
// no state in its first conversation was resumed and not used since.
func firstConversation(r store.TabRecord) bool { return startedOn(r.Argv, r.Claude.ID) }

// asleepRecord is r with the waiting program in place of its Claude. Its
// Claude keeps its state (done, or none), in no process.
func asleepRecord(r store.TabRecord) store.TabRecord {
	c := claude.StartOver(*r.Claude)
	c.PID = 0
	r.Claude, r.ClaudeSession = &c, c.ID
	if _, gone := goneTree(r); !gone {
		r = inUsableDir(r)
	}
	r.Argv, r.Modes, r.Asleep = asleepArgv, store.Modes{}, true
	return r
}

// awakeRecord is r, asleep, resuming its conversation. One that was done
// still is, so a post can be typed into it once its Claude is up.
func awakeRecord(r store.TabRecord) store.TabRecord {
	r = inUsableDir(r)
	r.Modes, r.Asleep = store.Modes{}, false
	if r.Kind != agentKind { // whose command agentAgain gives, and which has no prompt box to wait for
		r.Argv, r.Waking = awakeArgv(r), true
	}
	return r
}

// up reports whether tab id can be typed into: it isn't asleep, going to
// sleep, or waking with its Claude not at its prompt yet.
func (s *Server) up(id string) bool {
	if s.wakeFactsOf(id).Sleeping {
		return false
	}
	t := s.tabs.Get(id)
	return t == nil || !t.Record.Asleep && !t.Record.Waking
}

// wakeAsleep starts the Claude of tab id again if it is asleep, away from
// the caller's goroutine. Nothing is typed into it until watchWaking
// says it is up. One whose worktree has gone is left asleep (keptAsleep).
func (s *Server) wakeAsleep(id string) {
	if t := s.tabs.Get(id); t == nil || !t.Record.Asleep || s.tabs.wasLeftHalf(id) {
		return // or finishReplacing is finding out what runs in it
	}
	claimed := false
	s.setWakeFact(id, func(f *wakeFacts) { claimed, f.Rousing = !f.Rousing, true })
	if !claimed {
		return
	}
	go func() {
		defer s.setWakeFact(id, func(f *wakeFacts) { f.Rousing = false })
		var err error
		for range 90 { // a reload of the tab may be under way
			t := s.tabs.Get(id)
			if t == nil || !t.Record.Asleep {
				return
			}
			if _, gone := goneTree(t.Record); gone {
				s.keptAsleep(id)
				return
			}
			if err = s.tabs.Renew(id, awakeRecord); err == nil {
				if dir, gone := insteadOf(t.Record); gone {
					s.toast(s.whichTab(t.Record) + ": " + tildePath(t.Record.Cwd, os.Getenv("HOME")) + " has gone, so it woke in " + inFolder(dir))
				}
				s.watchWaking(id)
				return
			}
			select {
			case <-s.done:
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
		log.Printf("server: couldn't wake tab %s: %v", id, err)
	}()
}

// wakeIfShown wakes tab id if it is asleep and a window still shows it in a
// moment. With its worktree gone the user is asked where it opens instead.
func (s *Server) wakeIfShown(id string) { s.wakeIfIn(id, nil) }

// wakeIfIn is wakeIfShown for a tab window c has gone to, the one to ask in.
func (s *Server) wakeIfIn(id string, c *client) {
	if t := s.tabs.Get(id); t == nil || !t.Record.Asleep {
		return
	}
	time.AfterFunc(glance, func() {
		switch {
		case !s.shownInWindow(id):
		case s.asksWhere(id):
			s.askWhere(id, c)
		default:
			s.wakeAsleep(id)
		}
	})
}

// screen is what tab id shows, as plain lines without the blank ones. A hint
// in Claude's input box, drawn faint, isn't in it, as it isn't typed.
func (s *Server) screen(id string) []string {
	t := s.tabs.Get(id)
	if t == nil {
		return nil
	}
	return plainScreen(t.Term)
}

func plainScreen(tm *term.Term) []string {
	lines, _, _ := tm.Screen()
	solid := tm.SolidLines()
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimSpace(ansi.Strip(l))
		if i < len(solid) && strings.TrimSpace(solid[i]) == "❯" {
			out[i] = "❯"
		}
	}
	return slices.DeleteFunc(out, func(l string) bool { return l == "" })
}

// busyFooter is what Claude writes under its input box while something is
// going on. A status line saying one of these keeps a session awake too.
var busyFooter = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?i)interrupt|/tasks|\bshells?\b|\bmonitors?\b|\bbackground|\blocal agents?\b|\b[0-9]+ [a-z]*…|stash`)
})

// putAside is what Claude writes by its input box about text put aside
// (ctrl+s) or waiting its turn.
var putAside = regexp.MustCompile(`(?i)stash|queued`)

// keysFooter is under a menu or a question.
var keysFooter = regexp.MustCompile(`(?i)\besc to\b|\benter to\b`)

// option is a choice in one of Claude's menus.
var option = regexp.MustCompile(`^(❯ *)?[0-9]+\. `)

// atEmptyPrompt reports whether lines, a screen's without the blank ones,
// have Claude's input box lowest with nothing in it:
//
//	──────────────── Name ─
//	❯
//	───────────────────────
//	  ⏵⏵ auto mode on
//
// Anything typed there, a menu or a question looks different, and so would
// a Claude that drew its box another way: this then says no, and nothing
// sleeps or is typed on the strength of it.
func atEmptyPrompt(lines []string) bool { return emptyBoxAt(lines) >= 0 }

// atRest is atEmptyPrompt with nothing said by the box of anything going on,
// or of text put aside.
func atRest(lines []string) bool {
	top := emptyBoxAt(lines)
	return top >= 0 && !busyFooter().MatchString(strings.Join(lines[top+3:], "\n")) &&
		!putAside.MatchString(strings.Join(lines[max(top-4, 0):top], "\n"))
}

// emptyBoxAt is which of lines is the top of the box atEmptyPrompt looks
// for, -1 when it isn't there.
func emptyBoxAt(lines []string) int {
	top, bottom := boxAt(lines)
	if top < 0 || bottom != top+2 || lines[top+1] != "❯" {
		return -1
	}
	return top
}

// boxAt is which of lines are the top and bottom of Claude's input box, with
// or without something typed in it, when that is lowest. -1 when it isn't.
func boxAt(lines []string) (top, bottom int) {
	bottom = -1
	for i, l := range lines {
		if len(l) >= 3*10 && strings.Trim(l, "─") == "" {
			bottom = i
		}
	}
	if bottom < 2 || len(lines)-bottom > 6 {
		return -1, -1
	}
	below := lines[bottom+1:]
	if keysFooter.MatchString(strings.Join(below, "\n")) || slices.ContainsFunc(below, option.MatchString) {
		return -1, -1
	}
	for i := bottom - 1; i > 0; i-- {
		if strings.HasPrefix(lines[i], "❯") && strings.HasPrefix(lines[i-1], "──") {
			return i - 1, bottom
		}
	}
	return -1, -1
}

// asksHowToResume reports whether lines, a screen's, show Claude's own
// question about resuming an old, long conversation.
func asksHowToResume(lines []string) bool {
	text := strings.Join(lines[max(len(lines)-15, 0):], "\n")
	return strings.Contains(text, "Resume from summary") && strings.Contains(text, "Resume full session") ||
		strings.Contains(text, "Resume this conversation?")
}

// cameBackAsleep sees to tab id, just listed, if an earlier server left it
// asleep, waking, or part way to either, or with its turn over.
func (s *Server) cameBackAsleep(id string) {
	t := s.tabs.Get(id)
	if t == nil {
		return
	}
	switch r := t.Record; {
	case s.tabs.wasLeftHalf(id):
		go s.finishReplacing(id)
	case r.Asleep:
		s.wakeIfShown(id)
		go s.wakeWaiting(id)
	case r.Waking:
		s.watchWaking(id)
	case r.Claude != nil && r.Claude.TurnOver():
		// The earlier server may have been about to look again. Not at once:
		// the windows showing the tab aren't back yet.
		s.lookLater(id)
	}
}

// finishReplacing sees to tab id, which an earlier server was about to start
// a new program in, or had just started one in. If the old one goes, the tab
// gets the new one as it does (see restartAfterExit). If the waiting program
// is there, its Claude is started again. If the tab is down as asleep and
// something else is there, its Claude had been started and is what runs now.
// Any other that is still there after longer than it could take to go was
// never told to.
func (s *Server) finishReplacing(id string) {
	began := time.Now()
	for s.tabs.wasLeftHalf(id) {
		t := s.tabs.Get(id)
		if t == nil {
			return
		}
		args := proc.Args(t.Term.ProgramPID())
		switch {
		case slices.Equal(args, waitingArgs):
			// An error is a reload already under way: look again.
			if err := s.tabs.Renew(id, func(r store.TabRecord) store.TabRecord { return replaced(r, restartRecord) }); err == nil {
				continue
			}
		case len(args) > 0 && t.Record.Asleep, time.Since(began) > 3*restartKillAfter:
			s.tabs.update(id, func(r *store.TabRecord) bool {
				e := s.tabs.tabs[id] // update holds ts.mu
				if e.restart != nil {
					return false // it went, and its turn to start is coming
				}
				if r.Asleep {
					modes := r.Modes
					*r = awakeRecord(*r)
					r.Modes = modes // it runs already
					r.OutputAt = time.Now().Unix()
				}
				e.leftHalf, r.Replacing = false, ""
				return true
			})
		}
		select {
		case <-s.done:
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
	if t := s.tabs.Get(id); t != nil && t.Record.Waking {
		s.watchWaking(id)
		return
	}
	s.wakeWaiting(id) // what came while it wasn't known
}

// wakeLimit is how long a Claude may take to reach its prompt before the tab
// is flagged.
var wakeLimit = 2 * time.Minute

// hookLimit is how long a Claude at its prompt is waited on for its first hook.
var hookLimit = 30 * time.Second

// startWait is how long input waits for a sleeping tab's Claude to be
// started: longer than wakeAsleep keeps trying.
var startWait = time.Minute

// untilStarted wakes the tab if it is asleep and waits for its Claude to be
// started, so what is typed as soon as the tab is opened goes to that and
// not to the waiting program. It reports false when there is no Claude to
// give it to. The wait is from typed, when the input came, so all that is
// queued together shares one.
func (in *tabInput) untilStarted(s *Server, typed time.Time) bool {
	for {
		t := s.tabs.Get(in.id)
		if t == nil {
			return false
		}
		if !t.Record.Asleep {
			return true
		}
		if s.asksWhere(in.id) {
			return false // only the user starts it, by saying where
		}
		s.wakeAsleep(in.id)
		if time.Since(typed) > startWait {
			return false
		}
		select {
		case <-s.done:
			return false
		case <-in.stop:
			return false
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// watchWaking follows tab id, whose Claude has been started again, until it
// is at its prompt, and then gives it the post that woke it. If Claude asks
// how to resume first, the tab is flagged, as only the user can answer that, and
// so it is if its box doesn't come up. One with text in it is the user's, and is
// waited for.
func (s *Server) watchWaking(id string) {
	wakeLimit, hookLimit := wakeLimit, hookLimit // a test may put them back while this goes on
	claimed := false
	s.setWakeFact(id, func(f *wakeFacts) { claimed, f.Settling = !f.Settling, true })
	if !claimed {
		return
	}
	go func() {
		defer s.setWakeFact(id, func(f *wakeFacts) { f.Settling = false })
		flagged := false
		began := time.Now()
		for {
			wait := 200 * time.Millisecond
			if time.Since(began) > time.Minute {
				wait = 2 * time.Second // it is waiting on the user
			}
			select {
			case <-s.done:
				return
			case <-time.After(wait):
			}
			t := s.tabs.Get(id)
			if t == nil || !t.Record.Waking {
				return
			}
			lines := s.screen(id)
			box, _ := boxAt(lines)
			why := ""
			if asksHowToResume(lines) {
				why = "Claude is asking how to resume this session"
			} else if time.Since(began) > wakeLimit && claudeState(t.Record) != claude.Working && box < 0 {
				why = "This session was woken but isn't at its prompt, so nothing is typed into it"
			}
			if !flagged && why != "" {
				flagged = true
				if _, err := s.look(id, why, false); err != nil {
					log.Printf("server: can't flag tab %s: %v", id, err)
				}
			}
			// Its first hook says which process it is, which typing needs. One
			// lost to a server swap isn't waited for for ever.
			hooked := t.Record.Claude != nil && t.Record.Claude.PID != 0
			if atEmptyPrompt(lines) && (hooked || time.Since(began) > hookLimit) {
				break
			}
		}
		s.tabs.update(id, func(r *store.TabRecord) bool {
			was := r.Waking
			r.Waking = false
			if c := r.Claude; was && c != nil && c.PID == 0 { // its first hook was lost
				up := *c
				up.PID = s.tabs.tabs[id].tab.Term.ProgramPID() // update holds ts.mu
				r.Claude = &up
			}
			return was
		})
		if !s.heldByWindow(id) {
			s.wakeWaiting(id)
		}
	}()
}

// process is one running program: how long it has run and its command.
type process struct {
	pid, ppid int
	elapsed   time.Duration
	command   string
}

// listProcesses is processes, but for tests.
var listProcesses = processes

func processes() ([]process, error) {
	defer perflog.Ran("ps")()
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,etime=,comm=").Output()
	if err != nil {
		return nil, err
	}
	var list []process
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		ppid, _ := strconv.Atoi(f[1])
		if elapsed, ok := parseElapsed(f[2]); ok {
			list = append(list, process{pid, ppid, elapsed, f[3]})
		}
	}
	return list, nil
}

// parseElapsed reads ps's etime: [[days-]hours:]minutes:seconds.
func parseElapsed(s string) (time.Duration, bool) {
	days, rest, ok := strings.Cut(s, "-")
	if !ok {
		days, rest = "0", s
	}
	total, err := strconv.Atoi(days)
	if err != nil {
		return 0, false
	}
	parts := strings.Split(rest, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	if len(parts) == 2 {
		parts = append([]string{"0"}, parts...)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return 0, false
		}
		total = total*[]int{24, 60, 60}[i] + n
	}
	return time.Duration(total) * time.Second, true
}

// startedBySession reports whether Claude pid has a process under it that
// the session started itself (a dev server, say): one begun more than
// ownWorkAfter after it. What came up with it is its MCP servers, and
// InOut's own watcher and Claude's (claudesWatcher) can start at any time. A
// Claude not in list is taken to have one.
func startedBySession(list []process, pid int) bool {
	under := map[int][]process{}
	var began time.Duration
	found := false
	for _, p := range list {
		under[p.ppid] = append(under[p.ppid], p)
		if p.pid == pid {
			began, found = p.elapsed, true
		}
	}
	if !found {
		return true
	}
	watcher := map[int]bool{pid: true} // Claude, and its watcher's processes
	for next := under[pid]; len(next) > 0; {
		p := next[0]
		next = append(next[1:], under[p.pid]...)
		command, _, _ := strings.Cut(p.command, " ")
		if watcher[p.ppid] && claudesWatcher(processArgs(p.pid)) {
			watcher[p.pid] = true
			continue
		}
		if filepath.Base(command) != "inout" && began-p.elapsed > ownWorkAfter {
			return true
		}
	}
	return false
}

// processArgs is a process's command line, nil when it can't be read. A var
// for tests.
var processArgs = proc.Args

// watcherShell is the script Claude Code runs its file watcher in, which ends
// it with Claude.
const watcherShell = `exec 3<&0; "$@" & watcher=$!; (read -r _ <&3; kill 0) & stopper=$!; wait $watcher; kill $stopper`

// claudesWatcher reports whether args is the watcher Claude Code runs to know
// when files change, by itself or in its shell: git with options only, then
// fsmonitor--daemon run. Claude starts it when it likes and keeps it for as
// long as it runs, so it says nothing of the session's work.
func claudesWatcher(args []string) bool {
	if len(args) > 4 && args[0] == "/bin/sh" && args[1] == "-c" && args[2] == watcherShell && args[3] == "sh" {
		args = args[4:]
	}
	if len(args) == 0 || filepath.Base(args[0]) != "git" {
		return false
	}
	args = args[1:]
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		n := 1
		if args[0] == "-c" || args[0] == "-C" {
			n = 2
		}
		args = args[min(n, len(args)):]
	}
	return slices.Equal(args, []string{"fsmonitor--daemon", "run"})
}

// timerCheck is what setsTimers found in a transcript of this size.
type timerCheck struct {
	size   int64
	timers bool
}

// setsTimers reports whether the session in transcript, or a subagent of its,
// ever set a timer or a watch, which end with its process. A transcript is read
// again only once it has changed. One that can't be read is taken to have.
func (s *Server) setsTimers(transcript string) bool {
	r := readers.Claude(s.tabs.homeOfClaude())
	theirs, unread, err := r.Subagents(transcript)
	if err != nil || unread > 0 {
		return true
	}
	return s.hasTimers(r, transcript) || slices.ContainsFunc(theirs, func(a conversation.Source) bool { return s.hasTimers(r, a.Path) })
}

// hasTimers is setsTimers for one transcript, the session's or a subagent's.
func (s *Server) hasTimers(r conversation.Reader, transcript string) bool {
	info, err := os.Stat(transcript)
	if err != nil {
		return true
	}
	s.wakeMu.Lock()
	known, ok := s.timerChecks[transcript]
	s.wakeMu.Unlock()
	if ok && known.size == info.Size() {
		return known.timers
	}
	timers := false
	if _, err := r.Read(transcript, 0, conversation.Calls, func(e *conversation.Entry) bool {
		timers = slices.ContainsFunc(e.Parts, func(p conversation.Part) bool { return p.Call != nil && p.Call.Kind == conversation.Timer })
		return !timers
	}); err != nil {
		return true
	}
	s.wakeMu.Lock()
	if s.timerChecks == nil {
		s.timerChecks = map[string]timerCheck{}
	}
	s.timerChecks[transcript] = timerCheck{info.Size(), timers}
	s.wakeMu.Unlock()
	return timers
}
